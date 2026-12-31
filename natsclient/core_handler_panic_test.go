package natsclient

import (
	"context"
	"log/slog"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/c360studio/semengine/metric"
)

// TestRequestHandlerPanicWithoutADeliveredReply: a panic on a request that cannot be answered is
// still declared once. A request with no reply subject expects no answer, so nothing more is logged;
// a reply that cannot be sent is logged. The message belongs to no subscription, so nats.go refuses
// to send its reply.
func TestRequestHandlerPanicWithoutADeliveredReply(t *testing.T) {
	for _, test := range []struct {
		name, reply string
		failures    int
	}{
		{"no reply subject", "", 0},
		{"reply cannot be sent", "inbox", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			logs := newRecordingHandler("")
			c, err := NewClient("nats://unused", WithLogger(slog.New(logs)), WithMetrics(metric.NewMetricsRegistry()))
			if err != nil {
				t.Fatal(err)
			}
			callback := c.requestCallback(t.Context(), nil, "orders.get",
				func(context.Context, []byte) ([]byte, error) { panic("handler bug") })

			panicked, _ := recoverCall(func() error {
				callback(&nats.Msg{Subject: "orders.get", Reply: test.reply})
				return nil
			})
			if panicked != nil {
				t.Fatalf("the handler's panic escaped: %v", panicked)
			}
			declared := logs.find(func(r loggedRecord) bool {
				return r.level == slog.LevelError && r.attrs["panic"] == "handler bug" && r.attrs["subject"] == "orders.get"
			})
			if len(declared) != 1 {
				t.Errorf("error records naming the panic and subject = %d, want 1", len(declared))
			}
			if got := testutil.ToFloat64(c.jsMetrics.errors.WithLabelValues("handler_panic")); got != 1 {
				t.Errorf("handler_panic count = %v, want 1", got)
			}
			failures := logs.find(func(r loggedRecord) bool {
				return r.level == slog.LevelError && r.attrs["publish_err"] != "" && r.attrs["subject"] == "orders.get"
			})
			if len(failures) != test.failures {
				t.Errorf("error records of a reply that could not be sent = %d, want %d", len(failures), test.failures)
			}
		})
	}
}
