# Proposal: check-remaining-stored-keys

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:39f6e7bb9f4c

Track: `quick`. It adds no spec Requirement; two Requirements of `config-manager` change. Closes #1120. Milestone
`v0.1.0-alpha.22`. **Breaking.** No gate file changes.

## Why

A process keeps its configuration in a NATS bucket, and other programs can write there. alpha.21 checks a value stored
under `nats`, `model_registry` or `components.<name>` the way it checks the same section of a file. Two stored paths
were left out (#1120, both reproduced there):

- A key such as `nats.anything` or `model_registry.anything` is read as if it were `nats` or `model_registry`. At start
  its value changes the connection settings, or replaces the whole model registry, with no check and no log line.
- A stored `services.metrics` with `"Enabled": true` is applied, while a file with the same text is refused because the
  key must be written `enabled`.

## What changes

1. Only the exact keys `nats` and `model_registry` are applied. `Start` ignores `nats.<x>` and `model_registry.<x>`, as
   it ignores any key that is not its own, and logs a warning naming the key.
2. A stored `services.<name>` gets the same check as a stored component. With a key in another letter case, `Start`
   fails, naming the key and how to repair it. Written while the process runs, the value is logged as an error and not
   applied. A service's own `config` is still not checked: its keys belong to the service.

## Who breaks

Whoever writes such a value into the bucket by hand or with a tool. The engine writes neither.

No consumer does. The code, scripts and Markdown of semteams, semboids, semconnect, semsource, semmachina and bbops were
searched on 2026-12-25 for writes to the bucket; the commits are in `notes/consumers.md`. One, a semteams test, stores a
service entry, and its keys are spelled as the check wants them. Buckets of running deployments could not be seen.

- A setting that reached the process through `nats.<x>` or `model_registry.<x>` stops applying: move it to the exact
  key. The warning names the key to look for.
- A stored service with a key in another letter case stops the next start: write the key as the error says.

The release note, in the pull request body, says both.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **`Start` logs a warning for each `nats.<x>` or `model_registry.<x>` key it ignores** (recommended). Such a key has
  an effect today, and without the line it would stop having one in silence. The warning repeats at every start until
  the key is deleted. The other option ignores the key without a message, as for keys the engine has never applied.

Already decided on the issue (2026-12-25) and not asked again: these keys are ignored, not refused, and a stored
service is checked as a file's is.

## Impact

Code: `config/manager.go` and tests. Docs: `config/README.md`, `config/doc.go`, the `config` row of
`docs/admission-ledger.yaml`. No new exported name. #1118 (PR #1129) also works in `config`; neither needs the other,
and whichever merges second merges `main` first.
