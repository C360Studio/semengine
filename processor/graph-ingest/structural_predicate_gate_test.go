package graphingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/vocabulary"
)

// The structural-identity predicate gate (enforce-structural-invariants) rejects
// non-3-part predicates at the mutation-handler boundary. It is unconditionally
// FAIL-CLOSED — no bypass configuration exists: validateTriplePredicates returns
// a classified ErrorCodeStructuralInvalid so the write is rejected before any
// KV I/O. Metering happens exactly ONCE, in the meteredCanonicalMutation wrapper, which
// meters every classified handler error by its code
// (mutation_rejections{reason=structural_invalid}) and logs a loud Warn whose
// detail names the predicate — the gate itself does not meter (a direct call
// would double-count the same rejection under a second reason label).
//
// Lane map (see validateTriplePredicates' doc comment):
//   - triple.append — this gate is the FIRST predicate authority.
//   - entity.create / entity.reconcile / Graphable ingest — the
//     authoritative entity-state contract validation
//     (graph.ValidateEntityStateContract) fires first with the generic
//     invalid_request classification; the gate is a backstop.

const structuralGateEntity = "acme.ops.robotics.gcs.drone.001"

const (
	structuralAppendSubject    = "graph.mutation.triple.append"
	structuralCreateSubject    = "graph.mutation.entity.create"
	structuralReconcileSubject = "graph.mutation.entity.reconcile"
)

// structuralGateTestType is the synthetic envelope type for gate tests.
var structuralGateTestType = message.Type{Domain: "test", Category: "mutation", Version: "v1"}

// seedStructuralGateEntity creates a conforming entity and returns its stored
// baseline state (triples may include framework-injected ones) and the KV
// revision it was read at, so tests assert "unchanged" against what the store
// actually holds post-seed. The KV revision is the one revision: an entity
// carries no version of its own.
func seedStructuralGateEntity(t *testing.T, comp *Component, entityID string) (*graph.EntityState, uint64) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	require.NoError(t, comp.birth(ctx, &graph.EntityState{
		ID:          entityID,
		MessageType: structuralGateTestType,
		UpdatedAt:   now,
		Triples: withTestMetadata(
			message.Triple{Subject: entityID, Predicate: "sensor.temperature.celsius", Object: 22.5, Timestamp: now, Confidence: 1.0},
		),
	}))
	stored, revision, err := comp.readEntity(ctx, entityID)
	require.NoError(t, err)
	return &stored, revision
}

// TestValidateTriplePredicates_FailClosed_RejectsClassified pins the
// always-fail-closed contract: the gate rejects a non-3-part predicate with the
// classified structural code. No bypass configuration exists: the
// authoritative persistence seam rejects unconditionally, so an observe-only
// bypass could only swap the caller-visible error code.
func TestValidateTriplePredicates_FailClosed_RejectsClassified(t *testing.T) {
	triples := []message.Triple{
		{Subject: structuralGateEntity, Predicate: "agent.role", Object: "researcher"}, // predicate-audit:invalid {"kind":"stored-predicate","value":"agent.role","reason":"arity"}
	}
	err := validateTriplePredicates(triples)
	require.Error(t, err, "the gate must reject a non-3-part predicate")
	var ce *errs.ClassifiedError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, graph.ErrorCodeStructuralInvalid, ce.Code,
		"a structural rejection carries ErrorCodeStructuralInvalid")
}

func TestValidateTriplePredicates_ValidPredicate_Untouched(t *testing.T) {
	// A conforming predicate must pass the fail-closed gate untouched. (Metering
	// on rejection is the meteredCanonicalMutation wrapper's job — asserted in the
	// handler-level tests below.)

	triples := []message.Triple{
		{Subject: structuralGateEntity, Predicate: "sensor.temperature.celsius", Object: 22.5},
		// Collision guard: a valid 3-part predicate whose last segment is literally "value"
		// MUST pass (it is a real predicate, not a suffix).
		{Subject: structuralGateEntity, Predicate: "sensorml.capability.value", Object: "50m"},
	}
	err := validateTriplePredicates(triples)
	require.NoError(t, err, "conforming 3-part predicates pass the fail-closed gate")
}

