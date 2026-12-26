// Package follower follows ENTITY_STATES for a projection owner: it waits for the bucket, holds the
// one watch on it, replays the stored entities and then the live writes in delivery order, and
// keeps the owner's readiness: the watermark of applied revisions, the bootstrap latch, the record
// of damaged entities, the lost-feed state, and the envelope it publishes to GRAPH_STATUS on every
// heartbeat (ADR-108 Decision 4). The owner, a plug-in, takes each entry through Config.Deliver and
// reports each outcome back: Complete when a revision is applied, CompleteUnread when it reached
// its outcome without a valid value read, ReportDamaged for a stored value
// graph.UnmarshalEntityState refuses, Config.Failed for its unresolved writes. Each entry says
// whether it came from the replay of the stored state (Entry.Replay). The follower decodes
// no value: the plug-in does, and reports what it cannot read. graph-index is the first owner.
//
// The package also holds what every follower-style component writes the same way: InputPort and
// CheckInputs, the one definition and check of its ENTITY_STATES input; ServeQueries, which serves
// the query verbs graph.QueryVerbs declares for it; QueryPosition and Position.Reply, the steps a query
// handler takes before and after its own read; and the default startup wait, 30 attempts 500 ms apart,
// that a zero Config.StartupAttempts or Config.StartupInterval takes.
//
// A damaged entity never stops the follower: it is recorded per key, named in Stuck and counted in
// the envelope, read through DamagedCount and DamagedRefusal, and cleared when a valid write of the
// key completes or the key is deleted, with no restart.
//
// Limits, declared rather than promised:
//
//   - A lost feed is never repaired. When the watch cannot start, closes, delivers a revision out
//     of order, or reads a stream other than the one Open bound, the follower says so (Stuck, a
//     degraded envelope, QueryReady refusing) until the process restarts; nothing rebinds the watch.
//   - A restored stream can go unnoticed. The third trigger compares the backing stream's creation
//     time with the one Open read; a stream deleted and restored with that creation time inside one
//     stall of the watch reads as the same stream, and the revisions it skipped are not declared.
//   - How long a watch stalls after a reconnect, and when a deleted bucket closes it, is nats.go's
//     timing (about 20 s measured at nats.go v1.55.0; TestFollowerDeclaresLostFeed deletes the
//     bucket), not promised here.
package follower

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/internal/damage"
	"github.com/c360studio/semengine/internal/kvwatch"
	"github.com/c360studio/semengine/internal/resource"
	"github.com/c360studio/semengine/internal/revlag"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// Entry is one delivered ENTITY_STATES write.
type Entry struct {
	Key      string
	Revision uint64
	Deleted  bool // a delete or purge marker
	Bytes    int  // the delivered value's length; 0 for a delete or purge marker, and under Config.KeysOnly
	// Value is the value the watch delivered for Revision; nil for a delete or purge marker, and for
	// every entry under Config.KeysOnly. It is
	// valid only for the duration of Deliver: a plug-in that keeps it copies it. A plug-in that
	// re-reads current truth at apply time does not apply Value (ADR-108 Decision 4); one that applies
	// it ignores a delivery at or below the revision it last applied for the key, since the watch's
	// order across keys is not promised and the follower only declares a revision out of order.
	Value []byte
	// Replay is true for an entry the watch delivered before its end-of-replay marker, the stored
	// state at the time the watch started, and false for every entry after it. Which side of the
	// marker a write made while the replay runs lands on is not promised; Replay records the side
	// it was delivered on.
	Replay bool
}

