package natsclient

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semengine/internal/harness/probe"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

// A publish the server is not reading holds nats.go's connection lock, which
// Drain and Close need (this test shows it at nats.go v1.55.0); Close
// must close the socket when its context ends rather than wait for nats.go's
// write timeout (one minute by default).
func TestCloseEndsAHeldWrite(t *testing.T) {
	client, proxy := newHeldClient(t, WithWriteTimeout(time.Hour))
	conn := client.GetConnection()
	published := holdPublish(t, client, proxy)

	// Own deadline: the deadline is the behaviour under test; Close must cut the held socket when its context ends
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	// A Close that waited for the write would not pass late: the hour write
	// timeout makes that wait unreachable, so such a Close hangs.
	err := within(t, startClose(ctx, client), lifecycleBound, "Close")

	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Error(t, within(t, published, lifecycleBound, "the held publish"), "the held publish succeeded")
	requireClosed(t, conn)
}

// requireClosed requires conn to reach CLOSED. It is awaited, not read once: at
// nats.go v1.54.0, when Close's drain had begun, the drain goroutine could set
// DRAINING_PUBS after natsclient's close, and closed the connection again only
// once a flush of up to 5 s had failed; seen in 2 of 160 runs of
// TestCloseEndsAHeldWrite. At v1.55.0 that goroutine returns on a closed
// connection (nats.go:6476-6480, read, not measured), but that a single read
// sees CLOSED is not promised, so the wait stays.
func requireClosed(t *testing.T, conn *nats.Conn) {
	t.Helper()
	status, err := probe.Await(t.Context(), func(context.Context) (nats.Status, error) {
		return conn.Status(), nil
	}, func(s nats.Status) bool { return s == nats.CLOSED })
	require.NoError(t, err, "the connection was not closed: status %v", status)
}

// A Subscribe held behind a write the server is not reading must not hold
// natsclient's own lock while it waits for nats.go's, or Close cannot begin,
// and so cannot cut the socket.
func TestCloseIsNotHeldByAHeldSubscribe(t *testing.T) {
	client, proxy := newHeldClient(t, WithWriteTimeout(time.Hour))
	conn := client.GetConnection()
	published := holdPublish(t, client, proxy)

	subscribed := make(chan error, 1)
	go func() {
		_, err := client.Subscribe(t.Context(), "natsclient.t2", func(context.Context, *nats.Msg) {})
		subscribed <- err
	}()
	awaitSubscribeAdmitted(t, client)

	// Own deadline: the deadline is the behaviour under test; Close must cut the held socket when its context ends
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	err := within(t, startClose(ctx, client), lifecycleBound, "Close")

	require.ErrorIs(t, err, context.DeadlineExceeded)
	// Held until Close cuts the socket, the Subscribe fails after Close has
	// begun, whichever step fails it: the connection check, nats.go's subscribe
	// or the round trip.
	require.ErrorIs(t, within(t, subscribed, lifecycleBound, "the held Subscribe"), nats.ErrConnectionClosed)
	require.Error(t, within(t, published, lifecycleBound, "the held publish"), "the held publish succeeded")
	requireClosed(t, conn)
}

// A reconnect dial holds nats.go's connection lock, as a held write does
// (measured at nats.go v1.54.0, recorded in ADR-112); Close must end the dial
// through the dialer's Cancel rather than wait for it.
func TestCloseEndsAReconnectDial(t *testing.T) {
	client := newReconnectDialClient(t)

	// Own deadline: the deadline is the behaviour under test; Close must cut the held socket when its context ends
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	// The fake reconnect dial ignores the dial timeout and ends only on the
	// dialer's Cancel, so a Close that waits for the dial instead of cutting it
	// hangs (without the cut, nats.go's 5 s dial timeout bounded Close: measured
	// at nats.go v1.54.0, recorded in ADR-112).
	err := within(t, startClose(ctx, client), 3*time.Second, "Close")
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

// A Subscribe admitted before Close began, whose connection check
// then finds the connection not connected, returns nats.ErrConnectionClosed,
// not ErrNotConnected (transport-client, the Subscribe's error order). The
// reconnect dial holds nats.go's lock until Close cuts it, and no reconnect
// succeeds after the cut, so the check runs after Close has begun and fails.
func TestSubscribeEndedByCloseIsConnectionClosed(t *testing.T) {
	client := newReconnectDialClient(t)

	subscribed := make(chan error, 1)
	go func() {
		_, err := client.Subscribe(t.Context(), "natsclient.d3", func(context.Context, *nats.Msg) {})
		subscribed <- err
	}()
	awaitSubscribeAdmitted(t, client)

	// Own deadline: the deadline is the behaviour under test; Close must cut the held socket when its context ends
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, within(t, startClose(ctx, client), lifecycleBound, "Close"), context.DeadlineExceeded)

	err := within(t, subscribed, lifecycleBound, "the held Subscribe")
	require.ErrorIs(t, err, nats.ErrConnectionClosed)
	require.NotErrorIs(t, err, ErrNotConnected)

	// The refused Subscribe is no longer owned work, so a later Close under a
	// live context sees the join end and returns nil (transport-client, "Close
	// under an ended context").
	require.NoError(t, within(t, startClose(t.Context(), client), lifecycleBound, "the second Close"))
}

