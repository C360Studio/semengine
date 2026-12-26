package service

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/security"
	"github.com/c360studio/semengine/types"
)

// tlsTestCA is a certificate authority a test owns, with the files a server TLS block names. The
// tests connect with crypto/tls clients of their own, never with internal/tlsutil's.
type tlsTestCA struct {
	cert     *x509.Certificate
	key      *ecdsa.PrivateKey
	dir      string
	certFile string // the CA's own certificate
	// serverCert and serverKey are a certificate for 127.0.0.1 this CA signed.
	serverCert, serverKey string
}

func newTLSTestCA(t *testing.T) *tlsTestCA {
	t.Helper()
	ca := &tlsTestCA{dir: t.TempDir(), key: newTLSTestKey(t)}
	template := tlsTestTemplate("service test CA")
	template.IsCA, template.KeyUsage = true, x509.KeyUsageCertSign
	der, err := x509.CreateCertificate(rand.Reader, template, template, &ca.key.PublicKey, ca.key)
	require.NoError(t, err)
	ca.cert, err = x509.ParseCertificate(der)
	require.NoError(t, err)
	ca.certFile = ca.write(t, "ca.pem", "CERTIFICATE", der)
	ca.serverCert, ca.serverKey = ca.issue(t, "server")
	return ca
}

func newTLSTestKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return key
}

func tlsTestTemplate(name string) *x509.Certificate {
	return &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		BasicConstraintsValid: true,
	}
}

func (ca *tlsTestCA) write(t *testing.T, name, blockType string, der []byte) string {
	t.Helper()
	path := filepath.Join(ca.dir, name)
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}), 0o600))
	return path
}

// issue signs a certificate whose Common Name is name, usable by a server on 127.0.0.1 and by a
// client, and returns its files.
func (ca *tlsTestCA) issue(t *testing.T, name string) (certFile, keyFile string) {
	t.Helper()
	key := newTLSTestKey(t)
	template := tlsTestTemplate(name)
	template.KeyUsage = x509.KeyUsageDigitalSignature
	template.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}
	template.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)}
	der, err := x509.CreateCertificate(rand.Reader, template, ca.cert, &key.PublicKey, ca.key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return ca.write(t, name+".pem", "CERTIFICATE", der), ca.write(t, name+"-key.pem", "PRIVATE KEY", keyDER)
}

// client returns the TLS configuration of a client that trusts this CA and presents a certificate
// it signed for name, or none when name is empty.
func (ca *tlsTestCA) client(t *testing.T, name string) *tls.Config {
	t.Helper()
	roots := x509.NewCertPool()
	roots.AddCert(ca.cert)
	config := &tls.Config{RootCAs: roots}
	if name != "" {
		pair, err := tls.LoadX509KeyPair(ca.issue(t, name))
		require.NoError(t, err)
		config.Certificates = []tls.Certificate{pair}
	}
	return config
}

// block is a server TLS block that serves this CA's server certificate.
func (ca *tlsTestCA) block() security.ServerTLSConfig {
	return security.ServerTLSConfig{Enabled: true, CertFile: ca.serverCert, KeyFile: ca.serverKey}
}

// mtlsBlock is block with client certificates of this CA required.
func (ca *tlsTestCA) mtlsBlock() security.ServerTLSConfig {
	block := ca.block()
	block.MTLS = security.ServerMTLSConfig{Enabled: true, ClientCAFiles: []string{ca.certFile}}
	return block
}

// configureTLSManager composes, from deps, a component manager and the extra services through
// ConfigureFromServices, as a program does, with the main listener on 127.0.0.1. No configuration
// asks for a kernel-picked port, so the test sets port 0 on the configured manager.
func configureTLSManager(t *testing.T, deps *Dependencies, extra map[string]Constructor, services types.ServiceConfigs) *Manager {
	t.Helper()
	registry := NewServiceRegistry()
	require.NoError(t, registry.Register(componentManagerName, NewComponentManager))
	for name, constructor := range extra {
		require.NoError(t, registry.Register(name, constructor))
	}
	configs := onlyComponentManager()
	configs["service-manager"] = types.ServiceConfig{Enabled: true,
		Config: json.RawMessage(`{"http_host":"127.0.0.1","swagger_ui":true,"http_read_timeout":"1h","http_write_timeout":"1h"}`)}
	for name, config := range services {
		configs[name] = config
	}
	manager := NewServiceManager(registry)
	require.NoError(t, manager.ConfigureFromServices(configs, deps))
	manager.config.HTTPPort = 0
	return manager
}

// mainListenerAddr returns the address of manager's bound main listener.
func mainListenerAddr(t *testing.T, manager *Manager) string {
	t.Helper()
	manager.mu.RLock()
	defer manager.mu.RUnlock()
	require.NotNil(t, manager.httpListener, "main HTTP listener not bound")
	return manager.httpListener.Addr().String()
}

// httpsGet requests https://addr+path with config and returns the response and its body. The client
// takes HTTP/2 where a server offers it.
func httpsGet(ctx context.Context, addr, path string, config *tls.Config) (*http.Response, string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+path, nil)
	if err != nil {
		return nil, "", err
	}
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: config, ForceAttemptHTTP2: true, DisableKeepAlives: true,
	}}
	response, err := client.Do(request)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	return response, string(body), err
}

// requireHandshakeRefused requires the server at addr to refuse config in the TLS handshake. In TLS
// 1.3 a client learns that at its first read; it sends no request, so the server's alert is all
// there is to read.
func requireHandshakeRefused(t *testing.T, addr string, config *tls.Config, why string) {
	t.Helper()
	raw, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	defer func() { _ = raw.Close() }()
	config = config.Clone()
	config.ServerName = "127.0.0.1"
	conn := tls.Client(raw, config)
	if err = conn.HandshakeContext(t.Context()); err == nil {
		_, err = conn.Read(make([]byte, 1))
	}
	require.ErrorContains(t, err, "remote error: tls:", why)
}
