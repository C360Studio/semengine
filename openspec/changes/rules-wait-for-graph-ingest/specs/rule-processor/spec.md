# Delta: rule-processor

## ADDED Requirements

### Requirement: A pack that writes the graph waits for graph-ingest at Start

When an enabled rule of the pack holds an action that can write the graph, `Start` SHALL open no input and start no
cron rule before graph-ingest has answered a request. Such an action is a triple, reconcile or workflow action, or a
product's action type when `enable_graph_integration` is on. A request that finds no responder, times out or is refused
as transient SHALL NOT count as an answer.

#### Scenario: graph-ingest answers later than the rule processor starts

- **WHEN** the processor starts over a stored entity its graph-writing rule matches, while graph-ingest has no
  responder and then refuses requests as not started
- **THEN** no rule fires until graph-ingest answers, and the rule then fires once for the entity

#### Scenario: A pack that only publishes

- **WHEN** every enabled rule of the pack holds only `publish` and `update_kv` actions
- **THEN** `Start` sends graph-ingest no request and does not wait

### Requirement: The wait for graph-ingest is limited

The wait SHALL end after `startup_attempts` × `startup_interval_ms`, or after 15 s for a pack with no entity input.
`Start` SHALL then log one Warn naming the pack and go on. A `Start` whose context ends during the wait SHALL fail,
classified transient, and hold nothing.

#### Scenario: graph-ingest never answers

- **WHEN** the processor starts with a graph-writing rule and nothing answers within the limit
- **THEN** `Start` succeeds after the limit with one Warn naming the pack, and the pack's rules are evaluated

#### Scenario: The start is given up during the wait

- **WHEN** the context given to `Start` ends while it waits for graph-ingest
- **THEN** `Start` fails, classified transient, and the processor holds nothing
