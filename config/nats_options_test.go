package config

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
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// optionLoads are the two loads that return the client options, fed the same document.
var optionLoads = []struct {
	name string
	load func(t *testing.T, document string) (*Config, []natsclient.ClientOption, error)
}{
	{"LoadFileWithNATSOptions", func(t *testing.T, document string) (*Config, []natsclient.ClientOption, error) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "config.json")
		require.NoError(t, os.WriteFile(path, []byte(document), 0o600))
		return NewLoader().LoadFileWithNATSOptions(path)
	}},
	{"LoadFromBytesWithNATSOptions", func(t *testing.T, document string) (*Config, []natsclient.ClientOption, error) {
		t.Helper()
		return NewLoader().LoadFromBytesWithNATSOptions([]byte(document))
	}},
}

// natsDocument is a valid document whose nats section is section.
func natsDocument(section string) string {
	return `{"platform":{"org":"acme","id":"p1"},"nats":` + section + `}`
}

// The files named here do not exist, so a load that opened one would fail.
func TestLoadWithNATSOptions_ReturnsAnOptionForEachSetting(t *testing.T) {
	tests := []struct {
		name, section string
		options       int
	}{
		{"none", `{"urls":["nats://a.invalid:1"]}`, 0},
		{"credentials file", `{"urls":["nats://a.invalid:1"],"credentials_file":"/no/such.creds"}`, 1},
		{"NKey seed file", `{"urls":["nats://a.invalid:1"],"nkey_seed_file":"/no/such.nk"}`, 1},
		{"token file", `{"urls":["nats://a.invalid:1"],"token_file":"/no/such.token"}`, 1},
		{"TLS with the machine's CAs", `{"urls":["nats://a.invalid:1"],"tls":{}}`, 1},
		{"TLS with its own CA and a token file",
			`{"urls":["nats://a.invalid:1"],"token_file":"/no/such.token","tls":{"ca_files":["/no/ca.pem"]}}`, 2},
	}
	want, err := NewLoader().LoadFromBytes([]byte(natsDocument(tests[0].section)))
	require.NoError(t, err)
	for _, path := range optionLoads {
		for _, tc := range tests {
			t.Run(path.name+"/"+tc.name, func(t *testing.T) {
				cfg, options, err := path.load(t, natsDocument(tc.section))
				require.NoError(t, err)
				require.Len(t, options, tc.options)
				require.Equal(t, want, cfg, "the settings must leave no trace in the Config")
			})
		}
	}
}

func TestLoadWithNATSOptions_RefusesUnusableSettings(t *testing.T) {
	tests := []struct{ section, want string }{
		{`{"credentials_file":""}`, "nats.credentials_file is empty"},
		{`{"nkey_seed_file":""}`, "nats.nkey_seed_file is empty"},
		{`{"token_file":""}`, "nats.token_file is empty"},
		{`{"token_file":null}`, "nats.token_file is empty"},
		{`{"tls":null}`, "nats.tls is empty"},
		{`{"tls":{"ca_files":null}}`, "nats.tls.ca_files is empty"},
		{`{"tls":{"ca_files":["/ca.pem",""]}}`, "nats.tls.ca_files[1] is empty"},
		{`{"tls":{"ca_files":[null]}}`, "nats.tls.ca_files[0] is empty"},
		{`{"tls":{"mtls":null}}`, "nats.tls.mtls is empty"},
		{`{"tls":{"mtls":{"enabled":true,"cert_file":"","key_file":"/k"}}}`, "nats.tls.mtls.cert_file is empty"},
		{`{"tls":{"mtls":{"enabled":true,"cert_file":"/c","key_file":null}}}`, "nats.tls.mtls.key_file is empty"},
		{`{"tls":{"mtls":{"enabled":true,"cert_file":"/c"}}}`, "set nats.tls.mtls.cert_file and nats.tls.mtls.key_file"},
		{`{"tls":{"mtls":{"enabled":true,"key_file":"/k"}}}`, "set nats.tls.mtls.cert_file and nats.tls.mtls.key_file"},
		{`{"tls":{"insecure_skip_verify":true}}`, "nats.tls.insecure_skip_verify"},
		{`{"tls":{"ca_file":"/ca.pem"}}`, "config keys not declared: nats.tls.ca_file."},
		{`{"tls":{"mtls":{"cert":"/c.pem"}}}`, "config keys not declared: nats.tls.mtls.cert."},
		{`{"TLS":{}}`, "config key nats.TLS must be written nats.tls"},
		{`{"tls":{"CA_files":[]}}`, "config key nats.tls.CA_files must be written nats.tls.ca_files"},
		{`{"token_file":5}`, "token_file"},
		{`{"tls":true}`, "tls"},
		{`{"tokenfile":"/t"}`, "nats.tokenfile. Declared in nats: credentials_file, jetstream, nkey_seed_file, tls, token_file, urls."},
	}
	for _, path := range optionLoads {
		for _, tc := range tests {
			t.Run(path.name+"/"+tc.section, func(t *testing.T) {
				cfg, options, err := path.load(t, natsDocument(tc.section))
				require.ErrorContains(t, err, tc.want)
				require.Nil(t, cfg)
				require.Nil(t, options)
			})
		}
	}
}

