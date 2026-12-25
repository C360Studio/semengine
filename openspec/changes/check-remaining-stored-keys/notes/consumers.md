# Notes: consumers searched

Searched on 2026-12-25 at the head of each `main`, in Go, Python, shell, TypeScript, JavaScript, Svelte, YAML, Makefile
and Markdown files, for the bucket's name, `config.BucketName` and quoted keys that start `nats.`, `model_registry.` or
`services.`; all text files were searched for `nats kv put`. Every `Put`, `Create` and `Update` call in a Go file that names the
bucket, and every call of `PutComponentToKV`, was then read.

| Repository | Commit | Writes to the configuration bucket |
| --- | --- | --- |
| semteams | `6d329c7f9410deb2d4cc1576657a7839c1b16a2a` | tests only: `cmd/semteams/boot_order_integration_test.go:71` puts `services.message-logger`, encoded from `types.ServiceConfig`, so its keys are lower case; `rule_restart_integration_test.go` puts a rule |
| semboids | `b152b66d159660f6c8e7eee6d0cf5f467dc7ed52` | none |
| semconnect | `d0d06e00bf05a545f30ceea798db1c2b1ee47d4f` | none; it still runs SemStreams |
| semsource | `3bc333a8adc812d2f12f178815e8fb8be2881632` | components, through `PutComponentToKV`, so the engine encodes them; its tests also put component entries, a `version` and a marker key directly |
| semmachina | `4812ac1d88c025a280e4a361b385e2f1ed632341` | `platform_identity` (`internal/boot/components.go:485`) |
| bbops | `20498f9656578b10d76a4180edb9fdaf4edab6ea` | tests only: component entries and a `version` |
