//go:build integration

package config

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/types"
)

// arbitrationConfig is a file configuration at version with the named services and components.
func arbitrationConfig(version string, services, components []string) *Config {
	cfg := identityTestConfig("acme", "dep")
	cfg.Version = version
	for _, name := range services {
		cfg.Services[name] = types.ServiceConfig{Enabled: true, Config: json.RawMessage(`{}`)}
	}
	for _, name := range components {
		cfg.Components[name] = types.ComponentConfig{Type: "input", Name: name, Enabled: true}
	}
	return cfg
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	t.Cleanup(cancel)
	return ctx
}

// sectionKeys returns the bucket's keys under services., components. and the version key.
func sectionKeys(entries map[string]string) []string {
	var keys []string
	for key := range entries {
		if strings.HasPrefix(key, "services.") || strings.HasPrefix(key, "components.") || key == "version" {
			keys = append(keys, key)
		}
	}
	return keys
}

// TestDeletedFileComponentStaysDeletedAtNextBoot: a component the file declares, deleted from the
// bucket at run time, is not brought back by the next boot of the same file at the same version,
// because a selected bucket's components replace the file's.
//
// spec: config-manager / Version arbitration selects one source for services and components
func TestDeletedFileComponentStaysDeletedAtNextBoot(t *testing.T) {
	tc := fixtureClient(t)
	ctx := testContext(t)
	file := func() *Config { return arbitrationConfig("1.0.0", nil, []string{"a", "b"}) }

	first, err := NewConfigManager(file(), tc, nil)
	require.NoError(t, err)
	require.NoError(t, first.Start(ctx))
	require.NoError(t, first.DeleteComponentFromKV(ctx, "a"))
	require.NoError(t, first.Stop(t.Context()))

	next, err := NewConfigManager(file(), tc, nil)
	require.NoError(t, err)
	require.NoError(t, next.Start(ctx))
	defer stopManager(t, next)

	components := next.GetConfig().Get().Components
	require.NotContains(t, components, "a", "a component deleted at run time must stay deleted at the next boot")
	require.Contains(t, components, "b")
}

// TestNameThatIsNotOneKeyTokenIsRefused: a service or component name that is not one NATS KV
// literal token after the space mapping is written as a key the watches and the sync never read
// back. Start refuses such a file name before it acquires the bucket, naming it, and the component
// writers refuse it before any write.
//
// spec: config-manager / Version arbitration selects one source for services and components
// spec: config-manager / Component writes are next-boot desired state
func TestNameThatIsNotOneKeyTokenIsRefused(t *testing.T) {
	for _, name := range []string{"a.b", "a*", ">"} {
		for _, section := range []string{"service", "component"} {
			t.Run(section+" "+name, func(t *testing.T) {
				tc := fixtureClient(t)
				ctx := testContext(t)
				var cfg *Config
				if section == "service" {
					cfg = arbitrationConfig("1.0.0", []string{name}, nil)
				} else {
					cfg = arbitrationConfig("1.0.0", nil, []string{name})
				}
				manager, err := NewConfigManager(cfg, tc, nil)
				require.NoError(t, err)

				err = manager.Start(ctx)
				require.Error(t, err, "a %s named %q must refuse Start", section, name)
				require.ErrorContains(t, err, name, "the refusal names the %s", section)

				// Refused before the bucket is acquired: no bucket, so no identity record.
				_, bucketErr := tc.GetKeyValueBucket(ctx, manager.bucketName)
				require.Error(t, bucketErr, "a refused name must be refused before the bucket is acquired")
			})
		}
	}

	// Two names that map to one key would overwrite each other in the bucket and in memory.
	for _, section := range []string{"service", "component"} {
		t.Run(section+" names sharing a key", func(t *testing.T) {
			tc := fixtureClient(t)
			ctx := testContext(t)
			names := []string{"a b", "a_b"}
			cfg := arbitrationConfig("1.0.0", nil, names)
			if section == "service" {
				cfg = arbitrationConfig("1.0.0", names, nil)
			}
			manager, err := NewConfigManager(cfg, tc, nil)
			require.NoError(t, err)

			err = manager.Start(ctx)
			require.Error(t, err)
			require.ErrorContains(t, err, `"a b"`)
			require.ErrorContains(t, err, `"a_b"`)
			_, bucketErr := tc.GetKeyValueBucket(ctx, manager.bucketName)
			require.Error(t, bucketErr, "a refused name must be refused before the bucket is acquired")
		})
	}

	t.Run("component writers", func(t *testing.T) {
		tc := fixtureClient(t)
		ctx := testContext(t)
		manager := newIdentityManager(t, tc, "acme", "dep")
		require.NoError(t, manager.Start(ctx))
		defer stopManager(t, manager)
		before := bucketEntries(t, ctx, tc, manager.bucketName)
		// The entry map alone cannot show a refused write: a put of components.a.b followed by its
		// delete leaves the same live keys. Every put and delete adds a message to the bucket's
		// stream, so its message count must not move either.
		bucket, err := tc.GetKeyValueBucket(ctx, manager.bucketName)
		require.NoError(t, err)
		status, err := bucket.Status(ctx)
		require.NoError(t, err)
		messagesBefore := status.Values()

		for _, name := range []string{"a.b", "a*", ">"} {
			err := manager.PutComponentToKV(ctx, name, types.ComponentConfig{Type: "input", Name: "udp", Enabled: true})
			require.Error(t, err, "PutComponentToKV(%q)", name)
			require.ErrorContains(t, err, name)
			err = manager.DeleteComponentFromKV(ctx, name)
			require.Error(t, err, "DeleteComponentFromKV(%q)", name)
			require.ErrorContains(t, err, name)
		}
		require.Equal(t, before, bucketEntries(t, ctx, tc, manager.bucketName),
			"a refused component name must not reach the bucket")
		status, err = bucket.Status(ctx)
		require.NoError(t, err)
		require.Equal(t, messagesBefore, status.Values(), "a refused component write must add no message to the bucket")

		// A space is mapped to '_' and is one token after the mapping: it is accepted.
		require.NoError(t, manager.PutComponentToKV(ctx, "a b", types.ComponentConfig{Type: "input", Name: "udp", Enabled: true}))
		_, err = mustStore(t, manager).Get(ctx, "components.a_b")
		require.NoError(t, err)
	})
}

