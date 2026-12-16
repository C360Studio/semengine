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
  Each README gives the checks first, then the step: where the replacement starts reading, the stream's retention, the
  work the old consumer has not finished, and the publishers. No migration code, and late writes stay as they are.
- **What deleting the consumer does to the stream.** With `limits` retention, nothing. With `interest`, the server drops
  each message no remaining consumer still needs, so the old consumer's unfinished messages go, and a message published
  while no consumer wants it is acknowledged and not kept. Another application's consumer does not protect a message it
  has already acknowledged. A second durable consumer on the same subject, `explicit` and reading from the beginning,
  made before the deletion and never read, keeps both until the replacement exists. All of this was run
  (`notes/probe-interest.md`). A `workqueue` stream refuses `all` and `none` itself, so no such consumer exists there.
- **What `deliver_policy: new` does.** The replacement skips everything already in the stream, unread or not.
- **What reading again does in graph-ingest.** The applied-sequence record holds one sequence per entity and stream
  generation, the newest applied. An input at that sequence is skipped; an older one is applied late
  (`processor/graph-ingest/keyed_ingest.go:102-110`, `:307-327`). So if input 1 set a fact, the entity was deleted, and
  input 2 created it again without that fact, reading both again stores the fact from input 1 and then skips input 2
  (`processor/graph-ingest/README.md:67-74` declares this for any late input). If the entity is absent, a late input is
  dropped.
- **What it does in objectstore.** It keeps no record of what it stored, so each body is stored under a new key and its
  reference published again.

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

An operator who reads only the refusal message fixes the setting and meets the server's error at the next start. One who
then deletes the consumer without reading further loses unfinished messages on an `interest` stream. The READMEs and
the release notes put the checks before the deletion; nothing in the engine enforces them.
