package rule

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/c360studio/semengine/internal/graphreply"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/lifecycle"
)

// graphRetry sends a rule's request to graph-ingest again while graph-ingest
// does not take it (graphRequestNotTaken), so a restart of graph-ingest costs a
// rule time and not its write. The action waits where it stands in its list:
// the actions before it do not run again, and those after it run once it is
// done.
//
// One graphRetry serves all requests of a pack, and the wait is limited for
// each outage, not for each request: it ends limit after the outage's first
// refusal, and from then on every request is sent once, until graph-ingest
// replies to one. So a program without graph-ingest is held up once. The wait
// also ends once the processor stops taking input, so Stop does not wait for
// graph-ingest. Safe for concurrent use.
type graphRetry struct {
	packID string
	limit  time.Duration
	// inputStopped closes once the processor stops taking input. It is set
	// before the first request.
	inputStopped <-chan struct{}

	mu sync.Mutex
	// since is when the outage's first refusal came, or when Start gave up
	// waiting, and zero with no outage; gaveUp is set once limit has passed since
	// the first refusal.
	since  time.Time
	gaveUp bool
}

// do runs send, which makes one request, or one read and the write decided from
// it, again until graph-ingest takes it or the wait ends, and returns the last
// send's error. A nil graphRetry sends once.
func (g *graphRetry) do(ctx context.Context, send func() error) error {
	if g == nil {
		return send()
	}
	for replied := false; ; {
		err := send()
		refused, before := graphRequestNotTaken(err), replied
		var at time.Time
		if at, replied = graphreply.At(err); err == nil {
			at, replied = time.Now(), true
		}
		// A send whose read is answered and whose write is refused, time after
		// time, is one outage: its answered reads do not start the limit again.
		if replied && !(refused && before) {
			g.endOutage(at)
		}
		if !refused || !g.waitToSend(ctx, err) {
			return err
		}
	}
}

// waitToSend waits until the request refused with refusal may be sent again
// and reports true. It reports false, and the request is given up, once the
// outage's limit has passed, the processor has stopped taking input or ctx has
// ended, also when that happened during the pause.
func (g *graphRetry) waitToSend(ctx context.Context, refusal error) bool {
	if g.stopped() {
		return false
	}
	left := g.beginOutage(refusal)
	if left <= 0 {
		return false
	}
	timer := time.NewTimer(min(graphProbeInterval, left))
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-g.inputStopped:
	case <-ctx.Done():
	}
	return ctx.Err() == nil && !g.stopped() && g.remaining(refusal) > 0
}

func (g *graphRetry) stopped() bool {
	select {
	case <-g.inputStopped:
		return true
	default:
		return false
	}
}

// beginOutage begins the outage at its first refusal, logging it once, and
// returns what is left of its limit.
func (g *graphRetry) beginOutage(refusal error) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.since.IsZero() {
		g.since = time.Now()
		slog.Default().Warn("rule processor: graph-ingest does not take the rules' requests; they wait and are sent again",
			slog.String("pack_id", g.packID), slog.Duration("limit", g.limit), slog.Any("error", refusal))
	}
	return g.remainingLocked(refusal)
}

// remaining returns what is left of the outage's limit: all of it when another
// request's reply has ended the outage.
func (g *graphRetry) remaining(refusal error) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.remainingLocked(refusal)
}

// remainingLocked is remaining for a caller that holds mu. It gives up, logging
// it once, when the limit has passed.
func (g *graphRetry) remainingLocked(refusal error) time.Duration {
	if g.gaveUp {
		return 0
	}
	if g.since.IsZero() {
		return g.limit
	}
	left := g.limit - time.Since(g.since)
	if left <= 0 {
		g.gaveUp = true
		slog.Default().Warn("rule processor: graph-ingest still does not take the rules' requests; until it answers one, "+
			"each graph write of a rule is sent once, and is lost when it fails",
			slog.String("pack_id", g.packID), slog.Duration("limit", g.limit), slog.Any("error", refusal))
	}
	return left
}

// endOutage ends the outage because graph-ingest replied at replied. A reply
// from before the outage's first refusal ends nothing: its request can fail
// long after it, when graph-ingest went away in between.
func (g *graphRetry) endOutage(replied time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !replied.Before(g.since) {
		g.since, g.gaveUp = time.Time{}, false
	}
}

// giveUp has every request sent once until graph-ingest replies to one: Start
// has waited the limit already.
func (g *graphRetry) giveUp() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.since, g.gaveUp = time.Now(), true
}

// graphRequestNotTaken reports whether err proves that graph-ingest did nothing
// for a request: it was not sent, nothing was subscribed to take it, or
// graph-ingest refused it because its start had not completed. A request that
// got no reply may have been carried out, so it is not one of these.
func graphRequestNotTaken(err error) bool {
	return natsclient.IsNoResponders(err) || errors.Is(err, natsclient.ErrNotConnected) ||
		errors.Is(err, errs.ErrNotStarted)
}

// retryingLifecycle makes the calls of a lifecycle manager that read or write
// the graph through retry, each as one call.
type retryingLifecycle struct {
	LifecycleManager
	retry *graphRetry
}

func (l retryingLifecycle) LookupByEntityID(ctx context.Context, entityID string) (p lifecycle.Participant, err error) {
	err = l.retry.do(ctx, func() error {
		p, err = l.LifecycleManager.LookupByEntityID(ctx, entityID)
		return err
	})
	return p, err
}

func (l retryingLifecycle) TransitionWith(ctx context.Context, workflow, entityID, newPhase string,
	source lifecycle.TransitionSource, note string, mutator func(lifecycle.Participant) error,
) error {
	return l.retry.do(ctx, func() error {
		return l.LifecycleManager.TransitionWith(ctx, workflow, entityID, newPhase, source, note, mutator)
	})
}

func (l retryingLifecycle) Complete(ctx context.Context, workflow, entityID string) error {
	return l.retry.do(ctx, func() error { return l.LifecycleManager.Complete(ctx, workflow, entityID) })
}

func (l retryingLifecycle) Fail(ctx context.Context, workflow, entityID, reason string) error {
	return l.retry.do(ctx, func() error { return l.LifecycleManager.Fail(ctx, workflow, entityID, reason) })
}
