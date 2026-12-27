package store

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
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
