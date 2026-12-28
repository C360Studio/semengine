package rule

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semengine/metric"
)

// metricService is the logical service the rule processor's collectors are
// registered under (metric.RegisterOrGet), as the executor's are.
const metricService = "rule"

// The event types of semengine_rule_events_published_total.
const (
	// eventTypeActionPublish: a message a publish action sent.
	eventTypeActionPublish = "action_publish"
	// eventTypeRuleEvent: a rule-event notification.
	eventTypeRuleEvent = "rule_event"
)

// processorMetrics are the rule processor's own collectors; the executor's
// firing counters are fireMetrics.
type processorMetrics struct {
	// activeRules is each running pack's number of enabled rules, by pack ID.
	activeRules *prometheus.GaugeVec
	// published counts the messages this pack's publish actions sent, and
	// ruleEvents its rule-event notifications.
	published  prometheus.Counter
	ruleEvents prometheus.Counter
	// messages counts the messages each pack read, by input port and by
	// whether the message is keyed.
	messages *prometheus.CounterVec
	// firings counts each rule's evaluations that attempted an action, by
	// pack and rule.
	firings *prometheus.CounterVec
	// failures counts each message the processor did not take to an Ack,
	// and each rule-event notification it could not send, by pack and
	// reason.
	failures *prometheus.CounterVec
	// unreadable counts, for each rule, the messages whose payload declares
	// no fields a rule can read, by pack, rule and payload type.
	unreadable *prometheus.CounterVec
	// entityUpdates counts the entity writes and deletes taken to a pack's
	// entity rules, by pack; entityFailures counts what failed on the entity
	// path, by pack and reason: exhausted, invalid, conflict, save, panic,
	// damaged or notification (entityFailureReason and the sites that
	// declare the others).
	entityUpdates  *prometheus.CounterVec
	entityFailures *prometheus.CounterVec
	// cronTicks counts each cron tick by what became of it, by pack, rule
	// and status (the cronStatus values); cronFailures counts what failed
	// on the cron path, by pack and reason: read, save or panic;
	// cronMissed counts the ticks the startup report found missed, by pack
	// and rule; cronNextTick is each running cron rule's next tick, in Unix
	// seconds, by pack and rule, removed by Stop.
	cronTicks    *prometheus.CounterVec
	cronFailures *prometheus.CounterVec
	cronMissed   *prometheus.CounterVec
	cronNextTick *prometheus.GaugeVec
	// reloads counts each attempted activation of a rule set, by pack and
	// outcome: applied or refused.
	reloads *prometheus.CounterVec
	// deadlines counts deadline timers by what became of them, by pack and
	// status: armed, fired, stale or waiting.
	deadlines *prometheus.CounterVec
	// unansweredStarts counts the starts that went on although graph-ingest
	// had not answered (awaitGraphIngest), by pack.
	unansweredStarts *prometheus.CounterVec
}

