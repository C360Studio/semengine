# Proposal: fix-921-gateway-error-codes

Approved-by:

Track: `quick`. No spec Requirement is added and one capability changes: `graph-gateway` gains two scenarios under
its existing Requirement "Refusals keep their class and code". Closes #921. Milestone `v0.1.0-alpha.16`, last in its
order.

## Why

Issue #921 says the gateway drops a classified refusal's code, so a `pathSearch` refused `index_not_ready` while
graph-index warms up reaches a caller without `errors[].extensions.code`. The premise does not hold on `main` or at
`v0.1.0-alpha.15`. `execute` builds the error with message and path only (`gateway/graph-gateway/execute.go:74-75`),
but before the answer is written `serveGraphQL` passes every error through `classify`
(`gateway/graph-gateway/component.go:176`, `:190-200`), which sets `extensions.class` and, when the refusal has one,
`extensions.code`. The review that reported it traced `execute.go` alone. A test stubbing graph-query's `pathSearch`
verb with a transient `index_not_ready` refusal passes on the base commit: the answer is HTTP 200,
`data.pathSearch` null, `extensions` `{"class":"transient","code":"index_not_ready"}`. Only the not-found code has a
test today (`TestClassifiedRefusalCarriesClassAndCode`); nothing pins `index_not_ready`, the code semmachina's
retry reads, or a failure that carries no code.

## What changes

- Two integration tests in `gateway/graph-gateway/gateway_integration_test.go`, each seen to fail against a mutant
  of `classify`: `TestIndexNotReadyRefusalCarriesCode` (the warm-up refusal above) and
  `TestUnclassifiedFailureCarriesNoCode` (a responder failing with a plain error answers `extensions`
  `{"class":"fatal"}`, no `code`, so a caller does not take it for a retryable refusal).
- The two scenarios added to the `graph-gateway` spec, naming those tests.

No production code, subject, reply shape or configuration changes. semmachina needs no SemEngine upgrade for this:
the tag it pins already answers the code.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Tests and spec scenarios only; #921 closes on the merge.** Recommended: the behaviour the issue asks for is
  already there, and the tests make it a checked contract a consumer can rely on. Other option: close #921 on the
  owner's word with no pull request, leaving `index_not_ready` unpinned.
- **Messages stay as they are.** The gateway adds no extension and no detail to a failure that carries no class or
  code; a responder's own message still reaches the caller as today, as the spec's scenarios naming a subject or
  path require. Recommended: #921 asks for the code, not for new message text. Other option: answer a fixed text for
  every unclassified failure, which changes what callers see and is its own issue.

## Impact

One test file and the `graph-gateway` spec delta. No exported symbol, `go.mod` or doc change. No other open pull
request touches these files.
