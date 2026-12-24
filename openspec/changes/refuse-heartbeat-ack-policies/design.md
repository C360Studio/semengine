# Design: refuse-heartbeat-ack-policies

Issue #1089. Base `c9e50318`; every `file:line` is at that commit.

## Context

- **The check.** `ValidateHeartbeatDeliveryPolicy` (`natsclient/delivery_settlement.go:155-194`) takes the
  `StreamConsumerConfig` and reads `AckWait` and `BackOff` only. Its refusals are plain errors; callers add the class.
- **It cannot be skipped for heartbeat delivery.** `HeartbeatDeliveryPolicy` has only unexported fields, and
  `ConsumeDeliveryWithHeartbeat` (`:310`) quarantines a zero one before it reads the message
  (`TestConsumeDeliveryWithHeartbeatPanicAndZeroPolicyFailClosed`).
- **It can be skipped otherwise.** `SettleDelivery` (`:278`) and `SettleDeliveryWithRetry` (`:290`) take a
  `jetstream.Msg`. Its metadata holds sequences, counts, a timestamp and the stream, consumer and domain names, but no
  ack policy (read: nats.go v1.56.0 `jetstream/message.go`, `MsgMetadata`).
- **Accepted names.** Consumer setup accepts `explicit`, `none`, `all` and empty, empty meaning `explicit`, and refuses
  the rest (`natsclient/stream.go:894-905`). The `transport-client` spec supports a `none` or `all` consumer, for
  a caller that does not settle message by message.
- **Why `all` and `none` lose messages** was run for #1039 and #1040 against the pinned server:
  `openspec/changes/archive/2026-12-16-refuse-unsafe-ack-policies/notes/1.md`. That a consumer's ack policy cannot be
  changed is in `notes/probe.md` there.

### Callers in this repository

| Caller | Ack policy | Refused earlier by |
| --- | --- | --- |
| `processor/graph-ingest/consume.go:139` (Start), `keyed_ingest.go:236` (per message) | the port's | `processor/graph-ingest/config.go`, at construction |
| `processor/rule/input.go:205` (Start), `:318` (per message) | the port's | `processor/rule/config.go`, at construction |

The per-message calls pass the configuration `Start` checked, so the new refusal cannot first appear there. The one
production `SettleDelivery` call, `keyed_ingest.go:250`, settles a message of that same consumer. objectstore
(`storage/objectstore/write.go:38-55`) and `internal/maxdelivery/handle.go:99` acknowledge messages directly; the first
refuses `all` and `none` itself, the second creates its consumer with `explicit` (`observer.go:105`).

### Callers in the consumers

Default branches on 2026-12-23. None in semsource `a10ac269`, semconnect `d0d06e00`, semboids `b152b66d`, bbops
`e9dd4c78`.

| Caller | Ack policy |
| --- | --- |
| semteams `6d329c7f`, `internal/agentic/`: `agentrun/agentrun.go:1005`, `:1065`; `dispatch/component.go:615`, `:656` | `explicit` |
| semteams: `tools/component.go:432`, `model/component.go:388`, `loop/component.go:1339` | the port's |
| semteams, not reached: `deliverylane/deliverylane.go:152` (`SettleDeliveryWithRetry`) | the port's for the loop's lanes without a heartbeat (`loop/component.go:1194`, `:1221-1251`); `explicit` for dispatch |
| semmachina `4812ac1d`: `internal/graphio/durable.go:199`, `internal/persona/runner.go:277`, `:297` | `explicit` |

semmachina's one `AckNonePolicy` consumer (`internal/resume/pending.go:442`) is created through nats.go and settles
nothing.

Open pull requests: #1101 (#1088) edits `natsclient/stream.go`, the `natsclient` ledger row and the `transport-client`
spec. This change edits neither `stream.go` nor `natsclient/README.md`; the ledger row and the spec overlap. #1101 merges
first, by the milestone's order. #1100 shares no file.

## Goals / Non-Goals

Goals: no heartbeat delivery policy is built from a configuration whose ack policy is anything but `explicit` or empty.
Non-goals: detecting a consumer created from another configuration, refusing `all` or `none` at consumer creation,
changing the component checks, and new exported surface.

## Decisions

- **D1. Refuse in `ValidateHeartbeatDeliveryPolicy`.** One condition: `AckPolicy` is neither empty nor `explicit`. An
  unknown name is refused by the same condition. A plain error, as the function's others are. Not chosen: refusing in
  `ConsumeStreamWithConfig`, which cannot know how the handler settles and would remove a policy the spec supports.
- **D2. State the limit where a caller reads it.** The comments on `SettleDelivery` and `SettleDeliveryWithRetry` say
  that they cannot see the ack policy, and that the consumer must be `explicit`. Not chosen: a configuration parameter
  on both; the caller could still pass one that is not the consumer's, and every caller would change.
- **D3. The component checks stay.** They run without a server and name the port.

A developer who opens none of this and passes `all` gets an error at setup that says to give `explicit`. One who settles
through `SettleDelivery` and passes `all` gets no error; only the comment warns them.

## How it is proved

| Behaviour | Test |
| --- | --- |
| `all`, `none`, a misspelled name and `Explicit` are refused, naming the value; `explicit` and empty pass | rows in `TestValidateHeartbeatDeliveryPolicy` |
| the policy returned with a refusal is the zero one, for which no work runs | the same test; `TestConsumeDeliveryWithHeartbeatPanicAndZeroPolicyFailClosed` |

Each refusal is shown able to fail with `task mutate:check`. Named examples suffice: the input is one closed list, and
every member and two names outside it are tested. The function's fuzz test leaves the policy empty and is unchanged.

## Risks

A deployment that sets `all` or `none` on a semteams heartbeat lane stops starting after semteams upgrades. The error
gives the setting to change, not that the durable consumer must be replaced; the server refuses the next start until it
is. The release notes must say both.
