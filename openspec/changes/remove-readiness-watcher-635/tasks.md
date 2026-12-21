# Tasks: remove-readiness-watcher-635

Track: `design` (`design.md`). One PR.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:031f173398fa`:
  <https://github.com/C360Studio/semengine/pull/1071#issuecomment-7916957229>

## 1. Removal

- [x] 1.1 Delete `graph/readiness/watcher.go` and `watcher_test.go`; move the package doc, keys, `RuleKey` and
  `DefaultHeartbeat` to `keys.go` and `Reading` to `readiness_gate.go`; remove `BucketSource` and the unexported
  freshness window, multiplier and rebind delay (design D1). In `TestPublisher_ValueIsPlainEnvelopeJSON`, replace
  the watcher harness and synctest block with `json.Unmarshal` of `writer.value` into a `graph.IndexStatusResponse`,
  failing on a decode error and comparing the whole result with `tt.status` for both cases; keep the key and
  forbidden-wrapper checks and drop the unused imports (design, Tests). Check: `go test ./graph/readiness/`,
  `task build`, `task test:unit`.
- [x] 1.2 Rewrite the `graph/readiness` doc comments that name the Watcher, `Reading`'s field comments included
  (design D2), and `docs/repository-map.md`'s `graph/readiness/` row. Check:
  `git grep -n -E 'Watcher|WaitForFirst|BucketSource|freshnessWindow|rebindDelay' graph/readiness` and
  `git grep -n -E 'newHarness|fakeEntry|watcher\.go|watcher_test' graph/readiness` print
  nothing (`index_status.go:111`'s lowercase "watcher replay sentinel" is a producer's, unrelated).

## 2. Records

- [x] 2.1 The `graph/readiness` admission-ledger row records the removal and drops the Watcher from `contract`,
  `dependencies_and_side_effects` and `proving_tests`. Check: `task verify` (its ledger check).
- [x] 2.2 The pull request body lists every removed symbol for the upgrade page.

## 3. Verify

- [x] 3.1 `task verify` passes on a clean tree at the last code-changing commit.
  Result: `verify: ok` at `c49314913beb42a35a190c5491d25192e2ad3349`, clean tree.

## 4. Archive

- [ ] 4.1 After the approving review record: the spec delta applied to `openspec/specs/`, the `graph-readiness`
  Purpose rewritten without the Watcher, and the change archived in one documents-only commit. Check:
  `task spec:check`.
