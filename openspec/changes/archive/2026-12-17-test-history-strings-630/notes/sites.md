# Places changed

<!-- markdownlint-disable MD013 -->

Line numbers are on `main` at `2cd932e6`. One line of `graph/query_search_types_test.go` (91) counts in cases 3 and 5.

## Case 1: a reference beside the reason

- `config/manager_arbitration_integration_test.go`
  - 70: `at the next boot (#17)` becomes `at the next boot`
- `config/manager_integration_test.go`
  - 508: `the file's components (#17)` becomes `the file's components`
  - 561: `another pair's components (gh#459)` becomes `another pair's components`
- `config/manager_reconcile_test.go`
  - 52: `notify subscribers (gh#388)` becomes `notify subscribers`
- `graph/embedding/review_findings_test.go`
  - 69: `re-delivery retries (#613 F2)` becomes `re-delivery retries`
  - 112: `must be re-embedded (#613 F3/D4)` becomes `must be re-embedded`
  - 317: `with >1 worker (#613 F3)` becomes `with >1 worker`
  - 378: `singleflight key (#630)` becomes `singleflight key`
- `graph/embedding/truncate_runesafe_test.go`
  - 46: `identical bytes (#628 FIX 1 / gh#627)` becomes `identical bytes`
- `graph/embedding/pr628_followups_test.go`
  - 34: `pending embedding (#628 FIX 2)` becomes `pending embedding`
- `graph/embedding/worker_content_dedup_test.go`
  - 204: `hop-2 key (#623 offloaded-lane dedup)` becomes `hop-2 key`
  - 327: `hop-1 ContentHash (#623/#602)` becomes `hop-1 ContentHash`
  - 366: `not inferred (#623). reasons` becomes `not inferred. reasons`
- `graph/embedding/worker_failure_reason_test.go`
  - 240: `collapse to one call (#630)` becomes `collapse to one call`
  - 290: `offloaded=%q (#627)` becomes `offloaded=%q`
  - 298: `across lanes (#627)` becomes `across lanes`
- `graph/embedding/offloaded_identity_test.go`
  - 134, 196: `want both 0 (#635 F3)` becomes `want both 0`
  - 282: `no vector was stored (#635 F3)` becomes `no vector was stored`
  - 209: `the inline identity (#627 stays moot)` becomes `the inline identity`
  - 374, 391: `IncDedupHits (#628 subset-metric lesson)` becomes `IncDedupHits`
- `internal/harness/contract/embeddingprovider_test.go`
  - 96: `(#32 › tier 0` becomes `(tier 0`
- `internal/harness/contract/signatures_test.go`
  - 423: `// Codex's control: a defined struct, reported as before.` becomes `// A defined struct: its member is reported.`
- `model/registry_test.go`
  - 1147: `want true (semspec smoke-#10 regression)` becomes `want true`
  - 1158: `arctic query prefix (gh#438 plumbing)` becomes `arctic query prefix`
- `component/port_test.go`
  - 1031: `want JetStreamPort (the bug semspec repro'd)` becomes `want JetStreamPort`
- `pkg/buffer/metrics_test.go`
  - 80: `classified Transient (design O7)` becomes `classified Transient`
- `pkg/fusion/body_reason_test.go`
  - 77: `reason not_found (the #600 case)` becomes `reason not_found`
- `processor/graph-ingest/hierarchy_integration_test.go`
  - 103: `no inverse edge (ruling M, #91 comment 6080973822)` becomes `no inverse edge`
- `processor/graph-ingest/merge_entity_integration_test.go`
  - 110: `the second arrival (SemStreams gh#177)` becomes `the second arrival`
  - 147: `SemStreams gh#466: same-predicate` becomes `same-predicate`
  - 252: `jetstream-consumer arrival (SemStreams gh#177)` becomes `jetstream-consumer arrival`
  - 333: `subsequent merges (SemStreams gh#177 reviewer concern 5)` becomes `subsequent merges`
- `processor/graph-ingest/poison_scoping_test.go`
  - 107: `the inventory entry (D3a)` becomes `the inventory entry`
  - 251: `the stale entry (D3b)` becomes `the stale entry`
- `service/heartbeat_test.go`
  - 315: `written at Info (owner, Q1)` becomes `written at Info`
