package rule

import "fmt"

// DenyVerdict is the error an action handler returns to deny what its rule
// guards, carrying the rule ID and the reason, so the code that stops on a
// denial can record both without looking the rule up. The action runner
// returns it wrapped; ask for it either way:
//
//	if errors.Is(err, rule.ErrDenyVerdict) {
//	    // any deny verdict
//	}
//	var verdict *rule.DenyVerdict
//	if errors.As(err, &verdict) {
//	    // verdict.RuleID and verdict.Reason
//	}
type DenyVerdict struct {
	RuleID string
	Reason string
}

func (d *DenyVerdict) Error() string {
	return fmt.Sprintf("rule %s denied: %s", d.RuleID, d.Reason)
}

// ErrDenyVerdict is the target for errors.Is: every *DenyVerdict matches it,
// whatever its rule ID and reason.
var ErrDenyVerdict = &DenyVerdict{}

// Is reports whether target is a *DenyVerdict, whatever its fields, so that
// errors.Is(err, ErrDenyVerdict) holds for every verdict.
func (d *DenyVerdict) Is(target error) bool {
	_, ok := target.(*DenyVerdict)
	return ok
}
