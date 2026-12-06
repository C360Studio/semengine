//go:build integration

package graphingest

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/internal/harness/prochost"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
)

// The helpers the settlement process-kill test starts, and what the test passes each in its environment.
const (
	// settlementHeld runs graph-ingest with every input held after its entity write: the first run.
	settlementHeld = "graph-ingest-held-after-apply"
	// settlementPlain runs graph-ingest unchanged: the second run.
	settlementPlain = "graph-ingest"
	// overtakeHeld runs graph-ingest with hierarchy inference on and every input held at its first container's
	// birth, before its own entity write: the first run of the overtake test.
	overtakeHeld = "graph-ingest-held-before-apply"
	// overtakePlain runs graph-ingest with hierarchy inference on and, once a signal ends it, writes its counters to
	// the file helperCounters names: the second run of the overtake test.
	overtakePlain = "graph-ingest-counting"
	// helperNATSURL is the fixture broker's URL; helperReady is the file the helper creates once Start returned.
	helperNATSURL = "HELPER_NATS_URL"
	helperReady   = "HELPER_READY"
	// helperCounters is the file the counting helper writes its graph-ingest counters to, by name, as JSON.
	helperCounters = "HELPER_COUNTERS"
)

// settlementAckWait is the entity_stream port's ack_wait in the settlement helpers. A redelivery comes once the
// consumer's acknowledgement wait has passed since the last delivery or in-progress signal, so the wait after the
// kill is this, not graph-ingest's 30-second default. A held application keeps telling the server it is in
// progress, at a quarter of this, so the first helper is not delivered the input again while it is held.
const settlementAckWait = "2s"

// overtakeAckWait is the entity_stream port's ack_wait in the overtake helpers. The first helper's held input keeps
// telling the server it is in progress, at a quarter of this, so once it is killed the input comes back no sooner
// than three quarters of this later. The second helper must start and be delivered the newer input within that time
// for the newer input to overtake the older one; with less, a slow start lets the older input come back first, which
// the test reports as an overtake that did not happen.
const overtakeAckWait = "10s"

// Failure bounds for the settlement tests' waits; none paces a run.
const (
	settlementStartBound      = 30 * time.Second
	settlementApplyBound      = 20 * time.Second
	settlementRedeliveryBound = 60 * time.Second
)

// settlementPredicate and settlementObject are the one statement each settlement test publishes.
const (
	settlementPredicate = "test.content.body"
	settlementObject    = "applied once"
)

// TestHelperProcess runs a settlement helper in a child the test started with prochost.Start; in a normal run each
// Helper call returns at once.
func TestHelperProcess(t *testing.T) {
	prochost.Helper(settlementHeld, func() { runSettlementHelper(t, true) })
	prochost.Helper(settlementPlain, func() { runSettlementHelper(t, false) })
	prochost.Helper(overtakeHeld, func() { runOvertakeHelper(t, true) })
	prochost.Helper(overtakePlain, func() { runOvertakeHelper(t, false) })
}

// runSettlementHelper starts graph-ingest on the broker named in the environment, creates the ready file, and parks
// until a signal ends the process; it never stops graph-ingest. With holdApplied, graph-ingest's logger handler pauses
// on "Entity ingested" and is never released, so an input it applies is never given its applied-sequence record or
// acknowledged. A failure fails TestHelperProcess, and the child exits.
func runSettlementHelper(t *testing.T, holdApplied bool) {
	ctx := t.Context()
	client, _, err := openFixtureClient(ctx, os.Getenv(helperNATSURL))
	require.NoError(t, err)
	var handler slog.Handler
	if holdApplied {
		handler = newPauseOnRecord("Entity ingested") // nothing releases it
	}
	startSettlementIngest(ctx, t, client, withEntityStreamTiming(t, DefaultConfig(), settlementAckWait, ""), handler)
	reportReadyAndPark(t)
}

