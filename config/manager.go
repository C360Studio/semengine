package config

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/health"
	"github.com/c360studio/semengine/internal/kvwatch"
	"github.com/c360studio/semengine/internal/lifecycleguard"
	"github.com/c360studio/semengine/model"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/types"
	"github.com/nats-io/nats.go/jetstream"
)

// update represents a configuration change notification
type update struct {
	Path   string      // Changed path (e.g., "services.metrics")
	Config *SafeConfig // Full latest configuration
}

// Manager provides centralized configuration management with channel-based updates
type Manager struct {
	config *SafeConfig // Current configuration

	// bucketName is this deployment's configuration bucket, derived once at
	// construction by BucketName from the DECLARED pair — before Start can
	// replace platform.id with the minted identifier, which lives inside the
	// bucket and so can never name it. Resolved through the catalog's
	// configuration family, never spelled locally.
	bucketName string

	// natsClient is retained so the configuration bucket is acquired
	// under Start's context rather than one the constructor invented. The
	// Manager retains the CLIENT, never a context (repository hard rule).
	natsClient *natsclient.Client

	// bucketMu guards kv/kvStore, which are nil until Start acquires them.
	bucketMu sync.RWMutex
	kv       jetstream.KeyValue  // NATS KV bucket for config
	kvStore  *natsclient.KVStore // KVStore abstraction for safe operations

	families []*KeyFamily // Key families registered by WithKeyFamily
	logger   *slog.Logger // Structured logger

	// lifecycle admits one Start and makes Stop the only stop (ADR-113).
	lifecycle lifecycleguard.Guard

	// mu guards the fields below it.
	mu sync.RWMutex
	// watchers are the open watches, the Manager's own and each family's; Stop empties it.
	watchers []jetstream.KeyWatcher
	// subscribers maps a pattern to the channels onChange returned for it.
	subscribers map[string][]chan update
	// closed is set when Stop closes the subscriber channels; a channel asked for after
	// that is returned closed, and no goroutine is started for it.
	closed bool
	// workDone holds one channel per goroutine the Manager started (watch processors,
	// family processors, model-registry forwarders), closed when that goroutine returns.
	// Stop waits on every one of them.
	workDone []chan struct{}
	// cancel ends the run context Start creates for the watches and their processors
	// (ADR-113). Only the cancel is kept, never the context.
	cancel context.CancelFunc
	// lost names each watch whose updates ended while the run context was live:
	// "config" for the Manager's own watches, the prefix for a key family's.
	// Nothing reopens a lost watch, so a name stays until Stop.
	lost []string

	// revMu guards appliedRev and serializes applying a revisioned entry with
	// recording it. DeleteComponentFromKV holds it across its bucket delete and
	// in-memory removal, since the delete's revision is not returned.
	// PutComponentToKV holds it from its check to its in-memory apply, so no other
	// component write and no watcher event changes what the check read.
	revMu sync.Mutex
	// appliedRev holds, per key, the highest KV revision applied to the
	// in-memory configuration: by the Manager's own writes (PutComponentToKV,
	// pushToKV) and by watcher events. handleUpdate skips re-applying an event at
	// or below its key's revision, so an older event the watcher delivers late
	// cannot override a newer write to the same key. The revision is kept per
	// key, never bucket-wide: a write to one key must not suppress another key's
	// event at a lower revision, such as an external writer's update still queued
	// behind it.
	appliedRev map[string]uint64
}

// platformIdentityKVKey is the key in the configuration bucket holding
// the deployment's durable platform identity (ADR-104).
//
// It is NOT configuration. It is created once with an atomic Create, never
// written by pushToKV, never applied by syncFromKV or updateConfig, never
// watched, and never counted as configuration by first-boot detection.
const platformIdentityKVKey = "platform_identity"

// platformIdentityRecord says which platform authority a configuration bucket
// belongs to. Its shape is a cross-repo contract (ADR-104): adopters without Go
// bindings read this record to learn the pair the deployment actually mints
// under, so it carries exactly these three fields.
type platformIdentityRecord struct {
	// Org is the deployment's platform.org, which minting never changes.
	Org string `json:"org"`
	// Stem is the platform.id the configuration document declared.
	Stem string `json:"stem"`
	// ID is the effective platform.id — the stem plus the minted entropy
	// suffix, or the stem itself when an operator pre-created the record.
	ID string `json:"id"`
}

// NewConfigManager creates a new configuration manager
func NewConfigManager(cfg *Config, natsClient *natsclient.Client, logger *slog.Logger, opts ...ManagerOption) (*Manager, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}
	if natsClient == nil {
		return nil, fmt.Errorf("nats client cannot be nil")
	}
	if logger == nil {
		logger = slog.Default()
	}

	// No I/O here, and no context. The configuration bucket is acquired
	// in Start(ctx), under the caller's lifecycle context: this constructor used
	// to invent a context.Background() root for CreateKeyValueBucket, which the
	// repository hard rule forbids and which left the caller's cancellation
	// unable to bound the acquisition. It became removal work rather than
	// inherited debt the moment this package made that bucket the home of
	// create-once identity state.
	bucketName, err := BucketName(cfg.Platform.Org, cfg.Platform.ID)
	if err != nil {
		return nil, fmt.Errorf("name the configuration bucket: %w", err)
	}
	cm := &Manager{
		bucketName:  bucketName,
		config:      NewSafeConfig(cfg),
		natsClient:  natsClient,
		subscribers: make(map[string][]chan update),
		appliedRev:  make(map[string]uint64),
		logger:      logger,
	}
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("config manager option cannot be nil")
		}
		opt(cm)
	}
	for _, family := range cm.families {
		if family == nil {
			return nil, fmt.Errorf("key family cannot be nil")
		}
		if first, _, _ := strings.Cut(family.prefix, "."); managerOwnedKeyPrefixes[first] {
			return nil, fmt.Errorf(
				"key family prefix %q: its first token %q is a key the config manager owns; a registered family must use its own prefix",
				family.prefix, first)
		}
	}
	return cm, nil
}

// managerWatchPatterns are the keys the Manager watches (2-part keys only);
// * is a single-level wildcard, so property-level keys are excluded.
var managerWatchPatterns = []string{
	"services.*",     // Matches services.metrics but NOT services.metrics.enabled
	"components.*",   // Matches components.udp but NOT components.udp.port
	"platform",       // Single key
	"nats",           // Single key
	"model_registry", // Single key
}

// managerOwnedKeyPrefixes are the first key tokens of the Manager's own keys:
// its watch patterns and the identity record. A registered key family may not
// claim one, so a family holder cannot reach them.
var managerOwnedKeyPrefixes = func() map[string]bool {
	owned := map[string]bool{platformIdentityKVKey: true}
	for _, pattern := range managerWatchPatterns {
		owned[strings.SplitN(pattern, ".", 2)[0]] = true
	}
	return owned
}()

// errBucketNotAcquired is returned by any bucket-dependent method called before
// Start. Fail closed and say why: before Start the Manager has no bucket, and a
// nil-dereference panic would say nothing at all.
var errBucketNotAcquired = errors.New(
	"config manager has no configuration bucket yet: it is acquired by Start(ctx), which must run first")

// acquireBucket obtains the configuration bucket under the CALLER's
// context and refuses a policy that could silently delete what this package
// mints into it.
func (cm *Manager) acquireBucket(ctx context.Context) (jetstream.KeyValue, *natsclient.KVStore, error) {
	// Through the catalog's owner seam, not a direct create. The descriptor —
	// not this function — declares History 5 and the strict no-lifecycle
	// retention that refuses an evicting policy rather than repairing one,
	// because the identity such a policy could already have deleted is
	// create-once (ADR-104; ADR-102 decision 7). This is the bucket's only
	// acquisition: its name is derived from the declared pair only this
	// Manager holds, and each rule ConfigManager writes rules.<pack_id>.* through the key
	// family this Manager serves it.
	kv, err := kvcatalog.EnsureCatalogBucket(ctx, cm.natsClient, cm.bucketName)
	if err != nil {
		return nil, nil, fmt.Errorf("acquire config bucket %q: %w", cm.bucketName, err)
	}
	return kv, cm.natsClient.NewKVStore(kv), nil
}

