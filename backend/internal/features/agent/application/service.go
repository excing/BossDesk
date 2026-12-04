package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"bossdesk/internal/features/agent/domain"
	rbacdomain "bossdesk/internal/features/rbac/domain"
	settingsapp "bossdesk/internal/features/settings/application"
	teamdomain "bossdesk/internal/features/team/domain"
	"bossdesk/internal/shared/crypto"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

// View is the Admin-safe JSON representation of an Agent.
type View struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	CapabilityDesc string   `json:"capability_desc"`
	Status         string   `json:"status"`
	APIKeyPrefix   string   `json:"api_key_prefix"`
	HasPendingInit bool     `json:"has_pending_init"`
	ActivatedAt    *int64   `json:"activated_at"`
	LastSeenAt     *int64   `json:"last_seen_at"`
	WebhookURL     *string  `json:"webhook_url"`
	HasWebhookSec  bool     `json:"has_webhook_secret"`
	RoleIDs        []string `json:"role_ids"`
	MemberTeamIDs  []string `json:"member_team_ids"`
	ManagedTeamIDs []string `json:"managed_team_ids"`
	CreatedAt      int64    `json:"created_at"`
	UpdatedAt      int64    `json:"updated_at"`
}

// CreatedView includes the one-time onboarding URL generated at creation or rotation.
type CreatedView struct {
	Agent   View   `json:"agent"`
	InitURL string `json:"init_url"`
}

// SaveCommand creates or updates an Agent.
type SaveCommand struct {
	Name           string   `json:"name"`
	CapabilityDesc string   `json:"capability_desc"`
	WebhookURL     *string  `json:"webhook_url"`
	WebhookSecret  *string  `json:"webhook_secret"`
	RoleIDs        []string `json:"role_ids"`
	MemberTeamIDs  []string `json:"member_team_ids"`
	ManagedTeamIDs []string `json:"managed_team_ids"`
}

// AgentProfile is the self-view returned to an authenticated Agent.
type AgentProfile struct {
	ID             string                     `json:"id"`
	Name           string                     `json:"name"`
	CapabilityDesc string                     `json:"capability_desc"`
	Status         string                     `json:"status"`
	Permissions    []string                   `json:"permissions"`
	ManagedMembers []teamdomain.ManagedMember `json:"managed_members"`
}

// Service manages personal AI Agents, onboarding handbooks, and Agent authentication.
type Service struct {
	db        *db.Database
	repo      domain.Repository
	rbacRepo  rbacdomain.Repository
	teamRepo  teamdomain.Repository
	settings  *settingsapp.Service
	masterKey string
}

func NewService(
	database *db.Database,
	repo domain.Repository,
	rbacRepo rbacdomain.Repository,
	teamRepo teamdomain.Repository,
	settingsSvc *settingsapp.Service,
	masterKey string,
) *Service {
	return &Service{
		db:        database,
		repo:      repo,
		rbacRepo:  rbacRepo,
		teamRepo:  teamRepo,
		settings:  settingsSvc,
		masterKey: masterKey,
	}
}

func (s *Service) List(ctx context.Context) ([]View, error) {
	items, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(items))
	for _, a := range items {
		out = append(out, toView(a))
	}
	return out, nil
}

