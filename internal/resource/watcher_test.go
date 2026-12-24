package resource

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Every test whose outcome depends on the Watcher's timers runs inside a synctest bubble, where
// those timers use a fake clock: time advances only when every goroutine in the bubble is blocked,
// so no test paces itself on the real clock.

func TestWatcher_WaitForStartup_ImmediateSuccess(t *testing.T) {
	// Inside the bubble the 5 s deadline is on the fake clock, so it cannot end a correct run on a
	// slow host.
	synctest.Test(t, func(t *testing.T) {
		// Resource available immediately
		checkFn := func(_ context.Context) error {
			return nil
		}

		w := NewWatcher("test-resource", checkFn, DefaultConfig())

		// Own deadline: the bubble's fake clock drives it
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := w.WaitForStartup(ctx); err != nil {
			t.Errorf("WaitForStartup with an available resource = %v, want nil", err)
		}
	})
}

func TestWatcher_WaitForStartup_EventualSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Resource becomes available after 3 attempts
		var attempts atomic.Int32
		checkFn := func(_ context.Context) error {
			if attempts.Add(1) < 3 {
				return errors.New("not ready")
			}
			return nil
		}

		cfg := DefaultConfig()
		cfg.StartupInterval = 10 * time.Millisecond // Fast for testing
		w := NewWatcher("test-resource", checkFn, cfg)

		// Own deadline: the bubble's fake clock drives it
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := w.WaitForStartup(ctx); err != nil {
			t.Errorf("WaitForStartup after eventual availability = %v, want nil", err)
		}

		if attempts.Load() != 3 {
			t.Errorf("expected 3 attempts, got %d", attempts.Load())
		}
	})
}

func TestWatcher_WaitForStartup_ExhaustsAttempts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Resource never becomes available; each check fails for a reason of its own.
		reasons := []error{errors.New("first"), errors.New("second"), errors.New("third")}
		checks := 0
		checkFn := func(_ context.Context) error {
			checks++
			return reasons[checks-1]
		}

		cfg := DefaultConfig()
		cfg.StartupAttempts = 3
		cfg.StartupInterval = 10 * time.Millisecond
		var logs bytes.Buffer
		cfg.Logger = slog.New(slog.NewTextHandler(&logs, nil))
		w := NewWatcher("test-resource", checkFn, cfg)

		// Own deadline: the bubble's fake clock drives it
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		err := w.WaitForStartup(ctx)
		if !errors.Is(err, reasons[2]) || errors.Is(err, reasons[1]) {
			t.Errorf("WaitForStartup = %v, want the last check's error, %v", err, reasons[2])
		}
		if checks != 3 {
			t.Errorf("checks = %d, want 3", checks)
		}
		if !strings.Contains(logs.String(), "attempts=3 error=third") {
			t.Errorf("log %q does not carry the attempts and the last check's error", logs.String())
		}
	})
}

func TestWatcher_WaitForStartup_ContextCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Context cancelled during startup
		notReady := errors.New("not ready")
		checkFn := func(_ context.Context) error {
			return notReady
		}

		cfg := DefaultConfig()
		cfg.StartupAttempts = 100 // Many attempts
		cfg.StartupInterval = 50 * time.Millisecond
		w := NewWatcher("test-resource", checkFn, cfg)

		// Own deadline: the bubble's fake clock drives it
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()

		start := time.Now()
		err := w.WaitForStartup(ctx)
		elapsed := time.Since(start)

		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, notReady) {
			t.Errorf("WaitForStartup = %v, want the context's error and the check's", err)
		}

		// Should have returned at the context's deadline, not waited for all attempts
		// (100 × 50ms). On the bubble's clock the deadline is exact.
		if elapsed != 100*time.Millisecond {
			t.Errorf("expected return at the 100ms deadline, took %v", elapsed)
		}
	})
}