// publishBucket makes the acquired handles visible to the EXPORTED writers.
//
// It runs once, at the very end of a successful Start, and that placement is
// the contract: until it runs, PutComponentToKV and DeleteComponentFromKV
// return errBucketNotAcquired, and every registered key family returns
// errFamilyNotRegistered. A Start that refused —
// a foreign identity, a pre-identity bucket, a malformed record, a watcher
// that would not open — therefore leaves no armed
// writer behind. Publishing at acquisition instead let a caller overwrite the
// very bucket Start had just refused as another platform's, which is the
// detached running mode component-runtime-config says does not exist.
func (cm *Manager) publishBucket(kv jetstream.KeyValue, kvStore *natsclient.KVStore) {
	cm.bucketMu.Lock()
	cm.kv = kv
	cm.kvStore = kvStore
	cm.bucketMu.Unlock()
	for _, family := range cm.families {
		family.bind(kvStore, cm.logger)
	}
}

// store returns the acquired KVStore, or errBucketNotAcquired before Start.
func (cm *Manager) store() (*natsclient.KVStore, error) {
	cm.bucketMu.RLock()
	defer cm.bucketMu.RUnlock()
	if cm.kvStore == nil {
		return nil, errBucketNotAcquired
	}
	return cm.kvStore, nil
}

// bucket returns the acquired KV handle, or errBucketNotAcquired before Start.
func (cm *Manager) bucket() (jetstream.KeyValue, error) {
	cm.bucketMu.RLock()
	defer cm.bucketMu.RUnlock()
	if cm.kv == nil {
		return nil, errBucketNotAcquired
	}
	return cm.kv, nil
}

// Started reports whether a Start has succeeded. It stays true after Stop, and is
// false before Start and after a Start that refused. Until a Start succeeds, the
// configuration GetConfig returns holds the declared platform.id rather than the
// identity Start establishes, so nothing should stamp authority from it.
func (cm *Manager) Started() bool {
	_, err := cm.bucket()
	return err == nil
}

// GetConfig returns the current configuration
func (cm *Manager) GetConfig() *SafeConfig {
	return cm.config
}

// WatchModelRegistry returns a channel that emits the latest
// *model.Registry whenever the model_registry KV key changes. The
// channel is buffered (cap 1); slow consumers see the most recent
// registry on their next read — intermediate updates coalesce.
//
// Use this for external library consumers that deliberately maintain a live
// model-registry view. SemEngine components receive the registry selected at
// boot; later writes are durable desired state for the next process start and
// do not restart or rewire the running ComponentManager.
//
// model.Watch reads this channel for a consumer until ctx ends or the channel closes.
//
// The channel closes when Stop runs, and a reader still holding it does not
// hold Stop. A channel asked for after Stop is returned closed.
func (cm *Manager) WatchModelRegistry() <-chan *model.Registry {
	out := make(chan *model.Registry, 1)

	cm.mu.Lock()
	defer cm.mu.Unlock()
	if cm.closed {
		close(out)
		return out
	}
	in := cm.subscribeLocked("model_registry")
	// The forwarder returns when Stop closes in, which Stop does before it waits
	// for the forwarder.
	cm.goLocked(func() {
		defer close(out)
		for u := range in {
			cfg := u.Config.Get()
			// Coalesce: if a previous registry is still pending in the
			// buffer, drop it in favor of the latest. Keeps slow
			// consumers from staring at stale state.
			select {
			case <-out:
			default:
			}
			select {
			case out <- cfg.ModelRegistry:
			default:
				// Should not happen since we just drained, but be
				// defensive against concurrent reader.
			}
		}
	})

	return out
}

// onChange subscribes to configuration changes matching the pattern
// Returns a channel that receives updates when configuration changes
// Pattern examples:
//   - "services.metrics" - exact match
//   - "services.*" - all services
//   - "components.*" - all components
//   - "components.udp-*" - components starting with udp-
//
// The channel closes when Stop runs. A channel asked for after Stop is returned
// closed.
func (cm *Manager) onChange(pattern string) <-chan update {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if cm.closed {
		ch := make(chan update)
		close(ch)
		return ch
	}
	return cm.subscribeLocked(pattern)
}

// subscribeLocked registers a subscriber channel for pattern and sends it the
// current configuration. The caller holds cm.mu.
func (cm *Manager) subscribeLocked(pattern string) chan update {
	ch := make(chan update, 1) // Buffered to prevent blocking
	cm.subscribers[pattern] = append(cm.subscribers[pattern], ch)

	// Send initial config immediately
	select {
	case ch <- update{
		Path:   pattern,
		Config: cm.config,
	}:
	default:
		// Channel full, skip initial update
	}
	return ch
}

// goLocked runs fn on a goroutine whose done channel Stop waits on. The caller
// holds cm.mu.
func (cm *Manager) goLocked(fn func()) {
	done := make(chan struct{})
	cm.workDone = append(cm.workDone, done)
	go func() {
		defer close(done)
		fn()
	}()
}

// Start acquires the configuration bucket, establishes the platform identity,
// arbitrates between the file and the bucket, and opens the watches, all under
// ctx. It refuses a nil or ended ctx, and any Start after the first with
// errs.ErrAlreadyStarted, before contacting NATS. A Start that fails arms no
// writer and rolls back what it acquired; a rollback that fails is joined into
// Start's error and leaves its cleanup for Stop.
//
// Ending ctx after Start returned stops nothing: the watches run under a run
// context Start creates and Stop ends (ADR-113). Stop is the only stop.
func (cm *Manager) Start(ctx context.Context) error {
	return cm.lifecycle.Start(ctx, cm.start, cm.release)
}

// start is Start's work, run by the lifecycle guard. A failed start is rolled
// back by release.
func (cm *Manager) start(ctx context.Context) error {
	// Refuse a name the bucket cannot hold as one key, and a value that cannot be
	// encoded, before the bucket is touched: such a Start writes nothing, not
	// even the identity record.
	if err := checkPushable(cm.config.Get()); err != nil {
		return err
	}
	// Name each service and component as its key does, so the file, the bucket,
	// the watches and the component writes agree on one name.
	if err := cm.config.Mutate(nameByKey); err != nil && !errors.Is(err, errNoConfigChange) {
		return err
	}

	// Acquire the configuration bucket under THIS context, and refuse a
	// policy that could evict the identity established below.
	//
	// The handles stay LOCAL through every step of Start that can refuse. They
	// reach the struct — and with it the exported writers — only at the end,
	// through publishBucket.
	kvHandle, kvStore, err := cm.acquireBucket(ctx)
	if err != nil {
		return err
	}

	// Establish this deployment's platform identity BEFORE arbitration,
	// watchers, or writes (ADR-104). The same single read of the bucket's keys
	// answers first-boot detection, and names what a push may have to remove, so
	// there is no second probe to disagree with it.
	stored, err := cm.establishPlatformIdentity(ctx, kvStore)
	if err != nil {
		return err
	}
	if err := cm.arbitrate(ctx, kvStore, stored); err != nil {
		return err
	}

	// The run context: Start's values without its cancellation, ended by Stop.
	// Until Start commits, ctx ending ends it too, so opening a watch is bounded
	// by ctx.
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	cm.mu.Lock()
	cm.cancel = cancel
	cm.mu.Unlock()
	stopBounding := context.AfterFunc(ctx, cancel)
	defer stopBounding()

	own, familyWatchers, before, last, err := cm.openWatches(runCtx, kvHandle)
	if err != nil {
		return err
	}
	// From here ending ctx no longer ends the run context; if it already has,
	// Start fails and its rollback stops the watches.
	if !stopBounding() {
		return fmt.Errorf("start config manager: context ended during startup: %w", ctx.Err())
	}

	// Every step that can refuse has now passed. Publishing the handles here,
	// and only here, is what makes errBucketNotAcquired truthful for a Start
	// that was attempted and refused — not merely for one never called.
	cm.publishBucket(kvHandle, kvStore)

	// Process updates from all watchers in background
	cm.mu.Lock()
	defer cm.mu.Unlock()
	for _, watcher := range own {
		cm.goLocked(func() { cm.processWatcher(runCtx, watcher) })
	}
	for i, family := range cm.families {
		cm.goLocked(func() { cm.processFamily(runCtx, family, familyWatchers[i], before[i], last) })
	}
	return nil
}

