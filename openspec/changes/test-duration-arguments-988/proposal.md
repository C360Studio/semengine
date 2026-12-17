# Proposal: test-duration-arguments-988

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:80c6c9a80f1f

Track: `quick`. It changes one Requirement ("No own deadlines in tests") in one capability (`harness-boundaries`) and
adds none. Closes #988.

## Why

A test can limit its own wait by passing a duration to the call that waits: `nc.FlushTimeout(d)`, a request's timeout.
A loaded machine then fails the test before the work is wrong. `TestNoOwnDeadlineInTests` does not count this form.

**Can the check see it without a list of functions? No.** A scan with Go's type information found 1,735 places where a
test passes a duration, to 117 functions and fields. Most are ages, intervals, time-to-live values or fake-clock steps.
The type is the same for `FlushTimeout(d)` and `MaxAge: d`, so only a list of names tells a wait from the rest. This
form stays with review, and `docs/testing.md` will say why.

## What changes

The places that limit a wait, by row of `docs/testing.md`, "Which form a wait takes" (listed in `notes/places.md`):

| Case | Places | Form |
| --- | --- | --- |
| The two stack-dump helpers in `natsfixture` (row 1) | 30 | the helpers lose the duration and wait under the caller's context |
| The call has a context form, or needs no limit (rows 1 to 3) | 33 | `FlushWithContext`, `NextMsgWithContext`, a request's context, a plain receive |
| Only a duration is possible: requests, clients, server start, fetches (row 3) | 193 | `time.Hour`, mostly by changing 7 shared constants |
| The same, already an hour | 26 | stays |
| The limit is what is tested, or a fake clock drives it (row 5) | 19 | stays, with the reason on the line above where a real clock runs |
| A limit the product applies (row 7) | 13 | stays |
| Connecting to the test NATS server (row 7) | 29 | stays: see the decisions |
| One short fetch in a loop with no limit of its own | 2 | stays |
| Nothing waits: a fake requester, or a call refused before it is sent | 67 | stays |

`within`, a `natsclient` test helper, takes a duration and ignores it; its 11 calls drop the argument. Before a limit
goes, the awaited call is read for a shorter limit of its own that would let wrong code pass.

**The check** gets one small fix: `isFailingCall` and `isRapidCheck` still miss a call in parentheses, such as
`(t.Fatal)("slow")`. Both will see it.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **No check for a duration argument.** Recommended: review only, for the reason above. Other option: a check with a
  list of about 15 names, which misses every new function until someone adds it.
- **The recount goes beyond the four lists in #988.** It found the same form in `gateway`, `pkg/fusion`, `metric`,
  `pkg/security`, `internal/tlsutil`, `natsclient/storagereport` and `processor/rule`. Recommended: fix those too,
  about 25 edits, so no follow-up issue is needed. Other option: only the listed packages.
- **Connecting keeps its 15 s.** It is the client's own connection setting, raised from 5 s, and `natsfixture.Open`
  applies 15 s anyway. Recommended: leave it. Other option: an hour in both.
- **A goroutine left behind now ends the run at `go test -timeout`**, which prints every stack, instead of failing one
  test after 10 to 60 s. Recommended: accept it; it is what the table's first row says. Other option: pass an hour.
- **One pull request.** Recommended: most edits change one argument or constant, and `natsclient` gets its own commit.
  Other option: `natsclient` second, as its own pull request.

## Impact

About 50 test files, `natsfixture/watchdelivery.go` (test harness), `testtext_test.go` and `docs/testing.md`; no product
code. No file is shared with #1064. No gate file changes: the repository has no `scripts/gate-files.sh`, so it defines
none.
