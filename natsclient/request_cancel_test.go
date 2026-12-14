package natsclient

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/retry"
)

// A caller that cancels while a request is in flight gets context.Canceled, on every request
// method. The responder blocks until the test lets it go, and the test cancels only once
// the responder has been entered, so the cancellation always lands while the attempt waits for its
// reply.
//
// The per-attempt timeout and the responder's handler timeout are an hour, so nothing but the
// cancellation can end the call: a call that ignored it hangs until go test -timeout instead of
// returning on a timer or on the responder's late reply. Each subtest has its own subject and
// responder, and the responder's release is a close, safe after the responder has exited or if it
// never ran.
func TestRequestCancelledInFlightRecordsNoFailure(t *testing.T) {
	c, err := NewClient(embeddedServerURL(t))
	require.NoError(t, err)
	c.requestHandlerTimeout = time.Hour
	require.NoError(t, c.Connect(t.Context()))
	closeInCleanup(t, c)

	cfg := retry.Config{MaxAttempts: 3, InitialDelay: time.Millisecond, MaxDelay: time.Millisecond, Multiplier: 1}
	for _, tc := range []struct {
		name string
		call func(ctx context.Context, subject string) error
	}{
		{"RequestWithHeaders", func(ctx context.Context, subject string) error {
			_, err := c.RequestWithHeaders(ctx, subject, nil, nil, time.Hour)
			return err
		}},
		{"RequestClassified", func(ctx context.Context, subject string) error {
			_, err := c.RequestClassified(ctx, subject, nil, time.Hour)
			return err
		}},
		{"RequestWithRetryClassified", func(ctx context.Context, subject string) error {
			_, err := c.RequestWithRetryClassified(ctx, subject, nil, time.Hour, cfg)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			subject := "cancel.inflight." + tc.name
			// entered holds one signal: the first invocation records its entry, a later one (a
			// retry the code under test should not make) never blocks on it.
			entered := make(chan struct{}, 1)
			release := make(chan struct{})
			sub, err := c.SubscribeForRequests(t.Context(), subject, func(ctx context.Context, _ []byte) ([]byte, error) {
				select {
				case entered <- struct{}{}:
				default:
				}
				select {
				case <-release:
				case <-ctx.Done():
				}
				return []byte("late"), nil
			})
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sub.Unsubscribe()) })
			require.NoError(t, c.GetConnection().FlushTimeout(10*time.Second))

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1) // buffered: the call never blocks on a test that has stopped waiting
			go func() { result <- tc.call(ctx, subject) }()
			select {
			case <-entered: // the request reached the responder and is waiting for its reply
			case err := <-result:
				close(release)
				t.Fatalf("the call returned before the responder was entered: %v", err)
			}
			cancel()
			err = <-result
			close(release) // lets the responder return

			require.ErrorIs(t, err, context.Canceled)
		})
	}
}