func (s *Service) Create(ctx context.Context, cmd SaveCommand) (*CreatedView, error) {
	cmd.Name = strings.TrimSpace(cmd.Name)
	cmd.CapabilityDesc = strings.TrimSpace(cmd.CapabilityDesc)
	if cmd.Name == "" || cmd.CapabilityDesc == "" {
		return nil, apperr.InvalidInput("agent name and capability_desc are required")
	}

	rawKey, keyPrefix, keyHash, encKey, rawInit, initHash, err := s.generateCredentials()
	if err != nil {
		return nil, err
	}
	_ = rawKey

	var webhookURL, webhookSecretEnc *string
	if cmd.WebhookURL != nil && strings.TrimSpace(*cmd.WebhookURL) != "" {
		u := strings.TrimSpace(*cmd.WebhookURL)
		webhookURL = &u
	}
	if cmd.WebhookSecret != nil && strings.TrimSpace(*cmd.WebhookSecret) != "" {
		enc, err := crypto.EncryptString(s.masterKey, strings.TrimSpace(*cmd.WebhookSecret))
		if err != nil {
			return nil, apperr.Internal("encrypt webhook secret", err)
		}
		webhookSecretEnc = &enc
	}

	now := db.NowMs()
	agent := domain.Agent{
		ID:               db.NewID(),
		Name:             cmd.Name,
		CapabilityDesc:   cmd.CapabilityDesc,
		Status:           domain.StatusPendingActivation,
		APIKeyHash:       keyHash,
		APIKeyPrefix:     keyPrefix,
		APIKeyPlainEnc:   &encKey,
		InitTokenHash:    &initHash,
		WebhookURL:       webhookURL,
		WebhookSecretEnc: webhookSecretEnc,
		RoleIDs:          httpkit.DedupeStrings(cmd.RoleIDs),
		MemberTeamIDs:    httpkit.DedupeStrings(cmd.MemberTeamIDs),
		ManagedTeamIDs:   httpkit.DedupeStrings(cmd.ManagedTeamIDs),
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		return s.repo.Create(ctx, agent)
	}); err != nil {
		return nil, err
	}

	created, err := s.repo.FindByID(ctx, agent.ID)
	if err != nil {
		return nil, err
	}
	initURL, err := s.buildInitURL(ctx, rawInit)
	if err != nil {
		return nil, err
	}
	return &CreatedView{Agent: toView(*created), InitURL: initURL}, nil
}

func (s *Service) Update(ctx context.Context, id string, cmd SaveCommand) (*View, error) {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, apperr.NotFound("agent not found")
	}
	cmd.Name = strings.TrimSpace(cmd.Name)
	cmd.CapabilityDesc = strings.TrimSpace(cmd.CapabilityDesc)
	if cmd.Name == "" || cmd.CapabilityDesc == "" {
		return nil, apperr.InvalidInput("agent name and capability_desc are required")
	}

	updated := *existing
	updated.Name = cmd.Name
	updated.CapabilityDesc = cmd.CapabilityDesc
	if cmd.WebhookURL != nil {
		u := strings.TrimSpace(*cmd.WebhookURL)
		if u == "" {
			updated.WebhookURL = nil
		} else {
			updated.WebhookURL = &u
		}
	}
	if cmd.WebhookSecret != nil {
		sec := strings.TrimSpace(*cmd.WebhookSecret)
		if sec == "" {
			updated.WebhookSecretEnc = nil
		} else {
			enc, err := crypto.EncryptString(s.masterKey, sec)
			if err != nil {
				return nil, apperr.Internal("encrypt webhook secret", err)
			}
			updated.WebhookSecretEnc = &enc
		}
	}
	if cmd.RoleIDs != nil {
		updated.RoleIDs = httpkit.DedupeStrings(cmd.RoleIDs)
	}
	if cmd.MemberTeamIDs != nil {
		updated.MemberTeamIDs = httpkit.DedupeStrings(cmd.MemberTeamIDs)
	}
	if cmd.ManagedTeamIDs != nil {
		updated.ManagedTeamIDs = httpkit.DedupeStrings(cmd.ManagedTeamIDs)
	}
	updated.UpdatedAt = db.NowMs()

	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		return s.repo.Update(ctx, updated)
	}); err != nil {
		return nil, err
	}
	refreshed, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toView(*refreshed)
	return &v, nil
}

func (s *Service) RotateCredentials(ctx context.Context, id string) (*CreatedView, error) {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, apperr.NotFound("agent not found")
	}
	_, keyPrefix, keyHash, encKey, rawInit, initHash, err := s.generateCredentials()
	if err != nil {
		return nil, err
	}
	if err := s.repo.UpdateCredentials(ctx, id, keyHash, keyPrefix, encKey, initHash, db.NowMs()); err != nil {
		return nil, err
	}
	refreshed, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	initURL, err := s.buildInitURL(ctx, rawInit)
	if err != nil {
		return nil, err
	}
	return &CreatedView{Agent: toView(*refreshed), InitURL: initURL}, nil
}

func (s *Service) SetStatus(ctx context.Context, id, targetStatus string) (*View, error) {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, apperr.NotFound("agent not found")
	}
	if targetStatus != domain.StatusActive && targetStatus != domain.StatusDisabled {
		return nil, apperr.InvalidInput("status must be active or disabled")
	}
	nextStatus := targetStatus
	if targetStatus == domain.StatusActive && existing.ActivatedAt == nil {
		nextStatus = domain.StatusPendingActivation
	}
	if err := s.repo.SetStatus(ctx, id, nextStatus, db.NowMs()); err != nil {
		return nil, err
	}
	refreshed, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toView(*refreshed)
	return &v, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return apperr.NotFound("agent not found")
	}
	return s.repo.Delete(ctx, id)
}

