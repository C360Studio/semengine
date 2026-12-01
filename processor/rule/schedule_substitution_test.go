package rule

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Requirement: rule-substitution/"Schedule names read the tick".
func TestScheduleSubstitution(t *testing.T) {
	log := captureWarnings(t)
	newYork, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)

	const template = "[$schedule.id] [$schedule.last_fired_at]"
	cases := []struct {
		name       string
		ec         *ExecutionContext
		template   string
		want       string
		unresolved []string
	}{
		{
			name:     "the first tick",
			ec:       &ExecutionContext{schedule: &scheduleTick{ruleID: "pulse", spec: "0 9 * * *"}},
			template: template,
			want:     "[pulse] []",
		},
		{
			// New York is five hours behind UTC on 30 November, after the
			// clocks went back on 1 November.
			name: "a later tick",
			ec: &ExecutionContext{schedule: &scheduleTick{ruleID: "pulse", spec: "0 9 * * *",
				lastFiredAt: time.Date(2026, 11, 30, 9, 0, 0, 0, newYork)}},
			template: template,
			want:     "[pulse] [2026-11-30T14:00:00Z]",
		},
		{
			name:     "the spec as written",
			ec:       &ExecutionContext{schedule: &scheduleTick{ruleID: "pulse", spec: "CRON_TZ=Asia/Tokyo 0 9 * * *"}},
			template: "$schedule.spec",
			want:     "CRON_TZ=Asia/Tokyo 0 9 * * *",
		},
		{
			name:       "names that extend or miss a schedule name",
			ec:         &ExecutionContext{schedule: &scheduleTick{ruleID: "pulse", spec: "@daily"}},
			template:   "$schedule.idx $schedule.next $schedule.id.",
			want:       "$schedule.idx $schedule.next pulse.",
			unresolved: []string{"$schedule.idx", "$schedule.next"},
		},
		{
			name:       "a context that is not a tick's",
			ec:         &ExecutionContext{EntityID: droneID(t), State: &MatchState{RuleID: "rule-a"}},
			template:   "$schedule.id $schedule.spec $schedule.last_fired_at",
			want:       "$schedule.id $schedule.spec $schedule.last_fired_at",
			unresolved: []string{"$schedule.id", "$schedule.spec", "$schedule.last_fired_at"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.ec.SubstituteVariables(t.Context(), tc.template))
			assert.Equal(t, tc.unresolved, log.unresolved(t))
		})
	}
}
