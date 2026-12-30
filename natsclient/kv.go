package natsclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/retry"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// KVEntry wraps a KV entry with its revision for CAS operations
type KVEntry struct {
	Key      string
	Value    []byte
	Revision uint64
}

// KVOptions configures KV operations behavior
type KVOptions struct {
	MaxRetries            int           // Maximum CAS retry attempts
	RetryDelay            time.Duration // Initial delay between retries
	Timeout               time.Duration // Ends the wait for the server's answer, not a held write (measured at nats.go v1.55.0, ADR-112)
	MaxValueSize          int           // Maximum size for values (default: 1MB)
	UseExponentialBackoff bool          // Enable exponential backoff with jitter
	MaxRetryDelay         time.Duration // Maximum delay between retries
}

// DefaultKVOptions returns sensible defaults matching Graph processor
func DefaultKVOptions() KVOptions {
	return KVOptions{
		MaxRetries:            10, // Increased for high-contention scenarios
		RetryDelay:            10 * time.Millisecond,
		Timeout:               5 * time.Second,
		MaxValueSize:          1024 * 1024, // 1MB default max value size
		UseExponentialBackoff: true,
		MaxRetryDelay:         time.Second,
	}
}

// KVStore provides high-level KV operations with built-in CAS support
type KVStore struct {
	bucket  jetstream.KeyValue
	options KVOptions
	logger  *slog.Logger
}

// NewKVStore creates a new KV store with the given bucket. The store's key
// listings name every key that exists throughout, or return no keys and an error,
// when bucket was opened through a Client, has one replica and mirrors no other.
// One opened with nats.go itself, or wrapped in another type, is listed without
// that check, and a key overwritten meanwhile can be left out. A bucket that
// mirrors another of the same account is listed as empty, without an error.
//
// The promise leaves out a bucket that keeps several versions of a key when its
// watch is interrupted during the listing, as by a dropped connection, and
// resumed: the list can then miss a key that exists, or name a deleted one,
// without an error.
func (c *Client) NewKVStore(bucket jetstream.KeyValue, opts ...func(*KVOptions)) *KVStore {
	options := DefaultKVOptions()
	for _, opt := range opts {
		opt(&options)
	}

	return &KVStore{
		bucket:  bucket,
		options: options,
		logger:  c.logger,
	}
}

// applyTimeout applies the configured timeout to the context if set
func (kv *KVStore) applyTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if kv.options.Timeout > 0 {
		return context.WithTimeout(ctx, kv.options.Timeout)
	}
	return ctx, func() {} // no-op cancel
}

// Get retrieves a value with its revision for CAS operations
func (kv *KVStore) Get(ctx context.Context, key string) (*KVEntry, error) {
	if ctx == nil {
		return nil, nilContextErrorOf("KVStore", "Get")
	}
	ctx, cancel := kv.applyTimeout(ctx)
	defer cancel()

	entry, err := kv.bucket.Get(ctx, key)
	if err != nil {
		if IsKVNotFoundError(err) {
			return nil, ErrKVKeyNotFound
		}
		return nil, fmt.Errorf("kv get %s: %w", key, err)
	}

	return &KVEntry{
		Key:      key,
		Value:    entry.Value(),
		Revision: entry.Revision(),
	}, nil
}

// BucketLastSeq returns the backing stream's LastSeq for a KV bucket — the highest
// sequence ever assigned to the bucket, read fresh from the server on every call.
//
// It is the query-time "target" for revision-lag readiness (ADR-066): every
// committed write to the bucket has a Revision() <= LastSeq, and LastSeq is
// monotonic even under History=1 — a purge raises FirstSeq but never lowers
// LastSeq. LastSeq shares the same sequence space as KeyValueEntry.Revision()
// (both are stream sequence numbers), so a caller can compare an indexed-revision
// watermark directly against it. Prefer this over the last watch entry's
// Delta()==0: that cache is stale exactly in the committed-but-not-yet-delivered
// window this target must see through.
func BucketLastSeq(ctx context.Context, bucket interface {
	Status(context.Context) (jetstream.KeyValueStatus, error)
}) (uint64, error) {
	if ctx == nil {
		return 0, nilContextErrorOf("natsclient", "BucketLastSeq")
	}
	status, err := bucket.Status(ctx)
	if err != nil {
		return 0, fmt.Errorf("kv status: %w", err)
	}
	// The concrete JetStream-backed status exposes the backing stream info; the
	// KeyValueStatus interface itself does not surface LastSeq.
	bucketStatus, ok := status.(*jetstream.KeyValueBucketStatus)
	if !ok {
		return 0, fmt.Errorf("kv status: unexpected type %T, want *jetstream.KeyValueBucketStatus", status)
	}
	info := bucketStatus.StreamInfo()
	if info == nil {
		return 0, fmt.Errorf("kv status: nil backing stream info")
	}
	return info.State.LastSeq, nil
}

