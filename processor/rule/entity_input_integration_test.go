//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/internal/harness/lifecycletest"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// entityStatesStream is the stream that backs ENTITY_STATES.
const entityStatesStream = natsclient.KVStreamPrefix + graph.BucketEntityStates

// quickStartup is the entity keys of a pack whose wait for ENTITY_STATES gives up after two
// looks 50 ms apart, so a test of the absent bucket does not wait the default 15 s.
var quickStartup = map[string]any{"startup_attempts": 2, "startup_interval_ms": 50}

// createEntityStates creates ENTITY_STATES as its owner, graph-ingest, would; the processor only
// reads it.
func createEntityStates(t *testing.T, client *natsclient.Client) {
	t.Helper()
	_, err := kvcatalog.EnsureCatalogBucket(t.Context(), client, graph.BucketEntityStates)
	require.NoError(t, err)
}

// awaitStreamConsumers waits until stream has want consumers. A follower's watch is an ordered
// consumer on ENTITY_STATES' stream, which the server holds while the watch runs. While the count
// is not want, each change in the count or the stream's consumers goes to stderr: when go test
// -timeout ends a wait that never finishes, the test's own log is lost, and go test prints a
// package's stderr only when the package fails.
func awaitStreamConsumers(t *testing.T, client *natsclient.Client, stream string, want int) {
	t.Helper()
	var reported string
	_, err := probe.Await(t.Context(), func(ctx context.Context) (int, error) {
		info := streamInfo(t, client, stream)
		if info == nil {
			return -1, nil
		}
		if info.State.Consumers != want {
			seen := fmt.Sprintf("stream %s has %d consumers, waiting for %d: %s",
				stream, info.State.Consumers, want, describeConsumers(ctx, client, stream))
			if seen != reported {
				reported = seen
				fmt.Fprintf(os.Stderr, "%s: %s\n", t.Name(), seen)
			}
		}
		return info.State.Consumers, nil
	}, func(n int) bool { return n == want })
	require.NoError(t, err, "stream %s never had %d consumers", stream, want)
}

// describeConsumers names each consumer of stream with what tells who left it: when it was created,
// where it delivers, and whether the server sees a subscriber there.
func describeConsumers(ctx context.Context, client *natsclient.Client, stream string) string {
	js, err := client.JetStream()
	if err != nil {
		return err.Error()
	}
	s, err := js.Stream(ctx, stream)
	if err != nil {
		return err.Error()
	}
	var out []string
	lister := s.ListConsumers(ctx)
	for info := range lister.Info() {
		out = append(out, fmt.Sprintf("%s (created %s, deliver %q, push_bound %t)", info.Name,
			info.Created.Format(time.RFC3339Nano), info.Config.DeliverSubject, info.PushBound))
	}
	if err := lister.Err(); err != nil {
		out = append(out, err.Error())
	}
	if len(out) == 0 {
		return "none listed"
	}
	return strings.Join(out, "; ")
}

// awaitBootstrap reads the envelopes written to GRAPH_STATUS under key until one reports the
// initial build complete, and returns it. Each envelope is a write the test receives, so the
// wait is on the producer's own publish.
func awaitBootstrap(t *testing.T, client *natsclient.Client, key string) graph.IndexStatusResponse {
	t.Helper()
	reader, err := kvcatalog.OpenCatalogReader(t.Context(), client, graph.BucketGraphStatus)
	require.NoError(t, err)
	watch, err := reader.Watch(t.Context(), key)
	require.NoError(t, err)
	defer func() { _ = watch.Stop() }()
	for entry := range watch.Updates() {
		if entry == nil {
			continue
		}
		var status graph.IndexStatusResponse
		require.NoError(t, json.Unmarshal(entry.Value(), &status), "envelope at %s", key)
		if status.BootstrapComplete {
			return status
		}
	}
	t.Fatalf("the watch of %s/%s closed before an envelope reported the build complete", graph.BucketGraphStatus, key)
	return graph.IndexStatusResponse{}
}

// Requirement: rule-processor/"The entity input follows ENTITY_STATES from
// Start", scenario "The bucket never appears". A pack with an entity input on a
// server with no ENTITY_STATES fails Start after its startup wait, classified
// transient and naming the bucket, holds nothing, and creates no ENTITY_STATES.
// The wait is the configured one.
func TestStartFailsWithoutEntityStates(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	p := onServer(t, client, Register, entityPack(t, quickStartup))

	began := time.Now()
	err := p.Start(t.Context())
	elapsed := time.Since(began)
	require.Error(t, err)
	// The configured wait is two looks 50 ms apart. An ignored setting leaves a wait of at least
	// 5 s: the processor's default, 30 looks 500 ms apart, or, given nothing, the follower's, 10
	// looks 500 ms apart. 3 s leaves room for a loaded machine below both.
	assert.Less(t, elapsed, 3*time.Second, "Start waited %v for ENTITY_STATES; the configured wait is about 100 ms", elapsed)
	assert.True(t, errs.IsTransient(err), "Start's error is not classified transient: %v", err)
	assert.Contains(t, err.Error(), graph.BucketEntityStates)
	assert.Empty(t, held(p))
	assert.Equal(t, component.HealthStopped, p.Health().Status)
	assert.Nil(t, streamInfo(t, client, entityStatesStream), "the processor created ENTITY_STATES")
	require.NoError(t, p.Stop(t.Context()))
}

