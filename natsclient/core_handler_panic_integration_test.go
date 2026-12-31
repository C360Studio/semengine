//go:build integration

package natsclient

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/errs"
)

// panicClient connects a client that records its logs and counts its errors.
func panicClient(t *testing.T) (*Client, *recordingHandler) {
	t.Helper()
	logs := newRecordingHandler("")
	c, err := NewClient(startFixture(t).URL(), WithLogger(slog.New(logs)), WithMetrics(metric.NewMetricsRegistry()))
	require.NoError(t, err)
	require.NoError(t, c.Connect(t.Context()))
	t.Cleanup(func() { closeClient(t, c) })
	return c, logs
}

// requirePanicDeclared checks that one panic with this text was logged at error level with the
// subject and a stack naming the function that panicked, and that count panics were counted.
func requirePanicDeclared(t *testing.T, c *Client, logs *recordingHandler, subject, text, function string, count float64) {
	t.Helper()
	require.Len(t, logs.find(func(r loggedRecord) bool {
		return r.level == slog.LevelError && r.attrs["panic"] == text && r.attrs["subject"] == subject &&
			strings.Contains(r.attrs["stack"], function)
	}), 1, "error records naming the subject, the panic and its stack")
	require.Equal(t, count, testutil.ToFloat64(c.jsMetrics.errors.WithLabelValues("handler_panic")), "handler_panic count")
}

func panickingCoreHandler() { panic("core handler bug") }

// TestIntegration_SubscribeHandlerPanicIsRecovered: a panic in a Subscribe handler does not end the
// process; it is declared, and the subscription goes on with its next message.
func TestIntegration_SubscribeHandlerPanicIsRecovered(t *testing.T) {
	c, logs := panicClient(t)
	const subject = "panic.subscribe"
	second := make(chan struct{})
	sub, err := c.Subscribe(t.Context(), subject, func(_ context.Context, msg *nats.Msg) {
		if string(msg.Data) == "bad" {
			panickingCoreHandler()
		}
		close(second)
	})
	require.NoError(t, err)

	require.NoError(t, c.Publish(t.Context(), subject, []byte("bad")))
	require.NoError(t, c.Publish(t.Context(), subject, []byte("good")))
	// One subscription's messages run one after another, so the first is settled once the second runs.
	<-second
	requirePanicDeclared(t, c, logs, subject, "core handler bug", "panickingCoreHandler", 1)
	require.NoError(t, sub.Drain(t.Context()))
}

// TestIntegration_RequestHandlerPanicIsAnswered: the caller of a request whose handler panicked gets
// a fatal error that has no code and does not repeat the panic, and the next request is answered.
func TestIntegration_RequestHandlerPanicIsAnswered(t *testing.T) {
	c, logs := panicClient(t)
	const subject = "panic.request"
	sub, err := c.SubscribeForRequests(t.Context(), subject, func(_ context.Context, data []byte) ([]byte, error) {
		if string(data) == "bad" {
			panickingCoreHandler()
		}
		return []byte("answer"), nil
	})
	require.NoError(t, err)

	_, err = c.RequestClassified(t.Context(), subject, []byte("bad"), DefaultRequestTimeout)
	var reply *errs.ClassifiedError
	require.True(t, errors.As(err, &reply), "the caller's error is a classified reply: %v", err)
	require.Equal(t, errs.ErrorFatal, reply.Class)
	require.Empty(t, reply.Code)
	require.Contains(t, err.Error(), "handler panicked")
	require.NotContains(t, err.Error(), "core handler bug")
	// The client declares the panic before it replies.
	requirePanicDeclared(t, c, logs, subject, "core handler bug", "panickingCoreHandler", 1)

	answer, err := c.RequestClassified(t.Context(), subject, []byte("good"), DefaultRequestTimeout)
	require.NoError(t, err)
	require.Equal(t, "answer", string(answer))
	require.NoError(t, sub.Drain(t.Context()))
}
