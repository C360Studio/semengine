package graphquery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

// queryHandler answers one verb's request; natsclient.Client.SubscribeForRequests takes it.
type queryHandler = func(ctx context.Context, data []byte) ([]byte, error)

// queryHandlers maps each verb graph-query answers, by its name in graph.QueryVerbs, to its
// handler. A forward answers from the row it names here by responder and name, since semantic
// forwards to search, and entityByAlias, relationships, pathSearch, hierarchyStats, summary,
// localSearch, globalSearch, searchGraph and mergedSearch from the rows they name, so a row that is gone leaves its verb with
// no handler, and Start fails naming it.
func (c *Component) queryHandlers() map[string]queryHandler {
	forwards := map[string]struct{ responder, name string }{
		"entity":    {graph.ResponderGraphIngest, "entity"},
		"batch":     {graph.ResponderGraphIngest, "batch"},
		"prefix":    {graph.ResponderGraphIngest, "prefix"},
		"prefixIDs": {graph.ResponderGraphIngest, "prefixIDs"},
		"byName":    {graph.ResponderGraphIndex, "byName"},
		"predicate": {graph.ResponderGraphIndex, "predicate"},
		"semantic":  {graph.ResponderGraphEmbedding, "search"},
		"similar":   {graph.ResponderGraphEmbedding, "similar"},
		"spatial":   {graph.ResponderGraphIndexSpatial, "bounds"},
		"temporal":  {graph.ResponderGraphIndexTemporal, "range"},
	}
	handlers := make(map[string]queryHandler, len(forwards))
	for verb, downstream := range forwards {
		subject := subjectOf(downstream.responder, downstream.name)
		if subject == "" {
			continue
		}
		if key, enabled := c.enableKey(downstream.responder); key != "" && !enabled {
			handlers[verb] = c.notEnabled(verb, key)
		} else {
			handlers[verb] = c.forward(subject)
		}
	}
	alias, entity := subjectOf(graph.ResponderGraphIndex, "alias"), subjectOf(graph.ResponderGraphIngest, "entity")
	if alias != "" && entity != "" {
		handlers["entityByAlias"] = c.entityByAlias(alias, entity)
	}
	outgoing, incoming := subjectOf(graph.ResponderGraphIndex, "outgoing"), subjectOf(graph.ResponderGraphIndex, "incoming")
	if outgoing != "" && incoming != "" {
		handlers["relationships"] = c.relationships(outgoing, incoming)
	}
	prefix := subjectOf(graph.ResponderGraphIngest, "prefix")
	lexical, batch := subjectOf(graph.ResponderGraphLexical, "search"), subjectOf(graph.ResponderGraphIngest, "batch")
	if entity != "" && outgoing != "" && incoming != "" {
		handlers["pathSearch"] = c.pathSearch(entity, outgoing, incoming)
		if alias != "" && lexical != "" && batch != "" {
			subjects := globalSearchSubjects{
				lexical: lexical, batch: batch, alias: alias, entity: entity, outgoing: outgoing, incoming: incoming,
			}
			handlers["globalSearch"] = c.globalSearch("globalSearch", subjects)
			// searchGraph answers as globalSearch, counted and logged under its own name; when the
			// composition runs graph-embedding it merges the word list with the embedding search's.
			if c.config.EmbeddingEnabled {
				subjects.semantic = subjectOf(graph.ResponderGraphEmbedding, "search")
			}
			handlers["searchGraph"] = c.globalSearch("searchGraph", subjects)
		}
	}
	if prefix != "" {
		handlers["hierarchyStats"] = c.hierarchyStats(prefix)
		if predicateList := subjectOf(graph.ResponderGraphIndex, "predicateList"); predicateList != "" {
			handlers["summary"] = c.summary(predicateList, prefix)
		}
	}
	if lexical != "" && batch != "" {
		handlers["localSearch"] = c.localSearch(lexical, batch)
	}
	if lexical != "" {
		// mergedSearch reads only the two search verbs; it merges when the composition runs
		// graph-embedding.
		semantic := ""
		if c.config.EmbeddingEnabled {
			semantic = subjectOf(graph.ResponderGraphEmbedding, "search")
		}
		handlers["mergedSearch"] = c.mergedSearch(lexical, semantic)
	}
	return handlers
}

