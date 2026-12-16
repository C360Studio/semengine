# Proposal: fix-885-lexical-request-input

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:d18829be7a66

Track: `design` (adds two Requirements to `graph-lexical`). Closes #885. Milestone `v0.1.0-alpha.18`, merged after #887.
No gate file changes.

## Why

Two graph-lexical instances in one configuration pass every composition check and both start. Both answer the same
word search, and both write the one readiness record kept for the component, so each overwrites the other's. Nothing
reports it. The composition check that refuses a second answerer reads only the inputs a component declares, and
graph-lexical does not declare the search request it answers.

## What changes

- graph-lexical declares the search request it answers as an input, whatever its configuration says. The component
  adds it, as graph-index adds the buckets it writes. The existing check then refuses a second instance at boot,
  naming it. No new check is written.
- What a configuration may hold does not change.

## What an existing configuration must change

- **One graph-lexical instance: nothing,** with or without a `ports` block. Both known consumers that run it are this
  case: semsource sets no ports (`cmd/semsource/run.go:924-933` at `b387cb23`); bbops lists only the `ENTITY_STATES`
  watch (`configs/bbops.json:189` at `dd29fcf2`), as the graph-lexical README's example does.
- **Two or more enabled instances: remove all but one.** That program boots today and is refused after this change.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A program that runs two graph-lexical instances stops booting** (recommended). It starts today, with two
  components answering one search and one readiness record that flips between them. The cost: such a program must
  remove one instance. The other option, a warning, leaves the wrong answer running (D1).
- **graph-lexical adds the search input itself, and nobody lists it in a configuration** (recommended). Every
  single-instance configuration that boots today still boots. The cost: the input shows in the composition report
  though no configuration mentions it, so the README must say so, and the spatial and temporal indexes still ask for
  theirs to be listed. The other option, requiring it in a spelled-out `ports` block as those two do, would stop bbops
  booting on upgrade for a setting that has only one legal value (D2).

## Impact

Code: `processor/graph-lexical/component.go` and its tests, and one test in `composition`. Docs: the graph-lexical
README and package comment. The search itself, its request and its reply do not change.

Two side effects, both already true of every component that declares a request input. The composition report gains one
warning per graph-lexical instance when nothing in the configuration declares that it calls the search. A message
logger set to watch every declared subject also records word searches.

Merge order: #887 (PR #1007) first, then this, then #882 (PR #1023). This change shares no file with either pull
request's current list.
