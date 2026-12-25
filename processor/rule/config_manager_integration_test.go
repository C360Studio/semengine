//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/internal/harness/lifecycletest"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/types"
)

// deploymentConfig is the configuration of deployment acme/dep these tests
// start configuration managers of.
func deploymentConfig() *semconfig.Config {
	return &semconfig.Config{
		Version:    "1.0.0",
		Platform:   semconfig.PlatformConfig{Org: "acme", ID: "dep", Type: "test"},
		Services:   make(types.ServiceConfigs),
		Components: make(semconfig.ComponentConfigs),
	}
}

// startConfig starts a configuration manager of the deployment on client
// with each of families registered, stopped, under a bound, when the test
// ends.
func startConfig(t *testing.T, client *natsclient.Client, families ...*semconfig.KeyFamily) {
	t.Helper()
	options := make([]semconfig.ManagerOption, 0, len(families))
	for _, family := range families {
		options = append(options, semconfig.WithKeyFamily(family))
	}
	manager, err := semconfig.NewConfigManager(deploymentConfig(), client, nil, options...)
	require.NoError(t, err)
	require.NoError(t, manager.Start(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := manager.Stop(ctx); err != nil {
			t.Errorf("stop the configuration manager: %v", err)
		}
	})
}

// storeRules stores each rule for testPackID, as a later start finds it.
func storeRules(t *testing.T, client *natsclient.Client, rules map[string]string) {
	t.Helper()
	withFamily(t, client, "rules."+testPackID, func(family *semconfig.KeyFamily) {
		for id, rule := range rules {
			require.NoError(t, family.Put(t.Context(), id, []byte(rule)))
		}
	})
}

// withFamily runs use on the key family prefix, through a configuration
// manager of the deployment that it stops before returning.
func withFamily(t *testing.T, client *natsclient.Client, prefix string, use func(*semconfig.KeyFamily)) {
	t.Helper()
	family, err := semconfig.NewKeyFamily(prefix, func(semconfig.KeyFamilyEntry) {})
	require.NoError(t, err)
	manager, err := semconfig.NewConfigManager(deploymentConfig(), client, nil, semconfig.WithKeyFamily(family))
	require.NoError(t, err)
	require.NoError(t, manager.Start(t.Context()))
	use(family)
	require.NoError(t, manager.Stop(t.Context()))
}

// startRuleConfig builds a rule config manager, starts a configuration
// manager with its family, and starts it on p; both stop when the test ends,
// the rule config manager first.
func startRuleConfig(t *testing.T, client *natsclient.Client, p *Processor) *ConfigManager {
	t.Helper()
	m := newRuleConfig(t, client)
	require.NoError(t, m.Start(t.Context(), []*Processor{p}))
	return m
}

// newRuleConfig is newRuleConfigs for testPackID alone.
func newRuleConfig(t *testing.T, client *natsclient.Client) *ConfigManager {
	t.Helper()
	return newRuleConfigs(t, client, testPackID)[0]
}

// newRuleConfigs builds a rule config manager for each of packIDs and starts
// one configuration manager with their families; all stop when the test ends,
// the rule config managers first.
func newRuleConfigs(t *testing.T, client *natsclient.Client, packIDs ...string) []*ConfigManager {
	t.Helper()
	managers := make([]*ConfigManager, 0, len(packIDs))
	families := make([]*semconfig.KeyFamily, 0, len(packIDs))
	for _, packID := range packIDs {
		m, err := NewConfigManager(packID, nil)
		require.NoError(t, err)
		managers = append(managers, m)
		families = append(families, m.KeyFamily())
	}
	startConfig(t, client, families...)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		for _, m := range managers {
			if err := m.Stop(ctx); err != nil {
				t.Errorf("stop the rule config manager: %v", err)
			}
		}
	})
	return managers
}

// actionLabels is the label of each definition's first on_enter action.
func actionLabels(t *testing.T, defs []Definition) []string {
	t.Helper()
	labels := make([]string, 0, len(defs))
	for _, def := range defs {
		var body struct {
			Label string `json:"label"`
		}
		require.NotEmpty(t, def.OnEnter, "rule %q", def.ID)
		require.NoError(t, json.Unmarshal(def.OnEnter[0].Body, &body))
		labels = append(labels, body.Label)
	}
	return labels
}

