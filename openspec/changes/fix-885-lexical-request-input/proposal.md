# Proposal: fix-885-lexical-request-input

Approved-by:

Track: `design` (adds a Requirement to `graph-lexical`). Closes #885. Milestone `v0.1.0-alpha.18`, merged after #887.
No gate file changes.

## Why

Two graph-lexical instances in one configuration pass every composition check and both start. Both answer the same
word search, and both write the one readiness record kept for the component, so each overwrites the other's. Nothing
reports it. The composition check that refuses a second answerer reads only the inputs a component declares, and
graph-lexical does not declare the search request it answers.

## What changes

- graph-lexical declares its search request as an input, `lexical_queries`, in its default configuration. The
  existing check then refuses a second instance at boot, naming it. No new check is written.
- A graph-lexical configuration that spells out its own `ports` must list that input.

## What an existing configuration must change

- **No `ports` block: nothing.** The default supplies the input. This is semsource's case, the one known consumer that
  runs graph-lexical (`cmd/semsource/run.go:924-933` at `b387cb23`).
- **A `ports` block: add one input.** The configuration printed in the graph-lexical README today is this case. Add
  `{"name": "lexical_queries", "required": true, "config": {"kind": "nats-request", "subject": "graph.lexical.query.*",
  "interface": {"type": "graph.lexical", "version": "v1"}}}`, or delete the `ports` block.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A program that runs two graph-lexical instances stops booting** (recommended). It starts today, with two
  components answering one search and one readiness record that flips between them. The cost: such a program must
  remove one instance. The other option, a warning, leaves the wrong answer running (D1).
- **A program whose graph-lexical configuration spells out its ports without the new input stops booting**
  (recommended), with an error naming the missing input and its shape. The spatial and temporal indexes already do
  this. The cost: whoever copied the README's example edits it once. The other option adds the input silently when it
  is missing; nobody edits anything, but the configuration then no longer says what runs, which is the rule for every
  other component here (D2).
- **The small check of the new input is written in graph-lexical, as a third copy beside the spatial and temporal
  indexes'** (recommended), not moved into shared code now. #889, later in this milestone, asks whether such inputs
  should leave the configuration altogether, which would remove the check or change its shape. The cost: about 25
  repeated lines until then (D3).

## Impact

Code: `processor/graph-lexical/config.go` and its tests, and one test in `composition`. Docs: the graph-lexical
README and package comment. The search itself, its request and its reply do not change.

Two side effects, both already true of every component that declares a request input. The composition report gains one
warning per graph-lexical instance when nothing in the configuration declares that it calls the search. A message
logger set to watch every declared subject also records word searches.

Merge order: #887 (PR #1007) first, then this, then #882 (PR #1023). This change shares no file
with #1007; #1023 has no files yet.
