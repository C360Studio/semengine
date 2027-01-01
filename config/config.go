package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/c360studio/semengine/internal/keycase"
	"github.com/c360studio/semengine/model"
	"github.com/c360studio/semengine/pkg/platform"
	"github.com/c360studio/semengine/pkg/security"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semengine/types"
)

// PlatformConfig is an alias for platform.Config.
//
// PlatformConfig was promoted to its own leaf package so message/ (and
// any future consumer of platform identity) can reference it without
// importing all of config. Keeping the alias preserves config.PlatformConfig
// usage at every call site that already had it. New code should prefer
// platform.Config directly. Removing the alias would be a
// mechanical rename across ~10 files; defer until there's a reason.
type PlatformConfig = platform.Config

// ComponentConfigs holds component instance configurations.
// The map key is the instance name (e.g., "udp-sensor-main").
// Components are only created if both:
// 1. Their factory has been registered via init()
// 2. They have an entry in this config map with enabled=true
type ComponentConfigs map[string]types.ComponentConfig

// Config represents the complete application configuration
// Simplified to 6 fields: Version (semver), Platform (identity), Security (TLS), NATS (connection), Services, Components
type Config struct {
	Version       string               `json:"version"` // Semantic version (e.g., "1.0.0") for KV sync control
	Platform      PlatformConfig       `json:"platform"`
	Security      security.Config      `json:"security,omitempty"` // Platform-wide security configuration
	NATS          NATSConfig           `json:"nats"`
	Services      types.ServiceConfigs `json:"services"`                 // Map of service configs
	Components    ComponentConfigs     `json:"components"`               // Map of component instance configs
	Streams       StreamConfigs        `json:"streams,omitempty"`        // Explicit JetStream stream definitions
	ModelRegistry *model.Registry      `json:"model_registry,omitempty"` // Unified model endpoint registry

	// ArchivalStreams declares ordinary streams whose contract is permanence:
	// the one exception to the finite-bounds requirement.
	ArchivalStreams ArchivalStreams `json:"archival_streams,omitempty"`

	// Product is a product's own data: any JSON value, which SemEngine carries and
	// never reads. It is empty when the document leaves the key out or sets it to
	// null. It comes from the document on every boot and is never in the bucket.
	Product json.RawMessage `json:"product,omitempty"`
}

// SafeConfig provides thread-safe access to configuration
type SafeConfig struct {
	mu     sync.RWMutex
	config *Config
}

// NewSafeConfig creates a new thread-safe config wrapper
func NewSafeConfig(cfg *Config) *SafeConfig {
	if cfg == nil {
		cfg = &Config{}
	}
	return &SafeConfig{
		config: cfg,
	}
}

// Get returns a deep copy of the current configuration
func (sc *SafeConfig) Get() *Config {
	sc.mu.RLock()
	defer sc.mu.RUnlock()
	return sc.config.Clone()
}

// Update atomically updates the configuration after validation
func (sc *SafeConfig) Update(cfg *Config) error {
	if cfg == nil {
		return fmt.Errorf("config cannot be nil")
	}

	// Validate before updating
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("config validation failed: %w", err)
	}

	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.config = cfg
	return nil
}

// Mutate atomically applies a read-modify-write to the configuration. It holds
// the write lock across the WHOLE clone → mutate → validate → swap sequence, so
// two concurrent mutations cannot lose one another's change. Without this, a
// caller doing Get() (a clone) → mutate → Update() races another doing the
// same: each starts from the same base and the second swap clobbers the first.
// -race does not flag it — each Get/Update is individually locked; the
// atomicity violation is at the compound level.
//
// fn receives a private deep copy it may mutate freely; returning a non-nil error
// aborts the mutation with no change. The result is validated before the swap.
//
// Re-entrancy contract: fn MUST NOT call any SafeConfig method (Get/Update/Mutate)
// — it operates only on the draft it is handed, or it self-deadlocks on sc.mu. Do
// post-mutation side effects (KV writes, subscriber notification) AFTER Mutate
// returns; capture any value they need into a variable inside fn.
//
// Unlike Update, validation runs INSIDE the write lock (it must, to keep the whole
// RMW atomic). Validate does filesystem I/O (os.Stat) when TLS is configured, so a
// mutation briefly blocks concurrent Get() readers — acceptable because config
// mutations are rare and off the hot path.
func (sc *SafeConfig) Mutate(fn func(*Config) error) error {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	draft := sc.config.Clone()
	if err := fn(draft); err != nil {
		return err
	}
	if err := draft.Validate(); err != nil {
		return fmt.Errorf("config validation failed: %w", err)
	}
	sc.config = draft
	return nil
}

