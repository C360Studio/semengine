package config

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/types"
)

// policyRemedy is the one way out every mismatch offers, whichever declaration decides.
const policyRemedy = "Remove the conflicting field from the port to keep the declared stream policy."

// policyComponent is an enabled component with one JetStream port, named "port", in the given lane
// ("inputs" or "outputs"), carrying the given policy fields as an operator writes them.
func policyComponent(t *testing.T, lane, stream string, policy map[string]any) types.ComponentConfig {
	t.Helper()
	port := map[string]any{"kind": "jetstream", "stream_name": stream, "subjects": []string{"work.>"}}
	for field, value := range policy {
		port[field] = value
	}
	raw, err := json.Marshal(map[string]any{"ports": map[string]any{
		lane: []map[string]any{{"name": "port", "config": port}},
	}})
	require.NoError(t, err)
	return types.ComponentConfig{Type: types.ComponentTypeProcessor, Name: "policy-test", Enabled: true, Config: raw}
}

// refusalLines returns the lines of err that name a mismatch, one for each field.
func refusalLines(err error) []string {
	var lines []string
	for line := range strings.Lines(err.Error()) {
		if strings.HasPrefix(line, "  - stream ") {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

// TestConfigValidate_RefusesPortPolicyMismatch: the streams entry decides what is created, so a policy
// field an output port sets is refused unless the entry carries the same value.
func TestConfigValidate_RefusesPortPolicyMismatch(t *testing.T) {
	entryWith := func(change func(*StreamConfig)) StreamConfig {
		entry := boundedStreamConfig("work.>")
		change(&entry)
		return entry
	}
	for _, tt := range []struct {
		name   string
		policy map[string]any
		entry  StreamConfig
		want   string // the end of the one refusal line; empty when the configuration is accepted
	}{
		{"retention equal", map[string]any{"retention": "workqueue"},
			entryWith(func(c *StreamConfig) { c.Retention = " workqueue " }), ""},
		{"retention different", map[string]any{"retention": "workqueue"},
			entryWith(func(c *StreamConfig) { c.Retention = "interest" }),
			`retention "workqueue", but config.streams["WORK"] has retention "interest"`},
		{"retention omitted", map[string]any{"retention": "workqueue"}, entryWith(func(*StreamConfig) {}),
			`retention "workqueue", but config.streams["WORK"] has no retention`},
		{"default retention omitted", map[string]any{"retention": "limits"}, entryWith(func(*StreamConfig) {}),
			`retention "limits", but config.streams["WORK"] has no retention`},
		{"storage equal", map[string]any{"storage": "memory"},
			entryWith(func(c *StreamConfig) { c.Storage = " memory" }), ""},
		{"storage different", map[string]any{"storage": "memory"},
			entryWith(func(c *StreamConfig) { c.Storage = "file" }),
			`storage "memory", but config.streams["WORK"] has storage "file"`},
		{"storage omitted", map[string]any{"storage": "file"}, entryWith(func(*StreamConfig) {}),
			`storage "file", but config.streams["WORK"] has no storage`},
		{"storage only spaces", map[string]any{"storage": "file"},
			entryWith(func(c *StreamConfig) { c.Storage = "  " }),
			`storage "file", but config.streams["WORK"] has no storage`},
		{"replicas equal", map[string]any{"replicas": 3}, entryWith(func(c *StreamConfig) { c.Replicas = 3 }), ""},
		{"replicas different", map[string]any{"replicas": 3}, entryWith(func(c *StreamConfig) { c.Replicas = 1 }),
			`replicas 3, but config.streams["WORK"] has replicas 1`},
		{"replicas omitted", map[string]any{"replicas": 1}, entryWith(func(*StreamConfig) {}),
			`replicas 1, but config.streams["WORK"] has no replicas`},
		{"age equal in days", map[string]any{"retention_days": 2},
			entryWith(func(c *StreamConfig) { c.MaxAge = "2d" }), ""},
		{"age equal in hours", map[string]any{"retention_days": 2},
			entryWith(func(c *StreamConfig) { c.MaxAge = "48h" }), ""},
		{"age different", map[string]any{"retention_days": 2},
			entryWith(func(c *StreamConfig) { c.MaxAge = "1h" }),
			`retention_days 2, but config.streams["WORK"] has max_age "1h"`},
		// Two days plus and minus 2^48 days: as nanoseconds in an int64 each wraps to exactly two days.
		{"age far above the range", map[string]any{"retention_days": 2},
			entryWith(func(c *StreamConfig) { c.MaxAge = "281474976710658d" }),
			`retention_days 2, but config.streams["WORK"] has max_age "281474976710658d"`},
		{"age far below the range", map[string]any{"retention_days": 2},
			entryWith(func(c *StreamConfig) { c.MaxAge = "-281474976710654d" }),
			`retention_days 2, but config.streams["WORK"] has max_age "-281474976710654d"`},
		{"age omitted", map[string]any{"retention_days": 2},
			entryWith(func(c *StreamConfig) { c.MaxAge = "" }),
			`retention_days 2, but config.streams["WORK"] has no max_age`},
		{"size equal", map[string]any{"max_size_gb": 1},
			entryWith(func(c *StreamConfig) { c.MaxBytes = 1073741824 }), ""},
		{"size different", map[string]any{"max_size_gb": 1},
			entryWith(func(c *StreamConfig) { c.MaxBytes = 1000000000 }),
			`max_size_gb 1 (1073741824 bytes), but config.streams["WORK"] has max_bytes 1000000000`},
		{"size omitted", map[string]any{"max_size_gb": 1},
			entryWith(func(c *StreamConfig) { c.MaxBytes = 0 }),
			`max_size_gb 1 (1073741824 bytes), but config.streams["WORK"] has no max_bytes`},
		{"port sets nothing", nil, entryWith(func(c *StreamConfig) {
			c.Retention, c.Storage, c.Replicas = "interest", "memory", 3
		}), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["WORK"] = tt.entry
			cfg.Components["worker"] = policyComponent(t, "outputs", "WORK", tt.policy)

			err := cfg.Validate()

			if tt.want == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, []string{`- stream "WORK", component "worker" output port "port": ` + tt.want}, refusalLines(err))
			assert.Contains(t, err.Error(), policyRemedy)
		})
	}

	t.Run("a disabled component is not read", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.Streams["WORK"] = boundedStreamConfig("work.>")
		worker := policyComponent(t, "outputs", "WORK", map[string]any{"retention": "workqueue"})
		worker.Enabled = false
		cfg.Components["worker"] = worker
		require.NoError(t, cfg.Validate())
	})

	t.Run("one error lists every mismatch in a stable order", func(t *testing.T) {
		build := func() *Config {
			cfg := guardTestConfig()
			cfg.Streams["ZULU"] = boundedStreamConfig("zulu.>")
			cfg.Streams["ALPHA"] = boundedStreamConfig("alpha.>")
			cfg.Components["a"] = policyComponent(t, "outputs", "ZULU", map[string]any{"storage": "memory", "retention": "interest"})
			cfg.Components["b"] = policyComponent(t, "outputs", "ALPHA", map[string]any{"replicas": 3})
			cfg.Components["c"] = policyComponent(t, "outputs", "ALPHA", map[string]any{"replicas": 5})
			return cfg
		}
		want := []string{
			`- stream "ALPHA", component "b" output port "port": replicas 3, but config.streams["ALPHA"] has no replicas`,
			`- stream "ALPHA", component "c" output port "port": replicas 5, but config.streams["ALPHA"] has no replicas`,
			`- stream "ZULU", component "a" output port "port": retention "interest", but config.streams["ZULU"] has no retention`,
			`- stream "ZULU", component "a" output port "port": storage "memory", but config.streams["ZULU"] has no storage`,
		}
		for range 20 {
			err := build().Validate()
			require.Error(t, err)
			require.Equal(t, want, refusalLines(err))
		}
	})

	t.Run("an entry's unknown value is reported by its own error alone", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.Streams["WORK"] = entryWith(func(c *StreamConfig) { c.Retention = "work_queue" })
		cfg.Components["worker"] = policyComponent(t, "outputs", "WORK", map[string]any{"retention": "workqueue"})

		err := cfg.Validate()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown stream storage or retention")
		assert.NotContains(t, err.Error(), policyRemedy)
	})

	t.Run("a port with no entry is told the entry must repeat its policy", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.Components["worker"] = policyComponent(t, "outputs", "WORK", map[string]any{"retention": "workqueue"})

		err := cfg.Validate()

		require.ErrorIs(t, err, ErrStreamBoundsUndeclared)
		assert.Contains(t, err.Error(), "must repeat every retention, storage, replicas, retention_days (as max_age) "+
			"and max_size_gb (as max_bytes)")
	})
}

