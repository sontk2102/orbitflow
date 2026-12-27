// Command scheduler fires cron schedules, promotes DAG tasks, reclaims
// expired leases and finalizes runs. Run as many replicas as you like:
// only the advisory-lock leader ticks, the rest are hot standbys.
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
	log.Info("scheduler starting", "interval", cfg.SchedulerInterval.String())
	if err := engine.RunScheduler(ctx, st, cfg, log); err != nil {
		log.Error("scheduler failed", "err", err)
		os.Exit(1)
	}
	log.Info("scheduler stopped")
}
