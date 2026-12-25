# Design: refuse-port-policy-mismatch

Issue #1118. Base `be825038`; every `file:line` is at that commit.

## Context

- **Where the port's policy is lost.** `resolveStreamDeclarations` (`config/stream_bounds.go:147`) records framework
  streams, then `streams` entries, then the output ports of enabled components. For a port whose stream is already
  recorded it keeps only the port's name (`:237-239`); the policy `streamConfigFromFacts` built (`:311`) is dropped.
- **Who reaches it.** `planStreams` (`:364`) is its only production caller. `Config.ValidateDocument` reaches that through
  `ValidateStreamDeclarations` (`config/config.go:265`), and so does the offline check, which reports the error as
  `config_invalid`. `EnsureStreams` calls it before any server call (`config/streams.go:329`).
- **What an omitted value means.** `limits`, `file` and one replica at creation (`config/streams.go:391-392`, `:420-424`).
  On an existing stream an omitted `storage` or `retention` is not compared (`config/stream_drift.go:144-158`), and
  replicas never are (`:173-242`).
- **A port alone.** It always fails the bounds check, because a port has no `discard` (`config/stream_bounds.go:414-428`),
  unless the stream is archival.
- **Input ports.** `normalizeJetStreamPort` accepts the five fields in both directions (`component/port_codec.go:348`).
  Nothing reads them on an input: the only reader is `streamConfigFromFacts`, called for outputs.
- **Ports written in Go.** `extractPortsFromConfig` (`config/streams.go:352`) reads the configuration, not a component's
  built-in ports. A built-in port derives no stream today. No built-in port here sets a policy field; the one JetStream
  port is graph-ingest's (`processor/graph-ingest/config.go:93`).

### Consumers read

Default branches on 2026-12-25: every JSON file searched for JetStream ports, every Go file for `JetStreamPort` literals.

| Consumer | Commit | JetStream ports in JSON | With a policy field |
| --- | --- | --- | --- |
| semsource | `3bc333a8` | 10 | 0; its Go literals set none |
| semconnect | `d0d06e00` | 0 | 0; one Go literal sets storage, retention and replicas (`gateway/cs-api/component.go:269`), on a stream it creates itself |
| semteams | `6d329c7f` | 475 | 0; its Go literals set none |
| semboids | `b152b66d` | 2 | 0 |
| semmachina | `4812ac1d` | 0 | 0 |
| boxbotix/bbops | `20498f96` | 1 | 0 |

Open pull requests: dependency bumps only; none touches `config/`. #1120 also changes `config/`, in `manager.go`, and
shares no file with this change except `README.md`; either may merge first.

## Goals / Non-Goals

Goal: no policy field on a configured port is replaced without a refusal. Non-goals: ports a component builds in Go;
subjects, which are not policy; and a stream that another deployment declares. Also not here: `archival_streams` lifts
every age and size limit, whether a port or a `streams` entry wrote it, because permanence is what that entry declares.
So `retention_days` on a port that alone declares an archival stream still passes and does nothing.

## Decisions

- **D1. One rule: the declaration that decides must carry every policy field a port sets.** Compared after the options in
  the issue: letting an omitted field take the port's value would change which stream is created, and removing the five
  fields would take the port-only archival form away. The owner chose the refusal.
- **D2. An omitted field is a mismatch, even when the port names the default.** The alternative, comparing with the
  default, lets a port say `limits` over a live `interest` stream.
- **D3. The decider is whatever `resolveStreamDeclarations` keeps:** the `streams` entry, else the framework constant,
  else the first output port in name order. No case is special. A later port that sets nothing is no mismatch.
- **D4. Inputs are compared, never derived from.** After the outputs of every component, each JetStream input of an
  enabled component is compared if its stream name, given or derived as for outputs, is recorded. Inputs run last so that
  a stream an output declares is known whatever the component names are. An input whose stream name cannot be derived is
  skipped: it names no stream here.
- **D5. Amounts, not spellings.** `max_age` is parsed and compared with the days, `max_bytes` with the GiB; `storage` and
  `retention` are compared after trimming, as the helpers do.
- **D6. Order of refusals in `planStreams`:** unknown values first, then mismatches, then missing bounds. A field with an
  unknown value is so reported once, by its own error. The remedy text for missing bounds gains a line that a `streams`
  entry must repeat the policy its ports set, so that an operator adding the entry is not refused a second time.

What a developer who never opens this file must know: nothing. The error names the component, port, field and both values,
and says to write the value in the `streams` entry or remove it from the port.

## How it is proved

| Behaviour | Test (all new; `config` unless named) |
| --- | --- |
| each of the five fields is refused when the entry differs and when it omits it; equal values pass, in either spelling of an amount | `TestConfigValidate_RefusesPortPolicyMismatch` |
| a port with no policy field passes; an entry may set more than the port; a disabled component is not read | the same test |
| one error lists every mismatch in a stable order | the same test |
| an input port is refused against an entry and against a stream an output declares; passes for a stream not declared here | `TestConfigValidate_RefusesInputPortPolicyMismatch` |
| a port on a framework stream, and two ports on an archival stream, follow the same rule | `TestConfigValidate_PortPolicyAgainstOtherDeclarations` |
| boot refuses before any JetStream call, with a fatal error | `TestEnsureStreams_PortPolicyMismatchFailsBeforeAnyJetStreamCall` |
| the offline check reports `config_invalid` naming stream, component and value | `TestPortPolicyMismatchRefused` (`composition`) |

Each refusal is shown able to fail with `task mutate:check`. Named examples suffice: five independent fields, each with
three cases (equal, different, omitted), all listed.

## Risks

A deployment outside the repositories read stops booting after the upgrade when a port carries a field its entry does not.
The error names the field, and removing it from the port keeps the stream unchanged.

## Open Questions

None beyond the three decisions in `proposal.md`, each with a recommended option.
