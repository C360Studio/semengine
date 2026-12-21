package config

import (
	"fmt"
	"sync"
	"testing"

	"github.com/c360studio/semengine/types"
)

func TestSafeConfig_ThreadSafety(t *testing.T) {
	// Create a base config
	baseConfig := &Config{
		Platform: PlatformConfig{
			Org:  "c360",
			ID:   "test-platform",
			Type: "vessel",
		},
		Components: make(ComponentConfigs),
	}

	safeConfig := NewSafeConfig(baseConfig)

	const numGoroutines = 100
	const numOperations = 1000

	var wg sync.WaitGroup
	errors := make(chan error, numGoroutines)

	// Start multiple goroutines doing concurrent reads
	for i := 0; i < numGoroutines/2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				cfg := safeConfig.Get()
				if cfg == nil {
					errors <- fmt.Errorf("Got nil config")
					return
				}
				if cfg.Platform.ID != "test-platform" && cfg.Platform.ID != "updated-platform" {
					errors <- fmt.Errorf("Unexpected platform ID: %s", cfg.Platform.ID)
					return
				}
			}
		}()
	}

	// Start multiple goroutines doing concurrent updates
	for i := 0; i < numGoroutines/2; i++ {
		wg.Add(1)
		go func(_ int) {
			defer wg.Done()
			for j := 0; j < numOperations/10; j++ { // Fewer updates than reads
				err := safeConfig.Mutate(func(cfg *Config) error {
					cfg.Platform.ID = "updated-platform"
					return nil
				})
				if err != nil {
					errors <- fmt.Errorf("Mutate failed: %w", err)
					return
				}
			}
		}(i)
	}

	// A deadlock here is caught by go test's own timeout, which prints every goroutine's stack; a
	// fixed limit of this test's own would fail a slow run that has no deadlock.
	wg.Wait()
	close(errors)
	for err := range errors {
		t.Fatalf("Concurrent access error: %v", err)
	}
}

func TestSafeConfig_NilHandling(t *testing.T) {
	// Test with nil config
	safeConfig := NewSafeConfig(nil)

	cfg := safeConfig.Get()
	if cfg == nil {
		t.Error("SafeConfig.Get() should not return nil even with nil base config")
	}
}

func TestSafeConfig_ValidationDuringMutate(t *testing.T) {
	safeConfig := NewSafeConfig(&Config{
		Platform: PlatformConfig{
			Org: "c360",
			ID:  "test",
		},
	})

	// The starting configuration is valid, so the refusal below is the change's.
	if err := safeConfig.Mutate(func(*Config) error { return nil }); err != nil {
		t.Fatalf("Mutate with no change: %v", err)
	}

	// A change that leaves the configuration invalid (no platform ID) is refused.
	err := safeConfig.Mutate(func(cfg *Config) error {
		cfg.Platform.ID = ""
		return nil
	})
	if err == nil {
		t.Error("Mutate leaving an invalid config should fail validation")
	}

	// Original config should remain unchanged
	cfg := safeConfig.Get()
	if cfg.Platform.ID != "test" {
		t.Error("Original config was modified after failed update")
	}
}

func TestSafeConfig_DeepCopy(t *testing.T) {
	baseConfig := &Config{
		Platform: PlatformConfig{
			Org:          "c360",
			ID:           "test",
			Capabilities: []string{"radar", "ctd"},
		},
		Components: make(ComponentConfigs),
	}

	safeConfig := NewSafeConfig(baseConfig)

	// Get a copy
	cfg1 := safeConfig.Get()
	cfg2 := safeConfig.Get()

	// Modify cfg1
	cfg1.Platform.ID = "modified"
	cfg1.Platform.Capabilities = append(cfg1.Platform.Capabilities, "new-capability")
	// Components is now a map, add a test component
	cfg1.Components["test-component"] = types.ComponentConfig{}

	// cfg2 should be unchanged
	if cfg2.Platform.ID != "test" {
		t.Error("Deep copy failed - cfg2 was affected by cfg1 modification")
	}

	if len(cfg2.Platform.Capabilities) != 2 {
		t.Error("Deep copy failed - cfg2 capabilities were affected")
	}

	// Components is a map, check it wasn't modified
	if len(cfg2.Components) != 0 {
		t.Error("Deep copy failed - cfg2 components were affected")
	}

	// Original config should also be unchanged
	originalCfg := safeConfig.Get()
	if originalCfg.Platform.ID != "test" {
		t.Error("Original config was modified")
	}
}

