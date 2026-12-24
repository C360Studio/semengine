package config

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/nats-io/nats.go/jetstream"
)

// ManagerOption configures a Manager at construction.
type ManagerOption func(*Manager)

// WithKeyFamily registers a key family whose owner is not the Manager.
//
// The Manager is the configuration bucket's only acquirer, and the bucket's
// name is derived from the deployment's declared authority pair, which only
// the Manager holds. A second writer therefore cannot find the bucket on its
// own. It registers its key family here and reaches the bucket through the
// family instead.
func WithKeyFamily(family *KeyFamily) ManagerOption {
	return func(cm *Manager) {
		cm.families = append(cm.families, family)
	}
}

// KeyFamilyOperation says what happened to one family entry.
type KeyFamilyOperation uint8

const (
	// KeyFamilyPut is a created or updated entry.
	KeyFamilyPut KeyFamilyOperation = iota + 1
	// KeyFamilyDelete is a deleted or purged entry.
	KeyFamilyDelete
)

// KeyFamilyEntry is one entry of a key family, delivered to its handler.
type KeyFamilyEntry struct {
	// Name is the member name: the key with "<prefix>." removed. It is not
	// checked: a key written outside the family can hold a name the family's
	// own calls refuse, such as one over natsclient.MaxKVLiteralTokenBytes.
	Name string
	// Value is the entry's value. It is empty for a delete.
	Value []byte
	// Operation says whether the entry was put or deleted.
	Operation KeyFamilyOperation
	// Initial is true for an entry that was present when the watch opened.
	Initial bool
}

// errFamilyNotRegistered is returned by a family used before any Manager's
// Start bound it.
var errFamilyNotRegistered = errors.New(
	"key family has no configuration bucket yet: it is bound by the Start of the config manager it was registered with")

// KeyFamily is the family of keys "<prefix>.<name>" in the configuration
// bucket, together with the handler that receives the family's entries.
//
// Its reads and writes are scoped to the family's "<prefix>." keys, and
// NewConfigManager refuses a family whose prefix begins with one of the
// Manager's own first tokens, so a holder cannot reach the identity record or
// any other key the Manager owns, and never learns the bucket's name. The one
// read outside the prefix is ParentNames. They return the not-acquired error until a Manager that
// registered the family has started successfully.
type KeyFamily struct {
	prefix string
	handle func(KeyFamilyEntry)

	mu     sync.RWMutex
	store  *natsclient.KVStore
	logger *slog.Logger // the binding Manager's, for Names' skipped keys

	// initialDone closes once the family's initial set is settled (endInitial),
	// initialErr nil when it is complete; settled once, by the first call.
	initialDone chan struct{}
	initialOnce sync.Once
	initialErr  error
}

// NewKeyFamily builds a family for the keys "<prefix>.<name>".
//
// prefix is one NATS KV literal key of one or more tokens
// (natsclient.ValidateKVLiteralKey), such as "rules.semteams", of at most 511
// bytes and 63 tokens. That leaves room for the longest member name, so the
// family's watch filter and every member's key are valid. Every member
// name is one literal token (natsclient.ValidateKVLiteralToken): the family's
// watch is "<prefix>.*", which matches exactly one token after the prefix, so
// a member name holding a "." would be stored but never delivered. For the
// same reason a family "rules" and a family "rules.a" do not overlap.
//
// handle runs on the Manager's watch goroutine, in delivery order, and MUST
// NOT block: the Manager's Stop waits for that goroutine. A handler that has
// real work to do should signal a goroutine it owns.
func NewKeyFamily(prefix string, handle func(KeyFamilyEntry)) (*KeyFamily, error) {
	// The longest member's key has as many tokens as the watch filter and more
	// bytes, so when it is valid the filter is too.
	longest := prefix + "." + strings.Repeat("n", natsclient.MaxKVLiteralTokenBytes)
	if err := natsclient.ValidateKVLiteralKey(longest); err != nil {
		return nil, errs.WrapInvalid(err, "KeyFamily", "NewKeyFamily",
			fmt.Sprintf("key family prefix %q must be a KV literal key of at most %d bytes and %d tokens, to leave room for a member name",
				prefix, natsclient.MaxKVLiteralKeyBytes-natsclient.MaxKVLiteralTokenBytes-1, natsclient.MaxKVLiteralKeyTokens-1))
	}
	if handle == nil {
		return nil, errs.WrapInvalid(errs.ErrInvalidConfig, "KeyFamily", "NewKeyFamily",
			"key family handler cannot be nil")
	}
	return &KeyFamily{prefix: prefix, handle: handle, initialDone: make(chan struct{})}, nil
}

