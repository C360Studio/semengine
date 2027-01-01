package cli_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	"github.com/c360studio/semengine/composition/cli"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/types"
)

// testFactory is one factory the tests register: a port declarer and a
// factory that refuses to construct, since no verb may construct anything.
type testFactory struct {
	name    string
	typ     types.ComponentType
	inputs  []component.PortDefinition
	outputs []component.PortDefinition
	refuse  bool // the declarer refuses every configuration, `{}` included
}

func natsPort(name, subject string) component.PortDefinition {
	return component.PortDefinition{Name: name, Required: true, Config: component.NATSPort{Subject: subject}}
}

// testFactories is the registry every test uses: a three-stage pipeline
// (src -> relay -> sink) and one factory whose ports need configuration.
var testFactories = []testFactory{
	{name: "src", typ: types.ComponentTypeInput, outputs: []component.PortDefinition{natsPort("out", "data.raw")}},
	{
		name: "relay", typ: types.ComponentTypeProcessor,
		inputs:  []component.PortDefinition{natsPort("in", "data.raw")},
		outputs: []component.PortDefinition{natsPort("out", "data.clean")},
	},
	{name: "sink", typ: types.ComponentTypeOutput, inputs: []component.PortDefinition{natsPort("in", "data.clean")}},
	{name: "needs-config", typ: types.ComponentTypeProcessor, refuse: true},
}

func testRegistry(t *testing.T) *component.Registry {
	t.Helper()
	registry := component.NewRegistry()
	for _, f := range testFactories {
		err := registry.Register(component.Registration{
			Name: f.name, Type: f.typ, Protocol: "test", Domain: "test", Version: "0.0.1",
			Description: "test factory " + f.name,
			Schema:      component.ConfigSchema{Properties: map[string]component.PropertySchema{"knob": {Type: "string"}}},
			Factory: func(json.RawMessage, component.Dependencies) (component.Discoverable, error) {
				return nil, errors.New("the composition verbs must not construct " + f.name)
			},
			Ports: func(json.RawMessage, string) (component.PortConfig, error) {
				if f.refuse {
					return component.PortConfig{}, errors.New("ports need a subject")
				}
				return component.PortConfig{Inputs: f.inputs, Outputs: f.outputs}, nil
			},
		})
		if err != nil {
			t.Fatalf("register %s: %v", f.name, err)
		}
	}
	return registry
}

func writeConfig(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const configWithError = `{
  "version": "1.0.0",
  "platform": {"org": "cli", "id": "test", "environment": "test"},
  "components": {
    "ghost": {"type": "processor", "name": "no-such-factory", "enabled": true, "config": {}}
  }
}`

// A source alone has no peer: it is reported as disconnected, a warning.
const configWithWarnings = `{
  "version": "1.0.0",
  "platform": {"org": "cli", "id": "test", "environment": "test"},
  "components": {
    "source": {"type": "input", "name": "src", "enabled": true, "config": {}}
  }
}`

const configWithEdges = `{
  "version": "1.0.0",
  "platform": {"org": "cli", "id": "test", "environment": "test"},
  "components": {
    "source": {"type": "input", "name": "src", "enabled": true, "config": {}},
    "clean": {"type": "processor", "name": "relay", "enabled": true, "config": {}},
    "store": {"type": "output", "name": "sink", "enabled": true, "config": {}}
  }
}`

func TestCLIValidateExitsNonZeroOnErrorFindings(t *testing.T) {
	registry := testRegistry(t)

	var stdout, stderr bytes.Buffer
	code := cli.Main([]string{"validate", writeConfig(t, "errors.json", configWithError)}, registry, &stdout, &stderr)
	if code != cli.ExitFindings {
		t.Fatalf("validate exited %d for a configuration with an error finding, want %d; stdout=%s stderr=%s",
			code, cli.ExitFindings, stdout.String(), stderr.String())
	}
	var result composition.Result
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("validate output is not a composition.Result: %v\n%s", err, stdout.String())
	}
	if result.Status != composition.StatusErrors || len(result.Errors) == 0 {
		t.Fatalf("validate printed status %q with %d errors", result.Status, len(result.Errors))
	}
	if result.Errors[0].Type != composition.TypeUnknownComponent || result.Errors[0].Component != "ghost" {
		t.Fatalf("printed finding %+v, want unknown_component on ghost", result.Errors[0])
	}

	stdout.Reset()
	stderr.Reset()
	code = cli.Main([]string{"validate", writeConfig(t, "warnings.json", configWithWarnings)}, registry, &stdout, &stderr)
	if code != cli.ExitOK {
		t.Fatalf("validate exited %d for a warnings-only configuration; stdout=%s stderr=%s",
			code, stdout.String(), stderr.String())
	}
	result = composition.Result{}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("validate output is not a composition.Result: %v\n%s", err, stdout.String())
	}
	if result.Status != composition.StatusWarnings || len(result.Warnings) == 0 || len(result.Errors) != 0 {
		t.Fatalf("validate printed status %q errors=%d warnings=%d, want warnings only",
			result.Status, len(result.Errors), len(result.Warnings))
	}
}