func TestConfigClone(t *testing.T) {
	tests := []struct {
		name   string
		config *Config
	}{
		{
			name:   "nil config",
			config: nil,
		},
		{
			name:   "empty config",
			config: &Config{},
		},
		{
			name: "full config",
			config: &Config{
				Platform: PlatformConfig{
					Org:          "c360",
					ID:           "test",
					Type:         "vessel",
					Region:       "gulf_mexico",
					Capabilities: []string{"radar", "ctd"},
				},
				Components: make(ComponentConfigs),
				NATS: NATSConfig{
					URLs: []string{"nats://a.invalid:14222"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clone := tt.config.Clone()

			if tt.config == nil {
				if clone == nil {
					t.Error("Clone of nil should return empty config, not nil")
				}
				return
			}

			// Verify deep copy by modifying original
			if tt.config.Platform.Capabilities != nil {
				originalLen := len(tt.config.Platform.Capabilities)
				tt.config.Platform.Capabilities = append(tt.config.Platform.Capabilities, "new-capability")

				if len(clone.Platform.Capabilities) != originalLen {
					t.Error("Clone was affected by original modification")
				}
			}

			// Components is now a map, test map modification
			if tt.config.Components != nil {
				originalLen := len(tt.config.Components)
				tt.config.Components["new-component"] = types.ComponentConfig{}

				if len(clone.Components) != originalLen {
					t.Error("Clone was affected by original modification")
				}
			}
		})
	}
}

// TestSafeConfig_MutateNoLostUpdate: many goroutines each add a distinct
// component via Mutate concurrently, and every one must survive. A lock released
// between the read and the swap would drop updates under this interleaving, and
// -race would not flag it, because each locked step is safe on its own; so this
// asserts on the surviving count.
func TestSafeConfig_MutateNoLostUpdate(t *testing.T) {
	base := &Config{
		Platform:   PlatformConfig{Org: "c360", ID: "test-platform", Type: "vessel"},
		Components: make(ComponentConfigs),
	}
	sc := NewSafeConfig(base)

	const n = 200
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			name := fmt.Sprintf("comp-%03d", i)
			_ = sc.Mutate(func(cfg *Config) error {
				if cfg.Components == nil {
					cfg.Components = make(ComponentConfigs)
				}
				cfg.Components[name] = types.ComponentConfig{
					Type: types.ComponentTypeProcessor, Name: "test", Enabled: true,
				}
				return nil
			})
		}(i)
	}
	wg.Wait()

	got := sc.Get()
	if len(got.Components) != n {
		t.Fatalf("lost updates: got %d components, want %d (concurrent Mutate must not drop writes)", len(got.Components), n)
	}
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("comp-%03d", i)
		if _, ok := got.Components[name]; !ok {
			t.Errorf("component %s was lost", name)
		}
	}
}

// TestSafeConfig_MutateAbortOnError verifies a fn error aborts the swap (no change)
// and the returned error propagates.
func TestSafeConfig_MutateAbortOnError(t *testing.T) {
	base := &Config{
		Platform:   PlatformConfig{Org: "c360", ID: "test-platform", Type: "vessel"},
		Components: ComponentConfigs{"keep": {Type: types.ComponentTypeProcessor, Name: "test", Enabled: true}},
	}
	sc := NewSafeConfig(base)

	sentinel := fmt.Errorf("abort")
	err := sc.Mutate(func(cfg *Config) error {
		cfg.Components["should-not-persist"] = types.ComponentConfig{Type: types.ComponentTypeProcessor, Name: "x", Enabled: true}
		return sentinel
	})
	if err != sentinel {
		t.Fatalf("Mutate should return fn's error, got %v", err)
	}

	got := sc.Get()
	if _, ok := got.Components["should-not-persist"]; ok {
		t.Error("aborted Mutate must not swap in the draft")
	}
	if _, ok := got.Components["keep"]; !ok {
		t.Error("original config must be intact after an aborted Mutate")
	}
}