// Clone creates a deep copy of the configuration. One that does not survive a
// JSON round trip is copied shallowly instead, except for its component map: a
// draft is edited there before the edit is known to be accepted.
func (c *Config) Clone() *Config {
	if c == nil {
		return &Config{}
	}

	// Use JSON marshaling/unmarshaling for deep copy
	data, err := json.Marshal(c)
	if err != nil {
		// Fallback to shallow copy if marshaling fails
		copied := *c
		copied.Components = maps.Clone(c.Components)
		return &copied
	}

	var clone Config
	if err := json.Unmarshal(data, &clone); err != nil {
		// Fallback to shallow copy if unmarshaling fails
		copied := *c
		copied.Components = maps.Clone(c.Components)
		return &copied
	}

	return &clone
}

// NATSConfig defines NATS connection settings. It carries only the settings
// something reads: boot dials URLs, and VerifyJetStreamLimits reads JetStream.
// Inline credentials and reconnect settings are refused at load
// (unappliedNATSKeys). LoadFileWithNATSOptions and LoadFromBytesWithNATSOptions
// return the files to log in with and the TLS settings as client options, not
// here.
type NATSConfig struct {
	URLs      []string        `json:"urls,omitempty"`
	JetStream JetStreamConfig `json:"jetstream,omitempty"`
}

// JetStreamConfig for JetStream settings. MaxMemory and MaxFileStore are
// verification hints; JetStream account limits are exclusively server-side configuration via
// nats.conf — the nats.go SDK exposes AccountInfo as read-only and
// offers no client-side mutation surface, so the framework cannot push
// operator intent. What it CAN do is compare configured-vs-server at
// boot and Warn on gap (see StreamsManager.VerifyJetStreamLimits) so an
// operator who set max_file_store: 10GB in the framework config but
// didn't update nats.conf isn't left wondering why stream-create
// eventually fails with "insufficient storage resources".
type JetStreamConfig struct {
	Enabled bool `json:"enabled"`
	// MaxMemory is the operator's expected server-side
	// max_memory_store limit. VerifyJetStreamLimits Warns at boot if
	// this exceeds the server's actual AccountInfo.Limits.MaxMemory.
	// 0 disables the check (the default for operators who manage
	// JetStream sizing entirely via nats.conf without surfacing intent
	// in the framework config).
	MaxMemory int64 `json:"max_memory,omitempty"`
	// MaxFileStore is the operator's expected server-side
	// max_file_store limit. Same Warn-on-gap semantics as MaxMemory.
	MaxFileStore int64 `json:"max_file_store,omitempty"`
}

// Validate checks the configuration for use on this host: ValidateDocument,
// then the host checks: each configured server certificate, server key and
// client CA file exists, and a warning on standard error when client
// certificate verification is switched off.
func (c *Config) Validate() error {
	if err := c.ValidateDocument(); err != nil {
		return err
	}
	if err := c.validateSecurityFiles(); err != nil {
		return fmt.Errorf("security configuration: %w", err)
	}
	return nil
}

// ValidateDocument checks the configuration document alone: it reads no file
// and writes nothing, so offline review (composition.Validate) judges a
// deployment's document the same way on any machine. It reads nothing from
// outside the document. Component entries are visited in instance
// name order, so the first error for a document is the same on every call.
// Like Validate, it lowercases platform.org in place.
func (c *Config) ValidateDocument() error {
	// Validate and normalize org
	if c.Platform.Org == "" {
		return errors.New("platform.org is required")
	}

	// Normalize org to lowercase
	c.Platform.Org = strings.ToLower(c.Platform.Org)

	// Validate org is NATS-subject compatible
	if !isValidNATSSubjectPart(c.Platform.Org) {
		return fmt.Errorf(
			"platform.org '%s' is not valid for NATS subjects (must be alphanumeric with dots, dashes, underscore s)",
			c.Platform.Org,
		)
	}

	if c.Platform.ID == "" {
		return errors.New("platform.id is required")
	}
	if err := validateAuthorityPair(c.Platform.Org, c.Platform.ID); err != nil {
		return err
	}

	// Validate Security Configuration
	if err := c.validateSecurity(); err != nil {
		return fmt.Errorf("security configuration: %w", err)
	}

	// Validate Components
	for _, instanceName := range slices.Sorted(maps.Keys(c.Components)) {
		if instanceName == "" {
			return errors.New("component instance name cannot be empty")
		}
		if err := c.Components[instanceName].Validate(); err != nil {
			return fmt.Errorf("component %s: %w", instanceName, err)
		}
	}

	// Validate stream declarations: the backing-stream prohibition, and the
	// bounds contract every ordinary stream owes. This runs here, and not only
	// in the provisioner, because an operator's validation run reports a
	// configuration valid before any stream is ensured — so without it a
	// config that hard-fails boot would be greenlit by the very check an
	// operator uses to avoid that.
	// Resolution is pure and I/O-free precisely so it can run here, which is
	// also what lets the port-derived lane be checked at validation rather than
	// only at boot.
	if _, err := ValidateStreamDeclarations(c); err != nil {
		return fmt.Errorf("streams: %w", err)
	}

	// Validate model registry if present
	if c.ModelRegistry != nil {
		if err := c.ModelRegistry.Validate(); err != nil {
			return fmt.Errorf("model_registry: %w", err)
		}
	}

	return nil
}

