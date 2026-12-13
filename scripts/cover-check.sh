#!/usr/bin/env bash
# Enforce 80% statement coverage on the packages listed in targets below: the three
# harness packages every later proof rests on (owner ruling Q3, 2026-09-30), each
# package on the critical list (SETUP 03B design D10) once it is ported, and the
# packages a porting change's design names (setup-04a-02 design D11). A package is
# measured from the unit profile, the integration profile (natsfixture: its owner tests
# need Docker), or both merged (natsclient: its unit and integration lanes test
# different code). A package missing from its profile fails: no statements is not coverage.
# Usage: cover-check.sh [unit-profile integration-profile [integration-packages]]
#   With no arguments it measures the unit profile itself and reads
#   coverage/integration.coverprofile and coverage/integration.pkgs, the profile and the
#   packages of the last `task test:integration` run in this worktree, which must have passed
#   and must have run against the tree as it is now.
#   Given the packages an integration run measured (a file of ./dir names), a floor read from
#   the integration or merged profile whose package is an integration package
#   (scripts/test-pkgs.sh integration) not in that list is skipped and named: verify runs only the
#   integration tests a change can reach, and a package it did not run has the same code, tests and
#   imports as on the base, so its coverage cannot have moved. With two profiles alone every floor
#   is checked.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

readonly threshold=80
readonly module=github.com/c360studio/semengine

# The coverage targets, "<package directory> <profile>", profile one of unit, integration
# or merged. A change that ports a package on the critical list adds its line here.
readonly targets=(
  "internal/harness/lifecycletest unit"
  "internal/harness/probe unit"
  "internal/harness/natsfixture integration"
  "message unit"
  "payloadregistry unit"
  "natsclient merged"
  # setup-04a-02 design D11.
  "processor/graph-ingest merged"
  "graph merged"
  "graph/kvcatalog merged"
  "graph/readiness unit"
  "graph/inference unit"
  "pkg/projection unit"
  "internal/graphmutation unit"
  "component merged"
  "storage/storeregistry unit"
  "pkg/lifecycle merged"
  # simplify-04a-13 design D2: the storage report code moved out of natsclient.
  "natsclient/storagereport merged"
  # setup-04a-03-boot-config-manager design D5.
  "config merged"
  # setup-04a-03-boot-service-base design D7.
  "service merged"
  # port-composition design, "Ledger, coverage, issues, order" (03B D10's list).
  "composition unit"
  # setup-04a-04-graph-roots-objectstore-store design D9: the Store is a consumer-facing storage primitive; its
  # unit and integration lanes test different code.
  "storage/objectstore merged"
  # setup-04a-04-graph-roots-embedding design D8: graph/embedding is on the 03B critical list; its unit lane
  # (fakes, synctest) and integration lane (real NATS) test different code.
  "graph/embedding merged"
  # setup-04a-04-graph-roots-graphview task 4.3: pkg/graphview is on the 03B critical list (03B design D10); its
  # unit lane runs the fake source in synctest and alone holds the floor.
  "pkg/graphview unit"
  # setup-04a-04-graph-roots-clustering task 4.4 (design D5, floor 80%): the unit lane (counting fake bucket, Rapid
  # histories) holds the floor alone.
  "graph/clustering unit"
  # setup-04a-05-fusion task 3.1 (inventory § 7, 03B critical list): pkg/fusion has no integration test; its
  # fusionvocab subpackage is not on the list.
  "pkg/fusion unit"
  # setup-04a-05-fusionnats design D6 (03B critical list): the unit lane (a fake requester) holds the floor alone;
  # the integration lane drives the same methods against real responders.
  "pkg/fusion/fusionnats unit"
  # graph/lexical is in-memory only: its unit lane is the whole of its tests.
  "graph/lexical unit"
  # setup-04b-02-lexical-processor task 3.1: entitytext is the one text rule graph-embedding and graph-lexical
  # share, in-memory only, so its unit lane holds the floor alone; graph-lexical's unit lane (fakes) and
  # integration lane (real NATS and an object store) test different code.
  "graph/entitytext unit"
  "processor/graph-lexical merged"
  # processor/rule/expression is in-memory only: its unit lane is the whole of its tests.
  "processor/rule/expression unit"
  # processor/rule's rule state is tested only against real NATS (integration lane); the rest of the package is
  # in-memory (unit lane), so the floor holds over both lanes merged.
  "processor/rule merged"
)

# The unit profile's packages: every target measured from it, alone or merged.
unit_packages=()
for target in "${targets[@]}"; do
  read -r dir kind <<<"$target"
  case "$kind" in
  unit | merged) unit_packages+=("./$dir/") ;;
  integration) ;;
  *)
    echo "cover: target $dir: unknown profile $kind" >&2
    exit 1
    ;;
  esac
