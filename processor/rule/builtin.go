package rule

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/processor/rule/expression"
	"github.com/c360studio/semengine/vocabulary"
)

// reservedUserResponseSubjectFamily is the subject family reserved for typed
// user-response messages. No rule publishes to it (ADR-093).
const reservedUserResponseSubjectFamily = "user.response.>"

// coreActionKeys are the body keys the engine reads for every action type.
var coreActionKeys = []string{"type", "when", "id", "max_iterations"}

// builtinBodyKeys lists, for each built-in type, the body keys its handler
// reads beside the core keys. A built-in refuses any other key, so a
// misspelt setting fails at load instead of being ignored when the action
// runs.
var builtinBodyKeys = map[string][]string{
	ActionTypePublish:             {"subject", "properties"},
	ActionTypeAddTriple:           {"subject", "predicate", "object"},
	ActionTypeRemoveTriple:        {"subject", "predicate"},
	ActionTypeUpdateTriple:        {"subject", "predicate", "object"},
	ActionTypeReconcilePredicates: {"subject", "predicate", "object", "projection_contract", "projection_group"},
	ActionTypeUpdateKV:            {"bucket", "key", "payload", "merge"},
	ActionTypeLifecycleTransition: {"workflow", "phase", "reason", "set"},
	ActionTypeLifecycleComplete:   {"workflow"},
	ActionTypeLifecycleFail:       {"workflow", "reason"},
}

// builtinSettings holds the values of the built-in types' body keys, so
// that a value of the wrong JSON type is refused at load. A key a type does
// not read is refused before this decode. A reconcile_predicates action's
// keys are read by decodeReconcile instead.
type builtinSettings struct {
	Subject    string         `json:"subject"`
	Predicate  string         `json:"predicate"`
	Object     string         `json:"object"`
	Properties map[string]any `json:"properties"`
	Bucket     string         `json:"bucket"`
	Key        string         `json:"key"`
	Payload    map[string]any `json:"payload"`
	Merge      bool           `json:"merge"`
	Workflow   string         `json:"workflow"`
	Phase      string         `json:"phase"`
	Reason     string         `json:"reason"`
	Set        map[string]any `json:"set"`
}

// builtinHandler checks and runs the actions of one built-in type.
type builtinHandler struct {
	actionType       string
	tripleWrites     bool
	lifecycleActions bool
	targets          *projectionTargetIndex // nil when the set holds no projection contracts
}

// Check refuses a body key that neither the core nor the type reads, naming
// the key, and a value of the wrong JSON type. A publish action's written
// subject passes checkPublishSubject; one a template starts may begin with
// "$", and is checked again once filled, when the action runs. A triple action is refused with
// triple writes off, and its predicate must be a declared literal; a
// lifecycle action is refused with lifecycle actions off. An
// update_kv action needs a bucket and a key, and a literal bucket must be one
// no framework component owns; a templated bucket is checked once it is
// filled, when the action runs. A reconcile_predicates action must name a
// reconcile-mode group of the set's projection contracts holding its
// predicate.
func (h builtinHandler) Check(a Action) error {
	if err := checkBodyKeys(h.actionType, a.Body, builtinBodyKeys[h.actionType]); err != nil {
		return err
	}
	if h.actionType == ActionTypeReconcilePredicates {
		return h.checkReconcile(a)
	}
	var settings builtinSettings
	if err := json.Unmarshal(a.Body, &settings); err != nil {
		return fmt.Errorf("%s action: %w", h.actionType, err)
	}
	switch h.actionType {
	case ActionTypePublish:
		subject := settings.Subject
		if hasAnyPrefix(subject, expression.SubstitutionPrefixes()) {
			// This "$" starts a token, which is gone once the subject is filled.
			subject = subject[1:]
		}
		if err := checkPublishSubject(subject); err != nil {
			return fmt.Errorf("publish action subject %q %w", settings.Subject, err)
		}
	case ActionTypeAddTriple, ActionTypeRemoveTriple, ActionTypeUpdateTriple:
		if !h.tripleWrites {
			return fmt.Errorf("%s action: %s: the handler set was built with triple writes off",
				h.actionType, noTripleWritesText)
		}
		if strings.Contains(settings.Predicate, "$") {
			return fmt.Errorf("%s action predicate %q must be a declared literal; a predicate is never substituted",
				h.actionType, settings.Predicate)
		}
		if err := vocabulary.RequireDeclaredPredicate(settings.Predicate); err != nil {
			return fmt.Errorf("%s action predicate: %w", h.actionType, err)
		}
	case ActionTypeLifecycleTransition, ActionTypeLifecycleComplete, ActionTypeLifecycleFail:
		if !h.lifecycleActions {
			return fmt.Errorf("%s action: %s: the handler set was built with lifecycle actions off",
				h.actionType, noLifecycleManagerText)
		}
	case ActionTypeUpdateKV:
		if settings.Bucket == "" {
			return errs.Classified(errs.ErrorInvalid, errors.New("update_kv action has no bucket"))
		}
		if settings.Key == "" {
			return errs.Classified(errs.ErrorInvalid, errors.New("update_kv action has no key"))
		}
		// A bucket holding "$" is a template, checked once Run has filled it.
		if !strings.Contains(settings.Bucket, "$") {
			if err := kvcatalog.CheckGenericWrite(settings.Bucket); err != nil {
				return fmt.Errorf("update_kv action bucket: %w", err)
			}
		}
		// A literal key fails the same way on every fire, so it is refused here.
		if !strings.Contains(settings.Key, "$") {
			if err := natsclient.ValidateKVLiteralKey(settings.Key); err != nil {
				return errs.Classified(errs.ErrorInvalid, fmt.Errorf("update_kv action key %q: %w", settings.Key, err))
			}
		}
	}
	return nil
}

