package store

import "context"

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
