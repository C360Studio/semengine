package config

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/errs"
)

// The way out for each kind of subject fault.
const (
	malformedRemedy = "Correct each malformed subject"
	listRemedy      = "List each subject once."
	streamsRemedy   = "Only one stream can store a subject"
)

// frameworkSource is how an error names the declaration of a framework stream without an entry.
const frameworkSource = "(declared by framework constant (config/streams.go))"

// assertRemedies checks that an error gives the way out once for each kind of fault it lists and for no other.
func assertRemedies(t *testing.T, err error, want ...string) {
	t.Helper()
	for _, remedy := range []string{malformedRemedy, listRemedy, streamsRemedy} {
		times := 0
		if slices.Contains(want, remedy) {
			times = 1
		}
		assert.Equal(t, times, strings.Count(err.Error(), remedy), remedy)
	}
}

// TestConfigValidate_RefusesUnusableSubjectLists: the server refuses a stream whose own list has a malformed
// subject or two subjects for one message, so validation does, and accepts what the server stores.
func TestConfigValidate_RefusesUnusableSubjectLists(t *testing.T) {
	line := func(fault string) string { return `- stream "W" (declared by config.streams["W"]): ` + fault }
	malformed := func(subject string) []string { return []string{line(`subject ` + subject + ` is malformed`)} }
	for _, tt := range []struct {
		name     string
		subjects []string
		want     []string // nil when accepted
		remedy   string
	}{
		{"empty", []string{""}, malformed(`""`), malformedRemedy},
		{"empty part", []string{"a..b"}, malformed(`"a..b"`), malformedRemedy},
		{"> before the end", []string{"a.>.b"}, malformed(`"a.>.b"`), malformedRemedy},
		{"whitespace", []string{"a b"}, malformed(`"a b"`), malformedRemedy},
		{"whitespace beside a mixed wildcard", []string{"a* b"}, malformed(`"a* b"`), malformedRemedy},
		{"malformed twice", []string{"a..b", "a..b"}, malformed(`"a..b"`), malformedRemedy},
		{"repeated", []string{"w.a", "w.a"}, []string{line(`subject "w.a" is listed more than once`)}, listRemedy},
		{"repeated twice", []string{"w.a", "w.a", "w.a"}, []string{line(`subject "w.a" is listed more than once`)}, listRemedy},
		{"wider after narrower", []string{"w.a.>", "w.>"}, []string{line(`subject "w.>" overlaps "w.a.>" in the same list`)}, listRemedy},
		{"narrower after wider", []string{"w.>", "w.a"}, []string{line(`subject "w.a" overlaps "w.>" in the same list`)}, listRemedy},
		{"crossing patterns", []string{"work.*.x", "work.a.*"},
			[]string{line(`subject "work.a.*" overlaps "work.*.x" in the same list`)}, listRemedy},
		{"mixed wildcard beside a wider one", []string{"x.a*", "x.>"}, []string{line(`subject "x.>" overlaps "x.a*" in the same list`)}, listRemedy},

		{"different bytes sent as the same text", []string{"w.\xc3", "w.\xe6"},
			[]string{line(`subject "w.\xe6" overlaps "w.\xc3" in the same list`)}, listRemedy},

		{"mixed wildcards beside invalid bytes", []string{"w.a*", "w.a\xfe", "w.b>", "w.b\xff"}, nil, ""},
		{"one and two invalid bytes", []string{"w.\xc3", "w.\xc3\xc3"}, nil, ""},
		{"text beyond ASCII", []string{"w.é", "w.東"}, nil, ""},
		{"mixed wildcards are text", []string{"a*", "ab", "a>", "b.c>.d"}, nil, ""},
		{"one part", []string{"*"}, nil, ""},
		{"each length apart", []string{"a.*", "a.*.>"}, nil, ""},
	} {
		for _, archival := range []bool{false, true} {
			name := tt.name
			if archival {
				name += ", archival"
			}
			t.Run(name, func(t *testing.T) {
				cfg := guardTestConfig()
				cfg.Streams["W"] = boundedStreamConfig(tt.subjects...)
				if archival {
					cfg.ArchivalStreams = ArchivalStreams{"W": {Owner: "ops", Reason: "permanent record"}}
				}

				err := cfg.Validate()

				if tt.want == nil {
					require.NoError(t, err)
					return
				}
				require.Error(t, err)
				assert.Equal(t, tt.want, refusalLines(err))
				assertRemedies(t, err, tt.remedy)
			})
		}
	}
}

