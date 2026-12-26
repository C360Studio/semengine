# What a client sees between gqlparser v2.5.64 and v2.5.67

From the release notes of v2.5.65, v2.5.66 and v2.5.67 and the source difference between the two versions. 47 requests
were sent to `execute` with each version and the answers compared; the probe is not committed. graph-gateway's schema has
arguments of type `String`, `Int` and `[String]` only, and the built-in directives `@skip` and `@include`. It has no
enum, input object, interface, union, default value or `@deprecated`.

The package's tests pass on v2.5.67 with no change to the code, unit and integration, with `-race`, through
`go test -modfile` and a copy of `go.mod` outside the tree.

## Changes that reach this schema

| Change | v2.5.64 | v2.5.67 |
| --- | --- | --- |
| A number with a name after it, `maxDepth: 1maxNodes: 5` (#546) | answered | 400 |
| A block string that ends in four quotes (#549) | answered; the extra quote is part of the value | 400 |
| Indentation of a block string whose first line has text (#528) | the first line counts towards the shared indentation, so `"""a` and then two spaces and `b"""` keeps the spaces | the first line does not count, so the spaces go |
| One value for a list given as a variable, `{"predicates": "a.b.c"}` (#535) | 400 from the gateway, which did not know the type the library returned | answered |
| More than 100 field conflicts (#556) | every conflict listed | 100, then one error naming the limit |
| Text of some errors: `0xF`, an object given for a `String`, a variable's directive that uses a variable (#546, #522, #544) | 400 | 400, other text |

The rule of #556 also stops after 1,000,000 comparisons when a query has a conflict. No query of 250 tokens tried here
reached it, and such a query is refused in any case.

## Changes that do not reach it

| Change | Why not |
| --- | --- |
| Deprecated required arguments and input fields are refused (#554) | a check of the schema, not of a query, and ours has no `@deprecated`; it loads |
| `Int` literals up to 64 bits (#552) | `maxNodes: 3000000000` gives the same answer on both |
| Default values in a schema checked against their types (#537) | the schema has none |
| Enum variables matched exactly (#521), object values for enums (#522) | no enum |
| `@oneOf` input objects (#533, #545) | no input object |
| Interfaces: exact argument types, deprecation (#520, #536) | no interface |
| Subscriptions, one root field (#531, #556) | every subscription is refused on both |
| A schema definition needs a body (#555) | a query that holds one is refused on both |
| Logging of error lists, `TryArgumentMap`, formatter (#524, #525, #541, #544) | not used by the gateway, or no change in the answer |
