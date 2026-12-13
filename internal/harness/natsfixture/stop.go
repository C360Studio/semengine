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
// With EvidenceEnv set, Stop on a fixture from New first writes the server's log and JetStream
// state to the test's own evidence folder, so a test that stops its own server and then fails,
// times out, or failed before stopping it still leaves evidence. The cleanup New registered
// removes the folder if the test passed.
func (f *Fixture) Stop(ctx context.Context) error {
	return f.stop(ctx, true)
}

// stop is Stop; evidence says whether to write the evidence files first. The cleanups, which
// keep a failed test's evidence themselves, pass false.
func (f *Fixture) stop(ctx context.Context, evidence bool) error {
	if ctx == nil {
		return errors.New("natsfixture: Stop with a nil context")
	}
	if len(f.remaining()) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("natsfixture: stop not begun: %w", err)
	}

	if dir := os.Getenv(EvidenceEnv); evidence && dir != "" {
		f.mu.Lock()
		c, id, url, name := f.container, f.containerID, f.url, f.testName
		f.mu.Unlock()
		if c != nil && name != "" {
			f.writeProvisional(ctx, c, ownFolder(dir, name, id), url)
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
