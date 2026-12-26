//go:build integration

package smoke

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// holdEveryAddress holds a port on every address until the test ends and returns it.
func holdEveryAddress(t *testing.T) int {
	t.Helper()
	// Every address: the ServiceManager and the metrics server bind ":"+port, which must fail.
	return hold(t)(net.Listen("tcp", ":0"))
}

// holdLoopback is holdEveryAddress on 127.0.0.1, which the websocket output binds.
func holdLoopback(t *testing.T) int {
	t.Helper()
	return hold(t)(net.Listen("tcp4", "127.0.0.1:0"))
}

func hold(t *testing.T) func(net.Listener, error) int {
	t.Helper()
	return func(listener net.Listener, err error) int {
		t.Helper()
		if err != nil {
			t.Fatalf("hold a port: %v", err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		return listener.Addr().(*net.TCPAddr).Port
	}
}

// TestStackStartsPastATakenPort: a stack one of whose ports another listener took before the child
// bound it starts on fresh ports, at the first boot and at a restart, which keeps the platform ID.
func TestStackStartsPastATakenPort(t *testing.T) {
	for _, c := range []struct {
		name string
		hold func(*testing.T) int
		port func(*ports) *int
	}{
		{"http", holdEveryAddress, func(p *ports) *int { return &p.http }},
		{"metrics", holdEveryAddress, func(p *ports) *int { return &p.metrics }},
		{"websocket", holdLoopback, func(p *ports) *int { return &p.websocket }},
	} {
		t.Run(c.name, func(t *testing.T) {
			url := shared.Reset(t)
			o := newObserver(t, url)

			picked := pickPorts(t)
			*c.port(&picked) = c.hold(t)
			first := startStackOn(t, o, url, tierZeroStack, picked, 0)
			// At least, here and below: a fresh port can be lost too, and is then tried again.
			if first.configPatch < 1 {
				t.Fatalf("the stack booted from configuration 1.0.%d, want a later start's, 1.0.1 or above", first.configPatch)
			}
			stopStack(t, first)

			// The restart meets a held port that the configuration bucket holds too. The test holds a
			// port of its own rather than the one the first stack released, which another process
			// could take and release again; a child that fails on it writes it to the bucket.
			stored := ports{http: first.httpPort, metrics: first.metricsPort, websocket: first.websocketPort}
			*c.port(&stored) = c.hold(t)
			down, status := bootStack(t, o, url, tierZeroStack, stored, first.configPatch+1)
			if status.Code != exitPortTaken {
				t.Fatalf("the stack on a held port exited %+v, want code %d", status, exitPortTaken)
			}
			second := restartStack(t, o, url, down)
			if second.configPatch <= down.configPatch {
				t.Fatalf("the restarted stack booted from configuration 1.0.%d, want above 1.0.%d", second.configPatch, down.configPatch)
			}
			requireServing(t, second)
			if second.platform != first.platform {
				t.Fatalf("the restarted stack reports platform %q, want %q", second.platform, first.platform)
			}
			stopStack(t, second)
		})
	}
}

// requireServing fails unless s serves on the three ports it reports, which a stack still on the
// ports its configuration bucket held before would not.
func requireServing(t *testing.T, s stack) {
	t.Helper()
	requireComponentsListed(t, s)
	if url, code, _ := get(t, s, s.metricsPort, "/metrics"); code != http.StatusOK {
		t.Fatalf("GET %s: HTTP %d, want 200", url, code)
	}
	client := dialWebsocket(t, s)
	client.readSnapshot(t, map[string]stored{})
	client.close()
}

// TestStackStartFailureThatIsNotATakenPort: a port that cannot be bound for another reason is not
// reported as taken, so startStackOn fails the test instead of starting the stack again. The HTTP
// listener is the first the stack binds, and no interface has its address, so whether another process
// takes one of these ports changes nothing.
func TestStackStartFailureThatIsNotATakenPort(t *testing.T) {
	url := shared.Reset(t)
	o := newObserver(t, url)
	p := pickPorts(t)
	// The child pastes the value into its configuration, so this also sets http_host, to a
	// documentation address (RFC 5737) no interface has.
	s, status := bootStack(t, o, url, tierZeroStack, p, 0, envHTTPPort+"="+strconv.Itoa(p.http)+`, "http_host": "192.0.2.1"`)
	if s.platform != "" || status.Code != 1 {
		t.Fatalf("the stack reports platform %q and exit %+v, want none and exit code 1", s.platform, status)
	}
}

// TestStackStartFailureAtATakenPortEveryTime: a stack whose port is taken at every start ends as a
// failed start after maxStarts of them.
func TestStackStartFailureAtATakenPortEveryTime(t *testing.T) {
	url := shared.Reset(t)
	o := newObserver(t, url)
	// Passed in the environment, the port is the same at every start.
	s, status := startPastTakenPorts(t, o, url, tierZeroStack, pickPorts(t), 0,
		envHTTPPort+"="+strconv.Itoa(holdEveryAddress(t)))
	if s.platform != "" || status.Code != exitPortTaken || s.configPatch != maxStarts-1 {
		t.Fatalf("the stack reports platform %q, exit %+v and configuration 1.0.%d, want none, exit code %d and 1.0.%d",
			s.platform, status, s.configPatch, exitPortTaken, maxStarts-1)
	}
}

// TestStackStartFailureBesideATakenPort: a component that fails to start beside the taken port is
// not hidden by it. A stream over graph-index's bucket subjects makes graph-index fail in the same
// start as the websocket output. Both start only once the HTTP and metrics ports are bound, so a
// start that loses one of those first is tried again, with the websocket port still held.
func TestStackStartFailureBesideATakenPort(t *testing.T) {
	for _, c := range []struct {
		name string
		take func(*testing.T, *ports)
	}{
		{"at the first start", func(*testing.T, *ports) {}},
		{"after a taken http port", func(t *testing.T, p *ports) { p.http = holdEveryAddress(t) }},
		{"after a taken metrics port", func(t *testing.T, p *ports) { p.metrics = holdEveryAddress(t) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			url := shared.Reset(t)
			o := newObserver(t, url)
			if _, err := o.js.CreateStream(t.Context(), jetstream.StreamConfig{
				Name: "OVERLAP", Subjects: []string{"$KV." + graph.BucketOutgoingIndex + ".>"},
			}); err != nil {
				t.Fatalf("create the overlapping stream: %v", err)
			}
			p := pickPorts(t)
			c.take(t, &p)
			// Passed in the environment, the websocket port is the held one at every start.
			s, status := startPastTakenPorts(t, o, url, tierZeroStack, p, 0,
				envWebsocketPort+"="+strconv.Itoa(holdLoopback(t)))
			if s.platform != "" || status.Code != 1 {
				t.Fatalf("the stack reports platform %q and exit %+v, want none and exit code 1", s.platform, status)
			}
			_, stderr, err := s.process.Output()
			if err != nil {
				t.Fatal(err)
			}
			// Both failures happened, so the exit code is the answer to the two together.
			for _, want := range []string{"address already in use", "subjects overlap"} {
				if !strings.Contains(string(stderr), want) {
					t.Errorf("the stack's output lacks %q", want)
				}
			}
		})
	}
}

// TestOnlyPortTaken: a taken port counts only as the one cause, through the wrappers and one-error
// joins a start returns it in. Each row beside the first is one way a second cause or another
// address error can arrive; the walk refuses the first join of two whatever the order or depth.
func TestOnlyPortTaken(t *testing.T) {
	address := func(op string, errno syscall.Errno) error {
		return &net.OpError{Op: op, Net: "tcp", Err: os.NewSyscallError("bind", errno)}
	}
	taken := errs.WrapFatal(address("listen", syscall.EADDRINUSE), "websocket", "Start", "bind")
	other := errors.New("other")
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{
		{"alone, wrapped and joined with nothing", fmt.Errorf("start: %w", errors.Join(nil, fmt.Errorf("component: %w", taken))), true},
		{"a sibling's start error after it", fmt.Errorf("start: %w", errors.Join(taken, other)), false},
		{"a sibling's start error before it", fmt.Errorf("start: %w", errors.Join(other, taken)), false},
		{"a stop error", errors.Join(fmt.Errorf("start: %w", taken), fmt.Errorf("stop: %w", other)), false},
		{"two causes in one wrapper", fmt.Errorf("%w: %w", other, taken), false},
		{"a listener's other error", address("listen", syscall.EADDRNOTAVAIL), false},
		{"a dial's address in use", address("dial", syscall.EADDRINUSE), false},
		{"no error", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := onlyPortTaken(c.err); got != c.want {
				t.Fatalf("onlyPortTaken(%v) = %v, want %v", c.err, got, c.want)
			}
		})
	}
}
