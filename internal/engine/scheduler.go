package engine

import (
	"context"
	"log/slog"
	"time"

	"orbitflow/internal/config"
	"orbitflow/internal/store"
)

// RunScheduler runs the scheduling loop until ctx is cancelled. Only the
// process holding the Postgres advisory leader lock ticks; standbys poll
// for the lock, so running several schedulers is safe (one active, the
// rest hot standbys). Even if leadership somehow overlapped, run creation
// is idempotent via UNIQUE(schedule_id, fire_time) and task promotion is
// status-guarded.
func RunScheduler(ctx context.Context, st *store.Store, cfg config.Config, log *slog.Logger) error {
	interval := cfg.SchedulerInterval
	if interval <= 0 {
		interval = time.Second
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		conn, leader, err := st.TryAcquireLeader(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Error("scheduler: acquire leader lock", "err", err)
			if !sleepCtx(ctx, interval) {
				return nil
			}
			continue
		}
		if !leader {
			log.Debug("scheduler: standby (another scheduler is leader)")
			if !sleepCtx(ctx, interval) {
				return nil
			}
			continue
		}
		log.Info("scheduler: became leader")
		tickLoop(ctx, st, interval, log)
		releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		store.ReleaseLeader(releaseCtx, conn)
		cancel()
		if ctx.Err() != nil {
			return nil
		}
		// Lost leadership (connection trouble): loop and re-contend.
		log.Warn("scheduler: lost leadership, re-contending")
	}
}

func tickLoop(ctx context.Context, st *store.Store, interval time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	consecutiveErrors := 0
	for {
		tickCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := st.SchedulerTick(tickCtx)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			consecutiveErrors++
			log.Error("scheduler tick failed", "err", err, "consecutive", consecutiveErrors)
			if consecutiveErrors >= 5 {
				// Assume the leader connection/DB path is unhealthy;
				// drop leadership so a standby can take over.
				return
			}
		} else {
			consecutiveErrors = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
