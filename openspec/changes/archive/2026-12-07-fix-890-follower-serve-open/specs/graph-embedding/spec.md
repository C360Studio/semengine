# Delta: graph-embedding

## MODIFIED Requirements

### Requirement: graph-embedding runs only with a product's embedder

graph-embedding SHALL embed with the `embedding.Embedder` a product registers through `RegisterWithEmbedder` under a
non-empty name, which SHALL be the type part of the dedup identity. A factory registered by plain `Register` SHALL
refuse construction, class invalid, naming `RegisterWithEmbedder` and tier 1. graph-embedding SHALL refuse at
construction an unknown config key, `embedder_type` among them, and a negative startup wait, naming the key, and SHALL
import no provider module.

#### Scenario: No embedder registered

- **WHEN** graph-embedding is created from a registry filled by `Register`
- **THEN** construction fails invalid, naming `RegisterWithEmbedder` and tier 1 (`TestRegisterWithoutEmbedderRefuses`)

#### Scenario: A product's embedder

- **WHEN** a product registers graph-embedding with its embedder and an entity with text is written
- **THEN** the entity's record is generated from that embedder's vector, `search` embeds the query with it and
  replies the registered name as `embedder_type` (`TestProductEmbedderIsUsed`)

#### Scenario: A removed key

- **WHEN** the config holds `batch_size` or `embedder_type`
- **THEN** construction fails naming the key (`TestConfigRefusesUnknownKey`)

#### Scenario: A negative startup wait

- **WHEN** the config holds `"startup_attempts": -1` or `"startup_interval_ms": -1`
- **THEN** construction fails invalid, naming that key (`TestConfigRefusesNegativeStartupWait`)
