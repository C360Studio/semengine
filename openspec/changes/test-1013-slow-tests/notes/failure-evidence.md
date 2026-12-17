# Each changed test shown able to fail

Each row is one wrong change given to the build with `go test -overlay` and never written to the tree, run as
`go test -race -tags=integration -count=1 -run <test> <package>` on the changed tests. "Hangs" is a wait for an event
that never comes, ended by `go test -timeout`; the goroutine dump shows the test inside the wait named.

## `TestSearchScorecard`

| Wrong change | Result |
| --- | --- |
| the word index weighs a name 12 times its body, not 2 | fails both MRR bars: 0.3234 against 0.3634, 0.3639 against 0.3995 |
| `globalSearch` refuses some questions | fails naming `globalSearch`, the question and the refusal |
| `localSearch` refuses some questions | fails naming `localSearch`, the question, the entity and the refusal |
| every reply carries an unknown field | fails: `decode envelope` |
| `localSearch` answers another community | fails: `community "…markdownx", want "…markdown"` |

The last four reach the test as an error returned by a worker.

## `TestSmoke_WarmRestartOverALargeStore`

In the last two rows the wrong change applies only to the restarted stack, so the first stack's waits pass.

| Wrong change | Result |
| --- | --- |
| the server runs with its default `max_pending`, 64 MiB | fails: `the server closed 4 connection(s) as slow consumers during the restart` |
| the indexes report revision 1 for ever | hangs in `awaitIndexed`'s wait on an index record, after the stream was read |
| the websocket stream says it is synced one revision early | hangs in `awaitStreamed`, reading on for the revision |
