//go:build integration

package config

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/natsclient"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semengine/types"
)

// acquireAndPublish gives a manager a live bucket without running Start, for
// tests that drive an exported writer directly. Start itself publishes only
// after every step that can refuse has passed, so a test that wants
// an armed writer says so explicitly rather than relying on acquisition
// arming it.
func acquireAndPublish(t *testing.T, ctx context.Context, manager *Manager) {
	t.Helper()
	kv, kvStore, err := manager.acquireBucket(ctx)
	require.NoError(t, err)
	manager.publishBucket(kv, kvStore)
}

// mustBucket returns a started manager's acquired KV handle.
func mustBucket(t *testing.T, manager *Manager) jetstream.KeyValue {
	t.Helper()
	kv, err := manager.bucket()
	require.NoError(t, err)
	return kv
}

// mustStore returns a started manager's acquired KVStore.
func mustStore(t *testing.T, manager *Manager) *natsclient.KVStore {
	t.Helper()
	kvStore, err := manager.store()
	require.NoError(t, err)
	return kvStore
}

// suffixedID matches an identifier the framework minted: a stem, a separator,
// and exactly six lowercase hex bytes (ADR-104).
var suffixedID = regexp.MustCompile(`^[a-z0-9][a-zA-Z0-9_-]*-[0-9a-f]{6}$`)

func identityTestConfig(org, id string) *Config {
	return &Config{
		Version:    "1.0.0",
		Platform:   PlatformConfig{Org: org, ID: id, Type: "test"},
		Services:   make(types.ServiceConfigs),
		Components: make(ComponentConfigs),
	}
}

func mustBucketName(t *testing.T, org, stem string) string {
	t.Helper()
	name, err := BucketName(org, stem)
	require.NoError(t, err)
	return name
}

func newIdentityManager(t *testing.T, tc *natsclient.Client, org, id string) *Manager {
	t.Helper()
	manager, err := NewConfigManager(identityTestConfig(org, id), tc, nil)
	require.NoError(t, err)
	return manager
}

// readIdentityRecord reads the durable identity record straight from KV, the
// way an adopter without Go bindings must (ADR-104 cross-repo contract).
func readIdentityRecord(t *testing.T, ctx context.Context, manager *Manager) platformIdentityRecord {
	t.Helper()
	entry, err := mustStore(t, manager).Get(ctx, platformIdentityKVKey)
	require.NoError(t, err)
	var record platformIdentityRecord
	require.NoError(t, json.Unmarshal(entry.Value, &record))
	return record
}

// directKVStore opens the manager's configuration bucket independently of the
// manager's lifecycle. The constructor performs no I/O (it has no context to do
// it under), so a manager has no bucket until Start acquires one, and a test
// that seeds the bucket BEFORE Start opens it itself.
func directKVStore(t *testing.T, ctx context.Context, manager *Manager) *natsclient.KVStore {
	t.Helper()
	return manager.natsClient.NewKVStore(directBucket(t, ctx, manager))
}

// directBucket is directKVStore's raw handle. A test that inspects the bucket
// after a REFUSED Start must use this: the manager publishes its own handles
// only on success, so reading through the manager would (rightly) report
// errBucketNotAcquired.
func directBucket(t *testing.T, ctx context.Context, manager *Manager) jetstream.KeyValue {
	t.Helper()
	kv, err := manager.natsClient.CreateKeyValueBucket(ctx, jetstream.KeyValueConfig{
		Bucket:      manager.bucketName,
		Description: "SemEngine runtime configuration",
		History:     5,
	})
	require.NoError(t, err)
	return kv
}

func seedIdentityRecord(t *testing.T, ctx context.Context, manager *Manager, record platformIdentityRecord) {
	t.Helper()
	data, err := json.Marshal(record)
	require.NoError(t, err)
	_, err = directKVStore(t, ctx, manager).Create(ctx, platformIdentityKVKey, data)
	require.NoError(t, err)
}

