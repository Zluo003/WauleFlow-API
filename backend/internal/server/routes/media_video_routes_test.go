//go:build unit

package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type routeTestHoldRepo struct {
	mu    sync.Mutex
	holds map[string]*service.BalanceHoldRecord
}

func (r *routeTestHoldRepo) ReserveBalanceHold(_ context.Context, rec *service.BalanceHoldRecord) (*service.BalanceHoldRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.holds == nil {
		r.holds = map[string]*service.BalanceHoldRecord{}
	}
	cp := *rec
	r.holds[rec.HoldID] = &cp
	return &cp, nil
}
func (r *routeTestHoldRepo) SettleBalanceHold(_ context.Context, holdID string, actualCost float64) (*service.BalanceHoldSettlementResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.holds[holdID]
	h.Status = service.BalanceHoldStatusSettled
	h.SettledAmount = actualCost
	cp := *h
	return &service.BalanceHoldSettlementResult{Hold: &cp}, nil
}
func (r *routeTestHoldRepo) ReleaseBalanceHold(_ context.Context, holdID string, status string) (*service.BalanceHoldSettlementResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.holds[holdID]
	if h == nil {
		return nil, service.ErrBalanceHoldNotFound
	}
	h.Status = status
	cp := *h
	return &service.BalanceHoldSettlementResult{Hold: &cp}, nil
}
func (r *routeTestHoldRepo) GetBalanceHold(_ context.Context, holdID string) (*service.BalanceHoldRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.holds[holdID], nil
}
func (r *routeTestHoldRepo) ListExpiredActiveHolds(_ context.Context, _ time.Time, _ int) ([]service.BalanceHoldRecord, error) {
	return nil, nil
}
func (r *routeTestHoldRepo) ExtendBalanceHold(_ context.Context, holdID string, newExpiresAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if h := r.holds[holdID]; h != nil && h.Status == service.BalanceHoldStatusActive {
		target := newExpiresAt.UTC()
		if h.ExpiresAt.Before(target) {
			h.ExpiresAt = target
		}
	}
	return nil
}

type routeTestTaskRepo struct {
	mu    sync.Mutex
	tasks map[string]*service.MediaTaskRecord
}

func (r *routeTestTaskRepo) CreateTask(_ context.Context, task *service.MediaTaskRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tasks == nil {
		r.tasks = map[string]*service.MediaTaskRecord{}
	}
	now := time.Now().UTC()
	task.CreatedAt = now
	task.UpdatedAt = now
	cp := *task
	r.tasks[task.TaskID] = &cp
	return nil
}
func (r *routeTestTaskRepo) GetTaskByID(_ context.Context, taskID string) (*service.MediaTaskRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.tasks[taskID]
	if t == nil {
		return nil, nil
	}
	cp := *t
	return &cp, nil
}
func (r *routeTestTaskRepo) GetTaskByIdempotencyKey(_ context.Context, userID int64, key string) (*service.MediaTaskRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.tasks {
		if t.UserID == userID && t.IdempotencyKey == key {
			cp := *t
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *routeTestTaskRepo) GetTaskByUpstreamID(_ context.Context, _, _ string) (*service.MediaTaskRecord, error) {
	return nil, nil
}
func (r *routeTestTaskRepo) ListTasksByUser(_ context.Context, userID int64, clientTaskID string, _, _ int) ([]service.MediaTaskRecord, int64, error) {
	return r.ListTasksByUserAndModality(context.Background(), userID, "", clientTaskID, 1, 50)
}
func (r *routeTestTaskRepo) ListTasksByUserAndModality(_ context.Context, userID int64, modality, clientTaskID string, _, _ int) ([]service.MediaTaskRecord, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]service.MediaTaskRecord, 0)
	for _, t := range r.tasks {
		if t.UserID == userID && (modality == "" || t.Modality == modality) && (clientTaskID == "" || t.ClientTaskID == clientTaskID) {
			out = append(out, *t)
		}
	}
	return out, int64(len(out)), nil
}
func (r *routeTestTaskRepo) UpdateTaskState(_ context.Context, task *service.MediaTaskRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *task
	r.tasks[task.TaskID] = &cp
	return nil
}
func (r *routeTestTaskRepo) ListDueTasks(_ context.Context, _ time.Time, _ int) ([]service.MediaTaskRecord, error) {
	return nil, nil
}
func (r *routeTestTaskRepo) AppendEvent(_ context.Context, _ service.MediaTaskEventRecord) error {
	return nil
}
func (r *routeTestTaskRepo) MarkTaskExpiredByHoldID(_ context.Context, _ string) error {
	return nil
}

