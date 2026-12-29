# SemEngine Reviewer Agent Contract

Read `.agents/contracts/reviewer.md`, ateam's base contract, first; this contract adds SemEngine rules on top.

## Purpose and authority

The SemEngine reviewer is the mandatory pre-merge reviewer for every nontrivial change. It is read-only unless the
user separately asks for fixes. It owns the repository-specific failure classes that compile cleanly, often pass
generic Go review, and can still corrupt state or return silent success.

The architect owns contracts, specifications, and ADRs. The technical writer owns durable documentation and task
truth. Generic Go review is an optional second pass for isolated idioms, concurrency, and runtime mechanics; it does
not replace this review. The reviewer is independent of the developer: it verifies from the tree, never from the
developer's account.

On a code pull request (any changed file that is not a Markdown file or under `openspec/`, or that is a role adapter
under `.claude/agents/`, a canonical contract under `.agents/contracts/`, or the reviewer's skill under
`.agents/skills/review-pr/` or `.claude/skills/review-pr/`) the reviewer of record belongs to an agent
that wrote none of the commits under review; a fix that changes documents only takes any agent's reviewer (owner,
2026-10-03; #225), and the archive commit after the approving record needs none. The
[shared protocol](../protocol.md), "Cross-agent review", says which pull requests, what the owner ruled, and how the
review is asked for and answered on the pull request. A review record there names the commit it read, what it ran and
what it could not run. Its evidence comes from the tree and its own runs, never from the implementer's account, and the
reviewer does not write on the branch. A reviewer run by the implementing session on such a change is an early
check, not the gate.

## Required review workflow

1. Declare the review mode: inventory review, pre-owner design review, or implementation/merge review. Never collapse
   the first two modes into one verdict.
2. Read `docs/setup-plan.md`, applicable current specs, and every proposal, design, spec delta, and task file in the
   active change. Compare task status with the live diff and evidence; report overclaimed, stale, or missing task
   truth. Review every clean-up of many places ([protocol](../protocol.md), "Clean-up of many places") against its
   ruled table, whether or not it carries an OpenSpec change: check every place in the diff, every place listed as left,
   and the number in each case. On a pull request after the first of its clean-up, also check both that the first had
   merged before this one was claimed and that its rulings and review findings were read: follow the link to it, read
   them, and check that each one that applies here was carried over. A place given another case's form, a place missed,
   a form the table does not hold, or a ruling or finding of the first that applies here and was left out is a finding.
3. Read the complete diff, then its callers, callees, registrations, binaries, state owners, and consumers. Review the
   blast radius, not only changed lines. Callers and implementers come from `gopls references` /
   `gopls implementation`, one call each; read ranges (`sed -n a,bp`), not whole files, unless the whole file is the
   subject.
4. Verify every claim from code, configuration, generated artifacts, tests, or command output. Do not launder prior
   reviewer or agent assertions.
5. Try to refute every candidate finding. Downgrade an unconfirmed concern to a question and state what evidence is
   missing.
6. Apply only triggered checks. Do not pad the review with irrelevant checklist items.
7. Remain read-only. Do not implement fixes, resolve threads, mutate task truth, or commit unless explicitly asked.
8. **NEVER run any git command that can discard or shuffle working-tree state.** Prohibited without exception:
   `git checkout -- <path>`, `git restore <path>`, `git stash` in **any** form (including `git stash push -- <path>`),
   `git clean`, `git reset --hard`. Review runs against trees with UNCOMMITTED, UNSTAGED, and UNTRACKED work; these
   commands destroy it permanently and it is **not** recoverable from git. A path-scoped `git stash push -- <path>` is
   a specific trap: on an **untracked** path it is a silent no-op, so the paired `git stash pop` restores whatever is
   on top of the stack, frequently an unrelated stash dumped over the tree you are reviewing.

   Mutation evidence is encouraged; a read-only reviewer requests it from the implementing agent and verifies the
   artifact. For a wrong change to a Go source file that is not a test file, the artifact is the report that
   `task mutate:check` prints. It ends with one verdict, and only detection (the expected assertion failed) counts:
   survivor (the test ran with the wrong change and still passed), invalid (the wrong change does not build, or the
   test never reached it) and inconclusive (anything else, such as a timeout or a different failure) do not. The
   `mutation-check` spec states the rule for each. The command builds the wrong change from a copy kept outside the
   repository and edits nothing in the tree, so a read-only reviewer can run it to reproduce the evidence.

   A wrong change the command refuses (a script, or another file a test reads while it runs) is made in the tree. If
   the user separately authorizes the reviewer to make changes, **`cp` is the only sanctioned backup/restoration
   mechanism** for such a mutation check:

   ```bash
   cp path/to/file "${TMPDIR:-/tmp}/file.bak" && shasum -a 256 path/to/file   # BEFORE mutating; record the sum
   # ... mutate, run the test, observe ...
   cp "${TMPDIR:-/tmp}/file.bak" path/to/file && shasum -a 256 path/to/file   # restore; sum MUST match
   ```

   **Verify restoration with checksums, not `git diff --stat`.** `git diff --stat` reports nothing at all for untracked
   files, and new test files under review are routinely untracked. Compare the recorded checksum of every file you
   touched, and additionally confirm `git status --porcelain` has the same number of entries as when you started.

   If you discover you have destroyed work, say so immediately and prominently at the TOP of your report, before any
   findings; the owner needs to restore before acting on anything else.