// awaitSubscribeAdmitted waits until a Subscribe is counted as client-owned
// work. The count is read under TryRLock, so a Subscribe that keeps
// natsclient's lock while it waits for nats.go's keeps this wait polling, until
// go test -timeout, instead of blocking it on the lock.
func awaitSubscribeAdmitted(t *testing.T, client *Client) {
	t.Helper()
	_, err := probe.Await(t.Context(), func(context.Context) (int, error) {
		if !client.mu.TryRLock() {
			return 0, errors.New("natsclient's lock is held")
		}
		defer client.mu.RUnlock()
		return client.running[workSubscription], nil
	}, func(n int) bool { return n > 0 })
	require.NoError(t, err, "the Subscribe was never admitted")
}

// newReconnectDialClient returns a client whose connection the server has
// dropped, once nats.go's reconnect dial has begun. The first dial reaches the
// server. Every later one waits for the dialer's Cancel, as a dial to an
// address that drops every packet would, or for the end of the test, so a run
// that fails does not hold nats.go's lock for the rest of the binary.
func newReconnectDialClient(t *testing.T) *Client {
	t.Helper()
	server, err := natsserver.NewServer(&natsserver.Options{Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true})
	require.NoError(t, err)
	server.Start()
	t.Cleanup(func() {
		server.Shutdown()
		server.WaitForShutdown()
	})
	require.True(t, server.ReadyForConnections(lifecycleBound), "embedded server not ready")

	client, err := NewClient(server.ClientURL(), WithReconnectWait(10*time.Millisecond))
	require.NoError(t, err)
	entered := make(chan struct{}, 1)
	testEnded := make(chan struct{})
	var dials atomic.Int32
	client.netDial = func(d *net.Dialer, network, address string) (net.Conn, error) {
		if dials.Add(1) == 1 {
			return d.Dial(network, address)
		}
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-d.Cancel:
			return nil, errors.New("dial cancelled")
		case <-testEnded:
			return nil, errors.New("test ended")
		}
	}
	require.NoError(t, client.Connect(t.Context()))
	closeInCleanup(t, client)
	t.Cleanup(func() { close(testEnded) }) // registered after the client's Close, so it runs first

	cid, err := client.GetConnection().GetClientID()
	require.NoError(t, err)
	require.NoError(t, server.DisconnectClientByID(cid))
	within(t, entered, lifecycleBound, "the reconnect dial")
	return client
}

// heldSubject is the subject of the publish heldProxy holds.
const heldSubject = "natsclient.held"

// heldPayload is larger than the socket buffers between the client and the
// proxy, so a publish of it cannot finish while the proxy is not reading, and
// nats.go holds the connection's lock for the whole of it (nats.go:2346-2347).
const heldPayload = 16 << 20

// newHeldClient starts an embedded server whose max_payload admits
// heldPayload, and a client connected to it through a heldProxy, built with
// opts. The proxy's cleanup runs before the client's
// Close: it closes both of its sockets, which ends a held write at once, so a
// test that finds Close held does not wait a minute for the write timeout.
func newHeldClient(t *testing.T, opts ...ClientOption) (*Client, *heldProxy) {
	t.Helper()
	server, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true, MaxPayload: 32 << 20,
	})
	require.NoError(t, err)
	server.Start()
	t.Cleanup(func() {
		server.Shutdown()
		server.WaitForShutdown()
	})
	require.True(t, server.ReadyForConnections(lifecycleBound), "embedded server not ready")

	proxy := startHeldProxy(t, server.Addr().String())
	client, err := NewClient(proxy.url, opts...)
	require.NoError(t, err)
	closeInCleanup(t, client)
	t.Cleanup(proxy.close) // registered after the client's Close, so it runs first

	require.NoError(t, client.Connect(t.Context()))
	return client, proxy
}

