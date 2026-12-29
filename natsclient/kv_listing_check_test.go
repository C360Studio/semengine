package natsclient

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/metric"
)

// withoutKey is a bucket whose watcher never delivers one key.
type withoutKey struct {
	*checkedBucket
	key string
}

type withoutKeyWatcher struct {
	jetstream.KeyWatcher
	updates chan jetstream.KeyValueEntry
}

func (w *withoutKeyWatcher) Updates() <-chan jetstream.KeyValueEntry { return w.updates }

func (b withoutKey) WatchFiltered(ctx context.Context, filters []string, opts ...jetstream.WatchOpt) (jetstream.KeyWatcher, error) {
	native, err := b.checkedBucket.WatchFiltered(ctx, filters, opts...)
	if err != nil {
		return nil, err
	}
	watcher := &withoutKeyWatcher{native, make(chan jetstream.KeyValueEntry)}
	go func() { // ends when the listing, having stopped the watcher, has drained Updates
		defer close(watcher.updates)
		for entry := range native.Updates() {
			if entry == nil || entry.Key() != b.key {
				watcher.updates <- entry
			}
		}
	}()
	return watcher, nil
}

// scriptedChecks is directBucket holding a.1 and a.2, on a server that leaves the reads of single
// entries to answer. answer gets the subject read and returns the reply, or nil for none.
func scriptedChecks(t *testing.T, client *Client, answer func(subject string) nats.Header) *checkedBucket {
	t.Helper()
	// Opened while the server still offers those reads, so that the bucket asks for them.
	kv, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: directBucket})
	require.NoError(t, err)
	fillWithoutDirect(t, client, "a.1", "a.2")
	conn := client.GetConnection()
	const reads = "$JS.API.DIRECT.GET.KV_" + directBucket + "."
	sub, err := conn.Subscribe(reads+">", func(request *nats.Msg) {
		header := answer(strings.TrimPrefix(request.Subject, reads))
		if header == nil {
			return
		}
		if err := conn.PublishMsg(&nats.Msg{Subject: request.Reply, Header: header}); err != nil {
			t.Errorf("answer a read: %v", err)
		}
	})
	require.NoError(t, err)
	done := make(chan struct{})
	sub.SetClosedHandler(func(string) { close(done) })
	t.Cleanup(func() {
		require.NoError(t, sub.Unsubscribe())
		<-done
	})
	return kv.(*checkedBucket)
}

// stored is the server's reply to a read of the entry at sequence.
func stored(key, sequence string, extra ...string) nats.Header {
	header := entry(key, sequence, "0", extra...)
	header["Nats-Stream"], header["Nats-Time-Stamp"] = []string{"KV_" + directBucket}, []string{"2026-01-02T03:04:05Z"}
	return header
}

// spec: transport-client / A listing that cannot be checked returns no keys
func TestListingCheckFailureReturnsNoKeys(t *testing.T) {
	const filter = "$KV." + directBucket + ".a.>"
	refused := status("500", "store failure")
	for _, tc := range []struct {
		name string
		// answer stands for the server; end ends the listing's time.
		answer func(t *testing.T, client *Client, end func(), subject string) nats.Header
		want   string
	}{
		{"the last write is refused", func(*testing.T, *Client, func(), string) nats.Header { return refused }, "store failure"},
		{"the time ends during the check", func(_ *testing.T, _ *Client, end func(), _ string) nats.Header {
			end()
			return nil
		}, context.Canceled.Error()},
		{"the names are refused", func(t *testing.T, client *Client, _ func(), _ string) nats.Header {
			js, err := client.JetStream()
			if err == nil {
				err = js.DeleteStream(t.Context(), "KV_"+directBucket)
			}
			if err != nil {
				t.Errorf("delete the stream: %v", err)
			}
			return stored("a.2", "9")
		}, "stream not found"},
		{"a key the watcher left out cannot be read", func(_ *testing.T, _ *Client, _ func(), subject string) nats.Header {
			if subject == filter {
				return stored("a.2", "9")
			}
			return refused
		}, "store failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := directServer(t, slog.New(slog.DiscardHandler), metric.NewMetricsRegistry())
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			bucket := scriptedChecks(t, client, func(subject string) nats.Header { return tc.answer(t, client, cancel, subject) })
			keys, err := FilteredKeys(ctx, withoutKey{bucket, "a.2"}, "a.>")
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, keys)
		})
	}
}

