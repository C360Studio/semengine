package graphingest

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
)

// TestQueryRefusalsCarryACode: every refusal of the entity, batch, prefix and prefixIDs query verbs
// carries a classified code and the class its kind of refusal calls for. The wanted class
// and code are spelled out, not taken from the constants the handlers use.
func TestQueryRefusalsCarryACode(t *testing.T) {
	const (
		stored = "acme.ops.robotics.gcs.drone.001"
		absent = "acme.ops.robotics.gcs.drone.404"
	)
	kvDown := func(context.Context, string) (jetstream.KeyValueEntry, error) {
		return nil, errors.New("injected KV failure")
	}
	listDown := func(context.Context, ...string) (jetstream.KeyLister, error) {
		return nil, errors.New("injected listing failure")
	}
	request := func(t *testing.T, value any) []byte {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		return data
	}
	entity := func(c *Component, data []byte) error {
		_, err := c.handleQueryEntityNATS(context.Background(), data)
		return err
	}
	batch := func(c *Component, data []byte) error {
		_, err := c.handleQueryBatchNATS(context.Background(), data)
		return err
	}
	prefix := func(c *Component, data []byte) error {
		_, err := c.handleQueryPrefixWithMaxPayload(context.Background(), data, 1<<20)
		return err
	}
	prefixIDs := func(c *Component, data []byte) error {
		_, err := c.handleQueryPrefixIDsWithMaxPayload(context.Background(), data, 1<<20)
		return err
	}

	for _, tt := range []struct {
		name  string
		setup func(t *testing.T, c *Component, bucket *mockKVBucket)
		call  func(t *testing.T, c *Component) error
		class errs.ErrorClass
		code  string
	}{
		{
			name:  "entity: malformed request",
			call:  func(_ *testing.T, c *Component) error { return entity(c, []byte("{")) },
			class: errs.ErrorInvalid, code: "invalid_request",
		},
		{
			name:  "entity: malformed ID",
			call:  func(t *testing.T, c *Component) error { return entity(c, request(t, graph.EntityRequest{ID: "bad"})) },
			class: errs.ErrorInvalid, code: "invalid_request",
		},
		{
			name:  "entity: absent",
			call:  func(t *testing.T, c *Component) error { return entity(c, request(t, graph.EntityRequest{ID: absent})) },
			class: errs.ErrorInvalid, code: "entity_not_found",
		},
		{
			name:  "entity: read failure",
			setup: func(_ *testing.T, _ *Component, b *mockKVBucket) { b.getFunc = kvDown },
			call:  func(t *testing.T, c *Component) error { return entity(c, request(t, graph.EntityRequest{ID: stored})) },
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name:  "batch: malformed request",
			call:  func(_ *testing.T, c *Component) error { return batch(c, []byte("{")) },
			class: errs.ErrorInvalid, code: "invalid_request",
		},
		{
			name:  "batch: read failure",
			setup: func(_ *testing.T, _ *Component, b *mockKVBucket) { b.getFunc = kvDown },
			call: func(t *testing.T, c *Component) error {
				return batch(c, request(t, graph.EntityBatchRequest{IDs: []string{stored}}))
			},
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name: "prefix: maximum payload not observable",
			call: func(t *testing.T, c *Component) error {
				_, err := c.handleQueryPrefixNATS(context.Background(), request(t, graph.PrefixQueryRequest{Prefix: "acme"}))
				return err
			},
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name:  "prefix: malformed request",
			call:  func(_ *testing.T, c *Component) error { return prefix(c, []byte("{")) },
			class: errs.ErrorInvalid, code: "invalid_request",
		},
		{
			name: "prefix: prefix and pattern both set",
			call: func(t *testing.T, c *Component) error {
				return prefix(c, request(t, graph.PrefixQueryRequest{Prefix: "acme", Pattern: "acme.*.*.*.*.*"}))
			},
			class: errs.ErrorInvalid, code: "invalid_request",
		},
		{
			name: "prefix: malformed prefix",
			call: func(t *testing.T, c *Component) error {
				return prefix(c, request(t, graph.PrefixQueryRequest{Prefix: "acme.*"}))
			},
			class: errs.ErrorInvalid, code: "entity_id_prefix_invalid",
		},
		{
			name: "prefix: malformed pattern",
			call: func(t *testing.T, c *Component) error {
				return prefix(c, request(t, graph.PrefixQueryRequest{Pattern: "acme.*"}))
			},
			class: errs.ErrorInvalid, code: "entity_id_pattern_invalid",
		},
		{
			name:  "prefix: pattern listing failure",
			setup: func(_ *testing.T, _ *Component, b *mockKVBucket) { b.listFilteredFunc = listDown },
			call: func(t *testing.T, c *Component) error {
				return prefix(c, request(t, graph.PrefixQueryRequest{Pattern: "acme.*.*.*.*.*"}))
			},
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name:  "prefix: prefix listing failure",
			setup: func(_ *testing.T, _ *Component, b *mockKVBucket) { b.listFilteredFunc = listDown },
			call: func(t *testing.T, c *Component) error {
				return prefix(c, request(t, graph.PrefixQueryRequest{Prefix: "acme"}))
			},
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name:  "prefix: exact-key read failure",
			setup: func(_ *testing.T, _ *Component, b *mockKVBucket) { b.getFunc = kvDown },
			call: func(t *testing.T, c *Component) error {
				return prefix(c, request(t, graph.PrefixQueryRequest{Prefix: stored}))
			},
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name: "prefix: malformed cursor",
			call: func(t *testing.T, c *Component) error {
				return prefix(c, request(t, graph.PrefixQueryRequest{Prefix: "acme", Cursor: "%%%"}))
			},
			class: errs.ErrorInvalid, code: "invalid_request",
		},
		{
			name: "prefix: read failure",
			setup: func(t *testing.T, c *Component, b *mockKVBucket) {
				storePrefixEntity(t, c, stored)
				b.getFunc = kvDown
			},
			call: func(t *testing.T, c *Component) error {
				return prefix(c, request(t, graph.PrefixQueryRequest{Prefix: "acme"}))
			},
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name:  "prefix: no entity fits the maximum payload",
			setup: func(t *testing.T, c *Component, _ *mockKVBucket) { storePrefixEntity(t, c, stored) },
			call: func(t *testing.T, c *Component) error {
				_, err := c.handleQueryPrefixWithMaxPayload(context.Background(),
					request(t, graph.PrefixQueryRequest{Prefix: "acme"}), 16)
				return err
			},
			class: errs.ErrorInvalid, code: "response_too_large",
		},
		{
			// The page's own encoding fails: an invariant failure, not the caller's fault and
			// not worth a retry.
			name: "prefix: page cannot be encoded",
			call: func(_ *testing.T, _ *Component) error {
				_, err := marshalFittingPrefixPage([]graph.EntityState{{
					ID: stored, MessageType: testEntityType(), UpdatedAt: time.Now(),
					Triples: []message.Triple{{Subject: stored, Predicate: "test.entity.value", Object: math.Inf(1)}},
				}}, 1, "", 1<<20)
				return err
			},
			class: errs.ErrorFatal, code: "internal",
		},
		{
			name: "prefixIDs: maximum payload not observable",
			call: func(t *testing.T, c *Component) error {
				_, err := c.handleQueryPrefixIDsNATS(context.Background(), request(t, graph.PrefixQueryRequest{Prefix: "acme"}))
				return err
			},
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name:  "prefixIDs: malformed request",
			call:  func(_ *testing.T, c *Component) error { return prefixIDs(c, []byte("{")) },
			class: errs.ErrorInvalid, code: "invalid_request",
		},
		{
			name: "prefixIDs: prefix and pattern both set",
			call: func(t *testing.T, c *Component) error {
				return prefixIDs(c, request(t, graph.PrefixQueryRequest{Prefix: "acme", Pattern: "acme.*.*.*.*.*"}))
			},
			class: errs.ErrorInvalid, code: "invalid_request",
		},
		{
			name: "prefixIDs: malformed prefix",
			call: func(t *testing.T, c *Component) error {
				return prefixIDs(c, request(t, graph.PrefixQueryRequest{Prefix: "acme.*"}))
			},
			class: errs.ErrorInvalid, code: "entity_id_prefix_invalid",
		},
		{
			name: "prefixIDs: malformed pattern",
			call: func(t *testing.T, c *Component) error {
				return prefixIDs(c, request(t, graph.PrefixQueryRequest{Pattern: "acme.*"}))
			},
			class: errs.ErrorInvalid, code: "entity_id_pattern_invalid",
		},
		{
			name:  "prefixIDs: pattern listing failure",
			setup: func(_ *testing.T, _ *Component, b *mockKVBucket) { b.listFilteredFunc = listDown },
			call: func(t *testing.T, c *Component) error {
				return prefixIDs(c, request(t, graph.PrefixQueryRequest{Pattern: "acme.*.*.*.*.*"}))
			},
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name:  "prefixIDs: prefix listing failure",
			setup: func(_ *testing.T, _ *Component, b *mockKVBucket) { b.listFilteredFunc = listDown },
			call: func(t *testing.T, c *Component) error {
				return prefixIDs(c, request(t, graph.PrefixQueryRequest{Prefix: "acme"}))
			},
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name:  "prefixIDs: exact-key read failure",
			setup: func(_ *testing.T, _ *Component, b *mockKVBucket) { b.getFunc = kvDown },
			call: func(t *testing.T, c *Component) error {
				return prefixIDs(c, request(t, graph.PrefixQueryRequest{Prefix: stored}))
			},
			class: errs.ErrorTransient, code: "internal",
		},
		{
			name: "prefixIDs: malformed cursor",
			call: func(t *testing.T, c *Component) error {
				return prefixIDs(c, request(t, graph.PrefixQueryRequest{Prefix: "acme", Cursor: "%%%"}))
			},
			class: errs.ErrorInvalid, code: "invalid_request",
		},
		{
			name:  "prefixIDs: no ID fits the maximum payload",
			setup: func(t *testing.T, c *Component, _ *mockKVBucket) { storePrefixEntity(t, c, stored) },
			call: func(t *testing.T, c *Component) error {
				_, err := c.handleQueryPrefixIDsWithMaxPayload(context.Background(),
					request(t, graph.PrefixQueryRequest{Prefix: "acme"}), 16)
				return err
			},
			class: errs.ErrorInvalid, code: "response_too_large",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, bucket := createTestComponentWithMockKVBucket(t, withAuthority("acme", "ops"))
			if tt.setup != nil {
				tt.setup(t, c, bucket)
			}
			err := tt.call(t, c)
			if err == nil {
				t.Fatal("the query was answered, want a refusal")
			}
			code := ""
			var classified *errs.ClassifiedError
			if errors.As(err, &classified) {
				code = classified.Code
			}
			if class := errs.Classify(err); class != tt.class || code != tt.code {
				t.Errorf("refusal = class %s, code %q; want class %s, code %q (error: %v)", class, code, tt.class, tt.code, err)
			}
		})
	}
}

