package store

import "context"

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

// Audit records an important action. Best-effort: a failed audit insert
// must never fail the user-visible operation, so errors are swallowed
// after being returned to the caller's log via the returned error being
// ignored at call sites with `_ =`.
func (s *Store) Audit(ctx context.Context, tenantID, actor, action, entity, entityID, detail string) {
	_, _ = s.Pool.Exec(ctx,
		`INSERT INTO audit_logs(tenant_id, actor, action, entity, entity_id, detail)
		 VALUES ($1::uuid,$2,$3,$4,$5,$6)`,
		tenantID, actor, action, entity, entityID, detail)
}