- `vocabulary/predicates_test.go`
  - 25: `ending in value (gh#519 collision)` becomes `ending in value`
- `vocabulary/predicate_datatype_test.go`
  - 68: `a retired legacy spelling; option (d) refuses it` becomes `a retired legacy spelling; want a refusal`
- `storage/objectstore/store_test.go`
  - 238: `a series the design drops (D6, D7)` becomes `want no object count, storage size or cache series`

## Case 2: history told in words

- `config/stream_bounds_integration_test.go`
  - 72: `the applied policy — this is what DiscardOld used to override` becomes `the applied policy, not DiscardOld`
- `config/stream_bounds_test.go`
  - 91: `the field the framework used to default to 7d` becomes `the framework fills in no default`
  - 105: `the field that used to be hardcoded` becomes `the framework fills in no default policy`
- `config/bucket_name_test.go`
  - 60: `want the ruled format %q` becomes `want %q`
  - 109: `is not the ruled format` becomes `is not semengine_config_<org>_<stem>`
- `natsclient/stream_bounds_test.go`
  - 220: `the config the auto-create path used to build declares no bounds at all` becomes `a config with no bounds must be refused`
- `internal/flowgraph/flowgraph_test.go`
  - 446: `surface the interval, not the unknown_type fallthrough` becomes `surface the interval`
- `internal/flowgraph/flowgraph_validation_test.go`
  - 619: `exact match request ports still work after wildcard fix` becomes `request ports on one exact subject connect`
- `model/httpclient_test.go`
  - 31: `(%v) — beta.43 tightened from 90s` becomes `(%v)`
  - 35: `(%d) — beta.43 tightened from 2` becomes `(%d)`
- `model/registry_test.go`
  - 1262: `the bug: capability.timeout=300s` becomes `capability.timeout=300s`
- `graph/kvcatalog/owned_bucket_retention_integration_test.go`
  - 146: `must no longer be framework-owned (surface deleted)` becomes `must not be framework-owned`
- `processor/graph-ingest/indexing_profile_test.go`
  - 358: `must take it (trace), not the old always-control` becomes `must take it (trace), not control`
- `processor/graph-ingest/batch_missing_integration_test.go`
  - 54: `must not fail the call — partiality is not the bug` becomes `must not fail the call`
- `processor/graph-ingest/structural_gate_wire_integration_test.go`
  - 56: `zero-valued response (the silent-success bug)` becomes `zero-valued response and read it as success`
- `graph/embedding/review_findings_test.go`
  - 22: `seed SavePending: %v` becomes `seed SavePendingGuarded: %v`
  - 52: `SavePending: %v` becomes `SavePendingGuarded: %v`
  - 130: `the hop-1 re-SavePending backstop` becomes `the hop-1 write of a new pending record`
  - 167: `hop-1's re-SavePending recovers a failed record even when snapshot reprocessing was skipped (#613 F3 backstop)` becomes `hop-1's write of a new pending record recovers a failed record even when snapshot reprocessing was skipped`
- `graph/embedding/worker_content_dedup_test.go`
  - 244: `SavePending A: %v` becomes `SavePendingGuarded A: %v`
  - 250: `SavePending B: %v` becomes `SavePendingGuarded B: %v`
  - 259: `SavePending C: %v` becomes `SavePendingGuarded C: %v`
  - 315: `SavePending X: %v` becomes `SavePendingGuarded X: %v`
  - 319: `SavePending Y: %v` becomes `SavePendingGuarded Y: %v`
- `graph/embedding/worker_resilience_test.go`
  - 113: `SavePending(poison)` becomes `SavePendingGuarded(poison)`
  - 116: `SavePending(healthy)` becomes `SavePendingGuarded(healthy)`
  - 221: `SavePending: %v` becomes `SavePendingGuarded: %v`

## Case 3: a table row or subtest named by a label or by where it came from

