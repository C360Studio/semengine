package rule

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Requirement: rule-actions/"A deny verdict is one typed error".
func TestDenyVerdict(t *testing.T) {
	t.Parallel()

	t.Run("its text names the rule and the reason", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "rule r1 denied: no", (&DenyVerdict{RuleID: "r1", Reason: "no"}).Error())
	})

	t.Run("errors.Is finds any verdict, wrapped or not, and nothing else", func(t *testing.T) {
		t.Parallel()
		verdict := &DenyVerdict{RuleID: "r", Reason: "x"}
		assert.True(t, errors.Is(verdict, ErrDenyVerdict))
		assert.True(t, errors.Is(fmt.Errorf("rule %q: deny_action action: %w", "r", verdict), ErrDenyVerdict))
		assert.False(t, errors.Is(errors.New("other"), ErrDenyVerdict))
	})

	t.Run("errors.As yields the rule ID and the reason", func(t *testing.T) {
		t.Parallel()
		err := fmt.Errorf("wrapped: %w", &DenyVerdict{RuleID: "r", Reason: "x"})
		var verdict *DenyVerdict
		require.True(t, errors.As(err, &verdict))
		assert.Equal(t, "r", verdict.RuleID)
		assert.Equal(t, "x", verdict.Reason)
	})
}
