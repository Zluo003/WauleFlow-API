//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateWebSearchConfig_AcceptsDeepSeek(t *testing.T) {
	cfg := &WebSearchEmulationConfig{
		Enabled:   true,
		Providers: []WebSearchProviderConfig{{Type: "deepseek", QuotaLimit: int64Ptr(1000)}},
	}
	require.NoError(t, validateWebSearchConfig(cfg))
}

func TestExecuteClientWebSearch_RejectsEmptyQuery(t *testing.T) {
	svc := &SettingService{}
	_, err := svc.ExecuteClientWebSearch(context.Background(), "   ", 5)
	require.Error(t, err)
	require.Contains(t, err.Error(), "搜索关键词不能为空")
}
