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
