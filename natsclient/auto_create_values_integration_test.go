//go:build integration

package natsclient

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/errs"
)

// TestIntegration_AutoCreateRefusesUnknownStreamValues: with AutoCreate set, a storage or retention
// the client does not know is refused as invalid input whether or not the stream exists, and neither
// a stream nor a consumer is created. Every accepted name, and none, creates that stream.
func TestIntegration_AutoCreateRefusesUnknownStreamValues(t *testing.T) {
	ctx := t.Context()
	client, err := NewClient(startFixture(t).URL())
	require.NoError(t, err)
	require.NoError(t, client.Connect(ctx))
	defer closeClient(t, client)
	js, err := client.JetStream()
	require.NoError(t, err)

	config := func(stream, storage, retention string) StreamConsumerConfig {
		subject := strings.ToLower(stream)
		return StreamConsumerConfig{
			StreamName: stream, ConsumerName: "stream-values", FilterSubject: subject, AutoCreate: true,
			AutoCreateConfig: &StreamAutoCreateConfig{
				Subjects: []string{subject}, Storage: storage, Retention: retention,
				MaxAge: testStreamMaxAge, MaxBytes: testStreamMaxBytes,
			},
		}
	}

	refused := []struct{ name, storage, retention, field, value string }{
		{"storage_typo", "mem", "", "Storage", "mem"},
		{"retention_typo", "memory", "Interest", "Retention", "Interest"},
		{"underscore_work_queue", "memory", "work_queue", "Retention", "work_queue"},
	}
	accepted := []struct {
		name, storage, retention string
		wantStorage              jetstream.StorageType
		wantRetention            jetstream.RetentionPolicy
	}{
		{"none", "", "", jetstream.FileStorage, jetstream.LimitsPolicy},
		{"file_limits", "file", "limits", jetstream.FileStorage, jetstream.LimitsPolicy},
		{"memory_interest", "memory", "interest", jetstream.MemoryStorage, jetstream.InterestPolicy},
		{"memory_workqueue", "memory", "workqueue", jetstream.MemoryStorage, jetstream.WorkQueuePolicy},
	}
	index := 0
	for entry, consume := range policyEntryPoints(client) {
		for _, tc := range refused {
			for _, exists := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s_refuses_%s_exists_%t", entry, tc.name, exists), func(t *testing.T) {
					index++
					stream := fmt.Sprintf("REFUSED_VALUES_%d", index)
					if exists {
						_, createErr := js.CreateStream(ctx, jetstream.StreamConfig{
							Name: stream, Subjects: []string{strings.ToLower(stream)}, Storage: jetstream.MemoryStorage,
							MaxAge: testStreamMaxAge, MaxBytes: testStreamMaxBytes,
						})
						require.NoError(t, createErr)
					}
					handle, consumeErr := consume(ctx, config(stream, tc.storage, tc.retention))
					if handle != nil {
						drainNativeConsume(t, handle)
					}
					require.Error(t, consumeErr)
					require.True(t, errs.IsInvalid(consumeErr), "error %v is not classed invalid", consumeErr)
					require.Contains(t, consumeErr.Error(), tc.field+` "`+tc.value+`"`)

					if exists {
						_, consumerErr := js.Consumer(ctx, stream, "stream-values")
						require.True(t, errors.Is(consumerErr, jetstream.ErrConsumerNotFound),
							"consumer on %s after a refused setup: %v", stream, consumerErr)
						return
					}
					_, streamErr := js.Stream(ctx, stream)
					require.True(t, errors.Is(streamErr, jetstream.ErrStreamNotFound),
						"stream %s after a refused setup: %v", stream, streamErr)
				})
			}
		}
		for _, tc := range accepted {
			t.Run(entry+"_accepts_"+tc.name, func(t *testing.T) {
				index++
				stream := fmt.Sprintf("ACCEPTED_VALUES_%d", index)
				handle, consumeErr := consume(ctx, config(stream, tc.storage, tc.retention))
				require.NoError(t, consumeErr)
				defer drainNativeConsume(t, handle)

				created, streamErr := js.Stream(ctx, stream)
				require.NoError(t, streamErr)
				require.Equal(t, tc.wantStorage, created.CachedInfo().Config.Storage)
				require.Equal(t, tc.wantRetention, created.CachedInfo().Config.Retention)
			})
		}
	}
}