// TestHandleCanonicalAppend_InvalidPredicate_FailClosedNothingPersisted drives the
// production handler through the meteredCanonicalMutation wrapper (the exact chain
// SubscribeForRequests registers) and pins the full fail-closed contract on the
// append lane: classified structural_invalid error, rejection metric, loud
// Warn naming the token, and NOTHING persisted. The target entity is absent, so
// the gate must fire BEFORE the must-exist check (structural_invalid, not
// entity_not_found) and before any KV write.
func TestHandleCanonicalAppend_InvalidPredicate_FailClosedNothingPersisted(t *testing.T) {
	comp := createTestComponentWithMockKV(t, withAuthority("acme", "ops"))
	ctx := context.Background()

	var logBuf bytes.Buffer
	comp.logger = slog.New(slog.NewTextHandler(&logBuf, nil))

	const absentID = "acme.ops.robotics.gcs.drone.404"
	// The meteredCanonicalMutation wrapper is the SINGLE metering point: it meters the
	// classified error by its code (reason=invalid_request: the complete candidate
	// contract refuses the predicate before the structural gate). The gate's old
	// direct-meter cell must stay untouched (double-metering regression guard).
	counter := comp.mutationRejections.WithLabelValues(structuralAppendSubject, graph.ErrorCodeInvalidRequest)
	before := testutil.ToFloat64(counter)
	gateDirectCell := comp.mutationRejections.WithLabelValues(structuralAppendSubject, "structural_predicate_invalid")
	gateDirectBefore := testutil.ToFloat64(gateDirectCell)

	handler := meteredRoute(t, comp, structuralAppendSubject)
	reqBytes, err := json.Marshal(graph.AppendTriplesRequest{Triples: []message.Triple{{
		Subject: absentID, Predicate: "agent.role", Object: "researcher", // predicate-audit:invalid {"kind":"stored-predicate","value":"agent.role","reason":"arity"}
		Timestamp: time.Now(), Confidence: 1.0,
	}}})
	require.NoError(t, err)

	resp, err := handler(ctx, reqBytes)
	require.Error(t, err, "fail-closed gate must reject the mutation")
	assert.Nil(t, resp, "a hard rejection carries no success body (SemStreams ADR-060)")

	var ce *errs.ClassifiedError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, graph.ErrorCodeInvalidRequest, ce.Code,
		"the complete candidate contract fires before the must-exist check")
	assert.True(t, errs.IsInvalid(err), "structural rejection classifies invalid (do-not-retry)")

	assert.InDelta(t, before+1, testutil.ToFloat64(counter), 0.0001,
		"mutation_rejections{subject=triple.append, reason=invalid_request} must increment exactly once")
	assert.InDelta(t, gateDirectBefore, testutil.ToFloat64(gateDirectCell), 0.0001,
		"the gate must NOT meter directly — one rejection, one metric cell (no double-metering)")

	_, getErr := comp.entityBucket.Get(ctx, absentID)
	require.Error(t, getErr, "nothing may be persisted for the rejected mutation")
	assert.True(t, errors.Is(getErr, natsclient.ErrKVKeyNotFound),
		"the target entity must remain absent, got: %v", getErr)

	logged := logBuf.String()
	assert.Contains(t, logged, "graph mutation rejected", "a loud Warn must be emitted")
	assert.Contains(t, logged, "agent.role", "the Warn must name the offending predicate")
	assert.Contains(t, logged, structuralAppendSubject, "the Warn must name the source subject")
	assert.Contains(t, logged, graph.ErrorCodeInvalidRequest, "the Warn must name the reason")
}

// TestHandleCanonicalAppend_InvalidPredicate_WholeBatchRejected pins the
// reject-the-whole-mutation rule on the batch lane: one malformed predicate
// rejects the ENTIRE batch — the conforming triple in the same batch must NOT
// be persisted either.
func TestHandleCanonicalAppend_InvalidPredicate_WholeBatchRejected(t *testing.T) {
	comp := createTestComponentWithMockKV(t, withAuthority("acme", "ops"))
	ctx := context.Background()

	baseline, baselineRevision := seedStructuralGateEntity(t, comp, structuralGateEntity)
	now := time.Now()

	handler := meteredRoute(t, comp, structuralAppendSubject)
	reqBytes, err := json.Marshal(graph.AppendTriplesRequest{Triples: []message.Triple{
		{Subject: structuralGateEntity, Predicate: "sensorml.capability.value", Object: "50m", Timestamp: now, Confidence: 1.0},
		{Subject: structuralGateEntity, Predicate: "agent.role", Object: "researcher", Timestamp: now, Confidence: 1.0}, // predicate-audit:invalid {"kind":"stored-predicate","value":"agent.role","reason":"arity"}
	}})
	require.NoError(t, err)

	resp, err := handler(ctx, reqBytes)
	require.Error(t, err, "one malformed predicate rejects the whole batch")
	assert.Nil(t, resp)

	var ce *errs.ClassifiedError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, graph.ErrorCodeInvalidRequest, ce.Code)

	stored, storedRevision, err := comp.readEntity(ctx, structuralGateEntity)
	require.NoError(t, err)
	assert.Equal(t, len(baseline.Triples), len(stored.Triples),
		"the conforming triple in the rejected batch must not be persisted")
	assert.Equal(t, baselineRevision, storedRevision, "entity KV revision must be untouched")
}