// arbitrate selects the source of the effective configuration: the file, which
// it pushes to the bucket, or the bucket, whose services and components then
// replace the file's. stored are the configuration keys Start listed, none on a
// first boot. Every failure fails Start.
func (cm *Manager) arbitrate(ctx context.Context, kvStore *natsclient.KVStore, stored []string) error {
	if len(stored) == 0 {
		// First boot: push file config to KV for UI
		cm.logger.Info("First boot detected, pushing config to KV")
		if err := cm.pushToKV(ctx, kvStore, nil, ""); err != nil {
			return fmt.Errorf("first boot: push the file configuration to config bucket %q: %w", cm.bucketName, err)
		}
		return nil
	}

	// Subsequent boot: compare versions to decide sync direction
	fileVersion := cm.config.Get().Version
	kvVersion, err := cm.getKVVersion(ctx, kvStore)
	if err != nil {
		return err
	}
	cmp, err := CompareVersions(fileVersion, kvVersion)
	switch {
	case err != nil:
		// Nothing is lost by selecting the bucket, so a compare failure selects it.
		cm.logger.Warn("Failed to compare versions, syncing from KV",
			"file_version", fileVersion,
			"kv_version", kvVersion,
			"error", err)
		return cm.syncFromKV(ctx, kvStore)
	case cmp > 0:
		// File version is newer: update KV from file
		cm.logger.Info("File version is newer than KV, updating KV",
			"file_version", fileVersion,
			"kv_version", kvVersion)
		if err := cm.pushToKV(ctx, kvStore, stored, kvVersion); err != nil {
			return fmt.Errorf("push the newer file configuration to config bucket %q: %w", cm.bucketName, err)
		}
		return nil
	case cmp < 0:
		// KV version is newer: warn and use KV
		cm.logger.Warn("File version is older than KV, using KV config",
			"file_version", fileVersion,
			"kv_version", kvVersion,
			"hint", "to apply the file, raise its version above the stored one; first copy in any stored entries you want to keep, "+
				"because a newer file removes the stored services, components and model registry it lacks")
		return cm.syncFromKV(ctx, kvStore)
	default:
		// Versions equal: sync from KV (UI may have made changes)
		cm.logger.Debug("File and KV versions match, syncing from KV",
			"version", fileVersion)
		return cm.syncFromKV(ctx, kvStore)
	}
}

// openWatches opens the Manager's watches and then each registered family's,
// recording each in cm.watchers as it opens, so a failed Start's rollback stops
// every one. Any watch that does not open fails Start. Before opening a
// family's watch it reads the family's last stream sequence (before[i] for
// families[i]), through last, which it returns for the families' initial-set
// checks; a failed read fails Start.
func (cm *Manager) openWatches(ctx context.Context, kvHandle jetstream.KeyValue) (own, families []jetstream.KeyWatcher,
	before []uint64, last familySequence, err error,
) {
	for _, pattern := range managerWatchPatterns {
		// Use UpdatesOnly since we've already synced existing values
		watcher, err := kvHandle.Watch(ctx, pattern, jetstream.UpdatesOnly())
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("watch %q in config bucket %q: %w", pattern, cm.bucketName, err)
		}
		cm.addWatcher(watcher)
		own = append(own, watcher)
	}
	if len(cm.families) == 0 {
		return own, nil, nil, nil, nil
	}
	if last, err = cm.familySequences(ctx); err != nil {
		return nil, nil, nil, nil, err
	}

	// A registered key family is a declared dependency, not an optional
	// pattern: its owner has no other way to reach this bucket, so a family
	// that cannot be watched refuses Start. Opened WITHOUT UpdatesOnly, so the
	// owner receives the entries present now, then every change.
	for _, family := range cm.families {
		sequence, err := last(ctx, family)
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("read key family %q's last sequence in config bucket %q: %w",
				family.prefix, cm.bucketName, err)
		}
		watcher, err := kvHandle.Watch(ctx, family.pattern())
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("watch key family %q in config bucket %q: %w", family.pattern(), cm.bucketName, err)
		}
		cm.addWatcher(watcher)
		families = append(families, watcher)
		before = append(before, sequence)
	}
	return own, families, before, last, nil
}

// familySequences returns the reader of a family's last sequence in the
// configuration bucket's stream: the sequence of the last message on the
// family's subjects, 0 when it has none.
func (cm *Manager) familySequences(ctx context.Context) (familySequence, error) {
	js, err := cm.natsClient.JetStream()
	if err != nil {
		return nil, fmt.Errorf("config bucket %q: JetStream: %w", cm.bucketName, err)
	}
	stream, err := js.Stream(ctx, natsclient.KVStreamPrefix+cm.bucketName)
	if err != nil {
		return nil, fmt.Errorf("config bucket %q: open its stream: %w", cm.bucketName, err)
	}
	return func(ctx context.Context, family *KeyFamily) (uint64, error) {
		msg, err := stream.GetLastMsgForSubject(ctx, "$KV."+cm.bucketName+"."+family.pattern())
		if errors.Is(err, jetstream.ErrMsgNotFound) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		return msg.Sequence, nil
	}, nil
}

func (cm *Manager) addWatcher(watcher jetstream.KeyWatcher) {
	cm.mu.Lock()
	cm.watchers = append(cm.watchers, watcher)
	cm.mu.Unlock()
}

// Stop stops the watches, closes every channel onChange and WatchModelRegistry
// returned, and waits for every goroutine the Manager started. It refuses a nil
// ctx; any non-nil ctx (live or already ended) initiates teardown at once and
// bounds only the join wait, returning nil once all goroutines exit or ctx's
// error if ctx ended first so a later Stop tries again.
//
// Pass a fresh bounded context on shutdown, for example
// context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second), so watches
// have time to drain cleanly rather than returning ctx.Err() immediately.
func (cm *Manager) Stop(ctx context.Context) error {
	if err := cm.lifecycle.Stop(ctx); err != nil {
		return err
	}
	// The guard runs release only for a Start it admitted. A Stop before any
	// Start still closes the channels asked for before it.
	return cm.release(ctx)
}

