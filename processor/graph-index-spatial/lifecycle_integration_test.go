//go:build integration

package graphindexspatial

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/lifecycletest"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// suiteOwner is graph-index-spatial as the lifecycle suite's owner. Observe lists what graph-index-spatial
// itself holds; the follower's watch is private to graph/follower, so
// TestGraphIndexSpatialLifecycleSuite reads it from the server instead of through a test-only export.
type suiteOwner struct{ c *Component }

func (o suiteOwner) Start(ctx context.Context) error { return o.c.Start(ctx) }
func (o suiteOwner) Stop(ctx context.Context) error  { return o.c.Stop(ctx) }

// Observe reads the component's handles without a lock: the suite observes after a Start or Stop
// has returned to it, and only a call that overran its bound is observed while it runs, a check
// that has already failed.
func (o suiteOwner) Observe() lifecycletest.Observation {
	var held []string
	if o.c.runCancel != nil {
		held = append(held, "run cancel")
	}
	if o.c.stopped != nil {
		held = append(held, "stopped")
	}
	if len(o.c.subscriptions) > 0 {
		held = append(held, "query subscriptions")
	}
	return lifecycletest.Observation{Unresolved: held}
}

// watchConsumers is the number of consumers on ENTITY_STATES' backing stream: the follower's
// watch is one while graph-index-spatial runs.
func watchConsumers(ctx context.Context, client *natsclient.Client) (int, error) {
	js, err := client.JetStream()
	if err != nil {
		return -1, err
	}
	stream, err := js.Stream(ctx, "KV_"+graph.BucketEntityStates)
	if err != nil {
		return -1, err
	}
	info, err := stream.Info(ctx)
	if err != nil {
		return -1, err
	}
	return info.State.Consumers, nil
}

// TestGraphIndexSpatialLifecycleSuite runs the lifecycle suite on graph-index-spatial. Every owner is a fresh
// component on one client of the package's shared server. The must-fail owner's environment has
// no ENTITY_STATES, so its Start fails in the follower's Open, before it acquires anything, and
// the cleanup the failed Start runs succeeds. A Start that fails after acquiring, whose cleanup
// fails, is TestFailedStartWhoseCleanupFailsKeepsHandlesForLaterStop. graph-index-spatial is one-shot
// (a Start after Stop is refused), so no restart is promised.
func TestGraphIndexSpatialLifecycleSuite(t *testing.T) {
	client := fixtureClient(t)
	ensureEntityStates(t, client)
	factory := func() lifecycletest.Owner {
		return suiteOwner{newSpatial(t, client, `{}`, metric.NewMetricsRegistry(), nil)}
	}
	mustFail := func() lifecycletest.Owner {
		js, err := client.JetStream()
		if err != nil {
			t.Fatalf("JetStream: %v", err)
		}
		if err := js.DeleteKeyValue(t.Context(), graph.BucketEntityStates); err != nil &&
			!errors.Is(err, jetstream.ErrBucketNotFound) {
			t.Fatalf("delete %s: %v", graph.BucketEntityStates, err)
		}
		return suiteOwner{newSpatial(t, client, `{"startup_attempts": 1, "startup_interval_ms": 1}`,
			metric.NewMetricsRegistry(), nil)}
	}
	lifecycletest.Run(t, factory, mustFail, lifecycletest.Promise{})

	// The suite judges only what is left after a Stop, so an adapter that omitted a kind would
	// pass it. This names every kind a started graph-index-spatial holds, and reads the follower's watch
	// from the server.
	t.Run("StartedOwnerReportsItsHandles", func(t *testing.T) {
		ensureEntityStates(t, client) // the must-fail owner deleted it
		owner := factory()
		if err := owner.Start(t.Context()); err != nil {
			t.Fatalf("Start: %v", err)
		}
		want := []string{"run cancel", "stopped", "query subscriptions"}
		if held := owner.Observe().Unresolved; !slices.Equal(held, want) {
			t.Errorf("held while started = %v, want %v", held, want)
		}
		await(t, "the follower's watch on the server",
			func(ctx context.Context) (int, error) { return watchConsumers(ctx, client) },
			func(n int) bool { return n == 1 })
		stopComponent(t, owner.(suiteOwner).c)
		if held := owner.Observe().Unresolved; len(held) != 0 {
			t.Errorf("held after a nil Stop = %v, want nothing", held)
		}
		// nats.go deletes the watch's consumer asynchronously after Stop's unsubscribe.
		await(t, "no consumer left on ENTITY_STATES after Stop",
			func(ctx context.Context) (int, error) { return watchConsumers(ctx, client) },
			func(n int) bool { return n == 0 })
	})
}

