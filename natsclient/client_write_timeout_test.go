package natsclient

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

// optionStep is the write timeout and ping interval of
// TestWriteTimeoutAndPingIntervalOptions, the values ADR-112's measurement
// used, so that no test waits on nats.go's one-minute write timeout or
// natsclient's 30 s ping.
const optionStep = 300 * time.Millisecond

// WithWriteTimeout ends a publish the server is not reading. At nats.go v1.55.0
// the write it ends partway closes the socket and nats.go reconnects, so the
// echo arrives after a reconnect (this test, and the measurement recorded in
// ADR-112). The ping interval is set too, as in that measurement; at nats.go
// v1.54.0 it was what found the connection stale (ADR-112).
func TestWriteTimeoutAndPingIntervalOptions(t *testing.T) {
	t.Run("a held write fails, then the connection carries an echo", func(t *testing.T) {
		client, proxy := newHeldClient(t, WithWriteTimeout(optionStep), WithPingInterval(optionStep))
		echo := startEchoResponder(t, "nats://"+proxy.server)
		conn := client.GetConnection()
		start := time.Now()
		published := holdPublish(t, client, proxy)

		err := within(t, published, "the held publish")
		require.ErrorIs(t, err, os.ErrDeadlineExceeded)
		// A client that ignored the option would end the write too, at nats.go's one-minute default.
		require.Less(t, time.Since(start), nats.DefaultFlusherTimeout, "the write ended at the option's timeout")

		proxy.resume()
		// A request lost across the reconnect ends at the request's default timeout, and the poll
		// tries again; go test -timeout bounds the whole wait.
		reply, err := probe.Await(t.Context(), func(ctx context.Context) (string, error) {
			data, err := client.RequestClassified(ctx, echo, []byte("t9"), 0)
			return string(data), err
		}, func(reply string) bool { return reply == "t9" })
		require.NoError(t, err, "the connection carried no echo after the proxy read again: %q", reply)
		require.Positive(t, conn.Stats().Reconnects, "the echo succeeded without a reconnect")
	})

	t.Run("each option refuses a value that is not positive", func(t *testing.T) {
		for _, d := range []time.Duration{0, -time.Second} {
			for _, tc := range []struct {
				option ClientOption
				says   string
			}{
				{WithWriteTimeout(d), "write timeout"},
				{WithPingInterval(d), "ping interval"},
			} {
				client, err := NewClient("nats://unused", tc.option)
				require.Nil(t, client)
				require.True(t, errs.IsInvalid(err), "%s %v: not refused as invalid: %v", tc.says, d, err)
				require.ErrorContains(t, err, tc.says)
			}
		}
	})
}

// startEchoResponder connects to url and answers each request on the subject
// it returns with the request's own data.
func startEchoResponder(t *testing.T, url string) string {
	t.Helper()
	const subject = "natsclient.t9.echo"
	responder, err := nats.Connect(url)
	require.NoError(t, err)
	t.Cleanup(responder.Close)
	_, err = responder.Subscribe(subject, func(m *nats.Msg) { _ = m.Respond(m.Data) })
	require.NoError(t, err)
	require.NoError(t, responder.Flush())
	return subject
}
