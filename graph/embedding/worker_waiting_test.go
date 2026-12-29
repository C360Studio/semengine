package embedding

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/natsclient"
)

const (
	blockerID = "acme.ops.robotics.gcs.drone.blocker"
	waitingID = "acme.ops.robotics.gcs.drone.waiting"
)

// heldEmbedder embeds every text as {1, 2, 3} and keeps the texts it was given. A call for the
// text "blocker" waits until release is closed.
type heldEmbedder struct {
	stubEmbedder
	release chan struct{}

	mu    sync.Mutex
	texts []string
}

func newHeldEmbedder() *heldEmbedder {
	e := &heldEmbedder{release: make(chan struct{})}
	e.stubEmbedder = stubEmbedder{model: "m", dimensions: 3, generate: func(texts []string) ([][]float32, error) {
		e.mu.Lock()
		e.texts = append(e.texts, texts...)
		e.mu.Unlock()
		if texts[0] == "blocker" {
			<-e.release
		}
		return [][]float32{{1, 2, 3}}, nil
	}}
	return e
}

func (e *heldEmbedder) embedded() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.texts)
}

// eventsOf returns the terminal callbacks for id, in order.
func eventsOf(log *terminalLog, id string) []terminalEvent {
	return slices.DeleteFunc(log.all(), func(e terminalEvent) bool { return e.entityID != id })
}

// TestWorkerReadsWatchWhileEmbedderIsHeld: with every embedder call held, the Worker takes every
// update from its watch, though more records are pending than the lanes, their queues and the
// watch's channel hold together; once the calls are released every record is generated. The
// writes run on their own goroutine, because on a Worker that stops reading they block on the
// full channel.
func TestWorkerReadsWatchWhileEmbedderIsHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		kv := newWatchKV()
		s := newTestStorage(t, kv, newMemKV())
		release := make(chan struct{})
		embedder := &stubEmbedder{model: "m", dimensions: 3, generate: func([]string) ([][]float32, error) {
			<-release
			return [][]float32{{1, 2, 3}}, nil
		}}
		stop := runWorker(t, NewWorker(s, embedder, discardLogger()).WithWorkers(2))
		synctest.Wait() // Run is reading its watch
		watch := kv.watchers[0]

		n := 2 + workerQueueCapacity + cap(watch.updates) + 100
		ids := make([]string, n)
		var written atomic.Int64
		wrote := make(chan error, 1)
		go func() {
			for i := range ids {
				ids[i] = fmt.Sprintf("acme.ops.robotics.gcs.drone.n%d", i)
				if err := pendingText(t.Context(), s, ids[i], "", ids[i], uint64(i+1)); err != nil {
					wrote <- err
					return
				}
				written.Add(1)
			}
			wrote <- nil
		}()
		synctest.Wait() // all that can run while the embedder is held has run
		if got, left := written.Load(), len(watch.updates); got != int64(n) || left != 0 {
			t.Errorf("with the embedder held, %d of %d writes were delivered and %d updates are unread; want all and none", got, n, left)
		}

		close(release)
		if err := <-wrote; err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		stopWorker(t, stop)
		for _, id := range ids {
			if rec, err := s.GetEmbedding(t.Context(), id); err != nil || rec == nil || rec.Status != StatusGenerated {
				t.Fatalf("record of %s = %+v, %v; want generated", id, rec, err)
			}
		}
	})
}

