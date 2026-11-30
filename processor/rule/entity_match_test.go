package rule

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/semantictest"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/lifecycle"
	"github.com/c360studio/semengine/vocabulary"
)

// Requirement: rule-matching/"Firing and asking share one match" and
// rule-substitution/"Lifecycle names read the context's lifecycle manager":
// the entity match with condition values filled from the entity and
// lifecycle fields read through the lookup it is given.

// A condition value read from another of the entity's triples gates the
// match on the two being equal; an absent triple fills the value with
// nothing, which is no match and nothing logged.
func TestTripleValueCondition(t *testing.T) {
	log := captureWarnings(t)
	vocabulary.Register("openspec.change.validated")
	vocabulary.Register("openspec.change.revision")
	r := loadExpression(t, "and", `[{"field": "openspec.change.validated", "operator": "eq",
	  "value": "$entity.triple.openspec.change.revision.value", "required": true}]`)
	id := sensorID(t, "010")
	validated := message.Triple{Predicate: "openspec.change.validated", Object: "r42"}

	for _, c := range []struct {
		name    string
		triples []message.Triple
		want    bool
	}{
		{"the revisions are equal", []message.Triple{validated, {Predicate: "openspec.change.revision", Object: "r42"}}, true},
		{"the revision is absent", []message.Triple{validated}, false},
		{"the revisions differ", []message.Triple{validated, {Predicate: "openspec.change.revision", Object: "r43"}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			fired, err := fire(t, r, entityWith(id, c.triples...))
			require.NoError(t, err)
			assert.Equal(t, c.want, fired, "firing match")

			got, err := r.Matches(t.Context(), entityWith(id, c.triples...))
			require.NoError(t, err)
			assert.Equal(t, c.want, got, "Matches")

			assert.Empty(t, log.take(t), "the match logs nothing")
		})
	}
}

// An ordering operator compares numbers when both sides read as finite
// numbers, text that holds one included, and compares text otherwise.
func TestNumericCompareOfTextObjects(t *testing.T) {
	predicate := semantictest.Predicate(t, "test", "metric", "value")
	vocabulary.Register(predicate)
	id := sensorID(t, "011")

	for _, c := range []struct {
		name     string
		object   any
		operator string
		want     bool
	}{
		// 9.9 and 10 compare one way as numbers and the other as text.
		{"text 9.9 lt 10", "9.9", "lt", true},
		{"text 9.9 gt 10", "9.9", "gt", false},
		{"text 0.4 lt 0.5", "0.4", "lt", true},
		{"text 0.8 gt 0.5", "0.8", "gt", true},
		{"number 9.9 lt 10", 9.9, "lt", true},
		{"number 9.9 gt 10", 9.9, "gt", false},
		{"json.Number 9.9 lt 10", json.Number("9.9"), "lt", true},
		{"json.Number 9.9 gt 10", json.Number("9.9"), "gt", false},
		// Text that is not a finite number is compared as text, and each of
		// these sorts after "10".
		{"text alpha lt 10", "alpha", "lt", false},
		{"text NaN lt 10", "NaN", "lt", false},
		{"text Inf lt 10", "Inf", "lt", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			compareTo := 10.0
			if c.object == "0.4" || c.object == "0.8" {
				compareTo = 0.5
			}
			conditions, err := json.Marshal([]map[string]any{{
				"field": predicate, "operator": c.operator, "value": compareTo, "required": true,
			}})
			require.NoError(t, err)
			r := loadExpression(t, "and", string(conditions))
			state := entityWith(id, message.Triple{Predicate: predicate, Object: c.object})

			fired, err := fire(t, r, state)
			require.NoError(t, err)
			assert.Equal(t, c.want, fired, "firing match")

			got, err := r.Matches(t.Context(), state)
			require.NoError(t, err)
			assert.Equal(t, c.want, got, "Matches")
		})
	}
}

// phaseIsFlying is a condition on the entity's lifecycle phase.
const phaseIsFlying = `[{"field": "$entity.lifecycle.phase", "operator": "eq", "value": "flying"}]`

// The lifecycle fields come from the evaluation's one lookup
// (TestEvaluatorLifecycleLookup); the match reads only what it is handed.
func TestEntityMatchLifecycle(t *testing.T) {
	// The field is absent, and the condition is not required.
	t.Run("with no lookup the phase is absent and the rule does not match", func(t *testing.T) {
		got, err := fire(t, loadExpression(t, "and", phaseIsFlying), entityWith(lifecycleEntityID(t, "002")))
		require.NoError(t, err)
		assert.False(t, got)
	})
}

// blockingLookup blocks every lookup until its context ends, closing started
// when the first begins.
type blockingLookup struct {
	*fakeLifecycleManager
	started chan struct{}
}

func (b *blockingLookup) LookupByEntityID(ctx context.Context, _ string) (lifecycle.Participant, error) {
	close(b.started)
	<-ctx.Done()
	return nil, ctx.Err()
}
