package infrastructure

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"bossdesk/internal/features/team/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
)

type SQLRepository struct {
	db *db.Database
}

func NewSQLRepository(database *db.Database) *SQLRepository {
	return &SQLRepository{db: database}
}

func (r *SQLRepository) List(ctx context.Context) ([]domain.Team, error) {
	rows, err := r.db.Executor(ctx).QueryContext(ctx, `
		SELECT id, name, description, created_at, updated_at
		FROM ai_teams ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, apperr.Internal("list ai teams", err)
	}
	defer rows.Close()

	var teams []domain.Team
	for rows.Next() {
		var t domain.Team
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, apperr.Internal("scan ai team", err)
		}
		t.MemberIDs = []string{}
		teams = append(teams, t)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Internal("iterate ai teams", err)
	}
	if len(teams) == 0 {
		return []domain.Team{}, nil
	}

	mRows, err := r.db.Executor(ctx).QueryContext(ctx, "SELECT team_id, agent_id FROM ai_team_members ORDER BY joined_at ASC")
	if err != nil {
		return nil, apperr.Internal("list ai team members", err)
	}
	defer mRows.Close()
	members := make(map[string][]string, len(teams))
	for mRows.Next() {
		var teamID, agentID string
		if err := mRows.Scan(&teamID, &agentID); err != nil {
			return nil, apperr.Internal("scan ai team member", err)
		}
		members[teamID] = append(members[teamID], agentID)
	}
	for i := range teams {
		if ms, ok := members[teams[i].ID]; ok {
			teams[i].MemberIDs = ms
		}
	}
	return teams, nil
}

func (r *SQLRepository) FindByID(ctx context.Context, id string) (*domain.Team, error) {
	var t domain.Team
	q := r.db.Rebind("SELECT id, name, description, created_at, updated_at FROM ai_teams WHERE id = ?")
	err := r.db.Executor(ctx).QueryRowContext(ctx, q, id).Scan(&t.ID, &t.Name, &t.Description, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.Internal("find ai team", err)
	}
	qMembers := r.db.Rebind("SELECT agent_id FROM ai_team_members WHERE team_id = ? ORDER BY joined_at ASC")
	rows, err := r.db.Executor(ctx).QueryContext(ctx, qMembers, id)
	if err != nil {
		return nil, apperr.Internal("query team members", err)
	}
	defer rows.Close()
	t.MemberIDs = []string{}
	for rows.Next() {
		var aid string
		if err := rows.Scan(&aid); err != nil {
			return nil, apperr.Internal("scan team member", err)
		}
		t.MemberIDs = append(t.MemberIDs, aid)
	}
	return &t, rows.Err()
}

func (r *SQLRepository) Create(ctx context.Context, team domain.Team) error {
	q := r.db.Rebind("INSERT INTO ai_teams (id, name, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?)")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, team.ID, team.Name, team.Description, team.CreatedAt, team.UpdatedAt); err != nil {
		if isTeamConflict(err) {
			return apperr.Conflict("ai team name already exists")
		}
		return apperr.Internal("create ai team", err)
	}
	return nil
}

func (r *SQLRepository) Update(ctx context.Context, team domain.Team) error {
	q := r.db.Rebind("UPDATE ai_teams SET name = ?, description = ?, updated_at = ? WHERE id = ?")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, team.Name, team.Description, team.UpdatedAt, team.ID); err != nil {
		if isTeamConflict(err) {
			return apperr.Conflict("ai team name already exists")
		}
		return apperr.Internal("update ai team", err)
	}
	return nil
}

func (r *SQLRepository) Delete(ctx context.Context, id string) error {
	q := r.db.Rebind("DELETE FROM ai_teams WHERE id = ?")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, id); err != nil {
		return apperr.Internal("delete ai team", err)
	}
	return nil
}

func (r *SQLRepository) SetMembers(ctx context.Context, teamID string, memberIDs []string, joinedAt int64) error {
	qDel := r.db.Rebind("DELETE FROM ai_team_members WHERE team_id = ?")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, qDel, teamID); err != nil {
		return apperr.Internal("clear team members", err)
	}
	qIns := r.db.Rebind("INSERT INTO ai_team_members (team_id, agent_id, joined_at) VALUES (?, ?, ?)")
	for _, aid := range memberIDs {
		if _, err := r.db.Executor(ctx).ExecContext(ctx, qIns, teamID, aid, joinedAt); err != nil {
			return apperr.InvalidInput("invalid agent_id in member_ids: " + aid)
		}
	}
	return nil
}

func (r *SQLRepository) ListManagedMembers(ctx context.Context, managerAgentID string) ([]domain.ManagedMember, error) {
	q := r.db.Rebind(`
		SELECT t.id, t.name, a.id, a.name, a.capability_desc, a.status
		FROM agent_managed_teams amt
		JOIN ai_teams t ON t.id = amt.team_id
		JOIN ai_team_members tm ON tm.team_id = t.id
		JOIN agents a ON a.id = tm.agent_id
		WHERE amt.manager_agent_id = ? AND a.status <> 'disabled'
		ORDER BY t.name ASC, a.name ASC
	`)
	rows, err := r.db.Executor(ctx).QueryContext(ctx, q, managerAgentID)
	if err != nil {
		return nil, apperr.Internal("list managed members", err)
	}
	defer rows.Close()
	out := []domain.ManagedMember{}
	for rows.Next() {
		var m domain.ManagedMember
		if err := rows.Scan(&m.TeamID, &m.TeamName, &m.AgentID, &m.AgentName, &m.CapabilityDesc, &m.Status); err != nil {
			return nil, apperr.Internal("scan managed member", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *SQLRepository) CanAgentManageTarget(ctx context.Context, managerAgentID, targetAgentID string) (bool, error) {
	q := r.db.Rebind(`
		SELECT COUNT(1)
		FROM agent_managed_teams amt
		JOIN ai_team_members tm ON tm.team_id = amt.team_id
		JOIN agents a ON a.id = tm.agent_id
		WHERE amt.manager_agent_id = ? AND tm.agent_id = ? AND a.status <> 'disabled'
	`)
	var count int
	if err := r.db.Executor(ctx).QueryRowContext(ctx, q, managerAgentID, targetAgentID).Scan(&count); err != nil {
		return false, apperr.Internal("check team management scope", err)
	}
	return count > 0, nil
}

func isTeamConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate key")
}
