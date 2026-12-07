// Package graphindexspatial is graph-index-spatial: an index of where entities are, kept in
// memory and rebuilt from ENTITY_STATES on every start, that answers two query verbs, the
// entities inside a box (graph.spatial.query.bounds) and inside a GeoJSON polygon
// (graph.spatial.query.polygon).
//
// It follows ENTITY_STATES through graph/follower, publishes its readiness under the key
// graph-index-spatial, the responder its verbs name, and answers only once its initial build has
// caught up. An entity is placed from the vocabulary's geo.location.latitude, longitude and
// altitude predicates; a moved entity leaves its old position and a deleted one leaves the index.
// A reply says what it left out: truncated when the limit cut it, the envelope's damaged_entities
// for stored values that do not decode, and unusable_locations for entities whose location cannot
// be used. README.md states the location contract and the request limits.
package graphindexspatial
