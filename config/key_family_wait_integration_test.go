//go:build integration

package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"sync"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/natsclient"
)

// acknowledged is an independent record of a family's acknowledged writes:
// every put and delete the test made, each with the stream sequence the
// server gave it. The test is each key's only writer.
type acknowledged struct {
	writes []acknowledgedWrite
}

type acknowledgedWrite struct {
	name     string
	value    []byte // nil for a delete
	sequence uint64
}

// stateAt folds every write at or below sequence: the family's members then,
// deleted members absent.
func (a *acknowledged) stateAt(sequence uint64) map[string][]byte {
	latest := map[string]acknowledgedWrite{}
	for _, w := range a.writes {
		if w.sequence <= sequence && w.sequence > latest[w.name].sequence {
			latest[w.name] = w
		}
	}
	state := map[string][]byte{}
	for name, w := range latest {
		if w.value != nil {
			state[name] = w.value
		}
	}
	return state
}

// familyWriter writes one deployment's `rules` members straight to its
// configuration bucket, recording each acknowledged write.
type familyWriter struct {
	store  *natsclient.KVStore
	stream jetstream.Stream
	bucket string
	record acknowledged
}

// newFamilyWriter establishes deployment acme/dep with a Manager of its own,
// stopped once the writer is ready, and returns a writer on its bucket.
func newFamilyWriter(t *testing.T, tc *natsclient.Client) *familyWriter {
	t.Helper()
	first := newIdentityManager(t, tc, "acme", "dep")
	require.NoError(t, first.Start(t.Context()))
	store := mustStore(t, first)
	require.NoError(t, first.Stop(t.Context()))
	js, err := tc.JetStream()
	require.NoError(t, err)
	stream, err := js.Stream(t.Context(), natsclient.KVStreamPrefix+first.bucketName)
	require.NoError(t, err)
	return &familyWriter{store: store, stream: stream, bucket: first.bucketName}
}

func (w *familyWriter) put(t *testing.T, name string, value []byte) {
	t.Helper()
	sequence, err := w.store.Put(t.Context(), "rules."+name, value)
	require.NoError(t, err)
	w.record.writes = append(w.record.writes, acknowledgedWrite{name: name, value: value, sequence: sequence})
}

// del deletes name and records its delete marker's sequence: the test is the
// key's only writer, so the key's last message right after the delete is it.
func (w *familyWriter) del(t *testing.T, name string) {
	t.Helper()
	require.NoError(t, w.store.Delete(t.Context(), "rules."+name))
	msg, err := w.stream.GetLastMsgForSubject(t.Context(), "$KV."+w.bucket+".rules."+name)
	require.NoError(t, err)
	require.Equal(t, "DEL", msg.Header.Get("KV-Operation"))
	w.record.writes = append(w.record.writes, acknowledgedWrite{name: name, sequence: msg.Sequence})
}

// lastSequence is the family's last stream sequence, 0 with no message.
func (w *familyWriter) lastSequence(t *testing.T) uint64 {
	t.Helper()
	msg, err := w.stream.GetLastMsgForSubject(t.Context(), "$KV."+w.bucket+".rules.*")
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		return 0
	}
	require.NoError(t, err)
	return msg.Sequence
}

// foldingFamily is a `rules` family whose handler folds every entry into a
// desired map; hold, when set, is called with the first entry before it is
// folded.
type foldingFamily struct {
	*KeyFamily
	mu      sync.Mutex
	desired map[string][]byte
	seen    map[string]bool // every name a put delivered
}

func newFoldingFamily(t *testing.T, hold func()) *foldingFamily {
	t.Helper()
	f := &foldingFamily{desired: map[string][]byte{}, seen: map[string]bool{}}
	var once sync.Once
	family, err := NewKeyFamily("rules", func(entry KeyFamilyEntry) {
		if hold != nil {
			once.Do(hold)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if entry.Operation == KeyFamilyDelete {
			delete(f.desired, entry.Name)
			return
		}
		f.desired[entry.Name] = entry.Value
		f.seen[entry.Name] = true
	})
	require.NoError(t, err)
	f.KeyFamily = family
	return f
}

func (f *foldingFamily) state() map[string][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.desired)
}

