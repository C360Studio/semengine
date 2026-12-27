package config

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/internal/flowgraph"
	"github.com/c360studio/semengine/natsclient"
)

// Discard-policy declaration values for StreamConfig.Discard. These are the
// operator-facing spellings of jetstream.DiscardOld / jetstream.DiscardNew; the
// mapping happens once, in buildStreamConfig.
const (
	// StreamDiscardOld evicts the oldest messages once the stream reaches a
	// limit. The write always succeeds; the data loss is silent and at the tail.
	StreamDiscardOld = "old"
	// StreamDiscardNew refuses the write once the stream reaches a limit. Nothing
	// is evicted; producers see the rejection instead. See discardPolicyGuidance.
	StreamDiscardNew = "new"
)

// Declaration-source strings. The framework-constant and operator-map paths
// carry no component attribution, so they report the SOURCE rather than
// inventing an owner they do not know.
const (
	frameworkConstantSource = "framework constant (config/streams.go)"
)

// discardPolicyGuidance is the sentence every declaration diagnostic carries
// when discard policy is at stake. This change's own measurement characterized
// the DiscardNew failure mode against NATS 2.12 — at the ceiling a bucket
// refuses a REPLACEMENT of an existing key, not merely a new one — so handing
// operators the knob without the warning would be careless. Kept as one
// constant so the missing-field error and the declared-DiscardNew warning
// cannot drift apart.
const discardPolicyGuidance = `discard must be "old" or "new": "old" evicts the oldest messages once the ` +
	`stream reaches max_bytes or max_age (the write succeeds, the loss is silent); "new" refuses the write ` +
	`instead, which a producer at the ceiling sees as NATS 503 err_code=10077 "maximum bytes exceeded" on ` +
	`every publish — including a replacement of an existing message — until something is deleted`

// Bounds-contract sentinels. Classifiable so a boot path, an operator tool, or a
// test can tell an undeclared bound from a malformed archival declaration, which
// fail validation for different reasons and have different fixes.
var (
	// errFixedFrameworkStreamCollision is intentionally private: it classifies
	// an invalid configuration without creating a new adopter-facing API.
	errFixedFrameworkStreamCollision = errors.New("configuration collides with a fixed framework stream")

	// ErrStreamBoundsUndeclared is returned when an ordinary stream carries no
	// explicitly declared finite MaxAge, finite MaxBytes, or discard policy and
	// is not admitted by an archival declaration. Validation checks bounds after
	// everything else about a stream: a MaxAge that is written but is not a
	// duration, or a port that does not match the declaration, is refused first
	// with another error.
	//
	// It is natsclient's value rather than a second one of the same name. The same
	// requirement is enforced at two seams — this declarative path and
	// natsclient.Client.EnsureStream — and a caller testing for "bounds are not
	// declared" should not have to know which door refused it.
	ErrStreamBoundsUndeclared = natsclient.ErrStreamBoundsUndeclared

	// ErrArchivalStreamInvalid is returned when an archival declaration omits its
	// owner or its reason, so archival cannot become a silent way to opt out of
	// bounds.
	ErrArchivalStreamInvalid = errors.New("archival stream declaration is incomplete")
)

// ArchivalStream declares ONE ordinary stream whose contract is permanence:
// nothing may ever be evicted from it. It is exempt from the finite-bounds
// requirement by declaration, and validation reports it as a named PERMANENT
// exception.
//
// Both fields are required, so archival cannot become an unowned, unexplained
// way to opt out of bounds.
type ArchivalStream struct {
	// Owner is the team or component accountable for this stream's growth.
	// Required — an archival stream's only remaining lever is capacity, and
	// capacity questions need an addressee.
	Owner string `json:"owner"`

	// Reason states why permanence is the contract. Required — without it,
	// "archival" is just an unbounded stream with better vocabulary.
	Reason string `json:"reason"`
}

// ArchivalStreams maps ordinary stream name to its archival declaration.
type ArchivalStreams map[string]ArchivalStream

// ArchivalStreamStatus is one permanent exception as validation reports it. It
// has no expiry: archival is permanent by contract.
type ArchivalStreamStatus struct {
	Stream string // the permanently unbounded ordinary stream
	Owner  string // who is accountable for its growth
	Reason string // why permanence is the contract
}

