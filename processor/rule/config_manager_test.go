package rule

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/rulepack"
)

// Requirement: rule-config/"Stored rules are keyed by pack", scenario "The
// longest pack ID". Every pack ID a processor accepts builds a config
// manager; the longest, with the longest rule ID, gives a valid key. An ID a
// processor refuses is refused.
func TestNewConfigManagerTakesEveryPackID(t *testing.T) {
	longest := strings.Repeat("p", rulepack.MaxPackIDBytes)
	for _, id := range []string{"a", testPackID, "A-Z_0=9", "-", "=", "services", longest} {
		m, err := NewConfigManager(id, nil)
		require.NoError(t, err, id)
		require.Equal(t, "rules."+id+".r", m.key("r"))
	}
	m, err := NewConfigManager(longest, nil)
	require.NoError(t, err)
	key := m.key(strings.Repeat("r", natsclient.MaxKVLiteralTokenBytes))
	require.Len(t, key, 765)
	require.NoError(t, natsclient.ValidateKVLiteralKey(key))

	for _, id := range []string{"", "a.b", "a b", "*", ">", "a/b", longest + "p"} {
		_, err := NewConfigManager(id, nil)
		requireRefusal(t, err, "pack_id")
	}
}

// Requirement: rule-config/"Start binds exactly one pack", scenario "Two
// processors". Start given two processors of its pack, only another pack's,
// none, or a nil one fails naming the packs, before any wait or read, and
// applies nothing.
func TestConfigManagerRefusesAmbiguousSelection(t *testing.T) {
	declareTestPredicates()
	pack := func(id string) *Processor {
		return mustBuild(t, configJSON(t, map[string]any{"pack_id": id,
			"ports": inputs(natsInput("in", "rule.in")), "inline_rules": []any{rawRule(t, applyMessageRule("a", true, 3))}}))
	}
	first, again, second := pack("first-pack"), pack("first-pack"), pack("second-pack")
	for _, c := range []struct {
		name      string
		selection []*Processor
		want      []string
	}{
		{"two of its pack", []*Processor{first, again, second}, []string{`"first-pack"`, `"second-pack"`, "2 of the 3"}},
		{"another pack only", []*Processor{second}, []string{`"first-pack"`, `"second-pack"`, "0 of the 1"}},
		{"none", nil, []string{`"first-pack"`, "0 of the 0"}},
		{"a nil one", []*Processor{first, nil}, []string{`"first-pack"`, "<nil>"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, err := NewConfigManager("first-pack", nil)
			require.NoError(t, err)
			// Own deadline: a selection wrongly accepted waits for a family no
			// configuration manager serves; a refusal comes before any wait.
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			requireRefusal(t, m.Start(ctx, c.selection), append(slices.Clone(c.want), "exactly one rule processor")...)
		})
	}
	for _, p := range []*Processor{first, again, second} {
		assert.Equal(t, []string{"a"}, liveIDs(p))
		assert.Zero(t, reloads(p, reloadApplied)+reloads(p, reloadRefused), "nothing was applied")
	}
}
