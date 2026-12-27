package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// StreamConfig defines configuration for a JetStream stream.
//
// MaxAge, MaxBytes, and Discard are REQUIRED for an ordinary stream and are
// never supplied by a framework default. A bound the operator never chose is
// indistinguishable in the operator surface from one they did, which is the
// condition the bounds contract exists to end. The one way out is an explicit
// declaration of its own: `archival_streams` for a stream whose contract is
// permanence. See ValidateStreamDeclarations.
//
// An entry that lists no Subjects keeps the framework's on a stream the framework
// declares. On any other stream the server gives a new one its own name as its
// subject, and an existing one keeps the subjects it has. A subject may be listed
// once, and must not overlap another in the list or a subject of another stream:
// validation refuses both.
type StreamConfig struct {
	Subjects  []string `json:"subjects"`            // Subjects captured by this stream; see the type comment
	Storage   string   `json:"storage,omitempty"`   // "file" or "memory" (default: file)
	MaxAge    string   `json:"max_age,omitempty"`   // Required: message TTL (e.g., "168h", "7d")
	MaxBytes  int64    `json:"max_bytes,omitempty"` // Required: max storage in bytes; must be > 0
	Retention string   `json:"retention,omitempty"` // "limits", "interest", "workqueue" (default: limits)
	Replicas  int      `json:"replicas,omitempty"`  // Replication factor (default: 1)

	// Discard is the operator's choice of what happens when the stream reaches
	// MaxBytes or MaxAge: StreamDiscardOld evicts the oldest messages,
	// StreamDiscardNew refuses the write (producers see NATS 503
	// err_code=10077). Required for an ordinary stream — it was hardcoded to
	// DiscardOld before, so the policy was never the operator's choice.
	Discard string `json:"discard,omitempty"`

	// Duplicates is the server-side duplicate-detection window for the
	// Nats-Msg-Id header (e.g. "2m", "30m", "1h"). Producers using
	// Client.PublishToStreamWithMsgID rely on this window to collapse
	// redeliveries of the same logical event (ADR-055 §5, "T1"). Empty
	// or zero leaves the window unset: the NATS server chooses one for a new
	// stream, usually 2 minutes and shorter when max_age is shorter — adequate
	// for steady-state redelivery but shorter than a restart/recovery replay
	// horizon — and an existing stream keeps the window it has. Streams whose producers need
	// dedup across that horizon set this explicitly. A value that is not a
	// duration is refused. Must be <= MaxAge:
	// the NATS server REJECTS (does not clamp) an explicit window larger
	// than MaxAge, so createStream clamps it down to MaxAge with a warning
	// rather than letting EnsureStreams abort boot.
	Duplicates string `json:"duplicates,omitempty"`
}

// StreamConfigs is a map of stream name to configuration.
type StreamConfigs map[string]StreamConfig

// DeriveStreamName extracts stream name from subject convention.
// Convention: subject "component.action.type" → stream "COMPONENT"
// Examples:
//
//	"objectstore.stored.entity" → "OBJECTSTORE"
//	"sensor.processed.entity"   → "SENSOR"
//	"rule.triggered.alert"      → "RULE"
func DeriveStreamName(subject string) string {
	// Handle wildcard subjects by extracting the first segment
	subject = strings.TrimPrefix(subject, "*.")
	subject = strings.TrimSuffix(subject, ".>")
	subject = strings.TrimSuffix(subject, ".*")

	parts := strings.Split(subject, ".")
	if len(parts) == 0 || parts[0] == "" || parts[0] == "*" || parts[0] == ">" {
		return ""
	}
	return strings.ToUpper(parts[0])
}

// StreamsManager handles JetStream stream creation and management.
type StreamsManager struct {
	natsClient *natsclient.Client
	logger     *slog.Logger
}

// NewStreamsManager creates a new StreamsManager.
func NewStreamsManager(natsClient *natsclient.Client, logger *slog.Logger) *StreamsManager {
	return &StreamsManager{
		natsClient: natsClient,
		logger:     logger,
	}
}

