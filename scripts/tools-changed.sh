#!/usr/bin/env bash
# Run task test:tools when a changed file is under a trigger path, else say the tool
# tests were skipped and exit 0 (spec merge-gate, "Tool tests run when their files change").
# The trigger paths are the real-tree files the tool tests read
# (internal/harness/toolcheck/doc.go), plus go.mod and go.sum, which can break their build.
# The changed files come from scripts/changed-files.sh ("How the changed files are found"); when
# it says every test must run, every tool test runs and the reason is printed.
# Usage: tools-changed.sh
set -euo pipefail
cd "$(dirname "$0")/.."

readonly triggers=(scripts/ internal/harness/ .github/ Taskfile.yml go.mod go.sum
  docs/admission-ledger.yaml service/base.go service/service_manager.go service/component_manager.go
  .agents/ .claude/ .codex/ .gemini/ .mcp.json)

run_tools() {
  echo "tool tests run: $1"
  exec task test:tools
}

# changed-files.sh prints its reason on standard error, so it appears just above this line.
changed=$(scripts/changed-files.sh) || run_tools "scripts/changed-files.sh exited $? (reason above)"

while IFS= read -r file; do
  for t in "${triggers[@]}"; do
    # A trigger ending in / is a directory and matches every file under it.
    if [[ "$file" == "$t" || ( "$t" == */ && "$file" == "$t"* ) ]]; then
      run_tools "$file changed"
    fi
  done
done <<<"$changed"

echo "tool tests skipped: no changed file under ${triggers[*]}"
