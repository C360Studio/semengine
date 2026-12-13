# process-host

## MODIFIED Requirements

### Requirement: Helper process from the test binary

`internal/harness/prochost` SHALL start a child process by re-executing the running test binary with a named helper
selected through an environment marker, in its own process group, with stdout and stderr captured in files under the
test's temporary directory. What the helper writes through `prochost.Stderr()` SHALL go to its stderr file and,
written by the helper itself, to the stderr the test binary was given.

#### Scenario: Helper is started

- **WHEN** a test starts the helper named by the marker
- **THEN** a child process exists in its own process group and its output is written under the test's temporary
  directory, and into the test log when the test fails

#### Scenario: A helper's line outlives its test process

- **WHEN** a helper writes a line through `prochost.Stderr()` after its test process ended without running its
  cleanups, as the `-timeout` alarm's panic ends it
- **THEN** the line is in the helper's stderr file and in the stderr the test binary was given

### Requirement: A helper that exits on its own says why

When a helper exits because its test process ended, it SHALL write a line naming the reason to its stderr, then to
the stderr the test binary was given, and SHALL exit with a non-zero status. It SHALL wait for the second copy no
longer than a fixed bound, so a stderr that is not read cannot keep it running.

#### Scenario: The exit line

- **WHEN** the test process ends and its helper exits on its own
- **THEN** the helper's stderr and the stderr the test binary was given each hold a line naming the reason, and its
  exit status is non-zero

#### Scenario: The test binary's stderr is a full pipe nobody reads

- **WHEN** the test process ends while the stderr it was given is a pipe that is full and no longer read, with or
  without a write through `prochost.Stderr()` already waiting on that pipe
- **THEN** the helper's pid is gone within the test's failure bound, and its stderr holds a line naming the reason