// Config is what Open needs. Client, Key, Deliver and Failed are required.
type Config struct {
	Client *natsclient.Client
	// Key is the producer's GRAPH_STATUS key (readiness.KeyGraphIndex). The gauges' Prometheus
	// subsystem is derived from it ("graph-index" becomes "graph_index"), so the name is spelled once.
	Key string
	// MetricsRegistry takes the readiness gauges. Nil registers nothing.
	MetricsRegistry *metric.MetricsRegistry
	// Logger defaults to slog.Default().
	Logger *slog.Logger
	// StartupAttempts and StartupInterval bound Open's wait for ENTITY_STATES. Zero takes the
	// follower's default, 30 attempts 500 ms apart; a negative value is refused.
	StartupAttempts int
	StartupInterval time.Duration
	// Deliver takes one entry, in delivery order, on Run's goroutine. It is called after the
	// revision is in the watermark; the plug-in calls Complete once it is applied, or
	// CompleteUnread once it reached its outcome without a valid value read.
	Deliver func(ctx context.Context, e Entry)
	// Failed returns the plug-in's count of unresolved required writes and, when it tracks them,
	// the count per bounded reason; nil reasons when it does not. The follower calls it once per
	// envelope, so count and reasons come from one moment, and owns the map it returns: the
	// plug-in returns a fresh one and keeps no reference to it.
	Failed func() (count int64, reasons map[string]uint64)
	// Withhold, when set, returns the count of the plug-in's failures that withhold queries; nil
	// means Failed's count. After the first build QueryReady refuses on failures only while it
	// returns above 0. Before the first build the gate reads the envelope, and the envelope and
	// Stuck always read Failed, so a failure Withhold leaves out still reads degraded.
	Withhold func() int64
	// KeysOnly, when set, has the watch deliver each write's key, revision and operation without
	// its value, so a replay of a large store does not carry every stored value to this process.
	// Every Entry then has Value nil and Bytes 0, and the plug-in reads the entity itself when it
	// applies it. A plug-in that sets KeysOnly and still applies Value sees every entity as empty.
	// TestKeysOnlyEntriesCarryNoValue drives the pinned nats.go and server: deletes and purges still
	// arrive marked, revisions still ascend, and the end-of-replay marker still arrives.
	KeysOnly bool
}

// degradedStuckAfter is how long the follower may go without a Complete call while behind before
// the envelope reads degraded (ADR-066 §3 and §4, at 30 s for every plug-in by owner ruling). Any
// completion counts, so one revision held while later ones finish reads not ready but not degraded.
// It is a property of the envelope, not a Stuck state: a slow replay is catch-up (ADR-109 Decision
// 4).
const degradedStuckAfter = 30 * time.Second

// Follower follows ENTITY_STATES for one plug-in. Build it with Open and run it with Run.
type Follower struct {
	key       string
	logger    *slog.Logger
	deliver   func(context.Context, Entry)
	failed    func() (int64, map[string]uint64)
	withhold  func() int64            // nil: Failed's count withholds
	reader    kvcatalog.CatalogReader // the watch
	status    kvcatalog.CatalogReader // target and generation reads, a handle of its own
	publisher *readiness.Publisher
	gauges    *readiness.Gauges
	watermark *revlag.Watermark
	created   time.Time // the backing stream's creation time when Open bound it: its generation
	keysOnly  bool      // the watch carries no values (Config.KeysOnly)

	damaged         damage.Record // the damaged entities the plug-in reported
	feedLost        atomic.Bool
	snapshotDone    atomic.Bool   // the watch's end-of-snapshot marker arrived
	bootstrapTarget atomic.Uint64 // stored before snapshotDone is raised
	bootstrapped    atomic.Bool   // the initial build is complete; never cleared

	// statusReadFailed is the latest ENTITY_STATES status read's outcome: set while it failed,
	// cleared by the next one that succeeds. Stuck names it; it never latches.
	statusReadFailed atomic.Bool

	// statusMu serialises reads through status: up to nats.go v1.54.0, KV Status wrote the handle's
	// stream-info cache unsynchronised, and QueryReady callers and the heartbeat share the handle
	// (TestFollowerConcurrentQueryReady). v1.55.0 stores that cache in an atomic.Pointer
	// (jetstream/stream.go:499, read, not tested); the lock stays, since how nats.go guards it is
	// not promised.
	statusMu sync.Mutex

	completions atomic.Uint64 // Complete calls, the stuck detector's progress signal
	delivered   atomic.Uint64 // entries handed to Deliver, for the initial build's progress line

	mu                  sync.Mutex // guards the stuck detector's progress record
	lastCompletionsSeen uint64
	lastProgressAt      time.Time
}

