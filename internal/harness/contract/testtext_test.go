package contract

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// harness-boundaries › "No sleeps in tests": no *_test.go file and no Go file under
// internal/harness/ contains a sleep call. There is no baseline, allowlist or inline marker. The
// check matches text, so a renamed time import or a wait built from a timer is outside it; the
// literal is assembled at run time so this file does not contain what it forbids.
var sleepLiteral = "time" + ".Sleep"

func TestNoSleepsInTests(t *testing.T) {
	root := repoRoot(t)
	requireNoViolations(t, "sleep", sleepViolations(t, root, repoFiles(t, root)))
}

func TestNoSleepsInTestsSensitivity(t *testing.T) {
	clean := map[string]string{
		"x/x_test.go": "package x\n\nvar d = time.Millisecond\n",
		// Production code outside the harness may wait; the rule is for tests and harness code.
		"x/x.go": "package x\n\nfunc f() { " + sleepLiteral + "(1) }\n",
	}
	root, files := writeTree(t, clean)
	requireNoViolations(t, "clean fixture", sleepViolations(t, root, files))

	for _, tc := range []struct {
		name  string
		tree  map[string]string
		wants []string
	}{
		{"sleep in a test file", map[string]string{
			"x/x_test.go": "package x\n\nfunc TestX(t *testing.T) {\n\t" + sleepLiteral + "(10 * time.Millisecond)\n}\n",
		}, []string{"x/x_test.go:4", sleepLiteral}},
		{"sleep in harness code", map[string]string{
			"x/x_test.go":                "package x\n",
			"internal/harness/h/wait.go": "package h\n\nfunc wait() {\n\t" + sleepLiteral + "(time.Second)\n}\n",
		}, []string{"internal/harness/h/wait.go:4", sleepLiteral}},
		{"no test file", map[string]string{"x/x.go": "package x\n"}, []string{"scanned no test file"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, files := writeTree(t, tc.tree)
			requireViolation(t, sleepViolations(t, root, files), tc.wants...)
		})
	}
}

// sleepViolations scans every *_test.go file and every Go file under internal/harness/.
func sleepViolations(t *testing.T, root string, files []string) []string {
	t.Helper()
	inScope := func(name string) bool {
		return strings.HasSuffix(name, ".go") && strings.HasPrefix(name, "internal/harness/")
	}
	return scanTestText(t, root, files, inScope, func(line string) string {
		if strings.Contains(line, sleepLiteral) {
			return "`" + sleepLiteral + "`; wait on a channel, callback or synctest bubble instead"
		}
		return ""
	})
}

// scanTestText applies match to every line of every *_test.go file and of every other file
// alsoScan accepts, and reports each non-empty result as file:line. A scan that read no test file
// is itself a violation: a check that matched nothing because it saw nothing is not a pass.
func scanTestText(t *testing.T, root string, files []string, alsoScan func(string) bool, match func(string) string) []string {
	t.Helper()
	var violations []string
	tests := 0
	for _, name := range files {
		isTest := strings.HasSuffix(name, "_test.go")
		if isTest {
			tests++
		}
		if !isTest && (alsoScan == nil || !alsoScan(name)) {
			continue
		}
		for i, line := range readLines(t, root, name) {
			if why := match(line); why != "" {
				violations = append(violations, fmt.Sprintf("%s:%d: %s", name, i+1, why))
			}
		}
	}
	if tests == 0 {
		violations = append(violations, fmt.Sprintf("scanned no test file among %d file(s)", len(files)))
	}
	return violations
}

// harness-boundaries › "No own deadlines in tests": no select arm in a *_test.go file that
// receives from a timer, <-time.After(...) or <-<name>.C with any dotted name before .C (a
// time.NewTimer channel, such as s.timer.C), has a body that fails the test, unless the line above
// the arm is a comment beginning "// Own deadline:" followed by a reason; go test -timeout is the
// one deadline. The check parses each file. A failing call is Fatal, Fatalf, Error, Errorf, Fail or
// FailNow on any receiver, with or without arguments, except a bare Error(), the method of an error
// value (so t.Error() with no argument is missed); or any require. or assert. call, or a Require()
// method. The same comment admits a deadline call (ownDeadlineCall): each package's unmarked calls
// must equal its count in ownDeadlineRecord, so none is added and a removal lowers the record.
// cleanupLimits says which deadlines bound a cleanup and are not counted. A
// time.After kept in a variable, a deadline made outside a test file, and a duration passed to the
// call that waits are outside it. A file that does not parse is a violation. The arm texts in the
// fixtures are assembled so this file contains none.
var (
	ownDeadlineArm  = "case <-time." + "After("
	failingCalls    = map[string]bool{"Fatal": true, "Fatalf": true, "Error": true, "Errorf": true, "Fail": true, "FailNow": true}
	ownDeadlineNote = "// Own deadline:"

	contextDeadlines = map[string]bool{"WithTimeout": true, "WithDeadline": true, "WithTimeoutCause": true, "WithDeadlineCause": true}
	cleanupRoots     = map[string]bool{"Background": true, "TODO": true, "WithoutCancel": true}
	pollCalls        = map[string]bool{"Eventually": true, "Eventuallyf": true, "EventuallyWithT": true, "EventuallyWithTf": true, "Never": true, "Neverf": true}
)

func TestNoOwnDeadlineInTests(t *testing.T) {
	root := repoRoot(t)
	requireNoViolations(t, "own deadline", ownDeadlineViolations(t, root, repoFiles(t, root), ownDeadlineRecord))
}

