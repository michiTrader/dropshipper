//go:build linux

// test-motor-worker is a local synthetic preview worker. It accepts no database
// path or credentials and creates a fresh, empty, in-memory database each run.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/michiTrader/dropshipper/motor/internal/motorpreview"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func main() {
	id := flag.String("id", "", "synthetic worker identity (required)")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected arguments")
	}
	st, err := store.OpenPath(":memory:")
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	worker, err := motorpreview.Start(*id, st.ReadTestMotorOverview)
	if err != nil {
		log.Fatal(err)
	}
	defer worker.Close()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	fmt.Println(worker.Socket())
	<-stop
}
