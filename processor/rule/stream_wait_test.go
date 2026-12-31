package rule

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// TestNoJetStreamNamesTheProcessor: when the client has no JetStream context, the error's own
// fields name the rule processor's wait, not the client beneath it.
func TestNoJetStreamNamesTheProcessor(t *testing.T) {
	declareTestPredicates()
	client, err := natsclient.NewClient("") // does not dial, so it has no JetStream context
	require.NoError(t, err)
	p := mustBuild(t, configJSON(t, map[string]any{
		"ports":        inputs(jetStreamInput("in", nil)),
		"inline_rules": []any{rawRule(t, messageRule("on-messages", true))},
	}))
	p.client = client

	err = p.bindJetStream(t.Context(), t.Context(), nil, p.inputs[0], "rule.input.>")

	var classified *errs.ClassifiedError
	require.ErrorAs(t, err, &classified)
	assert.Equal(t, errs.ErrorTransient, classified.Class)
	assert.Equal(t, "rule-processor", classified.Component)
	assert.Equal(t, "waitForStream", classified.Operation)
}