func TestNoOwnDeadlineInTestsSensitivity(t *testing.T) {
	test := func(body string) map[string]string {
		return map[string]string{"x/x_test.go": "package x\n\nfunc TestX(t *testing.T) {\n" + body + "}\n"}
	}
	clean := map[string]string{
		// A negative check: the timer arm only ends the select; the failing call is in the other arm.
		"x/x_test.go": "package x\n\nfunc TestX(t *testing.T) {\n\tselect {\n\tcase <-c:\n\t\tt.Fatal(\"unexpected\")\n" +
			"\t" + ownDeadlineArm + "200 * time.Millisecond):\n\t\tt.Log(err.Error())\n\t}\n" +
			"\tselect {\n\t" + ownDeadlineNote + " Stop must return before the fixture's own 30 s cleanup budget\n" +
			"\t" + ownDeadlineArm + "time.Second):\n\t\tt.Fatal(\"Stop did not return\")\n\tcase <-done:\n\t}\n" +
			"\tselect {\n\tcase <-c:\n\t\tt.Fatal(\"unexpected\")\n\t" + "case <-timer." + "C:\n\t}\n" +
			// The failing call belongs to the arm after the timer arm, a case or a default.
			"\tselect {\n\t" + ownDeadlineArm + "d):\n\t\tt.Log(\"{\")\n\tcase <-c:\n\t\tt.Fatal(\"unexpected\")\n\t}\n" +
			"\tselect {\n\t" + "case <-s.timer." + "C:\n\tdefault:\n\t\tt.Fail()\n\t}\n" +
			// A grouped receive with a reason above it is allowed like its plain form.
			"\tselect {\n\t" + ownDeadlineNote + " the deadline is the behaviour under test\n\t" + "case (<-timer." + "C):\n\t\tt.Fatal(\"x\")\n\t}\n" +
			"\tselect {\n\t" + ownDeadlineNote + " the deadline is the behaviour under test\n\t" + "case (<-time." + "After(d)):\n\t\tt.Fatal(\"x\")\n\t}\n" +
			"\t// A comment naming " + ownDeadlineArm + "x) is not an arm; t.Fatal(\"x\")\n}\n",
		// Production code is outside the rule.
		"x/x.go": "package x\n\nfunc f() {\n\tselect {\n\t" + ownDeadlineArm + "d):\n\t\trequire.Fail(nil, \"x\")\n\t}\n}\n",
	}
	root, files := writeTree(t, clean)
	requireNoViolations(t, "clean fixture", ownDeadlineViolations(t, root, files, nil))

	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"fatal on its own deadline", "\tselect {\n\tcase <-done:\n\t" + ownDeadlineArm + "10 * time.Second):\n\t\tt.Fatal(\"timed out\")\n\t}\n", "x/x_test.go:6"},
		{"errorf in a block", "\tselect {\n\t" + ownDeadlineArm + "time.Second): {\n\t\tt.Errorf(\"slow\")\n\t}\n\tcase <-done:\n\t}\n", "x/x_test.go:5"},
		{"timer channel arm fails", "\tselect {\n\t" + "case <-timer." + "C:\n\t\tt.Fatal(\"timed out\")\n\t}\n", "x/x_test.go:5"},
		{"bare fail", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\tt.Fail()\n\t}\n", "x/x_test.go:5"},
		{"brace in a string before the failing call", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\tt.Logf(\"want }\")\n\t\tt.Fatal(\"slow\")\n\t}\n", "x/x_test.go:5"},
		{"selector timer channel", "\tselect {\n\t" + "case <-s.timer." + "C:\n\t\tt.Fatal(\"timed out\")\n\t}\n", "x/x_test.go:5"},
		// gofmt keeps grouping parentheses, so each grouped spelling must be refused like its plain form.
		{"grouped callee", "\tselect {\n\t" + "case <-(time." + "After)(d):\n\t\tt.Fatal(\"timed out\")\n\t}\n", "x/x_test.go:5"},
		{"grouped call", "\tselect {\n\t" + "case <-(time." + "After(d)):\n\t\tt.Fatal(\"timed out\")\n\t}\n", "x/x_test.go:5"},
		{"grouped timer channel", "\tselect {\n\t" + "case <-(timer." + "C):\n\t\tt.Fatal(\"timed out\")\n\t}\n", "x/x_test.go:5"},
		{"grouped selector timer channel", "\tselect {\n\t" + "case <-(s.timer)." + "C:\n\t\tt.Fatal(\"timed out\")\n\t}\n", "x/x_test.go:5"},
		{"doubly grouped timer name", "\tselect {\n\t" + "case <-((timer))." + "C:\n\t\tt.Fatal(\"timed out\")\n\t}\n", "x/x_test.go:5"},
		{"grouped timer channel receive", "\tselect {\n\t" + "case (<-timer." + "C):\n\t\tt.Fatal(\"timed out\")\n\t}\n", "x/x_test.go:5"},
		{"grouped time.After receive", "\tselect {\n\t" + "case (<-time." + "After(d)):\n\t\tt.Fatal(\"timed out\")\n\t}\n", "x/x_test.go:5"},
		{"assert call", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\tassert.True(t, false)\n\t}\n", "x/x_test.go:5"},
		{"suite fail", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\ts.Fail(\"slow\")\n\t}\n", "x/x_test.go:5"},
		{"helper fatalf", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\ttb.Fatalf(\"slow\")\n\t}\n", "x/x_test.go:5"},
		{"suite require", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\ts.Require().NoError(err)\n\t}\n", "x/x_test.go:5"},
		{"require call", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\trequire.FailNow(t, \"slow\")\n\t}\n", "x/x_test.go:5"},
		{"fail after a nested select", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\tselect {\n\t\tcase <-c:\n\t\tdefault:\n\t\t}\n\t\tt.FailNow()\n\t}\n", "x/x_test.go:5"},
		{"other comment above", "\tselect {\n\t// Waits for done.\n\t" + ownDeadlineArm + "time.Second):\n\t\tt.Fatalf(\"slow\")\n\t}\n", "x/x_test.go:6"},
		{"bare fatal", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\tt.Fatal()\n\t}\n", "x/x_test.go:5"},
		{"brace in a multiline raw string before the failing call", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\tt.Log(`state:\n}\n`)\n\t\tt.Fatal(\"slow\")\n\t}\n", "x/x_test.go:5"},
		{"grouped failing callee", "\tselect {\n\t" + ownDeadlineArm + "time.Second):\n\t\t(t.Fatal)(\"slow\")\n\t}\n", "x/x_test.go:5"},
		{"empty reason", "\tselect {\n\t" + ownDeadlineNote + "   \n\t" + ownDeadlineArm + "time.Second):\n\t\tt.Error(\"slow\")\n\t}\n", "x/x_test.go:6"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, files := writeTree(t, test(tc.body))
			requireViolation(t, ownDeadlineViolations(t, root, files, nil), tc.want, ownDeadlineNote)
		})
	}
	t.Run("unparsable file", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{"x/x_test.go": "package x\n\nfunc f() {\n"})
		requireViolation(t, ownDeadlineViolations(t, root, files, nil), "x/x_test.go", "parse")
	})
	t.Run("no test file", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{"x/x.go": "package x\n"})
		requireViolation(t, ownDeadlineViolations(t, root, files, nil), "scanned no test file")
	})
}