// TestDeletingAFileComponentWithASpaceUpdatesMemory: a file component named with a space is
// stored under the mapped key, and deleting it by its file name removes it from the bucket and from
// GetConfig, under either spelling.
//
// spec: config-manager / Component writes are next-boot desired state
func TestDeletingAFileComponentWithASpaceUpdatesMemory(t *testing.T) {
	tc := fixtureClient(t)
	ctx := testContext(t)
	manager, err := NewConfigManager(arbitrationConfig("1.0.0", nil, []string{"a b"}), tc, nil)
	require.NoError(t, err)
	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)
	// Start names the component as its key does, the name every later boot reads back.
	require.Contains(t, manager.GetConfig().Get().Components, "a_b")

	require.NoError(t, manager.DeleteComponentFromKV(ctx, "a b"))
	_, err = mustStore(t, manager).Get(ctx, "components.a_b")
	require.Error(t, err, "the stored key must be deleted")
	components := manager.GetConfig().Get().Components
	require.NotContains(t, components, "a b", "a successful delete must update desired-state memory")
	require.NotContains(t, components, "a_b", "a successful delete must update desired-state memory")
}

// TestRecoveryFromAnInterruptedPush proves recovery from the leftovers a push interrupted after
// its first write can leave: the identity record and part of the services and components, with no
// version or the bucket's older one, since version is written last. It seeds that
// state through the KV API; driving the interruption itself would need fault injection.
//
// spec: config-manager / Version arbitration selects one source for services and components
func TestRecoveryFromAnInterruptedPush(t *testing.T) {
	for _, tt := range []struct {
		name          string
		storedVersion string // "" leaves no version key
	}{
		{name: "no version", storedVersion: ""},
		{name: "older version", storedVersion: "0.9.0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tc := fixtureClient(t)
			ctx := testContext(t)
			manager, err := NewConfigManager(arbitrationConfig("1.0.0", []string{"s1", "s2"}, []string{"c1", "c2"}), tc, nil)
			require.NoError(t, err)
			seedDeclaredIdentity(t, ctx, manager)
			putConfigValue(t, ctx, manager, "services.s1", types.ServiceConfig{Enabled: true, Config: json.RawMessage(`{}`)})
			putConfigValue(t, ctx, manager, "components.c1", types.ComponentConfig{Type: "input", Name: "c1", Enabled: true})
			if tt.storedVersion != "" {
				putConfigValue(t, ctx, manager, "version", tt.storedVersion)
			}

			require.NoError(t, manager.Start(ctx))
			defer stopManager(t, manager)

			got := manager.GetConfig().Get()
			require.ElementsMatch(t, []string{"s1", "s2"}, mapNames(got.Services))
			require.ElementsMatch(t, []string{"c1", "c2"}, mapNames(got.Components))

			entries := bucketEntries(t, ctx, tc, manager.bucketName)
			require.ElementsMatch(t,
				[]string{"services.s1", "services.s2", "components.c1", "components.c2", "version"},
				sectionKeys(entries), "the bucket holds the full push")
			require.Equal(t, `"1.0.0"`, entries["version"], "the bucket holds the file's version")
		})
	}
}

func mapNames[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	return names
}

