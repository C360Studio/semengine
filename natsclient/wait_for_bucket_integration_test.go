//go:build integration

package natsclient

import (
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
)

// TestWaitForBucket_ReturnsABucketCreatedAfterTheWaitBegan is the case WaitForBucket exists for:
// a component waits for a bucket another component has not created yet. Each attempt asks the
// server for the bucket's stream, so the test watches those requests and creates the bucket only
// after the second one, which is sent only once the first attempt has found nothing.
func TestWaitForBucket_ReturnsABucketCreatedAfterTheWaitBegan(t *testing.T) {
	client := newFixtureClient(t).Client
	ctx := t.Context()
	const bucket = "LATE_BUCKET"

	attempts, err := client.GetConnection().SubscribeSync("$JS.API.STREAM.INFO.KV_" + bucket)
	require.NoError(t, err)
	t.Cleanup(func() { _ = attempts.Unsubscribe() })

	type result struct {
		kv  jetstream.KeyValue
		err error
	}
	done := make(chan result, 1)
	go func() {
		kv, err := client.WaitForBucket(ctx, bucket, time.Hour)
		done <- result{kv, err}
	}()

	for range 2 {
		_, err := attempts.NextMsgWithContext(ctx)
		require.NoError(t, err)
	}
	_, err = client.CreateKeyValueBucket(ctx, jetstream.KeyValueConfig{Bucket: bucket})
	require.NoError(t, err)

	got := <-done
	require.NoError(t, got.err)
	require.Equal(t, bucket, got.kv.Bucket())
}

// TestWaitForBucket_ShortTimeoutMakesTwoLookups: a timeout is a budget of lookups, not a deadline.
// 750 ms buys one lookup at once plus 750/500 = 1 watcher attempt, so a bucket that never appears
// costs exactly two lookups, and the error names it. The test counts the lookups the client sent:
// after WaitForBucket returns, it publishes a marker on the lookup subject from the same
// connection, and NATS delivers one publisher's messages in order, so every lookup arrives before
// the marker.
func TestWaitForBucket_ShortTimeoutMakesTwoLookups(t *testing.T) {
	client := newFixtureClient(t).Client
	ctx := t.Context()
	const bucket = "NEVER_CREATED"
	subject := "$JS.API.STREAM.INFO.KV_" + bucket

	lookups, err := client.GetConnection().SubscribeSync(subject)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lookups.Unsubscribe() })

	kv, err := client.WaitForBucket(ctx, bucket, 750*time.Millisecond)
	require.Error(t, err)
	require.Nil(t, kv)
	require.True(t, strings.Contains(err.Error(), `"NEVER_CREATED"`), "error %q does not name the bucket", err)

	const marker = "lookup-count-marker"
	require.NoError(t, client.GetConnection().Publish(subject, []byte(marker)))
	count := 0
	for {
		msg, err := lookups.NextMsgWithContext(ctx)
		require.NoError(t, err)
		if string(msg.Data) == marker {
			break
		}
		count++
	}
	require.Equal(t, 2, count, "lookups for a 750 ms timeout: one at once plus one watcher attempt")
}