// logsStreamConfig defines the configuration for the LOGS stream.
// This stream captures all application logs with automatic expiration.
// Subject pattern: logs.{level}.{source} (e.g., logs.INFO.graph-processor)
var logsStreamConfig = StreamConfig{
	Subjects: []string{"logs.>"},
	Storage:  "file",
	MaxAge:   "1h",              // TTL: expire after 1 hour
	MaxBytes: 100 * 1024 * 1024, // 100MB max storage
	Discard:  StreamDiscardOld,  // Oldest logs are the expendable ones
	Replicas: 1,
}

// healthStreamConfig defines the configuration for the HEALTH stream.
// This stream captures component and service health updates.
// Subject patterns:
//   - health.component.{name} (e.g., health.component.graph-processor)
//   - health.service.{name} (e.g., health.service.flow-service)
var healthStreamConfig = StreamConfig{
	Subjects: []string{"health.>"},
	Storage:  "memory",         // No persistence needed for health
	MaxAge:   "5m",             // Short TTL - only recent health matters
	MaxBytes: 10 * 1024 * 1024, // 10MB max storage
	Discard:  StreamDiscardOld, // Stale health is worthless; never refuse a fresh report
	Replicas: 1,
}

// metricsStreamConfig defines the configuration for the METRICS stream.
// This stream captures prometheus metrics snapshots.
// Subject pattern: metrics.{component}.{metric} (e.g., metrics.graph-processor.messages_processed)
var metricsStreamConfig = StreamConfig{
	Subjects: []string{"metrics.>"},
	Storage:  "memory",         // No persistence needed for metrics
	MaxAge:   "5m",             // Short TTL - only recent metrics matter
	MaxBytes: 50 * 1024 * 1024, // 50MB max storage
	Discard:  StreamDiscardOld, // Stale metrics are worthless; never refuse a fresh sample
	Replicas: 1,
}

// flowsStreamConfig defines the configuration for the FLOWS stream.
// This stream captures flow status changes.
// Subject pattern: flows.{flowId}.status (e.g., flows.abc123.status)
var flowsStreamConfig = StreamConfig{
	Subjects: []string{"flows.>"},
	Storage:  "memory",         // No persistence needed for status
	MaxAge:   "5m",             // Short TTL - only recent status matters
	MaxBytes: 10 * 1024 * 1024, // 10MB max storage
	Discard:  StreamDiscardOld, // Stale status is worthless; never refuse a fresh one
	Replicas: 1,
}

// governanceVerdictAuditStreamConfig defines the GOVERNANCE_VERDICT_AUDIT stream
// (ADR-055 §3a). It is the append-only home for governance deny/approve verdict
// events, replacing the prior rule-ID audit triple. Each verdict is a new stream
// sequence (append-only by construction — no key to overwrite, so last-write-wins
// audit loss is structurally impossible). Subject pattern:
// governance.verdict.{decision}.{rule_token} (decision ∈ deny|approve; rule_token
// is a subject-safe hash of the rule ID, canonical rule_id in the payload).
// File storage + a long MaxAge sized to the audit/compliance horizon — its own
// knob, the reason for a dedicated stream rather than riding AGENT.
// Discard is StreamDiscardOld, and that is a deliberate choice rather than an
// inherited default. Under StreamDiscardNew a full audit stream would reject
// every subsequent governance verdict with a producer-side 503 err_code=10077,
// which fails the rule engine's publish path rather than the audit trail — a
// storage limit taking a governance decision. The 90-day MaxAge is the intended
// retention horizon; the 500MB cap is a backstop against a verdict storm, and
// evicting the oldest verdicts is the correct behavior when it is reached.
var governanceVerdictAuditStreamConfig = StreamConfig{
	Subjects:  []string{"governance.verdict.>"},
	Storage:   "file",            // Durable: an audit trail must survive restarts
	MaxAge:    "2160h",           // ~90 days audit/compliance horizon
	MaxBytes:  500 * 1024 * 1024, // 500MB cap
	Discard:   StreamDiscardOld,  // See the note above — DiscardNew would break the verdict publish path
	Retention: "limits",          // Append-only event log (NOT interest/workqueue)
	Replicas:  1,
}

// maxDeliveryEventsStreamConfig is the framework-owned ledger for JetStream's
// terminal consumer-delivery advisories. Its declaration is deliberately fixed:
// changing the subject, retention, or capacity from application configuration
// could silently remove the failure signal the framework is promising to expose.
var maxDeliveryEventsStreamConfig = StreamConfig{
	Subjects:  []string{"$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES.>"},
	Storage:   "file",
	MaxAge:    "168h",
	MaxBytes:  64 * 1024 * 1024,
	Discard:   StreamDiscardOld,
	Retention: "limits",
	Replicas:  1,
}