// TestPushWritesVersionLast: after a successful push, the revision of version is greater than the
// revision of every other key the push wrote, so a push interrupted after its first write leaves
// the bucket's old version.
//
// spec: config-manager / Version arbitration selects one source for services and components
func TestPushWritesVersionLast(t *testing.T) {
	tc := fixtureClient(t)
	ctx := testContext(t)
	manager, err := NewConfigManager(arbitrationConfig("1.0.0", []string{"s1", "s2"}, []string{"c1", "c2"}), tc, nil)
	require.NoError(t, err)
	require.NoError(t, manager.Start(ctx)) // a first boot pushes the file
	defer stopManager(t, manager)

	store := directKVStore(t, ctx, manager)
	keys, err := store.Keys(ctx)
	require.NoError(t, err)
	version, err := store.Get(ctx, "version")
	require.NoError(t, err)
	var compared []string
	for _, key := range keys {
		if key == "version" || key == platformIdentityKVKey {
			continue
		}
		entry, err := store.Get(ctx, key)
		require.NoError(t, err)
		require.Less(t, entry.Revision, version.Revision, "%s was written after version", key)
		compared = append(compared, key)
	}
	// The comparison ran over a full push.
	require.Subset(t, compared, []string{"services.s1", "services.s2", "components.c1", "components.c2", "platform"})
}

// bootOnce starts a Manager with cfg, stops it, which joins the watches that share its log, and
// returns its effective configuration.
func bootOnce(t *testing.T, ctx context.Context, tc *natsclient.Client, cfg *Config, logger *slog.Logger) *Config {
	t.Helper()
	manager, err := NewConfigManager(cfg, tc, logger)
	require.NoError(t, err)
	require.NoError(t, manager.Start(ctx))
	require.NoError(t, manager.Stop(ctx))
	return manager.GetConfig().Get()
}

// TestNewerFileRemovesEntriesItLacks: a service, a component and the model registry taken out of the
// file are gone from the boot that pushes it and from the next one at the same version.
//
// spec: config-manager / A newer file removes the stored entries it lacks
func TestNewerFileRemovesEntriesItLacks(t *testing.T) {
	tc := fixtureClient(t)
	ctx := testContext(t)
	full := arbitrationConfig("3.0.0", []string{"s1", "s2"}, []string{"a", "b"})
	full.ModelRegistry = storedRegistry()
	require.NotNil(t, bootOnce(t, ctx, tc, full, nil).ModelRegistry)

	for _, boot := range []string{"the boot that pushes", "the next boot"} {
		got := bootOnce(t, ctx, tc, arbitrationConfig("3.1.0", []string{"s1"}, []string{"a"}), nil)
		require.Equal(t, []string{"s1"}, mapNames(got.Services), boot)
		require.Equal(t, []string{"a"}, mapNames(got.Components), boot)
		require.Nil(t, got.ModelRegistry, boot)
	}
}

// TestNewerFileRemovesARuntimeComponent: a component added at run time and not written to the file
// goes with the next newer file, and does not come back.
//
// spec: config-manager / A newer file removes the stored entries it lacks
func TestNewerFileRemovesARuntimeComponent(t *testing.T) {
	tc := fixtureClient(t)
	ctx := testContext(t)
	manager, err := NewConfigManager(arbitrationConfig("1.0.0", nil, []string{"a"}), tc, nil)
	require.NoError(t, err)
	require.NoError(t, manager.Start(ctx))
	require.NoError(t, manager.PutComponentToKV(ctx, "runtime", types.ComponentConfig{Type: "input", Name: "udp", Enabled: true}))
	require.NoError(t, manager.Stop(ctx))

	for _, boot := range []string{"the boot that pushes", "the next boot"} {
		got := bootOnce(t, ctx, tc, arbitrationConfig("1.1.0", nil, []string{"a"}), nil)
		require.Equal(t, []string{"a"}, mapNames(got.Components), boot)
	}
}

// TestNewerFileKeepsKeysABootDoesNotRead: a newer file's push leaves keys that are not a service, a
// component or the model registry to whoever wrote them, a key family no one registered among them.
//
// spec: config-manager / A newer file removes the stored entries it lacks
func TestNewerFileKeepsKeysABootDoesNotRead(t *testing.T) {
	tc := fixtureClient(t)
	ctx := testContext(t)
	manager, err := NewConfigManager(arbitrationConfig("1.1.0", nil, []string{"a"}), tc, nil)
	require.NoError(t, err)
	seedDeclaredIdentity(t, ctx, manager)
	putConfigValue(t, ctx, manager, "version", "1.0.0")
	store := directKVStore(t, ctx, manager)
	revisions := make(map[string]uint64)
	for _, key := range []string{
		"rules.a.x", "nats.x", "model_registry.x", "components.a.b", "services.a.b", "components", "services", "unknown",
	} {
		revisions[key], err = store.Put(ctx, key, []byte(`{"kept":true}`))
		require.NoError(t, err)
	}

	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)
	for key, revision := range revisions {
		entry, err := store.Get(ctx, key)
		require.NoError(t, err, key)
		require.Equal(t, revision, entry.Revision, key)
		require.Equal(t, `{"kept":true}`, string(entry.Value), key)
	}
}

