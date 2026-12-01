// Package revcoalesce folds the writes a KV watch delivers for one key into one piece of work per
// window, keeping the greatest delivered revision of each key, so the owner can complete exactly
// the revisions a batch stands for in a revision watermark.
package revcoalesce

import (
	"context"
	"sync"
	"time"
)

// Entry is one pending key and the greatest revision delivered for it.
type Entry struct {
	Key      string
	Revision uint64
}

// Coalescer keeps the greatest delivered revision of every pending key and hands the pending set
// to its callback once per window. Keeping the revision with the key lets the owner complete
// exactly the revisions a batch stands for, never a newer one delivered after the batch was taken.
//
// It is background work in the Run(ctx) shape: Run holds the ticker on the caller's goroutine and
// returns when ctx ends. Keys still pending then are not handed over; their revisions stay
// incomplete in the owner's watermark. Add, Remove and Take are safe for concurrent use.
type Coalescer struct {
	window   time.Duration
	callback func(context.Context, []Entry)

	mu      sync.Mutex
	pending map[string]uint64
}

// New returns a Coalescer that hands its pending set to callback once per window.
func New(window time.Duration, callback func(context.Context, []Entry)) *Coalescer {
	return &Coalescer{window: window, callback: callback, pending: make(map[string]uint64)}
}

// Add records revision for key, keeping the greater of it and any pending revision.
func (c *Coalescer) Add(key string, revision uint64) {
	c.mu.Lock()
	if revision > c.pending[key] {
		c.pending[key] = revision
	}
	c.mu.Unlock()
}

// Remove drops key's pending revision: a delete supersedes it.
func (c *Coalescer) Remove(key string) {
	c.mu.Lock()
	delete(c.pending, key)
	c.mu.Unlock()
}

// Take takes every pending key with its revision, in no set order, leaving none pending. It is
// what the end of each window hands the callback; a batch taken here is the caller's to hand on.
func (c *Coalescer) Take() []Entry {
	c.mu.Lock()
	pending := c.pending
	c.pending = make(map[string]uint64)
	c.mu.Unlock()

	batch := make([]Entry, 0, len(pending))
	for key, revision := range pending {
		batch = append(batch, Entry{Key: key, Revision: revision})
	}
	return batch
}

// Run hands the pending set to the callback once per window until ctx ends. A window with nothing
// pending hands over nothing.
func (c *Coalescer) Run(ctx context.Context) {
	ticker := time.NewTicker(c.window)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if batch := c.Take(); len(batch) > 0 {
				c.callback(ctx, batch)
			}
		}
	}
}
