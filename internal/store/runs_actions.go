package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"orbitflow/internal/domain"
)

// CancelRun cancels a run. Tasks that have not started are cancelled
// immediately. A task already running keeps its lease: the worker will
// finish (or be fenced by lease expiry) and record its result, but the
// scheduler never promotes further tasks of a cancelled run and workers
// never claim from it, so the run makes no further progress.
func (s *Store) CancelRun(ctx context.Context, tenantID, id string) (Run, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback(ctx)
	run, err := scanRun(tx.QueryRow(ctx,
		`UPDATE runs SET status='cancelled', finished_at=now()
		 WHERE tenant_id=$1::uuid AND id=$2::uuid AND status IN ('pending','running')
		 RETURNING `+runCols, tenantID, id))
	if errors.Is(err, ErrNotFound) {
		// Either missing or already terminal: distinguish for the caller.
		existing, qErr := scanRun(tx.QueryRow(ctx,
			`SELECT `+runCols+` FROM runs WHERE tenant_id=$1::uuid AND id=$2::uuid`, tenantID, id))
		if qErr != nil {
			return Run{}, qErr
		}
		return existing, nil // already finished; cancel is a no-op
	}
	if err != nil {
		return Run{}, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE tasks SET status='cancelled', finished_at=now(), updated_at=now()
		 WHERE run_id=$1::uuid AND status IN ('pending','ready','retry_wait')`, id); err != nil {
		return Run{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Run{}, err
	}
	return run, nil
}

// replayTaskTx resets one task to ready with a fresh attempt budget.
// Dependencies are not re-checked: a task only reached dead_letter after
// its dependencies had succeeded. The parent run is revived to running
// unless it was cancelled (rejected by callers before this point).
func replayTaskTx(ctx context.Context, tx pgx.Tx, taskID string) error {
	if _, err := tx.Exec(ctx,
		`UPDATE tasks SET status='ready', attempt=0, available_at=now(),
		        lease_owner=NULL, lease_expires_at=NULL, error=NULL,
		        finished_at=NULL, updated_at=now()
		 WHERE id=$1::uuid`, taskID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx,
		`UPDATE runs SET status='running', finished_at=NULL
		 WHERE id=(SELECT run_id FROM tasks WHERE id=$1::uuid)
		   AND status IN ('failed','succeeded','pending')`, taskID)
	return err
}

var ErrRunCancelled = errors.New("run is cancelled")

// ReplayTask replays a dead-letter / failed / retry_wait task.
func (s *Store) ReplayTask(ctx context.Context, tenantID, taskID string) (Task, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback(ctx)
	task, err := scanTask(tx.QueryRow(ctx,
		`SELECT `+taskCols+` FROM tasks WHERE tenant_id=$1::uuid AND id=$2::uuid FOR UPDATE`,
		tenantID, taskID))
	if err != nil {
		return Task{}, err
	}
	switch task.Status {
	case domain.TaskDeadLetter, domain.TaskRetryWait:
	default:
		return Task{}, fmt.Errorf("task in status %q cannot be replayed", task.Status)
	}
	var runStatus string
	if err := tx.QueryRow(ctx, `SELECT status FROM runs WHERE id=$1::uuid`, task.RunID).Scan(&runStatus); err != nil {
		return Task{}, err
	}
	if runStatus == domain.RunCancelled {
		return Task{}, ErrRunCancelled
	}
	if err := replayTaskTx(ctx, tx, taskID); err != nil {
		return Task{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Task{}, err
	}
	return scanTask(s.Pool.QueryRow(ctx, `SELECT `+taskCols+` FROM tasks WHERE id=$1::uuid`, taskID))
}

// DiscardTask drops a dead-letter task for good.
func (s *Store) DiscardTask(ctx context.Context, tenantID, taskID string) (Task, error) {
	task, err := scanTask(s.Pool.QueryRow(ctx,
		`UPDATE tasks SET status='discarded', finished_at=now(), updated_at=now(),
		        lease_owner=NULL, lease_expires_at=NULL
		 WHERE tenant_id=$1::uuid AND id=$2::uuid AND status='dead_letter'
		 RETURNING `+taskCols, tenantID, taskID))
	if errors.Is(err, ErrNotFound) {
		// Distinguish missing vs wrong status.
		existing, qErr := scanTask(s.Pool.QueryRow(ctx,
			`SELECT `+taskCols+` FROM tasks WHERE tenant_id=$1::uuid AND id=$2::uuid`, tenantID, taskID))
		if qErr != nil {
			return Task{}, qErr
		}
		return Task{}, fmt.Errorf("task in status %q cannot be discarded", existing.Status)
	}
	return task, err
}

// RetryFailed replays every dead-letter task of a run (and any skipped
// descendants are reset to pending so they can run once their dependency
// finally succeeds).
func (s *Store) RetryFailed(ctx context.Context, tenantID, runID string) (Run, int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Run{}, 0, err
	}
	defer tx.Rollback(ctx)
	run, err := scanRun(tx.QueryRow(ctx,
		`SELECT `+runCols+` FROM runs WHERE tenant_id=$1::uuid AND id=$2::uuid FOR UPDATE`,
		tenantID, runID))
	if err != nil {
		return Run{}, 0, err
	}
	if run.Status == domain.RunCancelled {
		return Run{}, 0, ErrRunCancelled
	}
	rows, err := tx.Query(ctx,
		`SELECT id::text FROM tasks WHERE run_id=$1::uuid AND status='dead_letter'`, runID)
	if err != nil {
		return Run{}, 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return Run{}, 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Run{}, 0, err
	}
	for _, id := range ids {
		if err := replayTaskTx(ctx, tx, id); err != nil {
			return Run{}, 0, err
		}
	}
	if len(ids) > 0 {
		// Skipped tasks were collateral damage of the failure; give them
		// another chance through the normal promotion path.
		if _, err := tx.Exec(ctx,
			`UPDATE tasks SET status='pending', finished_at=NULL, error=NULL, updated_at=now()
			 WHERE run_id=$1::uuid AND status='skipped'`, runID); err != nil {
			return Run{}, 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Run{}, 0, err
	}
	updated, err := s.GetRun(ctx, tenantID, runID)
	return updated, len(ids), err
}
