package graphingest

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

// handleQueryAppliedSequenceNATS answers the appliedSequence verb: whether the entity's input at
// the requested sequence on the named stream, or a newer input of that entity on that stream, has
// been applied in the stream's current generation. It reads the entity's durable applied-sequence
// record and never a lane's cache or refusal state, so asking changes nothing the lanes keep.
//
// The current generation is read from the server on every request, not taken from Start: after
// the stream is deleted and created again while graph-ingest runs, a record of the old stream
// must not answer for an input of the new one. Such a record answers false until graph-ingest
// restarts and applies an input of the entity from the new stream.
func (c *Component) handleQueryAppliedSequenceNATS(ctx context.Context, data []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var req graph.AppliedSequenceRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, rejectInvalid(graph.ErrorCodeInvalidRequest, fmt.Errorf("invalid request: %w", err))
	}
	if err := semtypes.ValidateEntityID(req.EntityID); err != nil {
		return nil, rejectInvalid(graph.ErrorCodeInvalidRequest, fmt.Errorf("invalid request: entity ID: %w", err))
	}
	if req.Sequence == 0 {
		return nil, rejectInvalid(graph.ErrorCodeInvalidRequest, fmt.Errorf("invalid request: sequence must be at least 1"))
	}
	// Only a stream this Start bound has records graph-ingest keeps current; any other name,
	// an empty or malformed one included, has nothing this verb can answer for.
	if !c.streamBound(req.Stream) {
		return nil, rejectInvalid(graph.ErrorCodeInvalidRequest,
			fmt.Errorf("invalid request: stream %q is not an input stream graph-ingest consumes", req.Stream))
	}

	key := guardKey(req.EntityID, req.Stream)
	record, found, err := c.readAppliedSequenceRecord(ctx, key)
	if err != nil {
		return nil, err
	}
	// Nothing recorded answers false without asking the server: no generation can make it true.
	var generation uint64
	if found {
		if generation, err = c.streamGeneration(ctx, req.Stream); err != nil {
			return nil, rejectInternal(fmt.Errorf("read stream %s generation: %w", req.Stream, err))
		}
	}
	return json.Marshal(graph.AppliedSequenceResponse{
		Reached: appliedSequenceReached(record, found, generation, req.Sequence),
	})
}

// readAppliedSequenceRecord reads and decodes the durable record at key, reporting found false
// when there is none. It decodes as the lanes do and keeps nothing: a record it cannot decode is
// refused here, naming the key, and is not counted or remembered as a lane's refusal is.
func (c *Component) readAppliedSequenceRecord(ctx context.Context, key string) (guardRecord, bool, error) {
	entry, err := c.ingestGuardBucket.Get(ctx, key)
	if err != nil {
		if natsclient.IsKVNotFoundError(err) {
			return guardRecord{}, false, nil
		}
		return guardRecord{}, false, rejectInternal(fmt.Errorf("read applied-sequence record %s: %w", key, err))
	}
	record, ok := decodeGuardRecord(entry.Value)
	if !ok {
		return guardRecord{}, false, errs.ClassifiedCodeDetail(errs.ErrorTransient, graph.ErrorCodeInternal,
			map[string]any{"key": key},
			fmt.Errorf("applied-sequence record %s holds %d bytes and cannot be decoded; deleting the key repairs it",
				key, len(entry.Value)))
	}
	return record, true, nil
}

// streamBound reports whether this Start bound a consumer on stream.
func (c *Component) streamBound(stream string) bool {
	c.boundConsumersMu.RLock()
	defer c.boundConsumersMu.RUnlock()
	for _, bc := range c.boundConsumers {
		if bc.stream == stream {
			return true
		}
	}
	return false
}

// streamGeneration reads stream's generation from the server now: its creation time in
// nanoseconds, the read waitForStream makes before a consumer is bound. A stream that reports no
// creation time has no generation to compare.
func (c *Component) streamGeneration(ctx context.Context, stream string) (uint64, error) {
	js, err := c.natsClient.JetStream()
	if err != nil {
		return 0, err
	}
	info, err := js.Stream(ctx, stream)
	if err != nil {
		return 0, err
	}
	created := info.CachedInfo().Created
	if created.IsZero() {
		return 0, fmt.Errorf("stream %s reports no creation time", stream)
	}
	return uint64(created.UnixNano()), nil
}

// appliedSequenceReached is the appliedSequence verb's answer for an entity's stored record on
// one stream. It is true only when the record exists, holds generation, the stream's current
// one, and holds seq or a later sequence. One entity's inputs are applied in order on one lane
// and the record moves only after the entity write commits, so a record at or past seq means
// every earlier input of that entity on that stream was applied first, or will take the late
// path, which never creates an absent entity. Any other case is false: nothing recorded is not
// evidence of anything, and a record from another generation speaks for a stream that is gone.
// Generations are compared for equality, never order, as the redelivery guard compares them.
func appliedSequenceReached(record guardRecord, found bool, generation, seq uint64) bool {
	return found && record.generation == generation && record.seq >= seq
}
