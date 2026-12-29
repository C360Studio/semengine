package embedding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"golang.org/x/sync/singleflight"

	"github.com/c360studio/semengine/graph/entitytext"
	"github.com/c360studio/semengine/internal/dispatch"
	"github.com/c360studio/semengine/internal/kvwatch"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/storage"
)

// defaultMaxSourceTextLen is the text cap, in runes, when the configured cap is 0 or less.
// It applies to both lanes, inline and offloaded, so identical content embeds identical bytes
// whichever lane carried it.
const defaultMaxSourceTextLen = 8000

// identityBodySeparator joins an offloaded entity's inline identity text (title, .signature,
// .comment) to its fetched body, identity first, in getSourceText.
//
// It is frozen: the separator is part of the bytes embedded, and the dedup key (DedupKey over
// getSourceText's output) is derived over exactly those bytes, so changing it re-keys every
// offloaded entity that carries identity text and re-embeds that lane.
const identityBodySeparator = "\n\n"

// MaxSourceTextLenCeiling is the upper bound on the text cap, in runes. A larger configured cap
// is clamped to it on both lanes, so the offloaded lane's byte budget (utf8.UTFMax*cap+1) can
// never overflow into a negative io.LimitReader bound, which would read an empty body and
// remove the pending record as having no text. 1,000,000 characters is far past any real
// embedding input while bounding the worst-case offloaded read at utf8.UTFMax MB.
const MaxSourceTextLenCeiling = 1_000_000

// workerQueueCapacity is the Worker's keyed pool queue, split across its lanes, so the other
// lanes stay busy while the feed waits on a full one.
const workerQueueCapacity = 256

// embedTimeout bounds one embedder call, so an embedder that never answers holds its lane for
// this long only.
const embedTimeout = 30 * time.Second

// GeneratedCallback is called when an embedding has been stored. It receives the context Run
// was given, the entity ID and the stored vector, and must return promptly once that context
// has ended.
//
// It runs on the entity's lane of the Worker's keyed pool: callbacks for one entity, this one
// and TerminalCallback, arrive in the order the watch delivered its records to the Worker,
// each record's callbacks before the next record of that entity is processed. A save that was
// refused (a newer source revision is stored, or the record is gone) fires no generated
// callback. Callbacks for different entities may run concurrently and are unordered.
type GeneratedCallback func(ctx context.Context, entityID string, embedding []float32)

// TerminalOutcome classifies how a pending embedding reached its terminal state, so the
// caller can route its current-failed map: OutcomeFailed adds the entity with its bounded
// reason, every other outcome removes it. Every outcome is terminal for readiness: a
// permanently failing or text-less entity still completes.
type TerminalOutcome int

const (
	// OutcomeGenerated means a usable vector was stored.
	OutcomeGenerated TerminalOutcome = iota
	// OutcomeFailed means a durable StatusFailed record was written for this entity, the only
	// outcome that adds to the current-failed map.
	OutcomeFailed
	// OutcomeSkipped means nothing to embed (no text, and the pending record was removed), a
	// corrupt record drained, or a failure that did not persist a durable failed record
	// (superseded, record gone, or the Worker's context cancelled). None is a current failure.
	OutcomeSkipped
	// OutcomeDeleted means the record was removed, or newer work for the entity was stored,
	// while this record was processed, so its result was dropped. Not a current failure. A
	// record removed or replaced before its processing began reports no outcome at all.
	OutcomeDeleted
)

// TerminalCallback is called once for each pending embedding the Worker carries to a terminal
// outcome, with the context Run was given, the entity ID, the ENTITY_STATES source revision
// that produced the record, the outcome and, for OutcomeFailed only, the bounded failure
// reason. It is what completes the hop-1 readiness watermark at the end of the two-hop
// pipeline (ADR-066, ADR-085): an entry that does not reach a terminal outcome (its processing
// panicked, a save's retries ran out, the record could not be marked failed, or its no-text
// removal failed) fires nothing and stays pending, so readiness stays withheld for it.
// sourceRevision 0 means unknown; ^uint64(0) drains an unreadable record whose revision cannot
// be recovered.
//
// It is not called for a record that was removed, replaced or already embedded before its
// processing began. The replacement reports its own outcome, at its own source revision, which
// covers every older one; whoever removes a record completes what the removal covers. The Worker
// cannot: an entity deleted and created again can have the re-creation's revision on the record
// that the deletion removed.
//
// Ordering is GeneratedCallback's: per entity, in the order the entries were delivered, each
// after that entry's store write; unordered across entities.
type TerminalCallback func(ctx context.Context, entityID string, sourceRevision uint64, outcome TerminalOutcome, reason string)

