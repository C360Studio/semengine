package natsclient

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

// One subscription runs its handler for one request at a time. Every request is sent before the
// first reply is read, and each handler makes a round trip to the server while it runs, so
// handlers that could overlap would. Each replies with the number of handlers it saw running.
func TestRequestHandlerRunsOneRequestAtATime(t *testing.T) {
	c := connectedRequestClient(t)
	conn := c.GetConnection()
	const subject = "handler.serial"
	var running atomic.Int32
	_, err := c.SubscribeForRequests(t.Context(), subject, func(context.Context, []byte) ([]byte, error) {
		n := running.Add(1)
		defer running.Add(-1)
		return []byte(strconv.Itoa(int(n))), conn.Flush()
	})
	require.NoError(t, err)

	const requests = 20
	replies, err := conn.SubscribeSync(nats.NewInbox())
	require.NoError(t, err)
	for range requests {
		require.NoError(t, conn.PublishRequest(subject, replies.Subject, nil))
	}
	for range requests {
		reply, err := replies.NextMsgWithContext(t.Context())
		require.NoError(t, err)
		require.Equal(t, "1", string(reply.Data), "handlers running when this one started, itself included")
	}
}

// While a handler is held, another subscription answers. A request queued behind the held one
// still reaches the handler after its caller has stopped waiting for the reply.
func TestHeldRequestHandlerDelaysOnlyItsOwnSubscription(t *testing.T) {
	c := connectedRequestClient(t)
	conn := c.GetConnection()
	held := newHeldCall(t)
	handled := make(chan string, 2)
	_, err := c.SubscribeForRequests(t.Context(), "handler.held", func(_ context.Context, data []byte) ([]byte, error) {
		held.hold()
		handled <- string(data)
		return nil, nil
	})
	require.NoError(t, err)
	_, err = c.SubscribeForRequests(t.Context(), "handler.free", func(context.Context, []byte) ([]byte, error) {
		return []byte("ok"), nil
	})
	require.NoError(t, err)

	require.NoError(t, conn.Publish("handler.held", []byte("first")))
	await(t, held.entered, "the first handler entering")
	caller, err := conn.SubscribeSync(nats.NewInbox())
	require.NoError(t, err)
	require.NoError(t, conn.PublishRequest("handler.held", caller.Subject, []byte("abandoned")))
	require.NoError(t, caller.Unsubscribe(), "the caller stops waiting")

	reply, err := conn.RequestWithContext(t.Context(), "handler.free", nil)
	require.NoError(t, err)
	// A refusal is a reply too, so only the handler's own answer shows that it ran.
	data, err := ClassifyReply(reply)
	require.NoError(t, err, "the other subscription answers while the first is held")
	require.Equal(t, "ok", string(data))

	held.Release()
	require.Equal(t, "first", awaitValue(t, handled, "the first request handled"))
	require.Equal(t, "abandoned", awaitValue(t, handled, "the abandoned request handled"))
}
