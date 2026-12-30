# graph-transport-boundary Specification Delta

## ADDED Requirements

### Requirement: Prefix pages hold every entity that exists throughout

When a caller follows the cursor of `graph.ingest.query.prefix` or `graph.ingest.query.prefixIDs` from the first page to
the end, an entity under the prefix that exists from the first page's request to the last page's reply SHALL be on
exactly one page. An entity created or deleted in between MAY be on one page or on none.

#### Scenario: Entities are overwritten while a caller pages

- **WHEN** a caller follows the cursor to the end while every entity under the prefix is overwritten
- **THEN** each entity is on exactly one page, for `prefix` and for `prefixIDs`
  (`TestIntegration_PrefixPagesHoldEveryEntityThroughout`)
