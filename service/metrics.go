package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"

	"github.com/c360studio/semengine/internal/lifecycleguard"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/security"
)

// Metrics is a service that provides the Prometheus metrics endpoint. On its
// own it serves a metric.Server on its configured port between Start and Stop.
// Composed by the service manager, the manager claims that server before any
// service starts, serves it around every service, and reports whether it
// serves; Metrics is then healthy while it does.
type Metrics struct {
	*BaseService

	config   MetricsConfig
	registry *metric.MetricsRegistry
	security security.Config

	// lifecycle admits one Start and makes Stop the only stop (ADR-113).
	lifecycle lifecycleguard.Guard

	// mu guards the fields below it.
	mu sync.Mutex
	// server is the server Metrics started on its own, set from its bind until
	// a Stop released it. It stays nil when the manager claimed the server.
	server *metric.Server
	// lifecycleCalled is set once Start runs or Stop is called, after which the
	// manager's claim is refused.
	lifecycleCalled bool
	managerClaimed  bool
	managerHealthy  bool

	// testListener, when set, is the listener the server serves on in place of
	// the configured port. Only this package's tests set it, before Start or the
	// manager's claim: port 0 means the default 9090, here and in
	// metric.NewServer, so no configuration asks for a port the kernel picks.
	// Production code never sets it, so a configured Metrics always binds its
	// configured port, and it is read only when the server starts, so setting it
	// cannot replace a running server's listener.
	testListener net.Listener
}

// MetricsConfig holds configuration for the metrics service
// Simple struct - no UnmarshalJSON, no Enabled field
type MetricsConfig struct {
	Port int    `json:"port"`
	Path string `json:"path"`

	// Host is the IP address, IPv4 or IPv6 without a zone, the metrics listener
	// binds. Empty binds every interface.
	Host string `json:"host,omitempty"`
}

// Validate checks if the configuration is valid
func (c MetricsConfig) Validate() error {
	if c.Port < 0 || c.Port > 65535 {
		return fmt.Errorf("invalid port: %d", c.Port)
	}
	if err := validateBindHost("host", c.Host); err != nil {
		return err
	}
	if c.Path == "" {
		return fmt.Errorf("metrics path cannot be empty")
	}
	return nil
}

// NewMetrics creates the metrics service from its JSON configuration: port
// (default 9090), path (default "/metrics") and host (default every interface). A
// key the configuration does not define, one in another letter case, and a host
// that is not an IP address are refused. The server uses the
// platform TLS settings from deps.BootConfig when that is set, from deps.Manager
// otherwise, and logs through deps.Logger.
func NewMetrics(rawConfig json.RawMessage, deps *Dependencies) (Service, error) {
	var cfg MetricsConfig
	if err := decodeStrictServiceJSON(rawConfig, &cfg); err != nil {
		return nil, fmt.Errorf("parse metrics config: %w", err)
	}
	if err := refuseNullBindHost(rawConfig, "host"); err != nil {
		return nil, fmt.Errorf("parse metrics config: %w", err)
	}

	if cfg.Port == 0 {
		cfg.Port = 9090
	}
	if cfg.Path == "" {
		cfg.Path = "/metrics"
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate metrics config: %w", err)
	}

	securityCfg, err := deps.bootSecurity()
	if err != nil {
		return nil, errs.WrapInvalid(err, "Metrics", "NewMetrics", "boot configuration check")
	}

	m := &Metrics{
		BaseService: NewBaseServiceWithOptions(
			"metrics",
			WithLogger(deps.Logger),
			WithMetrics(deps.MetricsRegistry),
		),
		config:   cfg,
		registry: deps.MetricsRegistry,
		security: securityCfg,
	}
	m.SetHealthCheck(m.healthCheck)
	return m, nil
}

// Start starts the metrics HTTP server, unless the manager claimed it, and then
// the base service. A bind failure is returned and nothing is held. ctx bounds
// Start only: ending it after Start returned stops nothing. A second Start, and
// a Start after any Stop, are refused with errs.ErrAlreadyStarted.
func (m *Metrics) Start(ctx context.Context) error {
	return m.lifecycle.Start(ctx, m.start, m.cleanup)
}

