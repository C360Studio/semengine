# Review round 1: null coordinates, property numbers, fuzz targets

Record: PR #896 comment 7484614721 (codex, gpt-6-astra, high), REQUEST CHANGES at `4f25594c`.

## Choices the findings left open

- **B1.** `Position.UnmarshalJSON` decodes into `[]*float64` and refuses a nil element with
  `geojson: position element <i> is null, want a number`. Every geometry kind, collections and both feature decoders
  reach positions only through this method, so the one check covers them.
- **B2.** `UnmarshalFeature`'s second decode uses `json.Decoder.UseNumber`; its first parse, `json.Unmarshal` into a
  map, still refuses trailing data, so one `Decode` reads the whole document. Properties now hold `json.Number`
  where they held `float64`; the spec already said exact Go representation is not promised. semconnect reads no
  decoded property value (`git grep Properties` under `message/oms` at `dff1265`), so no consumer changes.
- **B3.** One fuzz target per decoder family. The oracle is encoding/json's generic decoder with `UseNumber`: for
  every accepted input, the written geometry (type, coordinates as numbers, members; a missing or null geometries
  list as empty) and properties must equal the input's, and decode-then-encode must be stable. encoding/json matches
  member names in any letter case (`go doc encoding/json Unmarshal`: "preferring an exact match but also accepting a
  case-insensitive match"), which the generic map does not; the first exploratory run found that (`{"tYpe":...}`),
  so an input naming a GeoJSON member in another case is checked for stability only. The three inputs it found are
  kept under `graph/geo/geojson/testdata/fuzz/` as seeds. The leniency is listed in the ledger row's known risks; no
  contract promises case-sensitive names.

## Failing first

`go test -count=1 -run 'RefusesNullCoordinates|PreservesPropertyNumbers' ./graph/geo/geojson` before the fixes:

```text
--- FAIL: TestUnmarshal_RefusesNullCoordinates (0.00s)
    --- FAIL: TestUnmarshal_RefusesNullCoordinates/position_longitude (0.00s)
        decode_test.go:39: decoded a null coordinate without error
    (and the same line for position_altitude, point, multipoint, polygon_ring, polygon_in_a_collection,
    feature_geometry, feature_collection)
--- FAIL: TestFeature_PreservesPropertyNumbers (0.00s)
    decode_test.go:65: properties = {"big":9007199254740992,"nested":{"list":[1.5,9007199254740996]},"small":7}, want {"big":9007199254740993,"nested":{"list":[1.50,9007199254740995]},"small":7}
    decode_test.go:74: (the same, for the collection)
```

## Mutation checks

Mutants: `position.go` with the null check replaced by `continue` (a null reads as zero again); `feature.go` without
`dec.UseNumber()`. Each through `task mutate:check -- -pkg ./graph/geo/geojson -test <test> -file <file> -mutant
<copy> -expect <line>`; every verdict was "detection: each of the 3 mutant runs failed the named test with an expected
line, and the after-run passed":

| Mutant | Test | Expected line |
| --- | --- | --- |
| null as zero | `TestUnmarshal_RefusesNullCoordinates` | `decode_test.go:39` |
| null as zero | `FuzzUnmarshalGeometry` (seed replay) | `fuzz_test.go:68` |
| null as zero | `FuzzUnmarshalFeature` (seed replay) | `fuzz_test.go:95` |
| null as zero | `FuzzUnmarshalFeatureCollection` (seed replay) | `fuzz_test.go:129` |
| no `UseNumber` | `TestFeature_PreservesPropertyNumbers` | `decode_test.go:65` |
| no `UseNumber` | `FuzzUnmarshalFeature` (seed replay) | `fuzz_test.go:95` |
| no `UseNumber` | `FuzzUnmarshalFeatureCollection` (seed replay) | `fuzz_test.go:129` |

All seven ran on the committed test files; earlier attempts that named a helper's line were inconclusive and are not
counted.

## Fuzz runs

Seed replay: `task test:unit` runs the seeds of all three targets.

Exploration, each `go test -run '^$' -fuzz '^<target>$' -fuzztime 60s ./graph/geo/geojson/`:

- First pass (before the case-folding exclusion): each target failed within seconds on a case-folded member name;
  the inputs are the three seeds under `testdata/fuzz/`.
- Second pass, after it: `FuzzUnmarshalGeometry` 15,490,870 execs, `FuzzUnmarshalFeature` 14,587,728,
  `FuzzUnmarshalFeatureCollection` 13,526,089; no failure.
