package rule

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semengine/vocabulary"
)

// Predicates the derivation tests declare.
const (
	deriveAlpha   = "test.derive.alpha"
	deriveBeta    = "test.derive.beta"
	deriveGamma   = "test.derive.gamma"
	deriveDelta   = "test.derive.delta"
	deriveEpsilon = "test.derive.epsilon"
	deriveOther   = "test.derive.other"
)

const derivePattern = "c360.platform1.robotics.mav1.drone.*"

func declareDerivePredicates() {
	for _, predicate := range []string{deriveAlpha, deriveBeta, deriveGamma, deriveDelta, deriveEpsilon, deriveOther} {
		vocabulary.Register(predicate)
	}
}

// decodeDefinitions decodes each rule's JSON as the elements of an array
// rules file, the rule at index i with the source decodeSource[i].
func decodeDefinitions(t require.TestingT, rules ...string) []sourcedDefinition {
	defs := make([]sourcedDefinition, 0, len(rules))
	for i, rule := range rules {
		source := fmt.Sprintf("%s[%d]", decodeSource, i)
		def, err := DecodeDefinition([]byte(rule), source)
		require.NoError(t, err, rule)
		defs = append(defs, sourcedDefinition{def: def, source: source})
	}
	return defs
}

// placeText is how a refusal names the action at list[position] of rule id,
// whose source is decodeSource[index].
func placeText(id string, index int, list string, position int) string {
	return fmt.Sprintf("rule %q (source %s[%d]): %s[%d]: ", id, decodeSource, index, list, position)
}

// reconcileBody is a reconcile action's JSON; subject is left out when empty.
func reconcileBody(contract, group, predicate, subject string) string {
	body := fmt.Sprintf(`{"type": "reconcile_predicates", "projection_contract": %q, "projection_group": %q, "predicate": %q`,
		contract, group, predicate)
	if subject != "" {
		body += fmt.Sprintf(`, "subject": %q`, subject)
	}
	return body + "}"
}

// ruleJSON is a rule's JSON with the given entity pattern (none when empty)
// and action lists, each list's actions already JSON.
func ruleJSON(id, pattern string, lists map[string][]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `{"id": %q, "type": "expression", "conditions": [{"field": "$state.iteration", "operator": "gt", "value": 0}]`, id)
	if pattern != "" {
		fmt.Fprintf(&b, `, "entity": {"pattern": %q}`, pattern)
	}
	for _, list := range actionListNames {
		if actions := lists[list]; len(actions) > 0 {
			fmt.Fprintf(&b, `, %q: [%s]`, list, strings.Join(actions, ", "))
		}
	}
	return b.String() + "}"
}

// actionListNames are a rule's action lists in the order a refusal ranks them.
var actionListNames = []string{"on_enter", "on_exit", "while_true", "on_recovery", "actions"}

func reconcileGroupOf(name string, predicates ...string) projection.PredicateGroup {
	return projection.PredicateGroup{Name: name, Mode: projection.ModeReconcile, Predicates: predicates}
}

func cloneContracts(in []projection.Contract) []projection.Contract {
	if in == nil {
		return nil
	}
	out := make([]projection.Contract, len(in))
	for i, c := range in {
		out[i] = c.Clone()
	}
	return out
}

