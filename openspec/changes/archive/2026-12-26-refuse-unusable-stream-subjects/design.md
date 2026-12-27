# Design: refuse-unusable-stream-subjects

Issue #1170. Every `file:line` is at `main` `321d46e7`; PR #1178 moves some of them. Probe output: `notes/evidence.md`.

## Context

- **Where the list is lost.** `resolveStreamDeclarations` (`config/stream_bounds.go:162`) gives one declaration for each
  stream: the `streams` entry, else the engine's own, else the first output port. `planStreams` checks values, port
  mismatches and bounds, never the subject list. It serves `Config.Validate`, the offline check (`config_invalid`) and
  `EnsureStreams`, before any server call.
- **What reaches the server.** `buildStreamConfig` (`config/streams.go:375`) sends the list as written. On an existing
  stream `reconcileStreamConfig` (`config/stream_drift.go:208`) sends it only when `subjectsEqual` (`config/streams.go:615`)
  says it differs. That function compares lengths and then membership one way, so `[w.a, w.a]` equals an observed
  `[w.a, w.b]`.
- **What the server checks** (`checkStreamCfgLocked` and `subjectsOverlap` in `server/stream.go`, read at v2.15.3 and probed;
  other versions are not promised): each subject is well formed; none is repeated or overlaps another in the list; none
  overlaps another stream's; unless the stream has `no_ack`, none is `>` or overlaps `$JS.>`, `$JSC.>`, `$NRG.>` or
  `$SYS.>`, with `$JS.EVENT.>` and `$SYS.ACCOUNT.>` allowed.
- **An existing grammar.** `internal/flowgraph` has `ValidSubject` and `SubjectsOverlap`, which `config` uses for
  ports. They call a token that mixes a wildcard with text, such as `a*`, malformed. The server takes it as plain text
  and stores it (probe), so `ValidSubject` alone would refuse a list that boots.

### Overlapping pull requests

PR #1178 changes `config/stream_bounds.go`, `config/stream_drift.go`, `config/README.md` and `config/doc.go`, and
modifies three Requirements on ports and subjects. It merges first. After it, an entry for an engine stream without
subjects resolves to the engine's, and any other entry without subjects says nothing about them. #1166 changes the
`duplicates` comparison in `config/stream_drift.go` and may merge before or after this one; the later one merges
`main`. This change adds Requirements and modifies none, so a wording change in either leaves this delta alone.

## Goals / Non-Goals

Goal: a configuration whose subject lists no server state can make work is refused before anything changes, and no list
the pinned server accepts is refused. Non-goals: what depends on live streams (D3), #931, #1166, #1183.

## Decisions

- **D1. Which lists are refused.** Judged on the resolved declarations that have subjects, port-derived ones included.

  | Case | Example | Server | Check |
  | --- | --- | --- | --- |
  | Not well formed | `""`, `a..b`, `a.>.b`, `a b` | refuses | refuse |
  | Repeated, or overlapping in one list | `[w.a, w.a]`, `[w.a.>, w.>]` | refuses | refuse |
  | Overlap between two streams | `V` on `w.>`, `W` on `w.a` | refuses the second | refuse, naming both |
  | Overlap with an engine stream | `logs.>`, `>`, `*.b`, `$JS.EVENT.ADVISORY.>` | refuses | refuse, naming both |
  | Wildcard mixed with text | `a*` | stores it as plain text | accept |
  | The same beside a wider one | `[x.a*, x.>]` | refuses | refuse |
  | One wildcard part | `*` | accepts | accept |
  | Reserved for the server | `$JS.API.X`, `$SYS.X` | depends on the live stream | accept (D3) |

  Alternative: check one list at a time and leave overlaps between streams. It is less code, but #1178's case and
  two overlapping entries would still stop boot halfway. An overlap between two declared streams cannot be right on any
  server state: both would have to store the subject, and the server allows that for no pair, `no_ack` or not.

- **D2. The verdict is the server's, not `ValidSubject`'s.** Two options. *Use `internal/flowgraph` as it is*: refuses
  `a*`, which boots today. *Recommended: ask it with the wildcard characters inside a longer token read as plain text.*
  A few lines in `config`, with no second grammar and no change for the ports or the composition check. On 584 subjects
  and all 34,596 pairs of the 186 valid ones, this gave the same answer as the server's own `IsValidSubject` and
  `SubjectsCollide`.

- **D3. What depends on live state is not judged.** Refusing these would refuse configurations that boot:
  - *Reserved subjects.* A stream that has `no_ack` keeps it when SemEngine updates it, and one on `$JS.API.X` boots
    with an entry (probe). `StreamConfig` cannot say `no_ack`, so the check cannot know. `>` needs no rule of its own:
    it always overlaps the fixed engine stream `MAX_DELIVERY_EVENTS`. `*.b` is refused through `LOGS`, `HEALTH`,
    `METRICS` or `FLOWS`, and passes only when entries move all four elsewhere.
  - *An entry without subjects* on an ordinary stream. `NAMED` new, beside another stream on `NAMED`, fails at boot
    (probe). With `NAMED` live on `work.>` nothing overlaps, and PR #1178 leaves those subjects alone (task 1.4 tests
    it).
  - *Streams the configuration does not declare*, and the order in which subjects move between live streams (#1183).

  Alternative: judge these in `EnsureStreams` against the live streams before the first change. It would catch them at
  boot, but not in validation or offline, and adds a read of every stream at each boot. Not needed for #1170.

- **D4. Order and wording.** After the check of unknown values and before port mismatches, because a port compared
  with a broken list gives a second error for the same mistake. One error lists every fault in stream name order, with
  the source of each declaration, and says to correct the subject, keep the wider of two in one list, or give each
  subject to one stream.

- **D5. The repeated subject that boots today is refused.** Alternative: accept a repeated subject and remove the copy.
  That hides a mistake the server reports, and changes what the entry says. After this change `subjectsEqual` gets no
  repeated subject, from a declaration or from the server, so its one-way comparison is right and stays as it is.

**What an adopter must know.** Nothing, if the configuration boots, apart from D5. If a list is refused, the error
names the entries and the way out, and no stream has been touched.

## Risks / Trade-offs

- A later server could accept an overlap or a form this one refuses. The comparison with the server's functions and
  with a real server use the version in `go.mod`, so an upgrade that changes the answer fails a test.
- A test fixture in this repository may declare overlapping lists that never reached a server. Such a fixture is
  corrected in this change.
- Every pair of subjects is compared at validation. The largest consumer configuration read has fewer than ten entries.

## Migration Plan

None beyond the release note in `proposal.md`, "Who breaks".

## Open Questions

None.
