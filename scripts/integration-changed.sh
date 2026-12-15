#!/usr/bin/env bash
# Run the integration tests of the packages a change can reach, and say which ran and which were
# skipped (integration-test-runner spec, "Integration tests run when a change can reach them").
#
# A changed file (scripts/changed-files.sh) belongs to the nearest folder at or above it that
# holds a .go file; a file under no such folder (docs/, openspec/) belongs to no package. An
# integration package runs when a changed package is the package itself or is in the Deps that
# go list -tags integration -test reports for any of its test variants. A changed _test.go file
# reaches only its own package: Go compiles it into no other package's tests.
#
# The import graph cannot see every input, so a change to a path in run_all_paths runs every
# integration package: module files, the NATS image pin (natsfixture embeds it), the Task pin, the
# Taskfile, CI and the scripts that run these tests, and the folders whose files tests in other
# packages read: graph/lexical/testdata/ (graph/clustering, processor/graph-query and
# internal/harness/scorecard read its scorecard corpus) and configs/ (service reads its alert
# rules). A test that starts reading a file outside its own package adds the path here.
#
# Every package also runs when changed-files.sh says every test must run (a push to main in CI)
# or when the import graph cannot be read. When no package is reached, no test runs, and the
# script writes what task test:integration writes after a pass, with an empty package list and an
# empty profile, so task cover:check checks this tree.
# Usage: integration-changed.sh
set -euo pipefail
cd "$(dirname "$0")/.."

readonly run_all_paths=(go.mod go.sum .task-version Taskfile.yml .github/workflows/ci.yml
  internal/harness/natsfixture/nats-image scripts/verify.sh scripts/test-pkgs.sh scripts/tree-state.sh
  scripts/cover-check.sh scripts/changed-files.sh scripts/integration-changed.sh
  graph/lexical/testdata/ configs/)

run_all() {
  echo "integration tests run: every package: $1"
  exec task test:integration
}

# changed-files.sh prints its reason on standard error, so it appears just above this line.
changed=$(scripts/changed-files.sh) || run_all "scripts/changed-files.sh exited $? (reason above)"

while IFS= read -r file; do
  for p in "${run_all_paths[@]}"; do
    # A path ending in / is a folder and matches every file under it.
    if [[ "$file" == "$p" || ( "$p" == */ && "$file" == "$p"* ) ]]; then
      run_all "$file changed"
    fi
  done
done <<<"$changed"

ints=$(scripts/test-pkgs.sh integration) || run_all "scripts/test-pkgs.sh integration failed"
module=$(go list -m) || run_all "go list -m failed"

# Every folder that holds a .go file, tracked or untracked, as git names it ("." for the root).
godirs=$(git -c core.quotePath=false ls-files --cached --others --exclude-standard -- '*.go' |
  awk -F/ '{ if (NF == 1) print "."; else { NF--; print } }' OFS=/ | sort -u)

# changed_tests holds the packages of changed _test.go files, changed_pkgs those of every other file.
changed_pkgs=() changed_tests=()
while IFS= read -r file; do
  [ -n "$file" ] || continue
  dir=$file
  while :; do
    if [[ "$dir" == */* ]]; then dir=${dir%/*}; else dir=.; fi
    if grep -qxF -- "$dir" <<<"$godirs"; then
      pkg=$module
      [ "$dir" = . ] || pkg=$module/$dir
      if [[ "$file" == *_test.go ]]; then changed_tests+=("$pkg"); else changed_pkgs+=("$pkg"); fi
      break
    fi
    [ "$dir" != . ] || break
  done
done <<<"$changed"

# One line per package go list reports for the integration packages and their tests: the package
# it belongs to (ForTest for a test variant, else its own import path), then its Deps. A dep may
# carry a " [<pkg>.test]" suffix, which splits into its own field and matches nothing. The
# generated test main (ImportPath <pkg>.test) belongs to no integration package and is ignored;
# its imports are the variants' imports.
# shellcheck disable=SC2086 # ints is a space-separated package list.
if ! graph=$(go list -tags integration -test \
  -f '{{if .ForTest}}{{.ForTest}}{{else}}{{.ImportPath}}{{end}} {{join .Deps " "}}' $ints); then
  run_all "the import graph could not be read (go list failed)"
fi
int_paths=$(for p in $ints; do if [ "$p" = . ]; then echo "$module"; else echo "$module/${p#./}"; fi; done)
selected=$(awk -v changed="${changed_pkgs[*]:-}" -v tests="${changed_tests[*]:-}" -v ints="$(paste -sd ' ' - <<<"$int_paths")" -v mod="$module" '
  BEGIN {
    n = split(changed, c, " "); for (i = 1; i <= n; i++) ch[c[i]] = 1
    n = split(tests, t, " "); for (i = 1; i <= n; i++) own[t[i]] = 1
    n = split(ints, p, " "); for (i = 1; i <= n; i++) isint[p[i]] = 1
  }
  ($1 in isint) {
    owner = $1
    if (owner in own) hit[owner] = 1
    for (i = 1; i <= NF; i++) if ($i in ch) hit[owner] = 1
  }
  END {
    for (o in hit) { if (o == mod) print "."; else { sub("^" mod "/", "./", o); print o } }
  }' <<<"$graph" | LC_ALL=C sort -u | paste -sd ' ' -)

skipped=$(for p in $ints; do [[ " $selected " == *" $p "* ]] || echo "$p"; done | paste -sd ' ' -)
echo "integration tests skipped: ${skipped:-none}"
if [ -z "$selected" ]; then
  echo "integration tests run: none (no changed package reaches an integration package)"
  mkdir -p coverage
  echo "mode: atomic" >coverage/integration.coverprofile
  : >coverage/integration.pkgs
  scripts/tree-state.sh >coverage/integration.tree
  exit 0
fi
echo "integration tests run: $selected"
# shellcheck disable=SC2086 # selected is a space-separated package list.
exec task test:integration -- $selected
