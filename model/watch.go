package model

import (
	"context"
	"errors"
)

// Watcher is the minimal surface model.Watch needs to subscribe to KV-
// driven registry updates. SemEngine's config.Manager satisfies it via
// WatchModelRegistry(). External consumers can adapt other config
// sources by implementing the same one-method interface.
//
// The returned channel may emit nil — callers should guard their apply
// callback if they expect a non-nil registry at all times.
type Watcher interface {
	WatchModelRegistry() <-chan *Registry
}

// Watch keeps a caller-owned *Registry pointer in sync with KV-driven
// model_registry changes. It blocks the calling goroutine, calling apply
// for every new *Registry. It returns ctx.Err() when ctx ends and nil when
// the watcher's channel closes; its return is the join. Run it on a
// goroutine the caller waits for:
//
//	var holder atomic.Pointer[model.Registry]
//	holder.Store(initialRegistry)
//
//	ctx, cancel := context.WithCancel(parent)
//	var wg sync.WaitGroup
//	var watchErr error
//	wg.Go(func() { watchErr = model.Watch(ctx, cfgMgr, holder.Store) })
//	// ... use holder.Load() ...
//	cancel()
//	wg.Wait() // Watch has returned; watchErr is context.Canceled
//
// This exists for external library consumers that maintain their own
// *Registry alongside the SemEngine runtime. Components in a composition
// don't use it: every component receives the model registry selected at
// boot in Dependencies.ModelRegistry, and a later model_registry write
// takes a process restart.
//
// A nil ctx, watcher or apply is refused with an error before the watcher
// is asked for its channel.
func Watch(ctx context.Context, watcher Watcher, apply func(*Registry)) error {
	switch {
	case ctx == nil:
		return errors.New("model.Watch: nil context")
	case watcher == nil:
		return errors.New("model.Watch: nil watcher")
	case apply == nil:
		return errors.New("model.Watch: nil apply")
	}
	ch := watcher.WatchModelRegistry()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case reg, ok := <-ch:
			if !ok {
				return nil
			}
			apply(reg)
		}
	}
}
