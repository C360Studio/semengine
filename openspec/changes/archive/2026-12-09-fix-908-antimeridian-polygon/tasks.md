# Tasks: fix-908-antimeridian-polygon

One PR. Gates per code task: `task verify` on a clean tree. The tests are seen to fail before the fix.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6-astra, high) at `sha256:6b228c1a1a72`:
  <https://github.com/C360Studio/semengine/pull/923#issuecomment-7559353758>

## 1. The fix

- [x] 1.1 Test first: `TestPolygonRequestRefusals` gains refusal rows for the ring 170 to 190, -190 to -170, the
  in-range ring with an edge from 170 to -170, latitudes 91 and -90.5, and a hole with a long edge and an
  out-of-range position, and accepted rows with positions on 180, -180, 90 and -90 and an edge of exactly 180;
  `FuzzSpatialRequests` checks both rules on every accepted polygon and seeds both forms of the issue's ring.
  Premises: `processor/graph-index-spatial/query.go:205-250`, `request_test.go:101-133`, `fuzz_test.go:94-120`.
  Check: seen to fail on the base, quoted in `notes/1.1-1.2.md`.
- [x] 1.2 `polygonMatch` refuses a position outside [-180, 180] by [-90, 90] and an edge changing longitude by more
  than 180, naming ring and position, and reads the polygon without `Normalize`; the containment oracle in
  `polygon_prop_test.go` drops `Normalize` too. Check: the tests pass; `task verify`.
- [x] 1.3 `processor/graph-index-spatial/README.md`, Polygon bullet: the two refusals, and that an area across the
  meridian takes one request for each side. Check: `task docs:check`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `785c1850` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/923#issuecomment-7561143894>
- [x] 2.2 Archive: `openspec archive fix-908-antimeridian-polygon` in one documents-only commit. Check:
  `task spec:check`.
- Evidence for 1.1 to 1.3: the tests failed first (quoted in `notes/1.1-1.2.md`); `task verify` passed on a clean
  tree at `785c1850` (`verify: ok`); CI `Required` passed at that head
  (<https://github.com/C360Studio/semengine/actions/runs/48363862284>).
