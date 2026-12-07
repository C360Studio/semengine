# Review round 2: the fuzz oracle's domain

Record: PR #896 comment on `7b74aae9` (codex, gpt-6-astra, high), REQUEST CHANGES: B1 and B2 closed, B3 open as one
HIGH finding on the fuzz oracle. Test code only; no production file changes.

## Change

`foldsMemberName(data)` became `outsideOracleDomain(data)`: a token scan with `UseNumber` (so `1e400` no longer ends
it early) that tracks each object's member names and reports an object repeating a name, or a name differing from a
GeoJSON member only in letter case. Such inputs are checked for stability only. The reviewer's four witnesses are
seeds: `{"type":"Point","type":null,...}` (geometry), a repeated `properties` object (feature and collection), and
`1e400` before a case-folded `tYpe` (feature).

## Evidence

- The witnesses fail without the exclusion: `go test -overlay` replacing `fuzz_test.go` with a copy whose
  `outsideOracleDomain` returns false (the tree untouched) fails `seed#20` of `FuzzUnmarshalGeometry`, `seed#8` and
  `seed#9` of `FuzzUnmarshalFeature`, and `seed#6` of `FuzzUnmarshalFeatureCollection`, plus the three earlier
  case-folded seeds. With the exclusion all seeds pass.
- Canonical inputs keep their content check. The seven mutation checks of round 1, rerun on this file, all report
  "detection: each of the 3 mutant runs failed the named test with an expected line, and the after-run passed":
  null-as-zero against `TestUnmarshal_RefusesNullCoordinates` (`decode_test.go:39`), `FuzzUnmarshalGeometry`
  (`fuzz_test.go:75`), `FuzzUnmarshalFeature` (`fuzz_test.go:104`), `FuzzUnmarshalFeatureCollection`
  (`fuzz_test.go:139`); no `UseNumber` against `TestFeature_PreservesPropertyNumbers` (`decode_test.go:65`),
  `FuzzUnmarshalFeature` (`fuzz_test.go:104`), `FuzzUnmarshalFeatureCollection` (`fuzz_test.go:139`).

## Fuzz runs

Seed replay: `task test:unit`, all three targets.

Exploration, each `go test -run '^$' -fuzz '^<target>$' -fuzztime 60s ./graph/geo/geojson/`:

- `FuzzUnmarshalGeometry`: 12,728,566 execs, no failure.
- `FuzzUnmarshalFeatureCollection`: 14,858,175 execs, no failure.
- `FuzzUnmarshalFeature`: the first run reported `--- FAIL: FuzzUnmarshalFeature (60.15s)` at the end of its time,
  wrote no failing input under `testdata/fuzz/`, and its output was not kept (the command filtered it), so its cause
  is unknown. Three more 60 s runs passed (14,261,595 and 14,694,859 execs in the two whose logs were kept). The host
  was loaded by other agents' gates at the time (load average 29.36 on 12 cores). Not counted as a pass.