// TestRecordWrittenAgainWhileWaitingEmbedsOnce: an entity written three times while its record
// waits is embedded once, from the last text, and reports once, at the last source revision;
// whether it waits on the lane's own queue or, with that queue full, in the waiting set.
func TestRecordWrittenAgainWhileWaitingEmbedsOnce(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fillers int
	}{{"queued on the lane", 0}, {"in the waiting set", workerQueueCapacity + 10}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				kv := newWatchKV()
				s := newTestStorage(t, kv, newMemKV())
				embedder := newHeldEmbedder()
				log := &terminalLog{}
				stop := runWorker(t, NewWorker(s, embedder, discardLogger()).WithWorkers(1).WithOnTerminal(log.callback))
				synctest.Wait() // Run is reading its watch, so records arrive in the order written
				write := func(id, text string, rev uint64) {
					t.Helper()
					if err := pendingText(t.Context(), s, id, "", text, rev); err != nil {
						t.Fatal(err)
					}
					synctest.Wait() // the Worker has taken the delivery
				}
				write(blockerID, "blocker", 1)
				for i := range tc.fillers {
					write(fmt.Sprintf("acme.ops.robotics.gcs.drone.f%d", i), fmt.Sprintf("filler %d", i), 2)
				}
				for rev := uint64(10); rev < 13; rev++ {
					write(waitingID, fmt.Sprintf("text %d", rev), rev)
				}
				close(embedder.release)
				synctest.Wait()
				stopWorker(t, stop)

				texts := slices.DeleteFunc(embedder.embedded(), func(s string) bool { return !strings.HasPrefix(s, "text ") })
				if !slices.Equal(texts, []string{"text 12"}) {
					t.Errorf("embedded %q for the entity; want only its last text", texts)
				}
				if got, want := eventsOf(log, waitingID), []terminalEvent{{waitingID, 12, OutcomeGenerated, ""}}; !slices.Equal(got, want) {
					t.Errorf("terminal callbacks = %v; want %v", got, want)
				}
			})
		})
	}
}

// TestStopLeavesWaitingRecordsPending: when Run's context ends, a record whose processing has not
// begun, in the waiting set or on the lane's queue, stays pending with no outcome, no embedder
// call and no error logged, and the next Run embeds it. The lane is held in the blocker's
// terminal callback, after its store write, so nothing is in progress at the stop.
func TestStopLeavesWaitingRecordsPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const n = workerQueueCapacity + 50 // some on the queue, some in the set
		kv := newWatchKV()
		s := newTestStorage(t, kv, newMemKV())
		var calls atomic.Int64
		embedder := &stubEmbedder{model: "m", dimensions: 3, generate: func([]string) ([][]float32, error) {
			calls.Add(1)
			return [][]float32{{1, 2, 3}}, nil
		}}
		log := &terminalLog{}
		logs := &logRecorder{min: slog.LevelWarn}
		release := make(chan struct{})
		w := NewWorker(s, embedder, slog.New(logs)).WithWorkers(1).
			WithOnTerminal(func(ctx context.Context, id string, rev uint64, outcome TerminalOutcome, reason string) {
				log.callback(ctx, id, rev, outcome, reason)
				if id == blockerID {
					<-release
				}
			})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- w.Run(ctx) }()
		synctest.Wait() // Run is reading its watch, so records arrive in the order written

		ids := make([]string, n)
		if err := pendingText(t.Context(), s, blockerID, "", "blocker", 1); err != nil {
			t.Fatal(err)
		}
		for i := range ids {
			ids[i] = fmt.Sprintf("acme.ops.robotics.gcs.drone.w%d", i)
			if err := pendingText(t.Context(), s, ids[i], "", ids[i], 2); err != nil {
				t.Fatal(err)
			}
		}
		synctest.Wait() // every record waits behind the blocker
		cancel()
		synctest.Wait() // Run has begun its stop
		close(release)
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("Run returned %v; want context.Canceled", err)
		}

		if got, want := log.all(), []terminalEvent{{blockerID, 1, OutcomeGenerated, ""}}; !slices.Equal(got, want) {
			t.Errorf("terminal callbacks = %v; want only the blocker's", got)
		}
		if got := calls.Load(); got != 1 {
			t.Errorf("the embedder was called %d times; want only for the blocker", got)
		}
		if msgs := logs.messages(); len(msgs) != 0 {
			t.Errorf("the stop logged %d warnings or errors, the first %q; want none", len(msgs), msgs[0])
		}
		for _, id := range ids {
			if rec, err := s.GetEmbedding(t.Context(), id); err != nil || rec == nil || rec.Status != StatusPending {
				t.Fatalf("record of %s = %+v, %v; want still pending", id, rec, err)
			}
		}

		stop := runWorker(t, w)
		synctest.Wait()
		stopWorker(t, stop)
		for _, id := range ids {
			if rec, err := s.GetEmbedding(t.Context(), id); err != nil || rec == nil || rec.Status != StatusGenerated {
				t.Fatalf("record of %s after the next Run = %+v, %v; want generated", id, rec, err)
			}
		}
	})
}

