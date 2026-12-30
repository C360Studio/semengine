//go:build integration

// Integration test for pkg/lifecycle covering the production canonical graph
// mutation request/reply path through a testcontainer. Unit tests in
// manager_test.go drive the fake emitter; this file drives graphEmitterNATS.
//
// Build-tagged so the unit-test layer stays Docker-free; run with
// `go test -tags=integration -race ./pkg/lifecycle/...`.

package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

// shared is this package's NATS server. It starts at the first reset; TestMain removes it after the tests.
var shared natsfixture.Shared

func TestMain(m *testing.M) { os.Exit(run(m)) }

func run(m *testing.M) int {
	code := m.Run()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := shared.Stop(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return code
}

// clientTimeout is the request timeout of the fixture client.
const clientTimeout = 15 * time.Second

// fixtureClient resets the package's shared broker and returns a Client connected to it, with no
// reconnects and no health monitor, and with ENTITY_STATES created in the default configuration.
// natsfixture.Open bounds the connect and closes the Client on t.Cleanup before the reset's
// connection check runs (nats-fixture, "Connected value for a package's tests").
func fixtureClient(t *testing.T) *natsclient.Client {
	t.Helper()
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	if _, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: graph.BucketEntityStates}); err != nil {
		t.Fatalf("create %s: %v", graph.BucketEntityStates, err)
	}
	return client
}

func openClient(ctx context.Context, url string) (*natsclient.Client, func(context.Context) error, error) {
	client, err := natsclient.NewClient(url,
		natsclient.WithTimeout(clientTimeout),
		natsclient.WithMaxReconnects(0),
	)
	if err != nil {
		return nil, nil, err
	}
	if err := client.Connect(ctx); err != nil {
		return nil, nil, errors.Join(err, client.Close(ctx))
	}
	if err := client.WaitForConnection(ctx); err != nil {
		return nil, nil, errors.Join(err, client.Close(ctx))
	}
	return client, client.Close, nil
}

type afterReconcileHook func(context.Context, jetstream.KeyValue, string, uint64) error

