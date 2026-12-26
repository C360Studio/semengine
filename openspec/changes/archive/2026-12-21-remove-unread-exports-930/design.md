# Design: remove-unread-exports-930

## Context

The proposal removes exported symbols no caller reads. One removal narrows a spec guarantee:
`message.BinaryStorable` (`message/content_storable.go:110-150`, with `BinaryContent` at `:102-108`).

- Its only reader is `Store.StoreContent`'s content check (`storage/objectstore/content.go:97-103`), which refuses a
  payload with any non-empty binary field and stores the body when every binary field is empty.
- The `object-store` requirement "StoreContent references the raw body" (`openspec/specs/object-store/spec.md:107`)
  says the refusal covers "binary fields included". Two scenarios state it: "A payload with a binary field" (refused,
  nothing written) and "A body with an empty binary field" (body stored).
- Both are proved by `TestStoreContentRefusesExtras` (`storage/objectstore/store_integration_test.go:215-257`): its
  `one binary field` case and its `empty binary field beside a body is stored` subtest, through the test type `media`
  (`:204-210`), the only implementer in the tree.
- No production type implements the interface, here or in a consumer, and none did at the SemStreams pin
  (`8b99efe9`, searched for `BinaryFields` and `BinaryContent`).

## Goals / Non-Goals

- Goal: remove the interface and the check that only refuses it, and say exactly what `StoreContent` still refuses.
- Non-goal: storing binary content. No consumer asks for it, and the object store keeps one raw body per call.
- Non-goal: any change to the body, key or reference behaviour of `StoreContent`.

## Decisions

### D1. Remove the binary-field interface and its refusal (recommended)

StoreContent keeps its body and reference guarantees. Removing `BinaryStorable` removes the binary-field check and
both binary-field scenarios.

- **Option A, remove (recommended).** Cost: the interface, `BinaryContent`, the binary branch of the check, the two test
  cases and the test type `media`. Blast radius: `message`, `storage/objectstore`, the `object-store` spec, and the
  `message` and `storage/objectstore` ledger rows. Forecloses: a payload declaring binary content through this
  interface; a later need adds a binary path with its own design, as it would anyway, since today's only behaviour
  is a refusal.
- **Option B, keep both as a declared refusal.** Cost: none now. It keeps an exported interface whose one use is to
  be refused, which is the surface #930 exists to remove before beta.1.

Adopter seam: a producer never implemented the interface, so nothing changes for one. A payload's fields outside
`RawContent` were never read by `StoreContent` and still are not: binary data in them is neither stored nor refused,
the same as for any payload today that does not implement the interface.

### The narrower guarantee

After the change `StoreContent` refuses, before writing anything: an invalid entity ID; a non-empty `RawContent`
value under a field that is not the body's; and a role other than `body` naming a non-empty field. It reads only
`RawContent` and `ContentFields`. Otherwise it writes the body as raw bytes and returns a reference that opens to it.

The requirement keeps its text without "binary fields included" and keeps its other seven scenarios. OpenSpec
cannot drop a scenario from a modified requirement, so the delta removes it and adds it back as "StoreContent stores
only the raw body".

### Tests that prove it

Unchanged, and each keeps its scenario:

- `TestStoreContentRefusesInvalidEntityIDBeforeWriting` (`store_test.go:106`): an invalid entity ID.
- `TestStoreContentRefusesExtras` (`store_integration_test.go:215`), its four remaining cases: a description beside
  a body, a description without one, a title only, and a field no role names; each refused, naming the field, with
  nothing written.
- `TestStoreContentRefusesNonBodyRoleAliasedToBody` (`store_test.go:122`): a non-body role naming the body's field.
- `TestStoreContentReferenceOpensToBody` (`store_integration_test.go:259`) and
  `TestStoreContentWithNoContentStoresEmptyObject` (`:299`): the reference and its body.
- `TestStoreContentKeysAreUniquePerCall` (`store_test.go:201`): per-call keys.

Removed with the interface: the `one binary field` case, the empty-binary-field subtest and the type `media`.
No new test: what is removed is a refusal, and nothing remains that could still accept or refuse binary content.

## Risks / Trade-offs

- A consumer branch not yet on `main` could implement the interface; its build breaks at its next bump, and the
  pull request's upgrade list names the removal. Searched: consumers' `main` heads and local checkouts.

## Migration Plan

None. No stored object changes; the upgrade list in the pull request body names the removed interface and type.

## Open Questions

- D1: remove the interface and its refusal (recommended), or keep both. Needs an owner ruling, by approval.
