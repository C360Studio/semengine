package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// natsKVWriter writes update_kv documents over NATS KV. It opens a bucket only
// if the bucket exists and never creates one: a bucket name a rule misspells,
// or one a message fills in, would otherwise become a bucket no reader
// watches. It refuses a bucket a framework component owns before opening
// anything, whatever its caller checked. It keeps one handle for each bucket
// it has opened, so it holds handles only for buckets that exist. Safe for
// concurrent use.
type natsKVWriter struct {
	client *natsclient.Client

	mu     sync.Mutex
	stores map[string]*natsclient.KVStore
}

var _ kvWriter = (*natsKVWriter)(nil)

// newNATSKVWriter builds the writer over client. A nil client is refused,
// classified invalid.
func newNATSKVWriter(client *natsclient.Client) (*natsKVWriter, error) {
	if client == nil {
		return nil, errs.Classified(errs.ErrorInvalid, errors.New("rule KV writer: no NATS client"))
	}
	return &natsKVWriter{client: client, stores: make(map[string]*natsclient.KVStore)}, nil
}

// put replaces the document at key in bucket with doc.
func (w *natsKVWriter) put(ctx context.Context, bucket, key string, doc map[string]any) error {
	store, err := w.store(ctx, bucket)
	if err != nil {
		return err
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return errs.Classified(errs.ErrorInvalid, fmt.Errorf("encode the document: %w", err))
	}
	_, err = store.Put(ctx, key, data)
	return err
}

// merge sets fields' top-level keys in the document at key in bucket, keeping
// its other keys, through a compare-and-set update; a key with no document
// starts from the empty one. The stored document is decoded keeping each
// number's digits, so a key the merge does not set is written back as it was
// stored. A stored value that is not one JSON object, null included, fails the
// merge and stays as it is.
func (w *natsKVWriter) merge(ctx context.Context, bucket, key string, fields map[string]any) error {
	store, err := w.store(ctx, bucket)
	if err != nil {
		return err
	}
	return store.UpdateWithRetry(ctx, key, func(stored []byte) ([]byte, error) {
		current := map[string]any{}
		if len(stored) > 0 {
			doc, err := decodeStoredObject(stored)
			if err != nil {
				return nil, errs.Classified(errs.ErrorInvalid, fmt.Errorf("merge into key %q of bucket %q: %w", key, bucket, err))
			}
			current = doc
		}
		for k, v := range fields {
			current[k] = v
		}
		return json.Marshal(current)
	})
}

// decodeStoredObject decodes stored as one JSON object, its numbers as
// json.Number.
func decodeStoredObject(stored []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(stored))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("the stored value is not JSON: %w", err)
	}
	// A second decode must find the end: More would miss a stray closing
	// brace or bracket after the value.
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("the stored value goes on after its first JSON value")
	}
	doc, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("the stored value is %s, not a JSON object", jsonKind(value))
	}
	return doc, nil
}

// jsonKind names the kind of a decoded JSON value.
func jsonKind(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case []any:
		return "an array"
	case string:
		return "a string"
	case json.Number:
		return "a number"
	case bool:
		return "a boolean"
	default:
		return fmt.Sprintf("%T", value)
	}
}

// store returns the handle for bucket, opening the bucket the first time.
// Two first writes may both open it; the handle stored first is kept, and the
// lock is not held while NATS answers.
func (w *natsKVWriter) store(ctx context.Context, bucket string) (*natsclient.KVStore, error) {
	if err := kvcatalog.CheckGenericWrite(bucket); err != nil {
		return nil, err
	}
	w.mu.Lock()
	store, ok := w.stores[bucket]
	w.mu.Unlock()
	if ok {
		return store, nil
	}
	kv, err := w.client.GetKeyValueBucket(ctx, bucket)
	if err != nil {
		if errors.Is(err, jetstream.ErrBucketNotFound) {
			// The product that owns the bucket may create it after the rule
			// processor starts, so a later attempt can succeed.
			return nil, errs.Classified(errs.ErrorTransient,
				fmt.Errorf("bucket %q does not exist, and update_kv never creates one: %w", bucket, err))
		}
		return nil, fmt.Errorf("open bucket %q: %w", bucket, err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if existing, ok := w.stores[bucket]; ok {
		return existing, nil
	}
	store = w.client.NewKVStore(kv)
	w.stores[bucket] = store
	return store, nil
}
