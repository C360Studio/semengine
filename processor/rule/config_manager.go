package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/internal/lifecycleguard"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/rulepack"
)

// rulesPrefix begins the configuration bucket's keys for stored rules. Each
// pack has a key family `rules.<pack_id>` with one member per rule ID, holding
// the rule's JSON.
const rulesPrefix = "rules."

// configManagerName names the config manager in its errors and logs.
const configManagerName = "rule-config-manager"

// ConfigManager applies the rules stored in the configuration bucket for one
// pack, under `rules.<pack_id>.<id>`, to the rule processor that runs the
// pack, live. It never sees another pack's rules; a program builds one config
// manager for each pack that reloads. The processor's file and inline
// rules are the baseline; a stored rule replaces the baseline rule with its
// ID, and a stored rule with a new ID is added after the baseline, in ID
// order. Nothing is written at startup, so deleting a stored rule exposes the
// baseline rule again, or removes a stored-only one.
//
// Register its key family with the configuration manager before that starts
// (semconfig.WithKeyFamily(m.KeyFamily())), and call Start after the
// configuration manager's Start and before the processor's; stop it before
// the processor.
type ConfigManager struct {
	packID string
	family *semconfig.KeyFamily
	logger *slog.Logger
	// lifecycle admits one Start and makes Stop the only stop.
	lifecycle lifecycleguard.Guard

	// mu guards the fields below.
	mu sync.Mutex
	// desired is the latest value the family's watch delivered for each
	// member, deleted members absent. A member's bytes are kept, valid or
	// not, until a later entry replaces or deletes them.
	desired map[string][]byte
	// changed holds one signal, sent with mu held after each delivered entry,
	// so a candidate built under mu covers every entry signalled before it.
	changed chan struct{}
	// processor is the processor a successful Start bound; nil before.
	processor *Processor
	// cancel ends the worker's context and done closes once the worker has
	// returned; both are set by a successful Start.
	cancel context.CancelFunc
	done   chan struct{}
}

// NewConfigManager builds the config manager of pack packID and its key
// family `rules.<pack_id>`, logging through logger, or the default logger when
// it is nil. It refuses a pack ID a processor's configuration refuses
// (rulepack.ValidateID).
func NewConfigManager(packID string, logger *slog.Logger) (*ConfigManager, error) {
	if err := rulepack.ValidateID(packID); err != nil {
		return nil, errs.WrapInvalid(err, configManagerName, "NewConfigManager", "check the pack ID")
	}
	if logger == nil {
		logger = slog.Default()
	}
	m := &ConfigManager{packID: packID, logger: logger.With("component", configManagerName), desired: map[string][]byte{},
		changed: make(chan struct{}, 1)}
	family, err := semconfig.NewKeyFamily(rulesPrefix+packID, m.record)
	if err != nil {
		return nil, err
	}
	m.family = family
	return m, nil
}

// KeyFamily returns the pack's key family, for semconfig.WithKeyFamily.
func (m *ConfigManager) KeyFamily() *semconfig.KeyFamily { return m.family }

// key is the bucket key of the pack's stored rule id, its source in errors.
func (m *ConfigManager) key(id string) string { return rulesPrefix + m.packID + "." + id }

// record is the family's handler. It runs on the configuration manager's
// watch goroutine and must not block, so it only records the entry and
// signals the worker.
func (m *ConfigManager) record(entry semconfig.KeyFamilyEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if entry.Operation == semconfig.KeyFamilyDelete {
		delete(m.desired, entry.Name)
	} else {
		m.desired[entry.Name] = entry.Value
	}
	select {
	case m.changed <- struct{}{}:
	default:
	}
}

// Start binds the config manager to the processor among processors that runs
// its pack, and applies the pack's stored rules to it before it starts; pass
// every rule processor of the program. It refuses a nil or ended ctx, a second
// call, a nil processor, and a selection in which none or several run the
// pack, naming the packs given. It then waits under ctx for the family's
// complete initial set (semconfig.KeyFamily.WaitInitial); a failed wait fails
// Start before anything is applied. So does a key `rules.<id>`, which names no
// pack: nothing would read it, so its rule would silently stop applying. The
// error lists each one with its key in m's pack. Start then builds the candidate from the processor's
// file and inline rules and the latest stored bytes per member, decoding each
// as `rules.<pack_id>.<id>` and refusing one whose rule ID is not its member name, and
// applies it (Processor.ApplyRules' checks); a refusal fails Start naming its
// cause, and the member when it is one member's, and leaves the processor's
// rules as they were. Each candidate counts one reload, applied or refused.
//
// Its worker then applies each later change, on a context only Stop ends:
// a change's whole candidate is built from the delivered values, with no read
// of the bucket, and a refused one is logged naming its cause and leaves the
// last accepted set active; the next change tries the current desired set
// again, any still-invalid member included.
func (m *ConfigManager) Start(ctx context.Context, processors []*Processor) error {
	return m.lifecycle.Start(ctx, func(ctx context.Context) error { return m.start(ctx, processors) }, m.cleanup)
}

