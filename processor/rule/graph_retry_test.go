package rule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
)

// notStarted is graph-ingest's refusal before its start has completed, as its
// two clients return it.
func notStarted() error {
	return fmt.Errorf("%w: %w", errs.ErrNotStarted, errs.ClassifiedCode(errs.ErrorTransient, "", errors.New("refused")))
}

// Requirement: rule-processor/"What proves that graph-ingest did nothing",
// scenario "A request that may have arrived", and the requirements on the wait's
// limit and its end. Every time here is the bubble's clock.
func TestGraphRetry(t *testing.T) {
	const limit = 15 * time.Second
	newRetry := func() *graphRetry { return &graphRetry{packID: testPackID, limit: limit} }
	// refuse is a request graph-ingest never takes; it counts its sends.
	refuse := func(sends *int) func() error {
		return func() error { *sends++; return nats.ErrNoResponders }
	}

	for _, tc := range []struct {
		name string
		err  error
		// again: the request is sent a second time.
		again bool
	}{
		{"no responder", nats.ErrNoResponders, true},
		{"no responder, from the mutation client", &graphmutation.TransportError{
			Outcome: graphmutation.TransportUnavailable, Err: nats.ErrNoResponders}, true},
		{"not connected", fmt.Errorf("read: %w", natsclient.ErrNotConnected), true},
		{"not started", notStarted(), true},
		{"not started, called commit-unknown by the typed client",
			projection.ClassifyMutationError(projection.MutationOperationReconcile, notStarted()), true},
		{"no reply in time", &graphmutation.TransportError{
			Outcome: graphmutation.TransportCommitUnknown, Err: context.DeadlineExceeded}, false},
		{"an unreadable reply", &graphmutation.TransportError{
			Outcome: graphmutation.TransportCommitUnknown, Err: errors.New("decode")}, false},
		{"a transient refusal with a code", errs.ClassifiedCode(errs.ErrorTransient, "internal", errors.New("refused")), false},
		{"a transient refusal the clients do not name", errs.ClassifiedCode(errs.ErrorTransient, "", errors.New("refused")), false},
		{"a revision mismatch", revisionMismatch(), false},
		{"an ended context", context.Canceled, false},
	} {
		t.Run("sent again/"+tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sends := 0
				err := newRetry().do(t.Context(), func() error {
					if sends++; sends == 1 {
						return tc.err
					}
					return nil
				})
				if tc.again {
					require.NoError(t, err)
					assert.Equal(t, 2, sends)
				} else {
					require.ErrorIs(t, err, tc.err)
					assert.Equal(t, 1, sends)
				}
			})
		})
	}

	t.Run("one limit for the requests of an outage", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			logs := captureLogs(t)
			retry := newRetry()
			began := time.Now()
			var first, second int
			ended := make(chan time.Duration, 2)
			send := func(sends *int) {
				assert.ErrorIs(t, retry.do(t.Context(), refuse(sends)), nats.ErrNoResponders)
				ended <- time.Since(began)
			}
			go send(&first)
			<-time.After(10 * time.Second) // the bubble's fake clock
			go send(&second)
			for range 2 {
				at := <-ended
				assert.GreaterOrEqual(t, at, limit)
				assert.LessOrEqual(t, at, limit+graphProbeInterval, "the limit counts from the outage's first refusal")
			}
			assert.Greater(t, first, second)
			assert.Greater(t, second, 1)

			third, from := 0, time.Now()
			require.ErrorIs(t, retry.do(t.Context(), refuse(&third)), nats.ErrNoResponders)
			assert.Equal(t, 1, third, "past the limit a request is sent once")
			assert.Zero(t, time.Since(from))
			assert.Equal(t, 1, strings.Count(logs.String(), "they wait and are sent again"), logs.String())
			assert.Equal(t, 1, strings.Count(logs.String(), "graph-ingest still does not take"), logs.String())
			assert.Equal(t, 2, strings.Count(logs.String(), "level=WARN"), logs.String())
			assert.Equal(t, 2, strings.Count(logs.String(), "pack_id="+testPackID), logs.String())
		})
	})

	// What a request past the limit, or one that waited, meets, and whether the
	// request after it waits its own limit.
	refusal := func(class errs.ErrorClass, code string) error {
		return errs.ClassifiedCode(class, code, errors.New("refused"))
	}
	for _, tc := range []struct {
		name   string
		waited bool
		err    error
		ends   bool
	}{
		{"a success", false, nil, true},
		{"entity not found", false, refusal(errs.ErrorInvalid, "entity_not_found"), true},
		{"a transient refusal with a code", false, refusal(errs.ErrorTransient, "internal"), true},
		{"a refusal made in this process", false, refusal(errs.ErrorInvalid, "invalid_request"), false},
		{"no reply in time", false, context.DeadlineExceeded, false},
		{"a refusal without a code, after a wait", true, errors.New("not a declared edge"), true},
		{"no reply in time, after a wait", true, context.DeadlineExceeded, false},
	} {
		t.Run("the outage ends/"+tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				retry, sends := newRetry(), 0
				if !tc.waited {
					require.Error(t, retry.do(t.Context(), refuse(&sends)))
				}
				sends = 0
				err := retry.do(t.Context(), func() error {
					if sends++; tc.waited && sends == 1 {
						return nats.ErrNoResponders
					}
					return tc.err
				})
				require.ErrorIs(t, err, tc.err)
				<-time.After(time.Hour) // the bubble's fake clock

				sends = 0
				require.Error(t, retry.do(t.Context(), refuse(&sends)))
				assert.Equal(t, tc.ends, sends > 1, "sent %d times", sends)
			})
		})
	}

	t.Run("a start that gave up", func(t *testing.T) {
		retry, sends := newRetry(), 0
		retry.giveUp()
		require.ErrorIs(t, retry.do(t.Context(), refuse(&sends)), nats.ErrNoResponders)
		assert.Equal(t, 1, sends)
	})

	for _, name := range []string{"the work's context ends", "input stops"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				retry, sends := newRetry(), 0
				stopped := make(chan struct{})
				retry.inputStopped = stopped
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				began := time.Now()
				ended := make(chan error, 1)
				go func() { ended <- retry.do(ctx, refuse(&sends)) }()
				synctest.Wait()
				require.Equal(t, 1, sends)
				if name == "input stops" {
					close(stopped)
				} else {
					cancel()
				}
				require.ErrorIs(t, <-ended, nats.ErrNoResponders, "the request's own error")
				assert.Equal(t, 1, sends)
				assert.Zero(t, time.Since(began))
				if name == "input stops" {
					logs := captureLogs(t)
					later := newRetry()
					later.inputStopped = stopped
					require.ErrorIs(t, later.do(ctx, refuse(&sends)), nats.ErrNoResponders)
					assert.Equal(t, 2, sends, "a later request does not begin to wait")
					assert.Empty(t, logs.String(), "and nothing says that it does")
				}
			})
		})
	}
}
