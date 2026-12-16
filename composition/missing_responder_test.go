package composition_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	"github.com/c360studio/semengine/config"
	graphembedding "github.com/c360studio/semengine/processor/graph-embedding"
	graphindexspatial "github.com/c360studio/semengine/processor/graph-index-spatial"
	graphindextemporal "github.com/c360studio/semengine/processor/graph-index-temporal"
	graphquery "github.com/c360studio/semengine/processor/graph-query"
	"github.com/c360studio/semengine/types"
)

// enableKeys pairs each graph-query enable key with the factory that answers what it turns on,
// written out here rather than read from the code under test.
var enableKeys = []struct{ key, factory string }{
	{"embedding_enabled", "graph-embedding"},
	{"spatial_enabled", "graph-index-spatial"},
	{"temporal_enabled", "graph-index-temporal"},
}

// graphQueryRegistry holds the real factories of graph-query and the three components its keys name.
func graphQueryRegistry(t *testing.T) *component.Registry {
	t.Helper()
	registry := component.NewRegistry()
	for _, register := range []func(*component.Registry) error{
		graphquery.Register, graphembedding.Register, graphindexspatial.Register, graphindextemporal.Register,
	} {
		if err := register(registry); err != nil {
			t.Fatalf("register: %v", err)
		}
	}
	return registry
}

func processorWith(factory, rawConfig string) types.ComponentConfig {
	cfg := instance(factory, types.ComponentTypeProcessor)
	cfg.Config = json.RawMessage(rawConfig)
	return cfg
}

func missingResponderMessage(instanceName, key, factory string) string {
	return fmt.Sprintf(`instance %q of factory "graph-query" sets %q to true, but this composition has no instance of `+
		`factory %q, which answers the requests that key turns on`, instanceName, key, factory)
}

// missingResponderMessages returns the messages of result's missing_responder findings, which must
// all be warnings on instanceName, name no port and suggest something.
func missingResponderMessages(t *testing.T, result composition.Result, instanceName string) []string {
	t.Helper()
	if leaked := findingsOfType(result.Errors, composition.TypeMissingResponder); len(leaked) != 0 {
		t.Errorf("reported as an error: %+v", leaked)
	}
	var messages []string
	for _, finding := range findingsOfType(result.Warnings, composition.TypeMissingResponder) {
		if finding.Component != instanceName || finding.Port != "" || len(finding.Suggestions) == 0 ||
			finding.Severity != composition.SeverityWarning {
			t.Errorf("finding %+v; want a warning on %q with no port and at least one suggestion", finding, instanceName)
		}
		messages = append(messages, finding.Message)
	}
	return messages
}

// TestValidateReportsMissingResponder runs every combination of graph-query's three enable keys beside
// every combination of the three components they name: 64 compositions of the real factories. Each key
// that is true while its component is absent gives one warning; nothing else does.
//
// spec: composition-validation / A graph-query key with no responder is a warning finding
func TestValidateReportsMissingResponder(t *testing.T) {
	registry := graphQueryRegistry(t)
	for keys := range 8 {
		for present := range 8 {
			t.Run(fmt.Sprintf("keys %03b present %03b", keys, present), func(t *testing.T) {
				settings := map[string]bool{}
				components := config.ComponentConfigs{}
				var want []string
				for bit, pair := range enableKeys {
					on, here := keys&(1<<bit) != 0, present&(1<<bit) != 0
					settings[pair.key] = on
					if here {
						components[pair.factory] = instance(pair.factory, types.ComponentTypeProcessor)
					}
					if on && !here {
						want = append(want, missingResponderMessage("gq", pair.key, pair.factory))
					}
				}
				raw, err := json.Marshal(settings)
				if err != nil {
					t.Fatal(err)
				}
				components["gq"] = processorWith("graph-query", string(raw))

				result := validateRoundTrip(t, registry, compositionOf(components))
				if len(result.Errors) != 0 {
					t.Fatalf("errors = %+v; want none, or the case proves nothing about boot", result.Errors)
				}
				if got := missingResponderMessages(t, result, "gq"); !slices.Equal(got, want) {
					t.Errorf("missing_responder messages:\n got %q\nwant %q", got, want)
				}
			})
		}
	}
}