// seedDeclaredIdentity records, unsuffixed, the identity a manager's own
// configuration declares. Tests that fabricate an "already configured" bucket
// need it: since ADR-104 a bucket holding configuration and no identity record
// is refused as predating identity minting, which is the whole point of the
// third branch.
func seedDeclaredIdentity(t *testing.T, ctx context.Context, manager *Manager) {
	t.Helper()
	declared := manager.GetConfig().Get().Platform
	seedIdentityRecord(t, ctx, manager, platformIdentityRecord{
		Org: declared.Org, Stem: declared.ID, ID: declared.ID,
	})
}

// TestConfigManagerFirstBootMintsPlatformIdentity pins ADR-104 decisions 1-3 on
// a genuine first boot: the entropy suffix is minted, the record carries
// exactly org/stem/id, the effective configuration adopts the suffixed value,
// the published `platform` mirror carries it too, and the boot is STILL treated
// as a first boot — the identity record is not configuration, so it must not
// flip first-boot detection and skip the initial PushToKV.
func TestConfigManagerFirstBootMintsPlatformIdentity(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	manager := newIdentityManager(t, tc, "acme", "dep")
	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)

	record := readIdentityRecord(t, ctx, manager)
	require.Equal(t, "acme", record.Org)
	require.Equal(t, "dep", record.Stem)
	require.Regexp(t, suffixedID, record.ID)
	require.Equal(t, "dep", record.ID[:len("dep")])

	// Exactly three fields — the record shape is a cross-repo contract.
	entry, err := mustStore(t, manager).Get(ctx, platformIdentityKVKey)
	require.NoError(t, err)
	var fields map[string]any
	require.NoError(t, json.Unmarshal(entry.Value, &fields))
	require.ElementsMatch(t, []string{"org", "stem", "id"}, mapKeys(fields))

	require.Equal(t, record.ID, manager.GetConfig().Get().Platform.ID,
		"the effective configuration must carry the minted identifier")

	// First boot still pushed the file configuration, mirror included.
	platformEntry, err := mustStore(t, manager).Get(ctx, "platform")
	require.NoError(t, err, "a genuine first boot must still push the file configuration to KV")
	var mirrored PlatformConfig
	require.NoError(t, json.Unmarshal(platformEntry.Value, &mirrored))
	require.Equal(t, record.ID, mirrored.ID, "the published platform mirror carries the effective identifier")
}

func mapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// TestConfigManagerAdoptsPersistedPlatformIdentity pins the adopt branch: a
// later boot or a co-process takes the recorded identifier when the file
// declares the record's STEM, and refuses otherwise — a different identifier, a
// different organization, or the minted identifier itself (which is not a
// declarable value; see TestFileDeclaringTheMintedIdentifierIsRefusedWithGuidance).
//
// The bucket is named by the declared pair, so the record is seeded into the
// bucket the DECLARING manager names: a record for another pair can reach it
// only through an alias (`_` is legal inside both parts) or by hand, and this
// org/stem compare is what refuses it.
func TestConfigManagerAdoptsPersistedPlatformIdentity(t *testing.T) {
	cases := []struct {
		name      string
		fileOrg   string
		fileID    string
		wantID    string
		wantError string
	}{
		{name: "file declares the stem", fileOrg: "acme", fileID: "dep", wantID: "dep-7f3a9c"},
		{name: "file declares the minted identifier", fileOrg: "acme", fileID: "dep-7f3a9c", wantError: "declare the stem"},
		{name: "file declares another identifier", fileOrg: "acme", fileID: "other", wantError: "platform identity mismatch"},
		{name: "file declares another organization", fileOrg: "otherorg", fileID: "dep", wantError: "platform identity mismatch"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			tc := fixtureClient(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			manager := newIdentityManager(t, tc, tt.fileOrg, tt.fileID)
			seedIdentityRecord(t, ctx, manager, platformIdentityRecord{Org: "acme", Stem: "dep", ID: "dep-7f3a9c"})
			err := manager.Start(ctx)
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				require.ErrorContains(t, err, "dep-7f3a9c", "the refusal names the recorded identity")
				return
			}
			require.NoError(t, err)
			defer stopManager(t, manager)
			require.Equal(t, tt.wantID, manager.GetConfig().Get().Platform.ID)
			require.Equal(t, "dep-7f3a9c", readIdentityRecord(t, ctx, manager).ID,
				"adopting must not rewrite the record")
		})
	}
}

