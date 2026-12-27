//go:build integration

package config

import (
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSubjectListVerdictsMatchTheServer: validation refuses a subject list when the server would, and only
// then. The framework's streams exist, as they do after every boot.
func TestSubjectListVerdictsMatchTheServer(t *testing.T) {
	sm, js, ctx := boundsTestManager(t)
	require.NoError(t, sm.EnsureStreams(ctx, guardTestConfig()))

	for _, tt := range []struct {
		name  string
		lists [][]string // the subjects of stream V, then of stream W when there are two
		ok    bool
	}{
		{"empty", [][]string{{""}}, false},
		{"empty part", [][]string{{"a..b"}}, false},
		{"> before the end", [][]string{{"a.>.b"}}, false},
		{"whitespace", [][]string{{"a b"}}, false},
		{"repeated", [][]string{{"w.a", "w.a"}}, false},
		{"repeated in two streams", [][]string{{"w.a"}, {"w.a"}}, false},
		{"narrower and wider", [][]string{{"w.a.>", "w.>"}}, false},
		{"narrower and wider in two streams", [][]string{{"w.a.>"}, {"w.>"}}, false},
		{"crossing", [][]string{{"work.*.x", "work.a.*"}}, false},
		{"crossing in two streams", [][]string{{"work.*.x"}, {"work.a.*"}}, false},
		{"the way out of crossing", [][]string{{"work.*.*"}}, true},
		{"mixed wildcard beside a wider one", [][]string{{"x.a*", "x.>"}}, false},
		{"mixed wildcard beside a wider one in two streams", [][]string{{"x.a*"}, {"x.>"}}, false},
		{"mixed wildcards", [][]string{{"a*", "ab", "a>", "b.c>.d"}}, true},
		{"mixed wildcards in two streams", [][]string{{"a*"}, {"ab"}}, true},
		{"different bytes sent as the same text", [][]string{{"w.\xc3", "w.\xe6"}}, false},
		{"different bytes sent as the same text in two streams", [][]string{{"w.\xc3"}, {"w.\xe6"}}, false},
		{"mixed wildcards beside invalid bytes", [][]string{{"w.a*", "w.a\xfe", "w.b>", "w.b\xff"}}, true},
		{"mixed wildcard beside an invalid byte in two streams", [][]string{{"w.a*"}, {"w.a\xfe"}}, true},
		{"one and two invalid bytes", [][]string{{"w.\xc3", "w.\xc3\xc3"}}, true},
		{"text beyond ASCII", [][]string{{"w.é", "w.東"}}, true},
		{"one part", [][]string{{"*"}}, true},
		{"each length apart", [][]string{{"a.*", "a.*.>"}}, true},
		{"each length apart in two streams", [][]string{{"a.*"}, {"a.*.>"}}, true},
		{"LOGS", [][]string{{"logs.>"}}, false},
		{"everything", [][]string{{">"}}, false},
		{"any first part", [][]string{{"*.b"}}, false},
		{"the fixed stream", [][]string{{"$JS.EVENT.ADVISORY.>"}}, false},
		{"another advisory", [][]string{{"$JS.EVENT.ADVISORY.STREAM.>"}}, true},
		{"account events", [][]string{{"$SYS.ACCOUNT.>"}}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := guardTestConfig()
			var created []string
			var serverErr error
			for i, subjects := range tt.lists {
				name := []string{"V", "W"}[i]
				cfg.Streams[name] = boundedStreamConfig(subjects...)
				if _, serverErr = js.CreateStream(ctx, jetstream.StreamConfig{Name: name, Subjects: subjects}); serverErr == nil {
					created = append(created, name)
				}
			}
			for _, name := range created {
				require.NoError(t, js.DeleteStream(ctx, name))
			}

			assert.Equal(t, tt.ok, serverErr == nil, "the server: %v", serverErr)
			err := cfg.Validate()
			assert.Equal(t, tt.ok, err == nil, "validation: %v", err)
			if !tt.ok {
				return
			}
			require.NoError(t, sm.EnsureStreams(ctx, cfg))
			for _, name := range created {
				require.NoError(t, js.DeleteStream(ctx, name))
			}
		})
	}
}

// TestEnsureStreams_SubjectsThatDependOnTheLiveStream: the server's answer for these depends on the stream that
// exists, so validation accepts them: refusing them would refuse a configuration that boots.
func TestEnsureStreams_SubjectsThatDependOnTheLiveStream(t *testing.T) {
	for _, tt := range []struct {
		name    string
		streams StreamConfigs
		live    jetstream.StreamConfig
		refusal string // the server's, when the stream does not exist
	}{
		{"a reserved subject", StreamConfigs{"W": boundedStreamConfig("$JS.API.X")},
			jetstream.StreamConfig{Name: "W", Subjects: []string{"$JS.API.X"}, NoAck: true}, "require no-ack"},
		{"no subjects, another stream lists the name",
			StreamConfigs{"NAMED": boundedStreamConfig(), "W": boundedStreamConfig("NAMED")},
			jetstream.StreamConfig{Name: "NAMED", Subjects: []string{"work.>"}}, "subjects overlap"},
	} {
		t.Run(tt.name+", stream exists", func(t *testing.T) {
			sm, js, ctx := boundsTestManager(t)
			_, err := js.CreateStream(ctx, tt.live)
			require.NoError(t, err)
			cfg := streamsConfig(tt.streams)
			require.NoError(t, cfg.Validate())

			require.NoError(t, sm.EnsureStreams(ctx, cfg))

			live := liveStreamConfig(t, js, ctx, tt.live.Name)
			assert.Equal(t, tt.live.Subjects, live.Subjects)
			assert.Equal(t, tt.live.NoAck, live.NoAck)
		})
		t.Run(tt.name+", stream is new", func(t *testing.T) {
			sm, _, ctx := boundsTestManager(t)
			cfg := streamsConfig(tt.streams)
			require.NoError(t, cfg.Validate())

			err := sm.EnsureStreams(ctx, cfg)

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.refusal, "the server refuses it")
		})
	}
}
