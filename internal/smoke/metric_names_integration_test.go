//go:build integration

package smoke

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/graph/embedding"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/buffer"
	"github.com/c360studio/semengine/pkg/fusion"
	"github.com/c360studio/semengine/pkg/fusion/fusionnats"
	graphembedding "github.com/c360studio/semengine/processor/graph-embedding"
	"github.com/c360studio/semengine/processor/rule"
	"github.com/c360studio/semengine/service"
	"github.com/c360studio/semengine/storage/objectstore"
	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semengine/vocabulary"
)

// metricNamesFile lists every metric SemEngine publishes, one a line, sorted: its name, its type and its
// label names in alphabetical order, joined by commas. docs/contract.md links it: a changed line there is
// a change consumers must be told about.
const metricNamesFile = "testdata/metric_names.txt"

// builtInServices are the services service.RegisterAll registers. Its registry cannot be listed, so a
// service added there is added here, and to otherServices unless it is on by default.
var builtInServices = []string{"component-manager", "heartbeat", "log-forwarder", "max-delivery-observer",
	"message-logger", "metrics", "metrics-forwarder", "storage-observability"}

// The components and services stackConfig leaves out and no default turns on. With them, every
// component package and every built-in service runs. A new component package is added to
// componentFactories or registered in startEverything, or its names go unchecked.
const (
	otherServices = `
    "storage-observability": {"enabled": true, "config": {}},
    "heartbeat": {"enabled": true, "config": {}},
    "message-logger": {"enabled": true, "config": {}},
    "metrics-forwarder": {"enabled": true, "config": {}},
    "log-forwarder": {"enabled": true, "config": {}},`
	otherComponents = `
    "graph-embedding": {"type": "processor", "name": "graph-embedding", "enabled": true,
      "config": {"coalesce_ms": 100}},
    "objectstore": {"type": "storage", "name": "objectstore", "enabled": true,
      "config": {"bucket_name": "METRIC_NAMES", "ports": {}}},
    "rule": {"type": "processor", "name": "rule-processor", "enabled": true, "config": {
      "pack_id": "metric-names",
      "ports": {"inputs": [{"name": "entities", "config": {"kind": "kv-watch", "bucket": "ENTITY_STATES"}}]},
      "inline_rules": [{"id": "named", "type": "expression", "enabled": true,
        "entity": {"pattern": "c360.*.*.*.*.*"},
        "conditions": [{"field": "` + namePredicate + `", "operator": "eq", "value": "x"}], "on_enter": []}]}},`
)

// oneEmbedder answers every text with the same vector: graph-embedding must run, not embed well.
type oneEmbedder struct{}

func (oneEmbedder) Generate(_ context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for i := range vectors {
		vectors[i] = []float32{1}
	}
	return vectors, nil
}

func (e oneEmbedder) GenerateQuery(ctx context.Context, texts []string) ([][]float32, error) {
	return e.Generate(ctx, texts)
}
func (oneEmbedder) Dimensions() int { return 1 }
func (oneEmbedder) Model() string   { return "one" }
func (oneEmbedder) Close() error    { return nil }

// TestPublishedMetricNames: the metrics registered by a process that runs every component and
// built-in service are exactly those of metricNamesFile, with the same type and label names, so a
// metric cannot be lost, renamed, added or given other labels without a change to that file.
func TestPublishedMetricNames(t *testing.T) {
	content, err := os.ReadFile(metricNamesFile)
	if err != nil {
		t.Fatal(err)
	}
	listed := strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
	if !slices.IsSorted(listed) || len(slices.Compact(slices.Clone(listed))) != len(listed) {
		t.Errorf("%s is not sorted, or has a line twice", metricNamesFile)
	}

	registry := metric.NewMetricsRegistry()
	startEverything(t, registry)
	registered := registeredMetrics(t, registry.PrometheusRegistry())

	for _, line := range listed {
		if !slices.Contains(registered, line) {
			t.Errorf("no longer published: %q is in %s and nothing registers it", line, metricNamesFile)
		}
	}
	for _, line := range registered {
		if !slices.Contains(listed, line) {
			t.Errorf("not listed: %q is registered; add it to %s", line, metricNamesFile)
		}
	}
}