func TestNoOwnDeadlineCallsSensitivity(t *testing.T) {
	test := func(body string) map[string]string {
		return map[string]string{"x/x_test.go": "package x\n\nfunc TestX(t *testing.T) {\n" + body + "}\n"}
	}
	clean := test(
		// Cleanup roots: t.Context() is already cancelled when cleanup runs.
		"\tt.Cleanup(func() {\n" +
			"\t\tc1, cancel1 := context.WithTimeout(context.Background(), 30*time.Second)\n" +
			"\t\tc2, cancel2 := context.WithTimeout(context.TODO(), time.Second)\n" +
			"\t\tc3, cancel3 := context.WithTimeout(context.WithoutCancel(t.Context()), time.Second)\n" +
			// Grouping parentheses change nothing.
			"\t\tc10, cancel10 := context.WithTimeout((context.Background()), time.Second)\n" +
			"\t\tc11, cancel11 := context.WithTimeout((context.WithoutCancel)(t.Context()), time.Second)\n" +
			"\t})\n" +
			"\tdefer func() {\n\t\tc12, cancel12 := context.WithTimeout(context.Background(), time.Second)\n\t}()\n" +
			// The helper's hour cannot end before go test -timeout.
			"\tc4, cancel4 := probe.WithoutDefaultTimeout(t.Context())\n" +
			"\t" + ownDeadlineNote + " a synctest bubble's fake clock\n" +
			"\tc5, cancel5 := context.WithTimeout(t.Context(), time.Hour)\n" +
			"\t" + ownDeadlineNote + " the deadline is the behaviour under test\n" +
			"\tc6, cancel6 := context.WithTimeout(t.Context(), time.Millisecond)\n" +
			"\t" + ownDeadlineNote + " a synctest bubble's fake clock\n" +
			"\trequire.Eventually(t, done, time.Second, time.Millisecond)\n" +
			// Another package's call of the same name, and a name in a string, are not deadlines.
			"\tother.WithTimeout(t.Context(), time.Second)\n\tt.Log(\"require.Eventually(t, f, d, d)\")\n")
	// Production code is outside the rule.
	clean["x/x.go"] = "package x\n\nfunc f(ctx context.Context) {\n\tcontext.WithTimeout(ctx, time.Second)\n}\n"
	root, files := writeTree(t, clean)
	requireNoViolations(t, "clean fixture", ownDeadlineViolations(t, root, files, nil))

	for _, tc := range []struct {
		name, body, spelling string
	}{
		{"timeout on the test context", "\tctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)\n", "context.WithTimeout"},
		{"deadline on a context variable", "\tctx, cancel := context.WithDeadline(ctx, time.Now().Add(time.Minute))\n", "context.WithDeadline"},
		{"timeout cause", "\tctx, cancel := context.WithTimeoutCause(b.Context(), time.Second, errSlow)\n", "context.WithTimeoutCause"},
		{"deadline cause", "\tctx, cancel := context.WithDeadlineCause(parent, at, errSlow)\n", "context.WithDeadlineCause"},
		{"require eventually", "\trequire.Eventually(t, done, time.Second, time.Millisecond)\n", "Eventually"},
		{"assert eventually", "\tassert.Eventually(t, done, time.Second, time.Millisecond)\n", "Eventually"},
		{"require never", "\trequire.Never(t, done, time.Second, time.Millisecond)\n", "Never"},
		{"assert never", "\tassert.Never(t, done, time.Second, time.Millisecond)\n", "Never"},
		{"suite eventually with t", "\ts.EventuallyWithT(func(c *assert.CollectT) {}, time.Second, time.Millisecond)\n", "EventuallyWithT"},
		{"formatted never", "\tr.Neverf(done, time.Second, time.Millisecond, \"%s\", x)\n", "Neverf"},
		{"formatted eventually", "\trequire.Eventuallyf(t, done, time.Second, time.Millisecond, \"%s\", x)\n", "Eventuallyf"},
		{"formatted eventually with t", "\tassert.EventuallyWithTf(t, f, time.Second, time.Millisecond, \"%s\", x)\n", "EventuallyWithTf"},
		{"parenthesized timeout", "\tctx, cancel := (context.WithTimeout)(t.Context(), time.Second)\n", "context.WithTimeout"},
		{"parenthesized poll", "\t(require.Never)(t, done, time.Second, time.Millisecond)\n", "Never"},
		{"parenthesized short budget", "\tctx, cancel := context.WithTimeout(t.Context(), (2 * time.Second))\n", "context.WithTimeout"},
		{"parenthesized test context", "\tctx, cancel := context.WithTimeout((t.Context()), time.Second)\n", "context.WithTimeout"},
		{"hour inside a shorter budget", "\tctx, cancel := context.WithTimeout(t.Context(), min(2*time.Second, time.Hour))\n", "context.WithTimeout"},
		{"hour only in the cause", "\tctx, cancel := context.WithTimeoutCause(t.Context(), 2*time.Second, fmt.Errorf(\"expected %v\", time.Hour))\n", "context.WithTimeoutCause"},
		{"bare hour timeout", "\tctx, cancel := context.WithTimeout(t.Context(), time.Hour)\n", "context.WithTimeout"},
		{"bare hour deadline", "\tctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(time.Hour))\n", "context.WithDeadline"},
		{"bare hour timeout cause", "\tctx, cancel := context.WithTimeoutCause(t.Context(), time.Hour, errSlow)\n", "context.WithTimeoutCause"},
		{"bare hour deadline cause", "\tctx, cancel := context.WithDeadlineCause(t.Context(), time.Now().Add(time.Hour), errSlow)\n", "context.WithDeadlineCause"},
		{"two hours from now", "\tctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(2*time.Hour))\n", "context.WithDeadline"},
		{"cleanup root in a test body", "\tctx, cancel := context.WithTimeout(context.Background(), time.Second)\n", "context.WithTimeout"},
		{"hour on a cleanup root in a test body", "\tctx, cancel := context.WithTimeout(context.Background(), time.Hour)\n", "context.WithTimeout"},
		{"detached test context in a test body", "\tctx, cancel := context.WithDeadline(context.WithoutCancel(t.Context()), at)\n", "context.WithDeadline"},
		{"cleanup root in a deferred call's argument", "\tdefer stop(context.WithTimeout(context.Background(), time.Second))\n", "context.WithTimeout"},
		{"cleanup root in the argument that makes a cleanup", "\tt.Cleanup(stopper(context.WithTimeout(context.Background(), time.Second)))\n", "context.WithTimeout"},
		{"test context in a cleanup", "\tt.Cleanup(func() { _, _ = context.WithTimeout(t.Context(), time.Second) })\n", "context.WithTimeout"},
		{"other comment above", "\t// Waits for the worker.\n\tctx, cancel := context.WithTimeout(t.Context(), time.Second)\n", "context.WithTimeout"},
		{"empty reason", "\t" + ownDeadlineNote + "  \n\trequire.Eventually(t, done, time.Second, time.Millisecond)\n", "Eventually"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, files := writeTree(t, test(tc.body))
			want := "x/x_test.go:4 "
			if strings.Contains(tc.body, "\t//") {
				want = "x/x_test.go:5 "
			}
			requireViolation(t, ownDeadlineViolations(t, root, files, nil), "x: 1 deadline call(s)", "allows 0", want+tc.spelling)
		})
	}

	// A helper in another file of the package that makes a limit on a cleanup root, at x/h_test.go:4.
	helper := "package x\n\nfunc stop(t *testing.T) {\n\tctx, cancel := context.WithTimeout(context.Background(), time.Second)\n}\n"
	for _, tc := range []struct {
		name, body string
		counted    bool
	}{
		{"helper deferred", "\tdefer stop(t)\n", false},
		{"helper called in a cleanup", "\tt.Cleanup(func() { stop(t) })\n", false},
		{"helper passed to a cleanup", "\tt.Cleanup(stop)\n", false},
		{"method deferred", "\tdefer x.stop(t)\n", false},
		{"helper deferred and called in a test body", "\tdefer stop(t)\n\tstop(t)\n", true},
		{"helper deferred and kept in a variable", "\tdefer stop(t)\n\tf := stop\n", true},
		{"generic helper deferred", "\tdefer stop[int](t)\n", false},
		{"generic helper passed to a cleanup", "\tt.Cleanup(stop[string, int])\n", false},
		{"generic helper deferred and called in a test body", "\tdefer stop[int](t)\n\tstop[int](t)\n", true},
		{"helper only in a deferred call's index", "\tdefer stops[stop(t)]()\n", true},
		{"helper only in a deferred call's argument", "\tdefer run(stop)\n", true},
		{"helper nobody uses", "\tt.Log()\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := test(tc.body)
			tree["x/h_test.go"] = helper
			root, files := writeTree(t, tree)
			violations := ownDeadlineViolations(t, root, files, nil)
			if !tc.counted {
				requireNoViolations(t, tc.name, violations)
				return
			}
			requireViolation(t, violations, "x: 1 deadline call(s)", "x/h_test.go:4 context.WithTimeout")
		})
	}

	// The fixture's stop right after m.Run() is a cleanup; the same limit before it, or later, is not.
	limit := "context.WithTimeout(context.Background(), time.Minute)\n"
	shadowed := "\t{\n\t\tm := exec.Command(\"fixture\")\n\t\terr := m.Run()\n\t\ta, ca := " + limit + "\t}\n"
	for _, tc := range []struct{ name, body, want string }{
		{"limit after a shadowing m's Run", shadowed + "\tcode := m.Run()\n\tb, cb := " + limit, "x/x_test.go:7"},
		{"limit after m.Run() in a case", "\tswitch {\n\tcase true:\n\t\ta, ca := " + limit + "\t\tcode := m.Run()\n\t\tb, cb := " + limit + "\t}\n", "x/x_test.go:6"},
		{"limit after m.Run() in a select arm", "\tselect {\n\tdefault:\n\t\ta, ca := " + limit + "\t\tcode := m.Run()\n\t\tb, cb := " + limit + "\t}\n", "x/x_test.go:6"},
		{"limit after another type's m.Run()", "\tfunc(m *exec.Cmd) {\n\t\terr := m.Run()\n\t\ta, ca := " + limit + "\t}(cmd)\n", "x/x_test.go:6"},
		{"limit before and after m.Run()", "\ta, ca := " + limit + "\tcode := m.Run()\n\tb, cb := " + limit, "x/x_test.go:4"},
		{"limit two statements after m.Run()", "\tcode := m.Run()\n\tlog()\n\tb, cb := " + limit, "x/x_test.go:6"},
		{"limit after another value's Run", "\tcode := n.Run()\n\tb, cb := " + limit, "x/x_test.go:5"},
		{"limit after m.Run() inside another call", "\tcode := check(m.Run())\n\tb, cb := " + limit, "x/x_test.go:5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, fn := range []string{"func run(m *testing.M) int {", "var run = func(m *testing.M) int {"} {
				root, files := writeTree(t, map[string]string{"x/x_test.go": "package x\n\n" + fn + "\n" + tc.body + "}\n"})
				requireViolation(t, ownDeadlineViolations(t, root, files, nil), "x: 1 deadline call(s)", "Calls: "+tc.want+" context.WithTimeout")
			}
		})
	}

	// A //line directive remaps reported positions; the reason must still be on the physical line above, and the
	// physical line is the one reported. A remap past the end of the file must not index out of range.
	for _, target := range []string{"5", "900"} {
		t.Run("line directive to "+target, func(t *testing.T) {
			root, files := writeTree(t, test("\t"+ownDeadlineNote+" the deadline is the behaviour under test\n"+
				"\ta, ca := context.WithTimeout(t.Context(), time.Millisecond)\n"+
				"//line x.go:"+target+"\n"+
				"\tb, cb := context.WithTimeout(t.Context(), time.Second)\n"))
			violations := ownDeadlineViolations(t, root, files, nil)
			requireViolation(t, violations, "x: 1 deadline call(s)", "x/x_test.go:7 context.WithTimeout")
		})
		t.Run("timer arm after line directive to "+target, func(t *testing.T) {
			root, files := writeTree(t, test("\tselect {\n\t"+ownDeadlineNote+" Stop must return first\n"+
				"\t"+ownDeadlineArm+"time.Second):\n\t\tt.Fatal(\"x\")\n\t}\n"+
				"\tselect {\n//line x.go:"+target+"\n\t"+ownDeadlineArm+"time.Second):\n\t\tt.Fatal(\"y\")\n\t}\n"))
			violations := ownDeadlineViolations(t, root, files, nil)
			requireViolation(t, violations, "x/x_test.go:11:", ownDeadlineNote)
			if len(violations) != 1 {
				t.Fatalf("want only the unmarked arm refused, got %q", violations)
			}
		})
	}

	one := test("\tctx, cancel := context.WithTimeout(t.Context(), time.Second)\n")
	two := test("\tctx, cancel := context.WithTimeout(t.Context(), time.Second)\n\trequire.Eventually(t, done, time.Second, time.Millisecond)\n")
	t.Run("count at the record", func(t *testing.T) {
		root, files := writeTree(t, one)
		requireNoViolations(t, "count at the record", ownDeadlineViolations(t, root, files, map[string]int{"x": 1}))
	})
	for _, tc := range []struct {
		name   string
		tree   map[string]string
		record map[string]int
		wants  []string
	}{
		{"count rises", two, map[string]int{"x": 1}, []string{"x: 2 deadline call(s)", "allows 1", "x/x_test.go:4 context.WithTimeout", "x/x_test.go:5 Eventually"}},
		{"count falls, record not lowered", one, map[string]int{"x": 2}, []string{"x: 1 deadline call(s)", "record says 2", `lower ownDeadlineRecord["x"] to 1`}},
		{"package cleaned up, entry kept", one, map[string]int{"x": 1, "y": 3}, []string{"y: 0 deadline call(s)", "record says 3"}},
		{"a subdirectory is its own package", map[string]string{"x/y/y_test.go": one["x/x_test.go"]}, map[string]int{"x": 1}, []string{"x/y: 1 deadline call(s)", "allows 0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, files := writeTree(t, tc.tree)
			requireViolation(t, ownDeadlineViolations(t, root, files, tc.record), tc.wants...)
		})
	}
}

