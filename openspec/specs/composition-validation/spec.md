# composition-validation Specification

## Purpose
`composition` judges whether a configuration's components are wired correctly, without starting anything: `Validate`
checks the configured components against a registry's factories and reports every problem as a finding from one
closed list of seventeen types, and `Analyze` judges the graph those components form. `Catalog` lists the registered
factories with their default ports, `Mermaid` draws the graph as a diagram, and `FlowPaths` lists what each input
of the graph reaches. A product runs it in CI and checks that no error finding is reported, and the component manager
in `service` runs the same judgment at boot (ADR-100). Ported from SemStreams by change `port-composition` (epic #9).

## Requirements

### Requirement: Validation is a pure function with a closed vocabulary

`composition.Validate(catalog, cfg)` SHALL be a deterministic function of a `*component.Registry` and a `*config.Config`
that performs no I/O, opens no connection and constructs no component; it SHALL return an error only for a nil
argument, and every judgment SHALL be a finding.

#### Scenario: Findings, not error returns

- **WHEN** a configuration names an unknown factory, a required stream input with no publisher, an interface
  mismatch, a JetStream input fed only by core NATS, or two writers to one KV bucket
- **THEN** each is reported with its type and severity, other components are still analyzed, and `Validate` returns
  no error (`TestValidateReportsUnknownComponent`, `TestValidateReportsRequiredStreamInputWithoutPublisher`,
  `TestValidateReportsInterfaceMismatch`, `TestValidateReportsStreamRequirement`,
  `TestValidateReportsConnectionPatternConflict`)

### Requirement: Validation reads no host files and no clock

`composition.Validate` SHALL judge the configuration document with `config.Config.ValidateDocument`, so its result does
not depend on files on the host and it writes nothing to standard error. It reads nothing from outside its
arguments.

#### Scenario: Files on the host do not change the result

- **WHEN** a configuration names a client CA file, and validation runs with the file absent and again with it present,
  and once more with `insecure_skip_verify` set
- **THEN** the first two results marshal to byte-equal JSON and nothing is written to standard error
  (`TestValidateReadsNoTLSFile`)

### Requirement: Analyze judges the graph and the result has a fixed shape

`composition.Analyze(declarations, streams)` SHALL be the graph-level half of the same function, over declarations and
the configuration's explicit `streams`. The result SHALL carry `status` (`errors` when any error finding exists, else
`warnings` when any warning exists, else `valid`), `errors`, `warnings` and `graph`, with every array non-nil. Each
finding SHALL carry `type`, `severity`, a non-empty `component`, an optional `port`, a non-empty `message` and a non-nil
`suggestions`.

#### Scenario: Status follows the worst finding

- **WHEN** a result holds an error finding, or only warning findings, or no findings
- **THEN** its `status` is `errors`, `warnings` or `valid` respectively, and `errors`, `warnings` and `graph` are
  non-nil arrays

### Requirement: Finding types are a closed list

`type` SHALL be one of the exported constants `config_invalid`, `unknown_component`, `component_type_mismatch`,
`component_config_invalid`, `port_declaration_error`, `exclusive_resource_conflict`, `connection_pattern_error`,
`stream_requirement`, `disconnected_node`, `orphaned_port`, `interface_mismatch`, `missing_interface`,
`empty_composition`, `reserved_subject_capture`, `malformed_subject`, `request_subject_conflict` and
`missing_responder`.

#### Scenario: The vocabulary is closed

- **WHEN** compositions exhibiting each condition are validated
- **THEN** every emitted `type` is one of the seventeen constants and each constant is emitted by at least one case
  (`TestValidateFindingsVocabularyIsClosed`)

### Requirement: Finding severity is fixed per type

Severity SHALL be warning for `disconnected_node`, `missing_interface`, `empty_composition`, `missing_responder` and for
every `orphaned_port` except a required stream input with no publisher. Severity SHALL be error for every other type.

#### Scenario: Warning and error types

