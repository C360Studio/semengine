package natsclient

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/probe"
)

// lateKeys is a bucket whose watcher delivers some keys only after its end-of-snapshot marker, as the
// server does with a key that is overwritten meanwhile, and others never.
type lateKeys struct {
	*checkedBucket
	late, never []string
	atMarker    func()         // called before the marker is passed on
	awaited     func([]string) // called with what the check answers
	delivered   func()         // called when the listing has received the late keys
}

type lateKeysWatcher struct {
	jetstream.KeyWatcher
	updates chan jetstream.KeyValueEntry
}

func (w *lateKeysWatcher) Updates() <-chan jetstream.KeyValueEntry { return w.updates }

func (b lateKeys) WatchFiltered(ctx context.Context, filters []string, opts ...jetstream.WatchOpt) (jetstream.KeyWatcher, error) {
	native, err := b.checkedBucket.WatchFiltered(ctx, filters, opts...)
	if err != nil {
		return nil, err
	}
	watcher := &lateKeysWatcher{native, make(chan jetstream.KeyValueEntry)}
	go func() { // ends when the listing, having stopped the watcher, has drained Updates
		defer close(watcher.updates)
		var held []jetstream.KeyValueEntry
		for entry := range native.Updates() {
			switch {
			case entry == nil:
				if b.atMarker != nil {
					b.atMarker()
				}
				watcher.updates <- nil
				for _, entry := range held {
					watcher.updates <- entry
				}
				held = nil
				if b.delivered != nil {
					b.delivered()
				}
			case slices.Contains(b.never, entry.Key()):
			case slices.Contains(b.late, entry.Key()):
				held = append(held, entry)
			default:
				watcher.updates <- entry
			}
		}
	}()
	return watcher, nil
}

func (b lateKeys) KeysMissedByWatch(ctx context.Context, filter string, delivered []string, last uint64) ([]string, uint64, error) {
	keys, until, err := b.checkedBucket.KeysMissedByWatch(ctx, filter, delivered, last)
	if b.awaited != nil {
		b.awaited(keys)
	}
	return keys, until, err
}

// listingServer is an embedded server that keeps its files under the test's directory.
func listingServer(t *testing.T, users ...*natsserver.User) *natsserver.Server {
	t.Helper()
	// Own server: the users' permissions and the account's limits are the test's own.
	server, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true, JetStream: true, StoreDir: t.TempDir(), Users: users,
	})
	require.NoError(t, err)
	server.Start()
	t.Cleanup(func() {
		server.Shutdown()
		server.WaitForShutdown()
	})
	require.True(t, server.ReadyForConnections(lifecycleBound), "embedded server not ready")
	return server
}

func listingClient(t *testing.T, server *natsserver.Server, options ...ClientOption) *Client {
	t.Helper()
	client, err := NewClient(server.ClientURL(), options...)
	require.NoError(t, err)
	require.NoError(t, client.Connect(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), lifecycleBound)
		defer cancel()
		require.NoError(t, client.Close(ctx))
	})
	return client
}

// listingBucket is a bucket that client opens on a stream with the limits limit sets. It holds keys,
// each with a value of size bytes, the last one written last.
func listingBucket(t *testing.T, client *Client, name string, size int, limit func(*jetstream.StreamConfig), keys ...string) *checkedBucket {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	config := jetstream.StreamConfig{
		Name: KVStreamPrefix + name, Subjects: []string{"$KV." + name + ".>"}, MaxMsgsPerSubject: 1,
		AllowDirect: true, AllowRollup: true, DenyDelete: true, Discard: jetstream.DiscardNew,
	}
	if limit != nil {
		limit(&config)
	}
	_, err = js.CreateStream(t.Context(), config)
	require.NoError(t, err)
	kv, err := client.GetKeyValueBucket(t.Context(), name)
	require.NoError(t, err)
	for _, key := range keys {
		_, err := kv.Put(t.Context(), key, make([]byte, size))
		require.NoError(t, err)
	}
	return kv.(*checkedBucket)
}

