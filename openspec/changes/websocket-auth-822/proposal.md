# Proposal: websocket-auth-822

Approved-by:

Track: `design`: it adds one requirement to one capability, `output-websocket`. Package: `output/websocket`.
Closes #822. Addresses #84 in part only. Design: `design.md`. No gate file changes.

## Why

The websocket output streams the graph to anyone who can reach its port. It listens on a port of its own, so the
authentication a product installs on SemEngine's main HTTP port does not cover it, and there is nowhere else to put
one. SemSource has an API token. While that token is set, it turns the websocket output off, because the output cannot
check it, and its live clients get no updates.

## What changes

- A product can give the websocket output a function that looks at each request to connect and answers yes or no.
- On no, the client is refused before it receives anything.
- The product gives the function in its Go code, when it registers the output. It covers every websocket output that
  the product's configuration runs, on either kind of input.

## Who notices

- Nobody who changes nothing. Without the function, every origin is accepted with no authentication, as the owner
  decided on 2026-12-25. No configuration key, existing function or exported struct changes.
- SemSource replaces its workaround with one call that uses its existing token comparison.

SemEngine still has no users, roles or tokens of its own, and decides nothing about what a connected client may see.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A product turns the check on with a second registration call** (recommended). Calling it with no function is
  refused, so a check that was asked for cannot be skipped in silence. One other option is a field on the dependencies
  every component receives: that can break a product that builds them, and every other component would ignore it. The
  other is to serve the stream on the main HTTP port: that moves the address clients dial today.
- **The function only answers yes or no** (recommended). The other option lets the product wrap the whole connection,
  as it can on the main port. SemSource could then reuse its wrapper as it is, with its own refusal answer. But a
  wrapper runs for as long as the client stays connected, and one made for short requests can break the stream.
- **A refused client gets HTTP 403, and a metric counts it** (recommended). The other option is 401, which must also
  tell the client how to log in, and the output does not know that.
- **The check runs once, when a client connects** (recommended). A client stays connected if its credential is revoked
  later, until it disconnects or the output stops. The other option checks again while the client is connected; nobody
  has asked for it.
