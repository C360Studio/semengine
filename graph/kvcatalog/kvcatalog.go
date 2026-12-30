// Package kvcatalog holds the framework KV bucket catalog: the ONE literal
// table of every KV bucket whose write-ownership or retention the framework
// guarantees. Around the table it offers:
//
//   - KVCatalog, a copy of the whole table, and SpecFor and OwnerOf, lookups
//     by bucket name;
//   - EnsureCatalogBucket, which a bucket's owner calls to acquire it, and
//     OpenCatalogReader, which readers call;
//   - EnsureCatalogRetentionClean, the pre-start retention backstop;
//   - CheckGenericWrite, the write guard a generic KV writer (the rule
//     engine's update_kv) calls before it writes a bucket.
//
// The BucketSpec type and the Ensure/Open acquisition seam live in
// natsclient/kvspec.go and name no bucket. The bucket names are the graph
// package's Bucket* constants; this package holds the descriptors and the NATS
// edge, so the graph root imports no transport.
//
// Boundary rule (so the catalog cannot grow by accretion): a bucket belongs
// here ONLY if the framework guarantees its write-ownership or retention.
// Application/product buckets (AGENT_LOOPS, personas, governance
// stores, workflow-type Lifecycle buckets, research-graph state, ...) are
// outside it by rule and keep plain CreateKeyValueBucket.
//
// Every check the framework enforces is a DERIVED view of this table:
// CheckGenericWrite reads Write == WriteOwnerOnly; the pre-start legacy-drift backstop
// (EnsureCatalogRetentionClean) filters Retention.Kind == RetentionNoLifecycle.
// There is no parallel hand-maintained list to forget a member from. That no
// other non-test file names a catalog bucket in a string literal is enforced
// by review only.
//
// Owner enforcement is call-site selection: owners call
// natsclient.EnsureFrameworkBucket with their descriptor, readers call
// natsclient.OpenFrameworkBucket. The framework does not verify caller
// identity at runtime; that boundary is review-enforced, deliberately.
package kvcatalog

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/nats-io/nats.go/jetstream"
)

// KVCatalog returns every framework bucket descriptor. It is framework API for
// products (graph/README.md). The slice is a copy: a caller's edit changes
// neither the table SpecFor resolves from nor another caller's list.
func KVCatalog() []natsclient.BucketSpec {
	return slices.Clone(catalog)
}