// Open looks for ENTITY_STATES up to Config.StartupAttempts times, Config.StartupInterval apart,
// opens its readers, ensures GRAPH_STATUS and registers the readiness gauges. Each lookup's context
// ends after 5 s, so an unanswered lookup is followed by another; a lookup behind a write the server
// is not reading is held past that, and past ctx, until the write ends (ADR-112).
//
// Open does its work under ctx and starts nothing: the watch begins in Run. When the lookups are
// used up the error is transient, names the bucket and wraps the last lookup's error, which says
// whether the bucket is missing. A wait that ctx ended returns ctx's error
// instead (context.Canceled or context.DeadlineExceeded, which errs.IsTransient reports as
// transient), beside the last lookup's own when it had one.
func Open(ctx context.Context, cfg Config) (*Follower, error) {
	switch {
	case ctx == nil:
		return nil, invalid("nil context")
	case cfg.Client == nil:
		return nil, invalid("nil client")
	case cfg.Key == "":
		return nil, invalid("empty status key")
	case cfg.Deliver == nil:
		return nil, invalid("nil Deliver")
	case cfg.Failed == nil:
		return nil, invalid("nil Failed")
	case cfg.StartupAttempts < 0:
		return nil, invalid("negative StartupAttempts")
	case cfg.StartupInterval < 0:
		return nil, invalid("negative StartupInterval")
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	attempts, interval := startupWait(cfg)
	wait := resource.NewWatcher(graph.BucketEntityStates, func(ctx context.Context) error {
		_, err := kvcatalog.OpenCatalogReader(ctx, cfg.Client, graph.BucketEntityStates)
		return err
	}, resource.Config{StartupAttempts: attempts, StartupInterval: interval, Logger: logger})
	if err := wait.WaitForStartup(ctx); err != nil {
		// A wait the context ended is a shutdown or an expired deadline, not a missing bucket.
		if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
			return nil, errs.Wrap(err, "follower", "Open", "wait for ENTITY_STATES")
		}
		return nil, errs.WrapTransient(
			fmt.Errorf("bucket %s not available after the startup wait: %w", graph.BucketEntityStates, err),
			"follower", "Open", "wait for ENTITY_STATES")
	}
	reader, err := kvcatalog.OpenCatalogReader(ctx, cfg.Client, graph.BucketEntityStates)
	if err != nil {
		return nil, errs.Wrap(err, "follower", "Open", "open ENTITY_STATES")
	}
	status, err := kvcatalog.OpenCatalogReader(ctx, cfg.Client, graph.BucketEntityStates)
	if err != nil {
		return nil, errs.Wrap(err, "follower", "Open", "open ENTITY_STATES status reader")
	}
	_, created, err := readStream(ctx, status)
	if err != nil {
		return nil, errs.Wrap(err, "follower", "Open", "read the ENTITY_STATES stream")
	}
	statusBucket, err := kvcatalog.EnsureCatalogBucket(ctx, cfg.Client, graph.BucketGraphStatus)
	if err != nil {
		return nil, errs.Wrap(err, "follower", "Open", "ensure GRAPH_STATUS")
	}
	publisher, err := readiness.NewPublisher(statusBucket, cfg.Key)
	if err != nil {
		return nil, errs.Wrap(err, "follower", "Open", "build the status publisher")
	}
	gauges := readiness.NewRevisionGauges(strings.ReplaceAll(cfg.Key, "-", "_"))
	if err := gauges.Register(cfg.MetricsRegistry); err != nil {
		return nil, errs.Wrap(err, "follower", "Open", "register the readiness gauges")
	}
	return &Follower{
		key:       cfg.Key,
		logger:    logger,
		deliver:   cfg.Deliver,
		failed:    cfg.Failed,
		withhold:  cfg.Withhold,
		reader:    reader,
		status:    status,
		publisher: publisher,
		gauges:    gauges,
		watermark: revlag.New(),
		created:   created,
		keysOnly:  cfg.KeysOnly,
	}, nil
}

// Open's wait for ENTITY_STATES when Config leaves it zero, about 15 s in all while the server answers: one default for every
// component that follows the bucket.
const (
	defaultStartupAttempts = 30
	defaultStartupInterval = 500 * time.Millisecond
)