// WorkerMetrics receives the Worker's counts, so the package depends on no metrics library.
type WorkerMetrics interface {
	// IncDedupHits counts a stored vector that came from the dedup bucket. It fires only when
	// the save succeeded, so dedup hits stay a subset of stored vectors.
	IncDedupHits()
	// IncDedupSkipped counts an embedding generated without consulting the dedup bucket, with
	// the reason (today only an embedder whose vector width is unresolved, so no dedup key can
	// be derived).
	IncDedupSkipped(reason string)
	// IncTruncated counts one entity embedded from only the opening of its text, by who cut it:
	// TruncatedByTextCap for the Worker's own text cap, TruncatedByProvider for an embedder
	// whose provider marked the text cut (TruncationMarker). A text the cap cut is TruncatedByTextCap
	// even when the provider marked it too. It fires only when the save succeeded, so it counts
	// stored vectors, not attempts.
	IncTruncated(by string)
	// IncOffloadedIdentityIncluded counts one offloaded entity whose stored vector included its
	// inline identity text ahead of the body. It fires only when the save succeeded.
	IncOffloadedIdentityIncluded()
	// IncOffloadedIdentityAbsent counts one offloaded entity whose stored vector came from its
	// body alone. It fires only when the save succeeded.
	IncOffloadedIdentityAbsent()
	// IncFailed counts one embedding failure.
	IncFailed()
	// IncFailedReason counts one embedding failure by its bounded reason, on the same events
	// as IncFailed, never with the raw error message as the label.
	IncFailedReason(reason string)
	// IncContentResolveError counts a body fetch that failed after its store was resolved (a
	// read error, a deleted bucket), as distinct from an unresolved store.
	IncContentResolveError()
	// IncContentResolved counts a body fetched from a resolved store.
	IncContentResolved()
	// IncContentUnresolved counts a body excluded because no live store is registered for its
	// StorageInstance; the entity's inline identity text is still embedded.
	IncContentUnresolved()
}

// StoreResolver resolves a StorageReference's StorageInstance to its live streaming store
// (ADR-063); *storeregistry.Registry satisfies it. The Worker resolves per fetch and never
// caches or closes the returned store, which the storage component owns.
type StoreResolver interface {
	Streamable(instance string) (storage.StreamableStore, bool)
}

// errWatchLost says the Worker's EMBEDDING_INDEX watch's update channel closed while Run's
// context was still live, as nats.go closes it when the bucket is deleted.
var errWatchLost = errors.New("embedding: the EMBEDDING_INDEX watch was lost")

// Worker turns the pending records of EMBEDDING_INDEX into generated or failed ones (hop 2).
// Run watches the bucket, remembers which records wait, and processes each on a keyed pool, one
// entity's records at a time.
type Worker struct {
	storage  *Storage
	embedder Embedder

	// running refuses a second Run while one runs.
	running atomic.Bool

	// generateGroup collapses concurrent byte-identical embedder calls to one call, whose
	// vector each caller then saves for its own entity. Process-local; the dedup bucket
	// collapses sequential duplicates.
	generateGroup singleflight.Group

	// storeResolver resolves a StorageRef's StorageInstance per fetch (ADR-063). The resolved
	// store is borrowed, never cached or closed here.
	storeResolver StoreResolver
	// unresolvedStoreWarn logs an unresolved store once; IncContentUnresolved counts each.
	unresolvedStoreWarn sync.Once

	onGenerated GeneratedCallback
	onTerminal  TerminalCallback
	metrics     WorkerMetrics

	workers          int    // lanes of the keyed pool
	maxSourceTextLen int    // text cap in runes; 0 or less means defaultMaxSourceTextLen
	embedderType     string // the Type axis of the dedup key identity

	logger *slog.Logger
}

// The values WorkerMetrics.IncTruncated receives: who cut an entity's text.
const (
	// TruncatedByTextCap is a text cut at the Worker's text cap (WithMaxSourceTextLen).
	TruncatedByTextCap = "text_cap"
	// TruncatedByProvider is a text the embedder's provider cut to fit the model's input window.
	TruncatedByProvider = "provider"
)

// dedupSkipReasonIdentityUnresolved labels a dedup skip caused by an embedder whose vector
// width is not resolved yet (Dimensions() == 0), so DedupKey withholds a key.
const dedupSkipReasonIdentityUnresolved = "identity_unresolved"

// NewWorker creates a Worker over storage's EMBEDDING_INDEX bucket, with 5 lanes. A nil logger
// means slog.Default.
func NewWorker(storage *Storage, embedder Embedder, logger *slog.Logger) *Worker {
	if logger == nil {
		logger = slog.Default()
	}
	return &Worker{
		storage:  storage,
		embedder: embedder,
		workers:  5,
		logger:   logger,
	}
}

// WithWorkers sets the number of lanes entities are processed on in parallel, floored at 1:
// a zero or negative count would be a Worker that consumes nothing while every health signal
// stays green.
func (w *Worker) WithWorkers(n int) *Worker {
	w.workers = max(1, n)
	return w
}

// WithStoreResolver sets the shared store resolver (ADR-063), the only path by which an
// offloaded body is fetched: a StorageRef's StorageInstance is resolved per fetch to the exact
// registered instance it names.
func (w *Worker) WithStoreResolver(r StoreResolver) *Worker {
	w.storeResolver = r
	return w
}

// WithMaxSourceTextLen sets the text cap in runes, applied on both lanes; text beyond it is
// truncated at a word boundary. 0 or less means 8,000; a cap above MaxSourceTextLenCeiling is
// clamped to it.
func (w *Worker) WithMaxSourceTextLen(n int) *Worker {
	w.maxSourceTextLen = n
	return w
}

// WithEmbedderType sets the Type axis of the dedup key identity: the name the product
// registered its embedder under. The Worker folds it, with the embedder's live Model and Dimensions and the
// text cap, into the dedup key, so changing the embedder type cannot serve a vector from the
// previous vector space.
func (w *Worker) WithEmbedderType(t string) *Worker {
	w.embedderType = t
	return w
}

// WithOnGenerated sets the callback invoked after an embedding is stored (see
// GeneratedCallback for its ordering).
func (w *Worker) WithOnGenerated(cb GeneratedCallback) *Worker {
	w.onGenerated = cb
	return w
}

