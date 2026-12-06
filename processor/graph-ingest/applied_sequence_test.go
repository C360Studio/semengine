package graphingest

import "testing"

// TestAppliedSequenceReached: an input is reached only when the entity's record exists, holds the
// stream's current generation, and holds the requested sequence or a later one. Every other case
// answers false, so nothing recorded never reads as applied. The expected answers are written out per
// case from that rule; each boundary is held on both sides.
func TestAppliedSequenceReached(t *testing.T) {
	const current, older = uint64(1_700_000_000_000_000_001), uint64(1_600_000_000_000_000_002)
	for _, tc := range []struct {
		name       string
		record     guardRecord
		found      bool
		generation uint64
		seq        uint64
		want       bool
	}{
		// An absent record decodes to nothing; the numbers here would answer true if absence
		// were read through them.
		{name: "absent", record: guardRecord{generation: current, seq: 9}, found: false,
			generation: current, seq: 5, want: false},
		{name: "other generation, sequence past the request", record: guardRecord{generation: older, seq: 9},
			found: true, generation: current, seq: 5, want: false},
		{name: "other generation, sequence equal", record: guardRecord{generation: older, seq: 5},
			found: true, generation: current, seq: 5, want: false},
		{name: "below", record: guardRecord{generation: current, seq: 4},
			found: true, generation: current, seq: 5, want: false},
		{name: "equal", record: guardRecord{generation: current, seq: 5},
			found: true, generation: current, seq: 5, want: true},
		{name: "above", record: guardRecord{generation: current, seq: 6},
			found: true, generation: current, seq: 5, want: true},
		{name: "current generation differs from the record's", record: guardRecord{generation: current, seq: 6},
			found: true, generation: older, seq: 5, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := appliedSequenceReached(tc.record, tc.found, tc.generation, tc.seq); got != tc.want {
				t.Errorf("appliedSequenceReached(%+v, found=%v, generation=%d, seq=%d) = %v, want %v",
					tc.record, tc.found, tc.generation, tc.seq, got, tc.want)
			}
		})
	}
}
