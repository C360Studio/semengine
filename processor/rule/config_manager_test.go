package rule

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Requirement: rule-config/"Start binds exactly one pack", scenario "Two
// processors". Start given two rule processors fails naming both packs,
// before any wait or read, and applies nothing; given none, or a nil one, it
// fails too.
func TestConfigManagerRefusesAmbiguousSelection(t *testing.T) {
	declareTestPredicates()
	pack := func(id string) *Processor {
		return mustBuild(t, configJSON(t, map[string]any{"pack_id": id,
			"ports": inputs(natsInput("in", "rule.in")), "inline_rules": []any{rawRule(t, applyMessageRule("a", true, 3))}}))
	}
	first, second := pack("first-pack"), pack("second-pack")
	m, err := NewConfigManager(nil)
	require.NoError(t, err)

	err = m.Start(t.Context(), []*Processor{first, second})
	requireRefusal(t, err, `"first-pack"`, `"second-pack"`)
	for _, p := range []*Processor{first, second} {
		assert.Equal(t, []string{"a"}, liveIDs(p))
		assert.Zero(t, reloads(p, reloadApplied)+reloads(p, reloadRefused), "nothing was applied")
	}

	for _, selection := range [][]*Processor{nil, {nil}} {
		m, err := NewConfigManager(nil)
		require.NoError(t, err)
		requireRefusal(t, m.Start(t.Context(), selection), "exactly one rule processor")
	}
}