// WithOnTerminal sets the callback invoked when a pending embedding reaches a terminal outcome
// (see TerminalCallback).
func (w *Worker) WithOnTerminal(cb TerminalCallback) *Worker {
	w.onTerminal = cb
	return w
}

// WithMetrics sets the metrics receiver.
func (w *Worker) WithMetrics(m WorkerMetrics) *Worker {
	w.metrics = m
	return w
}

// waitingRecord is one record that waits for a lane: its key, the bucket revision its write was
// announced at, and the source revision it carried. The text is not kept; a lane reads it again.
type waitingRecord struct {
	key            string
	kvRevision     uint64
	sourceRevision uint64 // 0 when the record did not say, or could not be decoded
}

// waitingSet holds the records that wait for a lane, one for each key, in the order their keys
// were first announced. It has no limit but the number of entities, so the watch is never held
// back; add and take are safe for concurrent use.
type waitingSet struct {
	mu    sync.Mutex
	order []string
	byKey map[string]waitingRecord
	// added holds one token once a record has been added, so take's caller can wait for it.
	added chan struct{}
}

func newWaitingSet() *waitingSet {
	return &waitingSet{byKey: make(map[string]waitingRecord), added: make(chan struct{}, 1)}
}

// add makes r wait. It takes the place of an older record of its key.
func (s *waitingSet) add(r waitingRecord) {
	s.mu.Lock()
	if _, waits := s.byKey[r.key]; !waits {
		s.order = append(s.order, r.key)
	}
	s.byKey[r.key] = r
	s.mu.Unlock()
	select {
	case s.added <- struct{}{}:
	default: // a token already waits
	}
}

// take removes and returns the record that has waited longest, or false when none waits.
func (s *waitingSet) take() (waitingRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.order) == 0 {
		return waitingRecord{}, false
	}
	r := s.byKey[s.order[0]]
	s.order = s.order[1:]
	delete(s.byKey, r.key)
	return r, true
}

// Run processes the pending records of EMBEDDING_INDEX until ctx ends or the watch is lost (the
// background-work spec's Run; the component that runs it owns ctx, ADR-113).
//
// Run opens one watch of the bucket under a context it derives from ctx and reads it on the
// caller's goroutine, without waiting for a lane, the bucket or the embedder, so a slow embedder
// never backs up the watch. A record that is work waits by key and revisions only, the newest of
// a key in place of an older one, and is handed to a keyed pool (internal/dispatch.KeyedPool)
// under the entity ID when its lane has room. The lane reads the record again and acts on what
// the bucket holds then (handleWaiting). One entity's records are processed one at a time in the
// order the watch delivered them, through the store write and both callbacks, while different
// entities run in parallel on the WithWorkers lanes. A pending record is always work; a failed
// record only when it arrives in the watch's initial snapshot, so each Run retries failures once,
// and the Worker's own failed writes never loop.
//
// When ctx ends, or the watch's update channel closes while ctx is live, Run stops in this
// order: it stops reading and cancels the derived context, which ends a hand-over waiting on a
// full lane and releases the goroutine nats.go keeps for the watch's context; it begins the pool's
// drain and joins its lanes; and it stops the watch through kvwatch.Stop, which reads the update
// channel until nats.go closes it, for at most kvwatch.DrainBudget (TestWorkerRunLeavesNoWatchDelivery
// drives a backlogged delivery). Records that still wait are dropped, and so are those on a lane
// whose processing had not begun when ctx ended: they stay pending in the bucket and return in the
// next Run's snapshot. After a lost watch the lanes still process what they hold. The join has no
// bound of its own: a callback that blocks holds Run.
//
// Run returns ctx.Err() when ctx ended and an error saying the watch was lost otherwise, joined
// with kvwatch.Stop's error when the watch did not stop cleanly. A watch that cannot open
// returns its error, or ctx.Err() when ctx has ended. Run refuses a nil context, and a second
// Run while one is running, before opening a watch. After Run returns, Run may be called again.
func (w *Worker) Run(ctx context.Context) error {
	if ctx == nil {
		return errs.WrapInvalid(errors.New("nil context"), "Worker", "Run", "check the context")
	}
	if !w.running.CompareAndSwap(false, true) {
		return errs.WrapInvalid(errors.New("already running"), "Worker", "Run", "run one at a time")
	}
	defer w.running.Store(false)

	pool, err := dispatch.NewKeyedPool(ctx, dispatch.KeyedConfig[waitingRecord]{
		Lanes:      w.workers,
		QueueDepth: max(workerQueueCapacity/w.workers, 1),
		Process:    w.handleWaitingSafe,
		Name:       "embedding_worker",
		Logger:     w.logger,
	})
	if err != nil {
		return errs.WrapInvalid(err, "Worker", "Run", "start the keyed pool")
	}

	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	watcher, err := w.storage.index.Watch(watchCtx, jetstream.AllKeys)
	if err != nil {
		cancel()
		_ = pool.Shutdown(ctx) // nothing was accepted, so the lanes exit at once
		pool.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errs.WrapTransient(err, "Worker", "Run", "watch the EMBEDDING_INDEX bucket")
	}
	w.logger.Info("Embedding worker running", "workers", w.workers)

	waiting := newWaitingSet()
	fed := make(chan struct{})
	go func() {
		defer close(fed)
		feed(watchCtx, waiting, pool)
	}()
	w.follow(watchCtx, watcher, waiting)
	cancel()
	<-fed
	// Shutdown only begins the drain: with ctx ended it returns ctx.Err() at once. Wait is the
	// join.
	_ = pool.Shutdown(ctx)
	pool.Wait()
	runErr := ctx.Err()
	if runErr == nil {
		runErr = errWatchLost
	}
	if err := kvwatch.Stop(ctx, watcher); err != nil {
		return errors.Join(runErr, fmt.Errorf("embedding: stop the EMBEDDING_INDEX watch: %w", err))
	}
	return runErr
}