// Requirements: rule-actions/"A pack's projection contracts come from its
// rules", "A pack gives each rule ID once", "Undeclared contracts are derived
// and never widened" and "Declared contracts cover every reconcile action".
func TestProjectionContracts(t *testing.T) {
	declareDerivePredicates()

	t.Run("every action list of every rule is read, in a fixed order", func(t *testing.T) {
		defs := decodeDefinitions(t,
			`{"id": "disabled", "type": "expression", "enabled": false,
			  "conditions": [{"field": "$state.iteration", "operator": "gt", "value": 0}],
			  "entity": {"pattern": "`+derivePattern+`"},
			  "on_enter": [`+reconcileBody("zeta", "state", deriveGamma, "")+`,
			    {"type": "add_triple", "predicate": "`+deriveAlpha+`", "object": "x"}],
			  "on_exit": [`+reconcileBody("alpha", "status", deriveBeta, "")+`],
			  "while_true": [`+reconcileBody("alpha", "status", deriveAlpha, "")+`],
			  "on_recovery": [`+reconcileBody("alpha", "status", deriveDelta, "")+`]}`,
			`{"id": "cron", "type": "cron",
			  "actions": [`+reconcileBody("cron", "status", deriveEpsilon, "c360.platform1.robotics.mav1.drone.007")+`]}`,
		)
		got, err := projectionContracts(defs, nil)
		require.NoError(t, err)
		assert.Equal(t, []projection.Contract{
			{Name: "alpha", EntityPattern: derivePattern,
				Groups: []projection.PredicateGroup{reconcileGroupOf("status", deriveAlpha, deriveBeta, deriveDelta)}},
			{Name: "cron", EntityPattern: "c360.platform1.robotics.mav1.drone.007",
				Groups: []projection.PredicateGroup{reconcileGroupOf("status", deriveEpsilon)}},
			{Name: "zeta", EntityPattern: derivePattern,
				Groups: []projection.PredicateGroup{reconcileGroupOf("state", deriveGamma)}},
		}, got)
	})

	t.Run("a pack with no reconcile action derives no contracts", func(t *testing.T) {
		defs := decodeDefinitions(t, ruleJSON("plain", derivePattern, map[string][]string{
			"on_enter": {`{"type": "publish", "subject": "alerts.raised"}`},
		}))
		got, err := projectionContracts(defs, nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("only a literal subject or the firing entity gives a pattern", func(t *testing.T) {
		cases := []struct {
			name, subject, pattern, want, wantErr string
		}{
			{name: "no subject uses the entity pattern", pattern: derivePattern, want: derivePattern},
			{name: "$entity.id uses the entity pattern", subject: "$entity.id", pattern: derivePattern, want: derivePattern},
			{name: "a literal is its own pattern", subject: "c360.platform1.robotics.mav1.drone.007", pattern: derivePattern,
				want: "c360.platform1.robotics.mav1.drone.007"},
			{name: "no subject and no entity pattern", wantErr: "declared projection contracts"},
			{name: "an entity triple", subject: "$entity.triple.agent.lineage.run-loop-entity-id", pattern: derivePattern,
				wantErr: "declared projection contracts"},
			{name: "a message field", subject: "$message.entity_id", pattern: derivePattern, wantErr: "declared projection contracts"},
			{name: "a template inside a literal", subject: "c360.platform1.$message.mav1.drone.001", pattern: derivePattern,
				wantErr: "declared projection contracts"},
			{name: "a malformed literal", subject: "c360.too.short", pattern: derivePattern, wantErr: "literal entity ID"},
			{name: "a wildcard literal", subject: "c360.platform1.robotics.mav1.drone.*", pattern: derivePattern,
				wantErr: "literal entity ID"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				defs := decodeDefinitions(t, ruleJSON("subject", tc.pattern, map[string][]string{
					"on_enter": {reconcileBody("subject-contract", "state", deriveAlpha, tc.subject)},
				}))
				got, err := projectionContracts(defs, nil)
				if tc.wantErr != "" {
					requireInvalidNaming(t, err, tc.wantErr, placeText("subject", 0, "on_enter", 0))
					assert.Nil(t, got)
					return
				}
				require.NoError(t, err)
				require.Len(t, got, 1)
				assert.Equal(t, tc.want, got[0].EntityPattern)
			})
		}
	})

	t.Run("two patterns under one name are refused, never widened", func(t *testing.T) {
		action := reconcileBody("conflict", "state", deriveAlpha, "")
		defs := decodeDefinitions(t,
			ruleJSON("zeta-rule", "c360.platform1.robotics.zeta.drone.*", map[string][]string{"on_exit": {action}}),
			ruleJSON("alpha-rule", "c360.platform1.robotics.alpha.drone.*", map[string][]string{"on_enter": {action}}),
		)
		got, err := projectionContracts(defs, nil)
		requireInvalidNaming(t, err, placeText("zeta-rule", 0, "on_exit", 0), "conflicting",
			`at rule "alpha-rule" (source `+decodeSource+`[1]) on_enter[0] and`)
		assert.NotContains(t, err.Error(), "c360.platform1.robotics.*.drone.*")
		assert.Nil(t, got)

		declared := []projection.Contract{{Name: "conflict", EntityPattern: "c360.platform1.robotics.*.drone.*",
			Groups: []projection.PredicateGroup{reconcileGroupOf("state", deriveAlpha)}}}
		got, err = projectionContracts(defs, declared)
		require.NoError(t, err)
		assert.Equal(t, declared, got)
	})

	t.Run("an action its derived contract cannot hold is refused naming it", func(t *testing.T) {
		cases := []struct {
			name, pattern, group, predicate, wantErr string
		}{
			{"an undeclared predicate", derivePattern, "state", "test.derive.undeclared", "not declared"},
			{"a group name that is not one token", derivePattern, "two words", deriveAlpha, "two words"},
			{"a malformed entity pattern", "c360.platform1.*", "state", deriveAlpha, "entity pattern"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				defs := decodeDefinitions(t,
					ruleJSON("fine", derivePattern, map[string][]string{"on_enter": {reconcileBody("c", "state", deriveAlpha, "")}}),
					ruleJSON("held", tc.pattern, map[string][]string{"on_exit": {reconcileBody("h", tc.group, tc.predicate, "")}}),
				)
				got, err := projectionContracts(defs, nil)
				requireInvalidNaming(t, err, placeText("held", 1, "on_exit", 0), tc.wantErr)
				assert.Nil(t, got)
			})
		}

		t.Run("one predicate in two groups of a contract", func(t *testing.T) {
			defs := decodeDefinitions(t,
				ruleJSON("second", derivePattern, map[string][]string{"on_enter": {reconcileBody("c", "status", deriveAlpha, "")}}),
				ruleJSON("first", derivePattern, map[string][]string{"on_enter": {reconcileBody("c", "state", deriveAlpha, "")}}),
			)
			got, err := projectionContracts(defs, nil)
			requireInvalidNaming(t, err, placeText("second", 0, "on_enter", 0), `"status"`,
				`group "state" at rule "first" (source `+decodeSource+`[1]) on_enter[0]`)
			assert.Nil(t, got)
		})
	})

	t.Run("declared contracts must cover every action", func(t *testing.T) {
		defs := decodeDefinitions(t, ruleJSON("override", derivePattern, map[string][]string{
			"on_enter": {reconcileBody("override", "state", deriveAlpha, "")},
		}))
		superset := []projection.Contract{{
			Name:            "override",
			MessageType:     message.Type{Domain: "test", Category: "override", Version: "v1"},
			EntityPattern:   "c360.*.robotics.mav1.drone.*",
			BirthPredicates: []string{deriveGamma},
			IndexingProfile: "control",
			Groups:          []projection.PredicateGroup{reconcileGroupOf("state", deriveBeta, deriveAlpha)},
		}}
		got, err := projectionContracts(defs, superset)
		require.NoError(t, err)
		assert.Equal(t, superset, got)
		got[0].Groups[0].Predicates[0] = deriveOther
		assert.Equal(t, deriveBeta, superset[0].Groups[0].Predicates[0], "the result is a copy")

		// A refusal of the declared set as a whole names no action.
		at := placeText("override", 0, "on_enter", 0)
		cases := []struct {
			name    string
			change  func([]projection.Contract) []projection.Contract
			wantErr []string
		}{
			{"an empty set", func([]projection.Contract) []projection.Contract { return []projection.Contract{} },
				[]string{at, `missing contract "override"`}},
			{"a missing predicate", func(in []projection.Contract) []projection.Contract {
				in[0].Groups[0].Predicates = []string{deriveBeta}
				return in
			}, []string{at, "does not cover predicate"}},
			{"a group in append mode", func(in []projection.Contract) []projection.Contract {
				in[0].Groups[0].Mode = projection.ModeAppend
				return in
			}, []string{at, "mode"}},
			{"a narrower pattern", func(in []projection.Contract) []projection.Contract {
				in[0].EntityPattern = "c360.platform1.robotics.mav1.drone.001"
				return in
			}, []string{at, "does not contain"}},
			{"a repeated contract", func(in []projection.Contract) []projection.Contract {
				return append(in, in[0])
			}, []string{"declared projection contracts", "duplicate contract"}},
		}
		for _, tc := range cases {
			t.Run("refuses "+tc.name, func(t *testing.T) {
				_, err := projectionContracts(defs, tc.change(cloneContracts(superset)))
				requireInvalidNaming(t, err, tc.wantErr...)
			})
		}
	})

	t.Run("a templated subject needs a declared set covering it", func(t *testing.T) {
		defs := decodeDefinitions(t, ruleJSON("dynamic", "", map[string][]string{
			"on_enter": {reconcileBody("dynamic", "state", deriveAlpha, "$entity.triple.agent.lineage.run-loop-entity-id")},
		}))
		_, err := projectionContracts(defs, nil)
		requireInvalidNaming(t, err, placeText("dynamic", 0, "on_enter", 0), "declared projection contracts")

		declared := []projection.Contract{{Name: "dynamic", EntityPattern: derivePattern,
			Groups: []projection.PredicateGroup{reconcileGroupOf("state", deriveAlpha)}}}
		got, err := projectionContracts(defs, declared)
		require.NoError(t, err)
		assert.Equal(t, declared, got)

		declared[0].Groups[0].Predicates = []string{deriveOther}
		_, err = projectionContracts(defs, declared)
		requireInvalidNaming(t, err, placeText("dynamic", 0, "on_enter", 0), "does not cover predicate")
	})

	t.Run("of several refusing actions the least by rule, list and position is named", func(t *testing.T) {
		bad := `{"type": "reconcile_predicates", "projection_group": "state", "predicate": "` + deriveAlpha + `"}`
		good := reconcileBody("c", "state", deriveAlpha, "")
		defs := decodeDefinitions(t,
			ruleJSON("b", derivePattern, map[string][]string{"on_enter": {bad}}),
			ruleJSON("a", derivePattern, map[string][]string{
				"actions":  {bad},
				"on_exit":  {good, bad},
				"on_enter": {good},
			}),
		)
		_, err := projectionContracts(defs, nil)
		requireInvalidNaming(t, err, placeText("a", 1, "on_exit", 1), "projection_contract")
		for _, other := range []string{`rule "b"`, "actions[0]"} {
			assert.NotContains(t, err.Error(), other)
		}
	})

	t.Run("a malformed predicate is refused naming its action", func(t *testing.T) {
		defs := decodeDefinitions(t,
			ruleJSON("a", derivePattern, map[string][]string{"on_enter": {reconcileBody("c", "state", "notapredicate", "")}}),
		)
		_, err := projectionContracts(defs, nil)
		requireInvalidNaming(t, err, placeText("a", 0, "on_enter", 0), "notapredicate")
	})

	t.Run("a rule ID given twice is refused, the least such ID named", func(t *testing.T) {
		body := reconcileBody("c", "state", deriveAlpha, "")
		rule := func(id string) string {
			return ruleJSON(id, derivePattern, map[string][]string{"on_enter": {body}})
		}
		defs := decodeDefinitions(t, rule("z"), rule("b"), rule("z"), rule("b"), rule("a"))
		_, err := projectionContracts(defs, nil)
		requireInvalidNaming(t, err, `"b"`)
		assert.NotContains(t, err.Error(), `"z"`)
	})

	t.Run("pattern containment", func(t *testing.T) {
		cases := []struct {
			declared, derived string
			want              bool
		}{
			{"a.b.c.d.e.f", "a.b.c.d.e.f", true},
			{"a.*.c.d.e.*", "a.b.c.d.e.f", true},
			{"a.*.c.d.e.*", "a.*.c.d.e.*", true},
			{"a.b.c.d.e.f", "a.*.c.d.e.*", false},
			{"a.b.c.d.e.f", "a.x.c.d.e.f", false},
		}
		for _, tc := range cases {
			assert.Equal(t, tc.want, patternContains(tc.declared, tc.derived), "%s contains %s", tc.declared, tc.derived)
		}
	})

	// The law: the contracts do not depend on the order of the rules. It runs
	// in its own subtest, so a failed example above does not stop it.
	t.Run("rule order does not matter", func(t *testing.T) {
		// Each generated pack is derived as drawn and in a shuffled order, and
		// the two results must be equal contracts or the same refusal. Named
		// witnesses run both outcomes first, so each comparison runs on every
		// test run; the refusing ones hold refused actions in two rules, given
		// greatest first.
		declared := []projection.Contract{
			{Name: "c1", EntityPattern: "c360.platform1.robotics.mav1.*.*",
				Groups: []projection.PredicateGroup{reconcileGroupOf("g1", deriveAlpha), reconcileGroupOf("g2", deriveBeta)}},
			{Name: "c2", EntityPattern: derivePattern, Groups: []projection.PredicateGroup{
				reconcileGroupOf("g1", deriveAlpha, deriveBeta),
				{Name: "g2", Mode: projection.ModeAppend, Predicates: []string{deriveGamma}},
			}},
		}
		accepted := decodeDefinitions(t,
			ruleJSON("r2", derivePattern, map[string][]string{"on_exit": {reconcileBody("c1", "g1", deriveAlpha, "")}}),
			ruleJSON("r1", derivePattern, map[string][]string{"on_enter": {reconcileBody("c1", "g2", deriveBeta, "")}}),
		)
		templated := decodeDefinitions(t,
			ruleJSON("r2", "", map[string][]string{"on_enter": {reconcileBody("c1", "g1", deriveAlpha, "")}}),
			ruleJSON("r1", derivePattern, map[string][]string{"actions": {reconcileBody("c1", "g1", deriveAlpha, "$message.x")}}),
		)
		noContract := `{"type": "reconcile_predicates", "projection_group": "g1", "predicate": "` + deriveAlpha + `"}`
		unreadable := decodeDefinitions(t,
			ruleJSON("r2", derivePattern, map[string][]string{"on_enter": {noContract}}),
			ruleJSON("r1", derivePattern, map[string][]string{"actions": {noContract}}),
		)
		checkRuleOrderLaw(t, accepted, reversed(accepted), nil, wantContracts)
		checkRuleOrderLaw(t, templated, reversed(templated), nil, wantRefusal)
		checkRuleOrderLaw(t, unreadable, reversed(unreadable), nil, wantRefusal)
		checkRuleOrderLaw(t, accepted, reversed(accepted), declared, wantContracts)

		subjects := []string{"", "", "$entity.id", "c360.platform1.robotics.mav1.drone.007", "$message.target", "c360.too.short"}
		patterns := []string{"", derivePattern, derivePattern, "c360.platform1.robotics.mav1.rover.*"}
		// Reconcile actions that may be accepted are drawn most often, so that
		// packs that derive contracts are common; one with no contract and a
		// publish action are drawn too.
		reconcile := rapid.Custom(func(rt *rapid.T) string {
			return reconcileBody(
				rapid.SampledFrom([]string{"c1", "c2"}).Draw(rt, "contract"),
				rapid.SampledFrom([]string{"g1", "g2"}).Draw(rt, "group"),
				rapid.SampledFrom([]string{deriveAlpha, deriveBeta, deriveGamma}).Draw(rt, "predicate"),
				rapid.SampledFrom(subjects).Draw(rt, "subject"))
		})
		action := rapid.OneOf(reconcile, reconcile, reconcile, reconcile,
			rapid.Just(`{"type": "reconcile_predicates", "projection_group": "g1", "predicate": "`+deriveAlpha+`"}`),
			rapid.Just(`{"type": "publish", "subject": "alerts.raised"}`),
		)
		outcomes := map[bool]int{} // derived contracts or not, logged after the run
		rapid.Check(t, func(rt *rapid.T) {
			ids := rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"a", "b", "c", "d", "e"}), 1, 4,
				rapid.ID[string]).Draw(rt, "ids")
			rules := make([]string, 0, len(ids))
			for _, id := range ids {
				lists := make(map[string][]string)
				for _, list := range actionListNames {
					lists[list] = rapid.SliceOfN(action, 0, 1).Draw(rt, list)
				}
				rules = append(rules, ruleJSON(id, rapid.SampledFrom(patterns).Draw(rt, "pattern"), lists))
			}
			defs := decodeDefinitions(rt, rules...)
			var packDeclared []projection.Contract
			switch rapid.IntRange(0, 2).Draw(rt, "declared") {
			case 1:
				packDeclared = []projection.Contract{}
			case 2:
				packDeclared = declared
			}
			outcomes[checkRuleOrderLaw(rt, defs, rapid.Permutation(defs).Draw(rt, "shuffled"), packDeclared, eitherOutcome)]++
		})
		t.Logf("generated packs: %d derived contracts, %d refused", outcomes[true], outcomes[false])
	})
}