// subjectOf returns the subject of responder's verb name in graph.QueryVerbs, or "" if it has none.
func subjectOf(responder, name string) string {
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder == responder && verb.Name == name {
			return verb.Subject
		}
	}
	return ""
}

// handlerFor returns verb's handler, or an error naming a declared verb that has none, so a table
// row cannot land unserved.
func handlerFor(verb graph.QueryVerb, handlers map[string]queryHandler) (queryHandler, error) {
	handler, ok := handlers[verb.Name]
	if !ok {
		return nil, fmt.Errorf("query verb %q (%s) is declared for graph-query but has no handler", verb.Name, verb.Subject)
	}
	return handler, nil
}

// subscribeQueries subscribes to the subject of every verb the table in graph declares for
// graph-query, and to nothing else. A declared verb with no handler fails Start. Each subscription
// is recorded as it is made, so a Start that fails part way drains the ones already made.
func (c *Component) subscribeQueries(ctx context.Context) error {
	handlers := c.queryHandlers()
	var subjects []string
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder != graph.ResponderGraphQuery {
			continue
		}
		handler, err := handlerFor(verb, handlers)
		if err != nil {
			return err
		}
		sub, err := c.natsClient.SubscribeForRequests(ctx, verb.Subject, handler)
		if err != nil {
			return errs.Wrap(err, "Component", "Start", "subscribe "+verb.Name+" query")
		}
		c.subscriptions = append(c.subscriptions, sub)
		subjects = append(subjects, verb.Subject)
	}
	c.logger.Info("query handlers registered", slog.Any("subjects", subjects))
	return nil
}

// forward answers a verb from subject without reading the request or the reply: their bytes pass
// unchanged, so a field graph-query does not know reaches the responder and min_revision reaches
// the index. It keeps neither once it has returned.
//
// Every request counts as one input. Only a request with no answer counts as an error, which ask
// does: a responder's refusal is an answer, and the forward did its work, as a refused graph-ingest
// mutation counts its input and no error (graph-ingest's meteredCanonicalMutation).
func (c *Component) forward(subject string) queryHandler {
	return func(ctx context.Context, data []byte) ([]byte, error) {
		c.lifecycle.CountInput(len(data))
		return c.ask(ctx, subject, data)
	}
}

// enableKey returns the configuration key that says whether the composition runs responder, and its
// value, or "" for a responder every composition runs.
func (c *Component) enableKey(responder string) (key string, enabled bool) {
	switch responder {
	case graph.ResponderGraphEmbedding:
		return "embedding_enabled", c.config.EmbeddingEnabled
	case graph.ResponderGraphIndexSpatial:
		return "spatial_enabled", c.config.SpatialEnabled
	case graph.ResponderGraphIndexTemporal:
		return "temporal_enabled", c.config.TemporalEnabled
	}
	return "", true
}

// notEnabled answers verb when its enable key is false: the composition does not run the index
// behind it, so every request is refused invalid not_enabled, naming the verb and the key, and
// nothing is sent. The request counts as one input and no error: the refusal is a fact about the
// composition, not a failure of graph-query.
func (c *Component) notEnabled(verb, key string) queryHandler {
	return func(_ context.Context, data []byte) ([]byte, error) {
		c.lifecycle.CountInput(len(data))
		return nil, errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeNotEnabled,
			fmt.Errorf("%s is not enabled: graph-query's %s is false", verb, key))
	}
}