// TestHandleCanonicalCreate_InvalidPredicate_NothingPersisted pins the
// entity.create lane. On this lane the AUTHORITATIVE entity-state contract
// validation (validateMutationEntityState → graph.ValidateEntityStateContract)
// fires before the handler-level structural gate, so the caller-visible
// classification is the generic invalid_request — still a classified validation
// error, still nothing persisted, and the specific structural reason is metered
// via predicate_contract_rejections{lane,reason}.
func TestHandleCanonicalCreate_InvalidPredicate_NothingPersisted(t *testing.T) {
	comp := createTestComponentWithMockKV(t, withAuthority("acme", "ops"))
	ctx := context.Background()

	const createID = "acme.ops.robotics.gcs.drone.777"
	contractCounter := comp.predicateContractRejections.WithLabelValues(
		structuralCreateSubject, string(vocabulary.PredicateReasonArity))
	before := testutil.ToFloat64(contractCounter)

	now := time.Now()
	handler := meteredRoute(t, comp, structuralCreateSubject)
	reqBytes, err := json.Marshal(graph.CreateEntityRequest{
		Entity: &graph.EntityState{ID: createID, MessageType: structuralGateTestType, UpdatedAt: now},
		Triples: withTestMetadata(
			message.Triple{Subject: createID, Predicate: "agent.role", Object: "researcher", Timestamp: now, Confidence: 1.0}, // predicate-audit:invalid {"kind":"stored-predicate","value":"agent.role","reason":"arity"}
		),
	})
	require.NoError(t, err)

	resp, err := handler(ctx, reqBytes)
	require.Error(t, err, "a malformed predicate rejects the create in full")
	assert.Nil(t, resp)

	var ce *errs.ClassifiedError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, graph.ErrorCodeInvalidRequest, ce.Code,
		"the authoritative contract seam precedes the gate on this lane (invalid_request)")
	assert.True(t, errs.IsInvalid(err))
	assert.Contains(t, err.Error(), "agent.role", "the error must name the offending predicate")

	assert.InDelta(t, before+1, testutil.ToFloat64(contractCounter), 0.0001,
		"predicate_contract_rejections{lane=entity.create, reason=arity} must increment")

	_, getErr := comp.entityBucket.Get(ctx, createID)
	require.Error(t, getErr, "nothing may be persisted for the rejected create")
	assert.True(t, errors.Is(getErr, natsclient.ErrKVKeyNotFound))
}

// TestHandleCanonicalReconcile_InvalidPredicate_EntityUnchanged pins the
// entity.reconcile lane: a malformed desired predicate
// rejects the update as a classified validation error and leaves the stored
// entity byte-identical (existing merge state untouched).
func TestHandleCanonicalReconcile_InvalidPredicate_EntityUnchanged(t *testing.T) {
	comp := createTestComponentWithMockKV(t, withAuthority("acme", "ops"))
	ctx := context.Background()

	baseline, baselineRevision := seedStructuralGateEntity(t, comp, structuralGateEntity)
	now := time.Now()

	entry, err := comp.entityBucket.Get(ctx, structuralGateEntity)
	require.NoError(t, err)
	handler := meteredRoute(t, comp, structuralReconcileSubject)
	reqBytes, err := json.Marshal(graph.ReconcilePredicatesRequest{
		EntityID: structuralGateEntity, ExpectedRevision: entry.Revision, Source: fixtureSource,
		Predicates: []string{"agent.role"},
		Desired: withTestMetadata(
			message.Triple{Subject: structuralGateEntity, Predicate: "agent.role", Object: "researcher", Timestamp: now, Confidence: 1.0}, // predicate-audit:invalid {"kind":"stored-predicate","value":"agent.role","reason":"arity"}
		),
	})
	require.NoError(t, err)

	resp, err := handler(ctx, reqBytes)
	require.Error(t, err, "a malformed predicate rejects the update in full")
	assert.Nil(t, resp)

	var ce *errs.ClassifiedError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, graph.ErrorCodeInvalidRequest, ce.Code,
		"the authoritative contract seam precedes the gate on this lane (invalid_request)")
	assert.True(t, errs.IsInvalid(err))

	stored, storedRevision, err := comp.readEntity(ctx, structuralGateEntity)
	require.NoError(t, err)
	assert.Equal(t, baseline.Triples, stored.Triples, "stored triples must be unchanged")
	assert.Equal(t, baselineRevision, storedRevision, "stored KV revision must be unchanged")
}

