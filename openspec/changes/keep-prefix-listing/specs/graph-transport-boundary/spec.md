# graph-transport-boundary Specification Delta

## ADDED Requirements

### Requirement: A continued prefix page is cut from the kept listing

graph-ingest SHALL keep the sorted key listing of a `prefix` or `prefixIDs` request, by the prefix or pattern asked for,
when it names two keys or more and fits the bounds below. A request with a cursor SHALL be answered from the kept
listing without listing keys again; when none is kept, it SHALL list the keys and go on after its cursor. The cursor's
format SHALL NOT depend on whether a listing is kept.

#### Scenario: A walk to the end

- **WHEN** a caller follows the cursor of `prefix` or `prefixIDs`, by prefix or by pattern, to the end within a minute
- **THEN** the keys are listed once (`TestIntegration_ContinuedPagesListOnce`)

#### Scenario: The kept listing is lost

- **WHEN** graph-ingest restarts, or the listing is dropped, between two pages
- **THEN** the next page goes on from the same cursor, and each entity that existed throughout is on exactly one page
  (`TestIntegration_WalkGoesOnAfterRestart`)

### Requirement: A first prefix page always lists the keys

A `prefix` or `prefixIDs` request without a cursor SHALL list the keys, whether or not a listing is kept.

#### Scenario: A first page after a write

- **WHEN** a listing is kept for a prefix, an entity is created under it, and a request without a cursor follows
- **THEN** the reply counts and shows the entity (`TestFirstPageListsAgain`)

### Requirement: A kept listing is never older than its caller's first page

A request with a cursor SHALL NOT be answered from a listing that started before its caller's first page was asked for.
Of several listings of one prefix or pattern, only the one that started last SHALL be kept.

#### Scenario: An older listing ends after a newer one

- **WHEN** two callers list one prefix, the later one ends first, and the earlier one ends after it, whether or not the
  later one was kept, has expired or was pushed out
- **THEN** the later caller's next page does not use the earlier listing (`TestKeptListingNeverOlderThanFirstPage`)

### Requirement: Kept listings are bounded

A listing SHALL be kept for at most one minute from its start. All kept listings together SHALL take at most 64 MiB, each
key counted as its length plus 48 bytes; to make room, the oldest SHALL be dropped. A listing that alone is over the limit
SHALL NOT be kept, and its pages SHALL be answered by listing again. Each request with a cursor that lists the keys SHALL
be counted in `semengine_graph_ingest_prefix_relistings_total`.

#### Scenario: A listing grows too old

- **WHEN** a minute has passed since a kept listing started
- **THEN** no page uses it, and its memory is freed without another request (`TestExpiredListingIsFreed`)

#### Scenario: A prefix over the limit

- **WHEN** the keys under a prefix take more than 64 MiB and a caller pages it
- **THEN** every page is answered, none is kept, and the counter rises by one for each page after the first
  (`TestListingOverLimitIsNotKept`)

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
