//go:build integration

package graphingest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/internal/harness/prochost"
)

// TestGraphIngestTestOwnerWaitsForObservedClosure: the test owner's stop returns only
// after the component's Stop has joined its input, and keeps the Start authority live
// until then. The input is a real consumer whose callback the test holds
// (bindHeldInput, lifecycle_owner_test.go).
func TestGraphIngestTestOwnerWaitsForObservedClosure(t *testing.T) {
	setupCtx, cancelSetup := probe.WithoutDefaultTimeout(t.Context())
	defer cancelSetup()
	component, pause := newFixtureInputComponent(t)
	bindHeldInput(setupCtx, setupCtx, t, component, pause)
	startGuardAcquiringNothing(t, component) // the guard is in use, as a started component's is

	operationCtx := t.Context()
	owner := newGraphIngestTestOwner(component)
	startCtx := owner.startContext(operationCtx)
	stopDone := make(chan struct{})
	var stopErr error
	go func() {
		stopErr = owner.stop(operationCtx)
		close(stopDone)
	}()
	t.Cleanup(func() {
		pause.Release()
		joinCtx, cancelJoin := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancelJoin()
		select {
		case <-stopDone:
		case <-joinCtx.Done():
			t.Errorf("incomplete cleanup: concrete Stop did not join after the callback was released: %v", joinCtx.Err())
		}
	})
	awaitReleaseBegun(operationCtx, t, component)
	select {
	case <-stopDone:
		t.Fatalf("Stop returned while a consume callback is held: %v", stopErr)
	default:
	}
	if err := startCtx.Err(); err != nil {
		t.Fatalf("Start authority ended while the input's callback was held: %v", err)
	}
	pause.Release()
	select {
	case <-stopDone:
		if stopErr != nil {
			t.Fatalf("Stop after the callback returned: %v", stopErr)
		}
	case <-operationCtx.Done():
		t.Fatalf("Stop did not return after the callback returned: %v", operationCtx.Err())
	}
	if !errors.Is(startCtx.Err(), context.Canceled) {
		t.Fatalf("Start authority after joined Stop = %v, want canceled", startCtx.Err())
	}
}

// TestGraphIngestOwnerAssertionExitAndCleanupError runs each owner-child mode in a helper process
// and reads its test output: the mode's own failure text and witnesses, and no next phase, panic
// or race. Exit 1 alone would also accept an unrelated failure.
func TestGraphIngestOwnerAssertionExitAndCleanupError(t *testing.T) {
	for _, tt := range []struct {
		mode    string
		witness string
	}{
		{"setup-exit", "intentional setup assertion exit"},
		{"transfer-exit", "intentional caller assertion exit"},
		{"cleanup-error", "graph-ingest terminal cleanup: child terminal sentinel"},
		{"fence-error", "explicit terminal fence failed: child terminal sentinel"},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			child, err := prochost.Start(t, ownerChildHelper+tt.mode)
			if err != nil {
				t.Fatal(err)
			}
			status, err := child.Wait(t.Context())
			if err != nil {
				t.Fatalf("wait for the child: %v", err)
			}
			// The child runs one test; its failure, not a signal or another code, is exit 1.
			if status != (prochost.ExitStatus{Code: 1}) {
				t.Fatalf("child exit = %+v, want the test-failure code 1", status)
			}
			stdout, stderr, err := child.Output()
			if err != nil {
				t.Fatal(err)
			}
			output := append(stdout, stderr...)
			for _, text := range []string{tt.witness, "GRAPH_INGEST_CHILD_DRAIN_FINITE", "GRAPH_INGEST_CHILD_START_LIVE"} {
				if !strings.Contains(string(output), text) {
					t.Fatalf("child missing witness %q; output:\n%s", text, output)
				}
			}
			if tt.mode == "transfer-exit" && !strings.Contains(string(output), "GRAPH_INGEST_CHILD_TRANSFER_LIVE") {
				t.Fatalf("successful transfer was not observed before caller assertion; output:\n%s", output)
			}
			for _, forbidden := range []string{"panic:", "DATA RACE"} {
				if strings.Contains(string(output), forbidden) {
					t.Fatalf("child emitted forbidden %q; output:\n%s", forbidden, output)
				}
			}
			if tt.mode == "fence-error" && strings.Contains(string(output), "GRAPH_INGEST_CHILD_NEXT_PHASE") {
				t.Fatalf("failed explicit fence admitted the next phase; output:\n%s", output)
			}
		})
	}
}

// ownerChildHelper prefixes the name of each owner-child helper; the mode follows it.
const ownerChildHelper = "graph-ingest-owner-"

// ownerChildModes are the owner-child modes, one helper each.
var ownerChildModes = []string{"setup-exit", "transfer-exit", "cleanup-error", "fence-error"}

// runOwnerChildHelper runs the owner-child fixture for mode in a helper. A fixture that returns
// having failed ends with t.FailNow, so the test framework reports the failure and exits 1 before
// prochost.Helper's exit 0 could; one that passes still exits 0.
func runOwnerChildHelper(t *testing.T, mode string) {
	runOwnerChildFixture(t, mode)
	if t.Failed() {
		t.FailNow()
	}
}

// runOwnerChildFixture drives the test owner through mode inside a helper process.
func runOwnerChildFixture(t *testing.T, mode string) {
	operationCtx := t.Context()
	var startCtx context.Context
	drain := &graphIngestTestDrain{drain: func(stopCtx context.Context) error {
		if _, finite := stopCtx.Deadline(); !finite {
			return errors.New("child Stop received no deadline")
		}
		fmt.Println("GRAPH_INGEST_CHILD_DRAIN_FINITE")
		if startCtx.Err() != nil {
			return errors.New("child Start authority ended before Stop")
		}
		fmt.Println("GRAPH_INGEST_CHILD_START_LIVE")
		if mode == "cleanup-error" || mode == "fence-error" {
			return errors.New("child terminal sentinel")
		}
		return nil
	}}
	component := createTestComponent(t)
	component.subscriptions = []graphIngestCoreSubscription{drain}
	startGuardAcquiringNothing(t, component) // the guard is in use, as a started component's is
	owner := newGraphIngestTestOwner(component)
	startCtx = owner.startContext(operationCtx)
	switch mode {
	case "setup-exit":
		func() {
			defer owner.provisionalFinish(operationCtx, t)
			t.Fatal("intentional setup assertion exit")
		}()
	case "transfer-exit":
		transferred := func() *graphIngestTestOwner {
			defer owner.provisionalFinish(operationCtx, t)
			owner.transfer()
			return owner
		}()
		defer transferred.finish(operationCtx, t)
		if got := drain.called.Load(); got != 0 || startCtx.Err() != nil {
			t.Fatalf("transfer prematurely finalized fixture: drains=%d Start=%v", got, startCtx.Err())
		}
		fmt.Println("GRAPH_INGEST_CHILD_TRANSFER_LIVE")
		t.Fatal("intentional caller assertion exit")
	case "cleanup-error":
		defer owner.finish(operationCtx, t)
		return
	case "fence-error":
		if err := owner.stop(operationCtx); err != nil {
			t.Fatalf("explicit terminal fence failed: %v", err)
		}
	}
	fmt.Println("GRAPH_INGEST_CHILD_NEXT_PHASE")
}
