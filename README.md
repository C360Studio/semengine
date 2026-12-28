# SemEngine

SemEngine is a Go framework for applications built around a knowledge graph stored in NATS. You send it facts about
things; it stores and indexes them, answers queries, and runs rules and step-by-step workflows over them. Its base
level needs nothing but NATS, so it runs offline and on small edge machines. Search by meaning is added when an
embedding service is reachable, and the engine drops back to keyword search when it is not.

It is pre-release: tags are `v0.1.0-alpha.<N>`, and there is no stable API yet.

## Where to start

- [What SemEngine guarantees](docs/contract.md): how writes report their outcome, what survives a restart, how rules
  and workflows behave, and what is left to your application.
- [Booting SemEngine from your own main](docs/boot.md): the order of startup and what each skipped step looks like.
- [When the NATS host loses power](docs/power-loss.md): the server setting that decides what survives, its cost, and how
  to recover.
- [Upgrading to v0.1.0-beta.1](docs/upgrade-to-beta.1.md): what a product on `v0.1.0-alpha.16` or later changes, and in
  what order.
- [Repository map](docs/repository-map.md): what each package is and what is not present yet.
- Each component package has its own `README.md`: start with
  [graph-ingest](processor/graph-ingest/README.md), [graph-query](processor/graph-query/README.md) and the
  [rule processor](processor/rule/README.md).

## Building and testing

The commands are [Task](https://taskfile.dev) targets; `task --list` shows each one. `task verify` runs every check,
and the integration tests need Docker.

## License

See [LICENSE](LICENSE).
