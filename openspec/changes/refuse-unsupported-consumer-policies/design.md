# Design: refuse-unsupported-consumer-policies

Issues #1041 and #1042. Base `de04db2b`; every `file:line` is at that commit.

## Context

- **The port format.** `normalizeJetStreamPort` admits `deliver_policy` `all`, `last`, `last_per_subject`, `new` and
  `by_start_time` (`component/port_codec.go:367`), and `ack_policy` `explicit`, `none`, `all` (`:370`). Every reader of
  a port goes through it: `Port.Facts` validates again (`component/port_resolver.go:167-171`), and
  `component.GetConsumerConfig` reads the facts (`component/port_jetstream.go:121-145`). An unknown name is already
  refused there (`component/port_resolver_test.go:92`).
- **Nothing carries a start time.** `JetStreamPort` (`component/port_jetstream.go:19-30`), `ConsumerConfig`
  (`:96-103`) and `StreamConsumerConfig` (`natsclient/stream.go:18-72`) have no field for one, and the conversion sets
  only the policy (`natsclient/stream.go:871-872`).
- **The callers.** graph-ingest (`processor/graph-ingest/consume.go:111-129`), objectstore
  (`storage/objectstore/component.go:436-454`) and the rule processor (`processor/rule/input.go:171-186`) pass the
  declared policy through to `natsclient`. `internal/maxdelivery/observer.go:104` passes the literal `all`.
- **The conversion substitutes defaults.** Any delivery name it does not know becomes `all`, any ack name `explicit`
  (`natsclient/stream.go:864-884`).
- **The three entry points.** `ConsumeStreamWithConfig` (`natsclient/stream.go:437`) and
  `ConsumeStreamWithConfigContexts` (`:726`) both run `consumePortStreamWithConfigContexts` (`:741`);
  `ConsumeInternalStreamWithConfig` is `:476`. Each auto-creates the stream when asked (`:503-508`, `:780-784`) before
  creating the consumer (`:528-529`, `:796`). No other `natsclient` path creates a consumer from a
  `StreamConsumerConfig`; `ValidateHeartbeatDeliveryPolicy` reads only its timing (`delivery_settlement.go:155-195`).
- **What the server does today** (`notes/probe.md`, nats-server v2.15.3, nats.go v1.56.0): `by_start_time` with no
  start time is refused with error 10094 at both entry paths; `ClassifyConsumerPolicyError`
  (`natsclient/consumer_policy.go:80-90`) classes it transient, since it knows only 10121 and 10082; the stream the
  call auto-created stays. A misspelled delivery or ack name creates the stream and a consumer with `all` and
  `explicit`.

## Goals / Non-Goals

Goals: a delivery or ack policy name the engine cannot honour is refused before anything is created, by the offline
check for a port and at setup for a Go caller. Non-goals: a start time (decision 1 of the proposal), replacing an
existing consumer, the stream fields of the port format, and teaching `ClassifyConsumerPolicyError` about 10094, which
no accepted configuration can reach once this lands.

## Decisions

- **D1. Drop `by_start_time` from the port format's list.** One word out of `component/port_codec.go:367`. The
  existing message names the field and the value (`field "deliver_policy" has unsupported value "by_start_time"`), and
  the offline check already reports a port refusal as `port_declaration_error`. No component change.
- **D2. The conversion is the check.** In both setup functions, build the JetStream consumer config once after the
  stream-name check and before stream auto-creation. The existing delivery and ack switches in `buildConsumerConfig`
  return an invalid-input error (`errs.WrapInvalid`) naming the field and value for unknown names, including
  `by_start_time`. Empty and `all` are explicit cases for delivery, and empty and `explicit` for ack. The other
  supported mappings stay, `last_per_subject` included. The result is used for consumer creation, and its ack policy
  is passed to `startPortConsumer` for metrics, which removes the second build at `natsclient/stream.go:673`. No
  separate validator, new exported surface or dependency. The offline port check (D1) stays separate: `component`
  imports `natsclient`, and the port format's field names and message differ.

## How it is proved

| Behaviour | Test |
| --- | --- |
| the port format refuses `by_start_time` | a row in `TestResolvePortRejectsInvalidDeclarations` (`component/port_resolver_test.go`) |
| the offline check reports it for graph-ingest, objectstore and the rule processor | `TestStartTimePolicyRefused` in `composition` |
| each entry point refuses `by_start_time` and a misspelled delivery or ack name; no stream or consumer exists after | `TestIntegration_ConsumerSetupRefusesPolicyNames` (`natsclient`) |
| empty and every accepted name still start a consumer with that policy | the same test |

The integration test reads the server: after a refused call, `Stream` and `Consumer` report not found. Each refused
case is shown able to fail with `task mutate:check` by a mutant of `buildConsumerConfig` that allows it with the former
conversion (the old default arm). Named examples suffice: the input is
one closed list per field, and every member and one name outside it are tested.

## Risks

A Go caller that relied on a misspelled name meaning the default now fails at setup. None does in this tree or in the
consumers read (bbops by the judge). Private configurations and
Go callers outside the consumers read may still rely on the old fallback.