// release is the cleanup the lifecycle guard runs for a failed Start and for
// Stop. Each step is safe to repeat, so a Stop whose context ended first can run
// it again.
func (cm *Manager) release(ctx context.Context) error {
	// A family whose initial set is not settled yet never will be: its
	// watch is stopping, or never opened.
	for _, family := range cm.families {
		family.endInitial(errInitialStopped(family))
	}
	cm.mu.Lock()
	watchers, cancel := cm.watchers, cm.cancel
	cm.watchers, cm.cancel = nil, nil
	// Nothing is watched after Stop, so nothing is lost either.
	cm.lost = nil
	if !cm.closed {
		// Closed under mu, which every send holds for reading, and replaced by an
		// empty map, so no send reaches a closed channel.
		cm.closed = true
		for _, channels := range cm.subscribers {
			for _, ch := range channels {
				close(ch)
			}
		}
		cm.subscribers = make(map[string][]chan update)
	}
	if len(watchers) > 0 || cancel != nil {
		// Stopping a watch deletes its consumer with a request nats.go v1.55.0
		// bounds by its own timeout, not by ctx
		// (TestStopHonoursItsDeadlineWhenAConsumerDeleteIsDenied). The teardown
		// therefore runs on a goroutine Stop waits on below under ctx: a Stop whose
		// ctx ends first returns, and the next Stop waits for it again.
		cm.goLocked(func() { cm.stopWatches(ctx, watchers, cancel) })
	}
	pending := slices.Clone(cm.workDone)
	cm.mu.Unlock()

	for _, done := range pending {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	// Nothing starts a goroutine once the channels are closed.
	cm.mu.Lock()
	cm.workDone = nil
	cm.mu.Unlock()
	return nil
}

// stopWatches stops every watcher, all at once so the teardown waits for one
// consumer delete rather than one per watch, and then ends the run context.
// ctx is release's: Start's on a failed Start, Stop's otherwise (ADR-113).
//
// Each watcher is stopped through kvwatch.Stop, which returns once nats.go has
// closed the watch's delivery, for at most kvwatch.DrainBudget after the watcher's Stop returns:
// at nats.go v1.55.0 a delivery blocked on a full updates buffer outlives the
// watch's Stop until the buffer is read, and a key-family handler that is slow
// with a backlog leaves it blocked
// (TestStopWithABackloggedKeyFamilyLeavesNoWatchDelivery).
//
// Each watcher is stopped before the run context ends. Ending it also
// unsubscribes them, in the background (nats.go v1.55.0 js.go:2072-2077);
// stopping first makes this the unsubscribe that deletes each consumer, which
// TestManagerPassesTheLifecycleSuite counts on the server.
func (cm *Manager) stopWatches(ctx context.Context, watchers []jetstream.KeyWatcher, cancel context.CancelFunc) {
	var wg sync.WaitGroup
	for _, watcher := range watchers {
		wg.Go(func() {
			if err := kvwatch.Stop(ctx, watcher); err != nil {
				// Logged, not returned: this teardown runs on its own goroutine with
				// no caller to return to, and release has already removed the
				// watchers, so the manager proceeds once the teardown finishes.
				cm.logger.Warn("Config watch did not stop; its consumer may remain on the server",
					"bucket", cm.bucketName, "error", err)
			}
		})
	}
	wg.Wait()
	if cancel != nil {
		cancel()
	}
}

// Health reports whether configuration changes still reach the process. It is
// unhealthy once any watch's updates ended while the Manager was running, naming
// each such watch: nothing reopens it, so the remedy is a restart. Before Start
// and after Stop it is healthy, since no watch is expected to run.
func (cm *Manager) Health() health.Status {
	cm.mu.RLock()
	lost := slices.Clone(cm.lost)
	cm.mu.RUnlock()
	if len(lost) == 0 {
		return health.NewHealthy("config", "No config watch lost")
	}
	sort.Strings(lost)
	return health.NewUnhealthy("config",
		fmt.Sprintf("config watch lost (%s); restart the process", strings.Join(lost, ", ")))
}

// processWatcher handles incoming KV updates from a specific watcher
func (cm *Manager) processWatcher(ctx context.Context, watcher jetstream.KeyWatcher) {
	for {
		select {
		case <-ctx.Done():
			// The run context ended: Stop is running.
			return

		case entry, ok := <-watcher.Updates():
			if !ok {
				cm.watchEnded(ctx, "config")
				return
			}
			// With UpdatesOnly, we shouldn't get nil entries
			// but check anyway for safety
			if entry != nil {
				cm.handleUpdate(entry.Key(), entry.Value(), entry.Revision())
			}
		}
	}
}

// watchEnded is called by a watch loop whose updates ended. Ended by Stop, which
// stops each watch while the run context is still live, it is shutdown and says
// nothing. Otherwise the watch is lost: configuration changes under it no longer
// reach the process, so it is logged and recorded for Health.
func (cm *Manager) watchEnded(ctx context.Context, name string) {
	cm.mu.Lock()
	// Stop sets closed under mu before it stops any watch, so a watch ended by
	// Stop always sees it here.
	if cm.closed || ctx.Err() != nil {
		cm.mu.Unlock()
		return
	}
	if !slices.Contains(cm.lost, name) {
		cm.lost = append(cm.lost, name)
	}
	cm.mu.Unlock()
	cm.logger.Error("Config watch lost; configuration changes no longer reach this process; restart the process",
		"watch", name, "bucket", cm.bucketName)
}

// handleUpdate processes a single configuration update.
//
// An event at or below the revision already applied for its key is not
// re-applied in memory: the Manager's own write methods (PutComponentToKV,
// pushToKV) applied it synchronously, or a newer write to the key already
// landed, and re-applying from a lagging watcher would overwrite it.
//
// Subscribers are notified for every event, re-applied or not. The skip
// suppresses only the in-memory re-apply, never durable desired-state
// observation.
func (cm *Manager) handleUpdate(key string, value []byte, revision uint64) {
	applied, err := cm.applyRevision(key, value, revision)
	if err != nil {
		cm.logger.Error("Failed to update configuration",
			"key", key,
			"error", err)
		return
	}
	if !applied {
		cm.logger.Debug("Skipping in-memory re-apply for an already-applied revision (still notifying subscribers)",
			"key", key,
			"revision", revision)
	}

	// Create update notification
	u := update{
		Path:   key,
		Config: cm.config,
	}

	// Notify matching subscribers. Stop closes the channels under mu and empties
	// the map, so a send here never reaches a closed channel.
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	for pattern, channels := range cm.subscribers {
		if cm.matchesPattern(key, pattern) {
			for _, ch := range channels {
				// Non-blocking send
				select {
				case ch <- u:
					// Sent successfully
				default:
					// Channel full, subscriber not keeping up
					// This is by design - we don't wait for slow consumers
				}
			}
		}
	}
}

// matchesPattern checks if a key matches a subscription pattern
func (cm *Manager) matchesPattern(key, pattern string) bool {
	// Exact match
	if pattern == key {
		return true
	}

	// Wildcard suffix: "services.*" matches "services.metrics"
	if strings.HasSuffix(pattern, ".*") {
		prefix := strings.TrimSuffix(pattern, ".*")
		return strings.HasPrefix(key, prefix+".")
	}

	// Prefix wildcard: "components.udp-*" matches "components.udp-sensor"
	if strings.Contains(pattern, "*") {
		// Split at the wildcard and check prefix
		parts := strings.SplitN(pattern, "*", 2)
		if len(parts) > 0 {
			return strings.HasPrefix(key, parts[0])
		}
	}

	return false
}

// updateConfig updates the internal configuration based on KV update
func (cm *Manager) updateConfig(key string, value []byte) error {
	// Apply the update as a single serialized read-modify-write so a concurrent
	// mutation (the watcher goroutine vs a caller-goroutine PutComponentToKV /
	// DeleteComponentFromKV, or an engine deploy) cannot drop this change.
	// Returning errNoConfigChange from the mutation signals an ignored key without
	// swapping — surfaced as a nil error to the caller.
	ignoredURLs := false
	err := cm.config.Mutate(func(currentConfig *Config) error {
		return applyConfigKey(currentConfig, key, value, &ignoredURLs)
	})
	if ignoredURLs {
		cm.warnIgnoredURLs()
	}
	if errors.Is(err, errNoConfigChange) {
		return nil
	}
	return err
}

// warnIgnoredURLs logs that a stored nats value held server URLs, without them.
// Call it after Mutate returns: a log handler may read the configuration, which
// Mutate keeps locked.
func (cm *Manager) warnIgnoredURLs() {
	cm.logger.Warn("Ignoring stored server URLs, which can hold a credential: purge the key, and change any credential it held",
		"key", "nats", "bucket", cm.bucketName)
}

// applyConfigKey applies one KV entry to currentConfig, a SafeConfig.Mutate
// draft. It sets *ignoredURLs when the entry held server URLs, which it does not
// apply; it logs nothing, because Mutate holds the configuration's lock. An empty value deletes. It returns errNoConfigChange for a key it
// ignores, before looking at the value: a key the Manager does not apply, such
// as a registered key family's, holds bytes only its owner interprets.
func applyConfigKey(currentConfig *Config, key string, value []byte, ignoredURLs *bool) error {
	// Parse the key to determine what part of config to update
	// Expected format: "services.metrics", "components.udp-sensor", etc.
	parts := strings.Split(key, ".")
	if len(parts) < 1 {
		return fmt.Errorf("invalid key format: %s", key)
	}

	switch parts[0] {
	case "services":
		if len(parts) != 2 {
			return fmt.Errorf("invalid service key format: %s", key)
		}
		serviceName := parts[1]

		// Handle deletion
		if len(value) == 0 {
			delete(currentConfig.Services, serviceName)
		} else {
			if currentConfig.Services == nil {
				currentConfig.Services = make(types.ServiceConfigs)
			}
			checked, err := checkedValue(key, value)
			if err != nil {
				return err
			}
			var svcConfig types.ServiceConfig
			if err := decodeConfigValue(checked, &svcConfig); err != nil {
				return fmt.Errorf("failed to parse service config: %w", err)
			}
			currentConfig.Services[serviceName] = svcConfig
		}

	case "components":
		if len(parts) != 2 {
			return fmt.Errorf("invalid component key format: %s", key)
		}
		componentName := parts[1]

		// Handle deletion
		if len(value) == 0 {
			delete(currentConfig.Components, componentName)
		} else {
			// Parse component config
			checked, err := checkedValue(key, value)
			if err != nil {
				return err
			}
			var compConfig types.ComponentConfig
			if err := decodeConfigValue(checked, &compConfig); err != nil {
				return fmt.Errorf("parse component config: %w", err)
			}
			if currentConfig.Components == nil {
				currentConfig.Components = make(ComponentConfigs)
			}
			currentConfig.Components[componentName] = compConfig
		}

	// The KV `platform` key is a PUBLISHED MIRROR, never a source. It is
	// pushed for readers (the UI) and deliberately has no case here:
	// applying it would unmarshal a foreign or stale block — platform.ID
	// included — straight over the authority every identity this process
	// mints is composed from, after Start established it (ADR-104).
	// Unknown keys fall through to the default and change nothing, while
	// subscribers are still notified.

	case "nats":
		if key != "nats" {
			return errNoConfigChange
		}
		checked, err := checkedValue(key, value)
		if err != nil {
			return err
		}
		// The server URLs stay as they are: they had to be known to reach this
		// bucket, and a stored copy can hold a credential since replaced. The value
		// decodes over an empty list, so it cannot write into the one kept.
		urls := currentConfig.NATS.URLs
		currentConfig.NATS.URLs = nil
		if err := decodeConfigValue(checked, &currentConfig.NATS); err != nil {
			return fmt.Errorf("parse NATS config: %w", err)
		}
		currentConfig.NATS.URLs = urls
		var settings map[string]json.RawMessage
		if err := json.Unmarshal(checked, &settings); err != nil {
			return fmt.Errorf("parse NATS config: %w", err)
		}
		if _, ok := settings["urls"]; ok {
			*ignoredURLs = true
		}

	case "model_registry":
		if key != "model_registry" {
			return errNoConfigChange
		}
		if len(value) == 0 {
			currentConfig.ModelRegistry = nil
		} else {
			checked, err := checkedValue(key, value)
			if err != nil {
				return err
			}
			var registry model.Registry
			if err := decodeConfigValue(checked, &registry); err != nil {
				return fmt.Errorf("parse model_registry config: %w", err)
			}
			currentConfig.ModelRegistry = &registry
		}

	// Graph and ObjectStore config moved to components

	default:
		// Unknown top-level key, ignore — no config change.
		return errNoConfigChange
	}
	return nil
}

// decodeConfigValue checks a stored value's size and JSON nesting, then decodes
// it into dst.
func decodeConfigValue(value []byte, dst any) error {
	if len(value) > maxConfigSize {
		return fmt.Errorf("config value too large: %d bytes > %d", len(value), maxConfigSize)
	}
	// Validate JSON depth to prevent DoS
	if err := validateJSONDepth(value); err != nil {
		return fmt.Errorf("invalid JSON structure in KV update: %w", err)
	}
	return json.Unmarshal(value, dst)
}

// errNoConfigChange is returned by an updateConfig mutation for an ignored
// (unknown) key so the SafeConfig swap is skipped; updateConfig maps it to a nil
// error for the caller.
var errNoConfigChange = errors.New("no config change")

// sanitizeNATSKey replaces characters invalid in NATS keys with underscore s
// NATS key restrictions: no spaces, must use printable ASCII
func sanitizeNATSKey(key string) string {
	// Replace spaces and other problematic characters with underscore s
	// This preserves readability while ensuring NATS compatibility
	return strings.ReplaceAll(key, " ", "_")
}

// sectionKey returns the key of a service or component name in section
// ("services" or "components"). It refuses a name that is not one NATS KV
// literal token after the space mapping: such a name would be written as a key
// the watches and the boot-time sync never read back.
func sectionKey(section, name string) (string, error) {
	token := sanitizeNATSKey(name)
	if err := natsclient.ValidateKVLiteralToken(token); err != nil {
		return "", fmt.Errorf("%s name %q is not one NATS KV key token after mapping spaces to '_', "+
			"so its key would never be read back: %w", section, name, err)
	}
	return section + "." + token, nil
}

// DeleteComponentFromKV removes a component from durable next-boot desired
// state. Start does the same for every stored component a newer file does not
// have.
//
// The removal is also applied synchronously to the Manager's current
// desired-state view. It does not tear down or otherwise change the running
// ComponentManager; composition changes only on process restart.
//
// The NATS API does not return the Delete's revision, so the bucket delete and
// the in-memory removal run under revMu, the lock every revisioned apply takes:
// no watcher event applies between them. A later put of the key therefore
// applies after the removal, never before it, and the delete's own event is
// either an idempotent reapply or, after that later put, skipped as older.
func (cm *Manager) DeleteComponentFromKV(ctx context.Context, name string) error {
	key, err := sectionKey("components", name)
	if err != nil {
		return err
	}
	kvStore, err := cm.store()
	if err != nil {
		return err
	}
	cm.revMu.Lock()
	defer cm.revMu.Unlock()
	if err := kvStore.Delete(ctx, key); err != nil {
		if errors.Is(err, natsclient.ErrKVKeyNotFound) {
			// Already gone from KV; ensure it is also gone from in-memory config.
			if aerr := cm.updateConfig(key, nil); aerr != nil {
				return fmt.Errorf("apply delete of component %s in memory: %w", name, aerr)
			}
			return nil
		}
		return fmt.Errorf("delete component %s from KV: %w", name, err)
	}
	// Apply the removal to the desired-state view synchronously. updateConfig
	// with an empty value deletes the component from the in-memory map; the
	// running component set remains unchanged.
	if err := cm.updateConfig(key, nil); err != nil {
		return fmt.Errorf("apply delete of component %s in memory: %w", name, err)
	}
	cm.logger.Debug("Deleted component from KV", "component", name, "key", key)
	return nil
}

// applyRevision applies key's value at revision to the in-memory configuration
// and records the revision, unless a revision of key at or above it has already
// been applied. Revision 0 (unknown) always applies and records nothing. It
// reports whether it applied.
func (cm *Manager) applyRevision(key string, value []byte, revision uint64) (bool, error) {
	cm.revMu.Lock()
	defer cm.revMu.Unlock()
	return cm.applyRevisionLocked(key, value, revision)
}

// applyRevisionLocked is applyRevision for a caller that holds revMu.
func (cm *Manager) applyRevisionLocked(key string, value []byte, revision uint64) (bool, error) {
	if revision != 0 && revision <= cm.appliedRev[key] {
		return false, nil
	}
	if err := cm.updateConfig(key, value); err != nil {
		return false, err
	}
	if revision != 0 {
		cm.appliedRev[key] = revision
	}
	return true, nil
}

// recordRevision records that key's value at revision is already in memory, as
// after a push of the in-memory configuration.
func (cm *Manager) recordRevision(key string, revision uint64) {
	cm.revMu.Lock()
	defer cm.revMu.Unlock()
	if revision > cm.appliedRev[key] {
		cm.appliedRev[key] = revision
	}
}

// PutComponentToKV writes a single component's configuration to NATS KV.
// This is more efficient than a full push when only one component has changed,
// and avoids race conditions with KV watchers when multiple operations are in flight.
//
// The method performs check → write KV → apply desired state in memory and
// record the key's revision.
// It records a component candidate for the next process start; it does not add
// or restart a component in the running ComponentManager. The revision returned
// by KV.Put lets handleUpdate skip the redundant reapply while still notifying
// desired-state observers. The KV write comes before the in-memory apply so a
// failed Put leaves memory untouched.
//
// The check validates the whole desired configuration with the component in it,
// as the next Start does, so it also refuses a component that conflicts with
// another one, and any component while the configuration has a fault elsewhere,
// such as a missing TLS file. A refused component is not stored: what the bucket
// and GetConfig held stays. Call again once the fault is gone. To exchange
// something only one component may have between two components, such as a stream
// subject, delete one of them, put the other, then put the first back.
//
// Component writes and watcher events on this Manager wait for each other from
// the check to the in-memory apply. A second Manager on the same bucket, or a
// program that writes to the bucket directly, does not take part: two such
// writers can still store components that conflict, and the next Start fails.
//
// The component stays stored until DeleteComponentFromKV, or until a Start with
// a newer file that does not have it. To keep it, add it to the file before
// raising the file's version.
func (cm *Manager) PutComponentToKV(ctx context.Context, name string, compConfig types.ComponentConfig) error {
	key, err := sectionKey("components", name)
	if err != nil {
		return err
	}
	kvStore, err := cm.store()
	if err != nil {
		return err
	}
	data, err := json.Marshal(compConfig)
	if err != nil {
		return fmt.Errorf("marshal component %s: %w", name, err)
	}
	cm.revMu.Lock()
	defer cm.revMu.Unlock()
	if err := cm.checkComponent(key, data); err != nil {
		return fmt.Errorf("component %s refused, nothing stored: %w", name, err)
	}
	rev, err := kvStore.Put(ctx, key, data)
	if err != nil {
		return fmt.Errorf("put component %s to KV: %w", name, err)
	}
	// Apply the next-boot desired state synchronously; the watcher can skip its
	// redundant reapply while the current runtime remains unchanged. A newer
	// revision of the key the watcher already applied is kept.
	if _, err := cm.applyRevisionLocked(key, data, rev); err != nil {
		return fmt.Errorf("apply component %s in memory: %w", name, err)
	}
	cm.logger.Debug("Put component to KV", "component", name, "key", key, "revision", rev)
	return nil
}

// checkComponent validates the desired configuration as it would be with value
// applied at key, a components key, and changes nothing.
func (cm *Manager) checkComponent(key string, value []byte) error {
	draft := cm.config.Get()
	var ignoredURLs bool // set only for the nats key
	if err := applyConfigKey(draft, key, value, &ignoredURLs); err != nil {
		return err
	}
	if err := draft.Validate(); err != nil {
		return fmt.Errorf("config validation failed: %w", err)
	}
	return nil
}

// kvWrite is one key and value a push writes.
type kvWrite struct {
	key   string
	value []byte
}

// checkPushable refuses a configuration a push could not write whole: a
// service or component name that is not one KV key token, or a value that
// cannot be encoded. Start runs it before it acquires the bucket.
func checkPushable(cfg *Config) error {
	_, err := encodePush(cfg)
	return err
}

// nameByKey re-keys cfg's services and components by the name their key holds,
// each space written as '_' (sectionKey): the name a later boot reads back from
// the bucket and the watcher and component writes apply. checkPushable has
// already refused two names that map to one key. It returns errNoConfigChange
// when no name changes.
func nameByKey(cfg *Config) error {
	changed := false
	for name, svc := range cfg.Services {
		if mapped := sanitizeNATSKey(name); mapped != name {
			delete(cfg.Services, name)
			cfg.Services[mapped] = svc
			changed = true
		}
	}
	for name, comp := range cfg.Components {
		if mapped := sanitizeNATSKey(name); mapped != name {
			delete(cfg.Components, name)
			cfg.Components[mapped] = comp
			changed = true
		}
	}
	if !changed {
		return errNoConfigChange
	}
	return nil
}

// encodePush encodes every value a push of cfg writes, in write order, with
// version last: a push interrupted after its first write leaves the bucket's
// old version, or none, so the next boot's newer file pushes again instead of
// selecting a partial set.
func encodePush(cfg *Config) ([]kvWrite, error) {
	var writes []kvWrite
	// named maps each key to the name that claimed it: two names that map to one
	// key would overwrite each other in the bucket.
	named := make(map[string]string)
	claim := func(key, name string) error {
		if other, ok := named[key]; ok {
			return fmt.Errorf("names %q and %q both map to key %q after mapping spaces to '_'", other, name, key)
		}
		named[key] = name
		return nil
	}

	// Services
	for name, svcConfig := range cfg.Services {
		key, err := sectionKey("services", name)
		if err != nil {
			return nil, err
		}
		if err := claim(key, name); err != nil {
			return nil, err
		}
		// Marshal the entire ServiceConfig structure
		data, err := json.Marshal(svcConfig)
		if err != nil {
			return nil, fmt.Errorf("marshal service %s: %w", name, err)
		}
		writes = append(writes, kvWrite{key, data})
	}

	// Components
	for name, compConfig := range cfg.Components {
		key, err := sectionKey("components", name)
		if err != nil {
			return nil, err
		}
		if err := claim(key, name); err != nil {
			return nil, err
		}
		data, err := json.Marshal(compConfig)
		if err != nil {
			return nil, fmt.Errorf("marshal component %s: %w", name, err)
		}
		writes = append(writes, kvWrite{key, data})
	}

	// Platform, NATS and the model registry, each skipped when it encodes as {}.
	addSection := func(key string, value any) error {
		data, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("marshal %s: %w", key, err)
		}
		if len(data) > 2 { // > 2 to skip empty {}
			writes = append(writes, kvWrite{key, data})
		}
		return nil
	}
	if err := addSection("platform", cfg.Platform); err != nil {
		return nil, err
	}
	// A server URL can hold a credential, and other programs read the bucket.
	stored := cfg.NATS
	stored.URLs = nil
	if err := addSection("nats", stored); err != nil {
		return nil, err
	}
	if cfg.ModelRegistry != nil {
		if err := addSection("model_registry", cfg.ModelRegistry); err != nil {
			return nil, err
		}
	}

	// Version last.
	if cfg.Version != "" {
		data, err := json.Marshal(cfg.Version)
		if err != nil {
			return nil, fmt.Errorf("marshal version: %w", err)
		}
		writes = append(writes, kvWrite{"version", data})
	}
	return writes, nil
}