// frameworkStream pairs a framework-guaranteed stream with its name.
type frameworkStream struct {
	name  string
	cfg   StreamConfig
	fixed bool
}

// frameworkStreams returns the streams the framework guarantees regardless of
// operator configuration, in a deterministic order.
//
// These are explicit declarations at a named source, not silent defaults: each
// value is written down above with its rationale, readiness names
// "framework constant (config/streams.go)" when one is incomplete, and an
// operator can still override ordinary entries through config.streams. Entries
// marked fixed reject a duplicate configuration declaration instead.
func frameworkStreams() []frameworkStream {
	return []frameworkStream{
		{name: "LOGS", cfg: logsStreamConfig},
		{name: "HEALTH", cfg: healthStreamConfig},
		{name: "METRICS", cfg: metricsStreamConfig},
		{name: "FLOWS", cfg: flowsStreamConfig},
		// GOVERNANCE_VERDICT_AUDIT is a framework guarantee (ADR-055 §3a): the
		// append-only verdict audit must exist wherever the rule engine can issue
		// deny/approve verdicts, independent of operator stream config.
		{name: "GOVERNANCE_VERDICT_AUDIT", cfg: governanceVerdictAuditStreamConfig},
		// Unlike ordinary framework defaults, this declaration is immutable.
		// The observer and its retained source are one framework guarantee, not an
		// operator-sized application stream.
		{name: "MAX_DELIVERY_EVENTS", cfg: maxDeliveryEventsStreamConfig, fixed: true},
	}
}

// VerifyJetStreamLimits reads the operator's MaxMemory / MaxFileStore
// hints from cfg.NATS.JetStream and logs a Warn for each value that
// exceeds the server's actual account limit. JetStream account limits
// are server-side configuration (nats.conf or jetstream-domain
// configuration); the nats.go SDK exposes AccountInfo as read-only, so
// the framework cannot push the operator's intent — but it CAN surface
// the gap loudly so an operator who set max_file_store: 10GB in the
// framework config but didn't update nats.conf isn't left wondering
// why stream-create fails with "insufficient storage resources" at
// runtime. Zero or unset values skip the check.
//
// Best-effort: a failure to fetch AccountInfo (server down, JetStream
// disabled, AccountInfo unsupported) logs at Debug and returns nil —
// the check is diagnostic, not gating. EnsureStreams runs anyway and
// any actual capacity miss surfaces as a CreateStream error there.
func (sm *StreamsManager) VerifyJetStreamLimits(ctx context.Context, cfg *Config) error {
	configured := cfg.NATS.JetStream
	// Skip when JetStream itself is disabled in the framework config —
	// no AccountInfo to query meaningfully.
	if !configured.Enabled {
		return nil
	}
	// Skip when neither limit is set — nothing to compare against.
	if configured.MaxMemory <= 0 && configured.MaxFileStore <= 0 {
		return nil
	}

	js, err := sm.natsClient.JetStream()
	if err != nil {
		sm.logger.Debug("VerifyJetStreamLimits: JetStream context unavailable; skipping limit verification",
			"error", err)
		return nil
	}

	infoCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	info, err := js.AccountInfo(infoCtx)
	if err != nil {
		sm.logger.Debug("VerifyJetStreamLimits: AccountInfo() failed; skipping limit verification",
			"error", err,
			"hint", "diagnostic-only — EnsureStreams will surface any real capacity miss")
		return nil
	}

	if jetStreamLimitExceeds(configured.MaxMemory, info.Limits.MaxMemory) {
		sm.logger.Warn("nats.jetstream.max_memory exceeds server limit",
			"configured", configured.MaxMemory,
			"server_limit", info.Limits.MaxMemory,
			"hint", "JetStream account limits are server-side config (nats.conf 'jetstream { max_memory_store: N }'). The framework config block is a verification hint, not a control surface — update nats.conf and restart the server, or lower the framework config to match.")
	}
	if jetStreamLimitExceeds(configured.MaxFileStore, info.Limits.MaxStore) {
		sm.logger.Warn("nats.jetstream.max_file_store exceeds server limit",
			"configured", configured.MaxFileStore,
			"server_limit", info.Limits.MaxStore,
			"hint", "JetStream account limits are server-side config (nats.conf 'jetstream { max_file_store: N }'). The framework config block is a verification hint, not a control surface — update nats.conf and restart the server, or lower the framework config to match.")
	}
	return nil
}

