//go:build integration

package config

import (
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPortSubjectVerdictsMatchTheServer: what the check accepts works on a real stream, and what it refuses
// does not.
func TestPortSubjectVerdictsMatchTheServer(t *testing.T) {
	sm, js, ctx := boundsTestManager(t)
	streams := StreamConfigs{
		"SPLIT": boundedStreamConfig("a.*", "a.*.>"),
		"GAP":   boundedStreamConfig("b.*", "b.*.*.>"),
		"NAMED": boundedStreamConfig(),
	}
	require.NoError(t, sm.EnsureStreams(ctx, &Config{
		Version: "1.0.0", Platform: PlatformConfig{Org: "acme", ID: "test"}, Streams: streams,
	}))
	validate := func(lane, stream, subject string) error {
		cfg := guardTestConfig()
		cfg.Streams = streams
		cfg.Components["worker"] = subjectsComponent(t, lane, stream, subject)
		return cfg.Validate()
	}

	for _, tt := range []struct {
		stream, port string
		publishes    []string // concrete subjects the port can publish
		fails        string   // the one the stream does not store; empty when the port is accepted
	}{
		{"SPLIT", "a.>", []string{"a.x", "a.x.y", "a.x.y.z", "a.x.y.z.w"}, ""},
		{"GAP", "b.>", []string{"b.x", "b.x.y", "b.x.y.z"}, "b.x.y"},
		{"NAMED", "NAMED", []string{"NAMED"}, ""},
		{"NAMED", "named.x", []string{"named.x"}, "named.x"},
	} {
		t.Run("output "+tt.stream+" "+tt.port, func(t *testing.T) {
			assert.Equal(t, tt.fails == "", validate("outputs", tt.stream, tt.port) == nil, "verdict")
			for _, subject := range tt.publishes {
				ack, err := js.Publish(ctx, subject, []byte("m"))
				if subject == tt.fails {
					assert.ErrorIs(t, err, jetstream.ErrNoStreamResponse, subject)
					continue
				}
				require.NoError(t, err, subject)
				assert.Equal(t, tt.stream, ack.Stream, subject)
			}
		})
	}

	// SPLIT now holds the four messages published above.
	for _, tt := range []struct {
		port     string
		accepted bool
	}{
		{">", true},
		{"other.x", false},
	} {
		t.Run("input "+tt.port, func(t *testing.T) {
			assert.Equal(t, tt.accepted, validate("inputs", "SPLIT", tt.port) == nil, "verdict")
			consumer, err := js.CreateOrUpdateConsumer(ctx, "SPLIT", jetstream.ConsumerConfig{
				FilterSubject: tt.port, DeliverPolicy: jetstream.DeliverAllPolicy, AckPolicy: jetstream.AckExplicitPolicy,
			})
			require.NoError(t, err, "the server accepts a consumer that can receive nothing")
			info, err := consumer.Info(ctx)
			require.NoError(t, err)
			if tt.accepted {
				assert.EqualValues(t, 4, info.NumPending)
			} else {
				assert.Zero(t, info.NumPending)
			}
		})
	}
}
