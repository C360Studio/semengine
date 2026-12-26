//go:build integration

package config

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/errs"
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

// serverStreams lists every stream on the server with the settings a boot could change.
func serverStreams(t *testing.T, js jetstream.JetStream, ctx context.Context) []string {
	t.Helper()
	var all []string
	list := js.ListStreams(ctx)
	for info := range list.Info() {
		c := info.Config
		all = append(all, fmt.Sprintf("%s %v %v %d %v", c.Name, c.Subjects, c.MaxAge, c.MaxBytes, c.Discard))
	}
	require.NoError(t, list.Err())
	slices.Sort(all)
	return all
}

// TestEnsureStreams_RefusesOutputTheLiveStreamDoesNotStore: NATS stores a message in whichever stream lists its
// subject and reports success, so a port whose own stream does not store the subject is refused before any
// stream is touched. AAA is a new stream and OLD one whose bounds would change, to show that neither happened.
func TestEnsureStreams_RefusesOutputTheLiveStreamDoesNotStore(t *testing.T) {
	stream := func(name string, subjects ...string) jetstream.StreamConfig {
		return jetstream.StreamConfig{Name: name, Subjects: subjects}
	}
	copying := jetstream.StreamConfig{Name: "NAMED", Sources: []*jetstream.StreamSource{{Name: "OTHER"}}}
	line := func(subject, holds string) string {
		return `- stream "NAMED", component "w" output port "port": subject "` + subject + `", but ` + holds
	}
	for _, tt := range []struct {
		name     string
		live     []jetstream.StreamConfig
		declared StreamConfigs // beside NAMED, whose entry lists no subjects
		port     []string
		want     []string // the refusal; nil when the port's publishes are stored in NAMED
	}{
		{"new, a declared stream would take it", nil, StreamConfigs{"OTHER": boundedStreamConfig("alerts.>")},
			[]string{"alerts.raised"}, []string{line("alerts.raised", `the new stream captures only "NAMED"`)}},
		{"new, a stream only on the server would take it", []jetstream.StreamConfig{stream("OTHER", "alerts.>")}, nil,
			[]string{"alerts.raised"}, []string{line("alerts.raised", `the new stream captures only "NAMED"`)}},
		{"new, no stream would take it", nil, nil,
			[]string{"alerts.raised"}, []string{line("alerts.raised", `the new stream captures only "NAMED"`)}},
		{"exists on other subjects", []jetstream.StreamConfig{stream("NAMED", "work.>"), stream("OTHER", "alerts.>")}, nil,
			[]string{"alerts.raised"}, []string{line("alerts.raised", `the stream on the server captures only "work.>"`)}},
		{"exists on other subjects, port on its name", []jetstream.StreamConfig{stream("NAMED", "work.>"), stream("OTHER", "NAMED")}, nil,
			[]string{"NAMED"}, []string{line("NAMED", `the stream on the server captures only "work.>"`)}},
		{"exists on part of a wide port", []jetstream.StreamConfig{stream("NAMED", "alerts.a")}, nil,
			[]string{"alerts.a", "alerts.>"}, []string{line("alerts.>", `the stream on the server captures only "alerts.a"`)}},
		{"only copies the stream that would take it", []jetstream.StreamConfig{stream("OTHER", "alerts.>"), copying}, nil,
			[]string{"alerts.raised"}, []string{line("alerts.raised", `the stream on the server has no subjects of its own`)}},
		{"exists on the port's subject", []jetstream.StreamConfig{stream("NAMED", "alerts.>")}, nil,
			[]string{"alerts.raised"}, nil},
		{"new, port on its name", nil, nil, []string{"NAMED"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sm, js, ctx, _ := driftTestManager(t)
			for _, live := range append(tt.live, stream("OLD", "old.>")) {
				_, err := js.CreateStream(ctx, live)
				require.NoError(t, err)
			}
			before := serverStreams(t, js, ctx)
			cfg := streamsConfig(StreamConfigs{
				"AAA": boundedStreamConfig("aaa.>"), "NAMED": boundedStreamConfig(), "OLD": boundedStreamConfig("old.>"),
			})
			for name, entry := range tt.declared {
				cfg.Streams[name] = entry
			}
			cfg.Components["w"] = subjectsComponent(t, "outputs", "NAMED", tt.port...)
			require.NoError(t, cfg.Validate(), "validation has no server to ask")

			err := sm.EnsureStreams(ctx, cfg)

			if tt.want == nil {
				require.NoError(t, err)
				for _, subject := range tt.port {
					ack, err := js.Publish(ctx, subject, []byte("m"))
					require.NoError(t, err)
					assert.Equal(t, "NAMED", ack.Stream)
				}
				return
			}
			require.Error(t, err)
			assert.True(t, errs.IsFatal(err), "a configuration error is not retryable: %v", err)
			assert.Equal(t, tt.want, refusalLines(err))
			assert.Contains(t, err.Error(), subjectRemedy)
			assert.Equal(t, before, serverStreams(t, js, ctx), "no stream is created or changed")
		})
	}

	t.Run("every port in one error", func(t *testing.T) {
		sm, js, ctx, _ := driftTestManager(t)
		before := serverStreams(t, js, ctx)
		cfg := streamsConfig(StreamConfigs{"ALERTS": boundedStreamConfig(), "NAMED": boundedStreamConfig()})
		cfg.Components["a"] = subjectsComponent(t, "outputs", "NAMED", "x.1")
		cfg.Components["b"] = subjectsComponent(t, "outputs", "NAMED", "x.2")
		// No stream name: the port's stream is named from its subject.
		cfg.Components["c"] = subjectsComponent(t, "outputs", "", "alerts.raised")

		err := sm.EnsureStreams(ctx, cfg)

		require.Error(t, err)
		assert.Equal(t, []string{
			`- stream "ALERTS", component "c" output port "port": subject "alerts.raised", but the new stream captures only "ALERTS"`,
			`- stream "NAMED", component "a" output port "port": subject "x.1", but the new stream captures only "NAMED"`,
			`- stream "NAMED", component "b" output port "port": subject "x.2", but the new stream captures only "NAMED"`,
		}, refusalLines(err))
		assert.Equal(t, before, serverStreams(t, js, ctx))
	})
}

// TestEnsureStreams_UnreadableOutputStreamFailsBeforeAnyChange: a stream that cannot be read is not taken for a
// new one. nats.go refuses to read a stream whose name has a dot, while the server still answers for AAA.
func TestEnsureStreams_UnreadableOutputStreamFailsBeforeAnyChange(t *testing.T) {
	sm, js, ctx, _ := driftTestManager(t)
	cfg := streamsConfig(StreamConfigs{"AAA": boundedStreamConfig("aaa.>"), "BAD.NAME": boundedStreamConfig()})
	cfg.Components["w"] = subjectsComponent(t, "outputs", "BAD.NAME", "BAD.NAME")
	require.NoError(t, cfg.Validate())

	err := sm.EnsureStreams(ctx, cfg)

	require.ErrorIs(t, err, jetstream.ErrInvalidStreamName)
	assert.Contains(t, err.Error(), "BAD.NAME")
	assert.Empty(t, serverStreams(t, js, ctx), "no stream is created")
}
