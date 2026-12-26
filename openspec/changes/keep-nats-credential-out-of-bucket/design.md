# Design: keep-nats-credential-out-of-bucket

Issue #1149. Base `17bd6116`; every `file:line` is at that commit.

## Context

- **Where it is stored.** `encodePush` adds the whole `nats` section (`config/manager.go:1202`). It runs at a first boot
  and when the file's `version` is newer.
- **Where it is read back.** `applyConfigKey` decodes a stored `nats` over the file's (`config/manager.go:908-918`), at
  `Start` and from the watch.
- **Who dials it.** Nothing in SemEngine dials the settings after `Start`. `docs/boot.md` step 2 and the smoke test
  connect from the file's before the manager exists, as they must: the manager needs a connected client.
- **Who shows it.** `handleKVQuery` and `handleKVWatch` open any bucket by name
  (`service/message_logger_http.go:338`, `service/message_logger_kv_watch.go:99`).
- **Consumers**, read at bbops `c24bc2e3`, semsource `c3e8d55d`, semteams `6d329c7f`, semboids `b152b66d`: all four connect
  before `NewConfigManager`, from a flag, the environment or the file. bbops already removes the credential first
  (`internal/host/runtime.go:202`). semsource warns when the file's `nats` differs from the one after `Start`
  (`cmd/semsource/config_drift.go:222`); outside its tests I found no place
  where it sets URLs there. A code search of these, semconnect, semmachina and semstreams-ui found no read of a
  configuration bucket through the message logger; semteams' documents read `AGENT_LOOPS` and `PERSONAS`.

Open pull request #1154 (`processor/rule`, `rule-actions`, `rule-definitions`) shares no file with this change. No order
is needed.

## Goals / Non-Goals

Goals: no push writes a server URL; the URLs in use after `Start` are the file's; the message logger does not open a
configuration bucket.
Non-goals: a credential in a component's or service's own settings, which is still stored; logins on the HTTP port (#84);
other ways to authenticate (#933); clearing old copies.

## Decisions

- **D1. The push leaves `urls` out.** `encodePush` stores a copy of the section with no URLs. `NATSConfig` keeps its
  shape: `Clone` and file loading use the same JSON names.
- **D2. A stored `nats` never changes the URLs.** `applyConfigKey` checks and decodes the value as today, so a value it
  refuses is still refused, then keeps the URLs it had. This gives one rule for old buckets, other writers and a changed
  password: the address of the server is not read from a bucket on that server.
- **D3. Ignored URLs are reported.** `Start` and the watch log a warning naming the bucket and the key, never the value.
  At `Start` it repeats until the key is purged.
- **D4. The message logger refuses the family, not one name.** A configuration bucket is any
  `semengine_config_<suffix>` (`graph/kvcatalog/kvcatalog.go`, `SpecFor`), so another deployment's bucket on the same
  server is refused too. The check follows the name check and precedes the lookup, so 403 says nothing about whether the
  bucket exists.

An older build reads a bucket written by this one: the missing `urls` keep the file's value (probe row 4 ran on the
base).

## How it is proved

| Behaviour | Test |
| --- | --- |
| first boot and newer file: no entry of the bucket holds the credential or a URL | integration, `user:password` in the file's URL |
| a second start at the same version has the file's URLs, and a new client connects with them | integration, on the fixture's own credential |
| stored URLs, present, `null` or empty, change nothing at `Start` or from the watch; other stored settings still apply | the existing tables of stored `nats` values, extended |
| the warning names bucket and key and not the URL | the same tests, reading the log |
| both message logger routes answer 403 for a member of the family, existing or not, and still read other buckets | unit beside the malformed-name test; integration over a real configuration bucket |

The inputs do not interact: a stored value either has URLs or not. Named examples suffice; no generated check.

## Risks

- `/message-logger/entries` shows what is published on the subjects an operator lists. One who lists `$KV.>` and has
  another program write a credential to the bucket would see it there. SemEngine itself no longer publishes one.
- A reader with NATS access to the bucket still sees old copies until the purge.
