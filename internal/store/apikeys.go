package store

import "context"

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
