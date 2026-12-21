//go:build integration

package natsclient

import (
	"context"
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

// TestWaitForBucket_MissingBucketIsAnErrorNamingIt: when the bucket never appears, the wait ends
// with an error that names it, not a nil bucket.
func TestWaitForBucket_MissingBucketIsAnErrorNamingIt(t *testing.T) {
	client := newFixtureClient(t).Client

	// A timeout below one retry interval makes exactly one attempt.
	kv, err := client.WaitForBucket(context.Background(), "NEVER_CREATED", time.Millisecond)
	require.Error(t, err)
	require.Nil(t, kv)
	require.True(t, strings.Contains(err.Error(), `"NEVER_CREATED"`), "error %q does not name the bucket", err)
}
