package model

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
)

// stubWatcher implements model.Watcher by feeding registries from a
// pre-populated channel. Used to drive Watch without a real KV+config
// stack.
type stubWatcher struct {
	ch     chan *Registry
	called bool
}

func newStubWatcher() *stubWatcher {
	return &stubWatcher{ch: make(chan *Registry, 4)}
}

func (s *stubWatcher) WatchModelRegistry() <-chan *Registry {
	s.called = true
	return s.ch
}

// startWatch runs Watch on a goroutine the test owns and returns the channel
// its result arrives on; receiving from it is the join.
func startWatch(ctx context.Context, w Watcher, apply func(*Registry)) <-chan error {
	result := make(chan error, 1)
	go func() { result <- Watch(ctx, w, apply) }()
	return result
}

// Watch refuses each missing argument with an error naming it, before it asks
// the watcher for its channel.
func TestWatch_RefusesNilArguments(t *testing.T) {
	var nilCtx context.Context
	apply := func(*Registry) {}
	cases := []struct {
		name    string
		ctx     context.Context
		watcher *stubWatcher
		apply   func(*Registry)
		want    string
	}{
		{"nil context", nilCtx, newStubWatcher(), apply, "nil context"},
		{"nil watcher", t.Context(), nil, apply, "nil watcher"},
		{"nil apply", t.Context(), newStubWatcher(), nil, "nil apply"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var w Watcher
			if c.watcher != nil {
				w = c.watcher
			}
			err := Watch(c.ctx, w, c.apply)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Watch error = %v, want one naming %q", err, c.want)
			}
			if c.watcher != nil && c.watcher.called {
				t.Fatal("Watch asked the watcher for its channel before refusing")
			}
		})
	}
}

// Watch forwards every registry value to apply in order, and returns nil once
// the watcher's channel closes.
func TestWatch_DeliversAllRegistriesThenReturnsOnClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newStubWatcher()
		regA := &Registry{Endpoints: map[string]*EndpointConfig{"a": {Model: "a"}}}
		regB := &Registry{Endpoints: map[string]*EndpointConfig{"b": {Model: "b"}}}
		w.ch <- regA
		w.ch <- nil
		w.ch <- regB
		close(w.ch)

		var seen []*Registry
		result := startWatch(t.Context(), w, func(r *Registry) { seen = append(seen, r) })

		// Receiving the result orders the read of seen after every apply call.
		if err := <-result; err != nil {
			t.Fatalf("Watch returned %v after the channel closed, want nil", err)
		}
		want := []*Registry{regA, nil, regB}
		if len(seen) != len(want) {
			t.Fatalf("apply saw %d registries, want %d", len(seen), len(want))
		}
		for i := range want {
			if seen[i] != want[i] {
				t.Errorf("seen[%d] = %p, want %p", i, seen[i], want[i])
			}
		}
	})
}

// Ending the context ends Watch with the context's error, even when no update
// arrives.
func TestWatch_ReturnsContextErrorWhenCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		result := startWatch(ctx, newStubWatcher(), func(*Registry) {})

		synctest.Wait()
		select {
		case err := <-result:
			t.Fatalf("Watch returned %v before its context ended", err)
		default:
		}

		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("Watch returned %v, want context.Canceled", err)
		}
	})
}

// shutdownOrderings is how many times each shutdown test repeats its ordering.
// When the context has ended and the channel is ready too, select picks either
// arm at random, so a Watch that trusted the arm it was given would pass one
// run half the time; it passes all of these with odds of 2^-200.
const shutdownOrderings = 200

// A caller cancels its watch, and the config manager then closes the channel,
// both while apply is still running. Cancellation came first, so Watch reports
// it, not a clean close.
func TestWatch_CancelBeforeCloseReturnsContextError(t *testing.T) {
	for range shutdownOrderings {
		synctest.Test(t, func(t *testing.T) {
			w := newStubWatcher()
			ctx, cancel := context.WithCancel(t.Context())
			w.ch <- &Registry{}
			result := startWatch(ctx, w, func(*Registry) {
				cancel()
				close(w.ch)
			})
			if err := <-result; !errors.Is(err, context.Canceled) {
				t.Fatalf("Watch returned %v after cancel then close, want context.Canceled", err)
			}
		})
	}
}

// As above, with a second update already queued when the channel closes:
// Watch applies nothing it receives after its context ended.
func TestWatch_CancelledWatchAppliesNoQueuedUpdate(t *testing.T) {
	for range shutdownOrderings {
		synctest.Test(t, func(t *testing.T) {
			w := newStubWatcher()
			ctx, cancel := context.WithCancel(t.Context())
			first, queued := &Registry{}, &Registry{}
			w.ch <- first
			var seen []*Registry
			result := startWatch(ctx, w, func(r *Registry) {
				seen = append(seen, r)
				if r == first {
					cancel()
					w.ch <- queued
					close(w.ch)
				}
			})
			// Receiving the result orders the read of seen after every apply call.
			if err := <-result; !errors.Is(err, context.Canceled) {
				t.Errorf("Watch returned %v, want context.Canceled", err)
			}
			if len(seen) != 1 {
				t.Errorf("apply ran %d times, want once: the queued update arrived after cancel", len(seen))
			}
		})
	}
}

// Compile-time assertion that the public Watcher interface still
// matches what config.Manager.WatchModelRegistry returns. Catches
// drift between the two packages.
var _ Watcher = (*stubWatcher)(nil)