// runOvertakeHelper starts graph-ingest with hierarchy inference on, on the broker named in the environment, creates
// the ready file, and parks until a signal ends the process. With holdUnapplied, graph-ingest's logger handler pauses
// for good on "entity created", which an input's first hierarchy container birth logs before the input's own entity
// write, so an input that births an entity is held unapplied and in progress. Otherwise, once the signal arrives, the
// helper writes graph-ingest's counters to the file named in the environment. A failure fails TestHelperProcess, and
// the child exits.
func runOvertakeHelper(t *testing.T, holdUnapplied bool) {
	ctx := t.Context()
	client, _, err := openFixtureClient(ctx, os.Getenv(helperNATSURL))
	require.NoError(t, err)
	config := DefaultConfig()
	config.EnableHierarchy = true
	config = withEntityStreamTiming(t, config, overtakeAckWait, "")
	var handler slog.Handler
	if holdUnapplied {
		handler = newPauseOnRecord("entity created") // nothing releases it
	}
	registry := metric.NewMetricsRegistry()
	startSettlementIngest(ctx, t, client, config, handler, withMetricsRegistry(registry))
	reportReadyAndPark(t)
	if holdUnapplied {
		return
	}
	counters := map[string]float64{}
	for name, family := range gatherFamilies(t, registry.PrometheusRegistry()) {
		if family.GetType() == dto.MetricType_COUNTER && len(family.GetMetric()) == 1 {
			counters[name] = family.GetMetric()[0].GetCounter().GetValue()
		}
	}
	data, err := json.Marshal(counters)
	require.NoError(t, err)
	path := os.Getenv(helperCounters)
	require.NoError(t, os.WriteFile(path+".tmp", data, 0o600))
	require.NoError(t, os.Rename(path+".tmp", path))
}

// reportReadyAndPark creates the ready file named in the environment and waits for SIGTERM.
func reportReadyAndPark(t *testing.T) {
	t.Helper()
	ready := os.Getenv(helperReady)
	require.NoError(t, os.WriteFile(ready+".tmp", nil, 0o600))
	require.NoError(t, os.Rename(ready+".tmp", ready))
	terminated := make(chan os.Signal, 1)
	signal.Notify(terminated, syscall.SIGTERM)
	<-terminated
}

// startSettlementIngest starts graph-ingest with config on client under the c360.test authority, as startIngestOn
// does, with opts applied to its dependencies. With handler set, it is the handler of graph-ingest's logger.
func startSettlementIngest(ctx context.Context, t *testing.T, client *natsclient.Client, config Config,
	handler slog.Handler, opts ...testComponentOption) *graphIngestTestOwner {
	t.Helper()
	cfgJSON, err := json.Marshal(config)
	require.NoError(t, err)
	deps := testDependencies(t, client, append([]testComponentOption{withAuthority("c360", "test")}, opts...)...)
	if handler != nil {
		deps.Logger = slog.New(handler)
	}
	created, err := CreateGraphIngest(cfgJSON, deps)
	require.NoError(t, err)
	c := created.(*Component)
	owner := newGraphIngestTestOwner(c)
	defer owner.provisionalFinish(ctx, t)
	require.NoError(t, c.Initialize())
	registerMergeTestPayload(t, c)
	require.NoError(t, c.Start(owner.startContext(ctx)))
	owner.transfer()
	return owner
}

// startSettlementHelper starts the helper name against url, with env added to its environment, and waits until it
// reports graph-ingest started, within bound (none when bound is zero; see awaitSettlement).
func startSettlementHelper(ctx context.Context, t *testing.T, url, name string, bound time.Duration,
	env ...string) *prochost.Process {
	t.Helper()
	ready := filepath.Join(t.TempDir(), "ready")
	p, err := prochost.Start(t, name, append([]string{helperNATSURL + "=" + url, helperReady + "=" + ready}, env...)...)
	require.NoError(t, err)
	awaitSettlement(ctx, t, p, "graph-ingest started in helper "+name, bound,
		func(context.Context) (bool, error) {
			_, err := os.Stat(ready)
			return err == nil, nil
		},
		func(started bool) bool { return started })
	return p
}

// awaitSettlement polls observe within bound until done accepts what it saw. A zero bound adds no deadline of its own:
// the wait ends with ctx, so go test -timeout is the only deadline. With helper set, it stops at once and fails the
// test if the helper exits first: a helper that has exited cannot bring the condition about.
func awaitSettlement[T any](ctx context.Context, t *testing.T, helper *prochost.Process, what string,
	bound time.Duration, observe func(context.Context) (T, error), done func(T) bool) T {
	t.Helper()
	type observation struct {
		value  T
		exited bool
	}
	waitCtx := ctx
	if bound > 0 {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, bound)
		defer cancel()
	}
	seen, err := probe.Await(waitCtx, func(ctx context.Context) (observation, error) {
		if helper != nil && !helper.Alive() {
			return observation{exited: true}, nil
		}
		value, err := observe(ctx)
		return observation{value: value}, err
	}, func(o observation) bool { return o.exited || done(o.value) })
	require.NoError(t, err, "waiting for %s", what)
	require.False(t, seen.exited, "the helper exited before %s", what)
	return seen.value
}

