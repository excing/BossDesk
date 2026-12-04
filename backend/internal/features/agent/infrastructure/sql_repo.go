package infrastructure

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"bossdesk/internal/features/agent/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
)

type SQLRepository struct {
	db *db.Database
}

func NewSQLRepository(database *db.Database) *SQLRepository {
	return &SQLRepository{db: database}
}

func (r *SQLRepository) List(ctx context.Context) ([]domain.Agent, error) {
	return r.listWithFilter(ctx, "SELECT id, name, capability_desc, status, api_key_hash, api_key_prefix, api_key_plain_enc, init_token_hash, activated_at, last_seen_at, webhook_url, webhook_secret_enc, created_at, updated_at FROM agents ORDER BY created_at ASC")
}

func (r *SQLRepository) ListDispatchable(ctx context.Context) ([]domain.Agent, error) {
	return r.listWithFilter(ctx, "SELECT id, name, capability_desc, status, api_key_hash, api_key_prefix, api_key_plain_enc, init_token_hash, activated_at, last_seen_at, webhook_url, webhook_secret_enc, created_at, updated_at FROM agents WHERE status <> 'disabled' ORDER BY created_at ASC")
}

func (r *SQLRepository) listWithFilter(ctx context.Context, query string) ([]domain.Agent, error) {
	rows, err := r.db.Executor(ctx).QueryContext(ctx, query)
	if err != nil {
		return nil, apperr.Internal("list agents", err)
	}
	defer rows.Close()

	var agents []domain.Agent
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, apperr.Internal("scan agent", err)
		}
		agents = append(agents, a)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Internal("iterate agents", err)
	}
	if len(agents) == 0 {
		return []domain.Agent{}, nil
	}

	roleMap, err := r.loadRelationMap(ctx, "SELECT agent_id, role_id FROM agent_roles")
	if err != nil {
		return nil, err
	}
	memberMap, err := r.loadRelationMap(ctx, "SELECT agent_id, team_id FROM ai_team_members")
	if err != nil {
		return nil, err
	}
	managedMap, err := r.loadRelationMap(ctx, "SELECT manager_agent_id, team_id FROM agent_managed_teams")
	if err != nil {
		return nil, err
	}
	for i := range agents {
		if v, ok := roleMap[agents[i].ID]; ok {
			agents[i].RoleIDs = v
		}
		if v, ok := memberMap[agents[i].ID]; ok {
			agents[i].MemberTeamIDs = v
		}
		if v, ok := managedMap[agents[i].ID]; ok {
			agents[i].ManagedTeamIDs = v
		}
	}
	return agents, nil
}

func (r *SQLRepository) FindByID(ctx context.Context, id string) (*domain.Agent, error) {
	return r.findOne(ctx, "SELECT id, name, capability_desc, status, api_key_hash, api_key_prefix, api_key_plain_enc, init_token_hash, activated_at, last_seen_at, webhook_url, webhook_secret_enc, created_at, updated_at FROM agents WHERE id = ?", id)
}

func (r *SQLRepository) FindByAPIKeyHash(ctx context.Context, hash string) (*domain.Agent, error) {
	return r.findOne(ctx, "SELECT id, name, capability_desc, status, api_key_hash, api_key_prefix, api_key_plain_enc, init_token_hash, activated_at, last_seen_at, webhook_url, webhook_secret_enc, created_at, updated_at FROM agents WHERE api_key_hash = ?", hash)
}

func (r *SQLRepository) FindByInitTokenHash(ctx context.Context, hash string) (*domain.Agent, error) {
	return r.findOne(ctx, "SELECT id, name, capability_desc, status, api_key_hash, api_key_prefix, api_key_plain_enc, init_token_hash, activated_at, last_seen_at, webhook_url, webhook_secret_enc, created_at, updated_at FROM agents WHERE init_token_hash = ?", hash)
}

