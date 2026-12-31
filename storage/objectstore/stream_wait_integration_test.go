//go:build integration

package objectstore

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
)

// TestStartSaysWhyItsStreamWaitFailed: a Start whose JetStream input's stream does not exist, and
// whose context ends during the wait, reports the server's answer beside the context's
// end. The wait sends its second lookup only once the first has failed, so the test
// cancels after the server delivered it the second lookup's request.
func TestStartSaysWhyItsStreamWaitFailed(t *testing.T) {
	client := natsfixture.Open(t, SharedServer.Reset(t), openSharedClient)
	c, err := newStartable(client, jetStreamConfig)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer stopComponent(t, c)
	lookups, err := client.GetConnection().SubscribeSync("$JS.API.STREAM.INFO." + inputStream)
	if err != nil {
		t.Fatalf("watch the lookups: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan error, 1)
	go func() { started <- c.Start(ctx) }()
	for range 2 {
		if _, err := lookups.NextMsgWithContext(t.Context()); err != nil {
			t.Fatalf("await a lookup: %v", err)
		}
	}
	cancel()

	err = <-started
	if !errors.Is(err, context.Canceled) || !errors.Is(err, jetstream.ErrStreamNotFound) {
		t.Errorf("Start = %v, want an error matching context.Canceled and jetstream.ErrStreamNotFound", err)
	}
	if err != nil && !strings.Contains(err.Error(), inputStream) {
		t.Errorf("Start = %v, want it to name stream %s", err, inputStream)
	}
}
