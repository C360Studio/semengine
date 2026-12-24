//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/pkg/errs"
)

// deadlineEntityRule is an enabled entity rule on every drone, matching while
// test.status.level is 2 or more, with deadline and script actions labelled
// enter, exit and late on on_enter, on_exit and on_deadline.
func deadlineEntityRule(id, deadline string) string {
	return fmt.Sprintf(`{"id": %q, "type": "expression", "entity": {"pattern": "c360.platform1.robotics.mav1.drone.*"},
	  "conditions": [{"field": %q, "operator": "gte", "value": 2}], "deadline": %q,
	  "on_enter": %s, "on_exit": %s, "on_deadline": %s}`,
		id, conditionPredicate, deadline, script("enter"), script("exit"), script("late"))
}

// deadlines is the processor's count of deadline timers with status.
func deadlines(p *Processor, status string) float64 {
	return testutil.ToFloat64(p.metrics.deadlines.WithLabelValues(p.packID, status))
}

// awaitDeadlines waits until the processor has counted n deadline timers with
// status: a firing is counted once its job, actions and save are done.
func awaitDeadlines(t *testing.T, p *Processor, status string, n float64) {
	t.Helper()
	_, err := probe.Await(t.Context(), func(context.Context) (float64, error) { return deadlines(p, status), nil },
		func(got float64) bool { return got >= n })
	require.NoError(t, err, "never counted %v %s deadlines", n, status)
}

// awaitSwept waits until the re-arm sweeps already asked for on p, the one
// Start asks for included, have finished. A sweep that lists a rule's records
// after a test's entry was saved arms that entry's deadline a second time.
//
// The sweeper takes everything asked for as one batch, and takes the next
// batch only once that one is swept. So the first request, for a rule that
// does not exist, is taken with the earlier sweeps or after them, and the
// second is taken only when they are done.
func awaitSwept(t *testing.T, p *Processor) {
	t.Helper()
	sweeper := p.run.sweeper
	for range 2 {
		sweeper.request("no-such-rule")
		_, err := probe.Await(t.Context(), func(context.Context) (int, error) {
			sweeper.mu.Lock()
			defer sweeper.mu.Unlock()
			return len(sweeper.requested), nil
		}, func(untaken int) bool { return untaken == 0 })
		require.NoError(t, err, "the sweeper never took the request")
	}
}

// labels are the labels of the script runs for key, in order.
func (r *entityRig) labels(key string) []string {
	var labels []string
	for _, run := range r.script.recorded() {
		if run.key == key {
			labels = append(labels, run.label)
		}
	}
	return labels
}

// pending is rule's pending deadline for key, which the test requires.
func (r *entityRig) pending(t *testing.T, rule, key string) PendingDeadline {
	t.Helper()
	rec, err := r.states(t).Get(t.Context(), rule, key)
	require.NoError(t, err)
	require.NotNil(t, rec.PendingDeadline, "a deadline is pending for %s", key)
	return *rec.PendingDeadline
}

// deliverFiring stores the firing of rule's pending deadline for key on its
// due subject, as the server does when the timer comes due, and returns its
// stream sequence.
func (r *entityRig) deliverFiring(t *testing.T, rule, key string, pending PendingDeadline) uint64 {
	t.Helper()
	_, due, err := deadlineSubjects(testPackID, rule, key)
	require.NoError(t, err)
	body, err := json.Marshal(deadlineFiring{RuleID: rule, EntityID: key, EntityRevision: pending.EntityRevision,
		Due: pending.Due})
	require.NoError(t, err)
	ack, err := r.js.Publish(t.Context(), due, body)
	require.NoError(t, err)
	return ack.Sequence
}

// deadlineStreamHandle is the live deadline stream.
func (r *entityRig) deadlineStreamHandle(t *testing.T) jetstream.Stream {
	t.Helper()
	stream, err := r.js.Stream(t.Context(), deadlineStream)
	require.NoError(t, err)
	return stream
}