func (r *SQLRepository) findOne(ctx context.Context, query string, arg any) (*domain.Agent, error) {
	row := r.db.Executor(ctx).QueryRowContext(ctx, r.db.Rebind(query), arg)
	a, err := scanAgent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.Internal("find agent", err)
	}
	a.RoleIDs, err = r.loadSingleRelation(ctx, "SELECT role_id FROM agent_roles WHERE agent_id = ?", a.ID)
	if err != nil {
		return nil, err
	}
	a.MemberTeamIDs, err = r.loadSingleRelation(ctx, "SELECT team_id FROM ai_team_members WHERE agent_id = ?", a.ID)
	if err != nil {
		return nil, err
	}
	a.ManagedTeamIDs, err = r.loadSingleRelation(ctx, "SELECT team_id FROM agent_managed_teams WHERE manager_agent_id = ?", a.ID)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *SQLRepository) Create(ctx context.Context, a domain.Agent) error {
	q := r.db.Rebind(`
		INSERT INTO agents (
			id, name, capability_desc, status, api_key_hash, api_key_prefix,
			api_key_plain_enc, init_token_hash, activated_at, last_seen_at,
			webhook_url, webhook_secret_enc, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q,
		a.ID, a.Name, a.CapabilityDesc, a.Status, a.APIKeyHash, a.APIKeyPrefix,
		nullStr(a.APIKeyPlainEnc), nullStr(a.InitTokenHash), nullInt64(a.ActivatedAt), nullInt64(a.LastSeenAt),
		nullStr(a.WebhookURL), nullStr(a.WebhookSecretEnc), a.CreatedAt, a.UpdatedAt,
	); err != nil {
		if isAgentConflict(err) {
			return apperr.Conflict("agent name already exists")
		}
		return apperr.Internal("create agent", err)
	}
	return r.syncRelations(ctx, a)
}

func (r *SQLRepository) Update(ctx context.Context, a domain.Agent) error {
	q := r.db.Rebind(`
		UPDATE agents
		SET name = ?, capability_desc = ?, webhook_url = ?, webhook_secret_enc = ?, updated_at = ?
		WHERE id = ?
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q,
		a.Name, a.CapabilityDesc, nullStr(a.WebhookURL), nullStr(a.WebhookSecretEnc), a.UpdatedAt, a.ID,
	); err != nil {
		if isAgentConflict(err) {
			return apperr.Conflict("agent name already exists")
		}
		return apperr.Internal("update agent", err)
	}
	return r.syncRelations(ctx, a)
}

func (r *SQLRepository) UpdateCredentials(ctx context.Context, id, apiKeyHash, apiKeyPrefix, apiKeyPlainEnc, initTokenHash string, updatedAt int64) error {
	q := r.db.Rebind(`
		UPDATE agents
		SET api_key_hash = ?, api_key_prefix = ?, api_key_plain_enc = ?, init_token_hash = ?, updated_at = ?
		WHERE id = ?
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q,
		apiKeyHash, apiKeyPrefix, apiKeyPlainEnc, initTokenHash, updatedAt, id,
	); err != nil {
		return apperr.Internal("rotate agent credentials", err)
	}
	return nil
}

func (r *SQLRepository) ActivateAndClearOnboarding(ctx context.Context, id string, now int64) error {
	q := r.db.Rebind(`
		UPDATE agents
		SET status = 'active',
		    activated_at = COALESCE(activated_at, ?),
		    last_seen_at = ?,
		    api_key_plain_enc = NULL,
		    init_token_hash = NULL,
		    updated_at = ?
		WHERE id = ?
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, now, now, now, id); err != nil {
		return apperr.Internal("activate agent", err)
	}
	return nil
}

func (r *SQLRepository) TouchLastSeen(ctx context.Context, id string, now int64) error {
	q := r.db.Rebind("UPDATE agents SET last_seen_at = ? WHERE id = ?")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, now, id); err != nil {
		return apperr.Internal("touch agent last_seen_at", err)
	}
	return nil
}

func (r *SQLRepository) SetStatus(ctx context.Context, id, status string, updatedAt int64) error {
	q := r.db.Rebind("UPDATE agents SET status = ?, updated_at = ? WHERE id = ?")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, status, updatedAt, id); err != nil {
		return apperr.Internal("set agent status", err)
	}
	return nil
}

func (r *SQLRepository) Delete(ctx context.Context, id string) error {
	q := r.db.Rebind("DELETE FROM agents WHERE id = ?")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, id); err != nil {
		return apperr.Internal("delete agent", err)
	}
	return nil
}

