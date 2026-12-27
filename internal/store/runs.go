package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"orbitflow/internal/domain"
)

const runCols = `id::text, workflow_id::text, workflow_name, status, trigger_source,
	created_at, started_at, finished_at, tenant_id::text, definition`

func scanRun(row pgx.Row) (Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.WorkflowID, &r.WorkflowName, &r.Status, &r.TriggerSource,
		&r.CreatedAt, &r.StartedAt, &r.FinishedAt, &r.TenantID, &r.Definition)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

const taskCols = `id::text, run_id::text, node_id, type, label, status, attempt,
	max_attempts, priority, depends_on, config, available_at, lease_owner,
	lease_expires_at, fencing_token, started_at, finished_at, output, error,
	tenant_id::text, timeout_seconds`

func scanTask(row pgx.Row) (Task, error) {
	var t Task
	err := row.Scan(&t.ID, &t.RunID, &t.NodeID, &t.Type, &t.Label, &t.Status,
		&t.Attempt, &t.MaxAttempts, &t.Priority, &t.DependsOn, &t.Config,
		&t.AvailableAt, &t.LeaseOwner, &t.LeaseExpiresAt, &t.FencingToken,
		&t.StartedAt, &t.FinishedAt, &t.Output, &t.Error, &t.TenantID, &t.TimeoutSeconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	if t.DependsOn == nil {
		t.DependsOn = []string{}
	}
	if len(t.Config) == 0 {
		t.Config = json.RawMessage(`{}`)
	}
	return t, err
}

// createRunTx inserts a run plus one task per DAG node inside tx. Root
// nodes (no dependencies) start ready, the rest pending. Returns
// created=false (with the existing run) when an idempotency key or a
// (schedule, fire_time) pair already produced a run — the unique indexes
// are the arbiter, so concurrent duplicate triggers cannot double-create.
func createRunTx(ctx context.Context, tx pgx.Tx, tenantID, workflowID, source string,
	idempotencyKey, scheduleID *string, fireTime *time.Time) (Run, bool, error) {

	var wfName string
	var definition json.RawMessage
	err := tx.QueryRow(ctx,
		`SELECT name, definition FROM workflows WHERE tenant_id=$1::uuid AND id=$2::uuid`,
		tenantID, workflowID).Scan(&wfName, &definition)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, false, ErrNotFound
	}
	if err != nil {
		return Run{}, false, err
	}
	var def domain.Definition
	if err := json.Unmarshal(definition, &def); err != nil {
		return Run{}, false, fmt.Errorf("stored definition is corrupt: %w", err)
	}

	row := tx.QueryRow(ctx,
		`INSERT INTO runs(tenant_id, workflow_id, workflow_name, status, trigger_source,
		                  idempotency_key, schedule_id, fire_time, definition, started_at)
		 VALUES ($1::uuid,$2::uuid,$3,'running',$4,$5,$6::uuid,$7,$8::jsonb,now())
		 ON CONFLICT DO NOTHING
		 RETURNING `+runCols,
		tenantID, workflowID, wfName, source, idempotencyKey, scheduleID, fireTime, string(definition))
	run, err := scanRun(row)
	if errors.Is(err, ErrNotFound) {
		// Conflict: fetch the run that won the race.
		var existing Run
		var qErr error
		if idempotencyKey != nil {
			existing, qErr = scanRun(tx.QueryRow(ctx,
				`SELECT `+runCols+` FROM runs WHERE tenant_id=$1::uuid AND idempotency_key=$2`,
				tenantID, *idempotencyKey))
		} else {
			existing, qErr = scanRun(tx.QueryRow(ctx,
				`SELECT `+runCols+` FROM runs WHERE schedule_id=$1::uuid AND fire_time=$2`,
				*scheduleID, *fireTime))
		}
		return existing, false, qErr
	}
	if err != nil {
		return Run{}, false, err
	}

	for _, n := range def.Nodes {
		status := domain.TaskPending
		if len(n.DependsOn) == 0 {
			status = domain.TaskReady
		}
		deps := n.DependsOn
		if deps == nil {
			deps = []string{}
		}
		cfg := n.Config
		if len(cfg) == 0 {
			cfg = json.RawMessage(`{}`)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO tasks(tenant_id, run_id, node_id, type, label, config, depends_on,
			                   status, max_attempts, priority, timeout_seconds)
			 VALUES ($1::uuid,$2::uuid,$3,$4,$5,$6::jsonb,$7,$8,$9,$10,$11)`,
			tenantID, run.ID, n.ID, n.Type, n.Label, string(cfg), deps,
			status, n.MaxAttempts, n.Priority, n.TimeoutSeconds); err != nil {
			return Run{}, false, err
		}
	}
	return run, true, nil
}

// TriggerRun creates a run for a workflow, honouring the idempotency key.
func (s *Store) TriggerRun(ctx context.Context, tenantID, workflowID, source string, idempotencyKey *string) (Run, bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Run{}, false, err
	}
	defer tx.Rollback(ctx)
	run, created, err := createRunTx(ctx, tx, tenantID, workflowID, source, idempotencyKey, nil, nil)
	if err != nil {
		return Run{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Run{}, false, err
	}
	return run, created, nil
}

func (s *Store) ListRuns(ctx context.Context, tenantID, status, workflowID string, limit int) ([]Run, error) {
	if limit <= 0 || limit > 2000 {
		limit = 50
	}
	rows, err := s.Pool.Query(ctx,
		`SELECT `+runCols+` FROM runs
		 WHERE tenant_id=$1::uuid
		   AND ($2='' OR status=$2)
		   AND ($3='' OR workflow_id=$3::uuid)
		 ORDER BY created_at DESC LIMIT $4`,
		tenantID, status, workflowID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetRun(ctx context.Context, tenantID, id string) (Run, error) {
	return scanRun(s.Pool.QueryRow(ctx,
		`SELECT `+runCols+` FROM runs WHERE tenant_id=$1::uuid AND id=$2::uuid`, tenantID, id))
}

func (s *Store) GetRunDetail(ctx context.Context, tenantID, id string) (RunDetail, error) {
	run, err := s.GetRun(ctx, tenantID, id)
	if err != nil {
		return RunDetail{}, err
	}
	detail := RunDetail{Run: run, Definition: run.Definition, Tasks: []Task{}, Logs: []TaskLog{}}

	rows, err := s.Pool.Query(ctx,
		`SELECT `+taskCols+` FROM tasks WHERE run_id=$1::uuid ORDER BY created_at, node_id`, id)
	if err != nil {
		return detail, err
	}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			rows.Close()
			return detail, err
		}
		detail.Tasks = append(detail.Tasks, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return detail, err
	}

	logRows, err := s.Pool.Query(ctx,
		`SELECT id, task_id::text, level, message, created_at FROM task_logs
		 WHERE run_id=$1::uuid ORDER BY id DESC LIMIT 500`, id)
	if err != nil {
		return detail, err
	}
	defer logRows.Close()
	for logRows.Next() {
		var l TaskLog
		if err := logRows.Scan(&l.ID, &l.TaskID, &l.Level, &l.Message, &l.CreatedAt); err != nil {
			return detail, err
		}
		detail.Logs = append(detail.Logs, l)
	}
	// Present oldest-first for reading.
	for i, j := 0, len(detail.Logs)-1; i < j; i, j = i+1, j-1 {
		detail.Logs[i], detail.Logs[j] = detail.Logs[j], detail.Logs[i]
	}
	return detail, logRows.Err()
}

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