// ingestDelivery is what the broker reports of graph-ingest's durable consumer on the ENTITY stream, in fields a
// failed wait prints.
type ingestDelivery struct {
	Deliveries      uint64 // deliveries the consumer made, redeliveries included
	DeliveredStream uint64 // the highest stream sequence delivered
	AckFloor        uint64 // every input up to this stream sequence is acknowledged
	AckPending      int    // inputs delivered and not yet acknowledged
	Redelivered     int    // of those, the ones delivered more than once
}

// ingestConsumer reads graph-ingest's durable consumer on the ENTITY stream from the broker.
func ingestConsumer(ctx context.Context, js jetstream.JetStream) (ingestDelivery, error) {
	consumer, err := js.Consumer(ctx, entityStream.name, restartConsumer)
	if err != nil {
		return ingestDelivery{}, err
	}
	info, err := consumer.Info(ctx)
	if err != nil {
		return ingestDelivery{}, err
	}
	return ingestDelivery{
		Deliveries: info.Delivered.Consumer, DeliveredStream: info.Delivered.Stream, AckFloor: info.AckFloor.Stream,
		AckPending: info.NumAckPending, Redelivered: info.NumRedelivered,
	}, nil
}

// graphState reads every entity in ENTITY_STATES, by key, with UpdatedAt zeroed and its statements grouped by their
// (subject, predicate, source) set, each set's statements in their stored order. Neither is state an input applied
// again may not change. UpdatedAt is the store's write time, not a statement. A set's position among the others is
// where the replace rule put it: the stored sets an arrival does not carry stay ahead of the sets it applies
// (graph.ReplaceBySource), so an input applied again moves its sets to the end. The order inside a set, which
// GetTriple's last tie-break reads, is the arrival's both times.
func graphState(ctx context.Context, t *testing.T, entities jetstream.KeyValue) map[string]graph.EntityState {
	t.Helper()
	keys, err := entities.Keys(ctx)
	require.NoError(t, err)
	state := make(map[string]graph.EntityState, len(keys))
	for _, key := range keys {
		entry, err := entities.Get(ctx, key)
		require.NoError(t, err)
		var entity graph.EntityState
		require.NoError(t, graph.UnmarshalEntityState(key, entry.Value(), &entity))
		entity.UpdatedAt = time.Time{}
		slices.SortStableFunc(entity.Triples, func(a, b message.Triple) int {
			return cmp.Or(strings.Compare(a.Subject, b.Subject), strings.Compare(a.Predicate, b.Predicate),
				strings.Compare(a.Source, b.Source))
		})
		state[key] = entity
	}
	return state
}

// requirePublishedStatementOnce fails unless entity holds the statement the test published, once.
func requirePublishedStatementOnce(t *testing.T, entity graph.EntityState) {
	t.Helper()
	var objects []any
	for _, triple := range entity.Triples {
		if triple.Predicate == settlementPredicate {
			objects = append(objects, triple.Object)
		}
	}
	require.Equal(t, []any{settlementObject}, objects, "the entity must hold the published statement once")
}

