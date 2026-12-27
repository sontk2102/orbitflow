package store

import "context"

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
