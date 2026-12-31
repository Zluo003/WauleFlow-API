package migrations

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIPBansMigration(t *testing.T) {
	content, err := FS.ReadFile("269_ip_bans.sql")
	require.NoError(t, err)

	raw := string(content)
	normalized := strings.Join(strings.Fields(raw), " ")

	require.Contains(t, normalized, "CREATE TABLE IF NOT EXISTS ip_bans (")
	for _, col := range []string{
		"id BIGSERIAL PRIMARY KEY",
		"ip_or_cidr VARCHAR(64) NOT NULL UNIQUE",
		"reason TEXT NOT NULL DEFAULT ''",
		"source VARCHAR(32) NOT NULL DEFAULT 'manual'",
		"source_audit_log_id BIGINT NULL",
		"banned_by_user_id BIGINT NULL",
		"banned_by_email VARCHAR(255) NOT NULL DEFAULT ''",
		"expires_at TIMESTAMPTZ NULL",
		"created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()",
		"updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()",
	} {
		require.Contains(t, normalized, col)
	}
	require.Contains(t, normalized, "CREATE INDEX IF NOT EXISTS idx_ip_bans_expires_at ON ip_bans (expires_at) WHERE expires_at IS NOT NULL;")
	require.Contains(t, normalized, "CREATE INDEX IF NOT EXISTS idx_ip_bans_created_at ON ip_bans (created_at DESC, id DESC);")

	comments := regexp.MustCompile(`(?ms)/\*.*?\*/|--[^\n]*`)
	sqlNoComments := strings.ToUpper(comments.ReplaceAllString(raw, ""))
	require.NotRegexp(t, `\bDELETE\b`, sqlNoComments)
	require.NotRegexp(t, `\bTRUNCATE\b`, sqlNoComments)
	require.NotRegexp(t, `\bDROP\s+TABLE\b`, sqlNoComments)
}