done

ran_file=
if [ $# -eq 2 ] || [ $# -eq 3 ]; then
  unit=$1 integration=$2 ran_file=${3:-}
else
  mkdir -p coverage
  unit=coverage/unit.coverprofile
  # Its output is printed: a test that fails here must be named, not discarded.
  go test -count=1 -coverprofile="$unit" "${unit_packages[@]}"
  integration=coverage/integration.coverprofile
  # task test:integration removes coverage/integration.tree before go test and writes the
  # tree's fingerprint there only after go test passed: a profile without that file, or with
  # another tree's fingerprint, is refused, not trusted. A failing tree-state.sh ends the
  # script here (set -e), so an empty fingerprint never matches an empty file.
  now=$(scripts/tree-state.sh)
  if [ ! -f coverage/integration.tree ] || [ ! -f coverage/integration.pkgs ] ||
    [ "$(cat coverage/integration.tree)" != "$now" ]; then
    echo "cover: no passing integration run measured this tree; run task test:integration" >&2
    exit 1
  fi
  ran_file=coverage/integration.pkgs
fi

# not_run DIR succeeds when DIR is an integration package the integration run did not measure.
# Package names are compared without a leading ./ or a trailing /.
not_run() { return 1; }
if [ -n "$ran_file" ]; then
  normalize() { tr ' ' '\n' | sed -e 's|^\./||' -e 's|/$||' | grep -v '^$' || true; }
  integration_dirs=$(scripts/test-pkgs.sh integration | normalize)
  # The record holds the package arguments go test was given (./natsclient/..., an import path,
  # ./natsclient/), so they are resolved to folders the way go test resolved them. One that names
  # no package refuses the record rather than skipping a floor.
  # shellcheck disable=SC2207 # the record is a space-separated argument list.
  ran_args=($(cat "$ran_file"))
  ran_dirs=
  if [ ${#ran_args[@]} -gt 0 ]; then
    if ! modroot=$(go list -m -f '{{.Dir}}') ||
      ! listed=$(go list -tags integration -f '{{.Dir}}' "${ran_args[@]}"); then
      echo "cover: cannot resolve the packages the integration run measured (${ran_args[*]}); run task test:integration" >&2
      exit 1
    fi
    ran_dirs=$(while IFS= read -r d; do
      if [ "$d" = "$modroot" ]; then echo .; else echo "${d#"$modroot"/}"; fi
    done <<<"$listed")
  fi
  not_run() {
    grep -qxF -- "$1" <<<"$integration_dirs" && ! grep -qxF -- "$1" <<<"$ran_dirs"
  }
fi

# Percent of statements covered in one package, over one or more profiles. A block
# (file:range) appearing in several package runs or profiles counts once, covered if
# any run covered it.
percent() { # package profile...
  local pkg=$1
  shift
  awk -v pkg="$pkg" '
    FNR == 1 && /^mode:/ { next }
    {
      split($1, loc, ":"); file = loc[1]
      dir = file; sub(/\/[^\/]*$/, "", dir)
      if (dir != pkg) next
      stmts[$1] = $2
      if ($3 > 0) hit[$1] = 1
    }
    END {
      for (b in stmts) { total += stmts[b]; if (b in hit) covered += stmts[b] }
      if (total == 0) { print "none"; exit }
      printf "%.1f\n", 100 * covered / total
    }' "$@"
}

fail=0
check() { # package-directory label profile...
  local name=$1 label=$2 pct
  shift 2
  pct=$(percent "$module/$name" "$@")
  name=${name#internal/harness/}
  if [ "$pct" = none ]; then
    echo "cover: $name: no statements in the $label profile ($*)"
    fail=1
  elif awk -v p="$pct" -v t="$threshold" 'BEGIN { exit !(p < t) }'; then
    echo "cover: $name $pct% < $threshold% ($label profile)"
    fail=1
  else
    echo "cover: $name $pct% ($label profile)"
  fi
}
for target in "${targets[@]}"; do
  read -r dir kind <<<"$target"
  if [ "$kind" != unit ] && not_run "$dir"; then
    echo "cover: ${dir#internal/harness/} skipped: its integration tests did not run for this change"
    continue
  fi
  case "$kind" in
  unit) check "$dir" unit "$unit" ;;
  integration) check "$dir" integration "$integration" ;;
  merged) check "$dir" "merged unit and integration" "$unit" "$integration" ;;
  esac
done

if [ "$fail" -ne 0 ]; then echo "cover: FAILED (threshold $threshold%)"; exit 1; fi
echo "cover: ok (threshold $threshold%)"