// ask makes one downstream request, under the handler's context and query_timeout_ms.
//
// A refusal the responder sent returns as it arrived, keeping class, code and detail. Any other
// failure means no answer arrived: no responders, whose class is not promised (ADR-112),
// query_timeout_ms passing, the handler's context ending (natsclient's handler budget or the client
// closing), or a lost connection. Each is graph-query's own transient internal refusal, naming the
// subject, and counts as an error.
//
// The timeout and the handler's context end the wait for the reply. Neither ends a wait for the
// connection's write lock, so a broker that has stopped reading can hold the call past both
// (ADR-112, "Time", measured at nats.go v1.54.0 and v1.55.0).
func (c *Component) ask(ctx context.Context, subject string, data []byte) ([]byte, error) {
	reply, err := c.natsClient.RequestClassified(ctx, subject, data, c.queryTimeout())
	if err != nil {
		return nil, c.requestFailed(subject, err)
	}
	return reply, nil
}

// queryTimeout is the deadline on the reply to each downstream request, query_timeout_ms.
func (c *Component) queryTimeout() time.Duration {
	return time.Duration(c.config.QueryTimeoutMs) * time.Millisecond
}

// requestFailed is a failed request to subject as ask returns it: a responder's refusal as it
// arrived, or else, counted as an error, a transient internal refusal naming the subject.
func (c *Component) requestFailed(subject string, err error) error {
	var refusal *errs.ClassifiedError
	if errors.As(err, &refusal) {
		return err
	}
	c.lifecycle.CountError()
	return errs.ClassifiedCode(errs.ErrorTransient, graph.ErrorCodeInternal, fmt.Errorf("request to %s: %w", subject, err))
}

// entityByAlias resolves the alias, sending the request's bytes unchanged to the alias verb, then
// reads the entity resolveReference names. Any refusal from either verb reaches the caller as it
// arrived (ADR-114). A reference that names no entity is entity_not_found, with no second request.
//
// data is the entity verb's JSON as it came, not re-decoded into a struct. A reply that is not JSON
// cannot be enveloped, and is refused.
//
// A request is one input however many requests it makes, and at most one error: each way out below
// refuses once. A responder's refusal and a caller's bad request count none.
func (c *Component) entityByAlias(aliasSubject, entitySubject string) queryHandler {
	return func(ctx context.Context, data []byte) ([]byte, error) {
		c.lifecycle.CountInput(len(data))
		var request struct {
			Alias string `json:"alias"`
		}
		if err := json.Unmarshal(data, &request); err != nil {
			return nil, invalidRequest(err)
		}
		id, read, err := c.resolveReference(ctx, aliasSubject, data, request.Alias)
		if err != nil {
			return nil, err
		}
		if id == "" {
			return nil, entityNotFound(request.Alias)
		}
		entity, err := c.readEntity(ctx, entitySubject, id)
		if err != nil {
			return nil, err
		}
		return envelope(c, entitySubject, read, json.RawMessage(entity))
	}
}

// entityNotFound is the answer to a reference that names no entity, for entityByAlias and a global
// search named start alike.
func entityNotFound(reference string) error {
	return errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeEntityNotFound, fmt.Errorf("not found: %s", reference))
}

// resolveReference is the one rule an entity reference is read by, for entityByAlias and global
// search: it asks the alias verb with aliasRequest, whose alias is reference; a holder wins, else a
// reference that is a valid entity ID is itself, else it names no entity and the ID is "". The
// revision and damaged count are the alias reply's. Every refusal of the alias verb returns as it arrived,
// alias_ambiguous, index_not_ready, internal and revision_not_reached among them (ADR-114), never
// as "no holder". There is no suffix lookup.
func (c *Component) resolveReference(ctx context.Context, aliasSubject string, aliasRequest []byte, reference string) (string, indexRead, error) {
	raw, err := c.ask(ctx, aliasSubject, aliasRequest)
	if err != nil {
		return "", indexRead{}, err
	}
	reply, err := decodeIndexReply[graph.AliasData](c, aliasSubject, raw)
	if err != nil {
		return "", indexRead{}, err
	}
	switch {
	case reply.Data.CanonicalID != nil:
		return *reply.Data.CanonicalID, readOf(reply), nil
	case semtypes.ValidateEntityID(reference) == nil:
		return reference, readOf(reply), nil
	default:
		return "", readOf(reply), nil
	}
}

