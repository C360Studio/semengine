# rule-definitions Specification Delta

## MODIFIED Requirements

### Requirement: Built-in actions refuse settings they do not read

Each built-in type SHALL refuse at load a body key neither the core nor it reads, naming key, position, rule and
source: `add_triple` and `update_triple` read `subject`, `predicate`, `object`; `remove_triple` `subject`,
`predicate`; `publish` `subject`, `properties`. `publish` SHALL refuse a declared subject every publish refuses; triple
types an undeclared predicate, and any action with triple writes off, saying the rule processor writes no triples;
`max_iterations` SHALL be 0 or more.

#### Scenario: A misspelt setting

- **WHEN** an `add_triple` action carries `predicat`
- **THEN** `Load` fails naming `predicat`, the position, the rule and the source

#### Scenario: A setting nothing acts on

- **WHEN** an `add_triple` action carries `ttl`, an `update_triple` action `properties`, or a `remove_triple` action
  `object`
- **THEN** `Load` fails naming that key, the position, the rule and the source

#### Scenario: Reserved subject and dynamic predicate

- **WHEN** a `publish` action declares `user.response.x`, `$KV.ENTITY_STATES.$entity.id`, `graph.mutation.x`, `a..b` or
  no subject, or an `add_triple` predicate holds `$`
- **THEN** `Load` fails naming the cause

#### Scenario: A subject a template starts

- **WHEN** a `publish` action declares `$message.topic`
- **THEN** `Load` accepts it, and the filled subject is checked when the action runs

#### Scenario: Triple writes off

- **WHEN** a rule with an `add_triple` action is loaded with a set built with triple writes off
- **THEN** `Load` fails naming the position, the rule and the source, and saying the rule processor writes no triples
