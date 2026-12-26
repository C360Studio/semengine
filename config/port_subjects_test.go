package config

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/types"
)

// subjectRemedy is the way out every subject mismatch offers, whichever declaration decides.
const subjectRemedy = "Correct the port subject, or change the stream's subjects if the stream is operator-configurable."

// subjectsComponent is policyComponent with the port's subjects and no policy field.
func subjectsComponent(t *testing.T, lane, stream string, subjects ...string) types.ComponentConfig {
	t.Helper()
	return policyComponent(t, lane, stream, map[string]any{"subjects": subjects})
}

// TestConfigValidate_RefusesUncapturedOutputSubjects: a publish outside the stream's subjects fails, so an
// output port is refused when its subjects reach outside the stream's, all of the stream's taken together.
func TestConfigValidate_RefusesUncapturedOutputSubjects(t *testing.T) {
	line := func(subject, captured string) string {
		return `- stream "WORK", component "worker" output port "port": subject "` + subject +
			`", but config.streams["WORK"] captures only ` + captured
	}
	for _, tt := range []struct {
		name  string
		entry []string
		port  []string
		want  []string
	}{
		{"equal", []string{"work.a"}, []string{"work.a"}, nil},
		{"covered by *", []string{"work.*"}, []string{"work.a"}, nil},
		{"covered by >", []string{"work.>"}, []string{"work.a", "work.*.b", "work.>"}, nil},
		{"each covered by another entry subject", []string{"a.>", "b.>"}, []string{"b.x", "a.x"}, nil},
		{"disjoint", []string{"work.a.>"}, []string{"work.b.>"}, []string{line("work.b.>", `"work.a.>"`)}},
		{"wider", []string{"work.a.>"}, []string{"work.>"}, []string{line("work.>", `"work.a.>"`)}},
		{"wider by one token", []string{"work.a", "work.b"}, []string{"work.*"}, []string{line("work.*", `"work.a", "work.b"`)}},
		{"longer", []string{"work.*"}, []string{"work.a.b"}, []string{line("work.a.b", `"work.*"`)}},
		{"one of two outside", []string{"work.a.>"}, []string{"work.a.x", "work.b.x"}, []string{line("work.b.x", `"work.a.>"`)}},
		{"two entry subjects cover every length", []string{"a.*", "a.*.>"}, []string{"a.>"}, nil},
		{"two entry subjects miss one length", []string{"a.*", "a.*.*.>"}, []string{"a.>"}, []string{line("a.>", `"a.*", "a.*.*.>"`)}},
		{"entry subjects with no tail", []string{"a.*", "a.*.*"}, []string{"a.>"}, []string{line("a.>", `"a.*", "a.*.*"`)}},
		{"everything, one length only", []string{"*"}, []string{">"}, []string{line(">", `"*"`)}},
		{"no entry subjects", nil, []string{"WORK", "work.a", ">"}, nil},
		{"malformed is another check's", []string{"work.>"}, []string{"work.a*", "other..x"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["WORK"] = boundedStreamConfig(tt.entry...)
			cfg.Components["worker"] = subjectsComponent(t, "outputs", "WORK", tt.port...)

			err := cfg.Validate()

			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, tt.want, refusalLines(err))
			assert.Contains(t, err.Error(), subjectRemedy)
			assert.NotContains(t, err.Error(), policyRemedy)
		})
	}

	t.Run("a disabled component is not read", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.Streams["WORK"] = boundedStreamConfig("work.a")
		worker := subjectsComponent(t, "outputs", "WORK", "work.b")
		worker.Enabled = false
		cfg.Components["worker"] = worker
		require.NoError(t, cfg.Validate())
	})
}

// enumeratedSubjects lists every subject of one to limit tokens over tokens and, with tail set, those that
// end in `>` as well.
func enumeratedSubjects(tokens []string, limit int, tail bool) []string {
	var all []string
	prefixes := []string{""}
	for range limit {
		var next []string
		for _, prefix := range prefixes {
			for _, token := range tokens {
				all = append(all, prefix+token)
				next = append(next, prefix+token+".")
			}
			if tail {
				all = append(all, prefix+">")
			}
		}
		prefixes = next
	}
	return all
}

// referenceMatch says whether a concrete subject matches a filter, by walking its tokens.
func referenceMatch(filter, subject string) bool {
	f, s := strings.Split(filter, "."), strings.Split(subject, ".")
	for i, token := range f {
		if i == len(s) {
			return false
		}
		if token == ">" {
			return true
		}
		if token != "*" && token != s[i] {
			return false
		}
	}
	return len(f) == len(s)
}

