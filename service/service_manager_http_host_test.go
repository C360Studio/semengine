package service

import (
	"encoding/json"
	"net"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/types"
)

// TestMainListenerBindsHTTPHost: the main listener's own address, as the socket reports it, is the
// configured http_host, and the unspecified address (every interface) when http_host is empty.
//
// spec: operator-surface / The service manager serves only diagnostics until boot commits
func TestMainListenerBindsHTTPHost(t *testing.T) {
	for _, tt := range []struct {
		name, host string
		bound      func(net.IP) bool
	}{
		{"IPv4 loopback", "127.0.0.1", net.IPv4(127, 0, 0, 1).Equal},
		{"IPv6 loopback", "::1", net.IPv6loopback.Equal},
		{"empty", "", net.IP.IsUnspecified},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manager := createTestServiceManager(ManagerConfig{HTTPHost: tt.host}, createTestServiceDependencies())
			require.NoError(t, manager.RegisterInstance("component-manager", newStandInComponentManager()))
			startTestManager(t, manager)

			manager.mu.RLock()
			addr := manager.httpListener.Addr().(*net.TCPAddr)
			manager.mu.RUnlock()
			require.True(t, tt.bound(addr.IP), "http_host %q bound %s", tt.host, addr)
			requireAnswer(t, observedManagerHTTPURL(t, manager)+"/healthz", http.StatusOK, "")
		})
	}
}

// configureManager gives ConfigureFromServices config as its service-manager entry, as written in a
// configuration file, and returns the manager, how many services were constructed, and the error.
func configureManager(t *testing.T, config string) (*Manager, int, error) {
	t.Helper()
	constructed := 0
	registry := NewServiceRegistry()
	require.NoError(t, registry.Register("component-manager", func(json.RawMessage, *Dependencies) (Service, error) {
		constructed++
		return newStandInComponentManager(), nil
	}))
	manager := NewServiceManager(registry)
	err := manager.ConfigureFromServices(types.ServiceConfigs{
		"service-manager":       {Enabled: true, Config: json.RawMessage(config)},
		"metrics":               {Enabled: false},
		"max-delivery-observer": {Enabled: false},
	}, createTestServiceDependencies())
	return manager, constructed, err
}

// TestConfigureRefusesHTTPHostThatIsNotAnIPAddress: a present value that is neither an IP address
// nor empty is refused, naming the key, before any service is constructed. null is one: read as
// absent, it would bind every interface.
//
// spec: operator-surface / The service manager serves only diagnostics until boot commits
func TestConfigureRefusesHTTPHostThatIsNotAnIPAddress(t *testing.T) {
	for _, value := range []string{
		`"127.0.0.1:8080"`, `"[::1]"`, `"[::1]:8080"`, `"localhost"`, `" "`, `"127.0.0.1 "`,
		`"::1%lo0]:8080"`, `"::1%[lo0"`, `"::1%lo0]"`, `"::1%lo0:8080"`, `"::1%lo0"`, `"fe80::1%en0"`,
		`null`, `8080`,
	} {
		t.Run(value, func(t *testing.T) {
			_, constructed, err := configureManager(t, `{"http_host":`+value+`}`)
			require.ErrorContains(t, err, "http_host")
			require.Zero(t, constructed, "a service was constructed before the refusal")
		})
	}
}

// TestConfigureAcceptsHTTPHost: an IP address, an empty value and an absent key reach the manager's
// configuration as written.
func TestConfigureAcceptsHTTPHost(t *testing.T) {
	for _, tt := range []struct{ config, want string }{
		{`{}`, ""},
		{`{"http_host":""}`, ""},
		{`{"http_host":"127.0.0.1"}`, "127.0.0.1"},
		{`{"http_host":"0.0.0.0"}`, "0.0.0.0"},
		{`{"http_host":"::1"}`, "::1"},
		{`{"http_host":"::"}`, "::"},
	} {
		t.Run(tt.config, func(t *testing.T) {
			manager, constructed, err := configureManager(t, tt.config)
			require.NoError(t, err)
			require.Equal(t, 1, constructed)
			require.Equal(t, tt.want, manager.config.HTTPHost)
		})
	}
}

// TestOpenAPIServerURLFollowsHTTPHost: the API document names localhost and the port by default,
// and the relative URL "/" with http_host set, so a page that loaded the document calls the address
// it loaded it from.
//
// spec: operator-surface / /openapi.json documents the mounted routes
func TestOpenAPIServerURLFollowsHTTPHost(t *testing.T) {
	for _, tt := range []struct{ name, host, want string }{
		{"empty", "", "http://localhost:8080"},
		{"set", "127.0.0.1", "/"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manager := createTestServiceManager(ManagerConfig{HTTPHost: tt.host, HTTPPort: 8080}, createTestServiceDependencies())
			body, err := json.Marshal(manager.generateOpenAPIDocument())
			require.NoError(t, err)
			var document struct {
				Servers []struct {
					URL string `json:"url"`
				} `json:"servers"`
			}
			require.NoError(t, json.Unmarshal(body, &document))
			require.Len(t, document.Servers, 1)
			require.Equal(t, tt.want, document.Servers[0].URL)
		})
	}
}
