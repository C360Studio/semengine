package objectstore

import (
	"errors"
	"testing"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// TestNoJetStreamNamesTheComponent: when the client has no JetStream context, the error's own
// fields name the Component's wait, not the client beneath it.
func TestNoJetStreamNamesTheComponent(t *testing.T) {
	c, err := buildFromJSON(t, `{"ports": {"inputs": [{"name": "write", "config": {"kind": "jetstream", `+
		`"stream_name": "WRITES", "subjects": ["writes.in"]}}], "outputs": [`+storedOutput+`]}}`)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	client, err := natsclient.NewClient("") // does not dial, so it has no JetStream context
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	c.natsClient = client

	_, err = c.bindJetStream(t.Context(), inputBinding{stream: "WRITES"}, nil)

	var classified *errs.ClassifiedError
	if !errors.As(err, &classified) || classified.Class != errs.ErrorTransient ||
		classified.Component != "objectstore" || classified.Operation != "waitForStream" {
		t.Errorf("bindJetStream = %v (%+v), want a transient error of objectstore's waitForStream", err, classified)
	}
}