// streamExemption records WHY a stream is admitted without finite bounds, or
// that it is not.
type streamExemption uint8

const (
	// exemptNone: the stream must declare finite bounds and a discard policy.
	exemptNone streamExemption = iota
	// exemptArchival: permanent by declaration.
	exemptArchival
)

// streamDeclaration is one ordinary stream as the provisioner resolved it: the
// declaration itself, where it came from, and whether an exception admits it
// without bounds. Resolution is pure and I/O-free so it can run at config
// validation, before any NATS connection exists.
type streamDeclaration struct {
	name string
	cfg  StreamConfig

	// source names where the declaration came from, for the diagnostic. Where
	// the source records an owning component it names that component and its
	// port; the framework-constant and operator-map paths carry no component
	// attribution, so they name the source instead of a guessed owner.
	source string

	exemption streamExemption

	// mismatches lists each stream policy field a port sets and this declaration
	// does not carry, and each port subject its subjects do not capture.
	mismatches []portMismatch

	// outputs are the output ports of a declaration without subjects. Only the
	// server knows what such a stream stores, so EnsureStreams compares them.
	outputs []outputPort
}

// outputPort is one configured JetStream output port, named as a diagnostic
// names it.
type outputPort struct {
	name     string
	subjects []string
}

// portMismatch is one way a port does not fit its stream's declaration.
type portMismatch struct {
	line   string // the diagnostic's line, naming stream, component and port
	remedy string // the way out for this kind of mismatch
}

// portAttribution is one component/port pair that derived a stream name.
type portAttribution struct {
	component string
	port      string
}

