//go:build integration

package maxdelivery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
)

const (
	adminUser       = "test-admin"
	adminPassword   = "test-admin-password"
	runtimeUser     = "semengine-runtime"
	runtimePassword = "semengine-runtime-password"
)

// observerPublishPermissions is every subject a NATS user publishes to when it provisions the
// framework streams and runs the observer; with a subscription to its reply inbox it needs nothing
// else. The package README lists the same set.
var observerPublishPermissions = []string{
	"$JS.API.STREAM.INFO.*",
	"$JS.API.STREAM.CREATE.*",
	"$JS.API.STREAM.UPDATE.*",
	"$JS.API.CONSUMER.INFO.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer",
	"$JS.API.CONSUMER.CREATE.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer.>",
	"$JS.API.CONSUMER.MSG.NEXT.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer",
	"$JS.ACK.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer.>",
}

// consumerCreatePrefix is the subject the observer's start publishes to when it creates or binds
// its durable, before the filter subject the server appends.
const consumerCreatePrefix = "$JS.API.CONSUMER.CREATE.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer"

// refusalBound bounds the one call each refusal case expects to fail. A refused publish or
// subscribe reaches the client only as an asynchronous error, so the request would otherwise wait
// for the client's own request timeout; the bound is the failure under test, not a wait for work
// that must finish.
const refusalBound = 750 * time.Millisecond