// isValidNATSSubjectPart checks if a string is valid for use in NATS subjects.
// Valid characters are alphanumeric, dots, dashes, and underscore s.
func isValidNATSSubjectPart(s string) bool {
	if len(s) == 0 {
		return false
	}

	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) &&
			r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return true
}

// validateSecurity is the document half of the security checks: required
// fields and TLS versions. Validate adds validateSecurityFiles.
func (c *Config) validateSecurity() error {
	// Validate Server TLS
	if c.Security.TLS.Server.Enabled {
		if c.Security.TLS.Server.CertFile == "" {
			return errors.New("tls.server.cert_file is required when TLS is enabled")
		}
		if c.Security.TLS.Server.KeyFile == "" {
			return errors.New("tls.server.key_file is required when TLS is enabled")
		}

		// Validate MinVersion if specified
		if c.Security.TLS.Server.MinVersion != "" {
			if err := validateTLSVersion(c.Security.TLS.Server.MinVersion); err != nil {
				return fmt.Errorf("tls.server.min_version: %w", err)
			}
		}
	}

	// Validate MinVersion if specified
	if c.Security.TLS.Client.MinVersion != "" {
		if err := validateTLSVersion(c.Security.TLS.Client.MinVersion); err != nil {
			return fmt.Errorf("tls.client.min_version: %w", err)
		}
	}

	return nil
}

// validateSecurityFiles is Validate's host half of the security checks: the
// configured TLS files exist on this machine, and switching off client
// certificate verification is announced on standard error.
func (c *Config) validateSecurityFiles() error {
	if c.Security.TLS.Server.Enabled {
		if _, err := os.Stat(c.Security.TLS.Server.CertFile); err != nil {
			return fmt.Errorf("tls.server.cert_file: %w", err)
		}
		if _, err := os.Stat(c.Security.TLS.Server.KeyFile); err != nil {
			return fmt.Errorf("tls.server.key_file: %w", err)
		}
	}

	for i, caFile := range c.Security.TLS.Client.CAFiles {
		if _, err := os.Stat(caFile); err != nil {
			return fmt.Errorf("tls.client.ca_files[%d]: %w", i, err)
		}
	}

	if c.Security.TLS.Client.InsecureSkipVerify {
		_, _ = fmt.Fprintf(
			os.Stderr,
			"WARNING: TLS certificate verification is disabled (insecure_skip_verify=true). This should only be used in development/testing!\n",
		)
	}

	return nil
}

// validateTLSVersion checks if a TLS version string is valid
func validateTLSVersion(version string) error {
	switch version {
	case "1.2", "1.3":
		return nil
	default:
		return fmt.Errorf("invalid TLS version %q (must be \"1.2\" or \"1.3\")", version)
	}
}

// Loader loads one configuration document over the defaults.
type Loader struct {
	envPrefix string
}

// NewLoader creates a new configuration loader.
func NewLoader() *Loader {
	return &Loader{envPrefix: "SEMENGINE"}
}

// LoadFile loads configuration from a single file. It applies the defaults,
// the document, the environment overrides and the authority-pair reserve; it
// does not call Validate, which the caller does.
func (l *Loader) LoadFile(path string) (*Config, error) {
	rawConfig, err := l.loadRawJSON(path)
	if err != nil {
		return nil, fmt.Errorf("failed to load %s: %w", path, err)
	}
	cfg, err := l.mergeFromMap(l.getDefaults(), rawConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to load %s: %w", path, err)
	}
	return l.applyEnvAndReserve(cfg)
}