func ownDeadlineViolations(t *testing.T, root string, files []string, record map[string]int) []string {
	t.Helper()
	var violations []string
	calls := map[string][]string{}
	tests := 0
	fset := token.NewFileSet()
	parsed := map[string]*ast.File{}
	uses := map[string]*helperUses{} // per package directory
	for _, name := range files {
		if !strings.HasSuffix(name, "_test.go") {
			continue
		}
		tests++
		// Names are resolved within the file: assignsRun asks which m a Run is called on.
		file, err := parser.ParseFile(fset, filepath.Join(root, filepath.FromSlash(name)), nil, 0)
		if err != nil {
			violations = append(violations, fmt.Sprintf("%s: parse: %v", name, err))
			continue
		}
		parsed[name] = file
		pkg := path.Dir(name)
		if uses[pkg] == nil {
			uses[pkg] = &helperUses{cleanup: map[string]bool{}, body: map[string]bool{}}
		}
		uses[pkg].add(file)
	}
	for _, name := range slices.Sorted(maps.Keys(parsed)) {
		file, cleanup := parsed[name], cleanupLimits(parsed[name], uses[path.Dir(name)])
		lines := readLines(t, root, name)
		// marked takes a physical line (PositionFor with adjusted false): a //line directive must neither move the
		// reason lookup to another line nor the report away from the call.
		marked := func(line int) bool {
			if line < 2 {
				return false
			}
			reason, ok := strings.CutPrefix(strings.TrimSpace(lines[line-2]), ownDeadlineNote)
			return ok && strings.TrimSpace(reason) != ""
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CommClause:
				if !isTimerReceive(n.Comm) || !failsTest(n.Body) {
					return true
				}
				if line := fset.PositionFor(n.Case, false).Line; !marked(line) {
					violations = append(violations, fmt.Sprintf("%s:%d: a timer arm that fails the test without `%s <reason>` on the line above; "+
						"wait on the ordering event and let go test -timeout bound it", name, line, ownDeadlineNote))
				}
			case *ast.CallExpr:
				if what := ownDeadlineCall(n); what != "" && !cleanup[n] {
					if line := fset.PositionFor(n.Pos(), false).Line; !marked(line) {
						pkg := path.Dir(name)
						calls[pkg] = append(calls[pkg], fmt.Sprintf("%s:%d %s", name, line, what))
					}
				}
			}
			return true
		})
	}
	if tests == 0 {
		violations = append(violations, fmt.Sprintf("scanned no test file among %d file(s)", len(files)))
	}
	return append(violations, ownDeadlineCountViolations(calls, record)...)
}

// ownDeadlineCountViolations compares each package's unmarked deadline calls with its recorded count. A package may
// not gain one, and a package that lost one must have its record lowered in the same change, so the record only falls.
func ownDeadlineCountViolations(calls map[string][]string, record map[string]int) []string {
	pkgs := map[string]bool{}
	for pkg := range calls {
		pkgs[pkg] = true
	}
	for pkg := range record {
		pkgs[pkg] = true
	}
	var violations []string
	for _, pkg := range slices.Sorted(maps.Keys(pkgs)) {
		got, want := len(calls[pkg]), record[pkg]
		switch {
		case got > want:
			violations = append(violations, fmt.Sprintf("%s: %d deadline call(s) without `%s <reason>` on the line above, the record allows %d; "+
				"wait on the ordering event and let go test -timeout bound it. Calls: %s", pkg, got, ownDeadlineNote, want, strings.Join(calls[pkg], "; ")))
		case got < want:
			violations = append(violations, fmt.Sprintf("%s: %d deadline call(s) without `%s <reason>` on the line above, the record says %d; "+
				"lower ownDeadlineRecord[%q] to %d (remove the entry at 0)", pkg, got, ownDeadlineNote, want, pkg, got))
		}
	}
	return violations
}

// ownDeadlineCall names a deadline call, or returns "". It is a context.WithTimeout or
// context.WithDeadline (or their Cause forms), whatever its parent and budget; or a polling call named in pollCalls
// on any receiver. A call that needs a deadline takes probe.WithoutDefaultTimeout, which is none of these. Grouping
// parentheses around a callee change nothing. cleanupLimits says which of these calls are a cleanup's.
func ownDeadlineCall(call *ast.CallExpr) string {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if pollCalls[sel.Sel.Name] {
		return sel.Sel.Name
	}
	if !contextDeadlines[sel.Sel.Name] || !isIdent(sel.X, "context") || len(call.Args) < 2 {
		return ""
	}
	return "context." + sel.Sel.Name
}

