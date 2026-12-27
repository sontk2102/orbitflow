package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const scheduleCols = `s.id::text, s.workflow_id::text, w.name, s.cron_expr,
	s.next_run_at, s.last_fired_at, s.enabled, s.created_at`

func scanSchedule(row pgx.Row) (Schedule, error) {
	var sc Schedule
	err := row.Scan(&sc.ID, &sc.WorkflowID, &sc.WorkflowName, &sc.CronExpr,
		&sc.NextRunAt, &sc.LastFiredAt, &sc.Enabled, &sc.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return sc, ErrNotFound
	}
	return sc, err
}

func (s *Store) ListSchedules(ctx context.Context, tenantID string) ([]Schedule, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT `+scheduleCols+` FROM schedules s JOIN workflows w ON w.id=s.workflow_id
		 WHERE s.tenant_id=$1::uuid ORDER BY s.created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		sc, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (s *Store) GetSchedule(ctx context.Context, tenantID, id string) (Schedule, error) {
	return scanSchedule(s.Pool.QueryRow(ctx,
		`SELECT `+scheduleCols+` FROM schedules s JOIN workflows w ON w.id=s.workflow_id
		 WHERE s.tenant_id=$1::uuid AND s.id=$2::uuid`, tenantID, id))
}

func (s *Store) CreateSchedule(ctx context.Context, tenantID, workflowID, cronExpr string, enabled bool, nextRunAt *time.Time) (Schedule, error) {
	// Verify the workflow belongs to this tenant first (FK alone would
	// happily reference another tenant's workflow).
	if _, err := s.GetWorkflow(ctx, tenantID, workflowID); err != nil {
		return Schedule{}, err
	}
	var id string
	err := s.Pool.QueryRow(ctx,
		`INSERT INTO schedules(tenant_id,workflow_id,cron_expr,enabled,next_run_at)
		 VALUES ($1::uuid,$2::uuid,$3,$4,$5) RETURNING id::text`,
		tenantID, workflowID, cronExpr, enabled, nextRunAt).Scan(&id)
	if err != nil {
		return Schedule{}, err
	}
	return s.GetSchedule(ctx, tenantID, id)
}

func (s *Store) UpdateSchedule(ctx context.Context, tenantID, id string, enabled *bool, cronExpr *string, nextRunAt *time.Time, recomputeNext bool) (Schedule, error) {
	tag, err := s.Pool.Exec(ctx,
		`UPDATE schedules SET
		   enabled = COALESCE($3, enabled),
		   cron_expr = COALESCE($4, cron_expr),
		   next_run_at = CASE WHEN $5 THEN $6 ELSE next_run_at END
		 WHERE tenant_id=$1::uuid AND id=$2::uuid`,
		tenantID, id, enabled, cronExpr, recomputeNext, nextRunAt)
	if err != nil {
		return Schedule{}, err
	}
	if tag.RowsAffected() == 0 {
		return Schedule{}, ErrNotFound
	}
	return s.GetSchedule(ctx, tenantID, id)
}

func (s *Store) DeleteSchedule(ctx context.Context, tenantID, id string) error {
	tag, err := s.Pool.Exec(ctx,
		`DELETE FROM schedules WHERE tenant_id=$1::uuid AND id=$2::uuid`, tenantID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
