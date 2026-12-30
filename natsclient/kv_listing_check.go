package natsclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nats-io/nats.go/jetstream"
)

// namesOverlap is how many names a further names request asks for again. Up to one fewer can be
// removed between two replies without failing the listing.
const namesOverlap = 1000

// errNamesGap fails a listing whose names have a gap between two of the server's replies.
var errNamesGap = errors.New("keys removed meanwhile left a gap between two replies with key names")

// listingChecker is the method a bucket opened through Client has beside jetstream.KeyValue's.
// keysByFilter calls it at the watcher's end-of-snapshot marker, which can come before a key that was
// overwritten meanwhile. It is exported only so that kvcatalog's reader can pass it on: it is not part
// of the package's API, and its shape can change with the check.
type listingChecker interface {
	// KeysMissedByWatch returns the keys matching filter that the watcher has yet to deliver. Each of
	// them arrives on that watcher, as a value or as a removal. delivered holds every key the watcher
	// delivered, removed ones included, and last is the highest revision of those, 0 for none. until is
	// the revision of the newest matching entry, 0 when it is not known or there is none. The watcher
	// has to reach it too: one that was interrupted and resumed may have delivered old versions only.
	KeysMissedByWatch(ctx context.Context, filter string, delivered []string, last uint64) (missed []string, until uint64, err error)
}

// checkedBucket is a bucket whose key listings are checked against the server's own names.
//
// shortcut: the check is complete for a stream with one replica. With more, the consumer of
// lastMatchStart can sit on a server that is behind, and the check then finds nothing missing. There
// the names have to be asked for every time, and first, and the consumer made again until it is on the
// server that answered for them. That alone does not prove a listing complete: first establish which
// server answers for the names during an election, whether it has every acknowledged write, how often
// to ask again, and what a listing does when none answers.
//
// shortcut: on a bucket that keeps several versions, a watch that was interrupted and resumed is not
// promised to be complete. It delivers old versions again, and one of them can decide when overwrites
// remove the newer entry before it is read, or when until is not known. Find out whether a
// key is there before leaving it out when a product cannot live with that.
//
// shortcut: a mirror's keys carry its origin's bucket name, so its listings are not checked; build
// subjects from the origin's name when a product lists one.
type checkedBucket struct {
	jetstream.KeyValue
	js       jetstream.JetStream
	subjects string // what the server's names of this bucket's keys start with
}

// withListingCheck returns kv, opened through js, with the listing check added.
func withListingCheck(js jetstream.JetStream, kv jetstream.KeyValue) jetstream.KeyValue {
	return &checkedBucket{KeyValue: kv, js: js, subjects: "$KV." + kv.Bucket() + "."}
}

// KeysMissedByWatch implements listingChecker.
//
// The watcher delivers in stream order, so a key it left out was written after last, and its entry, or
// a newer one, is still to come. When no matching key was written after last, nothing is missing.
// Otherwise the server's names hold every key that is there throughout, removed ones too.
func (b *checkedBucket) KeysMissedByWatch(ctx context.Context, filter string, delivered []string, last uint64) (missed []string, until uint64, err error) {
	if last > 0 {
		until, err = lastMatchStart(ctx, b.js, KVStreamPrefix+b.Bucket(), b.subjects+filter)
		switch {
		case errors.Is(err, jetstream.ErrMaximumConsumersLimit):
			// The names answer without a consumer. Any other refusal fails the listing, because the
			// server also refuses when it cannot read its store.
		case err != nil:
			return nil, 0, fmt.Errorf("find the last write to check the listing: %w", err)
		case until <= last:
			return nil, until, nil
		}
	}
	names, err := b.names(ctx, filter)
	if err != nil {
		return nil, 0, fmt.Errorf("ask for the key names to check the listing: %w", err)
	}
	if len(names) == 0 {
		// No entry matches any more, so none is still to come, and until is not a matching entry's.
		return nil, 0, nil
	}
	for _, key := range delivered {
		delete(names, b.subjects+key)
	}
	missed = make([]string, 0, len(names))
	for subject := range names {
		missed = append(missed, subject[len(b.subjects):])
	}
	return missed, until, nil
}

// names returns the subject of every key matching filter, removed ones included.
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
		msg, err := b.js.Conn().RequestWithContext(ctx, jetstream.DefaultAPIPrefix+"STREAM.INFO."+KVStreamPrefix+b.Bucket(), request)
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
