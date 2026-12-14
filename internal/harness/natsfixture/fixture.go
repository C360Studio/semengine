// Package natsfixture gives one test one disposable, real NATS server in a container (capability
// nats-fixture). It works over nats.go and testcontainers-go directly and offers no start, connect
// or bucket-prefix knobs (nats-fixture › "No start knobs").
//
// Start succeeds only after JetStream answers; Stop closes the connection and removes the
// container, which removes everything in it. Test-only: the contract test TestImportGraph refuses
// any production import.
package natsfixture

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"net"
	neturl "net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	// cleanupBudget is the fresh finite authority New's t.Cleanup gives Stop. The test's own
	// context is already cancelled when cleanups run.
	cleanupBudget = 60 * time.Second
	// startAttempts bounds how many times the start phase tries to create and start a container when
	// another process binds the host port freePort just released before Docker binds it (#345). That
	// gap is open on every operating system, whatever family freePort picks in, so the retry stays.
	startAttempts = 2
	// readyLog is the line nats-server logs once per boot when it accepts clients.
	readyLog = "Server is ready"
	// brokerConfig is where the config file for WithMaxPayload and WithMaxPending lands in the
	// container.
	brokerConfig = "/etc/nats/semengine-fixture.conf"
)

// imagePin is the pin file, the one spelling of the NATS image (harness-boundaries › "One image
// pin"); pinnedImage reads it.
//
//go:embed nats-image
var imagePin string

// digestImage is a NATS image named by its content digest, with or without a tag.
var digestImage = regexp.MustCompile(`^nats(:[A-Za-z0-9][A-Za-z0-9._-]*)?@sha256:[0-9a-f]{64}$`)

// pinnedImage returns the one image line of a pin file, skipping blank lines and # comments, and
// refuses a file without exactly one, or one that is not a digest reference: a tag alone can be
// re-pointed under a running repository.
func pinnedImage(file string) (string, error) {
	var images []string
	for line := range strings.SplitSeq(file, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			images = append(images, line)
		}
	}
	if len(images) != 1 {
		return "", fmt.Errorf("the image pin holds %d image lines, want exactly one", len(images))
	}
	if !digestImage.MatchString(images[0]) {
		return "", fmt.Errorf("the image pin %q is not a digest reference (nats[:tag]@sha256:<64 hex>)", images[0])
	}
	return images[0], nil
}

// Fixture is one test's NATS server. Its methods are called from the test's own goroutine. It
// holds no context.Context.
type Fixture struct {
	errorf func(format string, args ...any)
	logf   func(format string, args ...any) // the test log, for a failed Start's container log
	// readPort reads the container's mapped client port: readMappedPort, or a test's replacement
	// that fails the mapped-port phase. It is the fixture's one per-fixture test seam; pickPort is
	// the package-level one.
	readPort func(context.Context, testcontainers.Container) (string, error)

	mu sync.Mutex // guards everything below; never held across a Docker or NATS call

	used          bool
	container     testcontainers.Container
	containerID   string
	url           string
	nc            *nats.Conn
	js            jetstream.JetStream
	maxPayload    int64  // broker max_payload in bytes, from WithMaxPayload
	maxPayloadSet bool   // unset leaves the broker default
	maxPending    int64  // broker max_pending in bytes, from WithMaxPending
	maxPendingSet bool   // unset leaves the broker default
	testName      string // the test New was given; empty on a shared server
	provisional   string // evidence folder an explicit Stop wrote, removed if the test passes
}

// Option configures a fixture's broker; New applies it before any Docker call.
type Option func(*Fixture)

// WithMaxPayload starts the broker with max_payload set to n bytes, so a test can reach a payload
// bound without building a megabyte message. Without it the broker's own default applies. Start
// refuses an n below 1 before any Docker call.
func WithMaxPayload(n int64) Option {
	return func(f *Fixture) { f.maxPayload, f.maxPayloadSet = n, true }
}

// WithMaxPending starts the broker with max_pending set to n bytes: how much a connection may have
// waiting to be sent before the broker closes it as a slow consumer. Without it the broker's own
// default applies. Start refuses an n below 1 before any Docker call.
func WithMaxPending(n int64) Option {
	return func(f *Fixture) { f.maxPending, f.maxPendingSet = n, true }
}