// catalog is the descriptor table, built once. A BucketSpec holds no slice, map
// or pointer, so a row SpecFor returns by value cannot alias it.
var catalog = func() []natsclient.BucketSpec {
	noLifecycle := natsclient.RetentionPolicy{Kind: natsclient.RetentionNoLifecycle}
	owned := func(name, owner, description string, class natsclient.BucketClass) natsclient.BucketSpec {
		return natsclient.BucketSpec{
			Name:        name,
			Owner:       owner,
			Description: description,
			Class:       class,
			Retention:   noLifecycle,
			Write:       natsclient.WriteOwnerOnly,
			Posture:     natsclient.PostureOwnerCreates,
			History:     1,
			Replicas:    1,
		}
	}
	derived := func(name, owner, description string) natsclient.BucketSpec {
		return owned(name, owner, description, natsclient.ClassDerived)
	}

	entityStates := owned(graph.BucketEntityStates, "graph-ingest",
		"Entity state storage for graph-ingest", natsclient.ClassAuthoritative)
	// By owner decision, History 1 bounds per-revision storage on the
	// authoritative, all-entity hot bucket. Lifecycle operator history is a fixed
	// occurrence-record window carried in each participant's current value; it
	// does not consume KV revision history. A bucket another path created with a
	// different History is reconciled to 1 at acquisition, and the seam WARNs
	// naming both values.
	entityStates.History = 1

	// Several components write GRAPH_STATUS by design, so none declares it as an output.
	graphStatus := owned(graph.BucketGraphStatus,
		"graph-ingest/graph-index/graph-embedding/graph-clustering/graph-lexical/rule (readiness producers)",
		"ADR-083 readiness envelopes, one key per producer (operational component status, not graph data)",
		natsclient.ClassOperational)
	// Readiness replay depth: enough replay for a late-binding consumer to see
	// recent envelopes.
	graphStatus.History = 3

	storageReport := owned(graph.BucketStorageReport, "storage inventory collector",
		"Account storage report, one key per inventoried resource (capacity, growth, pressure)",
		natsclient.ClassOperational)
	// History 10, and the depth is a CONTRACT rather than a log preference: the
	// per-key history IS the growth series. The rate is Δbytes over Δt across
	// successive published observations, and this is where those observations
	// live — restart-surviving by construction, with no separate sample store.
	//
	// Why 10 and not the bare floor of 2
	// (storagereport.StorageReportGrowthObservations, cross-pinned by a test in
	// this package): depth 2 covers only the benign restart. It does NOT cover
	// the cases the projection matters most in. A crash loop or
	// deploy loop restarting faster than every 5 s (the shortest interval a
	// growth rate is measured over) publishes rows too close together to
	// measure against, and several
	// processes polling account-wide interleave the same way; the derivation
	// then has to reach back PAST those rows for an observation separated by a
	// usable interval. At depth 1 or 2 there is nothing to reach back to and
	// every rate in the account reports unknown for as long as the loop lasts.
	// Ten rows also give an operator a recent trend to eyeball
	// (`nats kv history`).
	//
	// The cost is bounded and self-referential: this bucket appears in the
	// inventory it publishes, so the depth is also what keeps the observer from
	// becoming the growth problem it exists to detect — ten small rows per
	// account resource, and no retention needed to hold that line.
	storageReport.History = 10

	// The runtime configuration bucket family is in the catalog for its
	// RETENTION guarantee — under ADR-104 each member is the home of the
	// create-once platform identity record, and an evicted identity is reminted
	// as a second authority ADR-102 decision 7 forbids ever reconciling — and it
	// is OWNER-ONLY for the same reason one level up.
	//
	// The row is a NAME FAMILY (see SpecFor): each deployment's bucket is
	// "semengine_config_<org>_<stem>", and SpecFor resolves every member to this
	// descriptor carrying the member's concrete name.
	//
	// Owner-only is not about who may write the bucket: config.Manager acquires
	// it and consults no policy. The rule engine, once in SemEngine, writes
	// rules.<pack_id>.* through the key families config.Manager serves and consults this
	// policy at load validation, update_kv and writer acquisition. It is about
	// who may NOT. A generic update_kv into
	// platform_identity plain-Puts over the create-once record: a forged id
	// whose org and stem match is ADOPTED on the next boot, because adoption
	// validates grammar and byte budget and nothing else, so a rule pack could
	// move the authority every entity is minted under; a forged id that does
	// not match bricks the boot permanently. Owner-only closes that through the
	// guard predicate that already exists.
	//
	// Its retention kind is STRICT no-lifecycle: verify and refuse, never
	// reconcile. Stripping a TTL here would be silent repair of a bucket whose
	// identity may ALREADY have expired, which is the remint ADR-104 exists to
	// prevent. History 5 keeps five versions of each configuration key.
	semengineConfig := natsclient.BucketSpec{
		Name:        graph.BucketSemEngineConfig,
		Owner:       "config.Manager (configuration keys, and rules.<pack_id>.* through the key family it serves each processor/rule.ConfigManager)",
		Description: "SemEngine runtime configuration",
		Class:       natsclient.ClassOperational,
		Retention:   natsclient.RetentionPolicy{Kind: natsclient.RetentionNoLifecycleStrict},
		Write:       natsclient.WriteOwnerOnly,
		Posture:     natsclient.PostureOwnerCreates,
		History:     5,
		Replicas:    1,
	}

	return []natsclient.BucketSpec{
		// Authoritative domain state + graph-ingest's operational tiers.
		entityStates,
		owned(graph.BucketGraphIngestAppliedSeq, "graph-ingest",
			"graph-ingest redelivery guard: (entityID/streamName) -> stream generation and last-applied sequence (SemStreams ADR-072)",
			natsclient.ClassOperational),

		// graph-index's four relationship and lookup indexes, its name lookup, and its record of
		// the rows it wrote for each entity; graph-index declares each as an output itself.
		derived(graph.BucketOutgoingIndex, "graph-index", "Graph index bucket: outgoing relationships"),
		derived(graph.BucketIncomingIndex, "graph-index", "Graph index bucket: incoming relationships"),
		derived(graph.BucketAliasIndex, "graph-index", "Graph index bucket: alias lookup"),
		derived(graph.BucketPredicateIndex, "graph-index", "Graph index bucket: predicate lookup"),
		derived(graph.BucketNameIndex, "graph-index",
			"Name/title → entities index for deterministic name lookup"),
		derived(graph.BucketGraphIndexRecords, "graph-index",
			"Per-entity record of the index rows graph-index wrote for the entity"),

		// The spatial and temporal indexes keep no bucket: they are held in memory.

		// Semantic tier.
		derived(graph.BucketEmbeddingIndex, "graph-embedding", "Entity embedding index"),
		derived(graph.BucketEmbeddingDedup, "graph-embedding", "Entity embedding deduplication"),
		derived(graph.BucketCommunityIndex, "graph-clustering", "Community detection index"),
		derived(graph.BucketCommunitySummaries, "graph-clustering",
			"LLM community summaries (content-addressed by membership hash, SemStreams ADR-087)"),

		// Framework operational plane.
		graphStatus,
		storageReport,
		semengineConfig,

		// The rule processor's state: one record per rule pack, rule and key. Owner-only, so no
		// rule's update_kv can rewrite a cap or a cooldown; no lifecycle, so a restart keeps
		// every record. A record is read and saved whole, so one version is kept. Every rule
		// processor writes it by design, so none declares it as an output.
		owned(graph.BucketRuleState, "rule processor",
			"Rule state: each rule's match and firing state per rule pack, rule and key",
			natsclient.ClassOperational),
	}
}()

