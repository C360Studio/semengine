# Tasks: keep-engine-stream-subjects

One pull request. Premises are at `main` `321d46e7`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`. Open
  again since review round 1, which added section 2.

## 1. The change

- [x] 1.1 `resolveStreamDeclarations` (`config/stream_bounds.go:200`): an entry without subjects for a stream the engine
  declares takes the engine's subjects. Check, seen to fail first: for each of the five streams, an omitted, `null` and
  empty list resolve to the engine's subjects with the entry's bounds, and a listed one is kept; a port on `logs.x`
  passes beside a `LOGS` entry without subjects and one on `LOGS` is refused; on a real server a `LOGS` stream left with
  the subject `LOGS` is set back to `logs.>` and stores a publish on `logs.INFO.x`.
- [x] 1.2 `reconcileStreamConfig` (`config/stream_drift.go:218`): subjects are compared and updated only when the
  declaration has some. Check, seen to fail first, on a real server: with a live `NAMED` on `work.>` and an entry without
  subjects that changes `max_age`, the new age is applied, `work.>` stays, a publish on `work.x` is stored in `NAMED`,
  and the next boot reports no difference; a stream created from such an entry has its name as subject and the next boot
  reports none. A check that passes before and after: an entry that lists `NAMED` resets the stream to it.
- [x] 1.3 `portSubjectMismatches` (`config/stream_bounds.go:400`): a declaration without subjects is not compared, and the
  assumed name and its note go. Check, seen to fail first: an output and an input port on any subject pass beside such an
  entry (`config/port_subjects_test.go`, row "no entry subjects, another subject", now accepted), and `NAMED` leaves
  the server comparison in `config/port_subjects_integration_test.go`, which is about listed subjects.
- [x] 1.4 #1169 on a real server, seen to fail first: `AGG`, once with `SRC` as its source and once as a mirror of it, an
  entry without subjects and an input port on `src.>`. `Validate` and `EnsureStreams` pass, the bounds are applied, `AGG`
  keeps an empty subject list, a consumer on `src.>` receives what `SRC` stores, and the next boot reports no difference.
- [x] 1.5 Each new branch shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.6 `config/README.md` § Streams, `config/doc.go` § Streams, the `StreamConfig` comment (`config/streams.go:27`),
  the `config` row of `docs/admission-ledger.yaml`. Check: `task docs:check`.
- [x] 1.7 Check: `task verify` passes on a clean tree (at `a38e27f0`; only this file changed after it).

## 2. Review round 1: output ports against the server

- [x] 2.1 `resolveStreamDeclarations` keeps the output ports of a declaration without subjects, and `EnsureStreams`
  (`config/streams.go:333`) compares them, before the loop that creates streams, with the live subjects or the new
  stream's name, through `portSubjectMismatches`. Check, seen to fail first, on a real server: a new `NAMED` with the
  competing stream declared and with it only on the server, `NAMED` live on `work.>`, a name derived from the subject,
  a partly covered port and a stream that only copies are each refused, with every stream as it was before; two such ports
  give one error with both. Passing cases: `NAMED` live on `alerts.>` and a new `NAMED` with a port on `NAMED`, each with
  the publish stored in `NAMED`.
- [x] 2.2 A failed read is returned before any change. Check, seen to fail first:
  `TestEnsureStreams_UnreadableOutputStreamFailsBeforeAnyChange`.
- [x] 2.3 The rule processor's own path. Check, seen to fail first, in `processor/rule` on a real server: with the
  review's configuration `EnsureStreams` refuses, and with `NAMED` live on `alerts.>` the event is stored in `NAMED`.
- [x] 2.4 Each new branch shown able to fail with `task mutate:check`. Check: the verdicts in `notes/2.md`.
- [x] 2.5 `config/README.md` and `config/doc.go` § Streams say that provisioning refuses such a port, in place of "its
  publishes fail"; the ledger row and the pull request's release note too. Check: `task docs:check`.
- [x] 2.6 A pull request comment answers the finding: the invariant, each other path checked, and the test for each.
- [x] 2.7 Check: `task verify` passes on a clean tree (at `53a53527`; only this file changed after it).

## 3. Review and archive

- [x] 3.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1178#issuecomment-8104435726> (at `9f339e3e`).
- [x] 3.2 Archive: `openspec archive keep-engine-stream-subjects` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