// spec: transport-client / A listing that cannot be checked returns no keys
func TestListingCheckFailureReturnsNoKeys(t *testing.T) {
	for _, tc := range []struct{ name, filter string }{
		{"the consumer is refused", "a.>"},
		{"the names are refused", "a.2"}, // the watcher delivers nothing, so the names are asked for at once
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := listingClient(t, listingServer(t))
			bucket := listingBucket(t, client, "FAILS", 1, nil, "a.1", "a.2")
			keys, err := FilteredKeys(t.Context(), lateKeys{checkedBucket: bucket, late: []string{"a.2"}, atMarker: func() {
				js, err := client.JetStream()
				if err == nil {
					err = js.DeleteStream(t.Context(), KVStreamPrefix+"FAILS")
				}
				if err != nil {
					t.Errorf("delete the stream: %v", err)
				}
			}}, tc.filter)
			require.ErrorContains(t, err, "stream not found")
			require.Nil(t, keys)
		})
	}
}

// spec: transport-client / A listing that cannot be checked returns no keys
func TestListingCancelledDuringItsCheckReturnsNoKeys(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	bucket := checkOrderBucket{scriptedWatchBucket{watch: func(context.Context, []string) (jetstream.KeyWatcher, error) {
		return closedOnStopWatcher(revisedEntry{ownershipEntry{key: "a.1"}, 1, jetstream.KeyValuePut}, nil), nil
	}}, func() []string {
		cancel()
		return nil
	}, 0}
	keys, err := FilteredKeys(ctx, bucket, "a.>")
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, keys)
}

// removedKey makes a.1, a.2 and a.3 and then removes a.3, so that a listing whose watcher holds the
// last two back waits for one entry and one removal.
func removedKey(t *testing.T) *checkedBucket {
	t.Helper()
	bucket := listingBucket(t, listingClient(t, listingServer(t)), "WAITS", 1, nil, "a.1", "a.2", "a.3")
	require.NoError(t, bucket.Delete(t.Context(), "a.3"))
	return bucket
}

// spec: transport-client / A listing that cannot be checked returns no keys
func TestListingFailsOnANameThatNeverArrives(t *testing.T) {
	bucket := removedKey(t)
	keys, err := FilteredKeys(t.Context(), lateKeys{checkedBucket: bucket, late: []string{"a.2", "a.3"}}, "a.>")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"a.1", "a.2"}, keys, "a removal ends the wait for its key and does not name it")

	// Own deadline: that the listing's time runs out is the case.
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	keys, err = FilteredKeys(ctx, lateKeys{checkedBucket: bucket, never: []string{"a.2"}, late: []string{"a.3"}}, "a.>")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Nil(t, keys)
}

// spec: transport-client / A listing that cannot be checked returns no keys
func TestListingCancelledWhileItWaitsForAName(t *testing.T) {
	// nats.go's watcher closes its updates when the context ends.
	t.Run("the watcher closes", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		// The listing has received the removal of a.3 after the marker, so it is waiting for a.2.
		keys, err := FilteredKeys(ctx, lateKeys{checkedBucket: removedKey(t), never: []string{"a.2"}, late: []string{"a.3"}, delivered: cancel}, "a.>")
		require.ErrorIs(t, err, context.Canceled)
		require.Nil(t, keys)
	})
	t.Run("the watcher stays open", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		updates := make(chan jetstream.KeyValueEntry)
		watcher := &scriptedWatcher{updates: updates, stopFn: func() error {
			close(updates)
			return nil
		}}
		go func() {
			updates <- revisedEntry{ownershipEntry{key: "a.1"}, 1, jetstream.KeyValuePut}
			updates <- nil
			updates <- revisedEntry{ownershipEntry{key: "a.1"}, 1, jetstream.KeyValuePut} // received while it waits for a.2
			cancel()
		}()
		keys, err := FilteredKeys(ctx, checkOrderBucket{scriptedWatchBucket{watch: func(context.Context, []string) (jetstream.KeyWatcher, error) {
			return watcher, nil
		}}, func() []string { return []string{"a.2"} }, 0}, "a.>")
		require.ErrorIs(t, err, context.Canceled)
		require.Nil(t, keys)
	})
}