// TestConfigManagerConcurrentFirstBootConvergesOnOneIdentity pins the atomic
// Create: two processes booting at once against one bucket produce ONE record
// and one identifier. A Put here would give each its own minted value and split
// the deployment's authority permanently, which ADR-102 d7 makes unrepairable.
func TestConfigManagerConcurrentFirstBootConvergesOnOneIdentity(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	managerA := newIdentityManager(t, tc, "acme", "dep")
	managerB := newIdentityManager(t, tc, "acme", "dep")

	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, 2)
	for i, manager := range []*Manager{managerA, managerB} {
		wg.Add(1)
		go func(i int, manager *Manager) {
			defer wg.Done()
			<-start
			errs[i] = manager.Start(ctx)
		}(i, manager)
	}
	close(start)
	wg.Wait()
	defer stopManager(t, managerA)
	defer stopManager(t, managerB)

	require.NoError(t, errs[0])
	require.NoError(t, errs[1])

	idA := managerA.GetConfig().Get().Platform.ID
	idB := managerB.GetConfig().Get().Platform.ID
	require.Equal(t, idA, idB, "two co-processes must converge on one authority")
	require.Equal(t, idA, readIdentityRecord(t, ctx, managerA).ID)

	keys, err := mustStore(t, managerA).Keys(ctx)
	require.NoError(t, err)
	count := 0
	for _, key := range keys {
		if key == platformIdentityKVKey {
			count++
		}
	}
	require.Equal(t, 1, count, "exactly one identity record")
}

// TestFirstBootMintsDistinctSuffixesPerDeployment pins the property the change
// exists for: two deployments booted from byte-identical configuration against
// their own storage do not share an authority.
func TestFirstBootMintsDistinctSuffixesPerDeployment(t *testing.T) {
	boot := func(t *testing.T) string {
		t.Helper()
		tc := fixtureClient(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		manager := newIdentityManager(t, tc, "acme", "dep")
		require.NoError(t, manager.Start(ctx))
		defer stopManager(t, manager)
		return manager.GetConfig().Get().Platform.ID
	}
	// Each boot is a subtest: each resets the package's shared broker, so the second deployment
	// boots on storage of its own, and each closes its connection before the next reset.
	var first, second string
	t.Run("first deployment", func(t *testing.T) { first = boot(t) })
	t.Run("second deployment", func(t *testing.T) { second = boot(t) })
	require.Regexp(t, suffixedID, first)
	require.Regexp(t, suffixedID, second)
	require.NotEqual(t, first, second, "one template must not mint one authority twice")
}

// TestPreCreatedIdentityRecordIsAdoptedUnsuffixed pins the knobless opt-out: an
// operator who owns global uniqueness pre-creates the record with id == stem.
// It is per-deployment by construction, so cloning the configuration template
// cannot clone it.
func TestPreCreatedIdentityRecordIsAdoptedUnsuffixed(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	seeder := newIdentityManager(t, tc, "acme", "field-ops-7")
	seedIdentityRecord(t, ctx, seeder, platformIdentityRecord{Org: "acme", Stem: "field-ops-7", ID: "field-ops-7"})

	manager := newIdentityManager(t, tc, "acme", "field-ops-7")
	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)

	require.Equal(t, "field-ops-7", manager.GetConfig().Get().Platform.ID)
	require.Equal(t, "field-ops-7", readIdentityRecord(t, ctx, manager).ID)
}

// TestBootWithOnlyAnIdentityRecordIsStillAFirstBoot pins the second half of
// collision 2: the identity record is not configuration, so a bucket holding
// nothing else is still an empty bucket for first-boot detection. Counting it
// sends the boot down the subsequent-boot branch, where equal versions select
// syncFromKV — which resets the in-memory service map before repopulating it
// from a bucket that has nothing to repopulate it with. The deployment then
// runs with no services AND never publishes its own.
func TestBootWithOnlyAnIdentityRecordIsStillAFirstBoot(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := identityTestConfig("acme", "dep")
	// Equal file and KV versions are what select syncFromKV on the
	// subsequent-boot branch; getKVVersion reports "0.0.0" for a bucket with no
	// version key.
	cfg.Version = "0.0.0"
	cfg.Services = types.ServiceConfigs{
		"metrics": {Enabled: true, Config: json.RawMessage(`{"port": 9090}`)},
	}
	manager, err := NewConfigManager(cfg, tc, nil)
	require.NoError(t, err)
	seedIdentityRecord(t, ctx, manager, platformIdentityRecord{Org: "acme", Stem: "dep", ID: "dep"})

	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)

	require.Contains(t, manager.GetConfig().Get().Services, "metrics",
		"a first boot must keep the services its file declared")
	_, err = mustStore(t, manager).Get(ctx, "services.metrics")
	require.NoError(t, err, "a first boot must publish its file configuration to the bucket")
}

