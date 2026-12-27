package migrations

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUsageLogsAllow3KImageSizeMigration(t *testing.T) {
	content, err := FS.ReadFile("267_usage_logs_allow_3k_image_size.sql")
	require.NoError(t, err)

	raw := string(content)
	normalized := strings.Join(strings.Fields(raw), " ")

	// 1. 必须幂等重建 usage_logs_image_billing_size_check，并包含 '3K' 与 260 原有全部条件
	require.Contains(t, normalized, "ALTER TABLE usage_logs DROP CONSTRAINT IF EXISTS usage_logs_image_billing_size_check;")
	require.Contains(t, normalized, "ALTER TABLE usage_logs ADD CONSTRAINT usage_logs_image_billing_size_check CHECK (")
	require.Contains(t, normalized, "image_count <= 0")
	require.Contains(t, normalized, "billing_mode = 'video'")
	require.Contains(t, normalized, "COALESCE(video_count, 0) > 0")
	require.Contains(t, normalized, "image_size IN ('1K', '1.5K', '2K', '3K', '4K', '8K', 'mixed')")
	require.Contains(t, normalized, ") NOT VALID;")

	// 2. 必须包含对漏记异步图片任务的幂等安全回填（纯 INSERT + NOT EXISTS + ON CONFLICT DO NOTHING）
	require.Contains(t, normalized, "INSERT INTO usage_logs (")
	require.Contains(t, normalized, "FROM media_tasks mt")
	require.Contains(t, normalized, "WHERE mt.modality = 'image'")
	require.Contains(t, normalized, "AND NOT EXISTS ( SELECT 1 FROM usage_logs ul WHERE ul.media_task_id = mt.task_id )")
	require.Contains(t, normalized, "ak.kind IN ('app_managed', 'yingzo_app')")
	require.Contains(t, normalized, "ON CONFLICT (request_id, api_key_id) DO NOTHING;")
	require.Contains(t, normalized, "~ '^[0-9]{1,18}$'")
	require.Contains(t, normalized, "~ '^[0-9]{1,4}$'")
	require.Contains(t, normalized, "~ '^[0-9]{1,5}[X×*][0-9]{1,5}$'")
	require.Contains(t, normalized, "'muse-image-2.0'")

	// 3. 严禁包含任何 DELETE / TRUNCATE / DROP TABLE 破坏性语句
	comments := regexp.MustCompile(`(?ms)/\*.*?\*/|--[^\n]*`)
	sqlNoComments := strings.ToUpper(comments.ReplaceAllString(raw, ""))
	require.NotRegexp(t, `\bDELETE\b`, sqlNoComments)
	require.NotRegexp(t, `\bTRUNCATE\b`, sqlNoComments)
	require.NotRegexp(t, `\bDROP\s+TABLE\b`, sqlNoComments)

	// 4. 校验回填 SQL 中提取的约束白名单精确覆盖全部规范化图片尺寸枚举（防止未来代码与迁移漂移）
	re := regexp.MustCompile(`image_size IN \(([^)]+)\)`)
	matches := re.FindStringSubmatch(normalized)
	require.Len(t, matches, 2)
	allowedSet := make(map[string]struct{})
	for _, token := range strings.Split(matches[1], ",") {
		val := strings.Trim(strings.TrimSpace(token), "'")
		allowedSet[val] = struct{}{}
	}
	for _, expected := range []string{"1K", "1.5K", "2K", "3K", "4K", "8K", "mixed"} {
		_, ok := allowedSet[expected]
		require.True(t, ok, "usage_logs_image_billing_size_check must allow %q", expected)
	}
}
