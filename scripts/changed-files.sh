#!/usr/bin/env bash
# Print the files a change touches, one per line, for the steps that run only what a change
# needs: scripts/tools-changed.sh and scripts/integration-changed.sh (merge-gate spec, "How the
# changed files are found").
#
#   Outside GitHub Actions: the files git diff reports against the merge base of HEAD
#     and origin/main, plus untracked files that git does not ignore.
#   In Actions, on a pull_request: the files git diff reports against the merge base
#     with origin/$GITHUB_BASE_REF (the CI jobs check out with fetch-depth: 0).
#   In Actions, on a push or any other event: every test must run.
#
# Diffs use --no-renames, so a moved file names both its old and its new path. Paths are printed
# as they are on disk (core.quotePath off), so a name outside ASCII matches a folder or a path
# prefix; a name git quotes even then (one holding a tab, newline, quote or backslash) cannot be
# matched safely. When every test must run (a push, another event, no merge base, a failing git
# command, a quoted path), the script prints the reason on standard error and exits 3; a caller
# runs all of its tests and says why.
# Usage: changed-files.sh
set -euo pipefail
cd "$(dirname "$0")/.."

run_all() {
  echo "$1" >&2
  exit 3
}

base_ref=origin/main
if [ "${GITHUB_ACTIONS:-}" = true ]; then
  case "${GITHUB_EVENT_NAME:-}" in
    push) run_all "a push run in CI runs every test" ;;
    pull_request) base_ref="origin/${GITHUB_BASE_REF:-}" ;;
    *) run_all "CI event '${GITHUB_EVENT_NAME:-}' is not push or pull_request" ;;
  esac
fi

if ! base=$(git merge-base HEAD "$base_ref" 2>/dev/null); then
  run_all "no merge base with $base_ref was found"
fi
if ! changed=$(git -c core.quotePath=false diff --name-only --no-renames "$base"); then
  run_all "git diff against $base_ref failed"
fi
if [ "${GITHUB_ACTIONS:-}" != true ]; then
  if ! untracked=$(git -c core.quotePath=false ls-files --others --exclude-standard); then
    run_all "git ls-files failed"
  fi
  changed=$(printf '%s\n%s' "$changed" "$untracked")
fi
if quoted=$(grep -m 1 '^"' <<<"$changed"); then
  run_all "git quotes the changed path $quoted, which cannot be matched safely"
fi
if [ -n "$changed" ]; then
  printf '%s\n' "$changed" | grep -v '^$' || true
fi
