package infrastructure

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"bossdesk/internal/features/task/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
)

const taskSelectCols = `id, seq_no, root_task_id, parent_task_id, title, description, priority, status,
	review_status, review_reason, reviewer_id, reviewed_at,
	progress, progress_note, creator_id, assigner_id, assignee_id, dispatch_mode,
	due_at, started_at, completed_at, result_summary_md, result_status_note, result_payload,
	created_at, updated_at`

type SQLRepository struct {
	db *db.Database
}

func NewSQLRepository(database *db.Database) *SQLRepository {
	return &SQLRepository{db: database}
}

func (r *SQLRepository) NextSeqNo(ctx context.Context) (int64, error) {
	var seq int64
	q := r.db.Rebind("UPDATE seq_counters SET val = val + 1 WHERE name = ? RETURNING val")
	if err := r.db.Executor(ctx).QueryRowContext(ctx, q, "task_seq").Scan(&seq); err != nil {
		return 0, apperr.Internal("allocate task seq_no", err)
	}
	return seq, nil
}

func (r *SQLRepository) Create(ctx context.Context, t domain.Task) error {
	if t.ReviewStatus == "" {
		t.ReviewStatus = domain.ReviewPending
	}
	q := r.db.Rebind(`
		INSERT INTO tasks (
			id, seq_no, root_task_id, parent_task_id, title, description, priority, status,
			review_status, review_reason, reviewer_id, reviewed_at,
			progress, progress_note, creator_id, assigner_id, assignee_id, dispatch_mode,
			due_at, started_at, completed_at, result_summary_md, result_status_note, result_payload,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	var payload any
	if t.ResultPayload != nil {
		payload = *t.ResultPayload
	}
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q,
		t.ID, t.SeqNo, nullStr(t.RootTaskID), nullStr(t.ParentTaskID), t.Title, t.Description, t.Priority, t.Status,
		t.ReviewStatus, t.ReviewReason, nullStr(t.ReviewerID), nullInt64(t.ReviewedAt),
		t.Progress, t.ProgressNote, t.CreatorID, t.AssignerID, nullStr(t.AssigneeID), t.DispatchMode,
		nullInt64(t.DueAt), nullInt64(t.StartedAt), nullInt64(t.CompletedAt),
		nullStr(t.ResultSummaryMD), nullStr(t.ResultStatusNote), payload,
		t.CreatedAt, t.UpdatedAt,
	); err != nil {
		return apperr.Internal("insert task", err)
	}
	return nil
}

func (r *SQLRepository) FindByID(ctx context.Context, id string) (*domain.Task, error) {
	q := r.db.Rebind(`SELECT ` + taskSelectCols + ` FROM tasks WHERE id = ?`)
	t, err := scanTask(r.db.Executor(ctx).QueryRowContext(ctx, q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.Internal("find task", err)
	}
	return &t, nil
}

func (r *SQLRepository) FindByIDs(ctx context.Context, ids []string) (map[string]domain.Task, error) {
	out := make(map[string]domain.Task, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	q := r.db.Rebind(`SELECT ` + taskSelectCols + ` FROM tasks WHERE id IN (` + placeholders + `)`)
	rows, err := r.db.Executor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, apperr.Internal("find tasks by ids", err)
	}
	defer rows.Close()
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, apperr.Internal("scan task", err)
		}
		out[t.ID] = t
	}
	return out, rows.Err()
}

func (r *SQLRepository) List(ctx context.Context, filter domain.ListFilter) ([]domain.Task, error) {
	var where []string
	var args []any
	if strings.TrimSpace(filter.AssigneeID) != "" {
		where = append(where, "assignee_id = ?")
		args = append(args, strings.TrimSpace(filter.AssigneeID))
	}
	if strings.TrimSpace(filter.AssignerID) != "" {
		where = append(where, "assigner_id = ?")
		args = append(args, strings.TrimSpace(filter.AssignerID))
	}
	if strings.TrimSpace(filter.RootTaskID) != "" {
		where = append(where, "root_task_id = ?")
		args = append(args, strings.TrimSpace(filter.RootTaskID))
	}
	if strings.TrimSpace(filter.TreeOwnerActorID) != "" {
		where = append(where, `id IN (
			WITH RECURSIVE owned_tree(id) AS (
				SELECT id FROM tasks WHERE assignee_id = ?
				UNION
				SELECT t.id FROM tasks t JOIN owned_tree ot ON t.parent_task_id = ot.id
			)
			SELECT id FROM owned_tree
		)`)
		args = append(args, strings.TrimSpace(filter.TreeOwnerActorID))
	}
	if strings.TrimSpace(filter.Status) != "" {
		where = append(where, "status = ?")
		args = append(args, strings.TrimSpace(filter.Status))
	}
	if strings.TrimSpace(filter.ParentTaskID) != "" {
		where = append(where, "parent_task_id = ?")
		args = append(args, strings.TrimSpace(filter.ParentTaskID))
	}
	if filter.HasUnreadEvents != nil && strings.TrimSpace(filter.CallerActorID) != "" {
		sub := `EXISTS (
			SELECT 1 FROM event_recipients er
			JOIN events e ON e.id = er.event_id
			WHERE e.task_id = tasks.id AND er.recipient_id = ? AND er.is_read = ?
		)`
		if !*filter.HasUnreadEvents {
			sub = "NOT " + sub
		}
		where = append(where, sub)
		args = append(args, strings.TrimSpace(filter.CallerActorID), false)
	}

	clause := ""
	if len(where) > 0 {
		clause = "WHERE " + strings.Join(where, " AND ")
	}
	orderBy := "created_at DESC"
	switch strings.ToLower(strings.TrimSpace(filter.SortBy)) {
	case "priority":
		orderBy = "CASE priority WHEN 'urgent' THEN 1 WHEN 'high' THEN 2 WHEN 'medium' THEN 3 ELSE 4 END ASC, CASE WHEN due_at IS NULL THEN 1 ELSE 0 END ASC, due_at ASC, created_at DESC"
	case "due_at":
		orderBy = "CASE WHEN due_at IS NULL THEN 1 ELSE 0 END ASC, due_at ASC, created_at DESC"
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)

	q := r.db.Rebind(`
		SELECT ` + taskSelectCols + `
		FROM tasks ` + clause + `
		ORDER BY ` + orderBy + `
		LIMIT ? OFFSET ?
	`)
	rows, err := r.db.Executor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, apperr.Internal("list tasks", err)
	}
	defer rows.Close()
	out := []domain.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, apperr.Internal("scan task", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *SQLRepository) UpdateFields(ctx context.Context, t domain.Task) error {
	var payload any
	if t.ResultPayload != nil {
		payload = *t.ResultPayload
	}
	if t.ReviewStatus == "" {
		t.ReviewStatus = domain.ReviewPending
	}
	q := r.db.Rebind(`
		UPDATE tasks
		SET status = ?, review_status = ?, review_reason = ?, reviewer_id = ?, reviewed_at = ?,
		    progress = ?, progress_note = ?, assigner_id = ?, assignee_id = ?,
		    dispatch_mode = ?, started_at = ?, completed_at = ?,
		    result_summary_md = ?, result_status_note = ?, result_payload = ?, updated_at = ?
		WHERE id = ?
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q,
		t.Status, t.ReviewStatus, t.ReviewReason, nullStr(t.ReviewerID), nullInt64(t.ReviewedAt),
		t.Progress, t.ProgressNote, t.AssignerID, nullStr(t.AssigneeID),
		t.DispatchMode, nullInt64(t.StartedAt), nullInt64(t.CompletedAt),
		nullStr(t.ResultSummaryMD), nullStr(t.ResultStatusNote), payload, t.UpdatedAt, t.ID,
	); err != nil {
		return apperr.Internal("update task", err)
	}
	return nil
}

