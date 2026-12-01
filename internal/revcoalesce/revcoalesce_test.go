package revcoalesce

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// TestCoalescerHandsOverTheGreatestRevisionPerKey: inside one window the coalescer keeps each
// key's greatest revision, whatever order the revisions arrive in, drops a removed key, and hands
// the set over once per window; Run returns when its context ends.
func TestCoalescerHandsOverTheGreatestRevisionPerKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var batches [][]Entry
		c := New(time.Second, func(_ context.Context, batch []Entry) {
			slices.SortFunc(batch, func(a, b Entry) int { return strings.Compare(a.Key, b.Key) })
			batches = append(batches, batch)
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { c.Run(ctx); close(done) }()

		c.Add("a", 3)
		c.Add("a", 7)
		c.Add("a", 5) // lower than the pending 7: kept at 7
		c.Add("b", 2)
		c.Add("gone", 9)
		c.Remove("gone")
		<-time.After(time.Second) // the bubble's fake clock: one window
		synctest.Wait()           // the callback has returned
		want := []Entry{{"a", 7}, {"b", 2}}
		if len(batches) != 1 || !slices.Equal(batches[0], want) {
			t.Fatalf("batches after one window = %v, want [%v]", batches, want)
		}

		<-time.After(time.Second) // an empty window hands over nothing
		synctest.Wait()
		if len(batches) != 1 {
			t.Fatalf("an empty window handed over %v", batches[1:])
		}

		// A batch taken between windows is the taker's: the next window hands over nothing.
		c.Add("c", 4)
		c.Add("c", 6)
		if taken := c.Take(); !slices.Equal(taken, []Entry{{"c", 6}}) {
			t.Fatalf("Take = %v, want [{c 6}]", taken)
		}
		<-time.After(time.Second)
		synctest.Wait()
		if len(batches) != 1 {
			t.Fatalf("a window after Take handed over %v", batches[1:])
		}

		cancel()
		<-done
	})
}