func TestRestrictiveAuthorizationRuntimeContract(t *testing.T) {
	t.Run("sufficient provisioning and binding permissions succeed without advisory subscription", func(t *testing.T) {
		srv := runAuthorizedServer(t, observerPublishPermissions, []string{"_INBOX.>"})
		runtimeLogger, _ := newRecordingLogger()
		runtimeClient := openAuthorized(t, srv, runtimeUser, runtimePassword, runtimeLogger)
		manager := config.NewStreamsManager(runtimeClient, discardLogger())
		require.NoError(t, manager.EnsureStreams(t.Context(), &config.Config{}))

		admin := openAuthorized(t, srv, adminUser, adminPassword, discardLogger())
		adminJS, err := admin.JetStream()
		require.NoError(t, err)
		capture, err := adminJS.Stream(t.Context(), captureStream)
		require.NoError(t, err)
		captureInfo, err := capture.Info(t.Context())
		require.NoError(t, err)
		drifted := captureInfo.Config
		drifted.MaxAge = time.Hour
		_, err = adminJS.UpdateStream(t.Context(), drifted)
		require.NoError(t, err)
		require.NoError(t, manager.EnsureStreams(t.Context(), &config.Config{}),
			"the permissions must allow the stream update that puts a drifted declaration back")
		captureInfo, err = capture.Info(t.Context())
		require.NoError(t, err)
		require.Equal(t, 7*24*time.Hour, captureInfo.Config.MaxAge)

		registry := metric.NewMetricsRegistry()
		logger, logs := newRecordingLogger()
		startObserver(t, runtimeClient, registry, logger)

		sequence := parkOne(t, admin, "AUTH_PROOF", "auth-proof")
		notice := awaitNoticeStored(t, admin, "AUTH_PROOF", "auth-proof")
		assert.Equal(t, sequence, notice.StreamSequence)
		// The notice awaited above is stored, so the acknowledgement floor awaited here reaches it.
		awaitAllHandled(t, admin)
		// The acknowledgement awaited above follows the count and the log record, and nothing is
		// pending or awaiting acknowledgement, so no other delivery of the notice is in flight.
		got, ok := counterValue(t, registry, exhaustionsName, occurrenceLabels("AUTH_PROOF", "auth-proof"))
		assert.True(t, ok, "no occurrence series for AUTH_PROOF/auth-proof")
		assert.Equal(t, 1.0, got)
		assert.Len(t, logs.withAttr("stream", "AUTH_PROOF"), 1)
	})

	for _, test := range []struct {
		name      string
		publish   []string
		subscribe []string
	}{
		{
			name:      "missing JetStream API publish",
			publish:   []string{"$JS.ACK.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer.>"},
			subscribe: []string{"_INBOX.>"},
		},
		{name: "missing reply inbox subscribe", publish: observerPublishPermissions},
	} {
		t.Run(test.name+" fails stream provisioning", func(t *testing.T) {
			srv := runAuthorizedServer(t, test.publish, test.subscribe)
			client := openAuthorized(t, srv, runtimeUser, runtimePassword, discardLogger())
			// Own deadline: the behaviour under test is the refusal, which reaches the client only as a missing reply.
			ctx, cancel := context.WithTimeout(t.Context(), refusalBound)
			defer cancel()
			err := config.NewStreamsManager(client, discardLogger()).EnsureStreams(ctx, &config.Config{})
			require.Error(t, err)
		})
	}

	t.Run("missing consumer create permission fails observer start", func(t *testing.T) {
		withoutConsumerCreate := []string{
			"$JS.API.STREAM.INFO.*",
			"$JS.API.CONSUMER.INFO.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer",
			"$JS.API.CONSUMER.MSG.NEXT.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer",
			"$JS.ACK.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer.>",
		}
		srv := runAuthorizedServer(t, withoutConsumerCreate, []string{"_INBOX.>"})
		admin := openAuthorized(t, srv, adminUser, adminPassword, discardLogger())
		require.NoError(t, config.NewStreamsManager(admin, discardLogger()).EnsureStreams(t.Context(), &config.Config{}))
		clientLogger, clientLogs := newRecordingLogger()
		runtimeClient := openAuthorized(t, srv, runtimeUser, runtimePassword, clientLogger)
		observerLogger, _ := newRecordingLogger()
		observer, err := New(runtimeClient, metric.NewMetricsRegistry(), observerLogger)
		require.NoError(t, err)

		// Start runs under the test's own context, which has no deadline: the refusal reaches the
		// client only as an asynchronous error, so Start fails when the client's request times out.
		err = observer.Start(t.Context())
		require.Error(t, err)
		assert.ErrorIs(t, err, context.DeadlineExceeded)
		require.NoError(t, observer.Stop(t.Context()), "a refused start holds nothing to stop")

		// The client writes its error-level line when the server's refusal arrives, which nothing
		// orders before Start's return.
		refusal, err := probe.Await(t.Context(), func(context.Context) (logRecord, error) {
			for _, r := range clientLogs.withMessage("NATS error") {
				if v, ok := r.attrs["error"]; ok {
					if e, isErr := v.Any().(error); isErr && errors.Is(e, nats.ErrPermissionViolation) {
						return r, nil
					}
				}
			}
			return logRecord{}, errors.New("no permissions violation logged yet")
		}, func(logRecord) bool { return true })
		require.NoError(t, err)
		assert.Equal(t, slog.LevelError, refusal.level)
		assert.Contains(t, refusal.attrs["error"].String(), consumerCreatePrefix,
			"the logged refusal must name the consumer-create subject")
	})

	t.Run("missing stream update permission fails drift reconciliation", func(t *testing.T) {
		withoutUpdate := []string{
			"$JS.API.STREAM.INFO.*", "$JS.API.STREAM.CREATE.*",
			"$JS.API.CONSUMER.INFO.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer",
			"$JS.API.CONSUMER.CREATE.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer.>",
			"$JS.API.CONSUMER.MSG.NEXT.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer",
			"$JS.ACK.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer.>",
		}
		srv := runAuthorizedServer(t, withoutUpdate, []string{"_INBOX.>"})
		admin := openAuthorized(t, srv, adminUser, adminPassword, discardLogger())
		require.NoError(t, config.NewStreamsManager(admin, discardLogger()).EnsureStreams(t.Context(), &config.Config{}))
		js, err := admin.JetStream()
		require.NoError(t, err)
		capture, err := js.Stream(t.Context(), captureStream)
		require.NoError(t, err)
		info, err := capture.Info(t.Context())
		require.NoError(t, err)
		drifted := info.Config
		drifted.MaxAge = time.Hour
		_, err = js.UpdateStream(t.Context(), drifted)
		require.NoError(t, err)

		runtimeClient := openAuthorized(t, srv, runtimeUser, runtimePassword, discardLogger())
		// Own deadline: the behaviour under test is the refusal, which reaches the client only as a missing reply.
		ctx, cancel := context.WithTimeout(t.Context(), refusalBound)
		defer cancel()
		err = config.NewStreamsManager(runtimeClient, discardLogger()).EnsureStreams(ctx, &config.Config{})
		require.Error(t, err)
	})
}