func (r *SQLRepository) SetDependencies(ctx context.Context, taskID string, predecessorIDs []string, createdAt int64) error {
	qDel := r.db.Rebind("DELETE FROM task_dependencies WHERE task_id = ?")
	if _, err := r.db.Executor(ctx).ExecContext(ctx, qDel, taskID); err != nil {
		return apperr.Internal("clear task dependencies", err)
	}
	qIns := r.db.Rebind("INSERT INTO task_dependencies (task_id, predecessor_task_id, created_at) VALUES (?, ?, ?)")
	for _, pid := range predecessorIDs {
		if _, err := r.db.Executor(ctx).ExecContext(ctx, qIns, taskID, pid, createdAt); err != nil {
			return apperr.InvalidInput("invalid predecessor task id: " + pid)
		}
	}
	return nil
}

func (r *SQLRepository) ListPredecessorIDs(ctx context.Context, taskID string) ([]string, error) {
	return r.listIDs(ctx, "SELECT predecessor_task_id FROM task_dependencies WHERE task_id = ? ORDER BY created_at ASC", taskID)
}

func (r *SQLRepository) ListSuccessorIDs(ctx context.Context, predecessorTaskID string) ([]string, error) {
	return r.listIDs(ctx, "SELECT task_id FROM task_dependencies WHERE predecessor_task_id = ? ORDER BY created_at ASC", predecessorTaskID)
}

