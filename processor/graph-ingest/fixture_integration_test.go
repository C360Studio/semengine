//go:build integration

package graphingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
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

// fixtureClientTimeout is the fixture client's request timeout.
const fixtureClientTimeout = 15 * time.Second

// Tests whose work reaches JetStream take probe.WithoutDefaultTimeout(t.Context()): Start acquires its
// buckets and consumers through JetStream calls. KV reads and writes keep natsclient's own 5 s per
// operation, the component's limit, so a broker slower than that fails these tests as it would fail ingest.

// wireRequestTimeout limits one request a test sends the component over the broker. It is out of reach:
// go test -timeout is the deadline that fails a request nothing answers.
const wireRequestTimeout = time.Hour

// openFixtureClient opens a natsclient.Client with no reconnects and no health monitor. It
// is the open function this package gives natsfixture.Open, which bounds it and closes it
// on cleanup.
func openFixtureClient(ctx context.Context, url string) (*natsclient.Client, func(context.Context) error, error) {
	client, err := natsclient.NewClient(url,
		natsclient.WithTimeout(fixtureClientTimeout),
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

// fixtureStream is a stream the fixture creates and owns.
type fixtureStream struct {
	name     string
	subjects []string
}

// entityStream is the ENTITY stream on entity.> that DefaultConfig's input port reads.
var entityStream = fixtureStream{name: "ENTITY", subjects: []string{"entity.>"}}

// newFixtureClient returns, for t, the package's shared broker reset for t, a client
// connected through natsfixture.Open, and the streams created on it. The client's Close
// runs on cleanup under a bounded context before the reset's connection check.
func newFixtureClient(t *testing.T, streams ...fixtureStream) *natsclient.Client {
	t.Helper()
	client := natsfixture.Open(t, shared.Reset(t), openFixtureClient)
	js, err := client.JetStream()
	if err != nil {
		t.Fatalf("JetStream: %v", err)
	}
	for _, s := range streams {
		if _, err := natsfixture.CreateStream(t.Context(), js, jetstream.FileStorage, s.name, s.subjects...); err != nil {
			t.Fatalf("CreateStream %s: %v", s.name, err)
		}
	}
	return client
}

// startBatchTestComponent starts graph-ingest with its default configuration on a
// fixture broker under the c360.test authority. Nothing more is waited for after
// Start: Start returns only once start has provisioned the buckets and bound the
// consumers and handlers.
func startBatchTestComponent(ctx context.Context, t *testing.T) (*Component, *graphIngestTestOwner) {
	t.Helper()

	natsClient := newFixtureClient(t, entityStream)

	config := DefaultConfig()
	deps := testDependencies(t, natsClient, withAuthority("c360", "test"))

	configJSON, err := json.Marshal(config)
	require.NoError(t, err)

	comp, err := CreateGraphIngest(configJSON, deps)
	require.NoError(t, err)

	c := comp.(*Component)
	owner := newGraphIngestTestOwner(c)
	defer owner.provisionalFinish(ctx, t)
	require.NoError(t, c.Initialize())
	require.NoError(t, c.Start(owner.startContext(ctx)))

	owner.transfer()
	return c, owner
}

// startPrefixTestComponent starts graph-ingest with its default configuration on a
// fixture broker under the authority opts give, and returns its client for prefix
// queries. Start returns only once the query handlers are subscribed, so nothing more
// is waited for, as in startBatchTestComponent.
func startPrefixTestComponent(ctx context.Context, t *testing.T, opts ...testComponentOption) (*Component, *natsclient.Client, *graphIngestTestOwner) {
	t.Helper()
	nc := newFixtureClient(t, entityStream)
	c, owner := startPrefixTestComponentOn(ctx, t, nc, opts...)
	return c, nc, owner
}

// startPrefixTestComponentOn is startPrefixTestComponent on a broker that is already in use, so a
// second graph-ingest can take over what a stopped one stored.
func startPrefixTestComponentOn(ctx context.Context, t *testing.T, nc *natsclient.Client, opts ...testComponentOption) (*Component, *graphIngestTestOwner) {
	t.Helper()

	config := DefaultConfig()
	deps := testDependencies(t, nc, opts...)
	configJSON, err := json.Marshal(config)
	require.NoError(t, err)

	comp, err := CreateGraphIngest(configJSON, deps)
	require.NoError(t, err)

	c := comp.(*Component)
	owner := newGraphIngestTestOwner(c)
	defer owner.provisionalFinish(ctx, t)
	require.NoError(t, c.Initialize())
	require.NoError(t, c.Start(owner.startContext(ctx)))

	owner.transfer()
	return c, owner
}

// seedPrefixEntity writes a minimal entity to the KV bucket through CreateEntity so
// it shows up in prefix queries.
func seedPrefixEntity(t *testing.T, ctx context.Context, c *Component, id string) {
	t.Helper()
	entity := &graph.EntityState{
		ID:          id,
		MessageType: testEntityType(),
		Triples: withTestMetadata(
			message.Triple{Subject: id, Predicate: "test.entity.attribute", Object: "val", Timestamp: time.Now()},
		),
		UpdatedAt: time.Now(),
	}
	require.NoError(t, c.birth(ctx, entity))
}