// jetStreamLimitExceeds is the pure predicate behind
// VerifyJetStreamLimits's per-field gap check. Returns true when an
// operator-configured limit is set (>0) AND the server reports a
// finite limit (!= -1, the AccountLimits sentinel for "unlimited") AND
// the configured value exceeds the server's. Extracted so the predicate
// is unit-testable without standing up a NATS server (the integration
// test against the testcontainers nats-server only exercises the
// unlimited-server early-return branch, since testcontainers reports
// -1 / -1 by default).
func jetStreamLimitExceeds(configured, serverLimit int64) bool {
	if configured <= 0 {
		return false
	}
	if serverLimit == -1 {
		return false
	}
	return configured > serverLimit
}

// ErrBackingStreamNotProvisionable is the refusal sentinel, re-exported from
// natsclient so config callers and tests need not reach across for it. It is the
// SAME error value, so errors.Is matches a refusal raised at any provisioning
// seam — this provisioner or Client.EnsureStream.
var ErrBackingStreamNotProvisionable = natsclient.ErrBackingStreamNotProvisionable

// checkOrdinaryStream is the config provisioner's view of the shared fail-closed
// name guard. One definition lives in natsclient.CheckOrdinaryStreamName, which
// every provisioning seam calls, so a bypass cannot open by a guard being added
// in one place and forgotten in another. This wrapper exists only to keep the
// call sites below short and to pin the provisioner's own attribution string.
//
// The hazard this closes at THIS seam specifically: cfg.Streams is an
// operator-authored map with arbitrary keys, and createStream stamps a declared
// MaxAge/MaxBytes/Discard onto whatever it is handed — so one typo reconciles
// reachability-blind age eviction onto authoritative graph state, or onto
// out-of-line content the graph still references. The bounds contract makes that
// worse rather than better: every ordinary stream now MUST carry a finite MaxAge
// and MaxBytes, so a mistyped backing-stream name that got past this guard would
// be required to receive exactly the eviction policy that destroys it.
func checkOrdinaryStream(name, source string) error {
	return natsclient.CheckOrdinaryStreamName(name, source)
}

// EnsureStreams creates all required JetStream streams based on:
// 1. System streams (LOGS for out-of-band logging)
// 2. Explicit streams defined in config.Streams (highest priority)
// 3. Streams derived from component JetStream output ports
//
// Every resolved ordinary stream must carry an explicitly declared finite
// MaxAge, a finite MaxBytes, and a discard policy, unless an archival
// declaration admits it. That check runs BEFORE
// any stream is created, so a configuration missing a bound fails closed with a
// complete diagnostic rather than provisioning half its streams and then
// stopping — a partially-provisioned account is harder to reason about than one
// that never started. For the same reason the output ports only the server can
// judge (refuseUncapturedOutputs) are checked before any stream is touched.
func (sm *StreamsManager) EnsureStreams(ctx context.Context, cfg *Config) error {
	decls, archival, err := planStreams(cfg, sm.logger)
	if err != nil {
		return errs.WrapFatal(err, "StreamsManager", "EnsureStreams", "resolve stream declarations")
	}

	logStreamExceptions(sm.logger, archival)

	if err := sm.refuseUncapturedOutputs(ctx, decls); err != nil {
		return err
	}

	for _, decl := range decls {
		if err := sm.createStream(ctx, decl); err != nil {
			return fmt.Errorf("create stream %s: %w", decl.name, err)
		}
	}

	sm.logger.Info("Ensured JetStream streams",
		"count", len(decls),
		"archival", len(archival))
	return nil
}