// startKVBackedResponders wires create, reconcile, and delete responders that apply to the
// REAL ENTITY_STATES KV bucket, so Manager reads (Get) and the KV watcher
// (Watch/WatchEvents) observe genuine puts and deletes. This drives the
// production graphEmitterNATS wire without importing processor/graph-ingest
// (the layering graph_emit.go deliberately avoids). Returns the KV handle.
func startKVBackedResponders(
	t *testing.T,
	client *natsclient.Client,
	afterReconcile ...afterReconcileHook,
) jetstream.KeyValue {
	t.Helper()
	ctx := context.Background()
	kv, err := client.GetKeyValueBucket(ctx, graph.BucketEntityStates)
	require.NoError(t, err)

	reconcileSubject, err := graphmutation.Subject(graphmutation.ReconcilePredicates)
	require.NoError(t, err)
	_, err = client.SubscribeForRequests(ctx, reconcileSubject, func(requestCtx context.Context, data []byte) ([]byte, error) {
		var req graph.ReconcilePredicatesRequest
		if err := json.Unmarshal(data, &req); err != nil {
			return nil, err
		}
		entry, err := kv.Get(requestCtx, req.EntityID)
		if err != nil {
			if errors.Is(err, jetstream.ErrKeyNotFound) {
				return nil, errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeEntityNotFound, err)
			}
			return nil, err
		}
		var state graph.EntityState
		if err := graph.UnmarshalEntityState(req.EntityID, entry.Value(), &state); err != nil {
			return nil, err
		}
		selected := make(map[string]struct{}, len(req.Predicates))
		for _, predicate := range req.Predicates {
			selected[predicate] = struct{}{}
		}
		triples := make([]message.Triple, 0, len(state.Triples)+len(req.Desired))
		for _, triple := range state.Triples {
			if _, replace := selected[triple.Predicate]; !replace {
				triples = append(triples, triple)
			}
		}
		state.Triples = append(triples, req.Desired...)
		body, err := graph.MarshalEntityState(&state)
		if err != nil {
			return nil, err
		}
		revision, err := kv.Update(requestCtx, req.EntityID, body, req.ExpectedRevision)
		if err != nil {
			if natsclient.IsKVConflictError(err) {
				return nil, errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeRevisionMismatch, err)
			}
			return nil, err
		}
		for _, hook := range afterReconcile {
			if hook != nil {
				if err := hook(requestCtx, kv, req.EntityID, revision); err != nil {
					return nil, err
				}
			}
		}
		return json.Marshal(graph.EntityMutationResponse{
			Outcome: graph.MutationApplied, Entity: state.Clone(), KVRevision: revision,
		})
	})
	require.NoError(t, err)
	startExactEntityResponder(t, client, kv)

	createSubject, err := graphmutation.Subject(graphmutation.CreateEntity)
	require.NoError(t, err)
	_, err = client.SubscribeForRequests(ctx, createSubject, func(_ context.Context, data []byte) ([]byte, error) {
		var req graph.CreateEntityRequest
		if err := json.Unmarshal(data, &req); err != nil {
			return nil, err
		}
		st := *req.Entity
		st.Triples = req.Triples
		body, err := json.Marshal(&st)
		if err != nil {
			return nil, err
		}
		rev, err := kv.Put(ctx, st.ID, body)
		if err != nil {
			return nil, err
		}
		return json.Marshal(graph.EntityMutationResponse{
			Outcome: graph.MutationApplied, Entity: &st, KVRevision: rev,
		})
	})
	require.NoError(t, err)

	deleteSubject, err := graphmutation.Subject(graphmutation.DeleteEntity)
	require.NoError(t, err)
	_, err = client.SubscribeForRequests(ctx, deleteSubject, func(_ context.Context, data []byte) ([]byte, error) {
		var req graph.DeleteEntityRequest
		if err := json.Unmarshal(data, &req); err != nil {
			return nil, err
		}
		if err := kv.Delete(ctx, req.EntityID, jetstream.LastRevision(req.ExpectedRevision)); err != nil {
			if errors.Is(err, jetstream.ErrKeyNotFound) {
				return nil, errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeEntityNotFound, err)
			}
			if natsclient.IsKVConflictError(err) {
				return nil, errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeRevisionMismatch, err)
			}
			return nil, err
		}
		return json.Marshal(graph.DeleteEntityResponse{
			EntityID: req.EntityID, Outcome: graph.MutationApplied, ExpectedRevision: req.ExpectedRevision,
		})
	})
	require.NoError(t, err)

	return kv
}

func startExactEntityResponder(t *testing.T, client *natsclient.Client, kv jetstream.KeyValue) {
	t.Helper()
	_, err := client.SubscribeForRequests(context.Background(), "graph.ingest.query.entity", func(ctx context.Context, data []byte) ([]byte, error) {
		var req struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(data, &req); err != nil {
			return nil, errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeInvalidRequest, err)
		}
		entry, err := kv.Get(ctx, req.ID)
		if err != nil {
			if errors.Is(err, jetstream.ErrKeyNotFound) {
				return nil, errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeEntityNotFound, err)
			}
			return nil, err
		}
		var entity graph.EntityState
		if err := graph.UnmarshalEntityState(req.ID, entry.Value(), &entity); err != nil {
			return nil, err
		}
		return json.Marshal(graph.ExactEntity{Entity: entity.Clone(), KVRevision: entry.Revision()})
	})
	require.NoError(t, err)
}

// TestIntegration_Despawn_RemovesEntity proves Manager.Despawn round-trips the
// real graph.mutation.entity.delete wire and reclaims the entity: a subsequent
// Get returns ErrEntityNotFound.
func TestIntegration_Despawn_RemovesEntity(t *testing.T) {
	client := fixtureClient(t)
	ctx := context.Background()
	startKVBackedResponders(t, client)

	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(lifecycle{}.fixtureWorkflow()))

	id := "c360.platform1.gcs.lifecycle.mission.int-dsp"
	require.NoError(t, mgr.Create(ctx, &fixtureMission{ID: id, PhaseF: "planning"}))
	_, err := mgr.Get(ctx, "fixture", id)
	require.NoError(t, err, "entity should exist after Create")

	require.NoError(t, mgr.Despawn(ctx, "fixture", id))

	_, err = mgr.Get(ctx, "fixture", id)
	require.ErrorIs(t, err, ErrEntityNotFound, "entity should be gone from ENTITY_STATES after Despawn")
}

