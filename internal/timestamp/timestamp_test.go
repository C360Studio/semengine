package timestamp

import (
	"testing"
	"time"
)

// Test constants
var (
	testTime   = time.Date(2023, 1, 15, 12, 30, 45, 123000000, time.UTC) // Use exact milliseconds
	testTimeMs = int64(1673785845123)                                    // Correct timestamp for the date above
)

func TestNow(t *testing.T) {
	before := time.Now().UnixMilli()
	ts := Now()
	after := time.Now().UnixMilli()

	if ts < before || ts > after {
		t.Errorf("Now() = %d, expected between %d and %d", ts, before, after)
	}
}

func TestToUnixMs(t *testing.T) {
	tests := []struct {
		name     string
		input    time.Time
		expected int64
	}{
		{
			name:     "normal time",
			input:    testTime,
			expected: testTimeMs,
		},
		{
			name:     "zero time",
			input:    time.Time{},
			expected: 0,
		},
		{
			name:     "unix epoch",
			input:    time.Unix(0, 0),
			expected: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ToUnixMs(tt.input)
			if result != tt.expected {
				t.Errorf("ToUnixMs(%v) = %d, expected %d", tt.input, result, tt.expected)
			}
		})
	}
}

func TestToTime(t *testing.T) {
	tests := []struct {
		name     string
		input    int64
		expected time.Time
	}{
		{
			name:     "normal timestamp",
			input:    testTimeMs,
			expected: time.UnixMilli(testTimeMs),
		},
		{
			name:     "zero timestamp",
			input:    0,
			expected: time.Time{},
		},
		{
			name:     "negative timestamp",
			input:    -1000,
			expected: time.UnixMilli(-1000),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ToTime(tt.input)
			if !result.Equal(tt.expected) {
				t.Errorf("ToTime(%d) = %v, expected %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestRoundTripAccuracy(t *testing.T) {
	// Test that converting back and forth preserves accuracy
	original := time.Now()
	ms := ToUnixMs(original)
	recovered := ToTime(ms)

	// Due to millisecond precision, we expect some loss in nanoseconds
	diff := original.Sub(recovered).Abs()
	if diff >= time.Millisecond {
		t.Errorf("Round trip lost too much precision: %v", diff)
	}
}

// Benchmark tests
func BenchmarkNow(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Now()
	}
}

func BenchmarkToUnixMs(b *testing.B) {
	t := time.Now()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ToUnixMs(t)
	}
}

func BenchmarkToTime(b *testing.B) {
	ts := testTimeMs
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ToTime(ts)
	}
}