// refuseUncapturedOutputs refuses every output port whose stream is declared
// without subjects and does not store all the port can publish. The server stores
// a message in whichever stream lists its subject and reports success, so such a
// publish can end in another stream unnoticed.
//
// It compares with the subjects the stream has on the server, or with the name a
// new stream will get as its subject. Provisioning never changes the subjects of
// these streams, so the answer read before it still holds after it.
func (sm *StreamsManager) refuseUncapturedOutputs(ctx context.Context, decls []streamDeclaration) error {
	var mismatches []string
	for _, decl := range decls {
		if len(decl.outputs) == 0 {
			continue
		}
		js, err := sm.natsClient.JetStream()
		if err != nil {
			return fmt.Errorf("get JetStream context: %w", err)
		}
		source, held := "the new stream", []string{decl.name}
		stream, err := js.Stream(ctx, decl.name)
		switch {
		case err == nil:
			source, held = "the stream on the server", stream.CachedInfo().Config.Subjects
		case !errors.Is(err, jetstream.ErrStreamNotFound):
			return fmt.Errorf("read stream %s: %w", decl.name, err)
		}
		for _, out := range decl.outputs {
			for _, mismatch := range portSubjectMismatches(decl.name, out.name, out.subjects, capturesAll, source, held) {
				mismatches = append(mismatches, mismatch.line)
			}
		}
	}
	if len(mismatches) > 0 {
		return errs.WrapFatal(fmt.Errorf("a port does not match its stream:\n%s\n\n%s",
			strings.Join(mismatches, "\n"), portSubjectRemedy), "StreamsManager", "EnsureStreams", "check output ports")
	}
	return nil
}

// extractPortsFromConfig parses port definitions from raw component config.
// A free function rather than a method because stream declaration resolution is
// pure and I/O-free — it runs at config validation, where no StreamsManager (and
// no NATS connection) exists.
func extractPortsFromConfig(rawConfig json.RawMessage) (*component.PortConfig, error) {
	if strings.TrimSpace(string(rawConfig)) == "" {
		return &component.PortConfig{}, nil
	}
	var cfg struct {
		Ports component.PortConfig `json:"ports"`
	}
	if err := json.Unmarshal(rawConfig, &cfg); err != nil {
		return nil, err
	}
	return &cfg.Ports, nil
}

// buildStreamConfig turns a resolved declaration into the JetStream config to
// stamp. It is where the bounds contract becomes bytes, and it fails closed
// rather than substituting anything: an ordinary stream reaching here without a
// finite MaxAge, a finite MaxBytes, or a discard policy is a bug in the
// resolution path, and inventing a value would recreate exactly the silent
// default the contract removes.
//
// Pure except for warnings, so the stamped configuration is testable without a
// NATS server. logger may be nil.
func buildStreamConfig(decl streamDeclaration, logger *slog.Logger) (jetstream.StreamConfig, error) {
	cfg := decl.cfg

	if miss := missingBounds(decl); len(miss) > 0 {
		return jetstream.StreamConfig{}, fmt.Errorf(
			"%w: stream %q (declared by %s): missing %s\n\n%s",
			ErrStreamBoundsUndeclared, decl.name, decl.source, strings.Join(miss, ", "), boundsRemedy)
	}

	// Storage and retention resolve through the same helpers the drift check
	// uses, so "what the declaration governs" cannot mean one thing at creation
	// and another at reconciliation. An omitted value means the default here and
	// governs nothing there; an unknown one is refused, never read as omitted.
	if unknown := unknownStreamValues(cfg); len(unknown) > 0 {
		return jetstream.StreamConfig{}, fmt.Errorf("stream %q (declared by %s): %s",
			decl.name, decl.source, strings.Join(unknown, "; "))
	}
	storage, _ := declaredStorage(cfg)
	retention, _ := declaredRetention(cfg)

	maxAge, maxBytes, discard, err := resolveBounds(decl, logger)
	if err != nil {
		return jetstream.StreamConfig{}, err
	}

	// An empty or zero window leaves Duplicates at zero, so the NATS server chooses
	// it: usually 2 minutes, and shorter when max_age is shorter.
	var duplicates time.Duration
	if cfg.Duplicates != "" {
		duplicates, err = parseDurationWithDays(cfg.Duplicates)
		if err != nil {
			return jetstream.StreamConfig{}, fmt.Errorf(
				"stream %q (declared by %s): duplicates %q is not a duration: %w",
				decl.name, decl.source, cfg.Duplicates, err)
		}
	}
	// The NATS server rejects an explicit duplicate window larger than MaxAge
	// (it does not clamp it). Clamp down to MaxAge with a warning so a
	// misconfigured window degrades gracefully instead of aborting boot in
	// EnsureStreams. Only when MaxAge is finite: an exempt stream may carry
	// MaxAge 0, which means unlimited and constrains no window at all.
	duplicates = clampDuplicates(decl.name, duplicates, maxAge, logger)

	// Replicas default
	replicas := cfg.Replicas
	if replicas <= 0 {
		replicas = 1
	}

	return jetstream.StreamConfig{
		Name:       decl.name,
		Subjects:   cfg.Subjects,
		Storage:    storage,
		Retention:  retention,
		MaxAge:     maxAge,
		MaxBytes:   maxBytes,
		Discard:    discard,
		Replicas:   replicas,
		Duplicates: duplicates,
	}, nil
}

