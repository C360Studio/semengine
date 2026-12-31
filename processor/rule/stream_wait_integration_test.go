//go:build integration

package rule

import (
	"context"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
)

// TestStartSaysWhyItsStreamWaitFailed: a Start whose jetstream input's stream does not exist, and
// whose context ends during the wait, reports the server's answer beside the context's
// end. The wait sends its second lookup only once the first has failed, so the test
// cancels after the server delivered it the second lookup's request.
func TestStartSaysWhyItsStreamWaitFailed(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	rig := &streamRig{client: client, script: &scriptAction{}}
	p := rig.build(t, testPackID, []map[string]any{streamPort("in", "rule.input.events", nil)}, nil,
		scriptRule("only", "only", ""))
	lookups, err := client.GetConnection().SubscribeSync("$JS.API.STREAM.INFO." + inputStream)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan error, 1)
	go func() { started <- p.Start(ctx) }()
	for range 2 {
		_, err := lookups.NextMsgWithContext(t.Context())
		require.NoError(t, err)
	}
	cancel()

	err = <-started
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, err, jetstream.ErrStreamNotFound)
	assert.ErrorContains(t, err, inputStream)
}
