# Proposal: fix-947-reset-purge

Approved-by:

Track: `quick`. It changes the text of one existing Requirement in one capability (`nats-fixture`, "Reset empties
the server") and adds a scenario, no Requirement. Closes #947.

## Why

`main`'s Integration job failed at `9c518c86` (run 48646210819, shuffle seed `1796936408318091905`):
`TestStopWithAModelRegistryWatcherReturnsPromptly` found its own `acme/dep` config bucket holding the
`foreignorg`/`foreign-app` identity record that only `TestRefusedStartDisarmsEveryExportedWriter` and
`TestStartedReportsASuccessfulStart` write. In that order the last test to write `acme/dep` was
`TestRefusedStartDisarmsEveryExportedWriter`, nine tests earlier; three resets ran between them, each confirming zero
streams and zero stored bytes. The failing test's own `Start` logged `Created new KV bucket`
(`natsclient/client.go:1604`, reached only when no stream of that name exists), so the stream was new and no other
connection was open: the record came from disk, not from a writer.

The server's file store deletes a stream by renaming its directory to a dot-prefixed name and removing that in the
background (`nats-server` `filestore.go`, `fileStore.Delete`). When the rename fails, for example because the
dot-prefixed directory of an earlier deletion of the same name is still being removed, `stream.go` ignores the error
("Ignore errors."). The messages stay in the stream's directory, the account's byte count drops to zero, and the next
stream created under that name recovers them. A probe against the pinned image (`nats:2.15.0-alpine`) showed it: with a
non-empty `.KV_probe` directory in place, deleting `KV_probe` reported success and zero stored bytes, and the recreated
bucket held the old key at revision 1; without that directory, or with a purge before the delete, the key was gone.
The config tests delete and recreate `KV_semengine_config_acme_dep` many times a second, which gives the background
removal little time under CI load. Locally neither the failing order (`-shuffle=1796936408318091905 ./config`) nor
300 back-to-back runs of the pair reproduced it.

## What changes

- `Shared.Reset` purges each stream before deleting it, failing the test when the purge fails. A purge removes the
  messages and reports its own error, so even a delete that leaves files leaves no message.
- `TestSharedServerAndReset` gains the subtest "deleted stream files still being removed": test A publishes to the
  file stream `LEFTOVER`, a non-empty `.LEFTOVER` directory is made in the container, test B resets and recreates
  `LEFTOVER` and must find no message. It fails today with `"from-first"`.
- The spec delta, `docs/test-infrastructure.md` and `docs/repository-map.md` say the reset purges, then deletes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Fix in the shared reset, not in the config tests.** Recommended: any package that reuses a stream name across
  tests can hit this, and the reset is where the nats-fixture spec promises a clean start. Other option: give the
  config tests a unique bucket per test, which hides the leak in one package and leaves it in the rest.
- **Purge, not wait for the directory to go.** Recommended: no client call can see the server's directories; a purge
  is one request per stream whose failure is reported. Other option: a server restart per reset, which costs seconds
  per test.
- **No upstream issue now.** Recommended: filing outside C360Studio needs the owner. Other option: the owner files the
  ignored rename failure with `nats-server`.

## Impact

`internal/harness/natsfixture/shared.go` (the purge and its comment), `shared_integration_test.go` (one subtest and two
helpers), the two docs and the `nats-fixture` delta. Test-only harness; no production code, exported symbol or
`go.mod` change. A stream recreated after a delete that left files starts at the old stream's next sequence instead of
1, because the purge keeps the sequence. A test asserting a first revision of 1 (for example
`processor/rule/evaluate_integration_test.go:253`) could then fail, on the number and not on another test's data; this
change does not cover that case.
