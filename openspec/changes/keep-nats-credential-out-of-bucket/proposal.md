# Proposal: keep-nats-credential-out-of-bucket

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:0f109621c5bc

Track: `design` (adds Requirements to `config-manager` and `operator-surface`). Closes #1149. **Breaking**: stored
configuration and one HTTP answer. No gate file changes.

## Why

A configuration file can carry a NATS credential only inside a server URL: `nats://user:password@host:4222`. The first
boot copies the file's `nats` section into the configuration bucket, credential included. Where the message logger is
on, `GET /message-logger/kv/<bucket>` then shows it to anyone who can reach the HTTP port, with no login.

The owner ruled on 2026-12-26: stop storing the credential, stop the message logger showing it, and first show that a
start from stored settings still connects.

## Does a start from stored settings still connect?

Yes, if the bucket holds no server URLs at all; no, if it holds them with the credential cut out. Measured on a server
that needs a credential (`notes/probe.md`), by dialling the URLs the program is left with after `Start`:

| The bucket's `nats` holds | URLs after `Start` | Dialling them |
| --- | --- | --- |
| no URLs | the file's | connects |
| the URLs without the credential | the bucket's | refused: Authorization Violation |
| the URLs with a password since changed (today's behaviour) | the bucket's | refused: Authorization Violation |

SemEngine's own connection is safe either way: it is opened from the file's URLs before the bucket can be read.

## What changes

- `nats.urls` is never written to the bucket. The rest of `nats` (the JetStream settings) is stored as before.
- URLs already in a bucket are ignored. A warning says so, without printing them, whenever the value read has any. The
  file's URLs, or `SEMENGINE_NATS_URLS`, are always the ones in use.
- The message logger's two bucket routes answer 403 for any configuration bucket, present or absent. Requests refused
  today for a bad name, a bad pattern or a stopped logger keep their answers.

## Who notices

- **Anyone who reads `nats.urls` from the bucket** no longer finds it. No named consumer does.
- **A deployment that already stored a credential** must act: the old copy, and up to four earlier ones, stay in the
  bucket. Stop the program, run `nats kv purge <bucket> nats`, start it, and change the credential. The purge also
  drops the stored JetStream settings, so the file's apply. Raising the file's `version` alone is not enough: it ends
  the warning, but the earlier copies stay.
- **A user interface that shows the configuration bucket through the message logger** gets 403. No named consumer does.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Store no server URLs** (recommended). The other option stores them without the credential, so a reader still sees
  the hosts. A program that dials them is then refused, and one that compares its file with the settings after `Start`
  sees a difference at every boot. Cutting out a badly escaped password can also leave part of it behind.
- **Refuse the whole configuration bucket in the message logger** (recommended). The other option hides only the `nats`
  key. Component and service settings can hold secrets too, and the route has no login.
- **Leave clearing old copies to the operator** (recommended). The other option has `Start` purge a stored key that
  holds URLs. That deletes stored settings unasked, and the credential must be changed by hand anyway.