// SpecFor resolves a bucket name to its catalog descriptor. The second return
// is false for a name outside the catalog, which callers turn into a boot
// failure for a configuration-supplied bucket name that resolves to nothing (an operator
// typo may not silently create a stray unguarded bucket). A member of a name
// family resolves to its family's row with Name set to the member's name, so
// acquisition creates the member and every owner-only guard refuses it.
//
// The runtime configuration row is the one family: its Name is a PREFIX, and
// every "<Name>_<suffix>" with a nonempty suffix is a member, named per
// deployment by config.BucketName. The bare prefix is not a member.
func SpecFor(name string) (natsclient.BucketSpec, bool) {
	for _, spec := range catalog {
		if spec.Name == graph.BucketSemEngineConfig {
			if suffix, ok := strings.CutPrefix(name, spec.Name+"_"); ok && suffix != "" {
				spec.Name = name
				return spec, true
			}
			continue
		}
		if spec.Name == name {
			return spec, true
		}
	}
	return natsclient.BucketSpec{}, false
}

// OwnerOf returns the catalog Owner string for a bucket ("" when the bucket is
// not in the catalog), for rejection messages that should tell the operator
// who legitimately writes it.
func OwnerOf(bucket string) string {
	spec, ok := SpecFor(bucket)
	if !ok {
		return ""
	}
	return spec.Owner
}

// EnsureCatalogBucket resolves a catalog bucket by name and acquires it
// through the OWNER seam (natsclient.EnsureFrameworkBucket): create-or-open,
// reconcile to the declared policy, verify, or fail the caller's Start closed.
// Only a bucket's declared owner calls this; readers use OpenCatalogReader.
// A name outside the catalog is an invalid-config error naming it.
func EnsureCatalogBucket(ctx context.Context, client *natsclient.Client, name string) (jetstream.KeyValue, error) {
	spec, err := resolve(name, "EnsureCatalogBucket")
	if err != nil {
		return nil, err
	}
	return natsclient.EnsureFrameworkBucket(ctx, client, spec)
}