// TestPreIdentityBucketRefusesStartWithoutMinting pins the third branch and the
// fourth collision the architect revision round found: a configuration bucket
// written before identity minting must be refused NAMING THAT CAUSE, and the
// refusal must mint nothing and create nothing. Minting into such a bucket
// would durably record an identifier the deployment's own guard then rejects
// for the wrong reason, permanently — ADR-102 d7 forbids the rewrite that would
// repair it.
func TestPreIdentityBucketRefusesStartWithoutMinting(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	manager := newIdentityManager(t, tc, "acme", "dep")
	putConfigValue(t, ctx, manager, "version", "1.0.0")
	putConfigValue(t, ctx, manager, "platform", PlatformConfig{Org: "acme", ID: "dep", Type: "test"})

	err := manager.Start(ctx)
	require.Error(t, err)
	require.ErrorContains(t, err, "predates framework-minted platform identity")
	require.ErrorContains(t, err, platformIdentityKVKey)
	// The refusal names WHICH keys it found, and says the manager is the
	// bucket's only writer until Start succeeds, so the keys came from
	// a carried-over bucket or a hand-written one.
	require.ErrorContains(t, err, "platform, version")
	require.ErrorContains(t, err, "only writer")

	// Read independently: the refused Start left the manager's own writers
	// disarmed, which is the point of the B6 fix.
	_, getErr := directKVStore(t, ctx, manager).Get(ctx, platformIdentityKVKey)
	require.ErrorIs(t, getErr, natsclient.ErrKVKeyNotFound,
		"a refused pre-identity bucket must be left with no identity record")
	require.Equal(t, "dep", manager.GetConfig().Get().Platform.ID,
		"nothing was minted, so the effective identifier is untouched")
}

// TestVersionArbitrationNeverOverwritesPlatformIdentity pins that the record is
// outside the configuration synchronization contract: arbitration neither
// pushes it nor applies it.
func TestVersionArbitrationNeverOverwritesPlatformIdentity(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	first := newIdentityManager(t, tc, "acme", "dep")
	require.NoError(t, first.Start(ctx))
	minted := first.GetConfig().Get().Platform.ID
	require.NoError(t, first.Stop(t.Context()))

	// A later boot whose file version is newer takes the PushToKV branch.
	later, err := NewConfigManager(&Config{
		Version:    "9.9.9",
		Platform:   PlatformConfig{Org: "acme", ID: "dep", Type: "test"},
		Services:   make(types.ServiceConfigs),
		Components: make(ComponentConfigs),
	}, tc, nil)
	require.NoError(t, err)
	require.NoError(t, later.Start(ctx))
	defer stopManager(t, later)

	require.Equal(t, minted, later.GetConfig().Get().Platform.ID)
	require.Equal(t, minted, readIdentityRecord(t, ctx, later).ID)
}

// TestKVPlatformKeyIsAMirrorNotASource pins collision 1: the KV `platform` key
// is published for readers and never applied back over the running authority.
// Before this change updateConfig's `case "platform"` unmarshalled it straight
// over the effective platform block, platform.ID included, so any writer to the
// shared bucket could move the authority every identity is minted under.
func TestKVPlatformKeyIsAMirrorNotASource(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	manager := newIdentityManager(t, tc, "acme", "dep")
	require.NoError(t, manager.Start(ctx))
	defer stopManager(t, manager)
	minted := manager.GetConfig().Get().Platform.ID

	updates := manager.onChange("platform")
	<-updates

	putConfigValue(t, ctx, manager, "platform", PlatformConfig{Org: "otherorg", ID: "other", Type: "test"})
	<-updates

	require.Equal(t, minted, manager.GetConfig().Get().Platform.ID,
		"a KV platform write must not move the running authority")
	require.Equal(t, "acme", manager.GetConfig().Get().Platform.Org)
}

