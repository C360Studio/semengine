# Tasks: nats-auth-933

One pull request, #1240 (`Closes #933`). Line numbers are at `1873a7ff`. No task changes a gate file.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 2. The client (`natsclient`)

- [x] 2.1 The four options (`options.go:70`, `client.go:464-490`). Check, seen to fail first, on embedded servers that
  each require one way: `TestConnectWithEachAuthentication` connects with the option and is refused without it, TLS by
  host name included; a server without TLS is refused under `WithTLSConfig`; with no new option set the nats.go options
  hold no login and no TLS. `task mutate:check` with each option's line removed in turn.
- [x] 2.2 `NewClient` refuses an empty value, an unusable file, and two ways to log in (`client.go:327`). Check:
  `TestNewClientRefusesTwoAuthentications` covers every pair, the error naming both, with the URL login on the first and
  on a later server of the list; a URL login with `WithCredentials` still connects; `TestTLSGoesWithEachLogin`
  connects with TLS and each login in turn.
- [x] 2.3 No secret in a log line or an error. Check: `TestAuthenticationSecretsAreNotShown` puts a marker in each
  secret and looks for it in the log at Debug and in the errors of `NewClient` and a refused `Connect`.
- [x] 2.4 A credentials file is read again at a reconnect. Check: `TestRenewedCredentialsFileIsUsedOnReconnect`.

## 3. The configuration (`config`, `composition/cli`)

- [x] 3.1 The two new loads (`config.go:378`, `:395`, `:453`). Check: each new key loads through them and gives one
  option, and no secret file is opened; empty, `null`, an unknown key inside `nats.tls` and
  `nats.tls.insecure_skip_verify: true` are refused by name; `nats.token`, the variables and every other refusal of
  today's loads hold for the new ones too.
- [x] 3.2 Today's loads are unchanged. Check: the existing load tests pass unedited; each new key is refused, naming it;
  `NATSConfig` still has two fields; a URL-only program loads and connects as before.
- [x] 3.3 The options apply the file, `nats.tls` through `internal/tlsutil/tlsutil.go:60`. Check, as a product would call
  it, from bytes to `Connect`: each way connects to a server that requires it and fails with the options discarded;
  `"tls": {}` against a plain server is refused; a login in `SEMENGINE_NATS_URLS` beside `nats.token_file` is refused; a
  missing file's error names the key and the path. `task mutate:check` with the TLS option dropped.
- [x] 3.4 The settings stay out of the Manager, which does not change. Check, on a real server: after a first boot from
  a file with the new keys, no value in the bucket and nothing in `GetConfig` holds a key or a path; a stored
  `nats.tls` and `nats.credentials_file` fail `Start`, and a watched one is not applied.
- [x] 3.5 `validate` and `graph` use the new load (`composition/cli/main.go:114`). Check: with the new keys and no such
  files on disk, the exit code and standard output are as without them and standard error has the one reminder; without
  the keys there is none.

## 4. Documents

- [x] 4.1 `docs/contract.md` gains the supported ways; `docs/boot.md` steps 1, 2 and the sketch show the options reaching
  `NewClient`; `config/README.md`, `config/doc.go`, `natsclient/README.md`, `natsclient/doc.go`,
  `pkg/security/doc.go:130` and the `natsclient`, `config` and `composition` admission-ledger rows are corrected.
  Check: `task docs:check`, `task ledger:diff`.

## 5. Close

- [x] 5.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [x] 5.2 Archive the change and sync the specs after the approving review record. Check: `task spec:check`.

## 6. Review round 1

Findings: <https://github.com/C360Studio/semengine/pull/1240#issuecomment-8284733703>. Fixed in `38ea3812`.

- [x] 6.1 `Close` during `Connect` cannot take the login or TLS options from the dial (`natsclient/client.go:608`).
  Check, seen to fail with the old order: `TestCloseBeforeTheDialKeepsItsOptions` and, under `-race`,
  `TestCloseDuringConnectSharesNoOptions`.
- [x] 6.2 An empty or `null` value anywhere inside the four settings, and `mtls.enabled` without both files, are refused
  at load by name; `"tls": {}` stays valid. Check: `TestLoadWithNATSOptions_RefusesUnusableSettings`.
- [x] 6.3 A client certificate and key that do not load are both named, and none of their content is shown
  (`internal/tlsutil/tlsutil.go:96`). Check: `TestNATSOptionsNameBothFilesOfAnUnusablePair`.
- [x] 6.4 A fuzz target for the new settings. Check: `FuzzLoadFromBytesWithNATSOptions` replays its 38 seeds; the
  separate exploration run is in `notes/2-3.md`.
- [x] 6.5 The load and contract documents agree with the code, and TLS is shown with each login. Check:
  `task docs:check`, `TestTLSGoesWithEachLogin`.
