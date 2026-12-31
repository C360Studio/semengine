// Package graphreply carries, on the error of a graph operation, when
// graph-ingest last replied to it. The error alone does not say: an operation
// can be refused in this process after a read that graph-ingest answered, and
// such a refusal looks like one made before anything was sent.
//
// The clients that read the replies mark the error (graph.ExactEntityReader,
// internal/graphmutation), and so does an operation that goes on after an
// answered read (pkg/projection, pkg/lifecycle, processor/rule). A failure with
// no reply, such as a timeout or a lost connection, is never marked, and nor is
// graph-ingest's refusal before its start has completed.
package graphreply

import (
	"errors"
	"time"
)

type marked struct {
	error
	at time.Time
}

func (m marked) Unwrap() error { return m.error }

// Mark returns err as the outcome of an operation graph-ingest replied to at
// the time at. The text and everything errors.Is and errors.As find stay the
// same. An err that is nil or already marked, and any err with a zero at, for
// an operation that got no reply, is returned as it is.
func Mark(err error, at time.Time) error {
	if _, already := At(err); err == nil || already || at.IsZero() {
		return err
	}
	return marked{err, at}
}

// At returns when graph-ingest replied to the operation that failed with err,
// and false when err says of no reply.
func At(err error) (time.Time, bool) {
	var m marked
	ok := errors.As(err, &m)
	return m.at, ok
}
