//go:build integration

package rule

import (
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lingerDefinition is deadlineEntityRule("linger", deadline) decoded, enabled
// or not.
func lingerDefinition(t *testing.T, deadline string, enabled bool) Definition {
	t.Helper()
	def, err := DecodeDefinition([]byte(deadlineEntityRule("linger", deadline)), "test")
	require.NoError(t, err)
	def.Enabled = enabled
	return def
}

// lingerDeadline is the deadline of the rule of these tests: three seconds, long enough
// to disable it before its timer comes due.
const lingerDeadline = "3s"

// dropWhileDisabled enters id into linger on p and disables linger before
// the entry's timer comes due; the firing then settles stale because the
// rule is not live. It returns the pending deadline the record still holds.
func (r *entityRig) dropWhileDisabled(t *testing.T, p *Processor, id string) PendingDeadline {
	t.Helper()
	stale := deadlines(p, deadlineStale)
	r.awaitIndexed(t, r.put(t, id, 3))
	pending := r.pending(t, "linger", id)
	require.NoError(t, p.ApplyRules([]Definition{lingerDefinition(t, lingerDeadline, false)}))
	require.True(t, time.Now().Before(pending.Due), "the rule was disabled before its timer came due")
	awaitDeadlines(t, p, deadlineStale, stale+1)
	assert.Equal(t, pending, r.pending(t, "linger", id), "a stale firing leaves the record's pending deadline")
	return pending
}

// Requirement: rule-processor/"A deadline rule that becomes live re-arms its
// pending deadlines", scenarios "Re-enabled after a dropped firing" and
// "Re-enabled after the entity left". The sweep's re-armed timer for the
// overdue deadline fires one second after the rule is enabled again.
func TestDeadlineReenabled(t *testing.T) {
	t.Run("the entity still matches", func(t *testing.T) {
		rig := newEntityRig(t)
		p := rig.start(t, deadlineEntityRule("linger", lingerDeadline))
		id := drone("d1")
		rig.dropWhileDisabled(t, p, id)

		fired, armed := deadlines(p, deadlineFired), deadlines(p, deadlineArmed)
		require.NoError(t, p.ApplyRules([]Definition{lingerDefinition(t, lingerDeadline, true)}))
		awaitDeadlines(t, p, deadlineFired, fired+1)
		assert.InDelta(t, armed+1, deadlines(p, deadlineArmed), 0, "the sweep re-armed the one pending deadline")
		assert.Equal(t, []string{"enter", "late"}, rig.labels(id))
		rec, err := rig.states(t).Get(t.Context(), "linger", id)
		require.NoError(t, err)
		assert.Nil(t, rec.PendingDeadline, "the normal firing path cleared the pending deadline")
	})

	t.Run("the entity left the condition meanwhile", func(t *testing.T) {
		rig := newEntityRig(t)
		p := rig.start(t, deadlineEntityRule("linger", lingerDeadline))
		id := drone("d1")
		rig.dropWhileDisabled(t, p, id)
		// Written while the rule is disabled, so the rule's record does not
		// see it: the re-armed firing waits until the entity path catches up.
		rig.awaitIndexed(t, rig.put(t, id, 1))

		waiting, stale := deadlines(p, deadlineWaiting), deadlines(p, deadlineStale)
		require.NoError(t, p.ApplyRules([]Definition{lingerDefinition(t, lingerDeadline, true)}))
		awaitDeadlines(t, p, deadlineWaiting, waiting+1)
		assert.Equal(t, []string{"enter"}, rig.labels(id), "a waiting firing runs nothing")

		rig.awaitIndexed(t, rig.put(t, id, 1))
		awaitDeadlines(t, p, deadlineStale, stale+1)
		assert.Equal(t, []string{"enter", "exit"}, rig.labels(id), "on_deadline never ran")
	})
}

// Requirement: rule-processor/"A deadline rule that becomes live re-arms its
// pending deadlines", scenario "Re-enabled across a restart".
func TestDeadlineRestartReenabled(t *testing.T) {
	rig := newEntityRig(t)
	rule := deadlineEntityRule("linger", lingerDeadline)
	first := rig.start(t, rule)
	id := drone("d1")
	rig.dropWhileDisabled(t, first, id)
	require.NoError(t, first.Stop(t.Context()))

	second := rig.build(t, nil, nil, rule)
	fired := deadlines(second, deadlineFired)
	require.NoError(t, second.Start(t.Context()))
	awaitDeadlines(t, second, deadlineFired, fired+1)
	assert.Equal(t, []string{"enter", "late"}, rig.labels(id))
}

// Requirement: rule-processor/"A deadline rule that becomes live re-arms its
// pending deadlines", scenario "A pending timer swept again". The sweep at
// the second Start publishes the pending timer again, replacing the first on
// its subject, so one timer fires, at its own due time.
func TestDeadlineSweepPending(t *testing.T) {
	rig := newEntityRig(t)
	rule := deadlineEntityRule("linger", "4s")
	first := rig.start(t, rule)
	id := drone("d1")
	rig.awaitIndexed(t, rig.put(t, id, 3))
	pending := rig.pending(t, "linger", id)
	require.NoError(t, first.Stop(t.Context()))

	second := rig.build(t, nil, nil, rule)
	armed, fired := deadlines(second, deadlineArmed), deadlines(second, deadlineFired)
	require.NoError(t, second.Start(t.Context()))
	awaitDeadlines(t, second, deadlineArmed, armed+1)
	arm, _, err := deadlineSubjects(testPackID, "linger", id)
	require.NoError(t, err)
	info, err := rig.deadlineStreamHandle(t).Info(t.Context(), jetstream.WithSubjectFilter(arm))
	require.NoError(t, err)
	if time.Now().Before(pending.Due) {
		// Read before the due time, the arm subject holds the one
		// re-published timer: the sweep replaced the first rather than adding
		// a second.
		assert.Equal(t, uint64(1), info.State.Subjects[arm], "one timer per rule and entity")
	}

	awaitDeadlines(t, second, deadlineFired, fired+1)
	assert.False(t, time.Now().Before(pending.Due), "the re-armed timer never fires before its due time")
	assert.Equal(t, []string{"enter", "late"}, rig.labels(id))
	rec, err := rig.states(t).Get(t.Context(), "linger", id)
	require.NoError(t, err)
	assert.Nil(t, rec.PendingDeadline, "the normal firing path cleared the pending deadline")
}

// Requirement: rule-processor/"A deadline rule that becomes live re-arms its
// pending deadlines": a re-armed timer is scheduled at its due time or one
// second from now, whichever is later. A pending pair due 100 ms ahead is
// re-armed through the publisher the sweep uses, and the schedule the server
// stored is read back.
func TestDeadlineRearmScheduleFloor(t *testing.T) {
	rig := newEntityRig(t)
	p := rig.start(t, deadlineEntityRule("linger", lingerDeadline)) // the deadline stream exists
	id := drone("d9")
	publisher := &natsDeadlines{client: rig.client, packID: testPackID,
		armed: p.metrics.deadlines.WithLabelValues(testPackID, deadlineArmed)}
	before := time.Now()
	pending := PendingDeadline{EntityRevision: 1, Due: before.Add(100 * time.Millisecond)}
	require.NoError(t, publisher.arm(t.Context(), "linger", id, pending, before.Add(time.Second)))

	arm, _, err := deadlineSubjects(testPackID, "linger", id)
	require.NoError(t, err)
	// Read well inside the second the floor guarantees, so the timer is
	// still stored on its arm subject.
	msg, err := rig.deadlineStreamHandle(t).GetLastMsgForSubject(t.Context(), arm)
	require.NoError(t, err)
	at, err := time.Parse(time.RFC3339, strings.TrimPrefix(msg.Header.Get(jetstream.ScheduleHeader), "@at "))
	require.NoError(t, err)
	assert.False(t, at.Before(before.Add(time.Second)), "scheduled at %s, sooner than a second after %s", at, before)
	firing, err := decodeDeadlineFiring(msg.Data)
	require.NoError(t, err)
	assert.True(t, firing.Due.Equal(pending.Due), "the body keeps the pending due time")
}