// TestConfigValidate_RefusesOverlappingStreams: the server gives a subject to one stream only, so two
// declarations for one message cannot both be created, the framework's own streams included.
func TestConfigValidate_RefusesOverlappingStreams(t *testing.T) {
	const logs = `- stream "LOGS" `
	for _, tt := range []struct {
		name    string
		streams StreamConfigs
		want    []string // nil when accepted
	}{
		{"two entries", StreamConfigs{"V": boundedStreamConfig("w.>"), "W": boundedStreamConfig("x", "w.a")},
			[]string{`- stream "W" (declared by config.streams["W"]): subject "w.a" overlaps "w.>" of stream "V" (declared by config.streams["V"])`}},
		{"two entries sent as the same text", StreamConfigs{"V": boundedStreamConfig("w.\xc3"), "W": boundedStreamConfig("w.\xe6")},
			[]string{`- stream "W" (declared by config.streams["W"]): subject "w.\xe6" overlaps "w.\xc3" of stream "V" (declared by config.streams["V"])`}},
		{"two entries apart", StreamConfigs{"V": boundedStreamConfig("w.b"), "W": boundedStreamConfig("w.a")}, nil},
		{"LOGS without an entry", StreamConfigs{"APPLOGS": boundedStreamConfig("logs.>")},
			[]string{logs + frameworkSource + `: subject "logs.>" overlaps "logs.>" of stream "APPLOGS" (declared by config.streams["APPLOGS"])`}},
		{"LOGS entry without subjects", StreamConfigs{"APPLOGS": boundedStreamConfig("logs.>"), "LOGS": boundedStreamConfig()},
			[]string{logs + `(declared by config.streams["LOGS"]): subject "logs.>" overlaps "logs.>" of stream "APPLOGS" (declared by config.streams["APPLOGS"])`}},
		{"LOGS moved away", StreamConfigs{"APPLOGS": boundedStreamConfig("logs.>"), "LOGS": boundedStreamConfig("LOGS")}, nil},
		{"the fixed stream", StreamConfigs{"ADVISORIES": boundedStreamConfig("$JS.EVENT.ADVISORY.>")},
			[]string{`- stream "MAX_DELIVERY_EVENTS" ` + frameworkSource +
				`: subject "$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES.>" overlaps "$JS.EVENT.ADVISORY.>" of stream "ADVISORIES" (declared by config.streams["ADVISORIES"])`}},
		{"another advisory", StreamConfigs{"ADVISORIES": boundedStreamConfig("$JS.EVENT.ADVISORY.STREAM.>")}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams = tt.streams

			err := cfg.Validate()

			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, tt.want, refusalLines(err))
			assertRemedies(t, err, streamsRemedy)
		})
	}

	for _, subject := range []string{">", "*.b"} {
		t.Run(subject+" reaches framework streams", func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["ALL"] = boundedStreamConfig(subject)

			err := cfg.Validate()

			require.Error(t, err)
			assert.Contains(t, refusalLines(err),
				logs+frameworkSource+`: subject "logs.>" overlaps "`+subject+`" of stream "ALL" (declared by config.streams["ALL"])`)
			assertRemedies(t, err, streamsRemedy)
		})
	}

	t.Run("an archival stream declared by an output port", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.Streams["V"] = boundedStreamConfig("w.>")
		cfg.ArchivalStreams = ArchivalStreams{"W": {Owner: "ops", Reason: "permanent record"}}
		cfg.Components["worker"] = subjectsComponent(t, "outputs", "W", "w.a")

		err := cfg.Validate()

		require.Error(t, err)
		assert.Equal(t, []string{`- stream "W" (declared by component "worker" port "port"): subject "w.a" overlaps "w.>" ` +
			`of stream "V" (declared by config.streams["V"])`}, refusalLines(err))
	})
}

