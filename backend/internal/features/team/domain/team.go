package domain

import "context"

// Team represents an AI Team group that agents can join and managerial agents can govern.
type Team struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	MemberIDs   []string `json:"member_ids"`
	CreatedAt   int64    `json:"created_at"`
	UpdatedAt   int64    `json:"updated_at"`
}

// ManagedMember describes an agent reachable within a manager agent's authorized teams.
type ManagedMember struct {
	TeamID         string `json:"team_id"`
	TeamName       string `json:"team_name"`
	AgentID        string `json:"agent_id"`
	AgentName      string `json:"agent_name"`
	CapabilityDesc string `json:"capability_desc"`
	Status         string `json:"status"`
}

// Repository persists AI Teams and memberships.
type Repository interface {
	List(ctx context.Context) ([]Team, error)
	FindByID(ctx context.Context, id string) (*Team, error)
	Create(ctx context.Context, team Team) error
	Update(ctx context.Context, team Team) error
	Delete(ctx context.Context, id string) error
	SetMembers(ctx context.Context, teamID string, memberIDs []string, joinedAt int64) error
	ListManagedMembers(ctx context.Context, managerAgentID string) ([]ManagedMember, error)
	CanAgentManageTarget(ctx context.Context, managerAgentID, targetAgentID string) (bool, error)
}
