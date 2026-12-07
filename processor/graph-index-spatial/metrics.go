package graphindexspatial

import (
	"strings"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semengine/metric"
)

// metricSubsystem is the Prometheus subsystem of graph-index-spatial's collectors, derived from
// its key ("graph-index-spatial" -> "graph_index_spatial") so the name is spelled once. The
// readiness gauges are the follower's.
var metricSubsystem = strings.ReplaceAll(key, "-", "_")

// spatialMetrics holds graph-index-spatial's own collectors: how many entities the index places,
// and how many it leaves out because their location cannot be used.
type spatialMetrics struct {
	// located is the number of entities the index holds at a position.
	located prometheus.Gauge
	// unusable is the number of entities whose location the index cannot use.
	unusable prometheus.Gauge
}

// newSpatialMetrics builds the collectors and registers them on registry, the injected
// component.Dependencies.MetricsRegistry, through metric.RegisterOrGet, keeping the collector each
// call returns. With a nil registry they are built and registered nowhere.
func newSpatialMetrics(registry *metric.MetricsRegistry) (*spatialMetrics, error) {
	m := &spatialMetrics{
		located: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: "semengine", Subsystem: metricSubsystem, Name: "located",
			Help: "Entities the spatial index holds at a position",
		}),
		unusable: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: "semengine", Subsystem: metricSubsystem, Name: "unusable_locations",
			Help: "Entities whose location the spatial index cannot use, left out of every answer",
		}),
	}
	if registry == nil {
		return m, nil
	}
	var err error
	if m.located, err = metric.RegisterOrGet(registry, key, "located", m.located); err != nil {
		return nil, err
	}
	if m.unusable, err = metric.RegisterOrGet(registry, key, "unusable_locations", m.unusable); err != nil {
		return nil, err
	}
	return m, nil
}
