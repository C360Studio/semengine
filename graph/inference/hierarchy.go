package inference

import (
	"context"
	"errors"
	"log/slog"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semengine/vocabulary"
)

// errHierarchyAuthorityUnset is returned when a HierarchyInference is built
// with no deployment authority to compare an entity against.
var errHierarchyAuthorityUnset = errors.New("hierarchy inference has no deployment authority")

// errHierarchyTimeUnset is returned when a HierarchyInference is given no
// triggering time to stamp its statements with.
var errHierarchyTimeUnset = errors.New("hierarchy inference has no triggering time")

// HierarchyInference creates membership edges to container entities based on
// the 6-part entity ID structure. It operates synchronously - hierarchy triples
// are computed and returned before the entity is written to storage.
//
// Entity ID format: org.platform.system.domain.type.instance (ADR-102).
// Example: acme.iot.hvac.sensors.temperature.001
//
// Containers are built from the NAMED prefix levels, not fixed indexes:
//   - Type container:     <TypePrefix>.group                 (level 5 + padding)
//   - Taxonomy container: <TaxonomyPrefix>.group.container   (level 4 + padding)
//   - Source container:   <SourcePrefix>.group.container.level (level 3 + padding)
//
// Graph distances via containers:
//   - Same type: 2 hops (entity → type.group ← entity)
//   - Same taxonomy, different type: 4 hops
//   - Same source, different taxonomy: 6 hops
//
// A caller with hierarchy off builds none: there is no disabled inference.
// This is a stateless utility - no lifecycle methods (Start/Stop).
type HierarchyInference struct {
	// store creates containers.
	store EntityStore

	// platform is the deployment's own authority, positions 1-2 of every
	// identity this deployment may mint (ADR-102 decision 5), from
	// graph-ingest's deps.Platform.
	platform types.PlatformMeta

	// Logger for observability
	logger *slog.Logger
}

// EntityStore is the entity storage the inference creates containers in.
// graph-ingest implements it.
type EntityStore interface {
	// CreateEntity writes entity under its ID, refusing an ID the store holds
	// with natsclient.ErrKVKeyExists. The inference reads that refusal as the
	// container existing.
	CreateEntity(ctx context.Context, entity *gtypes.EntityState) error
}

