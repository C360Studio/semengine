# Tasks: fix-572-restart-relay

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 OPEN-Q: the owner fills `Approved-by:`. Under hold-my-beer the judge rules instead with `Judged-by:` in
  `proposal.md`.

## 2. Change

- [x] 2.1 The failure is reproduced on purpose: a NATS server with no password, bound on `127.0.0.1` at the broker's
  port while the container is stopped, takes graph-ingest's client. The test then fails with
  `stream not found` after 20s on the tree before the fix.
- [x] 2.2 The memory and file restart tests reconnect through the relay, cut across the restart. With the same
  server bound at the port, the memory test passes 10 of 10 runs, and that server never holds a client.

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