// WaitInitial waits until the family's initial set has reached its handler
// complete and returns nil, or returns why it cannot. Complete means the
// handler has received every entry up to the watch's end-of-snapshot marker,
// and the family's last stream sequence, read again then, equals the one
// read before the watch opened: no family write landed in between, so
// applying the initial entries in order yields the family's state at that
// sequence. When the two differ, a write to the family ran while the process
// started, and WaitInitial returns an error naming both sequences; a restart
// takes a fresh snapshot. It returns an error too when the watch ends, the
// second read fails, or the Manager stops before the marker. An empty family
// completes. The answer is settled once, the first time, for every caller.
// ctx bounds the wait; a nil ctx is refused.
//
// Not covered: messages removed from the bucket's stream outside the KV API
// (`nats stream purge`, `nats stream rmm`), which change the family without
// a new sequence.
func (f *KeyFamily) WaitInitial(ctx context.Context) error {
	if err := requireContext(ctx, "WaitInitial"); err != nil {
		return err
	}
	select {
	case <-f.initialDone:
		// Written before initialDone closed, so the close orders this read.
		return f.initialErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// endInitial settles the family's initial set with err, nil for complete.
// Only the first call counts.
func (f *KeyFamily) endInitial(err error) {
	f.initialOnce.Do(func() {
		f.initialErr = err
		close(f.initialDone)
	})
}

// familySequence reads a family's last stream sequence in the configuration
// bucket's stream, 0 when the family has no message.
type familySequence func(ctx context.Context, family *KeyFamily) (uint64, error)

// checkInitial settles a family's initial set at its watch's marker: complete
// when the family's last sequence, read now, is before, the one read before
// the watch opened.
func checkInitial(ctx context.Context, family *KeyFamily, before uint64, last familySequence) error {
	after, err := last(ctx, family)
	if err != nil {
		return errs.WrapTransient(err, "KeyFamily", "WaitInitial",
			fmt.Sprintf("read key family %q's last sequence after its initial entries", family.prefix))
	}
	if after != before {
		return errs.WrapTransient(fmt.Errorf(
			"key family %q changed while its initial entries were read (its last sequence was %d before the watch opened and %d after its initial entries): a write to it ran while the process started; restart the process to read it again",
			family.prefix, before, after), "KeyFamily", "WaitInitial", "initial entries")
	}
	return nil
}

// pattern is the watch pattern for the family's single-token members.
func (f *KeyFamily) pattern() string { return f.prefix + ".*" }

// key validates one member name and returns its complete key. A name is a
// member only if it is one KV literal token, the set pattern() watches.
func (f *KeyFamily) key(name string) (string, error) {
	if err := natsclient.ValidateKVLiteralToken(name); err != nil {
		return "", errs.WrapInvalid(err, "KeyFamily", "key",
			fmt.Sprintf("member name %q must be one KV literal token", name))
	}
	key := f.prefix + "." + name
	if err := natsclient.ValidateKVLiteralKey(key); err != nil {
		return "", errs.WrapInvalid(err, "KeyFamily", "key", fmt.Sprintf("member key %q is not a KV literal key", key))
	}
	return key, nil
}

// requireContext refuses a nil context at an exported boundary, before any
// store access: KVStore derives its operation timeout from the context and
// panics on nil.
func requireContext(ctx context.Context, method string) error {
	if ctx == nil {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "KeyFamily", method, "context cannot be nil")
	}
	return nil
}

// member validates the context and the name, then returns the bound store and
// the member's key. Validation precedes the binding check so an invalid call
// is refused the same way before and after Start.
func (f *KeyFamily) member(ctx context.Context, method, name string) (*natsclient.KVStore, string, error) {
	if err := requireContext(ctx, method); err != nil {
		return nil, "", err
	}
	key, err := f.key(name)
	if err != nil {
		return nil, "", err
	}
	store, err := f.bound()
	if err != nil {
		return nil, "", err
	}
	return store, key, nil
}

func (f *KeyFamily) bind(store *natsclient.KVStore, logger *slog.Logger) {
	f.mu.Lock()
	f.store = store
	f.logger = logger
	f.mu.Unlock()
}

func (f *KeyFamily) bound() (*natsclient.KVStore, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.store == nil {
		return nil, errFamilyNotRegistered
	}
	return f.store, nil
}

// Get returns the value of one member, or natsclient.ErrKVKeyNotFound.
func (f *KeyFamily) Get(ctx context.Context, name string) ([]byte, error) {
	store, key, err := f.member(ctx, "Get", name)
	if err != nil {
		return nil, err
	}
	entry, err := store.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	return entry.Value, nil
}

// Put writes one member unconditionally.
func (f *KeyFamily) Put(ctx context.Context, name string, value []byte) error {
	store, key, err := f.member(ctx, "Put", name)
	if err != nil {
		return err
	}
	_, err = store.Put(ctx, key, value)
	return err
}

// Create writes one member only if it is absent, or returns
// natsclient.ErrKVKeyExists.
func (f *KeyFamily) Create(ctx context.Context, name string, value []byte) error {
	store, key, err := f.member(ctx, "Create", name)
	if err != nil {
		return err
	}
	_, err = store.Create(ctx, key, value)
	return err
}

// Delete removes one member.
func (f *KeyFamily) Delete(ctx context.Context, name string) error {
	store, key, err := f.member(ctx, "Delete", name)
	if err != nil {
		return err
	}
	return store.Delete(ctx, key)
}

// Names lists the family's current member names. A key under "<prefix>."
// with more than one token after it is not a member, because the family's
// watch never delivers it, so Names omits it too, and logs a Warn naming it.
func (f *KeyFamily) Names(ctx context.Context) ([]string, error) {
	if err := requireContext(ctx, "Names"); err != nil {
		return nil, err
	}
	store, err := f.bound()
	if err != nil {
		return nil, err
	}
	keys, err := store.Keys(ctx)
	if err != nil {
		return nil, err
	}
	f.mu.RLock()
	logger := f.logger
	f.mu.RUnlock()
	prefix := f.prefix + "."
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		name, ok := strings.CutPrefix(key, prefix)
		if !ok {
			continue
		}
		if err := natsclient.ValidateKVLiteralToken(name); err != nil {
			// Declared skip, log-only: this family's own writes refuse such a key,
			// so it is a member of a family registered under a longer prefix or an
			// out-of-band write. The skip is re-evaluated on every listing, so the
			// Warn repeats while the key exists, and this package has no metrics
			// surface to count it on.
			logger.Warn("Configuration key under a key family is not a member; skipped",
				"key", key, "family", f.prefix,
				"reason", "a member is one KV literal token after the prefix; the family's watch never delivers this key",
				"error", err)
			continue
		}
		names = append(names, name)
	}
	return names, nil
}

