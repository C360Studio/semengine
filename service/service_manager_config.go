package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"time"
)

// ManagerConfig holds configuration for the Manager HTTP server
// Simple struct - no UnmarshalJSON, no Enabled field
type ManagerConfig struct {
	HTTPPort   int      `json:"http_port"`
	SwaggerUI  bool     `json:"swagger_ui"`
	ServerInfo InfoSpec `json:"server_info"`

	// HTTPHost is the IP address, IPv4 or IPv6 without a zone, the main listener
	// binds. Empty binds every interface.
	HTTPHost string `json:"http_host,omitempty"`

	// HTTPReadTimeout caps how long the server waits for the request body.
	// Go duration string (e.g. "30s"). Empty falls back to
	// DefaultHTTPReadTimeout. Bump for paths that stream large request
	// bodies; the default is enough for typical JSON GraphQL queries.
	HTTPReadTimeout string `json:"http_read_timeout,omitempty"`

	// HTTPWriteTimeout caps how long the server takes to write the
	// response. Go duration string (e.g. "120s"). Empty falls back to
	// DefaultHTTPWriteTimeout. CRITICAL for LLM-backed paths (globalSearch
	// answer synthesis, classifier, etc.) — the prior hardcoded 10s
	// killed every long-running query mid-write with EOF on the client
	// side. Set to >= 2× the slowest expected handler time.
	HTTPWriteTimeout string `json:"http_write_timeout,omitempty"`
}

// HTTP server timeout defaults. Tuned for LLM-backed workloads — the
// prior 10s/10s defaults killed every long graph query with EOF. See
// commit message + feedback memory for the case study.
const (
	DefaultHTTPReadTimeout  = 30 * time.Second
	DefaultHTTPWriteTimeout = 120 * time.Second
)

// decodeManagerConfig decodes the service-manager entry strictly and refuses a
// null http_host.
func decodeManagerConfig(raw json.RawMessage) (ManagerConfig, error) {
	var cfg ManagerConfig
	if err := decodeStrictServiceJSON(raw, &cfg); err != nil {
		return ManagerConfig{}, err
	}
	if err := refuseNullBindHost(raw, "http_host"); err != nil {
		return ManagerConfig{}, err
	}
	return cfg, nil
}

// refuseNullBindHost refuses a service entry whose key, a listener's bind
// address, is null. The decoder leaves the field empty for null, as it does for
// an absent key, and an empty host binds every interface.
func refuseNullBindHost(raw json.RawMessage, key string) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var present map[string]json.RawMessage
	if err := json.Unmarshal(raw, &present); err != nil {
		return err
	}
	if bytes.Equal(present[key], []byte("null")) {
		return fmt.Errorf("%s is null: want an IP address, or leave the key out to bind every interface", key)
	}
	return nil
}

// validateBindHost refuses a listener's bind address, configured under key, that
// is neither empty nor an IP address.
func validateBindHost(key, host string) error {
	if host != "" && net.ParseIP(host) == nil {
		return fmt.Errorf("invalid %s %q: want an IP address without a port or a zone, such as 127.0.0.1 or ::1", key, host)
	}
	return nil
}

// Validate checks if the configuration is valid
func (c ManagerConfig) Validate() error {
	if c.HTTPPort < 0 || c.HTTPPort > 65535 {
		return fmt.Errorf("invalid HTTP port: %d", c.HTTPPort)
	}
	if err := validateBindHost("http_host", c.HTTPHost); err != nil {
		return err
	}
	if c.HTTPReadTimeout != "" {
		if _, err := time.ParseDuration(c.HTTPReadTimeout); err != nil {
			return fmt.Errorf("invalid http_read_timeout %q: %w", c.HTTPReadTimeout, err)
		}
	}
	if c.HTTPWriteTimeout != "" {
		if _, err := time.ParseDuration(c.HTTPWriteTimeout); err != nil {
			return fmt.Errorf("invalid http_write_timeout %q: %w", c.HTTPWriteTimeout, err)
		}
	}
	// SwaggerUI is a boolean (no validation needed)
	// ServerInfo fields can be empty (will get defaults)
	return nil
}

// ResolvedHTTPReadTimeout returns the configured read timeout or the
// default when unset/invalid.
func (c ManagerConfig) ResolvedHTTPReadTimeout() time.Duration {
	if c.HTTPReadTimeout == "" {
		return DefaultHTTPReadTimeout
	}
	d, err := time.ParseDuration(c.HTTPReadTimeout)
	if err != nil {
		return DefaultHTTPReadTimeout
	}
	return d
}

// ResolvedHTTPWriteTimeout returns the configured write timeout or the
// default when unset/invalid.
func (c ManagerConfig) ResolvedHTTPWriteTimeout() time.Duration {
	if c.HTTPWriteTimeout == "" {
		return DefaultHTTPWriteTimeout
	}
	d, err := time.ParseDuration(c.HTTPWriteTimeout)
	if err != nil {
		return DefaultHTTPWriteTimeout
	}
	return d
}
