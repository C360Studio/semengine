# Design: config-push-deletes-646

Premises are at `4b5876cd`. Consumers were read only through `gh api`, at the commits named below. "Push" is `Start`
writing the file's configuration to the bucket.

## Context

- **When it pushes.** `arbitrate` (`config/manager.go:461`) pushes on a first boot and when the file's version is newer.
  Equal, older and incomparable versions select the bucket through `syncFromKV` (`:1627`).
- **What it writes.** `encodePush` (`:1168`) lists one write for each service and component, `platform`, `nats`,
  `model_registry` when the file has one, and `version` last. `pushToKV` (`:1254`) puts them in that order and deletes
  nothing. The only delete in the file is `DeleteComponentFromKV`'s (`:1036`).
- **How an entry returns.** `syncFromKV` applies every `services.<name>`, `components.<name>` and `model_registry` key
  it finds. `platform` and `nats` are in every push: `platform` is required, and `jetstream.enabled` is always encoded
  (`config/config.go:187`). So those three kinds are all a file can leave behind.
- **One listing exists already.** `establishPlatformIdentity` (`:1327`) lists the bucket's keys before the push, and
  returns only whether any is configuration.
- **The repair text has an exception.** `syncFromKV`'s error says a higher `version` helps only "if the file has this
  entry too"; `TestStoredUndeclaredKeyFailsStart` asserts that the next start fails again. This change ends that.
- **Live readers.** Here, only `WatchModelRegistry` (`:285`) passes a stored change on while a program runs.

**Measured on `4b5876cd`**, nats.go v1.56.0 and the pinned server image, with a throwaway integration test (output on the
pull request):

| Step | Result |
| --- | --- |
| File 3.0.0 with two services, two components and a registry; add component `runtime`; file 3.1.0 with one of each and no registry | that boot runs the file's set |
| The same file at 3.1.0 again | all six entries are back, `runtime` included |
| Delete `components.runtime` in the bucket | reads say not found; the key's history still holds the put with its value |
| Delete `model_registry` while a second Manager runs | its `GetConfig` has no registry and `WatchModelRegistry` delivers nil |
| Old version stored, one entry deleted, old file started | it starts without that entry |

**Consumers** that start a `config.Manager`, default branches:

| Consumer | Commit | Runtime component writes | Bucket |
| --- | --- | --- | --- |
| semsource | `e8d47aeda0` | yes: sources added or switched off at run time, and discovery | its own |
| semteams | `b0e3e44d26` | one test, none in product code | its own; registers a `rules.<pack>` key family |
| semboids | `b152b66d15` | none found | its own |
| semmachina | `4812ac1d88` | none found | several Managers, each with its own `platform.id`, so its own bucket |
| bbops | `06dbc6c39a` | none found | its own embedded server by default |

semconnect still builds on SemStreams. This is a code search for the two method names; direct bucket writes would not
show. SemSource's `pruneRetainedComponents` (`config_drift.go`) finds nothing left to remove after this change, and its
product code needs no edit. `TestIntegrationPruneFailureDoesNotFailTheBoot` needs the leftover and will fail.

**Overlap.** PR #1246 (#1119) changes `PutComponentToKV`, `config/README.md`, `config/doc.go` and the same ledger row,
but not the push. It merges first; this one then merges `main`. No other open pull request changes `config`.

## Goals / Non-Goals

**Goals:** after a push of a newer file, a boot at that version loads exactly the file's services, components and model
registry, whatever was stored before; an interrupted push is completed by the next boot; each removal is in the log.
**Non-Goals:** registered key families and any other `rules.*` key; public deletes; the bucket's version after a runtime
write (#647); checking a component before it is stored (#1119); two programs with different files on one bucket.

## Decisions

**D1. Delete in the push, between the other writes and `version`.** The order is: every put but `version`, the deletes,
`version`.

- *Recommended.* `version` stays the single last write that says the bucket matches the file, so an interruption before that write takes effect
  leaves the previous version in place and a retry with the same newer file repeats the push. Puts first means nothing is removed until the new values
  are stored.
- *One atomic batch.* It would also remove the mixed state in the middle. It needs a stream setting
  (`AllowAtomicPublish`) the bucket is not created with, and a write path `natsclient` does not offer: too much for a
  state the next boot repairs.
- *Public deletes, no change to the push.* Two exported methods; each consumer keeps SemSource's gap after the push.

**D2. Stale means: in the listing `Start` already took, readable by a boot, and not written by this push.** Readable by
a boot is `services.<one token>`, `components.<one token>` and `model_registry`.

- *Recommended.* No second listing. A first boot's listing is empty, so two programs booting together on a new bucket
  never delete each other's entries. An entry added after the listing survives. Keys the Manager never applies
  (`rules.*`, `nats.x`, `components.a.b`, a bare `components`, any unknown key) are never candidates, so a key family is
  safe even in a program that did not register it.
- *Everything the push did not write.* It would delete other owners' keys.

**D3. Runtime additions are removed too.** A stored entry does not say who wrote it. Keeping additions needs a marker in
the stored value or a second key, and could not classify what is stored today. The remedy is the file.

**D4. One `Warn` record before the first delete**, naming the keys, the bucket and both versions, and saying that
entries to keep go in the file with a higher `version`. Never a value, which can hold a secret. Logged first, so an
interrupted boot has already named what it was removing. `Info` is the other option, but a removal that may drop
someone's runtime addition should show at the level operators watch.

**D5. A failed delete fails `Start`**, naming the key, like a failed put. `version` is not written.

**Adopter seam.** A developer who never reads this: a raised `version` now does what the operator expected. One who adds
components at run time must copy them to the file before raising it; if they do nothing, the addition is gone after the
raise and the log names it.

## How #646, #1119 and #647 fit

- **This change** keeps the rule "entries first, `version` last", stores no new field and changes no signature.
- **#1119** merges first. `PutComponentToKV` then holds `revMu` over its check, put and in-memory apply, and stores
  nothing it refuses. The push needs no such lock: it runs in `Start`, before component writes are available (`:444`).
  Raising a file without them removes what #1119 leaves: entries refused earlier, or a conflict stored by two Managers.
- **#647** makes a runtime write advance the stored version. After #1119 a write is known to be accepted before its put,
  so the version can follow the entry under the same lock: the order the push uses. A file then has to be raised above
  the runtime change to be pushed, so a removal is always an operator's act. How it advances is #647's decision.

## Risks / Trade-offs

- A file that lost an entry by mistake now removes it for good when raised; the warning names it.
- A delete is not a purge: a secret in a removed component stays in the bucket's history. The README says so, as it does
  for server URLs.
- The listing can leave out a key after a dropped connection (#1225). That entry stays until the next raise.
- A program that starts during another's push can find a listed key gone, and its `Start` fails naming the key; starting
  it again works. It can already read a half-written set today.
- `revMu` covers one Manager. An entry that was listed and that another program writes again during the push is still
  deleted. SemSource's workaround has the same limit.

## Migration Plan

No format migration. The release note tells operators to compare the file with the stored entries before the first
start after upgrading and before raising the file's version. A file that already compares newer can remove entries
on that first start, including when a missing or undecodable stored version counts as `0.0.0`.

## Open Questions

None beyond the decisions above.
