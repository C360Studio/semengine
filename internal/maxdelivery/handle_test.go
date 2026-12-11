package maxdelivery

import (
	"errors"
	"log/slog"
	"sort"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/metric"
)

// recordingMsg is a stored notice as the handler sees it. Only the calls the handler may make are
// implemented; any other call panics on the nil embedded Msg.
type recordingMsg struct {
	jetstream.Msg
	subject string
	data    []byte
	ackErr  error
	acks    int
	naks    int
	// onAck runs inside Ack, before it returns, to read state at the moment of acknowledgement.
	onAck func()
}

func (m *recordingMsg) Subject() string { return m.subject }
func (m *recordingMsg) Data() []byte    { return m.data }
func (m *recordingMsg) Nak() error      { m.naks++; return nil }
func (m *recordingMsg) Ack() error {
	m.acks++
	if m.onAck != nil {
		m.onAck()
	}
	return m.ackErr
}

var validOccurrenceLabels = map[string]string{
	"domain": "production", "stream": "OBJECTSTORE_WRITES", "consumer": "objectstore-main",
}

func TestHandleMessageDisposition(t *testing.T) {
	t.Run("a valid notice is counted and logged, then acknowledged once", func(t *testing.T) {
		registry := metric.NewMetricsRegistry()
		logger, logs := newRecordingLogger()
		h, err := newHandler(registry, logger)
		require.NoError(t, err)
		countedAtAck := -1.0
		msg := &recordingMsg{subject: validAdvisorySubject, data: []byte(validAdvisoryJSON)}
		msg.onAck = func() {
			countedAtAck, _ = counterValue(t, registry, exhaustionsName, validOccurrenceLabels)
		}

		h.handle(t.Context(), msg)

		assert.Equal(t, 1, msg.acks)
		assert.Zero(t, msg.naks)
		assert.Equal(t, 1.0, countedAtAck, "the counter must read 1 when the notice is acknowledged")
		assert.Zero(t, counterSum(t, registry, settlementName))
		assert.Zero(t, counterSum(t, registry, decodeErrorName))
		records := logs.withAttr("advisory_id", "WJpCJQ1vC4I7YyFGMjmH9h")
		require.Len(t, records, 1)
		assert.Equal(t, slog.LevelError, records[0].level)
		assert.Equal(t, "2026-08-12 12:00:00 +0000 UTC", records[0].attrs["advisory_timestamp"].String())
		assert.Equal(t, "production", records[0].attrs["domain"].String())
		assert.Equal(t, "OBJECTSTORE_WRITES", records[0].attrs["stream"].String())
		assert.Equal(t, "objectstore-main", records[0].attrs["consumer"].String())
		assert.Equal(t, "42", records[0].attrs["stream_sequence"].String())
		assert.Equal(t, "3", records[0].attrs["deliveries"].String())
	})

	malformed := []struct {
		reason  string
		subject string
		body    string
	}{
		{"malformed", noticePrefix + ".S.C", `{`},
		{"wrong_type", noticePrefix + ".S.C", `{"type":"io.nats.jetstream.advisory.v1.nak"}`},
		{"missing_field", noticePrefix + ".S.C", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x"}`},
		{"subject_mismatch", noticePrefix + ".OTHER.C", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":1,"deliveries":1}`},
	}
	for _, tt := range malformed {
		t.Run("a "+tt.reason+" event is counted, logged and acknowledged once", func(t *testing.T) {
			registry := metric.NewMetricsRegistry()
			logger, logs := newRecordingLogger()
			h, err := newHandler(registry, logger)
			require.NoError(t, err)
			msg := &recordingMsg{subject: tt.subject, data: []byte(tt.body)}

			h.handle(t.Context(), msg)

			assert.Equal(t, 1, msg.acks)
			assert.Zero(t, msg.naks)
			got, ok := counterValue(t, registry, decodeErrorName, map[string]string{"reason": tt.reason})
			assert.True(t, ok, "no decode-error series for reason %q", tt.reason)
			assert.Equal(t, 1.0, got)
			assert.Zero(t, counterSum(t, registry, exhaustionsName))
			records := logs.withAttr("reason", tt.reason)
			require.Len(t, records, 1)
			assert.Equal(t, slog.LevelError, records[0].level)
		})
	}

	ackFailures := []struct {
		operation string
		subject   string
		body      string
	}{
		{"ack_valid", validAdvisorySubject, validAdvisoryJSON},
		{"ack_poison", noticePrefix + ".S.C", `{`},
	}
	for _, tt := range ackFailures {
		t.Run("a failed "+tt.operation+" is counted and logged", func(t *testing.T) {
			registry := metric.NewMetricsRegistry()
			logger, logs := newRecordingLogger()
			h, err := newHandler(registry, logger)
			require.NoError(t, err)
			msg := &recordingMsg{subject: tt.subject, data: []byte(tt.body), ackErr: errors.New("ack refused")}

			h.handle(t.Context(), msg)

			assert.Equal(t, 1, msg.acks)
			assert.Zero(t, msg.naks)
			got, ok := counterValue(t, registry, settlementName, map[string]string{"operation": tt.operation})
			assert.True(t, ok, "no settlement series for operation %q", tt.operation)
			assert.Equal(t, 1.0, got)
			records := logs.withAttr("operation", tt.operation)
			require.Len(t, records, 1)
			assert.Equal(t, slog.LevelError, records[0].level)
		})
	}
}

func TestOccurrenceLabelsStayBounded(t *testing.T) {
	registry := metric.NewMetricsRegistry()
	logger, _ := newRecordingLogger()
	h, err := newHandler(registry, logger)
	require.NoError(t, err)

	h.handle(t.Context(), &recordingMsg{subject: validAdvisorySubject, data: []byte(validAdvisoryJSON)})

	families, err := registry.PrometheusRegistry().Gather()
	require.NoError(t, err)
	var series int
	for _, family := range families {
		if family.GetName() != exhaustionsName {
			continue
		}
		for _, m := range family.GetMetric() {
			series++
			var names []string
			for _, pair := range m.GetLabel() {
				names = append(names, pair.GetName())
				assert.NotEqual(t, "WJpCJQ1vC4I7YyFGMjmH9h", pair.GetValue(), "the notice ID is a label value")
				assert.NotEqual(t, "42", pair.GetValue(), "the stream sequence is a label value")
			}
			sort.Strings(names)
			assert.Equal(t, []string{"consumer", "domain", "stream"}, names)
		}
	}
	assert.Equal(t, 1, series)
}

func TestNilRegistryStillLogs(t *testing.T) {
	logger, logs := newRecordingLogger()
	h, err := newHandler(nil, logger)
	require.NoError(t, err)

	valid := &recordingMsg{subject: validAdvisorySubject, data: []byte(validAdvisoryJSON)}
	h.handle(t.Context(), valid)
	poison := &recordingMsg{subject: noticePrefix + ".S.C", data: []byte(`{`)}
	h.handle(t.Context(), poison)

	assert.Equal(t, 1, valid.acks)
	assert.Equal(t, 1, poison.acks)
	occurrences := logs.withAttr("advisory_id", "WJpCJQ1vC4I7YyFGMjmH9h")
	require.Len(t, occurrences, 1)
	assert.Equal(t, slog.LevelError, occurrences[0].level)
	decodes := logs.withAttr("reason", "malformed")
	require.Len(t, decodes, 1)
	assert.Equal(t, slog.LevelError, decodes[0].level)
}
