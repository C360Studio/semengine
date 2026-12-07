# Delta: graph-transport-boundary

## MODIFIED Requirements

### Requirement: Reserved request subjects have one declaration

Each reserved request subject SHALL be declared once: graph-ingest's (`graph.ingest.query.*`), graph-index's
(`graph.index.query.*`), graph-query's (`graph.query.*`, only the verbs it serves), every derived-index verb
(embedding, spatial, temporal) and graph-lexical's (`graph.lexical.query.*`) in the `graph` verb table, and the
mutation family (`graph.mutation.>`) in `internal/graphmutation`. A verb a consumer serves under `graph.query.*` that
the table does not declare SHALL not be reserved.

#### Scenario: graph-ingest's verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `entity`, `batch`, `prefix`, `prefixIDs` and `appliedSequence` on `graph.ingest.query.*`, each
  with responder `graph-ingest`, bare, `prefixIDs` with a `graph.PrefixIDsResponse` and `appliedSequence` with a
  `graph.AppliedSequenceResponse` (`TestQueryVerbsDeclareEachRespondersVerbs`)

#### Scenario: graph-index's verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `outgoing`, `incoming`, `alias`, `predicate`, `predicateList`, `predicateStats`,
  `predicateCompound` and `byName` on `graph.index.query.*`, each with responder `graph-index`

#### Scenario: graph-query's verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `entity`, `batch`, `prefix`, `prefixIDs`, `entityByAlias`, `relationships`, `byName`,
  `predicate`, `pathSearch`, `hierarchyStats`, `summary`, `semantic`, `similar`, `spatial`, `temporal`,
  `localSearch`, `globalSearch`, `searchGraph` and `mergedSearch` on `graph.query.*`, each with responder
  `graph-query`, `prefixIDs` bare with a `graph.PrefixIDsResponse`, `predicate` enveloped with a `graph.PredicateData`,
  `localSearch` enveloped with a `graph.LocalSearchData`, `globalSearch` and `searchGraph` with a
  `graph.GlobalSearchData`, and `mergedSearch` enveloped with a `graph.MergedSearchData`

#### Scenario: The forwarded derived-index verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `search` and `similar` on `graph.embedding.query.*` with responder `graph-embedding`, `bounds` and
  `polygon` on `graph.spatial.query.*` with responder `graph-index-spatial`, each enveloped with a `graph.SpatialData`,
  and `range` on `graph.temporal.query.*` with responder `graph-index-temporal`
  (`TestQueryVerbsDeclareEachRespondersVerbs`)

#### Scenario: graph-lexical's verb is in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `search` on `graph.lexical.query.*` with responder `graph-lexical`, enveloped with a
  `graph.LexicalSearchData` (`TestQueryVerbsDeclareEachRespondersVerbs`)

### Requirement: The verb table declares each reply's shape

An entry's `Enveloped` SHALL be true when any answer of the verb can use a graph-index or other derived-index reply, and
false when its responder is an authority or every answer comes from an authority alone. `Reply` SHALL be the type of the
reply body, or of `data` when enveloped. A caller SHALL decode by verb; nothing SHALL decide a reply's shape from its
content.

#### Scenario: The table matches the wire

- **WHEN** each declared verb of graph-query answers a request, from a real responder where its test stack composes
  one and from literal JSON on a stub for the four forwards to the embedding, spatial and temporal verbs
- **THEN** its reply decodes by its entry with unknown fields refused
- **AND** `entity` and `hierarchyStats` decode bare and `entityByAlias` enveloped
  (`TestGraphQueryRepliesDecodeByTheTable`)
