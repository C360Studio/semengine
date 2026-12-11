# Proposal: fix-953-stream-recreated

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:616eed23cef9

Track: `quick`. One test file changes; no spec Requirement is added and no capability under `openspec/specs/` changes.
Closes #953. Milestone `v0.1.0-alpha.17`.

## Why

`TestIntegration_AppliedSequence_StreamRecreated` failed once in CI at
`processor/graph-ingest/applied_sequence_integration_test.go:144` ("the old record must not answer reached after a
restart alone", run 48795689823). graph-ingest answers `reached` only from a record holding the stream's current
generation (`applied_sequence.go:122-124`), and the restarted graph-ingest writes such a record only for an input it
consumed from the new stream. Nothing was published to the new stream before line 144, so the new stream must have
served the deleted stream's two messages.

The mechanism, measured. The test deletes `ENTITY` and creates it again on the package's shared server (lines
129-131), where the reset at the test's start (`fixture_integration_test.go:79`) had deleted `ENTITY` moments before.
The server deletes a stream by moving its files to a dot-prefixed directory and removing that in the background; when
the move fails because an earlier deletion's directory is still there, it ignores the error, the files stay, and the
next stream of that name recovers them (#947; `nats-server` `filestore.go` `fileStore.Delete` and `stream.go`
"Ignore errors.", the same code in 2.15.0 and 2.15.3). A copy of this test with a non-empty `.ENTITY` directory made
in the container before the delete fails at line 144 with CI's message; its recreated stream reports 2 messages,
first sequence 1. Purging before the delete, as the reset does, removes the messages but not the sequence: the
recreated stream starts at sequence 3, and the test fails at line 146 ("the recreated stream must restart its
sequences"), which the test needs to show the new generation's input is not taken as late. Details:
`notes/probe.md`.

Not reproduced naturally: 300 runs idle, 400 under CPU and disk load in the Docker VM, and three replays of CI's
shuffle seed all passed. The cause rests on the CI log, the probe and the source.

## What changes

- The test starts its own server (`natsfixture.New`), with the `// Own server:` reason, and creates `ENTITY` there.
  On a fresh server no earlier deletion of `ENTITY` exists, so the test's own delete cannot collide with one.
- After recreating, the test asserts the new stream holds no message, so a recurrence names its cause instead of
  failing at a graph-ingest assertion.

Tried before this proposal: the changed test passes 30 times in a row; with a `.ENTITY` directory planted on its own
server (a `go test -overlay` copy) it fails at the new assertion, "Should be zero, but was 2".

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An own server for this one test.** Recommended: the test needs sequences to restart at 1, which only a delete
  that leaves no files gives, and only a fresh server guarantees no earlier deletion is still being removed; it costs
  one container start (about 0.4 s locally). Other options: purge before the delete (fails at line 146, as measured);
  wait in the container until the dot directory is gone (polls the server's disk from the test).
- **File one issue for the other tests that delete a stream or bucket on a shared server and create it again.**
  Recommended: about 25 call sites in integration tests delete a KV bucket or stream by name (`ENTITY_STATES`,
  `INCOMING_INDEX` and others), mostly names the reset deleted just before; any that then creates the name again
  carries the same exposure, unobserved so far. Other option: none filed until one fails.
- **No production fix and no upstream issue now.** No production code in this repository deletes a stream or
  bucket; `natsclient.Client.DeleteKeyValueBucket` is exported with no caller here, so a consumer or operator that
  deletes a name twice in quick succession and recreates it is exposed. Filing with `nats-server` needs the owner.
  Other option: the owner files the ignored move failure upstream.

## Impact

`processor/graph-ingest/applied_sequence_integration_test.go` only. No production code, exported symbol, spec, harness
or CI change. PR #952 (NATS image 2.15.3) does not change the server code involved.
