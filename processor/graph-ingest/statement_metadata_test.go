package graphingest

// Statement metadata on the stream lane: a Graphable payload's statement without a Source or
// Timestamp takes the message envelope's, a message whose envelope cannot supply a needed
// value is refused as poison, a message carrying a reserved source is refused as poison, and
// so is a message carrying no statement. Each stream-lane test drives the input lane Start
// builds for the entity_stream port, with a real keyed ingest pool behind it. The mutation
// lane, by contrast, accepts the reserved sources.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// streamLaneMsg is a jetstream.Msg carrying one published message. Its disposition (ack,
// nak or term, a nak with its wait as nakNamed writes it) is sent on settled, which is how a test waits for the
// pool to finish it.
type streamLaneMsg struct {
	data    []byte
	seq     uint64
	settled chan string
	// delivered is how many times the server has delivered the message, this delivery included.
	delivered uint64
}

func newStreamLaneMsg(data []byte, seq uint64) *streamLaneMsg {
	return &streamLaneMsg{data: data, seq: seq, settled: make(chan string, 4), delivered: 1}
}

func (m *streamLaneMsg) Metadata() (*jetstream.MsgMetadata, error) {
	return &jetstream.MsgMetadata{
		Stream:   "ENTITY",
		Sequence: jetstream.SequencePair{Stream: m.seq, Consumer: m.seq},
		// The server counts deliveries from one, and the settlement helper refuses a delivery
		// reporting none.
		NumDelivered: m.delivered,
		Timestamp:    time.Now(),
	}, nil
}
func (m *streamLaneMsg) Data() []byte                    { return m.data }
func (*streamLaneMsg) Headers() nats.Header              { return nil }
func (*streamLaneMsg) Subject() string                   { return "entity.statement-metadata" }
func (*streamLaneMsg) Reply() string                     { return "" }
func (m *streamLaneMsg) Ack() error                      { m.settled <- "ack"; return nil }
func (m *streamLaneMsg) DoubleAck(context.Context) error { m.settled <- "ack"; return nil }
func (m *streamLaneMsg) Nak() error                      { m.settled <- "nak"; return nil }
func (m *streamLaneMsg) NakWithDelay(d time.Duration) error {
	m.settled <- nakNamed(d)
	return nil
}
func (*streamLaneMsg) InProgress() error             { return nil }
func (m *streamLaneMsg) Term() error                 { m.settled <- "term"; return nil }
func (m *streamLaneMsg) TermWithReason(string) error { m.settled <- "term"; return nil }

// startStreamLane builds the input lane Start builds for the entity_stream port
// (setupJetStreamConsumer), over a real keyed ingest pool and the mock entity bucket, and
// returns it. Each test hands it messages through deliver, as the port's consumer does.
func startStreamLane(t *testing.T, opts ...testComponentOption) (*Component, *inputLane) {
	t.Helper()
	c, _ := createTestComponentWithMockKVBucket(t, append([]testComponentOption{withAuthority("c360", "test")}, opts...)...)
	registerMergeTestPayload(t, c)
	if err := c.buildIngestPool(t.Context()); err != nil {
		t.Fatalf("buildIngestPool: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.ingestPool.Shutdown(ctx); err != nil {
			t.Errorf("ingest pool Shutdown: %v", err)
		}
	})
	return c, &inputLane{
		c:         c,
		pool:      c.ingestPool,
		consumer:  testConsumer,
		heartbeat: testHeartbeat,
		// The stream's creation time on the server: any time that is not zero.
		generation: uint64(time.Unix(1, 0).UnixNano()),
		// The default entity_stream port's subject (DefaultConfig).
		subject: "entity.>",
	}
}

// streamLaneData encodes a Graphable payload in an envelope from source, as a producer
// publishes it.
func streamLaneData(t *testing.T, payload *mergeTestGraphable, source string, opts ...message.Option) []byte {
	t.Helper()
	data, err := json.Marshal(message.NewBaseMessage(payload.Schema(), payload, source, opts...))
	if err != nil {
		t.Fatalf("encode stream message: %v", err)
	}
	return data
}

// deliverStreamLane hands one message to the input lane and returns its disposition.
func deliverStreamLane(t *testing.T, lane *inputLane, data []byte, seq uint64) string {
	t.Helper()
	msg := newStreamLaneMsg(data, seq)
	lane.deliver(t.Context(), msg)
	return <-msg.settled
}

