package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// transition is the change in a rule's match between two evaluations, stored as
// the record's last_transition string.
type transition string

const (
	// transitionNone means the match did not change.
	transitionNone transition = ""
	// transitionEntered means the rule went from not matching to matching.
	transitionEntered transition = "entered"
	// transitionExited means the rule went from matching to not matching.
	transitionExited transition = "exited"
)

// MatchState is one rule's stored state for one entity key: whether the rule
// matched at its last evaluation, and what it saw then.
type MatchState struct {
	// RuleID is the rule's ID, one key token.
	RuleID string `json:"rule_id"`
	// EntityKey is what the rule was evaluated for: an entity ID, or a message ID
	// on the message path.
	EntityKey string `json:"entity_key"`
	// IsMatching is whether the rule matched at its last evaluation.
	IsMatching bool `json:"is_matching"`
	// LastTransition is the last transition, "entered" or "exited", kept through
	// later evaluations without one.
	LastTransition string `json:"last_transition"`
	// TransitionAt is when LastTransition happened.
	TransitionAt time.Time `json:"transition_at,omitempty"`
	// SourceRevision is the revision of the entity or message that was evaluated.
	SourceRevision uint64 `json:"source_revision"`
	// LastChecked is when the rule was last evaluated, set by every evaluation.
	LastChecked time.Time `json:"last_checked"`
	// Iteration counts how many times the rule has entered matching for this key;
	// an exit keeps it.
	Iteration int `json:"iteration"`
	// MaxIterations is a copy of the rule's max_iterations at that evaluation, so
	// that $state.max_iterations can read it. It is never read back and is not a
	// limit.
	MaxIterations int `json:"max_iterations,omitempty"`
	// FieldValues holds the watched field values seen at that evaluation.
	FieldValues map[string]string `json:"field_values,omitempty"`
	// PendingDeadline is the deadline the rule's last recorded entry is
	// waiting on; nil when none is pending, as for a rule with no deadline,
	// after an exit, and once on_deadline has run.
	PendingDeadline *PendingDeadline `json:"pending_deadline,omitempty"`

	// FireState is what the gates in front of the rule's actions read and
	// write: its fields are stored beside the others, at the record's top
	// level.
	FireState
}

// FireState is one rule's firing state for one key: what its cooldown, its
// fire_every_n_events count and its actions' firing caps have seen. It is
// kept in the key's MatchState, so a restart or a reload of the rule keeps
// it.
type FireState struct {
	// FiredAt is when a call last attempted one of the rule's actions for this
	// key, an exit excepted; the rule's cooldown runs from it. Zero when no
	// such call has.
	FiredAt time.Time `json:"fired_at,omitzero"`
	// MatchCount counts the entry and while_true matches fire_every_n_events
	// has seen for this key, when it is above 1. It never resets.
	MatchCount int `json:"match_count,omitempty"`
	// ActionIterations counts, by firing-cap key, how many times each action
	// was attempted for this key, failed attempts included. A count never
	// resets; an action whose count has reached its cap is skipped.
	ActionIterations map[string]int `json:"action_iterations,omitempty"`
	// ReportedCaps lists, sorted, the firing-cap keys whose skip at the cap has
	// been written to the entity as a rule.action.capped statement, so later
	// skips write none.
	ReportedCaps []string `json:"reported_caps,omitempty"`
}

// PendingDeadline names the entry a deadline counts from and when it falls
// due. A deadline's timer carries the same two values, and a firing runs the
// rule's on_deadline list only while the record still holds both: two
// entries can share a due time, never an entering revision.
type PendingDeadline struct {
	// EntityRevision is the revision of the entity whose evaluation recorded
	// the entry.
	EntityRevision uint64 `json:"entity_revision"`
	// Due is the entry's evaluation time plus the rule's deadline, unrounded.
	Due time.Time `json:"due"`
}

// StateTracker stores one rule pack's MatchState records in a KV bucket under
// the key `<pack ID>.<rule ID>.<entity key>`, so two packs on one server never
// share a record, whatever their rule IDs.
type StateTracker struct {
	kv     *natsclient.KVStore
	packID string
}

// ErrStateNotFound is returned by Get when no record is stored for the pair.
var ErrStateNotFound = errors.New("rule state not found")

// NewStateTracker returns the StateTracker of the rule pack packID over kv. A
// pack ID that is not one literal key token is refused, classified invalid,
// by every call, before the bucket is touched.
func NewStateTracker(kv *natsclient.KVStore, packID string) *StateTracker {
	return &StateTracker{kv: kv, packID: packID}
}

// detectTransition gives the transition between the previous and the current match.
func detectTransition(wasMatching, nowMatching bool) transition {
	switch {
	case !wasMatching && nowMatching:
		return transitionEntered
	case wasMatching && !nowMatching:
		return transitionExited
	default:
		return transitionNone
	}
}

// checkPack refuses a pack ID that is not one literal key token, so no
// wildcard or separator in it reaches a key or a filter.
func (st *StateTracker) checkPack() error {
	if err := natsclient.ValidateKVLiteralToken(st.packID); err != nil {
		return fmt.Errorf("rule state pack ID %q: %w", st.packID, err)
	}
	return nil
}

// stateKey builds a record's key, refusing a pack ID or rule ID that is not
// one literal key token and a key that is not a literal key, so no wildcard
// reaches the bucket. The entity key need not be an entity ID: the message
// path keys by message ID.
func (st *StateTracker) stateKey(ruleID, entityKey string) (string, error) {
	if err := st.checkPack(); err != nil {
		return "", err
	}
	if err := natsclient.ValidateKVLiteralToken(ruleID); err != nil {
		return "", fmt.Errorf("rule state rule ID %q: %w", ruleID, err)
	}
	key := st.packID + "." + ruleID + "." + entityKey
	if err := natsclient.ValidateKVLiteralKey(key); err != nil {
		return "", fmt.Errorf("rule state key %q: %w", key, err)
	}
	return key, nil
}