// readEntity asks the entity verb for id and returns its reply's bytes as they came.
func (c *Component) readEntity(ctx context.Context, entitySubject, id string) ([]byte, error) {
	request, err := json.Marshal(graph.EntityRequest{ID: id})
	if err != nil {
		return nil, internalError(err)
	}
	return c.ask(ctx, entitySubject, request)
}

// edgeRequest is the request graph-index's outgoing and incoming verbs take.
type edgeRequest struct {
	EntityID string `json:"entity_id"`
	graph.MinRevisionField
}

// relationships answers an entity's links in the one direction asked for, sending that direction's
// verb the request without direction, which is graph-query's own key and which the index refuses. A
// key relationships does not define, and any direction but outgoing or incoming, or none, is refused
// before a request goes out: reading an unknown direction as outgoing would silently answer another
// question, half the links for "both" or none. Counted as entityByAlias is.
func (c *Component) relationships(outgoingSubject, incomingSubject string) queryHandler {
	return func(ctx context.Context, data []byte) ([]byte, error) {
		c.lifecycle.CountInput(len(data))
		var request struct {
			edgeRequest
			Direction string `json:"direction"`
		}
		if err := graph.DecodeQueryRequest(data, &request); err != nil {
			return nil, err
		}
		indexRequest, err := json.Marshal(request.edgeRequest)
		if err != nil {
			return nil, internalError(err)
		}
		switch request.Direction {
		case "outgoing":
			return c.outgoingEdges(ctx, outgoingSubject, request.EntityID, indexRequest)
		case "incoming":
			return c.incomingEdges(ctx, incomingSubject, request.EntityID, indexRequest)
		default:
			return nil, invalidRequest(fmt.Errorf("direction %q is not outgoing or incoming", request.Direction))
		}
	}
}

func (c *Component) outgoingEdges(ctx context.Context, subject, entityID string, data []byte) ([]byte, error) {
	edges, read, err := c.outgoingRows(ctx, subject, entityID, data)
	if err != nil {
		return nil, err
	}
	return envelope(c, subject, read, edges)
}

func (c *Component) incomingEdges(ctx context.Context, subject, entityID string, data []byte) ([]byte, error) {
	edges, read, err := c.incomingRows(ctx, subject, entityID, data)
	if err != nil {
		return nil, err
	}
	return envelope(c, subject, read, edges)
}

// outgoingRows asks the outgoing verb and reads its reply as edges the graph holds, with the revision
// it answered at and the damaged entities it left out.
func (c *Component) outgoingRows(ctx context.Context, subject, entityID string, data []byte) ([]graph.RelationshipEdge, indexRead, error) {
	raw, err := c.ask(ctx, subject, data)
	if err != nil {
		return nil, indexRead{}, err
	}
	reply, err := decodeIndexReply[graph.OutgoingRelationshipsData](c, subject, raw)
	if err != nil {
		return nil, indexRead{}, err
	}
	if reply.Data.Relationships == nil {
		return nil, indexRead{}, c.brokenReply(subject, errors.New("holds no relationships"))
	}
	edges := make([]graph.RelationshipEdge, 0, len(reply.Data.Relationships))
	for _, entry := range reply.Data.Relationships {
		edges = append(edges, graph.RelationshipEdge{Predicate: entry.Predicate, FromEntityID: entityID, ToEntityID: entry.ToEntityID})
	}
	return edges, readOf(reply), nil
}