// BucketRetention returns a bucket's lifecycle-eviction config from its backing
// stream: maxAge (the KV bucket's TTL — age eviction) and maxBytes (size
// eviction; 0/negative = unlimited). Callers on the live graph assert both are
// non-binding — NATS age/size eviction is reachability-blind and would drop
// entities with live inbound edges (ADR-068). Mirrors BucketLastSeq: the
// KeyValueStatus interface does not surface these, so we read the concrete
// JetStream-backed status's stream config.
func BucketRetention(ctx context.Context, bucket jetstream.KeyValue) (maxAge time.Duration, maxBytes int64, err error) {
	if ctx == nil {
		return 0, 0, nilContextErrorOf("natsclient", "BucketRetention")
	}
	status, err := bucket.Status(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("kv status: %w", err)
	}
	bucketStatus, ok := status.(*jetstream.KeyValueBucketStatus)
	if !ok {
		return 0, 0, fmt.Errorf("kv status: unexpected type %T, want *jetstream.KeyValueBucketStatus", status)
	}
	info := bucketStatus.StreamInfo()
	if info == nil {
		return 0, 0, fmt.Errorf("kv status: nil backing stream info")
	}
	return info.Config.MaxAge, info.Config.MaxBytes, nil
}

// ErrGraphBucketRetention is returned by CheckNoLifecycleRetention when a
// bucket holding state that must not be evicted carries a lifecycle-eviction
// config. Sentinel so a boot path can classify it (fail-closed) distinctly from
// a transient status error.
//
// Two callers, one mechanical rule and two reasons for it: the live graph
// bucket (ADR-068 — eviction is reachability-blind) and the shared
// configuration bucket that holds the create-once platform identity (ADR-102 —
// an expired identity is reminted as a second authority that can never be
// reconciled). The exported name predates the second caller.
var ErrGraphBucketRetention = errors.New("bucket has lifecycle retention, which is forbidden for state that must not be evicted")

// CheckNoLifecycleRetention is the pure guardrail: it errors if a bucket's
// retention config is binding. maxAge > 0 (a TTL) is always a violation. maxBytes
// > 0 is a violation too — a size cap evicts by size, which is blind to whether
// the key it drops was reachable or was the deployment's own identity; a
// deployment that genuinely wants a non-binding crash backstop should size it far
// above steady state and treat hitting it as an alert, not configure it here.
// Pure + no I/O so it is unit-testable; the boot path pairs it with
// BucketRetention.
func CheckNoLifecycleRetention(name string, maxAge time.Duration, maxBytes int64) error {
	if maxAge > 0 {
		return fmt.Errorf("%w: bucket %q has TTL/MaxAge %s", ErrGraphBucketRetention, name, maxAge)
	}
	if maxBytes > 0 {
		return fmt.Errorf("%w: bucket %q has MaxBytes %d", ErrGraphBucketRetention, name, maxBytes)
	}
	return nil
}

// AssertNoLifecycleRetention reads this bucket's retention config and returns
// ErrGraphBucketRetention if it is binding — the boot-time guardrail for a live
// graph bucket (ADR-068) and for the shared configuration bucket that holds
// the create-once platform identity (ADR-102). A retention config here means
// some process won the get-or-create race with a TTL/size cap; fail-closed
// rather than silently expire state that cannot be regenerated.
func (kv *KVStore) AssertNoLifecycleRetention(ctx context.Context, name string) error {
	if ctx == nil {
		return nilContextErrorOf("KVStore", "AssertNoLifecycleRetention")
	}
	maxAge, maxBytes, err := BucketRetention(ctx, kv.bucket)
	if err != nil {
		return err
	}
	return CheckNoLifecycleRetention(name, maxAge, maxBytes)
}

