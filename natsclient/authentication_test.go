package natsclient

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/pkg/errs"
)

const testToken = "zqtoken"

// authServer is an embedded server with options' way to log in.
func authServer(t *testing.T, options natsserver.Options) *natsserver.Server {
	t.Helper()
	options.Host, options.Port, options.NoLog, options.NoSigs = "127.0.0.1", -1, true, true
	server, err := natsserver.NewServer(&options)
	require.NoError(t, err)
	server.Start()
	t.Cleanup(func() {
		server.Shutdown()
		server.WaitForShutdown()
	})
	require.True(t, server.ReadyForConnections(lifecycleBound), "embedded server not ready")
	return server
}

// connectOnce builds a client and connects it. A client that connected is closed when the test ends.
func connectOnce(t *testing.T, url string, options ...ClientOption) (*Client, error) {
	t.Helper()
	client, err := NewClient(url, append([]ClientOption{WithMaxReconnects(0)}, options...)...)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		require.NoError(t, client.Close(ctx))
	})
	return client, client.Connect(t.Context())
}

func secretFile(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, content, 0o600))
	return path
}

// userKey is an NKey user and its seed.
type userKey struct {
	public string
	seed   []byte
}

func newUserKey(t *testing.T) userKey {
	t.Helper()
	pair, err := nkeys.CreateUser()
	require.NoError(t, err)
	public, err := pair.PublicKey()
	require.NoError(t, err)
	seed, err := pair.Seed()
	require.NoError(t, err)
	return userKey{public, seed}
}

// operatorAccount is an operator with one account, which signs users' credentials.
type operatorAccount struct {
	account nkeys.KeyPair
	options natsserver.Options
}

func newOperatorAccount(t *testing.T) operatorAccount {
	t.Helper()
	operator, err := nkeys.CreateOperator()
	require.NoError(t, err)
	operatorPublic, err := operator.PublicKey()
	require.NoError(t, err)
	account, err := nkeys.CreateAccount()
	require.NoError(t, err)
	accountPublic, err := account.PublicKey()
	require.NoError(t, err)
	accountJWT, err := jwt.NewAccountClaims(accountPublic).Encode(operator)
	require.NoError(t, err)
	resolver := &natsserver.MemAccResolver{}
	require.NoError(t, resolver.Store(accountPublic, accountJWT))
	return operatorAccount{account, natsserver.Options{
		TrustedOperators: []*jwt.OperatorClaims{jwt.NewOperatorClaims(operatorPublic)}, AccountResolver: resolver,
	}}
}

// credentials is the content of a credentials file for user.
func (o operatorAccount) credentials(t *testing.T, user userKey) []byte {
	t.Helper()
	userJWT, err := jwt.NewUserClaims(user.public).Encode(o.account)
	require.NoError(t, err)
	content, err := jwt.FormatUserConfig(userJWT, user.seed)
	require.NoError(t, err)
	return content
}

// namedURL is a server URL with the host name that certificateAuthority's certificates hold.
const namedURL = "nats://broker.invalid"

// certificateAuthority signs certificates for the host name broker.invalid.
type certificateAuthority struct {
	certificate *x509.Certificate
	key         *ecdsa.PrivateKey
}

func newCertificateAuthority(t *testing.T) certificateAuthority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	certificate, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return certificateAuthority{certificate, key}
}

func (ca certificateAuthority) pool() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(ca.certificate)
	return pool
}

