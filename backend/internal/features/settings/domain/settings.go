package domain

import "context"

// SystemSettings holds singleton workspace settings including Jev LLM config and fallback default agent.
type SystemSettings struct {
	DefaultAgentID  *string
	JevEnabled      bool
	JevBaseURL      string
	JevAPIKeyEnc    string
	JevModel        string
	PublicBaseURL   string
	UpdatedAt       int64
}

// Repository persists singleton workspace settings.
type Repository interface {
	EnsureDefault(ctx context.Context, publicBaseURL string, updatedAt int64) error
	Get(ctx context.Context) (*SystemSettings, error)
	Update(ctx context.Context, s SystemSettings) error
	AgentExistsAndEnabled(ctx context.Context, agentID string) (bool, error)
}
