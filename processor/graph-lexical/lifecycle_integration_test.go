//go:build integration

package graphlexical

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/lifecycletest"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// suiteOwner is graph-lexical as the lifecycle suite's owner. Observe lists what graph-lexical
// itself holds; the follower's watch is private to graph/follower, so
// TestGraphLexicalLifecycleSuite reads it from the server instead of through a test-only export.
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
// watch is one while graph-lexical runs.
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

// TestGraphLexicalLifecycleSuite runs the lifecycle suite on graph-lexical. Every owner is a fresh
// component on one client of the package's shared server. The must-fail owner's environment has
// no ENTITY_STATES, so its Start fails in the follower's Open, before it acquires anything, and
// the cleanup the failed Start runs succeeds. A Start that fails after acquiring, whose cleanup
// fails, is TestFailedStartWhoseCleanupFailsKeepsHandlesForLaterStop. graph-lexical is one-shot
// (a Start after Stop is refused), so no restart is promised.
func TestGraphLexicalLifecycleSuite(t *testing.T) {
	client := fixtureClient(t)
	ensureEntityStates(t, client)
	factory := func() lifecycletest.Owner {
		return suiteOwner{newLexical(t, client, `{}`, metric.NewMetricsRegistry(), nil, nil)}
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
		return suiteOwner{newLexical(t, client, `{"startup_attempts": 1, "startup_interval_ms": 1}`,
			metric.NewMetricsRegistry(), nil, nil)}
	}
	lifecycletest.Run(t, factory, mustFail, lifecycletest.Promise{})

	// The suite judges only what is left after a Stop, so an adapter that omitted a kind would
	// pass it. This names every kind a started graph-lexical holds, and reads the follower's watch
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
// still ends the run context, so the follower and the body path stop, and that it keeps its
// handles so a later Stop with a live context joins and releases them. A component manager hands
// every remaining component an ended context once a shared stop budget is spent.
func TestStopWithEndedContextEndsTheRunAndRetries(t *testing.T) {
	client := fixtureClient(t)
	ensureEntityStates(t, client)
	c := startLexical(t, client, metric.NewMetricsRegistry(), nil)
	stopped := c.stopped

	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.Stop(ended); !errors.Is(err, context.Canceled) {
		t.Fatalf("Stop(ended) = %v, want context.Canceled", err)
	}
	// stopped closes once the follower's Run and the body path have returned, which they do only
	// after the run context ends; go test -timeout is the deadline.
	<-stopped
	if held := (suiteOwner{c}).Observe().Unresolved; len(held) == 0 {
		t.Fatalf("Stop(ended) released its handles; a later Stop has nothing to join")
	}

	stopComponent(t, c)
	if held := (suiteOwner{c}).Observe().Unresolved; len(held) != 0 {
		t.Fatalf("held after a live Stop = %v, want nothing", held)
	}
}

// gate is a log handler that holds the first error record naming entity until the test releases
// it. graph-lexical logs a damaged entity from inside the follower's delivery, before it completes
// the revision, so while that record is held the follower's Run cannot return: a logger writing to
// a slow sink holds it the same way.
type gate struct {
	entity  string
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	done    sync.Once
}

func newGate(entity string) *gate {
	return &gate{entity: entity, entered: make(chan struct{}), release: make(chan struct{})}
}

func (g *gate) logger() *slog.Logger { return slog.New(g) }

// open lets the held record, and every later one, through.
func (g *gate) open() { g.done.Do(func() { close(g.release) }) }

func (g *gate) Enabled(context.Context, slog.Level) bool { return true }

func (g *gate) Handle(_ context.Context, r slog.Record) error {
	if r.Level < slog.LevelError {
		return nil
	}
	held := false
	r.Attrs(func(a slog.Attr) bool {
		held = held || (a.Key == "entity" && a.Value.String() == g.entity)
		return !held
	})
	if held {
		g.once.Do(func() { close(g.entered) })
		<-g.release
	}
	return nil
}

func (g *gate) WithAttrs([]slog.Attr) slog.Handler { return g }
func (g *gate) WithGroup(string) slog.Handler      { return g }

// TestFailedStartWhoseCleanupFailsKeepsHandlesForLaterStop proves graph-lexical's branch of
// lifecycle-suite, "Failed start whose own cleanup fails". Start fails after the follower and the
// body path run and the search verb is subscribed, while the follower is inside a delivery that
// cannot return: its log record of a damaged entity is held, as a logger writing to a stuck sink
// holds it. The rollback is the component's own cleanup under the shell's own bound, so it ends
// the run context but cannot join the follower: Start returns both failures and keeps every
// handle, and a later Stop, once the delivery can return, joins the follower and the body path and
// leaves nothing held.
//
// It reaches the shell's Start with a start function that fails after the component's real start
// has acquired everything; no step of the real start fails after the follower runs except a query
// subscription the broker refuses.
func TestFailedStartWhoseCleanupFailsKeepsHandlesForLaterStop(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	damaged := "c360.platform.test.lexical.doc.held"
	putRaw(t, states, damaged, []byte(`{not json`))
	g := newGate(damaged)
	c := newLexical(t, client, `{}`, metric.NewMetricsRegistry(), nil, g.logger())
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
	case <-stopped: // Stop returned nil, so it joined the follower's Run and the body path
	default:
		t.Fatal("later Stop returned nil with the follower or the body path still running")
	}
	if held := owner.Observe().Unresolved; len(held) != 0 {
		t.Fatalf("held after the later Stop = %v, want nothing", held)
	}
	if reply, err := ask(t, client, `{"query":"pump"}`); !errors.Is(err, nats.ErrNoResponders) {
		t.Fatalf("search request after the later Stop = %q, %v, want no responders", reply, err)
	}
	// nats.go deletes the watch's consumer asynchronously after Stop's unsubscribe.
	await(t, "no consumer left on ENTITY_STATES after Stop",
		func(ctx context.Context) (int, error) { return watchConsumers(ctx, client) },
		func(n int) bool { return n == 0 })
}
