//go:build integration

package config

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// skippedKeyWarnings records the "key" attribute of every Warn a Manager logs
// about a key family key it skips. Manager goroutines log concurrently, so the
// record is guarded.
type skippedKeyWarnings struct {
	mu   sync.Mutex
	keys []string
}

func (w *skippedKeyWarnings) Enabled(context.Context, slog.Level) bool { return true }
func (w *skippedKeyWarnings) WithAttrs([]slog.Attr) slog.Handler       { return w }
func (w *skippedKeyWarnings) WithGroup(string) slog.Handler            { return w }
func (w *skippedKeyWarnings) Handle(_ context.Context, record slog.Record) error {
	if record.Level != slog.LevelWarn || record.Message != "Configuration key under a key family is not a member; skipped" {
		return nil
	}
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == "key" {
			w.mu.Lock()
			w.keys = append(w.keys, attr.Value.String())
			w.mu.Unlock()
		}
		return true
	})
	return nil
}

func (w *skippedKeyWarnings) snapshot() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.keys...)
}

// collectingFamily returns a family whose handler forwards every entry to a
// buffered channel, so a test synchronizes on delivery rather than sleeping.
func collectingFamily(t *testing.T, prefix string) (*KeyFamily, <-chan KeyFamilyEntry) {
	t.Helper()
	entries := make(chan KeyFamilyEntry, 16)
	family, err := NewKeyFamily(prefix, func(entry KeyFamilyEntry) { entries <- entry })
	require.NoError(t, err)
	return family, entries
}

// spec: config-manager / A registered key family is delivered to its owner
func TestKeyFamilyDeliversSnapshotThenChanges(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()

	// Establish the deployment first: a bucket holding rules.* keys and no
	// identity record is a pre-identity bucket and is refused.
	first := newIdentityManager(t, tc, "acme", "dep")
	require.NoError(t, first.Start(ctx))
	store := mustStore(t, first)
	_, err := store.Put(ctx, "rules.a", []byte(`"a1"`))
	require.NoError(t, err)
	require.NoError(t, first.Stop(t.Context()))

	family, entries := collectingFamily(t, "rules")
	require.ErrorIs(t, family.Put(ctx, "early", []byte(`"x"`)), errFamilyNotRegistered,
		"a family must refuse writes before the manager that registered it has started")

	warnings := &skippedKeyWarnings{}
	manager, err := NewConfigManager(identityTestConfig("acme", "dep"), tc, slog.New(warnings), WithKeyFamily(family))
	require.NoError(t, err)
	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)

	snapshot := <-entries
	require.Equal(t, KeyFamilyEntry{Name: "a", Value: []byte(`"a1"`), Operation: KeyFamilyPut, Initial: true}, snapshot)

	// A key outside the family must never be delivered: it is written first,
	// so if the family leaked it, it would arrive before rules.b.
	_, err = store.Put(ctx, "other.a", []byte(`"no"`))
	require.NoError(t, err)
	require.NoError(t, family.Put(ctx, "b", []byte(`"b1"`)))
	require.NoError(t, family.Delete(ctx, "a"))

	require.Equal(t, KeyFamilyEntry{Name: "b", Value: []byte(`"b1"`), Operation: KeyFamilyPut}, <-entries)
	deleted := <-entries
	require.Equal(t, "a", deleted.Name)
	require.Equal(t, KeyFamilyDelete, deleted.Operation)
	require.False(t, deleted.Initial)
	require.Empty(t, deleted.Value)

	names, err := family.Names(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"b"}, names)
	value, err := family.Get(ctx, "b")
	require.NoError(t, err)
	require.Equal(t, []byte(`"b1"`), value)
	require.ErrorIs(t, family.Create(ctx, "b", []byte(`"b2"`)), natsclient.ErrKVKeyExists)

	// A nested name is not a member: the watch "rules.*" would never deliver
	// it. The family refuses it before any I/O, and a nested key another writer
	// stored is neither listed, read, nor deleted through the family.
	require.True(t, errs.IsInvalid(family.Put(ctx, "dotted.name", []byte(`"d"`))))
	require.True(t, errs.IsInvalid(family.Create(ctx, "dotted.name", []byte(`"d"`))))
	_, err = store.Get(ctx, "rules.dotted.name")
	require.ErrorIs(t, err, natsclient.ErrKVKeyNotFound, "a refused write must not reach the bucket")
	_, err = store.Put(ctx, "rules.nested.name", []byte(`"n"`))
	require.NoError(t, err)
	_, err = family.Get(ctx, "nested.name")
	require.True(t, errs.IsInvalid(err))
	require.True(t, errs.IsInvalid(family.Delete(ctx, "nested.name")))
	_, err = store.Get(ctx, "rules.nested.name")
	require.NoError(t, err, "a refused delete must not reach the bucket")
	// The nested put was written before rules.c, so had the watch delivered
	// it, it would arrive first.
	require.NoError(t, family.Put(ctx, "c", []byte(`"c1"`)))
	require.Equal(t, KeyFamilyEntry{Name: "c", Value: []byte(`"c1"`), Operation: KeyFamilyPut}, <-entries)
	names, err = family.Names(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"b", "c"}, names, "a nested key is not a family member")
	// The skip is declared: listing names the nested key it leaves out, once
	// per listing, and nothing else.
	require.Equal(t, []string{"rules.nested.name"}, warnings.snapshot(),
		"Names must warn about the nested key it skips")

	// A refused Start binds nothing: a manager whose bucket records a foreign
	// identity leaves its family unable to write, exactly like its own writers.
	refusedFamily, _ := collectingFamily(t, "rules")
	refused, err := NewConfigManager(identityTestConfig("acme", "other"), tc, nil, WithKeyFamily(refusedFamily))
	require.NoError(t, err)
	seedIdentityRecord(t, ctx, refused, platformIdentityRecord{Org: "acme", Stem: "dep", ID: "dep-0a1b2c"})
	startErr := refused.Start(ctx)
	require.Error(t, startErr)
	require.True(t, errors.Is(refusedFamily.Put(ctx, "c", []byte(`"c"`)), errFamilyNotRegistered),
		"a refused Start must leave the family disarmed")
}