// incomingRows asks the incoming verb and reads its reply as edges the graph holds, with the revision
// it answered at and the damaged entities it left out.
func (c *Component) incomingRows(ctx context.Context, subject, entityID string, data []byte) ([]graph.RelationshipEdge, indexRead, error) {
	raw, err := c.ask(ctx, subject, data)
	if err != nil {
		return nil, indexRead{}, err
	}
	reply, err := decodeIndexReply[graph.IncomingRelationshipsData](c, subject, raw)
	if err != nil {
		return nil, indexRead{}, err
	}
	if reply.Data.Relationships == nil {
		return nil, indexRead{}, c.brokenReply(subject, errors.New("holds no relationships"))
	}
	edges := make([]graph.RelationshipEdge, 0, len(reply.Data.Relationships))
	for _, entry := range reply.Data.Relationships {
		edges = append(edges, graph.RelationshipEdge{Predicate: entry.Predicate, FromEntityID: entry.FromEntityID, ToEntityID: entityID})
	}
	return edges, readOf(reply), nil
}

// decodeStrict decodes one composed verb's request: an unknown key or bytes after it are refused.
func decodeStrict(data []byte, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("bytes after the request")
	}
	return nil
}

// decodeIndexReply reads an index verb's success. One that does not decode, or names no producer,
// which graph.NewQueryResponse never builds, is refused: "{}" decodes, and would otherwise read as no
// rows or no holder.
func decodeIndexReply[T any](c *Component, subject string, raw []byte) (graph.QueryResponse[T], error) {
	var reply graph.QueryResponse[T]
	if err := json.Unmarshal(raw, &reply); err != nil {
		return reply, c.brokenReply(subject, err)
	}
	if reply.Producer == "" {
		return reply, c.brokenReply(subject, errors.New("names no producer"))
	}
	return reply, nil
}

// indexRead is what an index reply says of its answer beside its data: the ENTITY_STATES revision it
// reflects and how many damaged entities its producer left out.
type indexRead struct {
	revision uint64
	damaged  int
}

// readOf is reply's revision and damaged count.
func readOf[T any](reply graph.QueryResponse[T]) indexRead {
	return indexRead{revision: reply.IndexedRevision, damaged: reply.DamagedEntities}
}

// and is what an answer built from both r and other reflects: the smaller revision, since only writes
// at or below it are in both, and the larger count. Counts are not added: each read may have counted
// the same damaged entity, so the larger is what the answer is known to lack.
func (r indexRead) and(other indexRead) indexRead {
	return indexRead{revision: min(r.revision, other.revision), damaged: max(r.damaged, other.damaged)}
}

// envelope builds graph-query's reply to a verb, from what subject answered, under read's revision
// and damaged count. A json.RawMessage that is not JSON fails the marshal, which is how a broken
// entity reply is refused. The marshal compacts and HTML-escapes a json.RawMessage, which bytes
// another Go json.Marshal wrote do not show.
func envelope[T any](c *Component, subject string, read indexRead, data T) ([]byte, error) {
	response, err := graph.NewQueryResponse(graph.ResponderGraphQuery, read.revision, data)
	if err != nil {
		return nil, c.brokenReply(subject, err)
	}
	response.DamagedEntities = read.damaged
	encoded, err := json.Marshal(response)
	if err != nil {
		return nil, c.brokenReply(subject, err)
	}
	return encoded, nil
}

// brokenReply is graph-query's refusal of a reply it cannot use. An answer arrived but no usable one,
// so it counts as an error, as ask counts no answer at all: otherwise a broken responder would be
// visible only to its callers.
func (c *Component) brokenReply(subject string, err error) error {
	c.lifecycle.CountError()
	return internalError(fmt.Errorf("reply from %s: %w", subject, err))
}

func invalidRequest(err error) error {
	return errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeInvalidRequest, fmt.Errorf("invalid request: %w", err))
}

func internalError(err error) error {
	return errs.ClassifiedCode(errs.ErrorTransient, graph.ErrorCodeInternal, fmt.Errorf("internal error: %w", err))
}