// awaitLabels waits until p's live set's labels are want.
func awaitLabels(t *testing.T, p *Processor, want ...string) {
	t.Helper()
	_, err := probe.Await(t.Context(), func(context.Context) ([]string, error) { return actionLabels(t, p.Rules()), nil },
		func(got []string) bool { return slices.Equal(got, want) })
	require.NoError(t, err, "the live set never held %v: %v", want, actionLabels(t, p.Rules()))
}

// Requirement: rule-config/"Stored rules overlay file rules", scenario
// "Override, add and revert". The bucket holds the pack's a, the file rule a
// edited, and b, a new ID; the processor starts running the stored a
// and b, and runs both on a message; once the stored a is deleted it runs the
// file's a and the stored b. Starting writes nothing to the family.
func TestConfigManagerAppliesStoredRules(t *testing.T) {
	rig := newRig(t)
	storeRules(t, rig.client, map[string]string{"a": scriptRule("a", "a-stored", ""), "b": scriptRule("b", "b-stored", "")})
	ports := []map[string]any{streamPort("in", "rule.input.a", nil)}
	p := rig.build(t, testPackID, ports, nil, scriptRule("a", "a-file", ""))
	m := startRuleConfig(t, rig.client, p)
	require.Equal(t, []string{"a-stored", "b-stored"}, actionLabels(t, p.Rules()))
	names, err := m.KeyFamily().Names(t.Context())
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"a", "b"}, names, "starting writes nothing to the family")

	require.NoError(t, p.Start(t.Context()))
	seq := rig.publish(t, "rule.input.a", wireMessage(t, levelFor(drone("e1"), 5)))
	rig.awaitAcked(t, "in", seq)
	assert.Equal(t, []string{"a-stored", "b-stored"}, labels(rig.script.recorded(), ""))

	require.NoError(t, m.DeleteRule(t.Context(), "a"))
	awaitLabels(t, p, "a-file", "b-stored")
}

// Requirement: rule-config/"The initial set is applied before the processor
// starts", scenario "An invalid stored member fails Start". The bucket holds
// a rule with an unknown action type; Start fails naming the member and the
// cause, counts one refused reload, and the processor's set is its file rules.
func TestConfigManagerRefusedInitialSet(t *testing.T) {
	rig := newRig(t)
	storeRules(t, rig.client, map[string]string{"bad": unknownActionRule("bad", true)})
	p := rig.build(t, testPackID, []map[string]any{streamPort("in", "rule.input.a", nil)}, nil, scriptRule("a", "a", ""))
	m := newRuleConfig(t, rig.client)

	err := m.Start(t.Context(), []*Processor{p})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "rules."+testPackID+".bad")
	assert.Contains(t, err.Error(), "no_such_action")
	assert.Equal(t, []string{"a"}, liveIDs(p))
	assert.Equal(t, 1.0, reloads(p, reloadRefused))
	assert.Zero(t, reloads(p, reloadApplied))
}

// Requirement: rule-config/"Live changes come from the family watch",
// scenario "A live change". A rule saved while the processor runs comes to be
// in its live set, and the next matching message runs its action.
func TestConfigManagerLiveChange(t *testing.T) {
	rig := newRig(t)
	p := rig.build(t, testPackID, []map[string]any{streamPort("in", "rule.input.a", nil)}, nil, scriptRule("a", "a", ""))
	m := startRuleConfig(t, rig.client, p)
	require.NoError(t, p.Start(t.Context()))

	require.NoError(t, m.SaveRule(t.Context(), "x", decoded(t, scriptRule("x", "x", ""))[0]))
	awaitLabels(t, p, "a", "x")
	seq := rig.publish(t, "rule.input.a", wireMessage(t, levelFor(drone("e1"), 5)))
	rig.awaitAcked(t, "in", seq)
	assert.Equal(t, []string{"a", "x"}, labels(rig.script.recorded(), ""))
}

// awaitReloads waits until p has counted n reloads with outcome.
func awaitReloads(t *testing.T, p *Processor, outcome string, n float64) {
	t.Helper()
	_, err := probe.Await(t.Context(), func(context.Context) (float64, error) { return reloads(p, outcome), nil },
		func(got float64) bool { return got >= n })
	require.NoError(t, err)
	require.Equal(t, n, reloads(p, outcome), "%s reloads", outcome)
}

