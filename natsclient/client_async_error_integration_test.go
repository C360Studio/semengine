//go:build integration

package natsclient

import (
	"context"
	stderrors "errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type asyncErrorCallbackObservation struct {
	conn *nats.Conn
	sub  *nats.Subscription
	err  error
}

func TestIntegration_ClientHandleErrorLogsObservedSlowConsumerDropCount(t *testing.T) {
	natsURL := startFixture(t).URL()
	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()

	handler := newAsyncErrorLogHandler()
	client, err := NewClient(natsURL, WithLogger(slog.New(handler)))
	require.NoError(t, err)
	require.NoError(t, client.Connect(ctx))
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), closeBudget)
		defer closeCancel()
		require.NoError(t, client.Close(closeCtx))
	})

	conn := client.GetConnection()
	require.NotNil(t, conn)

	callbackEntered := make(chan asyncErrorCallbackObservation, 1)
	releaseCallback := make(chan struct{})
	callbackHandled := make(chan struct{})
	conn.SetErrorHandler(func(callbackConn *nats.Conn, sub *nats.Subscription, callbackErr error) {
		callbackEntered <- asyncErrorCallbackObservation{
			conn: callbackConn,
			sub:  sub,
			err:  callbackErr,
		}
		select {
		case <-releaseCallback:
			client.handleError(callbackConn, sub, callbackErr)
			close(callbackHandled)
		case <-ctx.Done():
		}
	})

	const subject = "diagnostics.slow-consumer"
	handlerEntered := make(chan struct{})
	releaseHandler := make(chan struct{})
	sub, err := conn.Subscribe(subject, func(_ *nats.Msg) {
		close(handlerEntered)
		<-releaseHandler
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		close(releaseHandler)
		_ = sub.Unsubscribe()
	})
	require.NoError(t, sub.SetPendingLimits(1, -1))
	require.NoError(t, conn.FlushWithContext(ctx))

	require.NoError(t, conn.Publish(subject, []byte("block handler")))
	require.NoError(t, conn.FlushWithContext(ctx))
	select {
	case <-handlerEntered:
	case <-ctx.Done():
		t.Fatalf("message handler did not block before overflow: %v", ctx.Err())
	}

	const additionalMessages = 8
	for i := range additionalMessages {
		require.NoError(t, conn.Publish(subject, []byte(fmt.Sprintf("overflow-%d", i))))
	}
	require.NoError(t, conn.FlushWithContext(ctx))

	var callback asyncErrorCallbackObservation
	select {
	case callback = <-callbackEntered:
	case <-ctx.Done():
		t.Fatalf("real NATS error callback was not invoked: %v", ctx.Err())
	}
	require.Same(t, conn, callback.conn)
	require.Same(t, sub, callback.sub)
	require.ErrorIs(t, callback.err, nats.ErrSlowConsumer)

	observedDropped := waitForExactDroppedCount(t, ctx, sub, additionalMessages)
	require.Greater(t, observedDropped, 1)

	close(releaseCallback)
	select {
	case <-callbackHandled:
	case <-ctx.Done():
		t.Fatalf("production error handler did not return: %v", ctx.Err())
	}

	record := waitForAsyncErrorLog(t, ctx, handler)
	assert.Equal(t, slog.LevelError, record.level)
	assert.Equal(t, "NATS error", record.message)
	require.Contains(t, record.attrs, "error")
	loggedErr, ok := record.attrs["error"].Any().(error)
	require.True(t, ok)
	assert.True(t, stderrors.Is(loggedErr, nats.ErrSlowConsumer))
	require.Contains(t, record.attrs, "subject")
	assert.Equal(t, subject, record.attrs["subject"].String())
	assert.NotContains(t, record.attrs, "queue")
	require.Contains(t, record.attrs, "dropped")
	assert.Equal(t, int64(observedDropped), record.attrs["dropped"].Int64())
	// A plain subscription has no stream and no consumer to name.
	client.handleError(nil, sub, nats.ErrSlowConsumer) // nor while the client is not connected
	for _, record := range []capturedAsyncErrorLog{record, handler.next(t)} {
		for _, absent := range []string{"stream", "consumer", "consumer_available"} {
			assert.NotContains(t, record.attrs, absent)
		}
	}
}