// registeredMetrics returns the metrics registered on registry as lines of metricNamesFile, without the
// Go runtime's and the process's, which are the Prometheus library's. It reads descriptors, not only a
// scrape, because a scrape leaves out a labelled metric that has no value yet.
func registeredMetrics(t *testing.T, registry *prometheus.Registry) []string {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	gathered := map[string]string{}
	for _, family := range families {
		gathered[family.GetName()] = strings.ToLower(family.GetType().String())
	}

	// All descriptors are read before metricType registers anything: Describe holds the registry's lock.
	incoming := make(chan *prometheus.Desc)
	go func() {
		registry.Describe(incoming)
		close(incoming)
	}()
	var descriptors []*prometheus.Desc
	for descriptor := range incoming {
		descriptors = append(descriptors, descriptor)
	}

	var lines []string
	for _, descriptor := range descriptors {
		sample := newSample(t, descriptor)
		name, labels := sample.names(t)
		if strings.HasPrefix(name, "go_") || strings.HasPrefix(name, "process_") {
			continue
		}
		for _, part := range append([]string{name}, labels...) {
			if strings.ContainsAny(part, " ,\n") {
				t.Errorf("%q, in the metric %q, holds a character that separates the parts of a line of %s", part, name, metricNamesFile)
			}
		}
		line := name + " " + metricType(t, registry, sample, gathered[name])
		if len(labels) > 0 {
			line += " " + strings.Join(labels, ",")
		}
		lines = append(lines, line)
	}
	slices.Sort(lines)
	return slices.Compact(lines)
}

// sample is a collector of one made-up value of a descriptor. The library shows a descriptor's names
// exactly only on a value; the descriptor's text runs them together.
type sample struct{ prometheus.Metric }

func (s sample) Describe(out chan<- *prometheus.Desc) { out <- s.Desc() }
func (s sample) Collect(out chan<- prometheus.Metric) { out <- s.Metric }

// newSample finds how many label values descriptor takes by trying: the library refuses a wrong number.
func newSample(t *testing.T, descriptor *prometheus.Desc) sample {
	t.Helper()
	const most = 20
	var err error
	for count := range most + 1 {
		var value prometheus.Metric
		if value, err = prometheus.NewConstMetric(descriptor, prometheus.GaugeValue, 0, make([]string, count)...); err == nil {
			return sample{value}
		}
	}
	t.Fatalf("no value of %s with up to %d labels: %v", descriptor, most, err)
	return sample{}
}

// names returns the metric's name and its label names, constant ones included, in alphabetical order.
func (s sample) names(t *testing.T) (string, []string) {
	t.Helper()
	alone := prometheus.NewRegistry()
	if err := alone.Register(s); err != nil {
		t.Fatalf("register a value of %s: %v", s.Desc(), err)
	}
	families, err := alone.Gather()
	if err != nil || len(families) != 1 {
		t.Fatalf("gather a value of %s: %d metrics, %v", s.Desc(), len(families), err)
	}
	var labels []string
	for _, pair := range families[0].GetMetric()[0].GetLabel() {
		labels = append(labels, pair.GetName())
	}
	slices.Sort(labels)
	return families[0].GetName(), labels
}

// metricType returns the type of the registered metric that has the sample's descriptor. The registry
// has no lookup, but it refuses a second collector with the same descriptor and hands back the first,
// which tells the type of a labelled metric even without a value. Any other metric has a value, so
// gathered, its type in a scrape, is not empty.
func metricType(t *testing.T, registry *prometheus.Registry, s sample, gathered string) string {
	t.Helper()
	var held prometheus.AlreadyRegisteredError
	if errors.As(registry.Register(s), &held) {
		switch held.ExistingCollector.(type) {
		case *prometheus.CounterVec:
			return "counter"
		case *prometheus.GaugeVec:
			return "gauge"
		case *prometheus.HistogramVec:
			return "histogram"
		}
	}
	if gathered == "" {
		t.Errorf("cannot tell the type of %s: it has no value and is a %T", s.Desc(), held.ExistingCollector)
	}
	return gathered
}

