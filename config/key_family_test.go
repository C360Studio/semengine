package config

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/stretchr/testify/require"
)

// A registered family is scoped to its own "<prefix>." keys; a family that
// claims one of the Manager's own key prefixes would reach the Manager's keys,
// so construction refuses it before any I/O.
func TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys(t *testing.T) {
	t.Parallel()
	cfg := &Config{Platform: PlatformConfig{Org: "acme", ID: "dep"}}
	noop := func(KeyFamilyEntry) {}

	for _, prefix := range []string{
		"services", "components", "platform", "nats", "model_registry", "platform_identity",
		"services.x", "components.x", "platform.x", "nats.x", "model_registry.x", "platform_identity.x", "services.x.y",
	} {
		family, err := NewKeyFamily(prefix, noop)
		require.NoError(t, err)
		_, err = NewConfigManager(cfg, new(natsclient.Client), nil, WithKeyFamily(family))
		require.ErrorContains(t, err, "is a key the config manager owns", prefix)
	}

	// Only the first token counts: a later one may spell the Manager's keys.
	for _, prefix := range []string{"rules", "rules.a", "rules.services"} {
		family, err := NewKeyFamily(prefix, noop)
		require.NoError(t, err)
		_, err = NewConfigManager(cfg, new(natsclient.Client), nil, WithKeyFamily(family))
		require.NoError(t, err, prefix)
	}

	_, err := NewConfigManager(cfg, new(natsclient.Client), nil, nil)
	require.ErrorContains(t, err, "option cannot be nil")
}

// A family's prefix is one KV literal key, of one token or several, short
// enough that its watch filter and its longest member's key are both valid.
func TestNewKeyFamilyPrefix(t *testing.T) {
	t.Parallel()
	noop := func(KeyFamilyEntry) {}
	for _, prefix := range []string{"a", "a.b", "a.b.c"} {
		_, err := NewKeyFamily(prefix, noop)
		require.NoError(t, err, prefix)
	}
	for _, prefix := range []string{"", "a*", "a.*", ">", "a.>", "a b", "a.b c", ".a", "a.", "a..b"} {
		_, err := NewKeyFamily(prefix, noop)
		require.Error(t, err, prefix)
		require.True(t, errs.IsInvalid(err), "prefix %q: %v", prefix, err)
	}

	longestName := strings.Repeat("n", 512)
	for name, prefix := range map[string]string{
		"63 tokens":               strings.Repeat("a.", 62) + "a",
		"511 bytes in one token":  strings.Repeat("a", 511),
		"511 bytes in two tokens": strings.Repeat("a", 255) + "." + strings.Repeat("b", 255),
		"511 bytes and 63 tokens": strings.Repeat("a.", 62) + strings.Repeat("a", 387),
	} {
		family, err := NewKeyFamily(prefix, noop)
		require.NoError(t, err, name)
		require.NoError(t, natsclient.ValidateKVWildcardFilter(family.pattern()), name)
		_, err = family.key(longestName)
		require.NoError(t, err, name)
	}
	for name, prefix := range map[string]string{
		"64 tokens":               strings.Repeat("a.", 63) + "a",
		"512 bytes in one token":  strings.Repeat("a", 512),
		"512 bytes in two tokens": strings.Repeat("a", 256) + "." + strings.Repeat("b", 255),
		"a filter of 1024 bytes":  strings.Repeat("b", 512) + "." + strings.Repeat("c", 509),
		"a filter of 1025 bytes":  strings.Repeat("b", 512) + "." + strings.Repeat("c", 510),
	} {
		_, err := NewKeyFamily(prefix, noop)
		require.ErrorContains(t, err, "at most 511 bytes and 63 tokens", name)
		require.True(t, errs.IsInvalid(err), "%s: %v", name, err)
	}
}

// A bound family refuses a nil context and a name that is not one KV literal
// token before it touches the store. The store bound here is a zero KVStore
// with no bucket, so any store access panics: a returned invalid error is the
// proof that no I/O happened.
func TestBoundKeyFamilyRefusesBeforeAnyStoreAccess(t *testing.T) {
	t.Parallel()
	family, err := NewKeyFamily("rules", func(KeyFamilyEntry) {})
	require.NoError(t, err)
	family.bind(&natsclient.KVStore{}, slog.Default())

	var nilCtx context.Context
	requireInvalid := func(t *testing.T, err error) {
		t.Helper()
		require.Error(t, err)
		require.True(t, errs.IsInvalid(err), "want an invalid error, got %v", err)
	}

	t.Run("nil context", func(t *testing.T) {
		_, err := family.Get(nilCtx, "a")
		requireInvalid(t, err)
		requireInvalid(t, family.Put(nilCtx, "a", []byte(`"a"`)))
		requireInvalid(t, family.Create(nilCtx, "a", []byte(`"a"`)))
		requireInvalid(t, family.Delete(nilCtx, "a"))
		_, err = family.Names(nilCtx)
		requireInvalid(t, err)
		nested, err := NewKeyFamily("rules.a", func(KeyFamilyEntry) {})
		require.NoError(t, err)
		nested.bind(&natsclient.KVStore{}, slog.Default())
		_, err = nested.ParentNames(nilCtx)
		requireInvalid(t, err)
	})

	t.Run("a prefix with no parent", func(t *testing.T) {
		_, err := family.ParentNames(context.Background())
		requireInvalid(t, err)
	})

	ctx := context.Background()
	for _, name := range []string{"", "dotted.name", "a*", ">", "a b"} {
		t.Run("name "+name, func(t *testing.T) {
			_, err := family.Get(ctx, name)
			requireInvalid(t, err)
			requireInvalid(t, family.Put(ctx, name, []byte(`"a"`)))
			requireInvalid(t, family.Create(ctx, name, []byte(`"a"`)))
			requireInvalid(t, family.Delete(ctx, name))
		})
	}
}
