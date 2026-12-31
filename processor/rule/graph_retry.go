package rule

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/lifecycle"
	semtypes "github.com/c360studio/semengine/pkg/types"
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
	// since is when the outage's first refusal came, zero with no outage;
	// gaveUp is set once limit has passed since then.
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
	for waited := false; ; waited = true {
		err := send()
		if !graphRequestNotTaken(err) {
			if graphReplied(err, waited) {
				g.endOutage()
			}
			return err
		}
		if !g.mayWait(err) || !g.pause(ctx) {
			return err
		}
	}
}

// mayWait reports whether the request refused with refusal may be sent again.
// It begins the outage at its first refusal and gives up once limit has passed,
// logging each once.
func (g *graphRetry) mayWait(refusal error) bool {
	select {
	case <-g.inputStopped:
		return false
	default:
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case g.gaveUp:
		return false
	case g.since.IsZero():
		g.since = time.Now()
		slog.Default().Warn("rule processor: graph-ingest does not take the rules' requests; they wait and are sent again",
			slog.String("pack_id", g.packID), slog.Duration("limit", g.limit), slog.Any("error", refusal))
	case time.Since(g.since) >= g.limit:
		g.gaveUp = true
		slog.Default().Warn("rule processor: graph-ingest still does not take the rules' requests; until it answers one, "+
			"each graph write of a rule is sent once, and is lost when it fails",
			slog.String("pack_id", g.packID), slog.Duration("limit", g.limit), slog.Any("error", refusal))
		return false
	}
	return true
}

// pause waits until the next send and reports true, or reports false as soon
// as the processor has stopped taking input or ctx has ended.
func (g *graphRetry) pause(ctx context.Context) bool {
	timer := time.NewTimer(graphProbeInterval)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-g.inputStopped:
		return false
	case <-ctx.Done():
		return false
	}
}

func (g *graphRetry) endOutage() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.since, g.gaveUp = time.Time{}, false
}

// giveUp has every request sent once until graph-ingest replies to one: Start
// has waited the limit already.
func (g *graphRetry) giveUp() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.gaveUp = true
}

// graphRequestNotTaken reports whether err proves that graph-ingest did nothing
// for a request: it was not sent, nothing was subscribed to take it, or
// graph-ingest refused it because its start had not completed. A request that
// got no reply may have been carried out, so it is not one of these.
func graphRequestNotTaken(err error) bool {
	return natsclient.IsNoResponders(err) || errors.Is(err, natsclient.ErrNotConnected) ||
		errors.Is(err, errs.ErrNotStarted)
}

// graphReplied reports whether err, the outcome of a request that was not
// refused as graphRequestNotTaken says, shows that graph-ingest replied. No
// error does, and a refusal with a code only graph-ingest gives. Any other
// refusal may have been made in this process, before anything was sent, unless
// the request waited: then it was sent before, and only a missing reply is no
// reply.
func graphReplied(err error, waited bool) bool {
	if err == nil {
		return true
	}
	if waited {
		return !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) && !errors.Is(err, nats.ErrTimeout)
	}
	var refusal *errs.ClassifiedError
	if !errors.As(err, &refusal) {
		return false
	}
	switch refusal.Code {
	case graph.ErrorCodeEntityNotFound, graph.ErrorCodeRevisionMismatch, graph.ErrorCodeInternal,
		graph.ErrorCodeGraphStateResetRequired, semtypes.ErrorCodeEntityIDAuthorityInvalid:
		return true
	}
	return false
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
