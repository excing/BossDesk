-- +goose Up
-- +goose StatementBegin
ALTER TABLE tasks ADD COLUMN root_task_id VARCHAR(36) NULL REFERENCES tasks(id) ON DELETE CASCADE;
ALTER TABLE tasks ADD COLUMN review_status VARCHAR(32) NOT NULL DEFAULT 'pending';
ALTER TABLE tasks ADD COLUMN review_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN reviewer_id VARCHAR(64) NULL;
ALTER TABLE tasks ADD COLUMN reviewed_at BIGINT NULL;

UPDATE tasks SET root_task_id = id WHERE parent_task_id IS NULL AND root_task_id IS NULL;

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
