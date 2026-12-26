# Proposal: keep-engine-stream-subjects

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:7aed645a720f

Track: `design`: three Requirements of `config-loading` change and one is added. Closes #1171 and #1169. No gate file
changes. Revised after [review round 1](https://github.com/C360Studio/semengine/pull/1178#issuecomment-8103062740):
stream provisioning now checks the output ports that validation cannot.

## Why

A `streams` entry sets the subjects a NATS stream stores. An entry that lists none goes wrong (`notes/evidence.md`):

- **An engine stream loses its messages.** An entry for `LOGS`, `HEALTH`, `METRICS`, `FLOWS` or
  `GOVERNANCE_VERDICT_AUDIT` that sets only bounds replaces the engine's subjects with the stream's name.
- **Any other stream is updated at every boot** for no difference, and one that stored `work.>` is reset to its name.
- **A working reader is refused** (#1169): a stream that copies others has no subjects of its own, and the port check
  assumes it stores only its name.

## What changes

- An entry for one of those five streams that lists no `subjects` keeps the engine's, at boot and in the port check.
- For any other stream, the server chooses the subject when it creates the stream: its name. An existing stream keeps its
  subjects, none included, also when new bounds are applied, and no difference is reported.
- Validation compares ports only with a declaration that has subjects. This is all #1169 asks for.
- **New: `EnsureStreams` checks output ports on a stream whose declaration has none.** Without it, a publish the stream
  does not store can land in another stream and count as a success. The port must fit the subjects the stream has on the
  server, or its name when the stream is new. Every port that does not is listed in one error.
- **That refusal comes before any stream is created or changed.** This boot does not change the subjects of such a
  stream, so they are read first. When the read fails, boot fails, also before any change.

## Who breaks

Only entries without `subjects`:

- **Provisioning fails** when another stream stores subjects that overlap those of one of the five, such as `logs.>`.
  Earlier streams may have been created or changed by then. **Validation fails** for a port on such a stream's bare name.
  To keep today's behaviour write `"subjects": ["LOGS"]`.
- **An existing ordinary stream is no longer reset to its name.** To reset it write `"subjects": ["NAMED"]`. Until then
  **provisioning fails** for an output port on that name when the stream stores other subjects.
- **A wrong output port is refused by provisioning, not by validation**, so the offline check no longer reports it. An
  input port that matches nothing on such a stream is not refused at all: it waits, and receives nothing.

None is known: none of the six consumers searched on 2026-12-26 has an entry for the five or one without subjects.

## Not included

Input ports at boot; ports a component builds only in Go, which no check here reads; a stream edited on the server after
the read. #1166 and #1170 change the same code and wait for this one; #1170 will refuse the overlap above earlier.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Read the live streams first** (recommended). The other option checks after creating them, when others have changed.
- **An output port on a stream that only copies others is refused** (recommended), as today: it stores no publish itself.
  Name the stream it copies. The other option accepts it, and the publish goes to whichever stream stores the subject.
- **An ordinary entry without subjects says nothing about them**, and **the overlap is a release note** (recommended,
  both as ruled before).
