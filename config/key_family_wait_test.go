package config

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
)

// noSequence reads every family's last sequence as 0.
func noSequence(context.Context, *KeyFamily) (uint64, error) { return 0, nil }

// spec: config-manager / A key family's owner can wait for a complete initial set
//
// Scenario "A watch lost before completion": a caller waits while the
// family's watch ends before its marker; the caller is released with an
// error. A Manager that stops before the marker releases it the same way.
func TestKeyFamilyWaitInitialWatchLost(t *testing.T) {
	t.Run("the watch ends", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			cm, family, _ := newWatchLostManager(t)
			waited := make(chan error, 1)
			go func() { waited <- family.WaitInitial(t.Context()) }()
			synctest.Wait() // the caller is waiting
			cm.processFamily(t.Context(), family, newEndedWatcher(), 0, noSequence)
			err := <-waited
			require.Error(t, err)
			require.Contains(t, err.Error(), "ended before")
		})
	})
	t.Run("the Manager stops", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			cm, family, _ := newWatchLostManager(t)
			waited := make(chan error, 1)
			go func() { waited <- family.WaitInitial(t.Context()) }()
			synctest.Wait() // the caller is waiting
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			cm.processFamily(ctx, family, openWatcher{updates: make(chan jetstream.KeyValueEntry)}, 0, noSequence)
			err := <-waited
			require.Error(t, err)
			require.Contains(t, err.Error(), "stopped before")
		})
	})
}

// openWatcher is a watch that has delivered nothing yet.
type openWatcher struct{ updates chan jetstream.KeyValueEntry }

func (w openWatcher) Updates() <-chan jetstream.KeyValueEntry { return w.updates }
func (w openWatcher) Stop() error                             { return nil }

// WaitInitial refuses a nil context, and returns its context's error when the
// context ends first.
func TestKeyFamilyWaitInitialHonoursItsContext(t *testing.T) {
	family, err := NewKeyFamily("rules", func(KeyFamilyEntry) {})
	require.NoError(t, err)
	require.Error(t, family.WaitInitial(nil)) //nolint:staticcheck // a nil context is the input under test
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, family.WaitInitial(ctx), context.Canceled)
}