// TestIngestEntity_InvalidPredicate_NothingPersisted pins the Graphable
// fact-arrival lane (the primary vector for product/source-authored
// predicates): applyIngest's candidate validation refuses the malformed predicate
// before its redelivery guard, so the input is terminated and nothing is persisted.
// The lane's guard already holds this input's generation and sequence: without the
// validation the guard would take it for a redelivery and Ack it.
func TestIngestEntity_InvalidPredicate_NothingPersisted(t *testing.T) {
	comp := createTestComponentWithMockKV(t, withAuthority("acme", "ops"))
	ctx := context.Background()

	const ingestID = "acme.ops.robotics.gcs.drone.888"
	comp.ingestGuardMem = []*laneGuard{newLaneGuard(16)}
	comp.ingestGuardMem[0].set(guardKey(ingestID, "ENTITY"), guardRecord{generation: 1, seq: 7})

	now := time.Now()
	decision, err := comp.applyIngest(ctx, 0, ingestWork{
		entity: &graph.EntityState{
			ID:          ingestID,
			MessageType: structuralGateTestType,
			UpdatedAt:   now,
			Triples: []message.Triple{
				{Subject: ingestID, Predicate: "agent.role", Object: "researcher", Timestamp: now, Confidence: 1.0}, // predicate-audit:invalid {"kind":"stored-predicate","value":"agent.role","reason":"arity"}
			},
		},
		entityID: ingestID, stream: "ENTITY", generation: 1, seq: 7,
	})
	require.Error(t, err, "Graphable ingest must reject a malformed predicate")
	assert.Equal(t, natsclient.DeliveryDecisionTerminate, decision, "a malformed candidate can never apply")
	assert.True(t, errs.IsInvalid(err), "classified invalid (do-not-retry)")
	assert.Contains(t, err.Error(), "agent.role", "the error must name the offending predicate")

	_, getErr := comp.entityBucket.Get(ctx, ingestID)
	require.Error(t, getErr, "nothing may be persisted for the rejected ingest")
	assert.True(t, errors.Is(getErr, natsclient.ErrKVKeyNotFound))
}

// TestHandleCanonicalAppend_ValidPredicate_PersistsMergeIntact is the regression guard: a
// fully-conforming mutation passes the structural gate and persists with the existing merge
// semantics intact (append on the entity, KV revision advanced, prior triples preserved).
// Includes the "value" collision case: a real 3-part predicate ending in the literal
// segment "value".
func TestHandleCanonicalAppend_ValidPredicate_PersistsMergeIntact(t *testing.T) {
	comp := createTestComponentWithMockKV(t, withAuthority("acme", "ops"))
	ctx := context.Background()

	baseline, baselineRevision := seedStructuralGateEntity(t, comp, structuralGateEntity)

	counter := comp.mutationRejections.WithLabelValues(structuralAppendSubject, graph.ErrorCodeStructuralInvalid)
	before := testutil.ToFloat64(counter)

	handler := meteredRoute(t, comp, structuralAppendSubject)
	reqBytes, err := json.Marshal(graph.AppendTriplesRequest{Triples: withTestMetadata(message.Triple{
		Subject: structuralGateEntity, Predicate: "sensorml.capability.value", Object: "50m",
		Timestamp: time.Now(), Confidence: 1.0,
	})})
	require.NoError(t, err)

	respBytes, err := handler(ctx, reqBytes)
	require.NoError(t, err, "a conforming mutation must pass the gate and persist")

	var resp graph.AppendTriplesResponse
	require.NoError(t, json.Unmarshal(respBytes, &resp))
	require.Len(t, resp.Results, 1)
	assert.NotZero(t, resp.Results[0].KVRevision, "success response carries the post-write revision")

	stored, storedRevision, err := comp.readEntity(ctx, structuralGateEntity)
	require.NoError(t, err)
	assert.Equal(t, len(baseline.Triples)+1, len(stored.Triples),
		"the new triple appends; prior triples are preserved (merge semantics intact)")
	var seedPreserved, newPersisted bool
	for _, tr := range stored.Triples {
		if tr.Predicate == "sensor.temperature.celsius" {
			seedPreserved = true
		}
		if tr.Predicate == "sensorml.capability.value" {
			newPersisted = true
		}
	}
	assert.True(t, seedPreserved, "seed triple preserved")
	assert.True(t, newPersisted, "new triple persisted")
	assert.Greater(t, storedRevision, baselineRevision, "KV revision advances on write")

	assert.InDelta(t, before, testutil.ToFloat64(counter), 0.0001,
		"no structural rejection metered for a conforming mutation")
}
