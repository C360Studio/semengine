# Tasks: nats-auth-933

One pull request, #1240 (`Closes #933`). Line numbers are at `1873a7ff`. No task changes a gate file.

## 1. Approval

- [ ] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 2. The client (`natsclient`)

- [ ] 2.1 The four options (`options.go:70`, `client.go:464-490`). Check, seen to fail first, on embedded servers that
  each require one way: `TestConnectWithEachAuthentication` connects with the option and is refused without it, TLS by
  host name included; a server without TLS is refused under `WithTLSConfig`; with no new option set the nats.go options
  hold no login and no TLS. `task mutate:check` with each option's line removed in turn.
- [ ] 2.2 `NewClient` refuses an empty value, an unusable file, and two ways to log in (`client.go:327`). Check:
  `TestNewClientRefusesTwoAuthentications` covers every pair, the error naming both; a URL login with `WithCredentials`
  still connects.
- [ ] 2.3 No secret in a log line or an error. Check: `TestAuthenticationSecretsAreNotShown` puts a marker in each
  secret and looks for it in the log at Debug and in the errors of `NewClient` and a refused `Connect`.
- [ ] 2.4 A credentials file is read again at a reconnect. Check: `TestRenewedCredentialsFileIsUsedOnReconnect`.

## 3. The configuration (`config`, `composition/cli`)

- [ ] 3.1 The four keys, `AcceptNATSAuth` and the refusals (`config.go:170`, `:608`, `:733`, `:774`). Check: each key is
  refused without the call and loads with it; empty and `null` are refused; the existing refusal tests pass with only
  their message text changed.
- [ ] 3.2 `NATSConfig.ClientOptions` (`config.go:170`), through `internal/tlsutil/tlsutil.go:60`. Check: a product-style
  test loads a file for each way, connects, and fails to connect without the options; an unreadable file's error names
  the key and the path.
- [ ] 3.3 The Manager stores none of the keys and keeps the file's (`manager.go:932`, `:1229`). Check, on a real server:
  no value in the bucket holds them; `GetConfig` returns the file's; a stored `nats.credentials_file` fails `Start`.
- [ ] 3.4 The offline verbs accept the keys and print the reminder (`composition/cli/main.go:114`). Check: exit 0, and
  one line on standard error naming the key.

## 4. Documents

- [ ] 4.1 `docs/contract.md` gains the supported ways; `docs/boot.md` steps 1, 2 and the sketch, `config/README.md`,
  `config/doc.go`, `natsclient/README.md`, `natsclient/doc.go`, `pkg/security/doc.go:130` and the `natsclient` and
  `config` admission-ledger rows are corrected. Check: `task docs:check`, `task ledger:diff`.

## 5. Close

- [ ] 5.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [ ] 5.2 Archive the change and sync the specs after the approving review record. Check: `task spec:check`.
