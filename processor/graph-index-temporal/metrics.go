package graphindextemporal

import (
	"strings"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semengine/metric"
)

// metricSubsystem is the Prometheus subsystem of graph-index-temporal's collectors, derived from
// its key ("graph-index-temporal" -> "graph_index_temporal") so the name is spelled once. The
// readiness gauges are the follower's.
var metricSubsystem = strings.ReplaceAll(key, "-", "_")

// The values of the indexed gauge's source label: an entity placed by an observation, or by its
// write time because it holds none.
const (
	sourceObserved      = "observed"
	sourceWriteFallback = "write_fallback"
)

// temporalMetrics holds graph-index-temporal's own collectors: how many entities the index holds
// at a time and by which source, how many it leaves out because their time cannot be used, and how
// many it placed by an observation while ignoring another one that cannot be used.
type temporalMetrics struct {
	// indexed is the number of entities the index holds at a time, by source. The write_fallback
	// count shows how many producers still write no observation.
	indexed *prometheus.GaugeVec
	// unusable is the number of entities whose time the index cannot use.
	unusable prometheus.Gauge
	// ignored is the number of indexed entities that also hold an observation the index cannot use.
	ignored prometheus.Gauge
}

// newTemporalMetrics builds the collectors and registers them on registry, the injected
// component.Dependencies.MetricsRegistry, through metric.RegisterOrGet, keeping the collector each
// call returns. With a nil registry they are built and registered nowhere.
func newTemporalMetrics(registry *metric.MetricsRegistry) (*temporalMetrics, error) {
	m := &temporalMetrics{
		indexed: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "semengine", Subsystem: metricSubsystem, Name: "indexed",
			Help: "Entities the temporal index holds at a time, by source: an observation or the write time",
		}, []string{"source"}),
		unusable: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: "semengine", Subsystem: metricSubsystem, Name: "unusable_times",
			Help: "Entities whose time the temporal index cannot use, left out of every answer",
		}),
		ignored: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: "semengine", Subsystem: metricSubsystem, Name: "ignored_observations",
			Help: "Entities indexed at a usable observation that also hold an observation the index cannot use",
		}),
	}
	if registry == nil {
		return m, nil
	}
	var err error
	if m.indexed, err = metric.RegisterOrGet(registry, key, "indexed", m.indexed); err != nil {
		return nil, err
	}
	if m.unusable, err = metric.RegisterOrGet(registry, key, "unusable_times", m.unusable); err != nil {
		return nil, err
	}
	if m.ignored, err = metric.RegisterOrGet(registry, key, "ignored_observations", m.ignored); err != nil {
		return nil, err
	}
	return m, nil
}
