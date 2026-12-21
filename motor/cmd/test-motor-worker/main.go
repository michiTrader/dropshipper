//go:build linux

// test-motor-worker is a local synthetic preview worker. It accepts no database
// path or credentials and uses a fresh in-memory database or an explicitly prepared synthetic root.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/michiTrader/dropshipper/motor/internal/motorpreview"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func main() {
	id := flag.String("id", "", "synthetic worker identity (required)")
	root := flag.String("state-root", "", "prepared private synthetic root (optional)")
	supervised := flag.Bool("supervised", false, "exit when supervisor input closes")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected arguments")
	}
	var read func(context.Context) (store.TestMotorOverview, error)
	var panel func(context.Context) (store.TestMotorPanel, error)
	if *root == "" {
		st, err := store.OpenPath(":memory:")
		if err != nil {
			log.Fatal(err)
		}
		defer st.Close()
		read = st.ReadTestMotorOverview
		panel = st.ReadTestMotorPanel
	} else {
		state, err := motorpreview.OpenSyntheticState(*root, *id)
		if err != nil {
			log.Fatal("synthetic state unavailable")
		}
		defer state.Close()
		read = state.Store.ReadTestMotorOverview
		panel = state.Store.ReadTestMotorPanel
	}
	worker, err := motorpreview.StartWithPanel(*id, read, panel)
	if err != nil {
		log.Fatal(err)
	}
	defer worker.Close()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	if _, err = fmt.Println(worker.Socket()); err != nil {
		return
	}
	if *supervised {
		done := make(chan struct{})
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); close(done) }()
		select {
		case <-done:
		case <-stop:
		}
	} else {
		<-stop
	}
}