// TestRecordChangedWhileWaiting: a lane acts on what the bucket holds when the record's turn
// comes. The record is written at source revision 5 and queued behind a held embedder call, then
// changed; the outcomes and texts are those the change allows, and nothing reports revision 5
// for a record that is gone or was already generated.
func TestRecordChangedWhileWaiting(t *testing.T) {
	embedded := func(rev uint64) []terminalEvent {
		return []terminalEvent{{waitingID, rev, OutcomeGenerated, ""}}
	}
	for _, tc := range []struct {
		name   string
		change func(ctx context.Context, s *Storage, kv *watchKV) error
		texts  []string
		events []terminalEvent
	}{
		{"unchanged", func(context.Context, *Storage, *watchKV) error { return nil }, []string{"first"}, embedded(5)},
		{"replaced by a pending record", func(ctx context.Context, s *Storage, _ *watchKV) error {
			return pendingText(ctx, s, waitingID, "", "second", 6)
		}, []string{"second"}, embedded(6)},
		{"replaced by a failed record", func(ctx context.Context, s *Storage, _ *watchKV) error {
			return s.SaveFailed(ctx, waitingID, "earlier try", failReasonTimeout, 5)
		}, []string{"first"}, embedded(5)},
		{"replaced by a generated record", func(ctx context.Context, s *Storage, _ *watchKV) error {
			return s.SaveGenerated(ctx, waitingID, []float32{1, 2, 3}, EmbedderIdentity{Model: "m", Dimensions: 3}, "h", 5)
		}, nil, nil},
		{"replaced by bytes that are no record", func(ctx context.Context, _ *Storage, kv *watchKV) error {
			_, err := kv.Put(ctx, waitingID, []byte("not json"))
			return err
		}, nil, []terminalEvent{{waitingID, ^uint64(0), OutcomeSkipped, ""}}},
		{"removed", func(ctx context.Context, s *Storage, _ *watchKV) error {
			return s.DeleteEmbedding(ctx, waitingID)
		}, nil, nil},
		{"removed and written again at the same source revision", func(ctx context.Context, s *Storage, _ *watchKV) error {
			if err := s.DeleteEmbedding(ctx, waitingID); err != nil {
				return err
			}
			return pendingText(ctx, s, waitingID, "", "first", 5)
		}, []string{"first"}, embedded(5)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				kv := newWatchKV()
				s := newTestStorage(t, kv, newMemKV())
				embedder := newHeldEmbedder()
				log := &terminalLog{}
				stop := runWorker(t, NewWorker(s, embedder, discardLogger()).WithWorkers(1).WithOnTerminal(log.callback))
				synctest.Wait() // Run is reading its watch, so records arrive in the order written
				if err := pendingText(t.Context(), s, blockerID, "", "blocker", 1); err != nil {
					t.Fatal(err)
				}
				if err := pendingText(t.Context(), s, waitingID, "", "first", 5); err != nil {
					t.Fatal(err)
				}
				synctest.Wait() // the record waits behind the blocker
				if err := tc.change(t.Context(), s, kv); err != nil {
					t.Fatal(err)
				}
				close(embedder.release)
				synctest.Wait()
				stopWorker(t, stop)

				if got := embedder.embedded()[1:]; !slices.Equal(got, tc.texts) {
					t.Errorf("embedded %q after the blocker; want %q", got, tc.texts)
				}
				if got := eventsOf(log, waitingID); !slices.Equal(got, tc.events) {
					t.Errorf("terminal callbacks = %v; want %v", got, tc.events)
				}
			})
		})
	}
}

// TestReplacedRecordIsTriedOnce: when a waiting record is replaced and the embedder then refuses
// the new text, the text is tried once and one failure is reported. A lane that acted on the
// older announcement too would try it a second time.
func TestReplacedRecordIsTriedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newTestStorage(t, newWatchKV(), newMemKV())
		release := make(chan struct{})
		var tries atomic.Int64
		embedder := &stubEmbedder{model: "m", dimensions: 3, generate: func(texts []string) ([][]float32, error) {
			if texts[0] == "blocker" {
				<-release
				return [][]float32{{1, 2, 3}}, nil
			}
			tries.Add(1)
			return nil, errors.New("embedder exploded")
		}}
		log := &terminalLog{}
		stop := runWorker(t, NewWorker(s, embedder, discardLogger()).WithWorkers(1).WithOnTerminal(log.callback))
		synctest.Wait() // Run is reading its watch, so records arrive in the order written
		for _, r := range []struct {
			id, text string
			rev      uint64
		}{{blockerID, "blocker", 1}, {waitingID, "first", 5}, {waitingID, "second", 6}} {
			if err := pendingText(t.Context(), s, r.id, "", r.text, r.rev); err != nil {
				t.Fatal(err)
			}
			synctest.Wait() // the lane or its queue has the record
		}
		close(release)
		synctest.Wait()
		stopWorker(t, stop)

		if got := tries.Load(); got != 1 {
			t.Errorf("the new text was tried %d times; want once", got)
		}
		if got, want := eventsOf(log, waitingID), []terminalEvent{{waitingID, 6, OutcomeFailed, failReasonEmbedderError}}; !slices.Equal(got, want) {
			t.Errorf("terminal callbacks = %v; want %v", got, want)
		}
	})
}

