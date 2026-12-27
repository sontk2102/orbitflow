package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

const workflowCols = `w.id::text, w.name, w.description, w.version, w.definition,
	w.created_at, w.updated_at,
	(SELECT r.status FROM runs r WHERE r.workflow_id=w.id ORDER BY r.created_at DESC LIMIT 1),
	(SELECT r.created_at FROM runs r WHERE r.workflow_id=w.id ORDER BY r.created_at DESC LIMIT 1)`

func scanWorkflow(row pgx.Row) (Workflow, error) {
	var w Workflow
	err := row.Scan(&w.ID, &w.Name, &w.Description, &w.Version, &w.Definition,
		&w.CreatedAt, &w.UpdatedAt, &w.LastRunStatus, &w.LastRunAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, ErrNotFound
	}
	return w, err
}

func (s *Store) ListWorkflows(ctx context.Context, tenantID string) ([]Workflow, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT `+workflowCols+` FROM workflows w WHERE w.tenant_id=$1::uuid ORDER BY w.created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Workflow{}
	for rows.Next() {
		w, err := scanWorkflow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) GetWorkflow(ctx context.Context, tenantID, id string) (Workflow, error) {
	return scanWorkflow(s.Pool.QueryRow(ctx,
		`SELECT `+workflowCols+` FROM workflows w WHERE w.tenant_id=$1::uuid AND w.id=$2::uuid`, tenantID, id))
}

func (s *Store) CreateWorkflow(ctx context.Context, tenantID, name, description string, definition json.RawMessage) (Workflow, error) {
	var id string
	err := s.Pool.QueryRow(ctx,
		`INSERT INTO workflows(tenant_id,name,description,definition)
		 VALUES ($1::uuid,$2,$3,$4::jsonb) RETURNING id::text`,
		tenantID, name, description, string(definition)).Scan(&id)
	if err != nil {
		return Workflow{}, err
	}
	return s.GetWorkflow(ctx, tenantID, id)
}

func (s *Store) UpdateWorkflow(ctx context.Context, tenantID, id, name, description string, definition json.RawMessage) (Workflow, error) {
	tag, err := s.Pool.Exec(ctx,
		`UPDATE workflows SET name=$3, description=$4, definition=$5::jsonb,
		        version=version+1, updated_at=now()
		 WHERE tenant_id=$1::uuid AND id=$2::uuid`,
		tenantID, id, name, description, string(definition))
	if err != nil {
		return Workflow{}, err
	}
	if tag.RowsAffected() == 0 {
		return Workflow{}, ErrNotFound
	}
	return s.GetWorkflow(ctx, tenantID, id)
}

// DeleteWorkflow removes the workflow; schedules/runs/tasks cascade (see
// migrations.sql note).
func (s *Store) DeleteWorkflow(ctx context.Context, tenantID, id string) error {
	tag, err := s.Pool.Exec(ctx,
		`DELETE FROM workflows WHERE tenant_id=$1::uuid AND id=$2::uuid`, tenantID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