// TestFileThatIsNotNewerRemovesNothing: a boot that selects the bucket keeps a stored component the
// file lacks.
//
// spec: config-manager / A newer file removes the stored entries it lacks
func TestFileThatIsNotNewerRemovesNothing(t *testing.T) {
	for _, version := range []string{"1.0.0", "0.9.0"} {
		t.Run(version, func(t *testing.T) {
			tc := fixtureClient(t)
			ctx := testContext(t)
			bootOnce(t, ctx, tc, arbitrationConfig("1.0.0", nil, []string{"a", "b"}), nil)

			manager, err := NewConfigManager(arbitrationConfig(version, nil, []string{"a"}), tc, nil)
			require.NoError(t, err)
			require.NoError(t, manager.Start(ctx))
			defer stopManager(t, manager)
			require.Contains(t, manager.GetConfig().Get().Components, "b")
			require.Contains(t, bucketEntries(t, ctx, tc, manager.bucketName), "components.b")
		})
	}
}

// TestMalformedVersionRemovesNothing: a version that is not three plain numbers, in the file or in the
// bucket, cannot make the file newer. The boot runs the stored entries, writes and removes none of them,
// and logs the version it cannot compare.
//
// spec: config-manager / Versions compare as semantic versions
// spec: config-manager / A newer file removes the stored entries it lacks
func TestMalformedVersionRemovesNothing(t *testing.T) {
	for _, tt := range []struct{ stored, file, malformed string }{
		{"1.0.0", "2.0.-1", "2.0.-1"},
		{"1.0.0", "2.+1.0", "2.+1.0"},
		{"1.0.0", "2.01.0", "2.01.0"},
		{"1.0.0", "2026.01.05", "2026.01.05"},
		{"1.0.0", "latest", "latest"},
		{"1.0.-1", "1.0.0", "1.0.-1"},
		{"1.00.0", "1.1.0", "1.00.0"},
		{"latest", "1.0.0", "latest"},
	} {
		t.Run(tt.stored+" to "+tt.file, func(t *testing.T) {
			tc := fixtureClient(t)
			ctx := testContext(t)
			log := &bytes.Buffer{}
			manager, err := NewConfigManager(arbitrationConfig(tt.file, nil, []string{"a"}), tc, slog.New(slog.NewTextHandler(log, nil)))
			require.NoError(t, err)
			seedDeclaredIdentity(t, ctx, manager)
			putConfigValue(t, ctx, manager, "version", tt.stored)
			putConfigValue(t, ctx, manager, "services.s", types.ServiceConfig{Enabled: true, Config: json.RawMessage(`{}`)})
			putConfigValue(t, ctx, manager, "components.runtime", types.ComponentConfig{Type: "input", Name: "udp", Enabled: true})
			putConfigValue(t, ctx, manager, "model_registry", storedRegistry())
			before := bucketRevisions(t, ctx, manager)

			require.NoError(t, manager.Start(ctx))
			// Stop joins the watches, which share the log.
			require.NoError(t, manager.Stop(ctx))

			require.Equal(t, before, bucketRevisions(t, ctx, manager), "no stored key may be written or removed")
			got := manager.GetConfig().Get()
			require.Equal(t, []string{"runtime"}, mapNames(got.Components))
			require.Equal(t, []string{"s"}, mapNames(got.Services))
			require.NotNil(t, got.ModelRegistry)
			require.NotContains(t, log.String(), "Removing")
			require.Regexp(t, `level=WARN .*Failed to compare versions.*`+regexp.QuoteMeta(tt.malformed), log.String())
		})
	}
}

// bucketRevisions returns the revision of every key in the manager's bucket.
func bucketRevisions(t *testing.T, ctx context.Context, manager *Manager) map[string]uint64 {
	t.Helper()
	store := directKVStore(t, ctx, manager)
	keys, err := store.Keys(ctx)
	require.NoError(t, err)
	revisions := make(map[string]uint64, len(keys))
	for _, key := range keys {
		entry, err := store.Get(ctx, key)
		require.NoError(t, err)
		revisions[key] = entry.Revision
	}
	return revisions
}

