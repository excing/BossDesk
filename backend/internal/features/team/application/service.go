package application

import (
	"context"
	"strings"

	"bossdesk/internal/features/team/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

type SaveTeamCommand struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	MemberIDs   []string `json:"member_ids"`
}

type Service struct {
	db   *db.Database
	repo domain.Repository
}

func NewService(database *db.Database, repo domain.Repository) *Service {
	return &Service{db: database, repo: repo}
}

func (s *Service) List(ctx context.Context) ([]domain.Team, error) {
	return s.repo.List(ctx)
}

func (s *Service) Create(ctx context.Context, cmd SaveTeamCommand) (*domain.Team, error) {
	cmd.Name = strings.TrimSpace(cmd.Name)
	cmd.Description = strings.TrimSpace(cmd.Description)
	if cmd.Name == "" {
		return nil, apperr.InvalidInput("team name is required")
	}
	now := db.NowMs()
	team := domain.Team{
		ID:          db.NewID(),
		Name:        cmd.Name,
		Description: cmd.Description,
		MemberIDs:   httpkit.DedupeStrings(cmd.MemberIDs),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, team); err != nil {
			return err
		}
		if len(team.MemberIDs) > 0 {
			return s.repo.SetMembers(ctx, team.ID, team.MemberIDs, now)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.repo.FindByID(ctx, team.ID)
}

func (s *Service) Update(ctx context.Context, id string, cmd SaveTeamCommand) (*domain.Team, error) {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, apperr.NotFound("ai team not found")
	}
	cmd.Name = strings.TrimSpace(cmd.Name)
	cmd.Description = strings.TrimSpace(cmd.Description)
	if cmd.Name == "" {
		return nil, apperr.InvalidInput("team name is required")
	}
	now := db.NowMs()
	existing.Name = cmd.Name
	existing.Description = cmd.Description
	existing.UpdatedAt = now
	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		if err := s.repo.Update(ctx, *existing); err != nil {
			return err
		}
		if cmd.MemberIDs != nil {
			return s.repo.SetMembers(ctx, id, httpkit.DedupeStrings(cmd.MemberIDs), now)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.repo.FindByID(ctx, id)
}

func (s *Service) SetMembers(ctx context.Context, id string, memberIDs []string) (*domain.Team, error) {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, apperr.NotFound("ai team not found")
	}
	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		return s.repo.SetMembers(ctx, id, httpkit.DedupeStrings(memberIDs), db.NowMs())
	}); err != nil {
		return nil, err
	}
	return s.repo.FindByID(ctx, id)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return apperr.NotFound("ai team not found")
	}
	return s.repo.Delete(ctx, id)
}
