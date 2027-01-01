# Design: websocket-auth-822

Premises are at `1873a7ff`, and SemSource at its `main`, `0dc57b41`, read through `gh api`. The design follows the
[judge's first ruling](https://github.com/C360Studio/semengine/pull/1242#issuecomment-8281825011) on every point.

## Context

- `create` (`output/websocket/websocket.go:98`) builds the output from its configuration and `component.Dependencies`.
  Its upgrader accepts every origin (`:119`). `start` binds the output's own listener (`:189`) and serves one path
  (`:219`).
- `serveUpgrade` (`client.go:110`) is the only handler. For applied state it first attaches to the view, answering 503
  while the view is not ready (`:113-123`), then upgrades (`:124`). A failed upgrade counts as
  `errors_total{type="upgrade"}` (`:127`), which counts failures of the upgrader.
- The spec's "No stream before the view is caught up" says every upgrade gets 503 until then. With a check, a client
  without the credential would match that rule and the new one, so the change edits both.
- `Register` (`websocket.go:125`) is the only exported name of the package.
- `Manager.UseHTTPMiddleware` wraps the main listener only (`service/service_manager_http.go:46`, `:90`).
- **Two component packages already take product code at registration:** `rule.RegisterWith`
  (`processor/rule/register.go:45`) and `graphembedding.RegisterWithEmbedder`
  (`processor/graph-embedding/component.go:226`), which refuses a nil function and registers nothing.
- `component.Dependencies` (`component/dependencies.go:42`) is built by the component manager
  (`service/component_manager.go:542`) from the service dependencies, so a field there needs a second one in
  `service.Dependencies` (`service/dependencies.go:19`).
- SemSource (`cmd/semsource/apitoken.go`) compares a bearer token in `bearerMatches(r, token) bool`, wraps the main
  listener with `apiTokenGuard(token)`, which answers 401, and holds the websocket output unstarted in
  `registerWebSocketFactory` while the token is set.
- `internal/httpadmission` counts a request until its handler returns, so `Stop` waits for a running check as it waits
  for a client (`websocket.go:280`).

## Goals / Non-Goals

**Goals:** a product can require a credential on every upgrade; the setting cannot be ignored; no existing
program or configuration changes.
**Non-Goals:** identity, roles, per-client filtering (#84, #960); tokens in configuration; a changed default;
authentication on the metrics or health listener.

## Decisions

**D1. A second registration function:**
`RegisterWithCredentialCheck(registry *component.Registry, check func(*http.Request) bool) error`.

- *Recommended.* It adds one exported name and changes none. A nil `check` is refused, class invalid, and nothing is
  registered. Calling it as well as `Register` is refused as a duplicate name, by the registry. The check reaches every
  instance built from that registry, and offline validation works as before, since ports do not depend on it.
- *A field on `component.Dependencies`.* It needs two fields, breaks a product's positional literal of either struct,
  and is ignored by every component but one and by any host that forgets to pass it on.
- *Serve the path on the main listener.* The existing middleware would cover it, but clients' address changes, or there
  are two ways to serve, and the service manager would have to route for a component.
- *A token key in the configuration.* It fixes one scheme and puts a secret in the configuration bucket.

Adopter seam: a developer who does nothing gets today's open output. The `Register` doc comment and the README's
authentication section name the other function.

**D2. The product's function returns a bool.**

- *Recommended.* It can only allow or refuse. SemSource passes
  `func(r *http.Request) bool { return bearerMatches(r, token) }`.
- *A `func(http.Handler) http.Handler` wrapper*, the type `UseHTTPMiddleware` takes. SemSource could pass
  `apiTokenGuard(token)` unchanged and keep its 401. But `serveUpgrade` returns only when the client ends, so the wrapper
  runs that long; one that replaces the request's context with a timed one ends an applied-state client when the
  time is up (`client.go:116`). One that replaces the response writer may leave the upgrade unable to take over the
  connection. Both are read from the code, not run.

The function is called from many requests at once, so it must be safe for that, and it must return promptly, since
`Stop` waits for it. Both go in its doc comment.

**D3. The check comes first, and a refusal is 403.** If the check returns false, answer 403 and return before attaching
to the view or calling Upgrade. Send no frame and emit no log or metric for the refusal. It runs for every request
admitted to `serveUpgrade`, an upgrade or not. Once `Stop` has begun, a request is not admitted and gets the 503 it gets
today. While the view is not ready, a failed check gives 403 and a passed one gives 503. A refusal is the product's
decision, not a failure of the output, so a product that wants a count keeps it in its function.

- *Recommended: 403.* The output knows only that the answer was no.
- *401.* HTTP requires a `WWW-Authenticate` header with it (RFC 9110, 15.5.2), and the scheme is the product's.
- *Give the function to the upgrader as its origin check.* One line, but it runs after the view is attached and
  tells the client its origin was refused.

**D4. Checked once.** An accepted client is not checked again.

- *Recommended.* It is what the issue asks for. A product that must cut off a revoked token restarts the output.
- *Check again on a timer.* It needs an interval, a close code and the kept request, for no named need.

## Risks / Trade-offs

- **Browsers.** The browser `WebSocket` constructor cannot set an `Authorization` header, so a browser product needs a
  cookie or a query parameter. Every origin is still accepted, so a check that trusts a cookie must also check `Origin`,
  or any web page can connect as the user. The README says so.
- **Without TLS a credential crosses the network in clear.** The README points to the TLS section.
- **A check that always says yes** is the product's error; SemEngine cannot see it.
- **Refusals do not show in SemEngine's logs or metrics.** A wrong token shows only as a 403 at the client, unless the
  product's function reports it. The README says so.
- **Merge order.** #1240 and #1241 also edit `docs/admission-ledger.yaml`, in other rows, and no file of
  `output/websocket`. The order is free.
- Nothing here sets a pattern for other packages: the metrics and health listeners have no such seam either, and
  #84 holds that question.

Tests are named examples: the input is one yes-or-no answer, with no history or parsing, so generated checks add nothing.

## Migration Plan

None is needed. SemSource replaces `registerWebSocketFactory`'s held output with the new call when it takes the release.

## Open Questions

None beyond the decisions above, each with its recommended option.
