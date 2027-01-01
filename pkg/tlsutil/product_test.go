package tlsutil_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/security"
	"github.com/c360studio/semengine/pkg/tlsutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stopBound limits the cleanup Shutdown, which runs after the test's context has ended.
const stopBound = 10 * time.Second

// product is the smallest component a product built on SemEngine writes to serve and call HTTP
// under the operator's security settings: its factory keeps the configuration it is given, and
// each side builds its TLS configuration from that.
type product struct {
	security security.Config
}

func (*product) InputPorts() []component.Port    { return nil }
func (*product) OutputPorts() []component.Port   { return nil }
func (*product) Health() component.HealthStatus  { return component.HealthStatus{Healthy: true} }
func (*product) DataFlow() component.FlowMetrics { return component.FlowMetrics{} }

var factory component.Factory = func(_ json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
	return &product{security: deps.Security}, nil
}

func newProduct(t *testing.T, tlsSettings security.TLSConfig) *product {
	t.Helper()
	built, err := factory(nil, component.Dependencies{Security: security.Config{TLS: tlsSettings}})
	require.NoError(t, err)
	p, ok := built.(*product)
	require.True(t, ok, "factory returned %T", built)
	return p
}

// serve answers 200 to every request on a loopback listener until the test ends, over TLS when
// the loader returns a configuration and over plain HTTP when it returns nil. It returns the URL.
func (p *product) serve(t *testing.T) string {
	t.Helper()
	tlsConfig, err := tlsutil.LoadServerTLSConfig(p.security.TLS.Server)
	require.NoError(t, err)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	server := &http.Server{
		TLSConfig: tlsConfig,
		Handler:   http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
	}
	scheme, serve := "http://", func() error { return server.Serve(listener) }
	if tlsConfig != nil {
		scheme, serve = "https://", func() error { return server.ServeTLS(listener, "", "") }
	}
	served := make(chan error, 1)
	go func() { served <- serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), stopBound)
		defer cancel()
		require.NoError(t, server.Shutdown(ctx))
		require.ErrorIs(t, <-served, http.ErrServerClosed)
	})
	return scheme + listener.Addr().String()
}

// call requests url with the product's client settings and returns the response status.
func (p *product) call(t *testing.T, url string) (int, error) {
	t.Helper()
	tlsConfig, err := tlsutil.LoadClientTLSConfig(p.security.TLS.Client)
	require.NoError(t, err)
	transport := &http.Transport{TLSClientConfig: tlsConfig}
	defer transport.CloseIdleConnections()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	require.NoError(t, err)
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		return 0, err
	}
	return response.StatusCode, response.Body.Close()
}

// identity is a self-signed certificate and its key, so the certificate file is also the CA file
// that verifies it.
type identity struct {
	certFile, keyFile string
}

func newIdentity(t *testing.T, commonName string) identity {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		IsCA:        true, BasicConstraintsValid: true,
	}
	template.Subject.CommonName = commonName
	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)

	dir := t.TempDir()
	id := identity{certFile: filepath.Join(dir, "cert.pem"), keyFile: filepath.Join(dir, "key.pem")}
	require.NoError(t, os.WriteFile(id.certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}), 0600))
	require.NoError(t, os.WriteFile(id.keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0600))
	return id
}

// TestProductAppliesSecuritySettingsToItsOwnServerAndClient uses both loaders the way a product
// does: a component factory receives the operator's settings as Dependencies.Security, serves HTTP
// with the server block and calls that server with the client block. What is checked is who gets
// an answer, in a real handshake.
func TestProductAppliesSecuritySettingsToItsOwnServerAndClient(t *testing.T) {
	serverID, clientID := newIdentity(t, "server"), newIdentity(t, "client")
	serverSettings := security.ServerTLSConfig{
		Enabled: true, CertFile: serverID.certFile, KeyFile: serverID.keyFile,
		MTLS: security.ServerMTLSConfig{Enabled: true, ClientCAFiles: []string{clientID.certFile}},
	}
	clientSettings := security.ClientTLSConfig{
		CAFiles: []string{serverID.certFile},
		MTLS:    security.ClientMTLSConfig{Enabled: true, CertFile: clientID.certFile, KeyFile: clientID.keyFile},
	}

	t.Run("a client with a certificate the client CA signed is answered", func(t *testing.T) {
		p := newProduct(t, security.TLSConfig{Server: serverSettings, Client: clientSettings})
		status, err := p.call(t, p.serve(t))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, status)
	})

	t.Run("a client with no certificate is refused", func(t *testing.T) {
		noCertificate := clientSettings
		noCertificate.MTLS = security.ClientMTLSConfig{}
		p := newProduct(t, security.TLSConfig{Server: serverSettings, Client: noCertificate})
		_, err := p.call(t, p.serve(t))
		require.Error(t, err)
	})

	t.Run("a server whose CA is not named is refused by the client", func(t *testing.T) {
		noCA := clientSettings
		noCA.CAFiles = nil
		p := newProduct(t, security.TLSConfig{Server: serverSettings, Client: noCA})
		_, err := p.call(t, p.serve(t))
		var unverified *tls.CertificateVerificationError
		require.ErrorAs(t, err, &unverified)
	})

	t.Run("server TLS off means plain HTTP", func(t *testing.T) {
		tlsConfig, err := tlsutil.LoadServerTLSConfig(security.ServerTLSConfig{})
		require.NoError(t, err)
		require.Nil(t, tlsConfig)

		p := newProduct(t, security.TLSConfig{})
		status, err := p.call(t, p.serve(t))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, status)
	})

	t.Run("server mTLS without server TLS is refused", func(t *testing.T) {
		mtlsOnly := serverSettings
		mtlsOnly.Enabled = false
		tlsConfig, err := tlsutil.LoadServerTLSConfig(mtlsOnly)
		require.Error(t, err)
		assert.True(t, errs.IsInvalid(err), "want an invalid-class error, got %v", err)
		assert.Nil(t, tlsConfig)
	})
}
