package application

import (
	"context"
	"strings"

	"bossdesk/internal/features/rbac/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/i18n"
)

// PermissionView represents a localized permission entry for the Admin UI.
type PermissionView struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// SaveRoleCommand creates or updates a role.
type SaveRoleCommand struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

// Service manages RBAC roles and permission queries.
type Service struct {
	db   *db.Database
	repo domain.Repository
}

func NewService(database *db.Database, repo domain.Repository) *Service {
	return &Service{db: database, repo: repo}
}

// Bootstrap creates default system roles only when they do not already exist.
func (s *Service) Bootstrap(ctx context.Context) error {
	now := db.NowMs()
	defaults := []domain.Role{
		{
			ID:          db.NewID(),
			Code:        "executor",
			Name:        "Executor",
			Description: "Standard execution agent: reads, claims, updates, and submits its own assigned tasks.",
			IsSystem:    true,
			Permissions: []string{
				domain.PermTaskReadOwn, domain.PermTaskClaim, domain.PermTaskUpdateOwn, domain.PermTaskSubmitOwn,
				domain.PermTaskReview, domain.PermFileUpload, domain.PermFileDownload,
			},
			CreatedAt: now,
			UpdatedAt: now,
		},
		{
			ID:          db.NewID(),
			Code:        "manager",
			Name:        "Project Manager",
			Description: "Management agent: executes own tasks and splits/creates/assigns tasks within managed AI Teams.",
			IsSystem:    true,
			Permissions: []string{
				domain.PermTaskReadOwn, domain.PermTaskClaim, domain.PermTaskUpdateOwn, domain.PermTaskSubmitOwn,
				domain.PermTaskCreate, domain.PermTaskSplit, domain.PermTaskManageDeps, domain.PermTaskReview,
				domain.PermFileUpload, domain.PermFileDownload,
			},
			CreatedAt: now,
			UpdatedAt: now,
		},
		{
			ID:          db.NewID(),
			Code:        "steward",
			Name:        "Steward",
			Description: "Highest-privilege personal steward agent suitable as fallback dispatcher.",
			IsSystem:    true,
			Permissions: []string{
				domain.PermTaskReadOwn, domain.PermTaskClaim, domain.PermTaskUpdateOwn, domain.PermTaskSubmitOwn,
				domain.PermTaskCreate, domain.PermTaskSplit, domain.PermTaskManageDeps, domain.PermTaskReview,
				domain.PermFileUpload, domain.PermFileDownload,
			},
			CreatedAt: now,
			UpdatedAt: now,
		},
	}
	return s.repo.EnsureSystemRoles(ctx, defaults)
}

func (s *Service) ListPermissions(lang i18n.Lang) []PermissionView {
	out := make([]PermissionView, 0, len(domain.AllPermissions))
	for _, p := range domain.AllPermissions {
		name, desc := p.NameEn, p.DescEn
		if lang == i18n.LangZh {
			name, desc = p.NameZh, p.DescZh
		}
		out = append(out, PermissionView{Code: p.Code, Name: name, Description: desc})
	}
	return out
}

func (s *Service) ListRoles(ctx context.Context) ([]domain.Role, error) {
	return s.repo.List(ctx)
}

func (s *Service) CreateRole(ctx context.Context, cmd SaveRoleCommand) (*domain.Role, error) {
	perms, err := validateRoleCommand(&cmd)
	if err != nil {
		return nil, err
	}
	now := db.NowMs()
	role := domain.Role{
		ID:          db.NewID(),
		Code:        cmd.Code,
		Name:        cmd.Name,
		Description: cmd.Description,
		IsSystem:    false,
		Permissions: perms,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		return s.repo.Create(ctx, role)
	}); err != nil {
		return nil, err
	}
	return &role, nil
}

func (s *Service) UpdateRole(ctx context.Context, id string, cmd SaveRoleCommand) (*domain.Role, error) {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, apperr.NotFound("role not found")
	}
	if cmd.Code == "" {
		cmd.Code = existing.Code
	}
	perms, err := validateRoleCommand(&cmd)
	if err != nil {
		return nil, err
	}
	updated := *existing
	if !existing.IsSystem {
		updated.Code = cmd.Code
	}
	updated.Name = cmd.Name
	updated.Description = cmd.Description
	updated.Permissions = perms
	updated.UpdatedAt = db.NowMs()

	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		return s.repo.Update(ctx, updated)
	}); err != nil {
		return nil, err
	}
	return &updated, nil
}

func (s *Service) DeleteRole(ctx context.Context, id string) error {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return apperr.NotFound("role not found")
	}
	if existing.IsSystem {
		return apperr.Forbidden("system built-in role cannot be deleted")
	}
	return s.repo.Delete(ctx, id)
}

func validateRoleCommand(cmd *SaveRoleCommand) ([]string, error) {
	cmd.Code = strings.TrimSpace(cmd.Code)
	cmd.Name = strings.TrimSpace(cmd.Name)
	cmd.Description = strings.TrimSpace(cmd.Description)
	if cmd.Code == "" || cmd.Name == "" {
		return nil, apperr.InvalidInput("role code and name are required")
	}
	seen := make(map[string]struct{}, len(cmd.Permissions))
	perms := make([]string, 0, len(cmd.Permissions))
	for _, p := range cmd.Permissions {
		code := strings.TrimSpace(p)
		if !domain.IsValidPermission(code) {
			return nil, apperr.InvalidInput("unknown permission code: " + code)
		}
		if _, dup := seen[code]; !dup {
			seen[code] = struct{}{}
			perms = append(perms, code)
		}
	}
	return perms, nil
}