// resolveStreamDeclarations returns every ordinary stream this configuration
// would provision — framework constants, operator-map entries, and port-derived
// streams — in deterministic name order, each carrying its declaration source
// and the ways its ports do not match it.
//
// The backing-stream prefix guard runs here in the same order EnsureStreams
// applied it before this function existed (operator map first, sorted, then
// ports) so a config with several offenders always names the same one.
//
// Pure and I/O-free.
func resolveStreamDeclarations(cfg *Config, _ *slog.Logger) ([]streamDeclaration, error) {
	type resolved struct {
		cfg        StreamConfig
		source     string
		derived    []portAttribution
		explicit   bool // declared by a framework constant or the operator map
		mismatches []portMismatch
		outputs    []outputPort
	}
	type inputPort struct {
		component, port string
		stream          component.StreamFacts
	}
	var inputs []inputPort
	decls := make(map[string]*resolved)
	fixed := make(map[string]struct{})

	// 1. Framework constants. These are explicit declarations at a named source
	//    in framework code, not silent defaults: the values are written down,
	//    and readiness reports the source when one of them is incomplete.
	for _, fc := range frameworkStreams() {
		decls[fc.name] = &resolved{cfg: fc.cfg, source: frameworkConstantSource, explicit: true}
		if fc.fixed {
			fixed[fc.name] = struct{}{}
		}
	}

	// 2. Operator map. Highest priority for ordinary framework constants, except
	//    that an entry without subjects keeps the framework's: replacing them would
	//    stop the stream storing what the framework publishes to it. Fixed
	//    framework declarations reject even byte-for-byte identical duplicates:
	//    accepting one would imply that this is an operator-owned policy surface.
	for _, name := range slices.Sorted(maps.Keys(cfg.Streams)) {
		source := fmt.Sprintf("config.streams[%q]", name)
		if err := refuseFixedStream(name, source); err != nil {
			return nil, err
		}
		if err := checkOrdinaryStream(name, source); err != nil {
			return nil, fmt.Errorf("validate stream declaration %q: %w", name, err)
		}
		if existing, ok := decls[name]; ok {
			entry := cfg.Streams[name]
			if len(entry.Subjects) == 0 {
				entry.Subjects = existing.cfg.Subjects
			}
			existing.cfg = entry
			existing.source = source
			existing.explicit = true
			continue
		}
		decls[name] = &resolved{cfg: cfg.Streams[name], source: source, explicit: true}
	}

	// 3. Streams derived from component JetStream output ports. Component names
	//    are sorted so the attribution in a diagnostic does not depend on map
	//    iteration order.
	for _, compName := range slices.Sorted(maps.Keys(cfg.Components)) {
		compCfg := cfg.Components[compName]
		if !compCfg.Enabled {
			continue
		}

		ports, err := extractPortsFromConfig(compCfg.Config)
		if err != nil {
			return nil, fmt.Errorf("decode component %q ports: %w", compName, err)
		}

		for _, definition := range ports.Outputs {
			stream, ok, err := portStreamFacts(compName, definition, component.DirectionOutput)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			streamName, subjects, err := derivePortStream(stream)
			if err != nil {
				return nil, fmt.Errorf("derive component %q output port %q stream: %w", compName, definition.Name, err)
			}
			streamConfig, err := streamConfigFromFacts(stream, subjects)
			if err != nil {
				return nil, fmt.Errorf("project component %q output port %q stream policy: %w", compName, definition.Name, err)
			}

			source := fmt.Sprintf("component %q port %q", compName, definition.Name)
			if _, isFixed := fixed[streamName]; isFixed {
				return nil, fmt.Errorf("%w: %s must not declare %q; choose an application stream name",
					errFixedFrameworkStreamCollision, source, streamName)
			}
			if err := checkOrdinaryStream(streamName, source); err != nil {
				return nil, fmt.Errorf("validate stream declaration %q: %w", streamName, err)
			}

			attribution := portAttribution{component: compName, port: definition.Name}
			if existing, ok := decls[streamName]; ok {
				existing.derived = append(existing.derived, attribution)
				portName := fmt.Sprintf("component %q output port %q", compName, definition.Name)
				existing.mismatches = append(existing.mismatches,
					portPolicyMismatches(streamName, portName, stream, streamConfig, existing.source, existing.cfg)...)
				if len(existing.cfg.Subjects) == 0 {
					existing.outputs = append(existing.outputs, outputPort{name: portName, subjects: subjects})
				} else {
					existing.mismatches = append(existing.mismatches,
						portSubjectMismatches(streamName, portName, subjects, capturesAll, existing.source, existing.cfg.Subjects)...)
				}
				continue
			}
			decls[streamName] = &resolved{
				cfg:     streamConfig,
				source:  source,
				derived: []portAttribution{attribution},
			}
		}

		for _, definition := range ports.Inputs {
			stream, ok, err := portStreamFacts(compName, definition, component.DirectionInput)
			if err != nil {
				return nil, err
			}
			if ok {
				inputs = append(inputs, inputPort{component: compName, port: definition.Name, stream: stream})
			}
		}
	}

	// 4. JetStream input ports. They declare no stream; a policy field one sets and
	//    its subjects are compared with the stream's declaration. They come after every output, so
	//    that component names do not decide which declarations are known.
	for _, in := range inputs {
		existing, ok := decls[in.stream.Name()]
		if !ok {
			continue
		}
		streamConfig, err := streamConfigFromFacts(in.stream, in.stream.Subjects())
		if err != nil {
			return nil, fmt.Errorf("project component %q input port %q stream policy: %w", in.component, in.port, err)
		}
		portName := fmt.Sprintf("component %q input port %q", in.component, in.port)
		existing.mismatches = append(existing.mismatches,
			portPolicyMismatches(in.stream.Name(), portName, in.stream, streamConfig, existing.source, existing.cfg)...)
		// Without subjects the declaration does not say what the stream stores,
		// which can be what it copies from another.
		if len(existing.cfg.Subjects) > 0 {
			existing.mismatches = append(existing.mismatches,
				portSubjectMismatches(in.stream.Name(), portName, in.stream.Subjects(), capturesSome, existing.source, existing.cfg.Subjects)...)
		}
	}

	out := make([]streamDeclaration, 0, len(decls))
	for _, name := range slices.Sorted(maps.Keys(decls)) {
		r := decls[name]
		out = append(out, streamDeclaration{
			name:       name,
			cfg:        r.cfg,
			source:     describeSource(r.source, r.explicit, r.derived),
			mismatches: r.mismatches,
			outputs:    r.outputs,
		})
	}
	return out, nil
}

