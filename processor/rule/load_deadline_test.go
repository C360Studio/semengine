package rule

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// deadlineRuleWith is an entity rule matching while test.status.level is 2 or
// more, with deadline and one on_deadline publish, and extra spliced in.
func deadlineRuleWith(deadline, extra string) string {
	return fmt.Sprintf(`{"id": "linger", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
	  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
	  "deadline": %q, "on_deadline": [{"type": "publish", "subject": "alerts.linger"}]%s}`, deadline, extra)
}

// Requirement: rule-definitions/"A deadline is checked at load" and "A deadline
// goes only where every entry is recorded".
func TestLoadDeadline(t *testing.T) {
	declareTestPredicates()
	h := builtinHandlers(t)

	for _, deadline := range []string{"1s", "10m", "720h"} {
		t.Run("a deadline of "+deadline+" loads", func(t *testing.T) {
			rule, err := Load(decodeTestRule(t, deadlineRuleWith(deadline, "")), loadSource, h)
			require.NoError(t, err)
			want, err := time.ParseDuration(deadline)
			require.NoError(t, err)
			assert.Equal(t, want, rule.deadline)
			require.Len(t, rule.onDeadline, 1, "the on_deadline action is loaded")
			assert.Equal(t, ActionTypePublish, rule.onDeadline[0].Type)
			assert.Empty(t, rule.def.OnDeadline, "the checked list replaces the definition's")
		})
	}

	t.Run("a rule without a deadline has none", func(t *testing.T) {
		rule, err := Load(decodeTestRule(t, `{"id": "plain", "type": "expression",
		  "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "on_enter": [{"type": "publish", "subject": "a.b"}]}`), loadSource, h)
		require.NoError(t, err)
		assert.Zero(t, rule.deadline)
		assert.Empty(t, rule.onDeadline)
	})

	const onDeadline = `"on_deadline": [{"type": "publish", "subject": "alerts.linger"}]`
	refusals := []struct {
		name, id, rule, position, cause string
	}{
		{"a deadline that does not parse", "linger", deadlineRuleWith("ten minutes", ""), "deadline", `"ten minutes"`},
		{"a deadline under a second", "linger", deadlineRuleWith("500ms", ""), "deadline", "1s"},
		{"a deadline over 720 hours", "linger", deadlineRuleWith("721h", ""), "deadline", "720h"},
		{"a deadline with no on_deadline list", "linger", `{"id": "linger", "type": "expression",
		  "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}], "deadline": "10m"}`,
			"deadline", "on_deadline"},
		{"an on_deadline list with no deadline", "linger", `{"id": "linger", "type": "expression",
		  "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}], ` + onDeadline + `}`,
			"on_deadline", "deadline"},
		{"a deadline with a cooldown", "linger", deadlineRuleWith("10m", `, "cooldown": "1m"`), "deadline", "cooldown"},
		{"a deadline with fire_every_n_events", "linger", deadlineRuleWith("10m", `, "fire_every_n_events": 2`),
			"deadline", "fire_every_n_events"},
		{"a deadline on a message rule", "linger", `{"id": "linger", "type": "expression",
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "deadline": "10m", ` + onDeadline + `}`, "deadline", "entity"},
		{"a deadline on a cron rule", "pulse", cronRuleWith("@daily", `, "deadline": "10m", `+onDeadline),
			"deadline", "cron"},
		{"an on_deadline list on a cron rule", "pulse", cronRuleWith("@daily", `, `+onDeadline),
			"on_deadline", "cron"},
		{"an on_deadline action of no registered type", "linger", `{"id": "linger", "type": "expression",
		  "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "deadline": "10m", "on_deadline": [{"type": "page_oncall"}]}`, "on_deadline[0]", "page_oncall"},
		{"an on_deadline guard on a message field", "linger", `{"id": "linger", "type": "expression",
		  "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "deadline": "10m", "on_deadline": [{"type": "publish", "subject": "a.b",
		    "when": [{"field": "$message.kind", "operator": "eq", "value": "x"}]}]}`,
			"on_deadline[0].when[0]", "$message.kind"},
	}
	for _, tc := range refusals {
		for _, enabled := range []bool{true, false} {
			t.Run(fmt.Sprintf("refuses %s, enabled %t", tc.name, enabled), func(t *testing.T) {
				def := decodeTestRule(t, tc.rule)
				def.Enabled = enabled
				rule, err := Load(def, loadSource, h)
				require.Error(t, err)
				assert.Nil(t, rule)
				assertLoadRefusal(t, err, tc.id, tc.position, tc.cause)
			})
		}
	}
}

// Requirement: rule-definitions/"A deadline is checked at load": the two
// fields decode strictly and survive a round trip and a copy.
func TestDeadlineDefinitionRoundTrip(t *testing.T) {
	def := decodeTestRule(t, deadlineRuleWith("10m", ""))
	assert.Equal(t, "10m", def.Deadline)
	require.Len(t, def.OnDeadline, 1)

	// A copy re-encodes each body, so it compares as JSON.
	copied, err := copyDefinition(def, loadSource)
	require.NoError(t, err)
	assert.Equal(t, def.Deadline, copied.Deadline)
	require.Len(t, copied.OnDeadline, 1)
	assert.JSONEq(t, string(def.OnDeadline[0].Body), string(copied.OnDeadline[0].Body))

	cloned := cloneDefinition(def)
	assert.Equal(t, def, cloned)
	cloned.OnDeadline[0].Body[0] = 'X'
	assert.NotEqual(t, cloned.OnDeadline[0].Body, def.OnDeadline[0].Body, "the clone shares no action body")

	empty := decodeTestRule(t, `{"id": "x", "type": "expression",
	  "entity": {"pattern": "c360.*.*.*.*.*"},
	  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}], "on_deadline": []}`)
	assert.Nil(t, empty.OnDeadline, "an empty on_deadline list decodes as an absent one")
}
