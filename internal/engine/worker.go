package engine

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"orbitflow/internal/auth"
	"orbitflow/internal/config"
	"orbitflow/internal/store"
)

// Worker claims and executes tasks. Correctness under crashes comes from
// leases + fencing tokens, not from assuming workers stay alive:
//   - claiming sets lease_expires_at and bumps fencing_token,
//   - a heartbeat goroutine extends the lease while the task runs,
//   - result writes only land if lease_owner+fencing_token still match,
//   - if the worker dies, the scheduler reclaims the task after lease
//     expiry and the token bump fences out the zombie.
type Worker struct {
	ID          string
	Name        string
	Hostname    string
	Concurrency int
	Lease       time.Duration

	st      *store.Store
	log     *slog.Logger
	running atomic.Int64
}

func NewWorker(st *store.Store, cfg config.Config, log *slog.Logger) *Worker {
	hostname, _ := os.Hostname()
	name := cfg.WorkerName
	if name == "" {
		name = hostname
	}
	conc := cfg.WorkerConcurrency
	if conc < 1 {
		conc = 1
	}
	lease := cfg.LeaseDuration
	if lease < 5*time.Second {
		lease = 5 * time.Second
	}
	return &Worker{
		ID:          fmt.Sprintf("%s-%s", name, auth.RandomID()),
		Name:        name,
		Hostname:    hostname,
		Concurrency: conc,
		Lease:       lease,
		st:          st,
		log:         log,
	}
}

// Run registers the worker, heartbeats, and executes tasks until ctx is
// cancelled; in-flight tasks are allowed to finish (graceful shutdown).
func (w *Worker) Run(ctx context.Context) error {
	if err := w.st.RegisterWorker(ctx, w.ID, w.Name, w.Hostname, w.Concurrency); err != nil {
		return fmt.Errorf("register worker: %w", err)
	}
	w.log.Info("worker online", "id", w.ID, "concurrency", w.Concurrency, "lease", w.Lease.String())
	defer func() {
		offCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		w.st.MarkWorkerOffline(offCtx, w.ID)
		w.log.Info("worker offline", "id", w.ID)
	}()

	go w.heartbeatLoop(ctx)

	var wg sync.WaitGroup
	for i := 0; i < w.Concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.claimLoop(ctx)
		}()
	}
	wg.Wait()
	return nil
}

func (w *Worker) heartbeatLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hbCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if err := w.st.HeartbeatWorker(hbCtx, w.ID, int(w.running.Load())); err != nil {
				w.log.Warn("worker heartbeat failed", "err", err)
			}
			cancel()
		}
	}
}
