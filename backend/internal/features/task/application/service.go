package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	agentdomain "bossdesk/internal/features/agent/domain"
	eventapp "bossdesk/internal/features/event/application"
	eventdomain "bossdesk/internal/features/event/domain"
	filedomain "bossdesk/internal/features/file/domain"
	rbacdomain "bossdesk/internal/features/rbac/domain"
	settingsapp "bossdesk/internal/features/settings/application"
	"bossdesk/internal/features/task/domain"
	teamdomain "bossdesk/internal/features/team/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

// CreateCommand creates a new standalone or dependent task.
type CreateCommand struct {
	Title              string   `json:"title"`
	Description        string   `json:"description"`
	Priority           string   `json:"priority"`
	AssigneeID         *string  `json:"assignee_id"`
	DueAt              *int64   `json:"due_at"`
	PredecessorTaskIDs []string `json:"predecessor_task_ids"`
	ContextFileIDs     []string `json:"context_file_ids"`
}

// SplitSubtaskSpec describes one child task inside SplitCommand.
type SplitSubtaskSpec struct {
	Title                string   `json:"title"`
	Description          string   `json:"description"`
	Priority             string   `json:"priority"`
	AssigneeID           string   `json:"assignee_id"`
	DueAt                *int64   `json:"due_at"`
	PredecessorTaskIDs   []string `json:"predecessor_task_ids"`
	PredecessorStepIndex []int    `json:"predecessor_step_indices"` // Optional 0-based indices referencing earlier items in the same split batch
	ContextFileIDs       []string `json:"context_file_ids"`
}

// SplitCommand splits a parent task into multiple subtasks in one atomic transaction.
type SplitCommand struct {
	Subtasks []SplitSubtaskSpec `json:"subtasks"`
}

// SubmitCommand submits final completion or failure results for a task.
type SubmitCommand struct {
	Status             string          `json:"status"` // "completed" or "failed"
	ResultSummaryMD    string          `json:"result_summary_md"`
	ResultStatusNote   string          `json:"result_status_note"`
	ResultPayload      json.RawMessage `json:"result_payload"`
	DeliverableFileIDs []string        `json:"deliverable_file_ids"`
}

// ReviewCommand records an approval or rejection review on a completed task.
type ReviewCommand struct {
	Decision         string `json:"decision"`           // "approved" or "rejected"
	Reason           string `json:"reason"`             // required when decision == "rejected"
	DownstreamTaskID string `json:"downstream_task_id"` // optional hint when caller is an active downstream executor
}

// ReviewResult returns the updated reviewed task and any downstream/ancestor tasks reopened on rejection.
type ReviewResult struct {
	ReviewedTask       domain.Task   `json:"reviewed_task"`
	ReopenedDownstream []domain.Task `json:"reopened_downstream"`
	ReopenedAncestors  []domain.Task `json:"reopened_ancestors"`
}

// FeedbackCommand records admin intervention/feedback on a task.
type FeedbackCommand struct {
	Message string   `json:"message"`
	FileIDs []string `json:"file_ids"`
}

// TaskListItem enriches Task with subtask completion summary and caller unread event counts.
type TaskListItem struct {
	domain.Task
	SubtaskSummary   *domain.SubtaskSummary `json:"subtask_summary,omitempty"`
	UnreadEventCount int                    `json:"unread_event_count"`
}

// TaskDetail aggregates full task context for either Admin or assigned Agent.
type TaskDetail struct {
	domain.Task
	Attachments             []domain.AttachmentView          `json:"attachments"`
	PredecessorIDs          []string                         `json:"predecessor_ids"`
	PrerequisiteDeliverables []domain.PrerequisiteDeliverable `json:"prerequisite_deliverables"`
	Subtasks                []domain.Task                    `json:"subtasks"`
	SubtaskSummary          *domain.SubtaskSummary           `json:"subtask_summary,omitempty"`
	UnreadEvents            []eventdomain.InboxEvent         `json:"unread_events,omitempty"`
	Events                  []eventdomain.Event              `json:"events,omitempty"`
}