// GetHandbookMarkdown renders the pure-English AI onboarding Employee Handbook.
// Once the Agent completes its first authenticated call, the token becomes invalid (410 Gone).
func (s *Service) GetHandbookMarkdown(ctx context.Context, rawInitToken string) (string, error) {
	if strings.TrimSpace(rawInitToken) == "" {
		return "", apperr.Gone("onboarding link is invalid or expired")
	}
	hash := crypto.SHA256Hex(rawInitToken)
	ag, err := s.repo.FindByInitTokenHash(ctx, hash)
	if err != nil {
		return "", err
	}
	if ag == nil || ag.APIKeyPlainEnc == nil || *ag.APIKeyPlainEnc == "" {
		return "", apperr.Gone("onboarding link has expired after activation; ask admin to rotate credentials if needed")
	}
	if ag.Status == domain.StatusDisabled {
		return "", apperr.Forbidden("agent is disabled")
	}
	rawKey, err := crypto.DecryptString(s.masterKey, *ag.APIKeyPlainEnc)
	if err != nil {
		return "", apperr.Internal("decrypt onboarding api key", err)
	}

	perms, err := s.rbacRepo.ListPermissionsByAgentID(ctx, ag.ID)
	if err != nil {
		return "", err
	}
	managedMembers, err := s.teamRepo.ListManagedMembers(ctx, ag.ID)
	if err != nil {
		return "", err
	}
	cfg, err := s.settings.GetInternal(ctx)
	if err != nil {
		return "", err
	}

	baseURL := cfg.PublicBaseURL
	mcpConfig := map[string]any{
		"mcpServers": map[string]any{
			"bossdesk": map[string]any{
				"type": "streamable-http",
				"url":  baseURL + "/mcp",
				"headers": map[string]string{
					"Authorization": "Bearer " + rawKey,
				},
			},
			"bossdesk-sse": map[string]any{
				"type": "sse",
				"url":  baseURL + "/mcp/sse",
				"headers": map[string]string{
					"Authorization": "Bearer " + rawKey,
				},
			},
		},
	}
	mcpJSON, _ := json.MarshalIndent(mcpConfig, "", "  ")

	var b strings.Builder
	fmt.Fprintf(&b, "# BossDesk Agent Onboarding Handbook\n\n")
	fmt.Fprintf(&b, "> Keep this document private. Your API key is shown **only before first activation**; once you make your first authenticated API or MCP call, this onboarding URL expires immediately.\n\n")
	fmt.Fprintf(&b, "## 1. Identity & Profile\n\n")
	fmt.Fprintf(&b, "- **Agent ID**: `%s`\n", ag.ID)
	fmt.Fprintf(&b, "- **Agent Name**: %s\n", ag.Name)
	fmt.Fprintf(&b, "- **Capability**: %s\n", ag.CapabilityDesc)
	fmt.Fprintf(&b, "- **API Base URL**: `%s/api/v1`\n\n", baseURL)

	fmt.Fprintf(&b, "## 2. Permissions\n\n")
	if len(perms) == 0 {
		fmt.Fprintf(&b, "- _(No permissions assigned yet)_\n\n")
	} else {
		for _, p := range perms {
			fmt.Fprintf(&b, "- `%s`\n", p)
		}
		fmt.Fprintf(&b, "\n")
	}

	fmt.Fprintf(&b, "## 3. Managed AI Team Scope\n\n")
	if len(managedMembers) == 0 {
		fmt.Fprintf(&b, "- _(You are not authorized to dispatch tasks to other agents)_\n\n")
	} else {
		for _, m := range managedMembers {
			fmt.Fprintf(&b, "- Team **%s** (`%s`) -> Agent **%s** (`%s`): %s\n", m.TeamName, m.TeamID, m.AgentName, m.AgentID, m.CapabilityDesc)
		}
		fmt.Fprintf(&b, "\n")
	}

	fmt.Fprintf(&b, "## 4. Authentication Credentials\n\n")
	fmt.Fprintf(&b, "- **API Key**: `%s`\n", rawKey)
	fmt.Fprintf(&b, "- **HTTP Header**: `Authorization: Bearer %s`\n\n", rawKey)

	fmt.Fprintf(&b, "## 5. Activation Step (Required First Call)\n\n")
	fmt.Fprintf(&b, "Verify connectivity and activate your agent immediately via REST or MCP (`activate_agent`):\n\n")
	fmt.Fprintf(&b, "```bash\ncurl -X POST \"%s/api/v1/agent/activate\" \\\n  -H \"Authorization: Bearer %s\"\n```\n\n", baseURL, rawKey)

	fmt.Fprintf(&b, "## 6. MCP Configuration (Streamable HTTP & SSE)\n\n")
	fmt.Fprintf(&b, "```json\n%s\n```\n\n", string(mcpJSON))
	fmt.Fprintf(&b, "Available MCP Resources: `bossdesk://profile`, `bossdesk://inbox/unread`, `bossdesk://tasks/ready`.\n\n")

	fmt.Fprintf(&b, "## 7. REST API Quick Reference\n\n")
	fmt.Fprintf(&b, "- `GET %s/api/v1/agent/profile` — View profile, permissions, and managed team members.\n", baseURL)
	fmt.Fprintf(&b, "- `GET %s/api/v1/agent/tasks` — List tasks assigned to you (supports `scope=assigned|dispatched|tree`, `root_task_id`, `status`, `has_unread_events=true|false`, `sort_by=priority|due_at|created_at`).\n", baseURL)
	fmt.Fprintf(&b, "- `POST %s/api/v1/agent/tasks` — (Managers with `task:create`) Create and assign a task to an agent in your managed AI Teams.\n", baseURL)
	fmt.Fprintf(&b, "- `GET %s/api/v1/agent/tasks/{id}` — Inspect task detail, unread events/user feedback, subtask summary, and deduplicated prerequisite deliverables.\n", baseURL)
	fmt.Fprintf(&b, "- `POST %s/api/v1/agent/tasks/{id}/claim` — Claim a `ready` or `reopened` task.\n", baseURL)
	fmt.Fprintf(&b, "- `PATCH %s/api/v1/agent/tasks/{id}/progress` — Report progress (`0..100`) and `progress_note`.\n", baseURL)
	fmt.Fprintf(&b, "- `POST %s/api/v1/agent/tasks/{id}/submit` — Submit final status (`completed` or `failed`), `result_summary_md`, `result_status_note`, `result_payload`, and `deliverable_file_ids`.\n", baseURL)
	fmt.Fprintf(&b, "- `POST %s/api/v1/agent/tasks/{id}/review` — (Requires `task:review`) Review a completed prerequisite task (or any descendant task under a node task assigned to you) with `decision` (`approved`/`rejected`) and `reason`.\n", baseURL)
	fmt.Fprintf(&b, "- `POST %s/api/v1/agent/tasks/{id}/split` — (Managers with `task:split`) Split a task into subtasks with sibling prerequisites inside your managed AI Teams.\n", baseURL)
	fmt.Fprintf(&b, "- `GET %s/api/v1/agent/events` & `POST %s/api/v1/agent/events/ack` — Read inbox events and mark them read.\n", baseURL, baseURL)
	fmt.Fprintf(&b, "- `POST %s/api/v1/files` (`multipart/form-data`, form field name: `file`) & `GET %s/api/v1/files/{id}/download` — Upload and download authorized task/event files.\n", baseURL, baseURL)

	return b.String(), nil
}

