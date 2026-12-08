// Package graphindextemporal is graph-index-temporal: an index of when entities happened, kept
// in memory and rebuilt from ENTITY_STATES on every start, that answers one query verb, the
// entities whose time lies in a range (graph.temporal.query.range).
//
// It follows ENTITY_STATES through graph/follower, publishes its readiness under the key
// graph-index-temporal, the responder its verb names, and answers only once its initial build has
// caught up. An entity's time is the latest usable value of the vocabulary's
// time.observation.recorded predicate, or its write time (UpdatedAt) when it holds none; a moved
// entity leaves its old time and a deleted one leaves the index. A reply is ordered earliest first,
// ties by entity ID, and says what it left out: truncated when the limit cut it, the envelope's
// damaged_entities for stored values that do not decode, and unusable_times for entities whose
// time cannot be used.
package graphindextemporal