// reversed returns defs in the opposite order.
func reversed(defs []sourcedDefinition) []sourcedDefinition {
	out := slices.Clone(defs)
	slices.Reverse(out)
	return out
}

// orderLawOutcome is the outcome a witness of the rule-order law must have.
type orderLawOutcome int

const (
	eitherOutcome orderLawOutcome = iota
	wantContracts
	wantRefusal
)

// checkRuleOrderLaw derives the contracts of defs and of shuffled, the same
// rules in another order, and fails unless both give equal contracts or the
// same refusal. A witness names which of the two it must be. It reports
// whether the pack derived contracts.
func checkRuleOrderLaw(t require.TestingT, defs, shuffled []sourcedDefinition, declared []projection.Contract, want orderLawOutcome) bool {
	first, firstErr := projectionContracts(defs, cloneContracts(declared))
	second, secondErr := projectionContracts(shuffled, cloneContracts(declared))
	switch want {
	case wantContracts:
		require.NoError(t, firstErr)
		require.NotEmpty(t, first)
	case wantRefusal:
		require.Error(t, firstErr)
	}
	switch {
	case firstErr == nil && secondErr == nil:
		require.True(t, reflect.DeepEqual(first, second), "contracts differ by rule order:\n%v\n%v", first, second)
	case firstErr != nil && secondErr != nil:
		require.Equal(t, firstErr.Error(), secondErr.Error(), "the refusal differs by rule order")
		require.True(t, errs.IsInvalid(firstErr), "classified invalid: %v", firstErr)
	default:
		require.Failf(t, "one order is refused and the other is not", "%v / %v", firstErr, secondErr)
	}
	return firstErr == nil
}
