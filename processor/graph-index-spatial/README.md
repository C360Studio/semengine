# graph-index-spatial

An index of where entities are. It follows `ENTITY_STATES` through `graph/follower`, keeps every located entity's
position in memory, and answers two query verbs: the entities inside a box and the entities inside a GeoJSON polygon.
It needs no external provider, so a tier 0 composition can run it.

The index is rebuilt from `ENTITY_STATES` on every start and writes no bucket. Callers reach spatial data only through
the query verbs below, never by reading an index.

## The location contract

There is one indexed encoding for location. A product puts its own representation into it when it writes the entity;
the component offers no per-product location predicate, so one index never mixes encodings.

The index reads only numbers under the vocabulary's three predicates (`vocabulary/predicates.go`):

| Predicate | Constant | Value |
| --- | --- | --- |
| `geo.location.latitude` | `vocabulary.GeoLocationLatitude` | degrees, -90 to 90 |
| `geo.location.longitude` | `vocabulary.GeoLocationLongitude` | degrees, -180 to 180 |
| `geo.location.altitude` | `vocabulary.GeoLocationAltitude` | metres, optional |

An entity is *located* when it holds exactly one latitude and exactly one longitude, each a finite number in its
range, and at most one altitude, a finite number when present; its altitude is 0 when it has none. An entity holding
none of the three predicates is not located, and nothing counts it. Every other entity has an *unusable location*: a
latitude with no longitude, a value that is a string, not finite or out of range, or two values of one predicate, which
two sources writing one entity can leave. Such an entity is in no answer and is counted in every reply's
`unusable_locations`, because its position is unknown and is never guessed.

A WKT `POINT` string, a GeoJSON geometry stored as a value, or a product predicate such as `cop.track.position` is not
read. To be found by area, an entity carries the numeric pair. Named predicates also settle coordinate order: put the
latitude under the latitude predicate and the longitude under the longitude predicate. If you derive the pair from WKT
or GeoJSON, both of which write longitude first, apply that order where you parse them.

A moved entity is answered only at its new position, and a deleted one leaves the index.

## Query verbs

Both verbs are on `graph.spatial.query.*`, declared in `graph.QueryVerbs()` with responder `graph-index-spatial`, and
reply with a `graph.QueryResponse` whose data is a `graph.SpatialData`. graph-query forwards its `spatial` verb to
`bounds` when its `spatial_enabled` key is true; nothing forwards `polygon`.

| Verb | Request | Matches |
| --- | --- | --- |
| `graph.spatial.query.bounds` | `graph.SpatialBoundsRequest`: `north`, `south`, `east`, `west`, `limit`, `min_revision` | latitude from `south` to `north` and longitude east from `west` to `east` |
| `graph.spatial.query.polygon` | `graph.SpatialPolygonRequest`: `polygon` (a GeoJSON Polygon), `limit`, `min_revision` | inside the polygon's outer ring and outside its holes |

A request is decoded strictly: an unknown key is refused by name. Every refusal of the request itself is class
invalid, code `invalid_request`, before the index is asked, whatever its state.

- **Limit.** 0 means 100; 1 to 1,000 is used as given; anything else is refused.
- **Box.** All four edges are finite, both latitudes are in [-90, 90], and `south` is at most `north`. The box runs east
  from `west` for a span of `east` - `west`, plus 360 when that is negative, so a box across the 180th meridian can be
  written with `west` above `east` (RFC 7946 §5.2) or with `east` past 180. A span of 360 or more matches every
  longitude; a span still negative is refused.
- **Polygon.** `polygon` is required and must be a `Polygon` (another kind is refused, naming it), with at least one
  ring; each ring has four positions or more and ends where it starts (RFC 7946 §3.1.6), or the ring is refused by its
  index. The rings together hold at most 1,000 positions. Every position has a longitude in [-180, 180] and a latitude
  in [-90, 90], and no edge changes longitude by more than 180 degrees; a position or edge that breaks either is
  refused, named by ring and position. The polygon is read as drawn, on a plane (RFC 7946 §3.1.1), so an area across
  the 180th meridian takes one request for each side, each ending at 180 or -180; written as one ring, either past 180
  or with an edge from 170 to -170, it is refused rather than answered as the rest of the world. An area wider than
  180 degrees, the whole world included, needs a vertex at least every 180 degrees of longitude, such as one on 0.
- **Time.** No handler answers with results once 5 s have passed since it was called, or once its caller's context
  has ended; it is refused transient `internal`, naming the bound. The handler checks last, after building its reply;
  the scan also stops early, checking every 4,096 entities. Waiting for the index's read lock, sorting and building the
  reply do not watch the bound, so a refused query can run a little past 5 s.

A query is answered only once the initial build has caught up; before that, and while the feed is lost, it is refused
transient `index_not_ready`. A `min_revision` above the indexed revision is refused transient `revision_not_reached`,
with the indexed revision in the detail, and never waited for. The reply's `indexed_revision` is read before the index,
so it is a lower bound on what the reply reflects.

## What a reply says it left out

- `results` holds the `limit` matches with the smallest entity IDs, in ascending order, each at its indexed position.
- `truncated` is true exactly when more entities matched than `results` holds.
- `unusable_locations` counts every entity with an unusable location, wherever it is.
- The envelope's `damaged_entities` counts the entities whose stored value does not decode.

`truncated` false and both counts 0 together say nothing was left out. A damaged entity or an unusable location never
withholds an answer: the rest are answered and the count says what is missing.

## Configuration

| Key | Default | Meaning |
| --- | --- | --- |
| `ports` | the two inputs below | port configuration |
| `startup_attempts` | 0, the follower's 30 | attempts to wait for `ENTITY_STATES` at start |
| `startup_interval_ms` | 0, the follower's 500 | milliseconds between those attempts |

Any other key is refused at construction, naming it, among them `workers`, `batch_size` and `geohash_precision`. A
negative startup wait is refused. The inputs are the follower's `entity_watch` (a kv-watch of every `ENTITY_STATES`
key) and the required nats-request input `spatial_queries` on `graph.spatial.query.*`, interface `graph.spatial` v1. A
configuration without that input, with it changed, or with `ports.outputs` is refused. The declared input lets the
composition check see the verbs' responder, so two instances in one configuration are refused at boot.

## Readiness and metrics

The component publishes its readiness envelope to `GRAPH_STATUS` under `graph-index-spatial`, the responder its verbs
name. Beside the follower's readiness gauges it reports `semengine_graph_index_spatial_located` (entities at a
position) and `semengine_graph_index_spatial_unusable_locations` on the injected metrics registry.

## Limits

- Memory holds one revision for every `ENTITY_STATES` key delivered since start, located or not, deleted keys
  included, and grows until restart; each instance holds its own.
- Every start replays every stored value, so time to ready grows with the store.
- A query tests every located entity, with no spatial grid, and new deliveries wait while it runs.
