# Proposal: embedding-worker-keeps-reading

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:9efcb6ca66c4

Track: `design`: Requirements are added to `embedding-index` and `transport-client`. Packages: `graph/embedding`,
`natsclient`. Closes #1098. Design and measurements: `design.md`. No gate file changes. #750 (PR #1217) merges first.

## Why

graph-embedding embeds in two steps. The first writes a *pending* record for each entity; the second, the *Worker*,
watches those records and sends each text to the embedder. The Worker reads its watch only as fast as the embedder
answers. In a large first seed the rest queues up in nats.go, which holds 64 MiB for one watch, then drops messages,
logs `nats: slow consumer, messages dropped` as an error, and fetches them again. SemSource saw 11 such lines from the
Worker in one seed (#1098). No loss was found, but the line names only a random inbox, so an operator cannot tell which
reader it is, or tell it from data loss.

Measured with 20,000 entities, an embedder that takes 50 ms for each text, and #750's change in both columns:

| The Worker's watch | Today | This change |
| --- | --- | --- |
| first seed | 67 MB queued, 17,604 messages dropped, 10 error lines | 0.03 MB queued, none dropped |
| restart over the full store | 24 MB queued, none dropped | 31 MB queued, none dropped |

## What changes

- **The Worker keeps reading.** It takes every record from its watch at once and remembers only which entities wait.
  When the embedder has room, it reads that entity's record again, one small extra read, and embeds what it finds.
- **The log line names the stream and the consumer**, for example `stream=KV_EMBEDDING_INDEX`, beside what it says now.

## A record that changed or went away while it waited

- **Written again:** the newest text is embedded, once. Today a replaced text can be embedded first, for nothing.
- **Removed, or already embedded:** nothing is sent to the embedder. The step that removed or embedded it counts it as
  done, not the Worker. So an entity deleted and quickly created again is not called ready before its text is embedded.
- **Cannot be read:** the entity counts as failed and the existing retry, every 30 s, picks it up. A record written
  again in that moment is left as it is and embedded in its own turn.
- **The process stops:** the record stays pending and the next start embeds it, as today.

## Who notices

- No configuration, stored record, wire format or exported Go API changes. No build or file breaks.
- The log line gains fields; none is renamed or removed.
- A product that runs the Worker itself no longer hears of a record removed or replaced before its turn; whoever removes
  one must count it as done, as graph-embedding does. None of the sister repositories checked does.
- At boot nothing changes in order, in what `Start` waits for or in when queries are answered.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The Worker remembers which entities wait, and reads the record when its turn comes** (recommended). Asking NATS for
  keys only, as in #750, would make every restart read every stored record again just to learn that it is done.
- **The newest record wins, and the Worker reports only work it did** (recommended): an entity written several times
  while it waits is embedded and reported once. The other option embeds each version, paying for replaced vectors.
- **The client asks the server for the names when it writes the line** (recommended). nats.go gives no other way to
  learn them. The line waits for one answer, normally milliseconds and by default up to 5 s; longer when the server has
  stopped reading the connection. The other option is to leave the line as it is, since neither known cause is left.

Not part of this: other readers' watches (#750), and the false errors a stop can log for texts in progress (#771).
