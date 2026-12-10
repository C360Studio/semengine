package maxdelivery

import (
	"context"
	"log/slog"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semengine/metric"
)

// metricsOwner is the name the observer's collectors are registered under.
const metricsOwner = "max-delivery-observer"

// The operation label of the settlement-error counter.
const (
	operationAckValid  = "ack_valid"
	operationAckPoison = "ack_poison"
)

// handler counts and logs each stored event, then acknowledges it.
type handler struct {
	logger *slog.Logger
	// occurrences counts parked messages by domain, stream and consumer. A notice's ID and
	// sequence go only to the log record: as labels they would make one series per message.
	occurrences *prometheus.CounterVec
	// decodeErrors counts stored events that are not usable notices, by reason.
	decodeErrors *prometheus.CounterVec
	// settlementErrors counts failed acknowledgements, by operation.
	settlementErrors *prometheus.CounterVec
}

// newHandler builds the counters and registers them on registry through metric.RegisterOrGet,
// keeping the collector each call returns, so observers sharing a registry share their counters.
// With a nil registry the counters are registered nowhere and the log records are the signal.
func newHandler(registry *metric.MetricsRegistry, logger *slog.Logger) (*handler, error) {
	h := &handler{
		logger: logger,
		occurrences: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "semengine", Subsystem: "nats", Name: "max_delivery_exhaustions_total",
			Help: "JetStream messages a consumer stopped delivering at its delivery limit.",
		}, []string{"domain", "stream", "consumer"}),
		decodeErrors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "semengine", Subsystem: "nats", Name: "max_delivery_advisory_decode_errors_total",
			Help: "Events in MAX_DELIVERY_EVENTS that are not usable max-deliver notices.",
		}, []string{"reason"}),
		settlementErrors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "semengine", Subsystem: "nats", Name: "max_delivery_advisory_settlement_errors_total",
			Help: "Failed acknowledgements of events in MAX_DELIVERY_EVENTS.",
		}, []string{"operation"}),
	}
	if registry == nil {
		return h, nil
	}
	var err error
	if h.occurrences, err = metric.RegisterOrGet(registry, metricsOwner, "exhaustions", h.occurrences); err != nil {
		return nil, err
	}
	if h.decodeErrors, err = metric.RegisterOrGet(registry, metricsOwner, "decode-errors", h.decodeErrors); err != nil {
		return nil, err
	}
	if h.settlementErrors, err = metric.RegisterOrGet(registry, metricsOwner, "settlement-errors", h.settlementErrors); err != nil {
		return nil, err
	}
	return h, nil
}

// handle counts and logs one stored event, then acknowledges it. A valid notice is counted
// before it is acknowledged, so an acknowledgement the server never receives can only make it
// counted twice, never not at all. A malformed event cannot become valid on a later delivery, so
// it is counted by reason and acknowledged too.
func (h *handler) handle(ctx context.Context, msg jetstream.Msg) {
	event, err := decodeAdvisory(msg.Subject(), msg.Data())
	if err != nil {
		reason := decodeReason(err)
		h.decodeErrors.WithLabelValues(string(reason)).Inc()
		h.logger.ErrorContext(ctx, "Event in MAX_DELIVERY_EVENTS is not a usable max-deliver notice; acknowledging it",
			slog.String("reason", string(reason)), slog.Any("error", err))
		h.ack(ctx, msg, operationAckPoison)
		return
	}

	h.occurrences.WithLabelValues(event.Domain, event.Stream, event.Consumer).Inc()
	h.logger.ErrorContext(ctx, "JetStream message reached its delivery limit and is parked",
		slog.String("advisory_id", event.ID),
		slog.Time("advisory_timestamp", event.Timestamp),
		slog.String("domain", event.Domain),
		slog.String("stream", event.Stream),
		slog.String("consumer", event.Consumer),
		slog.Uint64("stream_sequence", event.StreamSequence),
		slog.Uint64("deliveries", event.Deliveries))
	h.ack(ctx, msg, operationAckValid)
}

// ack acknowledges msg, counting and logging a failure under operation. The event then stays
// unacknowledged, so the server may deliver it again.
func (h *handler) ack(ctx context.Context, msg jetstream.Msg, operation string) {
	if err := msg.Ack(); err != nil {
		h.settlementErrors.WithLabelValues(operation).Inc()
		h.logger.ErrorContext(ctx, "Failed to acknowledge an event in MAX_DELIVERY_EVENTS; it may be delivered again",
			slog.String("operation", operation), slog.Any("error", err))
	}
}
