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
// refuses a body key its type does not read, a `publish` subject no
// rule may send to (one that starts with `$`, such as a storage bucket's,
// unless a template starts it; one in `graph.mutation.>`, `user.response.>`
// or `rule-deadline.>`; or one that is empty or has an empty part), a triple
// predicate that is substituted or not declared, and, with triple writes off,
// any triple action.
// A publish checks its subject again once it is filled.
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
// committed nothing, five attempts in all. A graph write graph-ingest did not
// take, as during its restart, waits and is sent again for a limited time. The three `lifecycle_*` actions
// move the firing entity through the lifecycle manager, and need
// HandlerConfig.LifecycleActions: Load refuses them with it off. A handler's
// error comes back wrapped, naming the rule and the type, so errors.As still
// finds a *DenyVerdict. docs/actions.md is the rule author's guide to each
// action.
//
// An action's `max_iterations` is its firing cap: the most times it is
// attempted for one rule and key (absent means 3, 0 means no cap). A failed
// attempt counts and the count never resets. Load checks the value and works
// out the key that count is kept under: the action's `id`, or, without one,
// a hash of the rule ID, the type and the body in canonical form, so any edit
// to the action gives a new key while reformatting its file does not.
//
// # Firing and state
//
// A loaded rule fires through the package's unexported evaluation, which an
// input of the rule processor calls. It reads the rule's stored record for the key (an
// entity ID, or a message's key), decides from the match and the record
// whether the rule entered, exited or kept matching, runs the list that
// selects, and saves the record once, after the actions. The cooldown,
// `fire_every_n_events` and each action's cap are kept in that record, per
// rule and key, so they survive a restart; a cooldown holds back entries and
// `while_true`, never an exit or a recovery. A failed action is logged and
// counted and the list goes on, a deny stops it, and a skip at a cap is
// counted and written to the entity as a `rule.action.capped` statement.
// An action runs at least once: a failed save lets the next evaluation run
// it again. docs/state-tracking.md describes the record and each gate.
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
// may not name `$message.`, in a condition or in an action's `when`. A `when`
// reads only `$state.iteration` and `$state.max_iterations` of the `$state.`
// fields, and a `cooldown` is a duration of zero or more, for every rule
// type. A refusal is classified invalid and names the rule ID, the source, the position (such as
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
// # The rule processor
//
// Register and RegisterWith register the rule processor, which builds a rule
// pack from its configuration: it reads each rules file once, checks every
// rule with Load, disabled ones included, and refuses what cannot run. Its
// Start opens the RULE_STATE bucket, where the evaluation keeps its records
// under `<pack ID>.<rule ID>.<entity key>`, and builds the executor that
// runs actions; its collectors register on the component's metrics registry.
// docs/configuration.md and docs/operations.md describe both.
//
// The processor reads messages from its nats and jetstream input ports,
// evaluates every enabled rule without an entity pattern for each, and
// settles each jetstream message once by what its rules did. With a
// kv-watch input of ENTITY_STATES it follows the stored graph, keys only,
// and evaluates every enabled rule whose entity pattern matches each entity
// written or deleted, over the entity read when its rules run;
// docs/entity-watching.md describes it. An enabled entity rule with no such
// input is refused. An entity rule with a deadline runs its on_deadline list
// once its condition has held for an entity that long: an entry publishes a
// NATS scheduled message to the RULE_DEADLINES stream before its actions run
// and records the entity revision and due time, and the firing runs the list
// only when the rule's record still holds that pending deadline;
// docs/deadlines.md describes it. An enabled cron rule needs no input: the processor starts
// one in-memory timer at Start, with an entry per enabled cron rule, and
// stops it first in Stop. Each tick runs the rule's actions through the same
// firing step as any rule, then saves the rule's one record in RULE_STATE,
// which keeps its cooldown, count and last handled tick across a restart. At
// Start the processor reports, and never runs, the ticks that fell while it
// was stopped. Run one copy of a pack that holds cron rules.
// docs/configuration.md and docs/operations.md describe both.
//
// # Changing rules while it runs
//
// Processor.Rules returns a copy of the live rule set, and
// Processor.ApplyRules replaces it, before Start or while the processor runs,
// checking the whole list as construction does and either making it the live
// set or changing nothing. Work already accepted finishes with the rules it
// started with, and a change reads and writes no record. The first enabled
// cron rule applied to a running processor starts the timer.
// semengine_rule_reloads_total counts each attempt as applied or refused.
//
// A ConfigManager applies the rules stored in the configuration bucket for one
// pack, under "rules.<pack_id>.<id>", to the processor that runs the pack; a
// program builds one for each pack that reloads. Register its KeyFamily with
// the configuration manager, call its Start after the configuration manager's and
// before the processor's, and stop it before the processor.
// docs/examples.md shows both.
package rule