// TestNewerFileNamesWhatItRemoves: the boot that removes entries logs one warning naming all of them,
// the bucket and both versions, and none of their values, which can hold a secret. A boot that removes
// nothing logs no such warning, whether it pushes or not.
//
// spec: config-manager / Removals are logged first and a failed one stops Start
func TestNewerFileNamesWhatItRemoves(t *testing.T) {
	tc := fixtureClient(t)
	ctx := testContext(t)
	full := arbitrationConfig("1.0.0", []string{"gone"}, []string{"a", "gone"})
	full.Services["gone"] = types.ServiceConfig{Enabled: true, Config: json.RawMessage(`{"password":"secret"}`)}
	bootOnce(t, ctx, tc, full, nil)

	warnings := func(version string) []string {
		log := &bytes.Buffer{}
		bootOnce(t, ctx, tc, arbitrationConfig(version, nil, []string{"a"}), slog.New(slog.NewTextHandler(log, nil)))
		require.NotContains(t, log.String(), "secret")
		return regexp.MustCompile(`(?m)^.*level=WARN.*(?:\.gone|[Rr]emov).*$`).FindAllString(log.String(), -1)
	}

	removed := warnings("1.1.0")
	require.Len(t, removed, 1)
	bucket, err := BucketName("acme", "dep")
	require.NoError(t, err)
	for _, want := range []string{"services.gone", "components.gone", bucket, "1.0.0", "1.1.0"} {
		require.Contains(t, removed[0], want)
	}
	require.Empty(t, warnings("1.1.0"), "the next boot with that file removes nothing")
	require.Empty(t, warnings("1.2.0"), "a newer file that lacks nothing removes nothing")
}

// TestOlderFileWarningSaysWhatANewerFileRemoves: an operator who reads that the file is older is told,
// before raising its version, which stored entries the raised file would remove.
func TestOlderFileWarningSaysWhatANewerFileRemoves(t *testing.T) {
	tc := fixtureClient(t)
	ctx := testContext(t)
	bootOnce(t, ctx, tc, arbitrationConfig("1.2.0", nil, []string{"a", "stored"}), nil)

	log := &bytes.Buffer{}
	bootOnce(t, ctx, tc, arbitrationConfig("1.1.0", nil, []string{"a"}), slog.New(slog.NewTextHandler(log, nil)))

	warnings := regexp.MustCompile(`(?m)^.*level=WARN.*older than KV.*$`).FindAllString(log.String(), -1)
	require.Len(t, warnings, 1)
	for _, want := range []string{
		"file_version=1.1.0", "kv_version=1.2.0",
		"raise its version above the stored one",
		"copy in any stored entries you want to keep",
		"removes the stored services, components and model registry it lacks",
	} {
		require.Contains(t, warnings[0], want)
	}
}

// TestFailedRemovalStopsStart: a push whose second removal the server refuses fails Start, naming the
// key, after the warning that names both, and leaves the stored version, so the next boot with the same
// file completes the push. A denied delete ends only at the KV call's own timeout.
//
// spec: config-manager / Removals are logged first and a failed one stops Start
func TestFailedRemovalStopsStart(t *testing.T) {
	ctx := testContext(t)
	denied, free := deniedPublishClient(t, ctx, "$KV.*.components.stuck")
	bootOnce(t, ctx, free, arbitrationConfig("1.0.0", nil, []string{"a", "gone", "stuck"}), nil)
	newer := func() *Config { return arbitrationConfig("1.1.0", nil, []string{"a"}) }

	log := &bytes.Buffer{}
	manager, err := NewConfigManager(newer(), denied, slog.New(slog.NewTextHandler(log, nil)))
	require.NoError(t, err)
	require.ErrorContains(t, manager.Start(ctx), "components.stuck", "a refused removal must fail Start")
	require.Regexp(t, `level=WARN .*components\.gone.*components\.stuck`, log.String())
	stored := bucketEntries(t, ctx, free, manager.bucketName)
	require.Equal(t, `"1.0.0"`, stored["version"], "a push that did not finish must leave the stored version")
	require.NotContains(t, stored, "components.gone", "the removal before the refused one was made")
	require.Contains(t, stored, "components.stuck")

	require.Equal(t, []string{"a"}, mapNames(bootOnce(t, ctx, free, newer(), nil).Components))
	stored = bucketEntries(t, ctx, free, manager.bucketName)
	require.Equal(t, `"1.1.0"`, stored["version"])
	require.NotContains(t, stored, "components.stuck")
}

// TestNewerFileRemovesBeforeItWritesTheVersion: in the bucket's stream a removal comes after every
// other write of the push and before version, so a push cut short before it writes version leaves the
// old one, and the next boot with the same file repeats it.
//
// spec: config-manager / A push writes the version last
func TestNewerFileRemovesBeforeItWritesTheVersion(t *testing.T) {
	tc := fixtureClient(t)
	ctx := testContext(t)
	bootOnce(t, ctx, tc, arbitrationConfig("1.0.0", []string{"s"}, []string{"a", "gone"}), nil)
	manager, err := NewConfigManager(arbitrationConfig("1.1.0", []string{"s"}, []string{"a"}), tc, nil)
	require.NoError(t, err)
	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)

	bucket := directBucket(t, ctx, manager)
	history, err := bucket.History(ctx, "components.gone")
	require.NoError(t, err)
	removal := history[len(history)-1]
	require.Equal(t, jetstream.KeyValueDelete, removal.Operation())
	for _, key := range []string{"services.s", "components.a", "platform", "nats"} {
		entry, err := bucket.Get(ctx, key)
		require.NoError(t, err)
		require.Less(t, entry.Revision(), removal.Revision(), "%s was written after the removal", key)
	}
	version, err := bucket.Get(ctx, "version")
	require.NoError(t, err)
	require.Equal(t, `"1.1.0"`, string(version.Value()))
	require.Greater(t, version.Revision(), removal.Revision(), "version was written before the removal")
}

