package store

import (
	"context"
	"time"

	"orbitflow/internal/domain"
)

func (s *Store) ListWorkers(ctx context.Context) ([]Worker, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT id, name, hostname, status, concurrency, running_tasks,
		        last_heartbeat_at, started_at
		 FROM workers ORDER BY started_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Worker{}
	for rows.Next() {
		var w Worker
		if err := rows.Scan(&w.ID, &w.Name, &w.Hostname, &w.Status, &w.Concurrency,
			&w.RunningTasks, &w.LastHeartbeatAt, &w.StartedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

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

func (s *Store) ListAudit(ctx context.Context, tenantID string, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx,
		`SELECT id, actor, action, entity, entity_id, detail, created_at
		 FROM audit_logs WHERE tenant_id=$1::uuid ORDER BY id DESC LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var a AuditEntry
		if err := rows.Scan(&a.ID, &a.Actor, &a.Action, &a.Entity, &a.EntityID, &a.Detail, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ListAPIKeys(ctx context.Context, tenantID string) ([]APIKey, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT id::text, name, prefix, created_at, last_used_at
		 FROM api_keys WHERE tenant_id=$1::uuid ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIKey{}
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.CreatedAt, &k.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) CreateAPIKey(ctx context.Context, tenantID, userID, name, prefix, hash string) (APIKey, error) {
	var k APIKey
	err := s.Pool.QueryRow(ctx,
		`INSERT INTO api_keys(tenant_id,user_id,name,prefix,key_hash)
		 VALUES ($1::uuid,$2::uuid,$3,$4,$5)
		 RETURNING id::text, name, prefix, created_at, last_used_at`,
		tenantID, userID, name, prefix, hash).
		Scan(&k.ID, &k.Name, &k.Prefix, &k.CreatedAt, &k.LastUsedAt)
	return k, err
}

func (s *Store) DeleteAPIKey(ctx context.Context, tenantID, id string) error {
	tag, err := s.Pool.Exec(ctx,
		`DELETE FROM api_keys WHERE tenant_id=$1::uuid AND id=$2::uuid`, tenantID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Overview aggregates everything the dashboard needs for one tenant.
func (s *Store) Overview(ctx context.Context, tenantID string) (Overview, error) {
	var ov Overview
	ov.Series = []SeriesPoint{}
	ov.RecentFailures = []Run{}
	ov.Queue = []QueueCount{}

	err := s.Pool.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM workflows WHERE tenant_id=$1::uuid),
		  (SELECT count(*) FROM runs WHERE tenant_id=$1::uuid),
		  (SELECT count(*) FROM runs WHERE tenant_id=$1::uuid AND status IN ('pending','running')),
		  (SELECT count(*) FROM runs WHERE tenant_id=$1::uuid AND status='succeeded'),
		  (SELECT count(*) FROM runs WHERE tenant_id=$1::uuid AND status='failed'),
		  (SELECT count(*) FROM tasks WHERE tenant_id=$1::uuid AND status IN ('ready','retry_wait')),
		  (SELECT count(*) FROM tasks WHERE tenant_id=$1::uuid AND status='running'),
		  (SELECT count(*) FROM tasks WHERE tenant_id=$1::uuid AND status='dead_letter'),
		  (SELECT count(*) FROM workers WHERE status='online'),
		  (SELECT count(*) FROM workers)`, tenantID).Scan(
		&ov.Counts.Workflows, &ov.Counts.RunsTotal, &ov.Counts.RunsRunning,
		&ov.Counts.RunsSucceeded, &ov.Counts.RunsFailed, &ov.Counts.TasksReady,
		&ov.Counts.TasksRunning, &ov.Counts.DLQ, &ov.Counts.WorkersOnline,
		&ov.Counts.WorkersTotal)
	if err != nil {
		return ov, err
	}

	finished := ov.Counts.RunsSucceeded + ov.Counts.RunsFailed
	if finished > 0 {
		ov.SuccessRate = float64(ov.Counts.RunsSucceeded) / float64(finished)
	}
	var avg *float64
	if err := s.Pool.QueryRow(ctx,
		`SELECT avg(EXTRACT(EPOCH FROM (finished_at - started_at)))
		 FROM runs WHERE tenant_id=$1::uuid AND finished_at IS NOT NULL AND started_at IS NOT NULL`,
		tenantID).Scan(&avg); err != nil {
		return ov, err
	}
	if avg != nil {
		ov.AvgRunSeconds = *avg
	}

	// 24 hourly buckets ending at the current hour, zero-filled.
	now := time.Now().UTC().Truncate(time.Hour)
	start := now.Add(-23 * time.Hour)
	buckets := make(map[time.Time]*SeriesPoint, 24)
	for i := 0; i < 24; i++ {
		h := start.Add(time.Duration(i) * time.Hour)
		ov.Series = append(ov.Series, SeriesPoint{Hour: h.Format(time.RFC3339)})
		buckets[h] = &ov.Series[len(ov.Series)-1]
	}
	rows, err := s.Pool.Query(ctx,
		`SELECT date_trunc('hour', finished_at AT TIME ZONE 'UTC'), status, count(*)
		 FROM runs
		 WHERE tenant_id=$1::uuid AND finished_at >= $2 AND status IN ('succeeded','failed')
		 GROUP BY 1, 2`, tenantID, start)
	if err != nil {
		return ov, err
	}
	for rows.Next() {
		var hour time.Time
		var status string
		var count int
		if err := rows.Scan(&hour, &status, &count); err != nil {
			rows.Close()
			return ov, err
		}
		if p, ok := buckets[hour.UTC()]; ok {
			if status == domain.RunSucceeded {
				p.Succeeded = count
			} else {
				p.Failed = count
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return ov, err
	}

	failures, err := s.ListRuns(ctx, tenantID, domain.RunFailed, "", 5)
	if err != nil {
		return ov, err
	}
	ov.RecentFailures = failures

	// Queue depth by status; every known status present, even at zero.
	statuses := []string{
		domain.TaskPending, domain.TaskReady, domain.TaskRunning, domain.TaskRetryWait,
		domain.TaskSucceeded, domain.TaskDeadLetter, domain.TaskSkipped,
		domain.TaskCancelled, domain.TaskDiscarded,
	}
	counts := make(map[string]int)
	qRows, err := s.Pool.Query(ctx,
		`SELECT status, count(*) FROM tasks WHERE tenant_id=$1::uuid GROUP BY status`, tenantID)
	if err != nil {
		return ov, err
	}
	for qRows.Next() {
		var st string
		var c int
		if err := qRows.Scan(&st, &c); err != nil {
			qRows.Close()
			return ov, err
		}
		counts[st] = c
	}
	qRows.Close()
	if err := qRows.Err(); err != nil {
		return ov, err
	}
	for _, st := range statuses {
		ov.Queue = append(ov.Queue, QueueCount{Status: st, Count: counts[st]})
	}
	return ov, nil
}

// GlobalCounts feeds /metrics (not tenant-scoped; operational data only).
func (s *Store) GlobalCounts(ctx context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	rows, err := s.Pool.Query(ctx, `
		SELECT 'workflows', count(*) FROM workflows
		UNION ALL SELECT 'runs', count(*) FROM runs
		UNION ALL SELECT 'runs_running', count(*) FROM runs WHERE status IN ('pending','running')
		UNION ALL SELECT 'runs_succeeded', count(*) FROM runs WHERE status='succeeded'
		UNION ALL SELECT 'runs_failed', count(*) FROM runs WHERE status='failed'
		UNION ALL SELECT 'tasks_ready', count(*) FROM tasks WHERE status IN ('ready','retry_wait')
		UNION ALL SELECT 'tasks_running', count(*) FROM tasks WHERE status='running'
		UNION ALL SELECT 'tasks_dead_letter', count(*) FROM tasks WHERE status='dead_letter'
		UNION ALL SELECT 'workers_online', count(*) FROM workers WHERE status='online'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var v int64
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}
