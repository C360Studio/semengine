# Measurement for the proposal's time table

Run at `b1b70571` on 2026-12-13 by the developer run. This is an estimate, not a timed run of each pull request.

## Package times

Each integration package's time is the `ok` line of the `test:integration` step (log lines between `==> task
test:integration` and `==> task cover:check`) in CI run 48842841267 (`ab14cda4`), job `Integration`:

```sh
gh run view 48842841267 --log --job 150187170223 | sed 's/\x1b\[[0-9;]*m//g' > int.log
sed -n '/==> task test:integration/,/==> task cover:check/p' int.log | grep 'ok ' |
  awk '{for(i=1;i<=NF;i++) if($i ~ /^github.com\/c360studio\/semengine/){p=$i; t=$(i+1)};
        sub("github.com/c360studio/semengine/?","",p); sub("s$","",t); print p, t}' > times.txt
```

29 packages, 1,513 package-seconds; the step's wall time was 817 s. A subset's wall time is estimated as the larger
of its slowest package and its sum times 817/1,513.

## Selection

The prototype below reads changed file names on stdin and prints the integration packages D1 selects, `ALL` for a
file on D2's list, or `NONE`. Each pull request's files come from `gh pr view <n> --json files`; the import graph is
the one at `b1b70571`, not each pull request's base.

```bash
#!/usr/bin/env bash
# Prototype: read changed files on stdin, print the integration packages they reach (or ALL).
set -euo pipefail
module=$(go list -m)
triggers=(go.mod go.sum Taskfile.yml scripts/verify.sh scripts/test-pkgs.sh scripts/tree-state.sh scripts/cover-check.sh .github/workflows/ci.yml graph/lexical/testdata/ configs/)
ints=$(scripts/test-pkgs.sh integration)
godirs=$(git ls-files '*.go' | awk -F/ '{ if (NF == 1) print "."; else { NF--; print } }' OFS=/ | sort -u)
changed_pkgs=()
while IFS= read -r f; do
  [ -z "$f" ] && continue
  for t in "${triggers[@]}"; do
    if [[ "$f" == "$t" || ( "$t" == */ && "$f" == "$t"* ) ]]; then echo ALL "($f)"; exit 0; fi
  done
  d=$f
  while [[ "$d" == */* ]]; do
    d=${d%/*}
    if grep -qxF "$d" <<<"$godirs"; then changed_pkgs+=("$module/$d"); break; fi
  done
done
[ ${#changed_pkgs[@]} -eq 0 ] && { echo NONE; exit 0; }
go list -tags integration -test -f '{{.ImportPath}} {{join .Deps " "}}' $ints |
  awk -v changed="${changed_pkgs[*]}" -v mod="$module" '
    BEGIN { n = split(changed, c, " "); for (i = 1; i <= n; i++) ch[c[i]] = 1 }
    {
      owner = $1; sub(/_test$/, "", owner); sub(/\.test$/, "", owner)
      for (i = 1; i <= NF; i++) { p = $i; sub(/ ?\[.*/, "", p); if (p in ch) hit[owner] = 1 }
    }
    END { for (o in hit) { sub("^" mod, ".", o); print o } }' | sort -u
```

## Output

```text
== #944
NONE
== #923
internal/smoke 221
processor/graph-index-spatial 8
packages=2 sum=229 slowest=221
== #954
gateway/graph-gateway 3
internal/harness/scorecard 33
internal/smoke 221
pkg/fusion/fusionnats 2
pkg/lifecycle 4
processor/graph-index 95
processor/graph-ingest 47
processor/graph-query 255
processor/rule 279
packages=9 sum=939 slowest=279
== #952
component 4
config 22
gateway/graph-gateway 3
graph/clustering 8
graph/embedding 44
graph/follower 53
graph/kvcatalog 2
internal/harness/natsfixture 17
internal/harness/scorecard 33
internal/maxdelivery 15
internal/smoke 221
natsclient 46
natsclient/storagereport 3
output/websocket 67
pkg/fusion/fusionnats 2
pkg/graphview 22
pkg/lifecycle 4
processor/graph-clustering 48
processor/graph-embedding 87
processor/graph-index 95
processor/graph-index-spatial 8
processor/graph-index-temporal 7
processor/graph-ingest 47
processor/graph-lexical 49
processor/graph-query 255
processor/rule 279
service 18
storage/objectstore 49
packages=28 sum=1509 slowest=279
== #948
ALL (go.mod)
```

Estimates: #944 0 s; #923 max(221, 229 x 0.54) = about 220 s; #954 max(279, 939 x 0.54) = about 510 s; #952
max(279, 1,509 x 0.54) = about 815 s; #948 817 s.
