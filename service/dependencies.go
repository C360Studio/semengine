package service

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/security"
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
	// waits for the next boot. Nil means they read Manager's. A constructor a
	// product writes must read it the same way. Manager stays the live one that
	// /health and /services report on.
	BootConfig *config.Config
}

// copyBootConfig returns a deep copy of d.BootConfig, which must be set.
// config.Config.Clone does not do: given settings that are not valid JSON, which
// a program editing its capture can leave, it returns a copy sharing the
// caller's maps and no error.
func (d *Dependencies) copyBootConfig() (*config.Config, error) {
	data, err := json.Marshal(d.BootConfig)
	if err != nil {
		return nil, fmt.Errorf("copy deps.BootConfig: %w", err)
	}
	var copied config.Config
	if err := json.Unmarshal(data, &copied); err != nil {
		return nil, fmt.Errorf("copy deps.BootConfig: %w", err)
	}
	return &copied, nil
}

// bootSecurity returns the security block this boot runs: BootConfig's when it is
// set, else the configuration manager's current one, else the zero value.
func (d *Dependencies) bootSecurity() (security.Config, error) {
	if d.BootConfig != nil {
		bootConfig, err := d.copyBootConfig()
		if err != nil {
			return security.Config{}, err
		}
		return bootConfig.Security, nil
	}
	if d.Manager != nil {
		if current := d.Manager.GetConfig(); current != nil {
			return current.Get().Security, nil
		}
	}
	return security.Config{}, nil
}

// Constructor defines the standard constructor signature for all services.
// Every service must have a constructor that follows this pattern.
// The constructor receives raw JSON config and must handle its own parsing.
type Constructor func(rawConfig json.RawMessage, deps *Dependencies) (Service, error)