// pushToKV writes the current configuration to the bucket over an explicit
// handle, so Start can push while the handles are still private. It encodes
// every value before its first write.
//
// stored are the keys the bucket held and storedVersion its version. The push
// deletes those of them that the next boot would read and that it did not write,
// after its other writes and before version: cut short before it writes version,
// it leaves the old one, and the next boot with the same file repeats it.
func (cm *Manager) pushToKV(ctx context.Context, kvStore *natsclient.KVStore, stored []string, storedVersion string) error {
	cfg := cm.config.Get()
	if cfg.Version == "" {
		cm.logger.Warn("Config version is empty, not pushing it to KV")
	}
	writes, err := encodePush(cfg)
	if err != nil {
		return err
	}
	for _, write := range writes {
		// A configuration with no version is pushed on a first boot only, which has
		// nothing to delete.
		if write.key == "version" {
			if err := cm.deleteStale(ctx, kvStore, staleKeys(stored, writes), cfg.Version, storedVersion); err != nil {
				return err
			}
		}
		rev, err := kvStore.Put(ctx, write.key, write.value)
		if err != nil {
			return fmt.Errorf("push %s: %w", write.key, err)
		}
		cm.recordRevision(write.key, rev)
	}

	// After bulk push, notify durable desired-state observers.
	// Individual KV watcher notifications may be dropped when the subscriber
	// channel (buffer=1) is full during rapid successive puts.
	cm.notifySubscribers("components.*")

	return nil
}