// Requirement: rule-firing/"A deadline runs once while the entry still
// holds", scenario "The condition holds": a real one-second timer.
func TestDeadlineFires(t *testing.T) {
	rig := newEntityRig(t)
	p := rig.start(t, deadlineEntityRule("linger", "1s"))
	awaitSwept(t, p)
	id := drone("d1")
	entered := time.Now()
	rig.put(t, id, 3)

	awaitDeadlines(t, p, deadlineFired, 1)
	assert.GreaterOrEqual(t, time.Since(entered), time.Second, "the timer never fires before its deadline")
	assert.Equal(t, []string{"enter", "late"}, rig.labels(id))
	rec, err := rig.states(t).Get(t.Context(), "linger", id)
	require.NoError(t, err)
	assert.Nil(t, rec.PendingDeadline, "running on_deadline clears the pending deadline")
	assert.InDelta(t, 1, deadlines(p, deadlineArmed), 0)
	assert.Zero(t, deadlines(p, deadlineStale))
}

// Requirement: rule-firing/"A deadline runs once while the entry still
// holds", scenario "Leaving cancels and entering again starts fresh", and
// rule-processor/"Deadlines are counted". The first entry's firing is
// injected: the second entry's timer replaced it on the server.
func TestDeadlineReentry(t *testing.T) {
	rig := newEntityRig(t)
	p := rig.start(t, deadlineEntityRule("linger", "1h"))
	id := drone("d1")

	rig.awaitIndexed(t, rig.put(t, id, 3))
	first := rig.pending(t, "linger", id)
	rig.awaitIndexed(t, rig.put(t, id, 1))
	second := rig.put(t, id, 3)
	rig.awaitIndexed(t, second)
	pending := rig.pending(t, "linger", id)
	require.Equal(t, second, pending.EntityRevision, "the second entry has its own pending deadline")

	arm, _, err := deadlineSubjects(testPackID, "linger", id)
	require.NoError(t, err)
	stored, err := rig.deadlineStreamHandle(t).GetLastMsgForSubject(t.Context(), arm)
	require.NoError(t, err)
	timer, err := decodeDeadlineFiring(stored.Data)
	require.NoError(t, err)
	assert.Equal(t, second, timer.EntityRevision, "the second entry's timer replaced the first")

	rig.deliverFiring(t, "linger", id, first)
	awaitDeadlines(t, p, deadlineStale, 1)
	assert.Equal(t, []string{"enter", "exit", "enter"}, rig.labels(id), "the old firing ran nothing")
	assert.Equal(t, pending, rig.pending(t, "linger", id), "the old firing leaves the new entry pending")
	assert.Equal(t, map[string]float64{}, entityFailuresCounted(p))

	rig.deliverFiring(t, "linger", id, pending)
	awaitDeadlines(t, p, deadlineFired, 1)
	assert.Equal(t, []string{"enter", "exit", "enter", "late"}, rig.labels(id))
	assert.InDelta(t, 1, deadlines(p, deadlineStale), 0, "a stale firing is counted once")
}

// Requirement: rule-firing/"An entry arms its deadline before its actions",
// scenario "A failed arm": with the deadline stream gone, publishing the
// timer finds no stream, so the entry runs nothing and saves nothing, and the
// entity path tries it again, counts it as a failure once, and leaves the
// update waiting.
func TestDeadlineArmFailure(t *testing.T) {
	rig := newEntityRig(t)
	p := rig.start(t, deadlineEntityRule("linger", "1h"))
	require.NoError(t, rig.js.DeleteStream(t.Context(), deadlineStream))

	id := drone("d1")
	rig.put(t, id, 3)
	_, err := probe.Await(t.Context(), func(context.Context) (float64, error) {
		return entityFailures(p, reasonExhausted), nil
	}, func(n float64) bool { return n >= 1 })
	require.NoError(t, err)
	// The failure is counted once the update's tries ran out and it waits.
	assert.Empty(t, rig.labels(id), "no on_enter action ran")
	assert.Empty(t, rig.records(t), "no record was saved")
	assert.Zero(t, deadlines(p, deadlineArmed))
	assert.Contains(t, p.Health().LastError, oneWaiting)
}

