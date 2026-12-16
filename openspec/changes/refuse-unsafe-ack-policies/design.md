# Design: refuse-unsafe-ack-policies

Issues #1039 and #1040. Base `c885d1d0`; every `file:line` is at that commit.

## Context

- **graph-ingest, one check for both paths.** `DeclarePorts` (the offline check's entry) and `CreateGraphIngest` both
  call `resolveConfig` (`processor/graph-ingest/component.go:207-241`), which calls `Config.Validate`. Its input loop
  (`config.go:41-50`) already refuses `consumer_name`.
- **objectstore, the same shape.** `declarePorts` and `newComponent` both call `resolveConfig`, then `resolvePorts`
  (`storage/objectstore/component.go:155-275`), whose port loop already refuses `consumer_name` (`:268-271`). That loop
  also runs over outputs; an output creates no consumer, so its `ack_policy` is read by nothing.
- **The declared value reaches the server**: `processor/graph-ingest/consume.go:125`,
  `storage/objectstore/component.go:446`. An omitted one becomes `explicit` (`component/port_jetstream.go:128,144`).
- **The wording to follow**: `processor/rule/config.go:265-268`.
- **Accepted spellings**: the port format admits only `explicit`, `none`, `all` or nothing
  (`component/port_codec.go:370`), so refusing two values leaves exactly the safe ones.
- **Who else could have the defect**: nobody in the tree. Production callers of `component.GetConsumerConfig`, which
  turns a port into consumer settings, are graph-ingest, objectstore and the rule processor.
- **Changing the policy of an existing consumer** is refused by the server; run in `notes/probe.md` at nats-server
  v2.15.3.

## Goals / Non-Goals

Goals: no configuration of these two components can make the server finish a message its component has not finished.
Non-goals: #1041, #1042, the port format, and replacing an existing consumer.

## Decisions

- **D1. Refuse in the two existing loops, on inputs only.** One condition beside each `consumer_name` refusal. A shared
  helper would be a new exported function in `component` for a three-line condition, and the rule processor's copy
  reads a different value (`StreamFacts`), so it is not smaller. An `ack_policy` on objectstore's `stored` output stays
  accepted, as it has no effect and refusing it would stop a working configuration.
- **D2. The old consumer stays the operator's to delete.** Start keeps failing on it, loudly, with the server's reason.
  Each README names the step and what is read again.

## How it is proved

| Behaviour | Test |
| --- | --- |
| graph-ingest refuses `all`, `none`; admits `explicit` and omitted | `TestConfigRefusesAckPolicy`, on `DeclarePorts`, `CreateGraphIngest`, `Validate` |
| objectstore the same; its output and core NATS input unchanged | `TestComponentRefusesAckPolicy`, on the declarer and the factory |
| the offline check reports it for both | `TestUnsafeAckPolicyRefused` in `composition` |
| two lanes, the second input finishes first | `TestIntegration_Settlement_LaterInputFinishesFirst` |
| a failed publish, then a message that succeeds | `TestFailedPublishStaysOwedAfterLaterSuccess` |

The two recovery tests read the server's own consumer state: with `explicit`, after the later message is acknowledged,
one message is still pending and the acknowledged-through position has not passed it. Each is shown able to fail by
running it once against `all` and `none`, with the refusal taken out. Examples suffice: the input is one value out of
four, and all four are tested.

## Risks

An operator who reads only the refusal message fixes the setting and meets the server's error at the next start. The
README and the release notes carry the second step.
