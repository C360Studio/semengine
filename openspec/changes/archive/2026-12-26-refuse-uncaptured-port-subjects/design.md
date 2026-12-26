# Design: refuse-uncaptured-port-subjects

Issue #1142. Base `17bd6116`; every `file:line` is at that commit. Probe output: `notes/probe.md`.

## Context

- **Where the subjects are lost.** `resolveStreamDeclarations` (`config/stream_bounds.go:147`) keeps one declaration for
  each stream: the `streams` entry, else the framework's own, else the first output port. A later output port adds its
  name and its policy mismatches (`:243-248`); an input port adds its policy mismatches (`:271-284`). Neither compares
  subjects.
- **What is created.** The declaration's `subjects` as they are (`config/streams.go:428`). An entry without `subjects`
  gives a stream that stores one subject, the stream's own name (probe). An existing stream is updated to the declared
  list at every boot (`config/stream_drift.go:198-206`).
- **Who reaches it.** `planStreams` (`config/stream_bounds.go:487`) serves `Config.Validate`, the offline check, which
  reports `config_invalid`, and `EnsureStreams`, before any server call (`config/streams.go:328`).
- **Publishing outside the stream** fails with `nats: no response from stream` (probe). **Consuming outside it** does not
  fail: the server accepts a consumer whose filter matches none of the stream's subjects, and it delivers nothing. A
  filter wider than the stream delivers what the stream holds (probe, nats-server 2.15.3).
- **An existing comparison.** `internal/flowgraph` owns the subject grammar: `SubjectCovers` (`flowgraph.go:278`) says
  whether a filter matches everything a subject can name, `SubjectsOverlap` (`:320`) whether two share a subject,
  `ValidSubject` (`:345`) whether one is well formed. `config` does not import it today; it imports no `config`.
- **The composition check** reads explicit streams for another question, whether a stream input has a publisher
  (`composition/analyze.go:401`). It says nothing about an output port outside its stream.
- **Malformed subjects,** such as `a*` or `a..b`, are refused by the composition check, offline and at boot
  (`composition/analyze.go:276`, `service/component_manager.go:428`), but not by `Config.Validate`.

### Consumers read

Default branches on 2026-12-26: every JSON file with a `components` section compared by script under D1 to D3, and the
Go code that builds a configuration read by hand.

| Consumer | Commit | Ports compared in JSON | Refused |
| --- | --- | --- | --- |
| semsource | `81959bb7` | 0; its configuration is built in Go: every port on `GRAPH` uses `graph.ingest.entity`, which its entry lists | 0 |
| semconnect | `d0d06e00` | 0 | 0 |
| semteams | `6d329c7f` | 437, of which 19 in each of two shipped files, the rest recorded evidence | 0 |
| semboids | `b152b66d` | 2 | 0 |
| semmachina | `4812ac1d` | 0; the configuration it gives `EnsureStreams` has no components | 0 |
| boxbotix/bbops | `c24bc2e3` | 1 | 0 |

### Open pull requests

PRs #1155 (#1149) and #1157 (#1156) edit other sections of `config/README.md`, and #1157, #1154 (#1147) other rows of
`docs/admission-ledger.yaml`. None touches `config/stream_bounds.go`. They may merge in any order; a later one merges
`main`. #1141, #1143 and #1144 change the same Go file and follow this one.

## Goals / Non-Goals

Goal: a configured port that cannot work with its declared stream is refused before anything is created. Non-goals: ports
built in Go, streams declared elsewhere, malformed subjects, and #1141, #1143, #1144.

## Decisions

- **D1. Output: the declaration as a whole must cover each of the port's subjects.** For each well-formed output subject,
  refuse the port if any concrete subject it can publish falls outside all subjects of the deciding stream declaration.
  Accept coverage by the declaration as a whole. For output `a.>`, accept `a.*` plus `a.*.>`. Refuse `a.*` plus
  `a.*.*.>` because `a.x.y` is missing. Two alternatives: any overlap leaves the failure for part of what the port names,
  and judging one stream subject at a time refuses the first example, which works (probe).
  - *A subject with a fixed number of tokens* needs one stream subject that covers it. Its `*` can stand for a token no
    declaration spells, so only a stream subject with a wildcard there matches, and that one covers the whole.
  - *A subject that ends in `>`* names one more token or more. Replace the `>` with `*`, then `*.*`, and so on, and check
    each as above. The first length above the longest stream subject is the last to check: only a stream subject that
    ends in `>` can cover it, and that one covers every greater length too.
