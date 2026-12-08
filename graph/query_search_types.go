package graph

import (
	"encoding/json"
	"time"
)

// Reply types of the derived-index verbs: graph.embedding.query.search and similar,
// graph.spatial.query.bounds and polygon, and graph.temporal.query.range. graph-query forwards all
// but polygon. Each is the Data of a QueryResponse, and the verb table (QueryVerbs) names which verb
// sends which. processor/graph-embedding answers the embedding verbs, processor/graph-index-spatial
// the spatial ones and processor/graph-index-temporal the range verb. The embedding verbs claim no
// ENTITY_STATES revision and send IndexedRevision 0. TemporalRangeRequest, SpatialBoundsRequest and
// SpatialPolygonRequest are the range, bounds and polygon verbs' requests, which their responders
// decode.

// SimilarityHit is one entity a semantic or similar lookup found.
type SimilarityHit struct {
	EntityID   string  `json:"entity_id"`
	Similarity float64 `json:"similarity"`
}

const (
	// DefaultSimilarityLimit is what a semantic, similar or word search request's limit of 0 means.
	DefaultSimilarityLimit = 10
	// MaxSimilarityLimit is the largest limit a semantic, similar or word search request may send; a
	// larger or negative one is refused, never clamped.
	MaxSimilarityLimit = 100
)

// SemanticRequest is the text search verb's request (graph.embedding.query.search): the entities whose
// embeddings best match Query, at most Limit of them (0 means DefaultSimilarityLimit, else 1 to
// MaxSimilarityLimit). Query is required and not blank. Scope, when not empty, keeps only entities
// whose ID matches one of its dot-delimited prefixes; "" matches every entity. A responder decodes it
// strictly, refusing an unknown key by name. The embedding verbs claim no ENTITY_STATES revision, so
// a min_revision above 0 is refused, never answered.
type SemanticRequest struct {
	Query string   `json:"query"`
	Limit int      `json:"limit"`
	Scope []string `json:"scope,omitempty"`
	MinRevisionField
}

// SimilarRequest is the similar verb's request (graph.embedding.query.similar): the entities whose
// embeddings are most like EntityID's, at most Limit of them, bounded as SemanticRequest's. EntityID
// is a literal entity ID and is never its own hit. A responder decodes it strictly, refusing an
// unknown key by name, and refuses a min_revision above 0 as SemanticRequest's does.
type SimilarRequest struct {
	EntityID string `json:"entity_id"`
	Limit    int    `json:"limit"`
	MinRevisionField
}

// SemanticData is the reply to a text search over the embeddings. EmbedderType is the name the product
// registered the answering embedder under. UnreadableRecords is the number of EMBEDDING_INDEX records the
// responder could not decode, and FailedRecords the number of entities whose latest embedding failed;
// neither entity can be a hit. A 0 in both says no record was left out for either reason; an entity whose
// embedding is still pending is left out too and counted in neither, so the counts never prove completeness.
type SemanticData struct {
	Results           []SimilarityHit `json:"results"`
	EmbedderType      string          `json:"embedder_type,omitempty"`
	UnreadableRecords int             `json:"unreadable_records"`
	FailedRecords     int             `json:"failed_records"`
}

// SimilarData is the reply to a lookup of the entities most like a given one. UnreadableRecords and
// FailedRecords count what SemanticData's do.
type SimilarData struct {
	Results           []SimilarityHit `json:"results"`
	UnreadableRecords int             `json:"unreadable_records"`
	FailedRecords     int             `json:"failed_records"`
}

// SpatialHit is one entity a bounds or polygon lookup found, at its indexed position, so a caller
// gets geometry without reading each entity. Alt is 0 when the entity has no vertical component.
type SpatialHit struct {
	EntityID string  `json:"entity_id"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Alt      float64 `json:"alt,omitempty"`
}

// SpatialData is the reply to a bounds or polygon lookup. Truncated says more entities matched than
// Results holds. UnusableLocations is the number of entities, anywhere, whose location the index
// cannot use, such as a latitude with no longitude or one out of range: their position is unknown,
// so none can be a hit. Truncated false, UnusableLocations 0 and the envelope's DamagedEntities 0
// together say nothing was left out.
type SpatialData struct {
	Results           []SpatialHit `json:"results"`
	Truncated         bool         `json:"truncated"`
	UnusableLocations int          `json:"unusable_locations"`
}

// TemporalHit is one entity a time-range lookup found, at the time the index holds for it, in UTC.
// Results come earliest first, ties by entity ID, and Time shows that order. It is not a paging
// cursor: a next range starting at the last Time repeats the entities at that time, and one starting
// after it skips those the reply left out.
type TemporalHit struct {
	EntityID string    `json:"entity_id"`
	Time     time.Time `json:"time"`
}

// TemporalData is the reply to a time-range lookup. Truncated says more entities matched than Results
// holds. UnusableTimes is the number of entities, whatever the range, the index holds no usable time
// for, such as an observation that is not a time or no time at all: none can be placed in any range,
// so none can be a hit. Truncated false, UnusableTimes 0 and the envelope's DamagedEntities 0
// together say nothing was left out.
type TemporalData struct {
	Results       []TemporalHit `json:"results"`
	Truncated     bool          `json:"truncated"`
	UnusableTimes int           `json:"unusable_times"`
}

// TemporalRangeRequest is the time-range verb's request (graph.temporal.query.range): the entities
// whose indexed time lies in the range from StartTime to EndTime, both included, at most Limit of
// them. The times are RFC 3339 on the wire, under start_time and end_time, never startTime and
// endTime. A responder decodes it strictly, refusing an unknown key by name, and reads min_revision
// as every derived-index verb does.
type TemporalRangeRequest struct {
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
	Limit     int       `json:"limit"`
	MinRevisionField
}

// SpatialBoundsRequest is the bounds verb's request (graph.spatial.query.bounds): the entities inside
// the box from South to North in latitude and West to East in longitude, in degrees, at most Limit of
// them. A responder decodes it strictly, refusing an unknown key by name, and reads min_revision as
// every derived-index verb does. The keyword classifier does not wrap a box across the antimeridian
// (graph/query/classifier.go:455-457, 520-522), so East can exceed 180 and West fall below -180; a
// responder must accept such a box, not refuse it.
type SpatialBoundsRequest struct {
	North float64 `json:"north"`
	South float64 `json:"south"`
	East  float64 `json:"east"`
	West  float64 `json:"west"`
	Limit int     `json:"limit"`
	MinRevisionField
}

// SpatialPolygonRequest is the polygon verb's request (graph.spatial.query.polygon): the entities
// inside Polygon, a GeoJSON Polygon geometry (RFC 7946 §3.1.6) kept as its raw JSON, at most Limit
// of them. A responder decodes it strictly, refusing an unknown key by name, and reads min_revision
// as every derived-index verb does.
type SpatialPolygonRequest struct {
	Polygon json.RawMessage `json:"polygon"`
	Limit   int             `json:"limit"`
	MinRevisionField
}
