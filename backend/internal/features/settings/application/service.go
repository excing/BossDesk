package application

import (
	"context"
	"strings"

	"bossdesk/internal/features/settings/domain"
	"bossdesk/internal/shared/crypto"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
)

// View is the sanitized Admin-facing view of system settings.
type View struct {
	DefaultAgentID *string `json:"default_agent_id"`
	JevEnabled     bool    `json:"jev_enabled"`
	JevBaseURL     string  `json:"jev_base_url"`
	JevModel       string  `json:"jev_model"`
	HasJevAPIKey   bool    `json:"has_jev_api_key"`
	JevAPIKeyMask  string  `json:"jev_api_key_mask,omitempty"`
	PublicBaseURL  string  `json:"public_base_url"`
	UpdatedAt      int64   `json:"updated_at"`
}

// InternalConfig exposes decrypted Jev credentials for internal dispatch use only.
type InternalConfig struct {
	DefaultAgentID *string
	JevEnabled     bool
	JevBaseURL     string
	JevAPIKey      string
	JevModel       string
	PublicBaseURL  string
}

// UpdateCommand updates system settings. Nil JevAPIKey preserves the current secret.
type UpdateCommand struct {
	DefaultAgentID *string `json:"default_agent_id"`
	JevEnabled     bool    `json:"jev_enabled"`
	JevBaseURL     string  `json:"jev_base_url"`
	JevAPIKey      *string `json:"jev_api_key"`
	JevModel       string  `json:"jev_model"`
	PublicBaseURL  string  `json:"public_base_url"`
}

// Service manages singleton workspace configuration.
type Service struct {
	repo      domain.Repository
	masterKey string
}

func NewService(repo domain.Repository, masterKey string) *Service {
	return &Service{repo: repo, masterKey: masterKey}
}

func (s *Service) Bootstrap(ctx context.Context, publicBaseURL string) error {
	return s.repo.EnsureDefault(ctx, strings.TrimRight(publicBaseURL, "/"), db.NowMs())
}

func (s *Service) GetView(ctx context.Context) (*View, error) {
	cfg, err := s.repo.Get(ctx)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		return nil, apperr.NotFound("system settings not initialized")
	}
	mask := ""
	hasKey := cfg.JevAPIKeyEnc != ""
	if hasKey {
		if plain, err := crypto.DecryptString(s.masterKey, cfg.JevAPIKeyEnc); err == nil && plain != "" {
			mask = maskSecret(plain)
		}
	}
	return &View{
		DefaultAgentID: cfg.DefaultAgentID,
		JevEnabled:     cfg.JevEnabled,
		JevBaseURL:     cfg.JevBaseURL,
		JevModel:       cfg.JevModel,
		HasJevAPIKey:   hasKey,
		JevAPIKeyMask:  mask,
		PublicBaseURL:  cfg.PublicBaseURL,
		UpdatedAt:      cfg.UpdatedAt,
	}, nil
}

func (s *Service) GetInternal(ctx context.Context) (*InternalConfig, error) {
	cfg, err := s.repo.Get(ctx)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		return nil, apperr.NotFound("system settings not initialized")
	}
	plainKey := ""
	if cfg.JevAPIKeyEnc != "" {
		var decErr error
		plainKey, decErr = crypto.DecryptString(s.masterKey, cfg.JevAPIKeyEnc)
		if decErr != nil {
			return nil, apperr.Internal("decrypt jev api key", decErr)
		}
	}
	return &InternalConfig{
		DefaultAgentID: cfg.DefaultAgentID,
		JevEnabled:     cfg.JevEnabled,
		JevBaseURL:     cfg.JevBaseURL,
		JevAPIKey:      plainKey,
		JevModel:       cfg.JevModel,
		PublicBaseURL:  cfg.PublicBaseURL,
	}, nil
}

func (s *Service) Update(ctx context.Context, cmd UpdateCommand) (*View, error) {
	existing, err := s.repo.Get(ctx)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, apperr.NotFound("system settings not initialized")
	}

	var defaultAgentID *string
	if cmd.DefaultAgentID != nil && strings.TrimSpace(*cmd.DefaultAgentID) != "" {
		aid := strings.TrimSpace(*cmd.DefaultAgentID)
		ok, err := s.repo.AgentExistsAndEnabled(ctx, aid)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, apperr.InvalidInput("default_agent_id must reference an existing non-disabled agent")
		}
		defaultAgentID = &aid
	}

	encKey := existing.JevAPIKeyEnc
	if cmd.JevAPIKey != nil {
		trimmedKey := strings.TrimSpace(*cmd.JevAPIKey)
		if trimmedKey == "" {
			encKey = ""
		} else {
			encKey, err = crypto.EncryptString(s.masterKey, trimmedKey)
			if err != nil {
				return nil, apperr.Internal("encrypt jev api key", err)
			}
		}
	}

	publicBase := strings.TrimRight(strings.TrimSpace(cmd.PublicBaseURL), "/")
	if publicBase == "" {
		publicBase = existing.PublicBaseURL
	}

	updated := domain.SystemSettings{
		DefaultAgentID: defaultAgentID,
		JevEnabled:     cmd.JevEnabled,
		JevBaseURL:     strings.TrimRight(strings.TrimSpace(cmd.JevBaseURL), "/"),
		JevAPIKeyEnc:   encKey,
		JevModel:       strings.TrimSpace(cmd.JevModel),
		PublicBaseURL:  publicBase,
		UpdatedAt:      db.NowMs(),
	}
	if err := s.repo.Update(ctx, updated); err != nil {
		return nil, err
	}
	return s.GetView(ctx)
}

func maskSecret(s string) string {
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "****" + s[len(s)-4:]
}
