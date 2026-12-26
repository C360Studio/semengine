# Delta: graph-query

## MODIFIED Requirements

### Requirement: A failed semantic fallback is named

searchGraph SHALL wait for the embedding search at most `query_timeout_ms` or 4 seconds, whichever is less, the bound
`mergedSearch` has. When the embedding search is refused, broken, or does not answer within that wait, searchGraph SHALL
answer the word list in its own order, each match with `word_rank` only, with `merge` `honoured` false, the refusal's
`code` and its message as `reason`. It SHALL never refuse the request for it.

#### Scenario: The fallback fails

- **WHEN** the embedding search is refused
- **THEN** the reply holds the word answer and `merge` not honoured with the refusal's code and message
  (`TestSearchGraphNamesAFailedMerge`)

#### Scenario: The fallback runs out of time

- **WHEN** `query_timeout_ms` is below 4000 and the embedding search does not answer within it
- **THEN** the reply holds the word answer and `merge` not honoured, with code `internal`
  (`TestSearchGraphMergeTimeoutKeepsWordAnswer`)

#### Scenario: A slow embedding search and a caller on the default timeout

- **WHEN** `query_timeout_ms` is 15000 and the embedding search has not answered 4 seconds after it was sent
- **THEN** a caller on natsclient's default timeout receives the word answer with `merge` not honoured, with code
  `internal` (`TestSearchGraphEmbeddingWaitBound`)
