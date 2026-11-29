# Proposal: rule-core-05-state-actions

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:974186071542

Track: `design`. Rule-core split plan PR 5. Changes `rule-actions` and `rule-definitions`. Closes #294.

## Why

Five built-in action types load but do not run: three lifecycle moves, a predicate-group reconcile through the
pack's projection contract, and a KV document write. At SemStreams, a KV write with no writer silently does nothing;
an unfilled name is written as its own text, into a bucket the write creates; a lifecycle action with no manager fails
each time its rule fires; and the bucket guard is spelt three times from two exported functions.

## What changes

- A lifecycle action moves the participant through the lifecycle manager, which the action runner gets once; with no
  manager, a rule using one is refused at load.
- A reconcile action replaces or clears the rules' statements of one predicate group through the projection client.
  The contracts a pack's reconcile actions need are worked out from all its rules when it loads, and a rule whose
  target is outside them is refused then.
- A KV write fills every name or fails, checks its key, never writes a bucket the framework catalogues as its own,
  and writes only into a bucket that exists. The rule engine's own state buckets are not catalogued yet; PRs 7, 8 and
  11 add them.
- The framework-bucket guard becomes one check that returns an error.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A judge reads the design before any code** (task 1.2), as your ruling of 2026-11-29 on #9 allows.
- **A pack's projection contracts stay inside the rule processor (recommended).** A product checking its own pack
  with `Load` then gets every reconcile action refused; it checks such packs by starting the processor (PR 8). This
  narrows PR 2's promise that a product checks its packs with `Load`. The other way exports the derivation, with a
  contract line and a test shaped like a product's use.
- **The framework-bucket guard becomes one check that returns the refusal (recommended).** Its three callers, the
  rule's load, the action after it fills its names, and the KV writer, then cannot ask one half and forget the other,
  and the two old names go. The other way keeps both names and calls them together at every site.
- **A KV write goes only into a bucket that already exists (recommended).** A misspelt bucket, or one filled from a
  message, then fails naming it, instead of creating a new bucket no reader looks in. No product rule writes KV
  today; a product that adds one creates its bucket first. The other way creates the bucket on first write, as
  SemStreams does.
- **A reconcile that meets a concurrent change tries again, five attempts in all (recommended).** It re-sends what it
  worked out the first time, never a refilled value, and a write that may have landed is never retried. semteams'
  research rules reconcile a run entity that other rules and the lifecycle manager also write; a lost reconcile is
  not rerun. This matches what you approved for remove and update. The other way fails on the first conflict.
- **The lifecycle manager is handed to the action runner once (recommended).** A missing manager is then a refusal
  when rules load and a mismatch is a startup error, never a failure each time a rule fires. The other way reads it
  from each firing's context, where a missing one is found only when a rule fires.
- **The lifecycle and ownership records come over as requirements, not files (recommended).** This reverses PR 3's
  plan to port the lifecycle record here: SemStreams' records for these actions were superseded or govern code
  already here, so their rule-side decisions become spec requirements, as PR 2 did. Changed from them: the current
  time stays available to rules (ruled on PR 3), a reconcile retries, a missing manager is refused at load, a
  lifecycle move's reason and its field values are filled like any other text, a KV write never creates a bucket,
  and a reconcile replaces only what rules wrote. The other way ports the lifecycle record noting these changes.

## Impact

`processor/rule` (partial until PR 12), `graph/kvcatalog`, the ledger, the rule docs. From PR 8, semteams and semboids
hand their lifecycle manager to the rule registration, or their lifecycle rules are refused at boot, naming the cause.
About 3,345 SemStreams lines carried, in three review units; #795 merged first and this edits `syntax.md` on top.
