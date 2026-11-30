package rule

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semengine/metric"
)

// metricService is the logical service the rule processor's collectors are
// registered under (metric.RegisterOrGet), as the executor's are.
const metricService = "rule"

// eventTypeActionPublish is the event_type of a message a publish action sent.
const eventTypeActionPublish = "action_publish"

// processorMetrics are the rule processor's own collectors; the executor's
// firing counters are fireMetrics.
type processorMetrics struct {
	// activeRules is each running pack's number of enabled rules, by pack ID.
	activeRules *prometheus.GaugeVec
	// published counts the messages publish actions sent.
	published prometheus.Counter
	// messages counts the messages each pack read, by input port and by
	// whether the message is keyed.
	messages *prometheus.CounterVec
	// failures counts each message the processor did not take to an Ack,
	// by pack and reason.
	failures *prometheus.CounterVec
}

// newProcessorMetrics builds the collectors and, given a registry, registers
// them on it, keeping the collectors it returns, so processors of several
// packs on one registry share them. Given none, it registers nothing: the
// collectors still count, and nothing gathers them.
func newProcessorMetrics(registry *metric.MetricsRegistry) (processorMetrics, error) {
	activeRules := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "active_rules",
		Help:      "Enabled rules of each running rule pack, by pack ID",
	}, []string{"pack_id"})
	published := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "events_published_total",
		Help:      "Messages the rule processor sent, by event type (action_publish: a publish action's message)",
	}, []string{"event_type"})
	messages := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "messages_total",
		Help:      "Messages the rule processor read and decoded, by pack, input port and whether an entity_id keyed them",
	}, []string{"pack_id", "port", "keyed"})
	failures := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "message_failures_total",
		Help:      "Messages the rule processor did not acknowledge as handled, by pack and reason",
	}, []string{"pack_id", "reason"})
	if registry != nil {
		var err error
		if activeRules, err = metric.RegisterOrGet(registry, metricService, "active_rules", activeRules); err != nil {
			return processorMetrics{}, err
		}
		if published, err = metric.RegisterOrGet(registry, metricService, "events_published_total", published); err != nil {
			return processorMetrics{}, err
		}
		if messages, err = metric.RegisterOrGet(registry, metricService, "messages_total", messages); err != nil {
			return processorMetrics{}, err
		}
		if failures, err = metric.RegisterOrGet(registry, metricService, "message_failures_total", failures); err != nil {
			return processorMetrics{}, err
		}
	}
	// The series exists from construction, so a scrape reads 0 messages
	// rather than no answer.
	return processorMetrics{activeRules: activeRules, published: published.WithLabelValues(eventTypeActionPublish),
		messages: messages, failures: failures}, nil
}
