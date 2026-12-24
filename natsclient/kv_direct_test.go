package natsclient

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/metric"
)

// directBucket is the bucket the scripted replies speak for.
const directBucket = "DIRECT"

// directServer is an embedded server that keeps its files under the test's directory, with a client
// that logs to log and counts on registry.
func directServer(t *testing.T, log *slog.Logger, registry *metric.MetricsRegistry) *Client {
	t.Helper()
	// Own server: the replies are scripted by a subscriber on the server's own subject, which a server
	// that also serves the bucket's direct reads would answer first.
	server, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true, JetStream: true, StoreDir: t.TempDir(),
	})
	require.NoError(t, err)
	server.Start()
	t.Cleanup(func() {
		server.Shutdown()
		server.WaitForShutdown()
	})
	require.True(t, server.ReadyForConnections(lifecycleBound), "embedded server not ready")
	client, err := NewClient(server.ClientURL(), WithLogger(log), WithMetrics(registry))
	require.NoError(t, err)
	require.NoError(t, client.Connect(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), lifecycleBound)
		defer cancel()
		require.NoError(t, client.Close(ctx))
	})
	return client
}

// script answers every direct read of directBucket with replies, in order, until the test ends. The
// read may return at a reply that is not the last, so the cleanup waits for the callback, which
// reports on t: the closed handler runs after it has returned (nats.go v1.56.0, Conn.waitForMsgs).
func script(t *testing.T, client *Client, replies ...nats.Header) {
	t.Helper()
	conn := client.GetConnection()
	sub, err := conn.Subscribe("$JS.API.DIRECT.GET.KV_"+directBucket, func(request *nats.Msg) {
		for _, header := range replies {
			if err := conn.PublishMsg(&nats.Msg{Subject: request.Reply, Header: header}); err != nil {
				t.Errorf("script a reply: %v", err)
			}
		}
	})
	require.NoError(t, err)
	done := make(chan struct{})
	sub.SetClosedHandler(func(string) { close(done) })
	t.Cleanup(func() {
		require.NoError(t, sub.Unsubscribe())
		<-done
	})
}

// fillWithoutDirect creates directBucket holding keys, on a stream that does not serve direct reads.
func fillWithoutDirect(t *testing.T, client *Client, keys ...string) {
	t.Helper()
	kv, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: directBucket})
	require.NoError(t, err)
	for _, key := range keys {
		_, err := kv.Put(t.Context(), key, nil)
		require.NoError(t, err)
	}
	js, err := client.JetStream()
	require.NoError(t, err)
	stream, err := js.Stream(t.Context(), "KV_"+directBucket)
	require.NoError(t, err)
	cfg := stream.CachedInfo().Config
	cfg.AllowDirect = false
	_, err = js.UpdateStream(t.Context(), cfg)
	require.NoError(t, err)
}

// entry is the server's reply for key at sequence, sent after the one at previous; extra adds headers.
func entry(key, sequence, previous string, extra ...string) nats.Header {
	header := nats.Header{
		"Nats-Subject": {"$KV." + directBucket + "." + key}, "Nats-Sequence": {sequence},
		"Nats-Last-Sequence": {previous},
	}
	for i := 0; i < len(extra); i += 2 {
		header[extra[i]] = []string{extra[i+1]}
	}
	return header
}

func status(code, text string) nats.Header {
	return nats.Header{"Status": {code}, "Description": {text}}
}

// end is the server's end marker after the entry at last, with unsent entries left.
func end(last, unsent string) nats.Header {
	header := status("204", "EOB")
	header["Nats-Last-Sequence"], header["Nats-Num-Pending"] = []string{last}, []string{unsent}
	return header
}

// directFallbacks is what registry's fallback counter holds, by reason.
func directFallbacks(t *testing.T, registry *metric.MetricsRegistry) map[string]float64 {
	t.Helper()
	families, err := registry.PrometheusRegistry().Gather()
	require.NoError(t, err)
	counts := map[string]float64{}
	for _, family := range families {
		if family.GetName() != "semengine_nats_direct_read_fallbacks_total" {
			continue
		}
		for _, m := range family.GetMetric() {
			require.Len(t, m.GetLabel(), 1)
			require.Equal(t, "reason", m.GetLabel()[0].GetName())
			counts[m.GetLabel()[0].GetValue()] = m.GetCounter().GetValue()
		}
	}
	return counts
}

// A whole reply: live entries, the markers of removed ones, and live entries whose headers name an
// operation or a reason that is not a removal.
func TestKeysByPrefixDirectLeavesOutMarkers(t *testing.T) {
	registry := metric.NewMetricsRegistry()
	client := directServer(t, slog.New(slog.DiscardHandler), registry)
	script(t, client, entry("a.1", "3", "0"), entry("a.2", "4", "3", "KV-Operation", "DEL"),
		entry("a.3", "7", "4", "KV-Operation", "PURGE"), entry("a.4", "9", "7", "Nats-Marker-Reason", "MaxAge"),
		entry("a.5", "10", "9", "Nats-Marker-Reason", "Purge"), entry("a.6", "11", "10", "Nats-Marker-Reason", "Remove"),
		entry("a.7", "12", "11", "KV-Operation", "PUT"), entry("a.8", "15", "12", "Nats-Marker-Reason", "Unknown"),
		entry("a.9", "16", "15"), end("16", "0"))
	keys, err := client.KeysByPrefixDirect(t.Context(), directBucket, "a.")
	require.NoError(t, err)
	require.Equal(t, []string{"a.1", "a.7", "a.8", "a.9"}, keys)
	require.Empty(t, directFallbacks(t, registry), "a direct answer is no fallback")
}

