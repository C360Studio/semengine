package follower

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// Position is what a query handler read before its first read of its index: the follower it asked, the revision its
// reply carries, the damage filter and the damaged entities counted then. It lives for one request: QueryPosition
// makes it and Reply answers with it.
type Position struct {
	follower *Follower
	revision uint64
	keep     func(id string) bool
	damaged  int
}

// QueryPosition is the first step of a query handler, taken after its request checks and before its first read of
// its index. In order, it refuses as QueryReady refuses, reads the indexed revision, refuses a minRevision above it
// (transient, graph.ErrorCodeRevisionNotReached, the revision in the detail as indexed_revision; zero means none),
// and counts the damaged entities keep accepts (all of them when keep is nil).
//
// The revision is read before the handler reads, so every revision at or below it is reflected in what the handler
// then reads, and the reply never claims more than it read. Asking after the read would break that, and nothing here
// can see it: the call's place is the caller's to get right. A handler that needs the follower again, to read
// DamagedRefusal, keeps the one it called this on rather than loading it again.
func (f *Follower) QueryPosition(ctx context.Context, minRevision uint64, keep func(id string) bool) (Position, error) {
	if err := f.QueryReady(ctx); err != nil {
		return Position{}, err
	}
	revision := f.Indexed()
	if minRevision > revision {
		return Position{}, errs.ClassifiedCodeDetail(errs.ErrorTransient, graph.ErrorCodeRevisionNotReached,
			map[string]any{"indexed_revision": revision},
			fmt.Errorf("min_revision %d is above the indexed revision %d", minRevision, revision))
	}
	return Position{follower: f, revision: revision, keep: keep, damaged: f.DamagedCount(keep)}, nil
}

// Reply answers data in the graph.QueryResponse envelope: producer the follower's status key (Config.Key), the
// position's revision, and damaged_entities the larger of the count QueryPosition took and the count now, both of
// the entities the position's filter accepts. A plug-in records an entity before it removes the entity's rows and
// clears it only after writing its valid rows, so rows the handler's read missed are counted by one of the two,
// unless the entity was damaged and repaired again while the handler read.
//
// A Position that QueryPosition did not make is refused as an internal error. A marshal failure is returned as
// json.Marshal returns it.
func (p Position) Reply(data any) ([]byte, error) {
	if p.follower == nil {
		return nil, graph.InternalQueryError(errors.New("reply from a position QueryPosition did not make"))
	}
	response, err := graph.NewQueryResponse(p.follower.key, p.revision, data)
	if err != nil {
		return nil, graph.InternalQueryError(err)
	}
	response.DamagedEntities = max(p.damaged, p.follower.DamagedCount(p.keep))
	return json.Marshal(response)
}
