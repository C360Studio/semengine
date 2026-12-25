# Proposal: metric-labels-1122

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:e5ea5e029ff2

Track: `quick`. It adds or changes no spec Requirement: no spec states the metric list, `docs/contract.md` does.
Closes #1122. Nothing breaks: no metric, type or label changes. No gate file changes.

## Why

`docs/contract.md` promises the metric names, and a test compares them with a checked-in list,
`internal/smoke/testdata/metric_names.txt`. Two things about that promise are wrong or missing.

- A renamed label, or a counter turned into a gauge, breaks a dashboard and passes the test.
- The list reads as what the engine publishes, but nothing in the engine writes five of its names. An alert on
  `semengine_health_status == 0` never fires.

The owner decided on 2026-12-25: keep the five recorders and document their metrics as published only when a program
records them; label names are part of the promise, and the list pins name, type and label names
([comment](https://github.com/C360Studio/semengine/issues/1122#issuecomment-8067612858)); rename no label first
([comment](https://github.com/C360Studio/semengine/issues/1122#issuecomment-8068824888)).

## What changes

1. Each of the 195 lines of the list gains the metric's type and its label names in alphabetical order, for example
   `semengine_rule_action_failures_total counter action_type,class,pack_id`. The file keeps its name.
2. `TestPublishedMetricNames` compares whole lines, so a changed type or label fails it, naming the metric. It reads
   the running engine, including metrics with no value yet. A trial run read type and labels for every listed metric.
3. `docs/contract.md` says that names, types and label names are the promise, and names the metrics that have a value
   only when your program records them. `metric/README.md` and `metric/doc.go` say the same beside the recorders.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A sixth metric gets the same note** (recommended). Nothing in the engine writes `semengine_log_entries_total`
  either; the issue missed it because it has no recorder method, only the exported field `LogEntriesTotal`. The other
  option notes only the five, and leaves the page wrong about the sixth.
- **The metric type is promised, like the label names** (recommended). The owner's ruling pins it in the list; the page
  would say so in words. The other option checks the type without promising it.
- **The page says what the list does not cover** (recommended): label values, help texts and histogram buckets. The
  test checks none of them. The other option leaves the reader to guess.

## Impact

`internal/smoke` (test, list, `doc.go`), `docs/contract.md`, `metric/README.md` and comments in `metric/doc.go`. No
production code changes. Of the open pull requests, #1132 also edits `docs/contract.md`, in another section; #1129
and #1133 share no file. None adds or changes a metric, so the merge order is free.