// What the older loads refuse, these refuse with the same words.
func TestLoadWithNATSOptions_RefusesWhatTheOtherLoadsDo(t *testing.T) {
	const marker = "zqmarker"
	documents := []string{
		natsDocument(`{"username":"` + marker + `"}`),
		natsDocument(`{"password":"` + marker + `"}`),
		natsDocument(`{"token":"` + marker + `"}`),
		natsDocument(`{"max_reconnects":5}`),
		natsDocument(`{"jetstream":{"domain":"hub"}}`),
		natsDocument(`{"urls":"nats://a.invalid:1"}`),
		natsDocument(`{"URLS":[]}`),
		`{"platform":{"org":"acme","id":"p1","instance_id":"x"}}`,
		`{"platform":{"org":"acme","id":"p1"},"tier":"edge"}`,
		`{"platform":{"org":"` + strings.Repeat("a", 200) + `","id":"p1"}}`,
		`null`,
		`{} {}`,
	}
	for _, document := range documents {
		t.Run(document, func(t *testing.T) {
			_, want := NewLoader().LoadFromBytes([]byte(document))
			require.Error(t, want)
			_, _, err := NewLoader().LoadFromBytesWithNATSOptions([]byte(document))
			require.ErrorContains(t, err, strings.TrimPrefix(want.Error(), "failed to parse config: "))
			require.NotContains(t, err.Error(), marker)
		})
	}
	for _, variable := range []string{"SEMENGINE_NATS_USERNAME", "SEMENGINE_NATS_PASSWORD", "SEMENGINE_NATS_TOKEN"} {
		t.Run(variable, func(t *testing.T) {
			t.Setenv(variable, marker)
			_, _, err := NewLoader().LoadFromBytesWithNATSOptions([]byte(natsDocument(`{"token_file":"/t"}`)))
			require.ErrorContains(t, err, variable)
			require.NotContains(t, err.Error(), marker)
		})
	}
	_, _, err := NewLoader().LoadFromBytesWithNATSOptions([]byte(natsDocument(`{"token_file":"/t","token":"` + marker + `"}`)))
	require.ErrorContains(t, err, "nats.token is not applied")
}

// A program that was not changed gets no Config from a file it would only half apply.
func TestLoad_RefusesNATSSettingsItCannotReturn(t *testing.T) {
	for _, path := range loadPaths {
		for key, value := range map[string]string{
			"credentials_file": `"/c"`, "nkey_seed_file": `"/n"`, "token_file": `"/t"`, "tls": `{}`,
		} {
			t.Run(path.name+"/"+key, func(t *testing.T) {
				cfg, err := path.load(t, natsDocument(fmt.Sprintf(`{%q:%s}`, key, value)))
				require.ErrorContains(t, err, "nats."+key)
				require.Nil(t, cfg)
			})
		}
	}
	// Products may build the section without field names, so a field added to it breaks them.
	require.Equal(t, NATSConfig{URLs: []string{"a"}}, NATSConfig{[]string{"a"}, JetStreamConfig{}})
	require.Equal(t, 2, reflect.TypeFor[NATSConfig]().NumField())
}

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
	require.True(t, server.ReadyForConnections(time.Hour), "embedded server not ready")
	return server
}

