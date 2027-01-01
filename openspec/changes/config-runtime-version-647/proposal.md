# Proposal: config-runtime-version-647

Approved-by:

Track: `design`: it adds a requirement to `config-manager`. Package: `config`. Closes #647. Design: `design.md`. No gate
file changes.

## Why

A program can change the stored configuration while it runs. The stored `version` does not move, so nothing records that
the stored copy is now ahead of the file. SemSource wants an accepted change to count as a newer version: the owner
ruled so for it (C360Studio/semsource#266), and it cannot do that itself.

## What changes

A new call, `AdvanceVersion(ctx)`, raises the stored version by one patch, for example from `3.1.0` to `3.1.1`. A
program calls it once after a change it accepted. At the next start the unchanged file is older, so the stored copy is
used, as today, and the existing warning says so at every start until the file is raised. That warning will also say
that a newer file removes stored entries it lacks.

## What this does not do

- **It does not protect a runtime change from a raised file.** The issue's example still ends the same way: `3.1.0` is
  newer than `3.0.1`, so the file wins. After #646 a warning names the additions that are removed. A stored value the
  file overwrites, or a deleted component the file brings back, is still not named.
- **SemSource gains a record and a warning, not a different winner**, since its file versions always end in `.0`.

## Who notices

Without the call, only the text of the older-file warning changes. No existing signature, setting or stored format
changes. For a program that makes the call:

- **An operator who raises the file by one patch** can lose the edit. After one advance the versions are equal, and the
  only log line is at debug level; after more, the file is older and a warning says so. Raise the minor number instead.
- **A program that changes components often** can call once per batch. Each call is one more read and write.
- **A stored version that is missing or is not a semantic version** is left alone and the call returns an error. A
  missing or undecodable one counts as `0.0.0`, so a file with a version still wins and removes runtime additions.
- **A second program on the same stored copy** finds its own file older too. Two calls at once do not undo each other.

## If it is interrupted

- **Change stored, version not:** as today. The same file keeps the change. Calling again is safe.
- **Version stored, change not** (only if called in the wrong order): a file raised by one patch is ignored for nothing.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The program says when the version moves** (recommended). Moving it on every component write, as the issue first
  asks, makes one-patch file edits lose in programs that never chose this, and makes SemSource warn after ordinary
  discovery of a branch. Doing nothing is also sound: no start picks a different copy for SemSource, but its request and
  the ruling behind it stay unmet.
- **The patch number moves by one, and such a program's file is raised by its minor or major number** (recommended).
  The other option is a separate marker, which the version comparison would not see.
- **A version that cannot be raised is refused, not replaced** (recommended). The other option starts from `0.0.0`,
  which would report success while any normal file still wins.
- **The warning for an older file says what raising it removes** (recommended). The other option leaves its text, which
  tells an operator to raise the file and not what that costs.
