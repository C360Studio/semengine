# Delta: operator-surface

## ADDED Requirements

### Requirement: The message logger's KV routes refuse a configuration bucket

A configuration bucket is one named `semengine_config_` and at least one more character; its settings can hold secrets.
After the watch's 503 and both routes' 400 checks, and before any lookup, `kv/{bucket}` and `kv/{bucket}/watch` SHALL
answer 403 for every configuration bucket, present or absent. Only other buckets SHALL proceed to lookup or streaming.

#### Scenario: The deployment's own configuration bucket

- **WHEN** either route is asked, with a valid `pattern`, for `semengine_config_acme_dep`, which exists and holds a
  `nats` key
- **THEN** the answer is 403, holds no stored value, and opens no stream

#### Scenario: A configuration bucket that does not exist

- **WHEN** either route is asked for a configuration bucket that does not exist
- **THEN** the answer is 403, the same as for one that exists, and no bucket is created

#### Scenario: Two refusals apply

- **WHEN** the watch is asked for a configuration bucket with an invalid `pattern`, and again after `Stop` began
- **THEN** the answers are 400 and 503

#### Scenario: Another bucket

- **WHEN** the query is asked for an existing bucket that is not a configuration bucket
- **THEN** it answers 200 with the bucket's entries

## MODIFIED Requirements

### Requirement: The KV query looks the bucket up without creating it

Unless it refuses the name with 400 or 403, the KV query SHALL look the bucket up without creating it and answer 404 when
it does not exist, 500 for another lookup, listing or read failure, and an empty result for a bucket with no keys.

#### Scenario: A missing bucket

- **WHEN** a bucket that does not exist, and is not a configuration bucket, is asked for
- **THEN** the answer is 404 and no bucket was created; a lookup failure other than not-found answers 500
- **AND** the tests that verify this are `TestKVQueryMissingBucketIs404AndCreatesNothing` and
  `TestKVQueryLookupFailureIs500`

### Requirement: The KV watch ends on client exit, falling behind or Stop

`kv/{bucket}/watch` SHALL answer 503 once `Stop` has begun, 400 for a bad bucket name or `pattern`, 403 for a
configuration bucket, 404 for another bucket that does not exist and 500 for another lookup failure, checked in that
order, and none of these SHALL open a stream or create a bucket.

#### Scenario: Refusals open nothing

- **WHEN** the watch is asked for an invalid filter, a missing bucket that is not a configuration bucket, or after `Stop`
  began
- **THEN** the answers are 400, 404 and 503
- **AND** the tests that verify this are `TestKVWatchRejectsInvalidFilter`, `TestKVWatchMissingBucketIs404` and
  `TestKVWatchAfterStopIs503`
