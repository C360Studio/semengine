package graph

import "reflect"

// QueryVerb declares one request/reply verb: the subject it is served on and
// the component that answers it.
type QueryVerb struct {
	// Name is the verb, the last token of its subject.
	Name    string
	Subject string
	// Responder is the component type that answers on Subject.
	Responder string
	// Enveloped says the reply is a QueryResponse rather than a bare body: true
	// when any answer of the verb can use a graph-index or other derived-index
	// reply. A caller decodes by verb; nothing decides a reply's shape from its
	// content.
	Enveloped bool
	// Reply is the type of the reply body, or of the envelope's Data when
	// Enveloped.
	Reply reflect.Type
}

// ResponderGraphIngest is the Responder of the verbs graph-ingest answers.
const ResponderGraphIngest = "graph-ingest"

// ResponderGraphIndex is the Responder of the verbs graph-index answers.
const ResponderGraphIndex = "graph-index"

// ResponderGraphQuery is the Responder of the verbs graph-query answers.
const ResponderGraphQuery = "graph-query"

// ResponderGraphEmbedding is the Responder of the embedding verbs, answered by
// processor/graph-embedding.
const ResponderGraphEmbedding = "graph-embedding"

// ResponderGraphIndexSpatial is the Responder of the spatial verbs, answered by
// processor/graph-index-spatial.
const ResponderGraphIndexSpatial = "graph-index-spatial"

// ResponderGraphIndexTemporal is the Responder of the temporal verb, whose
// component arrives with a later change.
const ResponderGraphIndexTemporal = "graph-index-temporal"

// ResponderGraphLexical is the Responder of the word search verb, answered by
// processor/graph-lexical.
const ResponderGraphLexical = "graph-lexical"

// entityVerb is the table's entity entry: ExactEntityReader requests on its
// Subject with an EntityRequest and decodes an ExactEntity.
var entityVerb = QueryVerb{
	Name: "entity", Subject: "graph.ingest.query.entity", Responder: ResponderGraphIngest,
	Reply: reflect.TypeFor[ExactEntity](),
}

