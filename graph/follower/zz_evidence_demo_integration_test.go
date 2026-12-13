//go:build integration

package follower

import (
	"context"
	"testing"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Throwaway: shows the nats-evidence artifact on a failed Integration job, then reverted.
func TestEvidenceDemoHang(t *testing.T) {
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
	if _, err := natsfixture.CreateStream(t.Context(), js, jetstream.FileStorage, "DEMO_HANG", "demo.hang.>"); err != nil {
		t.Fatal(err)
	}
	if _, err := js.Publish(t.Context(), "demo.hang.1", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if _, err := js.CreateOrUpdateConsumer(t.Context(), "DEMO_HANG", jetstream.ConsumerConfig{Durable: "demo-hang-watcher"}); err != nil {
		t.Fatal(err)
	}
	<-t.Context().Done() // never closes before go test -timeout ends the process: a deliberate hang
}