// TestConfigValidate_ListsEverySubjectFault: one error lists every subject fault in stream name order, after
// the unknown values and before a port's mismatch or a missing bound, which can follow from the same mistake.
func TestConfigValidate_ListsEverySubjectFault(t *testing.T) {
	cfg := guardTestConfig()
	cfg.Streams["A"] = boundedStreamConfig("a..b", "a.x", "a.x")
	cfg.Streams["V"] = boundedStreamConfig("w.>")
	cfg.Streams["W"] = StreamConfig{Subjects: []string{"w.a"}} // no bounds either
	cfg.Components["worker"] = subjectsComponent(t, "outputs", "V", "elsewhere")

	err := cfg.Validate()

	require.Error(t, err)
	assert.Equal(t, []string{
		`- stream "A" (declared by config.streams["A"]): subject "a..b" is malformed`,
		`- stream "A" (declared by config.streams["A"]): subject "a.x" is listed more than once`,
		`- stream "W" (declared by config.streams["W"]): subject "w.a" overlaps "w.>" ` +
			`of stream "V" (declared by config.streams["V"]; component "worker" port "port")`,
	}, refusalLines(err))
	assertRemedies(t, err, malformedRemedy, listRemedy, streamsRemedy)
	assert.NotErrorIs(t, err, ErrStreamBoundsUndeclared)

	unknown := boundedStreamConfig("w.a")
	unknown.Storage = "tape"
	cfg.Streams["W"] = unknown
	err = cfg.Validate()
	require.Error(t, err)
	assert.Equal(t, []string{`- stream "W" (declared by config.streams["W"]): storage "tape", want one of file, memory`}, refusalLines(err))
}

// TestEnsureStreams_UnusableSubjectsFailBeforeAnyJetStreamCall: boot refuses the whole configuration before
// NATS is touched, so no stream is created beside the refused one.
func TestEnsureStreams_UnusableSubjectsFailBeforeAnyJetStreamCall(t *testing.T) {
	for name, streams := range map[string]StreamConfigs{
		"malformed":                {"W": boundedStreamConfig("a..b")},
		"one list":                 {"W": boundedStreamConfig("w.a.>", "w.>")},
		"two streams":              {"V": boundedStreamConfig("w.>"), "W": boundedStreamConfig("w.a")},
		"same text in one list":    {"W": boundedStreamConfig("w.\xc3", "w.\xe6")},
		"same text in two streams": {"V": boundedStreamConfig("w.\xc3"), "W": boundedStreamConfig("w.\xe6")},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams = streams

			err := guardTestManager().EnsureStreams(context.Background(), cfg)

			require.Error(t, err)
			assert.True(t, errs.IsFatal(err), "a configuration error is not retryable: %v", err)
			assert.Len(t, refusalLines(err), 1)
			assert.NotContains(t, err.Error(), jetStreamReached)
		})
	}
}

// TestStreamSubjectGrammarMatchesTheServer compares the check with the server's own functions, on every
// subject of up to three parts from a fixed set and every pair of the valid ones.
func TestStreamSubjectGrammarMatchesTheServer(t *testing.T) {
	parts := []string{"a", "b", "*", ">", "a*", "a>", "", " "}
	subjects, longest := []string{}, []string{""}
	for range 3 {
		var next []string
		for _, prefix := range longest {
			for _, part := range parts {
				next = append(next, prefix+part)
			}
		}
		subjects = append(subjects, next...)
		longest = longest[:0]
		for _, subject := range next {
			longest = append(longest, subject+".")
		}
	}
	require.Len(t, subjects, 8+8*8+8*8*8)

	var valid []string
	for _, subject := range subjects {
		want := server.IsValidSubject(subject)
		if got := validStreamSubject(subject); got != want {
			t.Errorf("validStreamSubject(%q) = %v, the server says %v", subject, got, want)
		}
		if want {
			valid = append(valid, subject)
		}
	}
	require.NotEmpty(t, valid)
	for _, a := range valid {
		for _, b := range valid {
			if got, want := streamSubjectsOverlap(a, b), server.SubjectsCollide(a, b); got != want {
				t.Errorf("streamSubjectsOverlap(%q, %q) = %v, the server says %v", a, b, got, want)
			}
		}
	}
}
