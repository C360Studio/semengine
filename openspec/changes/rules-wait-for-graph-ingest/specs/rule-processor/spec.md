# Delta: rule-processor

## ADDED Requirements

### Requirement: A pack that can write the graph waits for graph-ingest at Start

When an enabled rule of the live set `Start` finds can write the graph, `Start` SHALL take no input and start no cron
rule before graph-ingest has answered a request. Only a reply from graph-ingest SHALL count as an answer, and not one
that refuses the request as transient. A request that gets no reply SHALL NOT count, whatever the class of its error.

#### Scenario: graph-ingest answers later than the rule processor starts

- **WHEN** the processor starts over a stored entity its graph-writing rule matches, while graph-ingest has no
  responder and then refuses requests as not started
- **THEN** no rule fires until graph-ingest answers, and the rule then fires once for the entity

#### Scenario: A firing cap reached before a restart

- **WHEN** graph integration is on, a rule with `rerun_on_recovery` whose only action is a `publish` with
  `max_iterations` 1 has published for an entity, and the processor restarts before graph-ingest answers
- **THEN** once graph-ingest answers, the entity holds the `rule.action.capped` statement once, and nothing is published
  again

#### Scenario: A stored rule writes the graph

- **WHEN** the pack's file rules cannot write the graph, a rule stored for it can, and the config manager and then the
  processor start before graph-ingest answers
- **THEN** no rule fires until graph-ingest answers, and the stored rule's statement is then written

#### Scenario: A first graph-writing rule applied live

- **WHEN** no enabled rule could write the graph as `Start` began, and one that can is applied before graph-ingest
  answers
- **THEN** it is not waited for, and a graph write it makes before the answer can be lost

### Requirement: Which rules can write the graph

For the wait at `Start`, a rule SHALL count as able to write the graph when any of its action lists holds a triple,
reconcile or workflow action. With `enable_graph_integration` on it SHALL also count when a list holds a product's
action type or, for a rule other than a cron rule, any action whose `max_iterations` is omitted or above 0. A pack with
no such enabled rule SHALL NOT wait.

#### Scenario: A pack that only publishes, with graph integration on

- **WHEN** graph integration is on and an enabled entity rule holds one `publish` that omits `max_iterations`
- **THEN** `Start` waits for graph-ingest

#### Scenario: A pack that cannot write the graph

- **WHEN** every action of the enabled rules is a `publish` or an `update_kv`, and graph integration is off, or each has
  `max_iterations` 0, or each rule is a cron rule
- **THEN** `Start` sends graph-ingest no request and does not wait

### Requirement: The wait for graph-ingest is limited

`Start` SHALL stop asking after `startup_attempts` × `startup_interval_ms`, or 15 s for a pack with no entity input. It
SHALL then log one Warn with the pack and the measured time, add one to
`semengine_rule_starts_without_graph_ingest_total{pack_id}` and go on. A `Start` whose context ends during the wait
SHALL fail, classified transient, and hold nothing. Neither ends a request held by a write the server is not reading
(ADR-112).

#### Scenario: graph-ingest never answers

- **WHEN** the processor starts with a graph-writing rule and nothing answers within the limit
- **THEN** `Start` succeeds after the limit with one Warn naming the pack and one count, and the pack's rules are
  evaluated

#### Scenario: The start is given up during the wait

- **WHEN** the context given to `Start` ends while it waits for graph-ingest
- **THEN** `Start` fails, classified transient, and the processor holds nothing