// ParentNames lists, sorted, the names of the current keys exactly one token
// below the prefix's parent: for the prefix "rules.a", the x of each key
// "rules.x". Such a key belongs to no family beside this one, so an owner that
// moved its members under a longer prefix finds the ones left behind. It reads
// no value. It refuses a nil ctx, and a one-token prefix, which has no parent.
func (f *KeyFamily) ParentNames(ctx context.Context) ([]string, error) {
	if err := requireContext(ctx, "ParentNames"); err != nil {
		return nil, err
	}
	last := strings.LastIndexByte(f.prefix, '.')
	if last < 0 {
		return nil, errs.WrapInvalid(fmt.Errorf("key family prefix %q has one token, so no parent", f.prefix),
			"KeyFamily", "ParentNames", "find the parent prefix")
	}
	store, err := f.bound()
	if err != nil {
		return nil, err
	}
	parent := f.prefix[:last+1]
	names, err := store.KeysByFilter(ctx, parent+"*")
	if err != nil {
		return nil, err
	}
	for i, key := range names {
		names[i] = strings.TrimPrefix(key, parent)
	}
	slices.Sort(names)
	return names, nil
}

// processFamily delivers one family's watch to its handler until Stop ends the
// run context or stops the watch; a watch that ends otherwise is lost
// (watchEnded). Entries before the watch's nil marker are the snapshot
// present when it opened. At the marker it settles the family's initial set
// (checkInitial, before being the family's last sequence read before the
// watch opened); a watch or run context that ends before the marker settles
// it with an error.
func (cm *Manager) processFamily(ctx context.Context, family *KeyFamily, watcher jetstream.KeyWatcher, before uint64,
	last familySequence,
) {
	prefix := family.prefix + "."
	initial := true
	for {
		select {
		case <-ctx.Done():
			family.endInitial(errInitialStopped(family))
			return
		case entry, ok := <-watcher.Updates():
			if !ok {
				cm.watchEnded(ctx, family.prefix)
				family.endInitial(errs.WrapTransient(fmt.Errorf(
					"the watch of key family %q ended before its initial entries were complete", family.prefix),
					"KeyFamily", "WaitInitial", "initial entries"))
				return
			}
			if entry == nil {
				if initial {
					initial = false
					family.endInitial(checkInitial(ctx, family, before, last))
				}
				continue
			}
			if ctx.Err() != nil {
				return
			}
			delivered := KeyFamilyEntry{
				Name:      strings.TrimPrefix(entry.Key(), prefix),
				Operation: KeyFamilyPut,
				Initial:   initial,
			}
			switch entry.Operation() {
			case jetstream.KeyValueDelete, jetstream.KeyValuePurge:
				delivered.Operation = KeyFamilyDelete
			default:
				delivered.Value = entry.Value()
			}
			family.handle(delivered)
		}
	}
}

// errInitialStopped is the initial-set error of a family whose Manager
// stopped, or whose Start failed, before the family's marker.
func errInitialStopped(family *KeyFamily) error {
	return errs.WrapTransient(fmt.Errorf(
		"the config manager stopped before key family %q's initial entries were complete", family.prefix),
		"KeyFamily", "WaitInitial", "initial entries")
}