// TestIntegration_Settlement_ProcessKilledBetweenApplyAndAck holds graph-ingest-recovery, "Recovery on a file stream
// is redelivery", scenario "Process killed between apply and acknowledgement". graph-ingest runs in a helper process
// on a file-backed stream. In the first run its logger handler pauses for good on "Entity ingested", after the entity
// write and before the applied-sequence record, so the input it applies stays unacknowledged; the test kills that
// process and starts a second on the same stream and buckets, which is delivered the input again and acknowledges it.
// The graph is then as one application left it.
func TestIntegration_Settlement_ProcessKilledBetweenApplyAndAck(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), 180*time.Second)
	defer cancelOperation()
	const (
		entityID = "c360.test.wire.settlement.entity.001"
		guardKey = "c360.test.wire.settlement.entity.001/ENTITY" // entity ID, "/", stream name
	)

	url := shared.Reset(t)
	publisher := natsfixture.Open(t, url, openFixtureClient)
	js, err := publisher.JetStream()
	require.NoError(t, err)
	_, err = natsfixture.CreateStream(ctx, js, jetstream.FileStorage, entityStream.name, entityStream.subjects...)
	require.NoError(t, err)

	first := startSettlementHelper(ctx, t, url, settlementHeld, settlementStartBound)
	entities, err := js.KeyValue(ctx, graph.BucketEntityStates)
	require.NoError(t, err)
	guardRecords, err := js.KeyValue(ctx, graph.BucketGraphIngestAppliedSeq)
	require.NoError(t, err)
	seq := publishTriples(ctx, t, publisher, entityID, message.Triple{
		Subject: entityID, Predicate: settlementPredicate, Object: settlementObject, Timestamp: fixtureTime, Confidence: 1.0,
	})

	awaitSettlement(ctx, t, first, "the entity's write", settlementApplyBound,
		func(ctx context.Context) (jetstream.KeyValueEntry, error) { return entities.Get(ctx, entityID) },
		func(entry jetstream.KeyValueEntry) bool { return entry != nil })
	delivery, err := ingestConsumer(ctx, js)
	require.NoError(t, err)
	require.GreaterOrEqual(t, delivery.DeliveredStream, seq, "the input must have been delivered")
	require.Less(t, delivery.AckFloor, seq, "the input must not be acknowledged while its application is held")
	require.Equal(t, 1, delivery.AckPending, "the input must be pending acknowledgement")
	_, err = guardRecords.Get(ctx, guardKey)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound, "the held application must not have written its record")
	applied := graphState(ctx, t, entities)
	requirePublishedStatementOnce(t, applied[entityID])

	require.True(t, first.Alive(), "the first helper must still be running when the test kills it")
	require.NoError(t, first.Kill())
	waitCtx, cancelWait := context.WithTimeout(ctx, settlementStartBound)
	status, err := first.Wait(waitCtx)
	cancelWait()
	require.NoError(t, err)
	require.Equal(t, syscall.SIGKILL, status.Signal, "the first helper must have ended by the kill")

	second := startSettlementHelper(ctx, t, url, settlementPlain, settlementStartBound)
	delivery = awaitSettlement(ctx, t, second, "the redelivery's acknowledgement", settlementRedeliveryBound,
		func(ctx context.Context) (ingestDelivery, error) { return ingestConsumer(ctx, js) },
		func(d ingestDelivery) bool { return d.AckFloor >= seq && d.AckPending == 0 })
	require.GreaterOrEqual(t, delivery.Deliveries, uint64(2), "the input must have been delivered again")
	_, err = guardRecords.Get(ctx, guardKey)
	require.NoError(t, err, "the acknowledgement must follow the input's applied-sequence record")
	require.Equal(t, applied, graphState(ctx, t, entities),
		"the graph after the redelivery must equal the graph after one application")
}