// portStreamFacts resolves one configured port and returns its JetStream facts,
// or false for a port of another kind.
func portStreamFacts(
	compName string, definition component.PortDefinition, direction component.Direction,
) (component.StreamFacts, bool, error) {
	port, err := definition.Resolve(direction)
	if err != nil {
		return component.StreamFacts{}, false,
			fmt.Errorf("resolve component %q %s port %q: %w", compName, direction, definition.Name, err)
	}
	facts, err := port.Facts()
	if err != nil {
		return component.StreamFacts{}, false,
			fmt.Errorf("inspect component %q %s port %q: %w", compName, direction, definition.Name, err)
	}
	if facts.Kind() != component.PortKindJetStream {
		return component.StreamFacts{}, false, nil
	}
	stream, ok := facts.Stream()
	if !ok {
		return component.StreamFacts{}, false,
			fmt.Errorf("component %q %s port %q has no JetStream facts", compName, direction, definition.Name)
	}
	return stream, true, nil
}

// portPolicyMismatches describes each stream policy field the port sets that the
// declaration does not carry with the same value. An omitted value is a mismatch
// even when the port names the default: an omitted value is not compared with a
// stream that already exists, so the port's word could be untrue.
//
// policy is what streamConfigFromFacts made of facts; source names the declaration.
func portPolicyMismatches(
	stream, port string, facts component.StreamFacts, policy StreamConfig, source string, declared StreamConfig,
) []portMismatch {
	quoted := func(value string) string {
		if value = strings.TrimSpace(value); value == "" {
			return ""
		}
		return strconv.Quote(value)
	}
	number := func(value int64) string {
		if value <= 0 {
			return ""
		}
		return strconv.FormatInt(value, 10)
	}
	sameAge := func() bool {
		want, wantErr := parseDurationWithDays(policy.MaxAge)
		got, gotErr := parseDurationWithDays(declared.MaxAge)
		return wantErr == nil && gotErr == nil && want == got
	}

	var mismatches []portMismatch
	for _, field := range []struct {
		set, equal  bool
		portValue   string
		name, value string // the declaration's field; an empty value is an omitted one
	}{
		{policy.Retention != "", policy.Retention == strings.TrimSpace(declared.Retention),
			"retention " + quoted(policy.Retention), "retention", quoted(declared.Retention)},
		{policy.Storage != "", policy.Storage == strings.TrimSpace(declared.Storage),
			"storage " + quoted(policy.Storage), "storage", quoted(declared.Storage)},
		{policy.Replicas > 0, policy.Replicas == declared.Replicas,
			fmt.Sprintf("replicas %d", policy.Replicas), "replicas", number(int64(declared.Replicas))},
		{policy.MaxAge != "", sameAge(),
			fmt.Sprintf("retention_days %d", facts.RetentionDays()), "max_age", quoted(declared.MaxAge)},
		{policy.MaxBytes > 0, policy.MaxBytes == declared.MaxBytes,
			fmt.Sprintf("max_size_gb %d (%d bytes)", facts.MaxSizeGB(), policy.MaxBytes), "max_bytes", number(declared.MaxBytes)},
	} {
		if !field.set || field.equal {
			continue
		}
		has := "has no " + field.name
		if field.value != "" {
			has = "has " + field.name + " " + field.value
		}
		mismatches = append(mismatches, portMismatch{
			line:   fmt.Sprintf("  - stream %q, %s: %s, but %s %s", stream, port, field.portValue, source, has),
			remedy: portPolicyRemedy,
		})
	}
	return mismatches
}

// portSubjectMismatches describes each of the port's subjects that the stream's
// subjects do not capture: capturesAll for an output, whose publish outside the
// stream fails or is stored by another stream, and capturesSome for an input,
// which loses nothing by asking for more than the stream holds. source names what
// says the stream has these subjects. A malformed subject is left to the
// composition check, because the grammar here does not say what the server does
// with it.
func portSubjectMismatches(
	stream, port string, subjects []string, captured func(declared []string, subject string) bool,
	source string, held []string,
) []portMismatch {
	quoted := make([]string, len(held))
	for i, filter := range held {
		quoted[i] = strconv.Quote(filter)
	}
	holds := "captures only " + strings.Join(quoted, ", ")
	if len(held) == 0 {
		holds = "has no subjects of its own"
	}
	var mismatches []portMismatch
	for _, subject := range subjects {
		if !flowgraph.ValidSubject(subject) || captured(held, subject) {
			continue
		}
		mismatches = append(mismatches, portMismatch{
			line:   fmt.Sprintf("  - stream %q, %s: subject %q, but %s %s", stream, port, subject, source, holds),
			remedy: portSubjectRemedy,
		})
	}
	return mismatches
}

