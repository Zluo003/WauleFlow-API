-- 260_media_async_billing_usage_logs.sql
-- 支持图片、视频异步任务先扣费后结算并全程落入 usage_logs：
-- 1) 移除 usage_logs.account_id 指向 accounts(id) 的强外键约束并设默认值 0
--    （异步多模态任务走 media_accounts 池或在预扣费阶段尚未绑定 accounts.id，此前写 account_id=0 会触发外键报错）；
-- 2) 扩展 usage_logs_image_billing_size_check 支持 1.5K / 8K 档位；
-- 3) 幂等确保 media_task_id 索引存在。

DO $$
DECLARE
    fk_name text;
BEGIN
    FOR fk_name IN
        SELECT c.conname
        FROM pg_constraint c
        JOIN pg_attribute a
          ON a.attrelid = c.conrelid
         AND a.attnum = ANY (c.conkey)
        WHERE c.conrelid = 'usage_logs'::regclass
          AND c.contype = 'f'
          AND a.attname = 'account_id'
    LOOP
        EXECUTE format('ALTER TABLE usage_logs DROP CONSTRAINT IF EXISTS %I', fk_name);
    END LOOP;
END $$;

ALTER TABLE usage_logs
    ALTER COLUMN account_id SET DEFAULT 0;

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
            AND image_size IN ('1K', '1.5K', '2K', '4K', '8K', 'mixed')
        )
    ) NOT VALID;

CREATE INDEX IF NOT EXISTS idx_usage_logs_media_task
    ON usage_logs (media_task_id)
    WHERE media_task_id IS NOT NULL;
