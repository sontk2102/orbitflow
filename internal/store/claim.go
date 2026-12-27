package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"orbitflow/internal/domain"
)

// ClaimTask atomically claims the highest-priority available task.
// FOR UPDATE SKIP LOCKED means concurrent workers never block each other
// and never claim the same row. Each claim bumps the fencing token.
func (s *Store) ClaimTask(ctx context.Context, workerID string, lease time.Duration) (Task, error) {
	task, err := scanTask(s.Pool.QueryRow(ctx, `
		UPDATE tasks SET status='running', attempt=attempt+1,
		  lease_owner=$1, lease_expires_at=now()+($2 * interval '1 second'),
		  fencing_token=fencing_token+1, started_at=now(), finished_at=NULL,
		  error=NULL, updated_at=now()
		WHERE id = (
		  SELECT t.id FROM tasks t JOIN runs r ON r.id=t.run_id
		  WHERE t.status IN ('ready','retry_wait')
		    AND t.available_at <= now()
		    AND r.status IN ('pending','running')
		  ORDER BY t.priority DESC, t.available_at ASC, t.created_at ASC
		  FOR UPDATE OF t SKIP LOCKED
		  LIMIT 1)
		RETURNING `+taskCols, workerID, lease.Seconds()))
	if errors.Is(err, ErrNotFound) {
		return Task{}, ErrNotFound
	}
	return task, err
}

// CompleteTask records success, fenced by lease owner + token. Returns
// false when the write was fenced out (lease lost to another worker).
func (s *Store) CompleteTask(ctx context.Context, task Task, workerID string, output json.RawMessage) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE tasks SET status='succeeded', output=$4::jsonb, error=NULL,
		  finished_at=now(), lease_owner=NULL, lease_expires_at=NULL, updated_at=now()
		WHERE id=$1::uuid AND lease_owner=$2 AND fencing_token=$3 AND status='running'`,
		task.ID, workerID, task.FencingToken, string(output))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// FailTask records a failure: retry_wait with backoff, or dead_letter when
// attempts are exhausted. Fenced exactly like CompleteTask.
func (s *Store) FailTask(ctx context.Context, task Task, workerID, errMsg string, backoff time.Duration) (string, bool, error) {
	status := domain.TaskRetryWait
	availableAt := time.Now().Add(backoff)
	if task.Attempt >= task.MaxAttempts {
		status = domain.TaskDeadLetter
		availableAt = time.Now()
	}
	tag, err := s.Pool.Exec(ctx, `
		UPDATE tasks SET status=$4, error=$5, available_at=$6,
		  finished_at=CASE WHEN $4='dead_letter' THEN now() ELSE finished_at END,
		  lease_owner=NULL, lease_expires_at=NULL, updated_at=now()
		WHERE id=$1::uuid AND lease_owner=$2 AND fencing_token=$3 AND status='running'`,
		task.ID, workerID, task.FencingToken, status, errMsg, availableAt)
	if err != nil {
		return "", false, err
	}
	return status, tag.RowsAffected() == 1, nil
}

// ExtendLease renews a running task's lease; false means we lost it.
func (s *Store) ExtendLease(ctx context.Context, task Task, workerID string, lease time.Duration) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE tasks SET lease_expires_at=now()+($4 * interval '1 second')
		WHERE id=$1::uuid AND lease_owner=$2 AND fencing_token=$3 AND status='running'`,
		task.ID, workerID, task.FencingToken, lease.Seconds())
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (s *Store) AddTaskLog(ctx context.Context, task Task, level, message string) {
	_, _ = s.Pool.Exec(ctx,
		`INSERT INTO task_logs(tenant_id, run_id, task_id, level, message)
		 VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$5)`,
		task.TenantID, task.RunID, task.ID, level, message)
}
