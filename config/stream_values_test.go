package config

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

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

// streamWithAge is a stream that declares every bound, with the given max_age.
func streamWithAge(age string) StreamConfig {
	cfg := boundedStreamConfig("work.>")
	cfg.MaxAge = age
	return cfg
}

// streamWithReplicas is a stream that declares every bound, with the given replicas.
func streamWithReplicas(replicas int) StreamConfig {
	cfg := boundedStreamConfig("work.>")
	cfg.Replicas = replicas
	return cfg
}

// streamWithDuplicates is a stream that declares every bound, with the given duplicate-detection window.
func streamWithDuplicates(window string) StreamConfig {
	cfg := boundedStreamConfig("work.>")
	cfg.Duplicates = window
	return cfg
}

// TestConfigValidate_RefusesUnknownStreamValues: a storage or retention the engine does not know is
// refused by name, never replaced by the default; every accepted name, and none, passes and creates
// what it says. A max_age that is not a duration is refused in the same error.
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

	// The age is refused by its own value whatever else could be said about the stream: that a bound is
	// missing, or that a port's retention_days differs. The two longest are two days plus and minus 2^48
	// days: as nanoseconds in an int64 each wraps to exactly the two days the port sets.
	for _, age := range []string{"soon", "forever", "106752d", "-106752d", "281474976710658d", "-281474976710654d", " "} {
		for _, archival := range []bool{false, true} {
			for _, lane := range []string{"", "outputs", "inputs"} {
				t.Run(fmt.Sprintf("age %q archival %t port %q", age, archival, lane), func(t *testing.T) {
					cfg := guardTestConfig()
					cfg.Streams["WORK"] = streamWithAge(age)
					if archival {
						cfg.ArchivalStreams = ArchivalStreams{"WORK": {Owner: "ops", Reason: "permanent record"}}
					}
					source := `config.streams["WORK"]`
					if lane == "outputs" {
						source += `; component "worker" port "port"`
					}
					if lane != "" {
						cfg.Components["worker"] = policyComponent(t, lane, "WORK", map[string]any{"retention_days": 2})
					}

					err := cfg.Validate()

					require.Error(t, err)
					assert.Equal(t, []string{`- stream "WORK" (declared by ` + source + `): max_age "` + age +
						`", want a duration such as "24h" or "7d", at most "106751d"`}, refusalLines(err))
					assert.NotErrorIs(t, err, ErrStreamBoundsUndeclared)
					assert.NotContains(t, err.Error(), policyRemedy)
				})
			}
		}
	}

	for _, age := range []string{"", "0s", "-5h"} {
		t.Run(fmt.Sprintf("age %q is a missing bound, not an unknown value", age), func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["WORK"] = streamWithAge(age)
			require.ErrorIs(t, cfg.Validate(), ErrStreamBoundsUndeclared)
		})
	}

	// Where another error is reported instead: the order decides what a caller can test for.
	for _, lane := range []string{"outputs", "inputs"} {
		for _, age := range []string{"", "0s", "-5h"} {
			t.Run(fmt.Sprintf("age %q with a port in %s is a mismatch before a missing bound", age, lane), func(t *testing.T) {
				cfg := guardTestConfig()
				cfg.Streams["WORK"] = streamWithAge(age)
				cfg.Components["worker"] = policyComponent(t, lane, "WORK", map[string]any{"retention_days": 2})

				err := cfg.Validate()

				require.ErrorContains(t, err, policyRemedy)
				assert.NotErrorIs(t, err, ErrStreamBoundsUndeclared)
			})
		}

		t.Run("a port value out of range in "+lane+" is refused before an unknown value", func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["WORK"] = streamWithAge("soon")
			cfg.Components["worker"] = policyComponent(t, lane, "WORK", map[string]any{"retention_days": 106752})

			err := cfg.Validate()

			require.ErrorContains(t, err, "retention_days 106752 is outside the supported duration range")
			assert.NotContains(t, err.Error(), `max_age "soon"`)
		})
	}

	t.Run("an archival declaration without a reason is refused before an unknown value", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.Streams["WORK"] = streamWithAge("soon")
		cfg.ArchivalStreams = ArchivalStreams{"WORK": {Owner: "ops"}}

		err := cfg.Validate()

		require.ErrorIs(t, err, ErrArchivalStreamInvalid)
		assert.NotContains(t, err.Error(), `max_age "soon"`)
	})

	t.Run("one error lists an age beside another unknown value", func(t *testing.T) {
		cfg := guardTestConfig()
		work := streamWithAge("soon")
		work.Retention = "work_queue"
		cfg.Streams["WORK"] = work
		cfg.Streams["ALPHA"] = streamWithAge("later")

		err := cfg.Validate()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid stream values:")
		assert.Equal(t, []string{
			`- stream "ALPHA" (declared by config.streams["ALPHA"]): max_age "later", want a duration such as "24h" or "7d", at most "106751d"`,
			`- stream "WORK" (declared by config.streams["WORK"]): retention "work_queue", want one of limits, interest, workqueue`,
			`- stream "WORK" (declared by config.streams["WORK"]): max_age "soon", want a duration such as "24h" or "7d", at most "106751d"`,
		}, refusalLines(err))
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

// TestConfigValidate_RefusesNegativeReplicas: a negative replica count is refused by its own value,
// whatever a port of the stream says and archival or not. An omitted count and zero create one replica.
func TestConfigValidate_RefusesNegativeReplicas(t *testing.T) {
	configure := func(t *testing.T, replicas int, archival bool, lane string) *Config {
		cfg := guardTestConfig()
		cfg.Streams["WORK"] = streamWithReplicas(replicas)
		if archival {
			cfg.ArchivalStreams = ArchivalStreams{"WORK": {Owner: "ops", Reason: "permanent record"}}
		}
		if lane != "" {
			cfg.Components["worker"] = policyComponent(t, lane, "WORK", map[string]any{"replicas": 3})
		}
		return cfg
	}

	for _, replicas := range []int{-1, -2} {
		for _, archival := range []bool{false, true} {
			for _, lane := range []string{"", "outputs", "inputs"} {
				t.Run(fmt.Sprintf("replicas %d archival %t port %q", replicas, archival, lane), func(t *testing.T) {
					source := `config.streams["WORK"]`
					if lane == "outputs" {
						source += `; component "worker" port "port"`
					}

					err := configure(t, replicas, archival, lane).Validate()

					require.Error(t, err)
					assert.Contains(t, err.Error(), "invalid stream values:")
					assert.Equal(t, []string{fmt.Sprintf(`- stream "WORK" (declared by %s): replicas %d, must not be negative`,
						source, replicas)}, refusalLines(err))
					assert.NotErrorIs(t, err, ErrStreamBoundsUndeclared)
				})
			}
		}
	}

	for replicas, want := range map[int]int{0: 1, 1: 1, 3: 3} {
		for _, archival := range []bool{false, true} {
			t.Run(fmt.Sprintf("accepts %d archival %t", replicas, archival), func(t *testing.T) {
				cfg := configure(t, replicas, archival, "")
				require.NoError(t, cfg.Validate())

				decls, _, err := planStreams(cfg, nil)
				require.NoError(t, err)
				built, err := buildStreamConfig(declarationNamed(t, decls, "WORK"), nil)
				require.NoError(t, err)
				assert.Equal(t, want, built.Replicas)
			})
		}
	}

	t.Run("one error lists it beside another bad value", func(t *testing.T) {
		cfg := guardTestConfig()
		work := streamWithReplicas(-1)
		work.Retention = "work_queue"
		cfg.Streams["WORK"] = work

		err := cfg.Validate()

		require.Error(t, err)
		assert.Equal(t, []string{
			`- stream "WORK" (declared by config.streams["WORK"]): retention "work_queue", want one of limits, interest, workqueue`,
			`- stream "WORK" (declared by config.streams["WORK"]): replicas -1, must not be negative`,
		}, refusalLines(err))
	})
}

// TestConfigValidate_RefusesUnparseableDuplicates: a duplicate-detection window that is not a duration is
// refused by its own value, archival or not, never replaced by the server's. An omitted window leaves the
// choice to the server.
func TestConfigValidate_RefusesUnparseableDuplicates(t *testing.T) {
	configure := func(window string, archival bool) *Config {
		cfg := guardTestConfig()
		cfg.Streams["WORK"] = streamWithDuplicates(window)
		if archival {
			cfg.ArchivalStreams = ArchivalStreams{"WORK": {Owner: "ops", Reason: "permanent record"}}
		}
		return cfg
	}

	// The longest is two days plus 2^48 days: as nanoseconds in an int64 it wraps to exactly two days.
	for _, window := range []string{"soon", "30", "106752d", "-106752d", "281474976710658d", " "} {
		for _, archival := range []bool{false, true} {
			t.Run(fmt.Sprintf("window %q archival %t", window, archival), func(t *testing.T) {
				err := configure(window, archival).Validate()

				require.Error(t, err)
				assert.Contains(t, err.Error(), "invalid stream values:")
				assert.Equal(t, []string{`- stream "WORK" (declared by config.streams["WORK"]): duplicates "` + window +
					`", want a duration such as "2m" or "1h", at most "106751d"`}, refusalLines(err))
				assert.NotErrorIs(t, err, ErrStreamBoundsUndeclared)
			})
		}
	}

	const day = 24 * time.Hour
	for _, tt := range []struct {
		window         string
		want, archival time.Duration
	}{
		{"", 0, 0},
		{"0s", 0, 0},
		{"30m", 30 * time.Minute, 30 * time.Minute},
		{"7d", day, 7 * day}, // the bounded stream's max_age is one day; an archival stream has none
		{"106751d", day, 106751 * day},
	} {
		for archival, want := range map[bool]time.Duration{false: tt.want, true: tt.archival} {
			t.Run(fmt.Sprintf("accepts %q archival %t", tt.window, archival), func(t *testing.T) {
				cfg := configure(tt.window, archival)
				require.NoError(t, cfg.Validate())

				decls, _, err := planStreams(cfg, nil)
				require.NoError(t, err)
				built, err := buildStreamConfig(declarationNamed(t, decls, "WORK"), nil)
				require.NoError(t, err)
				assert.Equal(t, want, built.Duplicates)
			})
		}
	}

	t.Run("one error lists it beside a bad age", func(t *testing.T) {
		cfg := guardTestConfig()
		work := streamWithDuplicates("later")
		work.MaxAge = "soon"
		cfg.Streams["WORK"] = work

		err := cfg.Validate()

		require.Error(t, err)
		assert.Equal(t, []string{
			`- stream "WORK" (declared by config.streams["WORK"]): max_age "soon", want a duration such as "24h" or "7d", at most "106751d"`,
			`- stream "WORK" (declared by config.streams["WORK"]): duplicates "later", want a duration such as "2m" or "1h", at most "106751d"`,
		}, refusalLines(err))
	})
}

// TestEnsureStreams_UnknownStreamValueFailsBeforeAnyJetStreamCall: boot refuses the whole
// configuration before NATS is touched, so no stream is created beside the refused one.
func TestEnsureStreams_UnknownStreamValueFailsBeforeAnyJetStreamCall(t *testing.T) {
	for _, tt := range []struct {
		name  string
		entry StreamConfig
		want  string
	}{
		{"retention", streamWithValues("memory", "work_queue"), `retention "work_queue"`},
		{"max_age", streamWithAge("soon"), `max_age "soon", want a duration`},
		{"replicas", streamWithReplicas(-2), "replicas -2, must not be negative"},
		{"duplicates", streamWithDuplicates("soon"), `duplicates "soon", want a duration`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["AAA"] = boundedStreamConfig("aaa.>")
			cfg.Streams["WORK"] = tt.entry

			err := guardTestManager().EnsureStreams(context.Background(), cfg)

			require.Error(t, err)
			assert.True(t, errs.IsFatal(err), "a configuration error is not retryable: %v", err)
			assert.Contains(t, err.Error(), tt.want)
			assert.NotContains(t, err.Error(), jetStreamReached)
		})
	}
}

// TestCreateStream_RefusesUnknownStreamValues: createStream writes the configuration to NATS, so a
// declaration that skipped validation is refused there too.
func TestCreateStream_RefusesUnknownStreamValues(t *testing.T) {
	cfg := streamWithValues("disk", "work_queue")
	cfg.Replicas = -2
	cfg.Duplicates = "soon"
	err := guardTestManager().createStream(context.Background(), streamDeclaration{
		name: "WORK", cfg: cfg, source: "test",
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), `storage "disk"`)
	assert.Contains(t, err.Error(), "replicas -2")
	assert.Contains(t, err.Error(), `duplicates "soon"`)
	assert.Contains(t, err.Error(), `retention "work_queue"`)
	assert.NotContains(t, err.Error(), jetStreamReached)
}