// Requirement: rule-config/"Live changes come from the family watch",
// scenario "Correcting one of two invalid members". Two stored members are
// written invalid while the processor runs, each change refused; correcting
// the first is refused for the second, which the log names; correcting the
// second applies both. The live set stays the last accepted one throughout.
func TestConfigManagerInvalidMemberRetried(t *testing.T) {
	rig := newRig(t)
	p := rig.build(t, testPackID, []map[string]any{streamPort("in", "rule.input.a", nil)}, nil, scriptRule("a", "a", ""))
	m := startRuleConfig(t, rig.client, p)
	require.NoError(t, p.Start(t.Context()))
	family := m.KeyFamily()
	before := reloads(p, reloadApplied)

	require.NoError(t, family.Put(t.Context(), "p", []byte(unknownActionRule("p", true))))
	awaitReloads(t, p, reloadRefused, 1)
	require.NoError(t, family.Put(t.Context(), "q", []byte(unknownActionRule("q", true))))
	awaitReloads(t, p, reloadRefused, 2)
	require.NoError(t, family.Put(t.Context(), "p", []byte(scriptRule("p", "p", ""))))
	awaitReloads(t, p, reloadRefused, 3)
	assert.Equal(t, []string{"a"}, liveIDs(p), "the last accepted set stays active")
	assert.Equal(t, before, reloads(p, reloadApplied))
	// The worker logs a refusal after counting it, so the third refusal's
	// line is awaited itself: the first two name p, the third q.
	refusals := awaitRefusals(t, rig.log, 3)
	assert.Contains(t, refusals[2], "rules."+testPackID+".q", "the refusal names the member still invalid")
	assert.NotContains(t, refusals[2], "rules."+testPackID+".p")

	require.NoError(t, family.Put(t.Context(), "q", []byte(scriptRule("q", "q", ""))))
	awaitLabels(t, p, "a", "p", "q")
}

// awaitRefusals waits until the process logger has written n of the config
// manager's refusal lines, and returns them in order.
func awaitRefusals(t *testing.T, log *lockedLog, n int) []string {
	t.Helper()
	read := func(context.Context) ([]string, error) {
		log.mu.Lock()
		text := log.buf.String()
		log.mu.Unlock()
		var lines []string
		for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
			if strings.Contains(line, "Stored rules not applied") {
				lines = append(lines, line)
			}
		}
		return lines, nil
	}
	lines, err := probe.Await(t.Context(), read, func(lines []string) bool { return len(lines) >= n })
	require.NoError(t, err)
	require.Len(t, lines, n)
	return lines
}

// Requirement: rule-config/"Writes validate the submitted rule", scenario "A
// rule the processor would refuse". SaveRule refuses before Start, refuses a
// rule with an unknown action type, an action whose type, guard, cap key or
// cap was changed without its body (an absent guard made empty included), and an id other than its rule's ID,
// naming the rule and writing nothing; a saved rule reads back equal through
// GetRule and ListRules once the watch has delivered it, beside the file rule.
func TestSaveRuleChecksTheDefinition(t *testing.T) {
	rig := newRig(t)
	p := rig.build(t, testPackID, []map[string]any{streamPort("in", "rule.input.a", nil)}, nil, scriptRule("a", "a", ""))
	m := newRuleConfig(t, rig.client)
	saved := decoded(t, `{"id": "x", "type": "expression", "name": "x rule", "cooldown": "5m",
	  "metadata": {"owner": "ops", "tags": ["a", "b"]},
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
	  "on_enter": `+script("x")+`}`)[0]
	require.Error(t, m.SaveRule(t.Context(), "x", saved), "refused before Start")
	require.NoError(t, m.Start(t.Context(), []*Processor{p}))

	err := m.SaveRule(t.Context(), "bad", decoded(t, unknownActionRule("bad", true))[0])
	requireRefusal(t, err, `rule "bad"`, "no_such_action")
	err = m.SaveRule(t.Context(), "other", saved)
	requireRefusal(t, err, `"x"`, `"other"`)
	_, err = m.KeyFamily().Get(t.Context(), "bad")
	require.ErrorIs(t, err, natsclient.ErrKVKeyNotFound, "a refused rule is not written")
	_, err = m.KeyFamily().Get(t.Context(), "other")
	require.ErrorIs(t, err, natsclient.ErrKVKeyNotFound, "a refused rule is not written")
	applied, refused := reloads(p, reloadApplied), reloads(p, reloadRefused)
	for _, c := range actionEdits {
		edited := decoded(t, c.rule("g"))[0]
		c.edit(&edited.OnEnter[0])
		requireRefusal(t, m.SaveRule(t.Context(), "g", edited), `rule "g"`, c.key)
		_, err = m.KeyFamily().Get(t.Context(), "g")
		require.ErrorIs(t, err, natsclient.ErrKVKeyNotFound, "an edited action's rule is not written (%s)", c.key)
	}
	assert.Equal(t, applied, reloads(p, reloadApplied), "a refused save counts no activation")
	assert.Equal(t, refused, reloads(p, reloadRefused), "a refused save counts no activation")

	require.NoError(t, m.SaveRule(t.Context(), "x", saved))
	got, err := probe.Await(t.Context(), func(ctx context.Context) (*Definition, error) {
		def, err := m.GetRule(ctx, "x")
		if errs.IsInvalid(err) {
			return nil, nil // not delivered yet
		}
		return def, err
	}, func(def *Definition) bool { return def != nil })
	require.NoError(t, err)
	assert.Equal(t, encoded(t, []Definition{saved}), encoded(t, []Definition{*got}))
	all, err := m.ListRules(t.Context())
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"a", "x"}, slices.Collect(maps.Keys(all)))
	_, err = m.GetRule(t.Context(), "missing")
	require.ErrorIs(t, err, errs.ErrKeyNotFound)
}