// ruleKeys returns the entity keys of ruleID's records, refusing a pack or
// rule ID that is not one literal key token. A failed listing is classified
// transient unless the store classified it.
func (st *StateTracker) ruleKeys(ctx context.Context, ruleID string) ([]string, error) {
	if err := st.checkPack(); err != nil {
		return nil, errs.WrapInvalid(err, "StateTracker", "ruleKeys", "pack ID")
	}
	if err := natsclient.ValidateKVLiteralToken(ruleID); err != nil {
		return nil, errs.WrapInvalid(fmt.Errorf("rule state rule ID %q: %w", ruleID, err), "StateTracker",
			"ruleKeys", "rule ID")
	}
	prefix := st.packID + "." + ruleID + "."
	keys, err := st.kv.KeysByFilter(ctx, prefix+">")
	if err != nil {
		err = fmt.Errorf("list rule state for rule %s: %w", ruleID, err)
		if errs.IsInvalid(err) || errs.IsTransient(err) {
			return nil, err
		}
		return nil, errs.WrapTransient(err, "StateTracker", "ruleKeys", "list keys")
	}
	entities := make([]string, 0, len(keys))
	for _, key := range keys {
		entities = append(entities, strings.TrimPrefix(key, prefix))
	}
	return entities, nil
}

// Get reads the record for ruleID and entityKey, or returns ErrStateNotFound.
func (st *StateTracker) Get(ctx context.Context, ruleID, entityKey string) (MatchState, error) {
	state, _, err := st.read(ctx, ruleID, entityKey)
	return state, err
}

// read reads the record for ruleID and entityKey with the revision it is
// stored at, or returns ErrStateNotFound. A key the checks refuse, and a
// stored record that does not decode, are classified invalid: reading again
// gives the same answer. Any other failure of the read (no responder while
// the server restarts, a timeout, a lost connection) is classified transient,
// as a later read can succeed; one the store already classified invalid, a
// nil context, keeps that class.
func (st *StateTracker) read(ctx context.Context, ruleID, entityKey string) (MatchState, uint64, error) {
	key, err := st.stateKey(ruleID, entityKey)
	if err != nil {
		return MatchState{}, 0, err
	}
	entry, err := st.kv.Get(ctx, key)
	if err != nil {
		if errors.Is(err, natsclient.ErrKVKeyNotFound) {
			return MatchState{}, 0, ErrStateNotFound
		}
		err = fmt.Errorf("get rule state %s: %w", key, err)
		if errs.IsInvalid(err) {
			return MatchState{}, 0, err
		}
		return MatchState{}, 0, errs.WrapTransient(err, "StateTracker", "read", "get rule state")
	}
	var state MatchState
	if err := json.Unmarshal(entry.Value, &state); err != nil {
		return MatchState{}, 0, errs.WrapInvalid(fmt.Errorf("decode rule state %s: %w", key, err),
			"StateTracker", "read", "decode rule state")
	}
	return state, entry.Revision, nil
}

// save writes state only if its record is unchanged since it was read at
// revision: an update at that revision, or, when revision is 0 because
// nothing was read, a create. A record changed or created meanwhile is not
// written, and the error matches errs.ErrRevisionMismatch, is classified
// invalid, never transient, and satisfies natsclient.IsKVConflictError: the
// other writer's record stands, and a caller does not retry, because the
// record would no longer describe what ran.
func (st *StateTracker) save(ctx context.Context, state MatchState, revision uint64) error {
	key, data, err := st.encode(state)
	if err != nil {
		return err
	}
	if revision == 0 {
		_, err = st.kv.Create(ctx, key, data)
	} else {
		_, err = st.kv.Update(ctx, key, data, revision)
	}
	switch {
	case err == nil:
		return nil
	case natsclient.IsKVConflictError(err):
		return errs.ClassifiedCode(errs.ErrorInvalid, errs.CodeRevisionMismatch,
			fmt.Errorf("save rule state %s: the record changed since it was read at revision %d: %w", key, revision, err))
	default:
		return fmt.Errorf("save rule state %s: %w", key, err)
	}
}

// encode returns state's key and its stored JSON.
func (st *StateTracker) encode(state MatchState) (string, []byte, error) {
	key, err := st.stateKey(state.RuleID, state.EntityKey)
	if err != nil {
		return "", nil, err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return "", nil, fmt.Errorf("encode rule state %s: %w", key, err)
	}
	return key, data, nil
}

// DeleteAllForEntity deletes every record of the tracker's pack for entityID,
// and no other pack's. It refuses an ID that is not a literal key, and a pack
// ID that is not one literal key token, so a wildcard deletes nothing. It
// tries every record and returns the failures joined, each naming its key. It
// returns nil when no record matches.
func (st *StateTracker) DeleteAllForEntity(ctx context.Context, entityID string) error {
	if err := st.checkPack(); err != nil {
		return err
	}
	if err := natsclient.ValidateKVLiteralKey(entityID); err != nil {
		return fmt.Errorf("rule state entity ID %q: %w", entityID, err)
	}
	keys, err := st.kv.KeysByFilter(ctx, st.packID+".*."+entityID)
	if err != nil {
		return fmt.Errorf("list rule state for %s: %w", entityID, err)
	}
	var failures []error
	for _, key := range keys {
		if err := st.kv.Delete(ctx, key); err != nil {
			failures = append(failures, fmt.Errorf("delete rule state %s: %w", key, err))
		}
	}
	return errors.Join(failures...)
}
