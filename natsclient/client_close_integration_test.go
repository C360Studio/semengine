//go:build integration

package natsclient

import (
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

func TestIntegration_ClientCloseWaitsForNativeDrain(t *testing.T) {
	// The client's own, for its hour drain timeout: at the 30 s default a drain that never finished
	// would end on that timer, and Close would fail late instead of hanging. Its other options are
	// openFixtureClient's, so connection setup keeps the fixture's timeout.
	client := newHourDrainClient(t, shared.Reset(t), WithTimeout(fixtureClientTimeout), WithMaxReconnects(0))
	require.NoError(t, client.Connect(t.Context()))
	closeInCleanup(t, client)
	conn := client.conn

	handlerStarted := make(chan struct{})
	runClientOperation := make(chan struct{})
	clientOperationDone := make(chan error, 1)
	releaseHandler := make(chan struct{})
	handlerDone := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(releaseHandler) })
	})

	_, err := conn.Subscribe("client.close.drain", func(_ *nats.Msg) {
		close(handlerStarted)
		<-runClientOperation
		_, operationErr := client.MaxPayload()
		clientOperationDone <- operationErr
		<-releaseHandler
		close(handlerDone)
	})
	require.NoError(t, err)
	require.NoError(t, conn.Flush())
	require.NoError(t, conn.Publish("client.close.drain", []byte("work")))

	<-handlerStarted

	draining := conn.StatusChanged(nats.DRAINING_SUBS)
	nativeClosed := conn.StatusChanged(nats.CLOSED)
	defer conn.RemoveStatusListener(draining)
	defer conn.RemoveStatusListener(nativeClosed)

	closeDone := make(chan error, 1)
	go func() {
		closeDone <- client.Close(t.Context())
	}()

	<-draining
	close(runClientOperation)
	require.NoError(t, <-clientOperationDone)

	// DRAINING_SUBS proves Close initiated the native drain. Hold the handler
	// briefly so an immediate Close has a bounded chance to expose the defect;
	// successful progress below is synchronized only through explicit channels.
	blockedWindow := time.NewTimer(250 * time.Millisecond)
	select {
	case err := <-closeDone:
		blockedWindow.Stop()
		t.Fatalf("Client.Close completed while an in-flight handler was blocked: %v", err)
	case status := <-nativeClosed:
		blockedWindow.Stop()
		t.Fatalf("native connection reached %s while an in-flight handler was blocked", status)
	case <-blockedWindow.C:
	}

	releaseOnce.Do(func() { close(releaseHandler) })

	<-handlerDone
	require.Equal(t, nats.CLOSED, <-nativeClosed)
	require.NoError(t, <-closeDone)
}