// resolve is SpecFor for the acquisition seams: a name outside the catalog is
// an invalid-config error naming it and the calling operation.
func resolve(name, operation string) (natsclient.BucketSpec, error) {
	spec, ok := SpecFor(name)
	if !ok {
		return natsclient.BucketSpec{}, errs.WrapInvalid(
			fmt.Errorf("bucket %q is not in the framework KV catalog", name),
			"kvcatalog", operation, "resolve framework bucket")
	}
	return spec, nil
}

// CatalogReader is the read-only capability returned by OpenCatalogReader.
// Its method set is the exact union consumed by current framework catalog
// readers. The underlying write-capable JetStream handle is never exposed.
// It has no Keys: list a catalog bucket with natsclient.FilteredKeys(ctx,
// reader, ">"), which fails a listing cut short instead of returning the keys
// so far.
type CatalogReader interface {
	Get(ctx context.Context, key string) (jetstream.KeyValueEntry, error)
	Watch(ctx context.Context, keys string, opts ...jetstream.WatchOpt) (jetstream.KeyWatcher, error)
	WatchAll(ctx context.Context, opts ...jetstream.WatchOpt) (jetstream.KeyWatcher, error)
	WatchFiltered(ctx context.Context, keys []string, opts ...jetstream.WatchOpt) (jetstream.KeyWatcher, error)
	Status(ctx context.Context) (jetstream.KeyValueStatus, error)
}

// listingChecker is what natsclient.FilteredKeys asks a bucket opened through a natsclient.Client, to
// find the keys its watcher left out. It writes no entry.
type listingChecker interface {
	KeysMissedByWatch(ctx context.Context, filter string, delivered []string, last uint64) (missed []string, until uint64, err error)
}

// catalogReader is deliberately private and delegates only CatalogReader's
// read/watch/status methods and the listing check. Its dynamic type cannot
// satisfy jetstream.KeyValue or any mutation-only interface.
type catalogReader struct {
	CatalogReader
	listingChecker
}

// OpenCatalogReader resolves a catalog bucket by name and binds it must-exist
// through the READER seam (natsclient.OpenFrameworkBucket): it NEVER creates
// and never reconciles; an absent bucket yields a classified not-ready error
// naming the catalog owner. A name outside the catalog is an invalid-config
// error naming it.
func OpenCatalogReader(ctx context.Context, client *natsclient.Client, name string) (CatalogReader, error) {
	spec, err := resolve(name, "OpenCatalogReader")
	if err != nil {
		return nil, err
	}
	bucket, err := natsclient.OpenFrameworkBucket(ctx, client, spec)
	if err != nil {
		return nil, err
	}
	checker, ok := bucket.(listingChecker)
	if !ok {
		return nil, errs.WrapFatal(fmt.Errorf("bucket %q was opened without its listing check", name),
			"kvcatalog", "OpenCatalogReader", "open catalog reader")
	}
	return &catalogReader{CatalogReader: bucket, listingChecker: checker}, nil
}

// CheckGenericWrite refuses a write by a generic KV writer, such as the rule
// engine's update_kv, into a bucket whose catalog row declares owner-only
// writes. It returns nil for any other bucket, and otherwise an error
// classified invalid naming the bucket, its owner and where its writes belong.
// A member of the configuration family is refused as the family is.
//
// The remedy is derived from the descriptor's class rather than a hand list, so
// a new catalog row gets the right one without anybody remembering to add it.
// Telling an operator to use the graph mutation APIs for a bucket holding
// operational configuration would name a remedy no graph API can satisfy.
func CheckGenericWrite(bucket string) error {
	spec, ok := SpecFor(bucket)
	if !ok || spec.Write != natsclient.WriteOwnerOnly {
		return nil
	}
	remedy := fmt.Sprintf("its writes belong to %s", spec.Owner)
	switch spec.Class {
	case natsclient.ClassAuthoritative, natsclient.ClassDerived:
		remedy = "use the graph mutation APIs"
	case natsclient.ClassOperational, natsclient.ClassDiagnostic:
		// The owner string names the API boundary directly.
	}
	return errs.Classified(errs.ErrorInvalid,
		fmt.Errorf("framework-owned bucket %q (owned by %s); %s", bucket, spec.Owner, remedy))
}