// TestMaximumDeclarablePairMintsAndStarts is the invariant HIGH-1 refuted: a
// declared pair at exactly the declarable budget must LOAD, MINT, and START.
// The 7-byte reserve is a fact about a DECLARATION, so bounding the effective
// pair — which already carries the suffix — against the declarable budget
// reserves it twice and hard-fails Start for every pair in (156, 163].
func TestMaximumDeclarablePairMintsAndStarts(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	declarable := maxDeclarableAuthorityPairBytes()
	org := strings.Repeat("o", 60)
	id := strings.Repeat("p", declarable-len(org))
	require.Equal(t, declarable, len(org)+len(id), "the fixture must sit exactly on the declarable budget")

	// It loads.
	require.NoError(t, writeAndLoadAuthorityPair(t, org, id))

	// It mints and starts.
	manager := newIdentityManager(t, tc, org, id)
	require.NoError(t, manager.Start(ctx), "a pair at the declarable budget must boot")
	defer stopManager(t, manager)

	effective := manager.GetConfig().Get().Platform.ID
	require.Regexp(t, suffixedID, effective)
	require.Equal(t, id, effective[:len(effective)-7], "the declared id must survive as the stem")
	require.LessOrEqual(t, len(org)+len(effective), semtypes.MaxAuthorityPairBytes(),
		"the effective pair must fit the family-table budget")
	require.Equal(t, effective, readIdentityRecord(t, ctx, manager).ID)
}

// preCreateConfigBucket creates the acme/dep configuration bucket with an
// explicit policy BEFORE any Manager exists, the way an operator or tool
// provisioning NATS storage would; CreateKeyValueBucket returns an existing
// bucket unchanged rather than reconciling its policy.
func preCreateConfigBucket(t *testing.T, ctx context.Context, tc *natsclient.Client, cfg jetstream.KeyValueConfig) {
	t.Helper()
	cfg.Bucket = mustBucketName(t, "acme", "dep")
	_, err := tc.CreateKeyValueBucket(ctx, cfg)
	require.NoError(t, err)
}

// TestIdentityUnderAnEvictingBucketNeverRemints: `platform_identity` is
// create-once correctness state, but it inherits whatever policy the bucket was
// created with. Pre-creating the configuration bucket with TTL 250ms, booting,
// letting the record expire and booting again would mint twice:
//
//	Minted platform identity ... platform=dep-a8fd5f
//	Minted platform identity ... platform=dep-1d0995
//
// Two authorities for one deployment violate ADR-102 decision 7, unrepairably.
// The framework must never mint into a bucket whose policy can delete what it
// minted, so BOTH boots refuse here and no second authority can exist.
func TestIdentityUnderAnEvictingBucketNeverRemints(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	preCreateConfigBucket(t, ctx, tc, jetstream.KeyValueConfig{TTL: 250 * time.Millisecond})

	first := newIdentityManager(t, tc, "acme", "dep")
	firstErr := first.Start(ctx)
	firstAuthority := first.GetConfig().Get().Platform.ID
	if firstErr == nil {
		defer stopManager(t, first)
	}

	// Wait for the CONDITION the remint depends on — the record actually gone —
	// rather than for a duration. The first boot refuses, so nothing was ever
	// written and this is true immediately; a first boot that minted would make
	// this wait out the TTL.
	store := directKVStore(t, ctx, first)
	_, err := probe.Await(t.Context(), func(ctx context.Context) (bool, error) {
		_, err := store.Get(ctx, platformIdentityKVKey)
		if errors.Is(err, natsclient.ErrKVKeyNotFound) {
			return true, nil
		}
		return false, err
	}, func(gone bool) bool { return gone })
	require.NoError(t, err, "the identity record never left the bucket, so this cannot observe a remint")

	second := newIdentityManager(t, tc, "acme", "dep")
	secondErr := second.Start(ctx)
	secondAuthority := second.GetConfig().Get().Platform.ID
	if secondErr == nil {
		defer stopManager(t, second)
	}

	// The invariant, stated as the thing that must never happen: one deployment,
	// two authorities. Before the fix both boots succeeded and this compared
	// dep-a8fd5f against dep-1d0995.
	require.Equal(t, firstAuthority, secondAuthority,
		"a deployment must never end up under two authorities (first boot err=%v, second boot err=%v)",
		firstErr, secondErr)
}

