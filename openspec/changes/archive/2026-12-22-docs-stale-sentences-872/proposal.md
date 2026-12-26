# Proposal: docs-stale-sentences-872

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:faba4df18d1c

Track: `quick`: documents, doc comments, one test constant, one ledger row, one skill line and `AGENTS.md`'s consumer
sentence; no spec Requirement, capability, behaviour or exported surface changes. Closes the issues
of the milestone listed here: #872, #742, #619, #820, #969, #1047 and #1050.

## Why

Each issue names sentences that no longer say what the tree does, or, in #969, answers the owner has given that no
adopter's document carries. Every premise was read again on `main` at `2ffd7bcd` and holds.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Consumer list (#1047): point, do not list.** Recommended: `AGENTS.md` drops the names and sends the reader to
  `docs/inventory-scope.md`, which has them all, so the list has one home and the file shrinks. Other option: add
  bbops to the list, which costs bytes at 23,991 of 24,000 and goes stale at the next consumer.
- **A check that repeats for one entity (#969 item 4): write it.** #969 allows it only if a test or a recorded run
  shows a fresh deadline after an exit `on_deadline` itself caused. No existing test does. A run did, 5 of 5, three
  rounds each ([notes/probe-two-phase-deadline.md](notes/probe-two-phase-deadline.md)). Recommended: write the
  pattern, on that run. Other option: leave it out and say so on #969.
- **Do not keep that probe as a test.** Recommended: this pull request stays free of new tests; the source is in the
  note. Other option: add it to `processor/rule`, about 9 seconds of integration time.

## What changes

- **#872:** the sentences that call nats.go v1.55.0 the current pin point at `go.mod` instead
  (`natsclient/client.go`, `integration_test.go`, `request_integration_test.go`,
  `kv_key_contract_integration_test.go`, the `natsfixture` ledger row with its testcontainers version). The constant
  in `kv_key_contract_test.go` moves to v1.56.0, whose three patterns were read again and are the same. ADR-112 gets
  the v1.56.0 re-run note: same probe results; a draining subscription is no longer re-subscribed after a reconnect
  (read, not measured); accepted by the owner on 2026-12-06.
- **#742:** ADR-078's sentence points at `go.mod` and keeps "has not rerun those gates". `config/stream_drift.go`
  cites the check as read at nats-server v2.15.3 (`server/stream.go:2586`), in both comments that named v2.12.4.
- **#619:** the preflight skill's `cover:check` row points at the script's target list, with no count.
- **#820:** `service/README.md` and `service/doc.go` say `NewComponentManager` refuses a duplicate `pack_id`, what
  `ConfigureRulePackMutations` still checks, and that a `processor/rule` pack with contracts refuses `Start` without
  its reconciler.
- **#969:** reconcile is scoped to one source, and how a rule ends another writer's value (`pkg/projection` package
  doc, graph-ingest README); write-once content (objectstore README); the output is a broadcast plane (websocket
  README); the repeating check (`processor/rule/docs/deadlines.md`).
- **#1050:** step 5 of both `ack_policy` upgrade sections gives both errors and when each appears.

## Not in scope

`docs/repository-map.md`, `docs/concepts/16-federation.md` and `processor/rule/docs/{configuration,entity-watching,operations}.md`
belong to the run on #621, #848, #841 and #1045. Statements stamped "measured at" or "read at" a named version stay.

## Impact

Comments, documents and one test constant that is only logged. `AGENTS.md` and `.agents/skills/preflight/SKILL.md`
change; this repository has no `scripts/gate-files.sh`, so whether either counts as a gate file is the coordinator's to
say. No other open pull request but Dependabot's was found; none of those edits these files.
