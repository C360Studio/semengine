# rule-definitions Specification

## MODIFIED Requirements

### Requirement: The action handler set is built once

`NewHandlers(product, cfg)` SHALL be the one exported way to build the handler set `Load` and the executor take: the
nine built-in types, the product's map, and `cfg`, whose zero value writes no triples and has lifecycle actions off.
Its set SHALL hold no projection contracts; only the rule processor's unexported build adds the pack's. It SHALL
refuse, classified invalid and naming the type, a product name equal to a built-in name, an empty name or a nil
handler. `Load` SHALL refuse a set neither built.

#### Scenario: A product name reuses a built-in one

- **WHEN** `NewHandlers` is given a product handler named `publish`
- **THEN** it fails, classified invalid, naming `publish`

#### Scenario: No product handlers

- **WHEN** `NewHandlers` is given no product handlers
- **THEN** the set holds the nine built-in types and no other

#### Scenario: The processor's contracts are its own copy

- **WHEN** a caller changes a predicate of a contract after the rule processor's set was built from it
- **THEN** a reconcile action naming the original predicate still loads, and one naming the changed predicate is
  refused
- **AND** the test that verifies this is `TestReconcileCheck`

## ADDED Requirements

### Requirement: State and lifecycle built-ins refuse settings they do not read

Each state and lifecycle built-in type SHALL refuse at load a body key neither the core nor it reads, naming key,
position, rule and source: `reconcile_predicates` reads `subject`, `predicate`, `object`, `projection_contract`,
`projection_group`; `update_kv` `bucket`, `key`, `payload`, `merge`; `lifecycle_transition` `workflow`, `phase`,
`reason`, `set`; `lifecycle_complete` `workflow`; `lifecycle_fail` `workflow`, `reason`.

#### Scenario: A state setting nothing acts on

- **WHEN** a `reconcile_predicates` action carries `ttl`, or a `lifecycle_complete` action `reason`
- **THEN** `Load` fails naming that key, the position, the rule and the source
- **AND** the test that verifies this is `TestBuiltinCheck`

### Requirement: State built-ins refuse a body they cannot run

At load, `update_kv` SHALL refuse an empty `bucket` or `key` and a literal bucket `kvcatalog.CheckGenericWrite`
refuses; `reconcile_predicates` a contract, group and predicate that do not name a reconcile-mode group of the set's
contracts holding the predicate. Each refusal SHALL be classified invalid, naming the position, the rule, the source
and the cause.

#### Scenario: A KV write to a framework bucket

- **WHEN** a rule with an `update_kv` action whose bucket is `GRAPH_STATUS` is loaded
- **THEN** `Load` fails naming the position, the rule, the source, the bucket and its owner
- **AND** the test that verifies this is `TestBuiltinCheck`

#### Scenario: A target outside the contracts

- **WHEN** a rule's reconcile action names a group whose mode is append, or a predicate outside its group
- **THEN** `Load` fails, classified invalid, naming the position, the rule, the source and the cause
- **AND** the test that verifies this is `TestReconcileCheck`

### Requirement: Lifecycle built-ins are refused when the handler set has none

At load, the three `lifecycle_*` types SHALL be refused when the set was built with lifecycle actions off, naming the
position, the rule and the source, and saying the rule processor has no lifecycle manager.

#### Scenario: No lifecycle manager

- **WHEN** a rule with a `lifecycle_transition` action is loaded with a set built with lifecycle actions off
- **THEN** `Load` fails naming the position, the rule and the source, and saying the rule processor has no lifecycle
  manager
- **AND** the test that verifies this is `TestBuiltinCheck`