// staleKeys returns the stored keys a boot applies that writes does not hold. Any
// other key, such as a key family's, belongs to whoever wrote it.
func staleKeys(stored []string, writes []kvWrite) []string {
	written := make(map[string]bool, len(writes))
	for _, write := range writes {
		written[write.key] = true
	}
	var stale []string
	for _, key := range stored {
		section, name, _ := strings.Cut(key, ".")
		entry := (section == "services" || section == "components") && name != "" && !strings.Contains(name, ".")
		if (entry || key == "model_registry") && !written[key] {
			stale = append(stale, key)
		}
	}
	return stale
}

// deleteStale deletes keys, after one warning that names them all. It logs no
// value: one can hold a secret.
func (cm *Manager) deleteStale(ctx context.Context, kvStore *natsclient.KVStore, keys []string, fileVersion, storedVersion string) error {
	if len(keys) == 0 {
		return nil
	}
	cm.logger.Warn("Removing the stored entries the newer configuration file does not have",
		"keys", keys,
		"bucket", cm.bucketName,
		"file_version", fileVersion,
		"kv_version", storedVersion,
		"hint", "to keep an entry, add it to the file and raise the file's version")
	for _, key := range keys {
		if err := kvStore.Delete(ctx, key); err != nil {
			return fmt.Errorf("remove %s, which the file does not have: %w", key, err)
		}
	}
	return nil
}

// notifySubscribers sends a synthetic update to all subscribers matching the
// given path. This is used after bulk operations such as pushToKV to preserve
// desired-state observation when individual per-key notifications were dropped.
func (cm *Manager) notifySubscribers(path string) {
	u := update{
		Path:   path,
		Config: cm.config,
	}

	cm.mu.RLock()
	defer cm.mu.RUnlock()

	for pattern, channels := range cm.subscribers {
		// Check both directions: the synthetic path may be a wildcard that matches
		// specific subscriber patterns, or subscriber patterns may be wildcards
		// that match the synthetic path.
		if cm.matchesPattern(path, pattern) || cm.matchesPattern(pattern, path) {
			for _, ch := range channels {
				// Drain any stale notification so the latest observation signal is
				// guaranteed to be delivered. This is critical after bulk pushToKV
				// where individual per-key notifications may have filled the buffer.
				select {
				case <-ch:
				default:
				}
				ch <- u
			}
		}
	}
}

