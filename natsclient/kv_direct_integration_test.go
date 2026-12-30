//go:build integration

package natsclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
)

func directTestBucket(t *testing.T, client *Client, name string) jetstream.KeyValue {
	t.Helper()
	kv, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: name, History: 1})
	require.NoError(t, err)
	return kv
}

func putKeys(t *testing.T, kv jetstream.KeyValue, format string, n int) (keys []string) {
	t.Helper()
	for i := range n {
		key := fmt.Sprintf(format, i)
		_, err := kv.Put(t.Context(), key, nil)
		require.NoError(t, err)
		keys = append(keys, key)
	}
	return keys
}

// consumersDuring counts the consumers the server creates on bucket while read runs. A listing
// creates two, one to watch and one to check, and a direct read none.
func consumersDuring(t *testing.T, client *Client, bucket string, read func()) int {
	t.Helper()
	conn := client.GetConnection()
	created, err := conn.SubscribeSync("$JS.EVENT.ADVISORY.CONSUMER.CREATED.KV_" + bucket + ".>")
	require.NoError(t, err)
	defer func() { require.NoError(t, created.Unsubscribe()) }()
	require.NoError(t, conn.Flush())
	read()
	// The last consumer is this test's own: the notices ahead of its one are read's.
	js, err := client.JetStream()
	require.NoError(t, err)
	_, err = js.CreateConsumer(t.Context(), "KV_"+bucket, jetstream.ConsumerConfig{Name: "last"})
	require.NoError(t, err)
	defer func() { require.NoError(t, js.DeleteConsumer(t.Context(), "KV_"+bucket, "last")) }()
	for n := 0; ; n++ {
		msg, err := created.NextMsgWithContext(t.Context())
		require.NoError(t, err)
		var notice struct {
			Consumer string `json:"consumer"`
		}
		require.NoError(t, json.Unmarshal(msg.Data, &notice))
		if notice.Consumer == "last" {
			return n
		}
	}
}

func TestIntegration_KeysByPrefixDirectAtServerLimit(t *testing.T) {
	client := newFixtureClient(t).Client
	kv := directTestBucket(t, client, "LIMIT")
	atLimit := putKeys(t, kv, "at.%d", 1024)
	over := putKeys(t, kv, "over.%d", 1025)
	churned := putKeys(t, kv, "churned.%d", 1025)
	for _, key := range churned[25:] {
		require.NoError(t, kv.Delete(t.Context(), key))
	}
	for _, key := range putKeys(t, kv, "removed.%d", 1025) {
		require.NoError(t, kv.Delete(t.Context(), key))
	}
	for _, tc := range []struct {
		prefix    string
		want      []string
		consumers int
	}{{"at.", atLimit, 0}, {"over.", over, 2}, {"churned.", churned[:25], 2}, {"removed.", nil, 2}} {
		var got []string
		consumers := consumersDuring(t, client, "LIMIT", func() {
			var err error
			got, err = client.KeysByPrefixDirect(t.Context(), "LIMIT", tc.prefix)
			require.NoError(t, err)
		})
		require.ElementsMatch(t, tc.want, got, tc.prefix)
		if tc.want == nil {
			require.Nil(t, got, tc.prefix) // ElementsMatch takes an empty slice for nil
		}
		require.Equal(t, tc.consumers, consumers, "consumers created for %s", tc.prefix)
	}
}

// Two servers hold a bucket of one name with different keys, so a direct read and a listing that
// followed different connections would show each other's.
func TestIntegration_KeysByPrefixDirectReadsOneBucket(t *testing.T) {
	type side struct {
		client       *Client
		small, large []string
	}
	fill := func(client *Client, name string) side {
		kv := directTestBucket(t, client, "SAME")
		return side{client, putKeys(t, kv, "small."+name+"%d", 3), putKeys(t, kv, "large."+name+"%d", 1025)}
	}
	here := fill(newFixtureClient(t).Client, "here")
	// Own server: the test needs a second server beside the shared one.
	second := natsfixture.New(t)
	require.NoError(t, second.Start(t.Context()))
	there := fill(newFixtureClientAt(t, second.URL()).Client, "there")
	for _, s := range []side{here, there} {
		got, err := s.client.KeysByPrefixDirect(t.Context(), "SAME", "small.")
		require.NoError(t, err)
		require.ElementsMatch(t, s.small, got, "answered directly")
		got, err = s.client.KeysByPrefixDirect(t.Context(), "SAME", "large.")
		require.NoError(t, err)
		require.ElementsMatch(t, s.large, got, "declined, then listed")
	}
}

