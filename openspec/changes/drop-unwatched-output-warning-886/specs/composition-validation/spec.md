# Spec delta: composition-validation

## MODIFIED Requirements

### Requirement: Stream and external inputs are judged against explicit streams

A JetStream input SHALL NOT be a `stream_requirement` finding when an explicit stream that it binds to by name has
subjects that cover each of the input's subjects. An input declared `external` SHALL raise no `orphaned_port` finding
for a missing publisher. A `kv-write` output SHALL raise no `orphaned_port` finding when no component watches or reads
its bucket, because a bucket can be read through requests that no port declares as a read of it.

#### Scenario: Explicit streams and external inputs

- **WHEN** a JetStream input's named explicit stream covers its subjects, or another-named or merely overlapping
  stream is declared, or a required input is marked `external`
- **THEN** only the covering stream of the bound name suppresses `stream_requirement`, and the marked input raises no
  `orphaned_port` (`TestValidateStreamRequirementSatisfiedByExplicitStream`,
  `TestValidateStreamRequirementNeedsTheNamedStream`, `TestValidateStreamRequirementNeedsCoverNotOverlap`,
  `TestValidateSuppressesOrphanOnlyForExternallyFedInput`, `TestValidateImportLaneIsExternallyFedWithoutASecondKnob`)

#### Scenario: A bucket nothing watches or reads

- **WHEN** a component declares a `kv-write` output and no component declares a watch or a read of that bucket
- **THEN** that output raises no finding
- **AND** a second `kv-write` output to the same bucket is still a `connection_pattern_error`
- **AND** a `kv-watch` or `kv-read` input on a bucket no component writes is still an `orphaned_port` warning
  (`TestOwnedBucketWriters`, `TestUnreadBucketOutput`)
