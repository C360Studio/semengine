# Evidence: embedding-worker-keeps-reading

## 1. The seed and the restart

The probe of #750, with its change in both columns: 20,000 entities, 181 MB, 50 ms for each text. Source and output:
<https://github.com/C360Studio/semengine/pull/1218#issuecomment-8192871632>.

| The Worker's watch | Today | Prototype |
| --- | --- | --- |
| seed | 67.1 MB queued, 17,604 dropped, 10 lines | 0.03 MB queued, none dropped |
| restart | 24.4 MB queued, none dropped | 30.8 MB queued, none dropped |

In the prototype's seed at most 18,014 entities waited. On the restart the server's side of the connection peaked at
168 MB, against 122, of the advised 512, within #750's rule of 40 MB for each reader. The ten lines of the first column
named `KV_EMBEDDING_INDEX`, and each request took 1 to 16 ms. These runs delete and rewrite nothing, so the corrected
rows of D2 do not bear on them, and they were not repeated.

The two packages' existing unit and integration tests pass on the corrected prototype, leaving out
`TestWorkerRunLeavesNoWatchDelivery`, whose setup needs a Worker that stops reading (task 2.1).

## 2. Every row of D2 against a delete followed by a re-creation

The order: an update at source revision 10, a delete at 11, a re-creation at 12, the lane busy, and pending(12) stored
while hop 1 handles 10 (`processor/graph-embedding/hop1.go:73-81`). The delete removes that record whatever its revision
(`hop1.go:118-137`, `graph/embedding/storage.go:481-489`) and completes 11. The follower observes 12 before it hands 12
to hop 1 (`graph/follower/follower.go:356-377`), and a completion at 12 covers it (`internal/revlag/watermark.go`,
`Complete`). Hop 1's second write of pending(12) is not observed again. The probe that forces this order:
<https://github.com/C360Studio/semengine/pull/1218#issuecomment-8193293472>.

| The read finds | Reports | Safe, because |
| --- | --- | --- |
| the announced revision | its outcome, at the source revision of the record read | that revision's text was embedded, or its failure stored |
| a later pending record | nothing | its own announcement reports it |
| a later failed record | as the first row | as the first row |
| a later generated record | nothing | the lane that stored the vector reported it before it took this entry. A report here has the same fault: the delete can remove the vector between the read and the report |
| no record | nothing | hop 1 completes what the removal covers, and a re-creation is written again and announced |
| an error, failed record stored | failed, at the announced source revision | that failure is stored, and is counted and retried |
| an error, record gone or written again when marked, whatever its source revision | nothing | `markFailed` answers "skipped" and terminal here (`graph/embedding/worker.go:838-846`), which would complete 12 |
| an error, the mark cannot be written | nothing | the record stays pending, as today |

**Who completes each removal, so that silence never strands a revision.** A delete completes its own revision; a
damaged or textless entity completes the revision read (`hop1.go:206-220`); an absent entity completes the
highest revision delivered before the read (`hop1.go:96-111`). A higher revision of the entity is delivered later and
goes through hop 1 again. The Worker's own removal of a record with no text reports it (`worker.go:435-455`).

**What stays as on `main`.** A record already being embedded when it is removed reports deleted when its save is refused
(`worker.go:636-641`). In the order above that can complete 12 early too. That is a reading, not a test. This change
neither widens nor fixes it.

## 3. Who runs the Worker

`processor/graph-embedding/component.go:385` is the only caller of `embedding.NewWorker` here. The local checkouts of the
sister repositories were searched for `embedding.NewWorker`, `embedding.TerminalCallback` and `WithOnTerminal` on
2026-12-29, semsource `32050d2b`, semteams `fb526d9f`, semconnect `dff1265`, semmachina `6065dcd` and
boxbotix/bbops `e9d9c96` among them. Only semstreams, the source of the port, has them.
