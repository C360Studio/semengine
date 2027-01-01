package natsclient

import (
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/c360studio/semengine/metric"
)

// ClientOption is a functional option for configuring the Client
type ClientOption func(*Client) error

// WithMaxReconnects sets the maximum number of reconnection attempts (-1 for infinite)
func WithMaxReconnects(maxN int) ClientOption {
	return func(c *Client) error {
		c.maxReconnects = maxN
		return nil
	}
}

// WithReconnectWait sets the wait time between reconnection attempts
func WithReconnectWait(d time.Duration) ClientOption {
	return func(c *Client) error {
		c.reconnectWait = d
		return nil
	}
}

// WithLogger sets a structured logger for the client.
// If nil, defaults to slog.Default().
func WithLogger(logger *slog.Logger) ClientOption {
	return func(c *Client) error {
		if logger == nil {
			logger = slog.Default()
		}
		c.logger = logger
		return nil
	}
}

// WithConnectionLostCallback sets a callback for when connection is completely lost
func WithConnectionLostCallback(fn func(error)) ClientOption {
	return func(c *Client) error {
		c.onConnectionLost = fn
		return nil
	}
}

// WithConnectionLossTimeout configures how long the client tolerates a
// continuous broker outage before the connection-lost callback fires.
//
// When set together with WithConnectionLostCallback, a timer arms on the
// first disconnect; if the connection has not recovered within grace, the
// callback runs once with the original disconnect error. A reconnect
// before the deadline cancels the timer. A non-positive grace disables the
// watchdog (the default — onConnectionLost never fires automatically).
//
// The callback only signals — it does not call os.Exit or otherwise act on
// the client. Callers decide the policy (graceful shutdown, alerting,
// degraded-mode flag, etc.).
func WithConnectionLossTimeout(grace time.Duration) ClientOption {
	return func(c *Client) error {
		c.connectionLossTimeout = grace
		return nil
	}
}

// WithCredentials sets username and password for authentication
func WithCredentials(username, password string) ClientOption {
	return func(c *Client) error {
		c.username = username
		c.password = password
		return nil
	}
}

// WithCredentialsFile logs in with the user JWT and the key in a credentials
// file (the .creds file nsc writes). NewClient refuses a file it cannot read or
// that lacks either part. The file is read again for each login, so a file
// renewed while the client runs is used at its next reconnect
// (TestRenewedCredentialsFileIsUsedOnReconnect).
//
// A client logs in one way: NewClient refuses this option together with
// WithNKeySeedFile, WithToken, WithCredentials or a login in a server URL.
func WithCredentialsFile(path string) ClientOption {
	return func(c *Client) error {
		if path == "" {
			return errors.New("the path of the credentials file is empty")
		}
		login := nats.UserCredentials(path)
		if err := checkCredentials(login); err != nil {
			return fmt.Errorf("credentials file %s: %w", path, err)
		}
		c.setLogin("a credentials file", login)
		return nil
	}
}

// checkCredentials reads the file behind login, a nats.UserCredentials option,
// as a login would. The form of the JWT is checked because nats.go takes the
// whole file for the JWT when it finds none, and would send a file that holds
// only a seed to the server.
func checkCredentials(login nats.Option) error {
	var options nats.Options
	if err := login(&options); err != nil {
		return err
	}
	userJWT, err := options.UserJWT()
	if err != nil {
		return err
	}
	if strings.Count(userJWT, ".") != 2 {
		return errors.New("no user JWT found")
	}
	_, err = options.SignatureCB(nil)
	return err
}

// WithNKeySeedFile logs in with the user NKey whose seed is in a file. NewClient
// refuses a file it cannot read or that holds no user seed. Like
// WithCredentialsFile, it is the only login a client may have.
func WithNKeySeedFile(path string) ClientOption {
	return func(c *Client) error {
		if path == "" {
			return errors.New("the path of the NKey seed file is empty")
		}
		login, err := nats.NkeyOptionFromSeed(path)
		if err != nil {
			return fmt.Errorf("NKey seed file %s: %w", path, err)
		}
		c.setLogin("an NKey seed file", login)
		return nil
	}
}

// WithToken logs in with a token. Like WithCredentialsFile, it is the only login
// a client may have.
func WithToken(token string) ClientOption {
	return func(c *Client) error {
		if token == "" {
			return errors.New("the token is empty")
		}
		c.setLogin("a token", nats.Token(token))
		return nil
	}
}

// WithTLSConfig connects over TLS with a copy of config, which can hold the CAs
// to trust and a client certificate. Connect then fails on a server that offers
// no TLS (TestTLSConfigIsNotDowngraded). It goes with any login, and with none
// for a server that knows its users by their certificates.
func WithTLSConfig(config *tls.Config) ClientOption {
	return func(c *Client) error {
		if config == nil {
			return errors.New("the TLS configuration is nil")
		}
		c.tlsConfig = config.Clone()
		return nil
	}
}

// WithName sets the client name for identification
func WithName(name string) ClientOption {
	return func(c *Client) error {
		c.clientName = name
		return nil
	}
}

// WithTimeout sets the connection timeout
func WithTimeout(d time.Duration) ClientOption {
	return func(c *Client) error {
		c.timeout = d
		return nil
	}
}

// WithWriteTimeout sets how long one write may wait for the server to read it
// before nats.go fails the write (nats.FlusherTimeout). One deadline covers a
// whole flush, so at 10 s a 1 MB message needs about 100 KB/s. The default is
// nats.go's, one minute. Other calls on the connection wait behind a held write
// (measured at nats.go v1.55.0, ADR-112).
//
// At nats.go v1.55.0 a write the timeout ends partway closes the socket, and
// nats.go reconnects (measured, ADR-112). How soon the connection carries
// messages again is not promised. d must be positive: NewClient refuses any
// other value as invalid (TestWriteTimeoutAndPingIntervalOptions).
func WithWriteTimeout(d time.Duration) ClientOption {
	return func(c *Client) error {
		if d <= 0 {
			return fmt.Errorf("write timeout %v is not positive", d)
		}
		c.writeTimeout = d
		return nil
	}
}

// WithPingInterval sets how often nats.go sends the server a PING
// (nats.PingInterval). The default is 30 s. When PINGs go unanswered, nats.go
// finds the connection stale, closes it and reconnects: at 300 ms that took
// 1.2 s at nats.go v1.54.0 and 0.9 s at v1.55.0 (measured, ADR-112); the timing
// at other values is not promised.
//
// While a write is held this check does not fire (measured at nats.go v1.55.0,
// ADR-112), so only the write timeout ends that write. d must be positive:
// NewClient refuses any other value as invalid
// (TestWriteTimeoutAndPingIntervalOptions).
func WithPingInterval(d time.Duration) ClientOption {
	return func(c *Client) error {
		if d <= 0 {
			return fmt.Errorf("ping interval %v is not positive", d)
		}
		c.pingInterval = d
		return nil
	}
}

// WithMetrics enables JetStream metrics collection using the provided registry.
// Metrics will track streams and consumers created through this client.
//
// Give each client its own registry. A registry holds one client's JetStream
// series: its stream and consumer gauges are set from what that client reads
// from the server. A second client on the same registry writes the same
// collectors, so the two overwrite each other's gauges, and which client's
// value a scrape shows is not promised. No configuration we know of runs two
// clients on one registry.
func WithMetrics(registry *metric.MetricsRegistry) ClientOption {
	return func(c *Client) error {
		if registry == nil {
			return nil // No metrics
		}

		metrics, err := newJetStreamMetrics(registry)
		if err != nil {
			return err
		}

		c.jsMetrics = metrics
		return nil
	}
}
