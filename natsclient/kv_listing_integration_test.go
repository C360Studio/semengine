//go:build integration

package natsclient

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
	"pgregory.net/rapid"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
)

// heldReads is a client's socket that stops reading, once armed, when text arrives: the read that
// brings it closes held and returns only after release is closed.
type heldReads struct {
	net.Conn
	mu            sync.Mutex
	text, tail    []byte
	held, release chan struct{}
}

func (c *heldReads) arm(text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text, c.tail = []byte(text), nil
	c.held, c.release = make(chan struct{}), make(chan struct{})
}

func (c *heldReads) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.mu.Lock()
	var release chan struct{}
	if c.text != nil {
		c.tail = append(c.tail, p[:n]...) // the text can be split over two reads
		if bytes.Contains(c.tail, c.text) {
			c.text, release = nil, c.release
			close(c.held)
		}
		c.tail = c.tail[max(0, len(c.tail)-1024):]
	}
	c.mu.Unlock()
	if release != nil {
		<-release
	}
	return n, err
}

// heldWrites is a client's socket that holds, once armed, the count-th write that carries text: it
// closes held and sends the write only after release is closed.
type heldWrites struct {
	net.Conn
	mu            sync.Mutex
	text          []byte
	count         int
	held, release chan struct{}
}

func (c *heldWrites) arm(text string, count int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text, c.count = []byte(text), count
	c.held, c.release = make(chan struct{}), make(chan struct{})
}

func (c *heldWrites) Write(p []byte) (int, error) {
	c.mu.Lock()
	var release chan struct{}
	if c.count > 0 && bytes.Contains(p, c.text) {
		if c.count--; c.count == 0 {
			release = c.release
			close(c.held)
		}
	}
	c.mu.Unlock()
	if release != nil {
		<-release
	}
	return c.Conn.Write(p)
}

// openOver connects a Client whose socket wrap replaces.
func openOver(t *testing.T, url string, wrap func(net.Conn) net.Conn, options ...ClientOption) *Client {
	t.Helper()
	return natsfixture.Open(t, url, func(ctx context.Context, url string) (*Client, func(context.Context) error, error) {
		client, err := NewClient(url, append([]ClientOption{WithTimeout(fixtureClientTimeout), WithMaxReconnects(0)}, options...)...)
		if err != nil {
			return nil, nil, err
		}
		client.netDial = func(d *net.Dialer, network, address string) (net.Conn, error) {
			conn, err := d.Dial(network, address)
			if err != nil {
				return nil, err
			}
			return wrap(conn), nil
		}
		return client, client.Close, client.Connect(ctx)
	})
}

// longKey is the i-th of the keys fillLong writes. Its length is that of a source entity's ID.
func longKey(i int) string {
	return fmt.Sprintf("acme.ops.source.golang.function.github-com-acme-service-internal-handler-func-%07d", i)
}

// fillLong writes keys longKey(0) to longKey(n-1) in order, without waiting for each answer.
func fillLong(t *testing.T, client *Client, bucket string, n int) {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	var last jetstream.PubAckFuture
	for i := range n {
		last, err = js.PublishAsync("$KV."+bucket+"."+longKey(i), []byte("x"))
		require.NoError(t, err)
	}
	<-js.PublishAsyncComplete()
	select {
	case <-last.Ok():
	case err := <-last.Err():
		require.NoError(t, err)
	}
}

// A key overwritten after the listing starts and before the end-of-snapshot marker. The reader's
// socket stops at the first key, and the server stops sending once its flow control window is full,
// long before the last key. The first key is overwritten, and then the last one until its old
// version is gone. Counting the first key twice, nats.go ends the snapshot before the last key.
func TestIntegration_ListingNamesKeyOverwrittenMeanwhile(t *testing.T) {
	const keys = 40_000 // about four times the window
	writer := newFixtureClient(t)
	for _, history := range []uint8{1, 5} {
		name := fmt.Sprintf("OVERWRITTEN_%d", history)
		bucket, err := writer.Client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: name, History: history})
		require.NoError(t, err)
		fillLong(t, writer.Client, name, keys)
		for i, listing := range filteredListings {
			t.Run(fmt.Sprintf("history_%d/%s", history, listing.name), func(t *testing.T) {
				// The first and the last key that no case before this one has overwritten.
				first, last := longKey(i), longKey(keys-1-i)
				var socket *heldReads
				reader := openOver(t, writer.URL, func(conn net.Conn) net.Conn {
					socket = &heldReads{Conn: conn}
					return socket
				})
				read, err := reader.GetKeyValueBucket(t.Context(), name)
				require.NoError(t, err)
				pattern := listing.pattern
				if pattern != ">" {
					pattern = "acme.>"
				}

				socket.arm("$KV." + name + "." + first + " ")
				var got []string
				var group errgroup.Group
				group.Go(func() (err error) {
					got, err = listing.list(t.Context(), read, pattern)
					return err
				})
				<-socket.held
				_, overwriteErr := bucket.Put(t.Context(), first, []byte("y"))
				for range history {
					if overwriteErr == nil {
						_, overwriteErr = bucket.Put(t.Context(), last, []byte("y"))
					}
				}
				close(socket.release)
				require.NoError(t, group.Wait())
				require.NoError(t, overwriteErr)
				requireLongKeys(t, got, 0, keys)
			})
		}
	}
}

