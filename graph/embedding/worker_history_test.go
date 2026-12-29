package embedding

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/nats-io/nats.go/jetstream"
	"pgregory.net/rapid"
)

var waitingEntities = []string{
	"acme.ops.robotics.gcs.drone.h0", "acme.ops.robotics.gcs.drone.h1", "acme.ops.robotics.gcs.drone.h2",
}

// waitingStep is one step of a history of waiting records.
//
//   - write: hop 1 writes entity's pending record, at a new source revision, or at the last one
//     when again is set and there is one;
//   - deliver: the oldest write not yet delivered reaches the Worker, as a watch delivers it: a
//     write that was replaced or removed before its delivery is never delivered;
//   - remove: hop 1 removes entity's record. The removal covers the record's source revision, or
//     only those below it when partly is set, as a delete does that hop 1 handles after it
//     already read the re-creation;
//   - answer: one of the embedder calls in progress is answered, with a vector or, when fails is
//     set, an error.
type waitingStep struct {
	op     string
	entity int
	again  bool
	partly bool
	fails  bool
	call   int
}

// steppedKV is a memKV whose one watch delivers a write only when the history says so.
type steppedKV struct {
	*memKV
	mu          sync.Mutex
	undelivered []jetstream.KeyValueEntry
	updates     chan jetstream.KeyValueEntry
}

func (k *steppedKV) Watch(context.Context, string, ...jetstream.WatchOpt) (jetstream.KeyWatcher, error) {
	k.updates <- nil // an empty initial snapshot
	return &memWatcher{updates: k.updates}, nil
}

// wrote queues key's current value for delivery in place of any earlier write of it, which the
// bucket no longer holds.
func (k *steppedKV) wrote(ctx context.Context, key string, rev uint64, err error) (uint64, error) {
	if err != nil {
		return rev, err
	}
	entry, err := k.memKV.Get(ctx, key)
	if err != nil {
		return rev, err
	}
	k.drop(key)
	k.mu.Lock()
	k.undelivered = append(k.undelivered, entry)
	k.mu.Unlock()
	return rev, nil
}

func (k *steppedKV) drop(key string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.undelivered = slices.DeleteFunc(k.undelivered, func(e jetstream.KeyValueEntry) bool { return e.Key() == key })
}

// deliver hands the oldest undelivered write to the Worker, or reports that there is none.
func (k *steppedKV) deliver() (jetstream.KeyValueEntry, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.undelivered) == 0 {
		return nil, false
	}
	entry := k.undelivered[0]
	k.updates <- entry
	k.undelivered = k.undelivered[1:]
	return entry, true
}

func (k *steppedKV) Put(ctx context.Context, key string, value []byte) (uint64, error) {
	rev, err := k.memKV.Put(ctx, key, value)
	return k.wrote(ctx, key, rev, err)
}

func (k *steppedKV) Create(ctx context.Context, key string, value []byte, opts ...jetstream.KVCreateOpt) (uint64, error) {
	rev, err := k.memKV.Create(ctx, key, value, opts...)
	return k.wrote(ctx, key, rev, err)
}

func (k *steppedKV) Update(ctx context.Context, key string, value []byte, revision uint64) (uint64, error) {
	rev, err := k.memKV.Update(ctx, key, value, revision)
	return k.wrote(ctx, key, rev, err)
}

func (k *steppedKV) Delete(ctx context.Context, key string, opts ...jetstream.KVDeleteOpt) error {
	k.drop(key)
	return k.memKV.Delete(ctx, key, opts...)
}

// waitingText is the text of an entity's record: the entity, the source revision and the number
// of the write, which tells two writes at one source revision apart.
const waitingText = "entity %d at %d, write %d"

// embedCall is one embedder call in progress.
type embedCall struct {
	entity int
	source uint64
	write  int
	answer chan error
}

