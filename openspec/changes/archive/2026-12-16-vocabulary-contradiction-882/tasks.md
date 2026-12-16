# Tasks: vocabulary-contradiction-882

One PR. Gate: `task verify` on a clean tree. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:212b1a4691e2`:
  <https://github.com/C360Studio/semengine/pull/1023#issuecomment-7769691552>

## 1. The change

- [x] 1.1 Tests first: table-test each configurable field through its supported paths, including zero, repeat, fill,
  refusal and unchanged state (`vocabulary/registry.go:301`, `pack.go:298`, `:365`, `entity_type.go:103`); the inverse
  examples of design D5 and D6 through a pack and through code; the pack that changes nothing when refused; the
  generated sequence test. Check: every refusal case fails on the base.
  Evidence: they do; `vocabulary/amend_test.go`, [notes/1.2.md](notes/1.2.md).
- [x] 1.2 The comparison and its callers (design D2, D4, D5), and the inverse check (D6). Check: the tests of 1.1 pass;
  `task mutate:check` detects the removal of each call, of the alias, projection and weight cases and of the inverse
  check, and the comparison moved after validation.
  Evidence: 12 wrong changes detected and one inconclusive, [notes/1.2.md](notes/1.2.md).
- [x] 1.3 The seven test calls that change a set value (design, Context) expect a refusal, or fill an empty field when
  the test is about something else. Check: `go test ./vocabulary/...`.
  Evidence: `go test -race ./vocabulary/...` passes.
- [x] 1.4 Every unit test, and the integration tests that register predicates, run on the change. Check:
  `task verify`, with the integration packages it selected named here.
  Evidence: passed on a clean tree at `2b1c4f4f`. It ran the integration tests of 25 packages, every one that registers
  predicates among them: `internal/smoke`, `pkg/fusion/fusionnats`, `processor/graph-index`, `processor/graph-ingest`,
  `processor/rule` and `service`. It skipped `natsclient`, `pkg/graphview`, `internal/tlsutil` and the NATS fixture,
  which this change does not reach.
- [x] 1.5 Documents: the comments of `Register`, `RegisterEntityType` and `RegisterPack`; `vocabulary/README.md`,
  `doc.go` and a new `MIGRATION.md`; one sentence in `docs/contract.md`; the `vocabulary` row of
  `docs/admission-ledger.yaml`. Check: `task docs:check`; no text in the repository still says a later option wins.
  Evidence: `task docs:check` passes; a search of `vocabulary/` and `docs/` finds no such text.
- [x] 1.6 First review's three findings: a pack names a changed entity type before a taken inverse; a symmetric
  predicate counts as its own inverse; an unknown data type over a registered one lists the accepted ones. Check: a
  test for each, failing before its fix; `task verify`. Evidence: `notes/1.2.md`; `task verify` passed on a clean tree
  at `8ccd5a71`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. Evidence: approved
  at `84de6231`, <https://github.com/C360Studio/semengine/pull/1023#issuecomment-7773257300>.
- [x] 2.2 Archive: `openspec archive vocabulary-contradiction-882` in one documents-only commit. Check:
  `task spec:check`. Evidence: `task spec:check` and `task docs:check` pass on the archived tree; `task verify` passed
  at `1a08e8d6`, which merges `main` with #885.
