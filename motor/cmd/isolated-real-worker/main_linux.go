//go:build linux

// Command isolated-real-worker runs the opt-in, per-business aggregate
// IPC worker; it does not run the legacy panel, webhook or external connectors.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/michiTrader/dropshipper/motor/internal/realworker"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: isolated-real-worker <worker-id>")
	}
	syscall.Umask(0077)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := realworker.Serve(ctx, os.Args[1]); err != nil {
		log.Fatalf("isolated worker: %v", err)
	}
}
