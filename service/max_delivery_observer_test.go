package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/types"
)

// TestMaxDeliveryObserverIsRegisteredAndOnByDefault: RegisterAll offers the observer under
// max-delivery-observer, the resolver adds it enabled with {} to a configuration that names it
// nowhere, and a composition of that configuration holds one observer. The client never connects:
// the constructor does no I/O.
//
// spec: service-lifecycle / The max-delivery observer is registered and composed by default
func TestMaxDeliveryObserverIsRegisteredAndOnByDefault(t *testing.T) {
	registry := NewServiceRegistry()
	require.NoError(t, RegisterAll(registry))
	_, ok := registry.Constructor("max-delivery-observer")
	require.True(t, ok, "RegisterAll must offer max-delivery-observer")

	resolved, err := ResolveServiceConfigs(nil)
	require.NoError(t, err)
	got, ok := resolved["max-delivery-observer"]
	require.True(t, ok, "the resolver must add max-delivery-observer")
	assert.True(t, got.Enabled)
	assert.JSONEq(t, `{}`, string(got.Config))

	manager := NewServiceManager(registry)
	require.NoError(t, manager.ConfigureFromServices(nil, testComponentDependencies(t, component.NewRegistry())))
	observer, ok := manager.GetService("max-delivery-observer")
	require.True(t, ok, "a configuration with no services section composes the observer")
	assert.IsType(t, &MaxDeliveryObserverService{}, observer)
}

// TestMaxDeliveryObserverCanBeDisabled: "enabled": false survives the resolver, and a composition
// of it neither calls the observer's constructor nor holds an observer. The same registry with the
// observer left out of the configuration calls the constructor once, so the count can fail.
//
// spec: service-lifecycle / The max-delivery observer is registered and composed by default
func TestMaxDeliveryObserverCanBeDisabled(t *testing.T) {
	calls := 0
	compose := func(services types.ServiceConfigs) *Manager {
		t.Helper()
		registry := NewServiceRegistry()
		require.NoError(t, registry.Register(componentManagerName, NewComponentManager))
		require.NoError(t, registry.Register("max-delivery-observer",
			func(raw json.RawMessage, deps *Dependencies) (Service, error) {
				calls++
				return NewMaxDeliveryObserverService(raw, deps)
			}))
		manager := NewServiceManager(registry)
		require.NoError(t, manager.ConfigureFromServices(services,
			testComponentDependencies(t, component.NewRegistry())))
		return manager
	}
	off := types.ServiceConfigs{
		"metrics":               {Enabled: false, Config: json.RawMessage(`{}`)},
		"max-delivery-observer": {Enabled: false},
	}

	resolved, err := ResolveServiceConfigs(off)
	require.NoError(t, err)
	assert.False(t, resolved["max-delivery-observer"].Enabled, "explicit false must be preserved")

	manager := compose(off)
	assert.Zero(t, calls, "a disabled observer's constructor must not be called")
	_, ok := manager.GetService("max-delivery-observer")
	assert.False(t, ok, "a disabled observer is not composed")

	manager = compose(types.ServiceConfigs{"metrics": {Enabled: false, Config: json.RawMessage(`{}`)}})
	assert.Equal(t, 1, calls, "an observer the configuration leaves out is composed")
	_, ok = manager.GetService("max-delivery-observer")
	assert.True(t, ok)
}

// TestMaxDeliveryObserverRefusesAnIncompleteConstruction: each refusal is invalid data and names
// what is missing or wrong. The configuration defines no key, so every key is refused, including
// one in another letter case. A nil metrics registry and a nil logger are accepted.
//
// spec: service-lifecycle / The max-delivery observer refuses an incomplete construction
func TestMaxDeliveryObserverRefusesAnIncompleteConstruction(t *testing.T) {
	withClient := func() *Dependencies {
		deps := createTestServiceDependencies()
		deps.NATSClient = newUnconnectedClient(t)
		return deps
	}
	refusals := map[string]struct {
		config string
		deps   func() *Dependencies
		names  string
	}{
		"nil dependencies":    {`{}`, func() *Dependencies { return nil }, "dependencies"},
		"no NATS client":      {`{}`, createTestServiceDependencies, "NATS client"},
		"unknown key":         {`{"interval":"1s"}`, withClient, `"interval"`},
		"key in another case": {`{"Interval":"1s"}`, withClient, "Interval"},
		"not an object":       {`[]`, withClient, "max-delivery-observer config"},
	}
	for name, tc := range refusals {
		t.Run(name, func(t *testing.T) {
			built, err := NewMaxDeliveryObserverService(json.RawMessage(tc.config), tc.deps())
			require.Error(t, err)
			assert.Nil(t, built)
			assert.True(t, errs.IsInvalid(err), "want an invalid-data refusal, got %v", err)
			assert.Contains(t, err.Error(), tc.names)
		})
	}

	accepted := map[string]struct {
		config string
		deps   func() *Dependencies
	}{
		"empty object": {`{}`, withClient},
		"no config":    {``, withClient},
		"no registry":  {`{}`, func() *Dependencies { d := withClient(); d.MetricsRegistry = nil; return d }},
		"no logger":    {`{}`, func() *Dependencies { d := withClient(); d.Logger = nil; return d }},
	}
	for name, tc := range accepted {
		t.Run(name, func(t *testing.T) {
			built, err := NewMaxDeliveryObserverService(json.RawMessage(tc.config), tc.deps())
			require.NoError(t, err)
			assert.IsType(t, &MaxDeliveryObserverService{}, built)
		})
	}
}