// requireLongKeys fails unless got names longKey(from) to longKey(to-1).
func requireLongKeys(t *testing.T, got []string, from, to int) {
	t.Helper()
	named := make(map[string]struct{}, len(got))
	for _, key := range got {
		named[key] = struct{}{}
	}
	for i := from; i < to; i++ {
		if _, ok := named[longKey(i)]; !ok {
			t.Fatalf("%s is left out", longKey(i))
		}
	}
}

// The connection drops while a bucket that keeps several versions is listed. nats.go then resumes the
// watch by sequence and delivers every version kept from there on, old ones included. Nobody writes during
// the listing: with overwrites at that moment a complete list is not promised.
func TestIntegration_ListingSurvivesADroppedConnection(t *testing.T) {
	// Enough that the server mostly still has entries to send after the drop: the next one shows the
	// client the gap. Otherwise only a heartbeat does, seconds later.
	const fillers = 40_000
	writer := newFixtureClient(t)
	bucket, err := writer.Client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: "DROPPED", History: 5})
	require.NoError(t, err)
	put := func(key string) {
		_, err := bucket.Put(t.Context(), key, nil)
		require.NoError(t, err)
	}
	put("acme.live")
	fillLong(t, writer.Client, "DROPPED", fillers)
	require.NoError(t, bucket.Delete(t.Context(), "acme.live"))
	put("acme.gone")
	put("acme.live")
	require.NoError(t, bucket.Delete(t.Context(), "acme.gone"))
	want := []string{"acme.live"}
	for i := range fillers {
		want = append(want, longKey(i))
	}

	for name, drops := range map[string]bool{"no drop": false, "a drop before the marker": true} {
		t.Run(name, func(t *testing.T) {
			var socket *heldReads
			reader := openOver(t, writer.URL, func(conn net.Conn) net.Conn {
				if socket != nil { // the connection after the drop
					return conn
				}
				socket = &heldReads{Conn: conn}
				return socket
			}, WithMaxReconnects(-1))
			read, err := reader.GetKeyValueBucket(t.Context(), "DROPPED")
			require.NoError(t, err)
			listed := lateKeys{checkedBucket: read.(*checkedBucket)}
			if drops {
				// The check's request fails while the client is not connected.
				connected := reader.GetConnection().StatusChanged(nats.CONNECTED)
				listed.atMarker = func() { <-connected }
				socket.arm("$KV.DROPPED." + longKey(1000) + " ") // well past the reply that opened the watch
			}
			var got []string
			var group errgroup.Group
			group.Go(func() (err error) {
				// Not through a KVStore: nats.go can need longer than its 5 s to see the gap.
				got, err = FilteredKeys(t.Context(), listed, "acme.>")
				return err
			})
			if drops {
				<-socket.held
				dropErr := reader.GetConnection().ForceReconnect()
				close(socket.release)
				require.NoError(t, dropErr)
			}
			require.NoError(t, group.Wait())
			slices.Sort(got)
			require.Equal(t, slices.Sorted(slices.Values(want)), got)
		})
	}
}

// listingModel is what one key's only writer knows of it.
type listingModel struct {
	sync.Mutex
	live     bool
	changing bool // a creation or a removal has been sent and not yet answered
	changes  int  // creations and removals answered
}

type listingState struct {
	live, changing bool
	changes        int
}

func (m *listingModel) state() listingState {
	m.Lock()
	defer m.Unlock()
	return listingState{m.live, m.changing, m.changes}
}

