# Proposal: remove-readiness-watcher-635

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:031f173398fa

Track: `design`. One capability changes, `graph-readiness`: its wiring requirement is replaced by one that holds only
the publisher's refusals (`design.md`). Closes #635. Milestone `v0.1.0-alpha.19`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The five Watcher exports go**, as the judge ruled on #635 (comment 7916700816): `readiness.Watcher`,
  `NewWatcher`, `(*Watcher).Run`, `(*Watcher).Read` and `(*Watcher).WaitForFirst`, with their tests and the unexported
  freshness window, rebind delay and multiplier only the Watcher used. Not a choice here; listed so the approval
  covers the spec and ledger text that follows from it.
- **`readiness.BucketSource` goes with them** (`design.md`, D1). It is a sixth export whose only reader is the
  Watcher; once the Watcher is gone it describes nothing. Recommended: remove. The other choice keeps it unused.
- **`readiness.Reading` keeps all five fields** (`design.md`, D2): `Status`, `Fresh`, `Known`, `Age`, `Err`. The
  ruling keeps `Reading`; only the Watcher filled the last three in this repository, but a reader in another process
  builds its own. Their doc comments stop describing the Watcher's rule and say what any reader puts there.
  Recommended: keep the fields, rewrite the comments. The other choice drops `Known`, `Age` and `Err`.

## Why

beta.1 means SemEngine stops breaking its consumers, so exported surface nothing reads goes before the tag. No reader
in SemEngine or in any consumer named by `docs/inventory-scope.md` calls the Watcher (ruling on #635).

## What Changes

- `graph/readiness/watcher.go` and `watcher_test.go` are deleted. What stays (package doc, keys, `RuleKey`,
  `DefaultHeartbeat`, `Reading`) moves to `keys.go` and `readiness_gate.go`, with no change to its behaviour.
- Doc comments in `graph/readiness` that name the Watcher are rewritten; `docs/repository-map.md`'s row drops the
  watcher.
- The `graph/readiness` admission-ledger row records the removal and drops the Watcher's contract, dependencies and
  proving tests.
- The `graph-readiness` spec: the wiring requirement is replaced by one with only the publisher's clauses; the
  Purpose drops the Watcher at the archive.

## Capabilities

- Modified `graph-readiness`: "Readiness wiring is refused, not ignored" is replaced by "Publisher wiring is refused,
  not ignored", which keeps the `NewPublisher` and `Publish` refusals and their two scenarios, without the
  `Watcher.Run` and `WaitForFirst` clauses and their two scenarios.

## Impact

- Unchanged: the `GRAPH_STATUS` envelope, its publication, the keys, the heartbeat, `Reading` and the in-process
  readiness gate.
- Consumers searched by the judge at their `main` heads (semsource, semconnect, semmachina, semteams, semboids, bbops):
  none calls a removed symbol. A consumer branch not on `main` that does breaks at its next bump; the pull request
  body lists the removals for the upgrade page.
- Shares `docs/admission-ledger.yaml` with #930 (PR #1069), in a different row.