- `component/registry_boot_admission_test.go`
  - 384: `R1 http and websocket on one TCP port` becomes `http and websocket on one TCP port`
  - 386: `R2 http and tcp on one TCP port` becomes `http and tcp on one TCP port`
  - 388: `R3 UDP and udp` becomes `UDP and udp`
  - 390: `R4 tcp wildcard and loopback` becomes `tcp wildcard and loopback`
  - 392: `R5 udp wildcard and loopback` becomes `udp wildcard and loopback`
  - 394: `R6 IPv4 and IPv6 wildcards` becomes `IPv4 and IPv6 wildcards`
  - 396: `R7 IPv6 wildcard and IPv6 loopback` becomes `IPv6 wildcard and IPv6 loopback`
  - 398: `R8 IPv4 wildcard and IPv6 loopback` becomes `IPv4 wildcard and IPv6 loopback`
  - 400: `R9 IPv4-mapped and IPv4 loopback` becomes `IPv4-mapped and IPv4 loopback`
  - 402: `R10 two spellings of IPv6 loopback` becomes `two spellings of IPv6 loopback`
  - 404: `R11 wildcard and a host name` becomes `wildcard and a host name`
  - 406: `R12 one host name twice` becomes `one host name twice`
  - 408: `R13 IPv4-mapped wildcard and loopback` becomes `IPv4-mapped wildcard and loopback`
  - 410: `R14 loopback with and without a zone` becomes `loopback with and without a zone`
  - 412: `R15 loopback zoned by name and by index` becomes `loopback zoned by name and by index`
  - 414: `R16 udp loopback on two zones` becomes `udp loopback on two zones`
  - 416: `R17 one link-local address and zone twice` becomes `one link-local address and zone twice`
  - 418: `R18 one link-local address on two interfaces` becomes `one link-local address on two interfaces`
  - 420: `R19 link-local zoned by name and by index` becomes `link-local zoned by name and by index`
  - 422: `R20 zoned wildcard and loopback` becomes `zoned wildcard and loopback`
  - 456: `A1 tcp and udp wildcards` becomes `tcp and udp wildcards`
  - 458: `A2 http and udp wildcards` becomes `http and udp wildcards`
  - 460: `A3 tcp IPv4 and IPv6 loopback` becomes `tcp IPv4 and IPv6 loopback`
  - 462: `A4 udp IPv4 and IPv6 loopback` becomes `udp IPv4 and IPv6 loopback`
  - 464: `A5 two IPv4 loopback addresses` becomes `two IPv4 loopback addresses`
  - 466: `A6 two ports` becomes `two ports`
  - 468: `A7 a host name is not resolved` becomes `a host name is not resolved`
  - 470: `A8 UDP and tcp wildcards` becomes `UDP and tcp wildcards`
- `graph/query/classifier_aggregation_test.go`
  - 50: `R17 mean of a field` becomes `mean of a field`
  - 51: `R21 total of a field` becomes `total of a field`
  - 71: `R14 the number of` becomes `the number of`
  - 72: `R23 smallest value` becomes `smallest value`
  - 73: `R24 lowest reading` becomes `lowest reading`
  - 74: `R26 largest value` becomes `largest value`
  - 75: `R27 highest reading` becomes `highest reading`
- `graph/query/classifier_exclusion_test.go`
  - 19: `R28 negated count` becomes `negated count`
  - 20: `R29 negated similarity` becomes `negated similarity`
  - 21: `R30 quoted average` becomes `quoted average`
  - 22: `R31 count or average` becomes `count or average`
  - 73: `R32 partial path intent` becomes `partial path intent`
- `processor/graph-clustering/config_test.go`
  - 147: `the pin's defaults` becomes `a graph.mutation port and COMMUNITY_INDEX`
- `processor/graph-query/config_test.go`
  - 214: `the pin's doc.go, three ports` becomes `a port per verb`
  - 217: `the pin's doc.go, one port` becomes `one port for one verb`
- `processor/graph-query/pathsearch_integration_test.go`
  - 133: `the pin's timeout` becomes `a timeout`
  - 134: `the pin's include_siblings` becomes `an include_siblings`
  - 135: `the pin's max_paths` becomes `a max_paths`
  - 151: `the pin's two billion` becomes `a max_nodes of two billion`
- `processor/graph-query/summary_integration_test.go`
  - 401: `the pin's include_predicates` becomes `an include_predicates`
  - 402: `the pin's entity_sample_limit` becomes `an entity_sample_limit`
- `graph/query_search_types_test.go`
  - 91: `strict decode of the pin's %s` becomes `strict decode of %s`

## Case 4: a file or test function named after a review or a decision

