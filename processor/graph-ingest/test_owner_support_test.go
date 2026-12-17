package graphingest

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/pkg/errs"
)

type graphIngestTestOwner struct {
	component   *Component
	cancelStart context.CancelFunc
	attempted   bool
	transferred bool
}

func newGraphIngestTestOwner(c *Component) *graphIngestTestOwner {
	return &graphIngestTestOwner{component: c}
}

func (o *graphIngestTestOwner) startContext(parent context.Context) context.Context {
	ctx, cancel := context.WithCancel(parent)
	o.cancelStart = cancel
	return ctx
}

func (o *graphIngestTestOwner) stop(operationCtx context.Context) error {
	if o.attempted {
		return errors.New("graph-ingest fixture Stop already attempted")
	}
	o.attempted = true // A returned error or panic never grants an implicit second attempt.
	if o.cancelStart != nil {
		// The fixture keeps its Start context live until Stop; ADR-113 does not
		// require it, and it does no harm.
		defer o.cancelStart()
	}
	// Test bodies and cleanups both stop through here, and the owner's tests require Stop to get a fresh context with a
	// deadline, so it gets one that cannot end before go test -timeout.
	stopCtx, cancelStop := probe.WithoutDefaultTimeout(context.WithoutCancel(operationCtx))
	defer cancelStop()
	stopErr := o.component.Stop(stopCtx)
	if err := stopCtx.Err(); err != nil {
		stopErr = errors.Join(stopErr, fmt.Errorf("graph-ingest terminal context ended: %w", err))
	}
	if err := operationCtx.Err(); err != nil {
		stopErr = errors.Join(stopErr, fmt.Errorf("graph-ingest operation authority ended before controlled Stop: %w", err))
	}
	return stopErr
}

func (o *graphIngestTestOwner) finish(operationCtx context.Context, t *testing.T) {
	t.Helper()
	if o.attempted {
		return
	}
	if err := o.stop(operationCtx); err != nil {
		t.Errorf("graph-ingest terminal cleanup: %v", err)
	}
}

func (o *graphIngestTestOwner) provisionalFinish(operationCtx context.Context, t *testing.T) {
	t.Helper()
	if !o.transferred {
		o.finish(operationCtx, t)
	}
}

func (o *graphIngestTestOwner) transfer() {
	o.transferred = true
}

// startGuardAcquiringNothing puts c's lifecycle guard where a running component's is:
// one Start admitted, holding something to release, so the next Stop runs c's
// cleanup. The guard keeps its state to itself, so the state is reached through its
// Start, with a start function that acquires nothing.
func startGuardAcquiringNothing(tb testing.TB, c *Component) {
	tb.Helper()
	if err := c.lifecycle.Initialize(); err != nil {
		tb.Fatalf("lifecycle Initialize: %v", err)
	}
	if err := c.lifecycle.Start(tb.Context(), func(context.Context) error { return nil }, c.release); err != nil {
		tb.Fatalf("guard Start that acquires nothing: %v", err)
	}
}

// leaveGuardCleanupPending puts c's lifecycle guard where a component's is whose Start
// failed and whose rollback failed: the guard is used, and the next Stop runs c's
// cleanup (guard.go's Start). The guard runs the one cleanup Start was given, so that
// cleanup fails on its first call, the rollback, and runs c.release after that.
func leaveGuardCleanupPending(tb testing.TB, c *Component) {
	tb.Helper()
	errStart := errors.New("setup: start fails")
	errRollback := errors.New("setup: rollback fails")
	rolledBack := false // the guard runs the cleanup one call at a time
	if err := c.lifecycle.Initialize(); err != nil {
		tb.Fatalf("lifecycle Initialize: %v", err)
	}
	err := c.lifecycle.Start(tb.Context(),
		func(context.Context) error { return errStart },
		func(ctx context.Context) error {
			if !rolledBack {
				rolledBack = true
				return errRollback
			}
			return c.release(ctx)
		})
	if !errors.Is(err, errStart) || !errors.Is(err, errRollback) {
		tb.Fatalf("guard Start that fails with a failing rollback = %v, want both causes", err)
	}
}

// assertGuardUnused fails the test unless c's lifecycle guard is still unused: a
// following Start of the guard, with a start function that acquires nothing, is not
// refused with errs.ErrAlreadyStarted. The guard has no read-out, so this is the only
// way to see its state; it uses the guard up, so it is a test's last step.
func assertGuardUnused(tb testing.TB, c *Component) {
	tb.Helper()
	if err := c.lifecycle.Initialize(); err != nil {
		tb.Fatalf("lifecycle Initialize: %v", err)
	}
	err := c.lifecycle.Start(tb.Context(), func(context.Context) error { return nil }, c.release)
	if errors.Is(err, errs.ErrAlreadyStarted) {
		tb.Fatalf("lifecycle guard already used: a following Start = %v", err)
	}
	if err != nil {
		tb.Fatalf("following Start of the guard: %v", err)
	}
}
