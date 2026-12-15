package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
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

// encodedFloat is a float that encodes itself, as an integer no float64 equals.
type encodedFloat float64

func (encodedFloat) MarshalJSON() ([]byte, error) { return []byte("1800000000000000300"), nil }

// TestBootConfigKeepsModelOptions: the number a component's factory reads from an endpoint's options
// equals the one the caller stored, at any depth. The values are compared and not their JSON, because
// int64(1800000000000000300) and float64(1800000000000000256) both encode to 1800000000000000300.
// Small integers and floats arrive as float64, as they do from the configuration manager. Editing the
// caller's options afterwards changes nothing.
//
// spec: service-lifecycle / Services are built from the boot configuration the caller captured
func TestBootConfigKeepsModelOptions(t *testing.T) {
	deps := testComponentDependencies(t, nil)
	deps.BootConfig = deps.Manager.GetConfig().Get()
	deps.BootConfig.Components = config.ComponentConfigs{"worker": recordingComponent(`{}`)}
	nested := map[string]any{"int": int64(1000000000000000100), "float": float64(1800000000000000256), "small": 7}
	list := []any{int64(-1000000000000000100), nested, 7}
	negative, pointed := int64(-1800000000000000300), float64(1800000000000000256)
	type key string
	type settings struct {
		ID    int64   `json:"id"`
		Ratio float64 `json:"ratio"`
	}
	options := map[string]any{
		"int": int64(1800000000000000300), "negative int": int64(-1000000000000000100),
		"uint": uint64(10000000000000002000), "largest uint": uint64(18446744073709551615),
		"number": json.Number("1000000000000000100"), "exponent number": json.Number("1e+23"),
		"long fraction number": json.Number("0.12345678901234567890"), "small number": json.Number("5"),
		"above 2^53": int64(9007199254740993), "2^53": int64(9007199254740992), "-2^53": int64(-9007199254740992),
		"small": 4096, "float": float64(1800000000000000256), "exponent float": 1e23, "ratio": 0.1,
		"float32": float32(0.1), "large float32": float32(16777216), "pointer": &negative, "float pointer": &pointed,
		"below -2^53": int64(-9007199254740993), "named keys": map[key]float64{"f": 1800000000000000256},
		"encodes itself": encodedFloat(1),
		"list":           list, "ints": []int64{1800000000000000300, 1}, "floats": []float64{1800000000000000256, 0.5},
		"int map": map[string]uint64{"id": 10000000000000002000}, "raw": json.RawMessage(`{"id":1800000000000000300}`),
		"struct":          settings{ID: 1800000000000000300, Ratio: 0.5},
		"enable_thinking": true, "mode": "fast", "none": nil,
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

	options["int"] = 1
	list[0] = 1
	nested["int"] = 1
	negative, pointed = 1, 1
	for name, want := range map[string]any{
		"int": json.Number("1800000000000000300"), "negative int": json.Number("-1000000000000000100"),
		"uint": json.Number("10000000000000002000"), "largest uint": json.Number("18446744073709551615"),
		"number": json.Number("1000000000000000100"), "exponent number": json.Number("1e+23"),
		"long fraction number": json.Number("0.12345678901234567890"), "small number": float64(5),
		"above 2^53": json.Number("9007199254740993"), "2^53": float64(9007199254740992),
		"-2^53": float64(-9007199254740992),
		"small": float64(4096), "float": float64(1800000000000000256), "exponent float": 1e23, "ratio": 0.1,
		"float32": 0.100000001490116119384765625, "large float32": float64(16777216),
		"pointer": json.Number("-1800000000000000300"), "float pointer": float64(1800000000000000256),
		"below -2^53": json.Number("-9007199254740993"), "named keys": map[string]any{"f": float64(1800000000000000256)},
		"encodes itself": json.Number("1800000000000000300"),
		"list": []any{
			json.Number("-1000000000000000100"),
			map[string]any{
				"int": json.Number("1000000000000000100"), "float": float64(1800000000000000256), "small": float64(7),
			},
			float64(7),
		},
		"ints":            []any{json.Number("1800000000000000300"), float64(1)},
		"floats":          []any{float64(1800000000000000256), 0.5},
		"int map":         map[string]any{"id": json.Number("10000000000000002000")},
		"raw":             map[string]any{"id": json.Number("1800000000000000300")},
		"struct":          map[string]any{"id": json.Number("1800000000000000300"), "ratio": json.Number("0.5")},
		"enable_thinking": true, "mode": "fast", "none": nil,
	} {
		assert.Contains(t, got, name)
		assert.Equal(t, want, got[name], name)
	}
	assert.Len(t, got, len(options))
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