// Put creates or updates a key without revision check (last writer wins)
func (kv *KVStore) Put(ctx context.Context, key string, value []byte) (uint64, error) {
	if ctx == nil {
		return 0, nilContextErrorOf("KVStore", "Put")
	}
	ctx, cancel := kv.applyTimeout(ctx)
	defer cancel()

	rev, err := kv.bucket.Put(ctx, key, value)
	if err != nil {
		return 0, fmt.Errorf("kv put %s: %w", key, err)
	}

	if kv.logger != nil {
		kv.logger.Debug("KV put", slog.String("key", key), slog.Uint64("revision", rev))
	}

	return rev, nil
}

// Create only creates if key doesn't exist (returns error if exists)
func (kv *KVStore) Create(ctx context.Context, key string, value []byte) (uint64, error) {
	if ctx == nil {
		return 0, nilContextErrorOf("KVStore", "Create")
	}
	ctx, cancel := kv.applyTimeout(ctx)
	defer cancel()

	rev, err := kv.bucket.Create(ctx, key, value)
	if err != nil {
		if IsKVConflictError(err) {
			return 0, ErrKVKeyExists
		}
		return 0, fmt.Errorf("kv create %s: %w", key, err)
	}

	if kv.logger != nil {
		kv.logger.Debug("KV create", slog.String("key", key), slog.Uint64("revision", rev))
	}

	return rev, nil
}

// Update performs CAS update with explicit revision
func (kv *KVStore) Update(ctx context.Context, key string, value []byte, revision uint64) (uint64, error) {
	if ctx == nil {
		return 0, nilContextErrorOf("KVStore", "Update")
	}
	ctx, cancel := kv.applyTimeout(ctx)
	defer cancel()

	rev, err := kv.bucket.Update(ctx, key, value, revision)
	if err != nil {
		if IsKVConflictError(err) {
			return 0, ErrKVRevisionMismatch
		}
		return 0, fmt.Errorf("kv update %s: %w", key, err)
	}

	if kv.logger != nil {
		kv.logger.Debug("KV update", slog.String("key", key), slog.Uint64("old_revision", revision), slog.Uint64("new_revision", rev))
	}

	return rev, nil
}

// getRetryConfig returns the retry configuration for this KV store
func (kv *KVStore) getRetryConfig() retry.Config {
	config := retry.Config{
		MaxAttempts:  kv.options.MaxRetries + 1, // +1 because MaxRetries is additional attempts
		InitialDelay: kv.options.RetryDelay,
		MaxDelay:     kv.options.MaxRetryDelay,
		AddJitter:    true, // Always use jitter to prevent thundering herd
	}

	if kv.options.UseExponentialBackoff {
		config.Multiplier = 2.0
	} else {
		// No exponential backoff, use constant delay
		config.Multiplier = 1.0
	}

	return config
}

// UpdateWithRetry performs CAS update with automatic retry on conflicts
// If the key doesn't exist, it creates it.
//
// Use UpdateWithRetryRev when the caller must ATTRIBUTE the write to itself:
// this variant discards the committed revision, and re-reading it afterwards is
// not equivalent — another writer can commit in between, and the re-read then
// returns that writer's revision.
func (kv *KVStore) UpdateWithRetry(ctx context.Context, key string,
	updateFn func(current []byte) ([]byte, error)) error {
	if ctx == nil {
		return nilContextErrorOf("KVStore", "UpdateWithRetry")
	}
	_, err := kv.UpdateWithRetryRev(ctx, key, updateFn)
	return err
}

// UpdateWithRetryRev is UpdateWithRetry that also returns the EXACT KV revision
// the committed write produced.
//
// This exists because a post-hoc `Get` is not a substitute. Between the CAS and
// the re-read, another writer can commit; the re-read then reports THAT
// writer's revision, and any caller that attributes the reported revision to
// its own write is now holding someone else's. The rule engine's per-rule
// feedback-loop tracker does exactly that attribution, and `shouldSkipRule`
// consumes the recorded revision once and returns true — so a mis-attributed
// revision makes the rule silently DROP the external writer's genuine change.
//
// Note this is a strictly different safety property from the readiness
// consumer's `IndexedRevision >= myRev` check, which tolerates over-reporting
// because revisions are monotonic. Two consumers, two properties; do not
// generalize from the tolerant one.
//
// On any non-nil error, and on a callback's ErrKVSkipWrite, the returned
// revision is 0 — the call attributes no commit to itself. That does not mean
// nothing committed: a write that returns an error may have committed. So the
// callback runs again only after a failed read, a revision conflict, or
// jetstream.ErrNoStreamResponse (no stream received the write); any other write
// error ends the call, errors.Is reaching it.
func (kv *KVStore) UpdateWithRetryRev(ctx context.Context, key string,
	updateFn func(current []byte) ([]byte, error)) (uint64, error) {
	if ctx == nil {
		return 0, nilContextErrorOf("KVStore", "UpdateWithRetryRev")
	}
	return kv.UpdateWithRetryRead(ctx, key, func(current []byte, _ uint64) ([]byte, error) {
		return updateFn(current)
	})
}