// directWrite is one write to a key.
type directWrite struct{ op, key string }

// The test runs histories of writes under three prefixes and, after every write, compares each prefix's
// direct read with the keys a map says are live.
func TestIntegration_KeysByPrefixDirectMatchesModel(t *testing.T) {
	client := newFixtureClient(t).Client
	kv := directTestBucket(t, client, "MODEL")
	ctx := t.Context()
	histories := 0
	run := func(t require.TestingT, writes []directWrite) {
		histories++ // each history has prefixes of its own
		live := map[string]map[string]bool{"a": {}, "ab": {}, "never": {}}
		for i, write := range writes {
			prefix, _, _ := strings.Cut(write.key, ".")
			key := fmt.Sprintf("h%d.%s", histories, write.key)
			var err error
			switch write.op {
			case "put":
				_, err = kv.Put(ctx, key, []byte("value"))
				live[prefix][key] = true
			case "delete":
				err = kv.Delete(ctx, key)
				delete(live[prefix], key)
			case "purge":
				err = kv.Purge(ctx, key)
				delete(live[prefix], key)
			}
			require.NoError(t, err)
			for prefix, want := range live {
				got, err := client.KeysByPrefixDirect(ctx, "MODEL", fmt.Sprintf("h%d.%s.", histories, prefix))
				require.NoError(t, err)
				slices.Sort(got)
				require.Equal(t, slices.Sorted(maps.Keys(want)), got, "%s after write %d of %v", prefix, i, writes)
			}
		}
	}
	for _, writes := range [][]directWrite{
		{{"put", "a.1"}, {"put", "ab.1"}, {"delete", "a.1"}, {"put", "a.1"}},
		{{"put", "a.1"}, {"put", "a.2.x"}, {"purge", "a.1"}, {"put", "a.1"}, {"put", "a.1"}},
		{{"delete", "a.1"}, {"purge", "ab.1"}, {"put", "ab.1"}, {"delete", "ab.1"}, {"delete", "ab.1"}},
	} {
		run(t, writes)
	}
	rapid.Check(t, func(rt *rapid.T) {
		run(rt, rapid.SliceOfN(rapid.Custom(func(rt *rapid.T) directWrite {
			return directWrite{
				op:  rapid.SampledFrom([]string{"put", "put", "delete", "purge"}).Draw(rt, "op"),
				key: rapid.SampledFrom([]string{"a.1", "a.2", "a.2.x", "ab.1", "ab.2"}).Draw(rt, "key"),
			}
		}), 1, 20).Draw(rt, "writes"))
	})
}

// A user who may list a bucket but not publish the direct request gets no reply from the server, so
// the call ends by its own 5 s limit: the test's context has no deadline.
func TestKeysByPrefixDirectForbidden(t *testing.T) {
	// Own server: denies one subject to one user, which natsfixture cannot.
	server, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true, JetStream: true, StoreDir: t.TempDir(),
		Users: []*natsserver.User{{Username: "reader", Password: "password", Permissions: &natsserver.Permissions{
			Publish: &natsserver.SubjectPermission{Allow: []string{">"}, Deny: []string{"$JS.API.DIRECT.GET.KV_DENIED"}},
		}}},
	})
	require.NoError(t, err)
	server.Start()
	t.Cleanup(func() {
		server.Shutdown()
		server.WaitForShutdown()
	})
	require.NotNil(t, server.Addr(), "embedded server has no client listener")
	client := natsfixture.Open(t, server.ClientURL(), func(ctx context.Context, url string) (*Client, func(context.Context) error, error) {
		client, err := NewClient(url, WithCredentials("reader", "password"), WithMaxReconnects(0))
		if err != nil {
			return nil, nil, err
		}
		if err := client.Connect(ctx); err != nil {
			return nil, nil, errors.Join(err, client.Close(ctx))
		}
		return client, client.Close, nil
	})
	kv := directTestBucket(t, client, "DENIED")
	want := putKeys(t, kv, "a.%d", 2)
	listed, err := client.NewKVStore(kv).KeysByPrefix(t.Context(), "a.")
	require.NoError(t, err)
	require.ElementsMatch(t, want, listed)

	keys, err := client.KeysByPrefixDirect(t.Context(), "DENIED", "a.")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Nil(t, keys)
}
