-- 为共享素材库增加显式子文件夹列表，支持空子文件夹同步与协作成员按目录移动素材（仅库主可新建子文件夹）
ALTER TABLE shared_asset_libraries
    ADD COLUMN IF NOT EXISTS folders JSONB NOT NULL DEFAULT '[]'::jsonb;
