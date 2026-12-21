package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// midjourney 专用媒体分组的默认模型目录固定为 ["midjourney-v9"]，不得回落 Claude 列表。
func TestDefaultModelIDsForPlatform_MidjourneyReturnsMidjourneyV9(t *testing.T) {
	got := defaultModelIDsForPlatform(service.PlatformMidjourney)
	require.Equal(t, []string{service.ImageModelMidjourneyV9}, got)
	for _, id := range got {
		require.NotContains(t, id, "claude")
	}
}

func TestGatewayModels_MidjourneyGroupReturnsMidjourneyV9WithoutClaudeFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)

	groupID := int64(9301)
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{})

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{
		Group: &service.Group{
			ID:                   groupID,
			Platform:             service.PlatformMidjourney,
			AllowImageGeneration: true,
		},
	})

	h.Models(c)

	require.Equal(t, http.StatusOK, rec.Code)
	var got gatewayModelsResponseForTest
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.Equal(t, []string{service.ImageModelMidjourneyV9}, modelIDsForTest(got.Data))
}

func TestGatewayModels_MidjourneyGroupWithAllowlist(t *testing.T) {
	gin.SetMode(gin.TestMode)

	groupID := int64(9302)
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{})

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{
		Group: &service.Group{
			ID:                   groupID,
			Platform:             service.PlatformMidjourney,
			AllowImageGeneration: true,
			ModelAllowlist: service.GroupModelAllowlist{
				Enabled: true,
				Models:  []string{service.ImageModelMidjourneyV9},
			},
		},
	})

	h.Models(c)

	require.Equal(t, http.StatusOK, rec.Code)
	var got gatewayModelsResponseForTest
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.Equal(t, []string{service.ImageModelMidjourneyV9}, modelIDsForTest(got.Data))
}