// onCleanupRoot reports whether a context deadline's parent is written as context.Background(), context.TODO() or a
// context.WithoutCancel(...) call. A parent held in a variable is not: the check does not follow assignments.
func onCleanupRoot(call *ast.CallExpr) bool {
	if name := ownDeadlineCall(call); !strings.HasPrefix(name, "context.") {
		return false
	}
	parent, ok := ast.Unparen(call.Args[0]).(*ast.CallExpr)
	if !ok {
		return false
	}
	fun, ok := ast.Unparen(parent.Fun).(*ast.SelectorExpr)
	return ok && isIdent(fun.X, "context") && cleanupRoots[fun.Sel.Name]
}

// helperUses records where one package's test files use each name: in a cleanup, or anywhere else.
type helperUses struct{ cleanup, body map[string]bool }

func (u *helperUses) add(file *ast.File) {
	inspectCleanup(file, func(n ast.Node, parent ast.Node, inCleanup bool) {
		id, ok := n.(*ast.Ident)
		if !ok {
			return
		}
		if decl, ok := parent.(*ast.FuncDecl); ok && decl.Name == id {
			return // the declaration itself
		}
		if inCleanup {
			u.cleanup[id.Name] = true
		} else {
			u.body[id.Name] = true
		}
	})
}

// cleanupLimits returns the deadline calls of file that bound a cleanup: the parent is a cleanup root and the call is
// in a cleanup function, in a declared function that the package's test files use only as or in a cleanup, or in the
// statement right after `code := m.Run()` for a *testing.M parameter m. Helpers are compared by name, not type, so
// another use of the same name counts as a use in a test body.
func cleanupLimits(file *ast.File, uses *helperUses) map[*ast.CallExpr]bool {
	limits := map[*ast.CallExpr]bool{}
	mark := func(n ast.Node) {
		ast.Inspect(n, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && onCleanupRoot(call) {
				limits[call] = true
			}
			return true
		})
	}
	inspectCleanup(file, func(n ast.Node, _ ast.Node, inCleanup bool) {
		var stmts []ast.Stmt
		switch n := n.(type) {
		case *ast.CallExpr:
			if inCleanup && onCleanupRoot(n) {
				limits[n] = true
			}
		case *ast.FuncDecl:
			if n.Body != nil && uses.cleanup[n.Name.Name] && !uses.body[n.Name.Name] {
				mark(n.Body)
			}
		case *ast.BlockStmt:
			stmts = n.List
		case *ast.CaseClause:
			stmts = n.Body
		case *ast.CommClause:
			stmts = n.Body
		}
		for i := 1; i < len(stmts); i++ {
			if assignsRun(stmts[i-1]) {
				mark(stmts[i])
			}
		}
	})
	return limits
}

// inspectCleanup calls visit for every node of file with its parent, and whether the node runs as cleanup: it is in a
// function literal passed to a Cleanup method or run by defer, or it names the function that is passed or deferred.
// The arguments of a deferred call, an index, and any other argument of Cleanup are evaluated where they are written.
func inspectCleanup(file *ast.File, visit func(n, parent ast.Node, inCleanup bool)) {
	runsAtEnd := map[ast.Node]bool{}
	var function func(ast.Expr)
	function = func(e ast.Expr) {
		switch e := ast.Unparen(e).(type) {
		case *ast.FuncLit, *ast.Ident:
			runsAtEnd[e] = true
		case *ast.SelectorExpr:
			runsAtEnd[e.Sel] = true
		case *ast.IndexExpr: // stop[int]
			function(e.X)
		case *ast.IndexListExpr: // stop[string, int]
			function(e.X)
		}
	}
	var stack []ast.Node
	cleanups := 0
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			if runsAtEnd[stack[len(stack)-1]] {
				cleanups--
			}
			stack = stack[:len(stack)-1]
			return true
		}
		switch n := n.(type) {
		case *ast.DeferStmt:
			function(n.Call.Fun)
		case *ast.CallExpr:
			if sel, ok := ast.Unparen(n.Fun).(*ast.SelectorExpr); ok && sel.Sel.Name == "Cleanup" && len(n.Args) == 1 {
				function(n.Args[0])
			}
		}
		if runsAtEnd[n] {
			cleanups++
		}
		var parent ast.Node
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		visit(n, parent, cleanups > 0)
		stack = append(stack, n)
		return true
	})
}

// assignsRun reports whether stmt assigns m.Run() directly, as `code := m.Run()` does, where m is a *testing.M
// parameter of a function or function literal, and not another value that shadows its name.
func assignsRun(stmt ast.Stmt) bool {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || len(assign.Rhs) != 1 {
		return false
	}
	call, ok := ast.Unparen(assign.Rhs[0]).(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Run" {
		return false
	}
	m, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok || m.Obj == nil {
		return false
	}
	param, ok := m.Obj.Decl.(*ast.Field)
	if !ok {
		return false
	}
	star, ok := param.Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	typ, ok := star.X.(*ast.SelectorExpr)
	return ok && isIdent(typ.X, "testing") && typ.Sel.Name == "M"
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// isTimerReceive reports whether a select arm receives from time.After(...) or from a dotted name
// ending in .C, as a statement or on the right of an assignment. Grouping parentheses around the receive,
// the received expression, the time.After callee or a dotted timer name do not hide the timer.
func isTimerReceive(comm ast.Stmt) bool {
	var recv ast.Expr
	switch s := comm.(type) {
	case *ast.ExprStmt:
		recv = s.X
	case *ast.AssignStmt:
		if len(s.Rhs) == 1 {
			recv = s.Rhs[0]
		}
	}
	u, ok := ast.Unparen(recv).(*ast.UnaryExpr)
	if !ok || u.Op != token.ARROW {
		return false
	}
	switch x := ast.Unparen(u.X).(type) {
	case *ast.CallExpr:
		sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "After" {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		return ok && pkg.Name == "time"
	case *ast.SelectorExpr:
		return x.Sel.Name == "C" && isDottedName(x.X)
	}
	return false
}

func isDottedName(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		return isDottedName(x.X)
	}
	return false
}

// failsTest reports whether a select arm's body calls a failing method on any receiver (a bare
// Error() excepted), a require. or assert. function, or a Require() method.
func failsTest(body []ast.Stmt) bool {
	fails := false
	for _, stmt := range body {
		ast.Inspect(stmt, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				fails = fails || isFailingCall(call)
			}
			return !fails
		})
	}
	return fails
}

// isFailingCall reports whether call is a failing method on any receiver (a bare Error()
// excepted), a require. or assert. function, or a Require() method.
func isFailingCall(call *ast.CallExpr) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	name := sel.Sel.Name
	pkg, isPkg := sel.X.(*ast.Ident)
	return (isPkg && (pkg.Name == "require" || pkg.Name == "assert")) || name == "Require" ||
		(failingCalls[name] && (name != "Error" || len(call.Args) > 0))
}

// harness-boundaries › "No reach check after a generated run": in a *_test.go file, a function
// body (a test, a helper, or a function literal) that calls rapid.Check has no failing call (the
// set failsTest names) after that call, unless the comment group ending on the line directly above
// a statement holding the call, after the check, starts "// After check:" followed by a reason. A
// failing call inside a closure passed to the check is the property's own assertion and is not
// seen. A case the test must cover runs as a named witness before the check; after it, only log.
// rapid.MakeCheck, other entry points, and a reach check in a helper called after the run are
// outside the check. A file that does not parse is a violation. The check call in the fixtures is
// assembled so this file contains none.
var (
	rapidCheckCall = "rapid." + "Check("
	afterCheckNote = "// After check:"
)

func TestNoReachCheckAfterGeneratedRun(t *testing.T) {
	root := repoRoot(t)
	requireNoViolations(t, "reach check", reachCheckViolations(t, root, repoFiles(t, root)))
}

