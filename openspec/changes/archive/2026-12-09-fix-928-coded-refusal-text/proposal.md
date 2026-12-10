# Proposal: fix-928-coded-refusal-text

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:28d0f1365eab

Track: `quick`. No spec Requirement is added and one capability changes: `graph-gateway`'s Requirement "Refusals
keep their class and code" gains one sentence and one scenario. Closes #928. Milestone `v0.1.0-alpha.16`, after #921.

## Why

graph-query answers its own failures (a KV or NATS error, a reply it cannot decode; directly or through
`brokenReply`) with `internalError` (`processor/graph-query/query.go:440-451`): class transient, code `internal`, message
`internal error: <err>`. The gateway keeps a classified refusal as it arrived (`ask`,
`gateway/graph-gateway/resolve.go:73-77`), and `execute` publishes `err.Error()` as the GraphQL message
(`gateway/graph-gateway/execute.go:74-75`), so an HTTP caller reads the underlying error. A stub answering
`pathSearch` with that refusal around `internal-detail-marker /var/lib/graph` gets back, on base `fe153d19`,
`{"message":"internal error: internal-detail-marker /var/lib/graph",...,"extensions":{"class":"transient","code":"internal"}}`.

PR #927 (#921) closes the same hole for a responder failure with no class or code: `ask` answers it as
`request to <subject> failed` and logs the responder's text with the subject at warn. This change applies that same
branch to a refusal with code `internal`.

## What changes

- `ask` answers a responder refusal with code `internal` as `request to <subject> failed`, keeping its class and code,
  and logs the responder's text with the subject at warn through the logger #927 gives the component. Every other
  coded refusal keeps its message: graph-query writes those texts for the caller (`invalid request: ...`, the missing
  entity's ID). The gateway's own no-answer, timeout and unfit-reply errors are unchanged.
- One integration test, `TestInternalRefusalDisclosesNoDetail`: HTTP 200, `data.pathSearch` null, extensions exactly
  `{class: transient, code: internal}`, a message naming the subject, and the marker absent from the whole HTTP answer.
  It fails on the base.
- The spec delta (written over #927's delta, which archives first) and the README answers table gain the case.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A refusal with code `internal` keeps HTTP 200, the null root field, its class and code, and answers
  `request to <subject> failed`; its text goes to the gateway's log at warn.** Recommended: #928's Definition of
  Done, by the mechanism #927 already set; graph-query's responder does not log a handler error
  (`natsclient/request.go:271-285`), so the gateway's log is where an operator finds it. Other option: graph-query
  stops putting the error in its refusal, which hides it from every NATS caller too and leaves it logged nowhere.
- **Only code `internal` is rewritten.** Recommended: it is the one code whose text is an underlying error rather than
  a message written for the caller. Other option: rewrite every refusal's message, which loses the reasons callers act
  on.
- **This lands after #927 and reuses its branch and logger.** Recommended: both touch `ask`; one boundary, one
  mechanism. Other option: none.

## Impact

`gateway/graph-gateway/resolve.go` (one condition), its integration test file, README and the spec delta. No exported
symbol, `go.mod`, subject or configuration change. Overlaps open PR #927 (`resolve.go`, `component.go`, the test file,
README, the graph-gateway spec): #927 merges first and this branch merges `main` after it.