// readFaultKV is a watchKV whose next Get of waitingID, once fault is set, runs fault and returns
// its error, and whose next Update of it, once beforeUpdate is set, runs that first.
type readFaultKV struct {
	*watchKV
	fault        atomic.Pointer[func() error]
	beforeUpdate atomic.Pointer[func() error]
}

func (k *readFaultKV) Update(ctx context.Context, key string, value []byte, revision uint64) (uint64, error) {
	if key == waitingID {
		if before := k.beforeUpdate.Swap(nil); before != nil {
			if err := (*before)(); err != nil {
				return 0, err
			}
		}
	}
	return k.watchKV.Update(ctx, key, value, revision)
}

func (k *readFaultKV) Get(ctx context.Context, key string) (jetstream.KeyValueEntry, error) {
	if key == waitingID {
		if fault := k.fault.Swap(nil); fault != nil {
			return nil, (*fault)()
		}
	}
	return k.watchKV.Get(ctx, key)
}

// TestWaitingRecordReadFails: when the read of a waiting record fails, the record is marked
// failed, and the failure is reported only when it was stored. A record that is gone or newer by
// then, or a mark that cannot be written, reports nothing at the announced source revision; nor
// does a read cut short by Run's own context, which marks nothing and logs no error either.
func TestWaitingRecordReadFails(t *testing.T) {
	broken := errors.New("transport failure")
	for _, tc := range []struct {
		name   string
		during func(ctx context.Context, s *Storage, kv *readFaultKV, cancel func()) error // while the read is out
		status Status                                                                      // "" for no record
		events []terminalEvent
		quiet  bool // no error is logged
	}{
		{"the failure is stored", func(context.Context, *Storage, *readFaultKV, func()) error { return broken },
			StatusFailed, []terminalEvent{{waitingID, 5, OutcomeFailed, failReasonInternal}}, false},
		{"the record is gone", func(ctx context.Context, s *Storage, _ *readFaultKV, _ func()) error {
			return errors.Join(broken, s.DeleteEmbedding(ctx, waitingID))
		}, "", nil, false},
		{"a newer record is stored", func(ctx context.Context, s *Storage, _ *readFaultKV, _ func()) error {
			return errors.Join(broken, pendingText(ctx, s, waitingID, "", "second", 6))
		}, StatusGenerated, []terminalEvent{{waitingID, 6, OutcomeGenerated, ""}}, false},
		{"the mark cannot be written", func(_ context.Context, _ *Storage, kv *readFaultKV, _ func()) error {
			kv.failUpdates.Store(true)
			return broken
		}, StatusPending, nil, false},
		{"Run's context ends during the read", func(_ context.Context, _ *Storage, _ *readFaultKV, cancel func()) error {
			cancel()
			return broken
		}, StatusPending, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				kv := &readFaultKV{watchKV: newWatchKV()}
				// No retry of a write, so nothing sleeps and synctest.Wait orders the assertions.
				budget := func(o *natsclient.KVOptions) { o.MaxRetries = 0 }
				s := NewStorage(newTestKVStore(t, kv, budget), newTestKVStore(t, newMemKV(), budget))
				log := &terminalLog{}
				logs := &logRecorder{min: slog.LevelError}
				w := NewWorker(s, fixedEmbedder(), slog.New(logs)).WithOnTerminal(log.callback)

				if err := pendingText(t.Context(), s, waitingID, "", "first", 5); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				fault := func() error { return tc.during(t.Context(), s, kv, cancel) }
				kv.fault.Store(&fault)
				done := make(chan error, 1)
				go func() { done <- w.Run(ctx) }()
				synctest.Wait() // the read has failed and what follows from it is done
				cancel()
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Fatalf("Run returned %v; want context.Canceled", err)
				}

				if kv.fault.Load() != nil {
					t.Fatal("the Worker did not read the record")
				}
				if got := log.all(); !slices.Equal(got, tc.events) {
					t.Errorf("terminal callbacks = %v; want %v", got, tc.events)
				}
				if msgs := logs.messages(); (len(msgs) == 0) != tc.quiet {
					t.Errorf("errors logged: %q; want none: %v", msgs, tc.quiet)
				}
				rec, err := s.GetEmbedding(t.Context(), waitingID)
				if err != nil {
					t.Fatal(err)
				}
				var status Status
				if rec != nil {
					status = rec.Status
				}
				if status != tc.status {
					t.Errorf("record = %+v; want status %q", rec, tc.status)
				}
			})
		})
	}
}