func TestNoReachCheckAfterGeneratedRunSensitivity(t *testing.T) {
	test := func(body string) map[string]string {
		return map[string]string{"x/x_test.go": "package x\n\nfunc TestX(t *testing.T) {\n" + body + "}\n"}
	}
	clean := map[string]string{
		"x/x_test.go": "package x\n\n" +
			// Witnesses before the run, failing on any; after it, only logging.
			"func TestWitness(t *testing.T) {\n\tfor _, w := range witnesses {\n\t\tif !holds(w) {\n\t\t\tt.Fatalf(\"witness %v\", w)\n\t\t}\n\t}\n" +
			"\texplored := 0\n\t" + rapidCheckCall + "t, func(rt *rapid.T) {\n\t\texplored++\n" +
			// Assertions inside the property are its own.
			"\t\tif !holds(draw(rt)) {\n\t\t\trt.Fatalf(\"property\")\n\t\t}\n\t\trequire.True(rt, true)\n\t})\n" +
			"\tt.Logf(\"reached %d times\", explored)\n\tt.Log(err.Error())\n}\n\n" +
			// A post-run assertion with a reason, on a call and on a block; a reason may run on.
			"func TestReason(t *testing.T) {\n\t" + rapidCheckCall + "t, prop)\n" +
			"\t" + afterCheckNote + " the run must leave no goroutine behind\n\trequire.Zero(t, leaked())\n" +
			"\t" + afterCheckNote + " the pool must be closed whatever the run drew,\n\t// so the count is not a reach count\n" +
			"\tif open() != 0 {\n\t\tt.Fatal(\"pool open\")\n\t}\n}\n\n" +
			// Shapes outside the check: another entry point, a reach check in a helper called after the run.
			"func TestOutside(t *testing.T) {\n\tt.Run(\"make\", rapid.MakeCheck(prop))\n\tt.Fatal(\"not seen\")\n" +
			"\t" + rapidCheckCall + "t, prop)\n\tcheckReached(t)\n}\n\n" +
			// A second run's closure asserts on its own draws, as the first one's does.
			"func TestTwoRuns(t *testing.T) {\n\t" + rapidCheckCall + "t, prop)\n\t" + rapidCheckCall +
			"t, func(rt *rapid.T) {\n\t\trt.Fatalf(\"property\")\n\t})\n}\n\n" +
			"func checkReached(t *testing.T) {\n\tif explored == 0 {\n\t\tt.Fatal(\"never reached\")\n\t}\n}\n",
		// Production code is outside the rule.
		"x/x.go": "package x\n\nfunc f(t rapid.TB) {\n\t" + rapidCheckCall + "t, prop)\n\tt.Fatal(\"x\")\n}\n",
	}
	root, files := writeTree(t, clean)
	requireNoViolations(t, "clean fixture", reachCheckViolations(t, root, files))

	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"reach check after the run", test("\texplored := 0\n\t" + rapidCheckCall + "t, func(rt *rapid.T) { explored++ })\n" +
			"\tif explored == 0 {\n\t\tt.Fatalf(\"case never reached\")\n\t}\n"), "x/x_test.go:7"},
		{"failing call in a loop after the run", test("\t" + rapidCheckCall + "t, prop)\n\tfor _, c := range cases {\n\t\tt.Errorf(\"case %v\", c)\n\t}\n"), "x/x_test.go:6"},
		{"empty reason", test("\t" + rapidCheckCall + "t, prop)\n\t" + afterCheckNote + "   \n\trequire.NotZero(t, n)\n"), "x/x_test.go:6"},
		{"other comment above", test("\t" + rapidCheckCall + "t, prop)\n\t// The run must reach every case.\n\tt.Fatal(\"x\")\n"), "x/x_test.go:6"},
		{"note not directly above", test("\t" + rapidCheckCall + "t, prop)\n\t" + afterCheckNote + " leak check\n\n\ts.Require().Zero(n)\n"), "x/x_test.go:7"},
		{"helper", map[string]string{"x/x_test.go": "package x\n\nfunc checkAll(tb testing.TB) {\n\tn := 0\n\t" + rapidCheckCall +
			"tb, func(rt *rapid.T) { n++ })\n\tassert.NotZero(tb, n)\n}\n"}, "x/x_test.go:6"},
		{"check inside a subtest", test("\tt.Run(\"p\", func(t *testing.T) {\n\t\t" + rapidCheckCall + "t, prop)\n\t\tt.FailNow()\n\t})\n"), "x/x_test.go:6"},
		{"failing call in the parent after a run in a subtest", test("\tt.Run(\"p\", func(t *testing.T) {\n\t\t" + rapidCheckCall +
			"t, prop)\n\t})\n\tt.Fatal(\"never reached\")\n"), "x/x_test.go:7"},
		{"grouped check callee", test("\t(" + strings.TrimSuffix(rapidCheckCall, "(") + ")(t, prop)\n\tt.Fatal(\"x\")\n"), "x/x_test.go:5"},
		{"grouped failing callee", test("\t" + rapidCheckCall + "t, prop)\n\t(t.Fatal)(\"x\")\n"), "x/x_test.go:5"},
		{"between two runs", test("\t" + rapidCheckCall + "t, prop)\n\ttb.Fatalf(\"x\")\n\t" + rapidCheckCall + "t, prop)\n"), "x/x_test.go:5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, files := writeTree(t, tc.files)
			requireViolation(t, reachCheckViolations(t, root, files), tc.want, afterCheckNote)
		})
	}
	t.Run("unparsable file", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{"x/x_test.go": "package x\n\nfunc f() {\n"})
		requireViolation(t, reachCheckViolations(t, root, files), "x/x_test.go", "parse")
	})
	t.Run("no test file", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{"x/x.go": "package x\n"})
		requireViolation(t, reachCheckViolations(t, root, files), "scanned no test file")
	})
}

func reachCheckViolations(t *testing.T, root string, files []string) []string {
	t.Helper()
	var violations []string
	tests := 0
	fset := token.NewFileSet()
	for _, name := range files {
		if !strings.HasSuffix(name, "_test.go") {
			continue
		}
		tests++
		file, err := parser.ParseFile(fset, filepath.Join(root, filepath.FromSlash(name)), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			violations = append(violations, fmt.Sprintf("%s: parse: %v", name, err))
			continue
		}
		notes := map[int]bool{} // line after a comment group that starts with the note and a reason
		for _, group := range file.Comments {
			reason, ok := strings.CutPrefix(group.List[0].Text, afterCheckNote)
			notes[fset.Position(group.End()).Line+1] = ok && strings.TrimSpace(reason) != ""
		}
		seen := map[int]bool{} // a check nested in a function literal after another check is seen twice
		ast.Inspect(file, func(n ast.Node) bool {
			var body *ast.BlockStmt
			switch f := n.(type) {
			case *ast.FuncDecl:
				body = f.Body
			case *ast.FuncLit:
				body = f.Body
			}
			if body == nil {
				return true
			}
			for _, call := range reachChecks(body, notes, fset) {
				if line := fset.Position(call.Pos()).Line; !seen[line] {
					seen[line] = true
					violations = append(violations, fmt.Sprintf("%s:%d: a failing call after a rapid.Check run without `%s <reason>` on the line above its statement; "+
						"run each case the test must cover as a named witness before the run, and only log after it", name, line, afterCheckNote))
				}
			}
			return true
		})
	}
	if tests == 0 {
		violations = append(violations, fmt.Sprintf("scanned no test file among %d file(s)", len(files)))
	}
	return violations
}