- **WHEN** a `disconnected_node`, a `missing_interface`, an `empty_composition`, a `missing_responder`, an
  `orphaned_port` that is not a required stream input without a publisher, a required stream input with no publisher,
  and a `stream_requirement` are each reported
- **THEN** the first five are warnings and the last two are errors

### Requirement: Exclusive resource claims yield conflict findings

Two enabled components whose exclusive claims clash SHALL yield one `exclusive_resource_conflict` error, on the
component later in instance-name order. Its message SHALL be the error text `component.Declaration.ConflictWith`
returns. A component whose own claims clash SHALL yield `port_declaration_error`.

#### Scenario: Offline clash judgment matches admission

- **WHEN** two components declare one of these pairs: `http:0.0.0.0:8080` and `websocket:0.0.0.0:8080`; `0.0.0.0`
  and `::` on one port; `UDP` and `udp` on one port; a wildcard and `127.0.0.1` on one port
- **THEN** `Validate` reports one `exclusive_resource_conflict` whose message equals the literal expected text, and
  the error `Registry.CreateComponent` refuses the same pair with contains that text
- **AND** two claims on different transports are reported by neither (`TestValidateExclusiveClashMatchesAdmission`)

#### Scenario: A component clashing with itself

- **WHEN** one component declares `tcp:0.0.0.0:8080` on an input and an output
- **THEN** the result carries one `port_declaration_error` for that component and no `exclusive_resource_conflict`
  (`TestValidateSelfClashIsPortDeclarationError`)

### Requirement: Stream and external inputs are judged against explicit streams

A JetStream input SHALL NOT be a `stream_requirement` finding when an explicit stream that it binds to by name has
subjects that cover each of the input's subjects. An input declared `external` SHALL raise no `orphaned_port` finding
for a missing publisher. A `kv-write` output SHALL raise no `orphaned_port` finding when no component watches or reads
its bucket, because a bucket can be read through requests that no port declares as a read of it.

#### Scenario: Explicit streams and external inputs

- **WHEN** a JetStream input's named explicit stream covers its subjects, or another-named or merely overlapping
  stream is declared, or a required input is marked `external`
- **THEN** only the covering stream of the bound name suppresses `stream_requirement`, and the marked input raises no
  `orphaned_port` (`TestValidateStreamRequirementSatisfiedByExplicitStream`,
  `TestValidateStreamRequirementNeedsTheNamedStream`, `TestValidateStreamRequirementNeedsCoverNotOverlap`,
  `TestValidateSuppressesOrphanOnlyForExternallyFedInput`, `TestValidateImportLaneIsExternallyFedWithoutASecondKnob`)

#### Scenario: A bucket nothing watches or reads

- **WHEN** a component declares a `kv-write` output and no component declares a watch or a read of that bucket
- **THEN** that output raises no finding
- **AND** a second `kv-write` output to the same bucket is still a `connection_pattern_error`
- **AND** a `kv-watch` or `kv-read` input on a bucket no component writes is still an `orphaned_port` warning
  (`TestOwnedBucketWriters`, `TestUnreadBucketOutput`)

### Requirement: Ports are judged in their own lane

A port's interface contract and its connected state SHALL be judged in its own lane (input or output), so a port in one
lane never stands in for a same-named port in the other.

#### Scenario: A same-named output does not hide an input

- **WHEN** a source output providing `a.v1` feeds a processor input `data` requiring `b.v1`, and the processor's output
  is also named `data` and provides `a.v1`
- **THEN** the result carries one `interface_mismatch`, as it does when that output is renamed `out`
  (`TestValidateKeepsSameNamedLanesApart`)
- **AND** a required stream input `data` with no publisher is an `orphaned_port` error even when the same component's
  output `data` is connected (`TestValidateReportsOrphanBesideSameNamedOutput`)

### Requirement: Validation output order is stable

Components SHALL be visited in instance-name order and edges emitted in a stable order, so equal inputs marshal to
byte-equal JSON.

