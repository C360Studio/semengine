# Proposal: document-serial-request-handler

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:8123841c8f5e

Track: `quick`: two READMEs, one doc comment and one test. No spec Requirement is added, no capability under
`openspec/specs/` is touched, and no behaviour or exported surface changes. Closes #1145.

## Why

`SubscribeForRequests` calls a handler for one request at a time, and nothing says so. A product cannot tell whether its
handler needs a lock, or that one slow request makes the others on that subscription wait. On 2026-12-26 the owner
decided on #1145 to keep this behaviour and document it.

The graph-query README also promises more than this allows. It says a caller on the default 5 second timeout keeps about
a second while `searchGraph` or `mergedSearch` waits for the embedding search. #1145 measured that this holds for one
search at a time: of six sent at once to an embedder that takes 1.5 seconds, three timed out.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Hold the sentence with one test.** A product will rely on this promise, and today no test fails if someone makes
  handlers run at the same time. Recommended: add one unit test in `natsclient` that fails when a second request's
  handler starts while the first still runs. It tests our promise and changes no product code. Other option: words
  only, with the measurements on #1145 as the evidence.
- **Correct the graph-query README now.** Recommended: say there that the timing holds when no other request of the same
  verb is ahead, and that a request behind one waits for it. #1153 (`v0.1.0-beta.5`) removes that limit and rewrites the
  text. Other option: leave the README wrong until #1153.

## What changes

- `natsclient/README.md`, a short section on request handlers: one subscription runs its handler for one request at a
  time; separate subscriptions do not wait for each other; a slow handler makes later requests wait, and a caller may
  time out while its request is queued, but the handler still runs for it; a handler that needs to answer several at
  once must arrange that itself.
- The doc comment of `Client.SubscribeForRequests`: the same promise in two sentences.
- `processor/graph-query/README.md`, the `mergedSearch` and `searchGraph` timing sentences, as above.

## Not in scope

Any change to how handlers run, and the graph-query fix (#1153). Several copies of one responder (#839). `Subscribe`,
which the owner's decision does not name: no promise is added for it.

## Impact

A doc comment and a test are Go files, so this is a code pull request and needs another agent's review. No open pull
request changes these files (#1160, #1162, #1163 and #1164 were checked on 2026-12-26), so there is no merge order.
