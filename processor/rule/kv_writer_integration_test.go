//go:build integration

package rule

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// productBucket is a bucket a product creates and its rules write.
const productBucket = "APP_PLAN_STATES"

// storedDoc reads the document at key in bucket as JSON text.
func storedDoc(t *testing.T, client *natsclient.Client, bucket, key string) string {
	t.Helper()
	kv, err := client.GetKeyValueBucket(t.Context(), bucket)
	require.NoError(t, err)
	entry, err := kv.Get(t.Context(), key)
	require.NoError(t, err)
	return string(entry.Value())
}

// exactDoc decodes doc keeping every number's digits, so a comparison sees a
// change a float64 round trip would hide.
func exactDoc(t *testing.T, doc string) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(doc))
	decoder.UseNumber()
	var out map[string]any
	require.NoError(t, decoder.Decode(&out), doc)
	return out
}

// bucketNames lists every KV bucket on the server.
func bucketNames(t *testing.T, client *natsclient.Client) []string {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	lister := js.KeyValueStoreNames(t.Context())
	var names []string
	for name := range lister.Name() {
		names = append(names, name)
	}
	require.NoError(t, lister.Error())
	return names
}

// Requirements: rule-actions/"A KV write goes only into a bucket that exists"
// and "A KV write never reaches a catalogued framework bucket" (the writer's
// own check), against a real NATS server.
func TestKVWriter(t *testing.T) {
	newWriter := func(t *testing.T) (*natsKVWriter, *natsclient.Client) {
		t.Helper()
		client := natsfixture.Open(t, shared.Reset(t), openClient)
		writer, err := newNATSKVWriter(client)
		require.NoError(t, err)
		return writer, client
	}

	t.Run("a bucket that does not exist is neither written nor created", func(t *testing.T) {
		writer, client := newWriter(t)
		for _, write := range []func() error{
			func() error { return writer.put(t.Context(), productBucket, "plan.1", map[string]any{"a": 1}) },
			func() error { return writer.merge(t.Context(), productBucket, "plan.1", map[string]any{"a": 1}) },
		} {
			err := write()
			require.ErrorIs(t, err, jetstream.ErrBucketNotFound)
			assert.ErrorContains(t, err, `"`+productBucket+`"`)
			// The product may create the bucket later, so the failure is
			// transient.
			assert.True(t, errs.IsTransient(err), "classified transient: %v", err)
		}

		_, err := client.GetKeyValueBucket(t.Context(), productBucket)
		require.ErrorIs(t, err, jetstream.ErrBucketNotFound, "the bucket still does not exist")
		assert.Empty(t, bucketNames(t, client))
	})

	t.Run("put replaces the document, merge keeps the stored keys", func(t *testing.T) {
		writer, client := newWriter(t)
		_, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: productBucket})
		require.NoError(t, err)

		require.NoError(t, writer.put(t.Context(), productBucket, "plan.1", map[string]any{"a": 1}))
		assert.JSONEq(t, `{"a": 1}`, storedDoc(t, client, productBucket, "plan.1"))
		require.NoError(t, writer.merge(t.Context(), productBucket, "plan.1", map[string]any{"b": 2}))
		assert.JSONEq(t, `{"a": 1, "b": 2}`, storedDoc(t, client, productBucket, "plan.1"))
		require.NoError(t, writer.merge(t.Context(), productBucket, "plan.1", map[string]any{"a": "x"}))
		assert.JSONEq(t, `{"a": "x", "b": 2}`, storedDoc(t, client, productBucket, "plan.1"))
		require.NoError(t, writer.put(t.Context(), productBucket, "plan.1", map[string]any{"c": 3}))
		assert.JSONEq(t, `{"c": 3}`, storedDoc(t, client, productBucket, "plan.1"))

		// A merge into a key with no document starts from the empty one.
		require.NoError(t, writer.merge(t.Context(), productBucket, "plan.2", map[string]any{"b": 2}))
		assert.JSONEq(t, `{"b": 2}`, storedDoc(t, client, productBucket, "plan.2"))
	})

	t.Run("a merge keeps stored numbers to the digit, nested ones too", func(t *testing.T) {
		writer, client := newWriter(t)
		kv, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: productBucket})
		require.NoError(t, err)
		_, err = kv.Put(t.Context(), "plan.1",
			[]byte(`{"id": 9007199254740993, "nested": {"n": 12345678901234567890, "f": 0.1}, "list": [9007199254740995]}`))
		require.NoError(t, err)

		require.NoError(t, writer.merge(t.Context(), productBucket, "plan.1", map[string]any{"status": "ready"}))
		assert.Equal(t, map[string]any{
			"id":     json.Number("9007199254740993"),
			"nested": map[string]any{"n": json.Number("12345678901234567890"), "f": json.Number("0.1")},
			"list":   []any{json.Number("9007199254740995")},
			"status": "ready",
		}, exactDoc(t, storedDoc(t, client, productBucket, "plan.1")))
	})

	t.Run("a stored value that is not an object fails the merge and stays", func(t *testing.T) {
		writer, client := newWriter(t)
		kv, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: productBucket})
		require.NoError(t, err)
		for i, stored := range []string{`null`, `[1, 2]`, `"text"`, `5`, `{"a": 1} {"b": 2}`, `{"id": 1}}`, `{"id": 1}]`} {
			key := fmt.Sprintf("plan.%d", i)
			revision, err := kv.Put(t.Context(), key, []byte(stored))
			require.NoError(t, err)

			err = writer.merge(t.Context(), productBucket, key, map[string]any{"status": "ready"})
			requireInvalidNaming(t, err, `"`+key+`"`)
			entry, err := kv.Get(t.Context(), key)
			require.NoError(t, err)
			assert.Equal(t, stored, string(entry.Value()), "the stored value is unchanged")
			assert.Equal(t, revision, entry.Revision(), "nothing was written")
		}
	})

	t.Run("a framework bucket is refused before any bucket is opened or created", func(t *testing.T) {
		writer, client := newWriter(t)
		// ENTITY_STATES exists, so a write that got past the check would land.
		_, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: "ENTITY_STATES"})
		require.NoError(t, err)

		for _, tc := range []struct{ bucket, owner string }{
			{"ENTITY_STATES", "graph-ingest"},
			{"semengine_config_acme_dep", "config.Manager"},
		} {
			for _, write := range []func() error{
				func() error {
					return writer.put(t.Context(), tc.bucket, "platform_identity", map[string]any{"id": "x"})
				},
				func() error {
					return writer.merge(t.Context(), tc.bucket, "platform_identity", map[string]any{"id": "x"})
				},
			} {
				err := write()
				require.Error(t, err)
				assert.True(t, errs.IsInvalid(err), "classified invalid: %v", err)
				assert.ErrorContains(t, err, `"`+tc.bucket+`"`)
				assert.ErrorContains(t, err, tc.owner)
			}
		}

		kv, err := client.GetKeyValueBucket(t.Context(), "ENTITY_STATES")
		require.NoError(t, err)
		_, err = kv.Get(t.Context(), "platform_identity")
		require.ErrorIs(t, err, jetstream.ErrKeyNotFound, "nothing is written")
		assert.Equal(t, []string{"ENTITY_STATES"}, bucketNames(t, client), "no bucket is created")
	})

	t.Run("concurrent writes into one bucket all land", func(t *testing.T) {
		writer, client := newWriter(t)
		_, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: productBucket})
		require.NoError(t, err)

		const writers = 8
		errsOf := make([]error, writers)
		var wg sync.WaitGroup
		for i := range writers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errsOf[i] = writer.put(t.Context(), productBucket, fmt.Sprintf("plan.%d", i), map[string]any{"n": i})
			}()
		}
		wg.Wait()
		for i := range writers {
			require.NoError(t, errsOf[i])
			var doc map[string]int
			require.NoError(t, json.Unmarshal([]byte(storedDoc(t, client, productBucket, fmt.Sprintf("plan.%d", i))), &doc))
			assert.Equal(t, map[string]int{"n": i}, doc)
		}
	})
}