// startWith starts a Manager of deployment acme/dep with family registered,
// stopped when the test ends.
func startWith(t *testing.T, tc *natsclient.Client, family *KeyFamily) *Manager {
	t.Helper()
	manager, err := NewConfigManager(identityTestConfig("acme", "dep"), tc, nil, WithKeyFamily(family))
	require.NoError(t, err)
	require.NoError(t, manager.Start(t.Context()))
	t.Cleanup(func() { stopManager(t, manager) })
	return manager
}

// spec: config-manager / A key family's owner can wait for a complete initial set
//
// Scenario "The backlogged witness": a family of 768 members of 64 KiB, an
// invalid member x and tail; once the watch has opened and its first entry is
// being handed over, other and six overwrites of x are written. WaitInitial
// must fail, naming the family's last sequence before the watch opened and
// after the writes, whether or not the handler received x: a nil result fails
// the test.
func TestKeyFamilyWaitInitialBacklogWitness(t *testing.T) {
	tc := fixtureClient(t)
	w := newFamilyWriter(t, tc)
	pad := bytes.Repeat([]byte("p"), 64<<10)
	for i := range 768 {
		w.put(t, fmt.Sprintf("m%03d", i), pad)
	}
	w.put(t, "x", []byte(`invalid`))
	w.put(t, "tail", []byte(`"tail"`))
	before := w.lastSequence(t)

	entered, release := make(chan struct{}), make(chan struct{})
	family := newFoldingFamily(t, func() {
		close(entered)
		<-release
	})
	startWith(t, tc, family.KeyFamily)
	<-entered // the watch has opened: its first entry is being handed over
	w.put(t, "other", []byte(`"other"`))
	for i := range 6 {
		w.put(t, "x", fmt.Appendf(nil, `invalid-%d`, i))
	}
	after := w.lastSequence(t)
	require.NotEqual(t, before, after)
	close(release)

	err := family.WaitInitial(t.Context())
	require.Error(t, err, "a nil result on the witness fails the test")
	require.Contains(t, err.Error(), strconv.FormatUint(before, 10))
	require.Contains(t, err.Error(), strconv.FormatUint(after, 10))
	family.mu.Lock()
	t.Logf("the handler received x: %t (either is accepted)", family.seen["x"])
	family.mu.Unlock()
}

// spec: config-manager / A key family's owner can wait for a complete initial set
//
// Scenario "A stable populated family": members, members put then deleted,
// and a member overwritten, with no write while the Manager starts.
// WaitInitial returns nil, and the handler's desired map equals the record of
// acknowledged writes at the family's last sequence.
func TestKeyFamilyWaitInitialStableFamily(t *testing.T) {
	tc := fixtureClient(t)
	w := newFamilyWriter(t, tc)
	for i := range 20 {
		w.put(t, fmt.Sprintf("m%02d", i), fmt.Appendf(nil, `"v%d"`, i))
	}
	for i := range 5 {
		w.del(t, fmt.Sprintf("m%02d", i*3))
	}
	w.put(t, "m01", []byte(`"overwritten"`))
	w.put(t, "gone", []byte(`"gone"`))
	w.del(t, "gone")
	want := w.record.stateAt(w.lastSequence(t))

	family := newFoldingFamily(t, nil)
	startWith(t, tc, family.KeyFamily)
	require.NoError(t, family.WaitInitial(t.Context()))
	require.Equal(t, want, family.state())
}

// spec: config-manager / A key family's owner can wait for a complete initial set
//
// Scenario "An empty family": a family with no message completes, and the
// handler received nothing.
func TestKeyFamilyWaitInitialEmpty(t *testing.T) {
	tc := fixtureClient(t)
	w := newFamilyWriter(t, tc)
	require.Zero(t, w.lastSequence(t))

	family := newFoldingFamily(t, nil)
	startWith(t, tc, family.KeyFamily)
	require.NoError(t, family.WaitInitial(t.Context()))
	require.Empty(t, family.state())
}