// UpdateWithRetryRead is UpdateWithRetryRev whose callback also gets the revision it read.
//
// revision is the revision of current, or 0 when the key is absent (never
// written, deleted or purged); no commit is revision 0. A callback error that
// errors.Is matches to ErrKVSkipWrite ends the call after that run: nothing is
// written, the value returned beside it is ignored, and the call returns
// (0, nil). Everything else is as UpdateWithRetryRev documents.
func (kv *KVStore) UpdateWithRetryRead(ctx context.Context, key string,
	updateFn func(current []byte, revision uint64) ([]byte, error)) (uint64, error) {
	if ctx == nil {
		return 0, nilContextErrorOf("KVStore", "UpdateWithRetryRead")
	}

	// Apply timeout to the entire retry operation
	ctx, cancel := kv.applyTimeout(ctx)
	defer cancel()

	// committedRevision is ASSIGNED (never accumulated) on each successful
	// write, so a CAS retry replaces a losing attempt's value rather than
	// leaving a stale one behind. retry.Do runs the closure synchronously on
	// this goroutine, so the capture needs no synchronization.
	var committedRevision uint64

	// Get retry configuration
	retryConfig := kv.getRetryConfig()

	// Track attempt number for logging
	attemptNum := 0

	// Use the retry package for automatic retry with exponential backoff
	// rerun reports whether a write error lets the callback run again: the bucket refused the
	// write as a revision conflict, or nats.go returned jetstream.ErrNoStreamResponse, which it
	// does only when every publish attempt got no responders, so no stream stored the write
	// (jetstream/publish.go:276-291 at v1.55.0, read, not measured). Any other write error may
	// follow a stored write, and a later run's refusal could not show whether it was stored, so
	// it ends the call. A failed read stores nothing and is retried.
	rerun := func(err error) bool {
		return IsKVConflictError(err) || errors.Is(err, jetstream.ErrNoStreamResponse)
	}
	err := retry.Do(ctx, retryConfig, func() error {
		attemptNum++

		// Get current value with revision
		entry, err := kv.Get(ctx, key)

		var currentValue []byte
		var revision uint64

		if err != nil {
			// Check if key doesn't exist
			if IsKVNotFoundError(err) {
				// Key doesn't exist - treat as empty value with revision 0
				currentValue = nil
				revision = 0
			} else {
				// Network/permission errors - will retry but likely to fail again
				// Wrapped to provide context about the operation that failed
				return fmt.Errorf("kv get failed during update: %w", err)
			}
		} else {
			// Key exists - use its value and revision
			currentValue = entry.Value
			revision = entry.Revision
		}

		// Apply update function to current value and the revision it was read at
		newValue, err := updateFn(currentValue, revision)
		if errors.Is(err, ErrKVSkipWrite) {
			// The callback declined: this run writes nothing, and committedRevision
			// is still 0, because a run that commits ends the loop.
			return nil
		}
		if err != nil {
			// User logic error - should not retry as it will fail again
			// Wrapped as non-retryable to fail fast
			return retry.NonRetryable(fmt.Errorf("update function error: %w", err))
		}

		// Check value size limit
		if kv.options.MaxValueSize > 0 && len(newValue) > kv.options.MaxValueSize {
			// Validation error - should not retry as it will always fail
			// Wrapped as non-retryable to fail fast
			return retry.NonRetryable(fmt.Errorf("value size validation failed: size %d exceeds maximum %d",
				len(newValue), kv.options.MaxValueSize))
		}

		// Create or update based on whether key exists
		if revision == 0 {
			// Key doesn't exist - create it
			var createdRevision uint64
			createdRevision, err = kv.bucket.Create(ctx, key, newValue)
			if err == nil {
				committedRevision = createdRevision
				return nil // Success!
			}
			// Conflict error - WILL be retried (this is the intended retry case)
			if rerun(err) {
				if kv.logger != nil {
					kv.logger.Debug("KV create conflict, retrying",
						slog.String("key", key),
						slog.Int("attempt", attemptNum),
						slog.Int("max_attempts", retryConfig.MaxAttempts),
					)
				}
				// Return conflict error as-is for retry
				return err
			}
			// The create may have been stored, and no later run could show whether it was:
			// end the call (rerun).
			return retry.NonRetryable(fmt.Errorf("kv create failed: %w", err))
		}

		// Key exists - update with CAS
		var updatedRevision uint64
		updatedRevision, err = kv.Update(ctx, key, newValue, revision)
		if err == nil {
			committedRevision = updatedRevision
			return nil // Success!
		}
		// Conflict error - WILL be retried (this is the intended retry case)
		if rerun(err) {
			if kv.logger != nil {
				kv.logger.Debug("KV update conflict, retrying",
					slog.String("key", key),
					slog.Int("attempt", attemptNum),
					slog.Int("max_attempts", retryConfig.MaxAttempts),
				)
			}
			// Return conflict error as-is for retry
			return err
		}
		// The update may have been stored, and no later run could show whether it was:
		// end the call (rerun).
		return retry.NonRetryable(fmt.Errorf("kv update failed: %w", err))
	})

	// Check if we exceeded max retries on a conflict error
	if err != nil && IsKVConflictError(err) {
		return 0, ErrKVMaxRetriesExceeded
	}
	if err != nil {
		return 0, err
	}

	return committedRevision, nil
}

