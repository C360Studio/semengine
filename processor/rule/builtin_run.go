package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// publishEnvelope is the message a publish action sends.
type publishEnvelope struct {
	EntityID   string         `json:"entity_id"`
	Subject    string         `json:"subject"`
	Timestamp  string         `json:"timestamp"`
	Source     string         `json:"source"`
	Properties map[string]any `json:"properties"`
}

// Run runs a built-in action. Every template it reads is filled in one read,
// and a token left unfilled fails the action, classified invalid and naming
// the field and the token, before anything is sent. It refuses outputs the
// action runner did not build: they would skip the framework's checks and
// cannot remove or replace.
func (h builtinHandler) Run(ctx context.Context, a Action, ec *ExecutionContext, out Outputs) error {
	outputs, ok := out.(*ruleOutputs)
	if !ok {
		return errs.Classified(errs.ErrorInvalid, errors.New("its outputs were not built by the action runner"))
	}
	if h.actionType == ActionTypeReconcilePredicates {
		return h.runReconcile(ctx, a, ec, outputs)
	}
	var settings builtinSettings
	if err := json.Unmarshal(a.Body, &settings); err != nil {
		return errs.Classified(errs.ErrorInvalid, err)
	}
	switch h.actionType {
	case ActionTypePublish:
		return runPublish(ctx, a, settings.Subject, ec, outputs)
	case ActionTypeAddTriple, ActionTypeUpdateTriple:
		subject, err := tripleSubject(ctx, settings.Subject, ec)
		if err != nil {
			return err
		}
		object, err := tripleObject(ctx, settings.Object, ec)
		if err != nil {
			return err
		}
		if h.actionType == ActionTypeAddTriple {
			return outputs.AddTriple(ctx, subject, settings.Predicate, object)
		}
		return outputs.replaceTriple(ctx, subject, settings.Predicate, object)
	case ActionTypeRemoveTriple:
		subject, err := tripleSubject(ctx, settings.Subject, ec)
		if err != nil {
			return err
		}
		return outputs.removeTriple(ctx, subject, settings.Predicate)
	case ActionTypeUpdateKV:
		return runUpdateKV(ctx, a, ec, outputs)
	case ActionTypeLifecycleTransition, ActionTypeLifecycleComplete, ActionTypeLifecycleFail:
		return runLifecycle(ctx, h.actionType, a, ec, outputs)
	}
	return errs.Classified(errs.ErrorInvalid, fmt.Errorf("%s is not a built-in action type", h.actionType))
}

// runPublish fills the subject and each top-level string property, and
// publishes the envelope.
func runPublish(ctx context.Context, a Action, subjectTemplate string, ec *ExecutionContext, out *ruleOutputs) error {
	subject, err := fill(ctx, ec, "subject", subjectTemplate)
	if err != nil {
		return err
	}
	if subject == "" {
		return errs.Classified(errs.ErrorInvalid, errors.New("the action has no subject to publish to"))
	}
	// The properties are read as raw JSON, so a value that is not a string
	// goes out as written.
	var body struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(a.Body, &body); err != nil {
		return errs.Classified(errs.ErrorInvalid, err)
	}
	var properties map[string]any
	if body.Properties != nil {
		properties = make(map[string]any, len(body.Properties))
		keys := make([]string, 0, len(body.Properties))
		for key := range body.Properties {
			keys = append(keys, key)
		}
		// Sorted, so the property an error names is the same on every run.
		sort.Strings(keys)
		for _, key := range keys {
			raw := body.Properties[key]
			var text string
			// Only a JSON string is filled; null, which would decode into a
			// string as "", goes out as written like every other value.
			if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &text) != nil {
				properties[key] = raw
				continue
			}
			filled, err := fill(ctx, ec, "properties."+key, text)
			if err != nil {
				return err
			}
			properties[key] = filled
		}
	}
	data, err := json.Marshal(publishEnvelope{
		EntityID:   ec.EntityID,
		Subject:    subject,
		Timestamp:  time.Now().UTC().Format(time.RFC3339Nano),
		Source:     graph.SourceRule,
		Properties: properties,
	})
	if err != nil {
		return fmt.Errorf("encode the publish envelope: %w", err)
	}
	return out.Publish(ctx, subject, data)
}

// tripleSubject is the entity a triple action writes to: the firing entity
// when the action names none, else its filled subject.
func tripleSubject(ctx context.Context, template string, ec *ExecutionContext) (string, error) {
	if template != "" {
		return fill(ctx, ec, "subject", template)
	}
	if ec.EntityID == "" {
		return "", errs.Classified(errs.ErrorInvalid,
			errors.New("the action has no subject and the execution context names no entity"))
	}
	return ec.EntityID, nil
}

// tripleObject is a triple action's object: a template that is one token
// keeps its value's type, any other is filled as text.
func tripleObject(ctx context.Context, template string, ec *ExecutionContext) (any, error) {
	if value, ok := ec.SubstituteVariablesTyped(template); ok {
		return value, nil
	}
	return fill(ctx, ec, "object", template)
}

// fill fills template with the one scan and refuses, classified invalid, a
// token left unfilled, naming field and every such token. Nothing is logged:
// the error is the report.
func fill(ctx context.Context, ec *ExecutionContext, field, template string) (string, error) {
	filled, unresolved := ec.substitute(ctx, template, nil)
	if len(unresolved) > 0 {
		return "", errs.Classified(errs.ErrorInvalid, fmt.Errorf("%s %q holds tokens that did not fill: %s",
			field, template, strings.Join(unresolved, ", ")))
	}
	return filled, nil
}
