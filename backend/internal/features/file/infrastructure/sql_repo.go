package infrastructure

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"bossdesk/internal/features/file/domain"
	"bossdesk/internal/shared/db"
	apperr "bossdesk/internal/shared/errors"
)

type SQLRepository struct {
	db *db.Database
}

func NewSQLRepository(database *db.Database) *SQLRepository {
	return &SQLRepository{db: database}
}

func (r *SQLRepository) Create(ctx context.Context, f domain.StoredFile) error {
	q := r.db.Rebind(`
		INSERT INTO files (id, storage_key, original_name, mime_type, size_bytes, sha256, uploader_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if _, err := r.db.Executor(ctx).ExecContext(ctx, q,
		f.ID, f.StorageKey, f.OriginalName, f.MimeType, f.SizeBytes, f.SHA256, f.UploaderID, f.CreatedAt,
	); err != nil {
		return apperr.Internal("insert file metadata", err)
	}
	return nil
}

func (r *SQLRepository) FindByID(ctx context.Context, id string) (*domain.StoredFile, error) {
	var f domain.StoredFile
	q := r.db.Rebind("SELECT id, storage_key, original_name, mime_type, size_bytes, sha256, uploader_id, created_at FROM files WHERE id = ?")
	err := r.db.Executor(ctx).QueryRowContext(ctx, q, id).Scan(
		&f.ID, &f.StorageKey, &f.OriginalName, &f.MimeType, &f.SizeBytes, &f.SHA256, &f.UploaderID, &f.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.Internal("find file metadata", err)
	}
	return &f, nil
}

func (r *SQLRepository) ExistsAll(ctx context.Context, ids []string) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			args = append(args, id)
		}
	}
	if len(args) == 0 {
		return true, nil
	}
	placeholders = strings.TrimRight(strings.Repeat("?,", len(args)), ",")
	q := r.db.Rebind("SELECT COUNT(1) FROM files WHERE id IN (" + placeholders + ")")
	var count int
	if err := r.db.Executor(ctx).QueryRowContext(ctx, q, args...).Scan(&count); err != nil {
		return false, apperr.Internal("verify file ids", err)
	}
	return count == len(args), nil
}

// CanAgentAccessFile grants access if the agent uploaded the file, received an event attaching it,
// owns/assigned a task attaching it, or owns a downstream task whose transitive prerequisite attaches a deliverable.
func (r *SQLRepository) CanAgentAccessFile(ctx context.Context, agentID, fileID string) (bool, error) {
	qDirect := r.db.Rebind(`
		SELECT CASE WHEN (
			EXISTS (SELECT 1 FROM files f WHERE f.id = ? AND f.uploader_id = ?)
			OR EXISTS (
				SELECT 1 FROM event_attachments ea
				JOIN event_recipients er ON er.event_id = ea.event_id
				WHERE ea.file_id = ? AND er.recipient_id = ?
			)
			OR EXISTS (
				SELECT 1 FROM task_attachments ta
				JOIN tasks t ON t.id = ta.task_id
				WHERE ta.file_id = ? AND (t.assignee_id = ? OR t.assigner_id = ?)
			)
			OR EXISTS (
				WITH RECURSIVE owned_tree(id) AS (
					SELECT id FROM tasks WHERE assignee_id = ?
					UNION ALL
					SELECT t.id FROM tasks t JOIN owned_tree ot ON t.parent_task_id = ot.id
				)
				SELECT 1 FROM task_attachments ta
				WHERE ta.file_id = ? AND ta.task_id IN (SELECT id FROM owned_tree)
			)
		) THEN 1 ELSE 0 END
	`)
	var direct int
	if err := r.db.Executor(ctx).QueryRowContext(ctx, qDirect, fileID, agentID, fileID, agentID, fileID, agentID, agentID, agentID, fileID).Scan(&direct); err != nil {
		return false, apperr.Internal("check direct file access", err)
	}
	if direct != 0 {
		return true, nil
	}

	// Check transitive prerequisite deliverables for tasks assigned to this agent.
	qOwned := r.db.Rebind("SELECT id FROM tasks WHERE assignee_id = ?")
	rows, err := r.db.Executor(ctx).QueryContext(ctx, qOwned, agentID)
	if err != nil {
		return false, apperr.Internal("query agent tasks for file access", err)
	}
	defer rows.Close()

	queue := []string{}
	visited := make(map[string]struct{})
	for rows.Next() {
		var tid string
		if err := rows.Scan(&tid); err != nil {
			return false, apperr.Internal("scan owned task id", err)
		}
		queue = append(queue, tid)
		visited[tid] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}

	ancestors := []string{}
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		qPred := r.db.Rebind("SELECT predecessor_task_id FROM task_dependencies WHERE task_id = ?")
		pRows, err := r.db.Executor(ctx).QueryContext(ctx, qPred, curr)
		if err != nil {
			return false, apperr.Internal("traverse task dependencies for file access", err)
		}
		for pRows.Next() {
			var pid string
			if err := pRows.Scan(&pid); err != nil {
				_ = pRows.Close()
				return false, err
			}
			if _, ok := visited[pid]; !ok {
				visited[pid] = struct{}{}
				queue = append(queue, pid)
				ancestors = append(ancestors, pid)
			}
		}
		_ = pRows.Close()
	}
	if len(ancestors) == 0 {
		return false, nil
	}

	placeholders := strings.TrimRight(strings.Repeat("?,", len(ancestors)), ",")
	args := make([]any, 0, len(ancestors)+1)
	args = append(args, fileID)
	for _, aid := range ancestors {
		args = append(args, aid)
	}
	qAnc := r.db.Rebind("SELECT COUNT(1) FROM task_attachments WHERE file_id = ? AND kind = 'deliverable' AND task_id IN (" + placeholders + ")")
	var count int
	if err := r.db.Executor(ctx).QueryRowContext(ctx, qAnc, args...).Scan(&count); err != nil {
		return false, apperr.Internal("check ancestor deliverable access", err)
	}
	return count > 0, nil
}
