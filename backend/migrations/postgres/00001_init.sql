-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS admin_users (
    id VARCHAR(36) PRIMARY KEY,
    username VARCHAR(64) NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    token_version INTEGER NOT NULL DEFAULT 1,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS roles (
    id VARCHAR(36) PRIMARY KEY,
    code VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(128) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_system BOOLEAN NOT NULL DEFAULT FALSE,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS role_permissions (
    role_id VARCHAR(36) NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_code VARCHAR(64) NOT NULL,
    PRIMARY KEY (role_id, permission_code)
);

CREATE TABLE IF NOT EXISTS ai_teams (
    id VARCHAR(36) PRIMARY KEY,
    name VARCHAR(128) NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS agents (
    id VARCHAR(36) PRIMARY KEY,
    name VARCHAR(128) NOT NULL UNIQUE,
    capability_desc TEXT NOT NULL,
    status VARCHAR(32) NOT NULL,
    api_key_hash VARCHAR(128) NOT NULL UNIQUE,
    api_key_prefix VARCHAR(16) NOT NULL,
    api_key_plain_enc TEXT NULL,
    init_token_hash VARCHAR(128) NULL UNIQUE,
    activated_at BIGINT NULL,
    last_seen_at BIGINT NULL,
    webhook_url TEXT NULL,
    webhook_secret_enc TEXT NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS system_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    default_agent_id VARCHAR(36) NULL REFERENCES agents(id) ON DELETE SET NULL,
    jev_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    jev_base_url TEXT NOT NULL DEFAULT '',
    jev_api_key_enc TEXT NOT NULL DEFAULT '',
    jev_model VARCHAR(128) NOT NULL DEFAULT '',
    public_base_url TEXT NOT NULL DEFAULT '',
    updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_roles (
    agent_id VARCHAR(36) NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    role_id VARCHAR(36) NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    PRIMARY KEY (agent_id, role_id)
);

CREATE TABLE IF NOT EXISTS ai_team_members (
    team_id VARCHAR(36) NOT NULL REFERENCES ai_teams(id) ON DELETE CASCADE,
    agent_id VARCHAR(36) NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    joined_at BIGINT NOT NULL,
    PRIMARY KEY (team_id, agent_id)
);

CREATE TABLE IF NOT EXISTS agent_managed_teams (
    manager_agent_id VARCHAR(36) NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    team_id VARCHAR(36) NOT NULL REFERENCES ai_teams(id) ON DELETE CASCADE,
    granted_at BIGINT NOT NULL,
    PRIMARY KEY (manager_agent_id, team_id)
);

CREATE TABLE IF NOT EXISTS seq_counters (
    name VARCHAR(64) PRIMARY KEY,
    val BIGINT NOT NULL
);

INSERT INTO seq_counters (name, val) VALUES ('task_seq', 0) ON CONFLICT (name) DO NOTHING;

CREATE TABLE IF NOT EXISTS tasks (
    id VARCHAR(36) PRIMARY KEY,
    seq_no BIGINT NOT NULL UNIQUE,
    parent_task_id VARCHAR(36) NULL REFERENCES tasks(id) ON DELETE RESTRICT,
    title VARCHAR(255) NOT NULL,
    description TEXT NOT NULL,
    priority VARCHAR(16) NOT NULL,
    status VARCHAR(32) NOT NULL,
    progress INTEGER NOT NULL DEFAULT 0,
    progress_note TEXT NOT NULL DEFAULT '',
    creator_id VARCHAR(64) NOT NULL,
    assigner_id VARCHAR(64) NOT NULL,
    assignee_id VARCHAR(36) NULL REFERENCES agents(id) ON DELETE SET NULL,
    dispatch_mode VARCHAR(24) NOT NULL,
    due_at BIGINT NULL,
    started_at BIGINT NULL,
    completed_at BIGINT NULL,
    result_summary_md TEXT NULL,
    result_status_note TEXT NULL,
    result_payload JSONB NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_tasks_assignee_status ON tasks(assignee_id, status);
CREATE INDEX IF NOT EXISTS idx_tasks_parent_status ON tasks(parent_task_id, status);
CREATE INDEX IF NOT EXISTS idx_tasks_status_priority ON tasks(status, priority, due_at);

CREATE TABLE IF NOT EXISTS task_dependencies (
    task_id VARCHAR(36) NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    predecessor_task_id VARCHAR(36) NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    created_at BIGINT NOT NULL,
    PRIMARY KEY (task_id, predecessor_task_id),
    CHECK (task_id <> predecessor_task_id)
);

CREATE INDEX IF NOT EXISTS idx_task_deps_predecessor ON task_dependencies(predecessor_task_id, task_id);

CREATE TABLE IF NOT EXISTS files (
    id VARCHAR(36) PRIMARY KEY,
    storage_key TEXT NOT NULL,
    original_name VARCHAR(255) NOT NULL,
    mime_type VARCHAR(128) NOT NULL,
    size_bytes BIGINT NOT NULL,
    sha256 VARCHAR(64) NOT NULL,
    uploader_id VARCHAR(64) NOT NULL,
    created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS task_attachments (
    id VARCHAR(36) PRIMARY KEY,
    task_id VARCHAR(36) NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    file_id VARCHAR(36) NOT NULL REFERENCES files(id) ON DELETE RESTRICT,
    kind VARCHAR(16) NOT NULL,
    created_at BIGINT NOT NULL,
    UNIQUE (task_id, file_id, kind)
);

CREATE TABLE IF NOT EXISTS events (
    id VARCHAR(36) PRIMARY KEY,
    task_id VARCHAR(36) NULL REFERENCES tasks(id) ON DELETE CASCADE,
    event_type VARCHAR(48) NOT NULL,
    sender_id VARCHAR(64) NOT NULL,
    content_md TEXT NOT NULL,
    created_at BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_events_task_created ON events(task_id, created_at);

CREATE TABLE IF NOT EXISTS event_recipients (
    event_id VARCHAR(36) NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    recipient_id VARCHAR(64) NOT NULL,
    is_read BOOLEAN NOT NULL DEFAULT FALSE,
    read_at BIGINT NULL,
    webhook_status VARCHAR(16) NOT NULL DEFAULT 'none',
    webhook_attempts INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (event_id, recipient_id)
);

CREATE INDEX IF NOT EXISTS idx_event_recipients_inbox ON event_recipients(recipient_id, is_read, event_id);

CREATE TABLE IF NOT EXISTS event_attachments (
    event_id VARCHAR(36) NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    file_id VARCHAR(36) NOT NULL REFERENCES files(id) ON DELETE RESTRICT,
    created_at BIGINT NOT NULL,
    PRIMARY KEY (event_id, file_id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS event_attachments;
DROP TABLE IF EXISTS event_recipients;
DROP TABLE IF EXISTS events;
DROP TABLE IF EXISTS task_attachments;
DROP TABLE IF EXISTS files;
DROP TABLE IF EXISTS task_dependencies;
DROP TABLE IF EXISTS tasks;
DROP TABLE IF EXISTS seq_counters;
DROP TABLE IF EXISTS agent_managed_teams;
DROP TABLE IF EXISTS ai_team_members;
DROP TABLE IF EXISTS agent_roles;
DROP TABLE IF EXISTS system_settings;
DROP TABLE IF EXISTS agents;
DROP TABLE IF EXISTS ai_teams;
DROP TABLE IF EXISTS role_permissions;
DROP TABLE IF EXISTS roles;
DROP TABLE IF EXISTS admin_users;
-- +goose StatementEnd