// steppedEmbedder holds every call until the history answers it. Its width is unresolved, so no
// dedup key exists and every text embedded is a call.
type steppedEmbedder struct {
	stubEmbedder
	mu    sync.Mutex
	calls []*embedCall // in progress, oldest first
	begun []*embedCall // begun since the last check
}

func newSteppedEmbedder() *steppedEmbedder {
	e := &steppedEmbedder{}
	e.stubEmbedder = stubEmbedder{model: "m", generate: func(texts []string) ([][]float32, error) {
		c := &embedCall{answer: make(chan error)}
		if _, err := fmt.Sscanf(texts[0], waitingText, &c.entity, &c.source, &c.write); err != nil {
			return nil, err
		}
		e.mu.Lock()
		e.calls, e.begun = append(e.calls, c), append(e.begun, c)
		e.mu.Unlock()
		if err := <-c.answer; err != nil {
			return nil, err
		}
		return [][]float32{{float32(c.entity), float32(c.source)}}, nil
	}}
	return e
}

// take removes and returns call i modulo the calls in progress, or nil when there is none.
func (e *steppedEmbedder) take(i int) *embedCall {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.calls) == 0 {
		return nil
	}
	i %= len(e.calls)
	c := e.calls[i]
	e.calls = slices.Delete(e.calls, i, i+1)
	return c
}

func (e *steppedEmbedder) takeBegun() []*embedCall {
	e.mu.Lock()
	defer e.mu.Unlock()
	begun := e.begun
	e.begun = nil
	return begun
}

// waitingModel is what the reference model knows of one entity: the record the bucket holds, its
// last source revision, the number of its last write and whether that write was delivered, and the
// highest source revision readiness still waits for (0 for none).
type waitingModel struct {
	write     int
	delivered bool
	present   bool
	status    Status
	source    uint64
	owed      uint64
}

// waitingHistory runs steps against a Worker and the model.
type waitingHistory struct {
	ctx      context.Context
	kv       *steppedKV
	s        *Storage
	embedder *steppedEmbedder
	log      *terminalLog
	model    []waitingModel
	source   uint64 // the last source revision given out
	reported int    // the callbacks already checked
}

// step runs one step, lets the Worker do all it can, and checks what it did.
func (h *waitingHistory) step(o waitingStep) error {
	m, id := &h.model[o.entity], waitingEntities[o.entity]
	var want []terminalEvent
	switch o.op {
	case "write":
		if !o.again || m.source == 0 {
			h.source++
			m.source = h.source
		}
		if err := pendingText(h.ctx, h.s, id, "", fmt.Sprintf(waitingText, o.entity, m.source, m.write+1), m.source); err != nil {
			return err
		}
		m.write++
		m.present, m.delivered, m.status, m.owed = true, false, StatusPending, m.source
	case "deliver":
		if entry, ok := h.kv.deliver(); ok {
			i := slices.Index(waitingEntities, entry.Key())
			// The bucket's last write only: a replaced one is never delivered. The Worker's own
			// writes come through the watch too and are not work.
			h.model[i].delivered = h.model[i].delivered || h.model[i].status == StatusPending
		}
	case "remove":
		if err := h.s.DeleteEmbedding(h.ctx, id); err != nil {
			return err
		}
		m.present = false
		if !o.partly {
			m.owed = 0
		}
	case "answer":
		c := h.embedder.take(o.call)
		if c == nil {
			return nil
		}
		m, id = &h.model[c.entity], waitingEntities[c.entity]
		stands := m.present && m.source == c.source
		e := terminalEvent{entityID: id, revision: c.source}
		var answer error
		switch {
		case o.fails:
			answer = errors.New("embedder exploded")
			e.outcome = OutcomeSkipped // nothing to mark failed: the record is gone or newer
			if stands {
				m.status, e.outcome, e.reason = StatusFailed, OutcomeFailed, failReasonEmbedderError
			}
		case stands:
			m.status, e.outcome = StatusGenerated, OutcomeGenerated
		default:
			e.outcome = OutcomeDeleted
		}
		if m.owed <= c.source {
			m.owed = 0
		}
		want = append(want, e)
		c.answer <- answer
	}
	synctest.Wait()

	// An outcome is reported for an answered call and for nothing else.
	all := h.log.all()
	if got := all[h.reported:]; !slices.Equal(got, want) {
		return fmt.Errorf("callbacks %v, want %v", got, want)
	}
	h.reported = len(all)
	// A call begins only for the write the bucket holds and still has to embed, and only once that
	// write was delivered. A failed record is the exception: an older waiting record tries it again.
	for _, c := range h.embedder.takeBegun() {
		m := h.model[c.entity]
		if !m.present || m.write != c.write || m.status == StatusGenerated || (m.status == StatusPending && !m.delivered) {
			return fmt.Errorf("embedding began for write %d of entity %d; the model has %+v", c.write, c.entity, m)
		}
	}
	return nil
}

