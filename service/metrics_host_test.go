package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/types"
)

// configureMetrics gives ConfigureFromServices config as its metrics entry, as written in a
// configuration file, and returns the manager and the error.
func configureMetrics(t *testing.T, config string) (*Manager, error) {
	t.Helper()
	registry := NewServiceRegistry()
	require.NoError(t, registry.Register("metrics", NewMetrics))
	require.NoError(t, registry.Register("component-manager", func(json.RawMessage, *Dependencies) (Service, error) {
		return newStandInComponentManager(), nil
	}))
	manager := NewServiceManager(registry)
	err := manager.ConfigureFromServices(types.ServiceConfigs{
		"metrics":               {Enabled: true, Config: json.RawMessage(config)},
		"max-delivery-observer": {Enabled: false},
	}, createTestServiceDependencies())
	return manager, err
}

// configuredMetrics returns the Metrics that manager composed.
func configuredMetrics(t *testing.T, manager *Manager) *Metrics {
	t.Helper()
	svc, ok := manager.GetService("metrics")
	require.True(t, ok, "no metrics service composed")
	m, ok := svc.(*Metrics)
	require.True(t, ok, "metrics service is %T", svc)
	return m
}

// TestMetricsListenerBindsHost: the metrics listener's own address is the configured host, and the
// unspecified address (every interface) when host is empty, both for a Metrics started by itself and
// for one whose server the manager serves. Each test sets port 0 after construction, which a
// configuration cannot ask for, so the kernel picks the port.
//
// spec: service-lifecycle / The metrics service serves on its own or through the manager
func TestMetricsListenerBindsHost(t *testing.T) {
	// metric.Server.Address names the bound IP, or localhost for the unspecified address.
	requireBound := func(t *testing.T, server *metric.Server, want string) {
		t.Helper()
		address := server.Address()
		parsed, err := url.Parse(address)
		require.NoError(t, err)
		require.Equal(t, want, parsed.Hostname())
		require.NotEqual(t, "9090", parsed.Port(), "Address reports the default port, not a listener's")
		response, err := http.Get(address)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		require.Equal(t, http.StatusOK, response.StatusCode)
	}
	for _, tt := range []struct{ name, config, want string }{
		{"IPv4 loopback", `{"host":"127.0.0.1"}`, "127.0.0.1"},
		{"IPv6 loopback", `{"host":"::1"}`, "::1"},
		{"empty", `{"host":""}`, "localhost"},
		{"absent", `{}`, "localhost"},
	} {
		t.Run(tt.name+", standalone", func(t *testing.T) {
			svc, err := NewMetrics(json.RawMessage(tt.config), &Dependencies{MetricsRegistry: metric.NewMetricsRegistry()})
			require.NoError(t, err)
			m := svc.(*Metrics)
			m.config.Port = 0
			require.NoError(t, m.Start(t.Context()))
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), stopBound)
				defer cancel()
				require.NoError(t, m.Stop(ctx))
			})
			requireBound(t, m.server, tt.want)
		})
		t.Run(tt.name+", through the manager", func(t *testing.T) {
			manager, err := configureMetrics(t, tt.config)
			require.NoError(t, err)
			manager.config.HTTPPort = 0
			configuredMetrics(t, manager).config.Port = 0
			startTestManager(t, manager)
			requireBound(t, manager.metricsServer, tt.want)
		})
	}
}

// TestMetricsReleasesARefusedListener: when the server refuses its listener, here because its TLS
// certificate cannot be read, Start returns the error and closes the listener.
func TestMetricsReleasesARefusedListener(t *testing.T) {
	m := newListenerMetrics(t, metric.NewMetricsRegistry())
	m.security.TLS.Server.Enabled = true
	m.security.TLS.Server.CertFile, m.security.TLS.Server.KeyFile = "missing.pem", "missing.key"

	require.ErrorContains(t, m.Start(t.Context()), "load TLS config")
	requireListenerReleased(t, m.testListener.Addr().String())
}

// TestConfigureRefusesMetricsHostThatIsNotAnIPAddress: a present value that is neither an IP address
// nor empty is refused, naming the key. null is one: read as absent, it would bind every interface.
//
// spec: service-lifecycle / The metrics service serves on its own or through the manager
func TestConfigureRefusesMetricsHostThatIsNotAnIPAddress(t *testing.T) {
	for _, value := range []string{
		`"127.0.0.1:9090"`, `"[::1]"`, `"[::1]:9090"`, `"localhost"`, `" "`, `"127.0.0.1 "`,
		`"::1%lo0"`, `"fe80::1%en0"`, `"::1%lo0]:9090"`, `null`, `9090`,
	} {
		t.Run(value, func(t *testing.T) {
			_, err := configureMetrics(t, `{"host":`+value+`}`)
			require.Error(t, err)
			require.Regexp(t, `invalid host |host is null|MetricsConfig\.host`, err.Error())
		})
	}
}

// TestConfigureAcceptsMetricsHost: an IP address, an empty value and an absent key reach the metrics
// service's configuration as written.
func TestConfigureAcceptsMetricsHost(t *testing.T) {
	for _, tt := range []struct{ config, want string }{
		{`{}`, ""},
		{`{"host":""}`, ""},
		{`{"host":"127.0.0.1"}`, "127.0.0.1"},
		{`{"host":"0.0.0.0"}`, "0.0.0.0"},
		{`{"host":"::1"}`, "::1"},
		{`{"host":"::"}`, "::"},
	} {
		t.Run(tt.config, func(t *testing.T) {
			manager, err := configureMetrics(t, tt.config)
			require.NoError(t, err)
			require.Equal(t, tt.want, configuredMetrics(t, manager).config.Host)
		})
	}
}
