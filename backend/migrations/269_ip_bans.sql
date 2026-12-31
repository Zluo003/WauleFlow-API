-- 269_ip_bans.sql
-- HTTP/HTTPS (80/443) 入口级 IP / CIDR 封禁列表

CREATE TABLE IF NOT EXISTS ip_bans (
    id BIGSERIAL PRIMARY KEY,
    ip_or_cidr VARCHAR(64) NOT NULL UNIQUE,
    reason TEXT NOT NULL DEFAULT '',
    source VARCHAR(32) NOT NULL DEFAULT 'manual',
    source_audit_log_id BIGINT NULL,
    banned_by_user_id BIGINT NULL,
    banned_by_email VARCHAR(255) NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_ip_bans_expires_at
    ON ip_bans (expires_at)
    WHERE expires_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_ip_bans_created_at
    ON ip_bans (created_at DESC, id DESC);