func (ca certificateAuthority) issue(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "broker"}, DNSNames: []string{"broker.invalid"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca.certificate, &key.PublicKey, ca.key)
	require.NoError(t, err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// mutualTLS are the options of a server that requires a client certificate ca signed.
func (ca certificateAuthority) mutualTLS(t *testing.T) natsserver.Options {
	t.Helper()
	return natsserver.Options{TLS: true, TLSVerify: true, TLSTimeout: 60, TLSConfig: &tls.Config{
		Certificates: []tls.Certificate{ca.issue(t)}, ClientCAs: ca.pool(), ClientAuth: tls.RequireAndVerifyClientCert,
	}}
}

// byName dials server for every address, so that a URL can name it by the host name its certificate
// holds without a lookup.
func byName(server *natsserver.Server) ClientOption {
	return func(c *Client) error {
		c.netDial = func(dialer *net.Dialer, network, _ string) (net.Conn, error) {
			return dialer.Dial(network, server.Addr().String())
		}
		return nil
	}
}

// Each server requires one way to log in, so a client without the matching option is refused.
func TestConnectWithEachAuthentication(t *testing.T) {
	user := newUserKey(t)
	operator := newOperatorAccount(t)
	ca := newCertificateAuthority(t)
	trusted := &tls.Config{RootCAs: ca.pool(), Certificates: []tls.Certificate{ca.issue(t)}}
	both := ca.mutualTLS(t)
	both.Authorization = testToken

	tests := []struct {
		name           string
		server         natsserver.Options
		with           []ClientOption
		without        []ClientOption
		named, wantTLS bool
	}{
		{name: "credentials file", server: operator.options,
			with: []ClientOption{WithCredentialsFile(secretFile(t, "user.creds", operator.credentials(t, user)))}},
		{name: "NKey seed file", server: natsserver.Options{Nkeys: []*natsserver.NkeyUser{{Nkey: user.public}}},
			with: []ClientOption{WithNKeySeedFile(secretFile(t, "user.nk", user.seed))}},
		{name: "token", server: natsserver.Options{Authorization: testToken}, with: []ClientOption{WithToken(testToken)}},
		{name: "client certificate", server: ca.mutualTLS(t), named: true, wantTLS: true,
			with:    []ClientOption{WithTLSConfig(trusted)},
			without: []ClientOption{WithTLSConfig(&tls.Config{RootCAs: ca.pool()})}},
		{name: "client certificate and token", server: both, named: true, wantTLS: true,
			with:    []ClientOption{WithTLSConfig(trusted), WithToken(testToken)},
			without: []ClientOption{WithTLSConfig(trusted)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := authServer(t, tc.server)
			url, dial := server.ClientURL(), byName(server)
			if tc.named {
				url = namedURL
			}
			client, err := connectOnce(t, url, append(tc.with, dial)...)
			require.NoError(t, err)
			_, err = client.GetConnection().TLSConnectionState()
			require.Equal(t, tc.wantTLS, err == nil, "the connection's TLS state: %v", err)

			_, err = connectOnce(t, url, dial)
			require.Error(t, err, "a client with no option connected")
			if tc.without != nil {
				_, err = connectOnce(t, url, append(tc.without, dial)...)
				require.Error(t, err, "a client without everything the server requires connected")
			}
		})
	}
}

func TestTLSGoesWithEachLogin(t *testing.T) {
	user := newUserKey(t)
	operator := newOperatorAccount(t)
	ca := newCertificateAuthority(t)
	trusted := WithTLSConfig(&tls.Config{RootCAs: ca.pool(), Certificates: []tls.Certificate{ca.issue(t)}})
	password := natsserver.Options{Username: "user", Password: "password"}
	tests := []struct {
		name   string
		server natsserver.Options
		url    string
		login  []ClientOption
	}{
		{"credentials file", operator.options, namedURL,
			[]ClientOption{WithCredentialsFile(secretFile(t, "user.creds", operator.credentials(t, user)))}},
		{"NKey seed file", natsserver.Options{Nkeys: []*natsserver.NkeyUser{{Nkey: user.public}}}, namedURL,
			[]ClientOption{WithNKeySeedFile(secretFile(t, "user.nk", user.seed))}},
		{"token", natsserver.Options{Authorization: testToken}, namedURL, []ClientOption{WithToken(testToken)}},
		{"user name and password", password, namedURL, []ClientOption{WithCredentials("user", "password")}},
		{"login in the URL", password, "nats://user:password@broker.invalid", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			secured := ca.mutualTLS(t)
			tc.server.TLS, tc.server.TLSVerify, tc.server.TLSTimeout = secured.TLS, secured.TLSVerify, secured.TLSTimeout
			tc.server.TLSConfig = secured.TLSConfig
			server := authServer(t, tc.server)
			client, err := connectOnce(t, tc.url, append(tc.login, trusted, byName(server))...)
			require.NoError(t, err)
			_, err = client.GetConnection().TLSConnectionState()
			require.NoError(t, err)
			_, err = connectOnce(t, namedURL, trusted, byName(server))
			require.Error(t, err, "the server accepts a client without the login")
		})
	}
}

// connectingHandler runs atConnecting when Connect logs its line just before the dial.
type connectingHandler struct {
	slog.Handler
	atConnecting func()
}