// Requirement: rule-config/"Writes validate the submitted rule", scenario "A
// rule no input of the pack feeds". A rule Load accepts but the set check
// refuses would fail the next Start once stored, so SaveRule refuses it,
// naming the rule, and the bucket stays without it.
func TestSaveRuleRefusesARuleNoInputFeeds(t *testing.T) {
	rig := newRig(t)
	p := rig.build(t, testPackID, []map[string]any{streamPort("in", "rule.input.a", nil)}, nil, scriptRule("a", "a", ""))
	m := newRuleConfig(t, rig.client)
	require.NoError(t, m.Start(t.Context(), []*Processor{p}))
	applied, refused := reloads(p, reloadApplied), reloads(p, reloadRefused)

	err := m.SaveRule(t.Context(), "e", decoded(t, entityRule("e", true))[0])
	requireRefusal(t, err, `rule "e"`, "no entity input feeds it")
	_, err = m.KeyFamily().Get(t.Context(), "e")
	require.ErrorIs(t, err, natsclient.ErrKVKeyNotFound, "a refused rule is not written")
	assert.Equal(t, applied, reloads(p, reloadApplied), "a refused save counts no activation")
	assert.Equal(t, refused, reloads(p, reloadRefused), "a refused save counts no activation")
}

// configOwner is a rule config manager bound to p, nil for a selection Start
// refuses, for the lifecycle suite.
type configOwner struct {
	m *ConfigManager
	p *Processor
}

func (o configOwner) Start(ctx context.Context) error { return o.m.Start(ctx, []*Processor{o.p}) }
func (o configOwner) Stop(ctx context.Context) error  { return o.m.Stop(ctx) }
func (o configOwner) Observe() lifecycletest.Observation {
	o.m.mu.Lock()
	done := o.m.done
	o.m.mu.Unlock()
	var held []string
	if done != nil {
		select {
		case <-done:
		default:
			held = append(held, "worker")
		}
	}
	return lifecycletest.Observation{Unresolved: held}
}

// Requirement: rule-config/"Stop ends the worker", scenario "The lifecycle
// suite". Each owner is a fresh rule config manager with its configuration
// manager started, bound to a fresh processor; the must-fail owner is given
// no processor, a selection Start refuses.
func TestConfigManagerLifecycleSuite(t *testing.T) {
	rig := newRig(t)
	ports := []map[string]any{streamPort("in", "rule.input.a", nil)}
	factory := func() lifecycletest.Owner {
		return configOwner{m: newRuleConfig(t, rig.client), p: rig.build(t, testPackID, ports, nil, scriptRule("a", "a", ""))}
	}
	mustFail := func() lifecycletest.Owner {
		m, err := NewConfigManager(testPackID, nil)
		require.NoError(t, err)
		return configOwner{m: m}
	}
	lifecycletest.Run(t, factory, mustFail, lifecycletest.Promise{})
}

