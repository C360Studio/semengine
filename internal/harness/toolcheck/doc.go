// Package toolcheck holds the tests of SemEngine's own tooling: the scripts, Taskfile.yml and the
// CI workflow. They live outside package contract so a change that touches none of the files they
// read need not run them.
//
// The trigger paths are scripts/, internal/harness/, .github/, Taskfile.yml, go.mod, go.sum,
// docs/admission-ledger.yaml, service/base.go, service/service_manager.go,
// service/component_manager.go, .agents/, .claude/, .codex/, .gemini/ and .mcp.json. A test belongs here when every file of the real tree it reads is
// under a trigger path; anything else it needs is planted in a temporary tree. A test that reads
// any other file of the real tree stays in contract. Only review enforces this rule, so each test
// file's reads are listed here for the reviewer to check:
//
//   - ateamshim_test.go: scripts/ateam.
//   - ateamtemplates_test.go: .github/workflows/ci.yml and merge-check.yml, Taskfile.yml,
//     .agents/ateam.json, .agents/review-policy.json, scripts/ateam and the files ateam init writes
//     under .agents/, .claude/, .codex/ and .gemini/.
//   - changedfiles_test.go: scripts/changed-files.sh.
//   - cleanuproots_test.go: scripts/cleanup-roots-check.sh.
//   - cover_test.go: scripts/cover-check.sh and scripts/tree-state.sh.
//   - integrationchanged_test.go: scripts/integration-changed.sh, scripts/changed-files.sh,
//     scripts/test-pkgs.sh and scripts/tree-state.sh.
//   - ledgercheck_test.go: Taskfile.yml.
//   - lintports_test.go: scripts/lint-test-ports.sh.
//   - mergegate_test.go: Taskfile.yml, scripts/verify.sh, .github/workflows/ci.yml and
//     merge-check.yml.
//   - mergewrapper_test.go: scripts/merge-check.sh.
//   - natsversion_test.go: go.mod and internal/harness/natsfixture/nats-image.
//   - portstatus_test.go: scripts/port-status.sh, docs/admission-ledger.yaml,
//     service/base.go, service/service_manager.go and service/component_manager.go.
//   - specwiring_test.go: Taskfile.yml.
//   - testpkgs_test.go: scripts/test-pkgs.sh.
//   - toolschanged_test.go: scripts/tools-changed.sh and scripts/changed-files.sh.
//
// repo_test.go reads go.mod's location only, to find the repository root. The package has no
// non-test code; this file exists so the directory is an ordinary package.
package toolcheck
