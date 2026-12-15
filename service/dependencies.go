package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/types"
)

// Dependencies provides the standard dependencies that all services receive.
// Services should use HTTP or NATS RPC for inter-service communication.
type Dependencies struct {
	NATSClient        *natsclient.Client
	MetricsRegistry   *metric.MetricsRegistry
	Logger            *slog.Logger
	Platform          types.PlatformMeta        // Platform identity
	Manager           *config.Manager           // Centralized configuration management
	ComponentRegistry *component.Registry       // Component registry for ComponentManager
	PayloadRegistry   *payloadregistry.Registry // Shared payload registry plumbed to component deps
	ServiceManager    *Manager                  // The manager that constructs the service

	// BootConfig, when set, is the configuration this boot runs: the one the
	// program captured from Manager after its Start, with any change it makes for
	// this run only. NewComponentManager and NewMetrics then read a copy of it and
	// not Manager's current configuration, so a setting stored after the capture
	// waits for the next boot. In the copy, a number in a model endpoint's Options is
	// a float64, or a json.Number when a float64 would change it. Nil means they read Manager's. A constructor a
	// product writes must read it the same way. Manager stays the live one that
	// /health and /services report on.
	BootConfig *config.Config
}

// copyBootConfig returns a deep copy of d.BootConfig, which must be set.
// config.Config.Clone does not do: given settings that are not valid JSON, which
// a program editing its capture can leave, it returns a copy sharing the
// caller's maps and no error. It also rounds a large integer in a model
// endpoint's options.
func (d *Dependencies) copyBootConfig() (*config.Config, error) {
	data, err := json.Marshal(d.BootConfig)
	if err != nil {
		return nil, fmt.Errorf("copy deps.BootConfig: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var copied config.Config
	if err := decoder.Decode(&copied); err != nil {
		return nil, fmt.Errorf("copy deps.BootConfig: %w", err)
	}
	if copied.ModelRegistry != nil {
		for _, endpoint := range copied.ModelRegistry.Endpoints {
			if endpoint != nil {
				floatNumbers(endpoint.Options)
			}
		}
	}
	return &copied, nil
}

// floatNumbers replaces, at any depth of value, each json.Number that a float64
// holds without changing its text by that float64, the type a reader of these
// options gets from the configuration manager. Any other number stays a
// json.Number, so it keeps every digit. It returns the value to store.
func floatNumbers(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, element := range typed {
			typed[key] = floatNumbers(element)
		}
	case []any:
		for i, element := range typed {
			typed[i] = floatNumbers(element)
		}
	case json.Number:
		float, err := typed.Float64()
		if err != nil {
			return typed
		}
		if text, err := json.Marshal(float); err == nil && string(text) == typed.String() {
			return float
		}
	}
	return value
}

// Constructor defines the standard constructor signature for all services.
// Every service must have a constructor that follows this pattern.
// The constructor receives raw JSON config and must handle its own parsing.
type Constructor func(rawConfig json.RawMessage, deps *Dependencies) (Service, error)
