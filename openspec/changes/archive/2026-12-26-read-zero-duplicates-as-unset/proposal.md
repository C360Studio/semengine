# Proposal: read-zero-duplicates-as-unset

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:cb2a2d59fe04

Track: `quick`: one Requirement of `config-loading` changes, none is added. Closes #1166. No gate file changes. Merges
after #1178, which changes the same function and other Requirements; nothing here depends on its wording.

## Why

`duplicates` in a `streams` entry is how long the NATS server remembers a message ID, so that a repeated publish is
dropped. When the field is left out, the server chooses the window for a new stream, usually 2 minutes, and an existing
stream keeps the one it has.

`"0s"` is accepted and is meant as "no window of my own": a new stream gets the server's window. On an existing stream,
though, zero is compared with the live window (`notes/evidence.md`):

- **A longer window is cut.** A stream with a window of one hour is set to 2 minutes at the next boot, so a publish
  repeated later than that is no longer covered. The log line is at Info and does not say that anything was shortened.
- **The stream is updated at every boot**, for a difference that never goes away, because the server replaces the zero.

The owner decided on #1166 on 2026-12-26: read a `duplicates` of `0s` as not set, so an existing stream keeps its window
and no difference is reported.

## What changes

- An existing stream keeps its window when the entry's `duplicates` is zero, however zero is written (`0s`, `0`, `0d`),
  also when another setting of the stream is updated. No difference in the window is reported.
- Everything else that holds for an omitted window then holds for zero: a window longer than the `max_age` applied to the
  stream is still shortened to it, with a warning.

A new stream is created as today, and `Validate` accepts zero as today.

## Who breaks

- **A window is no longer reset to the server's** by `"duplicates": "0s"`. To shorten a longer one, write the window, such
  as `"2m"`. Nothing fails: validation and stream provisioning pass as before.
- **A window that an earlier version cut does not come back.** The stream keeps the 2 minutes it has now. Write the
  wanted window in the entry.

None is known: in the default branches of semsource, semconnect, semteams, semboids, semmachina and bbops, no `streams`
entry has a zero window (2026-12-26).

## Not included

- A window that is negative or under 100ms (#1137, backlog). It is still sent to the server.
- Subjects of a `streams` entry (#1171, #1169, #1170).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Zero never means "turn the check for repeated messages off"** (recommended). It does not today either: the server
  replaces zero with its own window. `config/README.md` will say so.
- **A window already cut to 2 minutes is a release note, not a repair** (recommended). The engine cannot know what the
  window was.

Code and tests: `config`. Docs: `config/README.md`, the `StreamConfig` comment, `docs/admission-ledger.yaml`. No exported
name changes.