// startupWait returns the attempts and interval of Open's wait, taking the default for a zero value.
func startupWait(cfg Config) (int, time.Duration) {
	attempts, interval := cfg.StartupAttempts, cfg.StartupInterval
	if attempts == 0 {
		attempts = defaultStartupAttempts
	}
	if interval == 0 {
		interval = defaultStartupInterval
	}
	return attempts, interval
}

func invalid(what string) error {
	return errs.WrapInvalid(errors.New(what), "follower", "Open", "check the configuration")
}

// Run follows ENTITY_STATES on the caller's goroutine until ctx ends, then returns with the watch
// stopped, its delivery closed and its heartbeat goroutine joined. It returns nil, or the watch's
// Stop error when that error says more than that the watch was already gone. It waits for the
// delivery to close for at most watchDrainBudget (see stopWatch) and then returns
// errWatchDeliveryOpen. It publishes the envelope once at once and then every
// readiness.DefaultHeartbeat, on a goroutine of its own, so a Deliver that blocks does not delay a
// heartbeat. A nil context is refused.
func (f *Follower) Run(ctx context.Context) error {
	if ctx == nil {
		return errs.WrapInvalid(errors.New("nil context"), "follower", "Run", "check the context")
	}
	var heartbeat sync.WaitGroup
	heartbeat.Go(func() { f.heartbeat(ctx) })
	defer heartbeat.Wait()

	err := f.follow(ctx)
	<-ctx.Done()
	return err
}

// follow holds the watch until ctx ends or the feed is lost. Its error is stopWatch's.
func (f *Follower) follow(ctx context.Context) error {
	var opts []jetstream.WatchOpt
	if f.keysOnly {
		opts = append(opts, jetstream.MetaOnly())
	}
	watcher, err := f.reader.WatchAll(ctx, opts...)
	if err != nil {
		if ctx.Err() == nil {
			f.loseFeed(fmt.Sprintf("the watch could not start: %v", err))
		}
		return nil
	}
	replaying := true
	for {
		select {
		case <-ctx.Done():
			return stopWatch(ctx, watcher)
		case entry, ok := <-watcher.Updates():
			if !ok {
				// The channel closes after Stop or when nats.go gives the watch up, as it does when
				// the bucket is deleted. Only an ending context is Stop's.
				_ = watcher.Stop()
				if ctx.Err() == nil {
					f.loseFeed("the watch closed")
				}
				return nil
			}
			if entry == nil {
				if replaying {
					replaying = false
					// Every stored entity has been delivered, so the highest revision observed
					// bounds them: it is the revision the initial build must reach (ADR-084 decision 2).
					f.bootstrapTarget.Store(f.watermark.Observed())
					f.snapshotDone.Store(true)
				}
				continue
			}
			f.observe(ctx, entry, replaying)
		}
	}
}

// watchDrainBudget bounds stopWatch's wait for the watch's delivery to close after Stop.
const watchDrainBudget = kvwatch.DrainBudget

// errWatchDeliveryOpen says the watch's update channel was still open when watchDrainBudget ran out.
var errWatchDeliveryOpen = kvwatch.ErrDeliveryOpen

// stopWatch stops the ENTITY_STATES watch and drains its delivery until it closes, for at most
// watchDrainBudget after the watcher's own Stop returns (kvwatch.Stop, which says why the drain and the
// bound are needed).
func stopWatch(ctx context.Context, watcher jetstream.KeyWatcher) error {
	if err := kvwatch.Stop(ctx, watcher); err != nil {
		return fmt.Errorf("follower: stop the ENTITY_STATES watch: %w", err)
	}
	return nil
}

