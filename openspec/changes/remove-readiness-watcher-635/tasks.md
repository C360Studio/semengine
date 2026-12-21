# Tasks: remove-readiness-watcher-635

Track: `design` (`design.md`). One PR.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`).
  Hold: OPEN-Q proposal awaits owner approval

## 1. Removal

- [ ] 1.1 Delete `graph/readiness/watcher.go` and `watcher_test.go`; move the package doc, keys, `RuleKey` and
  `DefaultHeartbeat` to `keys.go` and `Reading` to `readiness_gate.go`; remove `BucketSource` and the unexported
  freshness window, multiplier and rebind delay (design D1). Check: `task build`, `task test:unit`.
- [ ] 1.2 Rewrite the `graph/readiness` doc comments that name the Watcher, `Reading`'s field comments included
  (design D2), and `docs/repository-map.md`'s `graph/readiness/` row. Check: `git grep -n -i watcher graph/readiness`
  prints nothing.

## 2. Records

- [ ] 2.1 The `graph/readiness` admission-ledger row records the removal and drops the Watcher from `contract`,
  `dependencies_and_side_effects` and `proving_tests`. Check: `task verify` (its ledger check).
- [ ] 2.2 The pull request body lists every removed symbol for the upgrade page.

## 3. Verify

- [ ] 3.1 `task verify` passes on a clean tree at the last code-changing commit.

## 4. Archive

- [ ] 4.1 After the approving review record: the spec delta applied to `openspec/specs/`, the `graph-readiness`
  Purpose rewritten without the Watcher, and the change archived in one documents-only commit. Check:
  `task spec:check`.
