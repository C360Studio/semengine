// Package prochost hosts a helper process for process-kill proofs (capability process-host). A
// helper is a function in the test binary: the test binary re-executes itself with an environment
// marker that selects it, so no runtime binary is built. The child runs in its own process group
// with stdout and stderr in files under the test's temporary directory, and the test can signal,
// pause, resume, kill and wait for it. No helper outlives its test: Start registers a cleanup that
// kills the group, joins the child and, when the test has failed, writes the child's output to the
// test log. A helper also ends when its test process ends without that cleanup (killed,
// interrupted, crashed); #208 is the failure this code exists for (see Helper). A helper's stdin is
// reserved for this, and a helper stopped by Pause is not promised to end until it is resumed.
// That cleanup never runs when go test -timeout panics, so a helper writes what the test output
// must show even then through Stderr, which also reaches the test binary's own stderr.
// Test-only: the contract test TestImportGraph refuses any production import.
//
// A helper that must stay up waits for SIGTERM (signal.Notify, then receive), never on a bare
// select{}: the repository refuses one, and SIGTERM is how a test ends a helper cleanly.
package prochost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	// markerEnv names the helper a re-executed test binary runs.
	markerEnv = "SEMENGINE_HELPER"
	// cleanupBudget is the fresh finite authority the test cleanup gives its wait for a killed
	// group. A SIGKILLed child is reaped at once; the budget only decides when the cleanup reports
	// a child that is not, and the cleanup still joins it afterwards.
	cleanupBudget = 30 * time.Second
	// testStderrFD is the descriptor a helper inherits the test binary's stderr on: Start passes
	// it as the first of cmd.ExtraFiles, which a child receives as descriptor 3.
	testStderrFD = 3
	// exitCopyBudget bounds how long a helper whose test process has ended allows for its exit
	// line to reach the test binary's stderr. A pipe that is full and no longer read, or one read
	// too slowly, would hold the write and keep the helper alive, so after the budget the helper
	// exits and a copy still pending is lost. The line is in its stderr file either way. Kept well
	// under the failure bounds of the tests that wait for the exit.
	exitCopyBudget = 2 * time.Second
)

// testStderr is the test binary's stderr inside a helper, set by Helper before fn runs; nil
// outside a helper.
var testStderr *os.File

// Stderr returns where a helper writes what its test's output must show even when the test
// process ends without running its cleanups, as a go test -timeout panic ends it. Inside a helper
// each write goes to the helper's stderr file, then to the stderr the test binary was given; the
// helper writes both itself, so nothing in the test process has to be alive. Outside a helper it
// is os.Stderr.
//
// Only writes through this writer are copied: a helper's own panic trace stays in its stderr file,
// which the test's cleanup prints when the test fails. A write returns once both copies are
// written, so while the test binary's stderr is a full pipe nobody reads, writes through this
// writer block; the helper's exit when its test process ends does not wait for them (see Helper).
func Stderr() io.Writer {
	if testStderr == nil {
		return os.Stderr
	}
	return io.MultiWriter(os.Stderr, testStderr)
}

// Helper runs fn and exits the process when the environment marker names this helper, and
// otherwise returns at once. Call it from the test binary's TestHelperProcess, once per helper;
// in a normal test run every call is a no-op.
//
// While fn runs, the helper watches its stdin, the pipe Start holds the write end of. A test
// process that ends without its cleanups (killed, interrupted, os.Exit, a panic off the test
// goroutine) leaves nothing to stop its helpers; the kernel closes the pipe whichever way it
// ended, so the helper reads end-of-file and, in this order, writes why to its stderr file, arms a
// timer that exits 1 after exitCopyBudget, attempts the copy to the test binary's stderr, and exits 1
// as soon as that write returns (#208). A stalled reader of that stderr therefore cannot keep it
// alive; a copy still pending when the timer fires is lost. fn must not read stdin.
func Helper(name string, fn func()) {
	if name == "" || os.Getenv(markerEnv) != name {
		return
	}
	testStderr = os.NewFile(testStderrFD, "test-stderr")
	go func() {
		how := "stdin reached end-of-file"
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			how = "reading stdin: " + err.Error()
		}
		line := fmt.Sprintf("prochost: helper %s exiting: test process ended (%s)\n", name, how)
		_, _ = io.WriteString(os.Stderr, line)
		// The copy may block for good, behind this write or behind an earlier one through Stderr
		// that holds the file; the timer ends the helper either way.
		time.AfterFunc(exitCopyBudget, func() { os.Exit(1) })
		_, _ = io.WriteString(testStderr, line)
		os.Exit(1)
	}()
	fn()
	os.Exit(0)
}