// CancelRejectedItem explains why a specific downstream task could not be cancelled.
type CancelRejectedItem struct {
	TaskID string `json:"task_id"`
	SeqNo  int64  `json:"seq_no"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// CancelResult reports partially cascaded cancellations and any rejected started/terminal downstream tasks.
type CancelResult struct {
	CancelledTasks []domain.Task        `json:"cancelled_tasks"`
	RejectedTasks  []CancelRejectedItem `json:"rejected_tasks"`
}

// Service implements all task domain use cases.
type Service struct {
	db       *db.Database
	repo     domain.Repository
	agentRepo agentdomain.Repository
	rbacRepo rbacdomain.Repository
	teamRepo teamdomain.Repository
	fileRepo filedomain.Repository
	settings *settingsapp.Service
	events   *eventapp.Service
	jev      domain.JevDispatcher
}

func NewService(
	database *db.Database,
	repo domain.Repository,
	agentRepo agentdomain.Repository,
	rbacRepo rbacdomain.Repository,
	teamRepo teamdomain.Repository,
	fileRepo filedomain.Repository,
	settingsSvc *settingsapp.Service,
	eventSvc *eventapp.Service,
	jev domain.JevDispatcher,
) *Service {
	return &Service{
		db:        database,
		repo:      repo,
		agentRepo: agentRepo,
		rbacRepo:  rbacRepo,
		teamRepo:  teamRepo,
		fileRepo:  fileRepo,
		settings:  settingsSvc,
		events:    eventSvc,
		jev:       jev,
	}
}

func (s *Service) CreateTask(ctx context.Context, principal httpkit.Principal, cmd CreateCommand) (*TaskDetail, error) {
	if !principal.HasPermission(rbacdomain.PermTaskCreate) {
		return nil, apperr.Forbidden("missing permission: " + rbacdomain.PermTaskCreate)
	}
	cmd.Title = strings.TrimSpace(cmd.Title)
	cmd.Description = strings.TrimSpace(cmd.Description)
	if cmd.Title == "" {
		return nil, apperr.InvalidInput("task title is required")
	}
	priority := normalizePriority(cmd.Priority)
	if !domain.IsValidPriority(priority) {
		return nil, apperr.InvalidInput("invalid task priority")
	}
	predIDs := httpkit.DedupeStrings(cmd.PredecessorTaskIDs)
	if len(predIDs) > 0 && !principal.HasPermission(rbacdomain.PermTaskManageDeps) {
		return nil, apperr.Forbidden("missing permission: " + rbacdomain.PermTaskManageDeps)
	}
	fileIDs := httpkit.DedupeStrings(cmd.ContextFileIDs)
	if err := s.ensureFilesExist(ctx, fileIDs); err != nil {
		return nil, err
	}

	assigneeID, dispatchMode, dispatchNote, err := s.resolveAssigneeForCreate(ctx, principal, cmd)
	if err != nil {
		return nil, err
	}

	var created domain.Task
	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		preds, allCompleted, err := s.validatePredecessors(ctx, principal, "", nil, predIDs)
		if err != nil {
			return err
		}
		seq, err := s.repo.NextSeqNo(ctx)
		if err != nil {
			return err
		}
		now := db.NowMs()
		status := domain.StatusReady
		if !allCompleted {
			status = domain.StatusBlocked
		}
		sender := principal.ActorID
		if principal.IsAdmin {
			sender = "admin"
		}
		taskID := db.NewID()
		created = domain.Task{
			ID:           taskID,
			SeqNo:        seq,
			RootTaskID:   &taskID,
			Title:        cmd.Title,
			Description:  cmd.Description,
			Priority:     priority,
			Status:       status,
			ReviewStatus: domain.ReviewPending,
			CreatorID:    sender,
			AssignerID:   sender,
			AssigneeID:   &assigneeID,
			DispatchMode: dispatchMode,
			DueAt:        cmd.DueAt,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := s.repo.Create(ctx, created); err != nil {
			return err
		}
		if len(predIDs) > 0 {
			if err := s.repo.SetDependencies(ctx, created.ID, predIDs, now); err != nil {
				return err
			}
		}
		if err := s.repo.AddAttachments(ctx, created.ID, fileIDs, domain.AttachmentContext, now); err != nil {
			return err
		}

		refs := append([]eventdomain.TaskRef{toTaskRef(created, "Assigned Task", "")}, toTaskRefs(preds, "Prerequisite")...)
		msg := fmt.Sprintf("Task #%d (%s) has been created and assigned to you (status: %s).%s", created.SeqNo, created.Title, created.Status, dispatchNote)
		_, err = s.events.Record(ctx, eventapp.RecordCommand{
			TaskID:     &created.ID,
			EventType:  eventdomain.EventTaskCreated,
			SenderID:   sender,
			Message:    msg,
			TaskRefs:   refs,
			Recipients: []string{assigneeID},
			FileIDs:    fileIDs,
		})
		return err
	}); err != nil {
		return nil, err
	}
	return s.GetTaskDetail(ctx, principal, created.ID)
}

func (s *Service) SplitTask(ctx context.Context, principal httpkit.Principal, parentTaskID string, cmd SplitCommand) ([]domain.Task, error) {
	if !principal.HasPermission(rbacdomain.PermTaskSplit) {
		return nil, apperr.Forbidden("missing permission: " + rbacdomain.PermTaskSplit)
	}
	if len(cmd.Subtasks) == 0 {
		return nil, apperr.InvalidInput("subtasks must not be empty")
	}

	parent, err := s.repo.FindByID(ctx, parentTaskID)
	if err != nil {
		return nil, err
	}
	if parent == nil {
		return nil, apperr.NotFound("parent task not found")
	}
	if !principal.IsAdmin && (parent.AssigneeID == nil || *parent.AssigneeID != principal.ActorID) {
		return nil, apperr.Forbidden("you can only split tasks assigned to you")
	}
	if parent.Status == domain.StatusCancelled || parent.Status == domain.StatusCompleted || parent.Status == domain.StatusFailed {
		return nil, apperr.InvalidState("cannot split a terminal task")
	}

	sender := principal.ActorID
	if principal.IsAdmin {
		sender = "admin"
	}
	rootID := parent.ID
	if parent.RootTaskID != nil && *parent.RootTaskID != "" {
		rootID = *parent.RootTaskID
	}

	var created []domain.Task
	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		created = make([]domain.Task, 0, len(cmd.Subtasks))
		for idx, spec := range cmd.Subtasks {
			spec.Title = strings.TrimSpace(spec.Title)
			spec.Description = strings.TrimSpace(spec.Description)
			spec.AssigneeID = strings.TrimSpace(spec.AssigneeID)
			if spec.Title == "" || spec.AssigneeID == "" {
				return apperr.InvalidInput(fmt.Sprintf("subtask[%d] title and assignee_id are required", idx))
			}
			priority := normalizePriority(spec.Priority)
			if !domain.IsValidPriority(priority) {
				return apperr.InvalidInput(fmt.Sprintf("subtask[%d] invalid priority", idx))
			}
			if err := s.verifyTargetAssignee(ctx, principal, spec.AssigneeID); err != nil {
				return err
			}
			fileIDs := httpkit.DedupeStrings(spec.ContextFileIDs)
			if err := s.ensureFilesExist(ctx, fileIDs); err != nil {
				return err
			}

			predIDs := httpkit.DedupeStrings(spec.PredecessorTaskIDs)
			for _, stepIdx := range spec.PredecessorStepIndex {
				if stepIdx < 0 || stepIdx >= idx {
					return apperr.InvalidInput(fmt.Sprintf("subtask[%d] predecessor_step_indices must reference an earlier subtask (< %d)", idx, idx))
				}
				predIDs = append(predIDs, created[stepIdx].ID)
			}
			predIDs = httpkit.DedupeStrings(predIDs)
			if len(predIDs) > 0 && !principal.HasPermission(rbacdomain.PermTaskManageDeps) {
				return apperr.Forbidden("missing permission: " + rbacdomain.PermTaskManageDeps)
			}

			preds, allCompleted, err := s.validatePredecessors(ctx, principal, "", &parent.ID, predIDs)
			if err != nil {
				return err
			}
			seq, err := s.repo.NextSeqNo(ctx)
			if err != nil {
				return err
			}
			now := db.NowMs()
			status := domain.StatusReady
			if !allCompleted {
				status = domain.StatusBlocked
			}
			aid := spec.AssigneeID
			pid := parent.ID
			sub := domain.Task{
				ID:           db.NewID(),
				SeqNo:        seq,
				RootTaskID:   &rootID,
				ParentTaskID: &pid,
				Title:        spec.Title,
				Description:  spec.Description,
				Priority:     priority,
				Status:       status,
				ReviewStatus: domain.ReviewPending,
				CreatorID:    sender,
				AssignerID:   sender,
				AssigneeID:   &aid,
				DispatchMode: domain.DispatchManual,
				DueAt:        spec.DueAt,
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			if err := s.repo.Create(ctx, sub); err != nil {
				return err
			}
			if len(predIDs) > 0 {
				if err := s.repo.SetDependencies(ctx, sub.ID, predIDs, now); err != nil {
					return err
				}
			}
			if err := s.repo.AddAttachments(ctx, sub.ID, fileIDs, domain.AttachmentContext, now); err != nil {
				return err
			}

			refs := []eventdomain.TaskRef{
				toTaskRef(sub, "Subtask", ""),
				toTaskRef(*parent, "Parent Task", ""),
			}
			refs = append(refs, toTaskRefs(preds, "Prerequisite")...)
			msg := fmt.Sprintf("Subtask #%d (%s) split from #%d has been assigned to you (status: %s).", sub.SeqNo, sub.Title, parent.SeqNo, sub.Status)
			if _, err := s.events.Record(ctx, eventapp.RecordCommand{
				TaskID:     &sub.ID,
				EventType:  eventdomain.EventTaskCreated,
				SenderID:   sender,
				Message:    msg,
				TaskRefs:   refs,
				Recipients: []string{aid},
				FileIDs:    fileIDs,
			}); err != nil {
				return err
			}
			created = append(created, sub)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return created, nil
}

func (s *Service) ListTasks(ctx context.Context, principal httpkit.Principal, filter domain.ListFilter) ([]TaskListItem, error) {
	scope := strings.ToLower(strings.TrimSpace(filter.Scope))
	switch scope {
	case "", "assigned", "dispatched", "tree":
	default:
		return nil, apperr.InvalidInput("scope must be assigned, dispatched, or tree")
	}
	sortBy := strings.ToLower(strings.TrimSpace(filter.SortBy))
	switch sortBy {
	case "", "created_at", "priority", "due_at":
	default:
		return nil, apperr.InvalidInput("sort_by must be created_at, priority, or due_at")
	}
	filter.Scope = scope
	filter.SortBy = sortBy
	actorID := principal.EffectiveActorID()
	filter.CallerActorID = actorID
	if !principal.IsAdmin {
		switch scope {
		case "dispatched":
			if !principal.HasPermission(rbacdomain.PermTaskCreate) && !principal.HasPermission(rbacdomain.PermTaskSplit) {
				return nil, apperr.Forbidden("missing permission to view dispatched tasks")
			}
			filter.AssigneeID = ""
			filter.TreeOwnerActorID = ""
			filter.AssignerID = actorID
		case "tree":
			if !principal.HasPermission(rbacdomain.PermTaskReadOwn) && !principal.HasPermission(rbacdomain.PermTaskReview) {
				return nil, apperr.Forbidden("missing permission to view subtree tasks")
			}
			filter.AssigneeID = ""
			filter.AssignerID = ""
			filter.TreeOwnerActorID = actorID
		default:
			if !principal.HasPermission(rbacdomain.PermTaskReadOwn) {
				return nil, apperr.Forbidden("missing permission: " + rbacdomain.PermTaskReadOwn)
			}
			filter.AssignerID = ""
			filter.TreeOwnerActorID = ""
			filter.AssigneeID = actorID
		}
	}
	tasks, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return []TaskListItem{}, nil
	}

	taskIDs := make([]string, 0, len(tasks))
	for _, t := range tasks {
		taskIDs = append(taskIDs, t.ID)
	}
	summaries, err := s.repo.SummarizeSubtasks(ctx, taskIDs)
	if err != nil {
		return nil, err
	}
	unreadCounts, err := s.events.CountUnreadByTaskForRecipient(ctx, actorID, taskIDs)
	if err != nil {
		return nil, err
	}

	out := make([]TaskListItem, 0, len(tasks))
	for _, t := range tasks {
		item := TaskListItem{
			Task:             t,
			UnreadEventCount: unreadCounts[t.ID],
		}
		if sum, ok := summaries[t.ID]; ok {
			sumCopy := sum
			item.SubtaskSummary = &sumCopy
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) GetTaskDetail(ctx context.Context, principal httpkit.Principal, taskID string) (*TaskDetail, error) {
	if !principal.HasPermission(rbacdomain.PermTaskReadOwn) &&
		!principal.HasPermission(rbacdomain.PermTaskCreate) &&
		!principal.HasPermission(rbacdomain.PermTaskSplit) &&
		!principal.HasPermission(rbacdomain.PermTaskReview) {
		return nil, apperr.Forbidden("missing permission: " + rbacdomain.PermTaskReadOwn)
	}
	t, err := s.repo.FindByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, apperr.NotFound("task not found")
	}
	isAssignee := t.AssigneeID != nil && *t.AssigneeID == principal.ActorID
	isAssigner := t.AssignerID == principal.ActorID
	_, isAncestorAssignee, err := s.findAncestorAssignee(ctx, *t, principal.ActorID)
	if err != nil {
		return nil, err
	}
	if !principal.IsAdmin && !isAssignee && !isAssigner && !isAncestorAssignee {
		return nil, apperr.Forbidden("task is not accessible to this agent")
	}

	predIDs, err := s.repo.ListPredecessorIDs(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	attMap, err := s.repo.ListAttachmentsByTaskIDs(ctx, []string{t.ID})
	if err != nil {
		return nil, err
	}
	deliverables, err := s.collectPrerequisiteDeliverables(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	subtasks, err := s.repo.ListChildTasks(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	summaries, err := s.repo.SummarizeSubtasks(ctx, []string{t.ID})
	if err != nil {
		return nil, err
	}

	detail := &TaskDetail{
		Task:                     *t,
		Attachments:              attMap[t.ID],
		PredecessorIDs:           predIDs,
		PrerequisiteDeliverables: deliverables,
		Subtasks:                 subtasks,
	}
	if detail.Attachments == nil {
		detail.Attachments = []domain.AttachmentView{}
	}
	if sum, ok := summaries[t.ID]; ok {
		sumCopy := sum
		detail.SubtaskSummary = &sumCopy
	}
	if principal.IsAdmin {
		evts, err := s.events.ListByTask(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		detail.Events = evts
	} else {
		unread, err := s.events.ListUnreadForTaskRecipient(ctx, t.ID, principal.ActorID)
		if err != nil {
			return nil, err
		}
		detail.UnreadEvents = unread
	}
	return detail, nil
}

func (s *Service) ClaimTask(ctx context.Context, principal httpkit.Principal, taskID string) (*domain.Task, error) {
	if !principal.HasPermission(rbacdomain.PermTaskClaim) {
		return nil, apperr.Forbidden("missing permission: " + rbacdomain.PermTaskClaim)
	}
	var updated domain.Task
	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockTree(ctx, taskID); err != nil {
			return err
		}
		t, err := s.loadOwnedTask(ctx, principal, taskID)
		if err != nil {
			return err
		}
		if t.Status != domain.StatusReady && t.Status != domain.StatusReopened {
			return apperr.InvalidState("only ready or reopened tasks can be claimed")
		}
		if err := s.ensurePredecessorsCompleted(ctx, t.ID); err != nil {
			return err
		}
		now := db.NowMs()
		t.Status = domain.StatusInProgress
		if t.StartedAt == nil {
			t.StartedAt = &now
		}
		t.UpdatedAt = now
		if err := s.repo.UpdateFields(ctx, *t); err != nil {
			return err
		}
		updated = *t
		_, err = s.events.Record(ctx, eventapp.RecordCommand{
			TaskID:     &t.ID,
			EventType:  eventdomain.EventTaskClaimed,
			SenderID:   principal.ActorID,
			Message:    fmt.Sprintf("Agent `%s` claimed task #%d (%s) and started execution.", principal.ActorID, t.SeqNo, t.Title),
			TaskRefs:   []eventdomain.TaskRef{toTaskRef(*t, "Task", "")},
			Recipients: []string{t.AssignerID},
		})
		return err
	}); err != nil {
		return nil, err
	}
	return &updated, nil
}

func (s *Service) UpdateProgress(ctx context.Context, principal httpkit.Principal, taskID string, progress int, note string) (*domain.Task, error) {
	if !principal.HasPermission(rbacdomain.PermTaskUpdateOwn) {
		return nil, apperr.Forbidden("missing permission: " + rbacdomain.PermTaskUpdateOwn)
	}
	if progress < 0 || progress > 100 {
		return nil, apperr.InvalidInput("progress must be between 0 and 100")
	}
	var updated domain.Task
	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockTree(ctx, taskID); err != nil {
			return err
		}
		t, err := s.loadOwnedTask(ctx, principal, taskID)
		if err != nil {
			return err
		}
		if t.Status != domain.StatusInProgress && t.Status != domain.StatusReopened {
			return apperr.InvalidState("task must be in_progress or reopened to update progress")
		}
		if t.Status == domain.StatusReopened {
			if err := s.ensurePredecessorsCompleted(ctx, t.ID); err != nil {
				return err
			}
		}
		t.Progress = progress
		t.ProgressNote = strings.TrimSpace(note)
		t.UpdatedAt = db.NowMs()
		if err := s.repo.UpdateFields(ctx, *t); err != nil {
			return err
		}
		updated = *t
		msg := fmt.Sprintf("Task #%d progress updated to %d%%.", t.SeqNo, progress)
		if t.ProgressNote != "" {
			msg += " Note: " + t.ProgressNote
		}
		_, err = s.events.Record(ctx, eventapp.RecordCommand{
			TaskID:     &t.ID,
			EventType:  eventdomain.EventTaskProgressUpdated,
			SenderID:   principal.ActorID,
			Message:    msg,
			TaskRefs:   []eventdomain.TaskRef{toTaskRef(*t, "Task", "")},
			Recipients: []string{t.AssignerID},
		})
		return err
	}); err != nil {
		return nil, err
	}
	return &updated, nil
}

func (s *Service) SubmitResult(ctx context.Context, principal httpkit.Principal, taskID string, cmd SubmitCommand) (*TaskDetail, error) {
	if !principal.HasPermission(rbacdomain.PermTaskSubmitOwn) {
		return nil, apperr.Forbidden("missing permission: " + rbacdomain.PermTaskSubmitOwn)
	}
	targetStatus := strings.TrimSpace(cmd.Status)
	if targetStatus != domain.StatusCompleted && targetStatus != domain.StatusFailed {
		return nil, apperr.InvalidInput("submit status must be 'completed' or 'failed'")
	}
	fileIDs := httpkit.DedupeStrings(cmd.DeliverableFileIDs)
	if err := s.ensureFilesExist(ctx, fileIDs); err != nil {
		return nil, err
	}

	var payloadStr *string
	if len(cmd.ResultPayload) > 0 && string(cmd.ResultPayload) != "null" {
		if !json.Valid(cmd.ResultPayload) {
			return nil, apperr.InvalidInput("result_payload must be valid JSON")
		}
		s := string(cmd.ResultPayload)
		payloadStr = &s
	}

	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockTree(ctx, taskID); err != nil {
			return err
		}
		t, err := s.loadOwnedTask(ctx, principal, taskID)
		if err != nil {
			return err
		}
		if t.Status != domain.StatusInProgress && t.Status != domain.StatusReopened {
			return apperr.InvalidState("task must be in_progress or reopened to submit result")
		}
		if t.Status == domain.StatusReopened || targetStatus == domain.StatusCompleted {
			if err := s.ensurePredecessorsCompleted(ctx, t.ID); err != nil {
				return err
			}
		}
		if targetStatus == domain.StatusCompleted {
			unfinished, err := s.repo.HasUnfinishedSubtasks(ctx, t.ID)
			if err != nil {
				return err
			}
			if unfinished {
				return apperr.New(apperr.CodeSubtasksUnfinished, 422, "cannot complete task while child subtasks have not reached terminal states")
			}
		}

		now := db.NowMs()
		t.Status = targetStatus
		if targetStatus == domain.StatusCompleted {
			t.Progress = 100
			if t.ReviewStatus == domain.ReviewRejected {
				t.ReviewStatus = domain.ReviewReopened
			} else {
				t.ResetStaleApproval()
			}
		}
		summary := strings.TrimSpace(cmd.ResultSummaryMD)
		note := strings.TrimSpace(cmd.ResultStatusNote)
		t.ResultSummaryMD = &summary
		t.ResultStatusNote = &note
		t.ResultPayload = payloadStr
		t.CompletedAt = &now
		t.UpdatedAt = now

		if err := s.repo.UpdateFields(ctx, *t); err != nil {
			return err
		}
		if err := s.repo.AddAttachments(ctx, t.ID, fileIDs, domain.AttachmentDeliverable, now); err != nil {
			return err
		}

		sender := principal.EffectiveActorID()
		evtType := eventdomain.EventTaskCompleted
		msg := fmt.Sprintf("Task #%d (%s) completed.", t.SeqNo, t.Title)
		if targetStatus == domain.StatusFailed {
			evtType = eventdomain.EventTaskFailed
			msg = fmt.Sprintf("Task #%d (%s) failed. Note: %s", t.SeqNo, t.Title, note)
		}
		if _, err := s.events.Record(ctx, eventapp.RecordCommand{
			TaskID:     &t.ID,
			EventType:  evtType,
			SenderID:   sender,
			Message:    msg,
			TaskRefs:   []eventdomain.TaskRef{toTaskRef(*t, "Task", "")},
			Recipients: []string{t.AssignerID},
			FileIDs:    fileIDs,
		}); err != nil {
			return err
		}

		if targetStatus == domain.StatusCompleted {
			if err := s.unlockDownstreamTasks(ctx, *t, sender); err != nil {
				return err
			}
		}
		if t.ParentTaskID != nil {
			if err := s.notifyParentIfSubtasksFinished(ctx, *t.ParentTaskID, sender); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.GetTaskDetail(ctx, principal, taskID)
}

func (s *Service) SendUserFeedback(ctx context.Context, principal httpkit.Principal, taskID string, cmd FeedbackCommand) (*TaskDetail, error) {
	if !principal.IsAdmin {
		return nil, apperr.Forbidden("only admin can send user feedback")
	}
	cmd.Message = strings.TrimSpace(cmd.Message)
	if cmd.Message == "" {
		return nil, apperr.InvalidInput("feedback message is required")
	}
	fileIDs := httpkit.DedupeStrings(cmd.FileIDs)
	if err := s.ensureFilesExist(ctx, fileIDs); err != nil {
		return nil, err
	}

	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockTree(ctx, taskID); err != nil {
			return err
		}
		t, err := s.repo.FindByID(ctx, taskID)
		if err != nil {
			return err
		}
		if t == nil {
			return apperr.NotFound("task not found")
		}
		now := db.NowMs()
		reopened := false
		if t.Status == domain.StatusCompleted || t.Status == domain.StatusFailed {
			t.Status = domain.StatusReopened
			t.ResetStaleApproval()
			t.UpdatedAt = now
			reopened = true
			if err := s.repo.UpdateFields(ctx, *t); err != nil {
				return err
			}
		}

		recipients := []string{}
		if t.AssigneeID != nil && *t.AssigneeID != "" {
			recipients = append(recipients, *t.AssigneeID)
		} else {
			recipients = append(recipients, httpkit.AdminActorID)
		}
		msg := cmd.Message
		if reopened {
			msg += "\n\n(Task status has been automatically reopened for follow-up.)"
		}
		_, err = s.events.Record(ctx, eventapp.RecordCommand{
			TaskID:     &t.ID,
			EventType:  eventdomain.EventTaskUserFeedback,
			SenderID:   "admin",
			Message:    msg,
			TaskRefs:   []eventdomain.TaskRef{toTaskRef(*t, "Target Task", "")},
			Recipients: recipients,
			FileIDs:    fileIDs,
		})
		return err
	}); err != nil {
		return nil, err
	}
	return s.GetTaskDetail(ctx, principal, taskID)
}

func (s *Service) ReassignTask(ctx context.Context, principal httpkit.Principal, taskID, newAssigneeID string) (*TaskDetail, error) {
	if !principal.IsAdmin {
		return nil, apperr.Forbidden("only admin can reassign tasks")
	}
	newAssigneeID = strings.TrimSpace(newAssigneeID)
	if err := s.verifyTargetAssignee(ctx, principal, newAssigneeID); err != nil {
		return nil, err
	}
	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		t, err := s.repo.FindByID(ctx, taskID)
		if err != nil {
			return err
		}
		if t == nil {
			return apperr.NotFound("task not found")
		}
		if t.IsTerminal() {
			return apperr.InvalidState("cannot reassign a terminal task")
		}
		t.AssigneeID = &newAssigneeID
		t.AssignerID = "admin"
		t.DispatchMode = domain.DispatchManual
		if t.Status == domain.StatusInProgress {
			t.Status = domain.StatusReady
		}
		t.UpdatedAt = db.NowMs()
		if err := s.repo.UpdateFields(ctx, *t); err != nil {
			return err
		}
		_, err = s.events.Record(ctx, eventapp.RecordCommand{
			TaskID:     &t.ID,
			EventType:  eventdomain.EventTaskAssigned,
			SenderID:   "admin",
			Message:    fmt.Sprintf("Task #%d (%s) has been reassigned to you (status: %s).", t.SeqNo, t.Title, t.Status),
			TaskRefs:   []eventdomain.TaskRef{toTaskRef(*t, "Assigned Task", "")},
			Recipients: []string{newAssigneeID},
		})
		return err
	}); err != nil {
		return nil, err
	}
	return s.GetTaskDetail(ctx, principal, taskID)
}

func (s *Service) UpdateDependencies(ctx context.Context, principal httpkit.Principal, taskID string, predecessorIDs []string) (*TaskDetail, error) {
	if !principal.IsAdmin {
		return nil, apperr.Forbidden("only admin can update dependencies")
	}
	predIDs := httpkit.DedupeStrings(predecessorIDs)
	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		t, err := s.repo.FindByID(ctx, taskID)
		if err != nil {
			return err
		}
		if t == nil {
			return apperr.NotFound("task not found")
		}
		preds, allCompleted, err := s.validatePredecessors(ctx, principal, t.ID, t.ParentTaskID, predIDs)
		if err != nil {
			return err
		}
		now := db.NowMs()
		if err := s.repo.SetDependencies(ctx, t.ID, predIDs, now); err != nil {
			return err
		}
		prevStatus := t.Status
		if t.IsNotStarted() {
			if allCompleted {
				t.Status = domain.StatusReady
			} else {
				t.Status = domain.StatusBlocked
			}
			t.UpdatedAt = now
			if err := s.repo.UpdateFields(ctx, *t); err != nil {
				return err
			}
		}
		if t.AssigneeID != nil {
			evtType := eventdomain.EventTaskDepsUpdated
			msg := fmt.Sprintf("Prerequisites for task #%d (%s) were updated (status: %s).", t.SeqNo, t.Title, t.Status)
			if prevStatus == domain.StatusBlocked && t.Status == domain.StatusReady {
				evtType = eventdomain.EventTaskUnlocked
				msg = fmt.Sprintf("Prerequisites updated and task #%d (%s) is now unlocked (ready).", t.SeqNo, t.Title)
			}
			refs := append([]eventdomain.TaskRef{toTaskRef(*t, "Task", "")}, toTaskRefs(preds, "Prerequisite")...)
			if _, err := s.events.Record(ctx, eventapp.RecordCommand{
				TaskID:     &t.ID,
				EventType:  evtType,
				SenderID:   "admin",
				Message:    msg,
				TaskRefs:   refs,
				Recipients: []string{*t.AssigneeID},
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.GetTaskDetail(ctx, principal, taskID)
}

// CancelCascade cancels the target not-started task and all reachable not-started downstream tasks,
// while skipping any downstream task that has already started or finished and reporting rejection reasons.
func (s *Service) CancelCascade(ctx context.Context, principal httpkit.Principal, taskID string) (*CancelResult, error) {
	if !principal.IsAdmin {
		return nil, apperr.Forbidden("only admin can cancel tasks")
	}
	result := &CancelResult{
		CancelledTasks: []domain.Task{},
		RejectedTasks:  []CancelRejectedItem{},
	}

	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		root, err := s.repo.FindByID(ctx, taskID)
		if err != nil {
			return err
		}
		if root == nil {
			return apperr.NotFound("task not found")
		}
		if !root.IsNotStarted() {
			return apperr.InvalidState(fmt.Sprintf("task #%d is in status %q and cannot be cancelled (only blocked/ready tasks can be cancelled)", root.SeqNo, root.Status))
		}

		// Traverse both child subtasks and dependency successors.
		visited := map[string]struct{}{root.ID: {}}
		queue := []domain.Task{*root}
		orderedNodes := []domain.Task{}
		for len(queue) > 0 {
			curr := queue[0]
			queue = queue[1:]
			orderedNodes = append(orderedNodes, curr)

			children, err := s.repo.ListChildTasks(ctx, curr.ID)
			if err != nil {
				return err
			}
			for _, ch := range children {
				if _, ok := visited[ch.ID]; !ok {
					visited[ch.ID] = struct{}{}
					queue = append(queue, ch)
				}
			}
			succIDs, err := s.repo.ListSuccessorIDs(ctx, curr.ID)
			if err != nil {
				return err
			}
			if len(succIDs) > 0 {
				succMap, err := s.repo.FindByIDs(ctx, succIDs)
				if err != nil {
					return err
				}
				for _, sid := range succIDs {
					if st, exists := succMap[sid]; exists {
						if _, ok := visited[sid]; !ok {
							visited[sid] = struct{}{}
							queue = append(queue, st)
						}
					}
				}
			}
		}

		now := db.NowMs()
		refs := make([]eventdomain.TaskRef, 0, len(orderedNodes))
		recipientSet := map[string]struct{}{"admin": {}}
		cancelledSet := map[string]struct{}{}
		parentsToCheck := map[string]struct{}{}

		for _, node := range orderedNodes {
			if node.IsNotStarted() {
				node.Status = domain.StatusCancelled
				node.CompletedAt = &now
				node.UpdatedAt = now
				if err := s.repo.UpdateFields(ctx, node); err != nil {
					return err
				}
				result.CancelledTasks = append(result.CancelledTasks, node)
				cancelledSet[node.ID] = struct{}{}
				if node.ParentTaskID != nil && *node.ParentTaskID != "" {
					parentsToCheck[*node.ParentTaskID] = struct{}{}
				}
				refs = append(refs, toTaskRef(node, "Cancelled", ""))
				if node.AssigneeID != nil && *node.AssigneeID != "" {
					recipientSet[*node.AssigneeID] = struct{}{}
				}
			} else if node.Status != domain.StatusCancelled {
				reason := fmt.Sprintf("cannot cancel task in status %q", node.Status)
				result.RejectedTasks = append(result.RejectedTasks, CancelRejectedItem{
					TaskID: node.ID,
					SeqNo:  node.SeqNo,
					Title:  node.Title,
					Status: node.Status,
					Reason: reason,
				})
				refs = append(refs, toTaskRef(node, "Rejected", reason))
			}
		}

		recipients := make([]string, 0, len(recipientSet))
		for r := range recipientSet {
			recipients = append(recipients, r)
		}
		msg := fmt.Sprintf("Cascade cancellation on #%d (%s): %d task(s) cancelled, %d downstream task(s) skipped due to active/terminal state.",
			root.SeqNo, root.Title, len(result.CancelledTasks), len(result.RejectedTasks))
		if _, err = s.events.Record(ctx, eventapp.RecordCommand{
			TaskID:     &root.ID,
			EventType:  eventdomain.EventTaskCancelled,
			SenderID:   "admin",
			Message:    msg,
			TaskRefs:   refs,
			Recipients: recipients,
		}); err != nil {
			return err
		}

		for pid := range parentsToCheck {
			if _, alsoCancelled := cancelledSet[pid]; alsoCancelled {
				continue
			}
			if err := s.notifyParentIfSubtasksFinished(ctx, pid, "admin"); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) resolveAssigneeForCreate(ctx context.Context, principal httpkit.Principal, cmd CreateCommand) (assigneeID, mode, note string, err error) {
	if cmd.AssigneeID != nil && strings.TrimSpace(*cmd.AssigneeID) != "" {
		target := strings.TrimSpace(*cmd.AssigneeID)
		if err := s.verifyTargetAssignee(ctx, principal, target); err != nil {
			return "", "", "", err
		}
		return target, domain.DispatchManual, "", nil
	}
	if !principal.IsAdmin {
		return "", "", "", apperr.InvalidInput("assignee_id is required when an agent creates a task")
	}

	cfg, err := s.settings.GetInternal(ctx)
	if err != nil {
		return "", "", "", err
	}
	agents, err := s.agentRepo.ListDispatchable(ctx)
	if err != nil {
		return "", "", "", err
	}
	allRoles, err := s.rbacRepo.List(ctx)
	if err != nil {
		return "", "", "", err
	}
	roleInfoByID := make(map[string]domain.JevRoleInfo, len(allRoles))
	for _, r := range allRoles {
		roleInfoByID[r.ID] = domain.JevRoleInfo{
			Name:        r.Name,
			Description: r.Description,
		}
	}

	agentSet := make(map[string]agentdomain.Agent, len(agents))
	candidates := make([]domain.JevCandidate, 0, len(agents))
	for _, a := range agents {
		agentSet[a.ID] = a
		roleInfos := make([]domain.JevRoleInfo, 0, len(a.RoleIDs))
		for _, rid := range a.RoleIDs {
			if info, ok := roleInfoByID[rid]; ok {
				roleInfos = append(roleInfos, info)
			}
		}
		candidates = append(candidates, domain.JevCandidate{
			ID:             a.ID,
			Name:           a.Name,
			CapabilityDesc: a.CapabilityDesc,
			Roles:          roleInfos,
		})
	}

	if cfg.JevEnabled && s.jev != nil && cfg.JevBaseURL != "" && cfg.JevModel != "" && len(candidates) > 0 {
		matchedID, reason, jevErr := s.jev.MatchAgent(ctx, cfg.JevBaseURL, cfg.JevAPIKey, cfg.JevModel, cmd.Title, cmd.Description, candidates)
		if jevErr == nil && matchedID != "" {
			if _, ok := agentSet[matchedID]; ok {
				if reason != "" {
					return matchedID, domain.DispatchJev, "\n\nJev dispatch reason: " + reason, nil
				}
				return matchedID, domain.DispatchJev, "", nil
			}
		}
	}

	if cfg.DefaultAgentID == nil || *cfg.DefaultAgentID == "" {
		return "", "", "", apperr.InvalidState("jev auto-dispatch unavailable/unmatched and no default_agent_id is configured")
	}
	if _, ok := agentSet[*cfg.DefaultAgentID]; !ok {
		return "", "", "", apperr.InvalidState("configured default_agent_id is missing or disabled")
	}
	return *cfg.DefaultAgentID, domain.DispatchDefaultFallback, "\n\n(Fallback dispatched to default steward agent.)", nil
}

func (s *Service) verifyTargetAssignee(ctx context.Context, principal httpkit.Principal, targetAgentID string) error {
	ag, err := s.agentRepo.FindByID(ctx, targetAgentID)
	if err != nil {
		return err
	}
	if ag == nil || ag.Status == agentdomain.StatusDisabled {
		return apperr.InvalidInput("assignee agent does not exist or is disabled")
	}
	if !principal.IsAdmin {
		allowed, err := s.teamRepo.CanAgentManageTarget(ctx, principal.ActorID, targetAgentID)
		if err != nil {
			return err
		}
		if !allowed {
			return apperr.Forbidden("target agent is outside your managed AI Team scope")
		}
	}
	return nil
}

// ReviewTask updates a completed task's review_status (approved/rejected) by admin, a root task assignee,
// or an active downstream sibling task assignee. On rejection, the reviewed task and affected downstream
// sibling tasks (including the caller's downstream task) are reset to reopened.
func (s *Service) ReviewTask(ctx context.Context, principal httpkit.Principal, taskID string, cmd ReviewCommand) (*ReviewResult, error) {
	decision := strings.ToLower(strings.TrimSpace(cmd.Decision))
	if decision != domain.ReviewApproved && decision != domain.ReviewRejected {
		return nil, apperr.InvalidInput("review decision must be 'approved' or 'rejected'")
	}
	reason := strings.TrimSpace(cmd.Reason)
	if decision == domain.ReviewRejected && reason == "" {
		return nil, apperr.InvalidInput("review reason is required when rejecting a task")
	}

	sender := principal.EffectiveActorID()

	result := &ReviewResult{
		ReopenedDownstream: []domain.Task{},
		ReopenedAncestors:  []domain.Task{},
	}

	if err := s.db.WithTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockTree(ctx, taskID); err != nil {
			return err
		}
		t, err := s.repo.FindByID(ctx, taskID)
		if err != nil {
			return err
		}
		if t == nil {
			return apperr.NotFound("task not found")
		}
		if t.Status != domain.StatusCompleted {
			return apperr.InvalidState("only completed tasks can be reviewed")
		}

		reviewerNodeID, callerDownstream, err := s.authorizeReview(ctx, principal, *t, strings.TrimSpace(cmd.DownstreamTaskID))
		if err != nil {
			return err
		}

		now := db.NowMs()
		t.ReviewStatus = decision
		t.ReviewReason = reason
		t.ReviewerID = &sender
		t.ReviewedAt = &now
		t.UpdatedAt = now

		if decision == domain.ReviewApproved {
			if err := s.repo.UpdateFields(ctx, *t); err != nil {
				return err
			}
			result.ReviewedTask = *t
			recipients := collectTaskStakeholders(*t)
			msg := fmt.Sprintf("Task #%d (%s) review approved by %s.", t.SeqNo, t.Title, sender)
			if reason != "" {
				msg += " Note: " + reason
			}
			_, err = s.events.Record(ctx, eventapp.RecordCommand{
				TaskID:     &t.ID,
				EventType:  eventdomain.EventTaskReviewApproved,
				SenderID:   sender,
				Message:    msg,
				TaskRefs:   []eventdomain.TaskRef{toTaskRef(*t, "Reviewed Task", "")},
				Recipients: recipients,
			})
			return err
		}

		// Rejection: reset reviewed task to reopened and record rejected review status + reason.
		t.Status = domain.StatusReopened
		if err := s.repo.UpdateFields(ctx, *t); err != nil {
			return err
		}
		result.ReviewedTask = *t

		reopenedNodes, err := s.reopenDownstreamSiblings(ctx, *t, callerDownstream, now)
		if err != nil {
			return err
		}
		reopenedAncestors, err := s.reopenCompletedAncestors(ctx, *t, reviewerNodeID, now)
		if err != nil {
			return err
		}
		// Any completed ancestor node that reopened may itself have sibling downstream dependents.
		seenDownstream := make(map[string]struct{}, len(reopenedNodes))
		for _, dn := range reopenedNodes {
			seenDownstream[dn.ID] = struct{}{}
		}
		for _, anc := range reopenedAncestors {
			ancDownstream, err := s.reopenDownstreamSiblings(ctx, anc, nil, now)
			if err != nil {
				return err
			}
			for _, dn := range ancDownstream {
				if _, dup := seenDownstream[dn.ID]; !dup {
					seenDownstream[dn.ID] = struct{}{}
					reopenedNodes = append(reopenedNodes, dn)
				}
			}
		}
		result.ReopenedDownstream = reopenedNodes
		result.ReopenedAncestors = reopenedAncestors

		recipientSet := map[string]struct{}{}
		for _, r := range collectTaskStakeholders(*t) {
			recipientSet[r] = struct{}{}
		}
		refs := []eventdomain.TaskRef{toTaskRef(*t, "Rejected Task", reason)}
		for _, dn := range reopenedNodes {
			refs = append(refs, toTaskRef(dn, "Reopened Downstream", "waiting for reviewed task"))
			if dn.AssigneeID != nil && *dn.AssigneeID != "" {
				recipientSet[*dn.AssigneeID] = struct{}{}
			}
		}
		for _, anc := range reopenedAncestors {
			refs = append(refs, toTaskRef(anc, "Reopened Ancestor", "child task reopened by review"))
			if anc.AssigneeID != nil && *anc.AssigneeID != "" {
				recipientSet[*anc.AssigneeID] = struct{}{}
			}
		}
		recipients := make([]string, 0, len(recipientSet))
		for r := range recipientSet {
			recipients = append(recipients, r)
		}

		msg := fmt.Sprintf("Task #%d (%s) review rejected by %s and reopened for rework. Reason: %s", t.SeqNo, t.Title, sender, reason)
		_, err = s.events.Record(ctx, eventapp.RecordCommand{
			TaskID:     &t.ID,
			EventType:  eventdomain.EventTaskReviewRejected,
			SenderID:   sender,
			Message:    msg,
			TaskRefs:   refs,
			Recipients: recipients,
		})
		return err
	}); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) authorizeReview(ctx context.Context, principal httpkit.Principal, target domain.Task, downstreamHintID string) (reviewerNodeID string, callerDownstream *domain.Task, err error) {
	if principal.IsAdmin {
		return "", nil, nil
	}
	if !principal.HasPermission(rbacdomain.PermTaskReview) {
		return "", nil, apperr.Forbidden("missing permission: " + rbacdomain.PermTaskReview)
	}
	if target.AssigneeID != nil && *target.AssigneeID == principal.ActorID {
		return "", nil, apperr.Forbidden("agent cannot review its own task")
	}

	if ancID, isAnc, err := s.findAncestorAssignee(ctx, target, principal.ActorID); err != nil {
		return "", nil, err
	} else if isAnc {
		return ancID, nil, nil
	}

	if downstreamHintID != "" {
		ds, err := s.repo.FindByID(ctx, downstreamHintID)
		if err != nil {
			return "", nil, err
		}
		if ds == nil || ds.AssigneeID == nil || *ds.AssigneeID != principal.ActorID {
			return "", nil, apperr.Forbidden("downstream_task_id is not assigned to this agent")
		}
		if ds.Status != domain.StatusInProgress && ds.Status != domain.StatusReopened {
			return "", nil, apperr.InvalidState("downstream task must be in_progress or reopened to review its prerequisite")
		}
		preds, err := s.repo.ListPredecessorIDs(ctx, ds.ID)
		if err != nil {
			return "", nil, err
		}
		for _, pid := range preds {
			if pid == target.ID {
				return "", ds, nil
			}
		}
		return "", nil, apperr.Forbidden("target task is not a direct prerequisite of downstream_task_id")
	}

	// Auto-locate an active task owned by this agent that directly depends on target.
	cand, err := s.repo.FindActiveDependentTask(ctx, target.ID, principal.ActorID)
	if err != nil {
		return "", nil, err
	}
	if cand != nil {
		return "", cand, nil
	}
	return "", nil, apperr.Forbidden("only admin, an ancestor node task assignee, or an active downstream prerequisite assignee can review this task")
}

func (s *Service) reopenDownstreamSiblings(ctx context.Context, rejected domain.Task, callerDownstream *domain.Task, now int64) ([]domain.Task, error) {
	visited := map[string]struct{}{rejected.ID: {}}
	queue := []string{rejected.ID}
	reopened := []domain.Task{}

	for len(queue) > 0 {
		currID := queue[0]
		queue = queue[1:]
		succIDs, err := s.repo.ListSuccessorIDs(ctx, currID)
		if err != nil {
			return nil, err
		}
		if len(succIDs) == 0 {
			continue
		}
		succMap, err := s.repo.FindByIDs(ctx, succIDs)
		if err != nil {
			return nil, err
		}
		for _, sid := range succIDs {
			if _, seen := visited[sid]; seen {
				continue
			}
			visited[sid] = struct{}{}
			succ, ok := succMap[sid]
			if !ok {
				continue
			}
			queue = append(queue, sid)
			// Only reset tasks that have already progressed past blocked (ready, in_progress, completed, failed).
			if succ.Status == domain.StatusReady || succ.Status == domain.StatusInProgress ||
				succ.Status == domain.StatusCompleted || succ.Status == domain.StatusFailed {
				succ.Status = domain.StatusReopened
				succ.ResetStaleApproval()
				succ.UpdatedAt = now
				if err := s.repo.UpdateFields(ctx, succ); err != nil {
					return nil, err
				}
				reopened = append(reopened, succ)
			}
		}
	}

	if callerDownstream != nil {
		if _, seen := visited[callerDownstream.ID]; !seen && callerDownstream.Status != domain.StatusReopened {
			callerDownstream.Status = domain.StatusReopened
			callerDownstream.ResetStaleApproval()
			callerDownstream.UpdatedAt = now
			if err := s.repo.UpdateFields(ctx, *callerDownstream); err != nil {
				return nil, err
			}
			reopened = append(reopened, *callerDownstream)
		}
	}
	return reopened, nil
}

func (s *Service) reopenCompletedAncestors(ctx context.Context, rejected domain.Task, reviewerNodeID string, now int64) ([]domain.Task, error) {
	reopened := []domain.Task{}
	visited := map[string]struct{}{rejected.ID: {}}
	currParentID := rejected.ParentTaskID
	for currParentID != nil && *currParentID != "" {
		if _, seen := visited[*currParentID]; seen {
			break
		}
		visited[*currParentID] = struct{}{}
		anc, err := s.repo.FindByID(ctx, *currParentID)
		if err != nil || anc == nil {
			return reopened, err
		}
		// Keep a non-completed reviewing node task in its active execution state (e.g. in_progress);
		// if it had already completed, it must also reopen so no completed parent owns unfinished subtasks.
		if reviewerNodeID != "" && anc.ID == reviewerNodeID && anc.Status != domain.StatusCompleted {
			break
		}
		if anc.Status == domain.StatusCompleted {
			anc.Status = domain.StatusReopened
			anc.ResetStaleApproval()
			anc.UpdatedAt = now
			if err := s.repo.UpdateFields(ctx, *anc); err != nil {
				return nil, err
			}
			reopened = append(reopened, *anc)
		}
		currParentID = anc.ParentTaskID
	}
	return reopened, nil
}

func collectTaskStakeholders(t domain.Task) []string {
	rec := []string{t.AssignerID}
	if t.AssigneeID != nil && *t.AssigneeID != "" {
		rec = append(rec, *t.AssigneeID)
	}
	return httpkit.DedupeStrings(rec)
}

func (s *Service) validatePredecessors(ctx context.Context, principal httpkit.Principal, selfTaskID string, expectedParentID *string, predIDs []string) ([]domain.Task, bool, error) {
	if len(predIDs) == 0 {
		return nil, true, nil
	}
	predMap, err := s.repo.FindByIDs(ctx, predIDs)
	if err != nil {
		return nil, false, err
	}
	preds := make([]domain.Task, 0, len(predIDs))
	allCompleted := true
	for _, pid := range predIDs {
		if selfTaskID != "" && pid == selfTaskID {
			return nil, false, apperr.New(apperr.CodeDependencyCycle, 400, "task cannot depend on itself")
		}
		p, ok := predMap[pid]
		if !ok {
			return nil, false, apperr.InvalidInput("predecessor task not found: " + pid)
		}
		if !sameOptionalID(p.ParentTaskID, expectedParentID) {
			return nil, false, apperr.InvalidInput("predecessor task must be a sibling under the same parent task (cross-tree and parent-child dependencies are disallowed): " + pid)
		}
		if !principal.IsAdmin {
			accessible := (p.AssigneeID != nil && *p.AssigneeID == principal.ActorID) ||
				p.CreatorID == principal.ActorID ||
				p.AssignerID == principal.ActorID
			if !accessible {
				if _, isAnc, err := s.findAncestorAssignee(ctx, p, principal.ActorID); err != nil {
					return nil, false, err
				} else if isAnc {
					accessible = true
				}
			}
			if !accessible {
				return nil, false, apperr.Forbidden("predecessor task is not accessible: " + pid)
			}
		}
		if selfTaskID != "" {
			// If pid already depends (directly or transitively) on selfTaskID, adding pid -> selfTaskID forms a cycle.
			hasCycle, err := s.repo.HasDependencyPath(ctx, pid, selfTaskID)
			if err != nil {
				return nil, false, err
			}
			if hasCycle {
				return nil, false, apperr.New(apperr.CodeDependencyCycle, 400, "adding dependency would create a cycle")
			}
		}
		if p.Status != domain.StatusCompleted {
			allCompleted = false
		}
		preds = append(preds, p)
	}
	return preds, allCompleted, nil
}

func (s *Service) collectPrerequisiteDeliverables(ctx context.Context, taskID string) ([]domain.PrerequisiteDeliverable, error) {
	visited := map[string]struct{}{taskID: {}}
	directPreds, err := s.repo.ListPredecessorIDs(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if len(directPreds) == 0 {
		return []domain.PrerequisiteDeliverable{}, nil
	}

	queue := append([]string{}, directPreds...)
	orderedAncestorIDs := []string{}
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		if _, seen := visited[curr]; seen {
			continue
		}
		visited[curr] = struct{}{}
		orderedAncestorIDs = append(orderedAncestorIDs, curr)

		preds, err := s.repo.ListPredecessorIDs(ctx, curr)
		if err != nil {
			return nil, err
		}
		queue = append(queue, preds...)
	}
	if len(orderedAncestorIDs) == 0 {
		return []domain.PrerequisiteDeliverable{}, nil
	}

	// Reverse BFS order so deeper upstream roots appear before direct predecessors.
	for i, j := 0, len(orderedAncestorIDs)-1; i < j; i, j = i+1, j-1 {
		orderedAncestorIDs[i], orderedAncestorIDs[j] = orderedAncestorIDs[j], orderedAncestorIDs[i]
	}

	taskMap, err := s.repo.FindByIDs(ctx, orderedAncestorIDs)
	if err != nil {
		return nil, err
	}
	attMap, err := s.repo.ListAttachmentsByTaskIDs(ctx, orderedAncestorIDs)
	if err != nil {
		return nil, err
	}

	out := make([]domain.PrerequisiteDeliverable, 0, len(orderedAncestorIDs))
	for _, aid := range orderedAncestorIDs {
		t, ok := taskMap[aid]
		if !ok {
			continue
		}
		var delivs []domain.AttachmentView
		for _, att := range attMap[aid] {
			if att.Kind == domain.AttachmentDeliverable {
				delivs = append(delivs, att)
			}
		}
		if delivs == nil {
			delivs = []domain.AttachmentView{}
		}
		out = append(out, domain.PrerequisiteDeliverable{
			TaskID:           t.ID,
			SeqNo:            t.SeqNo,
			Title:            t.Title,
			Status:           t.Status,
			AssigneeID:       t.AssigneeID,
			ResultSummaryMD:  t.ResultSummaryMD,
			ResultStatusNote: t.ResultStatusNote,
			ResultPayload:    t.ResultPayload,
			Deliverables:     delivs,
			CompletedAt:      t.CompletedAt,
		})
	}
	return out, nil
}

func (s *Service) unlockDownstreamTasks(ctx context.Context, completedTask domain.Task, senderID string) error {
	succIDs, err := s.repo.ListSuccessorIDs(ctx, completedTask.ID)
	if err != nil {
		return err
	}
	if len(succIDs) == 0 {
		return nil
	}
	succMap, err := s.repo.FindByIDs(ctx, succIDs)
	if err != nil {
		return err
	}
	now := db.NowMs()
	for _, sid := range succIDs {
		succ, ok := succMap[sid]
		if !ok || (succ.Status != domain.StatusBlocked && succ.Status != domain.StatusReopened) {
			continue
		}
		allDone, err := s.repo.AllPredecessorsCompleted(ctx, succ.ID)
		if err != nil {
			return err
		}
		if !allDone {
			continue
		}
		wasReopened := succ.Status == domain.StatusReopened
		if !wasReopened {
			succ.Status = domain.StatusReady
			succ.UpdatedAt = now
			if err := s.repo.UpdateFields(ctx, succ); err != nil {
				return err
			}
		}
		if succ.AssigneeID != nil && *succ.AssigneeID != "" {
			msg := fmt.Sprintf("All prerequisites for task #%d (%s) are completed. The task is now ready to claim.", succ.SeqNo, succ.Title)
			if wasReopened {
				msg = fmt.Sprintf("Prerequisites for reopened task #%d (%s) are completed again. You can now re-claim and re-test it.", succ.SeqNo, succ.Title)
			}
			if _, err := s.events.Record(ctx, eventapp.RecordCommand{
				TaskID:    &succ.ID,
				EventType: eventdomain.EventTaskUnlocked,
				SenderID:  senderID,
				Message:   msg,
				TaskRefs: []eventdomain.TaskRef{
					toTaskRef(succ, "Unlocked Task", ""),
					toTaskRef(completedTask, "Completed Prerequisite", ""),
				},
				Recipients: []string{*succ.AssigneeID},
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) notifyParentIfSubtasksFinished(ctx context.Context, parentTaskID, senderID string) error {
	unfinished, err := s.repo.HasUnfinishedSubtasks(ctx, parentTaskID)
	if err != nil || unfinished {
		return err
	}
	parent, err := s.repo.FindByID(ctx, parentTaskID)
	if err != nil || parent == nil || parent.IsTerminal() {
		return err
	}
	children, err := s.repo.ListChildTasks(ctx, parentTaskID)
	if err != nil {
		return err
	}
	recipient := parent.AssignerID
	if parent.AssigneeID != nil && *parent.AssigneeID != "" {
		recipient = *parent.AssigneeID
	}
	refs := append([]eventdomain.TaskRef{toTaskRef(*parent, "Parent Task", "")}, toTaskRefs(children, "Subtask")...)
	msg := fmt.Sprintf("All %d subtask(s) under parent task #%d (%s) have reached terminal states. Please review deliverables and confirm final submission.",
		len(children), parent.SeqNo, parent.Title)
	_, err = s.events.Record(ctx, eventapp.RecordCommand{
		TaskID:     &parent.ID,
		EventType:  eventdomain.EventTaskSubtasksAllFinished,
		SenderID:   senderID,
		Message:    msg,
		TaskRefs:   refs,
		Recipients: []string{recipient},
	})
	return err
}

func (s *Service) loadOwnedTask(ctx context.Context, principal httpkit.Principal, taskID string) (*domain.Task, error) {
	t, err := s.repo.FindByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, apperr.NotFound("task not found")
	}
	if !principal.IsAdmin && (t.AssigneeID == nil || *t.AssigneeID != principal.ActorID) {
		return nil, apperr.Forbidden("task is not assigned to this agent")
	}
	return t, nil
}

func (s *Service) findAncestorAssignee(ctx context.Context, t domain.Task, actorID string) (string, bool, error) {
	visited := map[string]struct{}{t.ID: {}}
	currParentID := t.ParentTaskID
	for currParentID != nil && *currParentID != "" {
		if _, seen := visited[*currParentID]; seen {
			break
		}
		visited[*currParentID] = struct{}{}
		anc, err := s.repo.FindByID(ctx, *currParentID)
		if err != nil || anc == nil {
			return "", false, err
		}
		if anc.AssigneeID != nil && *anc.AssigneeID == actorID {
			return anc.ID, true, nil
		}
		currParentID = anc.ParentTaskID
	}
	return "", false, nil
}

func (s *Service) ensurePredecessorsCompleted(ctx context.Context, taskID string) error {
	allDone, err := s.repo.AllPredecessorsCompleted(ctx, taskID)
	if err != nil {
		return err
	}
	if !allDone {
		return apperr.InvalidState("cannot execute reopened task while prerequisite tasks are not completed")
	}
	return nil
}

func sameOptionalID(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func (s *Service) ensureFilesExist(ctx context.Context, fileIDs []string) error {
	if len(fileIDs) == 0 {
		return nil
	}
	ok, err := s.fileRepo.ExistsAll(ctx, fileIDs)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.InvalidInput("one or more file_ids do not exist")
	}
	return nil
}

func toTaskRef(t domain.Task, relation, reason string) eventdomain.TaskRef {
	return eventdomain.TaskRef{
		ID:       t.ID,
		SeqNo:    t.SeqNo,
		Title:    t.Title,
		Status:   t.Status,
		Relation: relation,
		Reason:   reason,
	}
}

func toTaskRefs(tasks []domain.Task, relation string) []eventdomain.TaskRef {
	refs := make([]eventdomain.TaskRef, 0, len(tasks))
	for _, t := range tasks {
		refs = append(refs, toTaskRef(t, relation, ""))
	}
	return refs
}

func normalizePriority(p string) string {
	v := strings.ToLower(strings.TrimSpace(p))
	if v == "" {
		return domain.PriorityMedium
	}
	return v
}
