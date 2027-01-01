//go:build integration

package config

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// A first boot from a file that sets how to log in stores nothing of it.
func TestNATSOptionsStayOutOfTheBucket(t *testing.T) {
	cfg, options, err := NewLoader().LoadFromBytesWithNATSOptions([]byte(`{"version":"1.0.0",
		"platform":{"org":"acme","id":"p1"},
		"nats":{"token_file":"/zq/token","tls":{"ca_files":["/zq/ca.pem"]}}}`))
	require.NoError(t, err)
	require.Len(t, options, 2)

	tc := fixtureClient(t)
	manager, _ := startOnce(t, tc, cfg)
	entries := bucketEntries(t, testContext(t), tc, manager.bucketName)
	require.Equal(t, `"1.0.0"`, entries["version"], "the push did not run")
	effective, err := json.Marshal(manager.GetConfig().Get())
	require.NoError(t, err)
	entries["GetConfig"] = string(effective)
	for key, value := range entries {
		for _, part := range []string{"token_file", "/zq/"} {
			require.NotContains(t, value, part, "key %s", key)
		}
	}
}

// Each is refused at Start when stored and from the watch when written later.
func TestStoredNATSOptionsAreRefused(t *testing.T) {
	for key, value := range map[string]string{
		"credentials_file": `"/c"`, "nkey_seed_file": `"/n"`, "token_file": `"/t"`, "tls": `{}`,
	} {
		t.Run(key, func(t *testing.T) {
			stored := `{"jetstream":{"max_memory":99},"` + key + `":` + value + `}`
			_, err := startWithStoredNATS(t, "1.0.0", stored)
			require.ErrorContains(t, err, "nats."+key)

			manager, log := newNATSUpdateManager(t)
			manager.handleUpdate("nats", []byte(stored), 1)
			require.Contains(t, log.String(), "nats."+key)
			require.Equal(t, priorNATS(), manager.GetConfig().Get().NATS)
		})
	}
}