// follow reads the watch until ctx (Run's derived context) ends or the update channel closes,
// and adds each record that is work to waiting. It waits on nothing but the watch. Deletes and
// purges are not work: a lane that finds the record gone does nothing.
func (w *Worker) follow(ctx context.Context, watcher jetstream.KeyWatcher, waiting *waitingSet) {
	duringSnapshot := true
	for {
		select {
		case <-ctx.Done():
			return
		case entry, ok := <-watcher.Updates():
			if !ok {
				return
			}
			if entry == nil { // the end of the initial snapshot
				duringSnapshot = false
				continue
			}
			if r, work := announced(entry, duringSnapshot); work {
				waiting.add(r)
				w.logger.Debug("Record waits for a lane", "entity_id", r.key, "source_revision", r.sourceRevision)
			}
		}
	}
}

// announced returns what waits for a delivered entry, and whether it is work at all. A pending
// record always is. A failed record is only in the initial snapshot, so a dependency outage
// recovers on the next Run; one arriving live is the Worker's own SaveFailed write, and
// processing it would re-embed, fail and re-write in a loop. A generated record is done. A record
// that cannot be decoded is work: its lane ends it.
func announced(entry jetstream.KeyValueEntry, duringSnapshot bool) (waitingRecord, bool) {
	if entry.Operation() != jetstream.KeyValuePut {
		return waitingRecord{}, false
	}
	r := waitingRecord{key: entry.Key(), kvRevision: entry.Revision()}
	var record Record
	if err := json.Unmarshal(entry.Value(), &record); err != nil {
		return r, true
	}
	r.sourceRevision = record.SourceRevision
	return r, record.Status == StatusPending || (record.Status == StatusFailed && duringSnapshot)
}

// feed hands the waiting records to the pool, each under its entity ID, until ctx (Run's derived
// context) ends. A hand-over waits while the record's lane is full.
func feed(ctx context.Context, waiting *waitingSet, pool *dispatch.KeyedPool[waitingRecord]) {
	for {
		r, ok := waiting.take()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-waiting.added:
			}
			continue
		}
		if err := pool.SubmitBlocking(ctx, r.key, r); err != nil {
			return
		}
	}
}

// handleWaitingSafe processes one waiting record with its panic recovered here, and is the one
// place the terminal callback fires.
//
// The callback fires only on a normal return from handleWaiting, never from a defer inside
// it: Go runs deferred functions while a panic unwinds, so such a defer would complete the
// readiness watermark for a record that is still pending, since nothing on the panic path
// marks it failed or saves a vector. A panicking record is logged with its stack and not
// retried; it stays pending and pins the watermark until an operator removes it
// (ADR-084: readiness licenses health, not absence). The lane goes on to its next record.
func (w *Worker) handleWaitingSafe(ctx context.Context, lane int, r waitingRecord) {
	defer func() {
		if p := recover(); p != nil {
			w.logger.Error("Embedding worker panic recovered; entry stays pending and its readiness watermark is NOT advanced",
				"lane", lane,
				"entity_id", r.key,
				"panic", p,
				"stack", string(debug.Stack()))
		}
	}()

	sourceRevision, terminal, outcome, reason := w.handleWaiting(ctx, lane, r)
	if terminal && w.onTerminal != nil {
		w.onTerminal(ctx, r.key, sourceRevision, outcome, reason)
	}
}

// handleWaiting reads the record r announced again and acts on what the bucket holds now:
//
//   - the announced revision, or a failed record written later: it is embedded, and its outcome
//     is reported at the source revision of the record read. A later failed record is embedded
//     because r asked for another try;
//   - a later pending record: nothing, since that record has its own turn;
//   - a later generated record: nothing, since the work that stored the vector reported it;
//   - no record: nothing, since whoever removed it completes what the removal covers;
//   - a failed read: the record is marked failed if it is still the announced one, and only a
//     stored failure is reported.
//
// Reporting an outcome for a record that is gone would complete r's source revision. When the
// entity was deleted and created again, that can be the re-creation's own revision, whose text
// is not embedded yet. Once ctx has ended it does nothing, and the record stays pending.
//
// It completes nothing itself; terminal is true when an outcome completes the readiness
// watermark for the entity at sourceRevision.
func (w *Worker) handleWaiting(
	ctx context.Context, lane int, r waitingRecord,
) (sourceRevision uint64, terminal bool, outcome TerminalOutcome, reason string) {
	if ctx.Err() != nil {
		return 0, false, OutcomeSkipped, ""
	}
	entry, err := w.storage.index.Get(ctx, r.key)
	switch {
	case errors.Is(err, natsclient.ErrKVKeyNotFound):
		w.logger.Debug("Record removed before its turn", "entity_id", r.key)
		return 0, false, OutcomeSkipped, ""
	case err != nil && ctx.Err() != nil:
		return 0, false, OutcomeSkipped, "" // Run is ending
	case err != nil:
		w.logger.Error("Failed to read a waiting record", "entity_id", r.key, "error", err)
		outcome, reason, terminal = w.markFailedAt(ctx, r.key, fmt.Errorf("read record: %w", err), failReasonInternal, r.sourceRevision, r.kvRevision)
		return r.sourceRevision, terminal && outcome == OutcomeFailed, outcome, reason
	}

	moved := entry.Revision != r.kvRevision
	var record Record
	if err := json.Unmarshal(entry.Value, &record); err != nil {
		if moved {
			return 0, false, OutcomeSkipped, "" // the later write has its own turn
		}
		// A corrupt record cannot yield its source revision, and nothing guarantees it is
		// observed again, so drain the key at the maximum revision so one bad record cannot
		// hold readiness forever. Not a current failure.
		w.logger.Warn("Failed to unmarshal embedding record; draining readiness watermark for key",
			"key", r.key, "error", err)
		return ^uint64(0), true, OutcomeSkipped, ""
	}
	if moved && record.Status != StatusFailed {
		w.logger.Debug("Record replaced before its turn", "entity_id", r.key, "status", record.Status)
		return 0, false, OutcomeSkipped, ""
	}

	w.logger.Debug("Processing pending embedding", "lane", lane, "entity_id", r.key)
	terminal, outcome, reason = w.embedRecord(ctx, r.key, entry.Revision, &record)
	return record.SourceRevision, terminal, outcome, reason
}

