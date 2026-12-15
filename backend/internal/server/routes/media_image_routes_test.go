//go:build unit

package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUnifiedImageRoutes_SameCoreAsMediaTasks_302Content_AndUngroupedKeyAllowed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	holdSvc := service.NewBalanceHoldService(&routeTestHoldRepo{}, nil, nil)
	taskRepo := &routeTestTaskRepo{}
	mediaSvc := service.NewMediaTaskService(taskRepo, nil, nil, holdSvc, nil, service.NewMediaProviderRegistry(), nil)
	mediaHandler := handler.NewMediaGatewayHandler(mediaSvc, nil, nil)

	// 模拟未分组 App 隐形 Key（GroupID == nil）
	RegisterGatewayRoutes(
		router,
		&handler.Handlers{
			Gateway:       &handler.GatewayHandler{},
			OpenAIGateway: &handler.OpenAIGatewayHandler{},
			AsyncImage:    handler.NewAsyncImageHandler(nil, nil),
			MediaGateway:  mediaHandler,
		},
		servermiddleware.APIKeyAuthMiddleware(func(c *gin.Context) {
			c.Set(string(servermiddleware.ContextKeyAPIKey), &service.APIKey{
				ID:     11,
				UserID: 77,
			})
			c.Next()
		}),
		nil, nil, nil, nil, nil,
		&config.Config{
			Gateway: config.GatewayConfig{MaxBodySize: 2 * 1024 * 1024, TextMaxBodySize: 2 * 1024 * 1024},
		},
	)

	// 1. GET /v1/images/models
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/images/models", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"object":"list"`)

	// 2. POST /v1/images/quote（2K + 2 张参考图 = 2*0.05 + 0.45 = 0.55 CNY）
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/images/quote", strings.NewReader(`{
		"model":"seedream-5.5",
		"params":{"size":"2K","ratio":"16:9"},
		"input_meta":{"image_count":2}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var quoteResp service.MediaQuoteResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &quoteResp))
	require.Equal(t, "CNY", quoteResp.Currency)
	require.InDelta(t, 0.55, quoteResp.EstimatedCost, 1e-6)

	// 3. POST /v1/images/quote（图层拆解模式：1 张参考图 + layer_max_count=6 + 1K = 0.05 + 6*0.25 = 1.55 CNY）
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/images/quote", strings.NewReader(`{
		"model":"seedream-5.5",
		"params":{"size":"1K","ratio":"1:1","layer":true,"layer_max_count":6},
		"input_meta":{"image_count":1}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var layerQuote service.MediaQuoteResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &layerQuote))
	require.InDelta(t, 1.55, layerQuote.EstimatedCost, 1e-6)

	// 4. POST /v1/images/tasks（扁平图层拆解免 prompt 建单）并与 GET /v1/media/tasks/:id 同核互通
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/images/tasks", strings.NewReader(`{
		"model":"seedream-5.5",
		"size":"1.5K",
		"ratio":"16:9",
		"reference_images":["transit/inputs/2026/12/10/77/poster.png"],
		"provider_options":{"layer":true,"layer_max_count":4}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	var created service.CreateMediaTaskResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	require.True(t, strings.HasPrefix(created.TaskID, "med_"))
	require.Equal(t, created.TaskID, created.ID)
	require.Equal(t, "image.task", created.Object)

	// 通过 /v1/images/tasks/:task_id 与 /v1/media/tasks/:id 均能查到同一任务
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/images/tasks/"+created.TaskID, nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"object":"image.task"`)

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/media/tasks/"+created.TaskID, nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"status":"queued"`)

	// 未完成时 GET /v1/images/tasks/:task_id/content 与 /v1/images/:task_id/content 均返 409 TASK_NOT_READY
	for _, contentPath := range []string{
		"/v1/images/tasks/" + created.TaskID + "/content",
		"/v1/images/" + created.TaskID + "/content",
	} {
		w = httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, contentPath, nil))
		require.Equal(t, http.StatusConflict, w.Code, contentPath)
		require.Contains(t, w.Body.String(), "TASK_NOT_READY")
	}

	// 填充 OSS 加速直链后，/content 返回 302 Found（支持 index 查询参数定位特定图层）
	taskRepo.mu.Lock()
	taskRepo.tasks[created.TaskID].Status = service.MediaTaskStatusSucceeded
	taskRepo.tasks[created.TaskID].Outputs = []service.MediaTaskOutput{
		{
			Index:       0,
			ObjectKey:   "transit/outputs/2026/12/10/77/layer0.png",
			DownloadURL: "https://oss-accelerate.example.com/transit/outputs/layer0.png?sig=1",
			MimeType:    "image/png",
		},
		{
			Index:       1,
			ObjectKey:   "transit/outputs/2026/12/10/77/layer1.png",
			DownloadURL: "https://oss-accelerate.example.com/transit/outputs/layer1.png?sig=2",
			MimeType:    "image/png",
		},
	}
	taskRepo.mu.Unlock()

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/images/tasks/"+created.TaskID+"/content?index=1", nil))
	require.Equal(t, http.StatusFound, w.Code)
	require.Equal(t, "https://oss-accelerate.example.com/transit/outputs/layer1.png?sig=2", w.Header().Get("Location"))

	// 5. POST /v1/images/generations 命中 seedream-5.5 时走统一生图引擎，且允许未分组 App Key
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{
		"model":"seedream-5.5",
		"prompt":"minimalist studio product photo",
		"size":"1K",
		"ratio":"1:1"
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	var createdGen service.CreateMediaTaskResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &createdGen))
	require.True(t, strings.HasPrefix(createdGen.TaskID, "med_"))

	// 6. GET /v1/images/tasks 仅列出图片任务
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/images/tasks", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), created.TaskID)
	require.Contains(t, w.Body.String(), createdGen.TaskID)

	// 7. POST /v1/images/tasks/:task_id/cancel 撤单互通
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/images/tasks/"+createdGen.TaskID+"/cancel", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"status":"cancelled"`)
}
