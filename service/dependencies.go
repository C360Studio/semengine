package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strconv"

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
	// waits for the next boot. In the copy, a number in a model endpoint's Options
	// is a float64, as it is in Manager's configuration, when the float64 equals the
	// number given here; any other is a json.Number with the digits it has in JSON.
	// Nil means they read Manager's. A constructor a product writes must read it the
	// same way. Manager stays the live one that /health and /services report on.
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
		for name, endpoint := range copied.ModelRegistry.Endpoints {
			if given := d.BootConfig.ModelRegistry.Endpoints[name]; given != nil && endpoint != nil {
				floatEqualNumbers(endpoint.Options, reflect.ValueOf(given.Options))
			}
		}
	}
	return &copied, nil
}

// maxExactInteger is 2^53. A float64 holds every integer from -2^53 to 2^53.
const maxExactInteger = 1 << 53

// floatEqualNumbers replaces, at any depth of copied, each json.Number by a
// float64 where that float64 equals the number given, and returns the value to
// store. copied is what given decoded to after encoding it to JSON. The digits
// alone do not tell: int64(1800000000000000300) and float64(1800000000000000256)
// encode to the same ones. So a number becomes a float64 only when given is a
// float that those digits parse back to, or when it is an integer within
// maxExactInteger. Every other number keeps its digits as a json.Number.
func floatEqualNumbers(copied any, given reflect.Value) any {
	for given.Kind() == reflect.Interface || given.Kind() == reflect.Pointer {
		given = given.Elem()
	}
	switch typed := copied.(type) {
	case map[string]any:
		for key, element := range typed {
			var from reflect.Value
			if given.Kind() == reflect.Map && given.Type().Key().Kind() == reflect.String {
				from = given.MapIndex(reflect.ValueOf(key).Convert(given.Type().Key()))
			}
			typed[key] = floatEqualNumbers(element, from)
		}
	case []any:
		for i, element := range typed {
			var from reflect.Value
			if given.Kind() == reflect.Slice && given.Len() == len(typed) {
				from = given.Index(i)
			}
			typed[i] = floatEqualNumbers(element, from)
		}
	case json.Number:
		if given.IsValid() && given.CanFloat() {
			float, err := strconv.ParseFloat(typed.String(), given.Type().Bits())
			if err == nil && float == given.Float() {
				return float
			}
			return typed
		}
		integer, err := typed.Int64()
		if err == nil && -maxExactInteger <= integer && integer <= maxExactInteger {
			return float64(integer)
		}
	}
	return copied
}

// Constructor defines the standard constructor signature for all services.
// Every service must have a constructor that follows this pattern.
// The constructor receives raw JSON config and must handle its own parsing.
type Constructor func(rawConfig json.RawMessage, deps *Dependencies) (Service, error)
