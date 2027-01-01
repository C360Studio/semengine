# Proposal: nats-auth-933

Approved-by:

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
  block; the program says it applies them; and one call turns them into the options for the connection.
- Two ways to log in at once are refused before connecting, naming both. TLS goes with any of them.
- No secret is written in the configuration file, logged, put in an error, or stored in the configuration bucket.

## Who notices

- Nobody who changes nothing. Every file and program that works today works the same.
- To use this, a product changes two lines of its `main`. Until it does, the new keys are refused, naming the key.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The file names where a secret is, never the secret** (recommended). The file is copied and shared, and a secret
  file can have its own permissions. So a user name, password or token typed into the file, and the three environment
  variables, stay refused; the message now says what to use. The other option accepts them as typed.
- **A program must say it applies these settings; otherwise a file that has them is refused** (recommended). An operator
  who asks for TLS can then never get an open connection because the program was not updated. The other option accepts
  the keys everywhere, and today's programs would ignore them.
- **The TLS block is written like the client TLS block SemEngine already has** (recommended), so operators learn one
  form. It trusts the machine's own CAs as well as yours. The other option is a new, shorter block.
- **A login in the server URL together with one of the new ways is refused** (recommended). NATS would otherwise quietly
  use the one in the URL. A URL login with today's user name and password option still works, because it does today.
- **The login settings are not stored in the configuration bucket** (recommended). The file supplies them at each start,
  as it does server URLs. The other option stores file paths that may not exist on the next machine.
- **The offline `validate` command accepts the new keys and prints a reminder** (recommended). It cannot tell whether the
  program applies them. The other option refuses them, and then no product could check such a file.
