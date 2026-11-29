// Package kvwatch stops a NATS KV watch and waits for its delivery to close, so a caller that
// returns after stopping its watch leaves no nats.go delivery running behind it. Each caller wraps
// Stop's error with the bucket it watches.
package kvwatch

import (
	"context"
	"errors"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// DrainBudget bounds Stop's wait for the watch's delivery to close, counted from when the watcher's
// own Stop returns, whether or not the caller's context has ended. Time in that Stop is not
// counted.
const DrainBudget = 5 * time.Second

// ErrDeliveryOpen says the watch's update channel was still open when DrainBudget ran out.
var ErrDeliveryOpen = errors.New("kvwatch: the watch's delivery did not close after Stop")

// Open opens a watch through open, under a context that ends when ctx ends but not while open
// runs, and returns the watch with the function that ends that context. At nats.go v1.55.0 a watch
// subscribes before it installs the handler that closes its update channel
// (jetstream/kv.go:1356-1368), nats.go reads that handler once, when its delivery goroutine exits
// (nats.go:3884-3889), and the subscription unsubscribes itself when its context ends (js.go:2072-2077).
// A context that ends between those steps leaves the channel open for good with no delivery
// running, and Stop then waits out DrainBudget. graphview's TestRunStoppedWhileItsWatchOpens
// reproduces that against nats.go with one yield added in the window.
//
// Because neither ctx's cancellation nor its deadline reaches open, ending ctx does not cut a slow
// open short, and Open does not bound it: open must return on its own. In a nats.go KV Watch only
// the consumer-create request has a timeout when the context has no deadline (jsm.go:1843-1847,
// 5 s by default; nats.go's setting, read at v1.55.0, not promised); a client trace's
// ResponseReceived handler then runs before Watch returns (js.go:3711-3729), unbounded. The time
// open takes is not part of Stop's DrainBudget, which counts from the watcher's own Stop. ctx's
// deadline, if it has one, ends the watch only once open has returned. Open refuses a nil context,
// and returns ctx's error without calling open when ctx has already ended. The caller calls the
// returned function once it is done with the watch, before or after Stop.
func Open(
	ctx context.Context, open func(context.Context) (jetstream.KeyWatcher, error),
) (jetstream.KeyWatcher, context.CancelFunc, error) {
	if ctx == nil {
		return nil, nil, errors.New("kvwatch: Open needs a non-nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	watchCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	watcher, err := open(watchCtx)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	release := context.AfterFunc(ctx, cancel)
	return watcher, func() { release(); cancel() }, nil
}

// Stop stops the watch and drains its updates until nats.go closes the channel, for at most
// DrainBudget after the watcher's own Stop returns; ctx's cancellation does not cut the drain
// short. Entries read here are dropped. At nats.go v1.55.0 Stop only unsubscribes: a delivery
// already blocked on the full updates buffer ends only when the buffer is read, and the channel
// closes after it, so on that path returning is a join (graph/follower's
// TestFollowerRunReturnsAndLeavesNothing drives it with a backlogged watch). The bound is for the
// paths with nothing to join, where the watch's subscription ended before WatchAll installed the
// handler that closes the channel (Open): a watch whose context ends in that window, which Open
// prevents, or whose connection closes in it, which nothing here prevents.
// TestStopGivesUpOnADeliveryThatNeverCloses drives the bound on a scripted watcher.
//
// Stop returns nil, or the watch's Stop error when it says more than that the watch was already
// gone. When the budget runs out it returns ErrDeliveryOpen, joined with the watch's Stop error if
// there was one. A nil context is refused before the watcher is touched.
func Stop(ctx context.Context, watcher jetstream.KeyWatcher) error {
	if ctx == nil {
		return errors.New("kvwatch: Stop needs a non-nil context")
	}
	stopErr := watcher.Stop()
	// Terminal cleanup, usually after the caller's context has ended, so it runs detached and bounded.
	drainCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), DrainBudget)
	defer cancel()
	updates := watcher.Updates()
	for open := true; open; {
		select {
		case _, open = <-updates:
		case <-drainCtx.Done():
			// The delivery never closed, so a Stop error cannot be read as "already gone".
			return errors.Join(ErrDeliveryOpen, stopErr)
		}
	}
	// The delivery has closed. Stop's error then says only that the watch was already gone: nats.go
	// also unsubscribes when the watch's context ends (js.go, subscribe), and can delete the
	// consumer before Stop does (seen as ErrConsumerNotFound in graph/follower's
	// TestFollowerRunReturnsAndLeavesNothing).
	if stopErr != nil && !errors.Is(stopErr, nats.ErrBadSubscription) &&
		!errors.Is(stopErr, nats.ErrConnectionClosed) && !errors.Is(stopErr, nats.ErrConsumerNotFound) {
		return stopErr
	}
	return nil
}
