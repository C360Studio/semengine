package expression

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/semantictest"
	"github.com/c360studio/semengine/message"
)

// A Go float NaN means "no number", so it equals nothing and is neither
// less nor greater than anything, on either side of the comparison. ne and
// not_in stay the exact negations of eq and in. Expected results are
// written out by hand.
func TestNaNComparesUnordered(t *testing.T) {
	nans := []any{math.NaN(), float32(math.NaN())}
	others := []any{5.0, 5, float32(5), "5", "NaN", math.NaN(), float32(math.NaN())}
	ops := []struct {
		name string
		op   func(any, any) (bool, error)
		want bool
	}{
		{"eq", operatorEqual, false},
		{"lt", operatorLessThan, false},
		{"lte", operatorLessThanEqual, false},
		{"gt", operatorGreaterThan, false},
		{"gte", operatorGreaterThanEqual, false},
		{"ne", operatorNotEqual, true},
	}
	for _, nan := range nans {
		for _, other := range others {
			for _, o := range ops {
				for _, pair := range [][2]any{{nan, other}, {other, nan}} {
					name := fmt.Sprintf("%T(%v) %s %T(%v)", pair[0], pair[0], o.name, pair[1], pair[1])
					t.Run(name, func(t *testing.T) {
						got, err := o.op(pair[0], pair[1])
						require.NoError(t, err)
						assert.Equal(t, o.want, got)
					})
				}
			}
		}
	}
}

func TestNaNInListOperators(t *testing.T) {
	nan := math.NaN()
	cases := []struct {
		name  string
		op    func(any, any) (bool, error)
		field any
		value any
		want  bool
	}{
		{"NaN between 0 and 10", operatorBetween, nan, []any{0, 10}, false},
		{"float32 NaN between 0 and 10", operatorBetween, float32(nan), []any{0, 10}, false},
		{"5 between NaN and 10", operatorBetween, 5, []any{nan, 10}, false},
		{"5 between 0 and NaN", operatorBetween, 5, []any{0, nan}, false},
		{"NaN in a list of NaN, its text and 5", operatorIn, nan, []any{nan, "NaN", 5}, false},
		{"NaN not_in a list of NaN, its text and 5", operatorNotIn, nan, []any{nan, "NaN", 5}, true},
		// Each entry is checked on its own: a NaN entry matches nothing, the
		// next entry still can.
		{"5 in [NaN, 5]", operatorIn, 5, []any{nan, 5}, true},
		{"5 not_in [NaN, 5]", operatorNotIn, 5, []any{nan, 5}, false},
		{"5 not_in [NaN]", operatorNotIn, 5, []any{nan}, true},
		// A slice built in Go is a list too; its NaN entries match nothing.
		{"5 in []float64{NaN, 5}", operatorIn, 5, []float64{nan, 5}, true},
		{"NaN in []float64{NaN}", operatorIn, nan, []float64{nan}, false},
		{"[]float64{NaN} contains NaN", operatorArrayContains, []float64{nan}, nan, false},
		{"[NaN] contains NaN", operatorArrayContains, []any{nan}, nan, false},
		{"[5] contains NaN", operatorArrayContains, []any{5}, nan, false},
		{"[NaN, 5] contains 5", operatorArrayContains, []any{nan, 5}, 5, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.op(tc.field, tc.value)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestNaNTransition(t *testing.T) {
	evaluator := NewExpressionEvaluator()
	entityID := semantictest.EntityID(t, "test", "rule", "expression", "transition", "sensor", "001")
	const field = "robotics.battery.level"
	entity := func(current any) []message.Triple {
		return []message.Triple{{Subject: entityID, Predicate: field, Object: current, Source: "test", Timestamp: time.Now()}}
	}
	cases := []struct {
		name    string
		current any
		prev    any
		value   any
		from    any
		want    bool
	}{
		{"a NaN current value is not the target", math.NaN(), 3, 5, nil, false},
		{"a NaN current value is not the target, with from", math.NaN(), 3, 5, []any{3}, false},
		{"a NaN previous value matches no from entry", 5, math.NaN(), 5, []any{3}, false},
		{"a NaN previous value matches no NaN from entry", 5, math.NaN(), 5, []any{math.NaN()}, false},
		{"a NaN previous value differs from the current one", 5, math.NaN(), 5, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := evaluator.EvaluateWithStateAndMessage(
				createTestEntity(entityID, entity(tc.current)),
				StateFields{"$prev." + field: tc.prev},
				nil,
				LogicalExpression{Conditions: []ConditionExpression{
					{Field: field, Operator: OpTransition, Value: tc.value, From: tc.from},
				}},
			)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}
