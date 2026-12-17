# The places, by case

Recounted on `a2c6b9c6` with Go's type information over every `*_test.go` file, integration files included. The scan
lists each call argument and each struct field in a literal whose type is `time.Duration`; six assignments to
`KVOptions.Timeout` and one `time.After` whose arm returns an error were added by a text search. Places that do not limit
a wait (ages, intervals, time-to-live values, fake-clock steps) are left out, as are the context deadlines and timer arms
that `TestNoOwnDeadlineInTests` already reads. Line numbers are those of that commit.

## Stack-dump helpers: the duration goes (30)

- `config/manager_lifecycle_integration_test.go`: 363, 373
- `graph/embedding/vector_cache_integration_test.go`: 107, 142, 148, 182
- `graph/embedding/worker_integration_test.go`: 73, 81, 85, 126, 129
- `graph/follower/follower_integration_test.go`: 289, 296, 300
- `natsclient/storagereport/storage_report_consumer_integration_test.go`: 38, 81
- `natsclient/storagereport/storage_report_integration_test.go`: 38, 97
- `pkg/graphview/integration_test.go`: 277, 287, 292, 338
- `pkg/lifecycle/manager_integration_test.go`: 438, 447, 479, 487, 536
- `processor/graph-embedding/worker_integration_test.go`: 166
- `service/message_logger_kv_watch_integration_test.go`: 474, 486

## A context form, or no limit (33)

- `internal/tlsutil/mtls_default_test.go`: 63
- `internal/tlsutil/mtls_integration_test.go`: 91, 164, 242, 321, 403, 481, 537
- `metric/handler_test.go`: 94, 168, 311
- `metric/tls_test.go`: 74
- `natsclient/client_close_final_test.go`: 228, 400, 608, 730, 806, 1000
- `natsclient/client_lifecycle_test.go`: 463
- `natsclient/kv_key_contract_integration_test.go`: 498, 720
- `natsclient/nil_context_request_test.go`: 23
- `natsclient/nil_context_siblings_test.go`: 34, 120, 149, 174
- `natsclient/request_cancel_test.go`: 67
- `natsclient/subscribe_registration_test.go`: 592
- `pkg/graphview/integration_test.go`: 112
- `pkg/security/product_test.go`: 157
- `processor/graph-ingest/lifecycle_integration_test.go`: 408
- `service/message_logger_subscription_integration_test.go`: 264
- `service/metrics_owner_test.go`: 79

## Only a duration is possible: an hour (193)

- `config/manager_lifecycle_integration_test.go`: 411
- `gateway/graph-gateway/gateway_integration_test.go`: 264, 301
- `graph/follower/follower_integration_test.go`: 956, 1012, 1061
- `natsclient/client_close_final_test.go`: 189
- `natsclient/client_close_held_test.go`: 162, 219
- `natsclient/client_connect_test.go`: 205, 237
- `natsclient/client_lifecycle_test.go`: 98
- `natsclient/client_server_names_test.go`: 48
- `natsclient/delivery_settlement_integration_test.go`: 271
- `natsclient/errors_integration_test.go`: 84, 132, 196, 240, 262, 283
- `natsclient/nil_context_request_test.go`: 24
- `natsclient/nil_context_siblings_test.go`: 36, 100, 129, 153, 180
- `natsclient/request_handler_root_test.go`: 42
- `natsclient/request_integration_test.go`: 46, 67, 120, 220, 268, 309, 351
- `natsclient/request_response_bounds_integration_test.go`: 129
- `natsclient/subscribe_registration_test.go`: 280
- `pkg/fusion/fusionnats/client_integration_test.go`: 139, 243, 255, 271, 499, 553
- `processor/graph-index/lifecycle_integration_test.go`: 427
- `processor/graph-index/query_integration_test.go`: 61, 330, 420, 868
- `processor/graph-ingest/applied_sequence_integration_test.go`: 41, 193
- `processor/graph-ingest/authority_gate_integration_test.go`: 252, 298, 396, 444, 501, 551
- `processor/graph-ingest/batch_missing_integration_test.go`: 192, 245
- `processor/graph-ingest/cache_coherence_integration_test.go`: 30, 67, 79
- `processor/graph-ingest/commit_ambiguity_integration_test.go`: 110, 225, 363
- `processor/graph-ingest/component_integration_test.go`: 172
- `processor/graph-ingest/damaged_detail_integration_test.go`: 34, 46
- `processor/graph-ingest/dataflow_integration_test.go`: 81, 100, 108
- `processor/graph-ingest/failed_start_callbacks_integration_test.go`: 177, 196
- `processor/graph-ingest/guard_generation_integration_test.go`: 143
- `processor/graph-ingest/query_integration_test.go`: 102
- `processor/graph-ingest/query_prefix_integration_test.go`: 60, 115, 153, 185, 238, 265, 308
- `processor/graph-ingest/query_verbs_integration_test.go`: 118, 258
- `processor/graph-ingest/query_wire_contract_integration_test.go`: 64, 100, 118, 140, 161
- `processor/graph-ingest/registered_type_gate_integration_test.go`: 89
- `processor/graph-ingest/resident_stamp_integration_test.go`: 67, 73
- `processor/graph-ingest/structural_gate_wire_integration_test.go`: 50, 69, 111
- `processor/graph-query/composed_integration_test.go`: 108, 163, 266, 271, 431, 474, 516, 540, 569, 609, 633, 662,
  716
