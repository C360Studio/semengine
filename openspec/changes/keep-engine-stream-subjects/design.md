# Design: keep-engine-stream-subjects

This page covers the boot check that review round 1 asked for. The rest of the change is in `proposal.md`.

## What must hold

When `EnsureStreams` returns without an error, a publish from a configured output port is stored in the stream the port
names. NATS does not promise that by itself: it stores a message in whichever stream lists the subject, and the
publisher sees success. `processor/rule` and `natsclient.PublishToStream` do not look at which stream answered.

For a declaration that lists subjects, validation already checks this without a server. A declaration without subjects
does not say what the stream stores. Only the server knows that, so the check runs at boot.

## Order at boot

1. Resolve and check the declarations, without a server, as today.
2. For each stream declared without subjects that has an output port, read the stream. Its subjects are those on the
   server; when it does not exist they are its name, which is what the server gives it at creation.
3. Compare every such port with the coverage check validation uses. Any port that is not covered: one fatal error, stop.
   Any read that fails for another reason: return that error, stop.
4. Create and change streams, as today.

Step 2 can come first because step 4 never changes the subjects of these streams. So the answer read is the one that
holds after boot, unless someone else edits the server in between. Boot makes the same read in step 4 already, so no new
NATS permission is needed, and a configuration without such a port makes no extra call.

Once a stream stores a subject itself, no other stream can take it: the server refuses two streams whose subjects
overlap (error 10065 in the probe on nats-server 2.15.3, `notes/evidence.md`; other versions are not promised). So covering the port is enough, and other streams need not be read.

## Alternatives

- **Check after creating the streams.** It would also see the server's own choice of name, but a refusal would leave new
  streams and changed bounds behind.
- **Have publishers name the stream they expect** (the `Nats-Expected-Stream` header). It would cover ports built in Go
  and later edits too, but it fails each publish instead of the boot, and it changes every publisher.
- **Refuse any output port beside an entry without subjects, in validation.** Simple, but it refuses a stream that does
  store the subject, for the sake of listing what the server already has.

## What proves it

`tasks.md` section 2. The tests run on a real server, list every stream before and after a refusal, and include a
competing stream that the configuration does not name. `notes/evidence.md` has the same cases run with a trial version.