// TestEvictingConfigBucketRefusesStart pins the guarantee B1 asks for: a bucket
// whose policy can silently delete keys is refused at acquisition, before
// anything is minted or created, and the refusal names the offending value.
func TestEvictingConfigBucketRefusesStart(t *testing.T) {
	for _, tt := range []struct {
		name   string
		policy jetstream.KeyValueConfig
		names  string
	}{
		{name: "TTL evicts by age", policy: jetstream.KeyValueConfig{TTL: 250 * time.Millisecond}, names: "250ms"},
		{name: "MaxBytes evicts by size", policy: jetstream.KeyValueConfig{MaxBytes: 1024}, names: "1024"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tc := fixtureClient(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			preCreateConfigBucket(t, ctx, tc, tt.policy)

			manager := newIdentityManager(t, tc, "acme", "dep")
			err := manager.Start(ctx)
			require.Error(t, err, "a bucket that can evict the identity record must not be minted into")
			require.ErrorContains(t, err, manager.bucketName)
			require.ErrorContains(t, err, tt.names, "the refusal must name the offending policy value")

			// Nothing was minted and nothing was created.
			require.Equal(t, "dep", manager.GetConfig().Get().Platform.ID)
			bucket, bErr := tc.GetKeyValueBucket(ctx, manager.bucketName)
			require.NoError(t, bErr)
			_, gErr := bucket.Get(ctx, platformIdentityKVKey)
			require.Error(t, gErr, "a refused acquisition must create no identity record")
		})
	}
}

// TestEnvironmentDoesNotSeparateDeployments: the bucket name is the
// separation. platform.environment is a startup log label; two deployments
// declaring the same org and platform.id are one deployment and share its
// configuration bucket and its authority, whatever their environments. No
// environment claim is written to the bucket.
func TestEnvironmentDoesNotSeparateDeployments(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	prodCfg := identityTestConfig("acme", "dep")
	prodCfg.Platform.Environment = "prod"
	prod, err := NewConfigManager(prodCfg, tc, nil)
	require.NoError(t, err)
	require.NoError(t, prod.Start(ctx))
	defer stopManager(t, prod)

	devCfg := identityTestConfig("acme", "dep")
	devCfg.Platform.Environment = "dev"
	dev, err := NewConfigManager(devCfg, tc, nil)
	require.NoError(t, err)
	require.NoError(t, dev.Start(ctx), "an environment must not refuse a deployment that declares the same pair")
	defer stopManager(t, dev)

	require.Equal(t, prod.bucketName, dev.bucketName, "the same declared pair names one bucket")
	require.Equal(t, prod.GetConfig().Get().Platform.ID, dev.GetConfig().Get().Platform.ID,
		"the same declared pair adopts one authority")
	keys, err := mustStore(t, dev).Keys(ctx)
	require.NoError(t, err)
	require.NotContains(t, keys, "platform_identity_guard", "the retired environment claim must not be written")
}