// Requirement: rule-firing/"A deadline runs once while the entry still
// holds", scenario "A second copy of a firing": the fired message the
// server stored is delivered again.
func TestDeadlineDuplicateFiring(t *testing.T) {
	rig := newEntityRig(t)
	p := rig.start(t, deadlineEntityRule("linger", "1s"))
	id := drone("d1")
	rig.put(t, id, 3)
	awaitDeadlines(t, p, deadlineFired, 1)

	_, due, err := deadlineSubjects(testPackID, "linger", id)
	require.NoError(t, err)
	fired, err := rig.deadlineStreamHandle(t).GetLastMsgForSubject(t.Context(), due)
	require.NoError(t, err)
	_, err = rig.js.Publish(t.Context(), due, fired.Data)
	require.NoError(t, err)

	awaitDeadlines(t, p, deadlineStale, 1)
	assert.Equal(t, []string{"enter", "late"}, rig.labels(id), "the second copy ran nothing")
	assert.InDelta(t, 1, deadlines(p, deadlineFired), 0)
}

// Requirement: rule-firing/"A deadline runs once while the entry still
// holds" and rule-processor/"Deadlines are counted". An on_deadline action
// that panics after it was called may have had its effect, so the firing is
// counted, counted as fired and notified like any other; the panic settles
// the firing as a message's panic does, and nothing is saved: the pending
// deadline stays.
func TestDeadlinePanic(t *testing.T) {
	const events = "rule.events.deadline"
	rig := newEntityRig(t)
	p := rig.build(t, nil, map[string]any{"ports": map[string]any{
		"inputs": []any{entityPort("entities", nil)}, "outputs": []any{eventsOutput(events)},
	}}, deadlineEntityRule("linger", "1h"))
	notified := subscribeEvents(t, rig.client, events)
	require.NoError(t, p.Start(t.Context()))
	id := drone("d1")
	rig.awaitIndexed(t, rig.put(t, id, 3))
	pending := rig.pending(t, "linger", id)

	rig.script.on("late", func(context.Context) error { panic("the product action panicked") })
	seq := rig.deliverFiring(t, "linger", id, pending)
	awaitFailures(t, p, reasonPanic, 1)
	requireOneError(t, rig.log, reasonPanic, "linger", id)
	assert.Equal(t, []string{"enter", "late"}, rig.labels(id))
	assert.InDelta(t, 2, firings(p, "linger"), 0, "the entry, and the deadline whose action was called")
	assert.InDelta(t, 1, deadlines(p, deadlineFired), 0, "the deadline's action was called before the panic")
	// The notification was sent before the failure was counted, on the
	// connection the marker follows.
	assert.Equal(t, map[string]int{"linger": 2}, countRuleEvents(t, rig.client, events, notified))
	assert.Equal(t, pending, rig.pending(t, "linger", id), "no completion was saved")

	// The panic terminates the firing: it is settled, never delivered again.
	consumer, err := rig.js.Consumer(t.Context(), deadlineStream, consumerName(testPackID, deadlineInput))
	require.NoError(t, err)
	info, err := probe.Await(t.Context(), func(ctx context.Context) (*jetstream.ConsumerInfo, error) {
		return consumer.Info(ctx)
	}, func(info *jetstream.ConsumerInfo) bool { return info.AckFloor.Stream >= seq })
	require.NoError(t, err)
	assert.Zero(t, info.NumAckPending)
	assert.Zero(t, info.NumRedelivered)
}

