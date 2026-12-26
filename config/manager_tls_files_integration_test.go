//go:build integration

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStartRefusesAServerTLSBlockValidateRefuses: Start validates the whole configuration, so an
// enabled server TLS block naming a certificate or key file that is absent, or a min_version it does
// not know, fails there, naming the field, before a program builds any service.
//
// spec: operator-surface / A server TLS block that cannot be applied fails the start
func TestStartRefusesAServerTLSBlockValidateRefuses(t *testing.T) {
	present := filepath.Join(t.TempDir(), "present.pem")
	require.NoError(t, os.WriteFile(present, nil, 0o600))
	absent := present + ".absent"
	for _, tt := range []struct{ name, cert, key, version, want string }{
		{"certificate absent", absent, present, "", "tls.server.cert_file"},
		{"key absent", present, absent, "", "tls.server.key_file"},
		{"unknown version", present, present, "1.4", "tls.server.min_version"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := identityTestConfig("acme", "tls")
			cfg.Security.TLS.Server.Enabled = true
			cfg.Security.TLS.Server.CertFile, cfg.Security.TLS.Server.KeyFile = tt.cert, tt.key
			cfg.Security.TLS.Server.MinVersion = tt.version
			manager, err := NewConfigManager(cfg, fixtureClient(t), nil)
			require.NoError(t, err)
			err = manager.Start(testContext(t))
			if err == nil {
				defer stopManager(t, manager)
			}
			require.ErrorContains(t, err, tt.want)
		})
	}
}
