# graph-transport-boundary Specification Delta

## ADDED Requirements

### Requirement: A continued prefix page is cut from the kept listing

graph-ingest SHALL keep at most one sorted key listing for each verb, `prefix` or `prefixIDs`, and each prefix or pattern
asked for. A request with a cursor SHALL be answered from its pair's listing, without listing keys again, while that
listing is available. Otherwise it SHALL list the keys and go on strictly after its cursor. The cursor's format SHALL NOT
depend on whether a listing is kept.

#### Scenario: A walk to the end

- **WHEN** a caller follows the cursor of `prefix` or `prefixIDs`, by prefix or by pattern, to the end, and its listing
  stays available
- **THEN** the keys are listed once (`TestIntegration_ContinuedPagesListOnce`)

#### Scenario: Both verbs walk one prefix at once

- **WHEN** both verbs start listing one prefix, the first to finish asks for its next page while the other is still
  listing, both walks continue to the end, and both listings fit and stay available
- **THEN** the keys are listed once for each verb (`TestStaggeredVerbsListOnceEach`)

#### Scenario: The kept listing is lost

- **WHEN** graph-ingest restarts, or the listing is dropped, between two pages
- **THEN** the next page goes on from the same cursor, and each entity that existed throughout is on exactly one page
  (`TestIntegration_WalkGoesOnAfterRestart`)

### Requirement: A first prefix page always lists the keys

A `prefix` or `prefixIDs` request without a cursor SHALL list the keys, whether or not a listing is kept. It SHALL
replace the listing kept for its verb and prefix or pattern, and that one SHALL NOT be used again, even when the new one
cannot be kept. So no later page is cut from a listing older than its caller's first page.

#### Scenario: A first page after a write

- **WHEN** a listing is kept for a prefix, an entity is created under it, and a request without a cursor follows
- **THEN** the reply counts and shows the entity (`TestFirstPageListsAgain`)

#### Scenario: The new listing cannot be kept

- **WHEN** a listing is kept, and a first page of the same verb and prefix lists more than the budget holds
- **THEN** the next page lists the keys again and does not use the earlier listing (`TestKeptListings`)

### Requirement: Kept listings have an age and a budget

A listing SHALL be available for at most one minute from its start. The kept listings of both verbs together SHALL stay
within an accounting budget of 64 MiB, each key counted as its length plus 48 bytes; to make room, the oldest SHALL be
dropped. A listing that alone is over the budget, or that names fewer than two keys, SHALL NOT be kept.

#### Scenario: A listing grows too old

- **WHEN** a minute has passed since a kept listing started
- **THEN** no page uses it, and it is freed without another request (`TestExpiredListingIsFreed`)

#### Scenario: A prefix over the budget

- **WHEN** the keys under a prefix count for more than 64 MiB and a caller pages it
- **THEN** every page is answered, and each one lists the keys (`TestListingOverBudgetIsNotKept`)

### Requirement: Continued pages may miss changes made after the first page

An entity created after the kept listing started MAY be missing from later pages. `graph.ingest.query.prefixIDs` MAY
return the ID of an entity deleted since. `graph.ingest.query.prefix` SHALL leave such an entity out, and a page whose
entities were all deleted SHALL hold none and SHALL still carry `next_cursor` when keys follow. An entity that a page of
`prefix` holds SHALL be as stored when the page was read.

#### Scenario: Entities are deleted after the first page

- **WHEN** every entity of the second page is deleted after the first page was served, and a third page follows
- **THEN** `prefix` answers the second page with no entities and a `next_cursor`, and following it reaches the end
  (`TestIntegration_PageAfterDeletes`)

## MODIFIED Requirements

### Requirement: A prefix page names its total

A `graph.ingest.query.prefix` reply SHALL carry `total`, the number of distinct keys in the key listing the page was cut
from, before the cursor and before any limit, on every path. It SHALL be counted in the byte fit. It is true as listed,
and pages cut from one kept listing name the same `total`. A key the listing repeats SHALL appear once in `total` and at
most once across pages.

#### Scenario: A later page

- **WHEN** a group of N entities is read on its second page, or on a page the byte fit trimmed
- **THEN** `total` is N (`TestPrefixPageNamesItsTotal`)

#### Scenario: The listing repeats a key

- **WHEN** the key listing holds one key twice
- **THEN** the page holds that entity once, and `total` counts it once