func (r *SQLRepository) syncRelations(ctx context.Context, a domain.Agent) error {
	if err := r.replacePairs(ctx, "DELETE FROM agent_roles WHERE agent_id = ?", "INSERT INTO agent_roles (agent_id, role_id) VALUES (?, ?)", a.ID, a.RoleIDs); err != nil {
		return apperr.InvalidInput("invalid role_id in role_ids")
	}
	if err := r.replaceTimestampPairs(ctx, "DELETE FROM ai_team_members WHERE agent_id = ?", "INSERT INTO ai_team_members (agent_id, team_id, joined_at) VALUES (?, ?, ?)", a.ID, a.MemberTeamIDs, a.UpdatedAt); err != nil {
		return apperr.InvalidInput("invalid team_id in member_team_ids")
	}
	if err := r.replaceTimestampPairs(ctx, "DELETE FROM agent_managed_teams WHERE manager_agent_id = ?", "INSERT INTO agent_managed_teams (manager_agent_id, team_id, granted_at) VALUES (?, ?, ?)", a.ID, a.ManagedTeamIDs, a.UpdatedAt); err != nil {
		return apperr.InvalidInput("invalid team_id in managed_team_ids")
	}
	return nil
}

func (r *SQLRepository) replacePairs(ctx context.Context, delSQL, insSQL, ownerID string, ids []string) error {
	if _, err := r.db.Executor(ctx).ExecContext(ctx, r.db.Rebind(delSQL), ownerID); err != nil {
		return err
	}
	q := r.db.Rebind(insSQL)
	for _, id := range ids {
		if _, err := r.db.Executor(ctx).ExecContext(ctx, q, ownerID, id); err != nil {
			return err
		}
	}
	return nil
}

func (r *SQLRepository) replaceTimestampPairs(ctx context.Context, delSQL, insSQL, ownerID string, ids []string, ts int64) error {
	if _, err := r.db.Executor(ctx).ExecContext(ctx, r.db.Rebind(delSQL), ownerID); err != nil {
		return err
	}
	q := r.db.Rebind(insSQL)
	for _, id := range ids {
		if _, err := r.db.Executor(ctx).ExecContext(ctx, q, ownerID, id, ts); err != nil {
			return err
		}
	}
	return nil
}

func (r *SQLRepository) loadRelationMap(ctx context.Context, query string) (map[string][]string, error) {
	rows, err := r.db.Executor(ctx).QueryContext(ctx, query)
	if err != nil {
		return nil, apperr.Internal("load agent relations", err)
	}
	defer rows.Close()
	out := make(map[string][]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, apperr.Internal("scan agent relation", err)
		}
		out[k] = append(out[k], v)
	}
	return out, rows.Err()
}

func (r *SQLRepository) loadSingleRelation(ctx context.Context, query, ownerID string) ([]string, error) {
	rows, err := r.db.Executor(ctx).QueryContext(ctx, r.db.Rebind(query), ownerID)
	if err != nil {
		return nil, apperr.Internal("load agent relation", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, apperr.Internal("scan agent relation", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanAgent(s scanner) (domain.Agent, error) {
	var a domain.Agent
	var plainEnc, initHash, webhookURL, webhookSec sql.NullString
	var activatedAt, lastSeenAt sql.NullInt64
	err := s.Scan(
		&a.ID, &a.Name, &a.CapabilityDesc, &a.Status, &a.APIKeyHash, &a.APIKeyPrefix,
		&plainEnc, &initHash, &activatedAt, &lastSeenAt,
		&webhookURL, &webhookSec, &a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		return a, err
	}
	if plainEnc.Valid {
		a.APIKeyPlainEnc = &plainEnc.String
	}
	if initHash.Valid {
		a.InitTokenHash = &initHash.String
	}
	if activatedAt.Valid {
		a.ActivatedAt = &activatedAt.Int64
	}
	if lastSeenAt.Valid {
		a.LastSeenAt = &lastSeenAt.Int64
	}
	if webhookURL.Valid {
		a.WebhookURL = &webhookURL.String
	}
	if webhookSec.Valid {
		a.WebhookSecretEnc = &webhookSec.String
	}
	a.RoleIDs = []string{}
	a.MemberTeamIDs = []string{}
	a.ManagedTeamIDs = []string{}
	return a, nil
}

func nullStr(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func nullInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func isAgentConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate key")
}