// The server also says that no entry matches when it cannot read its store. After a delivery the
// listing asks for the names all the same.
func TestListingCheckDoubtsNoMatchAfterADelivery(t *testing.T) {
	client := directServer(t, slog.New(slog.DiscardHandler), metric.NewMetricsRegistry())
	bucket := scriptedChecks(t, client, func(subject string) nats.Header {
		if subject == "$KV."+directBucket+".a.2" {
			return stored("a.2", "2")
		}
		return status("404", "Message Not Found")
	})
	keys, err := FilteredKeys(t.Context(), withoutKey{bucket, "a.2"}, "a.>")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"a.1", "a.2"}, keys)
}

// spec: transport-client / A listing whose keys are quiet costs one more request
func TestQuietListingAsksForNoNames(t *testing.T) {
	client := directServer(t, slog.New(slog.DiscardHandler), metric.NewMetricsRegistry())
	kv, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: "QUIET"})
	require.NoError(t, err)
	for _, key := range []string{"a.1", "a.2", "a.3"} {
		_, err := kv.Put(t.Context(), key, nil)
		require.NoError(t, err)
	}
	require.NoError(t, kv.Delete(t.Context(), "a.3")) // the last write that matches is a removal
	_, err = kv.Put(t.Context(), "b.1", nil)          // and the last one of all does not match
	require.NoError(t, err)

	conn := client.GetConnection()
	requests, err := conn.SubscribeSync("$JS.API.>")
	require.NoError(t, err)
	defer func() { require.NoError(t, requests.Unsubscribe()) }()
	keys, err := FilteredKeys(t.Context(), kv, "a.>")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"a.1", "a.2"}, keys)

	// The test's own message comes after every request of the listing, which used the same connection.
	require.NoError(t, conn.Publish("$JS.API.end", nil))
	var asked []string
	for {
		msg, err := requests.NextMsgWithContext(t.Context())
		require.NoError(t, err)
		if msg.Subject == "$JS.API.end" {
			break
		}
		if !strings.HasPrefix(msg.Subject, "$JS.API.CONSUMER.") { // the watcher's own
			asked = append(asked, msg.Subject)
		}
	}
	require.Equal(t, []string{"$JS.API.DIRECT.GET.KV_QUIET.$KV.QUIET.a.>"}, asked)
}

// checkOrderBucket is a bucket whose listing check notes whether the watcher was stopped before it.
type checkOrderBucket struct {
	scriptedWatchBucket
	check func()
}

func (b checkOrderBucket) KeysMissedByWatch(context.Context, string, []string, uint64) ([]string, error) {
	b.check()
	return nil, nil
}

// For a user who may not delete consumers, stopping the watcher outlasts the listing's time. A check
// made after it would fail each of that user's listings.
func TestListingIsCheckedBeforeItsWatcherStops(t *testing.T) {
	watcher := closedOnStopWatcher(nil)
	checks := 0
	bucket := checkOrderBucket{scriptedWatchBucket{watch: func(context.Context, []string) (jetstream.KeyWatcher, error) {
		return watcher, nil
	}}, func() {
		checks++
		require.Zero(t, watcher.calls.Load(), "the watcher was stopped before the check")
	}}
	_, err := FilteredKeys(t.Context(), bucket, "a.>")
	require.NoError(t, err)
	require.Equal(t, 1, checks)
}
