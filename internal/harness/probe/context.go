package probe

import (
	"context"
	"time"
)

// WithoutDefaultTimeout returns parent with a deadline an hour away, and its cancel function. The hour is not a time
// limit: go test -timeout ends the package long before it. A test passes this context to a call that does not wait on
// a context with no deadline, such as t.Context():
//
//   - nats.go ends a JetStream call after 5 s of its own when the context has no deadline (v1.56.0,
//     jetstream.wrapContextWithoutDeadline), so a loaded machine fails the test before the work is wrong (#999).
//   - nats.go's Conn.FlushWithContext refuses a context with no deadline (nats.ErrNoDeadlineContext).
//   - natsfixture's Restart and RestartAfter ask the caller for a bounded context.
//
// Limits that do not depend on the context stay, such as natsclient.KVStore's 5 s per operation. Cleanup takes a
// short limit instead.
func WithoutDefaultTimeout(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, time.Hour)
}