// TestIntegration_Settlement_NewerInputAppliedFirstAfterRestart holds graph-ingest-recovery, "Recovery on a file
// stream is redelivery", scenario "A newer input is applied first after a restart". graph-ingest runs in a helper
// process on a file-backed stream with hierarchy inference on. In the first run its logger handler pauses for good on
// the first hierarchy container's birth, so input N, the entity's first, is held before its own entity write; the test
// kills that process and publishes input N+1 of the same entity. A second process is delivered N+1 at once and N only
// after the ack wait, so N+1 applies first and N is applied late: the entity holds both inputs' statements, the
// applied-sequence record stays at N+1, and the second process counted one late input and no dropped redelivery.
func TestIntegration_Settlement_NewerInputAppliedFirstAfterRestart(t *testing.T) {
	// Every wait below ends only with the test's context: go test -timeout is its one deadline.
	ctx := t.Context()
	const (
		entityID = "c360.test.wire.settlement.overtake.001"
		guardKey = "c360.test.wire.settlement.overtake.001/ENTITY" // entity ID, "/", stream name
		// The type container is the first of the entity's three containers the inference births: its 5-part type
		// prefix and "group".
		typeContainer = "c360.test.wire.settlement.overtake.group"
		olderObject   = "carried by N"
		newerObject   = "carried by N+1"
		olderPred     = "test.content.older"
		newerPred     = "test.content.newer"
	)

	url := shared.Reset(t)
	publisher := natsfixture.Open(t, url, openFixtureClient)
	js, err := publisher.JetStream()
	require.NoError(t, err)
	_, err = natsfixture.CreateStream(ctx, js, jetstream.FileStorage, entityStream.name, entityStream.subjects...)
	require.NoError(t, err)

	first := startSettlementHelper(ctx, t, url, overtakeHeld, 0)
	entities, err := js.KeyValue(ctx, graph.BucketEntityStates)
	require.NoError(t, err)
	guardRecords, err := js.KeyValue(ctx, graph.BucketGraphIngestAppliedSeq)
	require.NoError(t, err)
	seqN := publishTriples(ctx, t, publisher, entityID, message.Triple{
		Subject: entityID, Predicate: olderPred, Object: olderObject, Timestamp: fixtureTime, Confidence: 1.0,
	})

	// The container's birth commits before "entity created" is logged, where the first helper holds N for good.
	awaitSettlement(ctx, t, first, "the first container's birth", 0,
		func(ctx context.Context) (jetstream.KeyValueEntry, error) { return entities.Get(ctx, typeContainer) },
		func(entry jetstream.KeyValueEntry) bool { return entry != nil })
	_, err = entities.Get(ctx, entityID)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound, "the held input must not have written its entity")
	delivery, err := ingestConsumer(ctx, js)
	require.NoError(t, err)
	require.GreaterOrEqual(t, delivery.DeliveredStream, seqN, "N must have been delivered")
	require.Equal(t, 1, delivery.AckPending, "N must be pending acknowledgement")

	require.True(t, first.Alive(), "the first helper must still be running when the test kills it")
	require.NoError(t, first.Kill())
	status, err := first.Wait(ctx)
	require.NoError(t, err)
	require.Equal(t, syscall.SIGKILL, status.Signal, "the first helper must have ended by the kill")

	seqN1 := publishTriples(ctx, t, publisher, entityID, message.Triple{
		Subject: entityID, Predicate: newerPred, Object: newerObject, Timestamp: fixtureTime.Add(time.Second),
		Confidence: 1.0,
	})
	countersPath := filepath.Join(t.TempDir(), "counters.json")
	second := startSettlementHelper(ctx, t, url, overtakePlain, 0, helperCounters+"="+countersPath)

	// N+1 overtakes N: the entity's first write is N+1's. Were N delivered first, this would find N's statement.
	born := awaitSettlement(ctx, t, second, "the entity's first write", 0,
		func(ctx context.Context) (jetstream.KeyValueEntry, error) { return entities.Get(ctx, entityID) },
		func(entry jetstream.KeyValueEntry) bool { return entry != nil })
	var bornState graph.EntityState
	require.NoError(t, graph.UnmarshalEntityState(entityID, born.Value(), &bornState))
	require.Equal(t, []any{newerObject}, objectsOf(bornState, newerPred), "the entity's first write must be N+1's")
	require.Empty(t, objectsOf(bornState, olderPred),
		"N must come back after N+1 applied; it came back first, so the overtake did not happen")

	awaitSettlement(ctx, t, second, "N's late application and acknowledgement", 0,
		func(ctx context.Context) (ingestDelivery, error) { return ingestConsumer(ctx, js) },
		func(d ingestDelivery) bool { return d.AckFloor >= seqN1 && d.AckPending == 0 })
	final := graphState(ctx, t, entities)[entityID]
	require.Equal(t, []any{olderObject}, objectsOf(final, olderPred), "N's statement must be applied late")
	require.Equal(t, []any{newerObject}, objectsOf(final, newerPred), "N+1's statement must stay")
	record, err := guardRecords.Get(ctx, guardKey)
	require.NoError(t, err)
	stored, ok := decodeGuardRecord(record.Value())
	require.True(t, ok, "the applied-sequence record must decode")
	require.Equal(t, seqN1, stored.seq, "a late input must not move the applied-sequence record")

	require.True(t, second.Alive(), "the second helper must still be running when the test stops it")
	require.NoError(t, second.Signal(syscall.SIGTERM))
	status, err = second.Wait(ctx)
	require.NoError(t, err)
	require.Equal(t, 0, status.Code, "the second helper must write its counters and exit cleanly")
	data, err := os.ReadFile(countersPath)
	require.NoError(t, err)
	var counters map[string]float64
	require.NoError(t, json.Unmarshal(data, &counters))
	late, gathered := counters["semengine_graph_ingest_late_inputs_total"]
	require.True(t, gathered, "the second helper must gather semengine_graph_ingest_late_inputs_total")
	require.Equal(t, 1.0, late, "the second helper must count N as one late input")
	require.Equal(t, 0.0, counters["semengine_graph_ingest_redeliveries_dropped_total"],
		"no input may be dropped as a redelivery")
}
