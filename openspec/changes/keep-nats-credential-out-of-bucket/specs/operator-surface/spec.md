# Delta: operator-surface

## ADDED Requirements

### Requirement: The message logger's KV routes refuse a configuration bucket

`kv/{bucket}` and `kv/{bucket}/watch` SHALL answer 403, before any lookup, for a name that is `semengine_config_`
followed by at least one character: a deployment's configuration bucket, whose settings can hold secrets. The answer
SHALL be the same whether or not the bucket exists.

#### Scenario: The deployment's own configuration bucket

- **WHEN** either route is asked for `semengine_config_acme_dep`, which exists and holds a `nats` key
- **THEN** the answer is 403, holds no stored value, and opens no stream

#### Scenario: Another bucket

- **WHEN** the query is asked for an existing bucket outside that family
- **THEN** it answers 200 with the bucket's entries
