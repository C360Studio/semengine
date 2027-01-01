# Design: nats-auth-933

Premises are at `1873a7ff`, nats.go v1.56.0, nats-server v2.15.4. "Probe" is a run against an embedded server, in
[this comment](https://github.com/C360Studio/semengine/pull/1240#issuecomment-8281592025). The design follows the
[judge's first ruling](https://github.com/C360Studio/semengine/pull/1240#issuecomment-8281635063).

## Context

- `WithCredentials` (`natsclient/options.go:70`) is the only login option. `buildConnectionOptions` applies it when both
  values are set (`client.go:479`). `NewClient` applies the options and returns an invalid-class error
  (`client.go:327-331`).
- **No production code here calls `NewClient`; a product's `main` does** (`docs/boot.md`, step 2). semteams
  (`cmd/semteams/main.go:842` at `3102e441`) and semboids (`cmd/semboids/main.go:337` at `b152b66d`) load with
  `config.NewLoader()` and pass the joined `cfg.NATS.URLs` and no login option. semteams can take the URLs from a
  variable of its own instead (`:834`).
- `LoadFile` and `LoadFromBytes` refuse `nats.username`, `password`, `token`, `tls` and two reconnect keys
  (`config/config.go:733`), three variables (`:608`), and any other unknown `nats` key (`:774`). `NATSConfig` has `urls`
  and `jetstream` only (`:170`).
- The Manager checks a stored or watched value with the same refusals (`checkedValue`, `config/manager.go:1697`). It
  stores the `nats` section from `NATSConfig`, without `urls` (`:1229`).
- `composition/cli` loads the file it checks with `LoadFile` (`composition/cli/main.go:114`).
- `internal/tlsutil.LoadClientTLSConfig` (`tlsutil.go:60`) turns a `security.ClientTLSConfig` into a `*tls.Config`:
  system CAs plus `ca_files`, a client certificate, a minimum version. It refuses ACME and honours
  `insecure_skip_verify`. No production code calls it.
- The ledger records the SemStreams options `WithToken` and `WithTLS` as dropped because nothing used them
  (`docs/admission-ledger.yaml:1284`). #933 is the need they lacked.

**Probes.** All four ways connect to a server that requires them, and fail without. A URL login silently wins over a
token option and over a user name option. With an NKey option it made the login fail; with a credentials file the client
connected, and which of the two the server used was not measured. So no order of precedence is promised. A certificate
and a token work together. A server with no login accepts a client that offers a token. A client that asks for TLS
refuses a server without it. An error about a bad credentials or seed file holds none of its content, and for a bad seed
file not its path either. A credentials file is read again at each reconnect: renewed before it expired, the client
reconnected; not renewed, nats.go closed the connection for good.

## Goals / Non-Goals

**Goals:** the four ways, from Go and from the file; no setting ignored unless a program discards it in plain sight; no
existing file, program or exported type changes.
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
name and password, and a login in a server URL. TLS is not one of them. `NewClient` looks at every server in the list it
is given, so a list from a variable is checked as well. With a new way set, any `@` in the list counts as a login,
because a login that breaks its URL cannot be told apart safely (`client.go:371`).

- *Recommended: every pair except URL login with `WithCredentials`.* That pair connects today, and nothing in the beta
  series may break a program.
- *Refuse that pair too.* More regular, and breaks a program that works.

**D3. Two new loads, `LoadFileWithNATSOptions(path)` and `LoadFromBytesWithNATSOptions(data)`, return the `*Config`, the
`[]natsclient.ClientOption` and an error.** They accept `nats.credentials_file`, `nats.nkey_seed_file`,
`nats.token_file` and `nats.tls`; in all else they accept and refuse what today's loads do.

- *Recommended.* Today's loads, `NATSConfig` and every exported type stay as they are. A program that switches has a third
  result to handle, or it does not compile; to drop the options it must write `_`.
- *A switch on the loader, and a method on `NATSConfig` that returns the options.* A program could do the first and forget
  the second, and then connect in the open to a server without TLS. The new fields would also break an unkeyed literal.
- *Have `config.Manager.Start` compare the file with the client.* The client has connected by then.

**The load reads no secret file.** It checks keys and values; each option reads its file when `NewClient` applies it, and
an error then names the configuration key and the path, never the content. A token file's surrounding white space is
removed. An empty path and a `null` are refused at load: a template that filled in nothing must not turn a login off.
`"tls": {}` means TLS with the system CAs.

**D4. `nats.tls` is a `security.ClientTLSConfig`, applied through `internal/tlsutil`.** The load refuses
`nats.tls.insecure_skip_verify: true` by name, and an unknown key inside the block.

- *Recommended.* The block is the one operators know from `security.tls.client`, and the server is always verified, its
  host name included.
- *Allow `insecure_skip_verify`.* #933 does not need it.
- *Apply `security.tls.client` itself.* A file that sets it today would start to connect differently.

**D5. The four settings live only in the returned options.** `Config`, `GetConfig` and the bucket never hold them, so the
Manager does not change: what it pushes cannot include them, and a stored or watched value that sets one meets today's
refusal.

**D6. `validate` and `graph` use the new file load** and, when it returns any option, print one line on standard error:
pass the options to `NewClient`. They read no secret file and do not dial. What only `NewClient` finds (two ways to log
in, a missing file, a bad TLS version) is not reported offline.

**#284.** This change does not need the loaders to be public: `config` may import `internal/tlsutil`, and a product reaches
TLS through the new loads or its own `*tls.Config`. #284 stays open for a product's other clients and servers.

**Adopter seam.** A product that does nothing sees no change, and a file with the new keys is refused. To adopt:
`cfg, natsOpts, err := config.NewLoader().LoadFileWithNATSOptions(path)`, then
`natsclient.NewClient(urls, append(natsOpts, <its own options>...)...)`. `docs/boot.md` shows both lines together.

## Risks / Trade-offs

- **A program can still discard the options**, by writing `_`. The boot page and the product test show them reaching
  `NewClient`.
- **An expired credentials file ends the connection for good** when it is not renewed in time. The client then reports
  disconnected and the program must restart. The README says to renew before expiry.
- **A new token or TLS file needs a restart**: both are read once.
- **A client certificate under `mtls` is used only with `enabled: true`**, as in the existing block.
- **Merge order.** #1226 and #1227 change `go.mod` tool lines. Tests here need `jwt/v2` and `nkeys` as direct
  requirements, at the versions already there. Either order works; the later one merges `main`.
- **How every component connects.** With no new option set, the nats.go options are the same as today; task 2.1 checks it.

## Migration Plan

None: no stored value, file or exported name changes. A rollback needs the new keys removed from the file.

## Open Questions

None beyond the decisions above, each with a recommended option.