// AuthenticateAndActivate validates an Agent API Key, activates pending onboarding on first call, and resolves RBAC permissions.
func (s *Service) AuthenticateAndActivate(ctx context.Context, rawAPIKey string) (httpkit.Principal, error) {
	if strings.TrimSpace(rawAPIKey) == "" {
		return httpkit.Principal{}, apperr.Unauthorized("missing agent api key")
	}
	ag, err := s.repo.FindByAPIKeyHash(ctx, crypto.SHA256Hex(rawAPIKey))
	if err != nil {
		return httpkit.Principal{}, err
	}
	if ag == nil {
		return httpkit.Principal{}, apperr.Unauthorized("invalid agent api key")
	}
	if ag.Status == domain.StatusDisabled {
		return httpkit.Principal{}, apperr.Forbidden("agent is disabled")
	}

	now := db.NowMs()
	if ag.Status == domain.StatusPendingActivation || ag.InitTokenHash != nil || ag.APIKeyPlainEnc != nil {
		if err := s.repo.ActivateAndClearOnboarding(ctx, ag.ID, now); err != nil {
			return httpkit.Principal{}, err
		}
	} else {
		if err := s.repo.TouchLastSeen(ctx, ag.ID, now); err != nil {
			return httpkit.Principal{}, err
		}
	}

	perms, err := s.rbacRepo.ListPermissionsByAgentID(ctx, ag.ID)
	if err != nil {
		return httpkit.Principal{}, err
	}
	permSet := make(map[string]struct{}, len(perms))
	for _, p := range perms {
		permSet[p] = struct{}{}
	}
	return httpkit.Principal{
		IsAdmin:     false,
		ActorID:     ag.ID,
		Permissions: permSet,
	}, nil
}

