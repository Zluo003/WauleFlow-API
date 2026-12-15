-- 幂等创建 YingFlow 会员价格等级专属分组（vip / svip），与默认 yingzo 聚合池共用上游账号调度，仅用于出资方价格等级判定（零 DELETE，严格幂等）
DO $$
DECLARE
    v_vip_id  BIGINT;
    v_svip_id BIGINT;
BEGIN
    SELECT id
    INTO v_vip_id
    FROM groups
    WHERE LOWER(name) = 'vip'
      AND deleted_at IS NULL
    ORDER BY id ASC
    LIMIT 1;

    IF v_vip_id IS NULL THEN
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
            'vip',
            'YingFlow VIP 会员价格等级专属分组（共享 yingzo 模型账号池）',
            'composite',
            'active',
            'standard',
            1.0,
            true,
            true,
            true,
            true,
            true,
            true,
            NOW(),
            NOW()
        );
    ELSE
        UPDATE groups
        SET status = 'active',
            updated_at = NOW()
        WHERE id = v_vip_id
          AND status <> 'active';
    END IF;

    SELECT id
    INTO v_svip_id
    FROM groups
    WHERE LOWER(name) = 'svip'
      AND deleted_at IS NULL
    ORDER BY id ASC
    LIMIT 1;

    IF v_svip_id IS NULL THEN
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
            'svip',
            'YingFlow SVIP 尊享价格等级专属分组（共享 yingzo 模型账号池，优先级高于 VIP 与默认档）',
            'composite',
            'active',
            'standard',
            1.0,
            true,
            true,
            true,
            true,
            true,
            true,
            NOW(),
            NOW()
        );
    ELSE
        UPDATE groups
        SET status = 'active',
            updated_at = NOW()
        WHERE id = v_svip_id
          AND status <> 'active';
    END IF;
END $$;
