# Design: embedding-follower-keys-only

Premises are at base `3fbc6eb3`, nats.go v1.56.0, nats-server v2.15.4 (`go.mod:17-18`). `inventory.md` lists every
reader, the source lines behind the limit, and the benchmark.

## Context

- graph-embedding opens its follower without `KeysOnly` (`processor/graph-embedding/component.go:320-332`). Its
  `deliver` uses the entry's key, revision and delete mark, and `e.Bytes` for the input count
  (`processor/graph-embedding/hop1.go:32-47`). Every path that applies an entity reads it again
  (`reconcileLocked`, `hop1.go:73-81`).
- `follower.Config.KeysOnly` exists and is proven (`graph/follower/follower.go:109-115`;
  `TestKeysOnlyEntriesCarryNoValue`). graph-index and the rule packs set it (`processor/graph-index/component.go:241`,
  `processor/rule/entity_input.go:175`).
- graph-lexical, graph-clustering, graph-index-spatial and graph-index-temporal apply `Entry.Value`
  (`processor/graph-lexical/apply.go:156`, `processor/graph-clustering/component.go:304`,
  `processor/graph-index-spatial/index.go:142`, `processor/graph-index-temporal/index.go:178`) and do no I/O for it.
- **When the queue grows** (source read; it agrees with #750's figures, `inventory.md` § 2; not promised by either
  library). The server sends at most a 32 MiB window ahead and frees half of it when the reader reaches the middle. If
  the reader has not got there in 5 s, a heartbeat makes nats.go answer at once, and up to 16 MiB more arrives. So a
  watch grows past its window only when its reader takes in less than about 3.4 MB/s.

## Goals / Non-Goals

**Goals:** no reader known to fall behind is sent values it does not use; `docs/boot.md` true for every reader.
**Non-Goals:** the Worker's watch and the log line (#1098); graph-index's restart work (#108, #765).

## Decisions

**D1. graph-embedding sets `KeysOnly`.**

- *Recommended: the existing field, one line.* No new surface. The blast radius is one component.
- *Raise nats.go's limit for this watch.* The bucket watch gives no way to set it (`jetstream/kv.go:1335-1361`), and a
  higher limit moves the overflow to a larger store.
- *A reader with its own byte limit.* Refused on #740 (its design, D1): it re-implements nats.go's bucket watch.

Limit that remains: a key-only message counts for 73 bytes (measured), so nats.go's other limit, 500,000 messages, comes
first: about 500,000 entities waiting. The largest store reported is 50,833. graph-index has the same limit today.

**D2. The input count moves to the read** (`reconcileLocked`, after a successful `Get`).

- *Recommended: one input for each entity read, with its bytes.* The owner's choice for graph-index
  (`openspec/specs/graph-index/spec.md:86-93`), so two components that work the same way count the same way.
- *Count in `deliver` with 0 bytes.* The message count is unchanged and the byte count is dead.
- *A bytes-only counter on `component.Lifecycle`.* New framework surface for one number.

**D3. The four readers that apply values are not changed.**

- *Recommended: leave them.* With every reader running over 181 MB, none of the four dropped a message in a seed or a
  restart. The largest queue was graph-lexical's, 33 MB of 67 (`inventory.md` § 4). Alone on one core they take in 15 to
  502 MB/s (§ 3). What remains: graph-lexical on a much slower or busy machine, over a large store of long text, can
  still log the line. nats.go then fetches again what it dropped.
- *Keys only, with the follower reading each value.* A read for each entity in each reader on every start, and a rule
  for a value replaced before it is read.

**D4. `docs/boot.md` gives a rule, not only a number.** Allow 40 MB for each reader that replays a whole bucket. #740
measured 33 to 47 MB for one alone, and 34 to 37 each for five and ten together. 512 MiB then covers thirteen. With
every component and no rule pack there are eleven, and together they peaked at 148 and 166 MB in the two restarts here.

- *Recommended: name the readers, give the rule, keep 512 MiB.* Someone who adds rule packs with entity inputs can work
  out their own value. Someone who does nothing keeps a value that works.
- *Only add the two missing names.* The next reader makes it stale again.

**Adopter seam.** A developer who composes graph-embedding does nothing. One who writes a new follower that reads the
entity itself sets `KeysOnly`; the field's comment says so.

## Risks / Trade-offs

- A dashboard on graph-embedding's input rate shows fewer messages; the pull request's release note says so.
- The measurement is one run of each on a fast machine that others were using. No slow machine was measured. The
  server's figures are sampled, so they are lower bounds; the 40 MB rule is far above them.
- A large first seed still logs the line, from the Worker, until #1098.

## Migration Plan

None: no stored state, configuration or API changes. Reverting the commit restores the old watch.

## Open Questions

None beyond the decisions in `proposal.md`.