// start is Start's work, run by the lifecycle guard; a failure is rolled back
// through cleanup.
func (m *Metrics) start(ctx context.Context) error {
	m.mu.Lock()
	m.lifecycleCalled = true
	claimed := m.managerClaimed
	m.mu.Unlock()

	if !claimed {
		server := metric.NewServer(m.config.Port, m.config.Path, m.registry, m.security)
		m.logger.Info("Starting metrics server", "port", m.config.Port, "path", m.config.Path)
		if err := m.startServer(ctx, server); err != nil {
			return fmt.Errorf("start metrics server: %w", err)
		}
		m.mu.Lock()
		m.server = server
		m.mu.Unlock()
	}

	if err := m.BaseService.Start(ctx); err != nil {
		return fmt.Errorf("start metrics base service: %w", err)
	}
	// The base service runs its first check in its own goroutine; running one
	// here as well means health already reflects the server when Start returns.
	m.performHealthCheck()
	m.logger.Info("Metrics service started", "port", m.config.Port, "path", m.config.Path,
		"manager_owned", claimed)
	return nil
}

// Stop stops the metrics server Metrics started, then the base service. It
// returns nil only once both are released; if ctx ends first it returns ctx's
// error and a later Stop tries again. A Stop while another runs is refused as
// transient.
func (m *Metrics) Stop(ctx context.Context) error {
	if ctx != nil {
		m.mu.Lock()
		m.lifecycleCalled = true
		m.mu.Unlock()
	}
	return m.lifecycle.Stop(ctx)
}

// cleanup is the one cleanup the lifecycle guard runs for a failed Start and for
// every Stop. A server that did not stop is kept, so the next Stop tries again.
func (m *Metrics) cleanup(ctx context.Context) error {
	m.mu.Lock()
	server := m.server
	m.mu.Unlock()

	var serverErr error
	if server != nil {
		if serverErr = server.Stop(ctx); serverErr != nil {
			m.logger.Error("Error stopping metrics server", "error", serverErr)
			serverErr = fmt.Errorf("stop metrics server: %w", serverErr)
		} else {
			m.mu.Lock()
			m.server = nil
			m.mu.Unlock()
		}
	}
	baseErr := m.BaseService.Stop(ctx)
	if err := errors.Join(serverErr, baseErr); err != nil {
		return err
	}
	m.logger.Info("Metrics service stopped")
	return nil
}

// healthCheck reports the server's state: the manager's report of the server it
// claimed, or whether Metrics holds the server it started.
func (m *Metrics) healthCheck() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.managerClaimed {
		if !m.managerHealthy {
			return fmt.Errorf("manager-owned metrics server not running")
		}
		return nil
	}
	if m.server == nil {
		return fmt.Errorf("metrics server not running")
	}
	return nil
}

// claimManagerServer hands the metrics server to the service manager, which
// serves it around every service. It is refused once Start or Stop has been
// called or a server was already claimed.
func (m *Metrics) claimManagerServer() (*metric.Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lifecycleCalled || m.managerClaimed || m.server != nil {
		return nil, errs.WrapFatal(
			errs.ErrAlreadyStarted,
			"Metrics", "claimManagerServer", "metrics runtime already owned",
		)
	}
	m.managerClaimed = true
	return metric.NewServer(m.config.Port, m.config.Path, m.registry, m.security), nil
}

// startServer binds the configured host and port, or takes testListener when a
// test set one, and starts server on it; the standalone and manager-owned servers
// start the same way. A listener the server did not take is closed, whether its
// start returned an error or panicked.
func (m *Metrics) startServer(ctx context.Context, server *metric.Server) (err error) {
	listener := m.testListener
	if listener == nil {
		address := net.JoinHostPort(m.config.Host, strconv.Itoa(m.config.Port))
		if listener, err = net.Listen("tcp", address); err != nil {
			return errs.WrapFatal(err, "Metrics", "startServer", "bind metrics listener on "+address)
		}
	}
	// Deferred, so a panic in the server's start closes the listener too: the server
	// owns it only once StartWithListener returned nil.
	started := false
	defer func() {
		if !started {
			err = errors.Join(err, listener.Close())
		}
	}()
	if err := server.StartWithListener(ctx, listener); err != nil {
		return err
	}
	started = true
	return nil
}

// setManagerServerHealthy records whether the server the manager claimed serves,
// and runs the health check at once when Metrics is running.
func (m *Metrics) setManagerServerHealthy(healthy bool) {
	m.mu.Lock()
	m.managerHealthy = healthy
	m.mu.Unlock()
	m.performHealthCheck()
}