// TestQueryBatchEmptyIDsRepliesAnEmptyResponse: a batch request with no IDs is answered with
// an empty graph.EntityBatchResponse, encoded like every other batch reply, not with a
// hand-written body.
func TestQueryBatchEmptyIDsRepliesAnEmptyResponse(t *testing.T) {
	c := createTestComponentWithMockKV(t, withAuthority("acme", "ops"))
	reply, err := c.handleQueryBatchNATS(context.Background(), []byte(`{"ids":[]}`))
	if err != nil {
		t.Fatalf("handleQueryBatchNATS: %v", err)
	}
	if string(reply) != `{"entities":null}` {
		t.Errorf("reply = %s, want {\"entities\":null}", reply)
	}
}

// TestQueryRequestsDecodeStrictly: on every verb graph.QueryVerbs declares for graph-ingest, a key
// the request does not define, or data after the JSON object, is refused class invalid, code
// invalid_request, naming it. prefix and prefixIDs are called past the connection's payload limit,
// which an unconnected client cannot answer. min_revision is such a key on appliedSequence alone.
func TestQueryRequestsDecodeStrictly(t *testing.T) {
	const entity = "acme.ops.robotics.gcs.drone.001"
	c, _ := createTestComponentWithMockKVBucket(t, withAuthority("acme", "ops"))
	handlers := c.queryHandlers()
	handlers["prefix"] = func(ctx context.Context, data []byte) ([]byte, error) {
		return c.handleQueryPrefixWithMaxPayload(ctx, data, 1<<20)
	}
	handlers["prefixIDs"] = func(ctx context.Context, data []byte) ([]byte, error) {
		return c.handleQueryPrefixIDsWithMaxPayload(ctx, data, 1<<20)
	}
	valid := map[string]string{
		"entity":          `{"id":"` + entity + `"}`,
		"batch":           `{"ids":["` + entity + `"]}`,
		"prefix":          `{"prefix":"acme"}`,
		"prefixIDs":       `{"prefix":"acme"}`,
		"appliedSequence": `{"entity_id":"` + entity + `","stream":"ENTITY","sequence":1}`,
	}
	refused := func(verb, body, names string) {
		t.Helper()
		reply, err := handlers[verb](context.Background(), []byte(body))
		var classified *errs.ClassifiedError
		if !errors.As(err, &classified) || classified.Class != errs.ErrorInvalid || classified.Code != "invalid_request" {
			t.Errorf("%s %s: reply %q err %v, want class invalid, code invalid_request", verb, body, reply, err)
			return
		}
		if !strings.Contains(err.Error(), names) {
			t.Errorf("%s %s: refusal %q does not hold %q", verb, body, err, names)
		}
	}
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder != graph.ResponderGraphIngest {
			continue
		}
		body, ok := valid[verb.Name]
		if !ok {
			t.Errorf("no request here for declared verb %s", verb.Name)
			continue
		}
		refused(verb.Name, strings.TrimSuffix(body, "}")+`,"min_revison":3}`, `"min_revison"`)
		refused(verb.Name, body+` {}`, "data after the request object")
	}
	refused("appliedSequence", strings.TrimSuffix(valid["appliedSequence"], "}")+`,"min_revision":3}`, `"min_revision"`)
}