// brokerConfigFile is the config file the options ask for, empty when none does.
func (f *Fixture) brokerConfigFile() string {
	var b strings.Builder
	if f.maxPayloadSet {
		fmt.Fprintf(&b, "max_payload: %d\n", f.maxPayload)
	}
	if f.maxPendingSet {
		fmt.Fprintf(&b, "max_pending: %d\n", f.maxPending)
	}
	return b.String()
}

// TB is what New uses of its caller: a test passes its *testing.T, and a program run by Task
// passes its own, which runs the cleanups when it exits and treats an Errorf as a failure. Failed
// and Name tell the cleanup whether, and under what name, to keep the server's evidence.
type TB interface {
	Helper()
	Errorf(format string, args ...any)
	Logf(format string, args ...any)
	Cleanup(func())
	Failed() bool
	Name() string
}

// New binds a fixture to its caller and registers a Stop, under fresh bounded authority, as the
// caller's cleanup. It makes no Docker call.
func New(t TB, opts ...Option) *Fixture {
	t.Helper()
	f := &Fixture{errorf: t.Errorf, logf: t.Logf, readPort: readMappedPort, testName: t.Name()}
	for _, opt := range opts {
		opt(f)
	}
	t.Cleanup(func() {
		f.mu.Lock()
		id, provisional := f.containerID, f.provisional
		f.mu.Unlock()
		switch {
		case t.Failed() && provisional != "":
			// Written before Stop tried to remove the server; a failed Stop may have stopped it
			// since, so a fresh read could only replace this with a connection error.
			t.Logf("natsfixture: server evidence kept in %s", provisional)
		case t.Failed() && id != "":
			f.keepEvidence(t.Name()+"-own-"+shortID(id), t.Logf)
		case provisional != "":
			// The test passed: what its explicit Stop wrote is not evidence of anything.
			if err := os.RemoveAll(provisional); err != nil {
				t.Logf("natsfixture: remove unneeded server evidence %s: %v", provisional, err)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), cleanupBudget)
		defer cancel()
		if err := f.stop(ctx, false); err != nil {
			t.Errorf("natsfixture: cleanup Stop: %v; still held: %v", err, f.remaining())
		}
	})
	return f
}

// Start starts one NATS container with JetStream from the pinned image, connects, and returns once
// JetStream answers. Every operation runs under ctx. A failure returns an error naming the phase
// (phaseError lists them), after removing whatever Start created; only a start-phase failure where
// Docker reports the picked host port "address already in use" tries a second container. A second
// Start returns ErrAlreadyUsed.
func (f *Fixture) Start(ctx context.Context) error {
	if ctx == nil {
		return errors.New("natsfixture: Start with a nil context")
	}
	// Refusals before any action consume nothing: the fixture can still be started.
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.maxPayloadSet && f.maxPayload < 1 {
		return fmt.Errorf("natsfixture: max payload %d bytes: the broker needs at least 1", f.maxPayload)
	}
	if f.maxPendingSet && f.maxPending < 1 {
		return fmt.Errorf("natsfixture: max pending %d bytes: the broker needs at least 1", f.maxPending)
	}
	f.mu.Lock()
	used := f.used
	f.mu.Unlock()
	if used {
		return ErrAlreadyUsed
	}
	f.mu.Lock()
	f.used = true
	f.mu.Unlock()

	return f.attempt(ctx)
}

