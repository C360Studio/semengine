package service

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/pkg/security"
	"github.com/c360studio/semengine/types"
)

// withBootTLS returns deps whose BootConfig is their manager's configuration with block as its
// server TLS block.
func withBootTLS(deps *Dependencies, block security.ServerTLSConfig) *Dependencies {
	deps.BootConfig = deps.Manager.GetConfig().Get()
	deps.BootConfig.Security.TLS.Server = block
	return deps
}

// newHeldService returns a service whose Start closes entered and then blocks until release, so
// StartAll is held after the main listener is bound and before the routes are committed.
func newHeldService(release *releaser) (held *failedStartRollbackService, entered chan struct{}) {
	entered = make(chan struct{})
	return &failedStartRollbackService{
		MockService: MockService{name: "held", status: StatusRunning, healthy: true},
		start: func(context.Context) error {
			close(entered)
			<-release.ch
			return nil
		},
		stop: func(context.Context) error { return nil },
	}, entered
}

// TestMainListenerAppliesServerTLS: with the server TLS block on, every route of the main listener,
// before the boot commits and after, answers over https what it answers over http with no block, and
// 400 over http; with client certificates required, only a client presenting a certificate the CA
// signed, its name on the list when there is one, is answered, and any other is refused in the
// handshake, before the product's middleware. No health listener is open: with one certificate a
// client reads liveness and readiness here, /readyz going from 503 to 200 at the commit.
//
// spec: operator-surface / The main listener applies the server TLS block
func TestMainListenerAppliesServerTLS(t *testing.T) {
	routes := []struct {
		path          string
		before, after int
	}{
		{"/healthz", http.StatusOK, http.StatusOK},
		{"/readyz", http.StatusServiceUnavailable, http.StatusOK},
		{"/services", http.StatusOK, http.StatusOK},
		{"/components/list", http.StatusOK, http.StatusOK},
		{"/docs", http.StatusServiceUnavailable, http.StatusOK},
		{"/openapi.json", http.StatusServiceUnavailable, http.StatusOK},
		{"/widgets/items", http.StatusServiceUnavailable, http.StatusOK},
		{"/gateway/hello", http.StatusServiceUnavailable, http.StatusOK},
	}
	ca := newTLSTestCA(t)
	named := ca.mtlsBlock()
	named.MTLS.AllowedClientCNs = []string{"api"}
	optional := ca.block()
	optional.MTLS = security.ServerMTLSConfig{Enabled: true, ClientCertOptional: true}

	for _, tt := range []struct {
		name              string
		block             security.ServerTLSConfig
		answered, refused []string // client certificate names; "" presents none
	}{
		{name: "no block"},
		{name: "TLS", block: ca.block(), answered: []string{""}},
		{name: "client certificate required", block: ca.mtlsBlock(), answered: []string{"api", "other"}, refused: []string{""}},
		{name: "list of client names", block: named, answered: []string{"api"}, refused: []string{"other", ""}},
		{name: "client certificate optional, no CA", block: optional, answered: []string{""}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			registry := component.NewRegistry()
			admitTestRegistryComponent(t, registry, "gateway", gatewayComponent{})
			manager := configureTLSManager(t, withBootTLS(testComponentDependencies(t, registry, "gateway"), tt.block), nil, nil)
			require.NoError(t, manager.RegisterInstance("widgets", newRoutedService("widgets", func(prefix string, mux *http.ServeMux) {
				mux.HandleFunc(prefix+"/items", answer(http.StatusOK, "items"))
			})))
			release := newReleaser(t)
			held, entered := newHeldService(release)
			require.NoError(t, manager.RegisterInstance("held", held))
			var admitted atomic.Int64
			manager.UseHTTPMiddleware(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					admitted.Add(1)
					next.ServeHTTP(w, r)
				})
			})

			start := beginObservedManagerStart(t, manager, release.release)
			start.requireSignal(t, entered, "the held service's Start entry")
			addr := mainListenerAddr(t, manager)
			check := func(committed bool) {
				t.Helper()
				for _, route := range routes {
					want := route.before
					if committed {
						want = route.after
					}
					if !tt.block.Enabled {
						requireAnswer(t, "http://"+addr+route.path, want, "")
						continue
					}
					seen := admitted.Load()
					requireAnswer(t, "http://"+addr+route.path, http.StatusBadRequest,
						"Client sent an HTTP request to an HTTPS server.\n")
					for _, client := range tt.refused {
						requireHandshakeRefused(t, addr, ca.client(t, client), route.path+" with certificate "+strconv.Quote(client))
					}
					require.Equal(t, seen, admitted.Load(), "a refused client reached the middleware")
					for _, client := range tt.answered {
						response, body, err := httpsGet(t.Context(), addr, route.path, ca.client(t, client))
						require.NoError(t, err, "%s with certificate %q", route.path, client)
						require.Equal(t, want, response.StatusCode, "%s with certificate %q answered %q", route.path, client, body)
						require.Equal(t, "HTTP/1.1", response.Proto)
					}
				}
			}
			check(false)
			release.release()
			require.NoError(t, start.wait(t))
			// StartAll can return before the component manager's first health check has run, and
			// /readyz answers 503 until it has.
			_, err := probe.Await(t.Context(),
				func(context.Context) (string, error) { return manager.currentStartupSnapshot().Status, nil },
				func(status string) bool { return status == "ready" })
			require.NoError(t, err, "the manager never became ready")
			check(true)
		})
	}
}

