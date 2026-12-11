package maxdelivery

import (
	"context"
	"log/slog"
	"sync"
	"testing"

	"github.com/c360studio/semengine/metric"
)

// Exposition names of the observer's counters, spelled here apart from the production code.
const (
	exhaustionsName = "semengine_nats_max_delivery_exhaustions_total"
	decodeErrorName = "semengine_nats_max_delivery_advisory_decode_errors_total"
	settlementName  = "semengine_nats_max_delivery_advisory_settlement_errors_total"
)

// counterValue gathers registry and returns the value of the counter series name with exactly
// labels, and whether that series exists.
func counterValue(t testing.TB, registry *metric.MetricsRegistry, name string, labels map[string]string) (float64, bool) {
	t.Helper()
	families, err := registry.PrometheusRegistry().Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, m := range family.GetMetric() {
			got := map[string]string{}
			for _, pair := range m.GetLabel() {
				got[pair.GetName()] = pair.GetValue()
			}
			if len(got) != len(labels) {
				continue
			}
			match := true
			for k, v := range labels {
				if got[k] != v {
					match = false
				}
			}
			if match {
				return m.GetCounter().GetValue(), true
			}
		}
	}
	return 0, false
}

// counterSum gathers registry and returns the sum of every series of the counter name.
func counterSum(t testing.TB, registry *metric.MetricsRegistry, name string) float64 {
	t.Helper()
	families, err := registry.PrometheusRegistry().Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	var sum float64
	for _, family := range families {
		if family.GetName() == name {
			for _, m := range family.GetMetric() {
				sum += m.GetCounter().GetValue()
			}
		}
	}
	return sum
}

// logRecord is one record a recordingHandler kept, with its attributes by key.
type logRecord struct {
	level   slog.Level
	message string
	attrs   map[string]slog.Value
}

// recordingHandler is a slog.Handler that keeps every record it is given.
type recordingHandler struct {
	mu      *sync.Mutex
	records *[]logRecord
	attrs   []slog.Attr
}

func newRecordingLogger() (*slog.Logger, *recordingHandler) {
	h := &recordingHandler{mu: &sync.Mutex{}, records: &[]logRecord{}}
	return slog.New(h), h
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *recordingHandler) Handle(_ context.Context, r slog.Record) error {
	rec := logRecord{level: r.Level, message: r.Message, attrs: map[string]slog.Value{}}
	for _, a := range h.attrs {
		rec.attrs[a.Key] = a.Value
	}
	r.Attrs(func(a slog.Attr) bool {
		rec.attrs[a.Key] = a.Value
		return true
	})
	h.mu.Lock()
	defer h.mu.Unlock()
	*h.records = append(*h.records, rec)
	return nil
}

func (h *recordingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &recordingHandler{mu: h.mu, records: h.records, attrs: append(append([]slog.Attr{}, h.attrs...), attrs...)}
}

func (h *recordingHandler) WithGroup(string) slog.Handler { return h }

// withAttr returns the records kept so far whose attribute key holds a value printing as want.
func (h *recordingHandler) withAttr(key, want string) []logRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []logRecord
	for _, r := range *h.records {
		if v, ok := r.attrs[key]; ok && v.String() == want {
			out = append(out, r)
		}
	}
	return out
}
