-- 默认创建或对齐全模态聚合分组 yingzo，并将存量活跃账号与 app_managed 托管 Key 平滑绑定至该分组（零 DELETE，严格幂等）
DO $$
DECLARE
    v_group_id BIGINT;
BEGIN
    SELECT id
    INTO v_group_id
    FROM groups
    WHERE LOWER(name) = 'yingzo'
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
            'yingzo',
            'Yingzo 统一全模态聚合分组（LLM / 图片 / 视频 / 音频）',
            'composite',
            'active',
            'standard',
            1.0,
            false,
            true,
            true,
            true,
            true,
            true,
            NOW(),
            NOW()
        )
        RETURNING id INTO v_group_id;
    ELSE
        UPDATE groups
        SET platform = 'composite',
            status = 'active',
            is_exclusive = false,
            allow_messages_dispatch = true,
            allow_image_generation = true,
            allow_batch_image_generation = true,
            allow_live = true,
            updated_at = NOW()
        WHERE id = v_group_id;
    END IF;

    -- 将所有未删除存量账号绑定至 yingzo 全模态聚合分组
    INSERT INTO account_groups (account_id, group_id, priority, created_at)
    SELECT a.id, v_group_id, 50, NOW()
    FROM accounts a
    WHERE a.deleted_at IS NULL
    ON CONFLICT (account_id, group_id) DO NOTHING;

    -- 平滑迁移存量 app_managed 托管 Key 至 yingzo 分组（仅对尚无 (user_id, v_group_id) 记录的用户选最新一条更新，绝不 DELETE）
    UPDATE api_keys AS k
    SET group_id = v_group_id,
        updated_at = NOW()
    FROM (
        SELECT DISTINCT ON (user_id) id
        FROM api_keys
        WHERE kind = 'app_managed'
          AND deleted_at IS NULL
          AND (group_id IS NULL OR group_id <> v_group_id)
          AND NOT EXISTS (
              SELECT 1
              FROM api_keys AS existing
              WHERE existing.user_id = api_keys.user_id
                AND existing.kind = 'app_managed'
                AND existing.group_id = v_group_id
                AND existing.deleted_at IS NULL
          )
        ORDER BY user_id, updated_at DESC, id DESC
    ) AS target
    WHERE k.id = target.id;

    -- 若存在 scheduler_outbox 表，写入一条去重的 full_rebuild 事件以触发调度快照重建
    IF to_regclass('public.scheduler_outbox') IS NOT NULL THEN
        INSERT INTO scheduler_outbox (event_type, group_id, payload, dedup_key)
        VALUES (
            'full_rebuild',
            v_group_id,
            '{"source":"migration_258_default_yingzo_composite_group"}'::jsonb,
            'migration:258:default_yingzo_full_rebuild'
        )
        ON CONFLICT (dedup_key) WHERE dedup_key IS NOT NULL DO NOTHING;
    END IF;
END $$;
