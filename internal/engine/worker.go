package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"orbitflow/internal/auth"
	"orbitflow/internal/config"
	"orbitflow/internal/domain"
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

func (w *Worker) claimLoop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		claimCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		task, err := w.st.ClaimTask(claimCtx, w.ID, w.Lease)
		cancel()
		if err != nil {
			if err == store.ErrNotFound {
				// Queue empty: short poll. (LISTEN/NOTIFY would cut
				// latency; polling keeps the design simple and is
				// plenty at this scale.)
				if !sleepCtx(ctx, 250*time.Millisecond) {
					return
				}
				continue
			}
			w.log.Warn("claim task failed", "err", err)
			if !sleepCtx(ctx, time.Second) {
				return
			}
			continue
		}
		w.execute(task)
	}
}

func (w *Worker) execute(task store.Task) {
	w.running.Add(1)
	defer w.running.Add(-1)
	// Keep the row's running count fresh between heartbeats too.
	hbCtx, hbCancel := context.WithTimeout(context.Background(), 3*time.Second)
	_ = w.st.HeartbeatWorker(hbCtx, w.ID, int(w.running.Load()))
	hbCancel()

	timeout := time.Duration(task.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// Lease keeper: extend at lease/3; if extension reports the lease is
	// gone we have been fenced, so cancel execution immediately.
	stopKeeper := make(chan struct{})
	go func() {
		ticker := time.NewTicker(w.Lease / 3)
		defer ticker.Stop()
		for {
			select {
			case <-stopKeeper:
				return
			case <-ticker.C:
				extCtx, extCancel := context.WithTimeout(context.Background(), 3*time.Second)
				ok, err := w.st.ExtendLease(extCtx, task, w.ID, w.Lease)
				extCancel()
				if err == nil && !ok {
					w.log.Warn("lease lost mid-task; aborting", "task", task.ID, "node", task.NodeID)
					cancel()
					return
				}
			}
		}
	}()

	w.st.AddTaskLog(context.Background(), task, "info",
		fmt.Sprintf("attempt %d/%d started on worker %s", task.Attempt, task.MaxAttempts, w.ID))
	start := time.Now()
	output, execErr := Execute(ctx, task.Type, task.Config, task.Attempt)
	close(stopKeeper)
	elapsed := time.Since(start).Round(time.Millisecond)

	writeCtx, writeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer writeCancel()

	if execErr == nil {
		raw, err := json.Marshal(output)
		if err != nil {
			raw = json.RawMessage(`{"note":"output not serializable"}`)
		}
		ok, err := w.st.CompleteTask(writeCtx, task, w.ID, raw)
		switch {
		case err != nil:
			w.log.Error("complete task write failed", "task", task.ID, "err", err)
		case !ok:
			w.log.Warn("completion fenced out (stale worker)", "task", task.ID, "node", task.NodeID)
			w.st.AddTaskLog(writeCtx, task, "warn", "result discarded: worker was fenced by a newer claim")
		default:
			w.st.AddTaskLog(writeCtx, task, "info",
				fmt.Sprintf("succeeded in %s", elapsed))
		}
		return
	}

	errMsg := execErr.Error()
	if ctx.Err() == context.DeadlineExceeded {
		errMsg = fmt.Sprintf("task timed out after %s", timeout)
	}
	backoff := domain.Backoff(task.Attempt, rand.Float64())
	status, ok, err := w.st.FailTask(writeCtx, task, w.ID, errMsg, backoff)
	switch {
	case err != nil:
		w.log.Error("fail task write failed", "task", task.ID, "err", err)
	case !ok:
		w.log.Warn("failure write fenced out (stale worker)", "task", task.ID, "node", task.NodeID)
	case status == domain.TaskDeadLetter:
		w.st.AddTaskLog(writeCtx, task, "error",
			fmt.Sprintf("attempt %d failed: %s — moved to dead-letter queue", task.Attempt, errMsg))
	default:
		w.st.AddTaskLog(writeCtx, task, "warn",
			fmt.Sprintf("attempt %d failed: %s — retry in %s", task.Attempt, errMsg, backoff.Round(time.Millisecond)))
	}
}