func TestIntegration_DespawnWith_DoesNotDeleteNewerStateAfterTerminalCommit(t *testing.T) {
	client := fixtureClient(t)
	ctx := context.Background()
	var transitionRevision uint64
	var newerRevision uint64
	mutateAfterTransition := func(
		hookCtx context.Context,
		kv jetstream.KeyValue,
		entityID string,
		committedRevision uint64,
	) error {
		transitionRevision = committedRevision
		entry, err := kv.Get(hookCtx, entityID)
		if err != nil {
			return err
		}
		var state graph.EntityState
		if err := graph.UnmarshalEntityState(entityID, entry.Value(), &state); err != nil {
			return err
		}
		state.Triples = append(state.Triples, message.Triple{
			Subject: entityID, Predicate: "test.concurrent.value", Object: "newer",
			Source: fixtureSource, Timestamp: fixtureTime,
		})
		body, err := graph.MarshalEntityState(&state)
		if err != nil {
			return err
		}
		newerRevision, err = kv.Update(hookCtx, entityID, body, committedRevision)
		return err
	}
	kv := startKVBackedResponders(t, client, mutateAfterTransition)

	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(lifecycle{}.fixtureWorkflow()))

	const id = "c360.platform1.gcs.lifecycle.mission.int-dsp-cas"
	require.NoError(t, mgr.Create(ctx, &fixtureMission{ID: id, PhaseF: "planning"}))
	err := mgr.DespawnWith(ctx, "fixture", id, TransitionSourceRule, "raced-cull")
	require.ErrorIs(t, err, errs.ErrRevisionMismatch)
	require.NotZero(t, transitionRevision)
	require.Greater(t, newerRevision, transitionRevision)

	entry, err := kv.Get(ctx, id)
	require.NoError(t, err, "newer state must survive the stale conditional delete")
	require.Equal(t, newerRevision, entry.Revision())
	var preserved graph.EntityState
	require.NoError(t, graph.UnmarshalEntityState(id, entry.Value(), &preserved))
	require.Equal(t, "newer", extractTripleScalar(preserved.Triples, id, "test.concurrent.value"))
}

// requireEvent waits for an event matching (wantOp, wantID) on ch,
// skipping unrelated entities.
func requireEvent(t *testing.T, ch <-chan Event, wantOp EventOp, wantID string) {
	t.Helper()
	for {
		ev := <-ch
		if ev.EntityID != wantID {
			continue
		}
		require.Equal(t, wantOp, ev.Op, "op for %s", wantID)
		if wantOp == Upserted {
			require.NotNil(t, ev.Participant, "Upserted event must carry a Participant")
		} else {
			require.Nil(t, ev.Participant, "Deleted event must carry a nil Participant")
		}
		return
	}
}

// requireNextParticipant waits for the next participant Watch delivers and requires it to be
// wantID.
func requireNextParticipant(t *testing.T, ch <-chan Participant, wantID string) {
	t.Helper()
	p := <-ch
	require.Equal(t, wantID, p.EntityID())
}

