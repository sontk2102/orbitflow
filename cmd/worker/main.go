// Command worker claims ready tasks with FOR UPDATE SKIP LOCKED and
// executes them under a lease with fencing. Scale horizontally by running
// more workers; SIGTERM drains in-flight tasks before exiting.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"orbitflow/internal/config"
	"orbitflow/internal/engine"
	"orbitflow/internal/store"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("startup failed", "err", err)
		os.Exit(1)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		log.Error("migrate failed", "err", err)
		os.Exit(1)
	}
	if err := st.Seed(ctx); err != nil {
		log.Error("seed failed", "err", err)
		os.Exit(1)
	}
	worker := engine.NewWorker(st, cfg, log)
	if err := worker.Run(ctx); err != nil {
		log.Error("worker failed", "err", err)
		os.Exit(1)
	}
}
