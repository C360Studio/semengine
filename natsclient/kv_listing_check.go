package natsclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"golang.org/x/sync/errgroup"
)

const (
	// namesOverlap is how many names a further names request asks for again. Up to one fewer can be
	// removed between two replies without failing the listing.
	namesOverlap = 1000
	// missedKeyReads is how many keys the check reads at a time.
	missedKeyReads = 16
)

// errNamesGap fails a listing whose names have a gap between two of the server's replies.
var errNamesGap = errors.New("keys removed meanwhile left a gap between two replies with key names")

// listingChecker is the method a bucket opened through Client has beside jetstream.KeyValue's.
// keysByFilter calls it at the watcher's end-of-snapshot marker, which can come before a key that was
// overwritten meanwhile. It is exported only so that kvcatalog's reader can pass it on.
type listingChecker interface {
	// KeysMissedByWatch returns the live keys matching filter that are not in delivered, which holds
	// every key the watcher delivered, deleted ones included. last is the highest revision of those,
	// 0 for none.
	KeysMissedByWatch(ctx context.Context, filter string, delivered []string, last uint64) ([]string, error)
}

// checkedBucket is a bucket whose key listings are checked against the server's own names.
//
// shortcut: a mirror's keys carry its origin's bucket name, so its listings are not checked; build
// subjects from the origin's name when a product lists one.
type checkedBucket struct {
	jetstream.KeyValue
	stream   jetstream.Stream
	conn     *nats.Conn
	subjects string // what the server's names of this bucket's keys start with
}

// withListingCheck returns kv, opened through js, with the listing check added.
func withListingCheck(ctx context.Context, js jetstream.JetStream, kv jetstream.KeyValue) (jetstream.KeyValue, error) {
	stream, err := js.Stream(ctx, KVStreamPrefix+kv.Bucket())
	if err != nil {
		return nil, fmt.Errorf("open the stream of bucket %s: %w", kv.Bucket(), err)
	}
	return &checkedBucket{KeyValue: kv, stream: stream, conn: js.Conn(), subjects: "$KV." + kv.Bucket() + "."}, nil
}

// KeysMissedByWatch implements listingChecker.
//
// The watcher delivers in stream order, so a key it left out was written after last. When no matching
// key was, nothing is missing. Otherwise the server's names hold every key that is there throughout,
// deleted ones too, so each name that was not delivered is read.
func (b *checkedBucket) KeysMissedByWatch(ctx context.Context, filter string, delivered []string, last uint64) ([]string, error) {
	newest, err := b.stream.GetLastMsgForSubject(ctx, b.subjects+filter)
	switch {
	case errors.Is(err, jetstream.ErrMsgNotFound):
		// The server gives this answer also when it cannot read its store (nats-server v2.15.4,
		// server/filestore.go:9931-9941, read), so it does not outweigh a delivery.
		if last == 0 {
			return nil, nil
		}
	case err != nil:
		return nil, fmt.Errorf("read the last write to check the listing: %w", err)
	case newest.Sequence <= last:
		return nil, nil
	}
	names, err := b.names(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("ask for the key names to check the listing: %w", err)
	}
	for _, key := range delivered {
		delete(names, b.subjects+key)
	}

	var (
		mu     sync.Mutex
		missed []string
	)
	reads, ctx := errgroup.WithContext(ctx)
	reads.SetLimit(missedKeyReads)
	for subject := range names {
		reads.Go(func() error {
			msg, err := b.stream.GetLastMsgForSubject(ctx, subject)
			if errors.Is(err, jetstream.ErrMsgNotFound) || err == nil && isRemovalMarker(msg.Header) {
				return nil // deleted
			}
			key := subject[len(b.subjects):]
			if err != nil {
				return fmt.Errorf("read key %s, which the watcher did not deliver: %w", key, err)
			}
			mu.Lock()
			defer mu.Unlock()
			missed = append(missed, key)
			return nil
		})
	}
	if err := reads.Wait(); err != nil {
		return nil, err
	}
	return missed, nil
}

// names returns the subject of every key matching filter, deleted ones included.
//
// The server sends up to 100,000 names a reply: one run, from the offset asked for, of all the names
// it then has in byte order (nats-server v2.15.4, server/jetstream_api.go:2212-2245, read). So a name
// that is there throughout and sorts after one reply's end is in the next reply or after its end,
// provided the next starts no later than that end. Names removed in between can move it past the end,
// which is why each request overlaps the reply before. nats.go's own paging does neither, and never
// ends while names are created (measured at nats.go v1.56.0).
func (b *checkedBucket) names(ctx context.Context, filter string) (map[string]struct{}, error) {
	names := map[string]struct{}{}
	end := ""
	for offset := 0; ; {
		request, err := json.Marshal(map[string]any{"subjects_filter": b.subjects + filter, "offset": offset})
		if err != nil {
			return nil, err
		}
		msg, err := b.conn.RequestWithContext(ctx, jetstream.DefaultAPIPrefix+"STREAM.INFO."+KVStreamPrefix+b.Bucket(), request)
		if err != nil {
			return nil, err
		}
		var reply struct {
			Error *jetstream.APIError `json:"error"`
			Total int                 `json:"total"`
			State struct {
				Subjects map[string]uint64 `json:"subjects"`
			} `json:"state"`
		}
		if err := json.Unmarshal(msg.Data, &reply); err != nil {
			return nil, err
		}
		if reply.Error != nil {
			return nil, reply.Error
		}
		first, last := "", ""
		for subject := range reply.State.Subjects {
			names[subject] = struct{}{}
			if first == "" || subject < first {
				first = subject
			}
			last = max(last, subject)
		}
		if offset > 0 && (first == "" || first > end) {
			return nil, errNamesGap
		}
		if offset+len(reply.State.Subjects) >= reply.Total {
			return names, nil
		}
		offset += len(reply.State.Subjects) - namesOverlap
		end = last
	}
}
