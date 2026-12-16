package vocabulary

import (
	"fmt"
	"sort"
	"sync"
)

// AliasType defines the semantic meaning of an alias predicate.
//
// Each type corresponds to standard W3C/RDF vocabularies for semantic web interoperability.
// See vocabulary/standards.go for IRI constants to use in PredicateMetadata.StandardIRI.
type AliasType string

const (
	// AliasTypeIdentity represents entity equivalence.
	//
	// Standard Mappings:
	//   - owl:sameAs (OWL_SAME_AS)
	//   - schema:sameAs (SCHEMA_SAME_AS)
	//
	// Used for: Federated entity IDs, external system UUIDs, cross-system identity
	// Resolution: ✅ Can resolve to entity IDs
	// Example: "uuid:abc-123" identifies the same entity as "c360.platform.test.drone.001"
	AliasTypeIdentity AliasType = "identity"

	// AliasTypeLabel represents human-readable display names.
	//
	// Standard Mappings:
	//   - skos:prefLabel (SKOS_PREF_LABEL) - preferred label
	//   - skos:altLabel (SKOS_ALT_LABEL) - alternative label
	//   - rdfs:label (RDFS_LABEL) - generic label
	//   - dc:title (DC_TITLE) - title
	//   - schema:name (SCHEMA_NAME) - name
	//   - foaf:name (FOAF_NAME) - name
	//
	// Used for: Display names, titles, human-readable descriptions
	// Resolution: ❌ NOT used for entity resolution (ambiguous - many entities can share labels)
	// Example: "Alpha Drone", "Battery 1" - for display only
	AliasTypeLabel AliasType = "label"

	// AliasTypeAlternate represents secondary unique identifiers.
	//
	// Standard Mappings:
	//   - schema:alternateName (SCHEMA_ALTERNATE_NAME)
	//   - dc:alternative (DC_ALTERNATIVE)
	//   - skos:notation (SKOS_NOTATION)
	//   - foaf:nick (FOAF_NICK)
	//
	// Used for: Model numbers, registration IDs, alternative unique identifiers
	// Resolution: ✅ Can resolve to entity IDs
	// Example: "MODEL-X1000", "REG-12345"
	AliasTypeAlternate AliasType = "alternate"

	// AliasTypeExternal represents external system identifiers.
	//
	// Standard Mappings:
	//   - dc:identifier (DC_IDENTIFIER)
	//   - schema:identifier (SCHEMA_IDENTIFIER)
	//   - dc:source (DC_SOURCE)
	//
	// Used for: Manufacturer serial numbers, legacy system IDs, third-party references
	// Resolution: ✅ Can resolve to entity IDs
	// Example: "SN-12345", "LEGACY-DB-ID-789", "VENDOR-REF-456"
	AliasTypeExternal AliasType = "external"

	// AliasTypeCommunication represents communication system identifiers.
	//
	// Standard Mappings:
	//   - foaf:accountName (FOAF_ACCOUNT_NAME)
	//
	// Used for: Radio call signs, network hostnames, MQTT client IDs, communication endpoints
	// Resolution: ✅ Can resolve to entity IDs
	// Example: "ALPHA-1" (call sign), "drone.local" (hostname), "mqtt-client-001"
	AliasTypeCommunication AliasType = "communication"
)

// CanResolveToEntityID returns true if this alias type can be used for entity resolution
func (at AliasType) CanResolveToEntityID() bool {
	switch at {
	case AliasTypeIdentity, AliasTypeAlternate, AliasTypeExternal, AliasTypeCommunication:
		return true // These can all resolve to entity IDs
	case AliasTypeLabel:
		return false // Labels are for display, not resolution (ambiguous)
	default:
		return false
	}
}

// String returns the string representation of the alias type
func (at AliasType) String() string {
	return string(at)
}

// Global predicate and entity-type registries
var (
	registryMu         sync.RWMutex
	predicateRegistry  = make(map[string]PredicateMetadata)
	entityTypeRegistry = make(map[string]EntityTypeMetadata)
)

// Option is a functional option for configuring predicate registration.
type Option func(*PredicateMetadata)

// WithDescription sets the human-readable description of the predicate.
func WithDescription(desc string) Option {
	return func(m *PredicateMetadata) {
		m.Description = desc
	}
}

