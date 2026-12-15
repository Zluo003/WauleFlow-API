-- 平滑升级存量 media_storage_config 的历史默认单文件大小上限（500MB / 1GB）为 0（不限制单文件大小），严格幂等、零删除
UPDATE settings
SET value = jsonb_set(value::jsonb, '{max_upload_bytes}', '0'::jsonb, true)::text,
    updated_at = NOW()
WHERE key = 'media_storage_config'
  AND value IS NOT NULL
  AND btrim(value) <> ''
  AND left(btrim(value), 1) = '{'
  AND (value::jsonb ->> 'max_upload_bytes') IN ('524288000', '1073741824');
