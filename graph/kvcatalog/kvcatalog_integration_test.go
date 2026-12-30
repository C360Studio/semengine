//go:build integration

package kvcatalog

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestIntegration_RetentionPolicyIsPerDescriptor proves a no-lifecycle
// descriptor strips a foreign TTL through the catalog acquisition seam.
func TestIntegration_RetentionPolicyIsPerDescriptor(t *testing.T) {
	ctx := t.Context()
	client := fixtureClient(t)

	// EMBEDDING_INDEX pre-created dirty with a foreign TTL (declared
	// no-lifecycle in the catalog).
	_, err := client.CreateKeyValueBucket(ctx, jetstream.KeyValueConfig{
		Bucket: graph.BucketEmbeddingIndex,
		TTL:    7 * 24 * time.Hour,
	})
	require.NoError(t, err)

	embedding, err := EnsureCatalogBucket(ctx, client, graph.BucketEmbeddingIndex)
	require.NoError(t, err)
	maxAge, _, err := natsclient.BucketRetention(ctx, embedding)
	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), maxAge,
		"EMBEDDING_INDEX's foreign TTL must be STRIPPED (declared no-lifecycle)")
}

// TestIntegration_OpenCatalogReader_AbsentNamesTheCatalogOwner: the reader
// seam's not-ready error carries the catalog Owner so an operator reads "wait
// for / deploy graph-ingest", and the bucket stays absent.
func TestIntegration_OpenCatalogReader_AbsentNamesTheCatalogOwner(t *testing.T) {
	ctx := t.Context()
	client := fixtureClient(t)

	_, err := OpenCatalogReader(ctx, client, graph.BucketEntityStates)
	require.Error(t, err)

	var classified *errs.ClassifiedError
	require.True(t, errors.As(err, &classified))
	assert.Equal(t, errs.ErrorTransient, classified.Class)
	assert.Equal(t, graph.ErrorCodeIndexNotReady, classified.Code,
		"the not-ready code must be the one classified consumers already handle")
	assert.Nil(t, classified.Detail)
	assert.Contains(t, err.Error(), "graph-ingest",
		"the error must name the catalog owner of ENTITY_STATES")
	assert.EqualError(t, errors.Unwrap(classified),
		`framework bucket "ENTITY_STATES" is not ready: its owner (graph-ingest) has not provisioned it in this deployment`)

	_, gerr := client.GetKeyValueBucket(ctx, graph.BucketEntityStates)
	assert.ErrorIs(t, gerr, jetstream.ErrBucketNotFound,
		"the reader seam must never create the bucket")
}

// TestIntegration_OpenCatalogReader_DelegatesOnlyReadCapabilities proves the
// private wrapper delegates every approved method while its dynamic type
// cannot be asserted back to the write-capable JetStream handle.
func TestIntegration_OpenCatalogReader_DelegatesOnlyReadCapabilities(t *testing.T) {
	ctx := t.Context()
	client := fixtureClient(t)

	ownerBucket, err := EnsureCatalogBucket(ctx, client, graph.BucketEntityStates)
	require.NoError(t, err)
	_, err = ownerBucket.Put(ctx, "acme.ops.robotics.gcs.drone.001", []byte("value"))
	require.NoError(t, err)

	reader, err := OpenCatalogReader(ctx, client, graph.BucketEntityStates)
	require.NoError(t, err)

	_, isKeyValue := any(reader).(jetstream.KeyValue)
	assert.False(t, isKeyValue, "reader dynamic type must not expose the full write-capable handle")
	_, canPut := any(reader).(interface {
		Put(context.Context, string, []byte) (uint64, error)
	})
	assert.False(t, canPut, "reader dynamic type must not expose a mutation capability")

	entry, err := reader.Get(ctx, "acme.ops.robotics.gcs.drone.001")
	require.NoError(t, err)
	assert.Equal(t, []byte("value"), entry.Value())

	// A product lists a catalog bucket through natsclient.FilteredKeys, which
	// reads the reader's WatchFiltered.
	all, err := natsclient.FilteredKeys(ctx, reader, ">")
	require.NoError(t, err)
	assert.Equal(t, []string{"acme.ops.robotics.gcs.drone.001"}, all)

	filtered, err := natsclient.FilteredKeys(ctx, reader, "acme.ops.>")
	require.NoError(t, err)
	assert.Equal(t, []string{"acme.ops.robotics.gcs.drone.001"}, filtered)

	watcher, err := reader.Watch(ctx, "acme.ops.>")
	require.NoError(t, err)
	require.NoError(t, watcher.Stop())

	watcher, err = reader.WatchAll(ctx)
	require.NoError(t, err)
	require.NoError(t, watcher.Stop())

	status, err := reader.Status(ctx)
	require.NoError(t, err)
	assert.Equal(t, graph.BucketEntityStates, status.Bucket())
}

// overwrittenReader overwrites key the moment its watcher delivers it, leaves that delivery out, and
// delivers the newer entry after the end-of-snapshot marker: a listing that stops there misses the key.
type overwrittenReader struct {
	CatalogReader
	key       string
	overwrite func() error
}

type overwrittenWatcher struct {
	jetstream.KeyWatcher
	updates chan jetstream.KeyValueEntry
}

func (w overwrittenWatcher) Updates() <-chan jetstream.KeyValueEntry { return w.updates }

func (r overwrittenReader) WatchFiltered(ctx context.Context, keys []string, opts ...jetstream.WatchOpt) (jetstream.KeyWatcher, error) {
	native, err := r.CatalogReader.WatchFiltered(ctx, keys, opts...)
	if err != nil {
		return nil, err
	}
	watcher := overwrittenWatcher{native, make(chan jetstream.KeyValueEntry)}
	go func() { // ends when the listing, having stopped the watcher, has drained Updates
		defer close(watcher.updates)
		overwritten, marked := false, false
		var newer jetstream.KeyValueEntry
		for entry := range native.Updates() {
			switch {
			case entry == nil:
				marked = true
				watcher.updates <- nil
			case entry.Key() != r.key:
				watcher.updates <- entry
			case !overwritten:
				overwritten = true
				if r.overwrite() != nil {
					return // the listing fails: its watcher closed early
				}
			default:
				newer = entry
			}
			if marked && newer != nil {
				watcher.updates <- newer
				newer = nil
			}
		}
	}()
	return watcher, nil
}

// spec: transport-client / Every key listing over a client's bucket makes that promise
func TestIntegration_CatalogReaderListingIsChecked(t *testing.T) {
	client := fixtureClient(t)
	bucket, err := EnsureCatalogBucket(t.Context(), client, graph.BucketEntityStates)
	require.NoError(t, err)
	keys := []string{"acme.ops.robotics.gcs.drone.001", "acme.ops.robotics.gcs.drone.002"}
	for _, key := range keys {
		_, err := bucket.Put(t.Context(), key, []byte("value"))
		require.NoError(t, err)
	}
	reader, err := OpenCatalogReader(t.Context(), client, graph.BucketEntityStates)
	require.NoError(t, err)
	opened := reader.(*catalogReader)
	opened.CatalogReader = overwrittenReader{opened.CatalogReader, keys[1], func() error {
		_, err := bucket.Put(t.Context(), keys[1], []byte("newer"))
		return err
	}}

	got, err := natsclient.FilteredKeys(t.Context(), reader, "acme.ops.>")
	require.NoError(t, err)
	require.ElementsMatch(t, keys, got)
}
