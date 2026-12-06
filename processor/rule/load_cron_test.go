package rule

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cronRuleWith is an enabled cron rule with one publish action and the
// schedule given, carrying extra keys after the action list.
func cronRuleWith(schedule, extra string) string {
	return fmt.Sprintf(`{"id": "pulse", "type": "cron", "schedule": %q,
	  "actions": [{"type": "publish", "subject": "reports.pulse"}]%s}`, schedule, extra)
}

// Requirement: rule-definitions/"A rule carries only what its type can use"
// and "A cron schedule has one parser".
func TestLoadCronRule(t *testing.T) {
	declareTestPredicates()
	h := builtinHandlers(t)

	t.Run("accepted forms", func(t *testing.T) {
		for _, schedule := range []string{
			"0 9 * * *", "@daily", "@every 90m", "@every 1s", "0 9 * * MON-FRI",
			"TZ=UTC 0 9 * * *", "CRON_TZ=Asia/Tokyo 0 9 * * *",
		} {
			for _, enabled := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s, enabled %t", schedule, enabled), func(t *testing.T) {
					def := decodeTestRule(t, cronRuleWith(schedule, ""))
					def.Enabled = enabled
					rule, err := Load(def, loadSource, h)
					require.NoError(t, err)
					require.NotNil(t, rule)
					assert.NotNil(t, rule.schedule, "the schedule is parsed at load")
				})
			}
		}
	})

	t.Run("a zone prefix sets the schedule's zone", func(t *testing.T) {
		rule, err := Load(decodeTestRule(t, cronRuleWith("CRON_TZ=Asia/Tokyo 0 9 * * *", "")), loadSource, h)
		require.NoError(t, err)
		// Tokyo is nine hours ahead of UTC all year, so 09:00 there is 00:00
		// UTC; 08:00 UTC on 30 November is 17:00 in Tokyo, past that day's
		// 09:00, so the next is 1 December.
		after := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
		want := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		got := rule.schedule.Next(after)
		assert.True(t, want.Equal(got), "next after %s: got %s, want %s", after, got, want)
	})

	t.Run("an enabled cron rule loads", func(t *testing.T) {
		def := decodeTestRule(t, cronRuleWith("@daily", ""))
		require.True(t, def.Enabled)
		rule, err := Load(def, loadSource, h)
		require.NoError(t, err)
		assert.NotNil(t, rule)
	})

	const action = `[{"type": "publish", "subject": "a.b"}]`
	refusals := []struct {
		name     string
		rule     string
		position string
		cause    string
	}{
		{"no schedule", `{"id": "pulse", "type": "cron", "actions": ` + action + `}`, "schedule", "needs a schedule"},
		{"an unparsable schedule", cronRuleWith("every morning", ""), "schedule", `"every morning"`},
		{"a six-field schedule", cronRuleWith("0 0 9 * * *", ""), "schedule", `"0 0 9 * * *"`},
		{"a descriptor the parser does not know", cronRuleWith("@reboot", ""), "schedule", `"@reboot"`},
		{"a zone prefix with no schedule after it", cronRuleWith("TZ=UTC", ""), "schedule", `"TZ=UTC"`},
		{"an unknown zone", cronRuleWith("TZ=Mars/Olympus 0 9 * * *", ""), "schedule", "Mars/Olympus"},
		{"no action", `{"id": "pulse", "type": "cron", "schedule": "@daily"}`, "actions", "at least one action"},
		{"a condition", cronRuleWith("@daily",
			`, "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}]`), "conditions", "cron"},
		{"on_enter", cronRuleWith("@daily", `, "on_enter": `+action), "on_enter", "cron"},
		{"on_exit", cronRuleWith("@daily", `, "on_exit": `+action), "on_exit", "cron"},
		{"while_true", cronRuleWith("@daily", `, "while_true": `+action), "while_true", "cron"},
		{"on_recovery", cronRuleWith("@daily", `, "on_recovery": `+action), "on_recovery", "cron"},
		{"rerun_on_recovery", cronRuleWith("@daily", `, "rerun_on_recovery": true`), "rerun_on_recovery", "cron"},
		{"max_iterations", cronRuleWith("@daily", `, "max_iterations": 3`), "max_iterations", "cron"},
		{"an entity pattern", cronRuleWith("@daily", `, "entity": {"pattern": "c360.*.*.*.*.*"}`), "entity.pattern", "cron"},
		{"a logic of or", cronRuleWith("@daily", `, "logic": "or"`), "logic", `"or"`},
	}
	for _, tc := range refusals {
		for _, enabled := range []bool{true, false} {
			t.Run(fmt.Sprintf("refuses %s, enabled %t", tc.name, enabled), func(t *testing.T) {
				def := decodeTestRule(t, tc.rule)
				def.Enabled = enabled
				rule, err := Load(def, loadSource, h)
				require.Error(t, err)
				assert.Nil(t, rule)
				assertLoadRefusal(t, err, "pulse", tc.position, tc.cause)
			})
		}
	}
}

