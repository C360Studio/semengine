// Package readiness writes the readiness envelope a producer keeps in the
// GRAPH_STATUS KV bucket, and holds the gate that judges one.
//
// The envelope (graph.IndexStatusResponse) is a producer's own account of its
// progress: whether it has finished its initial build, how far behind it is, and
// whether it is broken. A producer such as graph-ingest writes it to its own key on
// every heartbeat tick through a Publisher, and Gauges exposes the same fields to
// Prometheus. ComputeBacklogStatus fills the envelope for a producer whose progress is
// a message backlog, as graph-ingest's is.
//
// The bucket is information, not a gate (ADR-109 Decision 3). It is for operators and
// for tools that show a producer's state to people or agents. Nothing in SemEngine
// waits on it.
//
// EvaluateReadinessGate answers one Reading with a DeferReason: proceed, or why not.
// Its one reader in SemEngine will be graph-index, which asks it in process about the
// status it has just computed.
//
// A reader in another process gets a producer's key from the bucket itself and builds
// its own Reading. Fusion reads no status (ADR-109 Decision 1): pkg/fusion/fusionnats
// sees readiness as index_not_ready on each reply.
//
// The key names live here, for producers and readers both, so the two cannot drift
// onto different names. The envelope type stays in graph, so a reader of GRAPH_STATUS
// needs no NATS import.
package readiness

import "time"

// The GRAPH_STATUS keys, shared by producers and consumers. The bucket's name is
// graph.BucketGraphStatus.
const (
	// KeyGraphIndex is graph-index's status key (one key per producer).
	KeyGraphIndex = "graph-index"
	// KeyGraphEmbedding is graph-embedding's status key.
	KeyGraphEmbedding = "graph-embedding"
	// KeyGraphClustering is graph-clustering's status key. Its indexed revision counts what
	// the community maintainer holds, not what is published; a community record's own
	// entity_revision says what is published (graph.IndexStatusResponse.IndexedRevision).
	KeyGraphClustering = "graph-clustering"
	// KeyGraphLexical is graph-lexical's status key. Its indexed revision counts what the word
	// index holds: an entity's revision is applied once its text is in the index, its offloaded
	// body included or given up for that revision.
	KeyGraphLexical = "graph-lexical"
	// KeyGraphIndexSpatial is graph-index-spatial's status key, the responder its spatial verbs
	// name (graph.ResponderGraphIndexSpatial). Its indexed revision counts what the in-memory
	// spatial index holds.
	KeyGraphIndexSpatial = "graph-index-spatial"
	// KeyGraphIndexTemporal is graph-index-temporal's status key, the responder its range verb
	// names (graph.ResponderGraphIndexTemporal). Its indexed revision counts what the in-memory
	// time index holds.
	KeyGraphIndexTemporal = "graph-index-temporal"
	// KeyGraphIngest is graph-ingest's status key. Its envelope is a BACKLOG
	// envelope (ComputeBacklogStatus): Lag is in MESSAGES, and the revision
	// fields are absent because graph-ingest consumes multiple streams whose
	// sequence spaces are independent.
	KeyGraphIngest = "graph-ingest"
)

// RuleKey is the status key of the rule pack packID: rule.<packID>. Each pack
// with an entity input publishes its own envelope, so two packs in one
// process never overwrite each other's bootstrap. A pack ID rulepack.ValidateID
// accepts is one KV token, so the key is a valid two-token KV key.
func RuleKey(packID string) string { return "rule." + packID }

// Declaring a key here does NOT make it mandatory. There is deliberately no
// framework-level "all producers" list: which producers run depends on the
// deployment, so a framework-declared mandatory list would break every deployment
// that runs one producer without another. Each CONSUMER declares the keys it
// depends on and folds them client-side.

// DefaultHeartbeat is the producers' status tick: they publish the envelope
// every tick unconditionally, so the write doubles as a liveness heartbeat.
const DefaultHeartbeat = 5 * time.Second