// WithDataType declares the pragmatic type of the object value. Pass one of
// the seven canonical constants — DataTypeString, DataTypeEntityID,
// DataTypeInt, DataTypeFloat, DataTypeBool, DataTypeDateTime, DataTypeJSON.
//
// It is NOT the Go type of the value: the serializer observes that directly,
// and the authoritative JSON round trip erases it anyway. Declare only what
// observation cannot recover — that an object is an entity reference, that a
// number is semantically whole, that a string holds a structured document.
//
// The parameter stays a plain string so existing call sites keep compiling,
// but any value outside the closed vocabulary panics at registration, naming
// the accepted set. Nothing is normalized: a legacy spelling is refused like
// any other non-canonical value, and the adopter migrates
// (see WithDataType in vocabulary/README.md). Declaring nothing is
// legal (ADR-107).
//
// Example:
//
//	Register("robotics.battery.cycles",
//	    WithDescription("Battery charge cycles"),
//	    WithDataType(DataTypeInt))
func WithDataType(dataType string) Option {
	return func(m *PredicateMetadata) {
		m.DataType = dataType
	}
}

// WithUnits carries measurement units as free-form DOCUMENTATION on the
// declaration. Examples: "percent", "meters", "celsius", "pascals".
//
// No framework path validates, normalizes, interprets, or honors the value —
// unlike WithDataType, which is honored at export. Saying so is a smaller
// promise than the field's presence beside DataType currently implies, and it
// is one the framework actually keeps.
func WithUnits(units string) Option {
	return func(m *PredicateMetadata) {
		m.Units = units
	}
}

// WithRange describes valid values as free-form DOCUMENTATION on the
// declaration. Examples: "0-100", "-90 to 90", "positive" — three
// incompatible grammars, which is why nothing parses it.
//
// No framework path validates, normalizes, interprets, or honors the value.
// See WithUnits.
func WithRange(valueRange string) Option {
	return func(m *PredicateMetadata) {
		m.Range = valueRange
	}
}

// WithIRI sets the W3C/RDF equivalent IRI for standards compliance.
// This enables RDF/JSON-LD export and semantic web interoperability.
// Use constants from standards.go for common vocabularies.
//
// Examples:
//   - WithIRI(OWL_SAME_AS)
//   - WithIRI("http://schema.org/batteryLevel")
//   - WithIRI(SKOS_PREF_LABEL)
func WithIRI(iri string) Option {
	return func(m *PredicateMetadata) {
		m.StandardIRI = iri
	}
}

// WithAlias marks this predicate as representing an entity alias.
// Aliases are used for entity resolution and identity correlation.
//
// Parameters:
//   - aliasType: The semantic meaning (identity, alternate, external, communication, label)
//   - priority: Conflict resolution order (lower number = higher priority)
//
// Example:
//
//	Register("robotics.communication.callsign",
//	    WithAlias(AliasTypeCommunication, 0))  // Highest priority
func WithAlias(aliasType AliasType, priority int) Option {
	return func(m *PredicateMetadata) {
		m.IsAlias = true
		m.AliasType = aliasType
		m.AliasPriority = priority
	}
}

// WithInverseOf declares the inverse predicate name.
// The inverse predicate should also be registered with its own metadata,
// pointing back to this predicate as its inverse.
//
// Example:
//
//	Register("hierarchy.type.member",
//	    WithIRI(SkosBroader),
//	    WithInverseOf("hierarchy.type.contains"))
//
//	Register("hierarchy.type.contains",
//	    WithIRI(SkosNarrower),
//	    WithInverseOf("hierarchy.type.member"))
//
// Note: The registry stores the inverse relationship but does not auto-generate
// inverse triples at runtime. Applications can use GetInversePredicate() to
// look up the inverse name for display or reasoning purposes.
func WithInverseOf(inversePredicate string) Option {
	return func(m *PredicateMetadata) {
		m.InverseOf = inversePredicate
	}
}

// WithRuleOpaque marks the predicate as carrying free-form content
// that rules must not predicate on. The rule-validator rejects rule
// conditions whose `field` names a rule-opaque predicate at
// config-load time. See ADR-036 for the asymmetric-ownership rationale.
//
// Example:
//
//	Register("agent.todo.record",
//	    WithDescription("Free-form private todo record"),
//	    WithDataType(DataTypeString),
//	    WithRuleOpaque(true))
func WithRuleOpaque(opaque bool) Option {
	return func(m *PredicateMetadata) {
		m.RuleOpaque = opaque
	}
}

