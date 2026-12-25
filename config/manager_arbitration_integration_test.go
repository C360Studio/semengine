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

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/probe"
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
const storedValueRepair = "; correct the stored value or, if the file has this entry too and both versions are " +
	`semantic versions, set the file's "version" higher than the bucket's to push the file's settings, ` +
	"which can overwrite other stored settings too"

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
		require.JSONEq(t, `{"urls":["nats://prior.invalid:14222"],"jetstream":{"enabled":false,"max_memory":7}}`,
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
// newer file repairs an entry it has. It leaves one it lacks in the bucket, for the next Start to refuse.
//
// spec: config-manager / Stored service, component and model registry keys are checked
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

			next, err := NewConfigManager(arbitrationConfig("1.0.1", nil, nil), manager.natsClient, nil)
			require.NoError(t, err)
			err = next.Start(ctx)
			require.ErrorContains(t, err, "config keys not declared: "+key)
			require.ErrorContains(t, err, storedValueRepair)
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