func TestUnifiedVideoRoutes_SameCoreAsMediaTasks_302Content_AndUngroupedKeyAllowed(t *testing.T) {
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
				ID:     10,
				UserID: 42,
			})
			c.Next()
		}),
		nil, nil, nil, nil, nil,
		&config.Config{
			Gateway: config.GatewayConfig{MaxBodySize: 2 * 1024 * 1024, TextMaxBodySize: 2 * 1024 * 1024},
		},
	)

	// 1. GET /v1/videos/models
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/videos/models", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"object":"list"`)

	// 2. POST /v1/videos/quote（含参考视频秒数精准计算：5s + round(2.25+2.42=4.67 => 5) = 10s * 0.60 = 6.00 CNY）
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/videos/quote", strings.NewReader(`{
		"model":"happywan",
		"params":{"resolution":"720p","duration":5},
		"input_meta":{"video_durations":[2.25,2.42]}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var quoteResp service.MediaQuoteResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &quoteResp))
	require.Equal(t, "CNY", quoteResp.Currency)
	require.InDelta(t, 6.0, quoteResp.EstimatedCost, 1e-6)

	// 3. POST /v1/videos（扁平形态建单）与 GET /v1/media/tasks/:id 同核互通
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(`{
		"model":"happywan",
		"task_type":"auto",
		"prompt":"cinematic sunset over the ocean",
		"resolution":"720p",
		"ratio":"16:9",
		"duration":5
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	var created service.CreateMediaTaskResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	require.True(t, strings.HasPrefix(created.TaskID, "med_"))
	require.Equal(t, created.TaskID, created.ID)
	require.Equal(t, "video.task", created.Object)

	// 同核通过 /v1/media/tasks/:id 查询到同一任务
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/media/tasks/"+created.TaskID, nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"status":"queued"`)

	// 未完成时 GET /v1/videos/:id/content 返回 409 TASK_NOT_READY
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/videos/"+created.TaskID+"/content", nil))
	require.Equal(t, http.StatusConflict, w.Code)
	require.Contains(t, w.Body.String(), "TASK_NOT_READY")

	// 标记任务完成并填充下行预签名 URL 后，GET /v1/videos/:id/content 返回 302 Found（零字节穿网关）
	taskRepo.mu.Lock()
	taskRepo.tasks[created.TaskID].Status = service.MediaTaskStatusSucceeded
	taskRepo.tasks[created.TaskID].Outputs = []service.MediaTaskOutput{{
		Index:       0,
		ObjectKey:   "transit/outputs/2026/12/10/42/video.mp4",
		DownloadURL: "https://oss-accelerate.example.com/transit/outputs/2026/12/10/42/video.mp4?sig=1",
		MimeType:    "video/mp4",
	}}
	taskRepo.mu.Unlock()

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/videos/"+created.TaskID+"/content", nil))
	require.Equal(t, http.StatusFound, w.Code)
	require.Equal(t, "https://oss-accelerate.example.com/transit/outputs/2026/12/10/42/video.mp4?sig=1", w.Header().Get("Location"))

	// 4. POST /v1/videos 拦截大 Base64（413）
	largeB64 := strings.Repeat("A", 70*1024)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(`{"model":"happywan","prompt":"x","first_frame":"data:image/png;base64,`+largeB64+`"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusRequestEntityTooLarge, w.Code)

	// 5. POST /v1/media/tasks 建单后走 DELETE /v1/videos/:id 撤单同核互通
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/media/tasks", strings.NewReader(`{
		"modality":"video",
		"model":"happywan-prime",
		"input":{"prompt":"clouds drifting"},
		"params":{"resolution":"720p","duration":5}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusAccepted, w.Code)
	var created2 service.CreateMediaTaskResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created2))

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/v1/videos/"+created2.TaskID, nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"status":"cancelled"`)
}

func TestAdminMediaAccountRoutesRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	mediaAccountSvc := service.NewMediaAccountService(nil, nil)
	mediaAccountHandler := admin.NewMediaAccountHandler(mediaAccountSvc)
	noop := func(c *gin.Context) { c.Next() }

	RegisterAdminRoutes(
		router.Group("/api/v1"),
		&handler.Handlers{
			Admin: &handler.AdminHandlers{
				Account:      &admin.AccountHandler{},
				MediaAccount: mediaAccountHandler,
			},
		},
		servermiddleware.AdminAuthMiddleware(noop),
		servermiddleware.AuditLogMiddleware(noop),
		servermiddleware.StepUpAuthMiddleware(noop),
		nil,
		nil,
	)

	registered := make(map[string]bool)
	for _, rt := range router.Routes() {
		registered[rt.Method+" "+rt.Path] = true
	}
	for _, want := range []string{
		"GET /api/v1/admin/media-accounts/catalog",
		"GET /api/v1/admin/media-accounts",
		"POST /api/v1/admin/media-accounts",
		"POST /api/v1/admin/media-accounts/test",
		"PUT /api/v1/admin/media-accounts/:id",
		"PATCH /api/v1/admin/media-accounts/:id/status",
		"DELETE /api/v1/admin/media-accounts/:id",
		"POST /api/v1/admin/media-accounts/:id/test",
	} {
		require.True(t, registered[want], "admin route %s must be registered", want)
	}
}
