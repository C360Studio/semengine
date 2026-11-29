package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
// starts from the empty one.
func (w *natsKVWriter) merge(ctx context.Context, bucket, key string, fields map[string]any) error {
	store, err := w.store(ctx, bucket)
	if err != nil {
		return err
	}
	return store.UpdateJSON(ctx, key, func(current map[string]any) error {
		for k, v := range fields {
			current[k] = v
		}
		return nil
	})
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