// boot does what a product's main does up to its connection: load the document, build the client
// with options beside one of its own, and connect.
func boot(t *testing.T, document string, options func([]natsclient.ClientOption) []natsclient.ClientOption) error {
	t.Helper()
	cfg, natsOptions, err := NewLoader().LoadFromBytesWithNATSOptions([]byte(document))
	require.NoError(t, err)
	return dial(t, cfg, options(natsOptions)...)
}

func dial(t *testing.T, cfg *Config, options ...natsclient.ClientOption) error {
	t.Helper()
	client, err := natsclient.NewClient(strings.Join(cfg.NATS.URLs, ","), append(options, natsclient.WithMaxReconnects(0))...)
	if err != nil {
		return err
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		require.NoError(t, client.Close(ctx))
	})
	return client.Connect(t.Context())
}

func passed(options []natsclient.ClientOption) []natsclient.ClientOption { return options }
func discarded(_ []natsclient.ClientOption) []natsclient.ClientOption    { return nil }

func writeSecret(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(path, content, 0o600))
	return path
}

// keyPair returns a new pair with its public key and seed.
func keyPair(t *testing.T, create func() (nkeys.KeyPair, error)) (nkeys.KeyPair, string, []byte) {
	t.Helper()
	pair, err := create()
	require.NoError(t, err)
	public, err := pair.PublicKey()
	require.NoError(t, err)
	seed, err := pair.Seed()
	require.NoError(t, err)
	return pair, public, seed
}

// issued is a certificate for 127.0.0.1 and its key, in memory and in PEM files.
type issued struct {
	certificate       *x509.Certificate
	key               *ecdsa.PrivateKey
	certFile, keyFile string
}

// issue returns a certificate signed by parent, or a CA's own when parent is nil.
func issue(t *testing.T, parent *issued) issued {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "broker"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	signer, signerKey := template, key
	if parent == nil {
		template.IsCA, template.BasicConstraintsValid, template.KeyUsage = true, true, x509.KeyUsageCertSign
	} else {
		signer, signerKey = parent.certificate, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, signer, &key.PublicKey, signerKey)
	require.NoError(t, err)
	certificate, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return issued{certificate, key,
		writeSecret(t, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		writeSecret(t, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))}
}

// Each server requires what the document names, so the product connects with the options and does
// not without them.
func TestNATSOptionsConnectAProduct(t *testing.T) {
	_, user, seed := keyPair(t, nkeys.CreateUser)
	operator, operatorPublic, _ := keyPair(t, nkeys.CreateOperator)
	account, accountPublic, _ := keyPair(t, nkeys.CreateAccount)
	accountJWT, err := jwt.NewAccountClaims(accountPublic).Encode(operator)
	require.NoError(t, err)
	accounts := &natsserver.MemAccResolver{}
	require.NoError(t, accounts.Store(accountPublic, accountJWT))
	userJWT, err := jwt.NewUserClaims(user).Encode(account)
	require.NoError(t, err)
	credentials, err := jwt.FormatUserConfig(userJWT, seed)
	require.NoError(t, err)

	ca := issue(t, nil)
	serverCertificate, clientCertificate := issue(t, &ca), issue(t, &ca)
	pair, err := tls.LoadX509KeyPair(serverCertificate.certFile, serverCertificate.keyFile)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(ca.certificate)

	tests := []struct {
		name     string
		server   natsserver.Options
		settings map[string]any
	}{
		{"credentials file", natsserver.Options{
			TrustedOperators: []*jwt.OperatorClaims{jwt.NewOperatorClaims(operatorPublic)}, AccountResolver: accounts,
		}, map[string]any{"credentials_file": writeSecret(t, credentials)}},
		{"NKey seed file", natsserver.Options{Nkeys: []*natsserver.NkeyUser{{Nkey: user}}},
			map[string]any{"nkey_seed_file": writeSecret(t, seed)}},
		{"token file ending in a newline", natsserver.Options{Authorization: "zqtoken"},
			map[string]any{"token_file": writeSecret(t, []byte("zqtoken\n"))}},
		{"TLS with a CA and a client certificate", natsserver.Options{
			TLS: true, TLSVerify: true, TLSTimeout: 60,
			TLSConfig: &tls.Config{Certificates: []tls.Certificate{pair}, ClientCAs: pool, ClientAuth: tls.RequireAndVerifyClientCert},
		}, map[string]any{"tls": map[string]any{
			"ca_files": []string{ca.certFile},
			"mtls":     map[string]any{"enabled": true, "cert_file": clientCertificate.certFile, "key_file": clientCertificate.keyFile},
		}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.settings["urls"] = []string{authServer(t, tc.server).ClientURL()}
			section, err := json.Marshal(tc.settings)
			require.NoError(t, err)
			require.NoError(t, boot(t, natsDocument(string(section)), passed))
			require.Error(t, boot(t, natsDocument(string(section)), discarded))
		})
	}
}