#### Scenario: Validation is deterministic

- **WHEN** validation runs repeatedly on the same catalog and configuration, including one with several invalid
  component entries
- **THEN** the results marshal to byte-equal JSON, and the `config_invalid` message names the first invalid entry in
  instance-name order (`TestValidateIsDeterministic`, `TestValidateConfigInvalidIsDeterministic`)

### Requirement: The catalog and the projection are read-only views

`composition.Catalog(registry)` SHALL list every registered factory sorted by ID. Each entry SHALL carry its metadata,
its schema, and either the ports its declarer resolves for the empty configuration `{}` or `ports_require_config`
with the declarer's error text. `composition.Mermaid(graph)` SHALL render the projection as a `flowchart LR` with
nodes and edges in a stable order. Neither SHALL store anything.

#### Scenario: Default ports or the reason they need configuration

- **WHEN** one factory declares ports for `{}` and another refuses `{}`
- **THEN** the first entry carries `default_ports` and the second `ports_require_config` with the refusal text
  (`TestCatalogCarriesDefaultPortsOrRequiresConfig`)

#### Scenario: The diagram is stable

- **WHEN** the same projection is rendered twice, with nodes and edges supplied in different orders
- **THEN** the two renderings are equal (`TestMermaidIsDeterministic`)

### Requirement: The example configuration carries no error finding

`config/example_config.json` SHALL validate with no error finding against a registry holding the factories it names,
and a unit test SHALL assert it.

#### Scenario: The example validates clean

- **WHEN** the example configuration is loaded and validated against a registry built by those factories' `Register`
  functions
- **THEN** the result has no error finding (`TestValidateExampleConfigHasNoErrorFindings`)

### Requirement: One subject grammar decides validity, cover and overlap

`internal/flowgraph` SHALL own one subject grammar, and `ValidSubject`, `SubjectCovers` and `SubjectsOverlap` SHALL all
read it: a subject is one or more `.`-separated tokens, none empty; `*` and `>` appear only as a whole token and `>`
only last; and no token holds a space, tab, line feed, carriage return or form feed. The grammar is stricter than NATS
on a wildcard inside a token and on form feed.

#### Scenario: ValidSubject accepts exactly the grammar

- **WHEN** `ValidSubject` is asked of the valid and malformed subjects in the tests, and of generated strings
- **THEN** it accepts exactly the subjects the grammar admits, and a subject covers itself exactly when it is valid
- **AND** the tests that verify this are `TestValidSubject` and `FuzzValidSubject`

### Requirement: A subject that fails the grammar matches nothing

A subject that fails the grammar SHALL be invalid, SHALL cover nothing, SHALL be covered by nothing and SHALL overlap
nothing, so a stream filter holding whitespace is not treated as covering a subject or as capturing a reserved one.

#### Scenario: Whitespace in a token

- **WHEN** `SubjectCovers("a.>", "a.foo bar")` and `SubjectsOverlap("a.>", "a.foo bar")` are asked, with each of the
  five whitespace characters
- **THEN** both return false
- **AND** the test that verifies this is `TestSubjectHelpersRefuseWhitespace`

### Requirement: The grammar has one copy

The message logger's `Start` SHALL read `ValidSubject`; the grammar SHALL have no second copy.

#### Scenario: The message logger reads the shared check

- **WHEN** the message logger's `Start` is given a subject
- **THEN** it judges the subject with `flowgraph.ValidSubject`

### Requirement: A malformed port or stream subject is an error finding

`composition.Analyze` SHALL check, with `flowgraph.ValidSubject`, every subject of every NATS, NATS-request and
JetStream port of every declaration, in the input and the output lane, and every subject of every explicit stream in
`streams`. Each subject that fails SHALL yield one `malformed_subject` error.

#### Scenario: The probe's subjects at every site

