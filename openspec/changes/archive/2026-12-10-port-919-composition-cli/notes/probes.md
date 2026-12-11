# Pin probes for port-919-composition-cli

Scratch copy: the SemStreams tree at pin `8b99efe9` extracted with `git archive 8b99efe9` into a local scratch
directory (local only), go1.26.4 darwin/arm64.

- **P1.** `go test -count=1 ./composition/cli/` at the pin: `ok` (the pin's three tests pass).
- **P2.** The file below, added beside the pin's `main_test.go` (it reuses that file's `frameworkRegistry`,
  `writeConfig`, `configWithError` and `configWithWarnings`), run with `go test -count=1 -run TestProbe919 -v
  ./composition/cli/`. Output follows the file; temporary paths shortened to `<tmp>`.

```go
package cli_test

import (
    "bytes"
    "errors"
    "fmt"
    "os"
    "path/filepath"
    "testing"

    "github.com/c360studio/semstreams/composition/cli"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestProbe919(t *testing.T) {
    registry := frameworkRegistry(t)
    errPath := writeConfig(t, "errors.json", configWithError)
    okPath := writeConfig(t, "warn.json", configWithWarnings)
    bad := filepath.Join(t.TempDir(), "bad.json")
    os.WriteFile(bad, []byte("{not json"), 0o600)
    unknownKey := writeConfig(t, "uk.json", `{"version":"1.0.0","platform":{"org":"cli","id":"test","environment":"test"},"bogus":1,"components":{}}`)
    cases := []struct {
        name string
        args []string
    }{
        {"no args", nil},
        {"unknown verb", []string{"serve"}},
        {"validate no path", []string{"validate"}},
        {"validate two paths", []string{"validate", okPath, okPath}},
        {"validate missing file", []string{"validate", "/nonexistent.json"}},
        {"validate bad json", []string{"validate", bad}},
        {"validate unknown top key", []string{"validate", unknownKey}},
        {"graph no path", []string{"graph", "--mermaid"}},
        {"graph errors json", []string{"graph", errPath}},
        {"graph errors mermaid", []string{"graph", "--mermaid", errPath}},
        {"graph unknown flag", []string{"graph", okPath, "--dot"}},
        {"catalog extra arg", []string{"catalog", "x"}},
        {"validate --mermaid", []string{"validate", "--mermaid", okPath}},
    }
    for _, c := range cases {
        var out, errb bytes.Buffer
        code := cli.Main(c.args, registry, &out, &errb)
        fmt.Printf("%-26s exit=%d stdout=%dB stderr=%q\n", c.name, code, out.Len(), firstLine(errb.String()))
    }
    var errb bytes.Buffer
    fmt.Printf("%-26s exit=%d\n", "nil registry", cli.Main([]string{"catalog"}, nil, &bytes.Buffer{}, &errb))
    fmt.Printf("%-26s exit=%d\n", "catalog write fails", cli.Main([]string{"catalog"}, registry, failWriter{}, &errb))
    fmt.Printf("%-26s exit=%d\n", "validate errs write fails", cli.Main([]string{"validate", errPath}, registry, failWriter{}, &errb))
    fmt.Printf("%-26s exit=%d\n", "mermaid write fails", cli.Main([]string{"graph", "--mermaid", okPath}, registry, failWriter{}, &errb))
    for _, a := range []string{"catalog", "validate", "graph", "Catalog", "--validate", ""} {
        fmt.Printf("IsVerb(%q)=%v\n", a, cli.IsVerb(a))
    }
    code, ok := cli.Dispatch([]string{"serve"}, registry, &bytes.Buffer{}, &errb)
    fmt.Printf("Dispatch(serve)=%d,%v\n", code, ok)
}

func firstLine(s string) string {
    for i, r := range s {
        if r == '\n' {
            return s[:i]
        }
    }
    return s
}
```

```text
no args                    exit=2 stdout=0B stderr="composition verbs:"
unknown verb               exit=2 stdout=0B stderr="composition verbs:"
validate no path           exit=2 stdout=0B stderr="composition verbs:"
validate two paths         exit=2 stdout=0B stderr="composition verbs:"
validate missing file      exit=2 stdout=0B stderr="composition: load /nonexistent.json: failed to load /nonexistent.json: cannot stat config file: stat /nonexistent.json: no such file or directory"
validate bad json          exit=2 stdout=0B stderr="composition: load <tmp>/bad.json: failed to load <tmp>/bad.json: invalid JSON structure: malformed JSON: unclosed brackets (depth=1)"
validate unknown top key   exit=0 stdout=455B stderr=""
graph no path              exit=2 stdout=0B stderr="composition verbs:"
graph errors json          exit=0 stdout=33B stderr=""
graph errors mermaid       exit=0 stdout=13B stderr=""
graph unknown flag         exit=2 stdout=0B stderr="composition verbs:"
catalog extra arg          exit=0 stdout=859790B stderr=""
validate --mermaid         exit=2 stdout=0B stderr="composition verbs:"
nil registry               exit=2
catalog write fails        exit=2
validate errs write fails  exit=2
mermaid write fails        exit=2
IsVerb("catalog")=true
IsVerb("validate")=true
IsVerb("graph")=true
IsVerb("Catalog")=false
IsVerb("--validate")=false
IsVerb("")=false
Dispatch(serve)=0,false
```

- **P3. Callers at the pin.** `git grep -n 'compositioncli\.\|cli\.Dispatch' 8b99efe9 -- '*.go'` outside
  `composition/cli/`: `cmd/semstreams/main.go:60,69` and `cmd/e2e-semstreams/main.go:61,70` call `IsVerb` then
  `Main`; `internal/boot/run.go:104-106` calls `Main` with `VerbValidate` and compares with `ExitOK` (the `--validate`
  flag). No file calls `Dispatch`. `git log --oneline -S 'cli.Dispatch' 8b99efe9` lists only `c3a17741` (the design
  that proposed it) and `78fe095c` (the commit that added the package); neither adds a caller.
- **P4. It builds here.** The pin's `main.go` copied to `composition/cli/` in this repository at `4b4b499d` with
  `c360studio/semstreams/` replaced by `c360studio/semengine/` in its imports: `go build ./composition/cli/` and
  `go vet ./composition/cli/` pass (the copy was removed afterwards).