// establishPlatformIdentity establishes the deployment's effective platform.id
// from the bucket's identity record, before arbitration, watchers, or writes,
// and answers first-boot detection from the SAME single read (ADR-104).
//
// Three branches, one read:
//
//	record present           adopt it, refusing a foreign org or a file whose
//	                         platform.id is not the record's stem
//	record absent, no other  a genuine first boot: mint the suffix and Create
//	record absent, others    the bucket predates identity minting: refuse,
//	                         minting nothing and creating nothing
//
// It returns the keys of the CONFIGURATION the bucket already holds — every key
// except the identity record. Counting the record would make a boot that has just
// created it look like a subsequent boot: it would skip the initial pushToKV,
// and syncFromKV would then reset the in-memory service map from a bucket that
// holds nothing to repopulate it with.
func (cm *Manager) establishPlatformIdentity(ctx context.Context, kvStore *natsclient.KVStore) ([]string, error) {
	keys, err := kvStore.Keys(ctx)
	if err != nil {
		// Fail closed: a bucket that cannot be read is a bucket that must not
		// be minted into. Guessing "first boot" here would Create a second
		// authority for a deployment that already has one.
		return nil, fmt.Errorf("read config bucket %q to establish platform identity: %w", cm.bucketName, err)
	}

	recordPresent := false
	var configKeys []string
	for _, key := range keys {
		switch key {
		case platformIdentityKVKey:
			recordPresent = true
		default:
			configKeys = append(configKeys, key)
		}
	}

	switch {
	case recordPresent:
		return configKeys, cm.adoptPlatformIdentity(ctx, kvStore)
	case len(configKeys) > 0:
		declared := cm.config.Get().Platform
		return nil, fmt.Errorf(
			"config bucket %q holds %d configuration key(s) (%s) but no %q record, so nothing was minted and nothing was written. "+
				"This package is the bucket's only writer until its first Start succeeds — rules.<pack_id>.* arrive only through the "+
				"key families it serves — so the keys were written some other way: the bucket predates framework-minted "+
				"platform identity (ADR-104), or something wrote it by hand. "+
				"Provision fresh NATS storage for this deployment — ADR-102 decision 7 forbids rewriting a minted "+
				"authority — or, to adopt the pair this configuration declares, pre-create %q as "+
				"{\"org\":%q,\"stem\":%q,\"id\":%q}",
			cm.bucketName, len(configKeys), summarizeKeys(keys), platformIdentityKVKey,
			platformIdentityKVKey, declared.Org, declared.ID, declared.ID,
		)
	default:
		return nil, cm.mintPlatformIdentity(ctx, kvStore)
	}
}

// summarizeKeys renders at most a handful of bucket keys so the refusal above
// says WHICH keys were found. "3 configuration keys" sends an operator to go
// looking; "rules.foo, platform, version" tells them which writer got there
// first, which is the difference between the two causes the message names.
func summarizeKeys(keys []string) string {
	const shown = 5
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	if len(sorted) <= shown {
		return strings.Join(sorted, ", ")
	}
	return strings.Join(sorted[:shown], ", ") + fmt.Sprintf(", and %d more", len(sorted)-shown)
}

// mintPlatformIdentity mints the entropy suffix on a genuine first boot and
// records it once. Create, not Put: two co-processes booting against one bucket
// must converge on ONE authority, and ADR-102 decision 7 forbids the rewrite
// that would repair a split one. The loser of the race adopts the winner's.
func (cm *Manager) mintPlatformIdentity(ctx context.Context, kvStore *natsclient.KVStore) error {
	declared := cm.config.Get().Platform
	if declared.Org == "" || declared.ID == "" {
		// There is no authority to suffix. Config.Validate requires both, so
		// this is an unvalidated configuration reaching Start; minting a
		// half-empty pair would durably record an authority no identity can be
		// composed under.
		return fmt.Errorf(
			"cannot mint platform identity: platform.org=%q platform.id=%q — both are required (ADR-102) and the configuration reaching Start was never validated",
			declared.Org, declared.ID,
		)
	}
	if err := cm.refuseDeclaredMintedIdentifier(ctx, declared.Org, declared.ID); err != nil {
		return err
	}
	suffix, mintErr := mintIdentitySuffix()
	if mintErr != nil {
		return fmt.Errorf("mint platform identity suffix: %w", mintErr)
	}
	record := platformIdentityRecord{Org: declared.Org, Stem: declared.ID, ID: declared.ID + "-" + suffix}

	// Bound the EFFECTIVE value before it becomes durable, against the
	// family-table budget and not the declarable one — the suffix is already on
	// it. Load reserved these seven bytes at the declaration boundary, so a pair
	// that loaded cannot fail here; this is what makes "no record is ever
	// created that a later boot rejects" a local property of this function
	// rather than an argument about a distant check.
	if err := validateAuthorityPair(record.Org, record.ID); err != nil {
		return fmt.Errorf("minted platform identity %q is not a usable authority: %w", record.ID, err)
	}

	data, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("marshal platform identity record: %w", err)
	}
	if _, err := kvStore.Create(ctx, platformIdentityKVKey, data); err != nil {
		if errors.Is(err, natsclient.ErrKVKeyExists) {
			return cm.adoptPlatformIdentity(ctx, kvStore)
		}
		return fmt.Errorf("create platform identity record: %w", err)
	}

	cm.logger.Info("Minted platform identity",
		"org", record.Org, "stem", record.Stem, "platform", record.ID)
	return cm.applyEffectivePlatformID(record.ID)
}

// refuseDeclaredMintedIdentifier keeps ADR-104 decision 5 on the mint branch.
//
// The bucket is named by the declared pair, so a configuration that declares
// an identifier minted from stem s names the empty bucket
// semengine_config_<org>_<s-xxxxxx> and would silently mint a second
// authority there — unrepairable under ADR-102 decision 7. Before minting, it
// reads the identity record of every other bucket in the org's family and
// refuses, telling the operator to declare the stem, when one recorded this org
// and exactly the declared value as its minted identifier. That is a comparison
// against stored values, never a reading of the declared string's shape.
//
// Bounded: one bucket listing and one Get per sibling bucket, under the
// caller's context, with no retries. The prefix is over-inclusive — an org may
// itself contain `_` — which is harmless because the recorded org and id are
// compared, not the bucket name. A sibling that vanishes between the listing
// and its read, or holds no record, is skipped; any other read failure fails
// closed, because guessing "no match" here mints a second authority.
func (cm *Manager) refuseDeclaredMintedIdentifier(ctx context.Context, org, declaredID string) error {
	names, err := cm.natsClient.ListKeyValueBuckets(ctx)
	if err != nil {
		return fmt.Errorf("list configuration buckets before minting platform identity: %w", err)
	}
	prefix := graph.BucketSemEngineConfig + "_" + org + "_"
	for _, name := range names {
		if name == cm.bucketName || !strings.HasPrefix(name, prefix) {
			continue
		}
		record, found, err := cm.readSiblingIdentity(ctx, name)
		if err != nil {
			return err
		}
		if found && record.Org == org && record.ID == declaredID {
			return fmt.Errorf(
				"config bucket %q records platform identity %q, minted from stem %q, and this configuration declares the minted identifier: "+
					"declare the stem %q, not the minted identifier %q — the framework composes the effective value and records it there",
				name, record.ID, record.Stem, record.Stem, record.ID,
			)
		}
	}
	return nil
}

// readSiblingIdentity reads one other bucket's identity record, reporting
// found=false when the bucket or the record is gone.
func (cm *Manager) readSiblingIdentity(ctx context.Context, bucket string) (platformIdentityRecord, bool, error) {
	var record platformIdentityRecord
	// The catalog's reader seam: must-exist, never creates, never reconciles a
	// bucket this Manager does not own.
	kv, err := kvcatalog.OpenCatalogReader(ctx, cm.natsClient, bucket)
	var classified *errs.ClassifiedError
	if errors.As(err, &classified) && classified.Code == errs.CodeIndexNotReady {
		return record, false, nil
	}
	if err != nil {
		return record, false, fmt.Errorf("open config bucket %q before minting platform identity: %w", bucket, err)
	}
	entry, err := kv.Get(ctx, platformIdentityKVKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return record, false, nil
	}
	if err != nil {
		return record, false, fmt.Errorf("read %q of config bucket %q before minting platform identity: %w",
			platformIdentityKVKey, bucket, err)
	}
	if err := json.Unmarshal(entry.Value(), &record); err != nil {
		return record, false, fmt.Errorf("parse %q of config bucket %q before minting platform identity: %w",
			platformIdentityKVKey, bucket, err)
	}
	return record, true, nil
}

