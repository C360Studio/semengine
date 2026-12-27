package composition_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/types"
)

// TestUnknownStreamValueRefused: the offline check reports a stream retention the engine does not know,
// a max_age or duplicates that is not a duration, and a negative replicas, naming the stream and the value, and
// accepts the known spelling.
func TestUnknownStreamValueRefused(t *testing.T) {
	for _, tt := range []struct {
		name, retention, age string
		replicas             int
		duplicates           string
		want                 string
	}{
		{"work_queue", "work_queue", "1h", 0, "", `retention "work_queue"`},
		{"workqueue", "workqueue", "1h", 0, "", ""},
		{"age soon", "", "soon", 0, "", `max_age "soon"`},
		{"age 7d", "", "7d", 0, "", ""},
		{"replicas -2", "", "1h", -2, "", "replicas -2"},
		{"replicas 3", "", "1h", 3, "", ""},
		{"duplicates soon", "", "1h", 0, "soon", `duplicates "soon"`},
		{"duplicates 30m", "", "1h", 0, "30m", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := compositionOf(nil)
			cfg.Streams = config.StreamConfigs{"WORK": {
				Subjects: []string{"work.>"}, MaxAge: tt.age, MaxBytes: 1024, Discard: config.StreamDiscardNew,
				Retention: tt.retention, Replicas: tt.replicas, Duplicates: tt.duplicates,
			}}
			got := findingsOfType(validateRoundTrip(t, component.NewRegistry(), cfg).Errors, composition.TypeConfigInvalid)
			if tt.want == "" {
				if len(got) != 0 {
					t.Fatalf("config_invalid = %+v; want none", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("config_invalid = %+v; want one", got)
			}
			if !strings.Contains(got[0].Message, `"WORK"`) || !strings.Contains(got[0].Message, tt.want) {
				t.Fatalf("message = %q; want the stream and %s", got[0].Message, tt.want)
			}
		})
	}
}

// TestPortPolicyMismatchRefused: the offline check reports a port whose stream policy the streams entry
// does not carry, naming the stream, the component and the value, and accepts one the entry repeats.
func TestPortPolicyMismatchRefused(t *testing.T) {
	for retention, want := range map[string]int{"": 1, "workqueue": 0} {
		t.Run("entry retention "+retention, func(t *testing.T) {
			cfg := compositionOf(map[string]types.ComponentConfig{"worker": {
				Type: types.ComponentTypeProcessor, Name: "worker", Enabled: true,
				Config: json.RawMessage(`{"ports":{"outputs":[{"name":"out","config":{"kind":"jetstream",` +
					`"stream_name":"WORK","subjects":["work.>"],"retention":"workqueue"}}]}}`),
			}})
			cfg.Streams = config.StreamConfigs{"WORK": {
				Subjects: []string{"work.>"}, MaxAge: "1h", MaxBytes: 1024, Discard: config.StreamDiscardNew,
				Retention: retention,
			}}
			got := findingsOfType(validateRoundTrip(t, component.NewRegistry(), cfg).Errors, composition.TypeConfigInvalid)
			if len(got) != want {
				t.Fatalf("config_invalid = %+v; want %d", got, want)
			}
			if want == 0 {
				return
			}
			for _, name := range []string{`stream "WORK"`, `component "worker"`, `retention "workqueue"`} {
				if !strings.Contains(got[0].Message, name) {
					t.Errorf("message = %q; want it to name %s", got[0].Message, name)
				}
			}
		})
	}
}

// TestUncapturedPortSubjectRefused: the offline check reports a port whose subject its stream does not
// capture, naming the stream, the component and the subject, and accepts one it does.
func TestUncapturedPortSubjectRefused(t *testing.T) {
	for subject, want := range map[string]int{"work.b": 1, "work.a": 0} {
		t.Run(subject, func(t *testing.T) {
			cfg := compositionOf(map[string]types.ComponentConfig{"worker": {
				Type: types.ComponentTypeProcessor, Name: "worker", Enabled: true,
				Config: json.RawMessage(`{"ports":{"outputs":[{"name":"out","config":{"kind":"jetstream",` +
					`"stream_name":"WORK","subjects":["` + subject + `"]}}]}}`),
			}})
			cfg.Streams = config.StreamConfigs{"WORK": {
				Subjects: []string{"work.a"}, MaxAge: "1h", MaxBytes: 1024, Discard: config.StreamDiscardNew,
			}}
			got := findingsOfType(validateRoundTrip(t, component.NewRegistry(), cfg).Errors, composition.TypeConfigInvalid)
			if len(got) != want {
				t.Fatalf("config_invalid = %+v; want %d", got, want)
			}
			if want == 0 {
				return
			}
			for _, name := range []string{`stream "WORK"`, `component "worker"`, `subject "work.b"`} {
				if !strings.Contains(got[0].Message, name) {
					t.Errorf("message = %q; want it to name %s", got[0].Message, name)
				}
			}
		})
	}
}

// TestUnusableStreamSubjectsRefused: the offline check reports a subject list the server would refuse, in one
// finding naming the stream and the subject, and accepts one it stores. A wildcard inside a longer token is text to the
// server, so it is no config_invalid; the check's own subject grammar refuses it.
func TestUnusableStreamSubjectsRefused(t *testing.T) {
	for _, tt := range []struct {
		name     string
		subjects []string
		want     []string
		others   []string // the types of every other error
	}{
		{"malformed", []string{"work..a"}, []string{`stream "WORK"`, `"work..a"`}, []string{composition.TypeMalformedSubject}},
		{"overlap in the list", []string{"work.a.>", "work.>"}, []string{`stream "WORK"`, `"work.a.>"`, `"work.>"`}, nil},
		{"overlap with a framework stream", []string{"logs.>"}, []string{`stream "WORK"`, `stream "LOGS"`, `"logs.>"`}, nil},
		{"usable", []string{"work.a", "work.b"}, nil, nil},
		{"wildcard inside a token", []string{"work.a", "work.b*"}, nil, []string{composition.TypeMalformedSubject}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := compositionOf(nil)
			cfg.Streams = config.StreamConfigs{"WORK": {
				Subjects: tt.subjects, MaxAge: "1h", MaxBytes: 1024, Discard: config.StreamDiscardNew,
			}}
			errors := validateRoundTrip(t, component.NewRegistry(), cfg).Errors
			var others []string
			for _, finding := range errors {
				if finding.Type != composition.TypeConfigInvalid {
					others = append(others, finding.Type)
				}
			}
			if !slices.Equal(others, tt.others) {
				t.Errorf("other errors = %q; want %q (all errors %+v)", others, tt.others, errors)
			}
			got := findingsOfType(errors, composition.TypeConfigInvalid)
			if tt.want == nil {
				if len(got) != 0 {
					t.Fatalf("config_invalid = %+v; want none", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("config_invalid = %+v; want one", got)
			}
			for _, name := range tt.want {
				if !strings.Contains(got[0].Message, name) {
					t.Errorf("message = %q; want it to name %s", got[0].Message, name)
				}
			}
		})
	}
}

// TestArchivalAgeRefused: the offline check reports an archival stream whose max_age is not a duration,
// so it does not pass a configuration that boot refuses.
func TestArchivalAgeRefused(t *testing.T) {
	for age, want := range map[string]int{"106752d": 1, "7d": 0, "": 0} {
		t.Run("age "+age, func(t *testing.T) {
			cfg := compositionOf(nil)
			cfg.Streams = config.StreamConfigs{"WORK": {Subjects: []string{"work.>"}, MaxAge: age}}
			cfg.ArchivalStreams = config.ArchivalStreams{"WORK": {Owner: "ops", Reason: "permanent record"}}
			got := findingsOfType(validateRoundTrip(t, component.NewRegistry(), cfg).Errors, composition.TypeConfigInvalid)
			if len(got) != want {
				t.Fatalf("config_invalid = %+v; want %d", got, want)
			}
			if want == 1 && (!strings.Contains(got[0].Message, `"WORK"`) || !strings.Contains(got[0].Message, age)) {
				t.Fatalf("message = %q; want the stream and the value", got[0].Message)
			}
		})
	}
}

// TestArchivalFixedStreamRefused: the offline check reports an archival entry for the framework's fixed
// stream, and accepts one for a framework stream an operator may declare.
func TestArchivalFixedStreamRefused(t *testing.T) {
	for stream, want := range map[string]int{"MAX_DELIVERY_EVENTS": 1, "LOGS": 0} {
		t.Run(stream, func(t *testing.T) {
			cfg := compositionOf(nil)
			cfg.ArchivalStreams = config.ArchivalStreams{stream: {Owner: "ops", Reason: "permanent record"}}
			got := findingsOfType(validateRoundTrip(t, component.NewRegistry(), cfg).Errors, composition.TypeConfigInvalid)
			if len(got) != want {
				t.Fatalf("config_invalid = %+v; want %d", got, want)
			}
			if want == 1 && !strings.Contains(got[0].Message, `archival_streams["MAX_DELIVERY_EVENTS"]`) {
				t.Fatalf("message = %q; want it to name the entry", got[0].Message)
			}
		})
	}
}
