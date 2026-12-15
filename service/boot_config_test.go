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

// composeWithFactory runs ConfigureFromServices with the component manager as the only
// service and the "recording" factory built by factory.
func composeWithFactory(t *testing.T, deps Dependencies, factory component.Factory) (*Manager, error) {
	t.Helper()
	deps.ComponentRegistry = component.NewRegistry()
	require.NoError(t, deps.ComponentRegistry.Register(component.Registration{
		Name: "recording", Type: types.ComponentTypeProcessor,
		Factory: factory,
		Ports:   func(json.RawMessage, string) (component.PortConfig, error) { return component.PortConfig{}, nil },
	}))
	services := NewServiceRegistry()
	require.NoError(t, services.Register(componentManagerName, NewComponentManager))
	manager := NewServiceManager(services)
	return manager, manager.ConfigureFromServices(onlyComponentManager(), &deps)
}

// composeWithRecorder is composeWithFactory with a factory that records. It returns the
// configuration each call of the factory received.
func composeWithRecorder(t *testing.T, deps Dependencies) (*Manager, []string, error) {
	t.Helper()
	var received []string
	manager, err := composeWithFactory(t, deps,
		func(raw json.RawMessage, _ component.Dependencies) (component.Discoverable, error) {
			received = append(received, string(raw))
			return &mockDiscoverableComponent{}, nil
		})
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

// TestBootConfigKeepsModelOptions: a component's factory gets every number in an endpoint's options as
// the caller wrote it, at any depth, including an integer a float64 cannot hold. A number a float64 does
// hold arrives as one, as it does from the configuration manager. The encoded text is compared, because
// decoding it would round both sides. Editing the caller's options afterwards changes nothing.
//
// spec: service-lifecycle / Services are built from the boot configuration the caller captured
func TestBootConfigKeepsModelOptions(t *testing.T) {
	deps := testComponentDependencies(t, nil)
	deps.BootConfig = deps.Manager.GetConfig().Get()
	deps.BootConfig.Components = config.ComponentConfigs{"worker": recordingComponent(`{}`)}
	nested := map[string]any{"id": uint64(18446744073709551615)}
	list := []any{int64(9007199254740995), nested, 7}
	options := map[string]any{
		"request_id": int64(9007199254740993), "number": json.Number("12345678901234567890"), "list": list,
		"thinking_budget": 4096, "ratio": 0.1, "large": 1e21, "enable_thinking": true, "mode": "fast", "none": nil,
	}
	deps.BootConfig.ModelRegistry = &model.Registry{
		Endpoints: map[string]*model.EndpointConfig{
			"captured": {URL: "http://captured.invalid", Model: "m", Options: options},
		},
		Defaults: model.DefaultsConfig{Model: "captured"},
	}

	var got map[string]any
	_, err := composeWithFactory(t, *deps,
		func(_ json.RawMessage, componentDeps component.Dependencies) (component.Discoverable, error) {
			got = componentDeps.ModelRegistry.GetEndpoint("captured").Options
			return &mockDiscoverableComponent{}, nil
		})
	require.NoError(t, err)

	options["request_id"] = 1
	list[0] = 1
	nested["id"] = 1
	encoded, err := json.Marshal(got)
	require.NoError(t, err)
	require.Equal(t, `{"enable_thinking":true,"large":1e+21,"list":[9007199254740995,{"id":18446744073709551615},7],`+
		`"mode":"fast","none":null,"number":12345678901234567890,"ratio":0.1,"request_id":9007199254740993,`+
		`"thinking_budget":4096}`, string(encoded))
	require.Equal(t, float64(4096), got["thinking_budget"])
	require.Equal(t, 0.1, got["ratio"])
	require.Equal(t, float64(7), got["list"].([]any)[2])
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
		require.NoError(t, metrics.Stop(stopContext(t)))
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
