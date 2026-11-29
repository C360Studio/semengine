//go:build integration

package rule

import (
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/lifecycle"
	"github.com/c360studio/semengine/vocabulary"
)

// The predicates of the rule-mission workflow.
const (
	missionPhasePredicate = "rulemission.lifecycle.phase"
	missionOwnerPredicate = "rulemission.identity.owner"
	missionLegPredicate   = "rulemission.route.leg"
)

// ruleMission is a lifecycle participant: a rule may set its owner, which
// operators may write, and not its leg, which is read-only.
type ruleMission struct {
	ID     string `json:"entity_id" lifecycle:"id"`
	PhaseF string `json:"phase" lifecycle:"phase,predicate=rulemission.lifecycle.phase"`
	Owner  string `json:"owner,omitempty" lifecycle:"operator_writable,predicate=rulemission.identity.owner"`
	Leg    string `json:"leg,omitempty" lifecycle:"readonly,predicate=rulemission.route.leg"`
}

func (m *ruleMission) EntityID() string       { return m.ID }
func (m *ruleMission) Workflow() string       { return "rule-mission" }
func (m *ruleMission) Phase() string          { return m.PhaseF }
func (m *ruleMission) IsTerminal() bool       { return m.PhaseF == "completed" }
func (m *ruleMission) ParentEntityID() string { return "" }

func ruleMissionWorkflow() lifecycle.Workflow {
	for _, predicate := range []string{
		missionPhasePredicate, missionOwnerPredicate, missionLegPredicate,
		"rulemission.transition.source", "rulemission.transition.at", "rulemission.transition.from",
		"rulemission.transition.note",
	} {
		vocabulary.Register(predicate)
	}
	return lifecycle.Workflow{
		Name:            "rule-mission",
		EntityIDPattern: "*.*.lifecycle.rule.mission.*",
		Phases:          []string{"planning", "flying", "completed"},
		Transitions: lifecycle.Transitions{
			"planning":  {"flying"},
			"flying":    {"completed"},
			"completed": {},
		},
		PhasePredicate:             missionPhasePredicate,
		Schema:                     reflect.TypeOf(ruleMission{}),
		OperatorWritablePredicates: []string{missionOwnerPredicate},
		AuditPredicates: lifecycle.AuditSpec{
			Source: "rulemission.transition.source",
			At:     "rulemission.transition.at",
			From:   "rulemission.transition.from",
			Note:   "rulemission.transition.note",
		},
	}
}

// Requirement: rule-actions/"A lifecycle action moves its participant through
// the manager", through a real lifecycle manager and graph-ingest.
func TestLifecycleTransitionAction(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t, lifecycle.RegisterPayloads)
	manager := lifecycle.NewManager(s.client, nil)
	require.NoError(t, manager.Register(ruleMissionWorkflow()))
	h, err := NewHandlers(nil, HandlerConfig{LifecycleActions: true})
	require.NoError(t, err)
	executor, err := newActionExecutor(h, executorDeps{publisher: &standInPublisher{}, kv: &standInKV{}, lifecycle: manager})
	require.NoError(t, err)

	create := func(t *testing.T, instance string) string {
		t.Helper()
		id := "c360.platform1.lifecycle.rule.mission." + instance
		require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: id, PhaseF: "planning"}))
		return id
	}
	fire := func(t *testing.T, action, id string, message map[string]any) error {
		t.Helper()
		rule, err := loadOneAction(t, h, action)
		require.NoError(t, err)
		return executor.run(t.Context(), "r1", rule.onEnter[0], &ExecutionContext{EntityID: id, MessageData: message})
	}
	objects := func(t *testing.T, id, predicate string) []any {
		t.Helper()
		var held []any
		for _, statement := range s.statementsOf(t, id, predicate) {
			held = append(held, statement.Object)
		}
		return held
	}

	t.Run("a phase and a field in one update", func(t *testing.T) {
		id := create(t, "m-1")
		before := s.read(t, id).KVRevision

		require.NoError(t, fire(t, `{"type": "lifecycle_transition", "workflow": "rule-mission", "phase": "flying",
		  "reason": "cleared by $message.by", "set": {"owner": "$message.owner"}}`,
			id, map[string]any{"by": "tower", "owner": "org-7"}))

		// Nothing else writes the bucket during the subtest, so one more
		// revision is one write, whether a revision counts the key's writes or
		// the bucket's.
		assert.Equal(t, before+1, s.read(t, id).KVRevision, "the phase and the field change in one revision")
		assert.Equal(t, []any{"flying"}, objects(t, id, missionPhasePredicate))
		assert.Equal(t, []any{"org-7"}, objects(t, id, missionOwnerPredicate))
		assert.Equal(t, []any{"cleared by tower"}, objects(t, id, "rulemission.transition.note"))
		assert.Equal(t, []any{"rule"}, objects(t, id, "rulemission.transition.source"))
	})

	t.Run("a field rules may not write", func(t *testing.T) {
		id := create(t, "m-2")
		before := s.read(t, id)

		err := fire(t, `{"type": "lifecycle_transition", "workflow": "rule-mission", "phase": "flying",
		  "set": {"owner": "org-7", "leg": "inbound"}}`, id, nil)
		require.Error(t, err)
		assert.True(t, errors.Is(err, lifecycle.ErrFieldNotOperatorWritable), "%v", err)
		assert.ErrorContains(t, err, `"leg"`)

		after := s.read(t, id)
		assert.Equal(t, before.KVRevision, after.KVRevision, "no write")
		assert.Equal(t, before.Entity.Triples, after.Entity.Triples, "the entity is unchanged")
		assert.Empty(t, objects(t, id, missionOwnerPredicate), "the writable field is not written either")
	})
}
