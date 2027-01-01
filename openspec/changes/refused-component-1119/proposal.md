# Proposal: refused-component-1119

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:3d0e093a9697

Track: `design`: it adds a requirement to `config-manager`. Package: `config`. Closes #1119. Design: `design.md`. No
gate file changes.

## Why

A program can add a component to the stored configuration while it runs, for the next start to pick up. SemEngine stores
the component first and checks it second. When the check refuses it, the program gets an error, but the component stays
stored, and the next start fails on it. The error that start gives suggests raising the file's `version`, which does not
help when the file has no such component.

## What changes

`PutComponentToKV` checks the whole configuration with the new component in it before it stores anything. If the check
refuses it, the call returns an error that says nothing was stored, and the stored copy and the one in memory are both
as they were. A write that fails still leaves memory untouched, as today.

## When the configuration changes between the check and the write

- **Through one Manager**, component puts, deletes and watcher updates wait for each other. With no other changes
  or write failures, two callers adding conflicting components get one success and one refusal.
- **A second Manager sharing the bucket**, even in the same program, can still store a conflicting component.
  Both writes can succeed and the next start can fail. No consumer we read shares a bucket between programs.

## What is refused now that was stored before

Today a component that fails validation after the write stays stored. Checking earlier also means a call can be
refused even if the problem would have cleared during the write (design, D1). Here are three cases where the
component can be usable despite the error.

- **The fault is elsewhere**, such as a TLS certificate file that is missing for the moment. Today the component is
  stored and runs once the file is back. After this change the caller has to add it again.
- **Two components trade something only one may have**, such as a stream subject. Today both calls fail, yet both are
  stored and the next start works. After this change neither is stored; deleting one first, then adding both, works.
- **Another writer has just removed the conflicting component** and this Manager has yet to see the deletion.
  Retry once the Manager has applied it.

SemSource, the one consumer whose product code calls this, stops at the first error and handles both outcomes.

## Who notices

No Go signature, setting or stored format changes. The error text for a refused component changes; no consumer we read
matches on it. A refused component stored before the upgrade stays and still stops the start; #646 gives it a repair.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A component is refused when the whole configuration with it would not pass, not only when the component itself is
  wrong** (recommended). This catches stream conflicts that would stop the next start. The other option
  checks the component alone: it keeps the three cases above, and a conflicting component still stops the next start.
- **Component puts, deletes and watcher updates on the same Manager wait while it stores a component** (recommended).
  The five-second limit on waiting for a NATS reply gives no upper bound on a stalled write. Without waiting, two
  callers can store a pair that stops the next start. In our trial they did so every time.