// NewHierarchyInference builds the inference over store for the deployment
// whose authority is platform, graph-ingest's deps.Platform. An entity whose
// positions 1-2 differ is an imported mirror, and AddToContainers mints
// NOTHING for it (no container, no membership triple),
// because the framework never mints under a foreign authority (ADR-102). An
// empty pair could only read every entity as foreign and mint nothing,
// forever, so it is refused here rather than on every call. A nil logger is
// slog.Default.
func NewHierarchyInference(store EntityStore, platform types.PlatformMeta, logger *slog.Logger) (*HierarchyInference, error) {
	if platform.Org == "" || platform.Platform == "" {
		return nil, errs.WrapInvalid(errHierarchyAuthorityUnset, "HierarchyInference", "NewHierarchyInference",
			"hierarchy inference requires the deployment authority (platform.org and platform.id)")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &HierarchyInference{store: store, platform: platform, logger: logger}, nil
}

// AddToContainers adds an entity being born to its three containers (type,
// taxonomy, source). For each one it:
//  1. creates the container if storage does not hold it (a write);
//  2. returns the entity's membership statement, entity → member → container,
//     which it does not write: the caller writes the returned statements with
//     the entity.
//
// It writes nothing to a container that exists, so a container's stored value
// does not change when a member is born: there is no inverse contains edge, and
// membership is read from the forward edges on each member. Nor does it write a
// sibling edge between entities of one type. The hierarchy.*.contains
// predicates and vocabulary.HierarchyTypeSibling stay registered in vocabulary.
//
// Every statement it returns or writes, a new container's type statement
// included, names graph.SourceHierarchy as its source and carries at, the time
// of the write that triggered the inference, never the clock. A zero at is
// refused.
//
// If a container's birth fails, it returns that failure and no statements, so
// the caller refuses the birth, and births no container after it. Containers born
// before the failure are found by the next attempt, which births only those still
// absent.
//
// It returns no statements, and writes nothing, for an invalid entity ID, a
// container, or an entity carrying a FOREIGN authority (an imported mirror,
// ADR-102). A nil context is refused as invalid before the ID is read.
func (h *HierarchyInference) AddToContainers(ctx context.Context, entityID string, at time.Time) ([]message.Triple, error) {
	if ctx == nil {
		return nil, errs.WrapInvalid(errs.ErrInvalidData, "HierarchyInference", "AddToContainers", "nil context")
	}
	// A statement with no time is refused by graph-ingest's write rules; refusing
	// here names the cause instead of minting statements stamped with the zero time.
	if at.IsZero() {
		return nil, errs.WrapInvalid(errHierarchyTimeUnset, "HierarchyInference", "AddToContainers",
			"hierarchy inference requires the time of the write that triggered it")
	}

	// An ID that is not a valid 6-part entity ID gets no hierarchy.
	parsed, err := semtypes.ParseEntityID(entityID)
	if err != nil {
		return nil, nil
	}

	// A container gets none either, or each birth would cascade into more.
	if semtypes.IsReservedInstanceToken(parsed.Instance) {
		return nil, nil
	}

	// Foreign authority: the framework never mints under a peer's org.platform,
	// so an imported entity is persisted with no hierarchy at all — on the
	// import lane as on any other (ADR-102, accepted by ruling on every lane).
	// No warning: for a federated deployment this is the ordinary case, and a
	// per-arrival WARN would be noise, not signal.
	if parsed.Org != h.platform.Org || parsed.Platform != h.platform.Platform {
		return nil, nil
	}

	// Each container is a named prefix of the ID padded to six parts with
	// reserved instance tokens. The taxonomy and source containers' membership
	// predicates keep names from an older order of the ID positions,
	// hierarchy.system.member and hierarchy.domain.member.
	levels := [...]struct {
		containerID string
		predicate   string
	}{
		{parsed.TypePrefix() + ".group", vocabulary.HierarchyTypeMember},
		{parsed.TaxonomyPrefix() + ".group.container", vocabulary.HierarchySystemMember},
		{parsed.SourcePrefix() + ".group.container.level", vocabulary.HierarchyDomainMember},
	}

	triples := make([]message.Triple, 0, len(levels))
	for _, level := range levels {
		if err := h.ensureContainerExists(ctx, level.containerID, at); err != nil {
			return nil, err
		}
		// The membership statement, entity → member → container, is returned for
		// the caller to write with the entity.
		triples = append(triples, hierarchyTriple(entityID, level.predicate, level.containerID, at))
	}
	return triples, nil
}

// hierarchyTriple builds one hierarchy statement: graph-ingest's hierarchy
// producer as its source and the triggering time at, never the clock.
// Structural inference has perfect confidence.
func hierarchyTriple(subject, predicate string, object any, at time.Time) message.Triple {
	return message.Triple{
		Subject:    subject,
		Predicate:  predicate,
		Object:     object,
		Source:     gtypes.SourceHierarchy,
		Timestamp:  at,
		Confidence: 1.0,
		Context:    "inference.hierarchy",
	}
}

// ensureContainerExists creates a minimal container entity unless storage holds
// it, its type statement carrying the triggering time at. Storage answers through
// the create: natsclient.ErrKVKeyExists means the container exists, whether it was
// born earlier or by another writer a moment ago, and leaves it untouched. It keeps
// no record of which containers exist: each call asks storage, so a container
// deleted since an earlier birth is created again, and a birth delivered again
// commits what the first attempt did.
func (h *HierarchyInference) ensureContainerExists(ctx context.Context, containerID string, at time.Time) error {
	// Create minimal container entity, stamped with the registered framework
	// type so it passes graph-ingest's registered-type gate (SemStreams ADR-103).
	containerEntity := &gtypes.EntityState{
		ID:          containerID,
		MessageType: HierarchyContainerMessageType(),
		Triples: []message.Triple{
			hierarchyTriple(containerID, "entity.type.class", "hierarchy.container", at),
		},
	}

	if err := h.store.CreateEntity(ctx, containerEntity); err != nil {
		if errors.Is(err, natsclient.ErrKVKeyExists) {
			return nil
		}
		return err
	}

	h.logger.Debug("Created hierarchy container entity",
		"container_id", containerID)

	return nil
}
