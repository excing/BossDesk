package domain

import "context"

// Agent statuses.
const (
	StatusPendingActivation = "pending_activation"
	StatusActive            = "active"
	StatusDisabled          = "disabled"
)

// Agent represents a personal AI Agent managed in BossDesk.
type Agent struct {
	ID               string
	Name             string
	CapabilityDesc   string
	Status           string
	APIKeyHash       string
	APIKeyPrefix     string
	APIKeyPlainEnc   *string
	InitTokenHash    *string
	ActivatedAt      *int64
	LastSeenAt       *int64
	WebhookURL       *string
	WebhookSecretEnc *string
	RoleIDs          []string
	MemberTeamIDs    []string
	ManagedTeamIDs   []string
	CreatedAt        int64
	UpdatedAt        int64
}

// Repository persists Agent entities and their role/team associations.
type Repository interface {
	List(ctx context.Context) ([]Agent, error)
	ListDispatchable(ctx context.Context) ([]Agent, error)
	FindByID(ctx context.Context, id string) (*Agent, error)
	FindByAPIKeyHash(ctx context.Context, hash string) (*Agent, error)
	FindByInitTokenHash(ctx context.Context, hash string) (*Agent, error)
	Create(ctx context.Context, agent Agent) error
	Update(ctx context.Context, agent Agent) error
	UpdateCredentials(ctx context.Context, id, apiKeyHash, apiKeyPrefix, apiKeyPlainEnc, initTokenHash string, updatedAt int64) error
	ActivateAndClearOnboarding(ctx context.Context, id string, now int64) error
	TouchLastSeen(ctx context.Context, id string, now int64) error
	SetStatus(ctx context.Context, id, status string, updatedAt int64) error
	Delete(ctx context.Context, id string) error
}