// embedRecord embeds the text of record, read at kvRevision, and stores the vector or the
// failure. terminal is true when the record reached an outcome that completes the readiness
// watermark for entityID at the record's source revision.
func (w *Worker) embedRecord(
	ctx context.Context, entityID string, kvRevision uint64, record *Record,
) (terminal bool, outcome TerminalOutcome, reason string) {
	// Every path from here is terminal unless it says otherwise.
	sourceRevision := record.SourceRevision
	terminal, outcome = true, OutcomeGenerated

	sourceText, capCut, err := w.getSourceText(ctx, record)
	if err != nil {
		w.logger.Error("Failed to get source text", "entity_id", entityID, "error", err)
		outcome, reason, terminal = w.markFailed(ctx, entityID, fmt.Errorf("text extraction failed: %w", err), failReasonContentError, sourceRevision)
		return
	}

	if sourceText == "" {
		// Nothing to embed: remove the pending record, but only if the key is still at the
		// revision this record was read at. A key that moved or is gone belongs to newer work.
		removed, err := w.storage.deleteAtRevision(ctx, entityID, kvRevision)
		switch {
		case err != nil:
			w.logger.Error("Failed to remove the record of an entity with no text; it stays pending",
				"entity_id", entityID, "kv_revision", kvRevision, "error", err)
			terminal = false
		case removed:
			w.logger.Debug("No source text; pending record removed", "entity_id", entityID)
			outcome = OutcomeSkipped
		default:
			w.logger.Debug("No source text, but newer work owns the record; nothing removed", "entity_id", entityID)
			outcome = OutcomeDeleted
		}
		return
	}

	// The dedup key is derived here, over the exact bytes embedded (the resolved and
	// truncated text), so the inline and offloaded lanes key identical content alike.
	dedupKey := DedupKey(w.embedderIdentity(), sourceText)

	generated, wasDedupHit, genOutcome, genReason, genTerminal, err := w.getOrGenerateEmbedding(ctx, entityID, sourceText, dedupKey, sourceRevision)
	if err != nil {
		// Already logged and marked. genTerminal is false when the failure could not be
		// recorded, so the record is still pending.
		outcome, reason, terminal = genOutcome, genReason, genTerminal
		return
	}

	// Each entity embedded from its opening is counted once, so the two series add up: a text the
	// cap cut is counted under text_cap even when the provider then cut it again.
	cutBy := ""
	switch {
	case capCut:
		cutBy = TruncatedByTextCap
	case generated.Truncated:
		cutBy = TruncatedByProvider
	}
	terminal, outcome, reason = w.saveAndNotify(ctx, entityID, record, generated.Vector, dedupKey, sourceRevision, wasDedupHit, cutBy)
	return
}

// embedderIdentity is everything the dedup key depends on besides the text: the embedder Type,
// its live Model and Dimensions, and the configured text cap. Model and Dimensions are read on
// each call, because a remote embedder may resolve its width from its first response
// (Embedder.Dimensions is safe to read concurrently).
func (w *Worker) embedderIdentity() EmbedderIdentity {
	if w.embedder == nil {
		return EmbedderIdentity{Type: w.embedderType, MaxTextLen: w.maxSourceTextLen}
	}
	return IdentityOf(w.embedderType, w.embedder, w.maxSourceTextLen)
}