// A plain server would accept a product that asked for TLS and did not get it.
func TestNATSOptionsRefuseAPlainServer(t *testing.T) {
	url := authServer(t, natsserver.Options{}).ClientURL()
	document := natsDocument(fmt.Sprintf(`{"urls":[%q],"tls":{}}`, url))
	require.ErrorIs(t, boot(t, document, passed), nats.ErrSecureConnWanted)

	cfg, err := NewLoader().LoadFromBytes([]byte(natsDocument(fmt.Sprintf(`{"urls":[%q]}`, url))))
	require.NoError(t, err)
	require.NoError(t, dial(t, cfg), "a program that uses only the URLs connects as before")
}

func TestNATSOptionsConflictWithAnOverriddenURL(t *testing.T) {
	t.Setenv("SEMENGINE_NATS_URLS", "nats://a.invalid:1,nats://zquser:zqpassword@b.invalid:1")
	document := natsDocument(fmt.Sprintf(`{"urls":["nats://a.invalid:1"],"token_file":%q}`, writeSecret(t, []byte("zqtoken"))))
	err := boot(t, document, passed)
	require.ErrorContains(t, err, "a token and a login in a server URL")
	for _, secret := range []string{"zquser", "zqpassword", "zqtoken"} {
		require.NotContains(t, err.Error(), secret)
	}
}

func TestNATSOptionsNameBothFilesOfAnUnusablePair(t *testing.T) {
	const marker = "ZQMARKER"
	ca := issue(t, nil)
	one, other := issue(t, &ca), issue(t, &ca)
	badCertificate, badKey := writeSecret(t, []byte(marker)), writeSecret(t, []byte(marker))
	badPEM := writeSecret(t, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte(marker)}))
	for name, pair := range map[string][2]string{
		"neither is PEM":                    {badCertificate, badKey},
		"the key is not PEM":                {one.certFile, badKey},
		"the key is PEM that holds no key":  {one.certFile, badPEM},
		"the key is another certificate's":  {one.certFile, other.keyFile},
		"the certificate and key are mixed": {one.keyFile, one.certFile},
	} {
		t.Run(name, func(t *testing.T) {
			section, err := json.Marshal(map[string]any{"urls": []string{"nats://a.invalid:1"}, "tls": map[string]any{
				"mtls": map[string]any{"enabled": true, "cert_file": pair[0], "key_file": pair[1]},
			}})
			require.NoError(t, err)
			err = boot(t, natsDocument(string(section)), passed)
			require.ErrorContains(t, err, "config key nats.tls")
			require.ErrorContains(t, err, pair[0])
			require.ErrorContains(t, err, pair[1])
			require.NotContains(t, err.Error(), marker)
			require.True(t, errs.IsInvalid(err), "class of %v", err)
			for _, path := range pair {
				content, readErr := os.ReadFile(path)
				require.NoError(t, readErr)
				for line := range strings.Lines(string(content)) {
					require.NotContains(t, err.Error(), strings.TrimSpace(line), "the error holds a line of %s", path)
				}
			}
		})
	}
}

