// Package natsclient provides a client for managing NATS connections and their health status.
package natsclient

import (
	"context"
	"crypto/tls"
	stderrors "errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/internal/resource"
	"github.com/c360studio/semengine/pkg/errs"
)

// ConnectionStatus represents the state of the NATS connection
type ConnectionStatus int

// Possible connection statuses
const (
	StatusDisconnected ConnectionStatus = iota
	StatusConnecting
	StatusConnected
	StatusReconnecting
)

// String returns the string representation of ConnectionStatus
func (s ConnectionStatus) String() string {
	switch s {
	case StatusDisconnected:
		return "disconnected"
	case StatusConnecting:
		return "connecting"
	case StatusConnected:
		return "connected"
	case StatusReconnecting:
		return "reconnecting"
	default:
		return "unknown"
	}
}

// Error messages
var (
	// ErrNotConnected wraps errs.ErrConnectionLost, so errs.IsTransient and
	// errs.Classify both call it transient.
	ErrNotConnected = fmt.Errorf("not connected to NATS: %w", errs.ErrConnectionLost)
)

// Status holds runtime status information for the NATS manager
type Status struct {
	Status ConnectionStatus
	RTT    time.Duration
}

// Client manages a NATS connection, its JetStream context and its health status.
type Client struct {
	urls string // comma-separated NATS server URLs for clustering support
	// status holds a ConnectionStatus. It is an atomic so Status() reads it with
	// or without mu held.
	status atomic.Int32
	logger *slog.Logger

	// NATS connection
	conn *nats.Conn
	js   jetstream.JetStream

	// Native-handle consumer claims reject duplicate fixed durable ownership
	// without retaining lifecycle handles or giving Client.Close child authority.
	internalClaimsMu sync.Mutex
	internalClaims   map[internalConsumerIdentity]*internalConsumerClaim

	// consumerReleases maps each consumer handle the client returned to the
	// channel its ownership closes once the consumer's handlers have returned
	// and its claim is released (WaitConsumerHandlers). The handle is only a
	// lookup key: nothing stops, drains or closes through it. Entries stay for
	// the client's life, so a finished handle is never mistaken for a foreign
	// one.
	consumerReleasesMu sync.Mutex
	consumerReleases   map[jetstream.ConsumeContext]<-chan struct{}

	// Connection options
	maxReconnects int
	reconnectWait time.Duration
	pingInterval  time.Duration
	writeTimeout  time.Duration
	timeout       time.Duration
	drainTimeout  time.Duration

	// netDial opens each socket the client dials: (*net.Dialer).Dial, unless a
	// test replaces it before Connect: to hold a dial open, which no portable
	// address does, or to hand over one end of a net.Pipe to a scripted
	// server, which binds no address and can run in a synctest bubble.
	netDial func(*net.Dialer, string, string) (net.Conn, error)

	// requestHandlerTimeout bounds a single SubscribeForRequests handler
	// invocation. Defaults to DefaultRequestHandlerTimeout (30s); raised per
	// deployment via the
	// SEMENGINE_NATS_REQUEST_HANDLER_TIMEOUT env var for slow-by-design
	// handlers (e.g. LLM answer synthesis on the globalSearch path).
	requestHandlerTimeout time.Duration

	// Authentication - sensitive fields cleared on close
	username string
	password string // WARNING: Consider using JWT/NKey authentication instead
	// logins holds the other ways to log in, by the name an error gives them.
	// NewClient allows one.
	logins    map[string]nats.Option
	tlsConfig *tls.Config // nil leaves TLS to the server URL and the server

	// Client identification
	clientName string

	// Metrics
	jsMetrics       *jetstreamMetrics
	metricsCancel   context.CancelFunc
	metricsInterval time.Duration

	// Callbacks
	onConnectionLost func(error)

	// Connection-loss watchdog: when set, onConnectionLost fires once the
	// connection has been continuously down for at least connectionLossTimeout.
	// Reconnecting before the timeout cancels it. Useful for callers that
	// want to bound how long the process tolerates an absent broker (e.g.
	// trigger graceful shutdown so the supervisor can restart with a fresh
	// connection instead of hot-looping in degraded mode forever).
	connectionLossTimeout time.Duration
	lossTimer             *time.Timer

	// timersMu guards lossTimer. Lock order: timersMu, then mu.
	timersMu sync.Mutex

	// Synchronization. Every status write holds mu, so a writer's ownership
	// check and its write are one step against Close and against a Connect
	// installing its connection.
	// The event handlers take mu on the nats.go dispatcher goroutine, so mu is
	// never held across a native call that dispatches or waits on dispatch
	// (Close, Drain, Flush, Subscribe and the like).
	mu sync.RWMutex

	// Lifecycle. closing is set once, by the first Close, under mu;
	// from then on only Close writes the status. owned counts admitted
	// client-owned work under the same lock, so nothing is admitted once the
	// join has seen it reach zero; running counts it per kind, for the
	// lifecycle adapter. joined is made by the first Close and closed by its
	// joiner once the cleanup has finished, the drained connection's closed
	// handler has returned and owned is zero; joinDone records that, and
	// idleWait is how the joiner waits for owned to reach zero.
	closing  bool
	owned    int
	running  map[string]int
	joined   chan struct{}
	joinDone bool
	idleWait chan struct{}

	// draining is the connection the first Close drains; drainTimedOut
	// records that nats.go reported nats.ErrDrainTimeout for it. socket is the
	// dialer of the connection Connect installed, which Close cuts.
	// awaitingClosed is set while the joiner waits for that connection's
	// closed handler, for the lifecycle adapter.
	draining       *nats.Conn
	drainTimedOut  bool
	socket         *socketDialer
	awaitingClosed *nats.Conn

	// closingSignal is closed when Close begins. subscribeOwned reads it to
	// report a failed setup as nats.ErrConnectionClosed once Close has begun,
	// and ownConsumer's goroutine to cancel its consumer's handler context.
	closingSignal chan struct{}

	// handlersRunning counts message handler invocations in flight, for the
	// lifecycle adapter.
	handlersRunning atomic.Int64

	// closedSignals holds, per connection, a channel handleClosed closes once
	// it has run: the end of that connection's event handlers (nats.go runs
	// ClosedHandler last, nats.go:6236-6252, :3637-3660). The waiter deletes
	// its entry. handleClosed cannot delete an entry nobody has asked for yet,
	// because a waiter may ask after the handler ran (a dialled connection that
	// closed by itself before Close). So an entry outlives its use only when
	// no one ever waits: the installed connection of a client that is never
	// closed, once that connection has closed by itself. A client installs at
	// most one connection, so that is at most one entry, holding no goroutine.
	closedSignalsMu sync.Mutex
	closedSignals   map[*nats.Conn]chan struct{}
}

// Kinds of background work. Each starts through
// startBackground; the name is what its drop log and the lifecycle adapter report.
const (
	workMetricsPoller  = "metrics poller"
	workClaimRelease   = "claim release"
	workConnectionLost = "connection-loss timer"

	// Client-owned work that is not a goroutine of the client's: a core
	// subscription until its delivery has ended, and a running invocation of
	// the async publish error handler.
	workSubscription    = "subscription"
	workAsyncPublishErr = "async publish error handler"
)

// startBackground is the one way the client starts work that outlives the call
// that started it. Under mu it refuses once Close has begun, and otherwise counts
// the work as client-owned before the goroutine starts. Refused work is dropped,
// never run inline: the drop is logged at debug level and false is returned.
func (m *Client) startBackground(kind string, fn func()) bool {
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		m.logDropped(kind)
		return false
	}
	finish := m.admitLocked(kind)
	m.mu.Unlock()
	go func() {
		defer finish()
		fn()
	}()
	return true
}

// admitLocked counts one unit of client-owned work of kind; mu must be held. The
// returned finish, called once the work has ended, uncounts it and wakes the
// joiner when nothing owned is left.
func (m *Client) admitLocked(kind string) func() {
	m.owned++
	if m.running == nil {
		m.running = make(map[string]int)
	}
	m.running[kind]++
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			if m.running[kind]--; m.running[kind] == 0 {
				delete(m.running, kind)
			}
			m.owned--
			if m.owned == 0 && m.idleWait != nil {
				close(m.idleWait)
				m.idleWait = nil
			}
			m.mu.Unlock()
		})
	}
}

// admitAlways counts work the client must never refuse, such as the async
// publish error handler: before the join has completed it is joined like any
// owned work; after that there is nothing left to join it to, and it runs
// uncounted.
func (m *Client) admitAlways(kind string) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.joinDone {
		return func() {}
	}
	return m.admitLocked(kind)
}

// logDropped records work refused because Close has begun. Refusing is safe:
// Close joins all work admitted before it began, and work offered after that
// never starts.
func (m *Client) logDropped(kind string) {
	m.logger.Debug("NATS client closing; background work dropped", slog.String("work", kind))
}

// isClosing reports whether Close has begun.
func (m *Client) isClosing() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.closing
}

