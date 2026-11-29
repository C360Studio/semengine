//go:build integration

package graphview

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/kvwatch"
)

// stoppedWhileOpeningRuns is how many Runs TestRunStoppedWhileItsWatchOpens stops while their watch
// opens.
const stoppedWhileOpeningRuns = 200

// TestRunStoppedWhileItsWatchOpens ends Run's context the moment the server's reply to the watch's
// consumer-create request reaches nats.go, so the context ends inside WatchAll, after the consumer
// exists and before WatchAll has installed the handler that closes the update channel. Were that
// context the watch's, nats.go would unsubscribe the watch on its own, and when its delivery exited
// before the handler was installed the channel would never close: Run would wait out
// kvwatch.DrainBudget and return ErrDeliveryOpen. Every Run must return the cancellation alone.
//
// On an unloaded host nats.go v1.55.0 installs the handler first almost every time; a
// runtime.Gosched() added to jetstream/kv.go between its Subscribe and SetClosedHandler calls makes
// the other order common enough for this test to fail when the view opens its watch under ctx.
func TestRunStoppedWhileItsWatchOpens(t *testing.T) {
	var cancelRun atomic.Pointer[context.CancelFunc]
	nc := natsfixture.Open(t, shared.Reset(t), openConn)
	js, err := jetstream.New(nc, jetstream.WithClientTrace(&jetstream.ClientTrace{
		ResponseReceived: func(subject string, _ []byte, _ nats.Header) {
			if strings.Contains(subject, ".CONSUMER.CREATE.") {
				if cancel := cancelRun.Load(); cancel != nil {
					(*cancel)()
				}
			}
		},
	}))
	require.NoError(t, err)
	kv, err := js.CreateKeyValue(t.Context(), jetstream.KeyValueConfig{Bucket: viewBucket})
	require.NoError(t, err)

	open, firstOpen := 0, error(nil)
	for range stoppedWhileOpeningRuns {
		view, err := New[*itRecord](kv, decodeITRecord)
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(t.Context())
		cancelRun.Store(&cancel)
		runErr := view.Run(ctx)
		cancelRun.Store(nil)
		cancel()
		switch {
		case errors.Is(runErr, kvwatch.ErrDeliveryOpen):
			if open == 0 {
				firstOpen = runErr
			}
			open++
		case !errors.Is(runErr, context.Canceled):
			t.Fatalf("Run = %v; want context.Canceled", runErr)
		}
	}
	t.Logf("%d of %d Runs stopped while their watch opened returned ErrDeliveryOpen", open, stoppedWhileOpeningRuns)
	if open != 0 {
		t.Errorf("%d of %d Runs returned ErrDeliveryOpen; want 0; the first:\n%v", open, stoppedWhileOpeningRuns, firstOpen)
	}
}

// openConn connects a bare nats.go connection, so the test can build its own JetStream context.
func openConn(_ context.Context, url string) (*nats.Conn, func(context.Context) error, error) {
	nc, err := nats.Connect(url, nats.MaxReconnects(0))
	if err != nil {
		return nil, nil, err
	}
	return nc, func(context.Context) error { nc.Close(); return nil }, nil
}