// TestMainListenerTLSBlockSource: the main listener takes the block from BootConfig when it is set
// and from the configuration manager when it is not.
//
// spec: operator-surface / The main listener applies the server TLS block
func TestMainListenerTLSBlockSource(t *testing.T) {
	ca := newTLSTestCA(t)
	for _, tt := range []struct {
		name                string
		boot                *security.ServerTLSConfig
		managerTLS, wantTLS bool
	}{
		{name: "BootConfig on, manager off", boot: new(ca.block()), wantTLS: true},
		{name: "BootConfig off, manager on", boot: &security.ServerTLSConfig{}, managerTLS: true},
		{name: "no BootConfig, manager on", managerTLS: true, wantTLS: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			deps := testComponentDependencies(t, component.NewRegistry())
			if tt.boot != nil {
				withBootTLS(deps, *tt.boot)
			}
			if tt.managerTLS {
				require.NoError(t, deps.Manager.GetConfig().Mutate(func(c *config.Config) error {
					c.Security.TLS.Server = ca.block()
					return nil
				}))
			}
			manager := configureTLSManager(t, deps, nil, nil)
			startTestManager(t, manager)
			addr := mainListenerAddr(t, manager)
			if !tt.wantTLS {
				requireAnswer(t, "http://"+addr+"/healthz", http.StatusOK, "OK")
				return
			}
			requireAnswer(t, "http://"+addr+"/healthz", http.StatusBadRequest, "")
			response, _, err := httpsGet(t.Context(), addr, "/healthz", ca.client(t, ""))
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, response.StatusCode)
		})
	}
}

// TestHealthListenerStaysPlainUnderRequiredClientCertificates: with client certificates required on
// the main listener, the health listener answers liveness and readiness over plain http to a client
// that presents none, /readyz saying NOT READY before StartAll and READY after.
//
// spec: operator-surface / A dedicated health listener serves the probes over plain HTTP
func TestHealthListenerStaysPlainUnderRequiredClientCertificates(t *testing.T) {
	ca := newTLSTestCA(t)
	manager := configureTLSManager(t, withBootTLS(testComponentDependencies(t, component.NewRegistry()), ca.mtlsBlock()), nil, nil)
	health := "http://" + startHealthOnBoundListener(t.Context(), t, manager).Addr().String()
	stopManagerAtEnd(t, manager)
	requireAnswer(t, health+"/healthz", http.StatusOK, "OK")
	requireAnswer(t, health+"/readyz", http.StatusServiceUnavailable, "NOT READY")

	require.NoError(t, manager.StartAll(t.Context()))
	requireHandshakeRefused(t, mainListenerAddr(t, manager), ca.client(t, ""), "the main listener requires a certificate")
	requireAnswer(t, health+"/healthz", http.StatusOK, "OK")
	// StartAll can return before the component manager's first health check has run.
	awaitStartupAnswer(t, health+"/readyz", http.StatusOK, "READY")
}

