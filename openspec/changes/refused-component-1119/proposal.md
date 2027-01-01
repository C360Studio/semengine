# Proposal: refused-component-1119

Approved-by:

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

- **Inside one program** it cannot: component writes, component deletes and incoming changes wait for each other until
  the call is done. Two callers adding components that conflict get one success and one refusal, whatever the timing.
- **Another program on the same stored copy** can store a conflicting component in that moment. Both writes then
  succeed and the next start fails, as today. No consumer we read shares a stored copy between programs.

## What is refused now that was stored before

Every call refused before the write is one that returns an error today, after the write, apart from one rare case where
the component was wrong and already replaced (design, D1). What differs is that the component is no longer stored behind
that error. In three cases it was a usable one:

- **The fault is elsewhere**, such as a TLS certificate file that is missing for the moment. Today the component is
  stored and runs once the file is back. After this change the caller has to add it again.
- **Two components trade something only one may have**, such as a stream subject. Today both calls fail, yet both are
  stored and the next start works. After this change neither is stored; deleting one first, then adding both, works.
- **Another program has just removed the component it conflicts with**, and this one has not heard yet. Adding it again
  a moment later works.

SemSource, the one consumer whose product code calls this, stops at the first error and handles both outcomes.

## Who notices

No Go signature, setting or stored format changes. The error text for a refused component changes; no consumer we read
matches on it. A refused component stored before the upgrade stays and still stops the start; #646 gives it a repair.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A component is refused when the whole configuration with it would not pass, not only when the component itself is
  wrong** (recommended). That is what the next start checks, so an accepted component does not stop it. The other option
  checks the component alone: it keeps the three cases above, and a conflicting component still stops the next start.
- **Other configuration changes in the program wait while a component is stored** (recommended), as they already do for
  a delete: normally milliseconds, and up to five seconds when NATS does not answer. The other option does not wait, and
  two callers at once can still store a pair that stops the next start; in our trial they did so every time.
