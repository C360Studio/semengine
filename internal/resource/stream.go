package resource

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/retry"
)

// WaitForStream waits until js finds the stream called name, which another component may still be
// creating, and returns nil, or returns why it did not. It makes up to 30 lookups, 100 ms apart at
// first, the pause doubling up to 2 s. Each lookup gets ctx itself.
//
// When the lookups are used up the error names the stream, is transient, carries component, the
// caller's name, and the operation waitForStream in its fields, and matches
// errs.ErrStorageUnavailable and the last lookup's error. When ctx ended the wait it matches ctx's
// error, and the error of the last lookup that failed for a reason of its own, if one did.
//
// A nil context is refused without a lookup.
func WaitForStream(ctx context.Context, js jetstream.JetStream, component, name string) error {
	if ctx == nil {
		return errors.New("nil context")
	}
	var cause error
	err := retry.Do(ctx, retry.Config{
		MaxAttempts:  30,
		InitialDelay: 100 * time.Millisecond,
		MaxDelay:     2 * time.Second,
		Multiplier:   2,
	}, func() error {
		_, err := js.Stream(ctx, name)
		// A lookup that failed only because ctx ended says nothing about the stream, so it does not
		// replace what an earlier lookup found.
		if ctxErr := ctx.Err(); ctxErr == nil || !errors.Is(err, ctxErr) {
			cause = err
		}
		return err
	})
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr == nil || !errors.Is(err, ctxErr) {
		return errs.WrapTransient(fmt.Errorf("%w: %w", errs.ErrStorageUnavailable, err),
			component, "waitForStream", "wait for stream "+name)
	}
	if cause == nil {
		return fmt.Errorf("wait for stream %s: %w", name, err)
	}
	return fmt.Errorf("wait for stream %s: %w; last lookup: %w", name, err, cause)
}
