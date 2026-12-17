# Delta: harness-boundaries

## MODIFIED Requirements

### Requirement: No own deadlines in tests

No `*_test.go` file SHALL contain a failing timer arm or a deadline call unless the line above is a comment
`// Own deadline: <reason>`; `go test -timeout` is the one deadline for work that must finish. Timer arms SHALL have
no baseline. Deadline calls without the comment SHALL be held to a count per package directory in
`internal/harness/contract/owndeadline_record_test.go`, failing when a package has more or fewer. The check SHALL fail
when it scanned no test file.

#### Scenario: What counts as a timer arm

- **WHEN** a `select` arm is `case <-time.After(...)` or `case <-<name>.C:` (a timer's channel)
- **THEN** it is a timer arm; it is a violation only when its body fails the test

#### Scenario: What counts as a deadline call

- **WHEN** a call is `context.WithTimeout`, `context.WithDeadline`, `context.WithTimeoutCause` or
  `context.WithDeadlineCause` whose parent is not `context.Background()`, `context.TODO()` or a
  `context.WithoutCancel(...)` call, whatever its budget; or a call named `Eventually`, `Eventuallyf`,
  `EventuallyWithT`, `EventuallyWithTf`, `Never` or `Neverf` on any receiver
- **THEN** it is a deadline call; a parent held in a variable counts, because the check does not follow assignments

#### Scenario: The hour fallback

- **WHEN** a direct JetStream call, a flush with a context or a fixture restart needs a deadline that cannot end before
  `go test -timeout`, and the test calls `probe.WithoutDefaultTimeout(t.Context())`
- **THEN** the call is not a deadline call; a `time.Hour` budget written in the test grants no exception

#### Scenario: What counts as failing the test

- **WHEN** the arm's body calls `Fatal`, `Fatalf`, `Error`, `Errorf`, `FailNow` or `Fail` on any receiver (`t`, `tb`,
  `b`, a testify suite), with or without arguments except a bare `Error()` (the error-string method on an `error`
  value), or a `require.` or `assert.` function, or a `Require()` method, anywhere in the arm's body up to the next
  `case`, `default` or the select's closing brace, including after a multiline string literal
- **THEN** the arm is a violation; a body that only ends the select (a negative check: nothing arrived) is not

#### Scenario: Shapes outside the check

- **WHEN** a test stores `time.After(...)` in a variable and receives from that, bounds work that must finish with a
  deadline on `context.Background()`, `context.TODO()` or a `context.WithoutCancel(...)` call, uses a deadline made in
  a file that is not a test file, or calls a helper that takes a duration bound
- **THEN** the check does not see it, and those shapes stay review work

#### Scenario: A test fails on its own deadline

- **WHEN** a test file gains `case <-time.After(10 * time.Second):` followed by `t.Fatal("timed out")`
- **THEN** the contract test fails naming the file and line

#### Scenario: A negative check keeps its timer

- **WHEN** a test file gains `case <-time.After(200 * time.Millisecond):` whose body only ends the select, with the
  failing call in the other arm
- **THEN** the contract test passes

#### Scenario: A deadline a test must own

- **WHEN** the line above the arm is `// Own deadline: Stop must return before the fixture's own 30 s cleanup budget`
- **THEN** the contract test passes

#### Scenario: A new context deadline on the test's context

- **WHEN** a test file in a package with no recorded count gains
  `ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)`
- **THEN** the contract test fails naming the package, the file and line, and `context.WithTimeout`

#### Scenario: A new polling call

- **WHEN** a test file in a package with no recorded count gains `require.Eventually(t, done, time.Second, time.Millisecond)`
- **THEN** the contract test fails naming the package, the file and line, and `Eventually`

#### Scenario: A cleanup deadline and the hour fallback

- **WHEN** a test file gains `context.WithTimeout(context.Background(), 30*time.Second)` or
  `probe.WithoutDefaultTimeout(t.Context())`
- **THEN** the contract test passes

#### Scenario: A bare hour on the test's context

- **WHEN** a test file in a package with no recorded count gains `context.WithTimeout(t.Context(), time.Hour)` or
  `context.WithDeadline(t.Context(), time.Now().Add(time.Hour))`
- **THEN** the contract test fails naming the package, the file and line, and the call

#### Scenario: A short budget that mentions an hour

- **WHEN** a test file in a package with no recorded count gains
  `context.WithTimeout(t.Context(), min(2*time.Second, time.Hour))` or
  `context.WithTimeoutCause(t.Context(), 2*time.Second, fmt.Errorf("expected %v", time.Hour))`
- **THEN** the contract test fails naming the package, the file and line, and the call

#### Scenario: A package's count rises

- **WHEN** a package recorded at 1 has two deadline calls without the comment
- **THEN** the contract test fails naming the package, both counts and each call

#### Scenario: A package's count falls and the record is not lowered

- **WHEN** a change removes or marks one of a recorded package's deadline calls and leaves its count unchanged
- **THEN** the contract test fails naming the package and the count to record

#### Scenario: Nothing scanned

- **WHEN** the check is given a tree with no `*_test.go` file
- **THEN** the contract test fails saying it scanned no test file