// Every matching entry is purged from the stream, without a deletion marker, after the listing received
// it. Nothing is then still to come, and the listing does not wait until the store's time is up.
func TestListingDoesNotWaitWhenNothingMatchesAnyMore(t *testing.T) {
	client := listingClient(t, listingServer(t))
	bucket := listingBucket(t, client, "PURGED", 1, nil, "a.1", "other")
	js, err := client.JetStream()
	require.NoError(t, err)
	stream, err := js.Stream(t.Context(), KVStreamPrefix+"PURGED")
	require.NoError(t, err)
	var purgeErr error
	keys, err := client.NewKVStore(lateKeys{checkedBucket: bucket, atMarker: func() {
		purgeErr = stream.Purge(t.Context(), jetstream.WithPurgeSubject("$KV.PURGED.a.>"))
	}}).KeysByFilter(t.Context(), "a.>")
	require.NoError(t, purgeErr)
	require.NoError(t, err)
	require.Equal(t, []string{"a.1"}, keys)
}

// nats.go resumes a watch that was interrupted by sequence, and every version kept from there on arrives,
// the old ones first. Here that happens before the marker and after it.
func TestListingTakesTheNewestOfReplayedVersions(t *testing.T) {
	const put, del = jetstream.KeyValuePut, jetstream.KeyValueDelete
	entry := func(key string, revision uint64, op jetstream.KeyValueOp) jetstream.KeyValueEntry {
		return revisedEntry{ownershipEntry{key: key}, revision, op}
	}
	for name, updates := range map[string][]jetstream.KeyValueEntry{
		"before the marker": {entry("a.1", 1, put), entry("a.live", 2, del), entry("a.gone", 3, put), entry("a.live", 4, put), entry("a.gone", 5, del), nil},
		"across the marker": {entry("a.1", 1, put), entry("a.live", 2, del), entry("a.gone", 3, put), nil, entry("a.live", 4, put), entry("a.gone", 5, del)},
		"after the marker":  {entry("a.1", 1, put), nil, entry("a.live", 2, del), entry("a.gone", 3, put), entry("a.live", 4, put), entry("a.gone", 5, del)},
	} {
		t.Run(name, func(t *testing.T) {
			delivered := make(chan jetstream.KeyValueEntry, len(updates))
			var missed []string
			for i, update := range updates {
				delivered <- update
				if name == "after the marker" && i > 1 {
					missed = append(missed, update.Key())
				}
			}
			watcher := &scriptedWatcher{updates: delivered, stopFn: func() error {
				close(delivered)
				return nil
			}}
			keys, err := FilteredKeys(t.Context(), checkOrderBucket{scriptedWatchBucket{watch: func(context.Context, []string) (jetstream.KeyWatcher, error) {
				return watcher, nil
			}}, func() []string { return missed }, 5}, "a.>")
			require.NoError(t, err)
			require.ElementsMatch(t, []string{"a.1", "a.live"}, keys)
		})
	}
}

// spec: transport-client / The check keeps within the limits that the watch keeps within
func TestListingUnderAShortInactiveThresholdIsChecked(t *testing.T) {
	bucket := listingBucket(t, listingClient(t, listingServer(t)), "SHORT", 1, func(config *jetstream.StreamConfig) {
		config.ConsumerLimits.InactiveThreshold = 500 * time.Millisecond
	}, "a.1", "a.2")
	for _, late := range [][]string{nil, {"a.2"}} {
		keys, err := FilteredKeys(t.Context(), lateKeys{checkedBucket: bucket, late: late}, "a.>")
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"a.1", "a.2"}, keys)
	}
}

