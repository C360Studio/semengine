package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/model"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/security"
	"github.com/c360studio/semengine/types"
)

// onlyComponentManager turns off the default services a test's registry does not hold; metrics
// would also bind a fixed port.
func onlyComponentManager() types.ServiceConfigs {
	return types.ServiceConfigs{
		"metrics":               {Enabled: false},
		"max-delivery-observer": {Enabled: false},
	}
}

// composeWithRecorder runs ConfigureFromServices with the component manager as the only
// service. It returns the configuration each call of the "recording" factory received.
func composeWithRecorder(t *testing.T, deps Dependencies) (*Manager, []string, error) {
	t.Helper()
	var received []string
	deps.ComponentRegistry = component.NewRegistry()
	require.NoError(t, deps.ComponentRegistry.Register(component.Registration{
		Name: "recording", Type: types.ComponentTypeProcessor,
		Factory: func(raw json.RawMessage, _ component.Dependencies) (component.Discoverable, error) {
			received = append(received, string(raw))
			return &mockDiscoverableComponent{}, nil
		},
		Ports: func(json.RawMessage, string) (component.PortConfig, error) { return component.PortConfig{}, nil },
	}))
	services := NewServiceRegistry()
	require.NoError(t, services.Register(componentManagerName, NewComponentManager))
	manager := NewServiceManager(services)
	err := manager.ConfigureFromServices(onlyComponentManager(), &deps)
	return manager, received, err
}

// recordingComponent is an enabled component built by the "recording" factory from raw.
func recordingComponent(raw string) types.ComponentConfig {
	return types.ComponentConfig{
		Name: "recording", Type: types.ComponentTypeProcessor, Enabled: true, Config: json.RawMessage(raw),
	}
}

// TestBootConfigIsCopied: the component manager takes its components, security settings, model
// registry and streams from BootConfig, none of which its configuration manager holds, and an edit
// of the caller's value after composition reaches none of them.
//
// spec: service-lifecycle / Services are built from the boot configuration the caller captured
func TestBootConfigIsCopied(t *testing.T) {
	deps := testComponentDependencies(t, nil)
	bootConfig := deps.Manager.GetConfig().Get()
	bootConfig.Components = config.ComponentConfigs{"worker": recordingComponent(`{"port":1}`)}
	bootConfig.Security.TLS.Server.MTLS.AllowedClientCNs = []string{"captured"}
	bootConfig.ModelRegistry = &model.Registry{
		Endpoints: map[string]*model.EndpointConfig{"captured": {URL: "http://captured.invalid", Model: "m"}},
		Defaults:  model.DefaultsConfig{Model: "captured"},
	}
	bootConfig.Streams = config.StreamConfigs{"CAPTURED": {
		Subjects: []string{"captured.>"}, MaxAge: "1h", MaxBytes: 1024, Discard: config.StreamDiscardOld,
	}}
	deps.BootConfig = bootConfig

	manager, received, err := composeWithRecorder(t, *deps)
	require.NoError(t, err)
	require.Equal(t, []string{`{"port":1}`}, received)

	copy(bootConfig.Components["worker"].Config, `{"port":2}`)
	bootConfig.Components["late"] = recordingComponent(`{}`)
	bootConfig.Security.TLS.Server.MTLS.AllowedClientCNs[0] = "edited"
	bootConfig.ModelRegistry.Endpoints["captured"].Model = "edited"
	delete(bootConfig.Streams, "CAPTURED")

	built, found := manager.GetService(componentManagerName)
	require.True(t, found)
	components := built.(*ComponentManager)
	require.Len(t, components.componentConfigs, 1)
	require.JSONEq(t, `{"port":1}`, string(components.componentConfigs["worker"].Config))
	require.Equal(t, []string{"captured"}, components.bootSecurity.TLS.Server.MTLS.AllowedClientCNs)
	require.Equal(t, "m", components.bootModelRegistry.GetEndpoint("captured").Model)
	require.Contains(t, components.bootStreams, "CAPTURED")
}

// TestBootConfigLeavesServiceListLive: with services composed from a BootConfig, /services still
// compares them with the configuration manager's current configuration.
//
// spec: service-lifecycle / Services are built from the boot configuration the caller captured
func TestBootConfigLeavesServiceListLive(t *testing.T) {
	deps := testComponentDependencies(t, nil)
	setProbePort := func(port string) {
		t.Helper()
		require.NoError(t, deps.Manager.GetConfig().Mutate(func(c *config.Config) error {
			c.Services = onlyComponentManager()
			c.Services["probe"] = types.ServiceConfig{Enabled: port != "", Config: json.RawMessage(`{"port":"` + port + `"}`)}
			return nil
		}))
	}
	setProbePort("")
	deps.BootConfig = deps.Manager.GetConfig().Get()
	manager, _, err := composeWithRecorder(t, *deps)
	require.NoError(t, err)

	pending := func() []PendingServiceChange {
		t.Helper()
		recorder := httptest.NewRecorder()
		manager.handleServiceList(recorder, httptest.NewRequest(http.MethodGet, "/services", nil))
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body)
		var response struct {
			Pending []PendingServiceChange `json:"pending_service_changes"`
		}
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
		return response.Pending
	}
	require.Empty(t, pending(), "a change is pending before any was stored")
	setProbePort("1")
	changes := pending()
	require.Len(t, changes, 1)
	require.Equal(t, "probe", changes[0].Name)
}

