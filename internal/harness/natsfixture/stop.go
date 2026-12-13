package natsfixture

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// Stop closes the fixture's connection and removes its container, under the caller's context.
// Removing the container removes every stream, bucket and consumer in it, so Stop deletes none of
// them first and needs no answer from the server. Once Stop begins the fixture holds no
// connection, so it creates nothing more and Restart refuses.
//
// Stop returns nil only when Docker reported the container removed. If ctx ends first, or the
// removal fails, Stop returns the error and keeps what it has not released; a later Stop retries.
// The fixture never substitutes its own timeout for ctx. Stop on a fixture with nothing held
// (never started, a start that rolled back cleanly, or already stopped) returns nil without any
// call.
//
// With EvidenceEnv set, Stop first keeps a snapshot of the server's log and JetStream state, so a
// test that stops its own server and then fails, or failed before stopping it, still leaves
// evidence: the cleanup New registered writes the snapshot if the test failed.
func (f *Fixture) Stop(ctx context.Context) error {
	return f.stop(ctx, true)
}

// stop is Stop; snapshot says whether to keep the evidence snapshot first. The cleanups that
// already kept a failed test's evidence pass false.
func (f *Fixture) stop(ctx context.Context, snapshot bool) error {
	if ctx == nil {
		return errors.New("natsfixture: Stop with a nil context")
	}
	if len(f.remaining()) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("natsfixture: stop not begun: %w", err)
	}

	if snapshot && os.Getenv(EvidenceEnv) != "" {
		f.mu.Lock()
		c, id, url := f.container, f.containerID, f.url
		f.mu.Unlock()
		if c != nil {
			f.takeSnapshot(ctx, c, id, url)
		}
	}

	f.mu.Lock()
	nc, c, id := f.nc, f.container, f.containerID
	f.nc, f.js = nil, nil
	f.mu.Unlock()
	if nc != nil {
		nc.Close()
	}
	if c == nil {
		return nil
	}
	if err := c.Terminate(ctx); err != nil {
		return fmt.Errorf("natsfixture: stop container %s: %w", shortID(id), err)
	}
	f.mu.Lock()
	f.container, f.containerID = nil, ""
	f.mu.Unlock()
	return nil
}

// remaining lists what the fixture still holds, in Stop's order.
func (f *Fixture) remaining() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	if f.nc != nil {
		out = append(out, "connection")
	}
	if f.container != nil {
		out = append(out, "container "+shortID(f.containerID))
	}
	return out
}