// TestIntegration_WatchEvents_DeliversUpsertAndDelete proves the
// delete-visible surface: WatchEvents delivers Upserted on create and Deleted
// on reclaim, while the upsert-only Watch delivers the upsert but NOT the
// delete.
func TestIntegration_WatchEvents_DeliversUpsertAndDelete(t *testing.T) {
	client := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startKVBackedResponders(t, client)

	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(lifecycle{}.fixtureWorkflow()))

	// Each watch runs on a goroutine the test owns and hands what it sees to the test; the test
	// ends both by cancelling ctx and waits for both to return.
	eventsCh := make(chan Event, 16)
	watchCh := make(chan Participant, 16)
	watchesDone := make(chan error, 2)
	go func() {
		watchesDone <- mgr.WatchEvents(ctx, "fixture", func(ev Event) error {
			select {
			case eventsCh <- ev:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	go func() {
		watchesDone <- mgr.Watch(ctx, "fixture", func(p Participant) error {
			select {
			case watchCh <- p:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	defer func() {
		cancel()
		for range 2 {
			require.ErrorIs(t, <-watchesDone, context.Canceled)
		}
	}()

	id := "c360.platform1.gcs.lifecycle.mission.int-we"

	require.NoError(t, mgr.Create(ctx, &fixtureMission{ID: id, PhaseF: "planning"}))
	requireEvent(t, eventsCh, Upserted, id)

	// The companion Watch sees the upsert too.
	requireNextParticipant(t, watchCh, id)

	require.NoError(t, mgr.Despawn(ctx, "fixture", id))
	requireEvent(t, eventsCh, Deleted, id)

	// Watch must NOT deliver the delete (upsert-only). A later birth is the marker: the
	// subscription delivers in revision order, so Watch has read the delete before it delivers
	// the marker, and a delivery for the deleted entity would come first.
	marker := "c360.platform1.gcs.lifecycle.mission.int-we-marker"
	require.NoError(t, mgr.Create(ctx, &fixtureMission{ID: marker, PhaseF: "planning"}))
	requireNextParticipant(t, watchCh, marker)
}

// putWatchBacklog stores 600 entities the fixture workflow's pattern matches, above nats.go's
// 256-entry watch updates buffer (nats.go v1.55.0, jetstream/kv.go WatchFiltered), so a watch whose
// reader stops backs its delivery up behind the full buffer.
func putWatchBacklog(t *testing.T, client *natsclient.Client) {
	t.Helper()
	kv, err := client.GetKeyValueBucket(t.Context(), graph.BucketEntityStates)
	require.NoError(t, err)
	for n := range 600 {
		id := fmt.Sprintf("c360.platform1.gcs.lifecycle.mission.backlog-%03d", n)
		body, err := graph.MarshalEntityState(validLifecycleState(id))
		require.NoError(t, err)
		_, err = kv.Put(t.Context(), id, body)
		require.NoError(t, err)
	}
}

// TestIntegration_WatchEventsCallbackErrorLeavesNoWatchDelivery: a WatchEvents whose callback
// returns an error while nats.go's watch delivery is blocked on its full updates buffer returns
// that error, and only after the delivery has ended. The callback holds the first of 600 matching
// entities until the delivery is blocked, so every run stops a backlogged watch.
func TestIntegration_WatchEventsCallbackErrorLeavesNoWatchDelivery(t *testing.T) {
	client := fixtureClient(t)
	putWatchBacklog(t, client)
	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(lifecycle{}.fixtureWorkflow()))

	errCallback := errors.New("test: the callback ends the watch")
	// held ends when the delivery is blocked, or when t.Context ends before the cleanups run, so
	// the callback never keeps WatchEvents from returning.
	held, release := context.WithCancel(t.Context())
	defer release()
	entered := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- mgr.WatchEvents(t.Context(), "fixture", func(Event) error {
			entered <- struct{}{}
			<-held.Done()
			return errCallback
		})
	}()
	<-entered
	// The stack dump showing the delivery blocked on its full buffer orders the callback's error
	// after the backlog, not elapsed time.
	if err := natsfixture.AwaitNativeDeliveryBlocked(t.Context()); err != nil {
		t.Fatal(err)
	}
	release()
	if err := <-done; !errors.Is(err, errCallback) {
		t.Fatalf("WatchEvents returned %v; want the callback's error", err)
	}
	// WatchEvents drained the watch until nats.go closed it, which it does after its last delivery
	// returns.
	if err := natsfixture.AwaitNoStacks(t.Context(), natsfixture.NativeDeliveryStacks); err != nil {
		t.Fatalf("nats.go's watch delivery is still running after WatchEvents returned: %v", err)
	}
}

// TestIntegration_WatchEventsContextEndLeavesNoWatchDelivery: a WatchEvents whose context ends
// while its callback is blocked and nats.go's watch delivery is blocked on its full updates buffer
// returns context.Canceled, and only after the delivery has ended. Ten cycles, each a fresh watch
// over the same 600 entities, as pkg/graphview's TestRunLeavesNoWatchDelivery runs.
func TestIntegration_WatchEventsContextEndLeavesNoWatchDelivery(t *testing.T) {
	client := fixtureClient(t)
	putWatchBacklog(t, client)
	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(lifecycle{}.fixtureWorkflow()))

	for cycle := range 10 {
		ctx, cancel := context.WithCancel(t.Context())
		entered := make(chan struct{}, 1)
		done := make(chan error, 1)
		go func() {
			done <- mgr.WatchEvents(ctx, "fixture", func(Event) error {
				select {
				case entered <- struct{}{}:
				default:
				}
				<-ctx.Done()
				return nil
			})
		}()
		<-entered
		// The stack dump showing the delivery blocked on its full buffer orders the cancel after
		// the backlog, not elapsed time.
		if err := natsfixture.AwaitNativeDeliveryBlocked(t.Context()); err != nil {
			cancel()
			t.Fatalf("cycle %d: %v", cycle, err)
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("cycle %d: WatchEvents returned %v; want context.Canceled", cycle, err)
		}
		if err := natsfixture.AwaitNoStacks(t.Context(), natsfixture.NativeDeliveryStacks); err != nil {
			t.Fatalf("cycle %d: nats.go's watch delivery is still running after WatchEvents returned: %v", cycle, err)
		}
	}
}

// listingStacks returns the stacks of nats.go's key lister goroutine and of its watch delivery,
// or "".
func listingStacks() string {
	buf := make([]byte, 1<<20)
	var found []string
	for _, stack := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		if strings.Contains(stack, "jetstream.(*kvs).ListKeys.func1") {
			found = append(found, stack)
		}
	}
	if delivery := natsfixture.NativeDeliveryStacks(); delivery != "" {
		found = append(found, delivery)
	}
	return strings.Join(found, "\n\n")
}

// TestListLeavesNoListerAfterAReadError: a List that meets an entity it cannot read, with more
// keys left than nats.go's 256-entry buffers hold, returns that read's error and leaves no key
// lister or watch delivery running. Every one of the 600 matching entities holds bytes that do
// not decode, so whichever key List reads first fails; the test needs no delivery order.
func TestListLeavesNoListerAfterAReadError(t *testing.T) {
	client := ingestClient(t)
	// List reads each entity through graph-ingest's exact-read verb, so graph-ingest runs first.
	ingest := startGraphIngest(t.Context(), t, client, metric.NewMetricsRegistry())
	defer stopGraphIngest(t, ingest)
	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(gateWorkflow()))

	js, err := client.JetStream()
	require.NoError(t, err)
	kv, err := js.KeyValue(t.Context(), graph.BucketEntityStates)
	require.NoError(t, err)
	for n := range 600 {
		id := fmt.Sprintf("c360.platform1.lifecycle.gcs.mission.unreadable-%03d", n)
		_, err := kv.Put(t.Context(), id, []byte("not an entity state"))
		require.NoError(t, err)
	}

	got, err := mgr.List(t.Context(), "gate-fixture", ListOptions{})
	require.ErrorContains(t, err, string(graph.GraphStateReasonUnreadableEntity))
	require.Empty(t, got)
	// List has returned; a lister or delivery it left behind is still in the dump when the bound
	// ends.
	if err := natsfixture.AwaitNoStacks(t.Context(), listingStacks); err != nil {
		t.Fatalf("nats.go's key lister or watch delivery is still running after List returned: %v", err)
	}
}

// spec: transport-client / Every key listing over a client's bucket makes that promise
func TestIntegration_ListHoldsEveryOverwrittenParticipant(t *testing.T) {
	client := fixtureClient(t)
	kv := startKVBackedResponders(t, client)
	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(lifecycle{}.fixtureWorkflow()))

	done := make(chan struct{})
	writers, writing := errgroup.WithContext(t.Context())
	want := 0
	for n := range 5 {
		id := fmt.Sprintf("c360.platform1.gcs.lifecycle.mission.overwritten-%d", n)
		require.NoError(t, mgr.Create(t.Context(), &fixtureMission{ID: id, PhaseF: "planning"}))
		entry, err := kv.Get(t.Context(), id)
		require.NoError(t, err)
		want++
		writers.Go(func() error {
			for {
				select {
				case <-done:
					return nil
				default:
				}
				if _, err := kv.Put(writing, id, entry.Value()); err != nil {
					return err
				}
			}
		})
	}
	// Relying on the watcher alone, about one listing in five misses a participant.
	short := 0
	var listErr error
	for range 200 {
		var got []Participant
		if got, listErr = mgr.List(t.Context(), "fixture", ListOptions{}); listErr != nil {
			break
		}
		if len(got) != want {
			short++
		}
	}
	close(done)
	require.NoError(t, writers.Wait())
	require.NoError(t, listErr)
	require.Zero(t, short, "lists of 200 that miss a participant")
}

// TestIntegration_CreateFromOperator_BirthLane drives the create lane against
// the real graph-mutation wire: an operator-supplied JSON initial state becomes
// a committed, readable, transitionable instance.
//
// An HTTP gateway's tests run against a fake manager, so they pin the HTTP
// contract; this test pins that the decode → Create → read-back path actually
// round-trips through KV.
func TestIntegration_CreateFromOperator_BirthLane(t *testing.T) {
	client := fixtureClient(t)
	ctx := context.Background()
	startKVBackedResponders(t, client)

	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(lifecycle{}.fixtureWorkflow()))

	const id = "c360.platform1.gcs.lifecycle.mission.int-create"
	initial := []byte(`{"entity_id":"` + id + `","phase":"planning","owner_org_id":"acme"}`)

	result, err := mgr.CreateFromOperator(ctx, "fixture", initial)
	require.NoError(t, err, "create from an operator-supplied initial state")
	created := result.Instance
	require.NotNil(t, created)
	require.Equal(t, id, created.EntityID())
	require.Equal(t, "planning", created.Phase())

	// The returned value is the authoritative read-back, so an operator-
	// writable field supplied on the envelope must be visible on it — if the
	// create lane dropped the envelope and only wrote identity + phase, this
	// is what catches it.
	require.Equal(t, "acme", created.(*fixtureMission).OwnerOrgID,
		"initial-state envelope did not survive the create lane")

	// The returned instance is projected from the CAUSAL mutation response, not
	// from a later read — so it reflects what THIS request committed.

	// Independently readable through the normal Get path.
	got, err := mgr.Get(ctx, "fixture", id)
	require.NoError(t, err)
	require.Equal(t, "planning", got.Phase())

	// NOT COVERED HERE, deliberately: the subsequent transition and its
	// history replay. startKVBackedResponders serves canonical create and delete
	// only — Transition emits predicate reconcile, and standing up a fake
	// responder for it would mean hand-rolling graph-ingest's authority merge.
	// A fake merge that drifts from the real
	// one proves nothing about the real one, so this test asserts the create
	// lane and stops there.
	//
	// The full acceptance — fresh volume → create via the public route →
	// transition → restart → bounded history intact in the current entity — is an
	// e2e-level obligation against a running stack, not simulated here.
}