// resolveBounds returns the MaxAge, MaxBytes, and discard policy to stamp, per
// the declaration's exemption class.
func resolveBounds(decl streamDeclaration, logger *slog.Logger) (time.Duration, int64, jetstream.DiscardPolicy, error) {
	cfg := decl.cfg

	var maxAge time.Duration
	if cfg.MaxAge != "" {
		parsed, err := parseDurationWithDays(cfg.MaxAge)
		if err != nil {
			return 0, 0, jetstream.DiscardOld, fmt.Errorf(
				"stream %q (declared by %s): max_age %q is not a duration: %w",
				decl.name, decl.source, cfg.MaxAge, err)
		}
		maxAge = parsed
	}

	// MaxBytes 0 is what NATS reads as unlimited. For an ordinary stream that
	// state is unreachable (missingBounds rejected it); for an exempt one it is
	// the intended meaning.
	maxBytes := cfg.MaxBytes
	if maxBytes < 0 {
		maxBytes = 0
	}

	switch decl.exemption {
	case exemptArchival:
		// Permanent by declaration: nothing may ever be evicted, so no limit is
		// stamped. DiscardNew rather than the NATS zero value because it is the
		// honest encoding of the contract — `nats stream info` on an archive
		// should not read "discard: old". It is inert while no limit exists.
		return 0, 0, jetstream.DiscardNew, nil
	case exemptNone:
	}

	discard := discardPolicy(cfg.Discard, jetstream.DiscardOld)
	if discard == jetstream.DiscardNew {
		logAt(logger, slog.LevelWarn,
			"Stream declares discard=new: at its ceiling this stream REFUSES writes rather than evicting",
			"stream", decl.name,
			"source", decl.source,
			"max_bytes", maxBytes,
			"max_age", maxAge,
			"hint", discardPolicyGuidance)
	}
	return maxAge, maxBytes, discard, nil
}

// discardPolicy maps the declared spelling to the JetStream policy.
func discardPolicy(declared string, fallback jetstream.DiscardPolicy) jetstream.DiscardPolicy {
	switch declared {
	case StreamDiscardNew:
		return jetstream.DiscardNew
	case StreamDiscardOld:
		return jetstream.DiscardOld
	}
	return fallback
}