// UpdateJSON performs CAS update on JSON data with automatic retry
func (kv *KVStore) UpdateJSON(ctx context.Context, key string,
	updateFn func(current map[string]any) error) error {
	if ctx == nil {
		return nilContextErrorOf("KVStore", "UpdateJSON")
	}

	return kv.UpdateWithRetry(ctx, key, func(currentBytes []byte) ([]byte, error) {
		// Parse current JSON
		var current map[string]any
		if len(currentBytes) > 0 {
			if err := json.Unmarshal(currentBytes, &current); err != nil {
				// JSON parse error - should not retry as data is corrupt
				return nil, retry.NonRetryable(fmt.Errorf("unmarshal current: %w", err))
			}
		} else {
			current = make(map[string]any)
		}

		// Apply update
		if err := updateFn(current); err != nil {
			return nil, err
		}

		// Marshal back to JSON
		return json.Marshal(current)
	})
}

// Delete removes a key from the bucket
func (kv *KVStore) Delete(ctx context.Context, key string) error {
	if ctx == nil {
		return nilContextErrorOf("KVStore", "Delete")
	}
	ctx, cancel := kv.applyTimeout(ctx)
	defer cancel()

	err := kv.bucket.Delete(ctx, key)
	if err != nil {
		if IsKVNotFoundError(err) {
			return ErrKVKeyNotFound
		}
		return fmt.Errorf("kv delete %s: %w", key, err)
	}

	if kv.logger != nil {
		kv.logger.Debug("KV delete", slog.String("key", key))
	}

	return nil
}

// DeleteAtRevision removes a key only when revision is still current.
// It makes one revision-fenced delete attempt and never reads or retries.
func (kv *KVStore) DeleteAtRevision(ctx context.Context, key string, revision uint64) error {
	if ctx == nil {
		return nilContextErrorOf("KVStore", "DeleteAtRevision")
	}
	if revision == 0 {
		return errs.WrapInvalid(errors.New("revision must be nonzero"), "KVStore", "DeleteAtRevision", "validate revision")
	}
	if err := ValidateKVLiteralKey(key); err != nil {
		return err
	}

	ctx, cancel := kv.applyTimeout(ctx)
	defer cancel()

	if err := kv.bucket.Delete(ctx, key, jetstream.LastRevision(revision)); err != nil {
		if IsKVNotFoundError(err) {
			return ErrKVKeyNotFound
		}
		if IsKVConflictError(err) {
			return ErrKVRevisionMismatch
		}
		return fmt.Errorf("kv delete %s at revision %d: %w", key, revision, err)
	}

	if kv.logger != nil {
		kv.logger.Debug("KV delete at revision", slog.String("key", key), slog.Uint64("revision", revision))
	}

	return nil
}

// Keys returns every key in the bucket, sorted, each once, or no keys and an
// error. It applies the store's operation timeout, then lists the filter ">"
// as keysByFilter does, so a listing cut short is an error, never a partial
// list. NewKVStore says what a listing promises under concurrent writes. An empty bucket gives nil and no error.
func (kv *KVStore) Keys(ctx context.Context) ([]string, error) {
	if ctx == nil {
		return nil, nilContextErrorOf("KVStore", "Keys")
	}
	ctx, cancel := kv.applyTimeout(ctx)
	defer cancel()

	keys, err := keysByFilter(ctx, kv.bucket, ">")
	if err != nil {
		return nil, err
	}
	// nats.go's Keys sorted and removed repeats; keep both (a listing under concurrent
	// overwrites can repeat a key; TestKVStoreKeysListsEachKeyOnceSorted).
	slices.Sort(keys)
	return slices.Compact(keys), nil
}