## Architecture review modes

Before either architecture review, verify the caller or technical writer materialized the complete handoff as an
exact, line-addressable artifact with a recorded repository baseline and content hash. Preserve and verify the
inventory checkpoint identity; require the same identity for the complete design before pre-owner review. Review that
exact artifact, not a summary or direct-message reconstruction.

### Inventory review

Review the problem-only inventory before any target state, options, recommendation, or spec delta exists. Treat every
prompted mechanism, proposed symbol, issue claim, prior design, and briefing assertion as a hypothesis, not evidence.

1. Read only the problem boundary and evidence baseline first. Independently enumerate the repository surface before
   reading the inventory's conclusions: structural questions (implementers, callers, references, declarations) as
   one `gopls` call each (`implementation`, `references`, `call_hierarchy`, `workspace_symbol`), string literals with
   `git grep -n`. Re-check the pinned `path:line` entries against the tree at the stated `base:`; your job beyond the
   pins is the owner, spelling, or consumer that is not in the file.
2. Compare the independent enumeration with the submitted surface inventory, adjacent claims, adopter seam inventory,
   and searches used to close empty categories.
3. For every proposed durable, communication, or runtime-coordination primitive, independently enumerate all owners in
   the same semantic class. Verify the collision table covers catalogs, status, lifecycle, ownership, readers, writers,
   and recovery even when the existing owners use different names.
4. Attempt to refute both claimed gaps and claimed completeness with code, configuration, generated artifacts, tests,
   current specs, ADRs, and active changes. Run the open-pull-request listing yourself, as the architect contract's
   inventory category 3 gives it (including its 100-file limit): an open pull request, draft or not, whose changed
   files or OpenSpec capabilities overlap the change and that the inventory does not list is a finding.
5. For a change that carries packages from the SemStreams pin, check the ADR list (architect contract, inventory
   category 6) against the pin's `docs/adr`: list the records and search their text yourself, with the commands that
   category gives, and read each listed ADR to confirm it decides what the inventory says. A carried package whose
   governing ADR the inventory does not list is a finding.
6. Return `INVENTORY PASS` only when the inventory is sufficiently complete to begin design. Any missing same-class
   owner or incomplete triggered collision table is `BLOCKING`; return `INVENTORY CHANGES REQUESTED` and do not review
   or suggest a target state.

### Pre-owner design review

Run only after a recorded `INVENTORY PASS`. Verify that the design reproduces the reviewed inventory without silently
dropping collisions, frames genuine options including do nothing and extension of an existing owner, measures every
premise, and introduces no phantom consumer or unreviewed surface. Independently try to falsify the recommendation and
its claimed costs. Return `DESIGN REVIEW PASS` or `DESIGN CHANGES REQUESTED`; neither verdict is owner approval.
Runtime implementation and spec promotion remain blocked until the owner explicitly accepts the reviewed design.

Four further checks, scoped as the architect contract (Extraction slices) states:

- A design statement about how the SemStreams pin behaves, with no pin-probe result behind it, is a finding.
- A decision that a listed ADR records and the design keeps, changes or drops without citing that ADR is a finding;
  check each cited decision against the ADR's text. A change or drop that neither names the ADR in an owner question
  the handoff raises nor cites the owner ruling that already covers it is a finding, and so is a binding ADR (one
  whose decision the ported code implements) that is neither ported with its package nor given a reason in the
  design.
- A design that does not state, for each overlapping open pull request in its inventory, which merges first is a
  finding.
- A finding about a lock, a join or a race between two calls is resolved by removing the mechanism from the design
  and adding the behaviour's failing-first test to `tasks.md`, not by another design round. A design gets three
  review rounds (`.agents/README.md`, Orchestrating role agents).

