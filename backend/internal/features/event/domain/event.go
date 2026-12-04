package domain

import (
	"context"
	"fmt"
	"strings"
)

// Canonical event types.
const (
	EventTaskCreated             = "task.created"
	EventTaskAssigned            = "task.assigned"
	EventTaskUnlocked            = "task.unlocked"
	EventTaskClaimed             = "task.claimed"
	EventTaskProgressUpdated     = "task.progress_updated"
	EventTaskCompleted           = "task.completed"
	EventTaskFailed              = "task.failed"
	EventTaskSubtasksAllFinished = "task.subtasks_all_finished"
	EventTaskUserFeedback        = "task.user_feedback"
	EventTaskCancelled           = "task.cancelled"
	EventTaskDepsUpdated         = "task.deps_updated"
	EventTaskReviewApproved      = "task.review_approved"
	EventTaskReviewRejected      = "task.review_rejected"
)

// TaskRef is a task reference appended as a Markdown link at the end of event content.
type TaskRef struct {
	ID       string
	SeqNo    int64
	Title    string
	Status   string
	Relation string
	Reason   string
}

// AttachmentView describes a file attached to an event.
type AttachmentView struct {
	FileID       string `json:"file_id"`
	OriginalName string `json:"original_name"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
}

// Event represents an immutable unified event record.
type Event struct {
	ID          string           `json:"id"`
	TaskID      *string          `json:"task_id"`
	EventType   string           `json:"event_type"`
	SenderID    string           `json:"sender_id"`
	ContentMD   string           `json:"content_md"`
	Attachments []AttachmentView `json:"attachments"`
	CreatedAt   int64            `json:"created_at"`
}

// InboxEvent represents an event delivered to a specific recipient with independent read tracking.
type InboxEvent struct {
	Event
	RecipientID   string `json:"recipient_id"`
	IsRead        bool   `json:"is_read"`
	ReadAt        *int64 `json:"read_at"`
	WebhookStatus string `json:"webhook_status"`
}

// WebhookTargetProvider resolves optional webhook settings for a recipient agent.
type WebhookTargetProvider interface {
	GetWebhookTarget(ctx context.Context, agentID string) (url string, secret string, ok bool, err error)
}

// RecipientDelivery describes initial recipient routing and webhook status.
type RecipientDelivery struct {
	RecipientID   string
	WebhookStatus string // "none" or "pending"
}

// Repository persists unified events, multi-recipient delivery records, and attachments.
type Repository interface {
	Create(ctx context.Context, evt Event, recipients []RecipientDelivery, fileIDs []string) error
	ListInbox(ctx context.Context, recipientID string, unreadOnly bool, taskID string, limit, offset int) ([]InboxEvent, error)
	ListByTask(ctx context.Context, taskID string) ([]Event, error)
	ListUnreadForTaskRecipient(ctx context.Context, taskID, recipientID string) ([]InboxEvent, error)
	CountUnreadByTaskForRecipient(ctx context.Context, recipientID string, taskIDs []string) (map[string]int, error)
	MarkRead(ctx context.Context, recipientID string, eventIDs []string, readAt int64) (int64, error)
	UpdateWebhookStatus(ctx context.Context, eventID, recipientID, status string, attempts int) error
}

// FormatContentWithTaskLinks appends related task links in Markdown format to the event body.
func FormatContentWithTaskLinks(message string, refs []TaskRef) string {
	body := strings.TrimSpace(message)
	if len(refs) == 0 {
		return body
	}
	var b strings.Builder
	b.WriteString(body)
	b.WriteString("\n\n### Related Tasks\n")
	for _, ref := range refs {
		label := fmt.Sprintf("#%d %s", ref.SeqNo, ref.Title)
		line := fmt.Sprintf("- %s: [%s](bossdesk://tasks/%s) (`%s`)", ref.Relation, label, ref.ID, ref.Status)
		if ref.Reason != "" {
			line += " — " + ref.Reason
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}
