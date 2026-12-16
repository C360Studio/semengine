//go:build integration

package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/types"
)

// startedBootConfigManager starts a config.Manager over a fresh broker whose one component is worker,
// with settings {"port":1}, and returns dependencies that hold it.
func startedBootConfigManager(t *testing.T) *Dependencies {
	t.Helper()
	deps := createTestServiceDependencies()
	deps.NATSClient = fixtureClient(t)
	configManager, err := config.NewConfigManager(&config.Config{
		Version:    "1.0.0",
		Platform:   config.PlatformConfig{Org: "o", ID: "s", Type: "test"},
		Components: config.ComponentConfigs{"worker": recordingComponent(`{"port":1}`)},
	}, deps.NATSClient, deps.Logger)
	require.NoError(t, err)
	require.NoError(t, configManager.Start(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), stopBound)
		defer cancel()
		require.NoError(t, configManager.Stop(ctx))
	})
	deps.Manager = configManager
	return deps
}

// TestBootConfigKeepsAStoredEditOutOfTheBoot: an edit stored between the capture of the
// configuration and ConfigureFromServices reaches the component's factory without a BootConfig and
// does not with the capture passed as one. The configuration manager holds the edit both times:
// PutComponentToKV applies it before it returns.
//
// spec: service-lifecycle / Services are built from the boot configuration the caller captured
func TestBootConfigKeepsAStoredEditOutOfTheBoot(t *testing.T) {
	deps := startedBootConfigManager(t)
	captured := deps.Manager.GetConfig().Get()
	deps.Platform = types.PlatformMeta{Org: captured.Platform.Org, Platform: captured.Platform.ID}
	require.NoError(t, deps.Manager.PutComponentToKV(t.Context(), "worker", recordingComponent(`{"port":2}`)))

	for _, tt := range []struct {
		name       string
		bootConfig *config.Config
		want       string
	}{
		{"captured", captured, `{"port":1}`},
		{"nil", nil, `{"port":2}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			deps.BootConfig = tt.bootConfig
			_, received, err := composeWithRecorder(t, *deps)
			require.NoError(t, err)
			require.Len(t, received, 1)
			require.JSONEq(t, tt.want, received[0])
			require.JSONEq(t, `{"port":2}`, string(deps.Manager.GetConfig().Get().Components["worker"].Config))
		})
	}
}

// TestComponentManagerRefusesAForeignBootConfig: a BootConfig whose org or ID is not the pair the
// started config.Manager established is refused, naming both pairs, before any factory runs, whether
// deps.Platform holds the established pair or is empty.
//
// spec: service-lifecycle / A boot configuration that is foreign or invalid is refused
func TestComponentManagerRefusesAForeignBootConfig(t *testing.T) {
	deps := startedBootConfigManager(t)
	established := deps.Manager.GetConfig().Get().Platform
	require.NotEqual(t, "s", established.ID, "Start minted no platform ID")

	for _, foreign := range []struct{ name, org, id string }{
		{"the declared ID", established.Org, "s"},
		{"another org", "other", established.ID},
	} {
		for _, platform := range []types.PlatformMeta{{}, {Org: established.Org, Platform: established.ID}} {
			t.Run(fmt.Sprintf("%s, deps.Platform %+v", foreign.name, platform), func(t *testing.T) {
				deps.Platform = platform
				deps.BootConfig = deps.Manager.GetConfig().Get()
				deps.BootConfig.Platform.Org, deps.BootConfig.Platform.ID = foreign.org, foreign.id
				manager, received, err := composeWithRecorder(t, *deps)
				require.Error(t, err)
				require.True(t, errs.IsInvalid(err), "the refusal is not classified invalid: %v", err)
				require.ErrorContains(t, err, fmt.Sprintf("(org %q, id %q)", foreign.org, foreign.id))
				require.ErrorContains(t, err, fmt.Sprintf("(org %q, id %q)", established.Org, established.ID))
				require.Empty(t, received, "a component factory ran before the refusal")
				_, composed := manager.GetService(componentManagerName)
				require.False(t, composed, "a refused composition holds a component manager")
			})
		}
	}
}
