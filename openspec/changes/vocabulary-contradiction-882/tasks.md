# Tasks: vocabulary-contradiction-882

One PR. Gate: `task verify` on a clean tree. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 Tests first: the field table for predicates and entity types, through code and a pack, with the check that
  no struct field is missing (`vocabulary/registry.go:301`, `pack.go:311`, `:376`, `entity_type.go:103`); the pack that
  changes nothing when refused; the generated sequence test. Check: every refusal case fails on the base.
- [ ] 1.2 The one comparison and its four callers (design D2, D4, D5). Check: the tests of 1.1 pass; `task mutate:check`
  detects the removal of each call and of the alias, projection and weight cases.
- [ ] 1.3 The seven test calls that change a set value (design, Context) expect a refusal, or fill an empty field when
  the test is about something else. Check: `go test ./vocabulary/...`.
- [ ] 1.4 The integration tests that register predicates run on the change. Check: `task verify`, with the packages it
  selected named here.
- [ ] 1.5 Documents: the comments of `Register`, `RegisterEntityType` and `RegisterPack`; `vocabulary/README.md`,
  `doc.go` and a new `MIGRATION.md`; one sentence in `docs/contract.md`; the `vocabulary` row of
  `docs/admission-ledger.yaml`. Check: `task docs:check`; no text in the repository still says a later option wins.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive vocabulary-contradiction-882` in one documents-only commit. Check:
  `task spec:check`.