// attempt runs the Start phases once. On failure it rolls back what it created and returns a
// *phaseError.
func (f *Fixture) attempt(ctx context.Context) error {
	fail := func(phase string, cause error) error {
		f.mu.Lock()
		id := f.containerID
		f.mu.Unlock()
		fe := &phaseError{phase: phase, containerID: id, parentErr: ctx.Err(), cause: cause}
		fe.cleanup = f.rollbackAttempt(ctx)
		return fe
	}
	// run runs one phase and turns a cancelled parent into that phase's failure even when the
	// operation itself returned success: work finished after cancellation is not accepted.
	run := func(phase string, op func() error) error {
		err := op()
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return fail(phase, err)
		}
		return nil
	}

	var image string
	if err := run("image", func() error {
		var err error
		image, err = pinnedImage(imagePin)
		return err
	}); err != nil {
		return err
	}

	// The image's entrypoint prefixes nats-server to flag arguments. JetStream stores in the
	// container's own filesystem: the fixture creates no volume. The password keeps out a client
	// from another test process: one whose own broker went away keeps redialling that broker's host
	// port, and a broker started later on the same machine can be handed that port.
	token := rand.Text()
	cmd := []string{"--port", "4222", "--js", "--auth", token}
	config := f.brokerConfigFile()
	if config != "" {
		// nats-server has no command-line flag for max_payload or max_pending, so they go in a
		// config file copied in before the container starts; the flags above still apply over it.
		// The file is in the container's writable layer, so a Restart keeps the limits.
		cmd = append(cmd, "--config", brokerConfig)
	}
	req := testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        image,
			Labels:       map[string]string{testLabel: labelValue()},
			ExposedPorts: []string{clientPort},
			Cmd:          cmd,
			WaitingFor:   wait.ForLog(readyLog),
		},
		Started: true,
	}
	var c testcontainers.Container
	if err := run("start", func() error {
		prepareDocker(ctx, f.logf)
		var startErr error
		for attempt := range startAttempts {
			if attempt > 0 {
				if cerr := f.rollbackAttempt(ctx); cerr != nil {
					return errors.Join(startErr, fmt.Errorf("cleanup before retry: %w", cerr))
				}
			}
			hostPort, err := pickPort()
			if err != nil {
				return errors.Join(startErr, err)
			}
			if config != "" {
				// testcontainers copies Files in a PostCreates hook before ContainerStart, draining the
				// Reader, so each attempt gets a new one (not promised by testcontainers;
				// TestStartRetriesOnceOnPortInUse checks the limit after a retry).
				req.Files = []testcontainers.ContainerFile{{
					Reader:            strings.NewReader(config),
					ContainerFilePath: brokerConfig,
					FileMode:          0o644,
				}}
			}
			req.HostConfigModifier = func(hc *container.HostConfig) {
				hc.PortBindings = network.PortMap{network.MustParsePort(clientPort): {{HostPort: hostPort}}}
			}
			c, err = testcontainers.GenericContainer(ctx, req)
			// GenericContainer can return a live container together with its error (generic.go:81,86);
			// it is owned from this moment either way.
			if c != nil {
				f.mu.Lock()
				f.container, f.containerID = c, c.GetContainerID()
				f.mu.Unlock()
			}
			if err == nil {
				return nil
			}
			startErr = errors.Join(startErr, err)
			if !isAddressInUse(err) {
				return startErr
			}
		}
		return startErr
	}); err != nil {
		return err
	}

	var host, port string
	if err := run("host", func() error {
		var err error
		host, err = c.Host(ctx)
		return err
	}); err != nil {
		return err
	}
	if err := run("mapped-port", func() error {
		var err error
		port, err = f.mappedPort(ctx, c)
		return err
	}); err != nil {
		return err
	}
	url := clientURL(token, host, port)

	if err := run("connect", func() error {
		nc, err := connect(ctx, url)
		if nc != nil {
			f.mu.Lock()
			f.nc = nc
			f.mu.Unlock()
		}
		return err
	}); err != nil {
		return err
	}
	if err := run("jetstream-ready", func() error {
		f.mu.Lock()
		nc := f.nc
		f.mu.Unlock()
		js, err := jetstream.New(nc)
		if err != nil {
			return err
		}
		err = jetStreamReady(ctx, js)
		if err == nil {
			f.mu.Lock()
			f.js = js
			f.mu.Unlock()
		}
		return err
	}); err != nil {
		return err
	}

	f.mu.Lock()
	f.url = url
	f.mu.Unlock()
	return nil
}

// pickPort is freePort; a test in this package swaps it to give the start phase a port a listener
// already holds, exercising the port-in-use retry against Docker.
var pickPort = freePort

// isAddressInUse reports whether Docker refused to start the container because another process
// bound the host port between freePort's close and Docker's bind (#345).
func isAddressInUse(err error) bool {
	return err != nil && strings.Contains(err.Error(), "address already in use")
}

