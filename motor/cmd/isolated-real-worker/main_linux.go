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
	syscall.Umask(0077)
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "reserve", "check-reserved", "prepare-key":
			if err := provision(os.Args[1:]); err != nil {
				log.Fatalf("isolated worker: %v", err)
			}
			return
		}
	}
	if len(os.Args) != 2 {
		log.Fatal("usage: isolated-real-worker <worker-id> | reserve <owner-id> <workspace-id> | prepare-key <worker-id>")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := realworker.Serve(ctx, os.Args[1]); err != nil {
		log.Fatalf("isolated worker: %v", err)
	}
}
