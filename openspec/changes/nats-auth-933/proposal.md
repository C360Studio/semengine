# Proposal: nats-auth-933

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:784f1c2baf4e

Track: `design`: it adds requirements to four capabilities. Packages: `natsclient`, `config`, `composition/cli`.
Closes #933. Addresses #84 in part only. Design: `design.md`. No gate file changes.

## Why

A SemEngine program can log in to NATS only with a user name and password, or a token written inside the server URL. A
NATS server that wants a credentials file, an NKey (a key pair used instead of a password), or a client certificate
cannot be used at all.

The issue says user name and password are reachable from configuration today. They are only inside a server URL: the
file keys `nats.username`, `nats.password`, `nats.token` and `nats.tls`, and the matching environment variables, are
refused. The reason is that your program, not SemEngine, connects to NATS. semteams and semboids connect with the
file's URLs and nothing else, so a key SemEngine merely accepted would be ignored, and the connection would be open.

## What changes

- A program can connect with a credentials file, a token, an NKey seed file, or TLS with its own CA and certificate.
- "Reachable from configuration" means: the file names a credentials file, a token file, an NKey seed file, or a TLS
  block; and a program that loads the file with a new call gets the connection options back beside the configuration.
- Two ways to log in at once are refused before connecting, naming both. TLS goes with any of them.
- The new settings put no secret in the configuration file. They are never logged, put in an error, or stored. A
  server URL can still hold a password or a token, as today.

## Who notices

- Nobody who changes nothing. Every file and program that works today works the same, and today's refusals stay.
- To use this, a product changes its load call and its connect call. Until it does, the new keys are refused by name.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The file names where a secret is, never the secret** (recommended). The file is copied and shared, and a secret
  file can have its own permissions. So a user name, password or token typed into the file, and the three environment
  variables, stay refused. The other option accepts them as typed.
- **A program gets these settings from a new load call, which returns the configuration and the connection options
  together** (recommended). A program that switches to it does not compile until it does something with the options, and
  one that does not switch refuses the file. The other option, a switch on today's load call, lets a program accept the
  settings and then connect without them.
- **The TLS block is the client TLS block SemEngine already has, but checking the server cannot be turned off**
  (recommended). Operators learn one form, and it trusts the machine's own CAs as well as yours. The other option also
  allows the setting that skips the check, which nobody has asked for here.
- **A login in any server URL together with one of the new ways is refused** (recommended). Which one NATS would use
  depends on the kind of login. A URL login with today's user name and password option still works, because it does now.
- **The new settings are used at start only** (recommended). They are not in the configuration a program reads later,
  nor in the configuration bucket. The other option stores file paths that may not exist on the next machine.
- **The offline `validate` and `graph` commands accept such a file and print one reminder** to pass the options on
  (recommended). They read no secret file and connect to nothing. The other option refuses the file, and then no product
  could check it.
