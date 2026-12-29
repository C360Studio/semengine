package natsclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// directReadDeclined is the server's answer that it will not serve a direct key read.
type directReadDeclined struct {
	reason string // the metric's label: one of the three below
	answer string // what the server said
}

// The reasons semengine_nats_direct_read_fallbacks_total counts a declined read under.
const (
	declinedTooMany     = "too_many_results"
	declinedNoResponder = "no_responders"
	declinedOther       = "other"
)

func (d *directReadDeclined) Error() string { return "direct read declined: " + d.answer }

// KeysByPrefixDirect returns the live keys under prefix in the named bucket on this client's
// server, in no promised order, and nil when there is none. prefix ends in "." or is empty.
//
// It asks the server for the last message of every subject under the prefix in one request, so its
// cost follows the keys it returns. KeysByPrefix walks the bucket instead and slows as the bucket
// grows. Use this for a prefix that usually holds few, small entries: the reply carries their
// values too. When the server declines, as nats-server does past 1,024 entries with deleted ones
// counted, it lists the bucket as KeysByPrefix does, logs the reason at debug level and counts it on
// semengine_nats_direct_read_fallbacks_total.
//
// The caller's context and the store's default timeout bound the wait for the complete set of keys,
// in either read. A listing then stops its watcher, as every key listing here does, and neither
// bounds that (TestKVStoreFilteredStopIsSynchronous): the call returned its keys 5 s late for a user
// who may not delete consumers, measured at nats-server v2.15.4 and nats.go v1.56.0. A reply that is
// cut short is an error and never a partial list. A user who may not publish to
// $JS.API.DIRECT.GET.KV_<bucket> gets no reply at all, so the call fails when that time is up.
func (m *Client) KeysByPrefixDirect(ctx context.Context, bucket, prefix string) ([]string, error) {
	if ctx == nil {
		return nil, nilContextError("KeysByPrefixDirect")
	}
	filter := prefix + ">"
	if err := ValidateKVWildcardFilter(filter); err != nil {
		return nil, err
	}
	js, err := m.JetStream()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultKVOptions().Timeout)
	defer cancel()

	// Both reads go through js, so they read one bucket.
	keys, err := directKeys(ctx, js.Conn(), bucket, filter)
	var declined *directReadDeclined
	if errors.As(err, &declined) {
		// Continuing is safe: the listing returns the same keys and only takes longer.
		if m.jsMetrics != nil {
			m.jsMetrics.directFallbacks.WithLabelValues(declined.reason).Inc()
		}
		m.logger.Debug("KV direct read declined, listing instead",
			slog.String("bucket", bucket), slog.String("filter", filter), slog.String("answer", declined.answer))
		kv, err := js.KeyValue(ctx, bucket)
		if err != nil {
			return nil, fmt.Errorf("open bucket %s to list %q: %w", bucket, filter, err)
		}
		if kv, err = withListingCheck(ctx, js, kv); err != nil {
			return nil, err
		}
		return keysByFilter(ctx, kv, filter)
	}
	if err != nil {
		return nil, fmt.Errorf("kv direct read of %s keys %q: %w", bucket, filter, err)
	}
	return keys, nil
}

// directKeys reads the live keys of bucket that match filter with one batched direct get, a request
// nats.go has no call for. The server sends one message per entry and then an end marker. Every
// message names the sequence of the one sent before it, 0 on the first, which is how a lost one shows.
func directKeys(ctx context.Context, conn *nats.Conn, bucket, filter string) ([]string, error) {
	subjects := "$KV." + bucket + "."
	request, err := json.Marshal(map[string][]string{"multi_last": {subjects + filter}})
	if err != nil {
		return nil, err
	}
	inbox := conn.NewInbox()
	sub, err := conn.SubscribeSync(inbox)
	if err != nil {
		return nil, err
	}
	defer func() { _ = sub.Unsubscribe() }() // fails only on a closed connection, which has no subscription
	if err := conn.PublishRequest(jetstream.DefaultAPIPrefix+"DIRECT.GET."+KVStreamPrefix+bucket, inbox, request); err != nil {
		return nil, err
	}

	var keys []string
	previous := "0"
	for {
		msg, err := sub.NextMsgWithContext(ctx)
		if errors.Is(err, nats.ErrNoResponders) {
			return nil, &directReadDeclined{reason: declinedNoResponder, answer: err.Error()}
		}
		if err != nil {
			return nil, err
		}
		status, reason := msg.Header.Get("Status"), msg.Header.Get("Description")
		if status == "404" && reason == "No Results" && previous == "0" {
			return nil, nil
		}
		if status != "" && status != "204" {
			declined := &directReadDeclined{reason: declinedOther, answer: status + " " + reason}
			if status == "413" {
				declined.reason = declinedTooMany
			}
			return nil, declined
		}
		if got := msg.Header.Get("Nats-Last-Sequence"); got != previous {
			return nil, fmt.Errorf("reply lost entries: expected one after sequence %s, got one after %q", previous, got)
		}
		if status == "204" {
			if unsent := msg.Header.Get("Nats-Num-Pending"); unsent != "0" {
				return nil, fmt.Errorf("reply ended with %q entries unsent", unsent)
			}
			return keys, nil
		}
		previous = msg.Header.Get(jetstream.SequenceHeader)
		if isRemovalMarker(msg.Header) {
			continue
		}
		key, ok := strings.CutPrefix(msg.Header.Get(jetstream.SubjectHeader), subjects)
		if !ok {
			return nil, fmt.Errorf("reply holds an entry outside bucket %s", bucket)
		}
		keys = append(keys, key)
	}
}

// isRemovalMarker reports whether header is that of the message a removed entry leaves in its place,
// by the headers nats.go's KV watcher reads: the operation a client's delete or purge wrote, or,
// where there is none, the reason the server gives for a marker of its own, such as an expiry.
func isRemovalMarker(header nats.Header) bool {
	if operation := header.Get("KV-Operation"); operation != "" {
		return operation == "DEL" || operation == "PURGE"
	}
	switch header.Get(jetstream.MarkerReasonHeader) {
	case "MaxAge", "Purge", "Remove":
		return true
	}
	return false
}
