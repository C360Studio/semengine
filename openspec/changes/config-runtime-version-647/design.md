# Design: config-runtime-version-647

Premises are at `4b5876cd`. Consumers were read only through `gh`, at the commits named below. "Advance" means raising
the stored version by one patch. An independent design read took place:
[comment](https://github.com/C360Studio/semengine/pull/1247#issuecomment-8289934256).

## Context

- **Who writes `version`.** Only a push of the file (`encodePush`, `config/manager.go:1168`, last). `PutComponentToKV`
  (`:1096`) and `DeleteComponentFromKV` (`:1025`) leave it alone.
- **Who reads it.** `arbitrate` (`:461`) through `getKVVersion` (`:1603`), at `Start` only. Newer file: push. Older:
  the bucket, with a warning. Equal: the bucket, at debug level. Not comparable: the bucket, with a warning. A missing
  version, or one that does not decode as a string, reads as `0.0.0`.
- **Not in memory.** The key is not watched (`:172`) or applied, so `GetConfig().Get().Version` is always the file's.
- **A guarded write exists.** `natsclient.KVStore.UpdateWithRetry` (`natsclient/kv.go:308`) writes only at the revision
  it read, and reads again on a conflict.

**Measured on `4b5876cd`** with the pinned server image (throwaway test and output on the pull request). A file at
`1.0.0` has component `a`, and a program adds `runtime`. The next file also has component `edited`:

| Next file | Version not advanced (today) | Advanced once, stored `1.0.1` | Advanced twice, stored `1.0.2` |
| --- | --- | --- | --- |
| the same, `1.0.0` | `runtime` kept, debug line | kept, warning | kept, warning |
| `1.0.1` | file wins | **edit ignored, debug line** | edit ignored, warning |
| `1.0.2` | file wins | file wins | **edit ignored, debug line** |
| `1.1.0` | file wins | file wins | file wins |

| Other case | Result |
| --- | --- |
| Another program pushes `1.1.0` and adds `runtime` between our read and a plain put | `1.0.1` is stored over `1.1.0`; the next start pushes again and drops `runtime` |
| The same with the guarded write | the second try stores `1.1.1`; `runtime` is kept |
| Stored version missing or `42`, next file `1.0.0` | the file wins and `runtime` is dropped |
| Stored version `"latest"`, `"1.0"` or `null`, next file `1.0.0` | the bucket wins |

**Consumers**, default branches:

| Consumer | Commit | Runtime component writes in product code | File version |
| --- | --- | --- | --- |
| semsource | `e8d47aeda0` | added and removed sources, and branch discovery during boot (`discovery.go:342-360`) | `<generation>.<config_revision>.0` |
| semteams | `b0e3e44d26` | none; one test | `2.0.0` |
| semboids | `b152b66d15` | none | `1.3.0`; raised by minor so far |
| semmachina | `4812ac1d88` | none | `1.1.0`, a constant |
| bbops | `06dbc6c39a` | none | `1.0.0` |

semconnect still builds on SemStreams. This is a code search for the method names. SemSource already warns at every
start, naming the entries, when the stored copy differs from its file (`config_drift.go`).

**Overlap.** PR #1246 (#1119) and PR #1245 (#646) change `config/manager.go`, its documents and its ledger row. They
merge first, in that order. No other open pull request changes `config`.

## Goals / Non-Goals

**Goals:** a program can record that the stored copy is ahead of its file; no start of a program that does not call this
changes; an advance never writes over a version it did not read, and two advances at once that succeed both count.
**Non-Goals:** keeping runtime changes when a newer file is pushed; naming stored values a push overwrites; the debug
level of the equal case; any change to component writes.

## Decisions

**D1. A separate exported method, `func (cm *Manager) AdvanceVersion(ctx context.Context) error`.**

- *Recommended.* Only a program that calls it gets the "edit ignored" cells above. One accepted change in SemSource is
  two component writes or more, and its boot discovery writes too; only SemSource knows which of them is an accepted
  change. The error has one meaning: the version was not confirmed as raised. Cost: one exported name, with SemSource
  as its named caller.
- *Advance inside `PutComponentToKV` and `DeleteComponentFromKV`.* No new name, and no caller can forget it. But those
  cells then reach every program that writes a component; of those we read, only SemSource does, and its files never use
  the patch number. SemSource would warn at each start after discovery stored a branch. A failed version write after a
  stored component leaves an error that means "stored", which #1119 is removing, or a log line nobody handles.
- *Do nothing.* #646 already names the additions a newer file removes, and SemSource's own warning covers the rest.
  The advance changes no winner for SemSource, so this loses only the record in the bucket and the engine's warning.

**D2. Read, add one to the patch number, write only if unchanged since the read** (`UpdateWithRetry`).

- *Recommended.* The race in the table cannot store an older version over a newer one. It needs no `revMu`: the key is
  not in memory, and an advance that lands between another caller's writes covers both.
- *A plain put under `revMu`.* The lock covers one Manager, so a second program can still lose a push.
- *A separate marker key.* It would leave one-patch edits working, but the comparison would not see it, and the ruling
  on semsource#266 is "one config, one version".

**D3. Refuse a version that is missing, not a string, or not `major.minor.patch`**, writing nothing. The error names which
of the three it found, and the bucket. Starting from `0.0.0` would store `0.0.1`, which any normal file still beats. A
running program meets this when its file has no comparable version or another writer changed the key. A retry cannot help:

- *Missing or not a string:* until a file above `0.0.0` is pushed. The next start with one pushes it and, after #646,
  removes the stored services, components and model registry it lacks.
- *Not `major.minor.patch`* (`"latest"`, `"1.0"`, `null`): until the stored value is corrected. Here this differs from the
  design read, which expects a push to end every refusal: the table shows that the bucket wins, so no file is pushed.

**D4. The older-file warning's hint (`:500`)** becomes: raise the file's version above the stored one to apply it, and
first copy in stored entries to keep, since a newer file removes those it lacks. Advancing makes this warning routine.

**Adopter seam.** Do nothing and nothing changes. To use it: store the change, then call once. Call again on an error, at
worst advancing twice, but not on D3's refusal: copy runtime additions into the file, since the next start can remove
them. Raise the file's minor or major number, never only its patch.

## How #1119, #646 and #647 fit

- **#1119** makes `PutComponentToKV` refuse before storing, so a program advances only after a call that succeeded. Both
  earlier designs expected the version write under the same lock; D1 and D2 explain why it is not there.
- **#646** removes stored entries when the file compares newer. Advancing narrows "newer" by patches only. A missing or
  undecodable stored version still counts as `0.0.0`, so a file with a version removes runtime additions.
- **An interrupted push** keeps the old version, and the same file repeats it. If the old file is started in between and
  that program advances, a new file raised by one patch is no longer newer and the repair does not run. A minor raise
  still repairs it.

## Risks / Trade-offs

- A write that times out may still be stored (`natsclient/kv.go:333`), so a repeated call can advance twice.
- A push writes `version` with a plain put (`:1263`), so a program starting on a shared bucket can store its file's version
  over a later advance. The outcome is today's.
- A stored `v1.2.3` is written back as `1.2.4`; the comparison ignores the `v`.

## Migration Plan

None.

## Open Questions

None beyond the decisions above.
