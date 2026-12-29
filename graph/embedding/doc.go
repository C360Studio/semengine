// Package embedding turns the text of graph entities into vectors, stores them, and finds the
// nearest ones. It holds no embedder of its own: a product supplies one, so it imports no
// embedding provider. The HTTP client for a provider such as semembed is the separate package
// graph/embedding/httpembedder.
//
// Embedding is two hops. Hop 1 is a component outside this package that writes one pending
// record per entity revision to the EMBEDDING_INDEX bucket (Storage.SavePendingGuarded). Hop 2 is
// the Worker, which turns each pending record into a generated one holding the vector, or a
// failed one holding a reason. The Worker is what this package runs; the hop-1 component is
// processor/graph-embedding, which is not part of this package.
//
// A failed record's reason comes from a closed set, and RetryableReason reports which reasons
// name a fault that may clear on its own. An Embedder has its provider's outages filed under a
// retryable reason by returning a pkg/errs error: errs.ErrRateLimited when the provider asks it
// to slow down, errs.WrapTransient for a failure the provider may recover from. The README lists
// the reasons and the order the Worker reads them in.
//
// # Parts
//
// Embedder is the interface an embedding source implements, for documents (Generate) and for
// search queries (GenerateQuery). The package has no implementation: a product supplies its own,
// such as a client of an embedding service.
//
// Storage reads and writes two NATS KV buckets: EMBEDDING_INDEX, one record per entity, and
// EMBEDDING_DEDUP, one vector per content key so identical text is embedded once. Every
// read-modify-write is a compare-and-set through natsclient.KVStore.UpdateWithRetryRead: the
// decision is made from the bytes and revision it read, and a lost race is retried. Saves are
// ordered by source revision (the ENTITY_STATES revision a record was made from): a save for an
// older revision never replaces a generated record for a newer one. SaveGenerated and SaveFailed
// refuse such a save with ErrSupersededRevision (or ErrRecordGone for an absent record) and write
// nothing; SavePendingGuarded reports it as not saved, with a nil error. None of these is a failure.
//
// When a record's text resolves to nothing, the Worker removes the record only if its key is
// still at the KV revision the Worker read; if newer work has moved the key, nothing is removed
// and the outcome is OutcomeDeleted.
//
// VectorCache keeps the generated vectors in memory on a graphview.View of EMBEDDING_INDEX, and
// FindSimilar ranks them by cosine similarity and counts the records it could not decode, which
// it does not score. Before the view has read the bucket's initial contents, after the watch was
// lost, and after Run returned, FindSimilar returns an error matching graphview.ErrNotReady.
//
// # Running
//
// Worker.Run(ctx) and VectorCache.Run(ctx) each block until ctx ends or their watch is lost, and
// return ctx.Err() or an error saying the watch was lost. The caller owns ctx and ends it to stop
// them. Each refuses a nil context and a second Run while one is running. A lost watch is an
// error to act on, not a normal stop: the caller decides whether to report it or run again.
//
// # Ordering
//
// The Worker reads its watch without waiting for the embedder. It remembers the newest waiting
// record of each entity by its revisions, and hands each to a keyed pool
// (internal/dispatch.KeyedPool) keyed by entity ID, whose lane reads the record again when its
// turn comes. One entity's records are processed one at a time, in the order the watch delivered
// them, from that read through the store write to GeneratedCallback and TerminalCallback. A
// record replaced, removed or already embedded before its turn reports nothing. Different entities run in parallel on the WithWorkers lanes (default 5).
// Callbacks for different entities are unordered. The package promises nothing about the order
// the watch delivers entries in; the revision checks in Storage are what keep an older save from
// replacing a newer generated record.
package embedding