// reachChecks returns the failing calls in body after its first rapid.Check call, outside every
// check call's arguments, that no statement after the check holding them exempts with a note
// (notes is keyed by the line a note stands above). A check inside a function literal, such as a
// t.Run closure, counts for this body too: a failing call after the literal is after the run.
func reachChecks(body *ast.BlockStmt, notes map[int]bool, fset *token.FileSet) []*ast.CallExpr {
	after := token.NoPos
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && after == token.NoPos && isRapidCheck(call) {
			after = call.End()
		}
		return after == token.NoPos
	})
	if after == token.NoPos {
		return nil
	}
	var found []*ast.CallExpr
	var stmts []ast.Stmt // statements after the check enclosing the node visited
	var stack []ast.Node
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			if _, ok := stack[len(stack)-1].(ast.Stmt); ok && stack[len(stack)-1].Pos() >= after {
				stmts = stmts[:len(stmts)-1]
			}
			stack = stack[:len(stack)-1]
			return false
		}
		call, isCall := n.(*ast.CallExpr)
		if isCall && isRapidCheck(call) {
			return false
		}
		if isCall && call.Pos() >= after && isFailingCall(call) {
			exempt := false
			for _, s := range stmts {
				exempt = exempt || notes[fset.Position(s.Pos()).Line]
			}
			if !exempt {
				found = append(found, call)
			}
			return false
		}
		if s, ok := n.(ast.Stmt); ok && s.Pos() >= after {
			stmts = append(stmts, s)
		}
		stack = append(stack, n)
		return true
	})
	return found
}

func isRapidCheck(call *ast.CallExpr) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Check" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "rapid"
}

// harness-boundaries › "No skipped or hidden tests": no *_test.go file calls Skip, Skipf or
// SkipNow, and none carries a build constraint other than integration. No baseline, allowlist or
// marker. A skip reached through a helper and a platform suffix in a file name are outside these
// text checks. The pattern is built so this file does not match it.
var skipCall = regexp.MustCompile(`\.(` + "Skip|Skipf|SkipNow" + `)\(`)

func TestNoSkippedTests(t *testing.T) {
	root := repoRoot(t)
	requireNoViolations(t, "skip", skipViolations(t, root, repoFiles(t, root)))
}

func TestNoSkippedTestsSensitivity(t *testing.T) {
	root, files := writeTree(t, map[string]string{
		"x/x_test.go": "package x\n\n// Skip is a word in a comment, not a call.\nfunc TestX(t *testing.T) {}\n",
		"x/x.go":      "package x\n\nfunc f(t T) { t." + "Skip(\"production code is not a test\") }\n",
	})
	requireNoViolations(t, "clean fixture", skipViolations(t, root, files))

	for _, call := range []string{"Skip(\"flaky\")", "Skipf(\"pid %d\", 1)", "SkipNow()"} {
		t.Run(call, func(t *testing.T) {
			root, files := writeTree(t, map[string]string{
				"x/x_test.go": "package x\n\nfunc TestX(t *testing.T) {\n\tt." + call + "\n}\n",
			})
			requireViolation(t, skipViolations(t, root, files), "x/x_test.go:4", call[:strings.Index(call, "(")])
		})
	}
	t.Run("no test file", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{"x/x.go": "package x\n"})
		requireViolation(t, skipViolations(t, root, files), "scanned no test file")
	})
}

func skipViolations(t *testing.T, root string, files []string) []string {
	t.Helper()
	return scanTestText(t, root, files, nil, func(line string) string {
		if m := skipCall.FindStringSubmatch(line); m != nil {
			return "skip call `" + m[1] + "`; a test that cannot run fails with its reason"
		}
		return ""
	})
}

func TestNoHiddenTests(t *testing.T) {
	root := repoRoot(t)
	requireNoViolations(t, "build constraint", buildTagViolations(t, root, repoFiles(t, root)))
}

func TestNoHiddenTestsSensitivity(t *testing.T) {
	// A test moved behind the integration tag, with its skip call removed, passes both checks.
	moved := map[string]string{
		"x/x_integration_test.go": "//go:build integration\n\npackage x\n\nfunc TestNeedsBroker(t *testing.T) {}\n",
	}
	root, files := writeTree(t, moved)
	requireNoViolations(t, "integration-tagged fixture", buildTagViolations(t, root, files))
	requireNoViolations(t, "integration-tagged fixture", skipViolations(t, root, files))

	for _, tc := range []struct{ name, content, want string }{
		{"other tag", "//go:build flaky\n\npackage x\n", "//go:build flaky"},
		{"integration combined", "//go:build integration && linux\n\npackage x\n", "//go:build integration && linux"},
		{"legacy form", "// +build flaky\n\npackage x\n", "// +build flaky"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, files := writeTree(t, map[string]string{"x/x_test.go": tc.content})
			requireViolation(t, buildTagViolations(t, root, files), "x/x_test.go:1", tc.want)
		})
	}
	t.Run("no test file", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{"x/x.go": "//go:build flaky\n\npackage x\n"})
		requireViolation(t, buildTagViolations(t, root, files), "scanned no test file")
	})
}

// buildTagViolations reads each test file's header, the lines before its package clause, where Go
// accepts build constraints.
func buildTagViolations(t *testing.T, root string, files []string) []string {
	t.Helper()
	var violations []string
	tests := 0
	for _, name := range files {
		if !strings.HasSuffix(name, "_test.go") {
			continue
		}
		tests++
		for i, line := range readLines(t, root, name) {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "package ") {
				break
			}
			if (strings.HasPrefix(trimmed, "//go:build") && trimmed != "//go:build integration") || strings.HasPrefix(trimmed, "// +build") {
				violations = append(violations, fmt.Sprintf("%s:%d: build constraint `%s`; only `//go:build integration` may gate a test", name, i+1, trimmed))
			}
		}
	}
	if tests == 0 {
		violations = append(violations, fmt.Sprintf("scanned no test file among %d file(s)", len(files)))
	}
	return violations
}

// harness-boundaries › "No bare select": no Go file in the module, test or non-test, package main
// included, contains a select statement with no cases. A goroutine parked on one has no way out,
// and in a re-executed test binary, which runs with no test-timeout timer, Go's deadlock detector
// kills the process once every goroutine blocks: that is what made prochost flaky (CI runs
// 37005148521, 37006036797, 37013932497). Park on ctx.Done(), a channel, or signal.Notify; a main
// uses signal.NotifyContext. The check parses each file, so it matches code and never a comment or
// a string, and every spelling of an empty select (spaces, newlines, a comment inside) alike. The
// literal is assembled at run time so this file does not contain what it forbids.
var bareSelect = "select" + " {}"

func TestNoBareSelect(t *testing.T) {
	root := repoRoot(t)
	requireNoViolations(t, "bare select", bareSelectViolations(t, root, repoFiles(t, root)))
}

func TestNoBareSelectSensitivity(t *testing.T) {
	clean := map[string]string{
		"x/x_test.go": "package x\n\n// A helper never parks on a bare " + bareSelect + "; it waits on a channel.\n" +
			"func park(c chan int) {\n\tselect {\n\tcase <-c:\n\t}\n}\n",
		"x/x.go": "package x\n\n/* " + bareSelect + " in a block comment */\nvar s = \"" + bareSelect + "\"\n\n" +
			"func wait(c chan int) {\n\tselect {\n\tcase <-c:\n\tdefault:\n\t}\n}\n",
	}
	root, files := writeTree(t, clean)
	requireNoViolations(t, "clean fixture", bareSelectViolations(t, root, files))

	for _, tc := range []struct {
		name, file, body, want string
	}{
		{"test file", "x/x_test.go", "\t" + bareSelect + "\n", "x/x_test.go:4"},
		{"non-test file", "x/x.go", "\t" + bareSelect + "\n", "x/x.go:4"},
		{"package main", "cmd/tool/main.go", "\t" + bareSelect + "\n", "cmd/tool/main.go:4"},
		{"no space", "x/x.go", "\tselect" + "{}\n", "x/x.go:4"},
		{"spaces inside", "x/x.go", "\tselect" + " {  }\n", "x/x.go:4"},
		{"across lines", "x/x.go", "\tselect" + " {\n\t}\n", "x/x.go:4"},
		{"comment inside", "x/x.go", "\tselect" + " { // park forever\n\t}\n", "x/x.go:4"},
		{"in a goroutine", "x/x.go", "\tgo func() { select" + " {} }()\n", "x/x.go:4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pkg := "x"
			if strings.HasPrefix(tc.file, "cmd/") {
				pkg = "main"
			}
			tree := map[string]string{tc.file: "package " + pkg + "\n\nfunc f() {\n" + tc.body + "}\n"}
			if !strings.HasSuffix(tc.file, "_test.go") {
				tree["x/x_test.go"] = "package x\n"
			}
			root, files := writeTree(t, tree)
			requireViolation(t, bareSelectViolations(t, root, files), tc.want, "select with no cases")
		})
	}
	t.Run("unparsable file", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{"x/x_test.go": "package x\n\nfunc f() {\n"})
		requireViolation(t, bareSelectViolations(t, root, files), "x/x_test.go", "parse")
	})
	t.Run("no Go file", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{"x/README.md": bareSelect + "\n"})
		requireViolation(t, bareSelectViolations(t, root, files), "scanned no Go file")
	})
}

