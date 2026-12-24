-- 幂等创建客户端外部 LLM 默认分组（openai / gemini / claude，初始默认停用）并扩展 api_keys.kind 支持 client_managed（零 DELETE，严格幂等）
DO $$
DECLARE
    v_group_id BIGINT;
BEGIN
    -- 1. openai 默认分组
    SELECT id
    INTO v_group_id
    FROM groups
    WHERE LOWER(name) = 'openai'
      AND platform = 'openai'
      AND deleted_at IS NULL
    ORDER BY id ASC
    LIMIT 1;

    IF v_group_id IS NULL THEN
        INSERT INTO groups (
            name,
            description,
            platform,
            status,
            subscription_type,
            rate_multiplier,
            is_exclusive,
            allow_messages_dispatch,
            allow_image_generation,
            allow_batch_image_generation,
            allow_live,
            mcp_xml_inject,
            created_at,
            updated_at
        )
        VALUES (
            'openai',
            'WauleFlow 客户端外部 Agent OpenAI API 默认分组（复用 WauleFlow 价格配置与等级折扣）',
            'openai',
            'disabled',
            'standard',
            1.0,
            false,
            true,
            false,
            false,
            false,
            false,
            NOW(),
            NOW()
        );
    END IF;

    -- 2. gemini 默认分组
    v_group_id := NULL;
    SELECT id
    INTO v_group_id
    FROM groups
    WHERE LOWER(name) = 'gemini'
      AND platform = 'gemini'
      AND deleted_at IS NULL
    ORDER BY id ASC
    LIMIT 1;

    IF v_group_id IS NULL THEN
        INSERT INTO groups (
            name,
            description,
            platform,
            status,
            subscription_type,
            rate_multiplier,
            is_exclusive,
            allow_messages_dispatch,
            allow_image_generation,
            allow_batch_image_generation,
            allow_live,
            mcp_xml_inject,
            created_at,
            updated_at
        )
        VALUES (
            'gemini',
            'WauleFlow 客户端外部 Agent Gemini API 默认分组（复用 WauleFlow 价格配置与等级折扣）',
            'gemini',
            'disabled',
            'standard',
            1.0,
            false,
            true,
            false,
            false,
            false,
            false,
            NOW(),
            NOW()
        );
    END IF;

    -- 3. claude 默认分组（anthropic 平台）
    v_group_id := NULL;
    SELECT id
    INTO v_group_id
    FROM groups
    WHERE LOWER(name) = 'claude'
      AND platform = 'anthropic'
      AND deleted_at IS NULL
    ORDER BY id ASC
    LIMIT 1;

    IF v_group_id IS NULL THEN
        INSERT INTO groups (
            name,
            description,
            platform,
            status,
            subscription_type,
            rate_multiplier,
            is_exclusive,
            allow_messages_dispatch,
            allow_image_generation,
            allow_batch_image_generation,
            allow_live,
            mcp_xml_inject,
            created_at,
            updated_at
        )
        VALUES (
            'claude',
            'WauleFlow 客户端外部 Agent Claude API 默认分组（复用 WauleFlow 价格配置与等级折扣）',
            'anthropic',
            'disabled',
            'standard',
            1.0,
            false,
            true,
            false,
            false,
            false,
            false,
            NOW(),
            NOW()
        );
    END IF;

    -- 4. 扩展 api_keys.kind 约束以支持 client_managed（客户端自动签发的外部 LLM API Key）
    IF EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'api_keys_kind_check'
    ) THEN
        ALTER TABLE api_keys DROP CONSTRAINT api_keys_kind_check;
    END IF;

    ALTER TABLE api_keys
        ADD CONSTRAINT api_keys_kind_check
        CHECK (kind IN ('user', 'app_managed', 'client_managed'));
END $$;

-- 同一用户在同一默认 LLM 分组下仅允许存在一个未软删除的 client_managed Key
CREATE UNIQUE INDEX IF NOT EXISTS uq_api_keys_client_managed_user_group
    ON api_keys (user_id, group_id)
    WHERE kind = 'client_managed' AND group_id IS NOT NULL AND deleted_at IS NULL;

COMMENT ON COLUMN api_keys.kind IS 'API Key 来源类型：user（用户自建）/ app_managed（App 登录会话透明托管，禁止传统 sk- 直调）/ client_managed（客户端外部 LLM 默认分组自动托管，允许外部 sk- 直调）';