// closedSignal returns the channel handleClosed closes once it has run for nc.
func (m *Client) closedSignal(nc *nats.Conn) chan struct{} {
	m.closedSignalsMu.Lock()
	defer m.closedSignalsMu.Unlock()
	if m.closedSignals == nil {
		m.closedSignals = make(map[*nats.Conn]chan struct{})
	}
	ch, ok := m.closedSignals[nc]
	if !ok {
		ch = make(chan struct{})
		m.closedSignals[nc] = ch
	}
	return ch
}

// awaitClosedHandler waits until handleClosed has run for nc. It takes no
// context: the only callbacks on nc's dispatcher are the client's own event
// handlers, which wait on nothing outside the client (background-work spec,
// "Close joins a goroutine that waits on nothing outside the stop").
func (m *Client) awaitClosedHandler(nc *nats.Conn) {
	<-m.closedSignal(nc)
	m.closedSignalsMu.Lock()
	delete(m.closedSignals, nc)
	m.closedSignalsMu.Unlock()
}

// NewClient creates a new NATS client with optional configuration.
// The urls parameter accepts comma-separated NATS server URLs for clustering support
// (e.g., "nats://server1:4222,nats://server2:4222").
func NewClient(urls string, opts ...ClientOption) (*Client, error) {
	c := &Client{
		urls:   urls,
		logger: slog.Default(),
		// Sensible defaults
		maxReconnects:   -1, // infinite by default
		reconnectWait:   2 * time.Second,
		pingInterval:    30 * time.Second,
		writeTimeout:    nats.DefaultFlusherTimeout,
		timeout:         5 * time.Second,
		drainTimeout:    30 * time.Second,
		netDial:         (*net.Dialer).Dial,
		metricsInterval: 30 * time.Second, // Poll JetStream stats every 30s
		// Env-resolved default (30s unless SEMENGINE_NATS_REQUEST_HANDLER_TIMEOUT
		// overrides). No option sets it (env > framework default).
		requestHandlerTimeout: resolveRequestHandlerTimeoutFromEnv(),
	}

	// Apply options
	for _, opt := range opts {
		if err := opt(c); err != nil {
			return nil, errs.WrapInvalid(err, "Client", "NewClient", "apply option")
		}
	}
	if err := c.checkOneLogin(); err != nil {
		return nil, errs.WrapInvalid(err, "Client", "NewClient", "check authentication")
	}

	c.setStatus(StatusDisconnected)

	names, _ := serverNames(urls)
	c.logger.Debug("Created NATS client", slog.String("urls", names))

	return c, nil
}

// setLogin records a way to log in under the name checkOneLogin's error gives it.
func (m *Client) setLogin(name string, login nats.Option) {
	if m.logins == nil {
		m.logins = make(map[string]nats.Option)
	}
	m.logins[name] = login
}

// checkOneLogin refuses a second way to log in, because which one nats.go and
// the server would then use depends on the two. Any "@" in the server list
// counts as a login: in a URL its login breaks, the two cannot be told apart.
// A login in a URL with WithCredentials alone is let through: it connects.
func (m *Client) checkOneLogin() error {
	if len(m.logins) == 0 {
		return nil
	}
	ways := slices.Sorted(maps.Keys(m.logins))
	if m.username != "" || m.password != "" {
		ways = append(ways, "a user name and password")
	}
	if strings.Contains(m.urls, "@") {
		ways = append(ways, "a login in a server URL")
	}
	if len(ways) > 1 {
		return fmt.Errorf("more than one way to log in to NATS is set, keep one: %s", strings.Join(ways, " and "))
	}
	return nil
}

// URLs returns the NATS server URLs (comma-separated for clustering) as given
// to NewClient. The value can hold a token or a password: do not log it.
func (m *Client) URLs() string {
	return m.urls
}

// unreadableServerURL stands in a log line for a server URL, or a list of them,
// that might show part of a credential.
const unreadableServerURL = "[unreadable server URL]"

// errServerURLs replaces the cause of a failed Connect when serverNames could
// not read every server URL, because the cause can quote a URL or what looks
// like its host.
var errServerURLs = stderrors.New("invalid or ambiguous server URLs: percent-encode the credentials, " +
	"and try one server at a time to see the cause")

// serverNames returns the scheme, host and port of each server in urls, for a
// log line, and whether it could read them all. It shows nothing that could be
// part of a credential whose special characters were not percent-encoded.
func serverNames(urls string) (names string, readable bool) {
	var shown []string
	readable = true
	for _, entry := range strings.Split(urls, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		// The comma before this entry may belong to a credential that ends at
		// this "@", and nothing marks the entry that credential began in.
		if len(shown) > 0 && strings.Contains(entry, "@") {
			return unreadableServerURL, false
		}
		name, ok := serverName(entry)
		if !ok {
			name, readable = unreadableServerURL, false
		}
		shown = append(shown, name)
	}
	return strings.Join(shown, ","), readable
}

// serverName returns the scheme, host and port of one server URL, and false
// when they cannot be told apart from a credential.
func serverName(entry string) (string, bool) {
	if !strings.Contains(entry, "://") {
		entry = "nats://" + entry
	}
	u, err := url.Parse(entry)
	if err != nil || u.Host == "" {
		return "", false
	}
	switch u.Scheme {
	case "nats", "tls", "ws", "wss":
	default: // may be the start of a token
		return "", false
	}
	// An "@" after the host means that the credential held a "/", "?" or "#",
	// and that what parsed as the host is its first part.
	_, rest, _ := strings.Cut(entry, "://")
	if end := strings.IndexAny(rest, "/?#"); end >= 0 && strings.Contains(rest[end:], "@") {
		return "", false
	}
	return u.Scheme + "://" + u.Host, true
}

// Status returns the current connection status
func (m *Client) Status() ConnectionStatus {
	return ConnectionStatus(m.status.Load())
}

// GetConnection returns the current NATS connection
func (m *Client) GetConnection() *nats.Conn {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.conn
}

// MaxPayload observes the maximum payload reported by the active NATS
// connection. The value is diagnostic and may change after it is returned;
// callers must treat the result of an actual publish as authoritative.
func (m *Client) MaxPayload() (int64, error) {
	m.mu.RLock()
	conn := m.conn
	m.mu.RUnlock()
	if conn == nil || !conn.IsConnected() {
		return 0, ErrNotConnected
	}
	return conn.MaxPayload(), nil
}

// setStatus stores the connection status. Production writers hold mu and have
// checked that they own the status.
func (m *Client) setStatus(status ConnectionStatus) {
	m.status.Store(int32(status))
}

// IsHealthy returns true if the connection is healthy
func (m *Client) IsHealthy() bool {
	return m.Status() == StatusConnected
}

// WaitForConnection waits for the connection to be established
func (m *Client) WaitForConnection(ctx context.Context) error {
	if ctx == nil {
		return nilContextError("WaitForConnection")
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("connection timeout: %w", ctx.Err())
		case <-ticker.C:
			if m.IsHealthy() {
				return nil
			}
		}
	}
}

// buildConnectionOptions builds NATS connection options from client
// configuration. The caller holds mu, under which Close clears the logins.
func (m *Client) buildConnectionOptions() []nats.Option {
	opts := []nats.Option{
		nats.MaxReconnects(m.maxReconnects),
		nats.ReconnectWait(m.reconnectWait),
		nats.PingInterval(m.pingInterval),
		nats.FlusherTimeout(m.writeTimeout),
		nats.Timeout(m.timeout),
		nats.DrainTimeout(m.drainTimeout),
		nats.DisconnectErrHandler(m.handleDisconnect),
		nats.ReconnectHandler(m.handleReconnect),
		nats.ClosedHandler(m.handleClosed),
		nats.ErrorHandler(m.handleError),
	}

	// Add authentication if configured
	if m.username != "" && m.password != "" {
		opts = append(opts, nats.UserInfo(m.username, m.password))
	}
	for _, login := range m.logins {
		opts = append(opts, login)
	}
	if m.tlsConfig != nil {
		opts = append(opts, nats.Secure(m.tlsConfig))
	}

	// Add client name if configured
	if m.clientName != "" {
		opts = append(opts, nats.Name(m.clientName))
	}

	return opts
}

// GetStatus returns current status information
func (m *Client) GetStatus() *Status {
	status := &Status{Status: m.Status()}

	// Add RTT if connected. cleanup clears m.conn under mu, so read it once under mu and use that
	// value; RTT is a round trip to the server, so it runs after mu is released.
	m.mu.RLock()
	conn := m.conn
	m.mu.RUnlock()
	if conn != nil && conn.IsConnected() {
		if rtt, err := conn.RTT(); err == nil {
			status.RTT = rtt
		}
	}

	return status
}