- **WHEN** each of `a.foo bar`, `a.foo` + form feed + `bar`, `a.>.b`, `a*`, `a.b*.c`, `a..b`, and a subject holding a
  tab, a line feed or a carriage return is declared on a NATS input, a NATS output, a NATS-request input, a
  NATS-request output, a JetStream input's and a JetStream output's second subject, and an explicit stream's second
  subject; and an empty subject on the explicit stream
- **THEN** each yields exactly one `malformed_subject` error naming the component, port, lane, field and subject, or
  the stream key, index and subject
- **AND** `a.>`, `a.*.c`, `>` and `$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES.>` at the same sites yield none
- **AND** the test that verifies this is `TestAnalyzeReportsMalformedSubject`

### Requirement: A malformed subject finding names its site

A port's finding SHALL carry the component's instance name and the port's name. Its message SHALL name the lane, the
field (`subject`, or `subjects[i]` for a JetStream port) and the subject.

#### Scenario: A port finding

- **WHEN** a NATS output's `subject` and a JetStream input's second subject are malformed
- **THEN** each finding carries the component's instance name and the port's name, and its message names the lane,
  the field (`subject` or `subjects[1]`) and the subject

### Requirement: A malformed explicit stream subject finding names the stream

An explicit stream's finding SHALL carry the component `config` and no port. Its message SHALL name the stream key, the
field `subjects[i]` and the subject. A stream derived from a JetStream output SHALL NOT be reported again under its
stream name.

#### Scenario: A stream finding

- **WHEN** an explicit stream's second subject is malformed
- **THEN** the finding carries the component `config` and no port, and its message names the stream key,
  `subjects[1]` and the subject

### Requirement: The malformed subject check runs before early returns

The check SHALL run before `Analyze` returns early, so it is reported when no component is enabled and when the flow
graph cannot be built.

#### Scenario: Reported when analysis stops early

- **WHEN** an explicit stream holds `a..b` and no component is enabled, and again beside two writers to one KV bucket
- **THEN** the result carries the `malformed_subject` error beside `empty_composition` or `connection_pattern_error`
- **AND** the test that verifies this is `TestAnalyzeReportsMalformedSubjectBeforeEarlyReturns`

### Requirement: A malformed subject is not a reserved capture

A subject that fails the grammar overlaps nothing ("One subject grammar decides validity, cover and overlap"), so it
SHALL yield no `reserved_subject_capture`.

#### Scenario: A malformed filter is not a reserved capture

- **WHEN** an explicit stream holds `graph.mutation.>.x`
- **THEN** the result carries one `malformed_subject` and no `reserved_subject_capture`
- **AND** the test that verifies this is `TestAnalyzeMalformedFilterIsNotAReservedCapture`

### Requirement: A wildcard mixed with text is malformed

The grammar is stricter than NATS: a token that mixes a wildcard with other text, such as `a*`, is a NATS literal and
SHALL be a `malformed_subject` here.

#### Scenario: A wildcard inside a token

- **WHEN** a port subject is `a*`
- **THEN** the result carries one `malformed_subject` error (`TestAnalyzeReportsMalformedSubject`)

Not covered by a test in this change: boot refusal on `malformed_subject` in particular. It follows from the error
severity and the component manager's refusal on any error finding (`TestComponentManagerRefusesBootOnErrorFinding`).

### Requirement: FlowPaths answers reachability from each origin

`composition.FlowPaths(graph)` SHALL return a non-nil map with one key per origin: a node of type `input`, or a node
with an input port of pattern `network` or `http-client`. Each value SHALL be the origin followed by every node
reachable from it along the graph's edges, each node once, in depth-first order over the edges in the order the graph
holds them. It SHALL store nothing and read nothing but its argument.

#### Scenario: Each origin rule alone makes an origin

- **WHEN** a graph holds a node of type `input`, a processor with a `network` input, a processor with an
  `http-client` input, and a processor with only NATS inputs
- **THEN** the first three are keys and the fourth is not
- **AND** the test that verifies this is `TestFlowPathsKeysEachOrigin`