// TestOutputSubjectCoverMatchesEnumeration checks every declaration of one to three subjects against every
// output subject, each of up to three tokens over `a`, `*` and a final `>`. The reference lists the concrete
// subjects a port can publish and looks for one that no declared subject matches. Its second token, z, is in
// no declaration, so it stands for every token none spells; four tokens is one more than any declared subject.
func TestOutputSubjectCoverMatchesEnumeration(t *testing.T) {
	filters := enumeratedSubjects([]string{"a", "*"}, 3, true)
	concrete := enumeratedSubjects([]string{"a", "z"}, 4, false)
	require.Len(t, filters, 21)
	require.Len(t, concrete, 30)

	// Bit i of a filter's set is concrete[i].
	matched := make([]uint32, len(filters))
	for i, filter := range filters {
		for bit, subject := range concrete {
			if referenceMatch(filter, subject) {
				matched[i] |= 1 << bit
			}
		}
	}

	check := func(declared ...int) {
		var subjects []string
		var stored uint32
		for _, i := range declared {
			subjects = append(subjects, filters[i])
			stored |= matched[i]
		}
		for port, subject := range filters {
			want := matched[port]&^stored == 0
			if got := capturesAll(subjects, subject); got != want {
				t.Errorf("capturesAll(%q, %q) = %v, reference says %v", subjects, subject, got, want)
			}
		}
	}
	for i := range filters {
		check(i)
		for j := i + 1; j < len(filters); j++ {
			check(i, j)
			for k := j + 1; k < len(filters); k++ {
				check(i, j, k)
			}
		}
	}
}

// TestConfigValidate_RefusesUnreachableInputSubjects: a consumer outside its stream is accepted by the server
// and never gets a message, so such an input is refused. One wider than its stream gets all the stream holds.
func TestConfigValidate_RefusesUnreachableInputSubjects(t *testing.T) {
	for _, tt := range []struct {
		name  string
		entry []string
		port  []string
		want  []string
	}{
		{"covered", []string{"work.>"}, []string{"work.a"}, nil},
		{"wider", []string{"work.a.>"}, []string{"work.>"}, nil},
		{"partly shared", []string{"work.*.b"}, []string{"work.a.*"}, nil},
		{"disjoint", []string{"work.a.>"}, []string{"work.b.>"}, []string{`subject "work.b.>", but config.streams["WORK"] captures only "work.a.>"`}},
		{"one of two outside", []string{"work.a.>", "work.c"}, []string{"work.a.x", "work.b"},
			[]string{`subject "work.b", but config.streams["WORK"] captures only "work.a.>", "work.c"`}},
		{"no entry subjects", nil, []string{"WORK", "work.a", ">"}, nil},
		{"malformed is another check's", []string{"work.>"}, []string{"other..x"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["WORK"] = boundedStreamConfig(tt.entry...)
			cfg.Components["reader"] = subjectsComponent(t, "inputs", "WORK", tt.port...)

			err := cfg.Validate()

			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			var want []string
			for _, end := range tt.want {
				want = append(want, `- stream "WORK", component "reader" input port "port": `+end)
			}
			assert.Equal(t, want, refusalLines(err))
			assert.Contains(t, err.Error(), subjectRemedy)
		})
	}

	t.Run("a stream declared nowhere here is not compared", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.Components["reader"] = subjectsComponent(t, "inputs", "ELSEWHERE", "work.b")
		require.NoError(t, cfg.Validate())
	})

	t.Run("against an output of a component later in name order", func(t *testing.T) {
		cfg := guardTestConfig()
		cfg.ArchivalStreams = ArchivalStreams{"WORK": {Owner: "ops", Reason: "permanent record"}}
		cfg.Components["a-reader"] = subjectsComponent(t, "inputs", "WORK", "work.b")
		cfg.Components["b-writer"] = subjectsComponent(t, "outputs", "WORK", "work.a")

		err := cfg.Validate()

		require.Error(t, err)
		assert.Equal(t, []string{`- stream "WORK", component "a-reader" input port "port": ` +
			`subject "work.b", but component "b-writer" port "port" captures only "work.a"`}, refusalLines(err))
	})
}

// TestConfigValidate_PortSubjectsAgainstOtherDeclarations: subjects are compared with the declaration that
// decides the stream, whether it is the framework's, the operator's or the first output port's.
func TestConfigValidate_PortSubjectsAgainstOtherDeclarations(t *testing.T) {
	archival := ArchivalStreams{"WORK": {Owner: "ops", Reason: "permanent record"}}
	for _, tt := range []struct {
		name       string
		streams    StreamConfigs
		archival   ArchivalStreams
		components map[string]types.ComponentConfig
		want       []string
	}{
		{
			name:       "a framework stream's own declaration",
			components: map[string]types.ComponentConfig{"w": subjectsComponent(t, "outputs", "LOGS", "logs.x", "audit.x")},
			want: []string{`- stream "LOGS", component "w" output port "port": subject "audit.x", ` +
				`but framework constant (config/streams.go) captures only "logs.>"`},
		},
		{
			name:       "a framework stream the operator overrides",
			streams:    StreamConfigs{"LOGS": boundedStreamConfig("logs.>", "audit.>")},
			components: map[string]types.ComponentConfig{"w": subjectsComponent(t, "outputs", "LOGS", "logs.x", "audit.x")},
		},
		{
			name:       "a framework stream whose entry lists no subjects",
			streams:    StreamConfigs{"LOGS": boundedStreamConfig()},
			components: map[string]types.ComponentConfig{"w": subjectsComponent(t, "outputs", "LOGS", "logs.x", "LOGS")},
			want: []string{`- stream "LOGS", component "w" output port "port": subject "LOGS", ` +
				`but config.streams["LOGS"] captures only "logs.>"`},
		},
		{
			name:     "the first of two ports on an archival stream",
			archival: archival,
			components: map[string]types.ComponentConfig{
				"a": subjectsComponent(t, "outputs", "WORK", "work.a"),
				"b": subjectsComponent(t, "outputs", "WORK", "work.b"),
			},
			want: []string{`- stream "WORK", component "b" output port "port": subject "work.b", ` +
				`but component "a" port "port" captures only "work.a"`},
		},
		{
			name:     "two ports on an archival stream whose entry lists both",
			streams:  StreamConfigs{"WORK": {Subjects: []string{"work.a", "work.b"}}},
			archival: archival,
			components: map[string]types.ComponentConfig{
				"a": subjectsComponent(t, "outputs", "WORK", "work.a"),
				"b": subjectsComponent(t, "outputs", "WORK", "work.b"),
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
		})
	}
}

