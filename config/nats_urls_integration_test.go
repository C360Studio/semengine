//go:build integration

package config

import (
	"bytes"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/natsclient"
)

// startOnce runs one boot of cfg over tc's server, Start to Stop, and returns the stopped Manager
// and its log. Stop joins the watches, which share the log.
func startOnce(t *testing.T, tc *natsclient.Client, cfg *Config) (*Manager, string) {
	t.Helper()
	ctx := testContext(t)
	log := &bytes.Buffer{}
	var manager *Manager
	manager, err := NewConfigManager(cfg, tc, lockCheckingLogger(log, func() *Manager { return manager }))
	require.NoError(t, err)
	require.NoError(t, manager.Start(ctx))
	require.NoError(t, manager.Stop(ctx))
	return manager, log.String()
}

// natsURLConfig is a file at version whose only server URL is server.
func natsURLConfig(version, server string) *Config {
	cfg := arbitrationConfig(version, []string{"s1"}, []string{"c1"})
	cfg.NATS = NATSConfig{URLs: []string{server}, JetStream: JetStreamConfig{Enabled: true, MaxMemory: 7}}
	return cfg
}

// TestPushStoresNoServerURL: neither the first boot's push nor a newer file's writes any part of the
// file's server URL, which can hold a credential. The section's other settings are written.
//
// spec: config-manager / Server URLs are neither stored nor read back
func TestPushStoresNoServerURL(t *testing.T) {
	tc := fixtureClient(t)
	for _, version := range []string{"1.0.0", "1.0.1"} {
		manager, _ := startOnce(t, tc, natsURLConfig(version, "nats://file-user:file-password@file-host.invalid:14222"))
		entries := bucketEntries(t, testContext(t), tc, manager.bucketName)
		require.Equal(t, `"`+version+`"`, entries["version"], "the push did not run")
		require.JSONEq(t, `{"jetstream":{"enabled":true,"max_memory":7}}`, entries["nats"])
		for key, value := range entries {
			for _, part := range []string{"file-user", "file-password", "file-host"} {
				require.NotContains(t, value, part, "key %s", key)
			}
		}
	}
}

// TestStartFromStoredSettingsStillConnects: after a boot that selected the bucket, a client that
// dials the URLs GetConfig returns is admitted by a server that requires the file's credential: over
// what the first boot stored, and over a value stored earlier with a credential since replaced.
//
// spec: config-manager / Server URLs are neither stored nor read back
func TestStartFromStoredSettingsStillConnects(t *testing.T) {
	for _, tc := range []struct{ name, stored string }{
		{name: "as the first boot stored it"},
		{name: "a replaced credential", stored: "nats://replaced@"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := fixtureClient(t)
			server, err := url.Parse(client.URLs())
			require.NoError(t, err)
			require.NotNil(t, server.User, "the server requires no credential")
			first, _ := startOnce(t, client, natsURLConfig("1.0.0", client.URLs()))
			if tc.stored != "" {
				putConfigValue(t, testContext(t), first, "nats", map[string]any{"urls": []string{tc.stored + server.Host}})
			}

			// The bucket wins at an equal version: the file's changed setting is not in effect.
			file := natsURLConfig("1.0.0", client.URLs())
			file.Components = nil
			next, _ := startOnce(t, client, file)
			effective := next.GetConfig().Get()
			require.Contains(t, effective.Components, "c1", "the bucket was not selected")
			dialled := natsfixture.Open(t, strings.Join(effective.NATS.URLs, ","), openClient)
			require.True(t, dialled.IsHealthy())
		})
	}
}

// TestStoredServerURLsAreIgnored: a bucket that already holds URLs changes none of the file's, and a
// warning names the key without printing them. Once a newer file has overwritten the key the warning
// ends, although the key's history still holds them.
//
// spec: config-manager / Server URLs are neither stored nor read back
func TestStoredServerURLsAreIgnored(t *testing.T) {
	const fileURL = "nats://file-host.invalid:14222"
	tc := fixtureClient(t)
	ctx := testContext(t)
	seed, _ := startOnce(t, tc, natsURLConfig("1.0.0", fileURL))
	putConfigValue(t, ctx, seed, "nats", map[string]any{
		"urls":      []string{"nats://user:hidden@other.invalid:14222"},
		"jetstream": map[string]any{"max_memory": 9},
	})

	manager, log := startOnce(t, tc, natsURLConfig("1.0.0", fileURL))
	effective := manager.GetConfig().Get().NATS
	require.Equal(t, []string{fileURL}, effective.URLs)
	require.Equal(t, int64(9), effective.JetStream.MaxMemory)
	assertStoredURLsWarning(t, log, manager.bucketName, true)

	startOnce(t, tc, natsURLConfig("1.0.1", fileURL))
	_, log = startOnce(t, tc, natsURLConfig("1.0.1", fileURL))
	assertStoredURLsWarning(t, log, manager.bucketName, false)

	history, err := directBucket(t, ctx, manager).History(ctx, "nats")
	require.NoError(t, err)
	var kept bool
	for _, entry := range history {
		kept = kept || strings.Contains(string(entry.Value()), "hidden")
	}
	require.True(t, kept, "the older revision is gone, so this test no longer shows what the warning misses")
}
