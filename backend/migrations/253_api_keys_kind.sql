-- 为 api_keys 增加 kind 字段以区分用户自建 Key 与 App 托管隐藏 Key（方案 C）
ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS kind VARCHAR(20) NOT NULL DEFAULT 'user';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'api_keys_kind_check'
          AND conrelid = 'api_keys'::regclass
    ) THEN
        ALTER TABLE api_keys
            ADD CONSTRAINT api_keys_kind_check
            CHECK (kind IN ('user', 'app_managed'));
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_api_keys_kind
    ON api_keys (kind);

-- 同一用户在同一分组下仅允许存在一个未软删除的 app_managed 托管 Key
CREATE UNIQUE INDEX IF NOT EXISTS uq_api_keys_app_managed_user_group
    ON api_keys (user_id, group_id)
    WHERE kind = 'app_managed' AND group_id IS NOT NULL AND deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_api_keys_app_managed_user_ungrouped
    ON api_keys (user_id)
    WHERE kind = 'app_managed' AND group_id IS NULL AND deleted_at IS NULL;

COMMENT ON COLUMN api_keys.kind IS 'API Key 来源类型：user（用户自建）/ app_managed（App 登录会话透明托管，禁止传统 sk- 直调）';