func (m *ConfigManager) start(ctx context.Context, processors []*Processor) error {
	p, err := m.selectProcessor(processors)
	if err != nil {
		return err
	}
	if err := m.family.WaitInitial(ctx); err != nil {
		return errs.Wrap(err, configManagerName, "Start", "wait for the stored rules")
	}
	if err := m.refuseRulesWithoutPack(ctx); err != nil {
		return err
	}
	if err := m.apply(p); err != nil {
		return err
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	m.mu.Lock()
	m.processor, m.cancel, m.done = p, cancel, done
	m.mu.Unlock()
	go m.run(runCtx, p, done)
	return nil
}

// selectProcessor returns the one processor of processors that runs m's pack.
func (m *ConfigManager) selectProcessor(processors []*Processor) (*Processor, error) {
	var selected *Processor
	matches, missing := 0, false
	packs := make([]string, 0, len(processors))
	for _, p := range processors {
		if p == nil {
			missing = true
			packs = append(packs, "<nil>")
			continue
		}
		packs = append(packs, fmt.Sprintf("%q", p.packID))
		if p.packID == m.packID {
			selected = p
			matches++
		}
	}
	if missing || matches != 1 {
		return nil, errs.WrapInvalid(fmt.Errorf(
			"the stored rules of pack %q are applied to exactly one rule processor, and %d of the %d given run it (packs: %s)",
			m.packID, matches, len(processors), strings.Join(packs, ", ")), configManagerName, "Start", "select the processor")
	}
	return selected, nil
}

// refuseRulesWithoutPack fails when the bucket holds a key `rules.<id>`.
func (m *ConfigManager) refuseRulesWithoutPack(ctx context.Context) error {
	names, err := m.family.ParentNames(ctx)
	if err != nil {
		return errs.Wrap(err, configManagerName, "Start", "look for rules stored without a pack")
	}
	if len(names) == 0 {
		return nil
	}
	moves := make([]string, 0, len(names))
	for _, name := range names {
		moves = append(moves, rulesPrefix+name+" -> "+m.key(name))
	}
	return errs.WrapInvalid(fmt.Errorf(
		"the configuration bucket holds rules stored without a pack, which are no longer read; for each, copy the value to the key of the pack that owns it, delete the old key once the copy is stored, and start again (keys for pack %q: %s)",
		m.packID, strings.Join(moves, ", ")), configManagerName, "Start", "refuse rules stored without a pack")
}

// run is the worker: on each signal it applies the current desired set,
// until ctx ends.
func (m *ConfigManager) run(ctx context.Context, p *Processor, done chan<- struct{}) {
	defer close(done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.changed:
			if err := m.apply(p); err != nil {
				m.logger.Error("Stored rules not applied; the last accepted rule set stays active",
					"pack_id", p.packID, "error", err,
					"remedy", "correct or delete the stored rule the error names")
			}
		}
	}
}

// apply builds the candidate from the current desired set and activates it
// on p. A candidate refused before the processor's checks, a member that does
// not decode or whose ID is not its name, is counted refused too.
func (m *ConfigManager) apply(p *Processor) error {
	m.mu.Lock()
	select {
	case <-m.changed: // this candidate covers every entry signalled so far
	default:
	}
	desired := maps.Clone(m.desired)
	m.mu.Unlock()
	defs, err := m.overlay(p.boot, desired)
	if err != nil {
		p.metrics.reloads.WithLabelValues(p.packID, reloadRefused).Inc()
		return err
	}
	return p.activate(defs)
}

// overlay is boot, the processor's file and inline rules, each replaced by
// the stored rule with its ID, followed by the stored rules with new IDs in
// ID order. Each stored value is decoded as its key (key); the least member
// name that does not decode, or whose rule ID is not its name, is refused.
func (m *ConfigManager) overlay(boot []sourcedDefinition, desired map[string][]byte) ([]sourcedDefinition, error) {
	stored := make(map[string]sourcedDefinition, len(desired))
	names := slices.Sorted(maps.Keys(desired))
	for _, name := range names {
		source := m.key(name)
		def, err := DecodeDefinition(desired[name], source)
		if err != nil {
			return nil, errs.WrapInvalid(err, configManagerName, "apply", "decode a stored rule")
		}
		if def.ID != name {
			return nil, errs.WrapInvalid(fmt.Errorf("stored rule %s holds rule ID %q: a stored rule's ID is its member name",
				source, def.ID), configManagerName, "apply", "decode a stored rule")
		}
		stored[name] = sourcedDefinition{def: def, source: source}
	}
	defs := make([]sourcedDefinition, 0, len(boot)+len(stored))
	for _, d := range boot {
		if s, ok := stored[d.def.ID]; ok {
			defs = append(defs, s)
			delete(stored, d.def.ID)
			continue
		}
		defs = append(defs, d)
	}
	for _, name := range names {
		if s, ok := stored[name]; ok {
			defs = append(defs, s)
		}
	}
	return defs, nil
}