// TestIntegration_CreateFromOperator_IsCreateOrFail proves a duplicate is
// refused and does not clobber.
//
// SCOPE: this does NOT reach the CAS create-or-fail arm. The first create Puts
// the entity, so the second create's pre-read finds it and returns
// ErrAlreadyExists from the hasTriple check long before the emitter — disabling
// the emitter's ErrAlreadyExists classification keeps this test green. Reaching
// that arm needs a responder returning a classified graph.ErrorCodeEntityExists,
// which this harness does not have. What this test pins is the operator-visible contract: duplicate
// refused, original intact.
func TestIntegration_CreateFromOperator_IsCreateOrFail(t *testing.T) {
	client := fixtureClient(t)
	ctx := context.Background()
	startKVBackedResponders(t, client)

	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(lifecycle{}.fixtureWorkflow()))

	const id = "c360.platform1.gcs.lifecycle.mission.int-dup"
	first := []byte(`{"entity_id":"` + id + `","phase":"planning","owner_org_id":"first"}`)
	_, err := mgr.CreateFromOperator(ctx, "fixture", first)
	require.NoError(t, err)

	second := []byte(`{"entity_id":"` + id + `","phase":"planning","owner_org_id":"second"}`)
	_, err = mgr.CreateFromOperator(ctx, "fixture", second)
	require.ErrorIs(t, err, ErrAlreadyExists, "a duplicate create must fail, not upsert")

	got, err := mgr.Get(ctx, "fixture", id)
	require.NoError(t, err)
	require.Equal(t, "first", got.(*fixtureMission).OwnerOrgID,
		"the refused duplicate overwrote the original")
}

