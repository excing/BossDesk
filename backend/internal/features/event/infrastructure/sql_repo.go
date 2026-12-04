package infrastructure

import (
	"context"
	"database/sql"
	"strings"

	"bossdesk/internal/features/event/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
)

type SQLRepository struct {
	db *db.Database
}

func NewSQLRepository(database *db.Database) *SQLRepository {
	return &SQLRepository{db: database}
}

func (r *SQLRepository) Create(ctx context.Context, evt domain.Event, recipients []domain.RecipientDelivery, fileIDs []string) error {
	var taskID any
	if evt.TaskID != nil {
		taskID = *evt.TaskID
	}
	qEvt := r.db.Rebind(`
		INSERT INTO events (id, task_id, event_type, sender_id, content_md, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, qEvt,
		evt.ID, taskID, evt.EventType, evt.SenderID, evt.ContentMD, evt.CreatedAt,
	); err != nil {
		return apperr.Internal("insert event", err)
	}

	qRec := r.db.Rebind(`
		INSERT INTO event_recipients (event_id, recipient_id, is_read, read_at, webhook_status, webhook_attempts)
		VALUES (?, ?, ?, NULL, ?, 0)
	`)
	for _, rec := range recipients {
		status := rec.WebhookStatus
		if status == "" {
			status = "none"
		}
		if _, err := r.db.Executor(ctx).ExecContext(ctx, qRec, evt.ID, rec.RecipientID, false, status); err != nil {
			return apperr.Internal("insert event recipient", err)
		}
	}

	qAtt := r.db.Rebind("INSERT INTO event_attachments (event_id, file_id, created_at) VALUES (?, ?, ?)")
	for _, fid := range fileIDs {
		if _, err := r.db.Executor(ctx).ExecContext(ctx, qAtt, evt.ID, fid, evt.CreatedAt); err != nil {
			return apperr.InvalidInput("invalid file_id in event attachments: " + fid)
		}
	}
	return nil
}

func (r *SQLRepository) ListInbox(ctx context.Context, recipientID string, unreadOnly bool, taskID string, limit, offset int) ([]domain.InboxEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var where []string
	var args []any
	where = append(where, "er.recipient_id = ?")
	args = append(args, recipientID)
	if unreadOnly {
		where = append(where, "er.is_read = ?")
		args = append(args, false)
	}
	if strings.TrimSpace(taskID) != "" {
		where = append(where, "e.task_id = ?")
		args = append(args, strings.TrimSpace(taskID))
	}

	query := `
		SELECT e.id, e.task_id, e.event_type, e.sender_id, e.content_md, e.created_at,
		       er.recipient_id, er.is_read, er.read_at, er.webhook_status
		FROM event_recipients er
		JOIN events e ON e.id = er.event_id
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY e.created_at DESC
		LIMIT ? OFFSET ?
	`
	args = append(args, limit, offset)
	return r.queryInboxRows(ctx, query, args...)
}

func (r *SQLRepository) ListUnreadForTaskRecipient(ctx context.Context, taskID, recipientID string) ([]domain.InboxEvent, error) {
	query := `
		SELECT e.id, e.task_id, e.event_type, e.sender_id, e.content_md, e.created_at,
		       er.recipient_id, er.is_read, er.read_at, er.webhook_status
		FROM event_recipients er
		JOIN events e ON e.id = er.event_id
		WHERE e.task_id = ? AND er.recipient_id = ? AND er.is_read = ?
		ORDER BY e.created_at ASC
	`
	return r.queryInboxRows(ctx, query, taskID, recipientID, false)
}

func (r *SQLRepository) queryInboxRows(ctx context.Context, query string, args ...any) ([]domain.InboxEvent, error) {
	rows, err := r.db.Executor(ctx).QueryContext(ctx, r.db.Rebind(query), args...)
	if err != nil {
		return nil, apperr.Internal("query inbox events", err)
	}
	defer rows.Close()

	out := []domain.InboxEvent{}
	eventIDs := []string{}
	for rows.Next() {
		var item domain.InboxEvent
		var tID sql.NullString
		var readAt sql.NullInt64
		if err := rows.Scan(
			&item.ID, &tID, &item.EventType, &item.SenderID, &item.ContentMD, &item.CreatedAt,
			&item.RecipientID, &item.IsRead, &readAt, &item.WebhookStatus,
		); err != nil {
			return nil, apperr.Internal("scan inbox event", err)
		}
		if tID.Valid {
			item.TaskID = &tID.String
		}
		if readAt.Valid {
			item.ReadAt = &readAt.Int64
		}
		item.Attachments = []domain.AttachmentView{}
		out = append(out, item)
		eventIDs = append(eventIDs, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Internal("iterate inbox events", err)
	}
	if len(eventIDs) == 0 {
		return out, nil
	}
	attMap, err := r.loadAttachmentsForEvents(ctx, eventIDs)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if atts, ok := attMap[out[i].ID]; ok {
			out[i].Attachments = atts
		}
	}
	return out, nil
}

func (r *SQLRepository) ListByTask(ctx context.Context, taskID string) ([]domain.Event, error) {
	q := r.db.Rebind(`
		SELECT id, task_id, event_type, sender_id, content_md, created_at
		FROM events
		WHERE task_id = ?
		ORDER BY created_at ASC
	`)
	rows, err := r.db.Executor(ctx).QueryContext(ctx, q, taskID)
	if err != nil {
		return nil, apperr.Internal("list task events", err)
	}
	defer rows.Close()

	out := []domain.Event{}
	eventIDs := []string{}
	for rows.Next() {
		var e domain.Event
		var tID sql.NullString
		if err := rows.Scan(&e.ID, &tID, &e.EventType, &e.SenderID, &e.ContentMD, &e.CreatedAt); err != nil {
			return nil, apperr.Internal("scan task event", err)
		}
		if tID.Valid {
			e.TaskID = &tID.String
		}
		e.Attachments = []domain.AttachmentView{}
		out = append(out, e)
		eventIDs = append(eventIDs, e.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Internal("iterate task events", err)
	}
	if len(eventIDs) == 0 {
		return out, nil
	}
	attMap, err := r.loadAttachmentsForEvents(ctx, eventIDs)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if atts, ok := attMap[out[i].ID]; ok {
			out[i].Attachments = atts
		}
	}
	return out, nil
}

func (r *SQLRepository) CountUnreadByTaskForRecipient(ctx context.Context, recipientID string, taskIDs []string) (map[string]int, error) {
	out := make(map[string]int, len(taskIDs))
	if len(taskIDs) == 0 {
		return out, nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(taskIDs)), ",")
	args := make([]any, 0, len(taskIDs)+2)
	args = append(args, recipientID, false)
	for _, tid := range taskIDs {
		args = append(args, tid)
	}
	q := r.db.Rebind(`
		SELECT e.task_id, COUNT(1)
		FROM event_recipients er
		JOIN events e ON e.id = er.event_id
		WHERE er.recipient_id = ? AND er.is_read = ? AND e.task_id IN (` + placeholders + `)
		GROUP BY e.task_id
	`)
	rows, err := r.db.Executor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, apperr.Internal("count unread events by task", err)
	}
	defer rows.Close()
	for rows.Next() {
		var tid string
		var cnt int
		if err := rows.Scan(&tid, &cnt); err != nil {
			return nil, apperr.Internal("scan unread count", err)
		}
		out[tid] = cnt
	}
	return out, rows.Err()
}

func (r *SQLRepository) MarkRead(ctx context.Context, recipientID string, eventIDs []string, readAt int64) (int64, error) {
	placeholders := strings.TrimRight(strings.Repeat("?,", len(eventIDs)), ",")
	args := make([]any, 0, len(eventIDs)+4)
	args = append(args, true, readAt, recipientID, false)
	for _, eid := range eventIDs {
		args = append(args, eid)
	}
	q := r.db.Rebind(`
		UPDATE event_recipients
		SET is_read = ?, read_at = ?
		WHERE recipient_id = ? AND is_read = ? AND event_id IN (` + placeholders + `)
	`)
	res, err := r.db.Executor(ctx).ExecContext(ctx, q, args...)
	if err != nil {
		return 0, apperr.Internal("mark events read", err)
	}
	affected, _ := res.RowsAffected()
	return affected, nil
}

func (r *SQLRepository) UpdateWebhookStatus(ctx context.Context, eventID, recipientID, status string, attempts int) error {
	q := r.db.Rebind(`
		UPDATE event_recipients
		SET webhook_status = ?, webhook_attempts = ?
		WHERE event_id = ? AND recipient_id = ?
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q, status, attempts, eventID, recipientID); err != nil {
		return apperr.Internal("update webhook status", err)
	}
	return nil
}

func (r *SQLRepository) loadAttachmentsForEvents(ctx context.Context, eventIDs []string) (map[string][]domain.AttachmentView, error) {
	placeholders := strings.TrimRight(strings.Repeat("?,", len(eventIDs)), ",")
	args := make([]any, 0, len(eventIDs))
	for _, id := range eventIDs {
		args = append(args, id)
	}
	q := r.db.Rebind(`
		SELECT ea.event_id, f.id, f.original_name, f.mime_type, f.size_bytes
		FROM event_attachments ea
		JOIN files f ON f.id = ea.file_id
		WHERE ea.event_id IN (` + placeholders + `)
		ORDER BY ea.created_at ASC
	`)
	rows, err := r.db.Executor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, apperr.Internal("load event attachments", err)
	}
	defer rows.Close()
	out := make(map[string][]domain.AttachmentView)
	for rows.Next() {
		var eid string
		var att domain.AttachmentView
		if err := rows.Scan(&eid, &att.FileID, &att.OriginalName, &att.MimeType, &att.SizeBytes); err != nil {
			return nil, apperr.Internal("scan event attachment", err)
		}
		out[eid] = append(out[eid], att)
	}
	return out, rows.Err()
}
