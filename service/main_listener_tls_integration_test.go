//go:build integration

package service

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/security"
	"github.com/c360studio/semengine/types"
)

// streamingManager starts a manager over the shared broker whose main listener applies block and
// whose message logger, built through ConfigureFromServices, serves the KV watch stream. The test
// stops it; the cleanup's StopAll then returns nil at once.
func streamingManager(t *testing.T, deps *Dependencies, block security.ServerTLSConfig) *Manager {
	t.Helper()
	deps.ComponentRegistry, deps.PayloadRegistry = component.NewRegistry(), payloadregistry.New()
	configManager, err := config.NewConfigManager(&config.Config{
		Version: "1.0.0", Platform: config.PlatformConfig{Org: "o", ID: "s", Type: "test"},
	}, deps.NATSClient, deps.Logger)
	require.NoError(t, err)
	deps.Manager = configManager
	manager := configureTLSManager(t, withBootTLS(deps, block),
		map[string]Constructor{"message-logger": NewMessageLoggerService},
		types.ServiceConfigs{"message-logger": {Enabled: true, Config: json.RawMessage(watchLoggerConfig)}})
	startTestManager(t, manager)
	return manager
}

// TestMainListenerStreamsOverTLS: over TLS with a client certificate required, the message logger's
// KV watch delivers a change while the response is still open, StopAll ends the open stream and
// returns nil, and the client reads a clean end of the response, not a cut connection.
//
// spec: operator-surface / The main listener applies the server TLS block
func TestMainListenerStreamsOverTLS(t *testing.T) {
	ca := newTLSTestCA(t)
	deps := createTestServiceDependencies()
	deps.NATSClient = fixtureClient(t)
	const bucket = "WATCH_TLS"
	kv, err := deps.NATSClient.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: bucket})
	require.NoError(t, err)
	manager := streamingManager(t, deps, ca.mtlsBlock())

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		watchURL("https://"+mainListenerAddr(t, manager), bucket, ""), nil)
	require.NoError(t, err)
	transport := &http.Transport{TLSClientConfig: ca.client(t, "api")}
	t.Cleanup(transport.CloseIdleConnections)
	response, err := (&http.Client{Transport: transport}).Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	require.Equal(t, http.StatusOK, response.StatusCode)
	stream := bufio.NewReader(response.Body)
	requireConnected(t, stream, bucket)
	_, synced := nextWatchEvent(t, stream)
	require.Equal(t, "initial_sync_complete", synced.Operation)

	// The stream is open and idle, so this event can only arrive by a flush of its own.
	revision, err := kv.Put(t.Context(), "k", []byte(`{"n":1}`))
	require.NoError(t, err)
	_, change := nextWatchEvent(t, stream)
	require.Equal(t, watchEvent{Bucket: bucket, Key: "k", Operation: "put", Value: json.RawMessage(`{"n":1}`), Revision: revision}, change)

	addr := mainListenerAddr(t, manager)
	require.NoError(t, manager.StopAll(t.Context()))
	rest, err := io.ReadAll(stream)
	require.NoError(t, err, "the stream was cut, not ended")
	require.Empty(t, string(rest))
	requireListenerReleased(t, addr)
}

// TestStopAllCutsAStreamItsClientStoppedReading: a client opens the watch stream and reads nothing,
// and the stream's event queue is full. A StopAll whose context has ended returns the context's
// error, and the next one returns nil with the listener released. The write timeout is an hour, so
// it cannot be what ends the stream. The case without TLS is the behaviour TLS must keep.
//
// The bucket holds 160 values of 256 KiB. The logger's drop Warn says the queue is full. It comes
// from the goroutine that fills the queue, so it does not say whether the handler is then blocked in
// a write or between two writes, where the logger's stop signal also ends it.
//
// spec: operator-surface / The main listener applies the server TLS block
func TestStopAllCutsAStreamItsClientStoppedReading(t *testing.T) {
	ca := newTLSTestCA(t)
	for _, tt := range []struct {
		name  string
		block security.ServerTLSConfig
	}{{"no TLS", security.ServerTLSConfig{}}, {"TLS", ca.mtlsBlock()}} {
		t.Run(tt.name, func(t *testing.T) {
			handler := newHoldingHandler(t, "")
			deps := createTestServiceDependencies()
			deps.Logger = slog.New(handler)
			deps.NATSClient = fixtureClient(t)
			const bucket = "WATCH_UNREAD"
			kv, err := deps.NATSClient.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: bucket})
			require.NoError(t, err)
			value := append(append([]byte{'"'}, bytes.Repeat([]byte("x"), 256<<10)...), '"')
			for i := range 160 {
				_, err := kv.Put(t.Context(), fmt.Sprintf("k%03d", i), value)
				require.NoError(t, err)
			}
			manager := streamingManager(t, deps, tt.block)

			addr := mainListenerAddr(t, manager)
			var conn net.Conn
			conn, err = (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
			require.NoError(t, err)
			defer func() { _ = conn.Close() }()
			client := conn
			if tt.block.Enabled {
				config := ca.client(t, "api")
				config.ServerName = "127.0.0.1"
				secure := tls.Client(conn, config)
				require.NoError(t, secure.HandshakeContext(t.Context()))
				client = secure
			}
			_, err = fmt.Fprintf(client, "GET %s HTTP/1.1\r\nHost: %s\r\n\r\n", watchURL("", bucket, ""), addr)
			require.NoError(t, err)
			<-handler.arrived(watchDropWarn)

			ended, cancel := context.WithCancel(t.Context())
			cancel()
			require.ErrorIs(t, manager.StopAll(ended), context.Canceled)
			require.NoError(t, manager.StopAll(t.Context()))
			requireListenerReleased(t, addr)
		})
	}
}