// getOrGenerateEmbedding returns a vector from the dedup bucket or generates one.
//
// key is the dedup key over the resolved and truncated text. An empty key means the embedder
// cannot state its vector width yet, so dedup is skipped and the skip is counted.
//
// wasDedupHit reports a vector from the dedup bucket. The caller counts the hit only once the
// save succeeds, so dedup hits never exceed stored vectors.
//
// vec carries the provider's truncated mark for a vector generated now. A vector from the dedup
// bucket carries none: the bucket keeps no mark, so reusing it is not counted as a provider cut.
func (w *Worker) getOrGenerateEmbedding(ctx context.Context, entityID, sourceText, key string, sourceRevision uint64) (vec MarkedVector, wasDedupHit bool, outcome TerminalOutcome, reason string, terminal bool, err error) {
	dedupEnabled := key != ""

	if dedupEnabled {
		dedupRecord, derr := w.storage.GetByContentHash(ctx, key)
		if derr != nil {
			w.logger.Error("Failed to check dedup", "entity_id", entityID, "error", derr)
			outcome, reason, terminal = w.markFailed(ctx, entityID, fmt.Errorf("dedup check failed: %w", derr), failReasonInternal, sourceRevision)
			return MarkedVector{}, false, outcome, reason, terminal, derr
		}
		if dedupRecord != nil && w.dedupRecordUsable(entityID, key, dedupRecord) {
			w.logger.Debug("Deduplicating embedding", "entity_id", entityID, "dedup_key", key)
			return MarkedVector{Vector: dedupRecord.Vector}, true, OutcomeGenerated, "", true, nil
		}
	} else if w.metrics != nil {
		w.metrics.IncDedupSkipped(dedupSkipReasonIdentityUnresolved)
	}

	w.logger.Debug("Generating new embedding", "entity_id", entityID)
	generated, gerr := w.generateShared(ctx, key, sourceText)
	if gerr != nil {
		if errors.Is(gerr, errNoEmbeddingReturned) {
			w.logger.Error("No embedding generated", "entity_id", entityID)
			outcome, reason, terminal = w.markFailed(ctx, entityID, gerr, failReasonEmbedderError, sourceRevision)
			return MarkedVector{}, false, outcome, reason, terminal, gerr
		}
		w.logger.Error("Failed to generate embedding", "entity_id", entityID, "error", gerr)
		outcome, reason, terminal = w.markFailed(ctx, entityID, fmt.Errorf("generation failed: %w", gerr), classifyEmbedErr(gerr), sourceRevision)
		return MarkedVector{}, false, outcome, reason, terminal, gerr
	}

	if dedupEnabled {
		if serr := w.storage.SaveDedup(ctx, key, generated.Vector, w.embedder.Model(), w.embedder.Dimensions()); serr != nil {
			// The vector is still saved for the entity; only the reuse of it is lost.
			w.logger.Warn("Failed to save dedup record", "entity_id", entityID, "error", serr)
		}
	}

	return generated, false, OutcomeGenerated, "", true, nil
}

// errNoEmbeddingReturned marks an embedder that returned no vectors, so it is classified as an
// embedder error rather than a transport error.
var errNoEmbeddingReturned = errors.New("no embedding returned")

// generateShared makes one embedder call for concurrent byte-identical content: peers wait for
// the first caller's vector, or its error. key is the dedup key; when it is empty (the
// embedder's width is unresolved) a content-derived in-process key is used instead, so a
// cold-start burst also collapses to one call while the dedup bucket stays untouched.
func (w *Worker) generateShared(ctx context.Context, key, sourceText string) (MarkedVector, error) {
	sfKey := key
	if sfKey == "" {
		sfKey = InProcessDedupKey(w.embedderIdentity(), sourceText)
	}
	v, err, _ := w.generateGroup.Do(sfKey, func() (any, error) {
		return w.generateOne(ctx, sourceText)
	})
	if err != nil {
		return MarkedVector{}, err
	}
	return v.(MarkedVector), nil
}

// generateOne is the single embedder call, through GenerateMarked when the embedder is a
// TruncationMarker so the provider's cut is known; an empty result is errNoEmbeddingReturned. The call
// runs under a context derived from ctx that ends 30 seconds after it begins. When the embedder
// fails and that context has ended by then, the error wraps the context's error,
// context.DeadlineExceeded for the deadline, whatever the embedder's error was: an embedder may
// answer its deadline with an error of its own that wraps no context error. An embedder that
// ignores its context is not bounded by the deadline.
func (w *Worker) generateOne(ctx context.Context, sourceText string) (MarkedVector, error) {
	callCtx, cancel := context.WithTimeout(ctx, embedTimeout)
	defer cancel()
	var marked []MarkedVector
	var err error
	if marker, ok := w.embedder.(TruncationMarker); ok {
		marked, err = marker.GenerateMarked(callCtx, []string{sourceText})
	} else {
		var vectors [][]float32
		vectors, err = w.embedder.Generate(callCtx, []string{sourceText})
		if len(vectors) > 0 {
			marked = []MarkedVector{{Vector: vectors[0]}}
		}
	}
	if err != nil {
		if ctxErr := callCtx.Err(); ctxErr != nil {
			return MarkedVector{}, fmt.Errorf("%w (embedder: %v)", ctxErr, err)
		}
		return MarkedVector{}, err
	}
	if len(marked) == 0 {
		return MarkedVector{}, errNoEmbeddingReturned
	}
	return marked[0], nil
}

// dedupRecordUsable reports whether a dedup record belongs to the vector space this Worker's
// embedder produces. The key already folds in the embedder's identity, so a mismatch means a
// record written under another key layout, logged loudly. A record with no model is unusable.
// A rejected record is regenerated once.
func (w *Worker) dedupRecordUsable(entityID, contentHash string, r *DedupRecord) bool {
	if r.Model == "" {
		w.logger.Warn("Dedup record has no embedder identity; regenerating",
			"entity_id", entityID, "content_hash", contentHash)
		return false
	}
	model, dims := w.embedder.Model(), w.embedder.Dimensions()
	if r.Model == model && r.Dimensions == dims {
		return true
	}
	w.logger.Warn("Dedup record belongs to a different vector space; regenerating",
		"entity_id", entityID, "content_hash", contentHash,
		"record_model", r.Model, "record_dimensions", r.Dimensions,
		"embedder_model", model, "embedder_dimensions", dims)
	return false
}

