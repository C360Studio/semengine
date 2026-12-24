package config

import (
	"context"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/errs"
)

// streamWithValues is a stream that declares every bound, with the given storage and retention.
func streamWithValues(storage, retention string) StreamConfig {
	cfg := boundedStreamConfig("work.>")
	cfg.Storage = storage
	cfg.Retention = retention
	return cfg
}

// TestConfigValidate_RefusesUnknownStreamValues: a storage or retention the engine does not know is
// refused by name, never replaced by the default; every accepted name, and none, passes and creates
// what it says.
func TestConfigValidate_RefusesUnknownStreamValues(t *testing.T) {
	for _, tt := range []struct{ name, storage, retention, field, value string }{
		{"work queue with an underscore", "file", "work_queue", "retention", "work_queue"},
		{"retention in another letter case", "file", "Interest", "retention", "Interest"},
		{"storage in another letter case", "Memory", "limits", "storage", "Memory"},
		{"storage nobody knows", "disk", "", "storage", "disk"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["WORK"] = streamWithValues(tt.storage, tt.retention)

			err := cfg.Validate()

			require.Error(t, err)
			assert.Contains(t, err.Error(), `config.streams["WORK"]`)
			assert.Contains(t, err.Error(), tt.field+` "`+tt.value+`"`)
		})
	}

	for _, tt := range []struct {
		storage, retention string
		wantStorage        jetstream.StorageType
		wantRetention      jetstream.RetentionPolicy
	}{
		{"", "", jetstream.FileStorage, jetstream.LimitsPolicy},
		{"  ", "  ", jetstream.FileStorage, jetstream.LimitsPolicy},
		{"file", "limits", jetstream.FileStorage, jetstream.LimitsPolicy},
		{"memory", "interest", jetstream.MemoryStorage, jetstream.InterestPolicy},
		{" memory ", " workqueue ", jetstream.MemoryStorage, jetstream.WorkQueuePolicy},
	} {
		t.Run("accepts "+tt.storage+"/"+tt.retention, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["WORK"] = streamWithValues(tt.storage, tt.retention)
			require.NoError(t, cfg.Validate())

			decls, _, err := planStreams(cfg, nil)
			require.NoError(t, err)
			built, err := buildStreamConfig(declarationNamed(t, decls, "WORK"), nil)
			require.NoError(t, err)
			assert.Equal(t, tt.wantStorage, built.Storage)
			assert.Equal(t, tt.wantRetention, built.Retention)
		})
	}

	t.Run("one error lists every offender in name order", func(t *testing.T) {
		build := func() *Config {
			cfg := guardTestConfig()
			cfg.Streams["ZULU"] = streamWithValues("Memory", "forever")
			cfg.Streams["MIKE"] = streamWithValues("file", "limits")
			cfg.Streams["ALPHA"] = streamWithValues("", "work_queue")
			return cfg
		}
		err := build().Validate()
		require.Error(t, err)
		first := err.Error()
		for _, want := range []string{`"ALPHA"`, `retention "work_queue"`, `"ZULU"`, `storage "Memory"`, `retention "forever"`} {
			assert.Contains(t, first, want)
		}
		assert.NotContains(t, first, `"MIKE"`)
		assert.Less(t, strings.Index(first, `"ALPHA"`), strings.Index(first, `"ZULU"`))
		for range 20 {
			require.EqualError(t, build().Validate(), first)
		}
	})

	t.Run("an archival stream is not exempt", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.Streams["LEDGER"] = StreamConfig{Subjects: []string{"ledger.>"}, Retention: "work_queue"}
		cfg.ArchivalStreams = ArchivalStreams{"LEDGER": {Owner: "ops", Reason: "permanent record"}}

		err := cfg.Validate()

		require.Error(t, err)
		assert.Contains(t, err.Error(), `retention "work_queue"`)
	})
}

// TestEnsureStreams_UnknownStreamValueFailsBeforeAnyJetStreamCall: boot refuses the whole
// configuration before NATS is touched, so no stream is created beside the refused one.
func TestEnsureStreams_UnknownStreamValueFailsBeforeAnyJetStreamCall(t *testing.T) {
	cfg := guardTestConfig()
	cfg.Streams["WORK"] = streamWithValues("memory", "work_queue")

	err := guardTestManager().EnsureStreams(context.Background(), cfg)

	require.Error(t, err)
	assert.True(t, errs.IsFatal(err), "a configuration error is not retryable: %v", err)
	assert.Contains(t, err.Error(), `retention "work_queue"`)
	assert.NotContains(t, err.Error(), jetStreamReached)
}

// TestCreateStream_RefusesUnknownStreamValues: createStream writes the configuration to NATS, so a
// declaration that skipped validation is refused there too.
func TestCreateStream_RefusesUnknownStreamValues(t *testing.T) {
	err := guardTestManager().createStream(context.Background(), streamDeclaration{
		name: "WORK", cfg: streamWithValues("disk", "work_queue"), source: "test",
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), `storage "disk"`)
	assert.Contains(t, err.Error(), `retention "work_queue"`)
	assert.NotContains(t, err.Error(), jetStreamReached)
}