// TestFileDeclaringTheMintedIdentifierIsRefusedWithGuidance keeps ADR-104
// decision 5 with a bucket named by the declared pair.
//
// A file declaring the identifier minted from stem s names a different, empty
// bucket, so nothing in that bucket can say the value was minted. The mint
// branch therefore reads the org's sibling buckets before minting and refuses
// when one recorded the declared value as its minted identifier — a
// comparison against stored values, never a reading of the string's shape.
// Both deployments are real managers; nothing is seeded by hand.
func TestFileDeclaringTheMintedIdentifierIsRefusedWithGuidance(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	first := newIdentityManager(t, tc, "acme", "s")
	require.NoError(t, first.Start(ctx))
	defer stopManager(t, first)
	minted := first.GetConfig().Get().Platform.ID
	require.NotEqual(t, "s", minted, "the first boot mints a suffixed identifier")

	copied := newIdentityManager(t, tc, "acme", minted)
	err := copied.Start(ctx)
	require.Error(t, err, "configuration declares the stem; the minted identifier is not a declarable value")
	require.ErrorContains(t, err, "declare the stem \"s\"")
	require.ErrorContains(t, err, minted)
	require.NotContains(t, bucketEntries(t, ctx, tc, copied.bucketName), platformIdentityKVKey,
		"the refused deployment must mint nothing")

	other := newIdentityManager(t, tc, "acme", "t")
	require.NoError(t, other.Start(ctx), "a different stem is a different deployment, not a copied identifier")
	defer stopManager(t, other)
	require.NotEqual(t, minted, other.GetConfig().Get().Platform.ID)
}

// TestAliasingPairsAreRefusedWithTheAliasMessage: `_` is legal inside both
// parts, so org "a_b" + stem "c" and org "a" + stem "b_c" name one bucket. The
// answer is a refusal at adoption, not injective naming.
func TestAliasingPairsAreRefusedWithTheAliasMessage(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	first := newIdentityManager(t, tc, "a_b", "c")
	require.NoError(t, first.Start(ctx))
	defer stopManager(t, first)

	alias := newIdentityManager(t, tc, "a", "b_c")
	require.Equal(t, first.bucketName, alias.bucketName, "precondition: the two pairs alias to one bucket")
	err := alias.Start(ctx)
	require.ErrorContains(t, err, "config bucket platform identity mismatch")
	require.ErrorContains(t, err, "two pairs alias to one name")
	require.ErrorContains(t, err, first.bucketName)
}

// TestStartRejectsNilContextWithoutSideEffects pins the repository hard rule at
// the boundary the B4 fix created: Start became this package's exported,
// error-returning, context-taking seam, so it must REJECT a nil context rather
// than carry it into NATS. Today it panics inside JetStream's
// wrapContextWithoutDeadline, which calls Deadline() on the nil interface —
// a panic is not a classified error. The refusal must also leave the one
// Start the lifecycle admits unused.
func TestStartRejectsNilContextWithoutSideEffects(t *testing.T) {
	tc := fixtureClient(t)
	manager := newIdentityManager(t, tc, "acme", "dep")

	//nolint:staticcheck // SA1012 is the point: this asserts the guard exists.
	err := manager.Start(nil)
	require.Error(t, err, "an exported context-taking boundary must reject nil, not panic")
	require.ErrorContains(t, err, "context")

	_, storeErr := manager.store()
	require.ErrorIs(t, storeErr, errBucketNotAcquired, "a rejected Start must not have acquired a bucket")

	ctx := context.Background()
	_, bucketErr := tc.GetKeyValueBucket(ctx, manager.bucketName)
	require.Error(t, bucketErr, "a rejected Start must not have created the configuration bucket")

	// The refusal used up nothing: the one Start the lifecycle admits is still available.
	startCtx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()
	require.NoError(t, manager.Start(startCtx), "a Start refused for its nil context must leave the one admitted Start unused")
	require.NoError(t, manager.Stop(t.Context()))
}

// bucketEntries reads every key and value in a bucket, so a test can prove a
// refused Start left it byte-for-byte unchanged.
func bucketEntries(t *testing.T, ctx context.Context, tc *natsclient.Client, name string) map[string]string {
	t.Helper()
	bucket, err := tc.GetKeyValueBucket(ctx, name)
	require.NoError(t, err)
	keys, err := bucket.Keys(ctx)
	if err != nil {
		require.ErrorIs(t, err, jetstream.ErrNoKeysFound)
		return map[string]string{}
	}
	entries := make(map[string]string, len(keys))
	for _, key := range keys {
		entry, err := bucket.Get(ctx, key)
		require.NoError(t, err)
		entries[key] = string(entry.Value())
	}
	return entries
}