// saveAndNotify stores the generated vector and fires the generated callback. contentHash is
// the dedup key of the embedded bytes and sourceRevision the revision this generation
// completes; both are stored on the record.
//
// terminal is false when the record is still pending: the save's compare-and-set retries ran
// out (natsclient.ErrKVMaxRetriesExceeded), or a save failure could not be recorded as failed
// either. The record then waits for its next delivery. Every other outcome is terminal.
//
// The dedup hit, the offloaded-identity pair and the cut text are counted here, after the save
// succeeded, so they count stored vectors, not attempts: a failed embed or save counts nothing,
// and a failed record embedded on a later try counts once. cutBy is who cut the embedded text,
// TruncatedByTextCap or TruncatedByProvider, or "" when neither did. Peers that shared one
// embedder call each count their own entity.
func (w *Worker) saveAndNotify(ctx context.Context, entityID string, record *Record, vector []float32, contentHash string, sourceRevision uint64, wasDedupHit bool, cutBy string) (terminal bool, outcome TerminalOutcome, reason string) {
	// The stored width is the vector's own, whatever the embedder reported before it resolved.
	id := w.embedderIdentity()
	id.Dimensions = len(vector)
	if err := w.storage.SaveGenerated(ctx, entityID, vector, id, contentHash, sourceRevision); err != nil {
		switch {
		case errors.Is(err, ErrRecordGone):
			// The entity was removed during generation: nothing to mark failed, and firing
			// onGenerated would put a removed entity's vector back into a cache.
			w.logger.Debug("Embedding record removed during generation; dropping vector",
				"entity_id", entityID)
			return true, OutcomeDeleted, ""
		case errors.Is(err, ErrSupersededRevision):
			// A newer source revision is stored; this vector is the older one, so it must not
			// reach an onGenerated consumer either.
			w.logger.Debug("Embedding superseded by a newer revision; dropping vector",
				"entity_id", entityID)
			return true, OutcomeDeleted, ""
		case errors.Is(err, natsclient.ErrKVMaxRetriesExceeded):
			// Not a generation failure: marking it failed could later flip a good vector at
			// the same revision, and completing it would report pending work as done.
			w.logger.Warn("Embedding save did not converge; leaving record pending for re-drive",
				"entity_id", entityID, "error", err)
			return false, OutcomeGenerated, ""
		}
		w.logger.Error("Failed to save generated embedding", "entity_id", entityID, "error", err)
		markOutcome, markReason, markTerminal := w.markFailed(ctx, entityID, fmt.Errorf("save failed: %w", err), failReasonInternal, sourceRevision)
		return markTerminal, markOutcome, markReason
	}

	w.logger.Debug("Embedding generated successfully", "entity_id", entityID, "dimensions", id.Dimensions)

	if wasDedupHit && w.metrics != nil {
		w.metrics.IncDedupHits()
	}
	if cutBy != "" && w.metrics != nil {
		w.metrics.IncTruncated(cutBy)
	}
	if record != nil && record.StorageRef != nil && w.metrics != nil {
		if record.IdentityText != "" {
			w.metrics.IncOffloadedIdentityIncluded()
		} else {
			w.metrics.IncOffloadedIdentityAbsent()
		}
	}

	if w.onGenerated != nil {
		w.onGenerated(ctx, entityID, vector)
	}
	return true, OutcomeGenerated, ""
}

// textCap is the effective text cap in runes for both lanes: the configured cap, 8,000 when it
// is 0 or less, and at most MaxSourceTextLenCeiling.
func (w *Worker) textCap() int {
	limit := w.maxSourceTextLen
	if limit <= 0 {
		limit = defaultMaxSourceTextLen
	}
	return min(limit, MaxSourceTextLenCeiling)
}

// getSourceText produces the exact bytes the Worker embeds and derives the dedup key over.
//
//   - Offloaded (StorageRef set): fetch the body and embed the inline IdentityText ahead of it
//     when present, so the text suffixes take effect on offloaded entities as they do inline.
//     Identity first means the cap trims the body's tail and the identity survives. An
//     unresolved store excludes only the body.
//   - Inline (StorageRef nil): SourceText is the whole text.
//
// Both lanes truncate with truncateAtWord at textCap, so identical content embeds identical
// bytes on either lane. capCut reports that the cap cut the text; saveAndNotify counts it, with
// the offloaded-identity pair, once the vector is stored.
func (w *Worker) getSourceText(ctx context.Context, record *Record) (text string, capCut bool, err error) {
	limit := w.textCap()
	if record.StorageRef == nil {
		truncated := truncateAtWord(record.SourceText, limit)
		return truncated, len(truncated) < len(record.SourceText), nil
	}

	// fetchTextFromStorage truncates the body and reports whether it cut it.
	body, bodyTruncated, err := w.fetchTextFromStorage(ctx, record.StorageRef)
	if errors.Is(err, entitytext.ErrNoStore) {
		body, bodyTruncated, err = "", false, nil
	}
	if err != nil {
		return "", false, err
	}

	// The separator joins identity and body only when both are present: an identity with an
	// empty body embeds the identity alone, as an inline entity with that text would.
	text = body
	switch {
	case record.IdentityText != "" && body != "":
		text = record.IdentityText + identityBodySeparator + body
	case record.IdentityText != "":
		text = record.IdentityText
	}

	// The cap applies again to the combined text: a body that fit can be pushed over it by the
	// identity.
	truncated := truncateAtWord(text, limit)
	return truncated, bodyTruncated || len(truncated) < len(text), nil
}

// truncateAtWord cuts text to at most maxLen runes at a word, by entitytext.Truncate. Both lanes
// cut with it, so identical over-cap content yields identical bytes, and the same dedup key, on
// either.
func truncateAtWord(text string, maxLen int) string {
	return entitytext.Truncate(text, maxLen)
}