// ExitStatus is how a helper ended: Code is its exit code, or -1 when a signal ended it, and
// Signal is that signal, zero otherwise.
type ExitStatus struct {
	Code   int
	Signal syscall.Signal
}

// Process is one running helper. Signals go to its whole process group.
type Process struct {
	name           string
	pid            int
	stdout, stderr string // output files

	done   chan struct{} // closed once the child has been reaped
	status ExitStatus    // valid once done is closed
	err    error         // a wait error other than the exit status; valid once done is closed
}

// Start re-executes the test binary to run the helper name, with env added to this process's
// environment, in a new process group. Output goes to files under t.TempDir(), and the child also
// inherits this process's stderr for Stderr. t's cleanup kills the group, waits for the child and,
// if t has failed by then, writes the child's stdout and stderr to the test log.
func Start(t testing.TB, name string, env ...string) (*Process, error) {
	t.Helper()
	if name == "" {
		return nil, errors.New("prochost: Start with an empty helper name")
	}
	base := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name()) + "-" + name + "-"
	stdout, err := os.CreateTemp(t.TempDir(), base+"*.stdout")
	if err != nil {
		return nil, fmt.Errorf("prochost: stdout file: %w", err)
	}
	defer func() { _ = stdout.Close() }()
	stderr, err := os.Create(strings.TrimSuffix(stdout.Name(), ".stdout") + ".stderr")
	if err != nil {
		return nil, fmt.Errorf("prochost: stderr file: %w", err)
	}
	defer func() { _ = stderr.Close() }()

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(append(os.Environ(), env...), markerEnv+"="+name)
	cmd.Stdout, cmd.Stderr = stdout, stderr // files, so Wait copies nothing
	// Descriptor 3 in the child (testStderrFD): a file, so the child gets it directly and nothing
	// in this process copies; see Stderr.
	cmd.ExtraFiles = []*os.File{os.Stderr}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// The helper exits when this pipe reaches end-of-file (see Helper). cmd keeps the write end
	// open, and the reaper holds cmd until the child has exited, so the end closes only when the
	// helper is gone or this process is.
	if _, err := cmd.StdinPipe(); err != nil {
		return nil, fmt.Errorf("prochost: stdin pipe for helper %s: %w", name, err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("prochost: start helper %s: %w", name, err)
	}
	p := &Process{name: name, pid: cmd.Process.Pid, stdout: stdout.Name(), stderr: stderr.Name(), done: make(chan struct{})}
	// The reaper is joined by the cleanup below, which kills the group first.
	go p.reap(cmd)
	t.Cleanup(func() {
		if err := p.Kill(); err != nil {
			t.Errorf("prochost: cleanup kill of helper %s (pid %d): %v", name, p.pid, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), cleanupBudget)
		defer cancel()
		if _, err := p.Wait(ctx); err != nil {
			t.Errorf("prochost: helper %s not reaped after SIGKILL: %v", name, err)
		}
		<-p.done
		// t.TempDir's own cleanup was registered before this one, so the files are still there.
		if t.Failed() {
			for _, file := range []string{p.stdout, p.stderr} {
				data, err := os.ReadFile(file)
				if err != nil {
					t.Errorf("prochost: helper %s output: %v", name, err)
					continue
				}
				t.Logf("prochost: helper %s (pid %d) %s:\n%s", name, p.pid, filepath.Ext(file)[1:], data)
			}
		}
	})
	return p, nil
}

func (p *Process) reap(cmd *exec.Cmd) {
	defer close(p.done)
	err := cmd.Wait()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		p.err = err
	}
	if cmd.ProcessState == nil {
		p.status = ExitStatus{Code: -1}
		return
	}
	ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
	switch {
	case ok && ws.Signaled():
		p.status = ExitStatus{Code: -1, Signal: ws.Signal()}
	default:
		p.status = ExitStatus{Code: cmd.ProcessState.ExitCode()}
	}
}