// orderedConsumer subscribes to every key of a new bucket as nats.go's KV watch does, with an
// ordered consumer, on a client whose error lines go to the returned handler. The callback blocks
// until release is closed; when release is nil, until the test ends.
func orderedConsumer(t *testing.T, ctx context.Context, bucket string, release chan struct{}, opts ...nats.JSOpt) (*Client, *nats.Subscription, *asyncErrorLogHandler) {
	t.Helper()
	handler := newAsyncErrorLogHandler()
	client, err := NewClient(startFixture(t).URL(), WithLogger(slog.New(handler)))
	require.NoError(t, err)
	require.NoError(t, client.Connect(ctx))
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), closeBudget)
		defer closeCancel()
		require.NoError(t, client.Close(closeCtx))
	})
	// With the default of one value per key, the server never sends a value that is overwritten
	// before it reaches the consumer, and a test that counts messages waits for it forever.
	_, err = client.CreateKeyValueBucket(ctx, jetstream.KeyValueConfig{Bucket: bucket, History: jetstream.KeyValueMaxHistory})
	require.NoError(t, err)
	js, err := client.GetConnection().JetStream(opts...)
	require.NoError(t, err)
	if release == nil {
		release = make(chan struct{})
		defer t.Cleanup(func() { close(release) })
	}
	sub, err := js.Subscribe("$KV."+bucket+".>", func(*nats.Msg) { <-release },
		nats.BindStream("KV_"+bucket), nats.OrderedConsumer())
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	return client, sub, handler
}

// TestIntegration_SlowConsumerLineNamesStreamAndConsumer: when an ordered consumer on a bucket's
// stream drops a message because its buffer is full, the line names the stream and the consumer
// the server lists on it, which the subject, an inbox, does not.
func TestIntegration_SlowConsumerLineNamesStreamAndConsumer(t *testing.T) {
	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()
	const bucket = "SLOW_LINE"
	client, sub, handler := orderedConsumer(t, ctx, bucket, nil)
	// The consumer the server lists, read from the stream and not through the subscription.
	js, err := client.JetStream()
	require.NoError(t, err)
	stream, err := js.Stream(ctx, "KV_"+bucket)
	require.NoError(t, err)
	names := stream.ConsumerNames(ctx)
	var listed []string
	for name := range names.Name() {
		listed = append(listed, name)
	}
	require.NoError(t, names.Err())
	require.Len(t, listed, 1)

	require.NoError(t, sub.SetPendingLimits(1, -1))
	kv, err := js.KeyValue(ctx, bucket)
	require.NoError(t, err)
	for range 8 {
		_, err := kv.Put(ctx, "key", []byte("value"))
		require.NoError(t, err)
	}

	record := waitForAsyncErrorLog(t, ctx, handler)
	loggedErr, ok := record.attrs["error"].Any().(error)
	require.True(t, ok)
	require.ErrorIs(t, loggedErr, nats.ErrSlowConsumer)
	assert.Equal(t, "KV_"+bucket, record.attrs["stream"].String())
	assert.Equal(t, listed[0], record.attrs["consumer"].String())
	assert.Equal(t, sub.Subject, record.attrs["subject"].String())
	assert.Contains(t, record.attrs, "dropped")
	assert.NotContains(t, record.attrs, "consumer_available")
}

