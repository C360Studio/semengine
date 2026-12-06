package rule

import "testing"

// Requirement: rule-processor/"A publish to a stream port's subject is
// acknowledged": a declared subject matches a publish subject under NATS
// rules, where only a whole-token `*` stands for one token and only a final
// whole-token `>` for one or more; any other text, `*` or `>` beside other
// characters included, is literal. Verdicts written by hand.
func TestSubjectMatches(t *testing.T) {
	for _, c := range []struct {
		declared, subject string
		want              bool
	}{
		{"agent.task.coordinator", "agent.task.coordinator", true},
		{"agent.task.coordinator", "agent.task.editor", false},
		{"agent.task.*", "agent.task.coordinator", true},
		{"agent.task.*", "agent.task", false},
		{"agent.task.*", "agent.task.coordinator.done", false},
		{"agent.*.coordinator", "agent.task.coordinator", true},
		{"agent.>", "agent.task", true},
		{"agent.>", "agent.task.coordinator.started", true},
		{"agent.>", "agent", false},
		{">", "agent", true},
		{"*", "agent", true},
		{"*", "agent.task", false},
		{"agent.mixed*", "agent.mixed*", true},
		{"agent.mixed*", "agent.mixedx", false},
		{"agent.mixed*.>", "agent.mixed*.x", true},
		{"agent.mixed*.>", "agent.mixedx.x", false},
		{"agent.task.*", "agent.task.x*y", true},
		{"agent.a>b", "agent.a>b", true},
		{"agent.a>b", "agent.ab", false},
		{"agent.>.x", "agent.task.x", false},
		{"agent.task", "agent.task.coordinator", false},
	} {
		if got := subjectMatches(c.declared, c.subject); got != c.want {
			t.Errorf("subjectMatches(%q, %q) = %v, want %v", c.declared, c.subject, got, c.want)
		}
	}
}
