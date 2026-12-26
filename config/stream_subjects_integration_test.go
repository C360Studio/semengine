//go:build integration

package config

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reconciled returns the log lines that report a difference between the live stream and its declaration.
func reconciled(logs *bytes.Buffer, stream string) []string {
	var lines []string
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "Reconciling stream configuration drift") && strings.Contains(line, "stream="+stream+" ") {
			lines = append(lines, line)
		}
	}
	return lines
}

// agedEntry is a bounded streams entry with its own max_age.
func agedEntry(maxAge string, subjects ...string) StreamConfig {
	entry := boundedStreamConfig(subjects...)
	entry.MaxAge = maxAge
	return entry
}

func streamsConfig(streams StreamConfigs) *Config {
	cfg := guardTestConfig()
	cfg.Streams = streams
	return cfg
}

// TestEnsureStreams_FrameworkEntryWithoutSubjectsKeepsThem: an entry that only sizes LOGS must not stop it
// storing logs, and a boot repairs a LOGS stream that stores only its own name.
func TestEnsureStreams_FrameworkEntryWithoutSubjectsKeepsThem(t *testing.T) {
	sm, js, ctx, logs := driftTestManager(t)
	require.NoError(t, sm.EnsureStreams(ctx, streamsConfig(StreamConfigs{"LOGS": agedEntry("24h", "LOGS")})))
	require.Equal(t, []string{"LOGS"}, liveStreamConfig(t, js, ctx, "LOGS").Subjects)

	cfg := streamsConfig(StreamConfigs{"LOGS": agedEntry("2h")})
	require.NoError(t, sm.EnsureStreams(ctx, cfg))

	live := liveStreamConfig(t, js, ctx, "LOGS")
	assert.Equal(t, []string{"logs.>"}, live.Subjects)
	assert.Equal(t, 2*time.Hour, live.MaxAge, "the entry's bound is applied")
	ack, err := js.Publish(ctx, "logs.INFO.x", []byte("m"))
	require.NoError(t, err)
	assert.Equal(t, "LOGS", ack.Stream)

	logs.Reset()
	require.NoError(t, sm.EnsureStreams(ctx, cfg))
	assert.Empty(t, reconciled(logs, "LOGS"))
}

// TestEnsureStreams_EntryWithoutSubjectsKeepsLiveSubjects: an entry that lists no subjects says nothing about
// them, so a change of bounds must not stop a stream storing what it stores.
func TestEnsureStreams_EntryWithoutSubjectsKeepsLiveSubjects(t *testing.T) {
	t.Run("an existing stream", func(t *testing.T) {
		sm, js, ctx, logs := driftTestManager(t)
		require.NoError(t, sm.EnsureStreams(ctx, streamsConfig(StreamConfigs{"NAMED": agedEntry("24h", "work.>")})))

		cfg := streamsConfig(StreamConfigs{"NAMED": agedEntry("48h")})
		require.NoError(t, sm.EnsureStreams(ctx, cfg))

		live := liveStreamConfig(t, js, ctx, "NAMED")
		assert.Equal(t, []string{"work.>"}, live.Subjects)
		assert.Equal(t, 48*time.Hour, live.MaxAge, "the entry's bound is applied")
		ack, err := js.Publish(ctx, "work.x", []byte("m"))
		require.NoError(t, err)
		assert.Equal(t, "NAMED", ack.Stream)

		logs.Reset()
		require.NoError(t, sm.EnsureStreams(ctx, cfg))
		assert.Empty(t, reconciled(logs, "NAMED"))

		require.NoError(t, sm.EnsureStreams(ctx, streamsConfig(StreamConfigs{"NAMED": agedEntry("48h", "NAMED")})))
		assert.Equal(t, []string{"NAMED"}, liveStreamConfig(t, js, ctx, "NAMED").Subjects, "a listed subject is applied")
	})

	t.Run("a stream created from the entry", func(t *testing.T) {
		sm, js, ctx, logs := driftTestManager(t)
		cfg := streamsConfig(StreamConfigs{"NAMED": agedEntry("24h")})
		require.NoError(t, sm.EnsureStreams(ctx, cfg))
		require.Equal(t, []string{"NAMED"}, liveStreamConfig(t, js, ctx, "NAMED").Subjects)

		logs.Reset()
		require.NoError(t, sm.EnsureStreams(ctx, cfg))
		assert.Empty(t, reconciled(logs, "NAMED"))
	})
}

// TestEnsureStreams_EntryWithoutSubjectsOnACopyingStream: a stream that copies another has no subjects of its
// own and stores the other's, so its reader is accepted and boot adds no subject to it.
func TestEnsureStreams_EntryWithoutSubjectsOnACopyingStream(t *testing.T) {
	for _, tt := range []struct {
		name string
		agg  jetstream.StreamConfig
	}{
		{"source", jetstream.StreamConfig{Name: "AGG", Sources: []*jetstream.StreamSource{{Name: "SRC"}}}},
		{"mirror", jetstream.StreamConfig{Name: "AGG", Mirror: &jetstream.StreamSource{Name: "SRC"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sm, js, ctx, logs := driftTestManager(t)
			_, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: "SRC", Subjects: []string{"src.>"}})
			require.NoError(t, err)
			_, err = js.CreateStream(ctx, tt.agg)
			require.NoError(t, err)

			cfg := streamsConfig(StreamConfigs{"AGG": agedEntry("48h"), "SRC": agedEntry("48h", "src.>")})
			cfg.Components["reader"] = subjectsComponent(t, "inputs", "AGG", "src.>")
			require.NoError(t, cfg.Validate())
			require.NoError(t, sm.EnsureStreams(ctx, cfg))

			live := liveStreamConfig(t, js, ctx, "AGG")
			assert.Empty(t, live.Subjects)
			assert.Equal(t, 48*time.Hour, live.MaxAge, "the entry's bound is applied")

			consumer, err := js.CreateOrUpdateConsumer(ctx, "AGG", jetstream.ConsumerConfig{
				FilterSubject: "src.>", DeliverPolicy: jetstream.DeliverAllPolicy, AckPolicy: jetstream.AckExplicitPolicy,
			})
			require.NoError(t, err)
			_, err = js.Publish(ctx, "src.x", []byte("copied"))
			require.NoError(t, err)
			msg, err := consumer.Next(jetstream.FetchContext(ctx))
			require.NoError(t, err)
			assert.Equal(t, "copied", string(msg.Data()))

			logs.Reset()
			require.NoError(t, sm.EnsureStreams(ctx, cfg))
			assert.Empty(t, reconciled(logs, "AGG"))
		})
	}
}