// observe records one delivered revision in the watermark and hands the entry to the plug-in,
// marked Replay when replay is true. A revision the watermark refuses declares the feed lost; the
// entry is still delivered.
func (f *Follower) observe(ctx context.Context, entry jetstream.KeyValueEntry, replay bool) {
	// entry.Created() is the KV commit time. staleness_ms is now minus the commit time of the oldest
	// delivered write not yet applied, or of the newest delivered one when none is in flight (ADR-083
	// decision 3, as amended).
	if err := f.watermark.Observe(entry.Revision(), entry.Key(), entry.Created()); err != nil {
		// The watch broke the ascending order the floor rests on, so the floor can no longer be
		// trusted. Delivering the entry anyway keeps the plug-in's view of the write; the lost feed
		// is what refuses queries.
		f.loseFeed(fmt.Sprintf("the watch delivered a revision out of order: %v", err))
	}
	e := Entry{Key: entry.Key(), Revision: entry.Revision(), Deleted: natsclient.IsKVTombstone(entry.Operation()),
		Replay: replay}
	if e.Deleted {
		// The damaged value is gone, so nothing of it can be missing from a reply.
		f.clearDamaged(e.Key, e.Revision)
	} else if v := entry.Value(); len(v) > 0 {
		// A keys-only watch delivers no value, and an empty value is none: Value stays nil.
		e.Value, e.Bytes = v, len(v)
	}
	f.delivered.Add(1)
	f.deliver(ctx, e)
}

// loseFeed declares the feed lost, once; it holds until the process restarts.
func (f *Follower) loseFeed(cause string) {
	if f.feedLost.CompareAndSwap(false, true) {
		f.logger.Error("ENTITY_STATES feed lost; queries are refused until the process restarts",
			slog.String("cause", cause))
	}
}

// heartbeat publishes the envelope at once and on every tick until ctx ends.
func (f *Follower) heartbeat(ctx context.Context) {
	f.publish(ctx)
	ticker := time.NewTicker(readiness.DefaultHeartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			f.publish(ctx)
		}
	}
}

// publish computes the envelope once and gives it to both the gauges and GRAPH_STATUS, so the two
// never disagree. A failed write is counted and logged; the next heartbeat is the recovery. Until
// the initial build is complete it also logs the build's progress at Info.
func (f *Follower) publish(ctx context.Context) {
	status := f.compute(ctx)
	f.gauges.Set(status)
	if !status.BootstrapComplete {
		// A replay of a large store can run for minutes; this line shows it moving. It is written
		// before the envelope, and stops once an envelope reads the build complete.
		f.logger.Info("initial build in progress", slog.String("key", f.key),
			slog.Uint64("delivered", f.delivered.Load()),
			slog.Uint64("observed_revision", f.watermark.Observed()),
			slog.Uint64("indexed_revision", status.IndexedRevision))
	}
	if err := f.publisher.Publish(ctx, status); err != nil {
		if ctx.Err() != nil {
			return // Run is ending
		}
		f.gauges.RecordPublishFailure()
		f.logger.Warn("readiness status publish failed",
			slog.String("bucket", graph.BucketGraphStatus), slog.String("key", f.key), slog.Any("error", err))
	}
}

// Complete records that revision of key is applied, with every earlier revision of it. Each call
// counts as progress for the stuck detector, whether or not it raises the floor. The damage record
// clears before the floor rises, so a reader that waits on the floor never finds a repaired entity
// still named damaged.
func (f *Follower) Complete(key string, revision uint64) {
	f.clearDamaged(key, revision)
	f.watermark.Complete(key, revision)
	f.completions.Add(1)
}

// CompleteUnread records that revision of key reached its outcome without the plug-in reading a
// valid value of it: the read failed, found the key gone or newer, or the value did not decode.
// It raises the floor and counts as progress as Complete does, and leaves the key's recorded
// damage in place, since nothing showed the stored value repaired.
func (f *Follower) CompleteUnread(key string, revision uint64) {
	f.watermark.Complete(key, revision)
	f.completions.Add(1)
}

// Indexed returns the watermark's floor: every delivered revision at or below it is complete.
func (f *Follower) Indexed() uint64 {
	indexed, _ := f.watermark.IndexedAt()
	return indexed
}

