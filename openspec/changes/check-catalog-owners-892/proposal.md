# Proposal: check-catalog-owners-892

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:b163ffc9c079

Track: `quick`: changes one existing requirement of one capability (`component-registration`) and adds none.
Closes #892. Milestone `v0.1.0-alpha.18`.

## Why

The table in `graph/kvcatalog` names the owner of each framework bucket. A component that alone writes a bucket must
declare it as a `kv-write` output, so the composition check can refuse a second writer. Tests hold this for the four
components that own buckets today, each named by hand (`composition/owned_buckets_test.go:23-29`, and one test in each
package). Nothing holds it for the next one: a new owner that forgets the declaration boots, and two instances of it
write one bucket with no error.

The two owners the issue expected next did not come: graph-index-spatial and graph-index-temporal keep their indexes in
memory, and their rows have left the table. The gap is still there for any later owner.

## What changes

- One new test in `composition` reads the catalog. For each row, the components whose default declaration has a
  `kv-write` output on the bucket must be exactly the row's owner. It fails when:
  - an owner leaves out one of its buckets;
  - a row names an owner the test does not register, so a new owner fails before anyone edits a list;
  - a component declares another owner's bucket, or one of the five exempt buckets below.
- Five rows are exempt, each by name with its reason: `GRAPH_STATUS` and `RULE_STATE` (several components write each by
  design), `STORAGE_REPORT` and the configuration buckets (written by framework code that is not a component), and
  `COMMUNITY_SUMMARIES` (nothing writes it).
- The `component-registration` spec, the `AGENTS.md` row and the `.agents/rules-index.md` row say what is now checked
  and what review still covers: a component that writes a bucket the catalog gives to another owner.

No production code changes. A draft of the test passes on `44db6b69`, and fails at its one assertion for each of three
wrong changes: graph-clustering's declaration removed, a row added for an owner the test does not register, and an
exempt bucket declared.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **`COMMUNITY_SUMMARIES` keeps its catalog row and is exempt by name.** Recommended: no production code changes, and a
  rule's `update_kv` stays refused on that bucket. The cost: when #485 adds the writer, its author must remove the
  exemption; the test forces that once the bucket is declared, but not if the declaration is forgotten too. Other
  option: remove the row until #485. The test would then catch a forgotten declaration, but rules could write the
  bucket meanwhile, and the public catalog, its tests and the ADR-087 note change.
- **The test still names the components it registers.** Recommended: nothing in the tree registers every component, and
  a forgotten one fails the test because its row has no declared writer. Other option: a production function that
  registers them all, which the rule that only a product's `main` aggregates registrations forbids.

## Impact

`composition/owned_buckets_test.go`, the `component-registration` spec, `AGENTS.md`, `.agents/rules-index.md`. No
exported signature, configuration key or behaviour changes, so no consumer repository was searched.

Open pull requests: #1029 (#886) also edits `composition/owned_buckets_test.go`, in other tests; #1027 (#911) edits
other files of `composition` and shares none with this change. Both merge first; this branch merges `main` after each.