// TestMetricsTakesSecurityFromBootConfig: the metrics server is built with BootConfig's TLS
// settings when it is set and with the configuration manager's when it is not. Only BootConfig holds a
// min_version the server refuses at Start, so the refusal shows which settings it was given.
//
// spec: service-lifecycle / Services are built from the boot configuration the caller captured
func TestMetricsTakesSecurityFromBootConfig(t *testing.T) {
	start := func(t *testing.T, withBootConfig bool) error {
		t.Helper()
		deps := testComponentDependencies(t, nil)
		if withBootConfig {
			deps.BootConfig = deps.Manager.GetConfig().Get()
			deps.BootConfig.Security.TLS.Server = security.ServerTLSConfig{
				Enabled: true, CertFile: "cert.pem", KeyFile: "key.pem", MinVersion: "1.4",
			}
		}
		built, err := NewMetrics(nil, deps)
		require.NoError(t, err)
		metrics := built.(*Metrics)
		metrics.testListener = boundMetricsListener(t)
		err = metrics.Start(t.Context())
		require.NoError(t, metrics.Stop(t.Context()))
		return err
	}
	t.Run("set", func(t *testing.T) { require.ErrorContains(t, start(t, true), "min_version") })
	t.Run("nil", func(t *testing.T) { require.NoError(t, start(t, false)) })
	t.Run("cannot be copied", func(t *testing.T) {
		built, err := NewMetrics(nil, &Dependencies{BootConfig: &config.Config{
			Services: types.ServiceConfigs{"broken": {Config: json.RawMessage(`{"port":`)}},
		}})
		require.ErrorContains(t, err, "copy deps.BootConfig")
		require.Nil(t, built)
	})
}

// TestComponentManagerRefusesAnInvalidBootConfig: a BootConfig that config.Config.Validate refuses,
// and one that cannot be copied because it holds malformed JSON, are refused with the cause before
// any factory runs. Validate does not read service settings, so only the copy can refuse those. The
// valid component is the factory call that would show.
//
// spec: service-lifecycle / A boot configuration that is foreign or invalid is refused
func TestComponentManagerRefusesAnInvalidBootConfig(t *testing.T) {
	for _, tt := range []struct {
		name  string
		edit  func(*config.Config)
		cause string
	}{
		{"no factory name", func(c *config.Config) {
			broken := recordingComponent(`{}`)
			broken.Name = ""
			c.Components["broken"] = broken
		}, "component factory name cannot be empty"},
		{"malformed component settings", func(c *config.Config) {
			c.Components["broken"] = recordingComponent(`{"port":`)
		}, "unexpected end of JSON input"},
		{"malformed service settings", func(c *config.Config) {
			c.Services = types.ServiceConfigs{"broken": {Config: json.RawMessage(`{"port":`)}}
		}, "unexpected end of JSON input"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			deps := testComponentDependencies(t, nil)
			deps.BootConfig = deps.Manager.GetConfig().Get()
			deps.BootConfig.Components = config.ComponentConfigs{"a-valid": recordingComponent(`{}`)}
			tt.edit(deps.BootConfig)
			manager, received, err := composeWithRecorder(t, *deps)
			require.ErrorContains(t, err, tt.cause)
			require.ErrorContains(t, err, "deps.BootConfig")
			require.True(t, errs.IsInvalid(err), "the refusal is not classified invalid: %v", err)
			require.Empty(t, received, "a component factory ran before the refusal")
			_, composed := manager.GetService(componentManagerName)
			require.False(t, composed, "a refused composition holds a component manager")
		})
	}
}

// TestConfigureAgainKeepsItsRefusal: a second ConfigureFromServices returns the duplicate error
// before StartAll and the sealed error after it, also when the caller has since edited BootConfig
// into one that cannot be copied. The refusal of that copy must not hide that this manager accepts
// no configuration.
//
// spec: service-lifecycle / Every composition has a component manager
func TestConfigureAgainKeepsItsRefusal(t *testing.T) {
	deps := testComponentDependencies(t, component.NewRegistry())
	deps.BootConfig = deps.Manager.GetConfig().Get()
	manager := configureTLSManager(t, deps, nil, nil)
	deps.BootConfig.Components = config.ComponentConfigs{"worker": recordingComponent(`{"port":`)}

	var duplicate *DuplicateServiceError
	require.ErrorAs(t, manager.ConfigureFromServices(onlyComponentManager(), deps), &duplicate)
	require.Equal(t, componentManagerName, duplicate.Name)

	startTestManager(t, manager)
	var sealed *CompositionSealedError
	require.ErrorAs(t, manager.ConfigureFromServices(onlyComponentManager(), deps), &sealed)
}

// TestConfigureRefusesAnUncopyableBootConfigFirst: on a manager not yet configured, a BootConfig
// that cannot be copied is refused before any service constructor runs. The stand-in constructor
// reads no BootConfig, so only ConfigureFromServices can refuse it.
//
// spec: service-lifecycle / A boot configuration that is foreign or invalid is refused
func TestConfigureRefusesAnUncopyableBootConfigFirst(t *testing.T) {
	constructed := 0
	registry := NewServiceRegistry()
	require.NoError(t, registry.Register(componentManagerName, func(json.RawMessage, *Dependencies) (Service, error) {
		constructed++
		return newStandInComponentManager(), nil
	}))
	deps := testComponentDependencies(t, nil)
	deps.BootConfig = deps.Manager.GetConfig().Get()
	deps.BootConfig.Components = config.ComponentConfigs{"worker": recordingComponent(`{"port":`)}

	err := NewServiceManager(registry).ConfigureFromServices(onlyComponentManager(), deps)
	require.ErrorContains(t, err, "copy deps.BootConfig")
	require.True(t, errs.IsInvalid(err), "the refusal is not classified invalid: %v", err)
	require.Zero(t, constructed, "a constructor ran before the refusal")
}
