//go:build integration

package natsclient

import (
	"context"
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

// TestWaitForBucket_MissingBucketSaysSo: when the wait ends after the server answered that the
// bucket does not exist, the error names the bucket and matches the server's answer beside the
// context's end. The second lookup is sent only once the first was answered, so the test cancels
// after it sees the second. How a passed timeout reads is TestWaitForBucket_EndsWithItsTimeoutOrContext's.
func TestWaitForBucket_MissingBucketSaysSo(t *testing.T) {
	client := newFixtureClient(t).Client
	const bucket = "NEVER_CREATED"

	lookups, err := client.GetConnection().SubscribeSync("$JS.API.STREAM.INFO.KV_" + bucket)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lookups.Unsubscribe() })

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := client.WaitForBucket(ctx, bucket, time.Hour)
		done <- err
	}()
	for range 2 {
		_, err := lookups.NextMsgWithContext(t.Context())
		require.NoError(t, err)
	}
	cancel()

	err = <-done
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, err, jetstream.ErrBucketNotFound)
	require.ErrorContains(t, err, `"NEVER_CREATED"`)
}
