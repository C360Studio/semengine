//go:build integration

package config

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/probe"
)

// TestCreateStream_DuplicatesWindow verifies the duplicate-detection window
// plumbs from StreamConfig.Duplicates into the JetStream stream, that an
// explicit window change is applied to an existing stream, and that an unset
// window preserves the existing one rather than resetting it to the server
// default (ADR-055 §5).
func TestCreateStream_DuplicatesWindow(t *testing.T) {
	client := fixtureClient(t)
	sm := NewStreamsManager(client, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()

	js, err := client.JetStream()
	require.NoError(t, err)

	const name = "DUPWINDOW"
	windowOf := func() time.Duration {
		stream, serr := js.Stream(ctx, name)
		require.NoError(t, serr)
		info, ierr := stream.Info(ctx)
		require.NoError(t, ierr)
		return info.Config.Duplicates
	}

	// Bounds are complete throughout: an ordinary stream owes a finite max_age,
	// a finite max_bytes, and a discard policy, and this test is about the
	// duplicate-detection window rather than that contract.
	dupStream := func(window string) streamDeclaration {
		return streamDeclaration{
			name:   name,
			source: "test",
			cfg: StreamConfig{
				Subjects:   []string{"dupwindow.>"},
				Storage:    "memory",
				MaxAge:     "24h",
				MaxBytes:   1024 * 1024,
				Discard:    StreamDiscardOld,
				Duplicates: window,
			},
		}
	}

	// 1. Create with an explicit 30m window.
	require.NoError(t, sm.createStream(ctx, dupStream("30m")))
	assert.Equal(t, 30*time.Minute, windowOf(), "explicit window must plumb through to the stream")

	// 2. Re-create with a different explicit window → applied via UpdateStream.
	require.NoError(t, sm.createStream(ctx, dupStream("1h")))
	assert.Equal(t, time.Hour, windowOf(), "explicit window drift must be applied")

	// 3. Re-create with NO window set → existing window preserved, not reset.
	require.NoError(t, sm.createStream(ctx, dupStream("")))
	assert.Equal(t, time.Hour, windowOf(),
		"unset window must preserve the existing window, not reset to the server default")
}

// TestCreateStream_DuplicatesWindow_ClampedToMaxAge verifies that createStream
// clamps a window larger than MaxAge client-side, so the stream is created
// rather than boot aborting. That the server would clamp such a window itself
// is not promised (no probe here), so the clamp does not rely on it.
func TestCreateStream_DuplicatesWindow_ClampedToMaxAge(t *testing.T) {
	client := fixtureClient(t)
	sm := NewStreamsManager(client, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()

	require.NoError(t, sm.createStream(ctx, streamDeclaration{
		name:   "DUPCLAMP",
		source: "test",
		cfg: StreamConfig{
			Subjects:   []string{"dupclamp.>"},
			Storage:    "memory",
			MaxAge:     "5m",
			MaxBytes:   1024 * 1024,
			Discard:    StreamDiscardOld,
			Duplicates: "30m", // larger than MaxAge → must clamp, not reject
		},
	}), "a window larger than max_age must clamp, not fail stream creation")

	js, err := client.JetStream()
	require.NoError(t, err)
	stream, err := js.Stream(ctx, "DUPCLAMP")
	require.NoError(t, err)
	info, err := stream.Info(ctx)
	require.NoError(t, err)
	assert.Equal(t, 5*time.Minute, info.Config.Duplicates, "window must be clamped to max_age")
	assert.Equal(t, 5*time.Minute, info.Config.MaxAge)
}

// TestCreateStream_DuplicatesWindow_InvalidKeepsExistingWindow verifies that a
// malformed window is refused and leaves the window of a stream that exists as
// it was, rather than cutting it to the server's default.
func TestCreateStream_DuplicatesWindow_InvalidKeepsExistingWindow(t *testing.T) {
	client := fixtureClient(t)
	sm := NewStreamsManager(client, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
	defer cancel()

	declare := func(window string) streamDeclaration {
		return streamDeclaration{
			name:   "DUPBAD",
			source: "test",
			cfg: StreamConfig{
				Subjects:   []string{"dupbad.>"},
				Storage:    "memory",
				MaxAge:     "24h",
				MaxBytes:   1024 * 1024,
				Discard:    StreamDiscardOld,
				Duplicates: window,
			},
		}
	}
	require.NoError(t, sm.createStream(ctx, declare("30m")))

	require.ErrorContains(t, sm.createStream(ctx, declare("not-a-duration")), `duplicates "not-a-duration"`)

	js, err := client.JetStream()
	require.NoError(t, err)
	stream, err := js.Stream(ctx, "DUPBAD")
	require.NoError(t, err)
	info, err := stream.Info(ctx)
	require.NoError(t, err)
	assert.Equal(t, 30*time.Minute, info.Config.Duplicates, "a refused window must not change the stream")
}

// TestEnsureStreams_ZeroDuplicatesKeepsLiveWindow: a zero window leaves the choice to the server for a new
// stream, and leaves the window of one that exists as it is, so no boot finds a difference in it.
func TestEnsureStreams_ZeroDuplicatesKeepsLiveWindow(t *testing.T) {
	declare := func(maxAge, window string) *Config {
		entry := agedEntry(maxAge, "work.>")
		entry.Duplicates = window
		return streamsConfig(StreamConfigs{"WORK": entry})
	}

	for _, window := range []string{"0s", "0", "0d"} {
		t.Run("an existing stream, "+window, func(t *testing.T) {
			sm, js, ctx, logs := driftTestManager(t)
			require.NoError(t, sm.EnsureStreams(ctx, declare("24h", "1h")))
			require.Equal(t, time.Hour, liveStreamConfig(t, js, ctx, "WORK").Duplicates)

			require.NoError(t, sm.EnsureStreams(ctx, declare("24h", window)))
			assert.Equal(t, time.Hour, liveStreamConfig(t, js, ctx, "WORK").Duplicates)
			assert.Empty(t, reconciled(logs, "WORK"))

			require.NoError(t, sm.EnsureStreams(ctx, declare("48h", window)))
			live := liveStreamConfig(t, js, ctx, "WORK")
			assert.Equal(t, 48*time.Hour, live.MaxAge, "the entry's bound is applied")
			assert.Equal(t, time.Hour, live.Duplicates)
			lines := reconciled(logs, "WORK")
			require.Len(t, lines, 1)
			assert.NotContains(t, lines[0], "duplicates")

			require.NoError(t, sm.EnsureStreams(ctx, declare("48h", "2m")))
			assert.Equal(t, 2*time.Minute, liveStreamConfig(t, js, ctx, "WORK").Duplicates, "a window that is set is applied")
		})
	}

	t.Run("a stream created from the entry", func(t *testing.T) {
		sm, js, ctx, logs := driftTestManager(t)
		require.NoError(t, sm.EnsureStreams(ctx, declare("24h", "0s")))
		chosen := liveStreamConfig(t, js, ctx, "WORK").Duplicates
		require.Positive(t, chosen, "the server chooses a window")

		require.NoError(t, sm.EnsureStreams(ctx, declare("24h", "0s")))
		assert.Equal(t, chosen, liveStreamConfig(t, js, ctx, "WORK").Duplicates)
		assert.Empty(t, reconciled(logs, "WORK"))
	})
}