// FindActiveDependentTask locates the caller's most recently updated in_progress/reopened direct downstream task.
func (r *SQLRepository) FindActiveDependentTask(ctx context.Context, predecessorTaskID, assigneeID string) (*domain.Task, error) {
	q := r.db.Rebind(`
		SELECT ` + taskSelectCols + `
		FROM tasks
		WHERE id IN (SELECT task_id FROM task_dependencies WHERE predecessor_task_id = ?)
		  AND assignee_id = ?
		  AND status IN (?, ?)
		ORDER BY updated_at DESC
		LIMIT 1
	`)
	row := r.db.Executor(ctx).QueryRowContext(ctx, q, predecessorTaskID, assigneeID, domain.StatusInProgress, domain.StatusReopened)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.Internal("find active dependent task", err)
	}
	return &t, nil
}

// LockTree serializes state-changing tree operations under PostgreSQL by locking the root task row FOR UPDATE.
func (r *SQLRepository) LockTree(ctx context.Context, taskID string) error {
	if r.db.Dialect != db.DialectPostgres || strings.TrimSpace(taskID) == "" {
		return nil
	}
	q := r.db.Rebind(`
		SELECT id FROM tasks
		WHERE id = COALESCE((SELECT root_task_id FROM tasks WHERE id = ?), ?)
		FOR UPDATE
	`)
	var lockedID string
	err := r.db.Executor(ctx).QueryRowContext(ctx, q, taskID, taskID).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return apperr.Internal("lock task tree", err)
	}
	return nil
}

func (r *SQLRepository) ListChildTasks(ctx context.Context, parentTaskID string) ([]domain.Task, error) {
	return r.List(ctx, domain.ListFilter{ParentTaskID: parentTaskID, Limit: 500})
}

func (r *SQLRepository) SummarizeSubtasks(ctx context.Context, parentTaskIDs []string) (map[string]domain.SubtaskSummary, error) {
	out := make(map[string]domain.SubtaskSummary, len(parentTaskIDs))
	if len(parentTaskIDs) == 0 {
		return out, nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(parentTaskIDs)), ",")
	args := make([]any, 0, len(parentTaskIDs))
	for _, id := range parentTaskIDs {
		args = append(args, id)
	}
	q := r.db.Rebind(`
		SELECT parent_task_id, status, COUNT(1)
		FROM tasks
		WHERE parent_task_id IN (` + placeholders + `)
		GROUP BY parent_task_id, status
	`)
	rows, err := r.db.Executor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, apperr.Internal("summarize subtasks", err)
	}
	defer rows.Close()
	for rows.Next() {
		var pid, status string
		var cnt int
		if err := rows.Scan(&pid, &status, &cnt); err != nil {
			return nil, apperr.Internal("scan subtask summary", err)
		}
		s := out[pid]
		s.Total += cnt
		switch status {
		case domain.StatusBlocked:
			s.Blocked += cnt
		case domain.StatusReady:
			s.Ready += cnt
		case domain.StatusInProgress:
			s.InProgress += cnt
		case domain.StatusReopened:
			s.Reopened += cnt
		case domain.StatusCompleted:
			s.Completed += cnt
		case domain.StatusFailed:
			s.Failed += cnt
		case domain.StatusCancelled:
			s.Cancelled += cnt
		}
		out[pid] = s
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for pid, s := range out {
		s.AllTerminal = s.Total > 0 && (s.Completed+s.Failed+s.Cancelled == s.Total)
		out[pid] = s
	}
	return out, nil
}

func (r *SQLRepository) AllPredecessorsCompleted(ctx context.Context, taskID string) (bool, error) {
	q := r.db.Rebind(`
		SELECT COUNT(1)
		FROM task_dependencies td
		JOIN tasks p ON p.id = td.predecessor_task_id
		WHERE td.task_id = ? AND p.status <> 'completed'
	`)
	var unfinished int
	if err := r.db.Executor(ctx).QueryRowContext(ctx, q, taskID).Scan(&unfinished); err != nil {
		return false, apperr.Internal("check predecessor completion", err)
	}
	return unfinished == 0, nil
}

func (r *SQLRepository) HasUnfinishedSubtasks(ctx context.Context, parentTaskID string) (bool, error) {
	q := r.db.Rebind(`
		SELECT COUNT(1)
		FROM tasks
		WHERE parent_task_id = ? AND status NOT IN ('completed', 'failed', 'cancelled')
	`)
	var unfinished int
	if err := r.db.Executor(ctx).QueryRowContext(ctx, q, parentTaskID).Scan(&unfinished); err != nil {
		return false, apperr.Internal("check unfinished subtasks", err)
	}
	return unfinished > 0, nil
}

