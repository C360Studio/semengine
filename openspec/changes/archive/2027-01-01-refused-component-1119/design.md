# Design: refused-component-1119

Premises are at `4b5876cd`. Consumers were read only through `gh`, at the commits named below.

## Context

- **The order today.** `PutComponentToKV` (`config/manager.go:1096`) encodes the component, puts it (`:1109`), then
  calls `applyRevision` (`:1116`). That reaches `SafeConfig.Mutate` (`config/config.go:127`), which validates a copy of
  the whole configuration and swaps it in only if it passes. So the refusal comes after the write.
- **Why the put is first.** The doc comment (`:1094`): "KV-write is first so a failed Put leaves memory untouched".
- **The lock a delete holds.** `DeleteComponentFromKV` (`:1025`) holds `revMu` across its bucket delete and its removal
  from memory. Every watcher change is applied under the same lock (`applyRevision`, `:1060`).
- **What validation reads beyond the component.** Streams are resolved over all enabled components
  (`ValidateStreamDeclarations`, `config/stream_bounds.go:838`), and the configured TLS files must exist
  (`validateSecurityFiles`, `config/config.go:331`).
- **The next start** applies the stored entries through the same `applyConfigKey` and `Mutate` (`syncFromKV`, `:1627`).

**Measured on `4b5876cd`** with the pinned server image: unchanged code, and two prototypes that check a draft before the
put, one without the lock and one holding `revMu`. Throwaway tests; source and output are on the pull request.

| Case | Unchanged | Check, no lock | Check under `revMu` |
| --- | --- | --- | --- |
| Invalid type | error, stored, next start fails | error, not stored, next start works | same as no lock |
| Two callers at once, conflicting subjects, 200 rounds | both stored in 200 | both stored in 200 | both stored in 0 |
| Two Managers, the second has not seen the first's write | both succeed, both stored | same | same |
| TLS file missing, valid component | error, stored, runs once the file is back | error, not stored | same |
| Two components trade a subject | two errors, both stored, next start works | two errors, neither stored | same |
| The same trade, one deleted first | works | works | works |

The `config` integration package passes under `-race` with the locked prototype and no test edited.

**Is a delete a second way in?** Not found: over 1,765 valid configurations of three components on three streams,
removing any one component never made the rest invalid.

**Consumers.** SemSource `e8d47aeda0`: product code calls it in `sourcespawn.go`, `discovery.go` and `ingest.go`; each
returns on the first error, and `sourcespawn` reads the entry back to learn whether it was stored. SemTeams `b0e3e44d26`:
one test, whose calls succeed. Code search finds no call in semboids, semmachina, semconnect or bbops.

**Overlap.** PR #1245 (#646) changes `config/manager.go`, `config/README.md` and `config/doc.go`; it merges first. No
other open pull request touches `config`.

## Goals / Non-Goals

**Goals:** a component refused by the draft check is never written. A failed put still leaves memory untouched.
The same Manager serializes component puts, deletes and watcher applies from the check through the in-memory apply.
**Non-Goals:** writes through another Manager or directly to the bucket or SafeConfig, refused values
already stored (#646), the bucket's version (#647), the order of a delete.

## Decisions

**D1. Check the whole configuration, as the in-memory apply does.** Take `GetConfig().Get()`'s copy, apply the encoded
entry with `applyConfigKey`, and run `Validate`. No new exported name.

- *Recommended.* The draft check covers size, nesting and undeclared keys. Today a newer revision applied before
  the in-memory check can cause that check to be skipped (`:1063`). A TLS file can reappear or a watcher
  can apply a conflicting component's deletion during the put. In each case today's call can succeed where the
  earlier check would refuse it.
- *`ComponentConfig.Validate` alone.* Cheaper, and it misses undeclared streams and conflicts, which also stop a start.
- *`ValidateDocument`, without the file checks.* A missing TLS file would still store the component and return an error.
  An error would then mean two different things, which is the fault this issue reports.

**D2. Hold `revMu` over the check, the put and the apply.**

- *Recommended.* Reuse the lock a delete already holds. Other component puts, deletes and watcher applies on this
  Manager wait through validation, the write and the in-memory apply. The five-second timeout or an earlier caller
  deadline limits the wait for a reply (`natsclient/kv.go:29,40,217`). No such bound is promised for a held write
  (ADR-112 §1) or waiting for the lock. A blocked watcher can delay `Stop`, which can return its context's error.
- *No lock.* Smaller by a few lines, and the table shows what it leaves.
- *Undo the put when the apply fails.* It can erase another writer's later value, and a crash in between leaves the
  refused one.

**D3. Two error texts.** A refusal says the component was refused and nothing was stored. A failure of the in-memory
apply after the put keeps today's text, since the value is then stored. That is left only when something outside the
lock changes in between: a TLS file, or code that calls `GetConfig().Mutate` itself.

**Callers.** A refusal leaves the prior entry intact or the key absent. A caller relying on a write despite an
error must retry after the problem clears or change the order of a subject swap, as the proposal describes.

## How #646, #1119 and #647 fit

- **#646** works inside `Start`, before the component writes are available, so the two never run together. It repairs a
  refused value that is already stored; this change stops new ones.
- **#647** advances the stored version when a runtime write is accepted. After this change "accepted" is known before
  the put, and the version write can follow it under the same lock. This design does not choose how.

## Risks / Trade-offs

- Two programs on one bucket can still store a conflicting pair. Preventing that needs a write conditional on every
  other key, which a KV put does not offer.
- A put that times out may still be stored, as today; the component was checked first.
- With client certificate verification switched off, `Validate` prints its warning to standard error twice per put
  instead of once.

## Migration Plan

None.

## Open Questions

None beyond the decisions above.