// TestIntegration_CreateFromOperator_RejectsUndeclaredInitialPhase pins that
// the phase validation inside Create still applies on this lane, and that it
// is reported as an invalid TRANSITION rather than an invalid initial state —
// the payload was well formed; the phase it named is not declared. The two
// need different corrections.
func TestIntegration_CreateFromOperator_RejectsUndeclaredInitialPhase(t *testing.T) {
	client := fixtureClient(t)
	ctx := context.Background()
	startKVBackedResponders(t, client)

	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(lifecycle{}.fixtureWorkflow()))

	const id = "c360.platform1.gcs.lifecycle.mission.int-badphase"
	initial := []byte(`{"entity_id":"` + id + `","phase":"not-a-declared-phase"}`)

	_, err := mgr.CreateFromOperator(ctx, "fixture", initial)
	require.ErrorIs(t, err, ErrInvalidTransition)
	require.NotErrorIs(t, err, ErrInvalidInitialState,
		"an undeclared phase is not a malformed payload — collapsing them sends operators to the wrong fix")

	_, getErr := mgr.Get(ctx, "fixture", id)
	require.ErrorIs(t, getErr, ErrEntityNotFound, "a refused create must leave nothing behind")
}

// TestIntegration_ExactReadResponderRefusesWhatGraphIngestRefuses: the
// integration exact-read responder refuses each stored value graph-ingest's
// stored-value rule refuses, and the refusal reaches Get over the wire.
func TestIntegration_ExactReadResponderRefusesWhatGraphIngestRefuses(t *testing.T) {
	client := fixtureClient(t)
	ctx := t.Context()
	kv := startKVBackedResponders(t, client)
	mgr := NewManager(client, nil)
	require.NoError(t, mgr.Register(lifecycle{}.fixtureWorkflow()))

	const id = "c360.platform1.gcs.lifecycle.mission.refused-read"
	for _, tc := range refusedStoredValues(t, id) {
		t.Run(tc.name, func(t *testing.T) {
			_, err := kv.Put(ctx, id, tc.value)
			require.NoError(t, err)
			_, err = mgr.Get(ctx, "fixture", id)
			requireStoredValueRefused(t, err, tc.reason)
		})
	}
}

