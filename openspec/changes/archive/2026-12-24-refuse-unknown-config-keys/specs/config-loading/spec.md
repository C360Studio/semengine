# Delta: config-loading

## ADDED Requirements

### Requirement: An undeclared key is refused

`LoadFile` and `LoadFromBytes` SHALL refuse a document that holds, at the top level or inside `platform`, `nats` or
`nats.jetstream`, a key `Config` does not declare there, whatever its value. When one object repeats a key, only its last
value is checked. One error SHALL name every such key by its dotted path. When the document also sets a removed or
unapplied key, or a key in another letter case, that key's own refusal SHALL be returned instead.

#### Scenario: A misspelt section

- **WHEN** `LoadFile` reads `{"platform":{"org":"acme","id":"p1"},"stream":{}}`
- **THEN** it returns an error naming `stream` and no `Config`
- **AND** the test that verifies this is `TestLoad_RefusesUndeclaredKeys`

#### Scenario: Several undeclared keys

- **WHEN** `LoadFromBytes` reads a document that sets `tier`, `platform.zone`, `nats.extra` and `nats.jetstream.extra`
- **THEN** it returns one error naming all four paths
- **AND** the test that verifies this is `TestLoad_RefusesUndeclaredKeys`

#### Scenario: The offline check refuses the same file

- **WHEN** `cli.Main` runs `validate` on a file that sets top-level `tier`
- **THEN** it writes the loader's error to standard error, writes nothing to standard output and returns `ExitUsage`
- **AND** the test that verifies this is `TestCLIExitCodes`

#### Scenario: A repeated section

- **WHEN** `LoadFromBytes` reads a document that sets `nats` twice and only the first value sets `extra`
- **THEN** it loads with the second value
- **AND** the test that verifies this is `TestLoad_ChecksTheLastOfARepeatedKey`

### Requirement: The refusal lists the declared names

The error for an undeclared key SHALL list the names declared at each level that holds one. For the top level it SHALL
say to correct the name and that only a product's own data goes under `product`.

#### Scenario: The right name is in the error

- **WHEN** `LoadFromBytes` reads a document that sets top-level `stream`
- **THEN** the error lists `streams` among the names declared at the top level
- **AND** the test that verifies this is `TestLoad_RefusesUndeclaredKeys`

### Requirement: A product's own data goes under product

`LoadFile` and `LoadFromBytes` SHALL accept any JSON value under the top-level key `product`, within the document's
size and nesting limits, and return it as `Config.Product`, equal as JSON to the value in the document, except that
`null` SHALL mean the key is absent and leave `Config.Product` empty. SemEngine SHALL NOT check the keys inside it, and
the configuration manager SHALL NOT write it to the configuration bucket.

#### Scenario: A product reads its own value

- **WHEN** `LoadFromBytes` reads a document with `"product": {"tier": "edge"}`
- **THEN** decoding the returned `Config.Product` gives an object whose `tier` is `edge`
- **AND** the test that verifies this is `TestLoad_CarriesProductData`

#### Scenario: A null product

- **WHEN** `LoadFromBytes` reads a document with `"product": null`
- **THEN** it returns no error and `Config.Product` is empty, as when the key is absent
- **AND** the test that verifies this is `TestLoad_CarriesProductData`

#### Scenario: Data nested past the document's limit

- **WHEN** `LoadFromBytes` reads a document whose `product` value takes it past 100 levels of nesting
- **THEN** it returns an error and no `Config`
- **AND** the test that verifies this is `TestLoad_ProductCountsTowardNesting`

## REMOVED Requirements

### Requirement: An unknown key stays accepted

**Reason**: a misspelt section was dropped without a word.

**Migration**: correct the key, delete it, or move a product's own data under `product`.
