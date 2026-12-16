# Proposal: warn-missing-responder-911

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:83fbd9596160

Track: `design`: adds a requirement to `composition-validation` and changes one of `service-lifecycle`.
Closes #911. Milestone `v0.1.0-alpha.18`.

## Why

graph-query has three settings that say an optional index is running: `embedding_enabled`, `spatial_enabled` and
`temporal_enabled`. When one is true and the component behind it is not configured, every request it turns on fails as
"internal, try again", so a caller retries without end. Nothing tells the operator: the check that runs at boot and in
`validate` reads every component's ports, but not these settings, and reports nothing.

## What changes

- The boot check and `validate` report a new warning, `missing_responder`, for each of the three settings that is true
  while no component of the kind it names is running in the composition. It names the graph-query instance, the setting
  and the missing component.
- It is only a warning. Boot logs it and goes on, `validate` still exits 0, and the result's status reads `warnings`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A true setting with no matching component is a warning, never a refusal.** Recommended: the component may run in
  another process, which the check cannot see. The cost: an operator who runs it that way sees one log line per setting
  at each boot, with no switch to silence it. Other option: add such a switch now; nobody has asked for one.
- **All three settings are covered, not only the spatial and temporal ones the issue opens with.** Recommended: the
  embedding setting fails the same way for the same reason, and the issue's fix says "an enable key". Other option: the
  two alone, leaving the same silence for embedding.
- **One check reads the settings both callers already hold, through one new public function.** Recommended: `validate`
  and boot each have the component configurations beside the list of accepted components, so nothing about how a
  component registers or declares its ports changes. The function has to be public because the boot check is in another
  package; its callers are those two. The existing function, which takes no configuration, stays as it is and does not
  report this warning. Other option: add the configurations to the existing function, which breaks every caller of it.

## Who was checked

Nobody gets the new warning today, and none treats a warning as a failure. semsource (`5f26bc66`) sets
`embedding_enabled` true only when it also configures graph-embedding, and leaves the other two out. bbops (`dd29fcf2`,
and its open pull request 118 at `7cb46562`) sets it false and leaves the others out. semmachina (`4812ac1d`), semteams
(`6d329c7f`) and semconnect (`d0d06e00`, still on SemStreams) leave all three out. semboids (`9dd11afe`) runs no
graph-query.

## Impact

`composition/{analyze,validate,findings,doc}.go`, the boot call in `service/component_manager.go`, their tests and
documents, the graph-query documents, two specs, and the `composition` row of `docs/admission-ledger.yaml`. No code in
`component` or `processor/graph-query` changes. Not here: a component graph-query needs whatever its settings say
(graph-ingest, graph-index, graph-lexical), and the unwatched-output warning (#886). No gate file will change.

Merge order: after #887 (PR #1007), which also edits the graph-query documents and the ledger, #885 (PR #1024)
and #882 (PR #1023, the ledger); before #886 and #892.