// TestConfigValidate_RefusesInputPortPolicyMismatch: an input port's policy fields change nothing, so
// they are held to the stream's declaration like an output port's. An input never declares a stream.
func TestConfigValidate_RefusesInputPortPolicyMismatch(t *testing.T) {
	t.Run("against the streams entry", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.Streams["WORK"] = boundedStreamConfig("work.>")
		cfg.Components["reader"] = policyComponent(t, "inputs", "WORK", map[string]any{"retention": "workqueue"})

		err := cfg.Validate()

		require.Error(t, err)
		assert.Equal(t, []string{`- stream "WORK", component "reader" input port "port": ` +
			`retention "workqueue", but config.streams["WORK"] has no retention`}, refusalLines(err))
	})

	t.Run("against an entry whose age is out of range", func(t *testing.T) {
		for _, age := range []string{"281474976710658d", "-281474976710654d"} {
			cfg := guardTestConfig()
			entry := boundedStreamConfig("work.>")
			entry.MaxAge = age
			cfg.Streams["WORK"] = entry
			cfg.Components["reader"] = policyComponent(t, "inputs", "WORK", map[string]any{"retention_days": 2})

			err := cfg.Validate()

			require.Error(t, err)
			assert.Equal(t, []string{`- stream "WORK", component "reader" input port "port": ` +
				`retention_days 2, but config.streams["WORK"] has max_age "` + age + `"`}, refusalLines(err))
		}
	})

	t.Run("against an output of a component later in name order", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.ArchivalStreams = ArchivalStreams{"WORK": {Owner: "ops", Reason: "permanent record"}}
		cfg.Components["a-reader"] = policyComponent(t, "inputs", "WORK", map[string]any{"storage": "memory"})
		cfg.Components["b-writer"] = policyComponent(t, "outputs", "WORK", map[string]any{"storage": "file"})

		err := cfg.Validate()

		require.Error(t, err)
		assert.Equal(t, []string{`- stream "WORK", component "a-reader" input port "port": ` +
			`storage "memory", but component "b-writer" port "port" has storage "file"`}, refusalLines(err))
	})

	t.Run("a stream declared nowhere here is not compared or created", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.Components["reader"] = policyComponent(t, "inputs", "ELSEWHERE", map[string]any{"retention": "workqueue"})
		require.NoError(t, cfg.Validate())

		decls, _, err := planStreams(cfg, nil)
		require.NoError(t, err)
		for _, decl := range decls {
			assert.NotEqual(t, "ELSEWHERE", decl.name)
		}
	})
}