// finish lets hop 1 do what it still owes, a re-creation it had not written and a retry of a
// failure, then delivers and answers until nothing is left, and checks what is stored.
func (h *waitingHistory) finish() error {
	for i, m := range h.model {
		if (!m.present && m.owed > 0) || (m.present && m.status == StatusFailed) {
			if err := h.step(waitingStep{op: "write", entity: i, again: true}); err != nil {
				return err
			}
		}
	}
	for {
		h.kv.mu.Lock()
		deliveries := len(h.kv.undelivered)
		h.kv.mu.Unlock()
		h.embedder.mu.Lock()
		calls := len(h.embedder.calls)
		h.embedder.mu.Unlock()
		op := "deliver"
		switch {
		case deliveries == 0 && calls == 0:
			return h.checkStored()
		case deliveries == 0:
			op = "answer"
		}
		if err := h.step(waitingStep{op: op}); err != nil {
			return fmt.Errorf("while finishing: %w", err)
		}
	}
}

func (h *waitingHistory) checkStored() error {
	for i, m := range h.model {
		rec, err := h.s.GetEmbedding(h.ctx, waitingEntities[i])
		switch {
		case err != nil:
			return err
		case m.owed != 0:
			return fmt.Errorf("entity %d: no outcome ever covered source revision %d", i, m.owed)
		case !m.present && rec != nil:
			return fmt.Errorf("entity %d is stored as %+v; want no record", i, rec)
		case m.present && (rec == nil || rec.Status != StatusGenerated || rec.SourceRevision != m.source ||
			!slices.Equal(rec.Vector, []float32{float32(i), float32(m.source)})):
			return fmt.Errorf("entity %d is stored as %+v; want the vector of source revision %d", i, rec, m.source)
		}
	}
	return nil
}

// runWaitingHistory runs steps in the caller's bubble and returns the first disagreement with
// the model, naming its step.
func runWaitingHistory(t *testing.T, steps []waitingStep) (failure error) {
	h := &waitingHistory{
		ctx:      t.Context(),
		kv:       &steppedKV{memKV: newMemKV(), updates: make(chan jetstream.KeyValueEntry, 1)},
		embedder: newSteppedEmbedder(),
		log:      &terminalLog{},
		model:    make([]waitingModel, len(waitingEntities)),
	}
	h.s = newTestStorage(t, h.kv, newMemKV())
	stop := runWorker(t, NewWorker(h.s, h.embedder, discardLogger()).WithWorkers(2).WithOnTerminal(h.log.callback))
	defer func() {
		// After a failure calls can still be held; Run joins them.
		for c := h.embedder.take(0); c != nil; c = h.embedder.take(0) {
			close(c.answer)
			synctest.Wait()
		}
		if err := stop(); !errors.Is(err, context.Canceled) && failure == nil {
			failure = fmt.Errorf("Run returned %v; want context.Canceled", err)
		}
	}()
	synctest.Wait()
	for i, o := range steps {
		if err := h.step(o); err != nil {
			return fmt.Errorf("step %d %+v: %w", i, o, err)
		}
	}
	return h.finish()
}