// capturesSome reports whether some concrete subject matches both subject and
// one of the declared subjects.
func capturesSome(declared []string, subject string) bool {
	return slices.ContainsFunc(declared, func(filter string) bool { return flowgraph.SubjectsOverlap(filter, subject) })
}

// capturesAll reports whether every concrete subject that matches subject
// matches one of the declared subjects, taken together: `a.*` and `a.*.>`
// capture all of `a.>`.
//
// For a fixed number of tokens one declared subject must cover it alone: a `*`
// can stand for a token no declaration spells, and only a filter with a wildcard
// there matches that. A final `>` stands for one token or more, so each length
// is checked in turn. The first length above the longest declared subject is the
// last: only a filter ending in `>` covers it, and that one covers every
// greater length.
func capturesAll(declared []string, subject string) bool {
	covered := func(pattern string) bool {
		return slices.ContainsFunc(declared, func(filter string) bool { return flowgraph.SubjectCovers(filter, pattern) })
	}
	prefix, tail := strings.CutSuffix(subject, ">")
	if !tail {
		return covered(subject)
	}
	longest := 0
	for _, filter := range declared {
		longest = max(longest, strings.Count(filter, ".")+1)
	}
	for pattern := prefix + "*"; covered(pattern); pattern += ".*" {
		if strings.Count(pattern, ".")+1 > longest {
			return true
		}
	}
	return false
}

// describeSource builds the declaration-source string for a diagnostic.
//
// A port-derived stream records an owning component, so the diagnostic names it
// (and every other component publishing to the same stream, ordered by
// component — that is what an operator looks up). A stream declared in the
// operator map or by a framework constant records no component, so the
// diagnostic names the SOURCE: reporting an owner we do not know would be a
// guess, and a guessed owner in a boot failure sends someone to the wrong team.
func describeSource(explicitSource string, explicit bool, derived []portAttribution) string {
	slices.SortFunc(derived, func(a, b portAttribution) int {
		if c := cmp.Compare(a.component, b.component); c != 0 {
			return c
		}
		return cmp.Compare(a.port, b.port)
	})

	parts := make([]string, 0, len(derived)+1)
	if explicit {
		parts = append(parts, explicitSource)
	}
	for _, d := range derived {
		parts = append(parts, fmt.Sprintf("component %q port %q", d.component, d.port))
	}
	return strings.Join(parts, "; ")
}

// derivePortStream returns the stream name and subjects a JetStream output port
// contributes.
//
// An explicit stream_name from the port definition wins over subject-derived
// naming. The canonical port type carries stream_name (e.g. agentic-tools'
// tool.result port declares stream_name: "AGENT" so its publishes land on the
// existing AGENT stream rather than spawning a derived TOOL stream). Derivation
// reads component.PortDefinition, never a parallel port struct: one without the
// stream_name field drops it on JSON decode, and every publish on that port
// then lands on a stream nothing reads.
func derivePortStream(stream component.StreamFacts) (string, []string, error) {
	subjects := stream.Subjects()
	if len(subjects) == 0 {
		return "", nil, fmt.Errorf("JetStream output requires at least one subject")
	}
	if stream.Name() != "" {
		return stream.Name(), subjects, nil
	}
	name := DeriveStreamName(subjects[0])
	if name == "" {
		return "", nil, fmt.Errorf("cannot derive stream name from subject %q", subjects[0])
	}
	return name, subjects, nil
}

func streamConfigFromFacts(stream component.StreamFacts, subjects []string) (StreamConfig, error) {
	config := StreamConfig{
		Subjects: append([]string(nil), subjects...),
		Storage:  strings.TrimSpace(stream.Storage()),
		Replicas: stream.Replicas(),
	}
	if config.Storage != "" && config.Storage != "file" && config.Storage != "memory" {
		return StreamConfig{}, fmt.Errorf("unknown storage %q", config.Storage)
	}

	switch retention := strings.TrimSpace(stream.RetentionPolicy()); retention {
	case "":
	case "limits", "interest", "workqueue":
		config.Retention = retention
	default:
		return StreamConfig{}, fmt.Errorf("unknown retention policy %q", retention)
	}

	days := stream.RetentionDays()
	if days < 0 || int64(days) > math.MaxInt64/int64(24*time.Hour) {
		return StreamConfig{}, fmt.Errorf("retention_days %d is outside the supported duration range", days)
	}
	if days > 0 {
		config.MaxAge = fmt.Sprintf("%dd", days)
	}

	maxSizeGB := stream.MaxSizeGB()
	const bytesPerGiB int64 = 1024 * 1024 * 1024
	if maxSizeGB < 0 || int64(maxSizeGB) > math.MaxInt64/bytesPerGiB {
		return StreamConfig{}, fmt.Errorf("max_size_gb %d is outside the supported byte range", maxSizeGB)
	}
	if maxSizeGB > 0 {
		config.MaxBytes = int64(maxSizeGB) * bytesPerGiB
	}
	if config.Replicas < 0 {
		return StreamConfig{}, fmt.Errorf("replicas %d must not be negative", config.Replicas)
	}
	return config, nil
}