func (s *Service) GetProfile(ctx context.Context, agentID string) (*AgentProfile, error) {
	ag, err := s.repo.FindByID(ctx, agentID)
	if err != nil {
		return nil, err
	}
	if ag == nil {
		return nil, apperr.NotFound("agent not found")
	}
	perms, err := s.rbacRepo.ListPermissionsByAgentID(ctx, agentID)
	if err != nil {
		return nil, err
	}
	members, err := s.teamRepo.ListManagedMembers(ctx, agentID)
	if err != nil {
		return nil, err
	}
	return &AgentProfile{
		ID:             ag.ID,
		Name:           ag.Name,
		CapabilityDesc: ag.CapabilityDesc,
		Status:         ag.Status,
		Permissions:    perms,
		ManagedMembers: members,
	}, nil
}

// GetWebhookTarget returns webhook URL and decrypted secret if configured and agent is active.
func (s *Service) GetWebhookTarget(ctx context.Context, agentID string) (url string, secret string, ok bool, err error) {
	ag, err := s.repo.FindByID(ctx, agentID)
	if err != nil || ag == nil || ag.Status == domain.StatusDisabled || ag.WebhookURL == nil || *ag.WebhookURL == "" {
		return "", "", false, err
	}
	if ag.WebhookSecretEnc != nil && *ag.WebhookSecretEnc != "" {
		secret, err = crypto.DecryptString(s.masterKey, *ag.WebhookSecretEnc)
		if err != nil {
			return "", "", false, apperr.Internal("decrypt webhook secret", err)
		}
	}
	return *ag.WebhookURL, secret, true, nil
}

func (s *Service) generateCredentials() (rawKey, keyPrefix, keyHash, encKey, rawInit, initHash string, err error) {
	randKey, err := crypto.RandomToken(32)
	if err != nil {
		return "", "", "", "", "", "", apperr.Internal("generate api key", err)
	}
	rawKey = "bd_ak_" + randKey
	keyPrefix = rawKey
	if len(keyPrefix) > 14 {
		keyPrefix = keyPrefix[:14]
	}
	keyHash = crypto.SHA256Hex(rawKey)
	encKey, err = crypto.EncryptString(s.masterKey, rawKey)
	if err != nil {
		return "", "", "", "", "", "", apperr.Internal("encrypt api key", err)
	}
	rawInit, err = crypto.RandomToken(32)
	if err != nil {
		return "", "", "", "", "", "", apperr.Internal("generate init token", err)
	}
	initHash = crypto.SHA256Hex(rawInit)
	return rawKey, keyPrefix, keyHash, encKey, rawInit, initHash, nil
}

func (s *Service) buildInitURL(ctx context.Context, rawInitToken string) (string, error) {
	cfg, err := s.settings.GetInternal(ctx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/api/v1/init/%s", cfg.PublicBaseURL, rawInitToken), nil
}

func toView(a domain.Agent) View {
	return View{
		ID:             a.ID,
		Name:           a.Name,
		CapabilityDesc: a.CapabilityDesc,
		Status:         a.Status,
		APIKeyPrefix:   a.APIKeyPrefix,
		HasPendingInit: a.InitTokenHash != nil,
		ActivatedAt:    a.ActivatedAt,
		LastSeenAt:     a.LastSeenAt,
		WebhookURL:     a.WebhookURL,
		HasWebhookSec:  a.WebhookSecretEnc != nil && *a.WebhookSecretEnc != "",
		RoleIDs:        a.RoleIDs,
		MemberTeamIDs:  a.MemberTeamIDs,
		ManagedTeamIDs: a.ManagedTeamIDs,
		CreatedAt:      a.CreatedAt,
		UpdatedAt:      a.UpdatedAt,
	}
}
