# Proposal: fix-921-gateway-error-codes

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:d0c9c4ecde22

Track: `quick`. No spec Requirement is added and one capability changes: `graph-gateway`'s Requirement "Refusals
keep their class and code" gains one sentence and two scenarios. Closes #921. Milestone `v0.1.0-alpha.16`, last in
its order.

## Why

Issue #921 asks two things of the gateway. First, a classified refusal keeps its code in `errors[].extensions.code`.
That already holds on `main` and at `v0.1.0-alpha.15`: `execute` builds the error with message and path only
(`gateway/graph-gateway/execute.go:74-75`), but `serveGraphQL` passes every error through `classify`
(`gateway/graph-gateway/component.go:176`, `:190-200`), which sets `class` and, when the refusal has one, `code`. A
test stubbing graph-query's `pathSearch` with a transient `index_not_ready` refusal passes on the base. Nothing pins
that code, which semmachina's retry reads; only the not-found code has a test.

Second, an unclassified failure must not leak internals. That does not hold. A responder failing with a plain error
reaches the requester as class `fatal`, no code, its text unchanged (`natsclient/errors.go:365-385`), and the gateway
publishes the text: a stub failing with `internal-detail-marker /var/lib/graph` answers
`{"message":"internal-detail-marker /var/lib/graph",...,"extensions":{"class":"fatal"}}` on the base commit.

## What changes

- `ask` (`gateway/graph-gateway/resolve.go`) turns a responder failure with class `fatal` and no code into
  `request to <subject> failed`, class `fatal`, no code, and logs the responder's text with the subject at warn
  through the logger the component is given. Every other refusal keeps class, code, detail and message as it
  arrived; the subject and path diagnostics the spec names (no responder, timeout, unfit reply) are unchanged.
- Two integration tests: `TestIndexNotReadyRefusalCarriesCode` (HTTP 200, `data.pathSearch` null, extensions
  `{class: transient, code: index_not_ready}`) and `TestUnclassifiedFailureDisclosesNoDetail` (HTTP 200,
  `data.pathSearch` null, extensions `{class: fatal}` with no code, a message naming the subject, and the marker
  absent from the whole HTTP answer). The second fails on the base.
- The spec delta and the gateway README's answers table gain that case.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **For a plain responder failure, keep HTTP 200, the null root field and class `fatal` with no code, and answer a
  public message that does not disclose the responder's text.** Recommended: #921's acceptance; the failure is
  recognised as class `fatal` with no code, which is what a plain error becomes on the wire. Other option: none; the
  owner may instead narrow #921 on the issue.
- **The responder's text goes to the gateway's log at warn.** Recommended: graph-query's responder does not log a
  handler error (`natsclient/request.go:271-285`), so without it the text is seen nowhere. Other option: drop it.
- **A coded `internal` refusal from graph-query keeps its text here.** Recommended: the ruling limits this change to
  the plain-failure boundary; it is filed as #928. Other option: widen this change to cover it.

## Impact

`gateway/graph-gateway/{resolve.go,component.go}` (one branch, one logger field), its integration test file, README
and the spec delta. No exported symbol, `go.mod`, subject or configuration change. No other open pull request touches
these files.
