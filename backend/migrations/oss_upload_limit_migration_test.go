package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoveOSSArtificialUploadLimitMigration(t *testing.T) {
	content, err := FS.ReadFile("259_remove_oss_artificial_upload_limit.sql")
	require.NoError(t, err)

	sqlText := string(content)
	upper := strings.ToUpper(sqlText)
	require.Contains(t, upper, "UPDATE SETTINGS")
	require.Contains(t, sqlText, "media_storage_config")
	require.Contains(t, sqlText, "jsonb_set")
	require.Contains(t, sqlText, "524288000")
	require.Contains(t, sqlText, "1073741824")
	require.NotContains(t, upper, "DELETE ")
	require.NotContains(t, upper, "DROP ")
	require.NotContains(t, upper, "TRUNCATE ")
}
