package resource

import (
	"context"
	"errors"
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

		if !w.WaitForStartup(ctx) {
			t.Error("expected WaitForStartup to return true when resource is available")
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

		if !w.WaitForStartup(ctx) {
			t.Error("expected WaitForStartup to return true after eventual availability")
		}

		if attempts.Load() != 3 {
			t.Errorf("expected 3 attempts, got %d", attempts.Load())
		}
	})
}

func TestWatcher_WaitForStartup_ExhaustsAttempts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Resource never becomes available
		checkFn := func(_ context.Context) error {
			return errors.New("never ready")
		}

		cfg := DefaultConfig()
		cfg.StartupAttempts = 3
		cfg.StartupInterval = 10 * time.Millisecond
		w := NewWatcher("test-resource", checkFn, cfg)

		// Own deadline: the bubble's fake clock drives it
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if w.WaitForStartup(ctx) {
			t.Error("expected WaitForStartup to return false when attempts exhausted")
		}
	})
}

func TestWatcher_WaitForStartup_ContextCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Context cancelled during startup
		checkFn := func(_ context.Context) error {
			return errors.New("not ready")
		}

		cfg := DefaultConfig()
		cfg.StartupAttempts = 100 // Many attempts
		cfg.StartupInterval = 50 * time.Millisecond
		w := NewWatcher("test-resource", checkFn, cfg)

		// Own deadline: the bubble's fake clock drives it
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()

		start := time.Now()
		result := w.WaitForStartup(ctx)
		elapsed := time.Since(start)

		if result {
			t.Error("expected WaitForStartup to return false when context cancelled")
		}

		// Should have returned at the context's deadline, not waited for all attempts
		// (100 × 50ms). On the bubble's clock the deadline is exact.
		if elapsed != 100*time.Millisecond {
			t.Errorf("expected return at the 100ms deadline, took %v", elapsed)
		}
	})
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

// TestWatcher_WaitForStartup_NilContextRefused: WaitForStartup(nil) returns false and calls no
// check.
func TestWatcher_WaitForStartup_NilContextRefused(t *testing.T) {
	var checks atomic.Int32
	w := NewWatcher("nil", func(context.Context) error {
		checks.Add(1)
		return nil
	}, DefaultConfig())

	var nilCtx context.Context // the nil context is the input under test
	if w.WaitForStartup(nilCtx) {
		t.Fatal("WaitForStartup(nil) = true, want false")
	}
	if got := checks.Load(); got != 0 {
		t.Fatalf("checks after WaitForStartup(nil) = %d, want 0", got)
	}
}
