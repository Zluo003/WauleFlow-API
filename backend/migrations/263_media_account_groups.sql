-- 媒体账号池多对多分组关联表与媒体任务分组追踪（支持独立 midjourney 分组及自定义分组隔离调度与分组定价）

CREATE TABLE IF NOT EXISTS media_account_groups (
    media_account_id BIGINT NOT NULL REFERENCES media_accounts(id) ON DELETE CASCADE,
    group_id         BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (media_account_id, group_id)
);

CREATE INDEX IF NOT EXISTS idx_media_account_groups_group_id
    ON media_account_groups (group_id);

ALTER TABLE media_tasks
    ADD COLUMN IF NOT EXISTS group_id BIGINT NULL REFERENCES groups(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_media_tasks_group_id
    ON media_tasks (group_id)
    WHERE group_id IS NOT NULL;