// fetchTextFromStorage reads the body from the store registered under its StorageInstance
// through entitytext.ReadBody, which reads at most enough bytes for textCap runes and ends the
// read 10 seconds after it begins, and truncates it with truncateAtWord. The store holds raw
// bytes. bodyTruncated reports whether the body itself exceeded the cap. An instance with no registered store returns an error wrapping
// entitytext.ErrNoStore.
func (w *Worker) fetchTextFromStorage(ctx context.Context, ref *StorageRef) (text string, bodyTruncated bool, err error) {
	limit := w.textCap()
	raw, err := entitytext.ReadBody(ctx, w.storeResolver,
		message.StorageReference{StorageInstance: ref.StorageInstance, Key: ref.Key}, limit)
	if errors.Is(err, entitytext.ErrNoStore) {
		if w.metrics != nil {
			w.metrics.IncContentUnresolved()
		}
		w.unresolvedStoreWarn.Do(func() {
			w.logger.Warn("offloaded body excluded from embedding: no live store is registered for the StorageInstance; start or restore that storage component to include the body",
				slog.String("storage_instance", ref.StorageInstance))
		})
		return "", false, err
	}
	if err != nil {
		if w.metrics != nil {
			w.metrics.IncContentResolveError()
		}
		return "", false, err
	}

	if len(raw) > 0 && raw[0] == '{' {
		w.logger.Debug("stored content appears JSON-wrapped, expected raw text",
			slog.String("key", ref.Key),
			slog.String("hint", "store the raw body text, not a JSON envelope"))
	}

	truncated := truncateAtWord(raw, limit)
	bodyTruncated = len(truncated) < len(raw)
	if w.metrics != nil {
		w.metrics.IncContentResolved()
	}
	return truncated, bodyTruncated, nil
}

// classifyEmbedErr maps a generation error to the bounded reason enum (the failReason*
// constants in storage.go). Typed marks are read before text where both could match: the
// call's deadline is timeout; errs.ErrRateLimited is rate_limited. A remote embedder's errors
// often arrive flattened into text, so "connection refused" and "timeout" are read next. Any
// other error errs.IsTransient reports is provider_unavailable, a provider failure that may
// clear. Only then is "dimension" read, so a transient reply whose text names a dimension is
// still provider_unavailable. Anything else is embedder_error.
func classifyEmbedErr(err error) string {
	if err == nil {
		return failReasonEmbedderError
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return failReasonTimeout
	}
	if errors.Is(err, errs.ErrRateLimited) {
		return failReasonRateLimited
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "connection refused"):
		return failReasonConnectionRefused
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded") ||
		strings.Contains(msg, "context deadline"):
		return failReasonTimeout
	case errs.IsTransient(err):
		return failReasonProviderUnavailable
	case strings.Contains(msg, "dimension"):
		return failReasonDimensionMismatch
	default:
		return failReasonEmbedderError
	}
}

// markFailed records an embedding failure, cause, under its bounded reason at sourceRevision,
// and reports the outcome for the caller to propagate:
//
//   - OutcomeFailed with the reason only when a durable failed record was written; otherwise
//     OutcomeSkipped with no reason.
//   - terminal is false only when the failed record could not be written (its retries ran out,
//     or the write failed), so the record is still pending and waits for its next delivery.
//
// A failure is the Worker shutting down, not counted and not recorded, only when cause matches
// context.Canceled and ctx, the Worker's, has ended; an error whose text merely mentions
// cancellation is a failure. The failure counters fire on every real failure, a record-gone or
// unrecorded one included, but not on a superseded one or a shutdown.
func (w *Worker) markFailed(ctx context.Context, entityID string, cause error, reason string, sourceRevision uint64) (outcome TerminalOutcome, reportReason string, terminal bool) {
	return w.markFailedAt(ctx, entityID, cause, reason, sourceRevision, 0)
}

// markFailedAt is markFailed for the record at kvRevision only; any later write of the key
// supersedes the failure. kvRevision 0 is any.
func (w *Worker) markFailedAt(
	ctx context.Context, entityID string, cause error, reason string, sourceRevision, kvRevision uint64,
) (outcome TerminalOutcome, reportReason string, terminal bool) {
	if errors.Is(cause, context.Canceled) && ctx.Err() != nil {
		w.logger.Debug("Skipping failure metric for context cancellation", "entity_id", entityID)
		return OutcomeSkipped, "", true
	}

	err := w.storage.saveFailedAt(ctx, entityID, cause.Error(), reason, sourceRevision, kvRevision)
	switch {
	case err == nil:
		w.incFailure(reason)
		return OutcomeFailed, reason, true
	case errors.Is(err, ErrSupersededRevision):
		w.logger.Debug("Embedding failure superseded by a newer revision; not counting",
			"entity_id", entityID)
		return OutcomeSkipped, "", true
	case errors.Is(err, ErrRecordGone):
		w.logger.Debug("Embedding record removed before failure could be recorded",
			"entity_id", entityID)
		w.incFailure(reason)
		return OutcomeSkipped, "", true
	default:
		w.incFailure(reason)
		w.logger.Error("Failed to mark embedding as failed; leaving record pending for re-drive",
			"entity_id", entityID, "error", err)
		return OutcomeSkipped, "", false
	}
}

// incFailure fires the failure counters with the bounded reason.
func (w *Worker) incFailure(reason string) {
	if w.metrics != nil {
		w.metrics.IncFailed()
		w.metrics.IncFailedReason(reason)
	}
}
