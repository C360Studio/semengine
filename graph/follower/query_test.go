package follower

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// queryFollower is a built follower whose floor is at revision indexed: revisions 1..observed are delivered and
// 1..indexed complete.
func queryFollower(t *testing.T, key string, observed, indexed uint64) *Follower {
	t.Helper()
	f := builtFollower(key, func() (int64, map[string]uint64) { return 0, nil }, nil)
	observeAll(t, f, observed)
	completeUpTo(f, 0, indexed)
	return f
}

// completeUpTo completes revisions from+1..to, the keys observeAll delivered.
func completeUpTo(f *Follower, from, to uint64) {
	for rev := from + 1; rev <= to; rev++ {
		f.Complete(fmt.Sprintf("k%d", rev), rev)
	}
}

// replyOf answers data at the position and decodes the reply's envelope.
func replyOf(t *testing.T, at Position, data any) graph.QueryResponse[json.RawMessage] {
	t.Helper()
	reply, err := at.Reply(data)
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	var response graph.QueryResponse[json.RawMessage]
	if err := json.Unmarshal(reply, &response); err != nil {
		t.Fatalf("decode reply %s: %v", reply, err)
	}
	return response
}

// TestQueryPositionOrder: the reply carries the revision read when the position was taken, the follower's status
// key as producer, and the larger of the damaged count before the handler's read and after it, both under the one
// filter the position was given (entity-state-follower spec, "A query reply claims only what it read"). Each case
// fails when the revision is read at reply time, the producer is not the key, or either count is dropped or taken
// without the filter.
func TestQueryPositionOrder(t *testing.T) {
	t.Run("revision and producer are the position's", func(t *testing.T) {
		f := queryFollower(t, "graph-lexical", 7, 5)
		at, err := f.QueryPosition(t.Context(), 0, nil)
		if err != nil {
			t.Fatalf("QueryPosition: %v", err)
		}
		completeUpTo(f, 5, 7) // the floor moves while the handler reads
		if f.Indexed() != 7 {
			t.Fatalf("floor = %d; the test needs it at 7 before the reply", f.Indexed())
		}
		response := replyOf(t, at, map[string]int{"n": 1})
		if response.IndexedRevision != 5 || response.Producer != "graph-lexical" || string(response.Data) != `{"n":1}` {
			t.Errorf("reply = revision %d, producer %q, data %s; want 5, graph-lexical, {\"n\":1}",
				response.IndexedRevision, response.Producer, response.Data)
		}
	})
	t.Run("damage cleared during the read is counted from before", func(t *testing.T) {
		f := queryFollower(t, "graph-index", 0, 0)
		x := damagedID(1)
		f.ReportDamaged(x, 5, refusalOf(t, x, unreadable))
		at, err := f.QueryPosition(t.Context(), 0, nil)
		if err != nil {
			t.Fatalf("QueryPosition: %v", err)
		}
		f.Complete(x, 6) // repaired while the handler reads
		requireRecorded(t, f, x, false, "the repair at 6")
		if got := replyOf(t, at, struct{}{}).DamagedEntities; got != 1 {
			t.Errorf("damaged_entities = %d; want 1, counted before the read", got)
		}
	})
	t.Run("damage recorded during the read is counted from after", func(t *testing.T) {
		f := queryFollower(t, "graph-index", 0, 0)
		at, err := f.QueryPosition(t.Context(), 0, nil)
		if err != nil {
			t.Fatalf("QueryPosition: %v", err)
		}
		y := damagedID(2)
		f.ReportDamaged(y, 5, refusalOf(t, y, unreadable)) // recorded while the handler reads
		if got := replyOf(t, at, struct{}{}).DamagedEntities; got != 1 {
			t.Errorf("damaged_entities = %d; want 1, counted after the read", got)
		}
	})
	t.Run("one filter for both counts", func(t *testing.T) {
		// A under the prefix and B outside it are recorded before the position; A is repaired and C, outside the
		// prefix, recorded during the read. Only A counts: before, 1 in scope; after, 0 in scope.
		f := queryFollower(t, "graph-lexical", 0, 0)
		a, b, c := damagedID(1), otherID, "acme.ops.test.other.widget.004"
		f.ReportDamaged(a, 5, refusalOf(t, a, unreadable))
		f.ReportDamaged(b, 5, refusalOf(t, b, unreadable))
		at, err := f.QueryPosition(t.Context(), 0, func(id string) bool { return strings.HasPrefix(id, damagedPrefix) })
		if err != nil {
			t.Fatalf("QueryPosition: %v", err)
		}
		f.Complete(a, 6)
		f.ReportDamaged(c, 5, refusalOf(t, c, unreadable))
		if got := replyOf(t, at, struct{}{}).DamagedEntities; got != 1 {
			t.Errorf("damaged_entities = %d; want 1, A counted before the read and neither B nor C", got)
		}
	})
}

// TestQueryPositionRefuses: a position is refused while the follower is not ready, before the min_revision check,
// and for a min_revision above the floor; one at the floor is answered; a Position QueryPosition did not make is
// refused by Reply (entity-state-follower spec, "A query position checks readiness, then the revision, then
// counts").
func TestQueryPositionRefuses(t *testing.T) {
	withheld := func() int64 { return 1 }
	notReadyFollower := func(t *testing.T) *Follower {
		f := queryFollower(t, "graph-index", 5, 5)
		f.withhold = withheld
		return f
	}
	requireCode := func(t *testing.T, err error, class errs.ErrorClass, code string) *errs.ClassifiedError {
		t.Helper()
		var classified *errs.ClassifiedError
		if !errors.As(err, &classified) || classified.Class != class || classified.Code != code {
			t.Fatalf("err = %v; want class %v, code %s", err, class, code)
		}
		return classified
	}

	t.Run("not ready", func(t *testing.T) {
		_, err := notReadyFollower(t).QueryPosition(t.Context(), 0, nil)
		requireCode(t, err, errs.ErrorTransient, graph.ErrorCodeIndexNotReady)
	})
	t.Run("not ready wins over an unmet min_revision", func(t *testing.T) {
		_, err := notReadyFollower(t).QueryPosition(t.Context(), 6, nil)
		requireCode(t, err, errs.ErrorTransient, graph.ErrorCodeIndexNotReady)
	})
	t.Run("min_revision above the floor", func(t *testing.T) {
		_, err := queryFollower(t, "graph-index", 5, 5).QueryPosition(t.Context(), 6, nil)
		classified := requireCode(t, err, errs.ErrorTransient, graph.ErrorCodeRevisionNotReached)
		if got := classified.Detail["indexed_revision"]; got != uint64(5) {
			t.Errorf("detail indexed_revision = %v (%T); want uint64 5", got, got)
		}
	})
	t.Run("min_revision at the floor", func(t *testing.T) {
		at, err := queryFollower(t, "graph-index", 5, 5).QueryPosition(t.Context(), 5, nil)
		if err != nil {
			t.Fatalf("QueryPosition(min_revision 5) at floor 5: %v", err)
		}
		if got := replyOf(t, at, struct{}{}).IndexedRevision; got != 5 {
			t.Errorf("indexed_revision = %d; want 5", got)
		}
	})
	t.Run("a zero position", func(t *testing.T) {
		reply, err := Position{}.Reply(struct{}{})
		requireCode(t, err, errs.ErrorTransient, graph.ErrorCodeInternal)
		if reply != nil {
			t.Errorf("reply = %s; want none", reply)
		}
	})
}
