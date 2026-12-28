//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/payloadfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/internal/harness/semantictest"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/errs"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	"github.com/c360studio/semengine/types"
)

// otherSource is a writer other than the rules: a remove or an update leaves
// its statements alone.
const otherSource = "sensor-feed"

var writerTestEntityType = message.Type{Domain: "test", Category: "drone", Version: "v1"}

// graphStack is a real graph-ingest on the package's shared server, the writer
// under test, the mutation client and exact reader the test seeds and reads
// entities with, and the connection they share.
type graphStack struct {
	client    *natsclient.Client
	writer    *tripleWriter
	mutations *graphmutation.Client
	reader    *graph.ExactEntityReader
	// stopIngest stops the graph-ingest the stack started; startGraphIngest
	// starts another over what it stored.
	stopIngest func()
}

// startGraphStack starts the stack; graph-ingest's payload registry holds the
// message payloads, the writer test's entity type and what each of
// registrations registers.
func startGraphStack(t *testing.T, registrations ...func(*payloadregistry.Registry) error) graphStack {
	t.Helper()
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	js, err := client.JetStream()
	require.NoError(t, err)
	// graph-ingest's default input port reads the ENTITY stream; it creates
	// ENTITY_STATES itself.
	_, err = natsfixture.CreateStream(t.Context(), js, jetstream.FileStorage, "ENTITY", "entity.>")
	require.NoError(t, err)
	stopIngest := startGraphIngest(t, client, registrations...)

	writer, err := newTripleWriter(client)
	require.NoError(t, err)
	mutations, err := graphmutation.NewClient(client, time.Hour)
	require.NoError(t, err)
	reader, err := graph.NewExactEntityReader(client, 0)
	require.NoError(t, err)
	return graphStack{client: client, writer: writer, mutations: mutations, reader: reader, stopIngest: stopIngest}
}

// startGraphIngest starts a graph-ingest on client, over what an earlier one
// stored, with startGraphStack's payload registry, and returns its stop, which
// the test's end calls if the test has not.
func startGraphIngest(t *testing.T, client *natsclient.Client, registrations ...func(*payloadregistry.Registry) error) (stop func()) {
	t.Helper()
	registry := payloadfixture.NewWithSubset(t, append([]func(*payloadregistry.Registry) error{
		message.RegisterPayloads,
	}, registrations...)...)
	payloadfixture.RegisterTestType(t, registry, writerTestEntityType)
	configJSON, err := json.Marshal(graphingest.DefaultConfig())
	require.NoError(t, err)
	created, err := graphingest.CreateGraphIngest(configJSON, component.Dependencies{
		NATSClient: client, PayloadRegistry: registry, MetricsRegistry: metric.NewMetricsRegistry(),
		// graph-ingest refuses any subject outside its deployment authority,
		// which must match the tests' entity IDs.
		Platform: types.PlatformMeta{Org: "c360", Platform: "platform1"},
	})
	require.NoError(t, err)
	ingest := created.(component.LifecycleComponent)
	require.NoError(t, ingest.Initialize())
	require.NoError(t, ingest.Start(t.Context()))
	var once sync.Once
	stopOnce := func(ctx context.Context) {
		once.Do(func() {
			if err := ingest.Stop(ctx); err != nil {
				t.Errorf("stop graph-ingest: %v", err)
			}
		})
	}
	// Registered after natsfixture.Open's close, so it runs before it.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		stopOnce(ctx)
	})
	return func() {
		ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
		defer cancel()
		stopOnce(ctx)
	}
}

// create births id holding the given statements, each under otherSource, and
// returns its revision. It returns only after the entity is committed.
func (s graphStack) create(t *testing.T, id string, statements ...message.Triple) uint64 {
	t.Helper()
	now := time.Now()
	triples := []message.Triple{{Predicate: conditionPredicate, Object: "seeded"}}
	triples = append(triples, statements...)
	for i := range triples {
		triples[i].Subject, triples[i].Source, triples[i].Timestamp, triples[i].Confidence = id, otherSource, now, 1
	}
	created, err := s.mutations.Create(t.Context(), graph.CreateEntityRequest{
		Entity:  &graph.EntityState{ID: id, MessageType: writerTestEntityType, UpdatedAt: now},
		Triples: triples,
	})
	require.NoError(t, err)
	return created.KVRevision
}

func (s graphStack) read(t *testing.T, id string) *graph.ExactEntity {
	t.Helper()
	exact, err := s.reader.ReadExactEntity(t.Context(), id)
	require.NoError(t, err)
	return exact
}

// statementsOf returns id's statements of predicate, as stored.
func (s graphStack) statementsOf(t *testing.T, id, predicate string) []message.Triple {
	t.Helper()
	var held []message.Triple
	for _, statement := range s.read(t, id).Entity.Triples {
		if statement.Predicate == predicate {
			held = append(held, statement)
		}
	}
	return held
}