// TestStartAllRefusesAnUnusableTLSBlock: a block no TLS configuration can be built from fails
// StartAll with an error naming the main listener and the setting, before either port is bound and
// before any service starts. The test holds both ports, so a StartAll that bound first would fail
// with a bind error instead. Each block passes config.Config.Validate, which reads no file's
// contents, except the certificate that is removed after ConfigureFromServices ran it.
//
// spec: operator-surface / A server TLS block that cannot be applied fails the start
// spec: security-config / Client certificates need a CA to check them
func TestStartAllRefusesAnUnusableTLSBlock(t *testing.T) {
	ca, other := newTLSTestCA(t), newTLSTestCA(t)
	junk := filepath.Join(t.TempDir(), "junk.pem")
	require.NoError(t, os.WriteFile(junk, []byte("not a certificate"), 0o600))
	edited := func(block security.ServerTLSConfig, edit func(*security.ServerTLSConfig)) security.ServerTLSConfig {
		edit(&block)
		return block
	}
	removed, removedKey := ca.issue(t, "removed")

	for _, tt := range []struct {
		name, cause string
		block       security.ServerTLSConfig
		remove      string
	}{
		{name: "certificate removed after validation", cause: "no such file", remove: removed,
			block: security.ServerTLSConfig{Enabled: true, CertFile: removed, KeyFile: removedKey}},
		{name: "certificate not PEM", cause: "load certificate",
			block: edited(ca.block(), func(b *security.ServerTLSConfig) { b.CertFile = junk })},
		{name: "key of another certificate", cause: "private key does not match",
			block: edited(ca.block(), func(b *security.ServerTLSConfig) { b.KeyFile = other.serverKey })},
		{name: "client CA absent", cause: "read client CA file",
			block: edited(ca.mtlsBlock(), func(b *security.ServerTLSConfig) { b.MTLS.ClientCAFiles = []string{junk + ".absent"} })},
		{name: "client CA not PEM", cause: "parse client CA certificate",
			block: edited(ca.mtlsBlock(), func(b *security.ServerTLSConfig) { b.MTLS.ClientCAFiles = []string{junk} })},
		{name: "acme mode", cause: `mode "acme"`,
			block: edited(ca.block(), func(b *security.ServerTLSConfig) { b.Mode = "acme" })},
		{name: "acme enabled", cause: "acme",
			block: edited(ca.block(), func(b *security.ServerTLSConfig) { b.ACME.Enabled = true })},
		{name: "mTLS without TLS", cause: "mTLS is enabled but server TLS is not",
			block: edited(ca.mtlsBlock(), func(b *security.ServerTLSConfig) { b.Enabled = false })},
		{name: "client certificate required, no CA", cause: "client_ca_files",
			block: edited(ca.mtlsBlock(), func(b *security.ServerTLSConfig) { b.MTLS.ClientCAFiles = nil })},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manager := configureTLSManager(t, withBootTLS(testComponentDependencies(t, component.NewRegistry()), tt.block),
				map[string]Constructor{"metrics": NewMetrics},
				types.ServiceConfigs{"metrics": {Enabled: true, Config: json.RawMessage(`{"port":` + strconv.Itoa(heldPort(t)) + `}`)}})
			manager.config.HTTPHost, manager.config.HTTPPort = "", heldPort(t)
			spy := newGatedStartupService("spy", nil)
			require.NoError(t, manager.RegisterInstance("spy", spy))
			if tt.remove != "" {
				require.NoError(t, os.Remove(tt.remove))
			}

			err := manager.StartAll(t.Context())
			require.ErrorContains(t, err, "main HTTP listener: load security.tls.server: ")
			require.ErrorContains(t, err, tt.cause)
			require.Zero(t, spy.starts.Load(), "a service started")
			require.NoError(t, manager.StopAll(t.Context()))
		})
	}
}

// TestComponentFactoryReceivesBootSecurity: the component manager hands every component factory the
// boot configuration's security block.
//
// spec: security-config / The component manager fills Dependencies.Security
func TestComponentFactoryReceivesBootSecurity(t *testing.T) {
	ca := newTLSTestCA(t)
	var received []security.Config
	registry := component.NewRegistry()
	require.NoError(t, registry.Register(component.Registration{
		Name: "server", Type: types.ComponentTypeProcessor,
		Factory: func(_ json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
			received = append(received, deps.Security)
			return &mockDiscoverableComponent{}, nil
		},
		Ports: func(json.RawMessage, string) (component.PortConfig, error) { return component.PortConfig{}, nil },
	}))
	configureTLSManager(t, withBootTLS(testComponentDependencies(t, registry, "server"), ca.mtlsBlock()), nil, nil)
	require.Equal(t, []security.Config{{TLS: security.TLSConfig{Server: ca.mtlsBlock()}}}, received)
}

// TestOpenAPIServerURLUnderTLS: with TLS on and no http_host, the API document's server URL is
// relative, not a clear-text localhost address the listener would refuse.
//
// spec: operator-surface / /openapi.json documents the mounted routes
func TestOpenAPIServerURLUnderTLS(t *testing.T) {
	ca := newTLSTestCA(t)
	manager := configureTLSManager(t, withBootTLS(testComponentDependencies(t, component.NewRegistry()), ca.block()), nil, nil)
	manager.config.HTTPHost, manager.config.HTTPPort = "", 8080
	servers := manager.generateOpenAPIDocument().Servers
	require.Len(t, servers, 1)
	require.Equal(t, "/", servers[0].URL)
}