// storedRevision returns the entity's stored bytes and revision, or ok false when the
// bucket holds no entry for it.
func storedRevision(t *testing.T, c *Component, entityID string) (value []byte, revision uint64, ok bool) {
	t.Helper()
	entry, err := c.entityBucket.Get(context.Background(), entityID)
	if err != nil {
		if natsclient.IsKVNotFoundError(err) {
			return nil, 0, false
		}
		t.Fatalf("read entity %s: %v", entityID, err)
	}
	return entry.Value, entry.Revision, true
}

// storedStatement returns the stored statement of entity with predicate, failing the test
// when there is not exactly one.
func storedStatement(t *testing.T, entity *graph.EntityState, predicate string) message.Triple {
	t.Helper()
	var found []message.Triple
	for _, triple := range entity.Triples {
		if triple.Predicate == predicate {
			found = append(found, triple)
		}
	}
	if len(found) != 1 {
		t.Fatalf("stored statements with predicate %s: %d, want 1: %v", predicate, len(found), entity.Triples)
	}
	return found[0]
}

// assertInvalidRequest checks that err is an invalid_request-class error whose text names
// every one of names.
func assertInvalidRequest(t *testing.T, err error, names ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("decodeEntity accepted the message; want an invalid_request refusal")
	}
	var classified *errs.ClassifiedError
	if !errors.As(err, &classified) || classified.Class != errs.ErrorInvalid || classified.Code != graph.ErrorCodeInvalidRequest {
		t.Fatalf("refusal is not invalid_request-class: %v", err)
	}
	for _, name := range names {
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("refusal %q does not name %q", err.Error(), name)
		}
	}
}

func TestGraphableLaneStampsFromEnvelope(t *testing.T) {
	c, lane := startStreamLane(t)
	const entityID = "c360.test.stamp.lane.entity.001"
	// The wire carries the envelope's creation time in milliseconds.
	created := time.UnixMilli(1_790_000_000_000)
	own := time.UnixMilli(1_780_000_000_000)
	payload := &mergeTestGraphable{entityID: entityID, triples: []message.Triple{
		{Subject: entityID, Predicate: "stamp.state.bare", Object: "a", Confidence: 1},
		{Subject: entityID, Predicate: "stamp.state.sourced", Object: "b", Source: "relay-origin", Confidence: 1},
		{Subject: entityID, Predicate: "stamp.state.timed", Object: "c", Timestamp: own, Confidence: 1},
		{Subject: entityID, Predicate: "stamp.state.own", Object: "d", Source: "relay-origin", Timestamp: own, Confidence: 1},
	}}

	if got := deliverStreamLane(t, lane, streamLaneData(t, payload, "stamp-producer", message.WithTime(created)), 1); got != "ack" {
		t.Fatalf("disposition = %s, want ack", got)
	}

	stored := storedEntity(t, c, entityID)
	for _, want := range []struct {
		predicate string
		source    string
		at        time.Time
	}{
		{"stamp.state.bare", "stamp-producer", created},
		{"stamp.state.sourced", "relay-origin", created},
		{"stamp.state.timed", "stamp-producer", own},
		{"stamp.state.own", "relay-origin", own},
	} {
		got := storedStatement(t, stored, want.predicate)
		if got.Source != want.source || !got.Timestamp.Equal(want.at) {
			t.Errorf("%s stored with source %q at %s, want %q at %s",
				want.predicate, got.Source, got.Timestamp, want.source, want.at)
		}
	}
}

