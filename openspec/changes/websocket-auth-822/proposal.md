# Proposal: websocket-auth-822

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:e81a9d0acb32

Track: `design`: it adds one requirement to one capability, `output-websocket`, and changes another. Package:
`output/websocket`. Closes #822. Addresses #84 in part only. Design: `design.md`. No gate file changes.

## Why

The websocket output streams the graph to anyone who can reach its port. It listens on a port of its own, so the
authentication a product installs on SemEngine's main HTTP port does not cover it, and there is nowhere else to put
one. SemSource has an API token. While that token is set, it turns the websocket output off, because the output cannot
check it, and its live clients get no updates.

## What changes

- A product can give the websocket output a function that looks at each request to connect and answers yes or no.
- If the check returns false, answer 403 and return before attaching to the view or calling Upgrade. Send no frame and
  emit no log or metric for the refusal.
- A client whose check passes is then treated as any client is today: while the output has not caught up with the
  graph, it is told to try later (503).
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
- **A refused client gets HTTP 403, before it learns whether the output is ready** (recommended). Nothing is logged or
  counted: a refusal is the product's decision, and its function can count it. The other option is 401, which must also
  tell the client how to log in, and the output does not know that.
- **The check runs once, when a client connects** (recommended). A client stays connected if its credential is revoked
  later, until it disconnects or the output stops. The other option checks again while the client is connected; nobody
  has asked for it.
