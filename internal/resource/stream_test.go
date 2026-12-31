package resource

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/pkg/errs"
)

// lookups stands in for JetStream. Lookup n, from 0, returns answer(ctx, n); at holds when each one
// was made, counted from start.
type lookups struct {
	jetstream.JetStream
	answer   func(ctx context.Context, n int) error
	start    time.Time
	at       []time.Duration
	contexts []context.Context
}

func (l *lookups) Stream(ctx context.Context, name string) (jetstream.Stream, error) {
	if name != "ORDERS" {
		return nil, fmt.Errorf("lookup of %q, want ORDERS", name)
	}
	l.at = append(l.at, time.Since(l.start))
	l.contexts = append(l.contexts, ctx)
	return nil, l.answer(ctx, len(l.at)-1)
}

// waitForOrders runs WaitForStream for ORDERS and checks that every lookup got ctx itself.
func waitForOrders(ctx context.Context, t *testing.T, answer func(ctx context.Context, n int) error) (*lookups, error) {
	t.Helper()
	l := &lookups{answer: answer, start: time.Now()}
	err := WaitForStream(ctx, l, "orders-reader", "ORDERS")
	for n, got := range l.contexts {
		if got != ctx {
			t.Errorf("lookup %d got a context other than the caller's", n)
		}
	}
	return l, err
}

// TestWaitForStream_LookupsRunOut: 30 lookups at fixed times, and an error that carries the last
// one's.
func TestWaitForStream_LookupsRunOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var answers []error
		l, err := waitForOrders(t.Context(), t, func(_ context.Context, n int) error {
			answers = append(answers, fmt.Errorf("answer %d", n))
			return answers[n]
		})

		want := []time.Duration{0, 100 * time.Millisecond, 300 * time.Millisecond, 700 * time.Millisecond,
			1500 * time.Millisecond, 3100 * time.Millisecond}
		for len(want) < 30 {
			want = append(want, want[len(want)-1]+2*time.Second)
		}
		if !slices.Equal(l.at, want) {
			t.Fatalf("lookups at %v, want %v", l.at, want)
		}
		if took := time.Since(l.start); took != 51100*time.Millisecond {
			t.Errorf("the wait took %s, want 51.1s: no pause after the last lookup", took)
		}
		if !errors.Is(err, answers[29]) || errors.Is(err, answers[28]) {
			t.Errorf("error %v, want one matching the last lookup's only, %v", err, answers[29])
		}
		if !errors.Is(err, errs.ErrStorageUnavailable) {
			t.Errorf("error %v does not match errs.ErrStorageUnavailable", err)
		}
		var classified *errs.ClassifiedError
		if !errors.As(err, &classified) || classified.Class != errs.ErrorTransient {
			t.Errorf("error %v is not classified transient", err)
		} else if classified.Component != "orders-reader" || classified.Operation != "waitForStream" {
			t.Errorf("error of %q, operation %q; want the caller's name, orders-reader, and waitForStream",
				classified.Component, classified.Operation)
		}
		if err == nil || !strings.Contains(err.Error(), "ORDERS") || !strings.Contains(err.Error(), "answer 29") {
			t.Errorf("error %v, want its text to give the stream and the last lookup's error", err)
		}
	})
}

// TestWaitForStream_Appears: the wait ends with nil at the first lookup that finds the stream.
func TestWaitForStream_Appears(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, err := waitForOrders(t.Context(), t, func(_ context.Context, n int) error {
			if n < 2 {
				return jetstream.ErrStreamNotFound
			}
			return nil
		})
		if err != nil || len(l.at) != 3 {
			t.Errorf("WaitForStream = %v after %d lookups, want nil after 3", err, len(l.at))
		}
	})
}

// TestWaitForStream_ContextEnds: the error matches the context's, and the last failure that the
// context did not cause. The first lookup is made at 0 and the second at 100 ms.
func TestWaitForStream_ContextEnds(t *testing.T) {
	missing := func(context.Context) error { return jetstream.ErrStreamNotFound }
	timedOut := func(context.Context) error { return context.DeadlineExceeded }
	interrupted := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	type lookup = func(context.Context) error
	for _, tc := range []struct {
		name     string
		lookups  []lookup
		after    time.Duration
		deadline bool // the context ends by its deadline rather than by cancellation
		want     []error
		notWant  []error
	}{
		{"cancelled during a lookup", []lookup{missing, interrupted}, time.Second, false,
			[]error{context.Canceled, jetstream.ErrStreamNotFound}, []error{context.DeadlineExceeded}},
		{"deadline during a lookup", []lookup{missing, interrupted}, time.Second, true,
			[]error{context.DeadlineExceeded, jetstream.ErrStreamNotFound}, []error{context.Canceled}},
		{"cancelled during a pause", []lookup{missing}, 50 * time.Millisecond, false,
			[]error{context.Canceled, jetstream.ErrStreamNotFound}, []error{context.DeadlineExceeded}},
		{"deadline during a pause", []lookup{missing}, 50 * time.Millisecond, true,
			[]error{context.DeadlineExceeded, jetstream.ErrStreamNotFound}, []error{context.Canceled}},
		{"no lookup failed by itself", []lookup{interrupted}, time.Second, false,
			[]error{context.Canceled}, []error{context.DeadlineExceeded, jetstream.ErrStreamNotFound}},
		{"a lookup timed out by itself", []lookup{timedOut, interrupted}, time.Second, false,
			[]error{context.Canceled, context.DeadlineExceeded}, []error{jetstream.ErrStreamNotFound}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				if tc.deadline {
					// Own deadline: the bubble's fake clock drives it
					ctx, cancel = context.WithTimeout(t.Context(), tc.after)
				} else {
					defer time.AfterFunc(tc.after, cancel).Stop()
				}
				defer cancel()

				l, err := waitForOrders(ctx, t, func(ctx context.Context, n int) error { return tc.lookups[n](ctx) })

				if took := time.Since(l.start); took != tc.after || len(l.at) != len(tc.lookups) {
					t.Errorf("%d lookups in %s, want %d in %s", len(l.at), took, len(tc.lookups), tc.after)
				}
				for _, want := range tc.want {
					if !errors.Is(err, want) {
						t.Errorf("error %v does not match %v", err, want)
					}
				}
				for _, not := range append(tc.notWant, errs.ErrStorageUnavailable) {
					if errors.Is(err, not) {
						t.Errorf("error %v matches %v", err, not)
					}
				}
				if err == nil || !strings.Contains(err.Error(), "ORDERS") {
					t.Errorf("error %v does not name the stream", err)
				}
				if hasCause := err != nil && strings.Contains(err.Error(), "last lookup"); hasCause != (len(tc.want) == 2) {
					t.Errorf("error %v: names a last lookup %t, want %t", err, hasCause, len(tc.want) == 2)
				}
			})
		})
	}
}

// TestWaitForStream_NilContextRefused: a nil context is an error, and no lookup is made.
func TestWaitForStream_NilContextRefused(t *testing.T) {
	var nilCtx context.Context // the nil context is the input under test
	l, err := waitForOrders(nilCtx, t, func(context.Context, int) error { return nil })
	if err == nil || len(l.at) != 0 {
		t.Errorf("WaitForStream(nil) = %v after %d lookups, want an error and none", err, len(l.at))
	}
}