// TestFailedReadLeavesReplacementToItsTurn: the failure of a waiting record's read is never
// written over a record that replaced it, whatever the replacement's source revision, also when
// the replacement arrives between the read and the write of the failure's own compare-and-set.
// The replacement is still pending when its turn comes, and the one outcome is its own.
func TestFailedReadLeavesReplacementToItsTurn(t *testing.T) {
	type turn struct {
		text   string
		status Status
		source uint64
	}
	for _, r := range []struct {
		name    string
		rewrite func(ctx context.Context, s *Storage) error
		want    turn
	}{
		{"at a lower source revision", func(ctx context.Context, s *Storage) error {
			return pendingText(ctx, s, waitingID, "", "replacement", 4)
		}, turn{"replacement", StatusPending, 4}},
		{"removed and written again at the same source revision", func(ctx context.Context, s *Storage) error {
			if err := s.DeleteEmbedding(ctx, waitingID); err != nil {
				return err
			}
			return pendingText(ctx, s, waitingID, "", "first", 5)
		}, turn{"first", StatusPending, 5}},
	} {
		for _, onRetry := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, on a retry of the write %v", r.name, onRetry), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					kv := &readFaultKV{watchKV: newWatchKV()}
					s := newTestStorage(t, kv, newMemKV())
					var turns []turn // written by the one lane, read after Run has returned
					embedder := &stubEmbedder{model: "m", dimensions: 3, generate: func(texts []string) ([][]float32, error) {
						rec, err := s.GetEmbedding(t.Context(), waitingID)
						if err != nil || rec == nil {
							return nil, fmt.Errorf("record at its turn = %+v, %w", rec, err)
						}
						turns = append(turns, turn{texts[0], rec.Status, rec.SourceRevision})
						return [][]float32{{1, 2, 3}}, nil
					}}
					log := &terminalLog{}
					generated := make(chan struct{})
					w := NewWorker(s, embedder, discardLogger()).WithWorkers(1).
						WithOnTerminal(func(ctx context.Context, id string, rev uint64, outcome TerminalOutcome, reason string) {
							log.callback(ctx, id, rev, outcome, reason)
							if outcome == OutcomeGenerated {
								close(generated)
							}
						})
					if err := pendingText(t.Context(), s, waitingID, "", "first", 5); err != nil {
						t.Fatal(err)
					}
					broken := errors.New("transport failure")
					rewrite := func() error { return r.rewrite(t.Context(), s) }
					fault := func() error { return errors.Join(broken, rewrite()) }
					if onRetry {
						fault = func() error { return broken }
						kv.beforeUpdate.Store(&rewrite)
					}
					kv.fault.Store(&fault)
					stop := runWorker(t, w)
					<-generated // blocks, so the write's retry wait passes on the bubble's clock
					synctest.Wait()
					stopWorker(t, stop)

					if kv.fault.Load() != nil || kv.beforeUpdate.Load() != nil {
						t.Fatal("the Worker did not reach the fault")
					}
					if !slices.Equal(turns, []turn{r.want}) {
						t.Errorf("turns = %+v; want one, %+v", turns, r.want)
					}
					if got, want := log.all(), []terminalEvent{{waitingID, r.want.source, OutcomeGenerated, ""}}; !slices.Equal(got, want) {
						t.Errorf("terminal callbacks = %v; want %v", got, want)
					}
				})
			})
		}
	}
}