func TestThreeNodeClusterReplicasOneRetainsAndHandlesOccurrenceOnce(t *testing.T) {
	servers := runThreeNodeCluster(t)
	clients := make([]*natsclient.Client, 0, len(servers))
	for _, srv := range servers {
		clients = append(clients, natsfixture.Open(t, srv.ClientURL(), openClient))
	}

	ensureStreams(t, clients[0])
	// The test's subject is delivery: one clustered notice handled once across the nodes. So every
	// node sees the capture stream before an observer starts, and how fast the stream's assignment
	// reaches a node stays out of the result.
	for i, client := range clients {
		js, err := client.JetStream()
		require.NoError(t, err)
		_, err = probe.Await(t.Context(), func(ctx context.Context) (int, error) {
			s, err := js.Stream(ctx, captureStream)
			if err != nil {
				return 0, err
			}
			info, err := s.Info(ctx)
			if err != nil {
				return 0, err
			}
			return info.Config.Replicas, nil
		}, func(int) bool { return true })
		require.NoError(t, err, "node %d never saw %s", i+1, captureStream)
	}
	js, err := clients[0].JetStream()
	require.NoError(t, err)
	capture, err := js.Stream(t.Context(), captureStream)
	require.NoError(t, err)
	info, err := capture.Info(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, info.Config.Replicas, "the fixed declaration keeps one replica")

	registry := metric.NewMetricsRegistry()
	secondLogger, secondLogs := newRecordingLogger()
	thirdLogger, thirdLogs := newRecordingLogger()
	startObserver(t, clients[1], registry, secondLogger)
	startObserver(t, clients[2], registry, thirdLogger)

	sequence := parkOne(t, clients[0], "CLUSTER_PROOF", "cluster-proof")
	notice := awaitNoticeStored(t, clients[0], "CLUSTER_PROOF", "cluster-proof")
	assert.Equal(t, sequence, notice.StreamSequence)
	awaitAllHandled(t, clients[0])
	// The acknowledgement awaited above follows the count and the log record, and nothing is
	// pending or awaiting acknowledgement, so no other delivery of the notice is in flight.
	assert.Equal(t, 1.0, counterSum(t, registry, exhaustionsName))
	handled := len(secondLogs.withAttr("stream", "CLUSTER_PROOF")) + len(thirdLogs.withAttr("stream", "CLUSTER_PROOF"))
	assert.Equal(t, 1, handled, "one of the two observers handles the notice, once")
	info, err = capture.Info(t.Context())
	require.NoError(t, err)
	assert.Equal(t, uint64(1), info.State.Msgs, "the one-replica stream keeps the server's notice once")
}

// runAuthorizedServer starts an embedded JetStream server with two users: an administrator allowed
// everything, and the runtime user allowed to publish only to publish and to subscribe only to
// subscribe. An empty subscribe list denies every subscription.
func runAuthorizedServer(t *testing.T, publish, subscribe []string) *natsserver.Server {
	t.Helper()
	runtimePermissions := &natsserver.Permissions{
		Publish:   &natsserver.SubjectPermission{Allow: publish},
		Subscribe: &natsserver.SubjectPermission{Allow: subscribe},
	}
	if len(subscribe) == 0 {
		// In NATS permissions an empty allow list allows everything, so a missing class is
		// modelled by an explicit deny.
		runtimePermissions.Subscribe = &natsserver.SubjectPermission{Deny: []string{">"}}
	}
	// Own server: sets per-user publish and subscribe permissions, which natsfixture cannot.
	srv, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true, JetStream: true, StoreDir: t.TempDir(),
		Users: []*natsserver.User{
			{Username: adminUser, Password: adminPassword},
			{Username: runtimeUser, Password: runtimePassword, Permissions: runtimePermissions},
		},
	})
	require.NoError(t, err)
	startEmbedded(t, srv)
	return srv
}

// startEmbedded starts srv and shuts it down when the test ends. Start returns once the client
// listener is open.
func startEmbedded(t *testing.T, srv *natsserver.Server) {
	t.Helper()
	srv.Start()
	t.Cleanup(func() {
		srv.Shutdown()
		srv.WaitForShutdown()
	})
	require.NotNil(t, srv.Addr(), "embedded server %s has no client listener", srv.Name())
}

