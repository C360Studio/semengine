package resource

import (
	"context"
	"log/slog"
	"time"
)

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
	// StartupAttempts is the number of retries during WaitForStartup (default: 10)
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

// WaitForStartup blocks until the resource is available or startup attempts exhausted.
// Returns true if the resource is available, false once the attempts are used up
// or ctx ends.
//
// A nil context returns false without calling the check.
func (w *Watcher) WaitForStartup(ctx context.Context) bool {
	if ctx == nil {
		return false
	}

	for attempt := 1; attempt <= w.startupAttempts; attempt++ {
		if err := w.checkFn(ctx); err == nil {
			w.logger.Info("resource available",
				"resource", w.name,
				"attempt", attempt)
			return true
		}

		if attempt < w.startupAttempts {
			select {
			case <-ctx.Done():
				w.logger.Debug("startup wait cancelled",
					"resource", w.name,
					"attempt", attempt)
				return false
			case <-time.After(w.startupInterval):
				// Continue to next attempt
			}
		}
	}

	w.logger.Info("resource not available after startup attempts",
		"resource", w.name,
		"attempts", w.startupAttempts)
	return false
}

// Name returns the resource name.
func (w *Watcher) Name() string {
	return w.name
}
