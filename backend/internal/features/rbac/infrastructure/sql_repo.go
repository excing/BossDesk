package infrastructure

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"bossdesk/internal/features/rbac/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
)

type SQLRepository struct {
	db *db.Database
}

func NewSQLRepository(database *db.Database) *SQLRepository {
	return &SQLRepository{db: database}
}

func (r *SQLRepository) EnsureSystemRoles(ctx context.Context, roles []domain.Role) error {
	return r.db.WithTx(ctx, func(ctx context.Context) error {
		for _, role := range roles {
			var count int
			qCheck := r.db.Rebind("SELECT COUNT(1) FROM roles WHERE code = ?")
			if err := r.db.Executor(ctx).QueryRowContext(ctx, qCheck, role.Code).Scan(&count); err != nil {
				return apperr.Internal("check system role", err)
			}
			if count > 0 {
				continue
			}
			if err := r.Create(ctx, role); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *SQLRepository) List(ctx context.Context) ([]domain.Role, error) {
	rows, err := r.db.Executor(ctx).QueryContext(ctx, `
		SELECT id, code, name, description, is_system, created_at, updated_at
		FROM roles ORDER BY is_system DESC, created_at ASC
	`)
	if err != nil {
		return nil, apperr.Internal("list roles", err)
	}
	defer rows.Close()

	var roles []domain.Role
	for rows.Next() {
		var item domain.Role
		if err := rows.Scan(&item.ID, &item.Code, &item.Name, &item.Description, &item.IsSystem, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, apperr.Internal("scan role", err)
		}
		item.Permissions = []string{}
		roles = append(roles, item)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Internal("iterate roles", err)
	}
	if len(roles) == 0 {
		return []domain.Role{}, nil
	}

	permRows, err := r.db.Executor(ctx).QueryContext(ctx, "SELECT role_id, permission_code FROM role_permissions ORDER BY permission_code ASC")
	if err != nil {
		return nil, apperr.Internal("list role permissions", err)
	}
	defer permRows.Close()

	permMap := make(map[string][]string, len(roles))
	for permRows.Next() {
		var roleID, perm string
		if err := permRows.Scan(&roleID, &perm); err != nil {
			return nil, apperr.Internal("scan role permission", err)
		}
		permMap[roleID] = append(permMap[roleID], perm)
	}
	for i := range roles {
		if ps, ok := permMap[roles[i].ID]; ok {
			roles[i].Permissions = ps
		}
	}
	return roles, nil
}

func (r *SQLRepository) FindByID(ctx context.Context, id string) (*domain.Role, error) {
	var item domain.Role
	q := r.db.Rebind("SELECT id, code, name, description, is_system, created_at, updated_at FROM roles WHERE id = ?")
	err := r.db.Executor(ctx).QueryRowContext(ctx, q, id).Scan(
		&item.ID, &item.Code, &item.Name, &item.Description, &item.IsSystem, &item.CreatedAt, &item.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.Internal("find role", err)
	}
	perms, err := r.loadPermissions(ctx, id)
	if err != nil {
		return nil, err
	}
	item.Permissions = perms
	return &item, nil
}

func (r *SQLRepository) loadPermissions(ctx context.Context, roleID string) ([]string, error) {
	q := r.db.Rebind("SELECT permission_code FROM role_permissions WHERE role_id = ? ORDER BY permission_code ASC")
	rows, err := r.db.Executor(ctx).QueryContext(ctx, q, roleID)
	if err != nil {
		return nil, apperr.Internal("query role permissions", err)
	}
	defer rows.Close()
	perms := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, apperr.Internal("scan permission", err)
		}
		perms = append(perms, p)
	}
	return perms, rows.Err()
}

func (r *SQLRepository) Create(ctx context.Context, role domain.Role) error {
	q := r.db.Rebind(`
		INSERT INTO roles (id, code, name, description, is_system, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q,
		role.ID, role.Code, role.Name, role.Description, role.IsSystem, role.CreatedAt, role.UpdatedAt,
	); err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflict("role code already exists")
		}
		return apperr.Internal("create role", err)
	}
	return r.replacePermissions(ctx, role.ID, role.Permissions)
}

func (r *SQLRepository) Update(ctx context.Context, role domain.Role) error {
	q := r.db.Rebind(`
		UPDATE roles SET code = ?, name = ?, description = ?, updated_at = ? WHERE id = ?
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q,
		role.Code, role.Name, role.Description, role.UpdatedAt, role.ID,
	); err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflict("role code already exists")
		}
		return apperr.Internal("update role", err)
	}
	return r.replacePermissions(ctx, role.ID, role.Permissions)
}

func (r *SQLRepository) replacePermissions(ctx context.Context, roleID string, perms []string) error {
	qDel := r.db.Rebind("DELETE FROM role_permissions WHERE role_id = ?")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, qDel, roleID); err != nil {
		return apperr.Internal("clear role permissions", err)
	}
	qIns := r.db.Rebind("INSERT INTO role_permissions (role_id, permission_code) VALUES (?, ?)")
	for _, p := range perms {
		if _, err := r.db.Executor(ctx).ExecContext(ctx, qIns, roleID, p); err != nil {
			return apperr.Internal("insert role permission", err)
		}
	}
	return nil
}

func (r *SQLRepository) Delete(ctx context.Context, id string) error {
	q := r.db.Rebind("DELETE FROM roles WHERE id = ?")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, id); err != nil {
		return apperr.Internal("delete role", err)
	}
	return nil
}

func (r *SQLRepository) ListPermissionsByAgentID(ctx context.Context, agentID string) ([]string, error) {
	q := r.db.Rebind(`
		SELECT DISTINCT rp.permission_code
		FROM agent_roles ar
		JOIN role_permissions rp ON rp.role_id = ar.role_id
		WHERE ar.agent_id = ?
		ORDER BY rp.permission_code ASC
	`)
	rows, err := r.db.Executor(ctx).QueryContext(ctx, q, agentID)
	if err != nil {
		return nil, apperr.Internal("list agent permissions", err)
	}
	defer rows.Close()
	perms := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, apperr.Internal("scan agent permission", err)
		}
		perms = append(perms, p)
	}
	return perms, rows.Err()
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate key")
}