// TestConfigValidate_ListsPolicyAndSubjectMismatchesTogether: an operator sees everything wrong with a
// configuration's ports at once, with the way out for each kind.
func TestConfigValidate_ListsPolicyAndSubjectMismatchesTogether(t *testing.T) {
	cfg := guardTestConfig()
	cfg.Streams["WORK"] = boundedStreamConfig("work.a")
	cfg.Components["a"] = policyComponent(t, "outputs", "WORK", map[string]any{"subjects": []string{"work.b"}, "storage": "file"})
	cfg.Components["b"] = policyComponent(t, "outputs", "WORK", map[string]any{"subjects": []string{"work.c"}, "storage": "file"})

	err := cfg.Validate()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "a port does not match its stream's declaration:")
	assert.Equal(t, []string{
		`- stream "WORK", component "a" output port "port": storage "file", but config.streams["WORK"] has no storage`,
		`- stream "WORK", component "a" output port "port": subject "work.b", but config.streams["WORK"] captures only "work.a"`,
		`- stream "WORK", component "b" output port "port": storage "file", but config.streams["WORK"] has no storage`,
		`- stream "WORK", component "b" output port "port": subject "work.c", but config.streams["WORK"] captures only "work.a"`,
	}, refusalLines(err))
	assert.True(t, strings.HasSuffix(err.Error(), "\n\n"+policyRemedy+"\n"+subjectRemedy), "each way out once: %v", err)
}

// TestEnsureStreams_UncapturedSubjectFailsBeforeAnyJetStreamCall: boot refuses the whole configuration before
// NATS is touched, so no stream is created beside the refused one.
func TestEnsureStreams_UncapturedSubjectFailsBeforeAnyJetStreamCall(t *testing.T) {
	for _, lane := range []string{"outputs", "inputs"} {
		t.Run(lane, func(t *testing.T) {
			cfg := guardTestConfig()
			cfg.Streams["WORK"] = boundedStreamConfig("work.a")
			cfg.Components["worker"] = subjectsComponent(t, lane, "WORK", "work.b")

			err := guardTestManager().EnsureStreams(context.Background(), cfg)

			require.Error(t, err)
			assert.True(t, errs.IsFatal(err), "a configuration error is not retryable: %v", err)
			assert.Contains(t, err.Error(), subjectRemedy)
			assert.NotContains(t, err.Error(), jetStreamReached)
		})
	}
}

// TestStorageBucketOutputIsRefusedBeforeSubjectsAreCompared: an output port on a storage bucket's subject
// is refused for that, although its stream does not capture the subject and another component's port, read
// first, does not fit the stream either. Its advice is to choose another subject; adding the subject to the
// stream, which the subject comparison offers, would not help.
func TestStorageBucketOutputIsRefusedBeforeSubjectsAreCompared(t *testing.T) {
	cfg := guardTestConfig()
	cfg.Streams["WORK"] = boundedStreamConfig("work.a")
	cfg.Components["a"] = subjectsComponent(t, "outputs", "WORK", "work.b")
	cfg.Components["b"] = subjectsComponent(t, "outputs", "WORK", "$KV.ENTITY_STATES.a")

	for name, check := range map[string]func() error{
		"Validate":      cfg.Validate,
		"EnsureStreams": func() error { return guardTestManager().EnsureStreams(context.Background(), cfg) },
	} {
		t.Run(name, func(t *testing.T) {
			err := check()

			require.Error(t, err)
			assert.Contains(t, err.Error(), `component "b"`)
			assert.Contains(t, err.Error(), `an output port may not use subject "$KV.ENTITY_STATES.a"`)
			assert.Empty(t, refusalLines(err))
			assert.NotContains(t, err.Error(), subjectRemedy)
			assert.NotContains(t, err.Error(), jetStreamReached)
		})
	}
}