// holdPublish starts a publish of heldPayload on heldSubject and returns once
// the proxy holds it. Its result arrives on the returned channel.
func holdPublish(t *testing.T, client *Client, proxy *heldProxy) <-chan error {
	t.Helper()
	published := make(chan error, 1)
	go func() { published <- client.Publish(t.Context(), heldSubject, make([]byte, heldPayload)) }()
	select {
	case <-proxy.held:
		return published
	case err := <-published:
		t.Fatalf("the publish returned before the proxy held it: %v", err)
	}
	return nil
}

// startClose runs Close in its own goroutine.
func startClose(ctx context.Context, client *Client) <-chan error {
	result := make(chan error, 1)
	go func() { result <- client.Close(ctx) }()
	return result
}

// within returns the value ch delivers; go test -timeout bounds the wait. The
// duration and label name the expectation at the call site.
func within[T any](t *testing.T, ch <-chan T, _ time.Duration, _ string) T {
	t.Helper()
	return <-ch
}

// heldProxy forwards each connection it accepts to the server. Once a client
// has sent the first bytes of a publish on heldSubject, the proxy reads nothing
// more from that client, as a server that has stopped reading, and closes held.
// It reads again after resume (TestWriteTimeoutAndPingIntervalOptions) or
// close.
type heldProxy struct {
	url        string
	ln         net.Listener
	server     string
	held       chan struct{}
	holdOnce   sync.Once
	resumed    chan struct{}
	resumeOnce sync.Once
	accepting  chan struct{} // closed when the accept loop has returned
	closeOnce  sync.Once
	pumps      sync.WaitGroup

	mu     sync.Mutex
	closed bool
	conns  []net.Conn
}

// startHeldProxy listens on an ephemeral loopback port and forwards to server.
// Its cleanup is registered here too, so it is closed even when the test stops
// before registering its own; close runs once.
func startHeldProxy(t *testing.T, server string) *heldProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	p := &heldProxy{
		url:       "nats://" + ln.Addr().String(),
		ln:        ln,
		server:    server,
		held:      make(chan struct{}),
		resumed:   make(chan struct{}),
		accepting: make(chan struct{}),
	}
	t.Cleanup(p.close)
	go p.accept()
	return p
}

func (p *heldProxy) accept() {
	defer close(p.accepting)
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		if !p.track(c) {
			return
		}
		p.pumps.Go(func() { p.forward(c) })
	}
}

// track records c for close, or closes it and reports false once close has
// begun.
func (p *heldProxy) track(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		_ = c.Close()
		return false
	}
	p.conns = append(p.conns, c)
	return true
}

// forward copies the server's bytes to c, and c's bytes to the server. Once c
// sends heldSubject it stops reading from c until resume or close; a later
// heldSubject does not stop it again.
func (p *heldProxy) forward(c net.Conn) {
	s, err := net.Dial("tcp", p.server)
	if err != nil {
		_ = c.Close()
		return
	}
	if !p.track(s) {
		_ = c.Close()
		return
	}
	p.pumps.Go(func() { _, _ = io.Copy(c, s) })
	marker := []byte(heldSubject)
	buf := make([]byte, 32<<10)
	var tail []byte // the end of the bytes read so far, for a marker split across reads
	for {
		n, err := c.Read(buf)
		if n > 0 {
			if _, werr := s.Write(buf[:n]); werr != nil {
				err = werr
			}
			window := append(tail, buf[:n]...)
			if bytes.Contains(window, marker) {
				p.holdOnce.Do(func() { close(p.held) })
				<-p.resumed
			}
			tail = window[max(0, len(window)-len(marker)+1):]
		}
		if err != nil {
			_ = s.Close()
			_ = c.Close()
			return
		}
	}
}

// resume makes the proxy read again from a client it holds.
func (p *heldProxy) resume() {
	p.resumeOnce.Do(func() { close(p.resumed) })
}

// close closes the listener and every socket the proxy holds, and waits for
// its goroutines. It closes the sockets before it releases a held forward, so
// the forward's next read fails rather than reaching the server.
func (p *heldProxy) close() {
	p.closeOnce.Do(func() {
		_ = p.ln.Close()
		<-p.accepting
		p.mu.Lock()
		p.closed = true
		conns := p.conns
		p.mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
		p.resume()
		p.pumps.Wait()
	})
}