func TestGraphableLaneRefusesWithoutEnvelopeMetadata(t *testing.T) {
	at := time.UnixMilli(1_790_000_000_000)
	tests := []struct {
		name    string
		source  string
		opts    []message.Option
		triples func(entityID string) []message.Triple
		field   string
		reason  string
	}{
		{
			name:   "no envelope source",
			source: "",
			triples: func(entityID string) []message.Triple {
				return []message.Triple{
					{Subject: entityID, Predicate: "stamp.state.first", Object: "a", Source: "own-source", Confidence: 1},
					{Subject: entityID, Predicate: "stamp.state.second", Object: "b", Confidence: 1},
				}
			},
			field:  "source",
			reason: "missing_source",
		},
		{
			name:   "no envelope creation time",
			source: "stamp-producer",
			opts:   []message.Option{message.WithTime(time.Time{})},
			triples: func(entityID string) []message.Triple {
				return []message.Triple{
					{Subject: entityID, Predicate: "stamp.state.first", Object: "a", Timestamp: at, Confidence: 1},
					{Subject: entityID, Predicate: "stamp.state.second", Object: "b", Confidence: 1},
				}
			},
			field:  "timestamp",
			reason: "missing_timestamp",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, lane := startStreamLane(t)
			const entityID = "c360.test.stamp.refuse.entity.001"
			data := streamLaneData(t, &mergeTestGraphable{entityID: entityID, triples: tt.triples(entityID)}, tt.source, tt.opts...)

			var logs bytes.Buffer
			c.logger = slog.New(slog.NewTextHandler(&logs, nil))
			counter := c.predicateContractRejections.WithLabelValues("graphable", tt.reason)
			before := testutil.ToFloat64(counter)

			if got := deliverStreamLane(t, lane, data, 1); got != "term" {
				t.Errorf("disposition = %s, want term", got)
			}
			if got := testutil.ToFloat64(counter); got != before+1 {
				t.Errorf("predicate_contract_rejections_total{lane=graphable,reason=%s} = %v, want %v", tt.reason, got, before+1)
			}
			logLine := logs.String()
			for _, want := range []string{"level=WARN", "lane=graphable", "field=" + tt.field, "reason=" + tt.reason, "triple_index=1"} {
				if !strings.Contains(logLine, want) {
					t.Errorf("rejection log %q lacks %q", logLine, want)
				}
			}
			if _, _, ok := storedRevision(t, c, entityID); ok {
				t.Errorf("entity %s stored from a refused message", entityID)
			}

			_, err := c.decodeEntity("entity.statement-metadata", data)
			assertInvalidRequest(t, err, "triple[1]", tt.field)
		})
	}

	// A statement that carries its own value needs nothing from the envelope: with every
	// statement sourced, an envelope without a source is admitted.
	t.Run("statements carry their own", func(t *testing.T) {
		c, lane := startStreamLane(t)
		const entityID = "c360.test.stamp.admit.entity.001"
		payload := &mergeTestGraphable{entityID: entityID, triples: []message.Triple{
			{Subject: entityID, Predicate: "stamp.state.first", Object: "a", Source: "own-source", Timestamp: at, Confidence: 1},
		}}
		if got := deliverStreamLane(t, lane, streamLaneData(t, payload, ""), 1); got != "ack" {
			t.Fatalf("disposition = %s, want ack", got)
		}
		got := storedStatement(t, storedEntity(t, c, entityID), "stamp.state.first")
		if got.Source != "own-source" || !got.Timestamp.Equal(at) {
			t.Errorf("stored with source %q at %s, want own-source at %s", got.Source, got.Timestamp, at)
		}
	})
}