// Connect establishes connection to NATS server. It refuses a nil context, an
// ended context and a client that already has a connection installed, with an
// error and before any dial (TestConnectRefusesAnEndedContext). A connection
// is installed while it is connected, while nats.go reconnects it, and after
// nats.go has closed it because a finite WithMaxReconnects ran out (Status
// then reports Disconnected); that refusal matches errs.ErrAlreadyStarted. A
// Client connects once; recovery is a new Client. When its context ends during
// the attempt, it ends the dial, a host name's lookup included, or closes the
// socket while it waits for the server's answer, and returns a transient error
// matching the context's error (TestConnectEndsWithItsContext). The context
// does not bound the connection's later reconnects
// (TestReconnectAfterConnectContextEnded). Once Close has begun it returns
// nats.ErrConnectionClosed before dialling, whether or not its context has
// ended (TestConnectRefusesAnEndedContext). Connect returns an error when
// Close has begun before it finished; the connection it dialled is then closed
// and nothing it would have started runs. A Connect that returns an error has
// no event handler of the connection it dialled still running, and does not
// change the status of a connection another Connect installed. When a server
// URL cannot be read, or may show part of a credential, the error is a fixed
// transient one in place of the cause, which could quote the credential
// (TestConnectErrorQuotesNoCredential).
func (m *Client) Connect(ctx context.Context) error {
	if ctx == nil {
		return errs.WrapInvalid(stderrors.New("nil context"), "Client", "Connect", "missing context")
	}
	m.mu.RLock()
	started, closing := m.conn != nil, m.closing
	m.mu.RUnlock()
	if closing {
		return errs.Wrap(nats.ErrConnectionClosed, "Client", "Connect", "client closed")
	}
	if started {
		return errs.WrapInvalid(errs.ErrAlreadyStarted, "Client", "Connect",
			"connection already installed; a Client connects once")
	}
	if err := ctx.Err(); err != nil {
		return errs.WrapTransient(err, "Client", "Connect", "connection cancelled")
	}

	// Connecting is a status commit like any other: written only while no
	// connection is installed and Close has not begun.
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return errs.Wrap(nats.ErrConnectionClosed, "Client", "Connect", "client closed")
	}
	if m.conn == nil {
		m.setStatus(StatusConnecting)
	}
	// Close clears the logins and the TLS configuration under mu. Options built
	// after mu is released could lack them, and the dial would then reach a
	// server without the TLS the caller required
	// (TestCloseBeforeTheDialKeepsItsOptions).
	opts := m.buildConnectionOptions()
	m.mu.Unlock()
	servers, readable := serverNames(m.urls)
	m.logger.Info("Connecting to NATS", slog.String("urls", servers))

	// nats.Connect takes no context, so the context reaches the dial through
	// the dialer: when it ends, cut closes the socket and ends the dial
	// (TestConnectEndsWithItsContext). The cut is stopped, or joined if it
	// began, before the result is read, so the context touches nothing once
	// Connect returns (TestReconnectAfterConnectContextEnded). nats.go would
	// look a host name up before calling the dialer, where nothing ends the
	// lookup (nats.go:2508-2509 at v1.55.0); SkipHostLookup hands the name to
	// the dialer, whose net.Dialer resolves it under the same cut
	// (TestConnectEndsWithItsContext).
	socket := newSocketDialer(m.timeout, m.netDial)
	opts = append(opts, nats.SetCustomDialer(socket), nats.SkipHostLookup())
	stopCut := socket.cutWhenDone(ctx)
	conn, err := nats.Connect(m.urls, opts...)
	stopCut()
	if ctxErr := ctx.Err(); ctxErr != nil {
		m.discardCandidate(conn)
		m.connectFailed()
		return errs.WrapTransient(ctxErr, "Client", "Connect", "connection cancelled")
	}
	if err != nil {
		m.discardCandidate(conn)
		m.connectFailed()
		if !readable {
			err = errServerURLs
		}
		return errs.WrapTransient(err, "Client", "Connect", "establish connection")
	}

	// Initialize JetStream with new API. The async publish error handler
	// counts and logs failed async acks (asyncPublishErrHandler). Keep both
	// candidates local until admission.
	// Whether jetstream.New can fail here is not promised: a read of nats.go
	// v1.55.0, not a test, found that it fails only when an option does, and
	// that this option never does. The error is still returned, never dropped.
	js, err := jetstream.New(conn, jetstream.WithPublishAsyncErrHandler(m.asyncPublishErrHandler))
	if err != nil {
		m.discardCandidate(conn)
		m.mu.Lock()
		if !m.closing && m.conn == nil {
			m.setStatus(StatusDisconnected)
		}
		m.mu.Unlock()
		return errs.Wrap(err, "Client", "Connect", "initialize JetStream")
	}

	// Admission, under mu: once Close has begun, or another Connect has
	// installed its connection, no connection produced by this dial may become
	// Client state.
	m.mu.Lock()
	if ctxErr := ctx.Err(); ctxErr != nil {
		m.mu.Unlock()
		m.discardCandidate(conn)
		m.connectFailed()
		return errs.WrapTransient(ctxErr, "Client", "Connect", "connection cancelled")
	}
	switch {
	case m.closing:
		m.mu.Unlock()
		m.discardCandidate(conn)
		return errs.Wrap(nats.ErrConnectionClosed, "Client", "Connect", "admit connection")
	case m.conn != nil:
		// A concurrent Connect won admission; its status stands, and this
		// candidate's handlers are ignored
		// (ownsStatusLocked) and joined before this call returns.
		m.mu.Unlock()
		m.discardCandidate(conn)
		return errs.WrapInvalid(errs.ErrAlreadyStarted, "Client", "Connect", "already connected")
	}
	m.conn = conn
	m.js = js
	m.socket = socket
	m.setStatus(StatusConnected)
	m.mu.Unlock()

	m.logger.Info("Successfully connected to NATS", slog.String("urls", servers))

	// The poller starts through startBackground, so a Close that has begun
	// since admission refuses it.
	refused := false
	if m.jsMetrics != nil && m.metricsInterval > 0 {
		m.logger.Debug("Starting JetStream metrics polling", slog.Duration("interval", m.metricsInterval))
		refused = !m.startMetricsPoller()
	}

	// A Close that began after admission has already cleared the connection,
	// so Connect reports the close whether or not any optional work was
	// configured to start.
	m.mu.RLock()
	refused = refused || m.closing
	m.mu.RUnlock()
	if refused {
		return errs.Wrap(nats.ErrConnectionClosed, "Client", "Connect", "closed while starting")
	}
	return nil
}

// connectFailed marks the status Disconnected after a failed Connect, but only
// while no connection is installed and Close has not begun: a Connect that lost
// to an installed connection, or that Close overtook, owns no status.
func (m *Client) connectFailed() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || m.conn != nil {
		return
	}
	m.setStatus(StatusDisconnected)
}

// discardCandidate closes a connection this Connect dialled and did not
// install, and returns once that connection's closed handler has returned: work
// a call starts belongs to that call until it returns.
func (m *Client) discardCandidate(conn *nats.Conn) {
	if conn == nil {
		return
	}
	conn.Close()
	m.awaitClosedHandler(conn)
}

// startMetricsPoller starts the JetStream metrics poller. It reports false when
// Close has begun, in which case nothing is left running.
//
// The poller's context is a root this client owns: it outlives Connect's
// dial-scoped context on purpose, and Close cancels the poller's in-flight work
// and joins it. The cancel is published before the goroutine is admitted, so a
// Close that begins after admission finds it.
func (m *Client) startMetricsPoller() bool {
	pollCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.metricsCancel = cancel
	m.mu.Unlock()
	interval := m.metricsInterval
	if m.startBackground(workMetricsPoller, func() { m.jsMetrics.runPoller(pollCtx, interval) }) {
		return true
	}
	cancel()
	m.mu.Lock()
	m.metricsCancel = nil
	m.mu.Unlock()
	return false
}

