//go:build integration

package smoke

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"syscall"
	"testing"
)

// holdEveryAddress holds port, or one it picks for 0, on every address until the test ends and
// returns it.
func holdEveryAddress(t *testing.T, port int) int {
	t.Helper()
	// Every address: the ServiceManager and the metrics server bind ":"+port, which must fail.
	return hold(t, port)(net.Listen("tcp", ":"+strconv.Itoa(port)))
}

// holdLoopback is holdEveryAddress on 127.0.0.1, which the websocket output binds.
func holdLoopback(t *testing.T, port int) int {
	t.Helper()
	return hold(t, port)(net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))))
}

// hold keeps the listener until the test ends. A port a stopped stack released may have been taken
// by another process already, which holds it just as well.
func hold(t *testing.T, port int) func(net.Listener, error) int {
	t.Helper()
	return func(listener net.Listener, err error) int {
		t.Helper()
		if port != 0 && errors.Is(err, syscall.EADDRINUSE) {
			return port
		}
		if err != nil {
			t.Fatalf("hold port %d: %v", port, err)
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
		hold func(*testing.T, int) int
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
			*c.port(&picked) = c.hold(t, 0)
			first := startStackOn(t, o, url, tierZeroStack, picked, 0)
			if first.configPatch != 1 {
				t.Fatalf("the stack booted from configuration 1.0.%d, want 1.0.1, the second start's", first.configPatch)
			}
			stopStack(t, first)

			served := ports{http: first.httpPort, metrics: first.metricsPort, websocket: first.websocketPort}
			c.hold(t, *c.port(&served))
			second := restartStack(t, o, url, first)
			if second.configPatch != 2 {
				t.Fatalf("the restarted stack booted from configuration 1.0.%d, want 1.0.2, the second start's", second.configPatch)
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
// reported as taken, so startStackOn fails the test instead of starting the stack again.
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