func TestStreamLaneRefusesReservedSource(t *testing.T) {
	tests := []struct {
		name     string
		envelope string
		reserved message.Triple
		source   string
	}{
		{
			name:     "statement names graph-ingest-hierarchy",
			envelope: "stamp-producer",
			reserved: message.Triple{Predicate: "stamp.state.reserved", Object: "x", Source: graph.SourceHierarchy, Confidence: 1},
			source:   graph.SourceHierarchy,
		},
		{
			name:     "envelope source is semengine-lifecycle",
			envelope: graph.SourceLifecycle,
			reserved: message.Triple{Predicate: "stamp.state.reserved", Object: "x", Confidence: 1},
			source:   graph.SourceLifecycle,
		},
		{
			name:     "statement names rule_engine",
			envelope: "stamp-producer",
			reserved: message.Triple{Predicate: "stamp.state.reserved", Object: "x", Source: "rule_engine", Confidence: 1},
			source:   "rule_engine",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, lane := startStreamLane(t)
			const entityID = "c360.test.stamp.reserved.entity.001"
			created := time.UnixMilli(1_790_000_000_000)

			// The entity exists before the refused message arrives.
			seed := &mergeTestGraphable{entityID: entityID, triples: []message.Triple{
				{Subject: entityID, Predicate: "stamp.state.kept", Object: "before", Confidence: 1},
			}}
			if got := deliverStreamLane(t, lane, streamLaneData(t, seed, "stamp-producer", message.WithTime(created)), 1); got != "ack" {
				t.Fatalf("seed disposition = %s, want ack", got)
			}
			beforeValue, beforeRevision, ok := storedRevision(t, c, entityID)
			if !ok {
				t.Fatalf("seed message stored no entity %s", entityID)
			}

			reserved := tt.reserved
			reserved.Subject = entityID
			// Statement 0 names its own source, so only statement 1 can carry a reserved one.
			payload := &mergeTestGraphable{entityID: entityID, triples: []message.Triple{
				{Subject: entityID, Predicate: "stamp.state.kept", Object: "after", Source: "stamp-producer", Confidence: 1},
				reserved,
			}}
			data := streamLaneData(t, payload, tt.envelope, message.WithTime(created.Add(time.Second)))

			counter := c.predicateContractRejections.WithLabelValues("graphable", "reserved_source")
			before := testutil.ToFloat64(counter)
			if got := deliverStreamLane(t, lane, data, 2); got != "term" {
				t.Errorf("disposition = %s, want term", got)
			}
			if got := testutil.ToFloat64(counter); got != before+1 {
				t.Errorf("predicate_contract_rejections_total{lane=graphable,reason=reserved_source} = %v, want %v", got, before+1)
			}
			afterValue, afterRevision, _ := storedRevision(t, c, entityID)
			if afterRevision != beforeRevision || !bytes.Equal(afterValue, beforeValue) {
				t.Errorf("entity changed by a refused message: revision %d -> %d", beforeRevision, afterRevision)
			}

			_, err := c.decodeEntity("entity.statement-metadata", data)
			assertInvalidRequest(t, err, "triple[1]", tt.source, "rule processor")
		})
	}
}

// Requirement: graph-entity-writes/The mutation lane accepts reserved sources
func TestMutationLaneAcceptsReservedSource(t *testing.T) {
	for _, source := range []string{"semengine-lifecycle", "rule_engine"} {
		t.Run(source, func(t *testing.T) {
			c, _ := createTestComponentWithMockKVBucket(t, withAuthority("acme", "ops"))
			const entityID = "acme.ops.robotics.gcs.drone.040"
			created := createCanonicalEntity(t, c, entityID, []message.Triple{
				canonicalTriple(entityID, "test.state.seed", "seeded"),
			})
			owned := func(predicate string, object any) message.Triple {
				return message.Triple{Subject: entityID, Predicate: predicate, Object: object, Source: source, Timestamp: fixtureTime, Confidence: 1}
			}

			data, err := c.handleCanonicalAppend(t.Context(), mustCanonicalJSON(t, graph.AppendTriplesRequest{
				Triples: []message.Triple{owned("test.state.appended", "added")},
			}))
			if err != nil {
				t.Fatalf("append under %s refused: %v", source, err)
			}
			var appended graph.AppendTriplesResponse
			if err := json.Unmarshal(data, &appended); err != nil {
				t.Fatalf("decode append response: %v", err)
			}
			if len(appended.Results) != 1 || appended.Results[0].Outcome != graph.MutationApplied {
				t.Fatalf("append results = %#v, want one applied", appended.Results)
			}

			data, err = c.handleCanonicalReconcile(t.Context(), mustCanonicalJSON(t, graph.ReconcilePredicatesRequest{
				EntityID: entityID, ExpectedRevision: appended.Results[0].KVRevision, Source: source,
				Predicates: []string{"test.state.replaced"}, Desired: []message.Triple{owned("test.state.replaced", "new")},
			}))
			if err != nil {
				t.Fatalf("reconcile under %s refused: %v", source, err)
			}
			var reconciled graph.EntityMutationResponse
			if err := json.Unmarshal(data, &reconciled); err != nil {
				t.Fatalf("decode reconcile response: %v", err)
			}
			if reconciled.Outcome != graph.MutationApplied || reconciled.KVRevision <= created.KVRevision {
				t.Fatalf("reconcile response = %#v, want applied above revision %d", reconciled, created.KVRevision)
			}

			stored := storedEntity(t, c, entityID)
			for _, predicate := range []string{"test.state.appended", "test.state.replaced"} {
				if got := storedStatement(t, stored, predicate); got.Source != source {
					t.Errorf("%s stored with source %q, want %q", predicate, got.Source, source)
				}
			}
		})
	}
}

