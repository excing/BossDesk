package infrastructure

import (
	"context"
	"database/sql"
	"errors"

	"bossdesk/internal/features/settings/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
)

type SQLRepository struct {
	db *db.Database
}

func NewSQLRepository(database *db.Database) *SQLRepository {
	return &SQLRepository{db: database}
}

func (r *SQLRepository) EnsureDefault(ctx context.Context, publicBaseURL string, updatedAt int64) error {
	var count int
	if err := r.db.Executor(ctx).QueryRowContext(ctx, "SELECT COUNT(1) FROM system_settings WHERE id = 1").Scan(&count); err != nil {
		return apperr.Internal("check system settings", err)
	}
	if count > 0 {
		return nil
	}
	q := r.db.Rebind(`
		INSERT INTO system_settings (id, default_agent_id, jev_enabled, jev_base_url, jev_api_key_enc, jev_model, public_base_url, updated_at)
		VALUES (1, NULL, ?, '', '', '', ?, ?)
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, true, publicBaseURL, updatedAt); err != nil {
		return apperr.Internal("insert default system settings", err)
	}
	return nil
}

func (r *SQLRepository) Get(ctx context.Context) (*domain.SystemSettings, error) {
	var s domain.SystemSettings
	var defAgent sql.NullString
	err := r.db.Executor(ctx).QueryRowContext(ctx, `
		SELECT default_agent_id, jev_enabled, jev_base_url, jev_api_key_enc, jev_model, public_base_url, updated_at
		FROM system_settings WHERE id = 1
	`).Scan(&defAgent, &s.JevEnabled, &s.JevBaseURL, &s.JevAPIKeyEnc, &s.JevModel, &s.PublicBaseURL, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.Internal("query system settings", err)
	}
	if defAgent.Valid {
		s.DefaultAgentID = &defAgent.String
	}
	return &s, nil
}

func (r *SQLRepository) Update(ctx context.Context, s domain.SystemSettings) error {
	var defAgent any
	if s.DefaultAgentID != nil {
		defAgent = *s.DefaultAgentID
	}
	q := r.db.Rebind(`
		UPDATE system_settings
		SET default_agent_id = ?, jev_enabled = ?, jev_base_url = ?, jev_api_key_enc = ?, jev_model = ?, public_base_url = ?, updated_at = ?
		WHERE id = 1
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q,
		defAgent, s.JevEnabled, s.JevBaseURL, s.JevAPIKeyEnc, s.JevModel, s.PublicBaseURL, s.UpdatedAt,
	); err != nil {
		return apperr.Internal("update system settings", err)
	}
	return nil
}

func (r *SQLRepository) AgentExistsAndEnabled(ctx context.Context, agentID string) (bool, error) {
	var count int
	q := r.db.Rebind("SELECT COUNT(1) FROM agents WHERE id = ? AND status <> 'disabled'")
	if err := r.db.Executor(ctx).QueryRowContext(ctx, q, agentID).Scan(&count); err != nil {
		return false, apperr.Internal("check default agent", err)
	}
	return count > 0, nil
}
