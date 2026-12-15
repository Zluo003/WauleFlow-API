-- 262_backfill_team_usage_logs.sql
-- 幂等回填历史 OpenAI 网关等请求漏写 team_id / team_member_id 的团队期间消费记录（纯 UPDATE，零删除）

WITH matched_team_usage AS (
    SELECT DISTINCT ON (ul.id)
        ul.id AS usage_log_id,
        tm.team_id,
        tm.id AS team_member_id
    FROM usage_logs ul
    JOIN team_members tm
      ON tm.user_id = ul.user_id
     AND ul.created_at >= tm.joined_at
     AND (tm.left_at IS NULL OR ul.created_at <= tm.left_at)
    WHERE ul.team_id IS NULL
    ORDER BY ul.id,
             CASE WHEN tm.status = 'active' THEN 0 WHEN tm.status = 'leaving' THEN 1 ELSE 2 END,
             tm.joined_at DESC,
             tm.id DESC
)
UPDATE usage_logs ul
SET team_id = matched_team_usage.team_id,
    team_member_id = COALESCE(ul.team_member_id, matched_team_usage.team_member_id)
FROM matched_team_usage
WHERE ul.id = matched_team_usage.usage_log_id
  AND ul.team_id IS NULL;