// TestConfigValidate_PortPolicyAgainstOtherDeclarations: the rule is the same when the framework's own
// declaration or another component's port decides the stream.
func TestConfigValidate_PortPolicyAgainstOtherDeclarations(t *testing.T) {
	for _, tt := range []struct {
		name       string
		streams    StreamConfigs
		archival   ArchivalStreams
		components map[string]types.ComponentConfig
		want       []string
	}{
		{
			name:       "a framework stream's own declaration",
			components: map[string]types.ComponentConfig{"w": policyComponent(t, "outputs", "LOGS", map[string]any{"retention": "interest", "storage": "file"})},
			want: []string{`- stream "LOGS", component "w" output port "port": retention "interest", ` +
				`but framework constant (config/streams.go) has no retention`},
		},
		{
			name:       "a framework stream the operator overrides",
			streams:    StreamConfigs{"LOGS": boundedStreamConfig("logs.>")},
			components: map[string]types.ComponentConfig{"w": policyComponent(t, "outputs", "LOGS", map[string]any{"storage": "file"})},
			want: []string{`- stream "LOGS", component "w" output port "port": storage "file", ` +
				`but config.streams["LOGS"] has no storage`},
		},
		{
			name:       "the fixed framework stream, read by an input",
			components: map[string]types.ComponentConfig{"r": policyComponent(t, "inputs", "MAX_DELIVERY_EVENTS", map[string]any{"storage": "memory"})},
			want: []string{`- stream "MAX_DELIVERY_EVENTS", component "r" input port "port": storage "memory", ` +
				`but framework constant (config/streams.go) has storage "file"`},
		},
		{
			name:     "the first of two ports on an archival stream",
			archival: ArchivalStreams{"WORK": {Owner: "ops", Reason: "permanent record"}},
			components: map[string]types.ComponentConfig{
				"a": policyComponent(t, "outputs", "WORK", map[string]any{"retention": "limits"}),
				"b": policyComponent(t, "outputs", "WORK", map[string]any{"retention": "interest"}),
				"c": policyComponent(t, "outputs", "WORK", nil),
			},
			want: []string{`- stream "WORK", component "b" output port "port": retention "interest", ` +
				`but component "a" port "port" has retention "limits"`},
		},
		{
			name:     "two ports on an archival stream that agree",
			archival: ArchivalStreams{"WORK": {Owner: "ops", Reason: "permanent record"}},
			components: map[string]types.ComponentConfig{
				"a": policyComponent(t, "outputs", "WORK", map[string]any{"retention": "interest", "replicas": 3}),
				"b": policyComponent(t, "outputs", "WORK", map[string]any{"retention": "interest"}),
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams, cfg.ArchivalStreams, cfg.Components = tt.streams, tt.archival, tt.components

			err := cfg.Validate()

			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, tt.want, refusalLines(err))
			assert.Contains(t, err.Error(), policyRemedy)
		})
	}
}

