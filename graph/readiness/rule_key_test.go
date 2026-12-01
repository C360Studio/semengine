package readiness

import (
	"strings"
	"testing"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/rulepack"
)

// TestRuleKeyIsOnePerPack: every pack ID the rule processor accepts, the longest included, gives
// a valid literal KV key under rule., and two packs never share a key.
func TestRuleKeyIsOnePerPack(t *testing.T) {
	seen := map[string]string{}
	for _, packID := range []string{"p", "pack-a", "pack_a", "A_z-0=9", strings.Repeat("p", rulepack.MaxPackIDBytes)} {
		if err := rulepack.ValidateID(packID); err != nil {
			t.Fatalf("test pack ID %q is not one the processor accepts: %v", packID, err)
		}
		key := RuleKey(packID)
		if err := natsclient.ValidateKVLiteralKey(key); err != nil {
			t.Errorf("RuleKey(%q) = %q, not a valid KV key: %v", packID, key, err)
		}
		if key != "rule."+packID {
			t.Errorf("RuleKey(%q) = %q; want rule.%s", packID, key, packID)
		}
		if other, ok := seen[key]; ok {
			t.Errorf("packs %q and %q share the key %q", other, packID, key)
		}
		seen[key] = packID
	}
}
