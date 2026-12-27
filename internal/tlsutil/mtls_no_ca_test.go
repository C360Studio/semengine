package tlsutil

import (
	"crypto/tls"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/security"
)

// TestServerMTLSWithoutClientCAIsRefused: with no client_ca_files no client certificate can be
// verified, so a block under which every client needs one is refused as invalid, naming the key: a
// server started with it would refuse everyone. A certificate is needed when it is not optional, and
// when it is optional but a list of client names is set. Optional with no list still loads.
//
// spec: security-config / Client certificates need a CA to check them
func TestServerMTLSWithoutClientCAIsRefused(t *testing.T) {
	certFile, keyFile, _, cleanup := setupTestFiles(t)
	defer cleanup()
	load := func(mtls security.ServerMTLSConfig) (*tls.Config, error) {
		mtls.Enabled = true
		return LoadServerTLSConfig(security.ServerTLSConfig{Enabled: true, CertFile: certFile, KeyFile: keyFile, MTLS: mtls})
	}

	for name, mtls := range map[string]security.ServerMTLSConfig{
		"required":                 {},
		"required, list of names":  {AllowedClientCNs: []string{"api"}},
		"optional, list of names":  {ClientCertOptional: true, AllowedClientCNs: []string{"api"}},
		"required, empty CA array": {ClientCAFiles: []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(mtls)
			require.ErrorContains(t, err, "client_ca_files")
			require.True(t, errs.IsInvalid(err), "not classified invalid: %v", err)
		})
	}

	loaded, err := load(security.ServerMTLSConfig{ClientCertOptional: true})
	require.NoError(t, err)
	require.Equal(t, tls.VerifyClientCertIfGiven, loaded.ClientAuth)
}
