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

// configureWithHTTPHost gives ConfigureFromServices a service-manager entry with host as its
// http_host, and returns the manager, how many services were constructed, and the error.
func configureWithHTTPHost(t *testing.T, host string) (*Manager, int, error) {
	t.Helper()
	constructed := 0
	registry := NewServiceRegistry()
	require.NoError(t, registry.Register("component-manager", func(json.RawMessage, *Dependencies) (Service, error) {
		constructed++
		return newStandInComponentManager(), nil
	}))
	config, err := json.Marshal(map[string]string{"http_host": host})
	require.NoError(t, err)

	manager := NewServiceManager(registry)
	err = manager.ConfigureFromServices(types.ServiceConfigs{
		"service-manager":       {Enabled: true, Config: config},
		"metrics":               {Enabled: false},
		"max-delivery-observer": {Enabled: false},
	}, createTestServiceDependencies())
	return manager, constructed, err
}

// TestConfigureRefusesHTTPHostThatIsNotAnIPAddress: a value that is not an IP address is refused,
// naming the key, before any service is constructed.
//
// spec: operator-surface / The service manager serves only diagnostics until boot commits
func TestConfigureRefusesHTTPHostThatIsNotAnIPAddress(t *testing.T) {
	for _, host := range []string{"127.0.0.1:8080", "[::1]", "[::1]:8080", "localhost", " ", "127.0.0.1 "} {
		t.Run(host, func(t *testing.T) {
			_, constructed, err := configureWithHTTPHost(t, host)
			require.ErrorContains(t, err, "http_host")
			require.Zero(t, constructed, "a service was constructed before the refusal")
		})
	}
}

// TestConfigureAcceptsHTTPHost: an IP address, and an empty value, reach the manager's
// configuration as written.
func TestConfigureAcceptsHTTPHost(t *testing.T) {
	for _, host := range []string{"", "127.0.0.1", "0.0.0.0", "::1", "::"} {
		t.Run(host, func(t *testing.T) {
			manager, constructed, err := configureWithHTTPHost(t, host)
			require.NoError(t, err)
			require.Equal(t, 1, constructed)
			require.Equal(t, host, manager.config.HTTPHost)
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