// Requirement: rule-processor/"A firing waits for the entity path", the
// restart scenarios. The firing is stored while the pack is stopped, as a
// timer that comes due then is.
func TestDeadlineRestart(t *testing.T) {
	for _, tc := range []struct {
		name string
		exit bool
		want []string
	}{
		{"an exit made while the pack was down", true, []string{"enter", "exit"}},
		{"no change while the pack was down", false, []string{"enter", "late"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newEntityRig(t)
			rule := deadlineEntityRule("linger", "1h")
			first := rig.start(t, rule)
			id := drone("d1")
			rig.awaitIndexed(t, rig.put(t, id, 3))
			pending := rig.pending(t, "linger", id)
			require.NoError(t, first.Stop(t.Context()))

			if tc.exit {
				rig.put(t, id, 1)
			}
			rig.deliverFiring(t, "linger", id, pending)
			second := rig.build(t, nil, nil, rule)
			require.NoError(t, second.Start(t.Context()))
			if tc.exit {
				awaitDeadlines(t, second, deadlineStale, 1)
			} else {
				awaitDeadlines(t, second, deadlineFired, 1)
			}
			// The firing settled; the restart replay of the exit, if any,
			// ran before it, as a stale firing needs the exit saved.
			assert.Equal(t, tc.want, rig.labels(id))
		})
	}
}

// Requirement: rule-processor/"A firing waits for the entity path",
// scenarios "Catch-up with a still-matching write" and "Catch-up with an
// exit". A debounce window holds each newer write outside the lanes, so its
// entity's firing finds the entity ahead of the record and waits; once the
// window ends and the entity path evaluates the write, the redelivery
// settles. The two entities wait out one window and one redelivery delay
// together. Both enter before Start: a replayed write is not folded.
func TestDeadlineCatchUp(t *testing.T) {
	rig := newEntityRig(t)
	p := rig.build(t, nil, map[string]any{"debounce_delay_ms": 4000}, deadlineEntityRule("linger", "1h"))
	stays, leaves := drone("d1"), drone("d2")
	ids := []string{stays, leaves}
	entries := map[string]uint64{}
	for _, id := range ids {
		entries[id] = rig.put(t, id, 3)
	}
	require.NoError(t, p.Start(t.Context()))
	rig.awaitReplayed(t)
	pending := map[string]PendingDeadline{}
	for _, id := range ids {
		pending[id] = rig.pending(t, "linger", id)
	}

	rig.put(t, stays, 4) // still matches
	newest := rig.put(t, leaves, 1)
	for _, id := range ids {
		rig.deliverFiring(t, "linger", id, pending[id])
	}
	awaitDeadlines(t, p, deadlineWaiting, 2)
	for _, id := range ids {
		rec, err := rig.states(t).Get(t.Context(), "linger", id)
		require.NoError(t, err)
		require.Equal(t, entries[id], rec.SourceRevision, "the firing of %s waited before the entity path caught up", id)
		assert.Equal(t, []string{"enter"}, rig.labels(id), "a waiting firing runs nothing")
	}

	rig.awaitIndexed(t, newest)
	awaitDeadlines(t, p, deadlineFired, 1)
	awaitDeadlines(t, p, deadlineStale, 1)
	assert.Equal(t, []string{"enter", "late"}, rig.labels(stays), "a still-matching write lets the redelivery fire once")
	assert.Equal(t, []string{"enter", "exit"}, rig.labels(leaves), "an observed exit makes the redelivery stale")
	assert.InDelta(t, 1, deadlines(p, deadlineFired), 0)
	assert.InDelta(t, 1, deadlines(p, deadlineStale), 0)
}