// spec: transport-client / The check keeps within the limits that the watch keeps within
func TestListingWithOneConsumerAllowedIsChecked(t *testing.T) {
	for _, tc := range []struct{ name string }{{"stream"}, {"account"}} {
		t.Run(tc.name, func(t *testing.T) {
			server := listingServer(t)
			most := 0
			if tc.name == "stream" {
				most = 1
			} else {
				require.NoError(t, server.GlobalAccount().UpdateJetStreamLimits(map[string]natsserver.JetStreamAccountLimits{
					"": {MaxMemory: -1, MaxStore: -1, MaxStreams: -1, MaxConsumers: 1},
				}))
			}
			bucket := listingBucket(t, listingClient(t, server), "ONE", 1, func(config *jetstream.StreamConfig) { config.MaxConsumers = most }, "a.1", "a.2")
			for _, late := range [][]string{nil, {"a.2"}} {
				var refused error
				keys, err := FilteredKeys(t.Context(), lateKeys{checkedBucket: bucket, late: late, atMarker: func() {
					_, refused = lastMatchStart(t.Context(), bucket.js, KVStreamPrefix+"ONE", "$KV.ONE.a.>")
				}}, "a.>")
				require.NoError(t, err)
				require.ElementsMatch(t, []string{"a.1", "a.2"}, keys)
				require.ErrorIs(t, refused, jetstream.ErrMaximumConsumersLimit, "there was room for the check's consumer")
			}
		})
	}
}

// spec: transport-client / The check needs no new permission and requests no stored value
func TestListingNeedsNoPermissionToReadEntries(t *testing.T) {
	const name = "LIMITED"
	server := listingServer(t,
		&natsserver.User{Username: "writer", Password: "password"},
		&natsserver.User{Username: "reader", Password: "password", Permissions: &natsserver.Permissions{
			Publish: &natsserver.SubjectPermission{Allow: []string{
				"$JS.API.STREAM.INFO.KV_" + name, "$JS.API.CONSUMER.CREATE.KV_" + name + ".>", "$JS.API.CONSUMER.DELETE.KV_" + name + ".>",
				"$JS.FC.>", "$JS.API.DIRECT.GET.KV_" + name, // the last for KeysByPrefixDirect
			}},
		}},
	)
	keys := make([]string, 1025) // one more than the server gives KeysByPrefixDirect in one request
	for i := range keys {
		keys[i] = fmt.Sprintf("diag.%d", i)
	}
	listingBucket(t, listingClient(t, server, WithCredentials("writer", "password")), name, 1, nil, keys...)
	reader := listingClient(t, server, WithCredentials("reader", "password"))
	kv, err := reader.GetKeyValueBucket(t.Context(), name)
	require.NoError(t, err)
	late := lateKeys{checkedBucket: kv.(*checkedBucket), late: keys[len(keys)-1:]}
	for _, listing := range filteredListings {
		t.Run(listing.name, func(t *testing.T) {
			got, err := listing.list(t.Context(), late, listing.pattern)
			require.NoError(t, err)
			require.ElementsMatch(t, keys, got)
		})
	}
	t.Run("KeysByPrefixDirect", func(t *testing.T) {
		got, err := reader.KeysByPrefixDirect(t.Context(), name, "diag.")
		require.NoError(t, err)
		require.ElementsMatch(t, keys, got)
	})
}

// spec: transport-client / The check needs no new permission and requests no stored value
func TestListingReceivesNoStoredValue(t *testing.T) {
	client := listingClient(t, listingServer(t))
	small := listingBucket(t, client, "SMALL", 1, nil, "a.1", "a.2")
	large := listingBucket(t, client, "LARGE", 900_000, nil, "a.1", "a.2")
	received := func(bucket *checkedBucket, late ...string) uint64 {
		before := client.GetConnection().Stats().InBytes
		keys, err := FilteredKeys(t.Context(), lateKeys{checkedBucket: bucket, late: late}, "a.>")
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"a.1", "a.2"}, keys)
		return client.GetConnection().Stats().InBytes - before
	}
	require.InDelta(t, received(small), received(large), 1000, "quiet")
	require.InDelta(t, received(small, "a.2"), received(large, "a.2"), 1000, "a.2 written past the last entry delivered")
}