// Enabled is true because the discarding handler it wraps turns every level off.
func (h connectingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h connectingHandler) Handle(_ context.Context, record slog.Record) error {
	if record.Message == "Connecting to NATS" {
		h.atConnecting()
	}
	return nil
}

// sentBytes keeps what a client writes to its sockets.
type sentBytes struct {
	mu      sync.Mutex
	dials   int
	written bytes.Buffer
}

func (s *sentBytes) dial(dialer *net.Dialer, network, address string) (net.Conn, error) {
	conn, err := dialer.Dial(network, address)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dials++
	return sentConn{conn, s}, nil
}

type sentConn struct {
	net.Conn
	sent *sentBytes
}

func (c sentConn) Write(p []byte) (int, error) {
	c.sent.mu.Lock()
	c.sent.written.Write(p)
	c.sent.mu.Unlock()
	return c.Conn.Write(p)
}

// Close clears the client's logins and TLS configuration. One that runs to its end between Connect's
// start and its dial must not take them from that dial: without TLS the client would send its
// name and login in the open, and without the token the server would refuse it.
func TestCloseBeforeTheDialKeepsItsOptions(t *testing.T) {
	tests := []struct {
		name   string
		server natsserver.Options
		option ClientOption
		want   error
	}{
		{"TLS required of a plain server", natsserver.Options{}, WithTLSConfig(&tls.Config{}), nats.ErrSecureConnWanted},
		{"token", natsserver.Options{Authorization: testToken}, WithToken(testToken), nats.ErrConnectionClosed},
		{"user name and password", natsserver.Options{Username: "user", Password: "password"},
			WithCredentials("user", "password"), nats.ErrConnectionClosed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := authServer(t, tc.server)
			connecting, release := make(chan struct{}), make(chan struct{})
			client, err := NewClient(server.ClientURL(), tc.option, WithName("shutdown-test"),
				WithLogger(slog.New(connectingHandler{slog.DiscardHandler, func() {
					close(connecting)
					<-release
				}})))
			require.NoError(t, err)
			sent := &sentBytes{}
			client.netDial = sent.dial
			connected := make(chan error, 1)
			go func() { connected <- client.Connect(t.Context()) }()
			await(t, connecting, "Connect's line before the dial")
			require.NoError(t, client.Close(t.Context()))
			close(release)
			require.ErrorIs(t, awaitErr(t, connected, "Connect"), tc.want)

			// The client's name is in the first message it sends a server, in the open unless TLS has begun.
			if errors.Is(tc.want, nats.ErrSecureConnWanted) {
				require.Equal(t, 1, sent.dials)
				require.NotContains(t, sent.written.String(), "shutdown-test", "sent in the open")
			} else {
				require.Contains(t, sent.written.String(), "shutdown-test")
			}
		})
	}
}

// The race detector judges this one: Close clears what Connect builds its options from.
func TestCloseDuringConnectSharesNoOptions(t *testing.T) {
	server := authServer(t, natsserver.Options{Authorization: testToken})
	connecting := make(chan struct{})
	client, err := NewClient(server.ClientURL(), WithToken(testToken), WithTLSConfig(&tls.Config{}),
		WithLogger(slog.New(connectingHandler{slog.DiscardHandler, func() { close(connecting) }})))
	require.NoError(t, err)
	closed := make(chan error, 1)
	go func() {
		<-connecting
		closed <- client.Close(t.Context())
	}()
	require.Error(t, client.Connect(t.Context()))
	require.NoError(t, awaitErr(t, closed, "Close"))
}

func TestTLSConfigIsNotDowngraded(t *testing.T) {
	server := authServer(t, natsserver.Options{})
	_, err := connectOnce(t, server.ClientURL())
	require.NoError(t, err, "the server accepts a plain connection")
	_, err = connectOnce(t, server.ClientURL(), WithTLSConfig(&tls.Config{}))
	require.ErrorIs(t, err, nats.ErrSecureConnWanted)
}

func TestTLSConfigChecksTheHostName(t *testing.T) {
	ca := newCertificateAuthority(t)
	server := authServer(t, ca.mutualTLS(t))
	trusted := WithTLSConfig(&tls.Config{RootCAs: ca.pool(), Certificates: []tls.Certificate{ca.issue(t)}})
	_, err := connectOnce(t, namedURL, trusted, byName(server))
	require.NoError(t, err)
	_, err = connectOnce(t, "nats://another.invalid", trusted, byName(server))
	require.ErrorAs(t, err, new(x509.HostnameError))
}