// LoadFromBytes loads configuration from JSON bytes.
// This is useful when you need to pre-process the configuration (e.g., environment
// variable expansion) before loading.
//
// The data is merged with the defaults exactly as LoadFile merges a file.
func (l *Loader) LoadFromBytes(data []byte) (*Config, error) {
	rawConfig, err := l.loadRawJSONFromBytes(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}
	cfg, err := l.mergeFromMap(l.getDefaults(), rawConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}
	return l.applyEnvAndReserve(cfg)
}

// applyEnvAndReserve is the tail both loaders share: the environment
// overrides, then the declared-pair reserve.
func (l *Loader) applyEnvAndReserve(cfg *Config) (*Config, error) {
	if err := l.rejectUnappliedEnv(); err != nil {
		return nil, err
	}
	l.applyEnvOverrides(cfg)

	// The declared-pair reserve runs on EVERY load: it is the one boundary
	// that knows this pair is a declaration, and a binary that skipped it
	// would mint a pair it can never carry (ADR-104).
	if err := validateDeclaredAuthorityPair(cfg.Platform.Org, cfg.Platform.ID); err != nil {
		return nil, err
	}
	return cfg, nil
}

// loadRawJSONFromBytes parses JSON bytes into a configuration map, refusing a
// key loading does not accept. LoadFile and LoadFromBytes parse through it, so
// their rules cannot diverge.
func (l *Loader) loadRawJSONFromBytes(data []byte) (map[string]any, error) {
	rawConfig, err := parseDocument(data)
	if err != nil {
		return nil, err
	}
	if err := rejectKeys(rawConfig); err != nil {
		return nil, err
	}
	return rawConfig, nil
}

// parseDocument parses a document within the size and depth limits. Its keys
// are not checked.
func parseDocument(data []byte) (map[string]any, error) {
	// Validate size to prevent DoS
	if len(data) > maxConfigSize {
		return nil, fmt.Errorf("config data too large: %d bytes > %d", len(data), maxConfigSize)
	}

	// Validate JSON depth to prevent DoS
	if err := validateJSONDepth(data); err != nil {
		return nil, fmt.Errorf("invalid JSON structure: %w", err)
	}

	return decodeObject(data)
}

// rejectKeys refuses a document that sets a key loading does not accept. The
// refusals with a more useful message run first: an undeclared key is the rest.
// natsKeys are keys of the nats section the caller accepts and has removed, which
// an undeclared key's refusal lists too.
func rejectKeys(raw map[string]any, natsKeys ...string) error {
	if err := rejectRemovedPlatformFields(raw); err != nil {
		return err
	}
	if err := rejectUnappliedNATSKeys(raw); err != nil {
		return err
	}
	if err := rejectCaseVariantKeys(raw); err != nil {
		return err
	}
	return rejectUndeclaredKeys(raw, natsKeys...)
}

// decodeObject decodes exactly one JSON value into a map, keeping each number
// as written (json.Number). A float64 would round an integer above 2^53 in a
// component's raw config, and would round 1.0000000000000001 to an integer an
// int64 field accepts, before the merge's typed decode sees it.
func decodeObject(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errors.New("the document is null, not a JSON object")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after the JSON document")
	}
	return m, nil
}

// getDefaults returns default configuration
func (l *Loader) getDefaults() *Config {
	return &Config{
		Platform: PlatformConfig{
			Region: "gulf_mexico",
		},
		NATS: NATSConfig{
			URLs: []string{"nats://localhost:4222"},
			JetStream: JetStreamConfig{
				Enabled: true,
			},
		},
		Services: types.ServiceConfigs{
			"heartbeat": types.ServiceConfig{
				Enabled: true,
				Config:  json.RawMessage(`{"interval": "30s"}`),
			},
		},
		// Graph and ObjectStore configuration moved to components
	}
}

// loadRawJSON loads configuration from a JSON file as a map.
func (l *Loader) loadRawJSON(path string) (map[string]any, error) {
	data, err := safeReadFile(path)
	if err != nil {
		return nil, err
	}
	return l.loadRawJSONFromBytes(data)
}

// mergeFromMap merges configuration from a raw map, only overriding fields
// present in the map. A value that does not fit its field is an error, never
// the defaults in its place.
func (l *Loader) mergeFromMap(base *Config, override map[string]any) (*Config, error) {
	baseJSON, err := json.Marshal(base)
	if err != nil {
		return nil, err
	}
	baseMap, err := decodeObject(baseJSON)
	if err != nil {
		return nil, err
	}

	mergedJSON, err := json.Marshal(l.deepMergeMaps(baseMap, override))
	if err != nil {
		return nil, err
	}
	var merged Config
	if err := json.Unmarshal(mergedJSON, &merged); err != nil {
		return nil, err
	}
	return &merged, nil
}

