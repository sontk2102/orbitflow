package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"orbitflow/internal/domain"
)

// Leader lock key for the scheduler (distinct from the migration lock).
const leaderLockKey = 727272002

// TryAcquireLeader takes the scheduler leader lock on a dedicated
// connection. The lock is session-scoped: it is held until ReleaseLeader
// or the connection dies, which is exactly the failover semantics we want
// (a crashed leader's lock evaporates and a standby takes over).
func (s *Store) TryAcquireLeader(ctx context.Context) (*pgxpool.Conn, bool, error) {
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, leaderLockKey).Scan(&ok); err != nil {
		conn.Release()
		return nil, false, err
	}
	if !ok {
		conn.Release()
		return nil, false, nil
	}
	return conn, true, nil
}

func ReleaseLeader(ctx context.Context, conn *pgxpool.Conn) {
	_, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, leaderLockKey)
	conn.Release()
}

// SchedulerTick performs one full scheduling pass in a single transaction:
// fire due cron schedules, reclaim expired leases, promote/skip pending
// tasks, finalize finished runs and mark silent workers offline.
// Only the leader runs this.
func (s *Store) SchedulerTick(ctx context.Context) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	now := time.Now().UTC()

	if err := fireDueSchedules(ctx, tx, now); err != nil {
		return err
	}
	if err := reclaimExpiredLeases(ctx, tx); err != nil {
		return err
	}
	if err := promotePending(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE runs r SET
		  status = CASE WHEN EXISTS (
		      SELECT 1 FROM tasks t WHERE t.run_id=r.id
		        AND t.status IN ('dead_letter','skipped','cancelled'))
		    THEN 'failed' ELSE 'succeeded' END,
		  finished_at = now()
		WHERE r.status IN ('pending','running')
		  AND EXISTS (SELECT 1 FROM tasks t WHERE t.run_id=r.id)
		  AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.run_id=r.id
		    AND t.status IN ('pending','ready','running','retry_wait'))`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE workers SET status='offline', running_tasks=0
		 WHERE status='online' AND last_heartbeat_at < now() - interval '15 seconds'`); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func fireDueSchedules(ctx context.Context, tx pgx.Tx, now time.Time) error {
	rows, err := tx.Query(ctx,
		`SELECT id::text, tenant_id::text, workflow_id::text, cron_expr, next_run_at
		 FROM schedules
		 WHERE enabled AND next_run_at IS NOT NULL AND next_run_at <= $1
		 ORDER BY next_run_at
		 FOR UPDATE SKIP LOCKED`, now)
	if err != nil {
		return err
	}
	type due struct {
		id, tenantID, workflowID, cronExpr string
		fireTime                           time.Time
	}
	var dues []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.tenantID, &d.workflowID, &d.cronExpr, &d.fireTime); err != nil {
			rows.Close()
			return err
		}
		dues = append(dues, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, d := range dues {
		parsed, err := domain.ParseCron(d.cronExpr)
		if err != nil {
			// A corrupt expression should not wedge the scheduler:
			// disable the schedule and move on.
			if _, err := tx.Exec(ctx,
				`UPDATE schedules SET enabled=false, next_run_at=NULL WHERE id=$1::uuid`, d.id); err != nil {
				return err
			}
			continue
		}
		// Idempotent by UNIQUE(schedule_id, fire_time): if this tick is
		// somehow replayed, createRunTx returns the existing run.
		scheduleID := d.id
		fireTime := d.fireTime
		if _, _, err := createRunTx(ctx, tx, d.tenantID, d.workflowID, "schedule", nil, &scheduleID, &fireTime); err != nil {
			if errors.Is(err, ErrNotFound) {
				continue // workflow deleted between select and insert
			}
			return err
		}
		// Advance from now, not from fire_time: if the scheduler was down
		// for an hour we fire once, not 60 catch-up runs.
		next := parsed.Next(now)
		var nextPtr *time.Time
		if !next.IsZero() {
			nextPtr = &next
		}
		if _, err := tx.Exec(ctx,
			`UPDATE schedules SET last_fired_at=$2, next_run_at=$3 WHERE id=$1::uuid`,
			d.id, now, nextPtr); err != nil {
			return err
		}
	}
	return nil
}