func TestKeysByPrefixDirectCutShort(t *testing.T) {
	first, second := entry("a.1", "3", "0"), entry("a.2", "4", "3")
	for _, tc := range []struct {
		name    string
		replies []nats.Header
		wantErr string
	}{
		{"the first entry is lost", []nats.Header{second, end("4", "0")}, "reply lost entries"},
		{"a later entry is lost", []nats.Header{first, entry("a.3", "7", "4"), end("7", "0")}, "reply lost entries"},
		{"the last entry is lost", []nats.Header{first, end("4", "0")}, "reply lost entries"},
		{"the server stopped early", []nats.Header{first, end("3", "1")}, "entries unsent"},
		{"an entry of another bucket", []nats.Header{{"Nats-Subject": {"$KV.OTHER.a.1"}, "Nats-Sequence": {"3"},
			"Nats-Last-Sequence": {"0"}}, end("3", "0")}, "outside bucket"},
		{"no end marker", []nats.Header{first}, context.DeadlineExceeded.Error()},
		{"no reply", nil, context.DeadlineExceeded.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := directServer(t, slog.New(slog.DiscardHandler), nil)
			script(t, client, tc.replies...)
			ctx := t.Context()
			if tc.wantErr == context.DeadlineExceeded.Error() {
				// Own deadline: what the call does when its time runs out is what is tested.
				bounded, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
				defer cancel()
				ctx = bounded
			}
			keys, err := client.KeysByPrefixDirect(ctx, directBucket, "a.")
			require.ErrorContains(t, err, tc.wantErr)
			require.Nil(t, keys)
		})
	}
}

// The bucket holds two keys and its stream does not serve direct reads, so each scripted reply is the
// only one, and keys other than the script's can only come from a listing.
func TestKeysByPrefixDirectListsWhenDeclined(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replies []nats.Header // nil: nothing serves the subject
		answer  string        // in the debug line; empty: answered without a listing
		reason  string        // the fallback is counted under
	}{
		{"direct reads switched off", nil, "no responders", "no_responders"},
		{"a server without the request", []nats.Header{status("408", "Empty Request")}, "408 Empty Request", "other"},
		{"too many entries", []nats.Header{status("413", "Too Many Results")}, "413 Too Many Results", "too_many_results"},
		{"an entry not found", []nats.Header{status("404", "Message Not Found")}, "404 Message Not Found", "other"},
		{"an entry not found after one was sent", []nats.Header{entry("a.9", "3", "0"), status("404", "Message Not Found")},
			"404 Message Not Found", "other"},
		{"no entry after one was sent", []nats.Header{entry("a.9", "3", "0"), status("404", "No Results")},
			"404 No Results", "other"},
		{"no entry", []nats.Header{status("404", "No Results")}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logger, logged := debugLog()
			registry := metric.NewMetricsRegistry()
			client := directServer(t, logger, registry)
			fillWithoutDirect(t, client, "a.1", "a.2", "b.1")
			if tc.replies != nil {
				script(t, client, tc.replies...)
			}

			keys, err := client.KeysByPrefixDirect(t.Context(), directBucket, "a.")
			require.NoError(t, err)
			// The call logs before it lists, on this goroutine, and nothing else logs until Close.
			const line = `msg="KV direct read declined, listing instead"`
			if tc.answer == "" {
				require.Nil(t, keys)
				require.Empty(t, directFallbacks(t, registry))
				require.NotContains(t, logged.String(), line)
				return
			}
			require.ElementsMatch(t, []string{"a.1", "a.2"}, keys)
			require.Contains(t, logged.String(), "level=DEBUG "+line)
			require.Contains(t, logged.String(), tc.answer)
			require.Equal(t, map[string]float64{tc.reason: 1}, directFallbacks(t, registry))
		})
	}
}

// cancelOnDecline is a log handler that ends a context when the client logs a declined direct read,
// which it does after the direct read and before the listing.
type cancelOnDecline struct {
	slog.Handler
	cancel context.CancelFunc
}

func (h cancelOnDecline) Enabled(context.Context, slog.Level) bool { return true }

func (h cancelOnDecline) Handle(_ context.Context, record slog.Record) error {
	if strings.Contains(record.Message, "direct read declined") {
		h.cancel()
	}
	return nil
}

func TestKeysByPrefixDirectListsUnderTheSameContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := directServer(t, slog.New(cancelOnDecline{slog.DiscardHandler, cancel}), nil)
	fillWithoutDirect(t, client, "a.1")

	keys, err := client.KeysByPrefixDirect(ctx, directBucket, "a.")
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, keys)
}

func TestKeysByPrefixDirectRefusesABadPrefix(t *testing.T) {
	client, err := NewClient("nats://unused")
	require.NoError(t, err)
	for _, prefix := range []string{"a", "a..", strings.Repeat("a", MaxKVWildcardFilterBytes) + "."} {
		keys, err := client.KeysByPrefixDirect(t.Context(), directBucket, prefix)
		// An unconnected client that asked would answer "JetStream not initialized".
		require.ErrorIs(t, err, errInvalidKVContractInput, "prefix %q", prefix)
		require.Nil(t, keys)
	}
}