// createStream creates or updates a JetStream stream.
func (sm *StreamsManager) createStream(ctx context.Context, decl streamDeclaration) error {
	name := decl.name
	cfg := decl.cfg

	// Fail closed FIRST, before any JetStream access: EnsureStreams validates
	// its declaration set, but createStream is the seam that actually issues
	// CreateStream/UpdateStream, so guarding it too means no future caller path
	// — a new derivation rule, a direct call, a test helper — can reach NATS
	// with a KV or ObjectStore backing-stream name.
	//
	// This statement's POSITION is load-bearing, not incidental. Every
	// reconciliation path below is downstream of it in control flow, which is the
	// only reason widening the reconciler to write MaxAge/MaxBytes/Discard onto
	// an EXISTING stream is safe: an unfiltered reconciler that learned to write
	// those fields is exactly how one operator typo (`KV_ENTITY_STATES` in
	// cfg.Streams) would stamp reachability-blind age eviction onto authoritative
	// graph state. Do not move reconciliation anywhere this guard does not
	// dominate, and do not demote the guard to a check that merely runs "nearby".
	// TestCreateStream_BackingStreamIsRefusedBeforeReconciliation pins it.
	if err := checkOrdinaryStream(name, "stream provisioner"); err != nil {
		return errs.WrapFatal(err, "StreamsManager", "createStream",
			fmt.Sprintf("provision stream %q", name))
	}

	// Same reasoning for the bounds contract: this is the seam that stamps a
	// configuration onto NATS, so an unbounded ordinary stream must not be able
	// to reach it by a route that skipped declaration validation.
	streamCfg, err := buildStreamConfig(decl, sm.logger)
	if err != nil {
		return errs.WrapFatal(err, "StreamsManager", "createStream",
			fmt.Sprintf("provision stream %q", name))
	}

	js, err := sm.natsClient.JetStream()
	if err != nil {
		return fmt.Errorf("get JetStream context: %w", err)
	}

	// The stream already exists: inspect its LIVE configuration rather than
	// treating create-or-open success as proof it matches the declaration.
	existingStream, err := js.Stream(ctx, name)
	if err == nil {
		// Nil-checked like the same call on natsclient's seam. js.Stream populates it
		// in practice, so this is defensive — but one path panicking at boot where the
		// other fails closed is not a difference worth having.
		info := existingStream.CachedInfo()
		if info == nil {
			return errs.WrapTransient(
				fmt.Errorf("stream %q (declared by %s) returned no cached configuration to compare against",
					name, decl.source),
				"StreamsManager", "createStream", fmt.Sprintf("inspect stream %q", name))
		}
		observed := info.Config

		// Fail closed before repairing anything. A stream whose storage tier or
		// retention policy diverges cannot be brought into agreement in place, so
		// repairing its capacity fields would leave it half-declared while
		// reporting success — worse than the silent acceptance this replaces.
		if drifts := nonEditableDrift(decl, observed); len(drifts) > 0 {
			return errs.WrapFatal(fmt.Errorf("%w: stream %q (declared by %s): %s\n\n%s",
				ErrStreamNonEditableDrift, name, decl.source,
				strings.Join(driftLabels(drifts), "; "), nonEditableDriftRemedy),
				"StreamsManager", "createStream", fmt.Sprintf("reconcile stream %q", name))
		}

		updateCfg, drifts := reconcileStreamConfig(decl, observed, streamCfg, sm.logger)
		if len(drifts) == 0 {
			sm.logger.Debug("Stream already exists with correct config", "stream", name)
			return nil
		}

		// A NARROWING repair is logged at Warn, because NATS applies it by evicting
		// immediately: shrinking MaxAge or MaxBytes deletes messages, at boot, on the
		// framework's initiative. That is the same class of act this file refuses to
		// perform for the retention policy — where switching to interest "starts
		// deleting acknowledged messages, and that is an eviction decision an operator
		// takes deliberately". The difference is that a narrower bound IS the
		// operator's declaration, so the repair is correct; what was wrong was
		// announcing it at the same level as a no-op widening. Reducing
		// GOVERNANCE_VERDICT_AUDIT from 90 days to 24 hours discards 89 days of audit
		// trail, and an operator should not have to find that at Info.
		level := slog.LevelInfo
		message := "Reconciling stream configuration drift to the declaration"
		if narrowed := narrowingDrifts(drifts); len(narrowed) > 0 {
			level = slog.LevelWarn
			message = "Reconciling stream configuration drift to the declaration; " +
				"a NARROWED bound evicts immediately — data outside the new bound is deleted now"
		}
		logAt(sm.logger, level, message,
			"stream", name,
			"source", decl.source,
			"drift", driftLabels(drifts),
			"narrowed", driftLabels(narrowingDrifts(drifts)))
		if _, err := js.UpdateStream(ctx, updateCfg); err != nil {
			return fmt.Errorf("update stream: %w", err)
		}
		return nil
	}

	// Stream doesn't exist.
	_, err = js.CreateStream(ctx, streamCfg)
	if err != nil {
		return fmt.Errorf("create stream: %w", err)
	}

	sm.logger.Info("Created JetStream stream",
		"stream", name,
		"subjects", cfg.Subjects,
		"storage", cfg.Storage,
		"source", decl.source,
		"max_age", streamCfg.MaxAge,
		"max_bytes", streamCfg.MaxBytes,
		"discard", streamCfg.Discard.String(),
		"duplicates", streamCfg.Duplicates)

	return nil
}

// subjectsEqual checks if two subject lists are equal (order-independent).
func subjectsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	aSet := make(map[string]bool)
	for _, s := range a {
		aSet[s] = true
	}
	for _, s := range b {
		if !aSet[s] {
			return false
		}
	}
	return true
}
