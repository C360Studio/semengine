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
  `context.WithDeadlineCause`, whatever its budget, unless it is a cleanup limit; or a call named `Eventually`,
  `Eventuallyf`, `EventuallyWithT`, `EventuallyWithTf`, `Never` or `Neverf` on any receiver
- **THEN** it is a deadline call; a parent held in a variable counts, because the check does not follow assignments

#### Scenario: What counts as a cleanup limit

- **WHEN** the call's parent is `context.Background()`, `context.TODO()` or a `context.WithoutCancel(...)` call, and the
  call is inside a function literal passed to a `Cleanup` method or run by `defer`, inside a declared function whose name
  the package's test files use at least once and only there (called, deferred or passed to `Cleanup`), or, in a function
  with a `*testing.M` parameter, in the statement immediately following the direct assignment of that parameter's
  `Run()` result, in the same block
- **THEN** it is a cleanup limit and not a deadline call; an argument of a deferred call is evaluated in the test body,
  so a limit made there is a deadline call; a `*testing.M` parameter alone grants no exemption

#### Scenario: The hour fallback

- **WHEN** a direct JetStream call, a flush with a context or a fixture restart needs a deadline that cannot end before
  `go test -timeout`, and the test calls `probe.WithoutDefaultTimeout(t.Context())`
- **THEN** the call is not a deadline call; a `time.Hour` budget written in the test grants no exception

#### Scenario: What counts as failing the test

- **WHEN** the arm's body calls `Fatal`, `Fatalf`, `Error`, `Errorf`, `FailNow` or `Fail` on any receiver (`t`, `tb`,
  `b`, a testify suite), with or without arguments except a bare `Error()` (the error-string method on an `error`
  value), or a `require.` or `assert.` function, or a `Require()` method, anywhere in the arm's body up to the next
  `case`, `default` or the select's closing brace, including after a multiline string literal, and whether or not the
  called name is in grouping parentheses, as in `(t.Fatal)("slow")`
- **THEN** the arm is a violation; a body that only ends the select (a negative check: nothing arrived) is not

#### Scenario: Shapes outside the check

- **WHEN** a test stores `time.After(...)` in a variable and receives from that, bounds work that must finish
  inside a cleanup function, uses a deadline made in a file that is not a test file, or passes a duration to the call
  that waits, such as `nc.FlushTimeout(d)`
- **THEN** the check does not see it, and those shapes stay review work; a duration argument has the same type whether
  it limits a wait or sets an age or an interval, so only a list of function names could tell them apart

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

- **WHEN** a test file gains `context.WithTimeout(context.Background(), 30*time.Second)` inside a `t.Cleanup` function,
  or `probe.WithoutDefaultTimeout(t.Context())` anywhere
- **THEN** the contract test passes

#### Scenario: A cleanup root in a test body

- **WHEN** a test file in a package with no recorded count gains `context.WithTimeout(context.Background(), time.Second)`
  in a test's body
- **THEN** the contract test fails naming the package, the file and line, and the call

#### Scenario: A limit before and after m.Run()

- **WHEN** a function taking `m *testing.M` makes `context.WithTimeout(context.Background(), time.Minute)` once before
  `code := m.Run()` and once in the statement immediately following it
- **THEN** the contract test fails naming the line of the first and not the second

#### Scenario: A cleanup helper called from a test body

- **WHEN** a helper that makes such a limit is deferred by one test and called in the body of another
- **THEN** the contract test fails naming the line of the limit in the helper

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