// Requirement: rule-processor/"A pack with an entity input starts its
// deadline input", scenario "The stream and the consumer", and "The live
// deadline stream is verified at Start", scenario "A conflicting existing
// stream".
func TestDeadlineStream(t *testing.T) {
	t.Run("a fresh stream and the pack's consumer", func(t *testing.T) {
		rig := newEntityRig(t)
		rig.start(t, deadlineEntityRule("linger", "1h"))
		info, err := rig.deadlineStreamHandle(t).Info(t.Context())
		require.NoError(t, err)
		cfg := info.Config
		assert.Equal(t, []string{"rule-deadline.>"}, cfg.Subjects)
		assert.True(t, cfg.AllowMsgSchedules)
		assert.Equal(t, int64(1), cfg.MaxMsgsPerSubject)
		assert.Equal(t, 744*time.Hour, cfg.MaxAge)
		assert.Equal(t, int64(1<<30), cfg.MaxBytes)
		assert.Equal(t, jetstream.DiscardOld, cfg.Discard)
		assert.Equal(t, jetstream.LimitsPolicy, cfg.Retention)
		assert.Equal(t, jetstream.FileStorage, cfg.Storage)

		consumer, err := rig.js.Consumer(t.Context(), deadlineStream, consumerName(testPackID, deadlineInput))
		require.NoError(t, err)
		cinfo, err := consumer.Info(t.Context())
		require.NoError(t, err)
		assert.Equal(t, consumerName(testPackID, deadlineInput), cinfo.Config.Durable, "the consumer is durable")
		assert.Equal(t, jetstream.DeliverAllPolicy, cinfo.Config.DeliverPolicy)
		assert.Equal(t, jetstream.AckExplicitPolicy, cinfo.Config.AckPolicy)
		assert.Equal(t, "rule-deadline."+testPackID+".due.>", cinfo.Config.FilterSubject)

		// A short schedule on the live stream fires within its retention.
		const arm, due = "rule-deadline.probe.arm.x", "rule-deadline.probe.due.x"
		_, err = rig.js.Publish(t.Context(), arm, []byte("short"),
			jetstream.WithScheduleAt(scheduleTime(time.Now().Add(time.Second))), jetstream.WithScheduleTarget(due))
		require.NoError(t, err)
		stream := rig.deadlineStreamHandle(t)
		fired, err := probe.Await(t.Context(), func(ctx context.Context) (string, error) {
			msg, err := stream.GetLastMsgForSubject(ctx, due)
			if err != nil {
				return "", nil
			}
			return string(msg.Data), nil
		}, func(data string) bool { return data != "" })
		require.NoError(t, err)
		assert.Equal(t, "short", fired)
	})

	// Each case is a stream another writer made that EnsureStream returns
	// unchanged: Start refuses it, naming the setting, and keeps nothing.
	for _, tc := range []struct {
		name, setting string
		change        func(*jetstream.StreamConfig)
	}{
		{"without schedules", "AllowMsgSchedules", func(c *jetstream.StreamConfig) { c.AllowMsgSchedules = false }},
		{"with no age limit", "MaxAge", func(c *jetstream.StreamConfig) { c.MaxAge = 0 }},
		{"with no size limit", "MaxBytes", func(c *jetstream.StreamConfig) { c.MaxBytes = -1 }},
		{"with a zero size limit", "MaxBytes", func(c *jetstream.StreamConfig) { c.MaxBytes = 0 }},
	} {
		t.Run("an existing stream "+tc.name+" fails Start", func(t *testing.T) {
			rig := newEntityRig(t)
			cfg := deadlineStreamConfig()
			tc.change(&cfg)
			_, err := rig.js.CreateStream(t.Context(), cfg)
			require.NoError(t, err)
			p := rig.build(t, nil, nil, deadlineEntityRule("linger", "1h"))
			err = p.Start(t.Context())
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.setting)
			assert.True(t, errs.IsInvalid(err), "a conflicting stream is refused as invalid: %v", err)
			assert.Empty(t, held(p), "a refused Start keeps nothing")
			awaitStreamConsumers(t, rig.client, entityStatesStream, 0)
			awaitStreamConsumers(t, rig.client, deadlineStream, 0)
		})
	}
}

// Requirement: rule-processor/"A pack with an entity input starts its
// deadline input", scenario "The first deadline rule arrives by apply".
func TestDeadlineFirstRuleApplied(t *testing.T) {
	rig := newEntityRig(t)
	p := rig.start(t, entityLevelRule("watch", "c360.platform1.robotics.mav1.drone.*",
		map[string]string{"on_enter": "watched"}))

	def, err := DecodeDefinition([]byte(deadlineEntityRule("linger", "1s")), "test")
	require.NoError(t, err)
	require.NoError(t, p.ApplyRules([]Definition{def}))

	id := drone("d1")
	rig.put(t, id, 3)
	awaitDeadlines(t, p, deadlineFired, 1)
	assert.True(t, slices.Contains(rig.labels(id), "late"), "the hot-added rule's deadline fired: %v", rig.labels(id))
}