#### Scenario: Depth-first in edge order

- **WHEN** an origin's edges branch to two nodes and the first branch continues further
- **THEN** its value lists the origin, the whole first branch, then the second branch
- **AND** the test that verifies this is `TestFlowPathsWalksDepthFirstInEdgeOrder`

#### Scenario: A cycle

- **WHEN** an edge leads back to the origin
- **THEN** the walk ends and each node appears once
- **AND** the test that verifies this is `TestFlowPathsVisitsEachNodeOnce`

#### Scenario: An empty graph

- **WHEN** the graph has no nodes
- **THEN** the answer is a non-nil, empty map
- **AND** the test that verifies this is `TestFlowPathsOverAnEmptyGraph`

### Requirement: A second responder on a declared verb is an error finding

A NATS-request input port whose subject overlaps a subject in `graph.QueryVerbs()` SHALL yield one
`request_subject_conflict` error when its component's factory identity is not that verb's responder, or, when two
instances of the responder declare it, on the instance later in instance-name order. The finding SHALL name the verb's
subject. A port overlapping no table subject SHALL yield none. The check reads declared ports only: a component that
subscribes without declaring a port is not seen.

#### Scenario: A consumer claims a framework verb

- **WHEN** a component of another factory declares a NATS-request input on `graph.query.entity` or `graph.query.*`
- **THEN** the result carries one `request_subject_conflict` naming `graph.query.entity`
  (`TestAnalyzeReportsSecondResponder`)

#### Scenario: A consumer verb beside the family

- **WHEN** graph-query declares `graph.query.*` and another component declares `graph.query.sources`
- **THEN** the result carries no `request_subject_conflict` (`TestAnalyzeReportsSecondResponder`)

#### Scenario: Boot refuses

- **WHEN** the component manager boots a composition with this finding
- **THEN** boot fails naming the subject (`TestBootRefusesSecondResponder`)

### Requirement: A product binary can serve the composition verbs

`composition/cli` SHALL export `Main`, which a product binary calls from its own `main` with its own
`*component.Registry` to serve `catalog`, `validate <config-path>` and `graph <config-path> [--mermaid]`, and `IsVerb`,
which reports whether a word names one of the three. Neither SHALL open a connection. `catalog` prints the catalog,
`validate` the validation result, and `graph` the projection as JSON or Mermaid.

#### Scenario: validate prints the findings

- **GIVEN** a configuration naming a factory the registry does not hold
- **WHEN** `validate <path>` runs through `Main`
- **THEN** the printed result carries an `unknown_component` error on that instance and the exit code is 1
- **AND** a configuration with only warnings exits 0 and prints the warnings
- **AND** the test that verifies this is `TestCLIValidateExitsNonZeroOnErrorFindings`

#### Scenario: catalog lists every registered factory

- **WHEN** `catalog` runs against a registry holding a known set of factories
- **THEN** one entry is printed for each, carrying its schema and either default ports or `ports_require_config`
- **AND** the test that verifies this is `TestCLICatalogPrintsEveryRegisteredFactory`

#### Scenario: graph renders every derived edge

- **GIVEN** a configuration whose validation derives at least two edges
- **WHEN** `graph <path> --mermaid` runs, then `graph <path>`
- **THEN** the Mermaid output has one arrow per derived edge and names every node, and the JSON has the derived nodes
  and edges
- **AND** the test that verifies this is `TestCLIGraphMermaidRendersEveryEdge`

#### Scenario: only the three verbs are verbs

- **WHEN** `IsVerb` is asked about `catalog`, `validate`, `graph`, `Catalog`, `--validate` and the empty word
- **THEN** it answers true for the first three only
- **AND** the test that verifies this is `TestIsVerb`

### Requirement: The composition verbs exit 0, 1 or 2

`Main` SHALL return 1 only from `validate` when the result has an error finding. It SHALL return 2, with a message on
stderr, for no verb, an unknown verb, a missing or extra path, a word `graph` does not know, a file that does not load,
a nil registry, or a failed write to stdout. Otherwise it SHALL return 0: `graph` whatever the findings, and `catalog`
whatever words follow it.