// KeysByPrefix returns all keys matching the given prefix.
// Uses JetStream KV's native key filtering (TestKVStore_KeysByPrefix).
// The prefix is automatically converted to a NATS wildcard pattern (prefix + ">").
func (kv *KVStore) KeysByPrefix(ctx context.Context, prefix string) ([]string, error) {
	if ctx == nil {
		return nil, nilContextErrorOf("KVStore", "KeysByPrefix")
	}
	// Convert prefix to NATS wildcard pattern
	// "entity.sensor." becomes "entity.sensor.>" to match all keys with that prefix
	return kv.KeysByFilter(ctx, prefix+">")
}

// filteredWatcherDrainTimeout bounds delivery cleanup after synchronous Stop.
// It is separate from the configured listing deadline.
const filteredWatcherDrainTimeout = 5 * time.Second

var (
	errFilteredWatcherSnapshotIncomplete = errors.New("filtered watcher closed before initial snapshot completed")
	errFilteredWatcherDeliveryIncomplete = errors.New("filtered watcher delivery did not close after Stop")
)

// KeysByFilter returns all keys matching an exact NATS subject filter. Unlike
// KeysByPrefix, this supports fixed-position wildcards such as
// "*.org.platform.system.domain.type.instance" (ADR-102 canonical order).
// It applies the store's operation timeout, then lists as keysByFilter does.
// NewKVStore says what a listing promises under concurrent writes.
func (kv *KVStore) KeysByFilter(ctx context.Context, pattern string) ([]string, error) {
	if ctx == nil {
		return nil, nilContextErrorOf("KVStore", "KeysByFilter")
	}
	ctx, cancel := kv.applyTimeout(ctx)
	defer cancel()
	return keysByFilter(ctx, kv.bucket, pattern)
}

// FilteredKeys returns keys matching a NATS wildcard pattern from a KV reader,
// such as a jetstream.KeyValue. The pattern should be a valid NATS subject
// filter (e.g., "0.>" for level-0 community keys). It completes the same way
// as KVStore.KeysByFilter, bounded by the caller's context alone. It returns
// nil and no error when no key matches (TestIntegration_FilteredKeyListingsNoMatch).
//
// When the reader is a bucket opened through a Client, or a reader from
// kvcatalog.OpenCatalogReader, and the bucket has one replica and mirrors no
// other, the keys include every one that exists from the call's start to its end,
// unless the bucket keeps several versions of a key and its watch is interrupted
// meanwhile, as by a dropped connection, and resumed: the list can then miss such
// a key, or name a deleted one, without an error. Any other reader is listed
// without that check, and a key overwritten meanwhile can be left out. A bucket
// that mirrors another of the same account is listed as empty.
//
// A call whose context has no deadline can wait without end, until it is
// cancelled: when the server does not answer the check, or when a key it named, or
// the last matching entry, was purged from the stream without a deletion marker.
func FilteredKeys(ctx context.Context, kv interface {
	WatchFiltered(ctx context.Context, keys []string, opts ...jetstream.WatchOpt) (jetstream.KeyWatcher, error)
}, pattern string) ([]string, error) {
	if ctx == nil {
		return nil, nilContextErrorOf("natsclient", "FilteredKeys")
	}
	return keysByFilter(ctx, kv, pattern)
}

// filteredWatchReader is the one method the filtered key listing reads.
type filteredWatchReader interface {
	WatchFiltered(ctx context.Context, keys []string, opts ...jetstream.WatchOpt) (jetstream.KeyWatcher, error)
}