// TestValidateMissingResponderEdges: what counts as a key that is on, and as a responder that is there.
//
// spec: composition-validation / A graph-query key with no responder is a warning finding
func TestValidateMissingResponderEdges(t *testing.T) {
	registry := graphQueryRegistry(t)
	disabled := instance("graph-index-spatial", types.ComponentTypeProcessor)
	disabled.Enabled = false
	spatialOn := processorWith("graph-query", `{"spatial_enabled": true}`)
	spatialMissing := []string{missingResponderMessage("gq", "spatial_enabled", "graph-index-spatial")}

	for _, tc := range []struct {
		name       string
		components config.ComponentConfigs
		want       []string
		wantError  string // the one error-severity type expected, if any
	}{
		{name: "keys left out", components: config.ComponentConfigs{"gq": processorWith("graph-query", `{}`)}},
		{name: "no configuration", components: config.ComponentConfigs{"gq": processorWith("graph-query", ``)}},
		{name: "keys null", components: config.ComponentConfigs{"gq": processorWith("graph-query",
			`{"embedding_enabled": null, "spatial_enabled": null, "temporal_enabled": null}`)}},
		{name: "responder disabled", want: spatialMissing,
			components: config.ComponentConfigs{"gq": spatialOn, "graph-index-spatial": disabled}},
		{name: "responder refused", want: spatialMissing, wantError: composition.TypePortDeclarationError,
			components: config.ComponentConfigs{
				"gq": spatialOn, "graph-index-spatial": processorWith("graph-index-spatial", `{"no_such_key": 1}`),
			}},
		{name: "responder renamed", components: config.ComponentConfigs{
			"gq": spatialOn, "places": instance("graph-index-spatial", types.ComponentTypeProcessor),
		}},
		{name: "another factory under the responder's name", want: spatialMissing, components: config.ComponentConfigs{
			"gq": spatialOn, "graph-index-spatial": instance("graph-index-temporal", types.ComponentTypeProcessor),
		}},
		{name: "graph-query disabled", components: config.ComponentConfigs{
			"gq": {Name: "graph-query", Type: types.ComponentTypeProcessor, Config: spatialOn.Config},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := validateRoundTrip(t, registry, compositionOf(tc.components))
			var wantErrors []string
			if tc.wantError != "" {
				wantErrors = []string{tc.wantError}
			}
			if got := typesOf(result.Errors); !slices.Equal(got, wantErrors) {
				t.Errorf("error types = %q; want %q", got, wantErrors)
			}
			if got := missingResponderMessages(t, result, "gq"); !slices.Equal(got, tc.want) {
				t.Errorf("missing_responder messages:\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// TestEveryGraphQueryEnableKeyIsChecked sets each key of graph-query's registered schema that ends in
// _enabled true alone, with no responder. composition spells the key names itself, so a key renamed or
// added in graph-query and not there draws no warning and fails here.
//
// spec: composition-validation / A graph-query key with no responder is a warning finding
func TestEveryGraphQueryEnableKeyIsChecked(t *testing.T) {
	registry := graphQueryRegistry(t)
	checked := 0
	for key := range registry.ListFactories()["graph-query"].Schema.Properties {
		if !strings.HasSuffix(key, "_enabled") {
			continue
		}
		checked++
		result := validateRoundTrip(t, registry, compositionOf(config.ComponentConfigs{
			"gq": processorWith("graph-query", fmt.Sprintf(`{%q: true}`, key)),
		}))
		got := missingResponderMessages(t, result, "gq")
		if len(got) != 1 || !strings.Contains(got[0], fmt.Sprintf("%q", key)) {
			t.Errorf("%s true alone: missing_responder messages = %q; want one naming it", key, got)
		}
	}
	if checked < len(enableKeys) {
		t.Errorf("checked %d keys of the schema; want at least %d", checked, len(enableKeys))
	}
}

// TestAnalyzeConfiguredAddsOnlyMissingResponder: the result is Analyze's with the warnings added, and its
// order and status come from all of them. The first composition has no other finding, so its status
// shows the added warning; the second has an orphaned port, which sorts after it.
//
// spec: composition-validation / Configured analysis adds the findings that need a setting
func TestAnalyzeConfiguredAddsOnlyMissingResponder(t *testing.T) {
	caller := declaredInstance{name: "caller", factory: "caller", outputs: []component.PortDefinition{
		{Name: "out", Required: true, Config: component.NATSRequestPort{Subject: "graph.query.entity"}},
	}}
	query := responding("gq", "graph-query", "graph.query.entity")
	settings := config.ComponentConfigs{"gq": processorWith("graph-query", `{"temporal_enabled": true}`)}

	for _, tc := range []struct {
		name         string
		instances    []declaredInstance
		plainStatus  string
		wantWarnings []string
	}{
		{"no other finding", []declaredInstance{caller, query}, composition.StatusValid,
			[]string{composition.TypeMissingResponder}},
		{"beside an orphaned port",
			[]declaredInstance{caller, query, responding("lone", "consumer", "consumer.verb"), {name: "tied", factory: "tied",
				inputs:  []component.PortDefinition{natsIn("in", "tied.raw", false, nil)},
				outputs: []component.PortDefinition{natsOut("out", "tied.raw", nil)}}},
			composition.StatusWarnings, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			declarations := declareInstances(t, tc.instances)
			plain := composition.Analyze(declarations, nil)
			if plain.Status != tc.plainStatus {
				t.Fatalf("Analyze status = %q (%+v); want %q, or the case proves nothing", plain.Status, plain.Warnings, tc.plainStatus)
			}
			if got := findingsOfType(plain.Warnings, composition.TypeMissingResponder); len(got) != 0 {
				t.Errorf("Analyze, which is given no settings, reported %+v", got)
			}

			configured := composition.AnalyzeConfigured(declarations, nil, settings)
			want := []string{missingResponderMessage("gq", "temporal_enabled", "graph-index-temporal")}
			if got := missingResponderMessages(t, *configured, "gq"); !slices.Equal(got, want) {
				t.Errorf("missing_responder messages:\n got %q\nwant %q", got, want)
			}
			if configured.Status != composition.StatusWarnings {
				t.Errorf("status = %q; want %q", configured.Status, composition.StatusWarnings)
			}
			var order []string
			var rest []composition.Finding
			for _, finding := range configured.Warnings {
				order = append(order, finding.Type)
				if finding.Type != composition.TypeMissingResponder {
					rest = append(rest, finding)
				}
			}
			if !slices.IsSorted(order) {
				t.Errorf("warnings are not in type order: %q", order)
			}
			if tc.wantWarnings != nil && !slices.Equal(order, tc.wantWarnings) {
				t.Errorf("warning types = %q; want %q", order, tc.wantWarnings)
			}
			if len(rest) != len(plain.Warnings) || (len(rest) > 0 && !reflect.DeepEqual(rest, plain.Warnings)) ||
				!reflect.DeepEqual(configured.Errors, plain.Errors) || !reflect.DeepEqual(configured.Graph, plain.Graph) {
				t.Errorf("the rest of the result differs from Analyze's:\n got %+v\nwant %+v", configured, plain)
			}
		})
	}
}

// TestAnalyzeConfiguredWhenTheGraphCannotBeBuilt: the check needs no graph, so a composition whose graph
// fails to build still carries the warning, under the error's status.
//
// spec: composition-validation / Configured analysis adds the findings that need a setting
func TestAnalyzeConfiguredWhenTheGraphCannotBeBuilt(t *testing.T) {
	writer := func(name string) declaredInstance {
		return declaredInstance{name: name, factory: "writer", outputs: []component.PortDefinition{
			{Name: "idx", Config: component.KVWritePort{Bucket: "SHARED"}},
		}}
	}
	declarations := declareInstances(t, []declaredInstance{
		responding("gq", "graph-query", "graph.query.*"), writer("w1"), writer("w2"),
	})
	result := composition.AnalyzeConfigured(declarations, nil, config.ComponentConfigs{
		"gq": processorWith("graph-query", `{"embedding_enabled": true}`),
	})
	if got := typesOf(result.Errors); !slices.Equal(got, []string{composition.TypeConnectionPatternError}) {
		t.Fatalf("error types = %q; the graph built, so this case proves nothing", got)
	}
	want := []string{missingResponderMessage("gq", "embedding_enabled", "graph-embedding")}
	if got := missingResponderMessages(t, *result, "gq"); !slices.Equal(got, want) {
		t.Errorf("missing_responder messages:\n got %q\nwant %q", got, want)
	}
	if result.Status != composition.StatusErrors {
		t.Errorf("status = %q; want %q", result.Status, composition.StatusErrors)
	}
}