// Requirement: rule-config/"Stored rules are keyed by pack", scenario "The
// same rule ID in two packs", and "Start binds exactly one pack", scenario
// "Processors of two packs". Rule a is stored for packs p and q. Each config
// manager, given both processors, binds its own pack's, which runs its own
// stored a; a rule saved for p changes neither q's rules nor its reloads.
func TestConfigManagersKeepPacksApart(t *testing.T) {
	rig := newRig(t)
	for _, pack := range []string{"p", "q"} {
		withFamily(t, rig.client, "rules."+pack, func(family *semconfig.KeyFamily) {
			require.NoError(t, family.Put(t.Context(), "a", []byte(scriptRule("a", pack+"-stored", ""))))
		})
	}
	ports := []map[string]any{streamPort("in", "rule.input.a", nil)}
	p := rig.build(t, "p", ports, nil, scriptRule("a", "p-file", ""))
	q := rig.build(t, "q", ports, nil, scriptRule("a", "q-file", ""))
	managers := newRuleConfigs(t, rig.client, "p", "q")
	for _, m := range managers {
		require.NoError(t, m.Start(t.Context(), []*Processor{p, q}))
	}
	require.Equal(t, []string{"p-stored"}, actionLabels(t, p.Rules()))
	require.Equal(t, []string{"q-stored"}, actionLabels(t, q.Rules()))
	require.Equal(t, 1.0, reloads(q, reloadApplied))

	require.NoError(t, managers[0].SaveRule(t.Context(), "b", decoded(t, scriptRule("b", "p-new", ""))[0]))
	awaitLabels(t, p, "p-stored", "p-new")
	// A write of q's own follows p's on the server, so had q's watch delivered
	// p's rule, it would be in q's set, and counted, by the time c is.
	require.NoError(t, managers[1].SaveRule(t.Context(), "c", decoded(t, scriptRule("c", "q-new", ""))[0]))
	awaitLabels(t, q, "q-stored", "q-new")
	awaitReloads(t, q, reloadApplied, 2)
	assert.Zero(t, reloads(q, reloadRefused))
	assert.Equal(t, []string{"p-stored", "p-new"}, actionLabels(t, p.Rules()))
}

// Requirement: rule-config/"Rules stored without a pack stop the start",
// scenario "A bucket from an earlier release". The bucket holds a and b with
// no pack in the key. Start fails naming each and the key it should have,
// applies nothing and leaves the bucket as it was; once both are moved, a new
// config manager starts with them.
func TestConfigManagerRefusesRulesWithoutAPack(t *testing.T) {
	rig := newRig(t)
	old := map[string]string{"a": scriptRule("a", "a-stored", ""), "b": scriptRule("b", "b-stored", "")}
	withFamily(t, rig.client, "rules", func(family *semconfig.KeyFamily) {
		for id, rule := range old {
			require.NoError(t, family.Put(t.Context(), id, []byte(rule)))
		}
	})
	ports := []map[string]any{streamPort("in", "rule.input.a", nil)}
	p := rig.build(t, testPackID, ports, nil, scriptRule("a", "a-file", ""))
	refused := newRuleConfig(t, rig.client)
	requireRefusal(t, refused.Start(t.Context(), []*Processor{p}),
		"rules.a -> rules."+testPackID+".a", "rules.b -> rules."+testPackID+".b")
	assert.Equal(t, []string{"a-file"}, actionLabels(t, p.Rules()))
	assert.Zero(t, reloads(p, reloadApplied)+reloads(p, reloadRefused), "nothing was applied")
	names, err := refused.KeyFamily().Names(t.Context())
	require.NoError(t, err)
	assert.Empty(t, names, "a refused start writes nothing")

	withFamily(t, rig.client, "rules", func(family *semconfig.KeyFamily) {
		for id, rule := range old {
			value, err := family.Get(t.Context(), id)
			require.NoError(t, err)
			assert.Equal(t, rule, string(value), "a refused start leaves the old key")
			require.NoError(t, family.Delete(t.Context(), id))
		}
	})
	storeRules(t, rig.client, old)
	startRuleConfig(t, rig.client, p)
	assert.Equal(t, []string{"a-stored", "b-stored"}, actionLabels(t, p.Rules()))
}