// write makes one write to key and records it, unless it leaves the key as present or absent as before.
func (m *listingModel) write(ctx context.Context, kv jetstream.KeyValue, key, op string) error {
	live := op == "put"
	if changes := m.state().live != live; changes {
		m.Lock()
		m.changing = true
		m.Unlock()
		defer func() {
			m.Lock()
			defer m.Unlock()
			m.live, m.changing, m.changes = live, false, m.changes+1
		}()
	}
	switch op {
	case "delete":
		return kv.Delete(ctx, key)
	case "purge":
		return kv.Purge(ctx, key)
	}
	_, err := kv.Put(ctx, key, []byte("value"))
	return err
}

// Listings made while each key's writer repeats a generated history. A key that its writer knows was
// present, or absent, from before the listing until after it has to be named, or not.
func TestIntegration_ListingMatchesModel(t *testing.T) {
	client := newFixtureClient(t).Client
	buckets := map[uint8]jetstream.KeyValue{}
	for _, history := range []uint8{1, 5} {
		kv, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: fmt.Sprintf("MODEL_%d", history), History: history})
		require.NoError(t, err)
		buckets[history] = kv
	}
	runs, checks := 0, 0
	run := func(t require.TestingT, ctx context.Context, history uint8, scripts [][]string) {
		runs++ // each run has keys of its own
		kv := buckets[history]
		key := func(i int) string { return fmt.Sprintf("r%d.%d", runs, i) }
		models := make([]*listingModel, len(scripts))
		for i := range scripts {
			models[i] = &listingModel{}
			require.NoError(t, models[i].write(ctx, kv, key(i), "put"))
		}
		done := make(chan struct{})
		writers, writing := errgroup.WithContext(ctx)
		for i, script := range scripts {
			writers.Go(func() error {
				for {
					for _, op := range script {
						select {
						case <-done:
							return nil
						default:
						}
						if err := models[i].write(writing, kv, key(i), op); err != nil {
							return err
						}
					}
				}
			})
		}
		var wrong []string
		var listErr error
		for range 10 {
			before := make([]listingState, len(models))
			for i, model := range models {
				before[i] = model.state()
			}
			var keys []string
			if keys, listErr = FilteredKeys(ctx, kv, fmt.Sprintf("r%d.>", runs)); listErr != nil {
				break
			}
			named := map[string]bool{}
			for _, k := range keys {
				named[k] = true
			}
			for i, model := range models {
				if before[i].changing || before[i] != model.state() {
					continue
				}
				checks++
				if named[key(i)] != before[i].live {
					wrong = append(wrong, fmt.Sprintf("key %d: present throughout %t, named %t", i, before[i].live, named[key(i)]))
				}
			}
		}
		close(done)
		require.NoError(t, writers.Wait())
		require.NoError(t, listErr)
		require.Empty(t, wrong, "history %d, writes %v", history, scripts)
	}

	put, remove := []string{"put"}, []string{"delete", "put", "purge", "put"}
	for _, history := range []uint8{1, 5} {
		run(t, t.Context(), history, [][]string{put, put, put, put, put})
		run(t, t.Context(), history, [][]string{put, remove, put, remove})
		run(t, t.Context(), history, [][]string{{"delete"}, {"purge"}, put})
	}
	named := checks
	require.Positive(t, named)
	rapid.Check(t, func(rt *rapid.T) {
		script := rapid.SliceOfN(rapid.SampledFrom([]string{"put", "put", "put", "delete", "purge"}), 1, 6)
		run(rt, t.Context(), rapid.SampledFrom([]uint8{1, 5}).Draw(rt, "history"),
			rapid.SliceOfN(script, 2, 6).Draw(rt, "writes"))
	})
	t.Logf("key checks: %d in the fixed runs, %d in the generated ones", named, checks-named)
}

