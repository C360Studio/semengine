// Command natsevidence writes the evidence of every NATS test server a dead test process left
// running: its log and its streams and consumers, one folder per container under the folder it is
// given. A go test -timeout panic runs no test cleanup, so CI's Integration job runs this after a
// failure and uploads the folder with what failed tests wrote themselves (#962).
//
// Usage: go run ./internal/harness/natsfixture/natsevidence <folder>
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
)

// budget bounds the whole collection, so a Docker daemon that stops answering cannot hold the CI
// job until its own time limit.
const budget = 5 * time.Minute

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: natsevidence <folder>")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	ctx, cancel := context.WithTimeout(ctx, budget)
	err := natsfixture.CollectLeftovers(ctx, os.Args[1], os.Stdout)
	cancel()
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "natsevidence:", err)
		os.Exit(1)
	}
}
