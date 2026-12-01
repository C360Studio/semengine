package rule

import (
	"context"
	"log/slog"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/pkg/errs"
)

// entityInput is the processor's entity input: the follower of ENTITY_STATES
// that delivers each write of an entity to the processor and publishes the
// pack's readiness under readiness.RuleKey(pack ID).
type entityInput struct {
	// follower is set once, by openEntityInput, before its Run starts.
	follower *follower.Follower
}

// openEntityInput opens the pack's follower of ENTITY_STATES under ctx,
// waiting for the bucket within the configured startup wait. It starts
// nothing: follow runs it. A bucket still absent after the wait fails it,
// classified transient.
//
// The follower watches keys only, since an entity is read when its rules are
// evaluated, and is given no metrics registry: a readiness gauge's name is
// derived from the status key, which holds the pack ID, and one gauge with a
// pack label for every pack would change the readiness gauges of every other
// producer. The envelope on GRAPH_STATUS and Health are the pack's readiness
// signals. Failed reports nothing unresolved: no entity write is delivered
// again, so a failure is final and is counted where it happens, not held.
func (p *Processor) openEntityInput(ctx context.Context) (*entityInput, error) {
	in := &entityInput{}
	f, err := follower.Open(ctx, follower.Config{
		Client:          p.client,
		Key:             readiness.RuleKey(p.packID),
		StartupAttempts: p.startupAttempts,
		StartupInterval: p.startupInterval,
		Deliver:         in.deliver,
		Failed:          func() (int64, map[string]uint64) { return 0, nil },
		KeysOnly:        true,
	})
	if err != nil {
		return nil, errs.Wrap(err, processorName, "Start", "open the "+graph.BucketEntityStates+" follower of input "+p.entityPort)
	}
	in.follower = f
	return in, nil
}

// deliver is the follower's Deliver, on its Run goroutine. A delete or purge
// completes as delivered; a write completes unread, since nothing read its
// value, which leaves any damage recorded for the key in place.
//
// shortcut: every entry completes at delivery and no entity rule is
// evaluated, until entity rules are evaluated on the entity's lane.
func (in *entityInput) deliver(_ context.Context, e follower.Entry) {
	if e.Deleted {
		in.follower.Complete(e.Key, e.Revision)
		return
	}
	in.follower.CompleteUnread(e.Key, e.Revision)
}

// follow runs the entity follower, when there is one, on a goroutine of its
// own under a child of runCtx, which stopEntityInput ends.
func (r *runState) follow(runCtx context.Context) {
	if r.entity == nil {
		return
	}
	ctx, stop := context.WithCancel(runCtx)
	done := make(chan struct{})
	r.mu.Lock()
	r.stopFollower, r.followerDone = stop, done
	r.mu.Unlock()
	go func() {
		defer close(done)
		if err := r.entity.follower.Run(ctx); err != nil {
			slog.Default().Warn("rule processor: the ENTITY_STATES watch did not stop cleanly",
				slog.String("pack_id", r.p.packID), slog.Any("error", err))
		}
	}()
}

// stopEntityInput ends the entity follower's context and waits for its Run
// to return, which stops the watch and joins its heartbeat. A follower that
// never ran, or was already joined, needs nothing. If ctx ends first it
// returns ctx's error with the follower kept, and a later call waits again.
func (r *runState) stopEntityInput(ctx context.Context) error {
	r.mu.Lock()
	stop, done := r.stopFollower, r.followerDone
	r.mu.Unlock()
	if stop == nil {
		return nil
	}
	stop()
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	r.mu.Lock()
	r.stopFollower, r.followerDone = nil, nil
	r.mu.Unlock()
	return nil
}

// stuck is what Health reports as stuck: why the processor stopped taking
// input, empty when it has not, then each state the entity follower names.
// A nil run state reports nothing.
func (r *runState) stuck() []string {
	if r == nil {
		return nil
	}
	states := []string{r.haltReason()}
	if r.entity != nil {
		states = append(states, r.entity.follower.Stuck()...)
	}
	return states
}