func TestTLSConfigIsCopied(t *testing.T) {
	ca := newCertificateAuthority(t)
	server := authServer(t, ca.mutualTLS(t))
	config := &tls.Config{RootCAs: ca.pool(), Certificates: []tls.Certificate{ca.issue(t)}}
	option := WithTLSConfig(config)
	client, err := NewClient(namedURL, option, byName(server), WithMaxReconnects(0))
	require.NoError(t, err)
	config.Certificates = nil
	require.NoError(t, client.Connect(t.Context()))
	require.NoError(t, client.Close(t.Context()))
}

// Every component connects through these options, so a client given none of the new ones must ask
// nats.go for no login and no TLS.
func TestNoAuthenticationOptionLeavesTheConnectionAsItWas(t *testing.T) {
	client, err := NewClient("nats://a.invalid:1")
	require.NoError(t, err)
	var applied nats.Options
	for _, option := range client.buildConnectionOptions() {
		require.NoError(t, option(&applied))
	}
	require.Empty(t, applied.User+applied.Password+applied.Token+applied.Nkey)
	require.Nil(t, applied.UserJWT)
	require.Nil(t, applied.SignatureCB)
	require.False(t, applied.Secure)
	require.Nil(t, applied.TLSConfig)
}

func TestNewClientRefusesTwoAuthentications(t *testing.T) {
	user := newUserKey(t)
	operator := newOperatorAccount(t)
	const plain = "nats://a.invalid:1"
	const urlLogin = "a login in a server URL"
	ways := []struct {
		name string
		url  string
		with ClientOption
	}{
		{"a credentials file", plain, WithCredentialsFile(secretFile(t, "user.creds", operator.credentials(t, user)))},
		{"an NKey seed file", plain, WithNKeySeedFile(secretFile(t, "user.nk", user.seed))},
		{"a token", plain, WithToken(testToken)},
		{"a user name and password", plain, WithCredentials("zquser", "zqpassword")},
		{urlLogin, "nats://zquser:zqpassword@a.invalid:1", nil},
		{urlLogin, "nats://zqurltoken@a.invalid:1", nil},
		{urlLogin, plain + ",nats://zquser:zqpassword@b.invalid:1", nil},
		{urlLogin, plain + ", b.invalid:1,zquser:zq/password@c.invalid:1", nil},
	}
	for i, first := range ways {
		for _, second := range ways[i+1:] {
			url, options := first.url, []ClientOption{WithTLSConfig(&tls.Config{}), first.with}
			if second.with == nil {
				url = second.url
			} else {
				options = append(options, second.with)
			}
			if first.with == nil {
				continue // two URLs are one way
			}
			t.Run(first.name+" and "+second.name+" "+second.url, func(t *testing.T) {
				client, err := NewClient(url, options...)
				if first.name == "a user name and password" {
					require.NoError(t, err, "a URL login with WithCredentials connects today")
					return
				}
				require.Error(t, err)
				require.Nil(t, client)
				require.True(t, errs.IsInvalid(err), "class of %v", err)
				require.ErrorContains(t, err, first.name)
				require.ErrorContains(t, err, second.name)
				requireHoldsNone(t, "the error", err.Error(), testToken, "zquser", "zqpassword", "zq/password", "zqurltoken")
			})
		}
	}
}

func TestURLLoginWithCredentialsStillConnects(t *testing.T) {
	server := authServer(t, natsserver.Options{Username: "url-user", Password: "url-password"})
	_, err := connectOnce(t, "nats://url-user:url-password@"+server.Addr().String(), WithCredentials("other", "other"))
	require.NoError(t, err)
}

