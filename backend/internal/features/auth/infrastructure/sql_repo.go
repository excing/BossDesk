package infrastructure

import (
	"context"
	"database/sql"
	"errors"

	"bossdesk/internal/features/auth/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
)

// SQLRepository implements auth domain.Repository for both PostgreSQL and SQLite.
type SQLRepository struct {
	db *db.Database
}

// NewSQLRepository constructs a SQLRepository.
func NewSQLRepository(database *db.Database) *SQLRepository {
	return &SQLRepository{db: database}
}

func (r *SQLRepository) EnsureBootstrap(ctx context.Context, user domain.AdminUser) error {
	var count int
	qCheck := r.db.Rebind("SELECT COUNT(1) FROM admin_users")
	if err := r.db.Executor(ctx).QueryRowContext(ctx, qCheck).Scan(&count); err != nil {
		return apperr.Internal("check admin bootstrap", err)
	}
	if count > 0 {
		return nil
	}
	qInsert := r.db.Rebind(`
		INSERT INTO admin_users (id, username, password_hash, token_version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, qInsert,
		user.ID, user.Username, user.PasswordHash, user.TokenVersion, user.CreatedAt, user.UpdatedAt,
	); err != nil {
		return apperr.Internal("insert bootstrap admin", err)
	}
	return nil
}

func (r *SQLRepository) FindByUsername(ctx context.Context, username string) (*domain.AdminUser, error) {
	return r.findOne(ctx, "SELECT id, username, password_hash, token_version, created_at, updated_at FROM admin_users WHERE username = ?", username)
}

func (r *SQLRepository) FindByID(ctx context.Context, id string) (*domain.AdminUser, error) {
	return r.findOne(ctx, "SELECT id, username, password_hash, token_version, created_at, updated_at FROM admin_users WHERE id = ?", id)
}

func (r *SQLRepository) findOne(ctx context.Context, query string, arg any) (*domain.AdminUser, error) {
	var u domain.AdminUser
	err := r.db.Executor(ctx).QueryRowContext(ctx, r.db.Rebind(query), arg).Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.TokenVersion, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.Internal("query admin user", err)
	}
	return &u, nil
}

func (r *SQLRepository) UpdatePassword(ctx context.Context, id, newHash string, updatedAt int64) error {
	q := r.db.Rebind("UPDATE admin_users SET password_hash = ?, token_version = token_version + 1, updated_at = ? WHERE id = ?")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, newHash, updatedAt, id); err != nil {
		return apperr.Internal("update admin password", err)
	}
	return nil
}