// bareSelectViolations parses every Go file and reports each select statement with no cases. A
// file that does not parse is a violation: a check that could not read a file has not passed it.
func bareSelectViolations(t *testing.T, root string, files []string) []string {
	t.Helper()
	var violations []string
	scanned := 0
	fset := token.NewFileSet()
	for _, name := range files {
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		scanned++
		file, err := parser.ParseFile(fset, filepath.Join(root, filepath.FromSlash(name)), nil, parser.SkipObjectResolution)
		if err != nil {
			violations = append(violations, fmt.Sprintf("%s: parse: %v", name, err))
			continue
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectStmt); ok && len(sel.Body.List) == 0 {
				violations = append(violations, fmt.Sprintf("%s:%d: select with no cases parks forever; "+
					"wait on ctx.Done(), a channel or signal.Notify (a main uses signal.NotifyContext)",
					name, fset.Position(sel.Pos()).Line))
			}
			return true
		})
	}
	if scanned == 0 {
		violations = append(violations, fmt.Sprintf("scanned no Go file among %d file(s)", len(files)))
	}
	return violations
}

// harness-boundaries › "Integration tests in a package run one at a time": no Go file carrying
// //go:build integration calls t.Parallel(), so tests sharing a package's NATS server never run at
// the same time. No allowlist or inline exemption. A Parallel() call in an untagged helper, or on
// a receiver not named t, escapes the check and is review only.
var parallelCall = "t." + "Parallel("

func TestNoParallelIntegrationTests(t *testing.T) {
	root := repoRoot(t)
	requireNoViolations(t, "parallel integration test", parallelIntegrationViolations(t, root, repoFiles(t, root)))
}

func TestNoParallelIntegrationTestsSensitivity(t *testing.T) {
	clean := map[string]string{
		"x/x_integration_test.go": "//go:build integration\n\npackage x\n\n// Tests sharing a server do not call " + parallelCall + ").\nfunc TestX(t *testing.T) {}\n",
		"x/x_test.go":             "package x\n\nfunc TestUnit(t *testing.T) {\n\t" + parallelCall + ")\n}\n",
	}
	root, files := writeTree(t, clean)
	requireNoViolations(t, "clean fixture", parallelIntegrationViolations(t, root, files))

	t.Run("parallel integration test", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{
			"x/x_integration_test.go": "//go:build integration\n\npackage x\n\nfunc TestX(t *testing.T) {\n\t" + parallelCall + ")\n}\n",
		})
		requireViolation(t, parallelIntegrationViolations(t, root, files), "x/x_integration_test.go:6", "t.Parallel()")
	})
	t.Run("no integration-tagged file", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{
			"x/x_test.go": "package x\n\nfunc TestUnit(t *testing.T) {}\n",
		})
		requireViolation(t, parallelIntegrationViolations(t, root, files), "scanned no integration-tagged Go file")
	})
}

func parallelIntegrationViolations(t *testing.T, root string, files []string) []string {
	t.Helper()
	var violations []string
	tagged := 0
	for _, name := range files {
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		lines := readLines(t, root, name)
		if !hasIntegrationBuildTag(lines) {
			continue
		}
		tagged++
		for i, line := range lines {
			if strings.Contains(codeBeforeLineComment(line), parallelCall) {
				violations = append(violations, fmt.Sprintf("%s:%d: `t.Parallel()` in an integration-tagged file; "+
					"tests sharing a package's NATS server run one at a time", name, i+1))
			}
		}
	}
	if tagged == 0 {
		violations = append(violations, fmt.Sprintf("scanned no integration-tagged Go file among %d file(s)", len(files)))
	}
	return violations
}

func hasIntegrationBuildTag(lines []string) bool {
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "package ") {
			return false
		}
		if trimmed == "//go:build integration" {
			return true
		}
	}
	return false
}

func codeBeforeLineComment(line string) string {
	if idx := strings.Index(line, "//"); idx >= 0 {
		return line[:idx]
	}
	return line
}

// harness-boundaries › "A test with its own server says why": every call to natsfixture.New in a
// *_test.go file outside internal/harness/natsfixture has, on the line above it, a comment
// beginning "// Own server:" followed by a reason.
var ownServerCall = "natsfixture." + "New("

func TestOwnServerReason(t *testing.T) {
	root := repoRoot(t)
	requireNoViolations(t, "own server reason", ownServerViolations(t, root, repoFiles(t, root)))
}

func TestOwnServerReasonSensitivity(t *testing.T) {
	clean := map[string]string{
		"x/x_integration_test.go": "//go:build integration\n\npackage x\n\nfunc TestX(t *testing.T) {\n" +
			"\t// Own server: restarts the server mid-test.\n" +
			"\tf := " + ownServerCall + "t)\n" +
			"\t_ = natsfixture.NewFaultKV(nil)\n" +
			"\t// A comment naming " + ownServerCall + "t) is not a call.\n" +
			"\t_ = f\n}\n",
		"internal/harness/natsfixture/fixture_integration_test.go": "//go:build integration\n\npackage natsfixture\n\nfunc TestOwn(t *testing.T) {\n" +
			"\tf := " + ownServerCall + "t)\n\t_ = f\n}\n",
	}
	root, files := writeTree(t, clean)
	requireNoViolations(t, "clean fixture", ownServerViolations(t, root, files))

	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"no comment above", "\tf := " + ownServerCall + "t)\n", "x/x_integration_test.go:4"},
		{"other comment above", "\t// Starts a broker.\n\tf := " + ownServerCall + "t)\n", "x/x_integration_test.go:5"},
		{"empty reason", "\t// Own server:   \n\tf := " + ownServerCall + "t)\n", "x/x_integration_test.go:5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, files := writeTree(t, map[string]string{
				"x/x_integration_test.go": "package x\n\nfunc TestX(t *testing.T) {\n" + tc.body + "}\n",
			})
			requireViolation(t, ownServerViolations(t, root, files), tc.want, "// Own server:")
		})
	}
	t.Run("no test file", func(t *testing.T) {
		root, files := writeTree(t, map[string]string{"x/x.go": "package x\n"})
		requireViolation(t, ownServerViolations(t, root, files), "scanned no test file")
	})
}

func ownServerViolations(t *testing.T, root string, files []string) []string {
	t.Helper()
	var violations []string
	tests := 0
	for _, name := range files {
		if !strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "internal/harness/natsfixture/") {
			continue
		}
		tests++
		lines := readLines(t, root, name)
		for i, line := range lines {
			if !strings.Contains(codeBeforeLineComment(line), ownServerCall) {
				continue
			}
			prev := ""
			if i > 0 {
				prev = strings.TrimSpace(lines[i-1])
			}
			reason, ok := strings.CutPrefix(prev, "// Own server:")
			if !ok || strings.TrimSpace(reason) == "" {
				violations = append(violations, fmt.Sprintf("%s:%d: `natsfixture.New` without `// Own server: <reason>` on the line above", name, i+1))
			}
		}
	}
	if tests == 0 {
		violations = append(violations, fmt.Sprintf("scanned no test file outside internal/harness/natsfixture among %d file(s)", len(files)))
	}
	return violations
}