// TestStreamLaneRefusesEmptyArrival: a stream message that carries no statement gives the
// statements graph-ingest derives no time to take, so it is refused as poison, counted, and
// nothing of it is stored: neither a birth nor an existing entity's message type or storage
// reference.
func TestStreamLaneRefusesEmptyArrival(t *testing.T) {
	created := time.UnixMilli(1_790_000_000_000)

	t.Run("a new entity", func(t *testing.T) {
		c, lane := startStreamLane(t)
		const entityID = "c360.test.stamp.empty.entity.001"
		data := streamLaneData(t, &mergeTestGraphable{entityID: entityID}, "stamp-producer", message.WithTime(created))

		var logs bytes.Buffer
		c.logger = slog.New(slog.NewTextHandler(&logs, nil))
		counter := c.predicateContractRejections.WithLabelValues("graphable", "no_statement")
		before := testutil.ToFloat64(counter)

		if got := deliverStreamLane(t, lane, data, 1); got != "term" {
			t.Errorf("disposition = %s, want term", got)
		}
		if got := testutil.ToFloat64(counter); got != before+1 {
			t.Errorf("predicate_contract_rejections_total{lane=graphable,reason=no_statement} = %v, want %v", got, before+1)
		}
		logLine := logs.String()
		for _, want := range []string{"level=WARN", "lane=graphable", "field=triples", "reason=no_statement"} {
			if !strings.Contains(logLine, want) {
				t.Errorf("rejection log %q lacks %q", logLine, want)
			}
		}
		if _, _, ok := storedRevision(t, c, entityID); ok {
			t.Errorf("entity %s stored from a refused message", entityID)
		}

		_, err := c.decodeEntity("entity.statement-metadata", data)
		assertInvalidRequest(t, err, "no statement")
	})

	// An arrival with no statement for an existing entity would otherwise replace its message
	// type: the entity is stored under another type than the arrival's.
	t.Run("an existing entity's message type", func(t *testing.T) {
		c, lane := startStreamLane(t)
		const entityID = "c360.test.stamp.empty.entity.002"
		seed := graph.EntityState{
			ID:          entityID,
			MessageType: testEntityType(),
			Triples: []message.Triple{
				{Subject: entityID, Predicate: "stamp.state.kept", Object: "before", Source: "stamp-producer", Timestamp: created, Confidence: 1},
			},
			UpdatedAt: created,
		}
		encoded, err := graph.MarshalEntityState(&seed)
		if err != nil {
			t.Fatalf("encode seed entity: %v", err)
		}
		if _, err := c.entityBucket.Put(t.Context(), entityID, encoded); err != nil {
			t.Fatalf("store seed entity: %v", err)
		}
		beforeValue, beforeRevision, _ := storedRevision(t, c, entityID)

		counter := c.predicateContractRejections.WithLabelValues("graphable", "no_statement")
		before := testutil.ToFloat64(counter)
		data := streamLaneData(t, &mergeTestGraphable{entityID: entityID}, "stamp-producer", message.WithTime(created.Add(time.Second)))
		if got := deliverStreamLane(t, lane, data, 2); got != "term" {
			t.Errorf("disposition = %s, want term", got)
		}
		if got := testutil.ToFloat64(counter); got != before+1 {
			t.Errorf("predicate_contract_rejections_total{lane=graphable,reason=no_statement} = %v, want %v", got, before+1)
		}
		afterValue, afterRevision, _ := storedRevision(t, c, entityID)
		if afterRevision != beforeRevision || !bytes.Equal(afterValue, beforeValue) {
			t.Errorf("entity changed by a refused message: revision %d -> %d", beforeRevision, afterRevision)
		}
	})

	// The Storable payload does not travel the wire (its codec is a stub), so this case reads
	// the extract step deliver runs after decoding: its refusal is the one the
	// closure terminates and counts above.
	t.Run("only a storage reference", func(t *testing.T) {
		const entityID = "c360.test.stamp.empty.entity.003"
		payload := &testStorablePayload{id: entityID, ref: &message.StorageReference{StorageInstance: "objectstore-primary", Key: "stamp/empty/003"}}
		_, err := extractEntityFromMessage(message.NewBaseMessage(payload.Schema(), payload, "stamp-producer", message.WithTime(created)))
		assertInvalidRequest(t, err, "no statement")
		var refusal *statementRefusal
		if !errors.As(err, &refusal) {
			t.Errorf("refusal %v is not a statement refusal, so deliver would not terminate it", err)
		}
	})
}
