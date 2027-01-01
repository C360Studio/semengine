# Proposal: config-push-deletes-646

Approved-by:

Track: `design`: it adds two requirements to `config-manager` and changes two. Package: `config`. Closes #646. Design:
`design.md`. No gate file changes.

## Why

A deployment keeps a stored copy of its configuration in NATS. To change it, an operator edits the file, raises its
`version` and restarts. SemEngine writes the file over the stored copy, but never removes what the file no longer has. A
component the operator took out is gone for one start and runs again from the next. So do a service and the model
registry, which a program has no call to remove. SemSource works around it for components only.

## What changes

When a start finds the file newer, it also removes the stored services, components and model registry the file lacks.
It first logs one warning that names each entry. A start with an equal or older file removes nothing, as today.

## What it means for a component added while the program ran

- **Today:** a component added with `PutComponentToKV` and never written to the file is missing from the start that
  takes the newer file, and returns at the next start. Nothing in the log says either.
- **After:** it is missing from that start and stays away. To keep it, add it to the file before raising `version`.
- **Who loses something:** a program or person who adds components this way and relied on the return. Of the consumers,
  only SemSource's product code calls it. It already removes such components after a newer file; its README says so.
- **Getting it back:** the warning gives the name, and the key's history in NATS still holds the last value until later
  writes to that key push it out. Put it in the file and raise `version` again.

## When something interrupts it, or another program shares the stored copy

- **A start that stops halfway** leaves the old `version` stored, with some entries new or removed. The next start with
  the same file repeats the whole step and ends correct. Going back to the old file instead runs the mixture, as it can
  today, until that file's `version` is raised.
- **A second program that is running** keeps running what it started with, while its view of the stored configuration
  loses the removed entries. Its next start follows the usual version rule.
- **Two programs with different files on one stored copy** overwrite each other today; now the newer file also removes
  the other's entries. No consumer we read ships that way: each has its own `platform` names.

## Who notices

No Go signature, accepted setting or stored format changes. The first start after upgrading can remove entries if the
file already wins the version comparison. A missing stored version or one that fails to decode as a string counts as
`0.0.0`. Before that start, and before raising the file's version, copy any stored entries you want to keep into the
file. The first newer-file push also clears what earlier pushes left. SemSource can drop its workaround. One of its
tests will fail.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A newer file removes everything it lacks, also what was added while the program ran** (recommended). The file then
  means what it says. One other option keeps such additions: it needs a new mark on each stored entry, and older ones
  stay ambiguous. The other gives programs calls to remove services and the model registry, and each then repeats
  SemSource's workaround, with its gap after an interrupted start.
- **It is always on** (recommended). The other option is a switch, off by default: programs that miss it keep the fault.
- **Only services, components and the model registry are removed** (recommended). Stored rules, the deployment's
  identity and unknown keys stay. The other option clears unknown keys too, which could be another owner's data.
- **The removal comes before the new `version` is stored, with one warning first** (recommended), so the next start
  repeats an interrupted one. Other options: one all-or-nothing write, which existing stored copies are not set up for;
  or an information line, which operators may not watch.
- **A removal that fails stops the start, naming the entry** (recommended), as a failed write does today. The other
  option logs it and goes on, and the entry returns at the next start.