// openAuthorized connects a client to srv as user, logging to logger, and closes it when the test
// ends.
func openAuthorized(t *testing.T, srv *natsserver.Server, user, password string, logger *slog.Logger) *natsclient.Client {
	t.Helper()
	return natsfixture.Open(t, srv.ClientURL(), func(ctx context.Context, url string) (*natsclient.Client, func(context.Context) error, error) {
		client, err := natsclient.NewClient(url,
			natsclient.WithCredentials(user, password),
			natsclient.WithLogger(logger),
			natsclient.WithMaxReconnects(0),
		)
		if err != nil {
			return nil, nil, err
		}
		if err := client.Connect(ctx); err != nil {
			return nil, nil, errors.Join(err, client.Close(ctx))
		}
		return client, client.Close, nil
	})
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// clusterName names the test cluster's routes.
const clusterName = "MAX_DELIVERY_PROOF"

// runThreeNodeCluster starts three embedded JetStream servers routed into one cluster and returns
// them once the cluster has converged: every node routes to the other two, every node's view of
// the JetStream metadata is current, and one leader counts the other two as JetStream peers.
//
// Every listener binds port 0, so no port is picked, released and bound again, and no other
// process can take one in between. The pinned nats-server starts JetStream in a cluster only with a
// configured route (enableJetStreamClustering), and a route can name another node's port only once
// that node is listening. So the seed starts without JetStream; the second and third start with
// JetStream and a route to the seed; then the seed is reloaded with a route to the second node and
// JetStream on, which the check after the reload confirms.
func runThreeNodeCluster(t *testing.T) []*natsserver.Server {
	t.Helper()
	seedOptions := clusterNodeOptions(t, 1, false, nil)
	seed := startClusterNode(t, seedOptions)
	second := startClusterNode(t, clusterNodeOptions(t, 2, true, []*url.URL{routeURL(t, seed)}))
	third := startClusterNode(t, clusterNodeOptions(t, 3, true, []*url.URL{routeURL(t, seed)}))

	reloaded := *seedOptions
	reloaded.JetStream = true
	reloaded.Routes = []*url.URL{routeURL(t, second)}
	require.NoError(t, seed.ReloadOptions(&reloaded))
	require.True(t, seed.JetStreamEnabled(), "JetStream did not start on the seed after the reload")

	servers := []*natsserver.Server{seed, second, third}
	_, err := probe.Await(t.Context(), func(context.Context) ([]nodeState, error) {
		states := make([]nodeState, 0, len(servers))
		for _, srv := range servers {
			routed, err := routedServers(srv)
			if err != nil {
				return nil, err
			}
			states = append(states, nodeState{
				Name:    srv.Name(),
				Routed:  routed,
				Current: srv.JetStreamIsCurrent(),
				Leader:  srv.JetStreamIsLeader(),
				Peers:   remotePeers(srv),
			})
		}
		return states, nil
	}, converged)
	require.NoError(t, err, "the three-node JetStream cluster did not converge")
	return servers
}

// nodeState is what runThreeNodeCluster reads from one node to decide convergence.
type nodeState struct {
	Name    string
	Routed  int
	Current bool
	Leader  bool
	Peers   int
}

// remotePeers counts the servers other than srv in srv's JetStreamClusterPeers, the metadata group
// members it has received stats from and could place a stream on. The count leaves srv out because
// the leader may or may not list itself: at the pinned nats-server a server lists itself only when
// it starts with JetStream, so the seed, which turns JetStream on by reload, never does.
func remotePeers(srv *natsserver.Server) int {
	remotes := 0
	for _, name := range srv.JetStreamClusterPeers() {
		if name != srv.Name() {
			remotes++
		}
	}
	return remotes
}

// routedServers counts the other servers srv has a route to. A server can hold several route
// connections to one peer (eight to two peers were seen at the pinned nats-server; the number is
// not promised), so the count is of distinct remote servers, not of connections.
func routedServers(srv *natsserver.Server) (int, error) {
	routez, err := srv.Routez(&natsserver.RoutezOptions{})
	if err != nil {
		return 0, err
	}
	remotes := map[string]struct{}{}
	for _, r := range routez.Routes {
		remotes[r.RemoteID] = struct{}{}
	}
	return len(remotes), nil
}

func converged(states []nodeState) bool {
	leaders := 0
	for _, s := range states {
		if s.Routed != 2 || !s.Current {
			return false
		}
		if s.Leader {
			leaders++
			if s.Peers != 2 {
				return false
			}
		}
	}
	return leaders == 1
}

// clusterNodeOptions is node n's configuration: client and route listeners on port 0 of the
// loopback address, its own store, and routes to the given nodes.
func clusterNodeOptions(t *testing.T, n int, jetStream bool, routes []*url.URL) *natsserver.Options {
	t.Helper()
	return &natsserver.Options{
		ServerName: fmt.Sprintf("S%d", n),
		Host:       "127.0.0.1", Port: -1, NoLog: true, NoSigs: true,
		JetStream: jetStream, StoreDir: t.TempDir(),
		Cluster: natsserver.ClusterOpts{Name: clusterName, Host: "127.0.0.1", Port: -1},
		Routes:  routes,
	}
}

// startClusterNode starts one node and waits until its route listener is open, which Start does
// not wait for.
func startClusterNode(t *testing.T, opts *natsserver.Options) *natsserver.Server {
	t.Helper()
	// Own server: a three-node cluster with routes between its nodes, which natsfixture cannot run.
	srv, err := natsserver.NewServer(opts)
	require.NoError(t, err)
	startEmbedded(t, srv)
	_, err = probe.Await(t.Context(), func(context.Context) (string, error) {
		if addr := srv.ClusterAddr(); addr != nil {
			return addr.String(), nil
		}
		return "", errors.New("route listener not open yet")
	}, func(string) bool { return true })
	require.NoError(t, err, "node %s never opened its route listener", srv.Name())
	return srv
}

// routeURL is the route address of a started node.
func routeURL(t *testing.T, srv *natsserver.Server) *url.URL {
	t.Helper()
	u, err := url.Parse("nats-route://" + srv.ClusterAddr().String())
	require.NoError(t, err)
	return u
}

// withMessage returns the records kept so far whose message is message.
func (h *recordingHandler) withMessage(message string) []logRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []logRecord
	for _, r := range *h.records {
		if r.message == message {
			out = append(out, r)
		}
	}
	return out
}