func reclaimExpiredLeases(ctx context.Context, tx pgx.Tx) error {
	// Attempts exhausted -> dead letter. Fencing token bumps so the old
	// worker (if it ever wakes up) can no longer write a result.
	if _, err := tx.Exec(ctx, `
		UPDATE tasks SET status='dead_letter', fencing_token=fencing_token+1,
		  lease_owner=NULL, lease_expires_at=NULL, finished_at=now(), updated_at=now(),
		  error='lease expired and attempts exhausted (worker presumed dead)'
		WHERE status='running' AND lease_expires_at < now() AND attempt >= max_attempts`); err != nil {
		return err
	}
	// Otherwise back to ready for another worker to claim.
	_, err := tx.Exec(ctx, `
		UPDATE tasks SET status='ready', fencing_token=fencing_token+1,
		  lease_owner=NULL, lease_expires_at=NULL, available_at=now(), updated_at=now(),
		  error='lease expired; task reclaimed'
		WHERE status='running' AND lease_expires_at < now() AND attempt < max_attempts`)
	return err
}

func promotePending(ctx context.Context, tx pgx.Tx) error {
	// Loop: skipping one task can cascade-skip its dependents.
	for i := 0; i < 200; i++ {
		skipped, err := tx.Exec(ctx, `
			UPDATE tasks t SET status='skipped', finished_at=now(), updated_at=now(),
			  error='dependency did not succeed'
			WHERE t.status='pending'
			  AND EXISTS (SELECT 1 FROM runs r WHERE r.id=t.run_id AND r.status IN ('pending','running'))
			  AND EXISTS (SELECT 1 FROM tasks d WHERE d.run_id=t.run_id
			    AND d.node_id = ANY(t.depends_on)
			    AND d.status IN ('dead_letter','discarded','cancelled','skipped'))`)
		if err != nil {
			return err
		}
		ready, err := tx.Exec(ctx, `
			UPDATE tasks t SET status='ready', available_at=now(), updated_at=now()
			WHERE t.status='pending'
			  AND EXISTS (SELECT 1 FROM runs r WHERE r.id=t.run_id AND r.status IN ('pending','running'))
			  AND NOT EXISTS (SELECT 1 FROM tasks d WHERE d.run_id=t.run_id
			    AND d.node_id = ANY(t.depends_on) AND d.status <> 'succeeded')`)
		if err != nil {
			return err
		}
		if skipped.RowsAffected() == 0 && ready.RowsAffected() == 0 {
			return nil
		}
	}
	return nil
}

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

func (s *Store) RegisterWorker(ctx context.Context, id, name, hostname string, concurrency int) error {
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO workers(id,name,hostname,status,concurrency,running_tasks,last_heartbeat_at,started_at)
		VALUES ($1,$2,$3,'online',$4,0,now(),now())
		ON CONFLICT (id) DO UPDATE SET name=$2, hostname=$3, status='online',
		  concurrency=$4, last_heartbeat_at=now(), started_at=now()`,
		id, name, hostname, concurrency)
	return err
}

func (s *Store) HeartbeatWorker(ctx context.Context, id string, running int) error {
	_, err := s.Pool.Exec(ctx,
		`UPDATE workers SET status='online', running_tasks=$2, last_heartbeat_at=now() WHERE id=$1`,
		id, running)
	return err
}

func (s *Store) MarkWorkerOffline(ctx context.Context, id string) {
	_, _ = s.Pool.Exec(ctx,
		`UPDATE workers SET status='offline', running_tasks=0 WHERE id=$1`, id)
}
