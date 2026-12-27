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
