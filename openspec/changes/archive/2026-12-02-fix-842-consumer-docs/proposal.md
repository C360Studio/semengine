# Proposal: fix-842-consumer-docs

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:e4fae3a5e5ef

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the change corrects
documents and doc comments that are stale or false at `v0.1.0-alpha.9`. Closes #842.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Platform ID uniqueness: state the odds.** The minted suffix is 3 random bytes; among deployments cloned from one
  template, about 3% collide at 1,000 and about 52% at 5,000. Recommended: `docs/contract.md` says so instead of
  promising a unique ID. Other option: a longer suffix, a code change in `config` filed as its own issue.
- **Rule metrics: fix the sentence.** Three counters carry no `pack_id`. Recommended: `operations.md` names them as
  shared by every pack on one registry. Other option: add the label, a metric change outside a docs fix.
- **ADR-047, ADR-049 and ADR-068 in `pkg/lifecycle`: drop the citations.** None is in `docs/adr/`. Recommended: remove
  each citation and keep its reason in plain words, test files included. Other option: port the three ADRs.
- **A root `README.md`:** one short page saying what SemEngine is and pointing at `docs/contract.md`, `docs/boot.md`
  and the package READMEs. Recommended: add it. Other option: none.

## Why

These are the pages semteams and semboids read first, and `AGENTS.md` sends every agent to
`docs/repository-map.md` before scoping work. The whole-repository review at alpha.9 found them describing removed
behaviour (a client-side pause), missing behaviour (a parked-message metric), packages as absent that are present
(graph-gateway, the rule inputs, four `ENTITY_STATES` watchers), and a refusal to hand out `*rule.Processor` that
`service.ComponentsImplementing` contradicts. A consumer building on rules is not told that a failed action is not
retried, and a producer is not told that an older timestamp is skipped silently.

## What changes

- `docs/contract.md`: every row of #842's `docs/contract.md` list.
- `docs/repository-map.md`: "Not yet present" and the tag range.
- `docs/boot.md` and `processor/rule/docs/examples.md`: `ComponentsImplementing[T]` hands out the processor;
  drifted line citations into `service/component_manager.go` are fixed.
- `processor/graph-ingest/README.md`, `processor/rule/docs/operations.md`, `pkg/lifecycle` doc comments,
  `natsclient` comments naming `processor/gated-dag`, and a new root `README.md`.

## Impact

Documents and Go comments only; no behaviour changes. The Go comment edits make this a code pull request for review
purposes. Open pull requests #849 to #853 hold proposals only today; #849 plans a row in `docs/boot.md` and the
rule fixes may edit `processor/rule/docs/`. The milestone order lands them first; this branch merges `main` after each.
