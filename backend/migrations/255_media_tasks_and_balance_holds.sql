-- 多模态异步任务底座、通用三段式预冻结台账与客户端 OSS 直传会话表

CREATE TABLE IF NOT EXISTS balance_holds (
    id BIGSERIAL PRIMARY KEY,
    hold_id VARCHAR(64) NOT NULL UNIQUE,
    user_id BIGINT NOT NULL REFERENCES users(id),
    ledger_scope VARCHAR(16) NOT NULL DEFAULT 'personal',
    team_id BIGINT NULL REFERENCES teams(id),
    team_member_id BIGINT NULL REFERENCES team_members(id),
    owner_user_id BIGINT NULL REFERENCES users(id),
    biz_type VARCHAR(32) NOT NULL,
    biz_id VARCHAR(64) NOT NULL DEFAULT '',
    idempotency_key VARCHAR(128) NOT NULL,
    hold_amount NUMERIC(20,8) NOT NULL,
    settled_amount NUMERIC(20,8) NOT NULL DEFAULT 0,
    status VARCHAR(16) NOT NULL DEFAULT 'active',
    expires_at TIMESTAMPTZ NOT NULL,
    settled_at TIMESTAMPTZ NULL,
    released_at TIMESTAMPTZ NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT balance_holds_scope_check CHECK (ledger_scope IN ('personal', 'team_member')),
    CONSTRAINT balance_holds_status_check CHECK (status IN ('active', 'settled', 'released', 'expired')),
    CONSTRAINT balance_holds_hold_amount_non_negative CHECK (hold_amount >= 0),
    CONSTRAINT balance_holds_settled_amount_non_negative CHECK (settled_amount >= 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_balance_holds_user_idem
    ON balance_holds (user_id, idempotency_key);

CREATE INDEX IF NOT EXISTS idx_balance_holds_status_expires
    ON balance_holds (status, expires_at);

CREATE INDEX IF NOT EXISTS idx_balance_holds_team_member_active
    ON balance_holds (team_member_id)
    WHERE status = 'active' AND team_member_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS media_tasks (
    id BIGSERIAL PRIMARY KEY,
    task_id VARCHAR(64) NOT NULL UNIQUE,
    client_task_id VARCHAR(128) NOT NULL DEFAULT '',
    idempotency_key VARCHAR(128) NOT NULL,
    user_id BIGINT NOT NULL REFERENCES users(id),
    api_key_id BIGINT NULL,
    ledger_scope VARCHAR(16) NOT NULL DEFAULT 'personal',
    team_id BIGINT NULL REFERENCES teams(id),
    team_member_id BIGINT NULL REFERENCES team_members(id),
    modality VARCHAR(24) NOT NULL,
    action VARCHAR(32) NOT NULL DEFAULT 'generate',
    model VARCHAR(128) NOT NULL,
    provider_name VARCHAR(64) NOT NULL DEFAULT '',
    upstream_task_id VARCHAR(128) NOT NULL DEFAULT '',
    status VARCHAR(24) NOT NULL DEFAULT 'queued',
    progress INT NOT NULL DEFAULT 0,
    input_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    params_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    outputs_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    hold_id VARCHAR(64) NOT NULL DEFAULT '',
    estimated_cost NUMERIC(20,8) NOT NULL DEFAULT 0,
    hold_amount NUMERIC(20,8) NOT NULL DEFAULT 0,
    actual_cost NUMERIC(20,8) NOT NULL DEFAULT 0,
    error_code VARCHAR(64) NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    retry_count INT NOT NULL DEFAULT 0,
    next_poll_at TIMESTAMPTZ NULL,
    started_at TIMESTAMPTZ NULL,
    completed_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT media_tasks_modality_check CHECK (modality IN ('image', 'video', 'audio')),
    CONSTRAINT media_tasks_status_check CHECK (status IN ('queued', 'submitted', 'running', 'persisting', 'succeeded', 'failed', 'cancelled', 'expired'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_media_tasks_user_idem
    ON media_tasks (user_id, idempotency_key);

CREATE INDEX IF NOT EXISTS idx_media_tasks_user_client_task
    ON media_tasks (user_id, client_task_id)
    WHERE client_task_id <> '';

CREATE INDEX IF NOT EXISTS idx_media_tasks_status_poll
    ON media_tasks (status, next_poll_at);

CREATE INDEX IF NOT EXISTS idx_media_tasks_user_created
    ON media_tasks (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS media_task_events (
    id BIGSERIAL PRIMARY KEY,
    task_id VARCHAR(64) NOT NULL,
    event_type VARCHAR(32) NOT NULL,
    from_status VARCHAR(24) NOT NULL DEFAULT '',
    to_status VARCHAR(24) NOT NULL DEFAULT '',
    message TEXT NOT NULL DEFAULT '',
    payload_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_media_task_events_task_created
    ON media_task_events (task_id, created_at ASC);

CREATE TABLE IF NOT EXISTS storage_upload_sessions (
    id BIGSERIAL PRIMARY KEY,
    session_id VARCHAR(64) NOT NULL UNIQUE,
    user_id BIGINT NOT NULL REFERENCES users(id),
    purpose VARCHAR(24) NOT NULL,
    object_key VARCHAR(512) NOT NULL,
    filename VARCHAR(255) NOT NULL DEFAULT '',
    mime_type VARCHAR(128) NOT NULL DEFAULT 'application/octet-stream',
    size_bytes BIGINT NOT NULL,
    sha256 VARCHAR(64) NOT NULL,
    head_tail_hash VARCHAR(64) NOT NULL,
    upload_mode VARCHAR(16) NOT NULL DEFAULT 'single',
    oss_upload_id VARCHAR(256) NOT NULL DEFAULT '',
    etag VARCHAR(128) NOT NULL DEFAULT '',
    accelerated BOOLEAN NOT NULL DEFAULT FALSE,
    instant_hit BOOLEAN NOT NULL DEFAULT FALSE,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    expires_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT storage_upload_sessions_purpose_check CHECK (purpose IN ('input', 'relay', 'thumb')),
    CONSTRAINT storage_upload_sessions_status_check CHECK (status IN ('pending', 'ready', 'expired'))
);

CREATE INDEX IF NOT EXISTS idx_storage_uploads_dedup
    ON storage_upload_sessions (purpose, sha256, head_tail_hash, size_bytes)
    WHERE status = 'ready';

CREATE INDEX IF NOT EXISTS idx_storage_uploads_user_key
    ON storage_upload_sessions (user_id, object_key);

-- usage_logs 扩展多模态任务与计费元数据列
ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS media_task_id VARCHAR(64) NULL,
    ADD COLUMN IF NOT EXISTS media_modality VARCHAR(24) NULL,
    ADD COLUMN IF NOT EXISTS billing_metadata JSONB NULL;

CREATE INDEX IF NOT EXISTS idx_usage_logs_media_task
    ON usage_logs (media_task_id)
    WHERE media_task_id IS NOT NULL;