// QueryVerbs returns the declared request/reply verbs. Each call returns a new
// slice, so a caller cannot change the declaration. The entity verb takes an
// EntityRequest, batch an EntityBatchRequest, prefix and prefixIDs a PrefixQueryRequest,
// and predicate a PredicateRequest. prefix answers the full entities of a page; prefixIDs
// answers only their IDs and reads no stored value, so a damaged entity is listed where
// prefix refuses the page. appliedSequence takes an AppliedSequenceRequest and answers whether
// graph-ingest has applied a caller's input, or a newer one of the same entity on the same stream,
// in the stream's current generation.
// Each entry declares its reply: graph-ingest's are bare, and graph-index's are a
// QueryResponse whose Data is the entry's Reply, as are the derived-index verbs'
// (search, similar, bounds, polygon, range), of which all but range have a responder in
// the tree, and graph-lexical's search, which takes a LexicalSearchRequest. On graph.query.*,
// graph-query's forwards answer as the verb they forward to does, and
// entityByAlias, relationships, pathSearch, summary, localSearch, globalSearch, searchGraph and
// mergedSearch, which read index replies or a community record, are enveloped from graph-query, and
// hierarchyStats, which reads graph-ingest alone, is bare; a verb a consumer serves under
// graph.query.* is not in this table. A Name is unique only within its Responder. pathSearch takes a
// PathSearchRequest, hierarchyStats a HierarchyStatsRequest, summary a SummaryRequest, localSearch a
// LocalSearchRequest, globalSearch and searchGraph a GlobalSearchRequest, and mergedSearch a
// LexicalSearchRequest; bounds takes a SpatialBoundsRequest, polygon a SpatialPolygonRequest and
// range a TemporalRangeRequest.
func QueryVerbs() []QueryVerb {
	return []QueryVerb{
		entityVerb,
		{Name: "batch", Subject: "graph.ingest.query.batch", Responder: ResponderGraphIngest,
			Reply: reflect.TypeFor[EntityBatchResponse]()},
		{Name: "prefix", Subject: "graph.ingest.query.prefix", Responder: ResponderGraphIngest,
			Reply: reflect.TypeFor[PrefixQueryResponse]()},
		{Name: "prefixIDs", Subject: "graph.ingest.query.prefixIDs", Responder: ResponderGraphIngest,
			Reply: reflect.TypeFor[PrefixIDsResponse]()},
		{Name: "appliedSequence", Subject: "graph.ingest.query.appliedSequence", Responder: ResponderGraphIngest,
			Reply: reflect.TypeFor[AppliedSequenceResponse]()},
		{Name: "outgoing", Subject: "graph.index.query.outgoing", Responder: ResponderGraphIndex,
			Enveloped: true, Reply: reflect.TypeFor[OutgoingRelationshipsData]()},
		{Name: "incoming", Subject: "graph.index.query.incoming", Responder: ResponderGraphIndex,
			Enveloped: true, Reply: reflect.TypeFor[IncomingRelationshipsData]()},
		{Name: "alias", Subject: "graph.index.query.alias", Responder: ResponderGraphIndex,
			Enveloped: true, Reply: reflect.TypeFor[AliasData]()},
		{Name: "predicate", Subject: "graph.index.query.predicate", Responder: ResponderGraphIndex,
			Enveloped: true, Reply: reflect.TypeFor[PredicateData]()},
		{Name: "predicateList", Subject: "graph.index.query.predicateList", Responder: ResponderGraphIndex,
			Enveloped: true, Reply: reflect.TypeFor[PredicateListData]()},
		{Name: "predicateStats", Subject: "graph.index.query.predicateStats", Responder: ResponderGraphIndex,
			Enveloped: true, Reply: reflect.TypeFor[PredicateStatsData]()},
		{Name: "predicateCompound", Subject: "graph.index.query.predicateCompound", Responder: ResponderGraphIndex,
			Enveloped: true, Reply: reflect.TypeFor[CompoundPredicateData]()},
		{Name: "byName", Subject: "graph.index.query.byName", Responder: ResponderGraphIndex,
			Enveloped: true, Reply: reflect.TypeFor[NameData]()},
		{Name: "search", Subject: "graph.embedding.query.search", Responder: ResponderGraphEmbedding,
			Enveloped: true, Reply: reflect.TypeFor[SemanticData]()},
		{Name: "similar", Subject: "graph.embedding.query.similar", Responder: ResponderGraphEmbedding,
			Enveloped: true, Reply: reflect.TypeFor[SimilarData]()},
		{Name: "bounds", Subject: "graph.spatial.query.bounds", Responder: ResponderGraphIndexSpatial,
			Enveloped: true, Reply: reflect.TypeFor[SpatialData]()},
		{Name: "polygon", Subject: "graph.spatial.query.polygon", Responder: ResponderGraphIndexSpatial,
			Enveloped: true, Reply: reflect.TypeFor[SpatialData]()},
		{Name: "range", Subject: "graph.temporal.query.range", Responder: ResponderGraphIndexTemporal,
			Enveloped: true, Reply: reflect.TypeFor[TemporalData]()},
		{Name: "search", Subject: "graph.lexical.query.search", Responder: ResponderGraphLexical,
			Enveloped: true, Reply: reflect.TypeFor[LexicalSearchData]()},
		{Name: "entity", Subject: "graph.query.entity", Responder: ResponderGraphQuery,
			Reply: reflect.TypeFor[ExactEntity]()},
		{Name: "batch", Subject: "graph.query.batch", Responder: ResponderGraphQuery,
			Reply: reflect.TypeFor[EntityBatchResponse]()},
		{Name: "prefix", Subject: "graph.query.prefix", Responder: ResponderGraphQuery,
			Reply: reflect.TypeFor[PrefixQueryResponse]()},
		{Name: "prefixIDs", Subject: "graph.query.prefixIDs", Responder: ResponderGraphQuery,
			Reply: reflect.TypeFor[PrefixIDsResponse]()},
		{Name: "byName", Subject: "graph.query.byName", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[NameData]()},
		{Name: "predicate", Subject: "graph.query.predicate", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[PredicateData]()},
		{Name: "entityByAlias", Subject: "graph.query.entityByAlias", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[ExactEntity]()},
		{Name: "relationships", Subject: "graph.query.relationships", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[[]RelationshipEdge]()},
		{Name: "pathSearch", Subject: "graph.query.pathSearch", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[PathSearchData]()},
		{Name: "hierarchyStats", Subject: "graph.query.hierarchyStats", Responder: ResponderGraphQuery,
			Reply: reflect.TypeFor[HierarchyStatsData]()},
		{Name: "summary", Subject: "graph.query.summary", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[SummaryData]()},
		{Name: "localSearch", Subject: "graph.query.localSearch", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[LocalSearchData]()},
		{Name: "globalSearch", Subject: "graph.query.globalSearch", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[GlobalSearchData]()},
		{Name: "searchGraph", Subject: "graph.query.searchGraph", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[GlobalSearchData]()},
		{Name: "mergedSearch", Subject: "graph.query.mergedSearch", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[MergedSearchData]()},
		{Name: "semantic", Subject: "graph.query.semantic", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[SemanticData]()},
		{Name: "similar", Subject: "graph.query.similar", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[SimilarData]()},
		{Name: "spatial", Subject: "graph.query.spatial", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[SpatialData]()},
		{Name: "temporal", Subject: "graph.query.temporal", Responder: ResponderGraphQuery,
			Enveloped: true, Reply: reflect.TypeFor[TemporalData]()},
	}
}
