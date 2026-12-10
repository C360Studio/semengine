# Delta: nats-fixture

## MODIFIED Requirements

### Requirement: Reset empties the server

After the connection wait, the reset SHALL purge and then delete every stream, which removes key-value buckets, object
stores and their consumers, failing the test when a purge or a delete fails; fail the test unless `AccountInfo` then
reports zero streams, zero consumers, zero memory bytes and zero storage bytes; close its connection; and return the
server's URL.

#### Scenario: State does not cross tests

- **WHEN** test A creates a stream, a key-value bucket, an object store and a durable consumer, and test B then resets
- **THEN** B's reset passes, and the account reports zero streams, consumers, memory bytes and storage bytes

#### Scenario: Fixed names in turn

- **WHEN** two tests in turn each reset and create the stream `ENTITY`
- **THEN** the second finds no message the first published

#### Scenario: A deleted stream's files are still being removed

- **WHEN** test A publishes to the file stream `LEFTOVER`, the server still holds the directory of an earlier
  deletion of `LEFTOVER` (so the server cannot move the stream's files aside, ignores that failure, and leaves the
  messages while the account reports zero bytes), and test B then resets and creates `LEFTOVER`
- **THEN** B finds no message A published
- **AND** the test that verifies this is `TestSharedServerAndReset`