// logAt logs only when a logger was supplied. Config validation runs with none.
func logAt(logger *slog.Logger, level slog.Level, msg string, args ...any) {
	if logger == nil {
		return
	}
	logger.Log(context.Background(), level, msg, args...)
}

// planStreams resolves every ordinary stream this configuration would provision
// and enforces the bounds contract on it, returning the declarations to create
// and validation's list of the archival streams, sorted by stream name. Once the
// ports' own values and the archival entries are valid, a storage or retention
// value the engine does not know, a max_age or duplicates that is not a duration,
// or a negative replicas is refused first, then a subject list the server would
// refuse whatever streams it has, then a port's stream policy the declaration does
// not carry or subject it does not capture, on every stream: an archival
// declaration exempts a stream from bounds only.
func planStreams(cfg *Config, logger *slog.Logger) ([]streamDeclaration, []ArchivalStreamStatus, error) {
	decls, err := resolveStreamDeclarations(cfg, logger)
	if err != nil {
		return nil, nil, err
	}

	archival, exemptions, err := validateExceptionDeclarations(cfg)
	if err != nil {
		return nil, nil, err
	}

	var unknown []string
	for _, decl := range decls {
		for _, value := range unknownStreamValues(decl.cfg) {
			unknown = append(unknown, fmt.Sprintf("  - stream %q (declared by %s): %s", decl.name, decl.source, value))
		}
	}
	if len(unknown) > 0 {
		return nil, nil, fmt.Errorf("invalid stream values:\n%s", strings.Join(unknown, "\n"))
	}

	// Before the ports: one compared with a broken list would report the same
	// mistake a second time.
	if faults, remedies := subjectFaults(decls); len(faults) > 0 {
		return nil, nil, fmt.Errorf("stream subjects the server would refuse:\n%s\n\n%s",
			strings.Join(faults, "\n"), strings.Join(remedies, "\n"))
	}

	var mismatches, remedies []string
	for _, decl := range decls {
		for _, mismatch := range decl.mismatches {
			mismatches = append(mismatches, mismatch.line)
			if !slices.Contains(remedies, mismatch.remedy) {
				remedies = append(remedies, mismatch.remedy)
			}
		}
	}
	if len(mismatches) > 0 {
		return nil, nil, fmt.Errorf("a port does not match its stream's declaration:\n%s\n\n%s",
			strings.Join(mismatches, "\n"), strings.Join(remedies, "\n"))
	}

	var undeclared []string
	for i := range decls {
		decls[i].exemption = exemptions[decls[i].name]
		if miss := missingBounds(decls[i]); len(miss) > 0 {
			undeclared = append(undeclared, fmt.Sprintf("  - stream %q (declared by %s): missing %s",
				decls[i].name, decls[i].source, strings.Join(miss, ", ")))
		}
	}
	if len(undeclared) > 0 {
		return nil, nil, fmt.Errorf("%w:\n%s\n\n%s",
			ErrStreamBoundsUndeclared, strings.Join(undeclared, "\n"), boundsRemedy)
	}

	return decls, archival, nil
}

// The way out for each kind of subject fault. Two subjects of one list can cross
// without either covering the other, so keeping the wider is not always possible.
const (
	malformedSubjectRemedy = `Correct each malformed subject: no part between dots may be empty, contain whitespace, or be ">" ` +
		`before the last.`
	overlappingListRemedy = `List each subject once. When one subject covers another, keep only the wider one. When neither ` +
		`covers the other, such as "work.*.x" and "work.a.*", list subjects that do not overlap and still cover the messages ` +
		`the stream must store, such as "work.*.*" alone.`
	overlappingStreamsRemedy = `Only one stream can store a subject: narrow or remove it in one of the two declarations. ` +
		`Do not take one of the framework's subjects from its own stream: change the other declaration.`
)