func TestCLICatalogPrintsEveryRegisteredFactory(t *testing.T) {
	registry := testRegistry(t)
	var stdout, stderr bytes.Buffer
	if code := cli.Main([]string{"catalog"}, registry, &stdout, &stderr); code != cli.ExitOK {
		t.Fatalf("catalog exited %d: %s", code, stderr.String())
	}
	var entries []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &entries); err != nil {
		t.Fatalf("catalog output is not a JSON array: %v\n%s", err, stdout.String())
	}
	var got, want []string
	for _, f := range testFactories {
		want = append(want, f.name)
	}
	for _, entry := range entries {
		id, _ := entry["id"].(string)
		got = append(got, id)
		if _, ok := entry["schema"]; !ok {
			t.Errorf("entry %s lacks schema", id)
		}
		_, hasDefaults := entry["default_ports"]
		requires, _ := entry["ports_require_config"].(bool)
		if hasDefaults == requires {
			t.Errorf("entry %s: default_ports=%v ports_require_config=%v, want exactly one", id, hasDefaults, requires)
		}
		if wantRequires := id == "needs-config"; requires != wantRequires {
			t.Errorf("entry %s: ports_require_config=%v, want %v", id, requires, wantRequires)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("catalog printed %v, want the registered factories %v", got, want)
	}
}

func TestCLIGraphMermaidRendersEveryEdge(t *testing.T) {
	registry := testRegistry(t)
	path := writeConfig(t, "edges.json", configWithEdges)
	cfg, err := config.NewLoader().LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := composition.Validate(registry, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(expected.Graph.Edges) < 2 {
		t.Fatalf("fixture derives %d edges, want at least 2: %+v", len(expected.Graph.Edges), expected)
	}

	var stdout, stderr bytes.Buffer
	if code := cli.Main([]string{"graph", path, "--mermaid"}, registry, &stdout, &stderr); code != cli.ExitOK {
		t.Fatalf("graph --mermaid exited %d: %s", code, stderr.String())
	}
	rendered := stdout.String()
	if got := strings.Count(rendered, "-->"); got != len(expected.Graph.Edges) {
		t.Fatalf("Mermaid renders %d edges, validation derived %d:\n%s", got, len(expected.Graph.Edges), rendered)
	}
	for _, node := range expected.Graph.Nodes {
		if !strings.Contains(rendered, node.Instance) {
			t.Errorf("Mermaid output lacks node %s:\n%s", node.Instance, rendered)
		}
	}

	stdout.Reset()
	if code := cli.Main([]string{"graph", path}, registry, &stdout, &stderr); code != cli.ExitOK {
		t.Fatalf("graph exited %d: %s", code, stderr.String())
	}
	var graph composition.Graph
	if err := json.Unmarshal(stdout.Bytes(), &graph); err != nil {
		t.Fatalf("graph output is not a composition.Graph: %v\n%s", err, stdout.String())
	}
	if len(graph.Edges) != len(expected.Graph.Edges) || len(graph.Nodes) != len(expected.Graph.Nodes) {
		t.Fatalf("graph JSON has %d nodes/%d edges, validation derived %d/%d",
			len(graph.Nodes), len(graph.Edges), len(expected.Graph.Nodes), len(expected.Graph.Edges))
	}
}

// prefixWriter accepts its first n bytes, then refuses every write, as a
// redirected output does when it runs out of room part way through.
type prefixWriter struct {
	n       int
	written bytes.Buffer
}

func (w *prefixWriter) Write(p []byte) (int, error) {
	room := w.n - w.written.Len()
	if room <= 0 {
		return 0, errors.New("no space left")
	}
	if len(p) <= room {
		return w.written.Write(p)
	}
	w.written.Write(p[:room])
	return room, errors.New("no space left")
}

func TestCLIExitCodes(t *testing.T) {
	registry := testRegistry(t)
	errPath := writeConfig(t, "errors.json", configWithError)
	okPath := writeConfig(t, "edges.json", configWithEdges)
	malformed := writeConfig(t, "malformed.json", "{not json")
	undeclared := writeConfig(t, "undeclared.json", `{"platform":{"org":"acme","id":"p1"},"tier":"edge"}`)
	missing := filepath.Join(t.TempDir(), "missing.json")

	const usage = "composition verbs:"
	const load = "composition: load "

	// Failures before any output: exit 2, a diagnostic, nothing on stdout.
	before := []struct {
		name     string
		args     []string
		registry *component.Registry
		stderr   string
	}{
		{"no verb", nil, registry, usage},
		{"unknown verb", []string{"serve"}, registry, usage},
		{"validate without a path", []string{"validate"}, registry, usage},
		{"validate with two paths", []string{"validate", okPath, okPath}, registry, usage},
		{"validate a missing file", []string{"validate", missing}, registry, load},
		{"validate a malformed file", []string{"validate", malformed}, registry, load},
		{"validate a file with an undeclared key", []string{"validate", undeclared}, registry,
			load + undeclared + ": failed to load " + undeclared + ": config keys not declared: tier."},
		{"validate with --mermaid", []string{"validate", "--mermaid", okPath}, registry, usage},
		{"graph without a path", []string{"graph", "--mermaid"}, registry, usage},
		{"graph with an unknown word", []string{"graph", okPath, "--dot"}, registry, usage},
		{"graph a missing file", []string{"graph", missing}, registry, load},
		{"nil registry", []string{"catalog"}, nil, "composition: no component registry"},
	}
	for _, tc := range before {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := cli.Main(tc.args, tc.registry, &stdout, &stderr)
			if code != cli.ExitUsage {
				t.Errorf("exit %d, want %d", code, cli.ExitUsage)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want nothing", stdout.String())
			}
			if !strings.HasPrefix(stderr.String(), tc.stderr) {
				t.Errorf("stderr = %q, want it to start %q", stderr.String(), tc.stderr)
			}
		})
	}

	// Output failures: exit 2 and a diagnostic; stdout may hold a prefix.
	output := []struct {
		name   string
		args   []string
		stderr string
	}{
		{"catalog", []string{"catalog"}, "composition: encode output: "},
		{"validate with an error finding", []string{"validate", errPath}, "composition: encode output: "},
		{"graph", []string{"graph", okPath}, "composition: encode output: "},
		{"graph --mermaid", []string{"graph", "--mermaid", okPath}, "composition: write output: "},
	}
	for _, tc := range output {
		for _, n := range []int{0, 8} {
			t.Run(fmt.Sprintf("%s accepting %d bytes", tc.name, n), func(t *testing.T) {
				stdout := &prefixWriter{n: n}
				var stderr bytes.Buffer
				code := cli.Main(tc.args, registry, stdout, &stderr)
				if code != cli.ExitUsage {
					t.Errorf("accepting %d bytes: exit %d, want %d", n, code, cli.ExitUsage)
				}
				if !strings.HasPrefix(stderr.String(), tc.stderr) {
					t.Errorf("accepting %d bytes: stderr = %q, want it to start %q", n, stderr.String(), tc.stderr)
				}
				// Every output is longer than n, so the writer took exactly its prefix.
				if stdout.written.Len() != n {
					t.Errorf("accepting %d bytes: %d written", n, stdout.written.Len())
				}
			})
		}
	}

	// Lenient edges that succeed.
	succeed := []struct {
		name string
		args []string
	}{
		{"graph of a configuration with an error finding", []string{"graph", errPath}},
		{"graph --mermaid of a configuration with an error finding", []string{"graph", "--mermaid", errPath}},
		{"catalog with a word after it", []string{"catalog", "extra"}},
	}
	for _, tc := range succeed {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := cli.Main(tc.args, registry, &stdout, &stderr); code != cli.ExitOK {
				t.Errorf("exit %d, want %d; stderr=%s", code, cli.ExitOK, stderr.String())
			}
			if stdout.Len() == 0 {
				t.Error("printed nothing")
			}
		})
	}
}

