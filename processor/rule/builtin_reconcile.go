package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semengine/vocabulary"
)

// reconcileSettings are the body keys a reconcile_predicates action reads
// beside the core keys.
type reconcileSettings struct {
	Subject   string `json:"subject"`
	Predicate string `json:"predicate"`
	Object    string `json:"object"`
	Contract  string `json:"projection_contract"`
	Group     string `json:"projection_group"`
}

// decodeReconcile is the one reading of a reconcile_predicates action's
// body, for Check, Run and the pack's projection contracts alike. It refuses,
// classified invalid, a value of the wrong JSON type, an empty contract,
// group or predicate, and a predicate that is not a literal: a predicate is
// never filled.
func decodeReconcile(body json.RawMessage) (reconcileSettings, error) {
	var settings reconcileSettings
	if err := json.Unmarshal(body, &settings); err != nil {
		return reconcileSettings{}, errs.Classified(errs.ErrorInvalid, fmt.Errorf("reconcile_predicates action: %w", err))
	}
	refuse := func(cause string) (reconcileSettings, error) {
		return reconcileSettings{}, errs.Classified(errs.ErrorInvalid, errors.New("reconcile_predicates action "+cause))
	}
	switch {
	case strings.TrimSpace(settings.Contract) == "":
		return refuse("has no projection_contract")
	case strings.TrimSpace(settings.Group) == "":
		return refuse("has no projection_group")
	case strings.TrimSpace(settings.Predicate) == "":
		return refuse("has no predicate")
	case strings.Contains(settings.Predicate, "$"):
		return refuse(fmt.Sprintf("predicate %q must be a literal; a predicate is never filled", settings.Predicate))
	case !vocabulary.IsValidPredicate(settings.Predicate):
		return refuse(fmt.Sprintf("predicate %q must be a domain.category.property predicate", settings.Predicate))
	}
	return settings, nil
}

// checkReconcile refuses a reconcile action whose target is not a
// reconcile-mode group of the set's projection contracts holding its
// predicate.
func (h builtinHandler) checkReconcile(a Action) error {
	settings, err := decodeReconcile(a.Body)
	if err != nil {
		return err
	}
	return h.targets.resolve(settings)
}

// runReconcile sends one reconcile of the action's group for its subject,
// the firing entity unless it names one. With no object, or an empty one as
// written, it sends no statement, which clears the rules' statements of the
// group; otherwise one statement, a whole-token object keeping its type. The
// request ID names the firing (rule, entity, match iteration and the action's
// firing-cap key), so every send of one firing carries the same ID, and the
// reconciler stores it on each statement.
func (h builtinHandler) runReconcile(ctx context.Context, a Action, ec *ExecutionContext, out *ruleOutputs) error {
	settings, err := decodeReconcile(a.Body)
	if err != nil {
		return err
	}
	if err := h.targets.resolve(settings); err != nil {
		return err
	}
	subject, err := tripleSubject(ctx, settings.Subject, ec)
	if err != nil {
		return err
	}
	written := time.Now().UTC()
	var desired []message.Triple
	if settings.Object != "" {
		object, err := tripleObject(ctx, settings.Object, ec)
		if err != nil {
			return err
		}
		desired = []message.Triple{{
			Subject: subject, Predicate: settings.Predicate, Object: object,
			Source: graph.SourceRule, Timestamp: written, Confidence: 1,
		}}
	}
	iteration := 0
	if ec.State != nil {
		iteration = ec.State.Iteration
	}
	return out.reconcile(ctx, projection.ReconcileMutation{
		Contract: settings.Contract, Group: settings.Group, EntityID: subject, Desired: desired,
		Metadata: projection.MutationMetadata{
			RequestID: fmt.Sprintf("rule:%s:%s:%d:%s", out.ruleID, subject, iteration, out.capKey),
			TraceID:   out.ruleID, Source: graph.SourceRule, Timestamp: written,
		},
	})
}