// TestIntegration_SlowConsumerLineWithoutConsumer: the line is still written, with
// consumer_available false and neither name, when the server no longer has the consumer, and when
// the client is not connected, in which case it does not ask.
func TestIntegration_SlowConsumerLineWithoutConsumer(t *testing.T) {
	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()
	const bucket = "SLOW_LINE_GONE"
	client, sub, handler := orderedConsumer(t, ctx, bucket, nil)
	unnamed := func(record capturedAsyncErrorLog) {
		t.Helper()
		assert.Equal(t, sub.Subject, record.attrs["subject"].String())
		require.Contains(t, record.attrs, "consumer_available")
		assert.False(t, record.attrs["consumer_available"].Bool())
		assert.NotContains(t, record.attrs, "stream")
		assert.NotContains(t, record.attrs, "consumer")
	}

	client.handleError(nil, sub, nats.ErrSlowConsumer) // no connection; the consumer still exists
	unnamed(handler.next(t))

	js, err := client.JetStream()
	require.NoError(t, err)
	info, err := sub.ConsumerInfo()
	require.NoError(t, err)
	require.NoError(t, js.DeleteConsumer(ctx, "KV_"+bucket, info.Name))
	client.handleError(client.GetConnection(), sub, nats.ErrSlowConsumer)
	unnamed(handler.next(t))
}

// TestIntegration_SlowConsumerLineDuringOrderedReset: after messages were dropped nats.go makes the
// ordered consumer again, and has no name for it until the server answers. A line written then
// says consumer_available false, connected or not: the subscription is JetStream's all the same.
func TestIntegration_SlowConsumerLineDuringOrderedReset(t *testing.T) {
	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()
	const bucket = "SLOW_LINE_RESET"
	resetting, answer := make(chan struct{}), make(chan struct{})
	var creations atomic.Int32
	trace := nats.ClientTrace{RequestSent: func(subject string, _ []byte) {
		if strings.Contains(subject, ".CONSUMER.CREATE.") && creations.Add(1) == 2 {
			close(resetting)
			<-answer
		}
	}}
	release := make(chan struct{})
	client, sub, handler := orderedConsumer(t, ctx, bucket, release, trace)
	t.Cleanup(func() { close(answer) })
	require.NoError(t, sub.SetPendingLimits(1, -1))
	js, err := client.JetStream()
	require.NoError(t, err)
	kv, err := js.KeyValue(ctx, bucket)
	require.NoError(t, err)
	put := func() {
		t.Helper()
		_, err := kv.Put(ctx, "key", []byte("value"))
		require.NoError(t, err)
	}
	for range 5 { // the first is held in the callback and fills the limit; four are dropped
		put()
	}
	require.Contains(t, waitForAsyncErrorLog(t, ctx, handler).attrs, "consumer") // messages were dropped
	waitForExactDroppedCount(t, ctx, sub, 4)
	close(release)
	// The next message to arrive shows nats.go the gap, once the buffer has room for it.
	_, err = probe.Await(ctx, func(context.Context) (int, error) { n, _, err := sub.Pending(); return n, err },
		func(pending int) bool { return pending == 0 })
	require.NoError(t, err)
	put()
	<-resetting

	for _, conn := range []*nats.Conn{client.GetConnection(), nil} {
		client.handleError(conn, sub, nats.ErrSlowConsumer)
		record := handler.next(t)
		require.Contains(t, record.attrs, "consumer_available")
		assert.False(t, record.attrs["consumer_available"].Bool())
		assert.NotContains(t, record.attrs, "stream")
		assert.NotContains(t, record.attrs, "consumer")
	}
}

func waitForExactDroppedCount(
	t *testing.T,
	ctx context.Context,
	sub *nats.Subscription,
	want int,
) int {
	t.Helper()

	dropped, err := probe.Await(ctx, func(context.Context) (int, error) { return sub.Dropped() },
		func(dropped int) bool { return dropped >= want })
	require.NoError(t, err, "subscription dropped %d messages, want %d", dropped, want)
	require.Equal(t, want, dropped, "want the exact fixed-count result")
	return dropped
}

func waitForAsyncErrorLog(
	t *testing.T,
	ctx context.Context,
	handler *asyncErrorLogHandler,
) capturedAsyncErrorLog {
	t.Helper()

	select {
	case record := <-handler.records:
		return record
	case <-ctx.Done():
		t.Fatalf("async NATS error log was not emitted: %v", ctx.Err())
		return capturedAsyncErrorLog{}
	}
}