// Close drains and closes the NATS connection and waits until everything the
// client owns has finished: its background goroutines and timer callbacks, every
// running invocation of a message handler passed to Subscribe,
// SubscribeForRequests or a Consume method, the async publish error handler, and
// the connection's event handlers. It returns nil only then. When ctx ends
// first, or has already ended, Close returns ctx.Err() at once, even while
// another Close is draining, and the cleanup continues; a later Close waits for
// the same completion. On a connection the client dialled, an ended ctx also
// closes the socket and ends a reconnect dial nats.go has in progress, so a
// write the server is not reading does not hold Close (TestCloseEndsAHeldWrite,
// TestCloseEndsAReconnectDial); a message still buffered then is not promised
// to reach the server. Once Close has begun the client starts no new work:
// background work offered after that is dropped and logged at debug level, and
// Connect, Subscribe, SubscribeForRequests and the Consume methods return
// nats.ErrConnectionClosed. Work admitted before Close began may still run
// while Close waits for it; message handlers keep handling messages already
// delivered during the drain. Status keeps its value while Close drains and
// reports Disconnected once the cleanup has finished. After a Close whose
// context cut the drain short, the native connection GetConnection returned
// reports CLOSED: nats.go v1.55.0's drain no longer moves a connection closed
// under it back to DRAINING_PUBS (nats.go:6442-6444, :6471-6480, read, not
// measured; v1.54.0's did, for up to 5 s). No event handler of the client runs
// then. A drain that runs out of time is reported by the first Close as a
// transient error wrapping nats.ErrDrainTimeout. A Close called from inside one
// of the client's callbacks waits on a join that includes its own invocation,
// so it returns ctx.Err() when its context ends and never returns nil. Close
// refuses a nil context with an error and touches nothing.
func (m *Client) Close(ctx context.Context) error {
	if ctx == nil {
		return errs.WrapInvalid(stderrors.New("nil context"), "Client", "Close", "missing context")
	}

	// Only the first Close takes the connection and runs the cleanup, bounded
	// by its own context; no lock is held while it drains, so every other
	// Close, and Connect, reaches its own context or refusal at once.
	m.mu.Lock()
	first := !m.closing
	var (
		conn         *nats.Conn
		socket       *socketDialer
		drainTimeout time.Duration
		cancelPoller context.CancelFunc
	)
	if first {
		m.closing = true
		m.joined = make(chan struct{})
		conn = m.conn
		socket = m.socket
		m.draining = conn
		close(m.closingSignalLocked())
		drainTimeout = m.drainTimeout
		cancelPoller = m.metricsCancel
		m.metricsCancel = nil
	}
	joined := m.joined
	m.mu.Unlock()

	var closeErr error
	if first {
		closeErr = m.cleanup(ctx, conn, socket, drainTimeout, cancelPoller, joined)
	}

	select {
	case <-joined:
		// An ended context is reported even when the join has also finished,
		// so a nil return always means the caller's context was live.
		if err := ctx.Err(); err != nil {
			return err
		}
		if !first {
			return nil
		}
		m.mu.RLock()
		timedOut := m.drainTimedOut
		m.mu.RUnlock()
		if closeErr == nil && timedOut {
			// nats.go gave up the drain and closed the connection itself
			// (nats.go:6349-6390); its report reached handleError before the
			// closed handler the join waited for.
			closeErr = errs.WrapTransient(nats.ErrDrainTimeout, "Client", "Close", "drain timeout")
		}
		return closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// cleanup is the first Close's work: stop the timers and the poller; drain and close the connection; clear it; write Disconnected; and
// start the joiner that closes joined. socket is conn's dialer, nil when conn
// is.
func (m *Client) cleanup(
	ctx context.Context,
	conn *nats.Conn,
	socket *socketDialer,
	drainTimeout time.Duration,
	cancelPoller context.CancelFunc,
	joined chan struct{},
) error {
	if socket != nil {
		// A write the server is not reading, or a reconnect dial, holds
		// nats.go's connection lock, which the drain and the close below wait
		// for; the cut releases it when ctx ends (TestCloseEndsAHeldWrite,
		// TestCloseEndsAReconnectDial). It is armed first, so no step waits
		// before the cut can end the wait.
		stopCut := socket.cutWhenDone(ctx)
		defer stopCut()
	}
	m.stopTimers()
	if cancelPoller != nil {
		cancelPoller()
	}

	closeErr := m.drainAndCloseConnection(ctx, conn, drainTimeout)

	m.mu.Lock()
	m.conn = nil
	m.js = nil

	// Clear sensitive credentials from memory
	m.username = ""
	m.password = ""
	m.logins = nil
	m.tlsConfig = nil

	m.setStatus(StatusDisconnected)
	m.mu.Unlock()

	go m.join(joined, conn)
	return closeErr
}

// join closes joined once conn's closed handler has returned (when conn is not
// nil) and no client-owned work is left. closing is set, so nothing is admitted
// once owned has reached zero, except through admitAlways before joinDone.
func (m *Client) join(joined chan struct{}, conn *nats.Conn) {
	if conn != nil {
		m.mu.Lock()
		m.awaitingClosed = conn
		m.mu.Unlock()
		m.awaitClosedHandler(conn)
		m.mu.Lock()
		m.awaitingClosed = nil
		m.mu.Unlock()
	}
	for {
		m.mu.Lock()
		if m.owned == 0 {
			m.joinDone = true
			close(joined)
			m.mu.Unlock()
			return
		}
		wait := make(chan struct{})
		m.idleWait = wait
		m.mu.Unlock()
		<-wait
	}
}

// guardedConsumer serializes Info() on one consumer handle.
//
// Up to nats.go v1.54.0, jetstream.Consumer.Info() was NOT safe for concurrent use on
// the same handle: it assigned the fetched ConsumerInfo to the consumer's own cache
// field with no synchronization (`p.info = resp.ConsumerInfo`). Two callers reading the
// same bound consumer at once raced inside the library, and the detector reported it
// against OUR call site; the graph-ingest lifecycle stress test confirmed it the moment
// a second reader existed. nats.go v1.55.0 keeps that field in an atomic.Pointer
// (jetstream/consumer.go:214, :222; read, not tested), so the library no longer races
// there; the guard stays, as the paragraph below says.
//
// THE GUARD IS ON THE HANDLE, NOT ON A CALL SITE, and that is the point. The same
// *jetstream.Consumer is read by the acquisition path and the metrics observer, so a
// lock around only one reader leaves the other racing the identical object. Wrapping
// once at creation means every present and future caller in this package is covered by
// construction.
//
// Embedding keeps it a jetstream.Consumer; only Info is overridden, and its signature
// must stay EXACTLY `Info(context.Context) (*jetstream.ConsumerInfo, error)` — a
// divergent signature would silently stop overriding and reopen the race.
//
// How nats.go synchronizes the field is not promised: it is a read of its source, not
// a test (unsynchronized at v1.48.0 and v1.54.0; atomic at v1.55.0 and v1.56.0, whose
// jetstream/consumer.go are the same). The guard stays either way, so a dependency bump does NOT
// retire it — do not delete it on upgrade.
type guardedConsumer struct {
	jetstream.Consumer
	infoMu sync.Mutex
}

// Info serializes the underlying call. The lock is held across the network round trip
// because the library's Info() writes its cache at the END (unsynchronized up to
// v1.54.0; an atomic store at v1.55.0, jetstream/consumer.go:214; read, not promised).
func (g *guardedConsumer) Info(ctx context.Context) (*jetstream.ConsumerInfo, error) {
	g.infoMu.Lock()
	defer g.infoMu.Unlock()
	return g.Consumer.Info(ctx)
}

// CachedInfo serializes the READ of the same field Info writes.
//
// Overriding it is not optional. jetstream.Consumer includes CachedInfo, implemented as
// a bare `return p.info` — the exact field Info assigns. Guarding only Info would leave
// the promoted CachedInfo racing the guarded writer, so the "every caller is covered"
// claim above would be false for it. No caller in this repo uses Consumer.CachedInfo
// today; this closes the hole rather than waiting for one to open it.
func (g *guardedConsumer) CachedInfo() *jetstream.ConsumerInfo {
	g.infoMu.Lock()
	defer g.infoMu.Unlock()
	return g.Consumer.CachedInfo()
}

// isBenignDrainError reports whether Drain reached the desired terminal state
// before this client asked it to. Other failures remain observable so cleanup
// cannot silently hide deadline, cancellation, or transport errors.
func isBenignDrainError(err error) bool {
	return stderrors.Is(err, nats.ErrConnectionClosed)
}

// drainAndCloseConnection drains and closes the NATS connection.
func (m *Client) drainAndCloseConnection(ctx context.Context, conn *nats.Conn, drainTimeout time.Duration) error {
	if conn == nil {
		return nil
	}

	// Use context deadline for drain timeout if available
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 && remaining < drainTimeout {
			drainTimeout = remaining
		}
	}

	closed := conn.StatusChanged(nats.CLOSED)
	defer conn.RemoveStatusListener(closed)

	if err := conn.Drain(); err != nil {
		if isBenignDrainError(err) {
			return nil
		}
		drainErr := errs.Wrap(err, "Client", "Close", "drain connection")
		m.logger.Error("Drain error", slog.Any("error", err))
		if !conn.IsClosed() {
			conn.Close()
		}
		return drainErr
	}

	drainTimer := time.NewTimer(drainTimeout)
	defer drainTimer.Stop()

	select {
	case <-closed:
		return nil
	case <-drainTimer.C:
		// Reported the same way as the native drain's own timeout (Close), so
		// one errors.Is check holds whichever timer ran out first.
		drainErr := errs.WrapTransient(
			fmt.Errorf("drain timeout after %v: %w", drainTimeout, nats.ErrDrainTimeout),
			"Client", "Close", "drain timeout",
		)
		m.logger.Error("Drain timeout, force closing", slog.Duration("drain_timeout", drainTimeout))
		if !conn.IsClosed() {
			conn.Close()
		}
		return drainErr
	case <-ctx.Done():
		drainErr := errs.Wrap(ctx.Err(), "Client", "Close", "context cancelled during drain")
		m.logger.Error("Context cancelled during drain, force closing")
		if !conn.IsClosed() {
			conn.Close()
		}
		return drainErr
	}
}

// RTT returns the round-trip time to the NATS server
func (m *Client) RTT() (time.Duration, error) {
	m.mu.RLock()
	conn := m.conn
	m.mu.RUnlock()

	if conn == nil || !conn.IsConnected() {
		return 0, ErrNotConnected
	}

	return conn.RTT()
}

type nativeSubscription interface {
	Drain() error
	IsValid() bool
	SetClosedHandler(func(subject string))
	Unsubscribe() error
}

// Subscription wraps a NATS subscription for lifecycle management.
type Subscription struct {
	sub nativeSubscription

	drainOnce sync.Once
	drainErr  error
	done      chan struct{}
	doneOnce  sync.Once
	onEnd     func()
}

// newSubscription wraps sub; onEnd runs when its delivery has ended.
func newSubscription(sub nativeSubscription, onEnd func()) *Subscription {
	s := &Subscription{sub: sub, done: make(chan struct{}), onEnd: onEnd}
	// nats.go calls the closed handler once, after the delivery goroutine
	// exits, on drain, unsubscribe, and connection close alike.
	sub.SetClosedHandler(func(string) { s.closeDone() })
	if !sub.IsValid() {
		// Closed before the handler was set, so it may never fire; doneOnce
		// makes a late fire harmless.
		s.closeDone()
	}
	return s
}

// closeDone runs on the nats.go delivery goroutine, so it must not block.
func (s *Subscription) closeDone() {
	s.doneOnce.Do(func() {
		close(s.done)
		if s.onEnd != nil {
			s.onEnd()
		}
	})
}

// Unsubscribe unsubscribes from the subject
func (s *Subscription) Unsubscribe() error {
	if s == nil || s.sub == nil {
		return nil
	}
	return s.sub.Unsubscribe()
}

// Drain stops new deliveries and returns once the subscription's delivery
// goroutine has exited, so every callback has returned. If the connection
// closes before or during the drain, Drain still returns nil after the
// in-flight callback returns (TestSubscriptionDrainConnectionClosesMidDrain,
// with a stand-in subscription); messages queued but not yet delivered may be
// discarded, because core NATS is at-most-once. If ctx ends first, Drain
// returns ctx's error and a later call rejoins the same native drain; it never
// starts a second one.
func (s *Subscription) Drain(ctx context.Context) error {
	if ctx == nil {
		return nilContextErrorOf("Subscription", "Drain")
	}
	if s == nil || s.sub == nil {
		return nil
	}
	s.drainOnce.Do(func() {
		// A closed connection ends the subscription; done still joins the
		// in-flight callback.
		if err := s.sub.Drain(); !stderrors.Is(err, nats.ErrConnectionClosed) {
			s.drainErr = err
		}
	})
	if s.drainErr != nil {
		return s.drainErr
	}
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Subscribe subscribes to a NATS subject with context propagation.
// Each message handler receives the full *nats.Msg to access Subject, Data, Headers, etc.
// This is essential for wildcard subscriptions where the actual subject differs from the pattern.
// Returns a Subscription handle that can be used to unsubscribe. Once Close has
// begun it returns nats.ErrConnectionClosed and subscribes nothing. Close joins
// every running invocation of handler.
//
// When Subscribe returns a subscription, the server has read its SUB:
// Subscribe sends a PING on the connection it subscribed on and waits for the
// PONG, which the server sends once it has read the SUB, so a message or request
// sent to that server from any connection after the call returns finds the
// subscription, unless the server refused the SUB (for permissions, or for the
// connection's limit on subscriptions). A refused SUB is not reported here:
// Subscribe returns the subscription and nil, and a client that connected with
// Connect logs the refusal at error level. The wait for the PONG ends when the
// server answers, when ctx ends, or when DefaultRequestTimeout has passed,
// whichever comes first. ctx does not end a wait for the connection itself:
// while the server is not reading and the connection's send buffer is full,
// Subscribe, like every call that writes on the connection, waits for each held
// write on the connection, its own or another goroutine's, until that write
// completes or nats.go's write timeout (one minute by default) ends it, so it
// can be held a minute or more. If ctx has already ended, Subscribe sends no
// SUB and returns a transient error matching ctx's error. Nothing here says
// when a responder in another component has subscribed, or what holds after a
// reconnect or across the servers of a cluster.
//
// When the wait does not complete, or Close has begun when it ends, Subscribe
// ends the subscription (it unsubscribes it, so it is not restored on a
// reconnect; on a connection Close is draining or has closed, Close ends it) and
// returns no subscription and the first of these errors that holds:
//   - nats.ErrConnectionClosed, if Close has begun;
//   - a transient error matching context.Canceled or context.DeadlineExceeded,
//     if ctx ended or DefaultRequestTimeout passed;
//   - a transient error matching ErrNotConnected, and not
//     nats.ErrConnectionClosed, if the connection was lost or closed by anything
//     but Close.
//
// It does not wait for a running invocation of handler; Close joins that
// invocation.
//
// ctx is used for the setup only (the subscribe and the round trip above) and
// is not retained. Each handler invocation's context descends from a context
// the client owns for this subscription, not from ctx: ending ctx after the
// call returned does not end a handler. The client cancels that context after
// Close has begun, also after Unsubscribe while a handler still runs, and once
// delivery has ended and the last invocation has returned. A handler's context
// also ends when its 30-second processing timeout passes, and carries the trace
// from the message's headers when it has one, and no value of ctx. Unsubscribe
// stops delivery but does not wait for a running handler; Subscription.Drain
// returning nil is what proves every handler has returned.
//
// A panic in handler is recovered: it is logged at error level with the subject
// and the stack, and counted as handler_panic, and the subscription goes on with
// its next message. The message is lost, and no reply is sent for it. A lock the
// handler held stays held unless a defer releases it, and a panic in a goroutine
// the handler started still ends the process.
func (m *Client) Subscribe(ctx context.Context, subject string, handler func(context.Context, *nats.Msg)) (*Subscription, error) {
	// Refused here: subscribeOwned reads ctx for the setup.
	if ctx == nil {
		return nil, nilContextError("Subscribe")
	}
	handlerCtx, cancelHandlers := clientOwnedHandlerContext()
	return m.subscribeOwned(ctx, "Subscribe", subject, cancelHandlers, func(*nats.Conn) nats.MsgHandler {
		return func(msg *nats.Msg) {
			defer m.recoverCoreHandler(msg, nil)

			// Create per-message context with timeout
			msgCtx, cancel := context.WithTimeout(handlerCtx, 30*time.Second)
			defer cancel()

			// Extract trace context from message headers
			if tc := ExtractTrace(msg); tc != nil {
				msgCtx = ContextWithTrace(msgCtx, tc)
			}

			handler(msgCtx, msg)
		}
	})
}

// subscribeOwned makes a client-owned core subscription: admitted before the
// native subscribe, refused once Close has begun, counted until its delivery
// has ended, with each handler invocation observed. build makes the native
// callback for the connection the subscription is made on. It returns the
// subscription only once the server has read its SUB: a PING on that connection
// and its PONG. ctx and DefaultRequestTimeout bound the wait for the PONG, not
// the waits for nats.go's connection lock that each step here makes.
//
// cancelHandlers cancels the context the client owns for the subscription's
// handlers; every caller gives one. subscribeOwned calls it when it returns
// before the subscription is watched; after that the watcher calls it after
// Close has begun and once the last handler invocation has returned.
func (m *Client) subscribeOwned(
	ctx context.Context, operation, subject string, cancelHandlers context.CancelFunc,
	build func(conn *nats.Conn) nats.MsgHandler,
) (*Subscription, error) {
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		cancelHandlers()
		return nil, errs.Wrap(nats.ErrConnectionClosed, "Client", operation, "client closed")
	}
	// Checked before acting: with a PONG and an ended context both ready, the
	// round trip's select would pick one at random.
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		cancelHandlers()
		return nil, errs.WrapTransient(err, "Client", operation, "subscribe")
	}
	conn := m.conn
	if conn == nil {
		m.mu.Unlock()
		cancelHandlers()
		return nil, ErrNotConnected
	}
	d := newOwnedDelivery(m, slog.String("ack_policy", "core"))
	finish := m.admitLocked(workSubscription)
	closing := m.closingSignalLocked()
	m.mu.Unlock()
	// Called after mu is released: IsConnected waits for the connection's
	// lock, which a held write keeps, and Close needs mu to begin
	// (TestCloseIsNotHeldByAHeldSubscribe).
	if !conn.IsConnected() {
		finish()
		cancelHandlers()
		select {
		case <-closing:
			return nil, errs.Wrap(nats.ErrConnectionClosed, "Client", operation, "client closed")
		default:
			return nil, ErrNotConnected
		}
	}

	cb := build(conn)
	sub, err := conn.Subscribe(subject, func(msg *nats.Msg) {
		d.run(func() string { return msg.Subject }, func() { cb(msg) })
	})
	if err != nil {
		finish()
		cancelHandlers()
		// Once Close has begun, nats.go refuses with ErrConnectionDraining or
		// ErrConnectionClosed (nats.go:5114-5119); Close having begun decides,
		// as at the connection check above.
		select {
		case <-closing:
			return nil, errs.Wrap(nats.ErrConnectionClosed, "Client", operation, "client closed")
		default:
			return nil, err
		}
	}
	s := newSubscription(sub, d.end)
	go m.watchOwnedSubscription(d, closing, cancelHandlers, finish)

	// The round trip runs on conn, the connection the SUB went to.
	roundTrip, cancel := context.WithTimeout(ctx, DefaultRequestTimeout)
	rtErr := conn.FlushWithContext(roundTrip)
	cancel()
	m.mu.RLock()
	closed := m.closing
	m.mu.RUnlock()
	if rtErr == nil && !closed {
		return s, nil
	}

	// Fail closed. Unsubscribing removes the subscription from the connection's
	// set, so nats.go does not restore it on a reconnect, and queues its UNSUB.
	// An Unsubscribe error means the subscription is already ending: it is closed,
	// or its connection is draining or closed, as once Close has begun
	// (nats.go:5400-5407); Close's drain or the close ends it. The call does not
	// wait for a running handler: the watcher above keeps the subscription owned
	// until its delivery ends, so Close joins that handler.
	_ = sub.Unsubscribe()
	switch {
	case closed:
		// First, because Close's drain timeout or ended context closes the
		// connection, which ends the round trip with nats.ErrConnectionClosed, as
		// a lost connection does. Close having begun decides, whatever the round
		// trip's outcome.
		return nil, errs.Wrap(nats.ErrConnectionClosed, "Client", operation, "client closed")
	case ctx.Err() != nil:
		return nil, errs.WrapTransient(ctx.Err(), "Client", operation, "register with server")
	case stderrors.Is(rtErr, nats.ErrConnectionClosed):
		// The connection was lost, or closed by anything but this client's Close.
		return nil, errs.WrapTransient(ErrNotConnected, "Client", operation, "register with server")
	default:
		// DefaultRequestTimeout passed: rtErr is context.DeadlineExceeded, the only
		// other error FlushWithContext returns here (nats.go context.go:174-215).
		return nil, errs.WrapTransient(rtErr, "Client", operation, "register with server")
	}
}