// FuzzLoadFromBytesWithNATSOptions holds the two kinds of load to each other: a document the older
// load accepts gives the same Config and no option, one only the newer load accepts has at least one
// option, and a refusal by either returns nothing to go on with.
func FuzzLoadFromBytesWithNATSOptions(f *testing.F) {
	for _, section := range []string{
		`{}`, `null`, `[]`, `"x"`, `{"urls":["nats://a.invalid:1"]}`, `{"urls":"nats://a.invalid:1"}`,
		`{"credentials_file":"/c"}`, `{"nkey_seed_file":"/n"}`, `{"token_file":"/t"}`, `{"token_file":"/t","credentials_file":"/c"}`,
		`{"token_file":""}`, `{"token_file":null}`, `{"token_file":5}`, `{"token_file":["/t"]}`, `{"Token_File":"/t"}`,
		`{"token_file":"/t","token_file":""}`, `{"token_file":"/t","token":"x"}`, `{"tokenfile":"/t"}`,
		`{"tls":{}}`, `{"tls":null}`, `{"tls":true}`, `{"tls":[]}`, `{"TLS":{}}`, `{"tls":{"CA_files":[]}}`,
		`{"tls":{"ca_files":["/ca.pem"],"min_version":"1.3"}}`, `{"tls":{"ca_files":[""]}}`, `{"tls":{"ca_files":[null]}}`,
		`{"tls":{"ca_files":[{}]}}`, `{"tls":{"ca_file":"/ca.pem"}}`, `{"tls":{"insecure_skip_verify":true}}`,
		`{"tls":{"mtls":{"enabled":true,"cert_file":"/c","key_file":"/k"}}}`, `{"tls":{"mtls":{"enabled":true}}}`,
		`{"tls":{"mtls":{"enabled":"yes"}}}`, `{"tls":{"acme":{"enabled":true,"domains":["a"]}}}`,
	} {
		f.Add([]byte(natsDocument(section)))
	}
	f.Add([]byte(`{"platform":{"org":"acme","id":"p1"},"NATS":{"tls":{}}}`))
	f.Add([]byte(`{"platform":{"org":"acme","id":"p1"},"nats":{},"NATS":{"token_file":"/t"}}`))
	f.Add([]byte(`{"nats":{"tls":{}}} {}`))
	f.Add([]byte(`{"nats":{"tls":`))
	f.Fuzz(func(t *testing.T, document []byte) {
		want, wantErr := NewLoader().LoadFromBytes(document)
		cfg, options, err := NewLoader().LoadFromBytesWithNATSOptions(document)
		switch {
		case err != nil:
			if cfg != nil || options != nil {
				t.Fatalf("refused with %v, but returned %v and %d options", err, cfg, len(options))
			}
			if wantErr == nil {
				t.Fatalf("refused with %v what LoadFromBytes accepts", err)
			}
		case cfg == nil:
			t.Fatal("accepted, but returned no Config")
		case wantErr == nil:
			if len(options) != 0 || !reflect.DeepEqual(cfg, want) {
				t.Fatalf("%d options and %+v, want none and LoadFromBytes's %+v", len(options), cfg, want)
			}
		case len(options) == 0:
			t.Fatalf("accepted with no option what LoadFromBytes refuses: %v", wantErr)
		}
	})
}

func TestNATSOptionsNameTheKeyAndTheFile(t *testing.T) {
	const marker = "ZQMARKER"
	missing := filepath.Join(t.TempDir(), "missing")
	garbage := writeSecret(t, []byte(marker))
	blank := writeSecret(t, []byte(" \n"))
	tests := []struct{ key, value, path string }{
		{"nats.credentials_file", `"PATH"`, missing},
		{"nats.credentials_file", `"PATH"`, garbage},
		{"nats.nkey_seed_file", `"PATH"`, missing},
		{"nats.nkey_seed_file", `"PATH"`, garbage},
		{"nats.token_file", `"PATH"`, missing},
		{"nats.token_file", `"PATH"`, blank},
		{"nats.tls", `{"ca_files":["PATH"]}`, missing},
		{"nats.tls", `{"ca_files":["PATH"]}`, garbage},
		{"nats.tls", `{"mtls":{"enabled":true,"cert_file":"PATH","key_file":"PATH"}}`, missing},
	}
	for _, tc := range tests {
		t.Run(tc.key+" "+filepath.Base(tc.path), func(t *testing.T) {
			section := `{"urls":["nats://a.invalid:1"],"` + strings.TrimPrefix(tc.key, "nats.") + `":` +
				strings.ReplaceAll(tc.value, "PATH", tc.path) + `}`
			err := boot(t, natsDocument(section), passed)
			require.ErrorContains(t, err, "config key "+tc.key)
			require.ErrorContains(t, err, tc.path)
			require.NotContains(t, err.Error(), marker)
			require.True(t, errs.IsInvalid(err), "class of %v", err)
		})
	}
}
