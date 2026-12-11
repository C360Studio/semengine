//go:build integration

package graphingest

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// appliedSequenceSubject is the appliedSequence verb's subject, read from the verb table as a
// caller reads it.
func appliedSequenceSubject(t *testing.T) string {
	t.Helper()
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder == graph.ResponderGraphIngest && verb.Name == "appliedSequence" {
			return verb.Subject
		}
	}
	t.Fatal("the verb table declares no appliedSequence verb for graph-ingest")
	return ""
}

// requestAppliedSequence sends request as JSON on the appliedSequence subject and returns the
// reply body or the classified refusal.
func requestAppliedSequence(ctx context.Context, t *testing.T, client *natsclient.Client, request any) ([]byte, error) {
	t.Helper()
	data, err := json.Marshal(request)
	require.NoError(t, err)
	return client.RequestClassified(ctx, appliedSequenceSubject(t), data, wireRequestTimeout)
}

// reached asks graph-ingest whether entityID's input at seq on stream is applied, failing the test
// on a refusal.
func reached(ctx context.Context, t *testing.T, client *natsclient.Client, entityID, stream string, seq uint64) bool {
	t.Helper()
	body, err := requestAppliedSequence(ctx, t, client, graph.AppliedSequenceRequest{EntityID: entityID, Stream: stream, Sequence: seq})
	require.NoError(t, err, "appliedSequence %s %s %d", entityID, stream, seq)
	var reply graph.AppliedSequenceResponse
	require.NoError(t, json.Unmarshal(body, &reply))
	return reply.Reached
}

// contentOf is one content statement for entityID.
func contentOf(entityID, value string) message.Triple {
	return message.Triple{Subject: entityID, Predicate: "test.content.body", Object: value, Timestamp: time.Now(), Confidence: 1.0}
}

// TestIntegration_AppliedSequence_Reached holds "The fence input was applied", "Nothing recorded" and
// "A late input leaves the answer". The expected answers come from the publish acknowledgements:
// the entity's last input is the fence F, and the answer is true for F and below and false past it.
func TestIntegration_AppliedSequence_Reached(t *testing.T) {
	ctx := t.Context()
	const (
		entityID  = "c360.test.wire.fence.entity.001"
		removedID = "c360.test.wire.fence.entity.002"
		neverID   = "c360.test.wire.fence.entity.003"
	)
	client := newFixtureClient(t, entityStream)
	js, err := client.JetStream()
	require.NoError(t, err)
	first := startIngestOn(ctx, t, client)
	defer first.finish(ctx, t)

	older := publishTriples(ctx, t, client, entityID, contentOf(entityID, "v1"))
	publishTriples(ctx, t, client, entityID, contentOf(entityID, "v2"))
	fence := publishTriples(ctx, t, client, entityID, contentOf(entityID, "v3"))
	removed := publishTriples(ctx, t, client, removedID, contentOf(removedID, "v1"))
	waitSettled(ctx, t, js, removed)

	require.True(t, reached(ctx, t, client, entityID, entityStream.name, fence), "the applied fence must answer reached")
	require.True(t, reached(ctx, t, client, entityID, entityStream.name, older), "an input below the applied fence must answer reached")
	require.False(t, reached(ctx, t, client, entityID, entityStream.name, fence+1), "a sequence past the entity's newest applied input must not answer reached")
	require.False(t, reached(ctx, t, client, neverID, entityStream.name, 1), "an entity never written must not answer reached")

	// The record is the only evidence: once it is gone the answer is false, never "absent, so done".
	require.True(t, reached(ctx, t, client, removedID, entityStream.name, removed))
	bucket, err := js.KeyValue(ctx, graph.BucketGraphIngestAppliedSeq)
	require.NoError(t, err)
	require.NoError(t, bucket.Delete(ctx, guardKey(removedID, entityStream.name)))
	require.False(t, reached(ctx, t, client, removedID, entityStream.name, removed), "a removed record must not answer reached")

	// Deliver every input again after the fence: with graph-ingest's consumer deleted, a new
	// graph-ingest delivers from sequence 1, so the entity's two older inputs arrive after the fence
	// was applied and take the late path, which moves no record.
	require.NoError(t, first.stop(ctx))
	require.NoError(t, js.DeleteConsumer(ctx, entityStream.name, restartConsumer))
	second := startIngestOn(ctx, t, client)
	defer second.finish(ctx, t)
	waitSettled(ctx, t, js, removed)
	// The late count is taken before each input's acknowledgement, which waitSettled waited on.
	require.Equal(t, 2.0, testutil.ToFloat64(second.component.lateInputs), "the two older inputs must be applied late")
	require.True(t, reached(ctx, t, client, entityID, entityStream.name, fence), "late inputs must leave the fence reached")
	require.False(t, reached(ctx, t, client, entityID, entityStream.name, fence+1))
}

