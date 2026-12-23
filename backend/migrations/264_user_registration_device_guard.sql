-- 设备级注册风控审计与限额记录表
-- 不使用 ON DELETE CASCADE，确保即使用户被软删或物理删除，设备 24 小时注册计数与首号赠金资格仍永久保留。
CREATE TABLE IF NOT EXISTS user_registration_devices (
    id BIGSERIAL PRIMARY KEY,
    device_id VARCHAR(128) NOT NULL,
    user_id BIGINT NOT NULL,
    email VARCHAR(255) NOT NULL DEFAULT '',
    client_version VARCHAR(64) NOT NULL DEFAULT '',
    granted_signup_bonus BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_user_registration_devices_device_created
    ON user_registration_devices (device_id, created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_user_registration_devices_user_id
    ON user_registration_devices (user_id);