// watchOwnedSubscription is a client-owned subscription's share of Close's join;
// it was admitted with the subscription and finishes once the subscription's
// delivery has ended and its last handler invocation has returned. Close drains
// the client's connection, which ends the subscriptions made on it. It calls
// cancelHandlers as soon as Close begins, also when delivery has already ended
// while a handler still runs, and once the last handler invocation has returned,
// as ownConsumer does. No test distinguishes that "already ended" branch for a
// core subscription.
func (m *Client) watchOwnedSubscription(
	d *ownedDelivery, closing <-chan struct{}, cancelHandlers context.CancelFunc, finish func(),
) {
	defer finish()
	defer cancelHandlers()
	select {
	case <-d.done:
	case <-closing:
		cancelHandlers()
		<-d.done
	}
}

// closingSignalLocked returns the channel the first Close closes; mu must be held.
func (m *Client) closingSignalLocked() chan struct{} {
	if m.closingSignal == nil {
		m.closingSignal = make(chan struct{})
	}
	return m.closingSignal
}

// Publish publishes a message to a NATS subject
func (m *Client) Publish(ctx context.Context, subject string, data []byte) error {
	if ctx == nil {
		return nilContextError("Publish")
	}
	m.mu.RLock()
	conn := m.conn
	m.mu.RUnlock()

	if conn == nil || !conn.IsConnected() {
		return ErrNotConnected
	}

	// Auto-generate trace if none exists
	if _, ok := TraceContextFromContext(ctx); !ok {
		ctx = ContextWithTrace(ctx, NewTraceContext())
	}

	msg := &nats.Msg{Subject: subject, Data: data}
	InjectTrace(ctx, msg)

	return conn.PublishMsg(msg)
}