// Requirement: rule-definitions/"A rule carries only what its type can use",
// scenario "Actions on an expression rule".
func TestExpressionRuleRefusesCronFields(t *testing.T) {
	declareTestPredicates()
	h := builtinHandlers(t)
	const rule = `{"id": "r1", "type": "expression",
	  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
	  "on_enter": [{"type": "publish", "subject": "a.b"}]%s}`

	cases := []struct {
		name, extra, position, cause string
	}{
		{"an actions list", `, "actions": [{"type": "publish", "subject": "a.c"}]`, "actions", "never run"},
		{"a schedule", `, "schedule": "@daily"`, "schedule", "never"},
	}
	for _, tc := range cases {
		for _, enabled := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, enabled %t", tc.name, enabled), func(t *testing.T) {
				def := decodeTestRule(t, fmt.Sprintf(rule, tc.extra))
				def.Enabled = enabled
				loaded, err := Load(def, loadSource, h)
				require.Error(t, err)
				assert.Nil(t, loaded)
				assertLoadRefusal(t, err, "r1", tc.position, tc.cause)
			})
		}
	}

	t.Run("without them it loads", func(t *testing.T) {
		loaded, err := Load(decodeTestRule(t, fmt.Sprintf(rule, "")), loadSource, h)
		require.NoError(t, err)
		assert.NotNil(t, loaded)
	})
}

// Requirement: rule-definitions/"A cron action's guard reads only what a tick
// fills". The guard under test is the second of the second action's, so a
// refusal must name actions[1].when[1].
func TestCronWhenPathCheck(t *testing.T) {
	declareTestPredicates()
	const rule = `{"id": "pulse", "type": "cron", "schedule": "@daily", "actions": [
	  {"type": "publish", "subject": "a.b"},
	  {"type": "publish", "subject": "a.c", "when": [
	    {"field": %q, "operator": "eq", "value": "x"},
	    {"field": %q, "operator": "eq", "value": %q}]}]}`

	// With lifecycle actions on, a lifecycle field passes the lifecycle check,
	// so only the cron check can refuse it.
	h, err := NewHandlers(nil, HandlerConfig{LifecycleActions: true})
	require.NoError(t, err)

	refused := []struct{ name, field, value, cause string }{
		{"an entity field", "$entity.id", "x", `"$entity.id"`},
		{"a lifecycle field", "$entity.lifecycle.phase", "x", `"$entity.lifecycle.phase"`},
		{"a message field", "$message.zone", "x", `"$message.zone"`},
		{"a previous value", "$prev.test.status.level", "x", `"$prev.test.status.level"`},
		{"a state field a guard is otherwise given", "$state.iteration", "x", `"$state.iteration"`},
		{"an entity token in a value", structuralPredicate, "zone-$entity.id", `"zone-$entity.id"`},
		{"a message token in a value", structuralPredicate, "$message.zone", `"$message.zone"`},
		{"a previous value in a value", structuralPredicate, "was $prev.test.status.level", `"was $prev.test.status.level"`},
		{"a state token in a value", structuralPredicate, "$state.iteration", `"$state.iteration"`},
	}
	for _, tc := range refused {
		for _, enabled := range []bool{true, false} {
			t.Run(fmt.Sprintf("refuses %s, enabled %t", tc.name, enabled), func(t *testing.T) {
				def := decodeTestRule(t, fmt.Sprintf(rule, structuralPredicate, tc.field, tc.value))
				def.Enabled = enabled
				loaded, err := Load(def, loadSource, h)
				require.Error(t, err)
				assert.Nil(t, loaded)
				assertLoadRefusal(t, err, "pulse", "actions[1].when[1]", tc.cause)
			})
		}
	}

	t.Run("the spec's case: an entity field in the first action's guard", func(t *testing.T) {
		def := decodeTestRule(t, `{"id": "pulse", "type": "cron", "schedule": "@daily", "actions": [
		  {"type": "publish", "subject": "a.b", "when": [{"field": "$entity.id", "operator": "eq", "value": "x"}]}]}`)
		_, err := Load(def, loadSource, h)
		require.Error(t, err)
		assertLoadRefusal(t, err, "pulse", "actions[0].when[0]", `"$entity.id"`)
	})

	t.Run("a guard on a declared predicate loads", func(t *testing.T) {
		def := decodeTestRule(t, fmt.Sprintf(rule, structuralPredicate, structuralPredicate, "x"))
		loaded, err := Load(def, loadSource, h)
		require.NoError(t, err)
		assert.NotNil(t, loaded)
	})
}