#### Scenario: usage and load failures exit 2

- **WHEN** `Main` runs with no verb, an unknown verb, `validate` with no path or two paths, a missing or malformed
  file, `graph` with an unknown word, a nil registry, or a stdout that refuses writes
- **THEN** it exits 2 and writes nothing to stdout except where the write itself failed
- **AND** `graph` on a configuration with an error finding exits 0, and `catalog` with a word after it exits 0
- **AND** the test that verifies this is `TestCLIExitCodes`

### Requirement: Configured analysis adds the findings that need a setting

`composition.AnalyzeConfigured(declarations, streams, components)` SHALL return `Analyze`'s result for the declarations
and streams, with the `missing_responder` findings added and the status and order derived from all of them. `Validate` SHALL
report its result. `Analyze` SHALL report no `missing_responder`, having no settings to read.

#### Scenario: Boot and offline agree

- **WHEN** one configuration with a missing responder is judged by `Validate` and boots a component manager
- **THEN** both report the same warnings, and construction succeeds (`TestBootWarnsOfMissingResponder`)

#### Scenario: The graph cannot be built

- **WHEN** a composition with a missing responder also has two writers to one KV bucket
- **THEN** the result carries the `missing_responder` beside the `connection_pattern_error`, and its status is `errors`
  (`TestAnalyzeConfiguredWhenTheGraphCannotBeBuilt`)

### Requirement: A graph-query key with no responder is a warning finding

For each declared graph-query instance, configured analysis SHALL yield one `missing_responder` warning, on that
instance, for each of `embedding_enabled`, `spatial_enabled` and `temporal_enabled` that is true in that instance's
configuration while no declaration has the factory that answers it: graph-embedding, graph-index-spatial and
graph-index-temporal. The message SHALL name the instance, the key and the factory. A key that is absent or null SHALL
read false.

#### Scenario: Each key with and without its component

- **WHEN** graph-query is composed with each combination of the three keys, beside each combination of the three
  components
- **THEN** there is one `missing_responder` for each key that is true while its component is absent, naming that key and
  that factory, and none otherwise (`TestValidateReportsMissingResponder`)

#### Scenario: Keys left out or null

- **WHEN** the three keys are absent, or null, and none of the three components is configured
- **THEN** the result carries no `missing_responder` (`TestValidateMissingResponderEdges`)

#### Scenario: A disabled or refused responder

- **WHEN** `spatial_enabled` is true and the graph-index-spatial entry has `enabled` false, or a configuration its
  factory refuses
- **THEN** the result carries one `missing_responder` naming `spatial_enabled` (`TestValidateMissingResponderEdges`)

#### Scenario: A renamed responder

- **WHEN** `spatial_enabled` is true and graph-index-spatial runs under the instance name `places`
- **THEN** the result carries no `missing_responder` (`TestValidateMissingResponderEdges`)

#### Scenario: Every enable key graph-query has

- **WHEN** each key of graph-query's registered schema that ends in `_enabled` is set true alone, with no responder
- **THEN** the result carries one `missing_responder` naming that key (`TestEveryGraphQueryEnableKeyIsChecked`)

### Requirement: The offline verbs accept NATS authentication settings

`validate` and `graph` SHALL load a file that sets NATS authentication settings, without opening the files they name or
a connection. When the load returns any client option they SHALL print one line on stderr saying to pass the options to
`natsclient.NewClient`. The exit code and standard output SHALL be the same as without the settings.

#### Scenario: A file with a token file

- **WHEN** `validate <path>` runs on a valid file whose `nats.token_file` names a file that does not exist
- **THEN** it exits 0, and stderr holds the one reminder

#### Scenario: A file without the settings

- **WHEN** `validate <path>` runs on a valid file that sets none of them
- **THEN** stderr holds no reminder
