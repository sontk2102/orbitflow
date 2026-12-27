package store

import "context"

// ListDLQ returns dead-letter tasks with their workflow name.
func (s *Store) ListDLQ(ctx context.Context, tenantID string, limit int) ([]Task, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx,
		`SELECT t.id::text, t.run_id::text, t.node_id, t.type, t.label, t.status,
		        t.attempt, t.max_attempts, t.priority, t.depends_on, t.config,
		        t.available_at, t.lease_owner, t.lease_expires_at, t.fencing_token,
		        t.started_at, t.finished_at, t.output, t.error, t.tenant_id::text,
		        t.timeout_seconds, r.workflow_name
		 FROM tasks t JOIN runs r ON r.id=t.run_id
		 WHERE t.tenant_id=$1::uuid AND t.status='dead_letter'
		 ORDER BY t.finished_at DESC NULLS LAST LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		var t Task
		if err := rows.Scan(&t.ID, &t.RunID, &t.NodeID, &t.Type, &t.Label, &t.Status,
			&t.Attempt, &t.MaxAttempts, &t.Priority, &t.DependsOn, &t.Config,
			&t.AvailableAt, &t.LeaseOwner, &t.LeaseExpiresAt, &t.FencingToken,
			&t.StartedAt, &t.FinishedAt, &t.Output, &t.Error, &t.TenantID,
			&t.TimeoutSeconds, &t.WorkflowName); err != nil {
			return nil, err
		}
		if t.DependsOn == nil {
			t.DependsOn = []string{}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
