# process-host

## MODIFIED Requirements

### Requirement: Helper process from the test binary

`internal/harness/prochost` SHALL start a child process by re-executing the running test binary with a named helper
selected through an environment marker, in its own process group, with stdout and stderr captured in files under the
test's temporary directory. What the helper writes through `prochost.Stderr()` SHALL go to its local stderr file
first; the helper SHALL then attempt the copy to the stderr the test binary was given itself.

#### Scenario: Helper is started

- **WHEN** a test starts the helper named by the marker
- **THEN** a child process exists in its own process group and its output is written under the test's temporary
  directory, and into the test log when the test fails

#### Scenario: A helper's line outlives its test process

- **WHEN** a helper writes a line through `prochost.Stderr()` after its test process ended without running cleanups
- **THEN** the helper records the line in its local stderr file first and attempts the inherited copy itself. If the
  copy completes successfully before the helper exits, the test binary's stderr holds the line too. A pending copy
  may be lost at exit.

### Requirement: A helper that exits on its own says why

When its test process ends, a helper SHALL write a line naming the reason to its local stderr file first, attempt
the inherited copy itself, and exit with a non-zero status. It SHALL allow up to two seconds for the inherited copy:
a working destination receives the line if the write completes in that interval, and pending inherited writes may
be lost at exit.

#### Scenario: The exit line

- **WHEN** the test process ends and its helper exits on its own
- **THEN** the local stderr file holds the reason and the exit status is nonzero. The test binary's stderr also holds
  the reason if the inherited write succeeds within the two-second window. A pending copy may be lost at exit.

#### Scenario: The test binary's stderr is a full pipe nobody reads

- **WHEN** the test process ends while the stderr it was given is a pipe that is full and no longer read, with or
  without a write through `prochost.Stderr()` already waiting on that pipe
- **THEN** the helper's pid is gone within the test's failure bound, and its stderr holds a line naming the reason