// startEverything boots stackConfig with the other components and services in this process, on
// registry, checks that each registered component and built-in service runs, and builds the two things only a consumer's code builds: a pkg/buffer buffer and a
// pkg/fusion engine. The test's end stops it all.
func startEverything(t *testing.T, registry *metric.MetricsRegistry) {
	t.Helper()
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	stopAtEnd := func(what string, stop func(context.Context) error) {
		t.Cleanup(func() {
			var err error
			stopPart(t.Context(), &err, what, stop)
			if err != nil {
				t.Error(err)
			}
		})
	}
	logger := slog.New(slog.DiscardHandler)
	url := shared.Reset(t)

	raw := strings.NewReplacer(
		"{{nats_url}}", url,
		"{{http_port}}", strconv.Itoa(freePort(t)),
		"{{metrics_port}}", strconv.Itoa(freePort(t)),
		"{{websocket_port}}", strconv.Itoa(freeLoopbackPort(t)),
		"{{ingest_config}}", "{}",
		`"services": {`, `"services": {`+otherServices,
		`"components": {`, `"components": {`+otherComponents,
	).Replace(stackConfig)
	cfg, err := config.NewLoader().LoadFromBytes([]byte(raw))
	must("load configuration", err)

	// Open owns the close before the client connects, so a failed connect or wait still closes it.
	client := natsfixture.Open(t, url, func(_ context.Context, url string) (*natsclient.Client, func(context.Context) error, error) {
		client, err := natsclient.NewClient(url, natsclient.WithMetrics(registry))
		if err != nil {
			return nil, nil, err
		}
		return client, client.Close, nil
	})
	must("connect to NATS", client.Connect(t.Context()))
	must("wait for the NATS connection", client.WaitForConnection(t.Context()))
	configManager, err := config.NewConfigManager(cfg, client, logger)
	must("config manager", err)
	must("start the config manager", configManager.Start(t.Context()))
	stopAtEnd("stop the config manager", configManager.Stop)
	effective := configManager.GetConfig().Get()
	must("ensure streams", config.NewStreamsManager(client, logger).EnsureStreams(t.Context(), effective))

	vocabulary.Register(namePredicate, vocabulary.WithAlias(vocabulary.AliasTypeLabel, 0))
	components := component.NewRegistry()
	for name, register := range componentFactories {
		must("register "+name, register(components))
	}
	must("register objectstore", objectstore.Register(components))
	must("register rule", rule.Register(components))
	must("register graph-embedding", graphembedding.RegisterWithEmbedder(components, "one",
		func() (embedding.Embedder, error) { return oneEmbedder{}, nil }))
	payloads := payloadregistry.New()
	must("register the message payloads", message.RegisterPayloads(payloads))
	services := service.NewServiceRegistry()
	must("register the services", service.RegisterAll(services))

	manager := service.NewServiceManager(services)
	must("configure the services", manager.ConfigureFromServices(effective.Services, &service.Dependencies{
		NATSClient:        client,
		MetricsRegistry:   registry,
		Logger:            logger,
		Platform:          types.PlatformMeta{Org: effective.Platform.Org, Platform: effective.Platform.ID},
		Manager:           configManager,
		BootConfig:        effective,
		ComponentRegistry: components,
		PayloadRegistry:   payloads,
	}))
	stopAtEnd("stop the services", manager.StopAll)
	must("start the services", manager.StartAll(t.Context()))
	requireEverythingRuns(t, manager, components, effective)

	_, err = buffer.NewCircularBuffer[int](1, buffer.WithMetrics[int](registry, "metric_names"))
	must("build a buffer", err)
	retrieval, err := fusionnats.New(client, requestTimeout)
	must("fusionnats.New", err)
	_, err = fusion.NewEngine(retrieval, nil, logger, fusion.WithMetrics(registry))
	must("build a fusion engine", err)
}

// requireEverythingRuns fails the test unless each built-in service runs and each registered
// component factory has a started instance: one left out would leave its metric names unchecked.
func requireEverythingRuns(t *testing.T, manager *service.Manager, components *component.Registry, cfg *config.Config) {
	t.Helper()
	for _, name := range builtInServices {
		if svc, ok := manager.GetService(name); !ok || svc.Status() != service.StatusRunning {
			t.Errorf("the built-in service %s does not run, so its metric names are not checked", name)
		}
	}
	found, _ := manager.GetService("component-manager")
	componentManager, ok := found.(*service.ComponentManager)
	if !ok {
		t.Fatalf("component-manager is %T", found)
	}
	started := map[string]bool{}
	for instance, status := range componentManager.GetComponentStatus() {
		if status.State == component.StateStarted {
			started[cfg.Components[instance].Name] = true
		}
	}
	for factory := range components.ListFactories() {
		if !started[factory] {
			t.Errorf("no started component of factory %s, so its metric names are not checked", factory)
		}
	}
}
