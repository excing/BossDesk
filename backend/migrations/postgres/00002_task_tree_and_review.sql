-- +goose Up
-- +goose StatementBegin
ALTER TABLE tasks ADD COLUMN root_task_id VARCHAR(36) NULL REFERENCES tasks(id) ON DELETE CASCADE;
ALTER TABLE tasks ADD COLUMN review_status VARCHAR(32) NOT NULL DEFAULT 'pending';
ALTER TABLE tasks ADD COLUMN review_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN reviewer_id VARCHAR(64) NULL;
ALTER TABLE tasks ADD COLUMN reviewed_at BIGINT NULL;

WITH RECURSIVE tree_roots(id, root_id) AS (
    SELECT id, id AS root_id FROM tasks WHERE parent_task_id IS NULL
    UNION
    SELECT t.id, tr.root_id FROM tasks t JOIN tree_roots tr ON t.parent_task_id = tr.id
)
UPDATE tasks
SET root_task_id = tree_roots.root_id
FROM tree_roots
WHERE tasks.id = tree_roots.id AND tasks.root_task_id IS NULL;

CREATE INDEX IF NOT EXISTS idx_tasks_root_id ON tasks(root_task_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_tasks_root_id;
ALTER TABLE tasks DROP COLUMN IF EXISTS reviewed_at;
ALTER TABLE tasks DROP COLUMN IF EXISTS reviewer_id;
ALTER TABLE tasks DROP COLUMN IF EXISTS review_reason;
ALTER TABLE tasks DROP COLUMN IF EXISTS review_status;
ALTER TABLE tasks DROP COLUMN IF EXISTS root_task_id;
-- +goose StatementEnd