// Requirement: rule-processor/"Each pack publishes its own readiness", scenario
// "Two packs". Two packs with entity rules run in one process over an empty
// ENTITY_STATES: each reports its own bootstrap complete under rule.<pack_id>,
// those are the only GRAPH_STATUS keys, and no readiness collector is
// registered on the metrics registry the two share.
func TestReadinessPerPack(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	createEntityStates(t, client)
	metrics := metric.NewMetricsRegistry()
	packs := []string{"pack_a", "pack_b"}
	for _, packID := range packs {
		p := onServerWithMetrics(t, client, metrics, Register, entityPack(t, map[string]any{"pack_id": packID}))
		require.NoError(t, p.Start(t.Context()))
	}

	var want []string
	for _, packID := range packs {
		key := readiness.RuleKey(packID)
		want = append(want, key)
		status := awaitBootstrap(t, client, key)
		assert.True(t, status.Ready, "%s: an empty graph is ready once its replay is delivered: %+v", key, status)
	}
	js, err := client.JetStream()
	require.NoError(t, err)
	status, err := js.KeyValue(t.Context(), graph.BucketGraphStatus)
	require.NoError(t, err)
	lister, err := status.ListKeys(t.Context())
	require.NoError(t, err)
	var keys []string
	for key := range lister.Keys() {
		keys = append(keys, key)
	}
	assert.Equal(t, want, slices.Sorted(slices.Values(keys)), "each pack writes its own key and no other")

	families, err := metrics.PrometheusRegistry().Gather()
	require.NoError(t, err)
	for _, family := range families {
		name := family.GetName()
		assert.False(t, strings.Contains(name, "readiness") || strings.Contains(name, "bootstrap") ||
			strings.Contains(name, "status_publish"), "a readiness collector is registered: %s", name)
	}
}

// Requirement: rule-processor/"Stop finishes every accepted message before the
// run context ends", the lifecycle suite with an entity input: each owner
// follows ENTITY_STATES with an enabled entity rule and folds live writes. A
// started owner holds the follower, the coalescer and the deadline consumer
// and its watch is on the stream; a Stop that returns nil has stopped the
// watch and released them.
func TestRuleProcessorLifecycleSuiteWithEntityInput(t *testing.T) {
	url := shared.Reset(t)
	client := natsfixture.Open(t, url, openClient)
	createEntityStates(t, client)
	raw := entityPack(t, map[string]any{"startup_attempts": 2, "startup_interval_ms": 50, "debounce_delay_ms": 50})
	factory := func() lifecycletest.Owner { return suiteOwner{onServer(t, client, Register, raw)} }
	mustFail := func() lifecycletest.Owner {
		doomed := natsfixture.Open(t, url, openClient)
		p := onServer(t, doomed, Register, raw)
		require.NoError(t, doomed.Close(t.Context()))
		return suiteOwner{p}
	}
	lifecycletest.Run(t, factory, mustFail, lifecycletest.Promise{})

	t.Run("StartedOwnerFollowsAndStopsItsEntityInput", func(t *testing.T) {
		// The suite's owners have stopped; their watches leave the stream first.
		awaitStreamConsumers(t, client, entityStatesStream, 0)
		p := onServer(t, client, Register, raw)
		require.NoError(t, p.Start(t.Context()))
		started := held(p)
		assert.Contains(t, started, "entity follower "+readiness.RuleKey(testPackID))
		assert.Contains(t, started, "entity coalescer")
		assert.Contains(t, started, "consumer "+consumerName(testPackID, deadlineInput))
		assert.Len(t, started, 6, "an executor, the rule state, the message path, the deadline consumer, the entity "+
			"follower and the coalescer: %v", started)
		awaitStreamConsumers(t, client, entityStatesStream, 1)
		health := p.Health()
		assert.True(t, health.Healthy, "Health = %+v", health)

		require.NoError(t, p.Stop(t.Context()))
		// Stop returned nil, so it joined the follower's Run, which joins its heartbeat, and the
		// coalescer's Run: from here no goroutine runs a method of either, read once with no wait.
		assert.Empty(t, framesIn("follower.(*Follower)"), "a goroutine still runs in the follower after Stop returned")
		assert.Empty(t, framesIn("revcoalesce.(*Coalescer)"), "a goroutine still runs in the coalescer after Stop returned")
		assert.Empty(t, held(p))
		awaitStreamConsumers(t, client, entityStatesStream, 0)
	})
}

// framesIn returns each goroutine's stack that is executing a function whose frame contains
// function, or "" when none is. Only executing frames count: a goroutine a method started names it
// in its "created by" line until the goroutine exits, which it may do just after its joiner
// returned.
func framesIn(function string) string {
	buf := make([]byte, 1<<20)
	var found []string
	for _, stack := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		for _, line := range strings.Split(stack, "\n") {
			if strings.Contains(line, function) && !strings.HasPrefix(line, "created by ") {
				found = append(found, stack)
				break
			}
		}
	}
	return strings.Join(found, "\n\n")
}