// Stuck returns the states that hold now, each a short sentence: the damaged entities the plug-in
// reported (ReportDamaged), the plug-in's unresolved failures (Config.Failed's count, then each
// reason with its count in name order when it reports reasons), a failed latest status read, and a
// lost feed. It is empty when none holds.
func (f *Follower) Stuck() []string {
	var stuck []string
	if sentence := f.damagedSentence(); sentence != "" {
		stuck = append(stuck, sentence)
	}
	if n, reasons := f.failed(); n > 0 {
		stuck = append(stuck, unresolved(n, reasons))
	}
	if f.statusReadFailed.Load() {
		// A NATS outage: the follower cannot confirm it is caught up until a read succeeds again.
		stuck = append(stuck, "ENTITY_STATES status read failed")
	}
	if f.feedLost.Load() {
		stuck = append(stuck, "ENTITY_STATES feed lost; restart the process")
	}
	return stuck
}

// unresolved is Stuck's sentence for n unresolved failures. It names no kind of failure: the
// plug-in's reasons, when it reports any, say what failed.
func unresolved(n int64, reasons map[string]uint64) string {
	sentence := fmt.Sprintf("%d unresolved failures", n)
	if len(reasons) == 0 {
		return sentence
	}
	named := make([]string, 0, len(reasons))
	for _, reason := range slices.Sorted(maps.Keys(reasons)) {
		named = append(named, fmt.Sprintf("%s %d", reason, reasons[reason]))
	}
	return sentence + ": " + strings.Join(named, ", ")
}

// QueryReady says whether a query may be answered now (ADR-109 Decision 1): nil, or a classified
// refusal. A lost feed, unresolved writes that withhold queries (Config.Withhold) and an incomplete
// initial build are transient index_not_ready. A damaged entity refuses nothing here: the plug-in
// leaves it out of each reply and counts it (DamagedCount).
// Before the initial build is complete the gate reads the envelope, which counts every unresolved
// write (Config.Failed); once it is complete it answers nil at once.
func (f *Follower) QueryReady(ctx context.Context) error {
	if ctx == nil {
		return errs.WrapInvalid(errors.New("nil context"), "follower", "QueryReady", "check the context")
	}
	if f.feedLost.Load() {
		return notReady("the ENTITY_STATES feed is lost")
	}
	if f.withheld() > 0 {
		return notReady("unresolved index write failures")
	}
	if f.bootstrapped.Load() {
		return nil
	}
	status := f.compute(ctx)
	if f.bootstrapped.Load() {
		// This envelope latched the build. It still reads degraded over a failure Withhold leaves
		// out, which no longer refuses: ask again, as every later call does.
		return f.QueryReady(ctx)
	}
	reason := readiness.EvaluateReadinessGate(readiness.Reading{Status: status, Fresh: true})
	if reason == readiness.DeferNone {
		return nil
	}
	f.logger.Debug("query deferred", slog.String("reason", string(reason)), slog.String("state", string(status.State)),
		slog.Uint64("indexed_revision", status.IndexedRevision), slog.Uint64("target_revision", status.TargetRevision))
	return notReady("initial build has not completed")
}

// withheld is the count of failures that withhold queries: Config.Withhold's, or Failed's when
// the plug-in set none.
func (f *Follower) withheld() int64 {
	if f.withhold != nil {
		return f.withhold()
	}
	n, _ := f.failed()
	return n
}

func notReady(why string) error {
	return errs.ClassifiedCode(errs.ErrorTransient, graph.ErrorCodeIndexNotReady, errors.New("index not ready: "+why))
}

// compute builds the envelope: ComputeIndexStatus over the floor and the stream's last sequence,
// then the overrides only this producer can see, then the bootstrap latch.
func (f *Follower) compute(ctx context.Context) graph.IndexStatusResponse {
	indexed, indexedAt := f.watermark.IndexedAt()
	f.statusMu.Lock()
	target, created, err := readStream(ctx, f.status)
	// Stored under statusMu, so concurrent reads record their outcomes in the order they read.
	f.statusReadFailed.Store(err != nil)
	f.statusMu.Unlock()
	if err == nil && !created.Equal(f.created) {
		// The bucket was deleted and created again: the watch, still open, reads nothing more (seen at
		// nats.go v1.54.0, not promised; the created check declares the loss either way).
		// TestFollowerDeclaresLostFeed proves the declaration.
		f.loseFeed("ENTITY_STATES was created again after the follower bound it")
	}
	if err != nil {
		// Without the target, caught up cannot be confirmed: degraded, not building (ADR-066 §4).
		f.logger.Warn("readiness: ENTITY_STATES status read failed", slog.Any("error", err))
		return graph.IndexStatusResponse{
			State:             graph.IndexStateDegraded,
			IndexedRevision:   indexed,
			BootstrapComplete: f.bootstrapped.Load(),
		}
	}
	return f.envelope(indexed, indexedAt, target)
}