// TestOpaqueKeyFamilyValueSurvivesRestart: a family stores bytes that are not JSON, which its Put
// accepts and its Get returns. A later Start of the same deployment must not decode them as Manager
// configuration: they belong to the family's owner.
//
// spec: config-manager / A registered key family is delivered to its owner
func TestOpaqueKeyFamilyValueSurvivesRestart(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()

	family, err := NewKeyFamily("rules", func(KeyFamilyEntry) {})
	require.NoError(t, err)
	first, err := NewConfigManager(identityTestConfig("acme", "family"), tc, nil, WithKeyFamily(family))
	require.NoError(t, err)
	require.NoError(t, first.Start(ctx))
	require.NoError(t, family.Put(ctx, "a", []byte("{")))
	value, err := family.Get(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, []byte("{"), value)
	require.NoError(t, first.Stop(t.Context()))

	nextFamily, err := NewKeyFamily("rules", func(KeyFamilyEntry) {})
	require.NoError(t, err)
	next, err := NewConfigManager(identityTestConfig("acme", "family"), tc, nil, WithKeyFamily(nextFamily))
	require.NoError(t, err)
	require.NoError(t, next.Start(ctx), "the Manager must not decode another owner's family value")
	require.NoError(t, next.Stop(t.Context()))
}

// Two families under one parent, and one on the parent, are separate: each
// handler receives only its own member, and a write to one leaves the others'
// last sequence unchanged.
//
// spec: config-manager / A registered key family is delivered to its owner
func TestNestedKeyFamiliesAreSeparate(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()

	first := newIdentityManager(t, tc, "acme", "dep")
	require.NoError(t, first.Start(ctx))
	store := mustStore(t, first)
	for key, value := range map[string]string{"rules.a.x": "ax", "rules.b.y": "by", "rules.a": "old"} {
		_, err := store.Put(ctx, key, []byte(value))
		require.NoError(t, err)
	}
	require.NoError(t, first.Stop(t.Context()))

	familyA, entriesA := collectingFamily(t, "rules.a")
	familyB, entriesB := collectingFamily(t, "rules.b")
	parent, entriesParent := collectingFamily(t, "rules")
	manager, err := NewConfigManager(identityTestConfig("acme", "dep"), tc, nil,
		WithKeyFamily(familyA), WithKeyFamily(familyB), WithKeyFamily(parent))
	require.NoError(t, err)
	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)
	require.NoError(t, familyA.WaitInitial(ctx))
	require.NoError(t, familyB.WaitInitial(ctx))
	require.NoError(t, parent.WaitInitial(ctx))
	require.Equal(t, KeyFamilyEntry{Name: "x", Value: []byte("ax"), Operation: KeyFamilyPut, Initial: true}, <-entriesA)
	require.Equal(t, KeyFamilyEntry{Name: "y", Value: []byte("by"), Operation: KeyFamilyPut, Initial: true}, <-entriesB)
	require.Equal(t, KeyFamilyEntry{Name: "a", Value: []byte("old"), Operation: KeyFamilyPut, Initial: true}, <-entriesParent)
	require.Empty(t, entriesA)
	require.Empty(t, entriesB)
	require.Empty(t, entriesParent)

	last, err := manager.familySequences(ctx)
	require.NoError(t, err)
	before, err := last(ctx, familyA)
	require.NoError(t, err)
	beforeParent, err := last(ctx, parent)
	require.NoError(t, err)
	require.NoError(t, familyB.Put(ctx, "z", []byte("bz")))
	after, err := last(ctx, familyA)
	require.NoError(t, err)
	require.Equal(t, before, after, "a write to rules.b leaves rules.a's last sequence")
	afterParent, err := last(ctx, parent)
	require.NoError(t, err)
	require.Equal(t, beforeParent, afterParent, "a write to rules.b leaves rules' last sequence")

	// The write to b came first, so had a's watch delivered it, it would
	// arrive before a's own.
	require.NoError(t, familyA.Put(ctx, "w", []byte("aw")))
	require.Equal(t, KeyFamilyEntry{Name: "w", Value: []byte("aw"), Operation: KeyFamilyPut}, <-entriesA)
	require.Equal(t, KeyFamilyEntry{Name: "z", Value: []byte("bz"), Operation: KeyFamilyPut}, <-entriesB)
}

