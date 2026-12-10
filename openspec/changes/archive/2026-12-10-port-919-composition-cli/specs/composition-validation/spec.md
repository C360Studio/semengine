# Delta: composition-validation

## ADDED Requirements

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