// checkBodyKeys refuses a key of an actionType action's body that is
// neither a core key nor in typeKeys. Keys match exactly as written, and the first refused key in
// sorted order is named, so the error is the same on every run.
func checkBodyKeys(actionType string, body json.RawMessage, typeKeys []string) error {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		return fmt.Errorf("action body: %w", err)
	}
	read := make(map[string]bool, len(coreActionKeys)+len(typeKeys))
	for _, key := range append(append([]string(nil), coreActionKeys...), typeKeys...) {
		read[key] = true
	}
	names := make([]string, 0, len(keys))
	for key := range keys {
		names = append(names, key)
	}
	sort.Strings(names)
	for _, key := range names {
		if !read[key] {
			return fmt.Errorf("action body key %q is not read by %s actions", key, actionType)
		}
	}
	return nil
}

// checkPublishSubject says why no rule may publish to subject, or returns nil.
// The error reads on from the subject, which the caller names. Refused are a
// subject that
//
//   - is empty, which names nowhere to send;
//   - has an empty part: nats-server 2.15.4 takes a core message on such a
//     subject and delivers it to nobody, with no error;
//   - starts with "$": NATS reserves these by convention, and stores a message
//     sent to `$KV.<bucket>.`, `$O.<bucket>.` or, with a JetStream domain,
//     `$JS.<domain>.API.$KV.<bucket>.` in that bucket, whoever owns it;
//   - is a graph change request, whose refusal a publish never hears, and which
//     would write the graph with triple writes off;
//   - is a deadline timer's: the stream keeps one message for each subject, so
//     the message would replace a pending timer and that deadline never fire;
//   - is in the family reserved for typed user replies.
//
// What the server does with these subjects is what 2.15.4 was seen to do, not
// a promise about other versions.
func checkPublishSubject(subject string) error {
	if subject == "" {
		return errors.New("is empty")
	}
	if slices.Contains(strings.Split(subject, "."), "") {
		return errors.New("has an empty part; a core NATS message sent to it can be lost with no error")
	}
	if strings.HasPrefix(subject, "$") {
		return errors.New(`starts with "$", which NATS reserves for its own subjects, storage buckets among them; ` +
			"write a bucket with update_kv")
	}
	for _, family := range []string{
		reservedUserResponseSubjectFamily, graphmutation.SubjectFamily, deadlineSubjectRoot + ".>",
	} {
		if subjectMatches(family, subject) {
			return fmt.Errorf("is in the reserved family %q", family)
		}
	}
	return nil
}
