# Proposal: keep-engine-stream-subjects

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:01a68fd9da3a

Track: `quick`: three Requirements of `config-loading` change, none is added. Closes #1171 and #1169. No gate file
changes. Revised after the judge's [ruling](https://github.com/C360Studio/semengine/pull/1178#issuecomment-8101453251).

## Why

A `streams` entry sets the subjects a NATS stream stores. An entry that lists none goes wrong (`notes/evidence.md`):

- **An engine stream loses its messages.** An entry for `LOGS`, `HEALTH`, `METRICS`, `FLOWS` or
  `GOVERNANCE_VERDICT_AUDIT` that sets only bounds replaces the subjects too. `LOGS` then stores the subject `LOGS`
  instead of `logs.>`, and every log publish to it fails.
- **Any other stream is updated at every boot**, for a difference that is none. If it stored other subjects, such as
  `work.>`, they are replaced by its name, and later publishes to them fail.
- **A working reader is refused** (#1169). A stream that copies others has no subjects of its own. The port check assumes
  it stores only its name, and refuses an input port on the subjects it copies.

The owner decided on #1171 on 2026-12-26 that an engine stream keeps the engine's subjects, and that an ordinary entry
with none is no longer reported as a difference.

## What changes

- An entry for one of those five streams that lists no `subjects` keeps the engine's, at boot and in the port check. The
  next boot repairs a stream that an earlier version changed.
- For any other stream, the server chooses the subject when it creates the stream: its name. On an existing stream the
  subjects stay as they are, none included, also when new bounds are applied, and no difference is reported.
- A port's subjects are compared only with a declaration that has subjects, the engine's included. This is all #1169 asks
  for: its configuration validates and boots, and the reader receives the messages.

## Who breaks

- **Stream provisioning fails** when an entry for one of the five lists no subjects and another stream stores subjects
  that overlap the engine's, such as `logs.>`. This boots today, and validation still passes. **Validation fails** for a
  port on such a stream's bare name, such as `LOGS`. To keep today's behaviour write `"subjects": ["LOGS"]`.
- **An existing ordinary stream is no longer reset to its name** by an entry without subjects. To reset it, write its name:
  `"subjects": ["NAMED"]`.
- **Validation no longer catches** an output port outside an ordinary stream whose entry lists no subjects, also when the
  stream is new and will store only its name: the publish fails instead. List the subjects to have ports checked.

None is known: in the default branches of semsource, semconnect, semteams, semboids, semmachina and bbops, no `streams`
entry names one of the five or leaves out its subjects (2026-12-26).

## Not included

Issues #1166 (`duplicates: "0s"`) and #1170 (a subject list the server refuses, which would catch the overlap above
before boot) change the same code and wait for this one.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An ordinary entry without subjects says nothing about them** (recommended, the ruling's wording): existing ones stay
  and ports are not compared. The cost is the last two items under "Who breaks".
- **The overlap is a release note, not a new check** (recommended, upheld by the ruling). The check belongs to #1170.

Code and tests: `config`. Docs: `config/README.md`, `config/doc.go`, `docs/admission-ledger.yaml`. No exported name changes.