- `processor/graph-query/counts_integration_test.go`: 84, 94, 110, 141, 177, 185, 231, 248, 291, 305, 322, 357, 372,
  396, 409
- `processor/graph-query/damaged_integration_test.go`: 87, 225
- `processor/graph-query/embedding_integration_test.go`: 90, 108, 136, 166
- `processor/graph-query/globalsearch_integration_test.go`: 27, 33, 169, 241, 294, 420, 487, 516
- `processor/graph-query/lifecycle_integration_test.go`: 185, 205, 255, 289
- `processor/graph-query/localsearch_integration_test.go`: 102, 112, 199, 248, 270, 398, 742, 842
- `processor/graph-query/mergedsearch_integration_test.go`: 99
- `processor/graph-query/pathsearch_integration_test.go`: 30, 636, 642
- `processor/graph-query/provider_loss_integration_test.go`: 111
- `processor/graph-query/query_integration_test.go`: 194, 251, 301, 394, 473, 499, 584, 597, 604, 608
- `processor/graph-query/revision_integration_test.go`: 46, 112, 116, 167, 291
- `processor/graph-query/searchgraph_integration_test.go`: 75, 76
- `processor/graph-query/searchgraph_merge_integration_test.go`: 218, 364
- `processor/graph-query/summary_integration_test.go`: 23, 78, 187, 203, 221, 251, 267, 307, 324, 349, 376, 408
- `processor/graph-query/textsearch_integration_test.go`: 38, 219, 277, 312, 365, 406, 487
- `processor/graph-query/truncated_integration_test.go`: 107
- `processor/rule/triple_writer_integration_test.go`: 87
- `service/service_manager_integration_test.go`: 103

## `within`, which ignores its duration: the argument goes (11)

- `natsclient/client_close_held_test.go`: 34, 37, 74, 80, 81, 98, 120, 122, 129, 191
- `natsclient/client_write_timeout_test.go`: 34

## The helpers' own tests: follow the new signature (2)

- `internal/harness/natsfixture/watchdelivery_test.go`: 22, 35

## Already an hour: stays (26)

- `internal/smoke/fusion_integration_test.go`: 42
- `internal/smoke/smoke_integration_test.go`: 171, 933
- `internal/smoke/warm_restart_integration_test.go`: 108
- `natsclient/client_connect_test.go`: 101, 113, 131, 144, 167
- `natsclient/request_cancel_test.go`: 36, 40, 44
- `processor/graph-embedding/health_integration_test.go`: 112
- `processor/graph-embedding/query_integration_test.go`: 34, 57, 155
- `processor/graph-embedding/withhold_integration_test.go`: 344, 391, 400
- `processor/graph-index-spatial/component_integration_test.go`: 208
- `processor/graph-index-spatial/query_integration_test.go`: 40
- `processor/graph-index-spatial/scale_integration_test.go`: 124
- `processor/graph-index-temporal/component_integration_test.go`: 216
- `processor/graph-index-temporal/scale_integration_test.go`: 115
- `processor/graph-lexical/query_integration_test.go`: 43, 96

## The limit is what is tested, or a fake clock drives it: stays (19)