// keysByFilter is the one key listing behind Keys, KeysByFilter and
// FilteredKeys. It returns the watcher's initial snapshot, ended by its nil
// marker, or no keys and an error. The marker can come before a key that was
// overwritten meanwhile, so a reader that is a listingChecker is then asked for
// the keys still to come, and the same watcher is read on until each of them has
// arrived and the last entry written before the check has been passed; the
// reader has to know the deleted keys the watcher delivered too. That does not
// settle every key when the watcher was interrupted and resumed on a bucket that
// keeps several versions: NewKVStore says what is then not promised.
// A key that never arrives, such as one purged from the stream without a
// marker, holds the listing until ctx ends. A returned native watcher owns delivery
// until its Updates channel closes
// (TestIntegration_KVStoreFilteredNativeDeliveryClosure); cancellation must not
// turn a partial owner snapshot into successful keys. Once the snapshot is
// complete and Updates has closed, an error from Stop does not fail the
// listing; while Updates stays open it still does. A match set that is
// empty arrives as the marker alone, so it needs no error mapping
// (TestIntegration_FilteredKeyListingsNoMatch).
func keysByFilter(ctx context.Context, reader filteredWatchReader, pattern string) ([]string, error) {
	checker, checked := reader.(listingChecker)
	options := []jetstream.WatchOpt{jetstream.MetaOnly()}
	if !checked {
		options = append(options, jetstream.IgnoreDeletes())
	}
	watcher, constructErr := reader.WatchFiltered(ctx, []string{pattern}, options...)
	if watcher == nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("kv keys by filter %q: %w", pattern, err)
		}
		if constructErr != nil {
			return nil, fmt.Errorf("kv keys by filter %q: %w", pattern, constructErr)
		}
		return nil, fmt.Errorf("kv keys by filter %q: missing watcher", pattern)
	}

	var (
		keys   []string
		live   = map[string]bool{} // of each delivered key, whether its newest entry is a value
		last   uint64
		missed map[string]struct{} // from the marker on: the keys still to come
		until  uint64              // from the marker on: the revision the watcher has to reach
	)
	primaryErr := constructErr
	if primaryErr == nil {
	collect:
		for {
			// A constructor can return after cancellation while Updates is
			// already readable. Cancellation takes precedence at that boundary.
			if err := ctx.Err(); err != nil {
				primaryErr = err
				break collect
			}
			select {
			case <-ctx.Done():
				primaryErr = ctx.Err()
				break collect
			case entry, ok := <-watcher.Updates():
				if !ok {
					primaryErr = ctx.Err()
					if primaryErr == nil {
						primaryErr = errFilteredWatcherSnapshotIncomplete
					}
					break collect
				}
				if entry == nil {
					if !checked {
						primaryErr = ctx.Err()
						break collect
					}
					// The check runs before Stop, which can outlast ctx for a user who may not delete
					// consumers. That listing would otherwise have no time left for it.
					names, through, err := checker.KeysMissedByWatch(ctx, pattern, keys, last)
					if err != nil {
						primaryErr = err
						break collect
					}
					until = through
					missed = make(map[string]struct{}, len(names))
					for _, name := range names {
						missed[name] = struct{}{}
					}
				} else if !checked {
					keys = append(keys, entry.Key())
				} else {
					// nats.go resumes an interrupted watch by sequence, and the server then sends every
					// version kept from there on, old ones first. So the newest entry of a key decides,
					// and the listing reads to the last one written before the check. An old version can
					// still decide when overwrites remove the one that would have corrected it.
					last = max(last, entry.Revision())
					if _, seen := live[entry.Key()]; !seen {
						keys = append(keys, entry.Key())
					}
					live[entry.Key()] = !IsKVTombstone(entry.Operation())
					delete(missed, entry.Key())
				}
				if missed != nil && len(missed) == 0 && last >= until {
					primaryErr = ctx.Err() // ctx can have ended while the check or the last key came
					break collect
				}
			}
		}
	}

	// Stop is contextless in the native SDK. Its return is observed before the
	// separate bounded drain begins; neither a goroutine nor a timeout can
	// preempt the Stop call itself.
	stopErr := watcher.Stop()
	terminalCtx, cancelTerminal := context.WithTimeout(context.WithoutCancel(ctx), filteredWatcherDrainTimeout)
	defer cancelTerminal()
	closed := false
	var cleanupErr error
