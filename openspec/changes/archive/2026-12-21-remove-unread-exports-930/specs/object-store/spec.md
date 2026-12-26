# object-store

## REMOVED Requirements

### Requirement: StoreContent references the raw body

**Reason**: `message.BinaryStorable` is removed, so the two binary-field scenarios no longer apply; the requirement
returns under a new name without them, because a modified requirement cannot drop a scenario.

**Migration**: none; no production type implemented `message.BinaryStorable`.

## ADDED Requirements

### Requirement: StoreContent stores only the raw body

`Store.StoreContent` SHALL refuse, before writing, an invalid entity ID or any non-empty field or role other than
the `body` role. Otherwise it SHALL write the body as raw bytes (empty when there is none) under a key with a
per-call nonce, and SHALL return a reference with the Store's instance name, that key, `text/plain; charset=utf-8`
and the body's size. Opening the reference SHALL return the body.

#### Scenario: An invalid entity ID

- **WHEN** `StoreContent` is called with a payload whose entity ID is not six parts
- **THEN** it returns an invalid-input error and the bucket holds no new object
- **AND** the test that verifies this is `TestStoreContentRefusesInvalidEntityIDBeforeWriting`

#### Scenario: The reference opens to the body

- **WHEN** `StoreContent` stores a payload with only a body, and the returned reference is resolved through a store
  registry and opened
- **THEN** `Open` returns exactly the body bytes, and the reference's size is the body's length
- **AND** the test that verifies this is `TestStoreContentReferenceOpensToBody`

#### Scenario: A body with a description

- **WHEN** `StoreContent` is called with a payload whose content is a body and a non-empty description
- **THEN** it returns an invalid-input error naming `description`, and the bucket holds no new object
- **AND** the test that verifies this is `TestStoreContentRefusesExtras`

#### Scenario: A description without a body

- **WHEN** `StoreContent` is called with a payload whose only content is a non-empty description
- **THEN** it returns an invalid-input error naming `description`, and the bucket holds no new object
- **AND** the test that verifies this is `TestStoreContentRefusesExtras`

#### Scenario: A non-body role names the body's field

- **WHEN** `StoreContent` is called with a payload whose `body` and `abstract` roles both name one non-empty field
- **THEN** it returns an invalid-input error naming the `abstract` role and that field, and nothing is written
- **AND** the test that verifies this is `TestStoreContentRefusesNonBodyRoleAliasedToBody`

#### Scenario: A payload with no content

- **WHEN** `StoreContent` stores a payload with no body and no other content
- **THEN** it returns a reference whose object is empty
- **AND** the test that verifies this is `TestStoreContentWithNoContentStoresEmptyObject`

#### Scenario: Many calls for one entity

- **WHEN** keys are generated for 10,000 calls with one entity ID and field name
- **THEN** no two keys are equal
- **AND** the test that verifies this is `TestStoreContentKeysAreUniquePerCall`