// TestRefusedStartDisarmsEveryExportedWriter: Start publishes the bucket handles
// only after establishPlatformIdentity passes. Were cm.kv/cm.kvStore published
// at acquisition, ANY identity refusal — a foreign org or stem, a pre-identity
// bucket, a malformed record — would return with the handles still set.
// store() only nil-checks, so PutComponentToKV and DeleteComponentFromKV would
// keep working: a caller could overwrite the very bucket Start had just refused
// as belonging to another platform. The spec says foreign identity fails BEFORE
// writes and that detached running mode does not exist; that would be detached
// running mode.
func TestRefusedStartDisarmsEveryExportedWriter(t *testing.T) {
	tc := fixtureClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// The bucket this deployment names records a foreign identity — by hand,
	// or through an alias; a foreign deployment's own pair names another bucket.
	family, _ := collectingFamily(t, "rules")
	local, err := NewConfigManager(identityTestConfig("acme", "dep"), tc, nil, WithKeyFamily(family))
	require.NoError(t, err)
	seedIdentityRecord(t, ctx, local, platformIdentityRecord{Org: "foreignorg", Stem: "foreign-app", ID: "foreign-app-0a1b2c"})
	putConfigValue(t, ctx, local, "version", "1.0.0")
	before := bucketEntries(t, ctx, tc, local.bucketName)
	require.NotEmpty(t, before)

	require.Error(t, local.Start(ctx), "a foreign record must refuse Start")

	// There is no exported PushToKV; a registered key family is the other exported writer, and
	// its reads stay disarmed too (spec: config-manager / A refused Start leaves no writer armed).
	_, getErr := family.Get(ctx, "a")
	require.ErrorIs(t, getErr, errFamilyNotRegistered, "a refused Start must leave family reads disarmed")
	require.ErrorIs(t, family.Put(ctx, "a", []byte(`"a"`)), errFamilyNotRegistered,
		"a refused Start must leave family writes disarmed")
	require.ErrorIs(t, family.Create(ctx, "a", []byte(`"a"`)), errFamilyNotRegistered,
		"a refused Start must leave family creates disarmed")
	require.ErrorIs(t, family.Delete(ctx, "a"), errFamilyNotRegistered,
		"a refused Start must leave family deletes disarmed")
	_, namesErr := family.Names(ctx)
	require.ErrorIs(t, namesErr, errFamilyNotRegistered, "a refused Start must leave family listing disarmed")
	require.ErrorIs(t, local.PutComponentToKV(ctx, "intruder", types.ComponentConfig{
		Type: "input", Name: "udp", Enabled: true,
	}), errBucketNotAcquired, "a refused Start must leave component writes disarmed")
	require.ErrorIs(t, local.DeleteComponentFromKV(ctx, "intruder"), errBucketNotAcquired,
		"a refused Start must leave component deletes disarmed")

	require.Equal(t, before, bucketEntries(t, ctx, tc, local.bucketName),
		"a refused Start must leave the foreign bucket byte-for-byte unchanged")
}

// TestStartedReportsASuccessfulStart: Started is false before Start and after a
// first Start that refused, and true once a Start succeeded, including after its
// Stop. A component manager reads it to refuse a platform built before Start,
// when the configuration still holds the declared platform ID.
func TestStartedReportsASuccessfulStart(t *testing.T) {
	tc := fixtureClient(t)
	ctx := t.Context()

	refused, err := NewConfigManager(identityTestConfig("acme", "dep"), tc, nil)
	require.NoError(t, err)
	require.False(t, refused.Started(), "a manager never started reports started")
	seedIdentityRecord(t, ctx, refused, platformIdentityRecord{Org: "foreignorg", Stem: "foreign-app", ID: "foreign-app-0a1b2c"})
	require.Error(t, refused.Start(ctx), "a foreign record must refuse Start")
	require.False(t, refused.Started(), "a manager whose first Start refused reports started")

	started, err := NewConfigManager(identityTestConfig("acme", "other"), tc, nil)
	require.NoError(t, err)
	require.False(t, started.Started(), "a manager never started reports started")
	require.NoError(t, started.Start(ctx))
	require.True(t, started.Started(), "a manager whose Start succeeded does not report started")
	require.NoError(t, started.Stop(t.Context()))
	require.True(t, started.Started(), "a manager stopped after a successful Start does not report started")
}