// TestIntegration_AppliedSequence_StreamRecreated holds "The stream was created again". The record
// written in the deleted stream's generation holds a sequence at or past the request, and the answer
// is false from the deletion until a restarted graph-ingest applies the entity's input from the new
// stream.
func TestIntegration_AppliedSequence_StreamRecreated(t *testing.T) {
	ctx := t.Context()
	const entityID = "c360.test.wire.fence.entity.004"
	// The server moves a deleted stream's files aside and removes them in the background. While an
	// earlier deletion's files are still there the move fails, the files stay, and the next stream of
	// that name serves their messages (seen with the pinned image by planting such files). The shared
	// server's reset deletes ENTITY just before each test, so this test, which deletes ENTITY and
	// creates it again, runs where that name was never deleted.
	// Own server: deletes and recreates ENTITY, which needs a server with no earlier deletion of it.
	f := natsfixture.New(t)
	require.NoError(t, f.Start(ctx))
	_, err := natsfixture.CreateStream(ctx, f.JetStream(), jetstream.FileStorage, entityStream.name, entityStream.subjects...)
	require.NoError(t, err)
	client := natsfixture.Open(t, f.URL(), openFixtureClient)
	js, err := client.JetStream()
	require.NoError(t, err)
	first := startIngestOn(ctx, t, client)
	defer first.finish(ctx, t)

	publishTriples(ctx, t, client, entityID, contentOf(entityID, "v1"))
	fence := publishTriples(ctx, t, client, entityID, contentOf(entityID, "v2"))
	waitSettled(ctx, t, js, fence)
	require.True(t, reached(ctx, t, client, entityID, entityStream.name, fence))
	oldStream, err := js.Stream(ctx, entityStream.name)
	require.NoError(t, err)

	loopClosed := consumeLoopClosed(t, first.component)
	require.NoError(t, js.DeleteStream(ctx, entityStream.name))
	awaitLoopEnded(ctx, t, loopClosed)
	newStream, err := natsfixture.CreateStream(ctx, js, jetstream.FileStorage, entityStream.name, entityStream.subjects...)
	require.NoError(t, err)
	require.NotEqual(t, oldStream.CachedInfo().Created, newStream.CachedInfo().Created,
		"the recreated stream must report another creation time, or the test cannot tell the generations apart")
	require.Zero(t, newStream.CachedInfo().State.Msgs, "the recreated stream must hold none of the deleted stream's messages")

	require.False(t, reached(ctx, t, client, entityID, entityStream.name, fence), "a record of the deleted stream must not answer reached")
	require.False(t, reached(ctx, t, client, entityID, entityStream.name, 1), "a record of the deleted stream must not answer reached below its sequence")

	// A restarted graph-ingest binds the new stream; until it applies an input of the entity from it,
	// the record still holds the old generation.
	require.NoError(t, first.stop(ctx))
	second := startIngestOn(ctx, t, client)
	defer second.finish(ctx, t)
	require.False(t, reached(ctx, t, client, entityID, entityStream.name, 1), "the old record must not answer reached after a restart alone")
	renewed := publishTriples(ctx, t, client, entityID, contentOf(entityID, "v3"))
	require.Less(t, renewed, fence, "the recreated stream must restart its sequences")
	waitSettled(ctx, t, js, renewed)
	require.True(t, reached(ctx, t, client, entityID, entityStream.name, renewed), "the entity's input from the new stream must answer reached")
}

// TestIntegration_AppliedSequence_Refusals holds "Applied-sequence refusals": each malformed request
// is refused with class invalid and code invalid_request before anything is read, and a stored record
// that cannot be decoded is refused with class transient and code internal, naming its key.
func TestIntegration_AppliedSequence_Refusals(t *testing.T) {
	ctx := t.Context()
	const entityID = "c360.test.wire.fence.entity.005"
	client := newFixtureClient(t, entityStream)
	js, err := client.JetStream()
	require.NoError(t, err)
	owner := startIngestOn(ctx, t, client)
	defer owner.finish(ctx, t)

	request := func(v any) []byte {
		data, err := json.Marshal(v)
		require.NoError(t, err)
		return data
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"malformed JSON", []byte(`{"entity_id":`)},
		{"wrong field type", request(map[string]any{"entity_id": entityID, "stream": entityStream.name, "sequence": "one"})},
		{"entity ID of five parts", request(graph.AppliedSequenceRequest{EntityID: "c360.test.wire.fence.entity", Stream: entityStream.name, Sequence: 1})},
		{"empty entity ID", request(graph.AppliedSequenceRequest{Stream: entityStream.name, Sequence: 1})},
		{"empty stream", request(graph.AppliedSequenceRequest{EntityID: entityID, Sequence: 1})},
		{"zero sequence", request(graph.AppliedSequenceRequest{EntityID: entityID, Stream: entityStream.name})},
		{"a stream graph-ingest does not consume", request(graph.AppliedSequenceRequest{EntityID: entityID, Stream: "OTHER", Sequence: 1})},
		{"a stream name in another case", request(graph.AppliedSequenceRequest{EntityID: entityID, Stream: "entity", Sequence: 1})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.RequestClassified(ctx, appliedSequenceSubject(t), tc.data, wireRequestTimeout)
			var classified *errs.ClassifiedError
			require.ErrorAs(t, err, &classified)
			require.Equal(t, errs.ErrorInvalid, classified.Class)
			require.Equal(t, graph.ErrorCodeInvalidRequest, classified.Code)
		})
	}

	// A record of three bytes is not one graph-ingest wrote; it is refused, not read as absent.
	bucket, err := js.KeyValue(ctx, graph.BucketGraphIngestAppliedSeq)
	require.NoError(t, err)
	key := guardKey(entityID, entityStream.name)
	_, err = bucket.Put(ctx, key, []byte{1, 2, 3})
	require.NoError(t, err)
	_, err = requestAppliedSequence(ctx, t, client, graph.AppliedSequenceRequest{EntityID: entityID, Stream: entityStream.name, Sequence: 1})
	var classified *errs.ClassifiedError
	require.ErrorAs(t, err, &classified)
	require.Equal(t, errs.ErrorTransient, classified.Class)
	require.Equal(t, graph.ErrorCodeInternal, classified.Code)
	require.Equal(t, key, classified.Detail["key"], "the refusal must name the record's key")

	// Deleting the key is the repair.
	require.NoError(t, bucket.Delete(ctx, key))
	require.False(t, reached(ctx, t, client, entityID, entityStream.name, 1))
}
