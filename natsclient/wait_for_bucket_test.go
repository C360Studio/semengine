package natsclient

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/c360studio/semengine/pkg/errs"
)

// TestWaitForBucket_EndsWithItsTimeoutOrContext: on a client that is not connected every lookup
// fails at once, so only the timeout or the caller's context ends the wait. The error says which,
// names the bucket, and carries the reason the lookups failed. The bubble's fake clock makes the
// moment the wait ends exact; the client was never connected, so no nats.go connection runs in it.
func TestWaitForBucket_EndsWithItsTimeoutOrContext(t *testing.T) {
	for _, tc := range []struct {
		name        string
		timeout     time.Duration
		cancelAfter time.Duration
		wantAfter   time.Duration
		want        error
		notWant     error
	}{
		{"timeout", 750 * time.Millisecond, time.Hour, 750 * time.Millisecond, context.DeadlineExceeded, context.Canceled},
		{"timeout under one interval", 100 * time.Millisecond, time.Hour, 100 * time.Millisecond, context.DeadlineExceeded, context.Canceled},
		{"cancelled", time.Hour, 1200 * time.Millisecond, 1200 * time.Millisecond, context.Canceled, context.DeadlineExceeded},
		{"cancelled before the call", time.Hour, 0, 0, context.Canceled, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, err := NewClient("nats://127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.cancelAfter == 0 {
					cancel()
				} else {
					defer time.AfterFunc(tc.cancelAfter, cancel).Stop()
				}

				start := time.Now()
				kv, err := client.WaitForBucket(ctx, "SOME_BUCKET", tc.timeout)
				took := time.Since(start)

				if err == nil || kv != nil {
					t.Fatalf("WaitForBucket = %v, %v; want an error and no bucket", kv, err)
				}
				if took != tc.wantAfter {
					t.Errorf("the wait took %s, want %s", took, tc.wantAfter)
				}
				if !errors.Is(err, tc.want) || errors.Is(err, tc.notWant) {
					t.Errorf("error %v: want one matching %v and not %v", err, tc.want, tc.notWant)
				}
				if !errors.Is(err, ErrNotConnected) {
					t.Errorf("error %v does not carry the lookups' reason, ErrNotConnected", err)
				}
				if !strings.Contains(err.Error(), `"SOME_BUCKET"`) {
					t.Errorf("error %q does not name the bucket", err)
				}
			})
		})
	}
}

// TestWaitForBucket_RefusesATimeoutThatAllowsNoWait: zero and negative timeouts are refused as
// invalid before any lookup, so the client's own state is not in the error.
func TestWaitForBucket_RefusesATimeoutThatAllowsNoWait(t *testing.T) {
	client, err := NewClient("nats://127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	for _, timeout := range []time.Duration{0, -time.Second} {
		kv, err := client.WaitForBucket(t.Context(), "SOME_BUCKET", timeout)
		if kv != nil || !errs.IsInvalid(err) {
			t.Errorf("WaitForBucket with timeout %s = %v, %v; want an invalid-class refusal", timeout, kv, err)
		}
		if errors.Is(err, ErrNotConnected) {
			t.Errorf("WaitForBucket with timeout %s looked the bucket up: %v", timeout, err)
		}
	}
}