// spec: transport-client / A quiet listing whose check is accepted needs no names
func TestQuietListingAsksForNoNames(t *testing.T) {
	client := listingClient(t, listingServer(t))
	kv := listingBucket(t, client, "QUIET", 1, nil, "a.1", "a.2", "a.3")
	require.NoError(t, kv.Delete(t.Context(), "a.3")) // the last write that matches is a removal
	_, err := kv.Put(t.Context(), "b.1", nil)         // and the last one of all does not match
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
		request, _, _ := strings.Cut(msg.Subject, ".KV_QUIET")
		asked = append(asked, request)
	}
	// The watcher's consumer, then the check's, each created and deleted.
	require.Equal(t, []string{"$JS.API.CONSUMER.CREATE", "$JS.API.CONSUMER.CREATE", "$JS.API.CONSUMER.DELETE", "$JS.API.CONSUMER.DELETE"}, asked)
}

// A bucket that mirrors another of the same account lists as empty, without an error, though it holds
// the other's entries. The promise of a complete listing leaves it out.
func TestListingOfAMirrorIsUnchanged(t *testing.T) {
	client := listingClient(t, listingServer(t))
	listingBucket(t, client, "ORIGIN", 1, nil, "diag.1")
	mirror, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: "MIRROR", Mirror: &jetstream.StreamSource{Name: "ORIGIN"}})
	require.NoError(t, err)
	_, err = probe.Await(t.Context(), func(ctx context.Context) (uint64, error) {
		status, err := mirror.Status(ctx)
		if err != nil {
			return 0, err
		}
		return status.Values(), nil
	}, func(entries uint64) bool { return entries == 1 })
	require.NoError(t, err)
	for _, listing := range filteredListings {
		keys, err := listing.list(t.Context(), mirror, listing.pattern)
		require.NoError(t, err, listing.name)
		require.Empty(t, keys, listing.name)
	}
	keys, err := client.KeysByPrefixDirect(t.Context(), "MIRROR", "diag.")
	require.NoError(t, err)
	require.Empty(t, keys)
}

// revisedEntry is an ownershipEntry with the revision and operation that a checked listing reads.
type revisedEntry struct {
	ownershipEntry
	revision uint64
	op       jetstream.KeyValueOp
}

func (e revisedEntry) Revision() uint64 { return e.revision }

func (e revisedEntry) Operation() jetstream.KeyValueOp { return e.op }

// checkOrderBucket is a bucket whose listing check answers what check returns.
type checkOrderBucket struct {
	scriptedWatchBucket
	check func() []string
	until uint64
}

func (b checkOrderBucket) KeysMissedByWatch(context.Context, string, []string, uint64) ([]string, uint64, error) {
	return b.check(), b.until, nil
}

// For a user who may not delete consumers, stopping the watcher outlasts the listing's time. A check
// made after it would fail each of that user's listings.
func TestListingIsCheckedBeforeItsWatcherStops(t *testing.T) {
	watcher := closedOnStopWatcher(nil)
	checks := 0
	bucket := checkOrderBucket{scriptedWatchBucket{watch: func(context.Context, []string) (jetstream.KeyWatcher, error) {
		return watcher, nil
	}}, func() []string {
		checks++
		require.Zero(t, watcher.calls.Load(), "the watcher was stopped before the check")
		return nil
	}, 0}
	_, err := FilteredKeys(t.Context(), bucket, "a.>")
	require.NoError(t, err)
	require.Equal(t, 1, checks)
}
