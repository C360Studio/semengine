package kvwatch

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// openWatcher is a jetstream.KeyWatcher whose update channel never closes: the state nats.go
// v1.55.0 leaves a watch in when its context ends between Subscribe and the install of the
// handler that closes the channel.
type openWatcher struct{ updates chan jetstream.KeyValueEntry }

func (w openWatcher) Updates() <-chan jetstream.KeyValueEntry { return w.updates }
func (w openWatcher) Stop() error                             { return nil }

// TestStopGivesUpOnADeliveryThatNeverCloses: after the caller's context ends, Stop waits for the
// watch's delivery to close for at most 5 s (the entity-state-follower spec, "The watch's delivery
// never closes"), then returns ErrDeliveryOpen. The bubble's clock advances only when every
// goroutine in it is blocked, so time.Since reads exactly how long Stop waited; with no bound the
// bubble deadlocks and the test fails.
func TestStopGivesUpOnADeliveryThatNeverCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		start := time.Now()
		err := Stop(ctx, openWatcher{updates: make(chan jetstream.KeyValueEntry)})
		if !errors.Is(err, ErrDeliveryOpen) {
			t.Fatalf("Stop = %v; want ErrDeliveryOpen", err)
		}
		if elapsed := time.Since(start); elapsed != 5*time.Second {
			t.Errorf("Stop returned after %v; want 5s", elapsed)
		}
	})
}

// stopCounter is a jetstream.KeyWatcher that counts Stop calls.
type stopCounter struct{ stops int }

func (w *stopCounter) Updates() <-chan jetstream.KeyValueEntry { return nil }
func (w *stopCounter) Stop() error                             { w.stops++; return nil }

// TestStopRefusesNilContext: a nil context is refused with an error before the watcher is touched;
// without the check Stop would call the watcher's Stop and then panic in context.WithoutCancel.
func TestStopRefusesNilContext(t *testing.T) {
	w := &stopCounter{}
	err := Stop(nil, w)
	if err == nil {
		t.Fatal("Stop(nil, w) returned nil; want an error")
	}
	if w.stops != 0 {
		t.Fatalf("watcher Stop called %d times; want 0", w.stops)
	}
}

// windowWatcher opens like a nats.go v1.55.0 watch: its update channel closes when its context
// ends, unless the context had already ended when the open returned, the window in which nats.go
// unsubscribes before the handler that closes the channel is installed.
func windowWatcher(ctx context.Context) jetstream.KeyWatcher {
	w := openWatcher{updates: make(chan jetstream.KeyValueEntry)}
	if ctx.Err() == nil {
		context.AfterFunc(ctx, func() { close(w.updates) })
	}
	return w
}

// TestOpenKeepsTheWatchOpenWhileItOpens: the caller's context ends while the watch opens, and the
// watch is still stopped at once, its channel closed, the cancellation alone reported. Opening under
// the caller's context instead leaves the channel open, and Stop waits out the 5 s budget and returns
// ErrDeliveryOpen.
func TestOpenKeepsTheWatchOpenWhileItOpens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		watcher, release, err := Open(ctx, func(watchCtx context.Context) (jetstream.KeyWatcher, error) {
			cancel()
			return windowWatcher(watchCtx), nil
		})
		if err != nil {
			t.Fatalf("Open = %v; want nil", err)
		}
		defer release()
		start := time.Now()
		if err := Stop(ctx, watcher); err != nil {
			t.Fatalf("Stop = %v; want nil", err)
		}
		if elapsed := time.Since(start); elapsed != 0 {
			t.Errorf("Stop returned after %v; want at once", elapsed)
		}
	})
}

// TestOpenEndsTheWatchWithItsContext: ending the caller's context after the open, or calling the
// returned function, ends the watch's context. A watch whose context outlived both would run until
// its connection closed.
func TestOpenEndsTheWatchWithItsContext(t *testing.T) {
	for _, end := range []string{"caller's context", "returned function"} {
		t.Run(end, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var watchCtx context.Context
			_, release, err := Open(ctx, func(c context.Context) (jetstream.KeyWatcher, error) {
				watchCtx = c
				return openWatcher{}, nil
			})
			if err != nil {
				t.Fatalf("Open = %v; want nil", err)
			}
			if err := watchCtx.Err(); err != nil {
				t.Fatalf("watch context ended at open: %v", err)
			}
			if end == "caller's context" {
				cancel()
			} else {
				release()
			}
			<-watchCtx.Done() // go test -timeout bounds a watch context that never ends
		})
	}
}

// TestOpenRefusesAnEndedContext: a nil or ended context is refused before open is called, so an
// open never starts for a caller that has already stopped.
func TestOpenRefusesAnEndedContext(t *testing.T) {
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	for name, ctx := range map[string]context.Context{"nil": nil, "ended": ended} {
		t.Run(name, func(t *testing.T) {
			opened := false
			_, _, err := Open(ctx, func(context.Context) (jetstream.KeyWatcher, error) {
				opened = true
				return openWatcher{}, nil
			})
			if err == nil {
				t.Fatal("Open returned nil; want an error")
			}
			if opened {
				t.Fatal("open was called")
			}
		})
	}
}