// TestStopWithEndedContextEndsTheRunAndRetries checks that a Stop whose context has already ended
// still ends the run context, so the follower stops, and that it keeps its
// handles so a later Stop with a live context joins and releases them. A component manager hands
// every remaining component an ended context once a shared stop budget is spent.
func TestStopWithEndedContextEndsTheRunAndRetries(t *testing.T) {
	client := fixtureClient(t)
	ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)
	stopped := c.stopped

	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.Stop(ended); !errors.Is(err, context.Canceled) {
		t.Fatalf("Stop(ended) = %v, want context.Canceled", err)
	}
	// stopped closes once the follower's Run has returned, which it does only after the run
	// context ends; go test -timeout is the deadline.
	<-stopped
	if held := (suiteOwner{c}).Observe().Unresolved; len(held) == 0 {
		t.Fatalf("Stop(ended) released its handles; a later Stop has nothing to join")
	}

	stopComponent(t, c)
	if held := (suiteOwner{c}).Observe().Unresolved; len(held) != 0 {
		t.Fatalf("held after a live Stop = %v, want nothing", held)
	}
}

// TestFailedStartWhoseCleanupFailsKeepsHandlesForLaterStop proves graph-index-spatial's branch of
// lifecycle-suite, "Failed start whose own cleanup fails". Start fails after the follower runs and
// both query verbs are subscribed, while the follower is inside a delivery that cannot return: its
// log record of a damaged entity is held, as a logger writing to a stuck sink holds it. The
// rollback is the component's own cleanup under the shell's own bound, so it ends the run context
// but cannot join the follower: Start returns both failures and keeps every handle, and a later
// Stop, once the delivery can return, joins the follower and leaves nothing held.
//
// It reaches the shell's Start with a start function that fails after the component's real start
// has acquired everything; no step of the real start fails after the follower runs except a query
// subscription the broker refuses.
func TestFailedStartWhoseCleanupFailsKeepsHandlesForLaterStop(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	damaged := "c360.geo.test.fleet.drone.held"
	putRaw(t, states, damaged, []byte(`{not json`))
	g := newGate(damaged)
	c := newSpatial(t, client, `{}`, metric.NewMetricsRegistry(), g.logger())
	t.Cleanup(func() { stopComponent(t, c) })
	// Cleanups run last registered first, so on a failed test the gate opens before the Stop above
	// joins the delivery it holds.
	t.Cleanup(g.open)
	owner := suiteOwner{c}

	errStart := errors.New("start fails after acquiring")
	err := c.lifecycle.Start(t.Context(), func(ctx context.Context) error {
		if err := c.start(ctx); err != nil {
			return err
		}
		<-g.entered // the follower is inside the damaged entity's delivery
		return errStart
	}, c.cleanup)

	if !errors.Is(err, errStart) {
		t.Fatalf("failed Start = %v, want the start failure", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("failed Start = %v, want the rollback's failure at its own bound", err)
	}
	want := []string{"run cancel", "stopped", "query subscriptions"}
	if held := owner.Observe().Unresolved; !slices.Equal(held, want) {
		t.Fatalf("held after the failed rollback = %v, want %v", held, want)
	}
	stopped := c.stopped
	select {
	case <-stopped:
		t.Fatal("the follower returned although its delivery is held")
	default:
	}
	if err := c.Start(t.Context()); !errors.Is(err, errs.ErrAlreadyStarted) {
		t.Fatalf("Start while cleanup is pending = %v, want ErrAlreadyStarted", err)
	}

	g.open()
	if err := c.Stop(t.Context()); err != nil {
		t.Fatalf("later Stop: %v", err)
	}
	select {
	case <-stopped: // Stop returned nil, so it joined the follower's Run
	default:
		t.Fatal("later Stop returned nil with the follower still running")
	}
	if held := owner.Observe().Unresolved; len(held) != 0 {
		t.Fatalf("held after the later Stop = %v, want nothing", held)
	}
	for verb, body := range map[string]string{"bounds": world, "polygon": worldPolygon} {
		if reply, err := ask(t, client, verb, body); !errors.Is(err, nats.ErrNoResponders) {
			t.Fatalf("%s request after the later Stop = %q, %v, want no responders", verb, reply, err)
		}
	}
	// nats.go deletes the watch's consumer asynchronously after Stop's unsubscribe.
	await(t, "no consumer left on ENTITY_STATES after Stop",
		func(ctx context.Context) (int, error) { return watchConsumers(ctx, client) },
		func(n int) bool { return n == 0 })
}
