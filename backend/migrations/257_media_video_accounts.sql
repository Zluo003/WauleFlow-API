-- 多供应商视频账号池与统一视频任务扩展字段（Wave 4）

CREATE TABLE IF NOT EXISTS media_accounts (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    modality VARCHAR(24) NOT NULL DEFAULT 'video',
    adapter_type VARCHAR(64) NOT NULL,
    base_url VARCHAR(512) NOT NULL DEFAULT '',
    api_key_encrypted TEXT NOT NULL DEFAULT '',
    api_key_masked VARCHAR(64) NOT NULL DEFAULT '',
    supported_models JSONB NOT NULL DEFAULT '[]'::jsonb,
    concurrency_limit INT NOT NULL DEFAULT 5,
    priority INT NOT NULL DEFAULT 50,
    weight INT NOT NULL DEFAULT 100,
    rate_multiplier NUMERIC(10,4) NOT NULL DEFAULT 1.0,
    pricing_override JSONB NOT NULL DEFAULT '{}'::jsonb,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    schedulable BOOLEAN NOT NULL DEFAULT TRUE,
    temp_unschedulable_until TIMESTAMPTZ NULL,
    temp_unschedulable_reason TEXT NOT NULL DEFAULT '',
    last_used_at TIMESTAMPTZ NULL,
    last_error TEXT NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    extra JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT media_accounts_modality_check CHECK (modality IN ('image', 'video', 'audio')),
    CONSTRAINT media_accounts_status_check CHECK (status IN ('active', 'disabled', 'error')),
    CONSTRAINT media_accounts_concurrency_check CHECK (concurrency_limit >= 1),
    CONSTRAINT media_accounts_weight_check CHECK (weight >= 1),
    CONSTRAINT media_accounts_rate_multiplier_check CHECK (rate_multiplier > 0)
);

CREATE INDEX IF NOT EXISTS idx_media_accounts_modality_status
    ON media_accounts (modality, status, schedulable);

CREATE INDEX IF NOT EXISTS idx_media_accounts_adapter_type
    ON media_accounts (adapter_type);

CREATE INDEX IF NOT EXISTS idx_media_accounts_priority
    ON media_accounts (modality, priority ASC, id ASC);

ALTER TABLE media_tasks
    ADD COLUMN IF NOT EXISTS media_account_id BIGINT NULL REFERENCES media_accounts(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS adapter_type VARCHAR(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS upstream_model VARCHAR(128) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS billing_meta JSONB NOT NULL DEFAULT '{}'::jsonb;

CREATE INDEX IF NOT EXISTS idx_media_tasks_account_active
    ON media_tasks (media_account_id, status)
    WHERE media_account_id IS NOT NULL;
