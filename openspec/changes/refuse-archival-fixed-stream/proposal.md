# Proposal: refuse-archival-fixed-stream

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:99d8c42e7cc9

Track: `quick`. It adds no spec Requirement and changes one, in `max-delivery-observability`. Closes #1141. Milestone
`v0.1.0-alpha.23`. No gate file changes.

## Why

`MAX_DELIVERY_EVENTS` keeps the NATS server's notices about messages that reached their delivery limit. SemEngine fixes
its subject and bounds: 7 days, 64 MiB, oldest dropped first. A `streams` entry or an output port that names it is
refused, so a configuration cannot weaken it.

An `archival_streams` entry that names it is accepted. `EnsureStreams` then removes both bounds and changes `discard`
from `old` to `new`, so an account that is out of space refuses new notices instead of dropping the oldest. The issue
reproduces this on a live server. At `c2e72891`, `Validate` still returns nil for the entry.

The owner decided on #1141 on 2026-12-26 to refuse such an entry in this milestone.

## What changes

- `Config.Validate`, the offline check and `EnsureStreams` refuse an `archival_streams` entry that names
  `MAX_DELIVERY_EVENTS`, before any NATS call. The error is the one a `streams` entry gets:

  ```text
  configuration collides with a fixed framework stream: archival_streams["MAX_DELIVERY_EVENTS"] must not declare
  "MAX_DELIVERY_EVENTS"; remove the declaration and allow SemEngine to provision its fixed policy
  ```

- The framework's other streams (`LOGS`, `HEALTH`, `METRICS`, `FLOWS`, `GOVERNANCE_VERDICT_AUDIT`) may still be declared
  archival, as they may still have a `streams` entry.

## Who breaks

A configuration with this entry no longer loads. The fix is to remove the entry. At the next boot the stream gets its
fixed bounds back, which deletes notices outside them; removing the entry already does this today.

None is known. The Go, JSON, YAML and Markdown files of the default branches of semsource (`ade27262`), semconnect
(`d0d06e00`), semteams (`6d329c7f`), semboids (`b152b66d`), semmachina (`4812ac1d`) and bbops (`c24bc2e3`) were searched
on 2026-12-26. Only semmachina and one semteams test declare archival streams, and all of them are the product's own.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The entry is refused for its name even when its `owner` or `reason` is missing** (recommended). Otherwise the
  operator is told to fill in an entry and, after doing so, to remove it. The other option is to check `owner` and
  `reason` first, as today.

## Impact

Code: `config/stream_bounds.go`. Tests: `config`, `composition`. Docs: `config/README.md`, `config/doc.go`, two rows of
`docs/admission-ledger.yaml`. No exported name changes. No open pull request touches these files; #1143 and #1144 edit
the same package later and are not included.
