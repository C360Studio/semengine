# Proposal: boot-config-1018

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:9b02def9a798

Track: `design` (adds two Requirements to `service-lifecycle`). Closes #1018. Milestone
`v0.1.0-alpha.17.1`, second after #1014. No gate file changes.

## Why

A program reads its configuration once at boot and creates its streams and services from that copy. The components,
and the TLS settings of the metrics server, do not come from that copy: their constructors ask the configuration
manager again (`service/component_manager.go:207-211`, `service/metrics.go:89-91`). The manager keeps following the
stored configuration, so an edit stored between the two reads starts components from one configuration beside streams
and services from another, with no error.

A program that changes settings for one run only, such as a port given on the command line, can hit this visibly: it
announces the port it was given while the component listens on the stored one. boxbotix/bbops#118 is blocked on it.

## What changes

- `service.Dependencies` gets an optional field, `BootConfig *config.Config`: the configuration the program captured
  and, if it wants, changed for this run. When set, components and the metrics server's TLS settings come from it.
- When it is not set, nothing changes.
- The configuration manager passed beside it stays live: `/health` still reports a lost watch, and `/services` still
  compares what runs with what is stored.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The program hands over its copy through one new optional field** (recommended). The cost is one exported field to
  keep, and a service constructor a product writes itself must read it too. The other option is a second, frozen
  configuration manager: it would claim to have started while it has no storage, and every call that needs storage
  would have to handle that (D1).
- **A copy that names another platform than the running configuration manager's stops the boot** (recommended), before
  any component is built, even when the program passes no platform separately. Without it a program could write under
  an identity the deployment does not own. The cost: a copy taken before the manager started is refused once the
  manager has started. The other option checks only when a platform is also passed (D2).
- **A copy that is not a valid configuration stops the boot** (recommended). The manager checks every change made
  through it; a copy edited by hand has had no check. The cost: an invalid edit fails the boot with an error, and the
  TLS files are read once more. The other option trusts the program and finds some mistakes later or never (D3).
- **The documented boot passes the copy** (recommended), so every program that follows `docs/boot.md` closes the gap.
  The cost: a component stored after the copy is taken waits for the next boot, where today it can still join this
  one. A program that adds components while booting must do it before taking the copy; the page will say so. The other
  option documents the field as an extra for programs that need it, and leaves the gap in the standard boot (D4).

## Impact

Code: `service/dependencies.go`, `service/component_manager.go`, `service/metrics.go`, their tests, and the smoke
test's boot. Docs: `docs/boot.md`, `service/README.md`, `service/doc.go`, the `service` row of
`docs/admission-ledger.yaml`. No existing call stops compiling or changes behaviour. The services themselves are still
the separate argument they are today. A program whose copy changes a service's settings for one run sees `/services`
report that a restart is required, because what runs does differ from what is stored.

Merge order: PR #1015 (#1014) first, since it edits the same documents; then `main` is merged here before review. Pull
requests #1011 and #1007 edit other rows of the ledger; #1007 merges after this tag.
