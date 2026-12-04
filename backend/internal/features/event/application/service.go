package application

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"bossdesk/internal/features/event/domain"
	"bossdesk/internal/shared/crypto"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

// RecordCommand creates a unified event and delivers it to one or more recipients.
type RecordCommand struct {
	TaskID      *string
	EventType   string
	SenderID    string
	Message     string
	TaskRefs    []domain.TaskRef
	Recipients  []string
	FileIDs     []string
}

type webhookJob struct {
	EventID     string
	RecipientID string
	TaskID      *string
	EventType   string
	SenderID    string
	ContentMD   string
	CreatedAt   int64
}

// Service manages unified event recording, inbox queries, read receipts, and async webhook delivery.
type Service struct {
	repo            domain.Repository
	webhookProvider domain.WebhookTargetProvider
	httpClient      *http.Client
	retryBaseDelay  time.Duration
	queue           chan webhookJob
	wg              sync.WaitGroup
	stopOnce        sync.Once
}

func NewService(repo domain.Repository, webhookProvider domain.WebhookTargetProvider) *Service {
	return NewServiceWithOptions(repo, webhookProvider, nil, time.Second)
}

func NewServiceWithOptions(
	repo domain.Repository,
	webhookProvider domain.WebhookTargetProvider,
	httpClient *http.Client,
	retryBaseDelay time.Duration,
) *Service {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}
	if retryBaseDelay <= 0 {
		retryBaseDelay = time.Second
	}
	s := &Service{
		repo:            repo,
		webhookProvider: webhookProvider,
		httpClient:      httpClient,
		retryBaseDelay:  retryBaseDelay,
		queue:           make(chan webhookJob, 512),
	}
	for i := 0; i < 4; i++ {
		s.wg.Add(1)
		go s.webhookWorker()
	}
	return s
}

// Shutdown drains pending async webhook jobs gracefully.
func (s *Service) Shutdown() {
	s.stopOnce.Do(func() {
		close(s.queue)
		s.wg.Wait()
	})
}

// Record persists an event and schedules async webhooks for agent recipients after transaction commit.
func (s *Service) Record(ctx context.Context, cmd RecordCommand) (*domain.Event, error) {
	if strings.TrimSpace(cmd.EventType) == "" || strings.TrimSpace(cmd.SenderID) == "" {
		return nil, apperr.InvalidInput("event_type and sender_id are required")
	}
	recipients := httpkit.DedupeStrings(cmd.Recipients)
	if len(recipients) == 0 {
		return nil, apperr.InvalidInput("at least one recipient is required")
	}

	now := db.NowMs()
	evt := domain.Event{
		ID:        db.NewID(),
		TaskID:    cmd.TaskID,
		EventType: cmd.EventType,
		SenderID:  cmd.SenderID,
		ContentMD: domain.FormatContentWithTaskLinks(cmd.Message, cmd.TaskRefs),
		CreatedAt: now,
	}

	deliveries := make([]domain.RecipientDelivery, 0, len(recipients))
	pendingJobs := make([]webhookJob, 0, len(recipients))
	for _, rID := range recipients {
		status := "none"
		if rID != httpkit.AdminActorID && s.webhookProvider != nil {
			if _, _, ok, err := s.webhookProvider.GetWebhookTarget(ctx, rID); err == nil && ok {
				status = "pending"
				pendingJobs = append(pendingJobs, webhookJob{
					EventID:     evt.ID,
					RecipientID: rID,
					TaskID:      evt.TaskID,
					EventType:   evt.EventType,
					SenderID:    evt.SenderID,
					ContentMD:   evt.ContentMD,
					CreatedAt:   evt.CreatedAt,
				})
			}
		}
		deliveries = append(deliveries, domain.RecipientDelivery{
			RecipientID:   rID,
			WebhookStatus: status,
		})
	}

	fileIDs := httpkit.DedupeStrings(cmd.FileIDs)
	if err := s.repo.Create(ctx, evt, deliveries, fileIDs); err != nil {
		return nil, err
	}

	for _, job := range pendingJobs {
		j := job
		db.RegisterPostCommit(ctx, func() {
			select {
			case s.queue <- j:
			default:
				log.Printf("webhook queue full, dropping event %s for %s", j.EventID, j.RecipientID)
			}
		})
	}
	return &evt, nil
}

func (s *Service) ListInbox(ctx context.Context, recipientID string, unreadOnly bool, taskID string, limit, offset int) ([]domain.InboxEvent, error) {
	return s.repo.ListInbox(ctx, recipientID, unreadOnly, taskID, limit, offset)
}

func (s *Service) ListByTask(ctx context.Context, taskID string) ([]domain.Event, error) {
	return s.repo.ListByTask(ctx, taskID)
}

func (s *Service) ListUnreadForTaskRecipient(ctx context.Context, taskID, recipientID string) ([]domain.InboxEvent, error) {
	return s.repo.ListUnreadForTaskRecipient(ctx, taskID, recipientID)
}

func (s *Service) CountUnreadByTaskForRecipient(ctx context.Context, recipientID string, taskIDs []string) (map[string]int, error) {
	return s.repo.CountUnreadByTaskForRecipient(ctx, recipientID, taskIDs)
}

func (s *Service) MarkRead(ctx context.Context, recipientID string, eventIDs []string) (int64, error) {
	clean := httpkit.DedupeStrings(eventIDs)
	if len(clean) == 0 {
		return 0, apperr.InvalidInput("event_ids must not be empty")
	}
	return s.repo.MarkRead(ctx, recipientID, clean, db.NowMs())
}

func (s *Service) webhookWorker() {
	defer s.wg.Done()
	for job := range s.queue {
		s.deliverWebhook(job)
	}
}

func (s *Service) deliverWebhook(job webhookJob) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	targetURL, secret, ok, err := s.webhookProvider.GetWebhookTarget(ctx, job.RecipientID)
	if err != nil || !ok {
		_ = s.repo.UpdateWebhookStatus(ctx, job.EventID, job.RecipientID, "none", 0)
		return
	}

	payload, _ := json.Marshal(map[string]any{
		"event_id":     job.EventID,
		"event_type":   job.EventType,
		"task_id":      job.TaskID,
		"sender_id":    job.SenderID,
		"recipient_id": job.RecipientID,
		"content_md":   job.ContentMD,
		"created_at":   job.CreatedAt,
	})

	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payload))
		if reqErr != nil {
			_ = s.repo.UpdateWebhookStatus(ctx, job.EventID, job.RecipientID, "failed", attempt)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-BossDesk-Event", job.EventType)
		if secret != "" {
			req.Header.Set("X-BossDesk-Signature", "sha256="+crypto.SignHMACSHA256(secret, payload))
		}
		resp, doErr := s.httpClient.Do(req)
		if doErr == nil {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				_ = s.repo.UpdateWebhookStatus(ctx, job.EventID, job.RecipientID, "delivered", attempt)
				return
			}
		}
		if attempt < maxAttempts {
			delay := time.Duration(1<<(attempt-1)) * s.retryBaseDelay
			time.Sleep(delay)
		}
	}
	_ = s.repo.UpdateWebhookStatus(ctx, job.EventID, job.RecipientID, "failed", maxAttempts)
}