// TestWaitingRecordsHistoryMatchesModel: histories of writes, deliveries, removals and embedder
// answers over three entities and two lanes, with a reference model checked after every step:
//
//   - every callback answers an embedder call that had begun, at that call's source revision, so
//     a record removed or replaced before its turn reports nothing;
//   - a call begins only for the write the bucket holds then, never for a generated record, and
//     for a pending one only after its own delivery;
//   - at the end each record left holds the vector of its last text, and every source revision
//     that a removal did not cover has been covered by an outcome.
//
// The named histories reach each case; the generated ones then explore orders against the same
// model. Each runs in its own synctest bubble (Rapid calls t.Deadline, which a bubble refuses).
// Not covered here: a stop with records waiting, and a failed read, which have their own tests.
func TestWaitingRecordsHistoryMatchesModel(t *testing.T) {
	write := func(e int) waitingStep { return waitingStep{op: "write", entity: e} }
	again := func(e int) waitingStep { return waitingStep{op: "write", entity: e, again: true} }
	remove := func(e int, partly bool) waitingStep { return waitingStep{op: "remove", entity: e, partly: partly} }
	deliver, answer := waitingStep{op: "deliver"}, waitingStep{op: "answer"}
	fail := waitingStep{op: "answer", fails: true}
	// One entity's records share a lane, so its second one waits while the first is embedded.
	for _, w := range []struct {
		name  string
		steps []waitingStep
	}{
		{"replaced while waiting", []waitingStep{write(0), deliver, write(0), deliver, write(0), deliver, answer, answer}},
		{"replaced while waiting, before the replacement's delivery", []waitingStep{write(0), deliver, write(0), deliver, write(0), answer, answer}},
		{"removed while waiting", []waitingStep{write(0), deliver, write(0), deliver, remove(0, false), answer}},
		{"removed and created again while waiting", []waitingStep{write(0), deliver, write(0), deliver, remove(0, true), answer, again(0), deliver, answer}},
		{"removed before its delivery", []waitingStep{write(0), remove(0, false), deliver}},
		{"written again after a failure", []waitingStep{write(0), deliver, again(0), deliver, fail, answer}},
		{"written again before the vector is stored", []waitingStep{write(0), deliver, again(0), deliver, answer}},
	} {
		t.Run(w.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				if err := runWaitingHistory(t, w.steps); err != nil {
					t.Fatal(err)
				}
			})
		})
	}

	t.Run("generated", func(t *testing.T) {
		gen := rapid.Custom(func(rt *rapid.T) waitingStep {
			// Weighted so records wait: deliveries and writes come more often than answers.
			o := waitingStep{op: rapid.SampledFrom([]string{"write", "write", "write", "deliver", "deliver", "deliver",
				"deliver", "remove", "answer", "answer"}).Draw(rt, "op"), entity: rapid.IntRange(0, len(waitingEntities)-1).Draw(rt, "entity")}
			switch o.op {
			case "write":
				o.again = rapid.Bool().Draw(rt, "again")
			case "remove":
				o.partly = rapid.Bool().Draw(rt, "partly")
			case "answer":
				o.fails = rapid.IntRange(0, 3).Draw(rt, "fails") == 0
				o.call = rapid.IntRange(0, 1).Draw(rt, "call")
			}
			return o
		})
		var histories, steps int
		rapid.Check(t, func(rt *rapid.T) {
			history := rapid.SliceOfN(gen, 1, 60).Draw(rt, "history")
			var failure error
			synctest.Test(t, func(bt *testing.T) { failure = runWaitingHistory(bt, history) })
			if failure != nil {
				rt.Fatal(failure)
			}
			histories, steps = histories+1, steps+len(history)
		})
		t.Logf("histories %d, steps %d, each checked", histories, steps)
	})
}
