package natsclient

import "testing"

// TestBuildConsumerConfig_MaxAckPending covers the final hop, where -1
// (unlimited) is easy to drop silently: buildConsumerConfig must pass a non-zero
// MaxAckPending (including -1) through to jetstream.ConsumerConfig, while 0 stays
// unset so NATS applies its server default.
func TestBuildConsumerConfig_MaxAckPending(t *testing.T) {
	tests := []struct {
		name string
		set  int
		want int
	}{
		{"positive cap passes", 5000, 5000},
		{"unlimited (-1) passes, not dropped to default", -1, -1},
		{"unset stays 0 (server default)", 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			built, err := buildConsumerConfig(StreamConsumerConfig{MaxAckPending: tt.set}, "test")
			if err != nil {
				t.Fatalf("buildConsumerConfig: %v", err)
			}
			if got := built.MaxAckPending; got != tt.want {
				t.Errorf("buildConsumerConfig MaxAckPending = %d, want %d", built.MaxAckPending, tt.want)
			}
		})
	}
}
