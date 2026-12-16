# Delta: vocabulary-packs

## ADDED Requirements

### Requirement: A later registration fills a field and cannot change one

A process SHALL have one vocabulary. When a predicate is already registered, `vocabulary.Register` and
`vocabulary.RegisterPack` SHALL keep each field the new registration does not give, SHALL fill a field whose stored
value is empty, and SHALL refuse a value different from a stored non-empty one, zero values given to `Register`
included. Once a predicate is an alias, its alias type and priority both count as set.

#### Scenario: Filling an empty field

- **WHEN** `ops.alert.status` is registered with a description only and later with `WithIRI` only
- **THEN** its metadata holds both the description and the IRI

#### Scenario: Clearing a set field

- **WHEN** a predicate registered with `WithRuleOpaque(true)` is registered again with `WithRuleOpaque(false)`
- **THEN** `Register` panics and the predicate stays opaque

#### Scenario: Registering the same thing again

- **WHEN** the same pack, or the same `Register` call, is registered twice
- **THEN** the second succeeds and the registry is unchanged

### Requirement: A refused change names the field and both values

A refused change SHALL name the predicate, the first changed field, the stored value and the refused value, also when
the new value would fail a check against other registered predicates, and SHALL leave the registry unchanged.
`vocabulary.Register` SHALL report it by panicking and `vocabulary.RegisterPack` by returning an error.

#### Scenario: Changing a set field in code

- **WHEN** a predicate registered with data type `int` is registered again with data type `float`
- **THEN** `Register` panics with a message that contains the predicate, `data_type`, `int` and `float`, and
  `GetPredicateMetadata` still answers `int`

#### Scenario: Changing a set field in a pack

- **WHEN** a pack with a prefix, a new predicate and a predicate whose IRI differs from the registered one is
  registered
- **THEN** `RegisterPack` returns an error that names the predicate, `iri` and both values, and the new predicate and
  the prefix are not registered

#### Scenario: Changing an inverse to one that is taken

- **WHEN** `ops.rel.a` has inverse `ops.rel.b`, `ops.rel.c` has inverse `ops.rel.d`, and `ops.rel.a` is registered
  with inverse `ops.rel.c`, in code or in a pack
- **THEN** the refusal names `ops.rel.a`, `inverse_of`, `ops.rel.b` and `ops.rel.c`, and `ops.rel.a` still has inverse
  `ops.rel.b`

### Requirement: A new inverse cannot break a declared pair

When a registered predicate names another as its inverse, `vocabulary.Register` and `vocabulary.RegisterPack` SHALL
refuse to give that other predicate a different inverse, naming both predicates and leaving the registry unchanged, so
that the earlier registration can be repeated.

#### Scenario: The earlier pack stays safe to repeat

- **WHEN** a pack gives `ops.rel.a` the inverse `ops.rel.b`, a second gives `ops.rel.b` the inverse `ops.rel.c`, and
  the first is registered again
- **THEN** the second is refused and the repeat succeeds

### Requirement: An entity type's description and class IRI cannot be changed

A registration whose description or class IRI differs from the stored non-empty one SHALL be refused, naming the
entity type, the field and both values and leaving the registry unchanged: `vocabulary.RegisterEntityType` SHALL
panic and `vocabulary.RegisterPack` SHALL return an error.

#### Scenario: A second class IRI is refused

- **WHEN** `uxs.uas` has a class IRI and is registered again with another class IRI, in code or in a pack
- **THEN** the registration is refused, naming `uxs.uas`, `class_iri` and both IRIs, and `LookupEntityTypesByClassIRI`
  still finds `uxs.uas` by the first

## MODIFIED Requirements

### Requirement: Reverse IRI index follows predicate amendment

Giving a predicate registered without an IRI its first one through `WithIRI` SHALL add it to the reverse index, and
amending without `WithIRI` SHALL preserve the existing `StandardIRI` mapping. A refused change of IRI SHALL leave the
index as it was.

#### Scenario: Amending IRI updates reverse lookup

- **WHEN** `ops.alert.status` is registered without an IRI, then with `WithIRI("http://example.org/v1/status")`, and
  a third registration with `WithIRI("http://example.org/v2/status")` is refused
- **THEN** `LookupByIRI("http://example.org/v1/status")` returns `[]string{"ops.alert.status"}` and
  `LookupByIRI("http://example.org/v2/status")` returns `nil`

### Requirement: Entity-type registration panics on bad input and merges on amend

`vocabulary.RegisterEntityType(domainType string, opts ...EntityTypeOption)` SHALL panic on an invalid `domain.type`
key or an option with an empty or whitespace-containing IRI, and SHALL otherwise register or amend
`EntityTypeMetadata`, preserving existing fields and adding new `Superclasses` without duplicates.

#### Scenario: Invalid registration input panics

- **WHEN** `RegisterEntityType` is called with the key `"onlyone"` or with an option whose IRI is empty
- **THEN** it panics

#### Scenario: A second superclass is added

- **WHEN** `uxs.uas` has one superclass and is registered again with another
- **THEN** its metadata lists both, in registration order

### Requirement: Projection metadata attaches to predicates by deep copy

`vocabulary.WithProjection(spec ProjectionSpec)` SHALL attach an ordered slice of `ProjectionStep` entries to
`PredicateMetadata.Projection`, panicking at registration if `spec.Validate()` returns an error.
`GetPredicateMetadata` SHALL return a deep copy of `Projection`, and amending a predicate without `WithProjection`
SHALL preserve its existing `Projection`.

#### Scenario: Projection metadata survives registration and amend

- **WHEN** a predicate is registered with a two-step `ProjectionSpec` (linking an entity to a `cco:ActOfMeasuring`
  node and a literal value predicate) and no description, and then amended with `WithDescription`
- **THEN** `GetPredicateMetadata` returns a deep copy of the two-step `ProjectionSpec` along with the description

### Requirement: Pack registration fails closed

`vocabulary.RegisterPack` SHALL validate the `PackSpec` via `PackSpec.Validate()`, verify cross-pack inverse
consistency and that no entry contradicts a registered one, and run any configured prefix registrar before mutating
registry state; if any entry or batch prefix registration is invalid, `RegisterPack` SHALL return an error and leave
the vocabulary and prefix registries unchanged.

#### Scenario: Invalid entry in a pack leaves registry unchanged

- **WHEN** `RegisterPack` is called with a `PackSpec` whose first predicate is valid and whose second predicate,
  entity type, or late prefix binding is invalid
- **THEN** `RegisterPack` returns an error and neither the first predicate nor any earlier prefix in the pack is
  registered
