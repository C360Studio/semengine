package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/types"
)

// TestComponentManagerRefusesAPlatformBeforeTheConfigManagerStarts: before the configuration
// manager's Start, its configuration still holds the declared platform ID, not the one Start
// establishes. A deps.Platform with either field set is refused then, classified invalid and naming
// the missing step, before any component factory runs; with both fields empty the composition is
// built, and the component that needs a platform refuses it.
//
// spec: service-lifecycle / A platform the configuration manager did not set is refused
func TestComponentManagerRefusesAPlatformBeforeTheConfigManagerStarts(t *testing.T) {
	// The declared pair testComponentDependencies configures; the manager is never started.
	const declaredOrg, declaredID = "acme", "component-manager-test"

	for _, tc := range []struct {
		name     string
		platform types.PlatformMeta
		refused  bool
	}{
		{"declared pair", types.PlatformMeta{Org: declaredOrg, Platform: declaredID}, true},
		{"org only", types.PlatformMeta{Org: declaredOrg}, true},
		{"platform only", types.PlatformMeta{Platform: declaredID}, true},
		{"both empty", types.PlatformMeta{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			registry := component.NewRegistry()
			built := 0
			require.NoError(t, registry.Register(component.Registration{
				Name: "worker", Type: types.ComponentTypeProcessor,
				Factory: func(json.RawMessage, component.Dependencies) (component.Discoverable, error) {
					built++
					return &mockDiscoverableComponent{}, nil
				},
				Ports: func(json.RawMessage, string) (component.PortConfig, error) {
					return component.PortConfigFrom(nil, nil), nil
				},
			}))
			deps := testComponentDependencies(t, registry, "worker")
			deps.Platform = tc.platform

			cm, err := NewComponentManager(nil, deps)
			if !tc.refused {
				require.NoError(t, err)
				require.NotNil(t, cm)
				require.Equal(t, 1, built, "the composition was not built")
				return
			}
			require.Error(t, err, "deps.Platform %+v was accepted over an unstarted config manager", tc.platform)
			require.Nil(t, cm)
			require.True(t, errs.IsInvalid(err), "the refusal is not classified invalid: %v", err)
			require.Contains(t, err.Error(), "config.Manager.Start", "the refusal does not name the missing step")
			require.Zero(t, built, "a component factory ran before the refusal")
		})
	}
}
