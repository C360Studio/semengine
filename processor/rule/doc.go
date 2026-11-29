// Package rule holds rule definitions and the one step that checks them
// before they run.
//
// # Definitions
//
// A Definition is one rule as an author writes it in JSON: an ID, a type
// (`expression`, or `cron`), conditions combined by `logic`, the entity
// pattern it watches, and lists of actions to run when its conditions start
// to match (`on_enter`), stop matching (`on_exit`), keep matching
// (`while_true`) or still match after a restart (`on_recovery`). A cron rule
// lists its actions under `actions`.
//
// DecodeDefinition is the one decode of a rule's JSON, used for every source:
// a rules file, an inline rule in a processor's configuration, a stored rule.
// It refuses a key the rule, its entity config or a condition does not
// declare, a declared key spelt with another case (`"Field"` for
// `"field"`), and a key repeated in any object, so a typo or a stray copy
// fails instead of being ignored or silently winning. An absent `enabled`
// means enabled, an absent `logic` means `and`, and an absent condition
// `required` means not required.
//
// # Actions
//
// An Action keeps its JSON object as written in Body; the action's type,
// `when` guard, `id` and `max_iterations` are copies the decode fills from
// it. Every other key belongs to the handler of the action's type, which
// reads Body itself, so a product's action type gets its settings untouched.
// Build an action by decoding its JSON, never as a Go literal.
//
// An ActionHandler checks and runs the actions of one type. NewHandlers
// builds the handler set: the nine built-in types (ActionTypePublish and the
// others) plus a product's own, refusing a product type that reuses a
// built-in name, with the settings in HandlerConfig. A built-in handler
// refuses a body key its type does not read, a `publish` subject in the
// reserved `user.response.>` family, a triple predicate that is substituted
// or not declared, and, with triple writes off, any triple action.
//
// When a rule fires, its action runs through the handler for its type:
// Check ran at load, and Run now gets the action, the execution context of
// that firing and an Outputs, bound to the rule, through which it publishes
// and adds triples. All nine built-in types run. Each built-in fills its
// templates in one read and fails, naming the setting and the token, when a
// token does not fill, before anything is sent.
// The triple actions write through graph-ingest with source `rule_engine`: a
// remove clears only what rules wrote, and fails when the predicate holds only
// another writer's statements; an update leaves one rule statement beside
// other writers'. `update_kv` writes a JSON document into a bucket that
// exists and that no framework component owns, at a valid key. A
// `reconcile_predicates` action names a reconcile-mode group of the rule
// pack's projection contracts, and a set NewHandlers builds holds none, so
// Load refuses every reconcile action in it; the rule processor builds the
// set with its pack's contracts. A reconcile retries a conflict that
// committed nothing, five attempts in all. The three `lifecycle_*` actions
// move the firing entity through the lifecycle manager, and need
// HandlerConfig.LifecycleActions: Load refuses them with it off. A handler's
// error comes back wrapped, naming the rule and the type, so errors.As still
// finds a *DenyVerdict. docs/actions.md is the rule author's guide to each
// action.
//
// An action's `max_iterations` is its firing cap: the most times the rule
// processor that runs rules may fire it for one rule and entity match
// (absent means 3, 0 means no cap). Load checks the value and works out the
// key that count is kept under: the action's `id`, or, without one, a hash of
// the rule ID, the type and the body in canonical form, so any edit to the
// action gives a new key while reformatting its file does not.
//
// # Loading
//
// Load checks a definition against a handler set and returns the Rule ready
// to run, or refuses it. It checks disabled rules the same way, so a broken
// rule cannot wait, switched off, until someone enables it. A field in a
// rule condition and in an action's `when` gets the same check: it starts
// with `$` (`$message.`, `$state.` and the like) or is a declared predicate
// that is not rule-opaque, as a rule-opaque predicate holds private content
// no rule may match on. An expression rule's condition reads only what its
// path has: with no `entity.pattern` the rule runs on messages and may not
// name `$entity.` in a field or value, and with one it runs on entities and
// may not name `$message.`. A refusal is
// classified invalid and names the rule ID, the source, the position (such as
// `on_enter[1].when[0]`) and the cause:
//
//	handlers, err := rule.NewHandlers(productHandlers, rule.HandlerConfig{TripleWrites: true})
//	if err != nil {
//	    return err
//	}
//	def, err := rule.DecodeDefinition(data, path)
//	if err != nil {
//	    return err
//	}
//	loaded, err := rule.Load(def, path, handlers)
//	if err != nil {
//	    return err
//	}
//
// Nothing in this package fires a rule yet: the code that watches entities
// and messages, decides that a rule's conditions changed and runs its actions
// is the rule processor, which is not here. Load is where a rule source
// checks its rules before any of them fires. An enabled cron rule is refused,
// as nothing yet fires one on its schedule.
package rule
