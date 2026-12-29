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

Before it embeds, the Worker SHALL read the record from `EMBEDDING_INDEX`. It SHALL embed the record read when it is at
the announced revision or is a failed one at a later revision. It SHALL embed nothing for a later generated record or
for none, reporting the outcome as deleted at the announced source revision, and nothing for a later pending record,
which has its own turn.

#### Scenario: Changed or removed while waiting

- **WHEN** a waiting record is replaced by a pending, a failed or a generated record, or is removed
- **THEN** the pending one is embedded once, in its own turn; the failed one is embedded; for the other two the embedder
  is not called and the outcome is deleted
- **AND** the test that verifies this is `TestRecordChangedWhileWaiting`

#### Scenario: Any sequence of writes

- **WHEN** a generated sequence of pending writes, removals and released embedder calls over several entities has run
- **THEN** every record left is generated from the last text written, and for each entity the greatest reported source
  revision is the last one written before a removal or the end
- **AND** the test that verifies this is `TestWaitingRecordsHistoryMatchesModel`

### Requirement: A waiting record that cannot be read is failed

When the read of a waiting record fails while `Run`'s context is live, the Worker SHALL mark the record failed with
reason `internal`. When that cannot be stored either, it SHALL report no outcome and leave the record pending.

#### Scenario: The read fails

- **WHEN** the read of a waiting record fails, first with the failed record stored and then with that write failing too
- **THEN** the first is reported failed with reason `internal`, and the second stays pending with no outcome
- **AND** the test that verifies this is `TestWaitingRecordReadFails`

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