// JetStream returns the JetStream context
func (m *Client) JetStream() (jetstream.JetStream, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.js == nil {
		return nil, errs.WrapTransient(
			fmt.Errorf("JetStream not initialized"),
			"Client", "JetStream", "get JetStream context")
	}

	return m.js, nil
}

// PublishToStream publishes to a JetStream stream with automatic trace context propagation.
// If no trace context exists in ctx, one is auto-generated for distributed tracing.
func (m *Client) PublishToStream(ctx context.Context, subject string, data []byte) error {
	if ctx == nil {
		return nilContextError("PublishToStream")
	}
	js, err := m.streamJetStream()
	if err != nil {
		return err
	}
	_, err = js.PublishMsg(ctx, streamMsg(ctx, subject, data, ""))
	return err
}

// PublishToStreamWithMsgID publishes to a JetStream stream stamping the
// Nats-Msg-Id header so the server's duplicate-detection window collapses
// re-publishes/redeliveries of the same logical event to a single store.
//
// This is the producer half of the at-least-once idempotency contract
// (ADR-055): graph-ingest's stream consumer is at-least-once and MergeEntity
// APPENDS triples on merge, so a redelivered born-once entity payload would
// double-apply its triples without dedup. Callers pass a DETERMINISTIC msgID
// for the logical event (e.g. "<loopID>:spawn", "<entityID>:v<n>") so a
// retry/redelivery carries the same ID.
//
// Scope of the guarantee: dedup only holds WITHIN the stream's configured
// duplicate window (config.StreamConfig.Duplicates; the NATS server default is
// 2m when unset: server/stream.go:1903 at nats-server v2.15.2, read, not
// measured). Redelivery outside that window — e.g. DeliverPolicy:all replay on
// consumer recreation — can still re-append. An empty msgID is equivalent to
// PublishToStream (no dedup), so this is a safe drop-in.
func (m *Client) PublishToStreamWithMsgID(ctx context.Context, subject string, data []byte, msgID string) error {
	if ctx == nil {
		return nilContextError("PublishToStreamWithMsgID")
	}
	js, err := m.streamJetStream()
	if err != nil {
		return err
	}
	_, err = js.PublishMsg(ctx, streamMsg(ctx, subject, data, msgID))
	return err
}

// streamJetStream makes the checks every synchronous stream publish makes before it builds its
// message: the client is connected and has a JetStream context. Its errors come back to each
// caller unchanged and uncounted.
func (m *Client) streamJetStream() (jetstream.JetStream, error) {
	if m.Status() != StatusConnected {
		return nil, ErrNotConnected
	}
	return m.JetStream()
}

// streamMsg builds the message every stream publish sends, synchronous or async. It carries ctx's
// trace, or a new one when ctx has none, so every stream message can be traced, and a
// Nats-Msg-Id header when msgID is not empty.
func streamMsg(ctx context.Context, subject string, data []byte, msgID string) *nats.Msg {
	if _, ok := TraceContextFromContext(ctx); !ok {
		ctx = ContextWithTrace(ctx, NewTraceContext())
	}
	msg := &nats.Msg{
		Subject: subject,
		Data:    data,
	}
	if msgID != "" {
		// Initialize the header here (rather than relying on InjectTrace,
		// which early-returns when no trace context is present) so the
		// dedup ID is always carried.
		msg.Header = make(nats.Header)
		msg.Header.Set(nats.MsgIdHdr, msgID)
	}
	InjectTrace(ctx, msg)
	return msg
}

// asyncPublishErrHandler is the connection-level handler jetstream-go invokes for
// every failed async publish ack. It records the failure in the JetStream
// metrics and logs it; the ack's own error also reaches the publisher through
// its future.
//
// It runs on nats.go goroutines that have no end signal (jetstream/publish.go:408,
// :491, :607-624; jetstream.go:1288-1307), so each invocation is client-owned work
// that Close joins. It is never refused: its metric and log still count failed
// acks during a drain.
func (m *Client) asyncPublishErrHandler(_ jetstream.JetStream, msg *nats.Msg, err error) {
	defer m.admitAlways(workAsyncPublishErr)()
	if m.jsMetrics != nil {
		m.jsMetrics.recordError("publish_async")
	}
	subject := ""
	if msg != nil {
		subject = msg.Subject
	}
	m.logger.Debug("Async publish ack failed",
		slog.String("subject", subject),
		slog.Any("error", err),
	)
}

// publishToStreamAsync is the async publish path behind PublishBatchToStream.
// It publishes to a JetStream stream WITHOUT blocking on the PubAck, returning a
// jetstream.PubAckFuture whose Ok()/Err() carry the eventual server
// acknowledgement. It makes streamJetStream's checks with a check of ctx between
// them, builds the message with streamMsg, then enqueues via PublishMsgAsync.
//
// The enqueue itself is synchronous: a disconnected client returns
// ErrNotConnected, a cancelled context returns its error, and a full in-flight
// window past the stall wait returns jetstream's ErrTooManyStalledMsgs — in all
// of which the returned future is nil. Failed acks are delivered on the
// future's Err() channel and counted by the connection-level async error
// handler.
func (m *Client) publishToStreamAsync(ctx context.Context, subject string, data []byte) (jetstream.PubAckFuture, error) {
	if m.Status() != StatusConnected {
		return nil, ErrNotConnected
	}

	// Honor a cancelled context before enqueuing (PublishMsgAsync takes no ctx,
	// so this is the only cancellation point on the async path).
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	js, err := m.JetStream()
	if err != nil {
		return nil, err
	}

	future, err := js.PublishMsgAsync(streamMsg(ctx, subject, data, ""))
	if err != nil {
		return nil, err
	}
	return future, nil
}

