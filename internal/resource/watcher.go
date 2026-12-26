package resource

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// checkTimeout is when one check's context ends, so a check whose request is never answered is
// followed by another even when the wait's context has a later deadline.
const checkTimeout = 5 * time.Second

// Watcher waits, with bounded retries, for a resource to become available.
type Watcher struct {
	name    string
	checkFn func(ctx context.Context) error
	logger  *slog.Logger

	startupAttempts int
	startupInterval time.Duration
}

// Config holds configuration for a Watcher.
type Config struct {
	// StartupAttempts is the number of checks WaitForStartup makes (default: 10)
	StartupAttempts int

	// StartupInterval is the delay between startup retries (default: 500ms)
	StartupInterval time.Duration

	// Logger for watcher events (optional, uses slog.Default if nil)
	Logger *slog.Logger
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() Config {
	return Config{
		StartupAttempts: 10,
		StartupInterval: 500 * time.Millisecond,
	}
}

// NewWatcher creates a new resource watcher.
// The checkFn should return nil if the resource is available, error otherwise.
func NewWatcher(name string, checkFn func(ctx context.Context) error, cfg Config) *Watcher {
	// Apply defaults
	if cfg.StartupAttempts <= 0 {
		cfg.StartupAttempts = 10
	}
	if cfg.StartupInterval <= 0 {
		cfg.StartupInterval = 500 * time.Millisecond
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	return &Watcher{
		name:            name,
		checkFn:         checkFn,
		logger:          cfg.Logger,
		startupAttempts: cfg.StartupAttempts,
		startupInterval: cfg.StartupInterval,
	}
}

// WaitForStartup blocks until the resource is available and returns nil, or returns why it is not
// once the attempts are used up or ctx ends. Each check gets a context that ends after 5 s.
// Nothing cuts a check short: one that does not return when its context ends holds the wait.
//
// When the attempts are used up the error is the last check's. When ctx ended it is ctx's error,
// joined by the last check's when that check failed for a reason of its own; errors.Is matches both.
//
// A nil context is refused without calling the check.
func (w *Watcher) WaitForStartup(ctx context.Context) error {
	if ctx == nil {
		return errors.New("nil context")
	}

	var reason error
	attempt := 1
wait:
	for ; ; attempt++ {
		err := w.check(ctx)
		if err == nil {
			w.logger.Info("resource available",
				"resource", w.name,
				"attempt", attempt)
			return nil
		}
		// A check that failed only because ctx ended says nothing about the resource, so it does
		// not replace what an earlier check found.
		if ctxErr := ctx.Err(); ctxErr == nil || !errors.Is(err, ctxErr) {
			reason = err
		}
		if attempt >= w.startupAttempts {
			break
		}
		select {
		case <-ctx.Done():
			break wait
		case <-time.After(w.startupInterval):
		}
	}

	err := reason
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = ctxErr
		if reason != nil {
			err = fmt.Errorf("%w; last check: %w", ctxErr, reason)
		}
	}
	w.logger.Info("resource not available",
		"resource", w.name,
		"attempts", attempt,
		"error", err)
	return err
}

// check runs the check once, under a context that ends after checkTimeout.
func (w *Watcher) check(ctx context.Context) error {
	checkCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	return w.checkFn(checkCtx)
}

// Name returns the resource name.
func (w *Watcher) Name() string {
	return w.name
}