// WithSymmetric marks the predicate as symmetric (its own inverse).
// Symmetric predicates imply bidirectional relationships: if A relates to B,
// then B relates to A with the same predicate.
//
// Example:
//
//	Register("hierarchy.type.sibling",
//	    WithIRI(SkosRelated),
//	    WithSymmetric(true))
//
// When IsSymmetric is true, GetInversePredicate() returns the predicate itself.
// Do not set both WithSymmetric(true) and WithInverseOf() on the same predicate,
// and do not name a symmetric predicate as another's inverse: both are refused.
func WithSymmetric(symmetric bool) Option {
	return func(m *PredicateMetadata) {
		m.IsSymmetric = symmetric
	}
}

// WithWeight declares the predicate's salience weight, SIGNED: positive = more
// salient (boost), 0 = neutral, NEGATIVE = down-rank (demote). Lets a ranker
// prefer entities carrying salient facts — or push down structurally-
// identifiable noise (tests, generated code, mocks) that carries the same
// boosted predicates as the real thing — without a per-product weight table
// (ADR-062). The fusion
// ranker folds an entity's strongest boost and strongest demotion together, so
// a negative weight is a bounded reordering, never an exclusion.
//
// Example (demote tests below their impl, both carrying the same doc-comment
// salience):
//
//	Register("code.artifact.test", WithWeight(-1.5))
func WithWeight(weight float64) Option {
	return func(m *PredicateMetadata) {
		m.Weight = weight
	}
}

// Register adds a predicate's metadata to the process's one vocabulary, or fills
// in details an earlier registration left empty.
// This should be called during package initialization (init functions) by domain vocabularies.
//
// The predicate name must follow three-level dotted notation: domain.category.property
//
// A later registration of the same predicate keeps every detail it omits and
// fills every detail that is still empty. So a product can give a
// framework-registered predicate units, or an IRI it lacks, without repeating
// its declared roles (such as the label alias on dc.terms.title, which name
// lookup depends on). Repeating a registration changes nothing.
//
// A later registration cannot change a detail that is set. Register panics,
// naming the predicate, the first changed detail, the stored value and the
// refused one, and the registry stays as it was. An explicit empty value
// (WithRuleOpaque(false), WithWeight(0), WithDescription(""), …) over a set one
// is such a change; over an empty one it does nothing. Once a predicate is an
// alias, its type and its priority are both set, priority 0 included. A
// predicate that another names as its inverse cannot be given a different one,
// or be made symmetric, which would make it its own inverse.
//
// Example:
//
//	Register("robotics.battery.level",
//	    WithDescription("Battery charge level percentage"),
//	    WithDataType(DataTypeFloat),
//	    WithUnits("percent"),
//	    WithRange("0-100"),
//	    WithIRI("http://schema.org/batteryLevel"))
func Register(name string, opts ...Option) {
	parts, err := ParsePredicate(name)
	if err != nil {
		panic(fmt.Sprintf("register predicate %q: %v", name, err))
	}

	registryMu.Lock()
	defer registryMu.Unlock()

	// Start from the existing registration (zero value if absent), so a later one
	// that omits a field keeps the value already declared.
	stored := predicateRegistry[name]
	meta := stored
	meta.Projection = cloneProjectionSpec(meta.Projection)
	meta.Name = name
	meta.Domain = parts.Domain
	meta.Category = parts.Category

	for _, opt := range opts {
		opt(&meta)
	}
	if err := refusePredicateChange(stored, meta); err != nil {
		// An unknown data type over a registered one still lists the accepted ones.
		if typeErr := validateDataType(meta.DataType); typeErr != nil {
			err = fmt.Errorf("%w; %w", err, typeErr)
		}
		panic(fmt.Sprintf("register predicate %q: %v", name, err))
	}
	if err := validatePredicateMetadataLocked(meta); err != nil {
		panic(fmt.Sprintf("register predicate %q: %v", name, err))
	}

	predicateRegistry[name] = meta
}

// validatePredicateMetadataLocked validates relationships between metadata
// fields. The caller holds registryMu so an already-declared inverse can be
// checked without racing another registration.
//
// It is the ONE enforcement seam for the closed datatype vocabulary
// (ADR-107): Register reaches it after applying every option.
//
// It refuses a non-canonical datatype rather than rewriting one, so what an
// adopter declared is what the registry stores. Nothing here normalizes, which
// is why it takes the metadata by value: it has no reason to reach back into
// the caller's copy, and a pointer would invite one.
func validatePredicateMetadataLocked(meta PredicateMetadata) error {
	return validatePredicateMetadataIn(meta, predicateRegistry)
}