// Stop ends the worker's context and waits for the worker under ctx. It
// refuses a nil ctx; if ctx ends first it returns its error, and a later Stop
// waits again. A Stop before Start uses the config manager up.
func (m *ConfigManager) Stop(ctx context.Context) error { return m.lifecycle.Stop(ctx) }

func (m *ConfigManager) cleanup(ctx context.Context) error {
	m.mu.Lock()
	cancel, done := m.cancel, m.done
	m.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// bound returns the processor Start bound, refusing a nil ctx and a call
// before a successful Start, as method.
func (m *ConfigManager) bound(ctx context.Context, method string) (*Processor, error) {
	if ctx == nil {
		return nil, errs.WrapInvalid(errs.ErrInvalidConfig, configManagerName, method, "context cannot be nil")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.processor == nil {
		return nil, errs.WrapInvalid(errors.New("the config manager has not started: Start binds the processor whose rules it checks"),
			configManagerName, method, "lifecycle")
	}
	return m.processor, nil
}

// SaveRule stores def under `rules.<pack_id>.<id>`. It refuses a nil ctx, a call before
// Start, an id other than def.ID, and a rule the processor's set check
// refuses (its Load with the handler set, an enabled rule no input feeds, a
// projection obligation the bindings do not cover), naming the rule, before
// writing anything. The rule is checked alone: every condition of the set
// check is a condition on one rule, so a rule that passes alone passes in any
// stored set, and a broken stored rule never blocks saving another. Success
// means stored; the processor's switch follows through the watch, and a
// candidate it refuses as a whole is logged.
func (m *ConfigManager) SaveRule(ctx context.Context, id string, def Definition) error {
	p, err := m.bound(ctx, "SaveRule")
	if err != nil {
		return err
	}
	if id != def.ID {
		return errs.WrapInvalid(fmt.Errorf("rule %q is saved under ID %q: a stored rule's ID is its member name", def.ID, id),
			configManagerName, "SaveRule", "check the rule")
	}
	source := m.key(id)
	copied, err := copyDefinition(def, source)
	if err != nil {
		return errs.WrapInvalid(err, configManagerName, "SaveRule", "check the rule")
	}
	if _, err := p.checkSet([]sourcedDefinition{{def: copied, source: source}}); err != nil {
		return errs.WrapInvalid(err, configManagerName, "SaveRule", "check the rule")
	}
	data, err := json.Marshal(copied)
	if err != nil {
		return errs.WrapInvalid(err, configManagerName, "SaveRule", "encode the rule")
	}
	return m.family.Put(ctx, id, data)
}

// DeleteRule deletes the stored rule `rules.<pack_id>.<id>`, exposing the file or
// inline rule with that ID, if any.
func (m *ConfigManager) DeleteRule(ctx context.Context, id string) error {
	if _, err := m.bound(ctx, "DeleteRule"); err != nil {
		return err
	}
	return m.family.Delete(ctx, id)
}

// GetRule returns a copy of the rule with id in the desired set: the
// processor's file and inline rules overlaid with the stored values the
// watch has delivered. It refuses a nil ctx and a call before Start, and
// returns an error naming a stored member whose bytes do not decode, or one
// wrapping errs.ErrKeyNotFound for an ID the set does not hold.
func (m *ConfigManager) GetRule(ctx context.Context, id string) (*Definition, error) {
	rules, err := m.listRules(ctx, "GetRule")
	if err != nil {
		return nil, err
	}
	def, ok := rules[id]
	if !ok {
		return nil, errs.WrapInvalid(errs.ErrKeyNotFound, configManagerName, "GetRule", fmt.Sprintf("rule not found: %s", id))
	}
	return &def, nil
}

// ListRules returns a copy of every rule of the desired set, by ID, as
// GetRule reads it.
func (m *ConfigManager) ListRules(ctx context.Context) (map[string]Definition, error) {
	return m.listRules(ctx, "ListRules")
}

func (m *ConfigManager) listRules(ctx context.Context, method string) (map[string]Definition, error) {
	p, err := m.bound(ctx, method)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	desired := maps.Clone(m.desired)
	m.mu.Unlock()
	defs, err := m.overlay(p.boot, desired)
	if err != nil {
		return nil, errs.Wrap(err, configManagerName, method, "read the desired rules")
	}
	rules := make(map[string]Definition, len(defs))
	for _, d := range defs {
		rules[d.def.ID] = cloneDefinition(d.def)
	}
	return rules, nil
}
