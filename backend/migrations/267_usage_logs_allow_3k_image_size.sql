-- 267_usage_logs_allow_3k_image_size.sql
-- 修复 Seedream 5.5 3K 分辨率写入 usage_logs 触发 CHECK 约束失败导致管理后台与客户端看不到生成与扣费记录的问题：
-- 1) 幂等重建 usage_logs_image_billing_size_check，将 '3K' 纳入合法 image_size 白名单（完全保留 260 其余条件）；
-- 2) 幂等安全回填 media_tasks 中漏记入 usage_logs 的异步图片任务记录（纯 INSERT ... ON CONFLICT DO NOTHING，零 DELETE）。

ALTER TABLE usage_logs
    DROP CONSTRAINT IF EXISTS usage_logs_image_billing_size_check;

ALTER TABLE usage_logs
    ADD CONSTRAINT usage_logs_image_billing_size_check
    CHECK (
        image_count <= 0
        OR billing_mode = 'video'
        OR COALESCE(video_count, 0) > 0
        OR (
            image_size IS NOT NULL
            AND image_size IN ('1K', '1.5K', '2K', '3K', '4K', '8K', 'mixed')
        )
    ) NOT VALID;

WITH missing_image_tasks AS (
    SELECT
        mt.*,
        COALESCE(
            (SELECT ak.id FROM api_keys ak WHERE ak.id = mt.api_key_id),
            (
                SELECT ak.id
                FROM api_keys ak
                WHERE ak.user_id = mt.user_id
                  AND ak.deleted_at IS NULL
                ORDER BY CASE WHEN ak.kind IN ('app_managed', 'yingzo_app') THEN 0 ELSE 1 END, ak.id ASC
                LIMIT 1
            )
        ) AS resolved_api_key_id,
        UPPER(BTRIM(COALESCE(
            NULLIF(BTRIM(mt.params_json->>'resolution'), ''),
            NULLIF(BTRIM(mt.params_json->>'size'), ''),
            '1K'
        ))) AS raw_image_size,
        CASE
            WHEN mt.status = 'succeeded'
                THEN ROUND(CASE WHEN mt.actual_cost > 0 THEN mt.actual_cost ELSE mt.estimated_cost END::numeric, 6)
            WHEN mt.status IN ('failed', 'cancelled', 'expired')
                THEN 0::numeric
            ELSE ROUND(GREATEST(mt.hold_amount, mt.estimated_cost)::numeric, 6)
        END AS resolved_actual_cost,
        CASE
            WHEN jsonb_typeof(mt.outputs_json) = 'array' THEN jsonb_array_length(mt.outputs_json)
            ELSE 0
        END AS resolved_output_count
    FROM media_tasks mt
    WHERE mt.modality = 'image'
      AND NOT EXISTS (
          SELECT 1
          FROM usage_logs ul
          WHERE ul.media_task_id = mt.task_id
      )
),
normalized_image_tasks AS (
    SELECT
        src.*,
        COALESCE(
            src.group_id,
            (SELECT ak.group_id FROM api_keys ak WHERE ak.id = src.resolved_api_key_id)
        ) AS resolved_group_id,
        CASE
            WHEN COALESCE(src.billing_meta->>'account_id', '') ~ '^[0-9]{1,18}$'
                THEN (src.billing_meta->>'account_id')::bigint
            ELSE 0::bigint
        END AS resolved_account_id,
        CASE
            WHEN LOWER(BTRIM(src.model)) IN ('midjourney-v9', 'mj-v9', 'midjourney_v9') THEN 'per_request'
            ELSE 'image'
        END AS resolved_billing_mode,
        CASE
            WHEN LOWER(BTRIM(src.model)) IN ('midjourney-v9', 'mj-v9', 'midjourney_v9') THEN 1
            WHEN src.resolved_output_count > 0 THEN src.resolved_output_count
            WHEN COALESCE(src.params_json->>'n', '') ~ '^[0-9]{1,4}$' THEN GREATEST(1, (src.params_json->>'n')::int)
            ELSE 1
        END AS resolved_image_count,
        CASE
            WHEN LOWER(BTRIM(src.model)) IN ('midjourney-v9', 'mj-v9', 'midjourney_v9') THEN
                CASE WHEN LOWER(BTRIM(src.action)) = 'upscale' THEN '4K' ELSE '1K' END
            WHEN LOWER(BTRIM(src.model)) IN ('muse-image-2.0', 'muse-image-2', 'muse-image-2-0', 'muse_image_2_0') THEN '2K'
            WHEN src.raw_image_size IN ('1K', '1.5K', '2K', '3K', '4K', '8K') THEN src.raw_image_size
            WHEN src.raw_image_size = 'HIGH' THEN '3K'
            WHEN src.raw_image_size ~ '^[0-9]{1,5}[X×*][0-9]{1,5}$' THEN
                CASE
                    WHEN (split_part(regexp_replace(src.raw_image_size, '[X×*]', 'x', 'g'), 'x', 1)::bigint
                        * split_part(regexp_replace(src.raw_image_size, '[X×*]', 'x', 'g'), 'x', 2)::bigint) > 6000000 THEN '3K'
                    WHEN (split_part(regexp_replace(src.raw_image_size, '[X×*]', 'x', 'g'), 'x', 1)::bigint
                        * split_part(regexp_replace(src.raw_image_size, '[X×*]', 'x', 'g'), 'x', 2)::bigint) > 2610000 THEN '2K'
                    ELSE '1K'
                END
            ELSE '1K'
        END AS resolved_image_size,
        CASE
            WHEN src.completed_at IS NOT NULL THEN
                LEAST(2147483647, GREATEST(0, FLOOR(EXTRACT(EPOCH FROM (src.completed_at - src.created_at)) * 1000)))::int
            ELSE NULL
        END AS resolved_duration_ms
    FROM missing_image_tasks src
    WHERE src.resolved_api_key_id IS NOT NULL
)
INSERT INTO usage_logs (
    user_id, api_key_id, account_id, request_id, model, requested_model, upstream_model,
    billing_mode, group_id, team_id, team_member_id,
    media_task_id, media_modality, billing_metadata,
    image_count, image_size, video_count, video_resolution, video_duration_seconds,
    duration_ms, inbound_endpoint,
    total_cost, actual_cost, rate_multiplier, created_at
)
SELECT
    t.user_id,
    t.resolved_api_key_id,
    t.resolved_account_id,
    t.task_id,
    LEFT(t.model, 100),
    LEFT(t.model, 100),
    NULLIF(LEFT(BTRIM(t.upstream_model), 100), ''),
    t.resolved_billing_mode,
    t.resolved_group_id,
    t.team_id,
    t.team_member_id,
    t.task_id,
    t.modality,
    jsonb_strip_nulls(jsonb_build_object(
        'billing_stage', CASE
            WHEN t.status = 'succeeded' THEN 'settled'
            WHEN t.status IN ('failed', 'cancelled', 'expired') THEN 'refunded'
            ELSE 'precharged'
        END,
        'task_status', t.status,
        'modality', t.modality,
        'action', t.action,
        'currency', COALESCE(NULLIF(BTRIM(t.billing_meta->>'currency'), ''), 'CNY'),
        'estimated_cost', ROUND(t.estimated_cost::numeric, 6),
        'precharged_cost', ROUND(t.hold_amount::numeric, 6),
        'refunded_cost', CASE
            WHEN t.status IN ('failed', 'cancelled', 'expired') THEN ROUND(t.hold_amount::numeric, 6)
            WHEN t.status = 'succeeded' AND t.hold_amount > t.resolved_actual_cost
                THEN ROUND((t.hold_amount - t.resolved_actual_cost)::numeric, 6)
            ELSE 0::numeric
        END,
        'supplement_cost', CASE
            WHEN t.status = 'succeeded' AND t.hold_amount > 0 AND t.resolved_actual_cost > t.hold_amount
                THEN ROUND((t.resolved_actual_cost - t.hold_amount)::numeric, 6)
            ELSE 0::numeric
        END,
        'output_count', t.resolved_output_count,
        'client_task_id', NULLIF(t.client_task_id, ''),
        'pricing_rule', NULLIF(BTRIM(t.billing_meta->>'pricing_rule'), ''),
        'effective_tier', NULLIF(BTRIM(t.billing_meta->>'effective_tier'), ''),
        'provider', NULLIF(t.provider_name, ''),
        'media_account_id', t.media_account_id,
        'adapter_type', NULLIF(t.adapter_type, ''),
        'upstream_model', NULLIF(t.upstream_model, ''),
        'usage', t.billing_meta->'usage',
        'error_code', NULLIF(t.error_code, ''),
        'error_message', NULLIF(t.error_message, ''),
        'completed_at', CASE
            WHEN t.completed_at IS NOT NULL THEN to_char(t.completed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
            ELSE NULL
        END
    )) || jsonb_build_object(
        'settled_cost', CASE
            WHEN t.status = 'succeeded' THEN to_jsonb(t.resolved_actual_cost)
            WHEN t.status IN ('failed', 'cancelled', 'expired') THEN to_jsonb(0)
            ELSE 'null'::jsonb
        END
    ),
    t.resolved_image_count,
    t.resolved_image_size,
    0,
    NULL,
    NULL,
    t.resolved_duration_ms,
    '/v1/media/tasks',
    ROUND(t.estimated_cost::numeric, 6),
    t.resolved_actual_cost,
    1,
    t.created_at
FROM normalized_image_tasks t
ON CONFLICT (request_id, api_key_id) DO NOTHING;
