package migrations

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOfficialSkillsMigration(t *testing.T) {
	content, err := FS.ReadFile("268_official_skills.sql")
	require.NoError(t, err)

	raw := string(content)
	normalized := strings.Join(strings.Fields(raw), " ")

	require.Contains(t, normalized, "CREATE TABLE IF NOT EXISTS official_skills (")
	for _, col := range []string{
		"id BIGSERIAL PRIMARY KEY",
		"slug VARCHAR(128) NOT NULL UNIQUE",
		"display_name VARCHAR(255) NOT NULL",
		"description TEXT NOT NULL DEFAULT ''",
		"category VARCHAR(64) NOT NULL DEFAULT ''",
		"version VARCHAR(64) NOT NULL DEFAULT '1.0.0'",
		"changelog TEXT NOT NULL DEFAULT ''",
		"enabled BOOLEAN NOT NULL DEFAULT TRUE",
		"recommended BOOLEAN NOT NULL DEFAULT FALSE",
		"sort_order INTEGER NOT NULL DEFAULT 0",
		"package_bytes BYTEA NOT NULL",
		"package_size BIGINT NOT NULL",
		"content_sha256 VARCHAR(64) NOT NULL",
		"file_count INTEGER NOT NULL DEFAULT 1",
		"created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()",
		"updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()",
	} {
		require.Contains(t, normalized, col)
	}
	require.Contains(t, normalized, "CREATE INDEX IF NOT EXISTS idx_official_skills_enabled_sort ON official_skills (enabled, sort_order DESC, id DESC);")

	// 严禁任何破坏性删除语句
	comments := regexp.MustCompile(`(?ms)/\*.*?\*/|--[^\n]*`)
	sqlNoComments := strings.ToUpper(comments.ReplaceAllString(raw, ""))
	require.NotRegexp(t, `\bDELETE\b`, sqlNoComments)
	require.NotRegexp(t, `\bTRUNCATE\b`, sqlNoComments)
	require.NotRegexp(t, `\bDROP\s+TABLE\b`, sqlNoComments)
}
