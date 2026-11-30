# Review 1: fixes for the cross-agent review at 37b74f76

The review of record is Codex's REQUEST CHANGES on PR #816 (issue comment 7291591243), four findings.

## Finding 1 (BLOCKING): two packs could share one durable consumer

`consumerName("a-b", "c")` and `consumerName("a", "b-c")` were both `rule-a-b-c`. Kept: the name `rule-<pack
ID>-<port name>` that `design.md` D7 approves. Made unambiguous by refusing a `jetstream` input port name holding `-`
(`checkConsumerName`, `config.go`), which the declarer and construction both reach through `messageInput`. A pack ID
may hold `-` (`rulepack.ValidateID`); with a hyphen-free port name, the consumer name's last `-`-separated part is the
port name and the rest the pack ID, so no two packs' names are equal. D7's "construction refuses a port name that
cannot be in a consumer name" covers it; the spec delta names `-` and adds the scenario "Pack IDs that hold `-`".

Consumer measurement, before any change (plain read of the working trees, no writes): every JSON file under
`/Users/coby/Code/c360/semboids` and `/Users/coby/Code/c360/semteams` (1,644 parsed, `.git` and `node_modules`
skipped; semboids at 37dbdb088438a2601c8556d012ab2c33bec85da2, semteams at
c8571b341085c120bedd6b0a17e8ee2dfa8edfcc), scanning each component named `rule-processor`, `rule_processor` or `rule`
for its input ports: 71 input ports in all, `entity_states` (`kv-watch`) 69 times and `zone_events` (`nats`) twice.
No rule-processor `jetstream` input exists, so none holds `-`. A grep of their Go and YAML for a `jetstream` port
beside a rule processor found none. The refusal breaks no consumer configuration in either repository.

Tests, seen to fail at 37b74f76's behaviour, then pass:

- `TestDeclarePortsMatchesConstruction`, new row "a jetstream input whose name holds '-'" (port `zone-stream`): both
  the declarer and construction accepted it ("An error is expected but got nil").
- `FuzzDeclarePorts`: the oracle now fails any accepted `jetstream` input whose name holds `-`; the new seed (pack
  `a`, port `b-c`) failed as `seed#27`, "whose consumer name "rule-a-b-c" another pack's can equal".
- `TestHyphenatedPacksOneSubject` (integration): pack `a` with port `b-c` must be refused, naming the port and `'-'`;
  pack `a-b` port `c` on the rig's connection and pack `a` port `b_c` on a second connection each evaluate the one
  message once, through `rule-a-b-c` and `rule-a-b_c`. Failed at the refusal ("An error is expected but got nil").
- `task mutate:check`: the `-` check disabled in a copy of `config.go`, `TestDeclarePortsMatchesConstruction`
  expected at `processor_test.go:357`: detection.

## Finding 2 (HIGH): a panic after an action dropped its firing

The panic recovery in `evaluateRule` replaced the outcome with an empty step, so a product action that ran and then
panicked counted no firing and sent no notification, and earlier actions of the same evaluation were lost from the
result. Now `evaluateRule` gives the evaluation a flag (`evaluation.attempted`, carried on the execution context),
which `fireAction` sets just before it calls an action's handler, the same point `fireResult.attempted` counts from.
The flag outlives the panic unwind; the outcome keeps it (`ruleOutcome.attempted`) and `announceFirings` counts and
notifies from it. Unchanged: the panic still terminates the message as `panic`, the rules after it are evaluated,
and nothing is saved for the panicking rule. Entity and other callers of the record step pass no flag. `decide` still
reads `step.fired`: a panic terminates whatever the other outcomes, so its `partial` choice never sees a panicked
rule.

Tests:

- `TestSettlementByOutcome/panic` now has a `rule_events` output and checks, for the panicking rule and the rule after
  it, one firing each and one notification each (counted up to a marker the rig publishes after the termination
  advisory on the processor's connection). At 37b74f76's behaviour: firings for `panics` 0, expected 1; notifications
  `{"after": 1}`, expected `{"after": 1, "panics": 1}`.
- `TestPanicBeforeAnyActionIsNoFiring` (`message_path_integration_test.go`): no product code runs before a message
  rule's first action (lifecycle tokens are refused on message rules at construction), so the test makes the panic in
  the processor's own evaluation: `evaluateMessage` without a record store, for a keyed message, panics in the record
  read. Both rules' outcomes are panics and no firing is counted. It passed before the change, as nothing was ever
  counted on a panic; it guards against counting every panic.
- Mutation checks (`GOFLAGS=-tags=integration task mutate:check`, 3 + 3 + 1 runs each), both detections: the flag not
  kept on the panic path, expected `delivery_integration_test.go:664`; every panic counted as attempted, expected
  `message_path_integration_test.go:320`.

## Finding 3 (MEDIUM): the unkeyed text said every-N does not apply

`docs/configuration.md`, the `reportUnkeyed` Warn and the `evaluateMessage` and `reportUnkeyed` comments now say what
`design.md` D3 and `TestUnkeyedStoresNothing` show: a match runs `on_enter` every time and `on_exit` never;
`fire_every_n_events` above 1 never fires, as each count starts fresh; a cooldown never holds; and no cap binds, the
default cap of three included. `TestMessageKey/a message with no entity_id is named as such` now checks the Warn
says so; with `message_path.go` at e680054d (the old text) as the mutant it failed at
`message_path_integration_test.go:244` (`task mutate:check`, detection).

## Finding 4 (MEDIUM): "arrival order" was stronger than the code

`streamInput.accept` starts a helper goroutine per delivery, and the helper decodes and submits to the key's lane;
the pool keeps submission order, so a later delivery's helper can submit first. `docs/configuration.md` and the
`delivery.go` comment now promise only that messages of one key run one at a time, in the order they reach the
key's queue, which is not promised to be the order they were published or delivered in. No behaviour changed and no
test was added: the claim was narrowed, not a mechanism added.

`design.md:288` ("their order is arrival order, not publish order") is looser than the code in the same way. It is
approved, digest-locked text and is left as it is; the spec delta makes no order claim beyond "one at a time".
