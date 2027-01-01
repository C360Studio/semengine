# Design: nats-auth-933

Premises are at `1873a7ff`, nats.go v1.56.0, nats-server v2.15.4. "Probe" is a run against an embedded server, posted on
[PR #1240](https://github.com/C360Studio/semengine/pull/1240).

## Context

- `WithCredentials` (`natsclient/options.go:70`) is the only login option. `buildConnectionOptions` applies it when both
  values are set (`client.go:479`). `NewClient` applies the options and returns an invalid-class error
  (`client.go:327-331`).
- **No production code here calls `NewClient`; a product's `main` does** (`docs/boot.md`, step 2). semteams
  (`cmd/semteams/main.go:842` at `3102e441`) and semboids (`cmd/semboids/main.go:337` at `b152b66d`) pass the joined
  `cfg.NATS.URLs` and no login option. semsource and bbops pass no login option either.
- The loader refuses `nats.username`, `password`, `token`, `tls` and two reconnect keys (`config/config.go:733`), and
  three variables (`:608`). Any other unknown `nats` key is refused too (`:774`). `NATSConfig` has `urls` and
  `jetstream` only (`:170`).
- The Manager stores the `nats` section without `urls` (`config/manager.go:1229-1230`) and keeps its own when it reads
  one back (`:932-937`). A stored `nats.token` fails `Start` (`TestStoredNATSTokenFailsStart`).
- `composition/cli` loads the file it checks with `config.NewLoader()` (`composition/cli/main.go:114`).
- `internal/tlsutil.LoadClientTLSConfig` (`tlsutil.go:60`) turns a `security.ClientTLSConfig` into a `*tls.Config`:
  system CAs plus `ca_files`, a client certificate, a minimum version; it refuses ACME. No production code calls it.
- The ledger records the SemStreams options `WithToken` and `WithTLS` as dropped because nothing used them
  (`docs/admission-ledger.yaml:1284`). #933 is the need they lacked.
- #749 keeps URL credentials out of logs and `Connect`'s error.

**Probes.** All four ways connect to a server that requires them, and fail without. A URL login silently wins over a
token or a user name option; with an NKey it makes the login fail. A certificate and a token work together. A server
with no login accepts a client that offers a token. A client that asks for TLS refuses a server without it. An error
about a bad credentials or seed file holds none of its content, and for a bad seed file not its path either. A
credentials file is read again at each reconnect: renewed before it expired, the client reconnected; not renewed,
nats.go closed the connection for good.

## Goals / Non-Goals

**Goals:** the four ways, from Go and from the file; no setting ignored by a program that was not updated;
no existing file or program changes.
**Non-Goals:** authorization or an identity on writes (#84); who may use SemEngine's own listeners (#822, #861); making
the TLS loaders public (#284); the two reconnect keys; environment variables for the new keys.

## Decisions

**D1. Four options in `natsclient`:** `WithCredentialsFile(path)`, `WithNKeySeedFile(path)`, `WithToken(token)` and
`WithTLSConfig(*tls.Config)`.

- *Recommended.* Each maps to one nats.go option. `NewClient` refuses an empty value, and a credentials or seed file it
  cannot read or that holds no key. `WithTLSConfig` makes TLS required. It takes the standard type, so a product can bring
  a configuration it built itself, which the issue asks for.
- *TLS from three file paths.* Shorter, but a product that gets certificates elsewhere could not use it.

**D2. `NewClient` refuses two ways to log in, naming both.** The ways are credentials file, token, NKey seed file, user
name and password, and a login in a server URL. TLS is not one of them: a server can ask for a certificate and a token.

- *Recommended: every pair except URL login with `WithCredentials`.* That pair connects today with the URL's login, and
  nothing in the beta series may break a program.
- *Refuse that pair too.* More regular, and breaks a program that works.

**D3. The file holds paths.** `nats.credentials_file`, `nats.nkey_seed_file`, `nats.token_file`, and `nats.tls`, a
`security.ClientTLSConfig`. `NATSConfig.ClientOptions()` returns the options, reads the token file (surrounding white space
removed) and loads the TLS files; its errors name the key and the path only.

- *Recommended.* `Config` never holds a secret, so no copy, log or dump of it can leak one. Operators already know the
  block from `security.tls.client`.
- *Also accept `nats.token`, `username`, `password` and the variables.* Familiar, and puts secrets in the file.
- *Apply `security.tls.client` to NATS.* A file that sets it today would start to connect differently.

`nats.username`, `password`, `token` and the variables stay refused; the message names the replacement. An empty path
or a `null` is refused: a template that filled in nothing must not turn a login off. `"tls": {}` means TLS with the
system CAs.

**D4. The loader accepts the new keys only after `AcceptNATSAuth()`.** Without it each is refused, as `nats.tls` is today.

- *Recommended.* A program that was not updated fails before it dials, naming the key.
- *Accept always, and have `config.Manager.Start` compare the file with the client.* No call to remember, but the client
  has connected by then, perhaps sending a URL password in the open, and a program without a Manager gets no check.
- *Accept always, and document it.* Today's consumers would ignore the keys.

The offline `validate` and `graph` verbs accept the keys and print one line on standard error that names them and the call.

**D5. The Manager neither stores nor reads back the four keys.** A stored value that sets one is refused at `Start`, as
`nats.token` is now. An older release refuses an unknown stored key, so storing them would also block a rollback.

**#284.** This change does not need the loaders to be public: `config` may import `internal/tlsutil`, and a product reaches
TLS through `ClientOptions()` or its own `*tls.Config`. #284 stays open for a product's other clients and servers.

**Adopter seam.** A product that does nothing sees no change, and a file with the new keys is refused. To adopt:
`config.NewLoader().AcceptNATSAuth()`, then `opts, err := cfg.NATS.ClientOptions()`, passed to `NewClient`. A product that
makes the first change and forgets the second ignores the keys; `docs/boot.md` shows them together.

## Risks / Trade-offs

- **An expired credentials file ends the connection for good** when it is not renewed in time. The client then reports
  disconnected and the program must restart. The README says to renew before expiry.
- **A new token or TLS file needs a restart**: both are read once.
- **The offline `validate` does not report two ways to log in.** `NewClient` does, at start.
- **Merge order.** #1226 and #1227 change `go.mod` tool lines. Tests here need `jwt/v2` and `nkeys` as direct
  requirements, at the versions already there. Either order works; the later one merges `main`.
- **How every component connects.** With no new option set, the nats.go options are the same as today; task 2.1 checks it.

## Migration Plan

None: no stored value, file or exported name changes. A rollback needs the new keys removed from the file.

## Open Questions

None beyond the decisions above, each with a recommended option.