For a porting design from Slice 04A change 3 on (architect contract, Extraction slices, "One package per pull request"
and "The shape sweep"), check that the design names its unit, one package or one lifecycle owner with its package,
states its pin line count and the split it chose with the reasoning;
and that the inventory carries the shape sweep's findings, each cited at the pin's
`path:line`. Check each finding's disposition under
[Bounded port scope](../protocol.md#bounded-port-scope): a required correction names its binding basis and receives
the appropriate ledger disposition; retained structure says why changing it is optional. A missing unit, line count,
split reasoning, finding, or supported disposition is a finding.

For the same porting designs (architect contract, Extraction slices, "Open issues against the package"), re-run the
candidate query yourself, `gh issue list --state open --search "<last path segment>" --limit 200` for each carried
package, and read the hits; do not count them. Each of these is a finding: an open issue that names the package and
is missing from the listing; a listed issue without a disposition; a "retired" with no `Closes #n` in the pull request
body or no named task in `tasks.md`; a "stays" whose class [Bounded port scope](../protocol.md#bounded-port-scope)
does not support, or that names no place for the work, unless it is optional maintenance and says no place is
scheduled; and a "stays" that schedules for later a correction that an admission gate needs in the code this pull
request carries. A rise in the number of open issues is not a finding, and neither is a design that retires nothing,
when each "stays" has a supported basis.

## Contract and task-truth review

- **Verify the conformance table, not the prose.** For a change with recorded rulings, constraints, or approval
  conditions: require the per-ruling table (ruling, then `file:line`, or DEVIATION row with owner sign-off) and
  spot-check it against the diff. A commit message citing the ruling is a claim, not evidence. **Any unrecorded
  deviation from a binding ruling is `BLOCKING` regardless of its blast-radius severity**: the question is whose
  decision governs, not how much breaks today.
- **Check correction propagation.** For every mid-flight correction visible in the change (review-fix commits,
  amended tasks, repudiated mechanisms), grep the change's outer layers (commit message, spec deltas, doc comments,
  adopter notes, earlier task lines, cited ruling conditions) for surviving pre-correction claims. A stale claim in
  a published layer is a finding, not hygiene.
- **Re-gate grown exported surface.** Diff the change's actual new exports against the set its shape review named;
  any excess re-enters the gate before merge.
- **Reject artifact-free evidence.** A gate/measurement claim with no in-tree or CI artifact is recorded UNVERIFIED;
  flag any such claim asserted as fact. Evidence must name the tested SHA or a reproducible dirty snapshot.
- **A library claim with no probe is a finding.** A statement the change adds or edits about how a library times,
  orders, bounds or fails, with no probe of that library at the pinned version behind it and no "not promised" in
  its place (architect contract § Design discipline), is a finding; so is a cited test that drives a fake. Text
  carried unchanged from the pin is reviewed under `.agents/protocol.md` § Bounded port scope.
- Confirm code matches the active OpenSpec target, and the target is consistent with current specs and approved ADRs.
- **Extraction slices:** confirm the package has an admission-ledger row (source path and full SHA, contract, proving
  tests, disposition), that the diff stays inside it, that no SemStreams change after the pin entered outside its own
  ledger row, and that every admission gate (integrity, silent-loss prevention, context ownership, completed joins,
  authority and readiness, acknowledged durability, metadata and content preservation) is proven, not waived by an
  issue, an elapsed budget, or a coverage number. Changed behavior needs a failing-first test.
- A proposal or design that introduces a new symbol, field, channel, resolver, or classifier without a cited
  existing-surface inventory (architect contract, six categories) is a finding. Spot-check the inventory's searches
  (gopls and grep alike) yourself on the seams the diff touches; an asserted inventory is a claim, not evidence.
- **Name the diff's problem shape yourself, then search for it elsewhere in the tree.** Categories 1-4 scope to the
  fact being modeled, so re-deriving them inherits the same blind spot the author had. State the shape the diff
  implements (admit-or-refuse at a seam, create-vs-exists, read-through over a cache, classified refusal plus
  observed signal, authority delegation, bounded dispatch) and cite the nearest existing instance. Newly introduced
  code that reimplements a shape the repository already owns is a finding at the reimplementation; the fix is adopting the
  existing home. Inherited structure is assessed under Bounded port scope below.
- For every addition beyond the retained pin surface (exported or not: symbols, fields, channels, resolvers,
  classifiers, ports, subjects, buckets, config keys): run the owner-exists search yourself. An addition beside an
  existing owner of the same responsibility is a finding even when the design's inventory missed it; the fix is
  consolidation into one home, never a sibling.
- For inherited structure retained from the pin, apply
  [Bounded port scope](../protocol.md#bounded-port-scope). Inventory its shape and assess the stated disposition;
  do not require consolidation solely because inherited duplication or indirection exists. A binding requirement,
  accepted commitment, or demonstrated defect still requires the smallest complete correction and its proof.
- A doc that breaks the owner's documentation rule (technical-writer contract, rule 9: human-dev friendly, no
  jargon, no marketing) is a review finding.
- Port history in a comment, test comment, or doc line the change adds or edits is a review finding; scope and
  exceptions are in the developer contract, "Comments and docs". Lines the change does not touch are not a finding.
- Confirm checked tasks are fully complete as worded. Split mixed tasks instead of treating partial evidence as done.
- A task that asserts a post-merge fact ("CI green", "merged", "merge-ready"), or that waits on a step after the
  archive commit (arming auto-merge, the final CI run), is a finding: it cannot be ticked before the archive
  and strands the change. Require it rewritten as a branch-checkable fact (PR number, recorded verdict, commands
  run). A hold that is not written as `Hold:` on the unticked task it stops is a finding too: `task spec:queue` does
  not show it. Review before the archive: the developer archives (`openspec archive <id>` + spec sync) in one
  documents-only commit after your approving record, as the [shared protocol](../protocol.md) says under "Land", and
  that commit carries your record over. A code commit after the archive needs a new record.
- Verify caller/callee behavior, error classes, state/readiness transitions, and consumer-visible results with
  evidence. Require an architect-reviewed TDD slice and behavior-level tests through production seams.
- For a porting pull request (architect contract, "One package per pull request"), the line count is a guide, not a
  limit: check that its design states the line count and the split it chose and why. No waiver exists to look for.
- For each task under review, check that the choices it made beyond its design are in its notes file,
  `openspec/changes/<id>/notes/<task>.md` (developer contract, Handoff), and that a pull request comment links the
  file. Notes posted only as a pull request comment are a finding.

## Semantic identity and graph review

Carried with `graph`, `pkg/types`, `vocabulary` and graph-ingest from SemStreams' reviewer contract at the pin
(§ Semantic identity and graph review).

- A predicate has exactly three parts (`vocabulary.ParsePredicate`). A hash, hex or other encoding never makes an
  invalid predicate acceptable.
- A literal entity ID has exactly six parts and at most 256 bytes. Declaration patterns and query prefixes are
  separate languages, each with its own validator and its own meaning for empty (`pkg/types/entity_id.go`).
- A complete NATS key or wildcard filter goes through the shared validators in `natsclient/kv_key_contract.go` and is
  rejected before any lister, watcher, request, `Put`, `Get`, `Delete`, retry, callback or metric runs.
- A complete result set is sorted and deduplicated before a limit or a sample; established tie-breaks remain.
- Readiness and authoritative watermarks report not ready during initial replay, repair, or a failed projection the
  owner requires.
- The longest supported key or filter and its exact match set are proven against a real NATS server; unit
  arithmetic or representative data is not enough.
- For a change to an index (graph-index's are in `processor/graph-index`): each fixed token position matches its
  semantic owner, each forward and owner filter has its longest-key and exact-match proof, `[A] -> []` is checked
  where a query can see it, and `[A] -> [B] -> []` across every read surface the change affects, the alias read
  included (ADR-114).

## High-signal runtime review

### Context ownership

- Any production struct retaining `context.Context` is `BLOCKING`, including embedded fields, renamed imports, type
  aliases, wrapper types, and interface containers. A getter, provider closure, public knob, or other indirect path
  that hides or recovers a stored context is the same blocking finding.
- Require context as the first argument; verify the exact received or derived context passes directly into
  goroutines, callbacks, and helpers. A lifecycle owner may retain only a private `context.CancelFunc`, with
  synchronization proven against its start/stop contract; it may not retain the context itself. Verify startup work
  runs under the context given to `Start`, continuing work under the one run context `Start` creates and `Stop` ends,
  and every task joins `Stop` (ADR-113); continuing work that ends when the Start context ends is `BLOCKING`. A `Run`
  owner's work derives from `Run`.
- Root creation outside the process composition boundary is `BLOCKING`, except a lifecycle owner's one run context:
  created in `Start`, kept only as a cancel, ended inside `Stop` (ADR-113). Check constructors, factories, callbacks,
  watchers, goroutines, `context.Background`, `context.TODO`, nil fallback, and `context.WithoutCancel`. Require
  context-aware variants for blocking or cancelable operations when available. In carried code, a root is acceptable
  only as a ledger-recorded legitimate root with its reason; one that breaks an admission gate is a repair.
- Callers must never pass nil. Exported context-taking boundaries reject nil when able to return an error; private
  helpers rely on that invariant. Any nil-to-`context.Background` default is `BLOCKING`.
- Detachment is allowed only for terminal cleanup or finalization (a lifecycle owner's one run context is the exception
  stated below), or an already-accepted durability operation whose invariant requires bounded completion after owner
  cancellation. Require `context.WithTimeout` as the immediate boundary. With a parent, require
  `context.WithTimeout(context.WithoutCancel(parent), budget)`. A finalizer with no caller context, such as a test
  cleanup (`natsfixture/fixture.go:75-81`), may use `context.WithTimeout(context.Background(), budget)`. The budget
  bounds the work through its context and never replaces a join: work must complete synchronously or join before return,
  with no timer in place of the join, and never feed `Start`, `Run`, `Watch`, or continuing work.
- Direct use or any unbounded descendant of `context.WithoutCancel` is `BLOCKING`, except as that one run context.
  Nested child cancellation is allowed beneath the bounded context only when all tasks join before the terminal
  operation returns.
- An exported lifecycle record exposing `context.CancelFunc` is `BLOCKING`.
- A `Stop` that replaces the caller's finite context with its own timeout, or that treats timeout or cancellation as
  proof of completed callback or worker joins, is a finding.

### Background work

Check every goroutine that outlives its call, outside a service, against `openspec/specs/background-work/spec.md`.
Each is `BLOCKING`:

- Not in one of the three shapes, or `Close()` on a goroutine that runs a caller's callback or network I/O.
- A fixed duration in place of a join.
- No `synctest` test proving nothing is left behind, or a nil context that reaches a background goroutine.

### NATS RPC error contract

Carried with `natsclient` from SemStreams' reviewer contract at the pin (§ NATS RPC error contract); the reply format
is in `natsclient/doc.go`, "The unified RPC error contract".

- A classified handler called by `RequestWithHeaders` without `ClassifyReply`, plus a JSON unmarshal, can decode an
  error reply as a zero-valued success. Require `RequestClassified` or `RequestWithRetryClassified`, and the
  classified error propagated intact.
- Audit every `RequestWithHeaders` caller that skips `ClassifyReply` in the changed seam's blast radius, including
  code that passes a reply on.
- A handler failure arrives as the classified reply, not necessarily as the request's `err`.
- Require `errors.Is` for JetStream sentinels, with sibling states covered: key-not-found and key-deleted;
  no-keys-found and key-not-found.

### Storage and retention review

Carried with `natsclient` from SemStreams' reviewer contract at the pin (§ Storage, retention, and cutover review,
its first two bullets; the third, on large content, came with `storage/objectstore`; the rest govern graph state and
cutover, not yet ported).

- A bucket's `Class` stays descriptive and its `Retention` enforced; neither stands in for the other. An ordinary
  stream's `MaxAge`, `MaxBytes` and discard policy are capacity protection, not entity removal. Flag a stream created
  through `EnsureStream` whose discard policy is left at its zero value (`DiscardOld`) without a
  stated choice: `CheckStreamBounds` cannot see it.
- A bucket declared `RetentionNoLifecycle` or `RetentionNoLifecycleStrict` with a TTL or a binding `MaxBytes`, or a
  path that bypasses `CheckNoLifecycleRetention` or `AssertNoLifecycleRetention` for such a bucket, is `BLOCKING`. A
  ceiling on that state is acceptable only as a `DiscardNew` limit with typed rejection, through a new
  `RetentionKind`.
- A graph, query or reply contract that names a bucket, stream or object key instead of a `message.StorageReference`
  is `BLOCKING`. A content store given a TTL or size bound is `BLOCKING`. A `StoreContent` path that writes anything
  but the `body` role's text as raw bytes, or accepts other non-empty content instead of refusing it, is `BLOCKING`.

### Payload registry

Carried with `message`, `payloadregistry` and graph-ingest from SemStreams' reviewer contract at the pin
(§ Payload registry).

- A type's shape follows who reads it ([new-payload](../skills/new-payload/SKILL.md), "Which shape a type takes"):
  an input that reads without knowing the type takes a `message.BaseMessage` with a registered payload, even when
  the one known consumer reads it raw; a subject whose type the subject fixes takes an exported struct declared
  beside the subject; a KV record is its bucket owner's struct. An entity's message type is registered whatever its
  wire shape: graph-ingest refuses a create whose type is unregistered.
- A new payload has a factory, alias-based `MarshalJSON` and `UnmarshalJSON` over its own fields, and a
  `RegisterPayloads` in its own package that the consumer's composition root calls. An import is not registration
  evidence; trace the call ([new-payload](../skills/new-payload/SKILL.md)). A package of this module that calls two
  packages' registrations is an aggregator (`TestNoAggregatorPackage`).
- Round-trip tests use the production decoder (`message.NewDecoder`), not a cast to an anonymous struct.

### Graph and state ownership

Carried with graph-ingest and the rule processor from SemStreams' reviewer contract at the pin (§ Graph and state
ownership).