// subjectFaults returns a line for each declared subject the server would refuse
// whatever streams it has, in stream name order, and the way out for each kind
// present: a malformed subject, and one that can match a message another subject
// in the same list, or of another stream, matches too.
//
// It leaves alone what depends on the streams that exist: a declaration without
// subjects, and a subject the server reserves, such as $JS.API.X, which it stores
// in a stream that sends no acknowledgements.
func subjectFaults(decls []streamDeclaration) (faults, remedies []string) {
	add := func(decl streamDeclaration, fault, remedy string) {
		line := fmt.Sprintf("  - stream %q (declared by %s): %s", decl.name, decl.source, fault)
		if !slices.Contains(faults, line) {
			faults = append(faults, line)
		}
		if !slices.Contains(remedies, remedy) {
			remedies = append(remedies, remedy)
		}
	}
	for i, decl := range decls {
		for j, subject := range decl.cfg.Subjects {
			if !validStreamSubject(subject) {
				add(decl, fmt.Sprintf("subject %q is malformed", subject), malformedSubjectRemedy)
				continue
			}
			for _, other := range decl.cfg.Subjects[:j] {
				if other == subject {
					add(decl, fmt.Sprintf("subject %q is listed more than once", subject), overlappingListRemedy)
				} else if streamSubjectsOverlap(other, subject) {
					add(decl, fmt.Sprintf("subject %q overlaps %q in the same list", subject, other), overlappingListRemedy)
				}
			}
			for _, earlier := range decls[:i] {
				for _, other := range earlier.cfg.Subjects {
					if streamSubjectsOverlap(other, subject) {
						add(decl, fmt.Sprintf("subject %q overlaps %q of stream %q (declared by %s)",
							subject, other, earlier.name, earlier.source), overlappingStreamsRemedy)
					}
				}
			}
		}
	}
	return faults, remedies
}

// validStreamSubject reports whether the server takes subject as well formed.
func validStreamSubject(subject string) bool {
	return flowgraph.ValidSubject(mixedWildcardsAsText(subject))
}

// streamSubjectsOverlap reports whether some message matches both subjects, as
// the server reads them. A malformed subject overlaps nothing.
func streamSubjectsOverlap(a, b string) bool {
	return flowgraph.SubjectsOverlap(mixedWildcardsAsText(a), mixedWildcardsAsText(b))
}

// mixedWildcardsAsText replaces a wildcard character inside a longer token, such
// as a*, which the server stores as plain text and flowgraph calls malformed.
//
// The rune conversion first turns each byte that is not valid UTF-8 into U+FFFD,
// as the JSON request to the server does: a subject built in Go can hold one. The
// replacements are such bytes, so no converted subject already holds them.
func mixedWildcardsAsText(subject string) string {
	tokens := strings.Split(string([]rune(subject)), ".")
	for i, token := range tokens {
		if len(token) > 1 {
			tokens[i] = strings.NewReplacer("*", "\xfe", ">", "\xff").Replace(token)
		}
	}
	return strings.Join(tokens, ".")
}

// portPolicyRemedy holds whichever declaration decides. Changing the declaration
// is not offered here, because the fixed framework stream refuses a streams entry
// and an archival stream applies no age or size.
const portPolicyRemedy = "Remove the conflicting field from the port to keep the declared stream policy."

// portSubjectRemedy also holds whichever declaration decides: the fixed framework
// stream is not operator-configurable.
const portSubjectRemedy = "Correct the port subject, or change the stream's subjects if the stream is operator-configurable."

// boundsRemedy tells the operator exactly what to write and what each choice
// costs. It names the one escape, because an operator who cannot see it will
// reach for the nearest plausible bound instead and pick a wrong one.
var boundsRemedy = strings.Join([]string{
	`declare each missing field in config.streams["<STREAM>"]: ` +
		`max_age (a positive duration, e.g. "24h" or "7d"), ` +
		`max_bytes (a positive byte count — 0 and -1 mean unlimited to NATS and are NOT a declaration), and ` +
		discardPolicyGuidance + ".",
	`a streams entry must repeat every retention, storage, replicas, retention_days (as max_age) and ` +
		`max_size_gb (as max_bytes) the stream's ports set.`,
	`a stream whose contract is permanence belongs in archival_streams (owner + reason), not in a bound.`,
}, "\n")