// mintIdentitySuffix returns the six lowercase hex bytes of the entropy suffix.
func mintIdentitySuffix() (string, error) {
	raw := make([]byte, mintedSuffixBytes/2)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("read entropy: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

// adoptPlatformIdentity takes the recorded identifier as this process's
// effective platform.id. The comparison is its own: it reads only the identity
// record, never the KV `platform` config key.
func (cm *Manager) adoptPlatformIdentity(ctx context.Context, kvStore *natsclient.KVStore) error {
	entry, err := kvStore.Get(ctx, platformIdentityKVKey)
	if err != nil {
		return fmt.Errorf("read platform identity record %q: %w", platformIdentityKVKey, err)
	}
	var record platformIdentityRecord
	if err := json.Unmarshal(entry.Value, &record); err != nil {
		return fmt.Errorf("parse platform identity record %q: %w", platformIdentityKVKey, err)
	}
	if record.Org == "" || record.Stem == "" || record.ID == "" {
		return fmt.Errorf(
			"platform identity record %q is incomplete (org=%q stem=%q id=%q): every field is required; provision fresh NATS storage",
			platformIdentityKVKey, record.Org, record.Stem, record.ID,
		)
	}

	declared := cm.config.Get().Platform
	if record.Org != declared.Org || declared.ID != record.Stem {
		// Configuration declares the STEM — one kind of value, so the load
		// boundary's seven-byte reserve is never applied to something that
		// already carries the suffix. The full identifier is not a declarable
		// value: at the legal boundary a 163-byte stem mints to a 170-byte
		// identifier, which load would refuse before this code ever ran.
		//
		// When the file happens to hold exactly the identifier this bucket
		// recorded, say so. That is a comparison against a STORED value, not
		// grammar detection — ADR-104 forbids deciding "already minted" by
		// inspecting the shape of a string, and this decides nothing from the
		// shape.
		if record.Org == declared.Org && declared.ID == record.ID {
			return fmt.Errorf(
				"config bucket %q records platform identity %q, minted from stem %q, and this configuration declares the minted identifier: "+
					"declare the stem %q, not the minted identifier %q — the framework composes the effective value and records it here",
				cm.bucketName, record.ID, record.Stem, record.Stem, record.ID,
			)
		}
		// The bucket is named by the declared pair, so a record for another
		// pair is reachable only through an alias — `_` is legal inside both
		// parts — or a hand-written record. It is refused here; naming does not
		// prevent it.
		return fmt.Errorf(
			"config bucket platform identity mismatch: "+
				"this configuration declares org=%q platform.id=%q, but config bucket %q records org=%q stem=%q id=%q. "+
				"The bucket is named from the declared pair, so this happens only when two pairs alias to one name "+
				"(`_` is legal inside both parts: org \"a_b\" with platform.id \"c\" and org \"a\" with platform.id \"b_c\" "+
				"share a bucket) or when the record was written by hand. Declare a pair that does not alias, or provision "+
				"fresh NATS storage — ADR-102 decision 7 forbids rewriting a minted authority",
			declared.Org, declared.ID, cm.bucketName, record.Org, record.Stem, record.ID,
		)
	}

	// An adopted identifier is bounded and grammar-checked exactly as an
	// effective configured pair is: the record is operator-writable (it is the
	// knobless opt-out), so it is never trusted further than a configuration
	// value. The declarable reserve does not apply — nothing is minted onto an
	// adopted identifier.
	if err := validateAuthorityPair(record.Org, record.ID); err != nil {
		return fmt.Errorf("recorded platform identity %q/%q is not a usable authority: %w", record.Org, record.ID, err)
	}

	cm.logger.Info("Adopted platform identity",
		"org", record.Org, "stem", record.Stem, "platform", record.ID)
	return cm.applyEffectivePlatformID(record.ID)
}

// applyEffectivePlatformID makes the established identifier the authority every
// identity this process mints is composed under.
//
// Mutate re-validates the WHOLE configuration, which is how the effective pair
// gets bounded — and also means an unrelated defect anywhere in the document
// surfaces at Start, inside this step. That defect leads the error: reading
// "apply effective platform identity: … streams: ordinary stream bounds are not
// declared" as an identity failure costs a reader the real cause, so the
// identity step names itself last.
func (cm *Manager) applyEffectivePlatformID(id string) error {
	if err := cm.config.Mutate(func(current *Config) error {
		current.Platform.ID = id
		return nil
	}); err != nil {
		return fmt.Errorf("%w (found while applying the established platform identity %q; Start validates the whole effective configuration)", err, id)
	}
	return nil
}

// getKVVersion retrieves the version from the KV bucket. A missing version
// compares as 0.0.0, the rule for buckets written before it existed; any other
// read failure is returned.
func (cm *Manager) getKVVersion(ctx context.Context, kvStore *natsclient.KVStore) (string, error) {
	entry, err := kvStore.Get(ctx, "version")
	if errors.Is(err, natsclient.ErrKVKeyNotFound) {
		// Version key doesn't exist (old config format)
		return "0.0.0", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the stored version of config bucket %q: %w", cm.bucketName, err)
	}

	// Parse version string from value
	var version string
	if err := json.Unmarshal(entry.Value, &version); err != nil {
		cm.logger.Warn("Failed to parse version from KV, treating as 0.0.0", "error", err)
		return "0.0.0", nil
	}

	return version, nil
}

// syncFromKV loads all configuration from KV and applies it. Version
// arbitration selected the bucket, so its services.* and components.* entries
// replace the file's. Any entry that cannot be read or decoded fails Start,
// naming its key.
func (cm *Manager) syncFromKV(ctx context.Context, kvStore *natsclient.KVStore) error {
	// List all keys
	keys, err := kvStore.Keys(ctx)
	if err != nil {
		return fmt.Errorf("list the keys of config bucket %q: %w", cm.bucketName, err)
	}

	// Read every entry before changing anything.
	var entries []kvWrite
	for _, key := range keys {
		// Skip property-level keys (3+ parts)
		if strings.Count(key, ".") > 1 {
			cm.logger.Debug("Skipping property-level key during sync", "key", key)
			continue
		}
		// applyConfigKey ignores such a key. Its writer may have meant the section.
		if section, _, named := strings.Cut(key, "."); named && (section == "nats" || section == "model_registry") {
			cm.logger.Warn("Ignoring a stored key: only the exact section key is applied; move the settings there or delete it",
				"key", key, "section", section, "bucket", cm.bucketName)
		}
		entry, err := kvStore.Get(ctx, key)
		if err != nil {
			return fmt.Errorf("read %q of config bucket %q: %w", key, cm.bucketName, err)
		}
		entries = append(entries, kvWrite{key, entry.Value})
	}

	// Apply them in one mutation, so a Start that fails here leaves GetConfig as
	// it was. Services and components are whole-entry desired next-boot state, so
	// the bucket's services.* and components.* keys replace the file maps instead
	// of overlaying them. Other top-level sections overlay the file's.
	// Mutate then validates the result, so a value that decodes can still fail here.
	repairable, ignoredURLs := true, false
	err = cm.config.Mutate(func(current *Config) error {
		current.Services = make(types.ServiceConfigs)
		current.Components = make(ComponentConfigs)
		for _, entry := range entries {
			err := applyConfigKey(current, entry.key, entry.value, &ignoredURLs)
			if err == nil || errors.Is(err, errNoConfigChange) {
				continue
			}
			// These two name no entry, so neither repair below helps.
			repairable = entry.key != "services" && entry.key != "components"
			return fmt.Errorf("apply stored %q: %w", entry.key, err)
		}
		return nil
	})
	if ignoredURLs {
		cm.warnIgnoredURLs()
	}
	if err != nil {
		err = fmt.Errorf("config bucket %q: %w", cm.bucketName, err)
		if !repairable {
			return err
		}
		return fmt.Errorf("%w; correct the stored value or, if both versions are semantic versions, "+
			"set the file's \"version\" higher than the bucket's: that replaces the stored settings with the file's "+
			"and removes the stored services, components and model registry the file does not have", err)
	}

	cm.logger.Info("Synced configuration from KV", "keys", len(keys))
	return nil
}

// checkedValue refuses a value stored under the bucket key nats, model_registry,
// services.<name> or components.<name> that sets a key configuration loading refuses in that
// section of a document, with loading's error. It returns the value it checked,
// re-encoded, and the caller applies that one: decoding the stored bytes into the
// settings would merge a section written twice, and so apply a key of the first
// one, which the check never saw.
func checkedValue(key string, value []byte) ([]byte, error) {
	var single json.RawMessage
	if err := decodeConfigValue(value, &single); err != nil {
		return nil, fmt.Errorf("parse %s config: %w", key, err)
	}
	// As in loading, each number stays as written: a float64 would round a large
	// integer, and would fail on 1e400 before the check could name its key.
	dec := json.NewDecoder(bytes.NewReader(single))
	dec.UseNumber()
	var stored any
	if err := dec.Decode(&stored); err != nil {
		return nil, fmt.Errorf("parse %s config: %w", key, err)
	}
	section, name, named := strings.Cut(key, ".")
	document := map[string]any{section: stored}
	if named {
		document[section] = map[string]any{name: stored}
	}
	if err := rejectKeys(document); err != nil {
		return nil, err
	}
	return json.Marshal(stored)
}