// TestMalformedStoredServiceFailsStart: a selected bucket holding a services.* entry that does not
// decode fails Start, naming the key, instead of dropping the service from the effective
// configuration. The failed Start arms no writer.
//
// spec: config-manager / Start fails closed on the bucket it cannot use
func TestMalformedStoredServiceFailsStart(t *testing.T) {
	tc := fixtureClient(t)
	ctx := testContext(t)
	manager, err := NewConfigManager(arbitrationConfig("1.0.0", []string{"metrics"}, nil), tc, nil)
	require.NoError(t, err)
	seedDeclaredIdentity(t, ctx, manager)
	putConfigValue(t, ctx, manager, "version", "1.0.0")
	putConfigValue(t, ctx, manager, "services.metrics", map[string]any{"enabled": true, "name": "m"})

	err = manager.Start(ctx)
	require.Error(t, err, "a stored service that does not decode must fail Start")
	require.ErrorContains(t, err, "services.metrics")
	require.ErrorIs(t, manager.PutComponentToKV(ctx, "c", types.ComponentConfig{Type: "input", Name: "udp", Enabled: true}),
		errBucketNotAcquired, "a failed Start arms no writer")
}

// TestStoredNATSTokenFailsStart: a selected bucket's nats value that sets a key configuration
// loading refuses fails Start, naming it, in any letter case.
//
// spec: config-manager / Start fails closed on the bucket it cannot use
func TestStoredNATSTokenFailsStart(t *testing.T) {
	for _, key := range []string{"token", "Token"} {
		t.Run(key, func(t *testing.T) {
			tc := fixtureClient(t)
			ctx := testContext(t)
			manager, err := NewConfigManager(arbitrationConfig("1.0.0", nil, nil), tc, nil)
			require.NoError(t, err)
			seedDeclaredIdentity(t, ctx, manager)
			putConfigValue(t, ctx, manager, "version", "1.0.0")
			putConfigValue(t, ctx, manager, "nats", map[string]any{key: "secret"})

			err = manager.Start(ctx)
			require.Error(t, err, "a stored nats %s must fail Start", key)
			require.ErrorContains(t, err, "nats.token")
		})
	}
}

// startWithStoredNATS starts a Manager whose file has the given version and priorNATS, over a bucket
// at version 1.0.0 whose nats key holds exactly the given bytes. A Manager that started is stopped
// when the test ends.
func startWithStoredNATS(t *testing.T, fileVersion, nats string) (*Manager, error) {
	t.Helper()
	ctx := testContext(t)
	cfg := arbitrationConfig(fileVersion, nil, nil)
	cfg.NATS = priorNATS()
	return startOverStoredValue(t, ctx, cfg, "nats", nats)
}

// startOverStoredValue starts a Manager with the given file configuration over a bucket at version
// 1.0.0 whose key holds exactly the given bytes. A Manager that started is stopped when the test ends.
func startOverStoredValue(t *testing.T, ctx context.Context, cfg *Config, key, value string) (*Manager, error) {
	t.Helper()
	manager, err := NewConfigManager(cfg, fixtureClient(t), nil)
	require.NoError(t, err)
	seedDeclaredIdentity(t, ctx, manager)
	putConfigValue(t, ctx, manager, "version", "1.0.0")
	_, err = directKVStore(t, ctx, manager).Put(ctx, key, []byte(value))
	require.NoError(t, err)
	err = manager.Start(ctx)
	if err == nil {
		t.Cleanup(func() { stopManager(t, manager) })
	}
	return manager, err
}

// storedValueRepair is the end of Start's error on a stored value it cannot apply.
const storedValueRepair = "; correct the stored value or, if both versions are semantic versions, " +
	`set the file's "version" higher than the bucket's: that replaces the stored settings with the file's ` +
	"and removes the stored services, components and model registry the file does not have"

// TestStoredUndeclaredNATSKeyFailsStart: a selected bucket's nats value that sets a key a document's
// nats section may not set fails Start, naming the key and both repairs, and changes nothing. A newer
// file is the second repair: its nats value overwrites the stored one.
//
// spec: config-manager / Start fails closed on a stored value it cannot use
func TestStoredUndeclaredNATSKeyFailsStart(t *testing.T) {
	for _, tc := range refusedNATSValues {
		t.Run(tc.name, func(t *testing.T) {
			manager, err := startWithStoredNATS(t, "1.0.0", tc.value)
			require.ErrorContains(t, err, tc.want)
			require.ErrorContains(t, err, storedValueRepair)
			require.Equal(t, priorNATS(), manager.GetConfig().Get().NATS)
		})
	}

	t.Run("a newer file overwrites it", func(t *testing.T) {
		manager, err := startWithStoredNATS(t, "1.0.1", `{"urls":["nats://new.invalid:14222"],"extra":1}`)
		require.NoError(t, err)
		store, err := manager.natsClient.GetKeyValueBucket(t.Context(), manager.bucketName)
		require.NoError(t, err)
		entry, err := store.Get(t.Context(), "nats")
		require.NoError(t, err)
		require.JSONEq(t, `{"jetstream":{"enabled":false,"max_memory":7}}`,
			string(entry.Value()))
	})
}