// deepMergeMaps recursively merges two maps, with override taking precedence
func (l *Loader) deepMergeMaps(base, override map[string]any) map[string]any {
	result := make(map[string]any)

	// Copy base values
	for k, v := range base {
		result[k] = v
	}

	// Override with values from override map
	for k, v := range override {
		if v == nil {
			continue
		}

		// If both base and override have maps at this key, merge them
		if baseMap, baseOk := base[k].(map[string]any); baseOk {
			if overrideMap, overrideOk := v.(map[string]any); overrideOk {
				result[k] = l.deepMergeMaps(baseMap, overrideMap)
				continue
			}
		}

		// Otherwise, override takes precedence
		result[k] = v
	}

	return result
}

// parseDurationWithDays parses durations that may include days (e.g., "14d").
// A day count a time.Duration cannot hold is refused, because the multiplication
// would wrap to an unrelated duration.
func parseDurationWithDays(s string) (time.Duration, error) {
	if strings.HasSuffix(s, "d") {
		days := strings.TrimSuffix(s, "d")
		n, err := strconv.Atoi(days)
		if err != nil {
			return 0, err
		}
		const maxDays = int(math.MaxInt64 / (24 * time.Hour))
		if n > maxDays || n < -maxDays {
			return 0, fmt.Errorf("day count %d is outside the supported range of %d days", n, maxDays)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

// applyEnvOverrides applies environment variable overrides
func (l *Loader) applyEnvOverrides(cfg *Config) {
	// Platform overrides
	if val := os.Getenv(l.envPrefix + "_PLATFORM_ID"); val != "" {
		cfg.Platform.ID = val
	}
	if val := os.Getenv(l.envPrefix + "_PLATFORM_TYPE"); val != "" {
		cfg.Platform.Type = val
	}
	if val := os.Getenv(l.envPrefix + "_PLATFORM_REGION"); val != "" {
		cfg.Platform.Region = val
	}

	// NATS overrides
	if val := os.Getenv(l.envPrefix + "_NATS_URLS"); val != "" {
		cfg.NATS.URLs = strings.Split(val, ",")
	}
}

// unappliedNATSEnv are NATS credential overrides SemEngine does not apply yet:
// no field carries them until boot wires the client. A set one fails the load
// rather than being dropped.
var unappliedNATSEnv = []string{"_NATS_USERNAME", "_NATS_PASSWORD", "_NATS_TOKEN"}

// rejectUnappliedEnv fails the load when an unapplied credential variable is
// set and not empty, naming it.
func (l *Loader) rejectUnappliedEnv() error {
	for _, suffix := range unappliedNATSEnv {
		name := l.envPrefix + suffix
		if os.Getenv(name) != "" {
			return fmt.Errorf("environment variable %s is set, but NATS credentials are not applied yet: unset it", name)
		}
	}
	return nil
}

// GetOrg returns the organization from platform config
func (c *Config) GetOrg() string {
	return c.Platform.Org
}

// GetPlatform returns the minting deployment authority: platform.id, the one
// identity field (ADR-102, ruled O-2; platform.instance_id was removed).
func (c *Config) GetPlatform() string {
	return c.Platform.ID
}

// mintedSuffixBytes is what the framework's entropy suffix costs the authority
// pair: one separator plus six lowercase hex bytes (ADR-104). It is reserved at
// configuration load rather than checked after the mint, because by then the
// suffixed identifier has been durably Created and ADR-102 d7 forbids rewriting
// a minted authority — a pair discovered to be too long at that point could
// never boot again.
const mintedSuffixBytes = len("-") + 6

// maxDeclarableAuthorityPairBytes is the budget for a pair as DECLARED — in a
// configuration document, before the framework mints anything onto it. It is
// the family-table budget less the entropy suffix that will be minted onto
// platform.id.
//
// It is deliberately NOT the bound on an effective pair. The reserve is a fact
// about a declaration, not about a pair: an effective pair already carries the
// suffix, so bounding it here too would reserve the same seven bytes twice and
// refuse every declaration in (156, 163] at Start after it had passed load.
func maxDeclarableAuthorityPairBytes() int {
	return semtypes.MaxAuthorityPairBytes() - mintedSuffixBytes
}

// validateDeclaredAuthorityPair bounds platform.org + platform.id as the
// configuration document declares them, reserving the seven bytes of the
// ADR-104 entropy suffix that will be minted onto platform.id at first boot.
//
// It runs at the load boundary — the one place that sees a pair which is
// certainly a declaration — and nowhere else. Reserving at load is what stops a
// pair that fits only unsuffixed from being durably recorded and then refused
// forever, which ADR-102 decision 7 makes unrepairable.
func validateDeclaredAuthorityPair(org, id string) error {
	pair := len(org) + len(id)
	if pair <= maxDeclarableAuthorityPairBytes() {
		return nil
	}
	binding := semtypes.LongestFrameworkIdentityFamily()
	return fmt.Errorf(
		"platform.org + platform.id is %d bytes; a declared authority pair may not exceed %d bytes — the %d-byte budget the %s identity family (%d fixed bytes) leaves under the %d-byte entity-ID bound, less the %d bytes of the entropy suffix the framework mints onto platform.id on first boot (ADR-104)",
		pair, maxDeclarableAuthorityPairBytes(), semtypes.MaxAuthorityPairBytes(),
		binding.Name, binding.FixedBytes(), semtypes.MaxEntityIDBytes, mintedSuffixBytes,
	)
}

// validateAuthorityPair bounds an EFFECTIVE platform.org + platform.id so every
// framework identity family fits under the canonical 256-byte entity-ID bound
// (ADR-102, amending ADR-076). The budget is derived from the framework's own
// family table, never configured by the operator, and the second check is by
// observation rather than arithmetic: the binding family's identity is composed
// under the pair and must validate, which also refuses an org or id that is not
// one canonical entity-ID segment.
//
// Effective means "the pair this deployment actually mints under": the minted
// identifier, an adopted platform_identity record's, or the running
// configuration's. Those already carry whatever suffix they will ever carry, so
// this bound is the family-table budget with NO reserve —
// validateDeclaredAuthorityPair owns the reserve, at the load boundary. Every
// effective-pair site shares this one rule, so none of them can admit a pair
// another rejects.
func validateAuthorityPair(org, id string) error {
	binding := semtypes.LongestFrameworkIdentityFamily()
	if pair := len(org) + len(id); pair > semtypes.MaxAuthorityPairBytes() {
		return fmt.Errorf(
			"platform.org + platform.id is %d bytes; the authority pair may not exceed %d bytes so that the %s identity family (%d fixed bytes) fits the %d-byte entity-ID bound",
			pair, semtypes.MaxAuthorityPairBytes(), binding.Name, binding.FixedBytes(), semtypes.MaxEntityIDBytes,
		)
	}
	if _, err := binding.EntityID(org, id, strings.Repeat("0", binding.InstanceBytes)); err != nil {
		return fmt.Errorf("platform.org %q / platform.id %q cannot carry the %s identity family: %w", org, id, binding.Name, err)
	}
	return nil
}

// removedPlatformFields maps every field withdrawn from the platform block to
// the guidance that replaces it. encoding/json silently DROPS a key with no
// matching struct field, so without this probe an operator upgrading past
// ADR-102 would keep `instance_id` in their config, see no error, and mint
// under platform.id instead of the value they believed was their authority.
var removedPlatformFields = map[string]string{
	"instance_id": "removed (ADR-102, BREAKING): platform.id is the single deployment authority field and positions 1-2 of every minted entity ID. Delete instance_id and put its value in platform.id",
}

// rejectRemovedPlatformFields fails the load when a withdrawn platform field is
// present, naming its replacement.
//
// Keys match in any letter case, as encoding/json matches field names.
func rejectRemovedPlatformFields(raw map[string]any) error {
	platform := objectsFolded([]map[string]any{raw}, "platform")
	for field, guidance := range removedPlatformFields {
		if hasKeyFolded(platform, field) {
			return fmt.Errorf("config field platform.%s was %s", field, guidance)
		}
	}
	return nil
}

// unappliedNATSKeys and unappliedJetStreamKeys are settings nothing in
// SemEngine applies yet. encoding/json would drop them silently, since no field
// carries them, so a document that sets one, whatever its value, is refused,
// naming the key. Each is accepted again once the code that builds the NATS
// client applies it.
var (
	unappliedNATSKeys      = []string{"username", "password", "token", "tls", "max_reconnects", "reconnect_wait"}
	unappliedJetStreamKeys = []string{"domain", "retention_policy", "replication_factor"}
)

// rejectUnappliedNATSKeys fails the load when the document sets an unapplied
// NATS key. Keys match in any letter case, as encoding/json matches field
// names; the error names the canonical key. A nats block that is not an
// object is left to the decoder.
func rejectUnappliedNATSKeys(raw map[string]any) error {
	nats := objectsFolded([]map[string]any{raw}, "nats")
	for _, key := range unappliedNATSKeys {
		if hasKeyFolded(nats, key) {
			return fmt.Errorf("config key nats.%s is not applied yet: remove it", key)
		}
	}
	jetStream := objectsFolded(nats, "jetstream")
	for _, key := range unappliedJetStreamKeys {
		if hasKeyFolded(jetStream, key) {
			return fmt.Errorf("config key nats.jetstream.%s is not applied yet: remove it", key)
		}
	}
	return nil
}

// rejectCaseVariantKeys fails the load when a key differs from the name of the
// struct field it decodes into only in letter case, naming both spellings.
// encoding/json would match such a key to the field, and the merge with the
// defaults would then drop or apply it depending on what the defaults hold.
// Map keys are names a deployment chooses and are not checked; nor are
// json.RawMessage and map[string]any payloads, which their owners decode. A
// service entry decodes itself into its own tagged fields, so the check enters it.
func rejectCaseVariantKeys(raw map[string]any) error {
	return keycase.Check(raw, reflect.TypeFor[Config](), "", reflect.TypeFor[types.ServiceConfig]())
}

// closedTypes are the types in which a key no field declares is refused. Inside
// any other type an undeclared key is left to the decoder, which ignores it
// unless the type decodes itself strictly, as a service entry does.
var closedTypes = []reflect.Type{
	reflect.TypeFor[Config](),
	reflect.TypeFor[PlatformConfig](),
	reflect.TypeFor[NATSConfig](),
	reflect.TypeFor[JetStreamConfig](),
	reflect.TypeFor[StreamConfig](),
	reflect.TypeFor[ArchivalStream](),
	reflect.TypeFor[types.ComponentConfig](),
	reflect.TypeFor[security.Config](),
	reflect.TypeFor[security.TLSConfig](),
	reflect.TypeFor[security.ServerTLSConfig](),
	reflect.TypeFor[security.ServerMTLSConfig](),
	reflect.TypeFor[security.ClientTLSConfig](),
	reflect.TypeFor[security.ClientMTLSConfig](),
	reflect.TypeFor[security.ACMEConfig](),
	reflect.TypeFor[model.Registry](),
	reflect.TypeFor[model.EndpointConfig](),
	reflect.TypeFor[model.CapabilityConfig](),
	reflect.TypeFor[model.DefaultsConfig](),
}

// rejectUndeclaredKeys fails when raw sets a key its closed types do not declare,
// which the decoder would drop without a word. natsKeys are further names the
// caller declares in the nats section.
func rejectUndeclaredKeys(raw map[string]any, natsKeys ...string) error {
	keys, levels := undeclaredKeys(raw, reflect.TypeFor[Config](), "", closedTypes)
	for i, level := range levels {
		if level.path == "nats" {
			levels[i].declared = slices.Sorted(slices.Values(slices.Concat(level.declared, natsKeys)))
		}
	}
	return undeclaredKeysError(keys, levels)
}

// undeclaredKeysError names every key undeclaredKeys found and the names declared
// beside it, and is nil when it found none. It mentions product last: a misspelt
// section moved there would be ignored again.
func undeclaredKeysError(keys []string, levels []keyLevel) error {
	if len(keys) == 0 {
		return nil
	}
	message := "config keys not declared: " + strings.Join(keys, ", ") + "."
	for _, level := range levels {
		where := "in " + level.path
		if level.path == "" {
			where = "at the top level"
		}
		message += " Declared " + where + ": " + strings.Join(level.declared, ", ") + "."
	}
	message += " Correct the name"
	if levels[0].path == "" {
		message += "; only your product's own data goes under product"
	}
	return errors.New(message)
}

// keyLevel is one object of a document that holds an undeclared key, with the
// names its type declares.
type keyLevel struct {
	path     string
	declared []string
}

// undeclaredKeys walks value, a document decoded into any, beside t, the type it
// will be decoded into, through pointers, map values and the fields of the closed
// types, in key order at each level. It returns the dotted path of each key a
// closed type does not declare, and each object that holds one, a parent before
// its children. path prefixes the names; "" is the document's top level. Map keys
// are names a deployment chooses.
func undeclaredKeys(value any, t reflect.Type, path string, closed []reflect.Type) (keys []string, levels []keyLevel) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	object, ok := value.(map[string]any)
	if !ok || (t.Kind() != reflect.Map && !slices.Contains(closed, t)) {
		return nil, nil
	}
	var fields map[string]reflect.Type
	if t.Kind() == reflect.Struct {
		fields = keycase.Fields(t)
	}
	own := false
	for _, key := range slices.Sorted(maps.Keys(object)) {
		next := key
		if path != "" {
			next = path + "." + key
		}
		elem, declared := fields[key]
		if t.Kind() == reflect.Map {
			elem, declared = t.Elem(), true
		}
		if !declared {
			own = true
			keys = append(keys, next)
			continue
		}
		innerKeys, innerLevels := undeclaredKeys(object[key], elem, next, closed)
		keys = append(keys, innerKeys...)
		levels = append(levels, innerLevels...)
	}
	if own {
		levels = slices.Insert(levels, 0, keyLevel{path, slices.Sorted(maps.Keys(fields))})
	}
	return keys, levels
}

// objectsFolded returns every object in the given maps stored under a key
// equal to name in any letter case.
func objectsFolded(maps []map[string]any, name string) []map[string]any {
	var found []map[string]any
	for _, m := range maps {
		for k, v := range m {
			if obj, ok := v.(map[string]any); ok && strings.EqualFold(k, name) {
				found = append(found, obj)
			}
		}
	}
	return found
}

// hasKeyFolded reports whether any of the maps has a key equal to name in any
// letter case.
func hasKeyFolded(maps []map[string]any, name string) bool {
	for _, m := range maps {
		for k := range m {
			if strings.EqualFold(k, name) {
				return true
			}
		}
	}
	return false
}

// CompareVersions compares two version strings of the form "1.2.3" or "v1.2.3",
// each part a whole number with no sign and no leading zero.
// Returns:
//
//	-1 if v1 < v2
//	 0 if v1 == v2
//	 1 if v1 > v2
//	error if either version is invalid
func CompareVersions(v1, v2 string) (int, error) {
	// Parse version 1
	major1, minor1, patch1, err := parseSemVer(v1)
	if err != nil {
		return 0, fmt.Errorf("invalid version '%s': %w", v1, err)
	}

	// Parse version 2
	major2, minor2, patch2, err := parseSemVer(v2)
	if err != nil {
		return 0, fmt.Errorf("invalid version '%s': %w", v2, err)
	}

	// Compare major
	if major1 != major2 {
		if major1 > major2 {
			return 1, nil
		}
		return -1, nil
	}

	// Compare minor
	if minor1 != minor2 {
		if minor1 > minor2 {
			return 1, nil
		}
		return -1, nil
	}

	// Compare patch
	if patch1 != patch2 {
		if patch1 > patch2 {
			return 1, nil
		}
		return -1, nil
	}

	// Equal
	return 0, nil
}

// parseSemVer parses a semantic version string (e.g., "1.2.3")
// Returns major, minor, patch, error
func parseSemVer(version string) (int, int, int, error) {
	if version == "" {
		return 0, 0, 0, errors.New("version cannot be empty")
	}

	// Remove 'v' prefix if present
	version = strings.TrimPrefix(version, "v")

	// Split into parts
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return 0, 0, 0, fmt.Errorf("version must be in format 'major.minor.patch', got '%s'", version)
	}

	// Parse major
	major, err := parseVersionNumber(parts[0])
	if err != nil {
		return 0, 0, 0, fmt.Errorf("invalid major version '%s': %w", parts[0], err)
	}

	// Parse minor
	minor, err := parseVersionNumber(parts[1])
	if err != nil {
		return 0, 0, 0, fmt.Errorf("invalid minor version '%s': %w", parts[1], err)
	}

	// Parse patch
	patch, err := parseVersionNumber(parts[2])
	if err != nil {
		return 0, 0, 0, fmt.Errorf("invalid patch version '%s': %w", parts[2], err)
	}

	return major, minor, patch, nil
}

// parseVersionNumber parses one part of a version. It refuses the forms
// strconv.Atoi accepts and a semantic version does not, such as "-1" and "01":
// Start removes stored entries when the file's version is newer, so a mistyped
// version must not compare as one.
func parseVersionNumber(part string) (int, error) {
	n, err := strconv.Atoi(part)
	if err != nil {
		return 0, err
	}
	if n < 0 || strconv.Itoa(n) != part {
		return 0, errors.New("want a whole number with no sign and no leading zero")
	}
	return n, nil
}
