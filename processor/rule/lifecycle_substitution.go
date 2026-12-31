package rule

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"

	"github.com/c360studio/semengine/pkg/lifecycle"
	"github.com/c360studio/semengine/processor/rule/expression"
)

// $entity.lifecycle.* reads the lifecycle state of the context's entity from
// its lifecycle manager:
//
//   - $entity.lifecycle.phase: the participant's phase.
//   - $entity.lifecycle.terminal: "true" or "false".
//   - $entity.lifecycle.workflow: the workflow's name.
//   - $entity.lifecycle.workflow_def: the workflow's definition as JSON.
//
// The four are fixed names, so $entity.lifecycle.workflow_def is never read as
// $entity.lifecycle.workflow. With no manager, no entity ID, an entity the
// manager does not know, or a definition it cannot give, the token stays and
// is reported.

const lifecyclePrefix = "$entity.lifecycle."

// The three $entity.lifecycle. condition fields populateLifecycleStateFields
// fills; Load refuses any other.
const (
	lifecyclePhaseField    = lifecyclePrefix + "phase"
	lifecycleTerminalField = lifecyclePrefix + "terminal"
	lifecycleWorkflowField = lifecyclePrefix + "workflow"
)

// LifecycleManager is what the rule engine asks of a lifecycle manager:
// *lifecycle.Manager implements it. Substitution and entity matching read the
// entity's participant and its workflow's definition; the lifecycle actions
// find the workflow, check each field they set and move the participant. An
// interface, so a context or an executor can be built without a running
// manager.
//
// While graph-ingest does not take requests, as during its restart, the rule
// processor makes a call again that failed for that reason, for the same action.
// A call must be safe to repeat: it commits at most one graph write, or writes
// that end in the same state when they are made again. *lifecycle.Manager's
// commit at most one. A reply from graph-ingest ends an outage; the processor
// finds it in *lifecycle.Manager's error, so a manager that calls one returns its
// error, or an error that wraps it.
type LifecycleManager interface {
	// LookupByEntityID returns the participant entityID is, under the first
	// workflow whose entity pattern it matches. Substitution, entity matching
	// and a lifecycle action that names no workflow call it.
	LookupByEntityID(ctx context.Context, entityID string) (lifecycle.Participant, error)
	// GetWorkflowDefinition returns the definition of a registered workflow,
	// for $entity.lifecycle.workflow_def.
	GetWorkflowDefinition(workflow string) (lifecycle.WorkflowDef, error)
	// AssertRuleWritable returns nil when a rule may set the field of
	// workflow's participant named fieldJSONName, as an operator may.
	// lifecycle_transition calls it for each key of its set before it moves
	// anything.
	AssertRuleWritable(workflow, fieldJSONName string) error
	// TransitionWith moves entityID to newPhase and applies what mutator
	// changes on the participant, in one update. lifecycle_transition calls
	// it.
	TransitionWith(ctx context.Context, workflow, entityID, newPhase string, source lifecycle.TransitionSource,
		note string, mutator func(lifecycle.Participant) error) error
	// Complete moves entityID to the first terminal phase its current phase
	// leads to. lifecycle_complete calls it.
	Complete(ctx context.Context, workflow, entityID string) error
	// Fail moves entityID to the workflow's failed phase, recording reason.
	// lifecycle_fail calls it.
	Fail(ctx context.Context, workflow, entityID, reason string) error
}

var _ LifecycleManager = (*lifecycle.Manager)(nil)

// lifecycleLookupResult is the outcome of the one lookup of a context's entity.
type lifecycleLookupResult struct {
	participant lifecycle.Participant
	err         error
}

// resolveLifecycle reads the $entity.lifecycle.* token at the start of s.
func (ec *ExecutionContext) resolveLifecycle(ctx context.Context, s string) (string, int, bool) {
	names := []string{"phase", "terminal", "workflow", "workflow_def"}
	var name string
	for _, candidate := range names {
		if fixedName(s, lifecyclePrefix+candidate) {
			name = candidate
			break
		}
	}
	if name == "" || ec.Lifecycle == nil || ec.EntityID == "" {
		return "", 0, false
	}
	p, err := ec.lifecycleParticipant(ctx)
	if err != nil {
		return "", 0, false
	}
	n := len(lifecyclePrefix) + len(name)
	switch name {
	case "phase":
		return p.Phase(), n, true
	case "terminal":
		return strconv.FormatBool(p.IsTerminal()), n, true
	case "workflow":
		return p.Workflow(), n, true
	}
	def, ok := ec.workflowDefinitionJSON(ctx, p.Workflow())
	return def, n, ok
}

// lifecycleParticipant looks the context's entity up once; later calls on the
// same context return the kept participant or error.
func (ec *ExecutionContext) lifecycleParticipant(ctx context.Context) (lifecycle.Participant, error) {
	if ec.lifecycleLookup == nil {
		p, err := retryingLifecycle{ec.Lifecycle, ec.retry}.LookupByEntityID(ctx, ec.EntityID)
		ec.lifecycleLookup = &lifecycleLookupResult{participant: p, err: err}
	}
	return ec.lifecycleLookup.participant, ec.lifecycleLookup.err
}

// workflowDefinitionJSON returns the named workflow's definition as JSON. A
// failure is logged with its error, and the token then stays and is reported.
func (ec *ExecutionContext) workflowDefinitionJSON(ctx context.Context, workflow string) (string, bool) {
	def, err := ec.Lifecycle.GetWorkflowDefinition(workflow)
	if err != nil {
		slog.Default().WarnContext(ctx, "lifecycle workflow definition lookup failed",
			slog.String("workflow", workflow), slog.String("error", err.Error()))
		return "", false
	}
	encoded, err := json.Marshal(def)
	if err != nil {
		slog.Default().WarnContext(ctx, "lifecycle workflow definition does not encode as JSON",
			slog.String("workflow", workflow), slog.String("error", err.Error()))
		return "", false
	}
	return string(encoded), true
}

// populateLifecycleStateFields writes the three $entity.lifecycle.* condition
// fields (phase, terminal, workflow) for the context's entity into fields,
// from the context's one lookup, which its $entity.lifecycle.* tokens then
// read too. No manager, no entity ID or nil fields writes nothing and returns
// nil: the caller supplied no lifecycle state. A failed lookup writes nothing
// and returns its error, since "a manager was supplied" and "lifecycle state
// resolved" are different facts: a caller that answers without the state must
// know it is missing.
func (ec *ExecutionContext) populateLifecycleStateFields(ctx context.Context, fields expression.StateFields) error {
	if ec.Lifecycle == nil || ec.EntityID == "" || fields == nil {
		return nil
	}
	p, err := ec.lifecycleParticipant(ctx)
	if err != nil {
		return err
	}
	fields[lifecyclePhaseField] = p.Phase()
	fields[lifecycleTerminalField] = p.IsTerminal()
	fields[lifecycleWorkflowField] = p.Workflow()
	return nil
}