// TestStartAppliesTheCheckedNATSValue: what Start applies from a selected bucket is the nats value it
// checked, over the file's settings.
//
// spec: config-manager / Start fails closed on a stored value it cannot use
func TestStartAppliesTheCheckedNATSValue(t *testing.T) {
	for _, tc := range appliedNATSValues {
		t.Run(tc.name, func(t *testing.T) {
			manager, err := startWithStoredNATS(t, "1.0.0", tc.value)
			require.NoError(t, err)
			require.Equal(t, tc.want, manager.GetConfig().Get().NATS)
		})
	}
}

// TestStoredUndeclaredKeyFailsStart: a selected bucket's service, component or model registry value that sets a
// key a document may not set there fails Start, naming the key and both repairs, and changes nothing. A
// newer file is the second repair: it overwrites an entry it has and removes one it lacks.
//
// spec: config-manager / Stored service, component and model registry keys are checked
// spec: config-manager / A stored value Start cannot apply names its repair
func TestStoredUndeclaredKeyFailsStart(t *testing.T) {
	file := func(version string) *Config {
		cfg := arbitrationConfig(version, nil, nil)
		priorEntries(cfg)
		return cfg
	}
	for _, tc := range refusedStoredValues {
		t.Run(tc.name, func(t *testing.T) {
			manager, err := startOverStoredValue(t, testContext(t), file("1.0.0"), tc.key, tc.value)
			require.ErrorContains(t, err, tc.want)
			require.ErrorContains(t, err, storedValueRepair)
			require.Equal(t, file("").Services, manager.GetConfig().Get().Services)
			require.Equal(t, file("").Components, manager.GetConfig().Get().Components)
			require.Equal(t, file("").ModelRegistry, manager.GetConfig().Get().ModelRegistry)
		})
	}

	for key, value := range map[string]string{
		"components.udp": `{"type":"input","name":"new","confg":{}}`,
		"model_registry": `{"endpoint":{}}`,
	} {
		t.Run("a newer file overwrites "+key, func(t *testing.T) {
			ctx := testContext(t)
			manager, err := startOverStoredValue(t, ctx, file("1.0.1"), key, value)
			require.NoError(t, err)
			entry := bucketEntries(t, ctx, manager.natsClient, manager.bucketName)[key]
			require.Contains(t, entry, "prior")
			require.NotContains(t, entry, "confg")
			require.NotContains(t, entry, `"endpoint"`)
		})

		t.Run("a newer file without "+key, func(t *testing.T) {
			ctx := testContext(t)
			manager, err := startOverStoredValue(t, ctx, arbitrationConfig("1.0.1", nil, nil), key, value)
			require.NoError(t, err)
			require.NoError(t, manager.Stop(ctx))

			got := bootOnce(t, ctx, manager.natsClient, arbitrationConfig("1.0.1", nil, nil), nil)
			require.Empty(t, got.Components)
			require.Nil(t, got.ModelRegistry)
		})
	}

	// Values refused for another reason than a key name the same repair: a service entry, which checks its
	// own keys, and values that decode but do not pass validation.
	for _, tc := range []struct{ name, key, value, want string }{
		{"service", "services.metrics", `{"enable":true}`, `apply stored "services.metrics"`},
		{"invalid component", "components.udp", `{"type":"bogus","name":"new","enabled":true}`, "udp"},
		{"invalid registry", "model_registry", `{` + registryEndpoints + `,"defaults":{"model":"missing"}}`, "missing"},
	} {
		t.Run("repair of a stored "+tc.name, func(t *testing.T) {
			_, err := startOverStoredValue(t, testContext(t), file("1.0.0"), tc.key, tc.value)
			require.ErrorContains(t, err, tc.want)
			require.ErrorContains(t, err, storedValueRepair)
		})
	}

	t.Run("a key without a name has neither repair", func(t *testing.T) {
		_, err := startOverStoredValue(t, testContext(t), file("1.0.0"), "components", `{}`)
		require.ErrorContains(t, err, "invalid component key format")
		require.NotContains(t, err.Error(), "correct the stored value")
	})
}

// TestStartAppliesTheCheckedValue: what Start applies from a selected bucket is the service, component or model
// registry value it checked.
//
// spec: config-manager / Stored service, component and model registry keys are checked
func TestStartAppliesTheCheckedValue(t *testing.T) {
	for _, tc := range appliedStoredValues {
		t.Run(tc.name, func(t *testing.T) {
			manager, err := startOverStoredValue(t, testContext(t), arbitrationConfig("1.0.0", nil, nil), tc.key, tc.value)
			require.NoError(t, err)
			assertStoredValueApplied(t, tc, manager.GetConfig().Get())
		})
	}
}