// Past the 100,000 names one reply holds, with keys created all the time and others overwritten.
func TestIntegration_ListingPagesNamesWhileKeysAreCreated(t *testing.T) {
	const keys = 150_000
	fixture := newFixtureClient(t)
	client := fixture.Client
	bucket, err := client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: "PAGED"})
	require.NoError(t, err)
	fillLong(t, client, "PAGED", keys)
	// Paging that never ends has to fail here, and a slow machine under the race detector must not.
	store := client.NewKVStore(bucket, func(o *KVOptions) { o.Timeout = time.Minute })

	// On a connection of their own, so that the listing's replies do not hold the writes up.
	written, err := newFixtureClientAt(t, fixture.URL).Client.GetKeyValueBucket(t.Context(), "PAGED")
	require.NoError(t, err)
	done := make(chan struct{})
	writers, writing := errgroup.WithContext(t.Context())
	var created [4]int
	for w := range created {
		writers.Go(func() error {
			tick := time.NewTicker(4 * time.Millisecond) // about 1,000 creations a second in all
			defer tick.Stop()
			for i := 0; ; i++ {
				select {
				case <-done:
					return nil
				case <-writing.Done():
					return writing.Err()
				case <-tick.C:
				}
				at := (i*7919 + w*keys/4) % keys // all over the list, so that names move past the boundary
				if _, err := written.Put(writing, fmt.Sprintf("%s-new-%d-%d", longKey(at), w, i), nil); err != nil {
					return err
				}
				if _, err := written.Put(writing, longKey(at), nil); err != nil {
					return err
				}
				created[w]++
			}
		})
	}
	var listings [][]string
	var listErr error
	begin := time.Now()
	for range 2 {
		var got []string
		if got, listErr = store.KeysByFilter(t.Context(), "acme.>"); listErr != nil {
			break
		}
		listings = append(listings, got)
	}
	took := time.Since(begin)
	close(done)
	require.NoError(t, writers.Wait())
	require.NoError(t, listErr)
	for _, got := range listings {
		requireLongKeys(t, got, 0, keys)
	}
	total := 0
	for _, n := range created {
		total += n
	}
	t.Logf("%d listings in %v, %.0f creations a second", len(listings), took, float64(total)/took.Seconds())
}

// 100,001 names, so that the last one, which the watcher delivers after its marker, is alone past the
// first reply. The request for the second is held while names before it are removed and as many are created
// after it: the total stays, and the missing name moves into the part already sent.
func TestIntegration_ListingNamesHaveNoGapBetweenReplies(t *testing.T) {
	const last = 100_000
	writer := newFixtureClient(t)
	bucket, err := writer.Client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: "BOUNDARY"})
	require.NoError(t, err)
	fillLong(t, writer.Client, "BOUNDARY", last+1)
	js, err := writer.Client.JetStream()
	require.NoError(t, err)
	stream, err := js.Stream(t.Context(), KVStreamPrefix+"BOUNDARY")
	require.NoError(t, err)

	var socket *heldWrites
	reader := openOver(t, writer.URL, func(conn net.Conn) net.Conn {
		socket = &heldWrites{Conn: conn}
		return socket
	})
	read, err := reader.GetKeyValueBucket(t.Context(), "BOUNDARY")
	require.NoError(t, err)

	created := func(i int) string { return fmt.Sprintf("acme.ops.zzz.%04d", i) }
	replace := func(n int, remove, create func(int) string) error {
		for i := range n {
			if err := stream.Purge(t.Context(), jetstream.WithPurgeSubject("$KV.BOUNDARY."+remove(i))); err != nil {
				return err
			}
			if _, err := bucket.Put(t.Context(), create(i), nil); err != nil {
				return err
			}
		}
		return nil
	}
	var missed []string // the names themselves: reading on can find a key that they lack
	list := func(n int) (got []string, err error) {
		socket.arm("PUB $JS.API.STREAM.INFO.KV_BOUNDARY ", 2)
		var group errgroup.Group
		group.Go(func() error {
			got, err = FilteredKeys(t.Context(), lateKeys{
				checkedBucket: read.(*checkedBucket), late: []string{longKey(last)}, awaited: func(names []string) { missed = names },
			}, "acme.>")
			return nil
		})
		<-socket.held
		replaceErr := replace(n, longKey, created)
		close(socket.release)
		require.NoError(t, group.Wait())
		require.NoError(t, replaceErr)
		return got, err
	}

	got, err := list(1)
	require.NoError(t, err)
	require.Contains(t, missed, longKey(last))
	requireLongKeys(t, got, 1, last+1)

	// The names as they were. The missing key is written again, so that it is the newest again.
	require.NoError(t, replace(1, created, longKey))
	_, err = bucket.Put(t.Context(), longKey(last), nil)
	require.NoError(t, err)

	got, err = list(namesOverlap)
	require.ErrorIs(t, err, errNamesGap)
	require.Nil(t, got)
}