func validatePredicateMetadataIn(meta PredicateMetadata, reg map[string]PredicateMetadata) error {
	if err := validateDataType(meta.DataType); err != nil {
		return err
	}
	if meta.StandardIRI != "" {
		if err := validateNonEmptyIRI(meta.StandardIRI, "iri"); err != nil {
			return err
		}
	}
	if err := validateProjectionSpec(meta.Projection); err != nil {
		return err
	}

	if meta.InverseOf != "" {
		if _, err := ParsePredicate(meta.InverseOf); err != nil {
			return fmt.Errorf("inverse predicate %q: %w", meta.InverseOf, err)
		}
	}
	if meta.IsSymmetric && meta.InverseOf != "" {
		return fmt.Errorf("symmetric predicate cannot also declare inverse %q", meta.InverseOf)
	}
	if meta.IsAlias {
		if !validAliasType(meta.AliasType) {
			return fmt.Errorf("invalid alias type %q", meta.AliasType)
		}
	} else if meta.AliasType != "" || meta.AliasPriority != 0 {
		return fmt.Errorf("alias metadata requires IsAlias=true")
	}

	own := meta.inverse()
	if own == "" {
		return nil
	}
	if other, ok := reg[own]; ok && own != meta.Name {
		if other.IsSymmetric {
			return fmt.Errorf("inverse predicate %q is symmetric, so it is its own inverse, not that of %q", own, meta.Name)
		}
		if other.InverseOf != "" && other.InverseOf != meta.Name {
			return fmt.Errorf("inverse predicate %q points to %q, not %q", own, other.InverseOf, meta.Name)
		}
	}
	// A predicate that already names this one as its inverse must be the one named
	// here, or repeating its registration would be refused above.
	var conflicting string
	for name, other := range reg {
		if other.InverseOf == meta.Name && name != own && (conflicting == "" || name < conflicting) {
			conflicting = name
		}
	}
	if conflicting != "" && meta.IsSymmetric {
		return fmt.Errorf("cannot be symmetric: predicate %q already declares this one as its inverse", conflicting)
	}
	if conflicting != "" {
		return fmt.Errorf("cannot declare inverse %q: predicate %q already declares this one as its inverse",
			own, conflicting)
	}
	return nil
}

// inverse returns the predicate's inverse, which for a symmetric predicate is
// itself, or "" when it has none.
func (m PredicateMetadata) inverse() string {
	if m.IsSymmetric {
		return m.Name
	}
	return m.InverseOf
}

func validAliasType(aliasType AliasType) bool {
	switch aliasType {
	case AliasTypeIdentity, AliasTypeLabel, AliasTypeAlternate, AliasTypeExternal, AliasTypeCommunication:
		return true
	default:
		return false
	}
}

// GetPredicateMetadata retrieves metadata for a predicate from the registry.
// Returns nil if the predicate is not registered.
// This function is thread-safe and can be called concurrently.
func GetPredicateMetadata(predicate string) *PredicateMetadata {
	registryMu.RLock()
	defer registryMu.RUnlock()

	if meta, exists := predicateRegistry[predicate]; exists {
		// Return a copy to prevent external modification
		metaCopy := meta
		metaCopy.Projection = cloneProjectionSpec(meta.Projection)
		return &metaCopy
	}

	return nil
}

// LookupByIRI returns a newly allocated slice of all canonical 3-part dotted
// predicates registered with StandardIRI equal to iri, sorted in
// lexicographical order, or nil when iri is empty or no predicate is registered
// for iri.
func LookupByIRI(iri string) []string {
	if iri == "" {
		return nil
	}

	registryMu.RLock()
	defer registryMu.RUnlock()

	var matches []string
	for name, meta := range predicateRegistry {
		if meta.StandardIRI == iri {
			matches = append(matches, name)
		}
	}
	if len(matches) == 0 {
		return nil
	}
	sort.Strings(matches)
	return matches
}

// ListRegisteredPredicates returns a list of all registered predicate names.
// Useful for debugging and introspection.
func ListRegisteredPredicates() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()

	predicates := make([]string, 0, len(predicateRegistry))
	for name := range predicateRegistry {
		predicates = append(predicates, name)
	}
	return predicates
}

