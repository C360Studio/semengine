package natsclient

import (
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// Run with -race. Public status polling should be safe during public Close.
func TestReviewerGetStatusConcurrentClose(t *testing.T) {
	c := newHourDrainClient(t, embeddedServerURL(t))
	require.NoError(t, c.Connect(t.Context()))
	closeInCleanup(t, c)
	started, done := make(chan struct{}), make(chan struct{})
	var stop atomic.Bool
	go func() {
		defer close(done)
		close(started)
		for !stop.Load() {
			_ = c.GetStatus()
		}
	}()
	<-started
	err := c.Close(t.Context())
	stop.Store(true)
	<-done
	require.NoError(t, err)
}
