//go:build integration

package graphview

import (
	"context"
	"testing"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Throwaway: shows the nats-evidence artifact on a failed Integration job, then reverted.
func TestEvidenceDemoFail(t *testing.T) {
	url := shared.Reset(t)
	nc := natsfixture.Open(t, url, func(_ context.Context, u string) (*nats.Conn, func(context.Context) error, error) {
		nc, err := nats.Connect(u, nats.MaxReconnects(0))
		if err != nil {
			return nil, nil, err
		}
		return nc, func(context.Context) error { nc.Close(); return nil }, nil
	})
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := natsfixture.CreateStream(t.Context(), js, jetstream.FileStorage, "DEMO_FAIL", "demo.fail.>"); err != nil {
		t.Fatal(err)
	}
	if _, err := js.Publish(t.Context(), "demo.fail.1", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if _, err := js.CreateOrUpdateConsumer(t.Context(), "DEMO_FAIL", jetstream.ConsumerConfig{Durable: "demo-fail-watcher"}); err != nil {
		t.Fatal(err)
	}
	t.Fatal("deliberate assertion failure to show the nats-evidence artifact; this commit is reverted before review")
}
