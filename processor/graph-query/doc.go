// Package graphquery provides graph-query, the component that answers the graph.query.* verbs
// declared for it in graph.QueryVerbs. It is a thin layer over graph-ingest and graph-index: they
// hold the answers, with graph-lexical's word index. It writes nothing; its one piece of state is a
// read-only view of the COMMUNITY_INDEX bucket, which localSearch and the text search of globalSearch read.
//
// The table in graph decides what it serves. Start subscribes a handler to each verb the table
// declares for graph-query and fails if one has no handler.
//
// entity, batch, prefix and prefixIDs forward to graph-ingest's verbs of the same name, byName to graph-index's.
// A forward passes the request and reply bytes unchanged, and returns a refusal with its class, code
// and detail. A request that gets no answer is refused transient with code internal, naming the
// subject: nothing responding, query_timeout_ms passing, the handler's context ending (natsclient's
// handler budget or the client closing), or a lost connection.
//
// entityByAlias asks graph-index's alias verb, then reads the holder from graph-ingest's entity verb,
// or the input as an entity ID when nobody holds it and it is a valid one; other input is not found.
// globalSearch resolves a reference by the same rule.
// relationships asks graph-index's outgoing or incoming verb, as direction says, and turns the rows
// into graph.RelationshipEdge. Both answer in a graph.QueryResponse from graph-query carrying the index
// reply's revision, and return any refusal unchanged.
//
// A reply graph-query builds from index replies (graph-index, graph-lexical, graph-embedding) carries
// damaged_entities, the largest count any of them carried of damaged entities their producer left out,
// and none when every one carried none. Counts are not added, since two reads may count the same
// entity. A forward passes the count on in the bytes it passes unchanged.
//
// pathSearch walks the index's outgoing and incoming verbs breadth first from a start entity and answers
// the entities and edges within max_depth and max_nodes, each once. hierarchyStats and summary read one
// page of entity IDs under a prefix from graph-ingest's prefix verb, so a count covers that page and no
// more: total_entities is the whole group as listed, and truncated, entities_scanned and next_cursor say
// whether the rest is a later page. summary also asks graph-index's predicateList verb unless
// exclude_predicates is set. semantic, similar, spatial and temporal forward to the embedding, spatial
// and temporal verbs. Each has an enable key, false when left out, that says whether the composition
// runs the index behind it: embedding_enabled for semantic and similar, spatial_enabled for spatial,
// temporal_enabled for temporal. Unless its key is true, the verb refuses every request invalid with
// code not_enabled, naming the verb and the key, before anything is sent, and the refusal counts as an
// input, not an error. processor/graph-index-spatial answers spatial's forward and
// processor/graph-index-temporal answers temporal's, with results (each entity_id at its indexed time,
// earliest first), truncated and unusable_times.
//
// localSearch searches one group of entities, the entities that share the first 4, 3 or 2 parts of an ID
// (level 0, 1 or 2). It asks graph-lexical's word search, scoped to the group's ID, passing the query, the
// limit and min_revision unchanged, then reads the hits back with one graph-ingest batch request, so the
// matches keep the word index's order and each entity comes as graph-ingest sent it. The reply's
// indexed_revision is the word search's. The group's record from the view of COMMUNITY_INDEX is attached
// when the view holds one, and record_state says when it does not; a missing record never refuses.
// Start does not wait for the bucket and does not fail when it is missing: one goroutine opens it, runs
// the view, and opens it again every 5 seconds when the bucket is missing or its watch is lost. Stop
// ends the view. semengine_graph_query_search_truncated_total counts localSearch and text search
// answers that were cut short.
//
// globalSearch, and searchGraph, which is the same handler under a second name, answer every
// question with a word search: graph-lexical's search over every entity, passing the
// query, the limit and min_revision unchanged, the hits read back with one graph-ingest batch
// request. The reply's text holds the matches in the word index's order (id, label, score, the
// entity as graph-ingest sent it), the groups at the request's level that hold them, in the order of
// each group's best match, with their match counts and records, and a plain answer. Its
// indexed_revision is the word search's, and a refusal from the word search or the batch verb
// reaches the caller as it arrived, before any hint is read. A group record that cannot be read is
// an answer that says so, one Health error and one Warn. A hit whose stored value is damaged is
// left out, named in the reply's damaged list, and not counted in missing; the search goes on.
//
// What the question asks beyond its words is listed in hints, honoured or not, and no hint refuses
// the question. A one-word question is an entity reference, and is not classified; any longer
// question is classified once by the keyword classifier of graph/query, whose refusal (two places,
// an impossible number) is itself a hint not honoured. A reference, or a path's start, is verified
// through the resolver entityByAlias uses (the alias verb, else a valid entity ID): when it names an
// entity, the entity verb's reply or the walk from it (both directions, depth 3, 100 entities) is
// added beside the text. A reference that names nothing, and any refusal of those reads, leaves the
// hint not honoured with the refusal's code. A time range, an area, an aggregation, a similarity or
// a ranking is never honoured here; each is listed with its reason. The keyword classifier's limits
// stay its own: "from A to B" reads a start at A, and the refusal of a second place can be wrong for
// a hyphenated word such as "real-time".
//
// When embedding_enabled is true, searchGraph sends the word search and graph-embedding's search
// together, each 100 deep, waits for the embedding search at most query_timeout_ms or 4 seconds,
// whichever is less, and merges the two lists: each entity scores the sum of 1 / (60 + place)
// over the lists holding it, and each match carries word_rank and vector_rank. The reply's merge
// says whether vectors were used, honoured with the embedding reply's data in semantic, or not
// honoured with the refusal's code and message, leaving the word list; a failed merge is never
// hidden: it also logs one Warn and adds one to semengine_graph_query_search_merge_failed_total. An
// embedding reply with no results list is broken, not empty. A word index that was not ready leaves text null; if the embedding search fails too, the
// index_not_ready refusal is returned. globalSearch never asks graph-embedding.
//
// mergedSearch takes the word search's request (query, limit, scope, min_revision) and answers the
// ranked entity IDs of searchGraph's merge, each with its score and, when it came from the
// embedding list, its place there as vector_rank; it reads no entity. It asks graph-lexical, and
// graph-embedding too when embedding_enabled is true, both scoped by the request's scope, and
// waits for the embedding search at most query_timeout_ms or 4 seconds, whichever is less. A
// failed embedding search leaves the word list, with merge not honoured, one Warn and one count on
// semengine_graph_query_search_merge_failed_total; a word index not ready leaves the embedding
// list alone, and both failing returns the index_not_ready refusal.
//
// An empty configuration is enough. The one thing a configuration may set is query_timeout_ms, the
// deadline on the reply to each downstream request in milliseconds, default 15000 (at most 4 seconds
// for the embedding search of searchGraph and mergedSearch). It does not end a wait to write to a broker that has stopped reading (ADR-112, "Time"). A key the configuration does
// not define is refused at construction, naming the key, and so is any input port other than the
// required graph_queries nats-request port on graph.query.*, the port an empty configuration takes.
//
// The package README.md describes its configuration, ports and health.
package graphquery
