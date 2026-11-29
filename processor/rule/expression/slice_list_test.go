package expression

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/semantictest"
	"github.com/c360studio/semengine/message"
)

// A list built in Go is any slice type, not only the []interface{} a JSON
// decode makes. Each case states its expected result; where a case gives
// jsonMsg, the same message spelled with []interface{} must agree.
func TestGoSlicesAreLists(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		state    StateFields
		msg      MessageFields
		cond     ConditionExpression
		want     bool
		jsonMsg  MessageFields // the same message with a []interface{} field; nil when not applicable
		jsonWant bool
	}{
		{
			name: "in []string finds the field",
			msg:  MessageFields{"status": "standby"},
			cond: ConditionExpression{Field: "$message.status", Operator: OpIn, Value: []string{"active", "standby"}},
			want: true,
		},
		{
			name: "in []string misses the field",
			msg:  MessageFields{"status": "standby"},
			cond: ConditionExpression{Field: "$message.status", Operator: OpIn, Value: []string{"active"}},
			want: false,
		},
		{
			name: "in []float64 finds a number",
			msg:  MessageFields{"level": 2.5},
			cond: ConditionExpression{Field: "$message.level", Operator: OpIn, Value: []float64{1, 2.5}},
			want: true,
		},
		{
			name: "in []float64 misses a number",
			msg:  MessageFields{"level": 2},
			cond: ConditionExpression{Field: "$message.level", Operator: OpIn, Value: []float64{1}},
			want: false,
		},
		{
			name: "in a nil []string is an empty list",
			msg:  MessageFields{"status": "standby"},
			cond: ConditionExpression{Field: "$message.status", Operator: OpIn, Value: []string(nil)},
			want: false,
		},
		{
			name: "not_in []string with the field absent from the list",
			msg:  MessageFields{"status": "standby"},
			cond: ConditionExpression{Field: "$message.status", Operator: OpNotIn, Value: []string{"active"}},
			want: true,
		},
		{
			name: "not_in []string with the field in the list",
			msg:  MessageFields{"status": "standby"},
			cond: ConditionExpression{Field: "$message.status", Operator: OpNotIn, Value: []string{"standby"}},
			want: false,
		},
		{
			name: "not_in []float64 with the number absent from the list",
			msg:  MessageFields{"level": 2},
			cond: ConditionExpression{Field: "$message.level", Operator: OpNotIn, Value: []float64{1, 3}},
			want: true,
		},
		{
			name: "not_in []float64 with the number in the list",
			msg:  MessageFields{"level": 2},
			cond: ConditionExpression{Field: "$message.level", Operator: OpNotIn, Value: []float64{1, 2}},
			want: false,
		},
		{
			name: "between []int inside the range",
			msg:  MessageFields{"celsius": 20},
			cond: ConditionExpression{Field: "$message.celsius", Operator: OpBetween, Value: []int{10, 30}},
			want: true,
		},
		{
			name: "between []float64 outside the range",
			msg:  MessageFields{"celsius": 20},
			cond: ConditionExpression{Field: "$message.celsius", Operator: OpBetween, Value: []float64{10, 15}},
			want: false,
		},
		{
			name:  "array_contains on a []string state field finds an item",
			state: StateFields{"$state.tags": []string{"urgent", "late"}},
			cond:  ConditionExpression{Field: "$state.tags", Operator: OpArrayContains, Value: "urgent"},
			want:  true,
		},
		{
			name:  "array_contains on a []string state field misses an absent item",
			state: StateFields{"$state.tags": []string{"urgent", "late"}},
			cond:  ConditionExpression{Field: "$state.tags", Operator: OpArrayContains, Value: "early"},
			want:  false,
		},
		{
			name:     "array_contains on a []string message field finds an item",
			msg:      MessageFields{"tags": []string{"urgent", "late"}},
			cond:     ConditionExpression{Field: "$message.tags", Operator: OpArrayContains, Value: "late"},
			want:     true,
			jsonMsg:  MessageFields{"tags": []interface{}{"urgent", "late"}},
			jsonWant: true,
		},
		{
			name:     "array_contains on a []string message field misses an absent item",
			msg:      MessageFields{"tags": []string{"urgent", "late"}},
			cond:     ConditionExpression{Field: "$message.tags", Operator: OpArrayContains, Value: "early"},
			want:     false,
			jsonMsg:  MessageFields{"tags": []interface{}{"urgent", "late"}},
			jsonWant: false,
		},
		{
			name:     "array_contains on a []byte field reads each byte",
			msg:      MessageFields{"raw": []byte{104, 105}},
			cond:     ConditionExpression{Field: "$message.raw", Operator: OpArrayContains, Value: 105},
			want:     true,
			jsonMsg:  MessageFields{"raw": []interface{}{104, 105}},
			jsonWant: true,
		},
		{
			name:     "length_eq counts a []int field",
			msg:      MessageFields{"ids": []int{7, 8, 9}},
			cond:     ConditionExpression{Field: "$message.ids", Operator: OpLengthEq, Value: 3},
			want:     true,
			jsonMsg:  MessageFields{"ids": []interface{}{7, 8, 9}},
			jsonWant: true,
		},
		{
			name: "length_eq counts a []byte field",
			msg:  MessageFields{"raw": []byte{104, 105}},
			cond: ConditionExpression{Field: "$message.raw", Operator: OpLengthEq, Value: 2},
			want: true,
		},
	}
	evaluator := NewExpressionEvaluator()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := evaluator.EvaluateWithStateAndMessage(nil, tc.state, tc.msg,
				LogicalExpression{Conditions: []ConditionExpression{tc.cond}, Logic: LogicAnd})
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)

			if tc.jsonMsg != nil {
				got, err := evaluator.EvaluateWithStateAndMessage(nil, tc.state, tc.jsonMsg,
					LogicalExpression{Conditions: []ConditionExpression{tc.cond}, Logic: LogicAnd})
				require.NoError(t, err)
				assert.Equal(t, tc.jsonWant, got, "the []interface{} field must agree")
			}
		})
	}
}

// A between with a Go slice still needs exactly two values.
func TestBetweenGoSliceNeedsTwoValues(t *testing.T) {
	t.Parallel()
	_, err := NewExpressionEvaluator().EvaluateWithStateAndMessage(nil, nil, MessageFields{"celsius": 20},
		LogicalExpression{Conditions: []ConditionExpression{
			{Field: "$message.celsius", Operator: OpBetween, Value: []int{1, 2, 3}},
		}, Logic: LogicAnd})
	require.Error(t, err)
}

// A transition's from may be a Go []string.
func TestTransitionFromGoSlice(t *testing.T) {
	t.Parallel()
	entityID := semantictest.EntityID(t, "test", "rule", "expression", "transition", "plan", "002")
	entity := createTestEntity(entityID, []message.Triple{
		{Subject: entityID, Predicate: "workflow.plan.status", Object: "drafting", Source: "test", Timestamp: time.Now()},
	})
	cond := ConditionExpression{
		Field:    "workflow.plan.status",
		Operator: OpTransition,
		Value:    "drafting",
		From:     []string{"created", "rejected"},
	}
	evaluator := NewExpressionEvaluator()
	for prev, want := range map[string]bool{"rejected": true, "approved": false} {
		got, err := evaluator.EvaluateWithStateAndMessage(entity,
			StateFields{"$prev.workflow.plan.status": prev}, nil,
			LogicalExpression{Conditions: []ConditionExpression{cond}, Logic: LogicAnd})
		require.NoError(t, err)
		assert.Equal(t, want, got, "previous value %q", prev)
	}
}