// PublishBatchToStream publishes every message in msgs to one subject via the
// async path, waits for all acks, and returns a single aggregate error.
// Per-subject ordering from this single calling goroutine is preserved: the
// async path stores messages in publish order
// (TestIntegration_PublishToStreamAsync_Ordering); the order after nats.go
// retries a publish that met no responders is not promised. It is the
// convenience path for bursty producers that do not need per-message futures.
//
// ctx does not end a wait behind a write the server is not reading: each publish
// is written under nats.go's connection lock, so such a write holds the batch
// until it completes or nats.go's write timeout (one minute by default,
// WithWriteTimeout) ends it (measured at nats.go v1.55.0, ADR-112).
//
// The drain waits on THIS batch's own futures, not the JetStream context's
// connection-global PublishAsyncComplete, so a concurrent async producer on the same Client cannot
// make this batch over-wait. If ctx is cancelled before all acks arrive, it
// returns the context error rather than hanging
// (TestIntegration_PublishBatchToStream_CtxCancel); the already-enqueued publishes
// still resolve in the background, and a failed ack is still counted by the
// async error handler. An enqueue error stops further enqueuing
// but already-enqueued messages are still drained. Ack failures are accounted
// once by asyncPublishErrHandler — this loop only collects them for the returned
// error (accounting here too would double-count).
func (m *Client) PublishBatchToStream(ctx context.Context, subject string, msgs [][]byte) error {
	if ctx == nil {
		return nilContextError("PublishBatchToStream")
	}
	if len(msgs) == 0 {
		return nil
	}
	// Fail fast on an already-cancelled context so nothing is enqueued.
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("PublishBatchToStream: context already cancelled: %w", err)
	}

	futures := make([]jetstream.PubAckFuture, 0, len(msgs))
	var enqueueErr error
	for _, data := range msgs {
		future, err := m.publishToStreamAsync(ctx, subject, data)
		if err != nil {
			enqueueErr = err
			break
		}
		futures = append(futures, future)
	}

	// Drain this batch's own futures, honoring ctx. Each future is already
	// in-flight, so waiting in order costs only the slowest ack, not the sum.
	errsList := make([]error, 0)
	if enqueueErr != nil {
		errsList = append(errsList, fmt.Errorf("enqueue stopped after %d of %d messages: %w",
			len(futures), len(msgs), enqueueErr))
	}
	ackFailures := 0
	for i, future := range futures {
		select {
		case <-future.Ok():
		case ackErr := <-future.Err():
			ackFailures++
			errsList = append(errsList, ackErr)
		case <-ctx.Done():
			// ctx.Done() and this future's completion can be ready in the same
			// instant; select then picks at random. Re-check the future
			// non-blocking so a publish that actually resolved is counted, not
			// spuriously reported cancelled — this preserves the "a batch that
			// finished draining before the cancel returns success" guarantee
			// (feedback_select_race_on_pre_cancelled_ctx).
			select {
			case <-future.Ok():
			case ackErr := <-future.Err():
				ackFailures++
				errsList = append(errsList, ackErr)
			default:
				return fmt.Errorf("PublishBatchToStream: context cancelled while draining "+
					"(%d of %d resolved, %d still pending): %w",
					i, len(futures), len(futures)-i, ctx.Err())
			}
		}
	}
	if len(errsList) == 0 {
		return nil
	}
	// Failed publishes = messages that never enqueued + messages whose ack failed.
	failed := (len(msgs) - len(futures)) + ackFailures
	return fmt.Errorf("PublishBatchToStream: %d of %d publishes failed (%d ack failures): %w",
		failed, len(msgs), ackFailures, stderrors.Join(errsList...))
}

// GetStream gets an existing JetStream stream.
//
// Its jetstream.ErrStreamNotFound means "not on this connection, now" — it is a
// point-in-time probe, not durable evidence of absence. A clustered node that
// has not applied the meta assignment may also answer it for a stream that
// exists; that is not measured, since no test here runs a cluster.
// A caller deciding something for the process lifetime wants ErrStreamNotVisible
// out of the guarded consumer setup instead; see that sentinel and the package doc.
func (m *Client) GetStream(ctx context.Context, name string) (jetstream.Stream, error) {
	if ctx == nil {
		return nil, nilContextError("GetStream")
	}

	if m.Status() != StatusConnected {
		return nil, ErrNotConnected
	}

	js, err := m.JetStream()
	if err != nil {
		return nil, err
	}

	stream, err := js.Stream(ctx, name)
	if err != nil {
		// ErrStreamNotFound is a successful probe result (the stream is absent on
		// this connection right now), not a transport or availability failure, so
		// it is not counted as an error in the metrics. This seam is deliberately
		// NOT wired to the consumer setup path's stream-visibility wait: a cheap
		// probe stays cheap. Its answer is not evidence of absence — see the
		// package doc, and ErrStreamNotVisible for the answer that is.
		if !stderrors.Is(err, jetstream.ErrStreamNotFound) {
			m.jsMetrics.recordError("get_stream")
		}
		return nil, err
	}

	// Track stream for metrics collection
	m.jsMetrics.trackStream(name, stream)

	return stream, nil
}

// CreateKeyValueBucket creates or gets a KV bucket with configuration
func (m *Client) CreateKeyValueBucket(ctx context.Context, cfg jetstream.KeyValueConfig) (jetstream.KeyValue, error) {
	if ctx == nil {
		return nil, nilContextError("CreateKeyValueBucket")
	}

	if m.Status() != StatusConnected {
		return nil, ErrNotConnected
	}

	js, err := m.JetStream()
	if err != nil {
		return nil, err
	}

	// Try to get existing bucket first
	bucket, err := js.KeyValue(ctx, cfg.Bucket)
	if err == nil {
		// Bucket already exists, use it
		m.logger.Info("Using existing KV bucket", slog.String("bucket", cfg.Bucket))
		return withListingCheck(js, bucket), nil
	}

	// Bucket doesn't exist, try to create it
	bucket, err = js.CreateKeyValue(ctx, cfg)
	if err != nil {
		// nats.go joins ErrBucketExists to a create that finds the bucket's
		// stream already there: a race with another creator
		// (TestCreateKeyValueOfAnExistingBucketIsErrBucketExists).
		if stderrors.Is(err, jetstream.ErrBucketExists) {
			m.logger.Info("KV bucket already exists (race condition), attempting to get existing bucket",
				slog.String("bucket", cfg.Bucket),
			)
			// Try to get the existing bucket
			bucket, err = js.KeyValue(ctx, cfg.Bucket)
			if err != nil {
				return nil, errs.Wrap(err, "Client", "CreateKeyValueBucket",
					fmt.Sprintf("access existing bucket %s", cfg.Bucket))
			}
			m.logger.Info("Successfully accessed existing KV bucket", slog.String("bucket", cfg.Bucket))
			return withListingCheck(js, bucket), nil
		}
		// Real error, record failure
		return nil, err
	}

	// Successfully created new bucket
	m.logger.Info("Created new KV bucket", slog.String("bucket", cfg.Bucket))
	return withListingCheck(js, bucket), nil
}

// GetKeyValueBucket gets an existing KV bucket
func (m *Client) GetKeyValueBucket(ctx context.Context, name string) (jetstream.KeyValue, error) {
	if ctx == nil {
		return nil, nilContextError("GetKeyValueBucket")
	}

	if m.Status() != StatusConnected {
		return nil, ErrNotConnected
	}

	js, err := m.JetStream()
	if err != nil {
		return nil, err
	}

	bucket, err := js.KeyValue(ctx, name)
	if err != nil {
		return nil, err
	}

	return withListingCheck(js, bucket), nil
}

// bucketLookupInterval is the pause between two of WaitForBucket's lookups.
const bucketLookupInterval = 500 * time.Millisecond

