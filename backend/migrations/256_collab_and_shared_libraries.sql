-- 跨网协作设备存在、收件箱与本机优先共享素材库控制面表结构

CREATE TABLE IF NOT EXISTS user_devices (
    id BIGSERIAL PRIMARY KEY,
    device_id VARCHAR(128) NOT NULL UNIQUE,
    user_id BIGINT NOT NULL REFERENCES users(id),
    device_name VARCHAR(128) NOT NULL DEFAULT '',
    platform VARCHAR(32) NOT NULL DEFAULT '',
    public_key TEXT NOT NULL DEFAULT '',
    lan_addrs JSONB NOT NULL DEFAULT '[]'::jsonb,
    peer_port INT NOT NULL DEFAULT 43125,
    online BOOLEAN NOT NULL DEFAULT FALSE,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_user_devices_user_online
    ON user_devices (user_id, online);

CREATE TABLE IF NOT EXISTS collab_inbox_items (
    id BIGSERIAL PRIMARY KEY,
    item_id VARCHAR(64) NOT NULL UNIQUE,
    sender_user_id BIGINT NOT NULL REFERENCES users(id),
    sender_device_id VARCHAR(128) NOT NULL DEFAULT '',
    target_user_id BIGINT NOT NULL REFERENCES users(id),
    target_device_id VARCHAR(128) NOT NULL DEFAULT '',
    filename VARCHAR(255) NOT NULL,
    mime_type VARCHAR(128) NOT NULL DEFAULT 'application/octet-stream',
    size_bytes BIGINT NOT NULL DEFAULT 0,
    sha256 VARCHAR(64) NOT NULL DEFAULT '',
    object_key VARCHAR(512) NOT NULL,
    thumb_object_key VARCHAR(512) NOT NULL DEFAULT '',
    note VARCHAR(500) NOT NULL DEFAULT '',
    metadata_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    acked_at TIMESTAMPTZ NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT collab_inbox_items_status_check CHECK (status IN ('pending', 'acked', 'expired'))
);

CREATE INDEX IF NOT EXISTS idx_collab_inbox_target_created
    ON collab_inbox_items (target_user_id, status, created_at DESC);

CREATE TABLE IF NOT EXISTS shared_asset_libraries (
    id BIGSERIAL PRIMARY KEY,
    owner_user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR(128) NOT NULL,
    description VARCHAR(500) NOT NULL DEFAULT '',
    latest_revision BIGINT NOT NULL DEFAULT 0,
    grant_version BIGINT NOT NULL DEFAULT 1,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT shared_asset_libraries_status_check CHECK (status IN ('active', 'archived'))
);

CREATE INDEX IF NOT EXISTS idx_shared_libraries_owner
    ON shared_asset_libraries (owner_user_id);

CREATE TABLE IF NOT EXISTS shared_asset_library_grants (
    id BIGSERIAL PRIMARY KEY,
    library_id BIGINT NOT NULL REFERENCES shared_asset_libraries(id),
    grantee_type VARCHAR(16) NOT NULL DEFAULT 'user',
    grantee_user_id BIGINT NULL REFERENCES users(id),
    grantee_team_id BIGINT NULL REFERENCES teams(id),
    role VARCHAR(16) NOT NULL DEFAULT 'viewer',
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    granted_by_user_id BIGINT NOT NULL REFERENCES users(id),
    responded_at TIMESTAMPTZ NULL,
    revoked_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT shared_grants_type_check CHECK (grantee_type IN ('user', 'team')),
    CONSTRAINT shared_grants_role_check CHECK (role IN ('viewer', 'editor')),
    CONSTRAINT shared_grants_status_check CHECK (status IN ('pending', 'accepted', 'rejected', 'revoked'))
);

CREATE INDEX IF NOT EXISTS idx_shared_grants_library_status
    ON shared_asset_library_grants (library_id, status);

CREATE INDEX IF NOT EXISTS idx_shared_grants_user_status
    ON shared_asset_library_grants (grantee_user_id, status)
    WHERE grantee_user_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_shared_grants_team_status
    ON shared_asset_library_grants (grantee_team_id, status)
    WHERE grantee_team_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS shared_asset_items (
    id BIGSERIAL PRIMARY KEY,
    library_id BIGINT NOT NULL REFERENCES shared_asset_libraries(id),
    rel_path VARCHAR(512) NOT NULL,
    filename VARCHAR(255) NOT NULL,
    mime_type VARCHAR(128) NOT NULL DEFAULT 'application/octet-stream',
    size_bytes BIGINT NOT NULL DEFAULT 0,
    sha256 VARCHAR(64) NOT NULL,
    head_tail_hash VARCHAR(64) NOT NULL DEFAULT '',
    thumb_object_key VARCHAR(512) NOT NULL DEFAULT '',
    relay_object_key VARCHAR(512) NOT NULL DEFAULT '',
    relay_expires_at TIMESTAMPTZ NULL,
    source_device_id VARCHAR(128) NOT NULL DEFAULT '',
    metadata_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    deleted BOOLEAN NOT NULL DEFAULT FALSE,
    revision BIGINT NOT NULL DEFAULT 1,
    created_by_user_id BIGINT NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_shared_items_lib_rev
    ON shared_asset_items (library_id, revision ASC);

CREATE INDEX IF NOT EXISTS idx_shared_items_lib_sha
    ON shared_asset_items (library_id, sha256);

CREATE TABLE IF NOT EXISTS shared_asset_library_changes (
    id BIGSERIAL PRIMARY KEY,
    library_id BIGINT NOT NULL REFERENCES shared_asset_libraries(id),
    revision BIGINT NOT NULL,
    item_id BIGINT NOT NULL,
    action VARCHAR(16) NOT NULL,
    snapshot_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT shared_changes_action_check CHECK (action IN ('upsert', 'delete'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_shared_changes_lib_rev
    ON shared_asset_library_changes (library_id, revision);