// Neither file the settings name exists, so a verb that opened one would fail.
func TestCLIAcceptsNATSSettingsWithOneReminder(t *testing.T) {
	registry := testRegistry(t)
	without := writeConfig(t, "without.json", configWithEdges)
	var document map[string]any
	if err := json.Unmarshal([]byte(configWithEdges), &document); err != nil {
		t.Fatal(err)
	}
	document["nats"] = map[string]any{"token_file": "/no/such.token", "tls": map[string]any{"ca_files": []string{"/no/ca.pem"}}}
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	with := writeConfig(t, "with.json", string(data))

	for _, args := range [][]string{{"validate"}, {"graph"}, {"graph", "--mermaid"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var wantOut, wantErr, stdout, stderr bytes.Buffer
			wantCode := cli.Main(append(slices.Clone(args), without), registry, &wantOut, &wantErr)
			code := cli.Main(append(slices.Clone(args), with), registry, &stdout, &stderr)
			if code != wantCode || stdout.String() != wantOut.String() {
				t.Errorf("exit %d and stdout %q, want those without the settings: %d and %q", code, stdout.String(), wantCode, wantOut.String())
			}
			if wantErr.Len() != 0 {
				t.Errorf("stderr without the settings = %q, want nothing", wantErr.String())
			}
			if strings.Count(stderr.String(), "natsclient.NewClient") != 1 || strings.Count(stderr.String(), "\n") != 1 {
				t.Errorf("stderr = %q, want one line that says to pass the options to natsclient.NewClient", stderr.String())
			}
		})
	}
}

func TestIsVerb(t *testing.T) {
	for word, want := range map[string]bool{
		"catalog": true, "validate": true, "graph": true,
		"Catalog": false, "--validate": false, "": false,
	} {
		if got := cli.IsVerb(word); got != want {
			t.Errorf("IsVerb(%q) = %v, want %v", word, got, want)
		}
	}
}