drain:
	for !closed {
		select {
		case _, ok := <-watcher.Updates():
			closed = !ok
		case <-terminalCtx.Done():
			cleanupErr = errFilteredWatcherDeliveryIncomplete
			break drain
		}
	}
	// A Stop error after a complete snapshot whose delivery closed is ignored,
	// as nats.go's Keys ignores it (a deferred watcher.Stop, read at nats.go
	// v1.55.0, jetstream/kv.go:1409): a denied consumer delete must not fail a
	// listing that has every key.
	if stopErr != nil && (!closed || (primaryErr != nil && !errors.Is(stopErr, nats.ErrBadSubscription) && !errors.Is(stopErr, nats.ErrConnectionClosed))) {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("filtered watcher Stop: %w", stopErr))
	}
	if err := errors.Join(primaryErr, cleanupErr); err != nil {
		return nil, fmt.Errorf("kv keys by filter %q: %w", pattern, err)
	}
	if checked {
		keys = slices.DeleteFunc(keys, func(key string) bool { return !live[key] })
		if len(keys) == 0 {
			return nil, nil // DeleteFunc leaves an empty slice, which a caller can tell from nil
		}
	}
	return keys, nil
}

// Watch creates a watcher for key changes
// Note: Watch does not apply timeout as it creates a long-lived watcher
func (kv *KVStore) Watch(ctx context.Context, pattern string) (jetstream.KeyWatcher, error) {
	if ctx == nil {
		return nil, nilContextErrorOf("KVStore", "Watch")
	}
	watcher, err := kv.bucket.Watch(ctx, pattern)
	if err != nil {
		return nil, fmt.Errorf("kv watch %s: %w", pattern, err)
	}
	return watcher, nil
}

// IsKVTombstone reports whether an authoritative KV watch entry removes the
// current value. NATS emits both DEL and PURGE tombstones with empty payloads;
// neither is an entity document and both must drive identical cleanup paths.
func IsKVTombstone(operation jetstream.KeyValueOp) bool {
	return operation == jetstream.KeyValueDelete || operation == jetstream.KeyValuePurge
}

// Error detection helpers - based on Graph processor experience

// IsKVNotFoundError checks if error indicates key absence — either a never-created
// key (jetstream.ErrKeyNotFound) or a tombstoned key (jetstream.ErrKeyDeleted).
// Both surface to callers as "the key is not there"; UpdateWithRetry relies on
// this to set revision=0 and route the updateFn down the create path.
//
// The NATS Go SDK's public Get already maps ErrKeyDeleted → ErrKeyNotFound, so
// in the common KVStore.Get path only ErrKeyNotFound reaches us. The ErrKeyDeleted
// branch defends paths that bypass that mapping (Watch handler entry-error chains,
// GetRevision wrappers, future SDK changes). The mapping is read at nats.go
// v1.55.0 (jetstream/kv.go:1011-1013), not measured.
//
// The class is read from the error's type, never its text: a refusal's
// text can name a stored entity, and an ID holding "10037" is not an absence.
func IsKVNotFoundError(err error) bool {
	return errors.Is(err, ErrKVKeyNotFound) ||
		errors.Is(err, jetstream.ErrKeyNotFound) ||
		errors.Is(err, jetstream.ErrKeyDeleted) ||
		hasJetStreamErrorCode(err, jetstream.JSErrCodeMessageNotFound)
}

// IsKVConflictError checks if error indicates a conflict (key exists or wrong revision).
// Like IsKVNotFoundError it reads the error's type, never its text. A wrong
// last sequence comes back as 10164 or 10071, both "wrong last sequence"
// (server/errors.json at nats-server v2.15.2, read); that a replicated stream
// answers 10164 and a single replica 10071 is not measured and not promised.
func IsKVConflictError(err error) bool {
	return errors.Is(err, ErrKVRevisionMismatch) ||
		errors.Is(err, ErrKVKeyExists) ||
		errors.Is(err, jetstream.ErrKeyExists) ||
		hasJetStreamErrorCode(err,
			jetstream.JSErrCodeStreamWrongLastSequence,
			jetstream.JSErrCodeStreamWrongLastSequenceConstant,
			jetstream.JSErrCodeStreamNameInUse)
}

// hasJetStreamErrorCode reports whether err wraps a JetStream API error with one of codes.
func hasJetStreamErrorCode(err error, codes ...jetstream.ErrorCode) bool {
	var apiErr *jetstream.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return slices.Contains(codes, apiErr.ErrorCode)
}

// Well-known errors matching Graph processor patterns
var (
	ErrKVKeyNotFound        = errors.New("kv: key not found")
	ErrKVKeyExists          = errors.New("kv: key already exists")
	ErrKVRevisionMismatch   = errors.New("kv: revision mismatch (concurrent update)")
	ErrKVMaxRetriesExceeded = errors.New("kv: max retries exceeded")
	// ErrKVSkipWrite, returned by an update callback (wrapped or not), makes the update write nothing.
	ErrKVSkipWrite = errors.New("kv: update callback skipped the write")
)
