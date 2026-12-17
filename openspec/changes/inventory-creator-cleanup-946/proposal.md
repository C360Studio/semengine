# Proposal: inventory-creator-cleanup-946

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:f8c81da99d72

Track: `quick`: two lines in one integration test; no spec Requirement, capability or production code change.
Closes #946.

## Why

`TestIntegration_StorageInventory_EnumeratesTheAccountNotTheClient`
(`natsclient/storagereport/storage_inventory_integration_test.go`) opens a client, `creator`, at line 58 and closes it
only at line 79. A fatal assertion that fails in between ends the test with the connection still open. The close also
runs under `context.Background()`, so it has no time limit.

Reproduced on `main` at `2cd932e6`: with an assertion planted to fail right after `creator.JetStream()`, the
end-of-test check reports one connection still open, and the next test on the shared server,
`TestIntegration_ReportConsumer_RunLeavesNoWatchDelivery`, fails in its reset although nothing is wrong with it.

## What changes

- `defer closeClient(t, creator)` goes on the line after `creator` connects. `closeClient` is the package's existing
  helper: it closes within 10 seconds and reports a close error as a test error.
- The close at line 79 becomes `closeClient(t, creator)`. It stays where it is, because the test needs `creator` gone
  before the observing client connects. The deferred close then finds the client closed and returns nil
  (`natsclient/client.go`, `Close`).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The failure path is proved by planted failures recorded in the pull request, not by a new permanent test.**
  Recommended: #946 accepts a mutation run, and the shared server's end-of-test check already fails any test that
  leaves a connection open. Other option: a permanent test that runs a failing child test, which is far more code than
  the fix.

## Impact

`natsclient/storagereport/storage_inventory_integration_test.go` only. The package's other four test clients already
register `closeClient` right after they connect.

No open pull request changes or plans to change this file: #1051, #1052 and #1053 touch the ateam pin, `toolcheck` and
`natsfixture`. Merge order does not matter.
