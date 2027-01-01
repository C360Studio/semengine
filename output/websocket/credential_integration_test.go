//go:build integration

package websocket

import (
	"net/http"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
)

// bearer is the request header of a client presenting token.
func bearer(token string) http.Header { return http.Header{"Authorization": {"Bearer " + token}} }

// requireToken registers the output with a check for the bearer token "right".
func requireToken(registry *component.Registry) error {
	return RegisterWithCredentialCheck(registry, func(r *http.Request) bool {
		return r.Header.Get("Authorization") == "Bearer right"
	})
}

// startChecked starts an output that requires the token "right" on input.
func startChecked(t *testing.T, client *natsclient.Client, input component.PortDefinition) instance {
	t.Helper()
	port := freePort(t)
	raw := withPorts(t, []component.PortDefinition{input}, []component.PortDefinition{server(port)})
	return started(t, newRegistered(t, requireToken, port, raw, component.Dependencies{
		NATSClient: client, MetricsRegistry: metric.NewMetricsRegistry(),
	}))
}

// requireStatus fails unless a WebSocket dial of o with header is answered with status.
func requireStatus(t *testing.T, o instance, header http.Header, status int) {
	t.Helper()
	conn, resp, err := websocket.DefaultDialer.DialContext(t.Context(), o.url(), header)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("dial with %v upgraded; want %d", header, status)
	}
	if resp == nil || resp.StatusCode != status {
		t.Fatalf("dial with %v: %v, response %v; want %d", header, err, resp, status)
	}
}

// TestCredentialCheckGuardsUpgrade: on either kind of input, a client the product's check accepts
// is upgraded and receives frames; one with another token, or with none, gets 403
// (output-websocket spec, "A product can require a credential on each upgrade").
func TestCredentialCheckGuardsUpgrade(t *testing.T) {
	refusesOthers := func(t *testing.T, o instance) {
		t.Helper()
		requireStatus(t, o, bearer("wrong"), http.StatusForbidden)
		requireStatus(t, o, nil, http.StatusForbidden)
	}
	t.Run("subject", func(t *testing.T) {
		client := fixtureClient(t)
		o := startChecked(t, client, component.PortDefinition{Name: "frames", Config: component.NATSPort{Subject: "ws.checked"}})
		refusesOthers(t, o)
		ws := dial(t, o.url(), bearer("right"), true)
		awaitClients(t, o.c, 1)
		publish(t, client, "ws.checked", []byte(`{"n":1}`))
		if got := decodeData(t, ws.next(t)); string(got.Payload) != `{"n":1}` {
			t.Fatalf("payload %s; want the published message", got.Payload)
		}
	})
	t.Run("applied state", func(t *testing.T) {
		client := fixtureClient(t)
		kv := entityStates(t, client)
		put(t, kv, entityID(1), storedEntity(entityID(1), "one"))
		o := startChecked(t, client, entityWatch())
		awaitHealthy(t, o)
		refusesOthers(t, o)
		snapshot, _ := readSnapshot(t, dial(t, o.url(), bearer("right"), true))
		if len(snapshot) != 1 || snapshot[0].Key != entityID(1) {
			t.Fatalf("snapshot %+v; want the put of %s", snapshot, entityID(1))
		}
	})
}

// TestCredentialCheckComesBeforeReadiness: while ENTITY_STATES does not exist, a request that fails
// the check gets 403 with nothing about readiness, and one that passes it gets the 503
// (output-websocket spec, "No stream before the view is caught up").
func TestCredentialCheckComesBeforeReadiness(t *testing.T) {
	o := startChecked(t, fixtureClient(t), entityWatch())
	requireStatus(t, o, nil, http.StatusForbidden)
	requireStatus(t, o, bearer("right"), http.StatusServiceUnavailable)
}