// WaitForBucket looks the KV bucket up until it exists, for a component that
// depends on a bucket another component creates at its own startup.
//
// timeout is how long the wait may take; zero or less is refused as invalid.
// WaitForBucket looks at once and then again 500 ms after each failed lookup,
// until timeout has passed or ctx ends. Each lookup's context ends after 5 s, so
// one the server does not answer is followed by another while time remains.
//
// The error names the bucket. It matches context.DeadlineExceeded when the time
// ran out, or ctx's error when ctx ended, and also the last lookup's own error,
// such as jetstream.ErrBucketNotFound or ErrNotConnected. The server does not
// answer a lookup the user has no permission for, so that lookup's error is
// context.DeadlineExceeded; the refusal is in the client's "NATS error" log line.
//
// Neither timeout, ctx nor those 5 s end a lookup behind a write the server is not
// reading: each is a JetStream request, and such a write holds it until the
// write completes or nats.go's write timeout (one minute by default,
// WithWriteTimeout) ends it (measured at nats.go v1.55.0, ADR-112).
func (m *Client) WaitForBucket(ctx context.Context, name string, timeout time.Duration) (jetstream.KeyValue, error) {
	if ctx == nil {
		return nil, nilContextError("WaitForBucket")
	}
	if timeout <= 0 {
		return nil, errs.WrapInvalid(fmt.Errorf("timeout %s is not above zero", timeout),
			"Client", "WaitForBucket", fmt.Sprintf("wait for bucket %q", name))
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var result jetstream.KeyValue
	watcher := resource.NewWatcher(name, func(checkCtx context.Context) error {
		bucket, err := m.GetKeyValueBucket(checkCtx, name)
		if err != nil {
			return err
		}
		result = bucket
		return nil
	}, resource.Config{
		StartupAttempts: math.MaxInt, // waitCtx ends the wait
		StartupInterval: bucketLookupInterval,
		Logger:          m.logger,
	})
	if err := watcher.WaitForStartup(waitCtx); err != nil {
		return nil, fmt.Errorf("wait for bucket %q (timeout %s): %w", name, timeout, err)
	}
	return result, nil
}

// DeleteKeyValueBucket deletes a KV bucket
func (m *Client) DeleteKeyValueBucket(ctx context.Context, name string) error {
	if ctx == nil {
		return nilContextError("DeleteKeyValueBucket")
	}

	if m.Status() != StatusConnected {
		return ErrNotConnected
	}

	js, err := m.JetStream()
	if err != nil {
		return err
	}

	err = js.DeleteKeyValue(ctx, name)
	if err != nil {
		return err
	}

	return nil
}

// ListKeyValueBuckets lists all KV buckets
func (m *Client) ListKeyValueBuckets(ctx context.Context) ([]string, error) {
	if ctx == nil {
		return nil, nilContextError("ListKeyValueBuckets")
	}

	if m.Status() != StatusConnected {
		return nil, ErrNotConnected
	}

	js, err := m.JetStream()
	if err != nil {
		return nil, err
	}

	// KeyValue stores are implemented as JetStream streams with "KV_" prefix
	names := []string{}
	streamsCh := js.ListStreams(ctx)

	// StreamInfoLister is actually a channel of *StreamInfo
	for stream := range streamsCh.Info() {
		if stream != nil {
			// KV buckets are streams with "KV_" prefix
			if len(stream.Config.Name) > 3 && stream.Config.Name[:3] == "KV_" {
				bucketName := stream.Config.Name[3:] // Remove "KV_" prefix
				names = append(names, bucketName)
			}
		}
	}

	if err := streamsCh.Err(); err != nil {
		return nil, err
	}

	return names, nil
}

// ownsStatusLocked reports whether an event of nc may change the status: nc is
// the installed connection and Close has not begun. A rejected Connect
// candidate, or one not yet admitted, is not client state. Tests call the
// handlers with a nil connection on a client that holds none. mu must be held, and the
// caller writes before releasing it, so the check and the write are one step.
func (m *Client) ownsStatusLocked(nc *nats.Conn) bool {
	return !m.closing && nc == m.conn
}

// Event handlers for NATS connection
func (m *Client) handleDisconnect(nc *nats.Conn, err error) {
	m.mu.Lock()
	if nc != m.conn {
		m.mu.Unlock()
		return
	}
	if !m.closing {
		m.setStatus(StatusReconnecting)
	}
	m.mu.Unlock()

	// Once Close has begun the status is Close's, and arming is refused and
	// logged as dropped work.
	m.armConnectionLossTimer(err)
}

func (m *Client) handleReconnect(nc *nats.Conn) {
	m.mu.Lock()
	if !m.ownsStatusLocked(nc) {
		m.mu.Unlock()
		return
	}
	m.setStatus(StatusConnected)
	m.mu.Unlock()
	m.cancelConnectionLossTimer()
}

// armConnectionLossTimer starts the connection-loss watchdog if it is
// configured and not already armed. Idempotent across repeated disconnects:
// a second disconnect without an intervening reconnect reuses the original
// timer so the elapsed grace measures from the *first* loss of contact.
func (m *Client) armConnectionLossTimer(disconnectErr error) {
	if m.connectionLossTimeout <= 0 {
		return
	}

	m.mu.RLock()
	cb := m.onConnectionLost
	m.mu.RUnlock()
	if cb == nil {
		return
	}

	m.timersMu.Lock()
	defer m.timersMu.Unlock()
	if m.isClosing() {
		// Close has begun, so arming is refused: a timer armed now would
		// outlive the join.
		m.logDropped(workConnectionLost)
		return
	}
	if m.lossTimer != nil {
		return
	}
	var timer *time.Timer
	// timer is read only under timersMu, where it was written.
	timer = time.AfterFunc(m.connectionLossTimeout, func() {
		m.connectionLossFired(func() bool { return m.lossTimer == timer }, disconnectErr)
	})
	m.lossTimer = timer
}

// connectionLossFired is the connection-loss timer's body. It enters through
// startBackground before doing anything, so once Close has begun the callback
// is dropped, not run, and Close joins a callback that was admitted. current,
// called under timersMu, reports whether the timer that fired is still the
// armed one.
func (m *Client) connectionLossFired(current func() bool, disconnectErr error) {
	m.startBackground(workConnectionLost, func() {
		m.timersMu.Lock()
		if current() {
			m.lossTimer = nil
		}
		m.timersMu.Unlock()

		// Re-read the callback under the main lock so a concurrent option
		// change doesn't race us into firing on a stale handle.
		m.mu.RLock()
		fire := m.onConnectionLost
		m.mu.RUnlock()
		if fire != nil {
			fire(disconnectErr)
		}
	})
}

// cancelConnectionLossTimer stops the watchdog if armed. Safe to call when
// no timer is pending.
func (m *Client) cancelConnectionLossTimer() {
	m.timersMu.Lock()
	defer m.timersMu.Unlock()
	if m.lossTimer != nil {
		m.lossTimer.Stop()
		m.lossTimer = nil
	}
}

// stopTimers stops the connection-loss timer. A timer that has already fired enters
// startBackground, which Close has closed by then.
func (m *Client) stopTimers() {
	m.timersMu.Lock()
	defer m.timersMu.Unlock()
	if m.lossTimer != nil {
		m.lossTimer.Stop()
		m.lossTimer = nil
	}
}

// handleClosed is the connection's last event handler (nats.go:6236-6252). Once
// it has run, every earlier event handler of nc has returned, so it signals the
// waits of Close and of a losing Connect.
func (m *Client) handleClosed(nc *nats.Conn) {
	m.mu.Lock()
	if m.ownsStatusLocked(nc) {
		m.setStatus(StatusDisconnected)
	}
	m.mu.Unlock()
	if nc != nil {
		ch := m.closedSignal(nc)
		m.closedSignalsMu.Lock()
		select {
		case <-ch:
		default:
			close(ch)
		}
		m.closedSignalsMu.Unlock()
	}
}

// droppingConsumerAttrs names the stream and the consumer behind sub, for a line whose subject is
// only an inbox. nats.go keeps both names to itself, so the server is asked for them, only while nc
// is connected. consumer_available false says the names could not be had, also while nats.go is
// making an ordered consumer again. A subscription that is not JetStream's has neither, and nothing
// is sent for it.
//
// The question is one request on nats.go's callback goroutine, which reports a reconnect too. The
// server's answer is waited for at most the JetStream request wait, 5 s by default, but that is no
// bound on this call: IsConnected and the request both need nats.go's connection lock, and a write
// the server is not reading holds it until the connection's write timeout (ADR-112).
func droppingConsumerAttrs(nc *nats.Conn, sub *nats.Subscription) []any {
	// InitialConsumerPending answers from memory and succeeds only when the consumer has a name, so
	// only then would ConsumerInfo send a request. Without one it answers from memory as well.
	if _, err := sub.InitialConsumerPending(); err == nil && (nc == nil || !nc.IsConnected()) {
		return []any{slog.Bool("consumer_available", false)}
	}
	info, err := sub.ConsumerInfo()
	switch {
	case err == nil:
		return []any{slog.String("stream", info.Stream), slog.String("consumer", info.Name)}
	case stderrors.Is(err, nats.ErrTypeSubscription): // not JetStream's
		return nil
	default:
		return []any{slog.Bool("consumer_available", false)}
	}
}

func (m *Client) handleError(nc *nats.Conn, sub *nats.Subscription, err error) {
	if nc != nil && stderrors.Is(err, nats.ErrDrainTimeout) {
		// nats.go gave up the drain Close started (nats.go:6374-6375); Close
		// reports it.
		m.mu.Lock()
		if nc == m.draining {
			m.drainTimedOut = true
		}
		m.mu.Unlock()
	}

	attrs := []any{slog.Any("error", err)}
	if sub != nil {
		attrs = append(attrs, slog.String("subject", sub.Subject))
		if sub.Queue != "" {
			attrs = append(attrs, slog.String("queue", sub.Queue))
		}
		if stderrors.Is(err, nats.ErrSlowConsumer) {
			if dropped, droppedErr := sub.Dropped(); droppedErr == nil {
				attrs = append(attrs, slog.Int("dropped", dropped))
			} else {
				attrs = append(attrs, slog.Bool("dropped_available", false))
			}
			attrs = append(attrs, droppingConsumerAttrs(nc, sub)...)
		}
	}

	// The refusal is counted before the line is written, so a reader of the line finds it counted.
	// The reason comes from the error's type: nats.go reports a refused PUB and a refused SUB with
	// the same type and no subscription, and their text is not a contract (ADR-112).
	if m.jsMetrics != nil {
		switch {
		case stderrors.Is(err, nats.ErrPermissionViolation):
			m.jsMetrics.serverRefusals.WithLabelValues("permission_violation").Inc()
		case stderrors.Is(err, nats.ErrMaxSubscriptionsExceeded):
			m.jsMetrics.serverRefusals.WithLabelValues("max_subscriptions_exceeded").Inc()
		}
	}

	// Log error for debugging
	m.logger.Error("NATS error", attrs...)
	// Don't record failure here as it may be called for non-connection errors
}