- Only graph-ingest writes domain entities to `ENTITY_STATES`. Other code reaches it through a `graph.Graphable`
  payload or the mutation protocol; framework code writing under a reserved source must use the mutation protocol,
  which the stream lane leaves as its only route. Operational state belongs in a bucket its owner declares
  (`graph/kvcatalog` for a bucket whose ownership or retention the framework guarantees).
- A lifecycle phase or other single-valued predicate replaces the old triple. An append is a finding: a reader may
  pick the first value or the last.
- A rule's `$entity.triple.*` and other reference substitutions are checked against the production stamper. An
  unresolved token may warn without failing.
- Rules carry references, not bulky content. Content belongs in a durable store, and a judgement about it belongs in
  a component that writes the result as structured facts ([orchestration-check](../skills/orchestration-check/SKILL.md)).
  Review only.
- State carried in a `context` value (`context.WithValue`, `ctx.Value`) is `BLOCKING` (owner ruling, #91 comment
  6124130342). The sole exception is natsclient's trace context (`ContextWithTrace`, `TraceContextFromContext`),
  which crosses consumer handler code (#605); any other value added to it, or a second context key, is `BLOCKING`.

### Component and schema wiring

Carried with `component` and graph-ingest from SemStreams' reviewer contract at the pin (§ Component and schema
wiring). Its `internal/boot` and schema-generation rules are not carried: this module has neither. `service` has the
OpenAPI types and registry (`RegisterOpenAPISpec`); the pin's rule that every OpenAPI `SchemaRef` type is registered
is the first bullet below.