func TestNewClientRefusesUnusableAuthentication(t *testing.T) {
	const marker = "ZQMARKER"
	user := newUserKey(t)
	missing := filepath.Join(t.TempDir(), "missing")
	garbage := secretFile(t, "garbage", []byte(marker))
	badSeed := secretFile(t, "bad.nk", []byte("SU"+marker))
	seedOnly := secretFile(t, "seed-only", user.seed)
	account, err := nkeys.CreateAccount()
	require.NoError(t, err)
	accountSeed, err := account.Seed()
	require.NoError(t, err)
	notAUser := secretFile(t, "account.nk", accountSeed)

	tests := []struct {
		name   string
		option ClientOption
		want   string
	}{
		{"empty credentials path", WithCredentialsFile(""), "credentials file"},
		{"missing credentials file", WithCredentialsFile(missing), missing},
		{"credentials file with no key", WithCredentialsFile(garbage), garbage},
		// nats.go would send a file that is only a seed to the server as if it were the JWT.
		{"credentials file with a seed and no JWT", WithCredentialsFile(seedOnly), seedOnly},
		{"empty seed path", WithNKeySeedFile(""), "NKey seed file"},
		{"missing seed file", WithNKeySeedFile(missing), missing},
		{"seed file with no seed", WithNKeySeedFile(garbage), garbage},
		{"seed file with a bad seed", WithNKeySeedFile(badSeed), badSeed},
		{"seed of an account", WithNKeySeedFile(notAUser), notAUser},
		{"empty token", WithToken(""), "token"},
		{"nil TLS configuration", WithTLSConfig(nil), "TLS configuration"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client, err := NewClient("nats://a.invalid:1", tc.option)
			require.Error(t, err)
			require.Nil(t, client)
			require.True(t, errs.IsInvalid(err), "class of %v", err)
			require.ErrorContains(t, err, tc.want)
			requireHoldsNone(t, "the error", err.Error(), marker, string(user.seed), string(accountSeed))
		})
	}
}

// Each login is refused by a server that expects another, so Connect fails with the secret in use.
func TestAuthenticationSecretsAreNotShown(t *testing.T) {
	user := newUserKey(t)
	operator := newOperatorAccount(t)
	credentials := operator.credentials(t, user)
	userJWT, err := jwt.ParseDecoratedJWT(credentials)
	require.NoError(t, err)
	secrets := []string{testToken, string(user.seed), userJWT}
	other := newUserKey(t)

	tests := []struct {
		name   string
		server natsserver.Options
		option ClientOption
	}{
		{"credentials file", newOperatorAccount(t).options, WithCredentialsFile(secretFile(t, "user.creds", credentials))},
		{"NKey seed file", natsserver.Options{Nkeys: []*natsserver.NkeyUser{{Nkey: other.public}}},
			WithNKeySeedFile(secretFile(t, "user.nk", user.seed))},
		{"token", natsserver.Options{Authorization: "another"}, WithToken(testToken)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := authServer(t, tc.server)
			logger, logged := debugLog()
			client, err := NewClient(server.ClientURL(), tc.option, WithLogger(logger), WithMaxReconnects(0))
			require.NoError(t, err)
			err = client.Connect(t.Context())
			require.Error(t, err)
			// Close returns nil only after every goroutine that could log has finished.
			require.NoError(t, client.Close(t.Context()))
			require.Contains(t, logged.String(), "Connecting to NATS", "the client logged nothing")
			requireHoldsNone(t, "the log", logged.String(), secrets...)
			requireHoldsNone(t, "the error", err.Error(), secrets...)
		})
	}
}

// The server drops the client after the file was replaced by another user's credentials, so the user
// it logs in as next shows which file content it used.
func TestRenewedCredentialsFileIsUsedOnReconnect(t *testing.T) {
	first, second := newUserKey(t), newUserKey(t)
	operator := newOperatorAccount(t)
	server := authServer(t, operator.options)
	path := secretFile(t, "user.creds", operator.credentials(t, first))

	client, err := NewClient(server.ClientURL(), WithCredentialsFile(path), WithReconnectWait(time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, client.Connect(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		require.NoError(t, client.Close(ctx))
	})
	id, err := client.GetConnection().GetClientID()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, operator.credentials(t, second), 0o600))
	require.NoError(t, server.DisconnectClientByID(id))

	user, err := probe.Await(t.Context(), func(context.Context) (string, error) {
		connections, err := server.Connz(&natsserver.ConnzOptions{Username: true})
		if err != nil {
			return "", err
		}
		for _, connection := range connections.Conns {
			if connection.Cid != id {
				return connection.AuthorizedUser, nil
			}
		}
		return "", nil
	}, func(user string) bool { return user != "" })
	require.NoError(t, err)
	require.Equal(t, second.public, user)
}
