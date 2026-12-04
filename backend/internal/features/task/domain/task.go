package domain

import "context"

// Task statuses.
const (
	StatusBlocked    = "blocked"
	StatusReady      = "ready"
	StatusInProgress = "in_progress"
	StatusReopened   = "reopened"
	StatusCompleted  = "completed"
	StatusFailed     = "failed"
	StatusCancelled  = "cancelled"
)

// Task priorities.
const (
	PriorityLow    = "low"
	PriorityMedium = "medium"
	PriorityHigh   = "high"
	PriorityUrgent = "urgent"
)

// Dispatch modes.
const (
	DispatchManual          = "manual"
	DispatchJev             = "jev"
	DispatchDefaultFallback = "default_fallback"
)

// Attachment kinds.
const (
	AttachmentContext     = "context"
	AttachmentDeliverable = "deliverable"
)

// Review statuses (independent from task execution status).
const (
	ReviewPending  = "pending"
	ReviewApproved = "approved"
	ReviewRejected = "rejected"
	ReviewReopened = "reopened"
)

// Task is the core aggregate root.
type Task struct {
	ID               string  `json:"id"`
	SeqNo            int64   `json:"seq_no"`
	RootTaskID       *string `json:"root_task_id"`
	ParentTaskID     *string `json:"parent_task_id"`
	Title            string  `json:"title"`
	Description      string  `json:"description"`
	Priority         string  `json:"priority"`
	Status           string  `json:"status"`
	ReviewStatus     string  `json:"review_status"`
	ReviewReason     string  `json:"review_reason"`
	ReviewerID       *string `json:"reviewer_id"`
	ReviewedAt       *int64  `json:"reviewed_at"`
	Progress         int     `json:"progress"`
	ProgressNote     string  `json:"progress_note"`
	CreatorID        string  `json:"creator_id"`
	AssignerID       string  `json:"assigner_id"`
	AssigneeID       *string `json:"assignee_id"`
	DispatchMode     string  `json:"dispatch_mode"`
	DueAt            *int64  `json:"due_at"`
	StartedAt        *int64  `json:"started_at"`
	CompletedAt      *int64  `json:"completed_at"`
	ResultSummaryMD  *string `json:"result_summary_md"`
	ResultStatusNote *string `json:"result_status_note"`
	ResultPayload    *string `json:"result_payload"`
	CreatedAt        int64   `json:"created_at"`
	UpdatedAt        int64   `json:"updated_at"`
}

func (t Task) IsNotStarted() bool {
	return t.Status == StatusBlocked || t.Status == StatusReady
}

func (t Task) IsTerminal() bool {
	return t.Status == StatusCompleted || t.Status == StatusFailed || t.Status == StatusCancelled
}

// ResetStaleApproval clears an earlier review approval when a task is reopened indirectly or re-completed.
func (t *Task) ResetStaleApproval() {
	if t.ReviewStatus == ReviewApproved {
		t.ReviewStatus = ReviewReopened
		t.ReviewReason = ""
		t.ReviewerID = nil
		t.ReviewedAt = nil
	}
}

func IsValidPriority(p string) bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh, PriorityUrgent:
		return true
	default:
		return false
	}
}

// AttachmentView represents an attached file on a task.
type AttachmentView struct {
	FileID       string `json:"file_id"`
	Kind         string `json:"kind"`
	OriginalName string `json:"original_name"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
}

// SubtaskSummary summarizes the status distribution of child subtasks.
type SubtaskSummary struct {
	Total       int  `json:"total"`
	Blocked     int  `json:"blocked"`
	Ready       int  `json:"ready"`
	InProgress  int  `json:"in_progress"`
	Reopened    int  `json:"reopened"`
	Completed   int  `json:"completed"`
	Failed      int  `json:"failed"`
	Cancelled   int  `json:"cancelled"`
	AllTerminal bool `json:"all_terminal"`
}

// PrerequisiteDeliverable holds an upstream prerequisite task and its outputs (deduplicated by TaskID).
type PrerequisiteDeliverable struct {
	TaskID           string           `json:"task_id"`
	SeqNo            int64            `json:"seq_no"`
	Title            string           `json:"title"`
	Status           string           `json:"status"`
	AssigneeID       *string          `json:"assignee_id"`
	ResultSummaryMD  *string          `json:"result_summary_md"`
	ResultStatusNote *string          `json:"result_status_note"`
	ResultPayload    *string          `json:"result_payload"`
	Deliverables     []AttachmentView `json:"deliverables"`
	CompletedAt      *int64           `json:"completed_at"`
}

// ListFilter filters task queries.
type ListFilter struct {
	Scope            string // "assigned" (default for agents) | "dispatched" | "tree"
	AssigneeID       string
	AssignerID       string
	RootTaskID       string
	TreeOwnerActorID string
	CallerActorID    string
	HasUnreadEvents  *bool
	Status           string
	ParentTaskID     string
	SortBy           string // "created_at" (default), "priority", "due_at"
	Limit            int
	Offset           int
}

// JevRoleInfo describes a role's human/LLM-readable identity for Jev matching.
type JevRoleInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// JevCandidate describes an eligible agent passed to Jev LLM matching.
type JevCandidate struct {
	ID             string        `json:"id"`
	Name           string        `json:"name"`
	CapabilityDesc string        `json:"capability_desc"`
	Roles          []JevRoleInfo `json:"roles"`
}

// JevDispatcher selects the best matching agent via OpenAI-compatible chat completions.
type JevDispatcher interface {
	MatchAgent(ctx context.Context, baseURL, apiKey, model, taskTitle, taskDesc string, candidates []JevCandidate) (agentID string, reason string, err error)
}

// Repository persists tasks, dependencies, and attachments.
type Repository interface {
	NextSeqNo(ctx context.Context) (int64, error)
	Create(ctx context.Context, t Task) error
	FindByID(ctx context.Context, id string) (*Task, error)
	FindByIDs(ctx context.Context, ids []string) (map[string]Task, error)
	List(ctx context.Context, filter ListFilter) ([]Task, error)
	UpdateFields(ctx context.Context, t Task) error

	SetDependencies(ctx context.Context, taskID string, predecessorIDs []string, createdAt int64) error
	ListPredecessorIDs(ctx context.Context, taskID string) ([]string, error)
	ListSuccessorIDs(ctx context.Context, predecessorTaskID string) ([]string, error)
	FindActiveDependentTask(ctx context.Context, predecessorTaskID, assigneeID string) (*Task, error)
	LockTree(ctx context.Context, taskID string) error
	ListChildTasks(ctx context.Context, parentTaskID string) ([]Task, error)
	SummarizeSubtasks(ctx context.Context, parentTaskIDs []string) (map[string]SubtaskSummary, error)
	AllPredecessorsCompleted(ctx context.Context, taskID string) (bool, error)
	HasUnfinishedSubtasks(ctx context.Context, parentTaskID string) (bool, error)
	HasDependencyPath(ctx context.Context, fromTaskID, targetTaskID string) (bool, error)

	AddAttachments(ctx context.Context, taskID string, fileIDs []string, kind string, createdAt int64) error
	ListAttachmentsByTaskIDs(ctx context.Context, taskIDs []string) (map[string][]AttachmentView, error)
}