// signalGroup signals the process group pgid. It is a variable so a test can count the calls.
var signalGroup = func(pgid int, sig syscall.Signal) error { return syscall.Kill(-pgid, sig) }

// Signal sends sig, which must be a syscall.Signal, to the helper's process group. Once the
// helper has been reaped it sends nothing and returns an error, as Pause and Resume do.
//
// A reap that lands between the Alive check and the signal is not prevented: the kernel frees
// the pid inside the reaper's blocking wait, so no lock can sit between them, and closing the
// window needs a per-platform waitid(WNOWAIT) reaper. Reuse inside that window needs the pid
// space to wrap within microseconds; for a test harness that residual is accepted.
func (p *Process) Signal(sig os.Signal) error {
	if !p.Alive() {
		// Reaped: the group id may now name another process's group.
		return fmt.Errorf("prochost: helper %s (pid %d) has exited; no signal sent", p.name, p.pid)
	}
	s, ok := sig.(syscall.Signal)
	if !ok {
		return fmt.Errorf("prochost: signal %v is not a syscall.Signal", sig)
	}
	if err := signalGroup(p.pid, s); err != nil {
		return fmt.Errorf("prochost: signal %v to helper %s (group %d): %w", sig, p.name, p.pid, err)
	}
	return nil
}

// Pause stops the helper's process group (SIGSTOP).
func (p *Process) Pause() error { return p.Signal(syscall.SIGSTOP) }

// Resume continues the helper's process group (SIGCONT).
func (p *Process) Resume() error { return p.Signal(syscall.SIGCONT) }

// Kill kills the helper's process group (SIGKILL). Once the helper has been reaped it sends
// nothing and returns nil; a group already gone is not an error.
func (p *Process) Kill() error {
	if !p.Alive() {
		return nil // reaped: the group id may now name another process's group
	}
	if err := signalGroup(p.pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("prochost: kill helper %s (group %d): %w", p.name, p.pid, err)
	}
	return nil
}

// Alive reports whether the helper has not yet exited. It reads the host's own record of the
// child, not the pid, so a reused pid cannot make it true.
func (p *Process) Alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// Wait returns the helper's exit status once it has exited, or, when ctx ends first, ctx's error
// together with the process state last observed.
func (p *Process) Wait(ctx context.Context) (ExitStatus, error) {
	if ctx == nil {
		return ExitStatus{}, errors.New("prochost: Wait with a nil context")
	}
	select {
	case <-p.done:
		return p.status, p.err
	default:
	}
	select {
	case <-p.done:
		return p.status, p.err
	case <-ctx.Done():
		state, err := psState(p.pid)
		if err != nil {
			state = "unknown (" + err.Error() + ")"
		}
		return ExitStatus{}, fmt.Errorf("prochost: helper %s (pid %d) still running, state %s: %w", p.name, p.pid, state, ctx.Err())
	}
}

// Output returns what the helper wrote to stdout and stderr, read from the files Start captured
// them in, once it has exited; before then it returns an error, as it does when a file cannot be
// read. It exists for #967: a test that supervises a child test run must tell the intended failure
// from an unrelated one, and the child's exit 1 alone cannot, so it reads the captured output. The
// child runs as a helper rather than under a context deadline because a stuck child can survive
// the parent's package timeout; a helper ends when its test process does.
func (p *Process) Output() (stdout, stderr []byte, err error) {
	select {
	case <-p.done:
	default:
		return nil, nil, fmt.Errorf("prochost: output of helper %s (pid %d) read before it exited", p.name, p.pid)
	}
	if stdout, err = os.ReadFile(p.stdout); err != nil {
		return nil, nil, fmt.Errorf("prochost: stdout of helper %s: %w", p.name, err)
	}
	if stderr, err = os.ReadFile(p.stderr); err != nil {
		return nil, nil, fmt.Errorf("prochost: stderr of helper %s: %w", p.name, err)
	}
	return stdout, stderr, nil
}

// psState is the process state ps reports for pid, such as S, R or T (stopped).
func psState(pid int) (string, error) {
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return "", fmt.Errorf("ps stat %d: %w", pid, err)
	}
	return strings.TrimSpace(string(out)), nil
}