// TestEnsureStreams_PortPolicyMismatchFailsBeforeAnyJetStreamCall: boot refuses the whole configuration
// before NATS is touched, so no stream is created beside the refused one.
func TestEnsureStreams_PortPolicyMismatchFailsBeforeAnyJetStreamCall(t *testing.T) {
	outOfRange := boundedStreamConfig("work.>")
	outOfRange.MaxAge = "281474976710658d"
	for _, tt := range []struct {
		name   string
		entry  StreamConfig
		policy map[string]any
	}{
		{"omitted retention", boundedStreamConfig("work.>"), map[string]any{"retention": "workqueue"}},
		{"age out of range", outOfRange, map[string]any{"retention_days": 2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["WORK"] = tt.entry
			cfg.Components["worker"] = policyComponent(t, "outputs", "WORK", tt.policy)

			err := guardTestManager().EnsureStreams(context.Background(), cfg)

			require.Error(t, err)
			assert.True(t, errs.IsFatal(err), "a configuration error is not retryable: %v", err)
			assert.Contains(t, err.Error(), policyRemedy)
			assert.NotContains(t, err.Error(), jetStreamReached)
		})
	}
}

// TestParseDurationWithDays_RefusesDaysOutOfRange: a day count a time.Duration cannot hold is refused,
// never wrapped to another duration. 106751 days is the most an int64 of nanoseconds holds.
func TestParseDurationWithDays_RefusesDaysOutOfRange(t *testing.T) {
	for value, want := range map[string]time.Duration{
		"2d": 48 * time.Hour, "48h": 48 * time.Hour,
		"106751d": 2562024 * time.Hour, "-106751d": -2562024 * time.Hour,
	} {
		got, err := parseDurationWithDays(value)
		require.NoError(t, err, value)
		assert.Equal(t, want, got, value)
	}
	for _, value := range []string{"106752d", "-106752d", "281474976710658d", "-281474976710654d"} {
		got, err := parseDurationWithDays(value)
		assert.Error(t, err, "%s parsed as %s", value, got)
	}

	t.Run("a stream with no port", func(t *testing.T) {
		cfg := guardTestConfig()
		entry := boundedStreamConfig("work.>")
		entry.MaxAge = "281474976710658d"
		cfg.Streams["WORK"] = entry
		require.ErrorIs(t, cfg.Validate(), ErrStreamBoundsUndeclared)
	})

	t.Run("a duplicates window falls back to the server default", func(t *testing.T) {
		decl := boundedDeclaration("WORK", "work.>")
		decl.cfg.Duplicates = "281474976710658d"
		built, err := buildStreamConfig(decl, nil)
		require.NoError(t, err)
		assert.Zero(t, built.Duplicates)
	})
}
