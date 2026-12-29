# Delta: embedding-index

## ADDED Requirements

### Requirement: The Worker keeps reading its watch while the embedder is busy

`embedding.Worker.Run` SHALL read its watch of `EMBEDDING_INDEX` without waiting for a lane, a bucket call or the
embedder. For a record that waits for a lane it SHALL keep the key, the bucket revision and the source revision, never
the record's text.

#### Scenario: The embedder is held

- **WHEN** more records are pending than the lanes, their queues and the watch's channel hold together, and every
  embedder call is held
- **THEN** the Worker has taken every update from the watch, and once the calls are released every record is generated
- **AND** the test that verifies this is `TestWorkerReadsWatchWhileEmbedderIsHeld`

### Requirement: The newest record of an entity takes the older one's place

The Worker SHALL keep one waiting record for each key. A newer pending record SHALL take the place of an older one
whose processing has not begun, and the older one SHALL report no outcome.

#### Scenario: Written again while waiting

- **WHEN** one entity's pending record is written three times while it waits for a lane
- **THEN** the embedder gets the last text once, and one outcome is reported, at the last source revision
- **AND** the test that verifies this is `TestRecordWrittenAgainWhileWaitingEmbedsOnce`

### Requirement: A stop leaves waiting records pending

When `Run`'s context ends, every record whose processing has not begun SHALL be left pending in the bucket for the next
`Run`, with no outcome and no error logged for it.

#### Scenario: Stopped with records waiting

- **WHEN** `Run`'s context ends while records wait for a lane, some of them already queued on one
- **THEN** those records are still pending, no outcome or error is reported for them, and the next `Run` embeds them
- **AND** the test that verifies this is `TestStopLeavesWaitingRecordsPending`

### Requirement: The Worker embeds what the bucket holds when a lane is free

Before it embeds, the Worker SHALL read the record from `EMBEDDING_INDEX`. It SHALL embed the record read, and report at
that record's source revision, when it is at the announced revision or is a failed one at a later revision. For a later
pending or generated record, or for none, it SHALL embed nothing and report no outcome.

#### Scenario: Changed or removed while waiting

- **WHEN** a waiting record is replaced by a pending, a failed or a generated record, or is removed
- **THEN** the pending one is embedded once, in its own turn; the failed one is embedded; for the other two the embedder
  is not called and no outcome is reported
- **AND** the test that verifies this is `TestRecordChangedWhileWaiting`

#### Scenario: Any history

- **WHEN** a generated history runs over several entities, each step one of: a pending record written, at a new source
  revision or again at the last one; a written record delivered to the Worker; a record removed, covering a source
  revision that may be below the record's; an embedder call answered
- **THEN** after every step, each outcome reported is one the model allows: for a record that was delivered and whose
  embedding had begun, at that record's source revision, and never for one removed or replaced before that
- **AND** at the end every record that is left and was delivered is generated from the last text written, while a record
  removed before it was delivered owes nothing
- **AND** the test that verifies this is `TestWaitingRecordsHistoryMatchesModel`

### Requirement: A waiting record that cannot be read is failed

When the read of a waiting record fails while `Run`'s context is live, the Worker SHALL mark the record failed with
reason `internal` only while it is still at the announced bucket revision, and SHALL report the outcome only when the
failed record was stored. A record that is gone or was written again, or a write that fails, SHALL report no outcome.

#### Scenario: The read fails

- **WHEN** the read of a waiting record fails, and the failed record is then stored, finds the record gone, finds a
  newer one, or cannot be written
- **THEN** the first is reported failed with reason `internal`, and the other three report no outcome
- **AND** the test that verifies this is `TestWaitingRecordReadFails`

#### Scenario: Written again while the read fails

- **WHEN** the record is written again at the same or a lower source revision before the failure is stored, also between
  the read and the write of the failure's own compare-and-set
- **THEN** the new record is still pending when its turn comes, and the one outcome reported is its own
- **AND** the test that verifies this is `TestFailedReadLeavesReplacementToItsTurn`

## MODIFIED Requirements

### Requirement: One entity's work runs in order through its callbacks

The Worker SHALL process one entity's records one at a time, in the order the watch delivered them, leaving out one that
a newer record replaced before its turn, and SHALL finish each record's store write and its terminal and generated
callbacks before it starts the entity's next record. Different entities MAY run in parallel.

#### Scenario: A failure followed by a success

- **WHEN** revision N's failure is stored and its terminal callback is held until pending M is in the bucket
- **THEN** the terminal callbacks arrive as Failed(N) then Generated(M), and M's processing starts only after N's
  callback returns
- **AND** the test that verifies this is `TestKeyedCallbacksFollowRevisionOrder`