func requireEntityNotFound(t *testing.T, err error) {
	t.Helper()
	var classified *errs.ClassifiedError
	require.True(t, errors.As(err, &classified), "a classified error: %v", err)
	assert.Equal(t, errs.ErrorInvalid, classified.Class)
	assert.Equal(t, graph.ErrorCodeEntityNotFound, classified.Code)
}

// Requirements: rule-actions/"An add appends the rule's statement", "A remove
// clears only what rules wrote", "An update replaces in one write", and "A
// handler changes the world through its outputs" (the source a statement
// carries), against a real graph-ingest.
func TestTripleWriter(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t)
	entity := func(serial string) string {
		return semantictest.EntityID(t, "c360", "platform1", "robotics", "mav1", "drone", serial)
	}

	t.Run("add appends under rule_engine, and a repeat changes nothing", func(t *testing.T) {
		id := entity("101")
		s.create(t, id)
		before := time.Now()
		require.NoError(t, s.writer.add(t.Context(), "rule-1", id, declaredPredicate, "on"))
		added := s.read(t, id)
		held := s.statementsOf(t, id, declaredPredicate)
		require.Len(t, held, 1)
		assert.Equal(t, "on", held[0].Object)
		assert.Equal(t, "rule_engine", held[0].Source)
		assert.Equal(t, 1.0, held[0].Confidence)
		assert.False(t, held[0].Timestamp.Before(before.Truncate(time.Second)), "timestamp %s is set", held[0].Timestamp)

		require.NoError(t, s.writer.add(t.Context(), "rule-1", id, declaredPredicate, "on"))
		assert.Equal(t, added.KVRevision, s.read(t, id).KVRevision, "the repeat wrote nothing")
		assert.Len(t, s.statementsOf(t, id, declaredPredicate), 1)
	})

	t.Run("an absent entity fails every write and is not created", func(t *testing.T) {
		id := entity("102")
		requireEntityNotFound(t, s.writer.add(t.Context(), "rule-1", id, declaredPredicate, "on"))
		requireEntityNotFound(t, s.writer.remove(t.Context(), "rule-1", id, declaredPredicate))
		requireEntityNotFound(t, s.writer.replace(t.Context(), "rule-1", id, declaredPredicate, "on"))
		_, err := s.reader.ReadExactEntity(t.Context(), id)
		requireEntityNotFound(t, err)
	})

	t.Run("remove clears the rule's statement and leaves another source's", func(t *testing.T) {
		id := entity("103")
		s.create(t, id, message.Triple{Predicate: declaredPredicate, Object: "theirs"})
		require.NoError(t, s.writer.add(t.Context(), "rule-1", id, declaredPredicate, "ours"))
		require.Len(t, s.statementsOf(t, id, declaredPredicate), 2)

		require.NoError(t, s.writer.remove(t.Context(), "rule-1", id, declaredPredicate))
		held := s.statementsOf(t, id, declaredPredicate)
		require.Len(t, held, 1)
		assert.Equal(t, otherSource, held[0].Source)
		assert.Equal(t, "theirs", held[0].Object)
	})

	t.Run("remove over an empty predicate succeeds", func(t *testing.T) {
		id := entity("104")
		revision := s.create(t, id)
		require.NoError(t, s.writer.remove(t.Context(), "rule-1", id, declaredPredicate))
		assert.Equal(t, revision, s.read(t, id).KVRevision)
	})

	t.Run("remove over only another source's statements fails and writes nothing", func(t *testing.T) {
		id := entity("105")
		revision := s.create(t, id, message.Triple{Predicate: declaredPredicate, Object: "theirs"})
		err := s.writer.remove(t.Context(), "rule-1", id, declaredPredicate)
		require.Error(t, err)
		assert.True(t, errs.IsInvalid(err), "classified invalid: %v", err)
		assert.ErrorContains(t, err, declaredPredicate)
		assert.ErrorContains(t, err, otherSource)
		assert.Equal(t, revision, s.read(t, id).KVRevision, "the revision is unchanged")
		assert.Len(t, s.statementsOf(t, id, declaredPredicate), 1)
	})

	t.Run("update over a held value is one write and leaves another source's", func(t *testing.T) {
		id := entity("106")
		s.create(t, id, message.Triple{Predicate: declaredPredicate, Object: "theirs"})
		require.NoError(t, s.writer.add(t.Context(), "rule-1", id, declaredPredicate, "old"))
		revision := s.read(t, id).KVRevision

		require.NoError(t, s.writer.replace(t.Context(), "rule-1", id, declaredPredicate, "new"))
		updated := s.read(t, id)
		assert.Equal(t, revision+1, updated.KVRevision, "exactly one write")
		bySource := map[string][]any{}
		for _, statement := range s.statementsOf(t, id, declaredPredicate) {
			bySource[statement.Source] = append(bySource[statement.Source], statement.Object)
		}
		assert.Equal(t, map[string][]any{"rule_engine": {"new"}, otherSource: {"theirs"}}, bySource)
		got := updated.Entity.GetTriple(declaredPredicate)
		require.NotNil(t, got)
		assert.Equal(t, "new", got.Object)
	})
}