// freePort asks the operating system for a free TCP port on every IPv4 address and releases it, so
// the start phase can give Docker that exact host port. It picks with "tcp4" because Docker's bind
// was seen on every IPv4 address (in its "address already in use" error text; Docker's choice is
// not promised), and an every-address "tcp" pick was handed a port a daemon held on 127.0.0.1
// (#390). That a "tcp4" pick skips a port an IPv4 socket holds was measured on one Mac (go1.26.10,
// macOS 26.5.2), not promised. Left to pick, Docker Desktop for Mac takes the next port of a
// counter of its own, which does not see the Mac's listeners, and a container whose port a Mac
// process holds runs with an empty port list (#209; measured on one Mac, not promised;
// TestStartPastHeldPorts). The macOS kernel hands ports out in sequence (measured on one Mac, not
// promised), so a port-0 listener does not get this port back until the range wraps; a process
// that binds it before Docker does fails the container start with "address already in use", which
// the start phase retries once with a new port (TestStartRetriesOnceOnPortInUse). Restart keeps the
// binding (TestRestartURLDials).
func freePort() (string, error) {
	l, err := net.Listen("tcp4", ":0")
	if err != nil {
		return "", err
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	return port, l.Close()
}

// mappedPort reads the host port Docker mapped to the container's client port. A failed read also
// says what an inspect of the container showed, or why the inspect failed, so an empty port list
// is named in the error (#180, #209).
func (f *Fixture) mappedPort(ctx context.Context, c testcontainers.Container) (string, error) {
	port, err := f.readPort(ctx, c)
	if err == nil {
		return port, nil
	}
	shown, ierr := inspect(ctx, c)
	if ierr != nil {
		return "", fmt.Errorf("%w (inspect failed: %v)", err, ierr)
	}
	return "", fmt.Errorf("%w (inspect: %s)", err, shown)
}

// rollbackAttempt removes what a failed Start created, each operation under its own fresh
// bounded context, and writes the container's log to the test log first. It returns nil only when
// Docker reported the container removed; otherwise the container stays held for a later Stop.
func (f *Fixture) rollbackAttempt(ctx context.Context) error {
	f.mu.Lock()
	nc, c, id := f.nc, f.container, f.containerID
	f.nc = nil
	f.mu.Unlock()
	if nc != nil {
		nc.Close() // nothing of the test's is in flight on a connection Start never returned
	}
	if c == nil {
		return nil
	}
	logErr := rollback(ctx, func(rctx context.Context) error {
		logs, err := containerLogs(rctx, c)
		if len(logs) > 0 && f.logf != nil {
			f.logf("natsfixture: failed Start, container %s log:\n%s", shortID(id), logs)
		}
		return err
	})
	if logErr != nil {
		f.report("natsfixture: container log of the failed Start not captured: %v", logErr)
	}
	err := rollback(ctx, func(rctx context.Context) error {
		return c.Terminate(rctx)
	})
	if err != nil {
		return fmt.Errorf("container %s: %w", shortID(id), err)
	}
	f.mu.Lock()
	f.container, f.containerID = nil, ""
	f.mu.Unlock()
	return nil
}

// clientURL is the broker's client URL, its password in the user part, which nats.go sends as the
// connection's token.
func clientURL(token, host, port string) string {
	return (&neturl.URL{Scheme: "nats", User: neturl.User(token), Host: net.JoinHostPort(host, port)}).String()
}

// URL is the broker's client URL, carrying its password, on the host port the start phase picked
// (freePort); Restart keeps both.
func (f *Fixture) URL() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.url
}

// JetStream is the JetStream context on the fixture's own connection, which Stop closes; there is
// deliberately no accessor for that connection. Tests needing a connection of their own dial URL
// and close it themselves. Stop does not wait for in-flight async publishes.
func (f *Fixture) JetStream() jetstream.JetStream {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.js
}

// report surfaces a failed Start's container log that could not be read as a test error: the
// log is how a developer learns why the container failed.
func (f *Fixture) report(format string, args ...any) {
	if f.errorf != nil {
		f.errorf(format, args...)
	}
}
