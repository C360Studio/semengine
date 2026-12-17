# Proposal: evidence-folder-collision-1043

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:181ac18865da

Track: `quick`: changes one existing requirement of one capability (`nats-fixture`) and adds none. Closes #1043.

## Why

A failed test on the shared NATS server leaves its evidence, `server.log` and `jetstream.json`, in
`<package>/<test>/`. The folder name is the test name with every byte outside `[A-Za-z0-9._-]` replaced by `_`
(`internal/harness/natsfixture/evidence.go`, `safeName`). `TestRead/a/b` and `TestRead/a_b` both become
`TestRead_a_b`, and so does each repeat of one test under `go test -count`. The later failure then replaces both
files of the earlier one, and nothing says so. The `nats-fixture` spec promises one folder per test and server.

Measured at `2cd932e6`: evidence written for `TestRead/a/b`, `TestRead/a_b` and `TestRead/a_b` again leaves one
`server.log`, holding the last one's text.

## What changes

- `keepEvidence` creates its folder instead of reusing one. The first failure gets the name it gets today; when that
  folder is already there, `os.MkdirTemp` makes `<test>-<random number>` beside it. The test's own output already
  names the folder it wrote (`server evidence kept in ...`), so a reader can tell the two apart.
- Unchanged: the folders of a test's own server and of leftover containers, which carry the container ID and so do
  not collide; `safeName`, which keeps a name inside the evidence folder; both file formats; the CI upload.
- `docs/test-infrastructure.md` gets one sentence about the suffix.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A fresh folder for each failure, not a digest of the names in the folder name.** Recommended: it is the smaller
  change, because a digest alone still gives two runs of one test the same folder and would need a run counter as
  well, and it leaves today's folder names as they are when nothing collides. The cost: with the variable set
  locally to the same folder for several runs, evidence of earlier runs now stays until the developer deletes it,
  where today it is overwritten. Other option: the digest plus a counter, which changes every folder name.

## Impact

`internal/harness/natsfixture/evidence.go` and `evidence_test.go`, one sentence in `docs/test-infrastructure.md`, and
the `nats-fixture` spec. No product code, no exported name, no CI workflow, script, Taskfile or agent file changes.

PRs #1051 and #1052 are open beside this one. Neither changes any of these files, so the merge order is free.