// TestIntegration_ReconcileResponderRefusesWhatGraphIngestRefuses: the
// integration reconcile responder refuses to write over each stored value
// graph-ingest's stored-value rule refuses, and leaves it unchanged.
func TestIntegration_ReconcileResponderRefusesWhatGraphIngestRefuses(t *testing.T) {
	client := fixtureClient(t)
	ctx := t.Context()
	kv := startKVBackedResponders(t, client)
	mgr := NewManager(client, nil)

	const id = "c360.platform1.gcs.lifecycle.mission.refused-reconcile"
	for _, tc := range refusedStoredValues(t, id) {
		t.Run(tc.name, func(t *testing.T) {
			revision, err := kv.Put(ctx, id, tc.value)
			require.NoError(t, err)
			_, err = mgr.emitter.reconcile(ctx, &graph.ReconcilePredicatesRequest{
				EntityID:         id,
				ExpectedRevision: revision,
				Predicates:       []string{"mission.lifecycle.phase"},
				Desired: []message.Triple{{
					Subject: id, Predicate: "mission.lifecycle.phase", Object: "flying",
					Source: fixtureSource, Timestamp: fixtureTime,
				}},
			})
			requireStoredValueRefused(t, err, tc.reason)
			require.Equal(t, revision, revisionOf(t, kv, id), "the refused value was written over")
		})
	}
}