// DiscoverAliasPredicates discovers all predicates marked as aliases in the registry.
// Returns a map of predicate name to priority (lower number = higher priority).
// Used by AliasIndex to determine which predicates to index.
//
// If no alias predicates are registered, returns an empty map.
// Applications must register their domain-specific alias predicates using Register().
func DiscoverAliasPredicates() map[string]int {
	registryMu.RLock()
	defer registryMu.RUnlock()

	aliasPredicates := make(map[string]int)

	for name, meta := range predicateRegistry {
		if meta.IsAlias && meta.AliasType.CanResolveToEntityID() {
			aliasPredicates[name] = meta.AliasPriority
		}
	}

	return aliasPredicates
}

// DiscoverLabelPredicates discovers all predicates marked as human-readable
// labels (AliasTypeLabel) in the registry. Returns predicate name → priority
// (lower number = higher salience).
//
// These are the display-name predicates the alias index deliberately EXCLUDES
// (labels are ambiguous for ID resolution — CanResolveToEntityID is false for
// AliasTypeLabel), and are exactly what the name index keys on for
// name→ranked-IDs lookup. Applications register their own label predicates via
// Register(pred, WithAlias(AliasTypeLabel, priority)), the same mechanism as
// aliases. Empty when none are registered.
func DiscoverLabelPredicates() map[string]int {
	registryMu.RLock()
	defer registryMu.RUnlock()

	labelPredicates := make(map[string]int)

	for name, meta := range predicateRegistry {
		if meta.IsAlias && meta.AliasType == AliasTypeLabel {
			labelPredicates[name] = meta.AliasPriority
		}
	}

	return labelPredicates
}

// GetInversePredicate returns the inverse predicate name, if defined.
// Returns an empty string if no inverse is defined for the given predicate.
//
// For symmetric predicates (IsSymmetric=true), returns the predicate itself
// since symmetric predicates are their own inverse.
//
// Example:
//
//	GetInversePredicate("hierarchy.type.member")   // Returns "hierarchy.type.contains"
//	GetInversePredicate("hierarchy.type.sibling")  // Returns "hierarchy.type.sibling" (symmetric)
//	GetInversePredicate("sensor.temperature.celsius")  // Returns "" (no inverse)
func GetInversePredicate(predicate string) string {
	registryMu.RLock()
	defer registryMu.RUnlock()

	meta, exists := predicateRegistry[predicate]
	if !exists {
		return ""
	}

	return meta.inverse()
}

// IsRuleOpaque reports whether a predicate is marked rule-opaque.
// Returns false for unregistered predicates so that vocabulary
// registration is the only path to opacity — undeclared predicates
// stay rule-matchable by default. See ADR-036.
func IsRuleOpaque(predicate string) bool {
	registryMu.RLock()
	defer registryMu.RUnlock()

	meta, exists := predicateRegistry[predicate]
	if !exists {
		return false
	}
	return meta.RuleOpaque
}

// ClearRegistry clears all registered predicates and entity types.
// This is primarily useful for testing.
func ClearRegistry() {
	registryMu.Lock()
	defer registryMu.Unlock()
	predicateRegistry = make(map[string]PredicateMetadata)
	entityTypeRegistry = make(map[string]EntityTypeMetadata)
}

// SnapshotRegistry captures the current registry state and returns a
// restore function. Intended for tests that register predicates
// transiently and need to undo without leaving stub entries behind.
//
// Example:
//
//	defer vocabulary.SnapshotRegistry()()
//	vocabulary.Register("test.foo.bar", ...)
//	// test runs; deferred restore reverts the registry to its pre-test state.
func SnapshotRegistry() func() {
	registryMu.RLock()
	savedPredicates := make(map[string]PredicateMetadata, len(predicateRegistry))
	for k, v := range predicateRegistry {
		v.Projection = cloneProjectionSpec(v.Projection)
		savedPredicates[k] = v
	}
	savedEntityTypes := make(map[string]EntityTypeMetadata, len(entityTypeRegistry))
	for k, v := range entityTypeRegistry {
		savedEntityTypes[k] = cloneEntityTypeMetadataValue(v)
	}
	registryMu.RUnlock()

	return func() {
		registryMu.Lock()
		restoredPredicates := make(map[string]PredicateMetadata, len(savedPredicates))
		for k, v := range savedPredicates {
			v.Projection = cloneProjectionSpec(v.Projection)
			restoredPredicates[k] = v
		}
		restoredEntityTypes := make(map[string]EntityTypeMetadata, len(savedEntityTypes))
		for k, v := range savedEntityTypes {
			restoredEntityTypes[k] = cloneEntityTypeMetadataValue(v)
		}
		predicateRegistry = restoredPredicates
		entityTypeRegistry = restoredEntityTypes
		registryMu.Unlock()
	}
}