// envelope is compute's projection once the target is read: ComputeIndexStatus over the floor
// and the target, then the overrides only this producer can see, then the bootstrap latch.
func (f *Follower) envelope(indexed uint64, indexedAt time.Time, target uint64) graph.IndexStatusResponse {
	// One Failed call, so the count and its reasons are from one moment.
	failed, reasons := f.failed()
	damaged := uint64(f.DamagedCount(nil))
	status := readiness.ComputeIndexStatus(readiness.IndexStatusInputs{
		Indexed:           indexed,
		Target:            target,
		Stuck:             f.stalled(indexed, target),
		OldestUnappliedAt: indexedAt,
		FailedCount:       uint64(max(failed, 0)) + damaged,
	})
	if failed > 0 {
		status.FailedReasons = reasons
	}
	if damaged > 0 {
		// The follower owns the map Failed returned, so it may add to it.
		if status.FailedReasons == nil {
			status.FailedReasons = map[string]uint64{}
		}
		status.FailedReasons[damagedReason] = damaged
	}
	// An authoritatively empty graph is ready once the snapshot is delivered, though
	// ComputeIndexStatus's ready needs a target above zero.
	if !status.Ready && target == 0 && f.snapshotDone.Load() {
		status.Ready, status.State = true, graph.IndexStateReady
	}
	// Unresolved writes, a damaged entity left out, or a feed that no longer delivers, make the
	// index known-incomplete at any lag (SemStreams ADR-082). The build latch below still reads the
	// floor, so damage stored at start does not hold the first build.
	if failed > 0 || damaged > 0 || f.feedLost.Load() {
		status.Ready, status.State = false, graph.IndexStateDegraded
	}
	// The latch: the floor reached the target fixed at the snapshot's end, or the envelope is ready.
	if status.Ready || (f.snapshotDone.Load() && indexed >= f.bootstrapTarget.Load()) {
		f.bootstrapped.Store(true)
	}
	status.BootstrapComplete = f.bootstrapped.Load()
	return status
}

// readStream reads the backing stream once: its last sequence, the target, and its creation time,
// the stream's generation.
func readStream(ctx context.Context, reader kvcatalog.CatalogReader) (lastSeq uint64, created time.Time, err error) {
	s, err := reader.Status(ctx)
	if err != nil {
		return 0, time.Time{}, err
	}
	bucket, ok := s.(*jetstream.KeyValueBucketStatus)
	if !ok || bucket.StreamInfo() == nil {
		return 0, time.Time{}, fmt.Errorf("kv status: unexpected %T without stream info", s)
	}
	info := bucket.StreamInfo()
	return info.State.LastSeq, info.Created, nil
}

// stalled is the stuck detector: the follower has been behind the target for degradedStuckAfter
// with no Complete call. A caught-up reading counts as progress too, so the 30 s start when the
// follower falls behind, not at the last completion before it: the heartbeat reads at least every
// readiness.DefaultHeartbeat. An empty graph is caught up only once the snapshot is delivered;
// before it, target 0 says nothing.
func (f *Follower) stalled(indexed, target uint64) bool {
	now := time.Now()
	completions := f.completions.Load()
	caughtUp := indexed >= target && (target > 0 || f.snapshotDone.Load())
	f.mu.Lock()
	defer f.mu.Unlock()
	if caughtUp || completions > f.lastCompletionsSeen || f.lastProgressAt.IsZero() {
		f.lastCompletionsSeen, f.lastProgressAt = completions, now
	}
	return !caughtUp && now.Sub(f.lastProgressAt) > degradedStuckAfter
}