// TestWatcher_WaitForStartup_UnansweredCheck: a check that never returns by itself, as a request
// nobody answers, is ended after 5 s and tried again, and its own timeout is the reason reported.
// A check that the end of the wait cut short does not hide what the check before it found.
func TestWatcher_WaitForStartup_UnansweredCheck(t *testing.T) {
	notReady := errors.New("not ready")
	unanswered := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	for _, tc := range []struct {
		name       string
		checks     []func(context.Context) error
		wantTook   time.Duration
		wantReason error
		notWant    error
	}{
		{"the next check succeeds", []func(context.Context) error{
			unanswered, func(context.Context) error { return nil },
		}, 5500 * time.Millisecond, nil, context.DeadlineExceeded},
		{"an unanswered check is the latest reason", []func(context.Context) error{
			func(context.Context) error { return notReady }, unanswered, unanswered,
		}, 8 * time.Second, context.DeadlineExceeded, notReady},
		{"the wait's end hides no earlier reason", []func(context.Context) error{
			unanswered, func(context.Context) error { return notReady }, unanswered,
		}, 8 * time.Second, notReady, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				checks := 0
				w := NewWatcher("test-resource", func(ctx context.Context) error {
					checks++
					return tc.checks[checks-1](ctx)
				}, DefaultConfig())

				// Own deadline: the bubble's fake clock drives it
				ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
				defer cancel()
				start := time.Now()
				err := w.WaitForStartup(ctx)
				if took := time.Since(start); took != tc.wantTook {
					t.Errorf("the wait took %s, want %s", took, tc.wantTook)
				}
				if checks != len(tc.checks) {
					t.Errorf("checks = %d, want %d", checks, len(tc.checks))
				}
				if !errors.Is(err, tc.wantReason) {
					t.Errorf("WaitForStartup = %v, want one matching %v", err, tc.wantReason)
				}
				if errors.Is(err, tc.notWant) {
					t.Errorf("WaitForStartup = %v, want none matching %v", err, tc.notWant)
				}
			})
		})
	}
}

// TestWatcher_WaitForStartup_OnlyTheContextEnded: when no check failed for a reason of its own, the
// error is the context's alone.
func TestWatcher_WaitForStartup_OnlyTheContextEnded(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w := NewWatcher("test-resource", func(ctx context.Context) error { return ctx.Err() }, DefaultConfig())
	if err := w.WaitForStartup(ctx); err != context.Canceled {
		t.Errorf("WaitForStartup = %v, want context.Canceled itself", err)
	}
}

func TestWatcher_Name(t *testing.T) {
	checkFn := func(_ context.Context) error {
		return nil
	}

	w := NewWatcher("my-resource", checkFn, DefaultConfig())

	if w.Name() != "my-resource" {
		t.Errorf("expected name 'my-resource', got '%s'", w.Name())
	}
}

func TestWatcher_ConfigDefaults(t *testing.T) {
	checkFn := func(_ context.Context) error {
		return nil
	}

	// Empty config should get defaults
	w := NewWatcher("test", checkFn, Config{})

	if w.startupAttempts != 10 {
		t.Errorf("expected startupAttempts=10, got %d", w.startupAttempts)
	}
	if w.startupInterval != 500*time.Millisecond {
		t.Errorf("expected startupInterval=500ms, got %v", w.startupInterval)
	}
}

// TestWatcher_WaitForStartup_NilContextRefused: WaitForStartup(nil) returns an error and calls no
// check.
func TestWatcher_WaitForStartup_NilContextRefused(t *testing.T) {
	var checks atomic.Int32
	w := NewWatcher("nil", func(context.Context) error {
		checks.Add(1)
		return nil
	}, DefaultConfig())

	var nilCtx context.Context // the nil context is the input under test
	if err := w.WaitForStartup(nilCtx); err == nil {
		t.Fatal("WaitForStartup(nil) = nil, want an error")
	}
	if got := checks.Load(); got != 0 {
		t.Fatalf("checks after WaitForStartup(nil) = %d, want 0", got)
	}
}
