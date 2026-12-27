# Proposal: refuse-non-string-arguments

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:a4507643629c

Track: `quick`: one Requirement of `graph-gateway` changes, none is added. Closes #1196. Milestone `v0.1.0-beta.1`. No
gate file changes. **Breaking.** Merges before #1190 (Go 1.27) and does not depend on `encoding/json` error texts.

## Why

A client that sends a JSON number for a `String` argument gets a wrong answer and no error. graph-gateway accepts the
number and then drops the argument:

- `entitiesByPredicate` with the variable `value` set to `85` answers every entity that has the predicate, unfiltered.
- `entitiesByPrefix` with a number for `prefix` answers every entity. A number for `cursor` starts again at page one.

This is easy to run into: the gateway returns a stored number as a JSON number, so a user interface that sends it back
as the next filter gets the whole list. The spec already says that a variable of the wrong type is refused.

The owner decided on #1196 on 2026-12-27: refuse it with HTTP 400, naming the argument.

## What changes

- A number sent for any `String` argument of a field the query includes answers HTTP 400 with one error that names the
  argument, no `data`, and no request to the graph. The arguments are `id`, `prefix`, `cursor`, `predicate`, `value`,
  `startEntity` and `direction`.
- A number in `predicates` is refused today, but the error says the item is null. It now says the item is not a String.

`null` for an optional argument (`cursor`, `value`, `predicates`) means "not given", as today. semmachina sends
`cursor: null` for its first page. A `null` item inside `predicates` stays refused, as today.

## Who breaks

A client that sends a number in `variables` for one of these arguments. Send it as a string: `"85"`, not `85`. The
filter still finds stored numbers, because graph-index compares them as text.

- `value`, `prefix`, `cursor`, `predicate`: some of these requests were answered 200 with a wrong list or first page.
- `id`, `startEntity`, `direction`: the graph refused these with HTTP 200 and an error; the status becomes 400.

None is known. The clients in semsource, semconnect, semteams and semmachina, and bbops' two (read for the issue), send
strings.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **`null` for a required argument is refused too (recommended).** The schema declares `prefix: String!`, and `null` is
  already refused there, except in one form: a variable with a default value, `query($p: String = "a")`, sent as `null`.
  Today that form answers every entity, the same fault as a number. The other option is to keep that answer.

- **Two limits are written down, not changed (recommended).** A field that `@skip` or `@include` leaves out is not asked
  of the graph, so a number for its argument is not refused, and the rest of the answer is right. A boolean, or `null`
  for a `String!` variable, is refused with HTTP 400 as today, by an error that names the variable, not the argument.

## Impact

Code: `resolve.go` in `gateway/graph-gateway`, and tests. Docs: the package's `README.md` and `MIGRATION.md`.