// HasDependencyPath reports whether targetTaskID is reachable by walking upstream predecessors from fromTaskID.
func (r *SQLRepository) HasDependencyPath(ctx context.Context, fromTaskID, targetTaskID string) (bool, error) {
	if fromTaskID == targetTaskID {
		return true, nil
	}
	visited := map[string]struct{}{fromTaskID: {}}
	queue := []string{fromTaskID}
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		preds, err := r.ListPredecessorIDs(ctx, curr)
		if err != nil {
			return false, err
		}
		for _, pid := range preds {
			if pid == targetTaskID {
				return true, nil
			}
			if _, ok := visited[pid]; !ok {
				visited[pid] = struct{}{}
				queue = append(queue, pid)
			}
		}
	}
	return false, nil
}

func (r *SQLRepository) AddAttachments(ctx context.Context, taskID string, fileIDs []string, kind string, createdAt int64) error {
	if len(fileIDs) == 0 {
		return nil
	}
	q := r.db.Rebind("INSERT INTO task_attachments (id, task_id, file_id, kind, created_at) VALUES (?, ?, ?, ?, ?)")
	for _, fid := range fileIDs {
		if _, err := r.db.Executor(ctx).ExecContext(ctx, q, db.NewID(), taskID, fid, kind, createdAt); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
				continue
			}
			return apperr.InvalidInput("invalid attachment file_id: " + fid)
		}
	}
	return nil
}

func (r *SQLRepository) ListAttachmentsByTaskIDs(ctx context.Context, taskIDs []string) (map[string][]domain.AttachmentView, error) {
	out := make(map[string][]domain.AttachmentView, len(taskIDs))
	if len(taskIDs) == 0 {
		return out, nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(taskIDs)), ",")
	args := make([]any, 0, len(taskIDs))
	for _, id := range taskIDs {
		args = append(args, id)
	}
	q := r.db.Rebind(`
		SELECT ta.task_id, ta.file_id, ta.kind, f.original_name, f.mime_type, f.size_bytes
		FROM task_attachments ta
		JOIN files f ON f.id = ta.file_id
		WHERE ta.task_id IN (` + placeholders + `)
		ORDER BY ta.created_at ASC
	`)
	rows, err := r.db.Executor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, apperr.Internal("list task attachments", err)
	}
	defer rows.Close()
	for rows.Next() {
		var tid string
		var att domain.AttachmentView
		if err := rows.Scan(&tid, &att.FileID, &att.Kind, &att.OriginalName, &att.MimeType, &att.SizeBytes); err != nil {
			return nil, apperr.Internal("scan task attachment", err)
		}
		out[tid] = append(out[tid], att)
	}
	return out, rows.Err()
}

func (r *SQLRepository) listIDs(ctx context.Context, query, arg string) ([]string, error) {
	rows, err := r.db.Executor(ctx).QueryContext(ctx, r.db.Rebind(query), arg)
	if err != nil {
		return nil, apperr.Internal("query dependency ids", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, apperr.Internal("scan dependency id", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

type taskScanner interface {
	Scan(dest ...any) error
}

func scanTask(s taskScanner) (domain.Task, error) {
	var t domain.Task
	var rootID, parentID, reviewerID, assigneeID, resMD, resNote, resPayload sql.NullString
	var reviewedAt, dueAt, startedAt, completedAt sql.NullInt64
	err := s.Scan(
		&t.ID, &t.SeqNo, &rootID, &parentID, &t.Title, &t.Description, &t.Priority, &t.Status,
		&t.ReviewStatus, &t.ReviewReason, &reviewerID, &reviewedAt,
		&t.Progress, &t.ProgressNote, &t.CreatorID, &t.AssignerID, &assigneeID, &t.DispatchMode,
		&dueAt, &startedAt, &completedAt, &resMD, &resNote, &resPayload,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return t, err
	}
	if rootID.Valid {
		t.RootTaskID = &rootID.String
	}
	if parentID.Valid {
		t.ParentTaskID = &parentID.String
	}
	if reviewerID.Valid {
		t.ReviewerID = &reviewerID.String
	}
	if reviewedAt.Valid {
		t.ReviewedAt = &reviewedAt.Int64
	}
	if assigneeID.Valid {
		t.AssigneeID = &assigneeID.String
	}
	if dueAt.Valid {
		t.DueAt = &dueAt.Int64
	}
	if startedAt.Valid {
		t.StartedAt = &startedAt.Int64
	}
	if completedAt.Valid {
		t.CompletedAt = &completedAt.Int64
	}
	if resMD.Valid {
		t.ResultSummaryMD = &resMD.String
	}
	if resNote.Valid {
		t.ResultStatusNote = &resNote.String
	}
	if resPayload.Valid {
		t.ResultPayload = &resPayload.String
	}
	return t, nil
}

func nullStr(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func nullInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}