// missingBounds returns the declaration fields this stream still owes, in a
// stable order. An exempt stream owes nothing.
func missingBounds(decl streamDeclaration) []string {
	if decl.exemption != exemptNone {
		return nil
	}
	var missing []string
	if d, err := parseDurationWithDays(decl.cfg.MaxAge); decl.cfg.MaxAge == "" || err != nil || d <= 0 {
		missing = append(missing, "max_age")
	}
	if decl.cfg.MaxBytes <= 0 {
		missing = append(missing, "max_bytes")
	}
	if decl.cfg.Discard != StreamDiscardOld && decl.cfg.Discard != StreamDiscardNew {
		missing = append(missing, "discard")
	}
	return missing
}

// refuseFixedStream refuses an operator's entry, in streams or archival_streams,
// that names a fixed framework stream: either would change its policy.
func refuseFixedStream(name, source string) error {
	for _, fc := range frameworkStreams() {
		if fc.fixed && fc.name == name {
			return fmt.Errorf("%w: %s must not declare %q; remove the declaration and allow SemEngine to provision its fixed policy",
				errFixedFrameworkStreamCollision, source, name)
		}
	}
	return nil
}

// validateExceptionDeclarations validates the archival block and builds
// validation's list of it.
//
// Shape validation runs for EVERY entry, including one naming a stream this
// configuration does not provision. A fixed framework stream is refused before
// its entry's fields are checked: the entry must go, so completing it is no fix.
func validateExceptionDeclarations(cfg *Config) ([]ArchivalStreamStatus, map[string]streamExemption, error) {
	exemptions := make(map[string]streamExemption)
	var archival []ArchivalStreamStatus

	for _, name := range slices.Sorted(maps.Keys(cfg.ArchivalStreams)) {
		source := fmt.Sprintf("archival_streams[%q]", name)
		if err := refuseFixedStream(name, source); err != nil {
			return nil, nil, err
		}
		if err := checkOrdinaryStream(name, source); err != nil {
			return nil, nil, fmt.Errorf("validate stream declaration %q: %w", name, err)
		}
		a := cfg.ArchivalStreams[name]
		var missing []string
		if strings.TrimSpace(a.Owner) == "" {
			missing = append(missing, "owner")
		}
		if strings.TrimSpace(a.Reason) == "" {
			missing = append(missing, "reason")
		}
		if len(missing) > 0 {
			return nil, nil, fmt.Errorf(
				"%w: %s is missing %s — an archival declaration states WHO owns the stream and WHY permanence "+
					"is its contract, so archival cannot become a silent way to opt out of bounds",
				ErrArchivalStreamInvalid, source, strings.Join(missing, " and "))
		}
		exemptions[name] = exemptArchival
		archival = append(archival, ArchivalStreamStatus{
			Stream: name, Owner: a.Owner, Reason: a.Reason,
		})
	}

	return archival, exemptions, nil
}

// ValidateStreamDeclarations resolves every ordinary stream this configuration
// would provision and enforces the bounds contract on it, returning one entry per
// archival_streams entry, sorted by stream name, nil when there is none.
//
// It is pure and I/O-free, which is what lets Config.Validate run it: without
// that, a validation run would report a configuration valid that hard-fails at
// boot.
func ValidateStreamDeclarations(cfg *Config) ([]ArchivalStreamStatus, error) {
	_, archival, err := planStreams(cfg, nil)
	return archival, err
}

// logStreamExceptions logs one Info line per archival stream at boot.
func logStreamExceptions(logger *slog.Logger, archival []ArchivalStreamStatus) {
	if logger == nil {
		return
	}
	for _, a := range archival {
		logger.Info("Ordinary stream is permanently unbounded by archival declaration",
			"stream", a.Stream,
			"owner", a.Owner,
			"reason", a.Reason,
			"hint", "permanent by contract, not a countdown; its only ceiling is the account tier limit; "+
				"the storage-observability service reports the stream's size")
	}
}
