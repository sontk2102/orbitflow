package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.Name, &u.TenantID, &u.TenantName, &u.Role, &u.PasswordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

const userCols = `u.id::text, u.email, u.name, u.tenant_id::text, t.name, u.role, u.password_hash`

func (s *Store) GetUserByEmail(ctx context.Context, email string) (User, error) {
	return scanUser(s.Pool.QueryRow(ctx,
		`SELECT `+userCols+` FROM users u JOIN tenants t ON t.id=u.tenant_id WHERE u.email=$1`, email))
}

func (s *Store) GetUserByID(ctx context.Context, id string) (User, error) {
	return scanUser(s.Pool.QueryRow(ctx,
		`SELECT `+userCols+` FROM users u JOIN tenants t ON t.id=u.tenant_id WHERE u.id=$1::uuid`, id))
}

// AuthenticateAPIKey resolves a key hash to its owning user and key name,
// and stamps last_used_at.
func (s *Store) AuthenticateAPIKey(ctx context.Context, hash string) (User, string, error) {
	var u User
	var keyID, keyName string
	err := s.Pool.QueryRow(ctx,
		`SELECT `+userCols+`, k.id::text, k.name
		 FROM api_keys k JOIN users u ON u.id=k.user_id JOIN tenants t ON t.id=u.tenant_id
		 WHERE k.key_hash=$1`, hash).
		Scan(&u.ID, &u.Email, &u.Name, &u.TenantID, &u.TenantName, &u.Role, &u.PasswordHash, &keyID, &keyName)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, "", ErrNotFound
	}
	if err != nil {
		return u, "", err
	}
	_, _ = s.Pool.Exec(ctx, `UPDATE api_keys SET last_used_at=now() WHERE id=$1::uuid`, keyID)
	return u, keyName, nil
}
