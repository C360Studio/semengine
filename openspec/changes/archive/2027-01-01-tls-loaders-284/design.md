# Design: tls-loaders-284

Premises are at `1873a7ff`. The pin is SemStreams `8b99efe9`, read from its tarball. Consumers were read only through
`gh api`, at the commits named below.

## Context

- **The package.** `internal/tlsutil/tlsutil.go` exports `LoadServerTLSConfig` (`:20`) and `LoadClientTLSConfig`
  (`:60`). Both take a `pkg/security` type by value and return `(*tls.Config, error)`. They read files, start nothing
  and take no context.
- **Callers here.** Server: `metric/handler.go:151`, `service/service_manager_http.go:72`,
  `output/websocket/websocket.go:185`. Client: none on `main`; PR #1240 adds `config/nats_options.go:172`.
- **Why it is internal.** The floor port's design D5 (2026-10-05): "no consumer import; no public signature names its
  types". Both are still true. #190 (2026-10-12) then changed the test.
- **The rule.** `.agents/protocol.md:110-114`: a symbol with a production caller at the pin in a consumer adapter is
  framework API, "kept with its contract line".
- **Pin callers in adapters SemEngine did not admit.** Server: `input/websocket/websocket_input.go:821`, `:836`. Client:
  `input/websocket/websocket_input.go:1088`, `:1103`, `output/httppost/httppost.go:230`, `:307`. They call the
  `WithMTLS` and `WithACME` variants. #221 folded `WithMTLS` into the two functions above; ACME is not ported.
- **The contract has a hole.** `component.Dependencies.Security` gives products both TLS blocks. The `security-config`
  spec ends "Settings no SemEngine code applies yet are refused" with "a product that reads it builds its own TLS
  configuration". The change replaces that sentence with a requirement for each loader.
- **The owner's words.** #274 comment 6223764193 kept the loaders internal in PR #279 and asked for this issue.
  Milestone 27's description lists "the TLS loaders" in the minimal security placed inside v0.1.0.

Consumers that `docs/inventory-scope.md` allows, by GitHub code search for `tlsutil`, `"crypto/tls"`, `pkg/security`,
`deps.Security` and `Dependencies.Security`, which covers default branches only:

| Consumer | Commit | Found |
| --- | --- | --- |
| semsource | `af7884ee` | no Go file matches |
| semconnect | `d0d06e00` | one test file; `gateway/cs-api/component.go:417-443` binds its own listener and serves plain HTTP |
| semteams | `3102e441` | no Go file matches |
| semboids | `b152b66d` | no Go file matches |
| semmachina | `4812ac1d` | no Go file matches |
| semvocab | `3faba58b` | no Go file matches |
| semsparql | `e7f827c4` | `cmd/semsparql/main.go:209`, `buildTLSConfig`: key pair, TLS 1.2 floor, client CA, client certificate required |
| bbops | `3fda7d81` | `internal/host`: one test file. `internal/tak` matches `crypto/tls`; it is outside the allowed scope and was not opened |

No consumer issue asks for a loader (`gh issue list --state all --search 'TLS in:title,body'` in seven of the eight;
semvocab's issues were not searched). bbops #65 mentions TLS to NATS, which is #1240's.

## Goals / Non-Goals

**Goals:** a product can apply the security configuration it is given by the rules SemEngine's own servers use; each
exported name has a contract line and a product test.
**Non-Goals:** authentication or authorization on the engine's servers (#84); ACME; any change to what the loaders accept
or refuse; changes in a consumer's repository.

## Decisions

**D1. Make the loaders public.**

- *Recommended: public.* It follows the rule, closes the hole in the contract, and matches the milestone. Cost: two
  names to keep. Both signatures are small: a `pkg/security` value in, a standard library value out. ACME does not
  force a change to them: at the pin it was a pair of separate functions that take a context and return a cleanup.
- *Leave internal.* No consumer calls them, and exporting later breaks nobody, so waiting is cheap for SemEngine. It
  forecloses nothing. It costs an exception to #190 recorded on the ledger row, and a product that needs TLS first
  writes the client-certificate rule itself. If this is chosen, the change is that ledger sentence and nothing else.

**D2. Both functions.**

- *Recommended.* Each has its own pin callers, and `Dependencies.Security` carries both blocks.
- *Server only.* The only copy found in a consumer is the server half. The client one would need to stay in an internal
  package, which splits the shared code (`checkManualMode`, `parseTLSVersion`, `appendCAFiles`).

**D3. Move the package to `pkg/tlsutil`.**

- *Recommended.* It is the pin's path. Four imports change, one of them #1240's. No exported name is added anywhere else.
- *Fold into `pkg/security`.* One import fewer for a product, but that package has no imports and does no I/O (ledger row
  `pkg/security`), and `component` imports it.
- *A public package that calls the internal one.* Nothing moves, but one fact has two spellings.

**D4. Keep the behaviour, `nil, nil` for disabled server TLS included.**

- *Recommended.* It is the pin's behaviour. The main listener and the websocket output pass the block unchecked and
  serve plain HTTP on nil; the metrics server calls only when TLS is on. The doc comment and the spec say what nil means.
- *An error for disabled TLS.* Every caller would need to recognise it, and two of the three here would change.

Adopter seam: a developer who does nothing is unaffected. One who reads `deps.Security` finds the package named in
`component.Dependencies`' contract (the `security-config` spec) and in `pkg/security/doc.go`. The one thing to
know is that a nil server configuration means plain HTTP.

Who should adopt it: SemEngine's own callers already do. SemSparql's `buildTLSConfig` and SemConnect's cs-api listener
could; that is for those repositories.

**#84 stays open.** The loaders return a value and never touch a SemEngine server. `AllowedClientCNs` is already in the
configuration contract and is unchanged.

## Risks / Trade-offs

- **A name nobody uses.** The guard is the contract line and the product test, as #190 says.
- **`insecure_skip_verify` is honoured by the client loader**, as it is today. `pkg/security/doc.go` marks it for
  development and test only.
- **Tests.** The existing tests move with the package. A product test is added from outside the package. Named examples
  are enough: no setting depends on history, and `min_version` is a closed set with its refusals tested
  (`minversion_test.go`). No fuzz target is added: PEM and certificate parsing is the standard library's.
- **Stale paths.** The pin-diff tests and the `harness-boundaries` scenario use `pkg/tlsutil` as an example of a moved
  package, with made-up ledger rows. They test the rewriting, not this package, and stay as they are.

## Migration Plan

**#1240 must merge first.** It imports `internal/tlsutil` from a new file, so either order without an update breaks the
build of the second. This branch merges `main` after it lands and changes that import too. Implementation starts then.
The other two open pull requests, #1241 and #1242, can merge before or after: they edit none of the package's files.
All three edit `docs/admission-ledger.yaml`, and #1242 edits `output/websocket/websocket.go` and its README; whichever
lands second merges `main` and re-runs `task ledger:check`.

Products need no migration. The release note names the new package.

## Open Questions

None beyond the decisions above, each with its recommended option.
