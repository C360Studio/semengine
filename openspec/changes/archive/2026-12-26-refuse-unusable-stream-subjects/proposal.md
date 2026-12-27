# Proposal: refuse-unusable-stream-subjects

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:87b41acfd816

Track: `design`: four Requirements are added to `config-loading`, none is changed. Closes #1170. No gate file changes.
Merges after PR #1178 (#1171 and #1169); no code is written before that. Each verdict below was tried on nats-server
2.15.3 (`notes/evidence.md`).

## Why

A `streams` entry lists the subjects a NATS stream stores. The server refuses some lists: a subject that is not well
formed, two subjects in one list that can match the same message, and a subject that another stream already stores.
SemEngine does not look, so `Config.Validate` and the offline check pass such a configuration. Stream provisioning
(`EnsureStreams`) then fails at boot, after the streams earlier in name order were created or changed.

`config/README.md` leads there. For an output port on `work.>` and a stream on `work.a.>`, it says to add the port's
subject to the entry. That gives `["work.a.>", "work.>"]`, which the server refuses: the wider subject has to replace
the narrower one.

## What changes

- Validation, the offline check and `EnsureStreams` refuse these lists before any stream is created or changed. One
  error names every stream, subject and conflict:
  - a subject that is empty, has an empty part (`a..b`), has a `>` before the end (`a.>.b`) or contains whitespace;
  - a subject listed twice, or two in one list that overlap;
  - two streams whose subjects overlap. The engine's own streams count, so `>` and `*.b` are refused beside `LOGS`. So
    is `logs.>` in another entry when the `LOGS` entry lists no subjects, the case PR #1178 leaves as a release note.
- `config/README.md` says to replace the narrower subject, and not to list both.

## Who breaks

- **Validation fails** for a list that fails at boot today. Nothing that boots is lost, with one exception.
- **The exception:** an entry that repeats a subject, on an existing stream that has as many subjects as the entry has
  lines, for example `["w.a", "w.a"]` on a stream that stores `w.a` and `w.b`. Today the comparison takes the lists as
  equal and boots. Now validation and stream provisioning fail. List each subject once.
- A program that calls `Config.Validate` but never `EnsureStreams` sees the refusal for the first time.

None is known: no `streams` entry in semsource, semconnect, semteams, semboids, semmachina or bbops has such a list
(2026-12-26).

## Not included

The upgrade page (#931), `duplicates: "0s"` (#1166), and moving a subject between two existing streams, which can fail
at boot although the configuration is valid (#1183, found here).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Overlaps between streams are refused as well as faults inside one list** (recommended). Without this, the case PR
  #1178 leaves still fails halfway through boot.
- **A list whose outcome depends on the server's current state is not refused** (recommended). Subjects reserved for
  the server, such as `$JS.API.X`, are refused on a new stream but work on an existing one that sends no
  acknowledgements. An entry without subjects may name a stream that already stores others. Both can fail at boot.
- **An unusual subject such as `a*` stays accepted in an entry** (recommended), because the server takes it as plain
  text. The composition check still refuses it on a port.
- **The repeated subject that boots today by accident is refused** (recommended), as a release note.

Code and tests: `config`, and a test in `composition`. Docs: `config/README.md`, `config/doc.go`,
`docs/admission-ledger.yaml`. No exported name changes.