// newProcessorMetrics builds the collectors for the pack packID and, given a registry, registers
// them on it, keeping the collectors it returns, so processors of several
// packs on one registry share them. Given none, it registers nothing: the
// collectors still count, and nothing gathers them.
func newProcessorMetrics(registry *metric.MetricsRegistry, packID string) (processorMetrics, error) {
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
		Help: "Messages the rule processor sent, by pack and event type (action_publish: a publish action's message; " +
			"rule_event: a rule-event notification)",
	}, []string{"pack_id", "event_type"})
	messages := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "messages_total",
		Help:      "Messages the rule processor read and decoded, by pack, input port and whether an entity_id keyed them",
	}, []string{"pack_id", "port", "keyed"})
	firings := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "firings_total",
		Help:      "Rule evaluations that attempted an action, by pack and rule",
	}, []string{"pack_id", "rule_id"})
	failures := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "message_failures_total",
		Help: "Messages the rule processor did not acknowledge as handled, by pack and reason; " +
			"reason notification counts rule-event notifications not sent, which change no message's outcome",
	}, []string{"pack_id", "reason"})
	unreadable := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "unreadable_payloads_total",
		Help:      "Messages no rule could be evaluated for, as the payload declares no rule-readable fields, by pack, rule and payload type",
	}, []string{"pack_id", "rule_id", "payload_type"})
	entityUpdates := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "entity_updates_total",
		Help:      "Entity writes and deletes the rule processor took to a pack's entity rules, by pack",
	}, []string{"pack_id"})
	entityFailures := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "entity_failures_total",
		Help: "Failures on the rule processor's entity path, by pack and reason; " +
			"no entity write is delivered again, so each is final",
	}, []string{"pack_id", "reason"})
	cronTicks := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "cron_ticks_total",
		Help: "Cron rule ticks by what became of them, by pack, rule and status: success, error, denied, " +
			"cooldown_skipped, every_n_skipped, inflight_skipped (the rule's previous tick was still queued or running) " +
			"or halted (the processor had stopped taking input)",
	}, []string{"pack_id", "rule_id", "status"})
	cronFailures := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "cron_failures_total",
		Help:      "Failures on the rule processor's cron path, by pack and reason: read, save or panic",
	}, []string{"pack_id", "reason"})
	cronMissed := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "cron_missed_ticks_total",
		Help: "Scheduled cron ticks the startup report counted between a rule's last handled tick and the start, " +
			"at most 100 per rule and start; none is run",
	}, []string{"pack_id", "rule_id"})
	cronNextTick := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "cron_next_tick_timestamp_seconds",
		Help:      "Each running cron rule's next scheduled tick, in Unix seconds, by pack and rule",
	}, []string{"pack_id", "rule_id"})
	reloads := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "reloads_total",
		Help: "Attempted activations of a rule set, by pack and outcome: applied, or refused with the last " +
			"accepted set left running",
	}, []string{"pack_id", "outcome"})
	deadlines := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "deadlines_total",
		Help: "Deadline timers by what became of them, by pack and status: armed (published at an entry), " +
			"fired (on_deadline ran), stale (the firing was for no pending deadline, as after an exit) or " +
			"waiting (a delivery found the entity ahead of the rule's record and is delivered again)",
	}, []string{"pack_id", "status"})
	unansweredStarts := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "semengine",
		Subsystem: "rule",
		Name:      "starts_without_graph_ingest_total",
		Help: "Starts of a pack that can write the graph that went on without graph-ingest, which did not answer in " +
			"time, by pack; until it answers, graph writes of the pack's rules fail and are not run again",
	}, []string{"pack_id"})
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
		if firings, err = metric.RegisterOrGet(registry, metricService, "firings_total", firings); err != nil {
			return processorMetrics{}, err
		}
		if failures, err = metric.RegisterOrGet(registry, metricService, "message_failures_total", failures); err != nil {
			return processorMetrics{}, err
		}
		if unreadable, err = metric.RegisterOrGet(registry, metricService, "unreadable_payloads_total", unreadable); err != nil {
			return processorMetrics{}, err
		}
		if entityUpdates, err = metric.RegisterOrGet(registry, metricService, "entity_updates_total", entityUpdates); err != nil {
			return processorMetrics{}, err
		}
		if entityFailures, err = metric.RegisterOrGet(registry, metricService, "entity_failures_total", entityFailures); err != nil {
			return processorMetrics{}, err
		}
		if cronTicks, err = metric.RegisterOrGet(registry, metricService, "cron_ticks_total", cronTicks); err != nil {
			return processorMetrics{}, err
		}
		if cronFailures, err = metric.RegisterOrGet(registry, metricService, "cron_failures_total", cronFailures); err != nil {
			return processorMetrics{}, err
		}
		if cronMissed, err = metric.RegisterOrGet(registry, metricService, "cron_missed_ticks_total", cronMissed); err != nil {
			return processorMetrics{}, err
		}
		if cronNextTick, err = metric.RegisterOrGet(registry, metricService, "cron_next_tick_timestamp_seconds", cronNextTick); err != nil {
			return processorMetrics{}, err
		}
		if reloads, err = metric.RegisterOrGet(registry, metricService, "reloads_total", reloads); err != nil {
			return processorMetrics{}, err
		}
		if deadlines, err = metric.RegisterOrGet(registry, metricService, "deadlines_total", deadlines); err != nil {
			return processorMetrics{}, err
		}
		if unansweredStarts, err = metric.RegisterOrGet(registry, metricService, "starts_without_graph_ingest_total", unansweredStarts); err != nil {
			return processorMetrics{}, err
		}
	}
	// The pack's published series exist from construction, so a scrape reads
	// 0 messages rather than no answer.
	return processorMetrics{activeRules: activeRules, published: published.WithLabelValues(packID, eventTypeActionPublish),
		ruleEvents: published.WithLabelValues(packID, eventTypeRuleEvent), messages: messages, firings: firings,
		failures: failures, unreadable: unreadable, entityUpdates: entityUpdates, entityFailures: entityFailures,
		cronTicks: cronTicks, cronFailures: cronFailures, cronMissed: cronMissed, cronNextTick: cronNextTick,
		reloads: reloads, deadlines: deadlines, unansweredStarts: unansweredStarts}, nil
}