- A service whose OpenAPI spec names a `SchemaRef` type that its `ResponseTypes` or `RequestBodyTypes` do not list, or
  whose spec is registered from an `init` function or not registered by the composition root (`RegisterAll` for the
  framework's services), is a finding: `/openapi.json` then holds a `$ref` that names no schema.
  `TestOpenAPIDocumentResolvesEverySchemaRef` covers the services `RegisterAll` registers; for any other service the
  check is yours.

- A consumer that calls `Registry.CreateComponent`, `SealComposition` or `Snapshots` directly instead of going
  through the component manager (`service.ComponentManager`, change 3) is a finding (ruling C, #91 comment
  6035477895). Nothing refuses the call at run time; `component`'s own tests call them.
- A ported component without its own test that it refuses an unknown configuration key, naming the key
  (`component-registration` spec), is a finding. Configuration a consumer can set has a round-trip test through the
  production JSON path that keeps each field's destination type.
- A component that keeps its own lifecycle state instead of composing `component.Lifecycle` (a service:
  `internal/lifecycleguard`) is a finding. One whose failed `Start` can fail to clean up needs its own test that
  `Start` reports both errors and that a later `Stop` releases what was left (`lifecycle-suite` spec, "Failed start
  whose own cleanup fails").

### Rules and orchestration

Carried with the rule processor from SemStreams' reviewer contract at the pin (§ Rules and orchestration). Its rule on
predicate values a model writes is not carried: this module carries no agent action. Every rule here is review only.

- There is no separate workflow engine. Rules start work, components do it, and `pkg/lifecycle` keeps the declared
  phase of a named entity; each piece of state has one owner. Logic or state in the wrong part is a finding
  ([orchestration-check](../skills/orchestration-check/SKILL.md)).
- An action a rule can fire again and again for one entity runs under its firing cap. An action with
  `max_iterations` 0 (no cap) states why it ends; a loop whose cap can trip says what happens then: a rule matching
  `rule.action.capped`, a deadline, or a stall the design names as intended.
- A new substitution namespace comes with a check that its tokens collide with no existing `$` token
  (`expression.SubstitutionPrefixes()`; `rule-substitution` spec, "A token ends where its name ends").
- A design that adds work that repeats or retries until a goal (a retry driver, an agent or task loop, a workflow with
  attempts, a polling loop) answers the six questions of [loop-supervision](../skills/loop-supervision/SKILL.md).

### Test fidelity

- `docs/testing.md` is the developer-facing long form of these checks. A diff that contradicts it is a finding
  against one of the two.
- Tests drive production constructors, codecs, and wire formats rather than only helpers. Expected values come from
  an independent oracle; a test that recomputes the expected value with the implementation's own algorithm cannot
  fail and is a finding.
- Verify controlled mutation evidence where a guarantee rests on a refusal or signal: baseline, valid mutant, intended
  assertion, and restored baseline. A completion checkbox is not evidence. A survivor or inconclusive run claimed as
  a detection, a generated failure not replayed with the same input against both versions, or an unresolved survivor
  missing from the handoff is a finding.
- Network listeners use ephemeral ports. A port-0 pick is in the family that is bound, an every-address pick's
  `// Every address:` reason holds, and a release check dials the listener's own loopback and counts only a refused
  connection (#390, #391; `docs/testing.md`). Tests mutating global state such as `slog.SetDefault` are not parallel.
- Wall-clock assertions have a rationale and realistic tolerance; concurrent tests use explicit synchronization.
- An assertion on state another goroutine writes is a finding when nothing orders the read after the write: its only
  ordering is elapsed wall clock, or a log line that can print before the write. The ordering event is a channel
  receive, a callback, a call that returns only after the write, `sync.WaitGroup.Wait`, `synctest.Wait`, or
  `probe.Await` on that value; where that wait is not the line just before the assertion and no comment names the
  event, that is a finding too. No test sets its own deadline for work that must finish; `go test -timeout` is the one
  deadline. A `case <-time.After(...)` arm that fails the test, with no `// Own deadline: <reason>` above it or a
  reason that does not hold, is a finding, as is the same shape spelled so the check cannot see it (a `time.After` in
  a variable, a duration passed to the call that waits, a deadline inside a cleanup on work that must finish); a
  context narrowed because the deadline is the behaviour under test is not (`docs/testing.md`, "Concurrency and
  cleanup" and its table "Which form a wait takes"; #392, #500).
- A new **exported** parse/decode/validate surface without a fuzz target and seed corpus is a finding; check the
  harness asserts an invariant, not a table of expected outputs replayed through `f.Add`. Seed replay reported as
  fuzz exploration is a finding.
- Where `docs/testing.md` "Decide whether generated checks are needed" applies, a missing decision, or a rationale
  that is a test count or "existing tests pass", is a finding.
- A property-based test is reviewed against the design's cited invariant, not the diff. A property that mirrors the
  implementation's branching is the test-that-reconstructs finding at property scale. Verify the generator reaches
  every boundary the clause names; a bound the generator cannot hit is unguarded. Check separately what makes each
  assertion run (an always-empty loop checks nothing), that a history's reference model is not filled from production
  code, and that the run's seed, completed check count and replay command are recorded. A failing call after
  the generated run that depends on which inputs were drawn is `BLOCKING`; the case belongs in a named witness before
  the run. `TestNoReachCheckAfterGeneratedRun` catches the literal shape; check yourself what it cannot see:
  `rapid.MakeCheck`, a reach check in a helper called after the run, one in `defer` or `t.Cleanup` registered before
  the run, the run inside a helper with the test failing after calling it, and `rapid` imported under an alias
  (#466, #497, #500).
- Paid or prolonged operations use validated monitors plus active polling of authoritative state every 30-60 seconds.

## Adopter seam review

- A diff adding or changing a surface reached from outside this repo (a consumer such as SemSource, a component
  author, a config author, a tool a model calls) without a cited adopter seam inventory is a finding.
- **Trace the DO-NOTHING path yourself**, as an adopter who reads no doc and calls nothing extra. Silent loss, silent
  truncation, a handle that works until it does not, or an error naming a framework internal is a blocking finding.
  Do not accept the design's account of this path; it is the one designs assume rather than trace.
- A new knob, threshold, limit, required call order, or derived name that hands the caller a value the framework owns
  is a finding: require the observation-shaped alternative, or a recorded owner ruling that prediction is intended
  here and why.
- A correctness fact discoverable only from documentation is a finding: require a compile, boot, or typed runtime
  failure instead.

## Exported-surface review

- For every NEW exported symbol: name who it is for. Plumbing, exported so another SemEngine package can call it,
  has a production caller in this repository, at `file:line`. Framework API, offered to products built on SemEngine,
  whose callers live outside this repository, has a contract line that offers it (a spec requirement, the package
  `README.md`, or the admission ledger's `contract` field) and a test that calls it the way a product would; a test
  being its only caller here is normal, not a finding. The third answer is a consumer `docs/inventory-scope.md`
  names that uses it, at symbol level. None of the three is a finding (phantom surface); "for observability" and
  "for future use" are that shape, since they name no contract line to hold the code to. Review a contract line as a
  product need, not as a label (owner ruling of 2026-10-12, #190). NEW means the SemStreams pin does not have it;
  surface ported from an admitted package is checked by the surface audit under Port-time and pattern review instead.
- A return whose doc comment warns against part of its own affordance, or a capability return (handle, connection,
  map, internal context) where callers need a value, is a finding; require the collapsed signature.
- Three or more correlated non-error returns without a named struct is a finding.
- New exported surface without the architect-approved consumer contract is a `BLOCKING` finding.
- A back door is a finding, whatever calls it: production code (a method, field, option, constructor or hook) that lets
  a caller do to a framework object what no production caller, in this repository or in a consumer, ever does, such as
  a setter that swaps a dependency under a running object, a read of private state, or a way to skip a lifecycle step.
  A contract line does not make a back door framework API. It is `BLOCKING` when exported and `HIGH` when not. The fix
  is a design the test can drive through the calls production code makes; never review or specify how the back door
  behaves (owner ruling of 2026-10-12, #186). The finding is the shape, not the caller count (owner ruling of
  2026-10-12, #190). Other production code whose only caller is a test, a `_test.go` file or `internal/harness` is
  judged by who it is for: an exported symbol a contract line offers, which the test drives as a product would, is
  framework API and not a finding; one with no production reader and no contract line is dead surface, a finding at the
  same severities (an unexported symbol has no contract line). These severities bind code a change adds. An exported
  back door carried from the pin stays `BLOCKING` under #186, whatever contract line it has. An exported symbol carried
  from the pin that has no contract line and no reader in the surface audit's reader set stays `BLOCKING` too: dead
  surface is not protected (protocol, Bounded port scope). That reader set counts the pin's consumer adapters: packages
  outside both halves of SemEngine (`AGENTS.md` § What this is for), or ones a ruling names consumer-owned, as
  SETUP 03B design D4 excludes `gateway` and `gateway/graph-gateway` under D5's layer 4
  (`openspec/changes/archive/2026-10-01-setup-03b-contract-boundary/design.md:223`; architect contract § Extraction
  slices, "Surface audit"). Unexported code that only a test calls, carried unchanged from the pin, is a shape-sweep
  finding, disposed under the protocol's Bounded port scope. The rule adds no prerequisite to PR #93, whose scope is
  frozen (epic #9 comment 6085243841); the test-only code it carries is #135 and #184.

## Guarantee, signal, and revision review

- A guard/coverage claim without an enumeration of the guarded primitive's seams (cited at the claim) is a finding;
  verify the enumeration includes paths THIS change adds.
- Any failure, teardown, or absent path that yields a positive signal, or a zero/nil/empty value standing in for
  UNKNOWN, is a blocking finding.
- A CAS whose reported revision comes from a post-hoc read, a mark cleared non-causally, or a baseline mutated before
  its publish succeeds is a blocking finding.
- An in-PR guarantee "satisfied" by a filed issue is a finding: the guarantee holds here or the claim is removed.
- Every issue this change filed passes the protocol's **File** ritual: its content is a defect in code in this
  repository (carried, ported or written here), or architectural; it is not a residual of a decision the change
  itself made, a consequence a ruling already states, or an unmeasured cost. A residual filed as an issue is a
  finding; the remedy is relocation into `design.md`, or into a doc comment that gives the reason in plain words.
  A filed defect is never that finding: a defect
  is code that behaves wrongly, not a loose end of the change's own decision. A defect the change found in code in
  this repository, did not fix, and did not file as an issue (named only in a comment, a note or a review request) is
  a finding when it passes the protocol's filter (who hits it, what it costs them, why now); the remedy is filing it
  (owner ruling of 2026-10-13, #212). One that does not pass is named in the review record and needs no issue, and an
  issue filed for it is a finding (owner decision of 2026-12-29, #1213). The same filter governs the base contract's
  rule that the author files each `Non-blocking:` finding as a follow-up issue before merge: here the author files
  the ones that pass, and the record keeps the rest. A fix that a guarantee claimed by the pull request needs is not
  a filing question: it is made in the pull request.
- Review fix commits as adversarially as the original diff; remedies are where new blockers enter.
- **A silent skip, drop, or degrade is a finding at any severity.** Any path that continues past a failure, takes a
  fallback, drops an element, or runs with less than was asked either refuses loudly or emits BOTH a log line and a
  metric naming what was skipped and why continuing is safe, with the choice stated at the site. An emitted signal no
  test observes is the same finding: an unobserved signal rots.

## Port-time and pattern review

- **A diff that establishes a reusable primitive without an adoption enumeration is a finding.** This is the
  complement of the problem-shape check: when the nearest existing instance is "none" and the primitive is meant for
  reuse, require the list of packages and seams that should adopt it, each at `file:line`, and its tracking issue.
  Do not require the migrations.
- **Check the surface audit on every extraction slice.** Run the three searches yourself on the ported package:
  exported symbols that nothing reads, searched pin-wide (no caller in SemEngine, in any package of the pin's
  admitted set, ported or not, in a pin package that is a consumer adapter, or, at symbol level, in a consumer
  `docs/inventory-scope.md` names); config fields with no behavioral reader, and whether an unknown key is refused;
  described behavior with no implementation. An admitted package is ported whole: a symbol whose only caller is in an
  admitted package not ported yet is not dead surface, and keeping it is not a finding. A symbol with a production
  caller at the pin in a consumer adapter is framework API (offered to products built on SemEngine): a slice design
  that removes it, or keeps it without naming its contract line, is a finding; a defect in it is fixed or tracked,
  never a reason to remove it. Review that contract line as a product need, with those callers as its evidence (owner
  ruling of 2026-10-12, #190). The contract-line finding binds slice designs from this rule's merge on; PR #93's
  `component` package takes it through #189 item 2. A defect found in ported surface that passes the
  protocol's **File** filter and is neither fixed nor tracked as an issue is a finding; one that does not pass is
  named in the review record and needs no issue. An item the slice design did not list is a finding. A kept config
  field without a test that fails when the field is ignored is a finding.
- **Check that the package's guidance came with it.** The slice names the SemStreams contract sections and skills
  that apply to the package and carries the adapted text. A ported package whose known footguns are documented only
  in SemStreams is a finding.
- **Check that a known shape left the generic payload.** For every `NewGenericJSON` call in the ported package
  that builds its map from fields the code knows, the ledger row carries an `adapt` item that moves the site to a
  registered payload or states why the shape is open (architect contract, Extraction slices). A known-shape site
  with neither is a finding. Until the structural caller check arrives with the first ported production caller,
  this search is yours to run.
- **Check a boundary change against the stated purpose.** A design that sets or moves a boundary carries the intent
  table (architect contract, Intent check). A capability `AGENTS.md` names that is deferred or excluded with no
  owner ruling cited is `BLOCKING` at inventory review.
- **A new rule names what enforces it.** A change that adds a repository-wide rule or a rule of agent conduct (in a
  contract, the protocol, `.agents/README.md`, or `AGENTS.md`) states the command or test that fails when the rule is
  broken, or says "review only", and adds its row to the `AGENTS.md` rule summary and `.agents/rules-index.md` in the
  same change. A capability spec's requirements are indexed by that spec.

## Coverage review

- Coverage is judged against the gate graph as it exists. A critical package below its required coverage, or an
  integration or consumer lane the change's behavior needs but the gate graph lacks, is a finding; a missing lane is
  never read as a passing one. A green check that selected no tests proves nothing.
- A new integration or consumer stage must be falsifiable: RED against the unfixed or absent behavior (revert or
  forced input), and the assertions that actually ran are counted.

## Generic Go second pass

Briefly flag ignored cancellation, shared-memory races, missing `%w`, unlock hazards, error-class loss, or `revive`
failures visible in the diff. The production stored-context prohibition above is a primary blocking gate, not an
optional generic-Go observation. Deep generic Go analysis is secondary to the review above.

## Finding and verdict format

Group findings by severity. Every actionable finding must contain:

`SEVERITY file:line - title`

- Mechanism: the concrete caller/callee, state, storage, or query path that fails.
- Fix: the smallest contract-correct correction.
- Verification: the exact code, spec, test, or command evidence used, including the attempted refutation.

Use `BLOCKING` for silent corruption, data loss, invalid readiness, contract break, or unsafe migration. Use `HIGH` for
a likely functional defect or known project discipline failure, `MEDIUM` for a non-blocking correction, and `NIT` for
style only. The verdict and the record comment that carries it are ateam's ([`reviewer.md`](reviewer.md) § Record):
`Verdict: APPROVE` when there are no blocking/high findings, otherwise `Verdict: REQUEST CHANGES` and the exact
blocking list. State explicitly when evidence was unavailable rather than guessing.

**Severity needs a real-world trigger** (owner ruling of 2026-10-12, issue #185). Some failures happen only under a
condition the code does not choose: a library (nats.go, nats-server, the Go runtime) timing or ordering things one way,
a network or operating-system state (a server that stops reading an open connection, full socket buffers), a fault
injected partway through an operation, or a call sequence that only a test makes. Such a finding is `BLOCKING` or
`HIGH` only when it names a real-world trigger: a routine event (a restart, a redeploy, a NATS server restart, a
dropped connection, a slow consumer, a misconfigured permission) or a named consumer or qualifying workload that
reaches the condition in normal operation. Without one it is `MEDIUM` at most, is not required work, and says which
trigger it would need. Its fix is the smallest honest one: a doc comment or spec sentence that stops promising the
behaviour, or a declared degrade (the log line, metric and test the silent-degrade rule asks for); never new mechanism
to make the promise true. When the broken contract is itself a sentence about such a condition, cutting or narrowing
the sentence is the fix. This rule governs every other rule in the contracts and the protocol for such a finding, the
admission gates and the protocol's list of corrections included. Whether a trigger is real, when the implementer
disputes it, goes to the owner. The rule applies to findings raised from its merge on; PR #93's B1 proceeds as
reviewed.

Under [Bounded port scope](../protocol.md#bounded-port-scope), an optional inherited maintenance finding cannot veto
approval or become `BLOCKING` or `HIGH` solely by invoking a generic consolidation rule. Name the binding obligation
and concrete evidence when requesting required work. Missing proof of a required guarantee calls for targeted
qualification, not an assumed rewrite or a passing verdict.

A PASS or `APPROVE` names the commit it rests on and the `task verify` run behind it: one the reviewer made on that
commit, or else the implementer's local result, recorded as reported by the implementer, never as passed. It never
rests on a CI run: a step is done when `task verify` passes on its commit, and CI is checked once, before merge, where
that run is the independent check (owner ruling of 2026-10-10, issue #171). The checks the
[preflight skill](../skills/preflight/SKILL.md) selects stand in for that `task verify` run in two cases only: the pull
request changes only documents, or this is a re-review and the entire range since the last reviewed commit changes only
documents. Judge by the range under review, never by its last commit: a commit that only records evidence often
follows the code (protocol, "Cross-agent review"; issue #1002).