- `internal/harness/scorecard/await_test.go`: 27, 44, 59
- `natsclient/errors_integration_test.go`: 332
- `natsclient/storagereport/storage_inventory_test.go`: 199, 961, 1010, 1087
- `natsclient/storagereport/storage_report_test.go`: 821, 867, 924
- `pkg/buffer/buffer_test.go`: 430
- `pkg/buffer/circular_test.go`: 159, 176, 202
- `pkg/buffer/example_test.go`: 28
- `pkg/lifecyclecleanup/lifecyclecleanup_test.go`: 119
- `processor/graph-query/query_integration_test.go`: 340, 538

## A limit the product applies: stays (13)

- `graph/kvcatalog/storage_report_integration_test.go`: 101
- `natsclient/client_write_timeout_test.go`: 41
- `natsclient/kv_error_integration_test.go`: 38, 84, 205, 290
- `natsclient/kv_integration_test.go`: 360, 406
- `natsclient/request_integration_test.go`: 87
- `natsclient/storagereport/storage_inventory_integration_test.go`: 95, 227
- `processor/graph-query/mergedsearch_integration_test.go`: 410
- `processor/rule/triple_writer_integration_test.go`: 89

## Connecting to the test NATS server: stays (29)

- `component/registry_integration_test.go`: 50
- `config/fixture_client_integration_test.go`: 47
- `gateway/graph-gateway/gateway_integration_test.go`: 78
- `graph/clustering/main_integration_test.go`: 49
- `graph/embedding/storage_integration_test.go`: 62
- `graph/follower/follower_integration_test.go`: 63
- `graph/kvcatalog/fixture_client_integration_test.go`: 47
- `internal/maxdelivery/observer_integration_test.go`: 64
- `natsclient/client_close_integration_test.go`: 18
- `natsclient/kv_key_contract_integration_test.go`: 45
- `natsclient/test_helpers_integration_test.go`: 88, 120
- `output/websocket/websocket_integration_test.go`: 56
- `pkg/fusion/fusionnats/client_integration_test.go`: 161
- `pkg/graphview/integration_test.go`: 63
- `pkg/lifecycle/manager_integration_test.go`: 68
- `processor/graph-clustering/component_integration_test.go`: 59
- `processor/graph-embedding/hop1_integration_test.go`: 57
- `processor/graph-index-spatial/component_integration_test.go`: 54
- `processor/graph-index-temporal/component_integration_test.go`: 55
- `processor/graph-index/index_integration_test.go`: 59
- `processor/graph-ingest/fixture_integration_test.go`: 56
- `processor/graph-lexical/component_integration_test.go`: 52
- `processor/graph-query/lifecycle_integration_test.go`: 49
- `processor/rule/state_tracker_integration_test.go`: 44
- `service/fixture_client_integration_test.go`: 49
- `service/message_logger_subscription_integration_test.go`: 312
- `storage/objectstore/component_integration_test.go`: 64
- `storage/objectstore/store_integration_test.go`: 62

## One short fetch in a loop with no limit: stays (2)

- `processor/rule/delivery_integration_test.go`: 1012
- `service/metrics_forwarder_integration_test.go`: 70

## Nothing waits: stays (67)

- `graph/exact_entity_test.go`: 103, 122, 126
- `graph/stored_entity_rule_test.go`: 88
- `internal/graphmutation/client_test.go`: 49, 68, 87, 100, 162, 179, 207, 250, 265, 288, 312, 328, 413, 469, 510
- `natsclient/nil_context_request_test.go`: 33
- `natsclient/nil_context_siblings_test.go`: 45, 49, 75, 124, 176
- `natsclient/request_integration_test.go`: 132, 143
- `pkg/fusion/fusionnats/client_test.go`: 57, 88, 94, 104, 112
- `pkg/fusion/fusionnats/poison_test.go`: 65
- `pkg/lifecycle/graph_emit_contract_test.go`: 90, 144, 203, 274, 332
- `pkg/lifecycle/manager_test_helper_test.go`: 33
- `pkg/projection/commit_ambiguity_test.go`: 58, 248, 283, 320
- `pkg/projection/conditional_reconcile_test.go`: 55
- `pkg/projection/contract_test.go`: 81, 84
- `pkg/projection/mutation_client_refusals_test.go`: 133, 174
- `pkg/projection/mutation_client_requests_test.go`: 48, 106, 159, 298, 325
- `pkg/projection/mutation_client_test.go`: 73, 106, 130, 156, 178, 231, 279, 301, 323, 382, 412, 434, 479
- `processor/graph-ingest/exact_entity_test.go`: 114