// ParentNames lists, sorted, the current keys one token below the prefix's
// parent and nothing else.
//
// spec: config-manager / A nested key family can list the keys beside it
func TestKeyFamilyParentNames(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()

	family, _ := collectingFamily(t, "rules.a")
	_, err := family.ParentNames(ctx)
	require.ErrorIs(t, err, errFamilyNotRegistered)
	manager, err := NewConfigManager(identityTestConfig("acme", "dep"), tc, nil, WithKeyFamily(family))
	require.NoError(t, err)
	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)

	names, err := family.ParentNames(ctx)
	require.NoError(t, err)
	require.Empty(t, names)

	store := mustStore(t, manager)
	for _, key := range []string{"rules.x", "rules.b", "rules.a", "rules.z", "rules.a.y", "services.s", "other"} {
		_, err := store.Put(ctx, key, []byte("{}"))
		require.NoError(t, err)
	}
	require.NoError(t, store.Delete(ctx, "rules.z"))
	names, err = family.ParentNames(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"a", "b", "x"}, names)
}

// At the longest prefix, a member with the longest name is stored, delivered,
// listed and read back. A longer name, which only a writer outside the family
// can store, is delivered but neither listed nor readable. Names warns about
// it as it does about a key with two tokens after the prefix.
//
// spec: config-manager / A registered key family is delivered to its owner
func TestKeyFamilyLongestMember(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()

	prefix := strings.Repeat("a", 255) + "." + strings.Repeat("b", 255)
	family, entries := collectingFamily(t, prefix)
	warnings := &skippedKeyWarnings{}
	manager, err := NewConfigManager(identityTestConfig("acme", "dep"), tc, slog.New(warnings), WithKeyFamily(family))
	require.NoError(t, err)
	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)

	longest, tooLong := strings.Repeat("n", 512), strings.Repeat("m", 513)
	require.NoError(t, family.Put(ctx, longest, []byte("v")))
	require.Equal(t, KeyFamilyEntry{Name: longest, Value: []byte("v"), Operation: KeyFamilyPut}, <-entries)
	_, err = mustStore(t, manager).Put(ctx, prefix+"."+tooLong, []byte("w"))
	require.NoError(t, err)
	require.Equal(t, KeyFamilyEntry{Name: tooLong, Value: []byte("w"), Operation: KeyFamilyPut}, <-entries)
	_, err = mustStore(t, manager).Put(ctx, prefix+".two.tokens", []byte("d"))
	require.NoError(t, err)

	names, err := family.Names(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{longest}, names)
	require.ElementsMatch(t, []string{prefix + "." + tooLong, prefix + ".two.tokens"}, warnings.snapshot())
	value, err := family.Get(ctx, longest)
	require.NoError(t, err)
	require.Equal(t, []byte("v"), value)
	_, err = family.Get(ctx, tooLong)
	require.True(t, errs.IsInvalid(err), "%v", err)
}
