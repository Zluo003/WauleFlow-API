-- 268_official_skills.sql
-- 官方技能库（PostgreSQL 托管存储与客户端热更新分发，零外部 OSS 依赖）

CREATE TABLE IF NOT EXISTS official_skills (
    id BIGSERIAL PRIMARY KEY,
    slug VARCHAR(128) NOT NULL UNIQUE,
    display_name VARCHAR(255) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    category VARCHAR(64) NOT NULL DEFAULT '',
    version VARCHAR(64) NOT NULL DEFAULT '1.0.0',
    changelog TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    recommended BOOLEAN NOT NULL DEFAULT FALSE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    package_bytes BYTEA NOT NULL,
    package_size BIGINT NOT NULL,
    content_sha256 VARCHAR(64) NOT NULL,
    file_count INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_official_skills_enabled_sort
    ON official_skills (enabled, sort_order DESC, id DESC);