// TestPushEncodingFailureFailsStart: a push whose value cannot be encoded fails Start, naming the
// entry, and writes nothing the push would have written. encoding/json refuses to marshal a
// json.RawMessage that is not valid JSON; this test drives that refusal. The driver is a service,
// not a component: Start validates the whole effective configuration when it applies the platform
// identity, before arbitration, and that validation decodes each component's config, so a
// component whose config is "{" fails Start there and never reaches the push. A service's config
// is not decoded by validation, so it reaches the push, which must fail Start rather than log the
// marshal error, return nil, and leave version and the services written before it in the bucket.
//
// spec: config-manager / Start fails closed on the bucket it cannot use
func TestPushEncodingFailureFailsStart(t *testing.T) {
	broken := func(version string) *Config {
		cfg := arbitrationConfig(version, []string{"s1"}, []string{"good"})
		cfg.Services["broken"] = types.ServiceConfig{Enabled: true, Config: json.RawMessage("{")}
		return cfg
	}
	_, marshalErr := json.Marshal(broken("1.0.0").Services["broken"])
	require.Error(t, marshalErr, "precondition: encoding/json refuses the broken service")

	t.Run("first boot", func(t *testing.T) {
		tc := fixtureClient(t)
		ctx := testContext(t)
		manager, err := NewConfigManager(broken("1.0.0"), tc, nil)
		require.NoError(t, err)

		err = manager.Start(ctx)
		require.Error(t, err)
		require.ErrorContains(t, err, "broken")
		// Refused before the bucket is acquired: no bucket, so no identity record either.
		_, bucketErr := tc.GetKeyValueBucket(ctx, manager.bucketName)
		require.Error(t, bucketErr, "a push that cannot encode a value must be refused before the bucket is acquired")
	})

	t.Run("newer file", func(t *testing.T) {
		tc := fixtureClient(t)
		ctx := testContext(t)
		first, err := NewConfigManager(arbitrationConfig("1.0.0", []string{"s1"}, []string{"good"}), tc, nil)
		require.NoError(t, err)
		require.NoError(t, first.Start(ctx))
		require.NoError(t, first.Stop(t.Context()))
		before := bucketEntries(t, ctx, tc, first.bucketName)

		newer, err := NewConfigManager(broken("2.0.0"), tc, nil)
		require.NoError(t, err)
		err = newer.Start(ctx)
		require.Error(t, err)
		require.ErrorContains(t, err, "broken")
		require.Equal(t, before, bucketEntries(t, ctx, tc, newer.bucketName),
			"a newer file's push that cannot encode a value leaves the bucket unchanged")
	})
}

// TestStartIgnoresKeysBesideASingleKeySection: a key that adds a name to nats or model_registry is not
// the Manager's, so Start applies none of its value, whatever it holds, and warns naming the key.
//
// spec: config-manager / Start fails closed on a stored value it cannot use
func TestStartIgnoresKeysBesideASingleKeySection(t *testing.T) {
	for _, tc := range []struct{ name, key, value string }{
		{"nats settings", "nats.anything", `{"urls":["nats://other.invalid:14222"],"token":"secret"}`},
		{"nats malformed", "nats.anything", `{`},
		{"nats empty", "nats.anything", ``},
		{"registry", "model_registry.anything", `{` + registryEndpoints + `,"defaults":{"model":"e"}}`},
		{"registry malformed", "model_registry.anything", `{`},
		{"registry empty", "model_registry.anything", ``},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := testContext(t)
			file := arbitrationConfig("1.0.0", nil, nil)
			priorEntries(file)
			wantNATS, wantRegistry := file.Clone().NATS, file.Clone().ModelRegistry
			log := &bytes.Buffer{}
			manager, err := NewConfigManager(file, fixtureClient(t), slog.New(slog.NewTextHandler(log, nil)))
			require.NoError(t, err)
			seedDeclaredIdentity(t, ctx, manager)
			putConfigValue(t, ctx, manager, "version", "1.0.0")
			_, err = directKVStore(t, ctx, manager).Put(ctx, tc.key, []byte(tc.value))
			require.NoError(t, err)

			require.NoError(t, manager.Start(ctx))
			// Stop joins the watches, which share the log.
			require.NoError(t, manager.Stop(ctx))

			require.Equal(t, wantNATS, manager.GetConfig().Get().NATS)
			require.Equal(t, wantRegistry, manager.GetConfig().Get().ModelRegistry)
			require.Regexp(t, `level=WARN .* key=`+regexp.QuoteMeta(tc.key)+`\b`, log.String())
			require.NotContains(t, log.String(), "secret")
		})
	}
}