Files, 10:

- `graph/embedding/review_findings_test.go` becomes `failed_record_test.go`
- `graph/embedding/review_followups_test.go` becomes `cut_and_superseded_test.go`
- `graph/embedding/pr628_followups_test.go` becomes `cap_overflow_test.go`
- `internal/tlsutil/reviewer_tls_probe_test.go` becomes `mtls_without_tls_test.go`
- `message/reviewer_numeric_probe_test.go` becomes `generic_json_integer_test.go`
- `message/testdata/fuzz/FuzzGenericJSONPayloadUnmarshalJSON/reviewer_large_exponent` becomes `large_exponent`
- `natsclient/reviewer_full_nats_probe_test.go` becomes `status_concurrent_close_test.go`
- `natsclient/reviewer_nil_context_probe_test.go` becomes `nil_context_request_test.go`
- `natsclient/storagereport/reviewer_storage_snapshot_probe_test.go` becomes `storage_report_snapshot_test.go`
- `pkg/retry/reviewer_retry_probe_test.go` becomes `retry_edge_cases_test.go`

Test functions, 10:

- `internal/tlsutil/reviewer_tls_probe_test.go`
  - 9: `TestReviewerMTLSWithoutTLSDoesNotPanic` becomes `TestMTLSWithoutTLSDoesNotPanic`
- `message/reviewer_numeric_probe_test.go`
  - 11: `TestReviewerGenericJSONPreservesIntegerValue` becomes `TestGenericJSONPreservesIntegerValue`
- `natsclient/reviewer_full_nats_probe_test.go`
  - 11: `TestReviewerGetStatusConcurrentClose` becomes `TestGetStatusConcurrentClose`
- `natsclient/reviewer_nil_context_probe_test.go`
  - 11: `TestReviewerExportedNATSNilContextRefuses` becomes `TestExportedNATSNilContextRefuses`
- `natsclient/storagereport/reviewer_storage_snapshot_probe_test.go`
  - 11: `TestReviewerStorageReportAccountDelete` becomes `TestStorageReportAccountDelete`
  - 28: `TestReviewerStorageReportResyncDropsAbsentRows` becomes `TestStorageReportResyncDropsAbsentRows`
  - 49: `TestReviewerStorageReportSnapshotAccountIsCopy` becomes `TestStorageReportSnapshotAccountIsCopy`
- `pkg/retry/reviewer_retry_probe_test.go`
  - 12: `TestReviewerRetryNilContextRefusedBeforeOperation` becomes `TestRetryNilContextRefusedBeforeOperation`
  - 25: `TestReviewerRetryJitterTinyDelayDoesNotPanic` becomes `TestRetryJitterTinyDelayDoesNotPanic`
  - 37: `TestReviewerRetryEndedContextDoesNotRunOperation` becomes `TestRetryEndedContextDoesNotRunOperation`

## Case 5: a variable or sample value that carries a reference

- `pkg/fusion/fusionnats/client_test.go`
  - 824, 827: `pinWire` becomes `edgeTypeWire`
- `graph/query_search_types_test.go`
  - 88, 89, 91: `pin` becomes `body`
- `processor/graph-embedding/config_test.go`
  - 173, 176, 177: `pinDefaults` becomes `wantSuffixes`
- `processor/graph-ingest/merge_entity_integration_test.go`
  - 207: `c360.test.handlemsg.gh177.entity.001` becomes `c360.test.handlemsg.stream.entity.001`
- `message/reviewer_numeric_probe_test.go`
  - 18: `review-probe` becomes `numeric-test`
- `vocabulary/pack_test.go`
  - 227, 235: `review235` becomes `earlyprefix`
- `vocabulary/export/export_test.go`
  - 316, 359, 372, 373: `review235` becomes `earlyprefix`

One comment follows a renamed file: `natsclient/nil_context_siblings_test.go:18` names `nil_context_request_test.go`.

## How the places were found

Every string literal, identifier and file name in the tracked `_test.go` files was read with Go's parser and matched
against patterns for issue and pull request numbers, design labels (`D3a`, `R14`), the words the thread on #630 uses,
and words that tell history ("used to", "no longer", "the bug"). Each match was then judged by hand. A reference in
words none of the patterns name would be missed.
