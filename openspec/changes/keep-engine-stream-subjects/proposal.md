# Proposal: keep-engine-stream-subjects

Approved-by:

Track: `quick`: one Requirement of `config-loading` changes, none is added. Closes #1171. No gate file changes.

## Why

A `streams` entry sets the subjects a NATS stream stores. When the entry lists none, two things go wrong at boot
(`notes/evidence.md`):

- **An engine stream loses its messages.** An entry for `LOGS`, `HEALTH`, `METRICS`, `FLOWS` or
  `GOVERNANCE_VERDICT_AUDIT` that sets only the bounds also replaces the subjects. `LOGS` then stores the subject `LOGS`
  instead of `logs.>`, and every log publish to it fails.
- **Any other stream is updated at every boot.** The server gives it its own name as its subject. Each boot compares that
  with the empty list, logs a difference and sends an update that changes nothing.

The owner decided on #1171 on 2026-12-26 to fix both here, and that an engine stream keeps the engine's subjects.

## What changes

- An entry for one of those five streams that lists no `subjects` keeps the engine's. Every other field is still taken
  from the entry as written. The next boot repairs a stream that an earlier version changed.
- The port check compares with the same subjects: a port on `logs.x` is accepted beside such an entry.
- An ordinary entry with no `subjects` is compared as the stream's own name, so a stream that has that subject is neither
  reported nor updated.
- An existing stream with no subjects of its own, because it copies other streams, is still given none.

## Who breaks

Only a configuration that has an entry without `subjects` for one of the five streams:

- **Stream provisioning fails** when another stream stores subjects that overlap the engine's, such as `logs.>` beside
  an empty `LOGS` entry. This boots today. Validation still passes.
- **Validation fails** for a port that uses the stream's bare name, such as `LOGS`, as its subject.

To keep today's behaviour in both cases, write it: `"subjects": ["LOGS"]`.

None is known: no file in the default branches of semsource, semconnect, semteams, semboids, semmachina and bbops has a
`streams` entry for one of the five (2026-12-26).

## Not included

Issues #1166 (`duplicates: "0s"`), #1169 (an input port on a stream that copies others) and #1170 (a subject list the
server refuses, which would catch the overlap above before boot) change the same code and wait for this one.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An ordinary stream that exists with other subjects is still set to its own name** (recommended) when its entry lists
  none, as today. This is what a new stream gets and what the port check assumes. The other option leaves the subjects
  it has, which would make the port check wrong for it.
- **The overlap above is a release note, not a new check** (recommended). The other option adds the check here; it
  belongs to #1170.

## Impact

Code: `config/stream_bounds.go`, `config/stream_drift.go`. Tests: `config`. Docs: `config/README.md`, `config/doc.go`,
the `StreamConfig` comment, the `config` row of `docs/admission-ledger.yaml`. No exported name changes.