- **D2. Input: each of the port's subjects must overlap one of the stream's.** An input loses nothing when it is wider:
  what the stream does not store, D1 reports on the port that publishes it. Holding inputs to D1 would refuse working
  configurations, and graph-ingest's input takes one subject only (`processor/graph-ingest/consume.go:72`), so it could
  not list the stream's subjects instead. Checking outputs only would leave the case nothing logs.
- **D3. The deciding declaration is the one policy fields use,** whatever kind it is. Widening a stream to all its ports'
  subjects would change what is created, and a mistyped subject would become part of a stream; the owner's words are
  "refuse".
- **D4. An entry without `subjects` is compared as the stream's own name,** which is what the server stores for it. The
  error then says that the declaration has no subjects.
- **D5. One error for a port's policy and its subjects,** as the issue asks. Its heading becomes "a port does not match
  its stream's declaration". The subject lines come after the policy lines of the same port, and each kind present brings
  its own way out. For a subject: "Correct the port subject, or change the stream's subjects if the stream is
  operator-configurable.", which also holds for the fixed `MAX_DELIVERY_EVENTS` stream. Order in `planStreams` stays.
- **D6. A malformed port subject is skipped here,** because the grammar would call `orders.a*` outside `orders.>`, which
  is not true of the server. Its own check refuses it, as today.
- **D7. The comparison uses `flowgraph`'s functions,** `SubjectCovers` for every step of D1. A second matcher in `config`
  would be a second grammar.

What a developer who never opens this file must know: nothing. The error names the port, the subject and the stream's list.

## How it is proved

All tests are new, in `config` unless named, and are seen to fail first.

| Behaviour | Test |
| --- | --- |
| D1: equal, covered by `*` and `>`, wider, disjoint, one bad of two; `a.>` accepted on `a.*` plus `a.*.>` and refused on `a.*` plus `a.*.*.>`; an entry without subjects (D4); a malformed subject (D6); a disabled component | `TestConfigValidate_RefusesUncapturedOutputSubjects` |
| D1 for every set of one to three stream subjects, and every output subject, of up to three tokens over `a`, `*` and a final `>`: the verdict equals an oracle that lists concrete subjects of up to four tokens and matches them with its own few lines | `TestOutputSubjectCoverMatchesEnumeration` |
| D2: covered, wider, partly shared, disjoint, one bad of two; an undeclared stream; a stream that a later component's output declares | `TestConfigValidate_RefusesUnreachableInputSubjects` |
| D3: a framework stream, its operator override, two ports on an archival stream with and without an entry | `TestConfigValidate_PortSubjectsAgainstOtherDeclarations` |
| D5: a policy and a subject mismatch in one error, with both ways out | `TestConfigValidate_ListsPolicyAndSubjectMismatchesTogether` |
| boot refuses with a fatal error before any JetStream call | `TestEnsureStreams_UncapturedSubjectFailsBeforeAnyJetStreamCall` |
| the offline check reports `config_invalid` | `TestUncapturedPortSubjectRefused` (`composition`) |
| the verdict agrees with a real server: a refused output's publish fails and an accepted one's is stored, on the split declaration `a.*` plus `a.*.>` at each length and at the missing length of `a.*` plus `a.*.*.>`; a refused input gets nothing and an accepted wider one gets the message | `TestPortSubjectVerdictsMatchTheServer` (integration) |

Generated checks: D1 over a list is new logic whose inputs interact, so it gets the enumeration above. It is exhaustive
in its bounds, so it has no seed. Four tokens are enough, because D1 checks one length above the longest stream subject.
Examples suffice for the rest: matching two subjects is `flowgraph`'s and has its own tests
(`internal/flowgraph/subject_cover_test.go`, `composition/reserved_test.go:147`), and D2 to D6 only choose which lists to
compare. Each refusal is shown able to fail with `task mutate:check`.

## Risks / Trade-offs

- A deployment outside the repositories read stops booting when it has such a port. The error says what to change.
- An input that reads what is left of a subject its stream's entry no longer lists is refused, though it would receive
  those messages. Keep the subject in the entry until they are read.
- A port declared more widely than its stream is refused even when its component publishes only subjects the stream
  stores, though it works today (D1).

## Migration Plan

`config/README.md` § Streams states both rules and both ways out. No stored data changes.

## Open Questions

None beyond the three decisions in `proposal.md`, each with a recommended option.
