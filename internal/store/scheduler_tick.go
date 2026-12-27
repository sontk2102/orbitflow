package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"orbitflow/internal/domain"
)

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
