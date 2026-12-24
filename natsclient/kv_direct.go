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

// errDirectReadDeclined is the server's answer that it will not serve a direct key read.
var errDirectReadDeclined = errors.New("direct read declined")

// KeysByPrefixDirect returns the live keys under prefix in the named bucket on this client's
// server, in no promised order, and nil when there is none. prefix ends in "." or is empty.
//
// It asks the server for the last message of every subject under the prefix in one request, so its
// cost follows the keys it returns. KeysByPrefix walks the bucket instead and slows as the bucket
// grows. Use this for a prefix that usually holds few, small entries: the reply carries their
// values too. When the server declines, as nats-server does past 1,024 entries with deleted ones
// counted, it lists the bucket as KeysByPrefix does and logs the reason at debug level.
//
// The caller's context and the store's default timeout bound the whole call. A reply that is cut
// short is an error and never a partial list. A user who may not publish to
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
	if errors.Is(err, errDirectReadDeclined) {
		m.logger.Debug("KV direct read declined, listing instead",
			slog.String("bucket", bucket), slog.String("filter", filter), slog.Any("error", err))
		kv, err := js.KeyValue(ctx, bucket)
		if err != nil {
			return nil, fmt.Errorf("open bucket %s to list %q: %w", bucket, filter, err)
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
	if err := conn.PublishRequest(jetstream.DefaultAPIPrefix+"DIRECT.GET.KV_"+bucket, inbox, request); err != nil {
		return nil, err
	}

	var keys []string
	previous := "0"
	for {
		msg, err := sub.NextMsgWithContext(ctx)
		if errors.Is(err, nats.ErrNoResponders) {
			return nil, fmt.Errorf("%w: %w", errDirectReadDeclined, err)
		}
		if err != nil {
			return nil, err
		}
		status, reason := msg.Header.Get("Status"), msg.Header.Get("Description")
		if status == "404" && reason == "No Results" && previous == "0" {
			return nil, nil
		}
		if status != "" && status != "204" {
			return nil, fmt.Errorf("%w: %s %s", errDirectReadDeclined, status, reason)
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
		// A delete or a purge leaves a marker in place of the entry, and an expiry can leave one too.
		if msg.Header.Get("KV-Operation") != "" || msg.Header.Get(jetstream.MarkerReasonHeader) != "" {
			continue
		}
		key, ok := strings.CutPrefix(msg.Header.Get(jetstream.SubjectHeader), subjects)
		if !ok {
			return nil, fmt.Errorf("reply holds an entry outside bucket %s", bucket)
		}
		keys = append(keys, key)
	}
}
