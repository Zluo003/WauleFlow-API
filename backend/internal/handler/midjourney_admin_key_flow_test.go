//go:build unit

package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type mjFlowSettingRepo struct {
	mu     sync.RWMutex
	values map[string]string
}

func (r *mjFlowSettingRepo) Get(context.Context, string) (*service.Setting, error) {
	return nil, service.ErrSettingNotFound
}

func (r *mjFlowSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.values[key]
	if !ok {
		return "", service.ErrSettingNotFound
	}
	return v, nil
}

func (r *mjFlowSettingRepo) Set(_ context.Context, key, val string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.values == nil {
		r.values = map[string]string{}
	}
	r.values[key] = val
	return nil
}

func (r *mjFlowSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (r *mjFlowSettingRepo) SetMultiple(_ context.Context, settings map[string]string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.values == nil {
		r.values = map[string]string{}
	}
	for k, v := range settings {
		r.values[k] = v
	}
	return nil
}

func (r *mjFlowSettingRepo) GetAll(context.Context) (map[string]string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]string, len(r.values))
	for k, v := range r.values {
		out[k] = v
	}
	return out, nil
}

func (r *mjFlowSettingRepo) Delete(_ context.Context, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.values, key)
	return nil
}

type mjFlowUserRepo struct {
	service.UserRepository
	mu    sync.RWMutex
	users map[int64]*service.User
}

func (r *mjFlowUserRepo) GetByID(_ context.Context, id int64) (*service.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	u, ok := r.users[id]
	if !ok || u == nil {
		return nil, service.ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

type mjFlowGroupRepo struct {
	service.GroupRepository
	groups map[int64]*service.Group
}

func (r *mjFlowGroupRepo) GetByID(_ context.Context, id int64) (*service.Group, error) {
	g, ok := r.groups[id]
	if !ok || g == nil {
		return nil, service.ErrGroupNotFound
	}
	cp := *g
	return &cp, nil
}

func (r *mjFlowGroupRepo) ListActive(context.Context) ([]service.Group, error) {
	out := make([]service.Group, 0, len(r.groups))
	for _, g := range r.groups {
		if g != nil && g.IsActive() {
			out = append(out, *g)
		}
	}
	return out, nil
}

type mjFlowSubRepo struct {
	service.UserSubscriptionRepository
}

func (r *mjFlowSubRepo) ListActiveByUserID(context.Context, int64) ([]service.UserSubscription, error) {
	return nil, nil
}

type mjFlowAPIKeyRepo struct {
	service.APIKeyRepository
	mu     sync.RWMutex
	nextID int64
	byKey  map[string]*service.APIKey
	users  *mjFlowUserRepo
	groups *mjFlowGroupRepo
}

func (r *mjFlowAPIKeyRepo) Create(_ context.Context, key *service.APIKey) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byKey == nil {
		r.byKey = map[string]*service.APIKey{}
	}
	r.nextID++
	key.ID = r.nextID
	key.Kind = service.NormalizeAPIKeyKind(key.Kind)
	cp := *key
	r.byKey[key.Key] = &cp
	return nil
}

func (r *mjFlowAPIKeyRepo) ExistsByKey(_ context.Context, key string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.byKey[key]
	return ok, nil
}

func (r *mjFlowAPIKeyRepo) CountByUserID(_ context.Context, userID int64) (int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var n int64
	for _, k := range r.byKey {
		if k.UserID == userID {
			n++
		}
	}
	return n, nil
}

func (r *mjFlowAPIKeyRepo) GetByKey(ctx context.Context, key string) (*service.APIKey, error) {
	r.mu.RLock()
	stored, ok := r.byKey[key]
	r.mu.RUnlock()
	if !ok || stored == nil {
		return nil, service.ErrAPIKeyNotFound
	}
	cp := *stored
	if u, err := r.users.GetByID(ctx, cp.UserID); err == nil {
		cp.User = u
	}
	if cp.GroupID != nil {
		if g, err := r.groups.GetByID(ctx, *cp.GroupID); err == nil {
			cp.Group = g
		}
	}
	return &cp, nil
}

func (r *mjFlowAPIKeyRepo) GetByKeyForAuth(ctx context.Context, key string) (*service.APIKey, error) {
	return r.GetByKey(ctx, key)
}

func (r *mjFlowAPIKeyRepo) UpdateLastUsed(context.Context, int64, time.Time) error {
	return nil
}

type mjFlowMediaAccountRepo struct {
	service.MediaAccountRepository
	accounts []service.MediaAccountRecord
}

func (r *mjFlowMediaAccountRepo) ListAllByModality(_ context.Context, modality string) ([]service.MediaAccountRecord, error) {
	out := make([]service.MediaAccountRecord, 0)
	for _, acc := range r.accounts {
		if acc.Modality == modality {
			out = append(out, acc)
		}
	}
	return out, nil
}

type mjFlowMediaTaskRepo struct {
	mu    sync.RWMutex
	tasks map[string]*service.MediaTaskRecord
}

func (r *mjFlowMediaTaskRepo) CreateTask(_ context.Context, task *service.MediaTaskRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tasks == nil {
		r.tasks = map[string]*service.MediaTaskRecord{}
	}
	cp := *task
	r.tasks[task.TaskID] = &cp
	return nil
}

func (r *mjFlowMediaTaskRepo) GetTaskByID(_ context.Context, taskID string) (*service.MediaTaskRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tasks[taskID]
	if !ok || t == nil {
		return nil, service.ErrMediaTaskNotFound
	}
	cp := *t
	return &cp, nil
}

func (r *mjFlowMediaTaskRepo) GetTaskByIdempotencyKey(_ context.Context, userID int64, idemKey string) (*service.MediaTaskRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, t := range r.tasks {
		if t.UserID == userID && t.IdempotencyKey == idemKey {
			cp := *t
			return &cp, nil
		}
	}
	return nil, service.ErrMediaTaskNotFound
}

func (r *mjFlowMediaTaskRepo) GetTaskByUpstreamID(context.Context, string, string) (*service.MediaTaskRecord, error) {
	return nil, service.ErrMediaTaskNotFound
}

func (r *mjFlowMediaTaskRepo) ListTasksByUser(_ context.Context, userID int64, clientTaskID string, page, pageSize int) ([]service.MediaTaskRecord, int64, error) {
	return r.ListTasksByUserAndModality(context.Background(), userID, "", clientTaskID, page, pageSize)
}

func (r *mjFlowMediaTaskRepo) ListTasksByUserAndModality(_ context.Context, userID int64, modality, clientTaskID string, _, _ int) ([]service.MediaTaskRecord, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]service.MediaTaskRecord, 0)
	for _, t := range r.tasks {
		if t.UserID != userID {
			continue
		}
		if modality != "" && t.Modality != modality {
			continue
		}
		if clientTaskID != "" && t.ClientTaskID != clientTaskID {
			continue
		}
		out = append(out, *t)
	}
	return out, int64(len(out)), nil
}

func (r *mjFlowMediaTaskRepo) UpdateTaskState(_ context.Context, task *service.MediaTaskRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *task
	r.tasks[task.TaskID] = &cp
	return nil
}

func (r *mjFlowMediaTaskRepo) ListDueTasks(context.Context, time.Time, int) ([]service.MediaTaskRecord, error) {
	return nil, nil
}

func (r *mjFlowMediaTaskRepo) AppendEvent(context.Context, service.MediaTaskEventRecord) error {
	return nil
}

func (r *mjFlowMediaTaskRepo) MarkTaskExpiredByHoldID(context.Context, string) error {
	return nil
}

type mjFlowBalanceHoldRepo struct {
	mu    sync.Mutex
	users *mjFlowUserRepo
	holds map[string]*service.BalanceHoldRecord
}

func (r *mjFlowBalanceHoldRepo) ReserveBalanceHold(_ context.Context, rec *service.BalanceHoldRecord) (*service.BalanceHoldRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users.mu.Lock()
	defer r.users.mu.Unlock()
	u := r.users.users[rec.UserID]
	if u == nil || u.Balance < rec.HoldAmount {
		return nil, service.ErrInsufficientBalance
	}
	u.Balance -= rec.HoldAmount
	u.FrozenBalance += rec.HoldAmount
	if r.holds == nil {
		r.holds = map[string]*service.BalanceHoldRecord{}
	}
	cp := *rec
	cp.Status = service.BalanceHoldStatusActive
	r.holds[cp.HoldID] = &cp
	out := cp
	return &out, nil
}

func (r *mjFlowBalanceHoldRepo) SettleBalanceHold(_ context.Context, holdID string, actualCost float64) (*service.BalanceHoldSettlementResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.holds[holdID]
	if !ok {
		return nil, service.ErrBalanceHoldNotFound
	}
	if h.Status != service.BalanceHoldStatusActive {
		cp := *h
		return &service.BalanceHoldSettlementResult{Hold: &cp, AlreadyFinalized: true}, nil
	}
	r.users.mu.Lock()
	if u := r.users.users[h.UserID]; u != nil {
		u.FrozenBalance -= h.HoldAmount
		if diff := h.HoldAmount - actualCost; diff > 0 {
			u.Balance += diff
		}
	}
	r.users.mu.Unlock()
	h.Status = service.BalanceHoldStatusSettled
	h.SettledAmount = actualCost
	cp := *h
	return &service.BalanceHoldSettlementResult{Hold: &cp}, nil
}

func (r *mjFlowBalanceHoldRepo) ReleaseBalanceHold(_ context.Context, holdID string, targetStatus string) (*service.BalanceHoldSettlementResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.holds[holdID]
	if !ok {
		return nil, service.ErrBalanceHoldNotFound
	}
	if h.Status != service.BalanceHoldStatusActive {
		cp := *h
		return &service.BalanceHoldSettlementResult{Hold: &cp, AlreadyFinalized: true}, nil
	}
	r.users.mu.Lock()
	if u := r.users.users[h.UserID]; u != nil {
		u.FrozenBalance -= h.HoldAmount
		u.Balance += h.HoldAmount
	}
	r.users.mu.Unlock()
	h.Status = targetStatus
	cp := *h
	return &service.BalanceHoldSettlementResult{Hold: &cp}, nil
}

func (r *mjFlowBalanceHoldRepo) GetBalanceHold(_ context.Context, holdID string) (*service.BalanceHoldRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.holds[holdID]
	if !ok {
		return nil, service.ErrBalanceHoldNotFound
	}
	cp := *h
	return &cp, nil
}

func (r *mjFlowBalanceHoldRepo) ListExpiredActiveHolds(context.Context, time.Time, int) ([]service.BalanceHoldRecord, error) {
	return nil, nil
}

func (r *mjFlowBalanceHoldRepo) ExtendBalanceHold(context.Context, string, time.Time) error {
	return nil
}

// TestAdminExclusiveMidjourneyAPIKeyEndToEndFlow 端到端验证：
// 1. 开启 backend_mode_enabled 与 disable_user_self_service_api_keys 时，普通用户访问建 Key 与可用分组接口严格 403；
// 2. 管理员可查到并创建绑定专属 midjourney 分组的 API Key（无需手动加入 AllowedGroups），普通用户绑定该专属组仍被拒；
// 3. 持管理员创建的专属 midjourney API Key 走完整 /v1/images/models -> /v1/images/quote -> /v1/images/tasks（按分组 1K 价预扣）-> 撤单全额退款；
// 4. 余额归零时只读/报价/撤单端点（skipBilling）仍 200 放行，真正下单 POST /v1/images/tasks 严格 403 INSUFFICIENT_BALANCE。
func TestAdminExclusiveMidjourneyAPIKeyEndToEndFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)

	price1K := 0.45
	price4K := 0.90
	mjGroup := &service.Group{
		ID:                   9501,
		Name:                 "mj-downstream-exclusive",
		Platform:             service.PlatformMidjourney,
		IsExclusive:          true,
		Status:               service.StatusActive,
		AllowImageGeneration: true,
		RateMultiplier:       1.0,
		ImagePrice1K:         &price1K,
		ImagePrice4K:         &price4K,
		Hydrated:             true,
	}

	adminUser := &service.User{
		ID:          1,
		Email:       "admin@example.test",
		Role:        service.RoleAdmin,
		Status:      service.StatusActive,
		Balance:     10.0,
		Concurrency: 5,
	}
	normalUser := &service.User{
		ID:          2,
		Email:       "user@example.test",
		Role:        service.RoleUser,
		Status:      service.StatusActive,
		Balance:     10.0,
		Concurrency: 5,
	}

	userRepo := &mjFlowUserRepo{
		users: map[int64]*service.User{
			adminUser.ID:  adminUser,
			normalUser.ID: normalUser,
		},
	}
	groupRepo := &mjFlowGroupRepo{
		groups: map[int64]*service.Group{
			mjGroup.ID: mjGroup,
		},
	}
	apiKeyRepo := &mjFlowAPIKeyRepo{
		users:  userRepo,
		groups: groupRepo,
	}

	cfg := &config.Config{
		RunMode: config.RunModeStandard,
		Default: config.DefaultConfig{APIKeyPrefix: "sk-"},
	}
	apiKeySvc := service.NewAPIKeyService(apiKeyRepo, userRepo, groupRepo, &mjFlowSubRepo{}, nil, nil, cfg)
	apiKeyHandler := NewAPIKeyHandler(apiKeySvc)

	settingRepo := &mjFlowSettingRepo{
		values: map[string]string{
			service.SettingKeyBackendModeEnabled:            "true",
			service.SettingKeyDisableUserSelfServiceAPIKeys: "true",
		},
	}
	settingSvc := service.NewSettingService(settingRepo, cfg)
	require.NoError(t, settingSvc.UpdateSettings(context.Background(), &service.SystemSettings{
		BackendModeEnabled:            true,
		DisableUserSelfServiceAPIKeys: true,
	}))
	t.Cleanup(func() {
		_ = settingSvc.UpdateSettings(context.Background(), &service.SystemSettings{
			BackendModeEnabled:            false,
			DisableUserSelfServiceAPIKeys: false,
		})
	})

	mediaAccRepo := &mjFlowMediaAccountRepo{
		accounts: []service.MediaAccountRecord{
			{
				ID:               501,
				Name:             "mj-discord-1",
				Modality:         service.MediaModalityImage,
				AdapterType:      service.ImageAdapterMidjourney,
				Status:           service.StatusActive,
				Schedulable:      true,
				ConcurrencyLimit: 3,
				SupportedModels: []service.MediaAccountModelBinding{
					{
						LogicalModel: service.ImageModelMidjourneyV9,
						Enabled:      true,
					},
				},
				GroupIDs: []int64{mjGroup.ID},
			},
		},
	}
	mediaAccSvc := service.NewMediaAccountService(mediaAccRepo, nil)
	taskRepo := &mjFlowMediaTaskRepo{}
	holdRepo := &mjFlowBalanceHoldRepo{users: userRepo}
	holdSvc := service.NewBalanceHoldService(holdRepo, nil, nil)
	mediaSvc := service.NewMediaTaskService(taskRepo, nil, nil, holdSvc, nil, nil, nil)
	mediaSvc.SetMediaAccountService(mediaAccSvc)
	mediaSvc.SetGroupRepository(groupRepo)
	mediaHandler := NewMediaGatewayHandler(mediaSvc, nil, nil)

	// 1. 用户控制面路由（挂载 BackendModeUserGuard + UserSelfServiceAPIKeysGuard）
	userRouter := gin.New()
	userRouter.Use(func(c *gin.Context) {
		role := c.GetHeader("X-Test-Role")
		if role == service.RoleAdmin {
			c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: adminUser.ID, Concurrency: adminUser.Concurrency})
			c.Set(string(middleware2.ContextKeyUserRole), service.RoleAdmin)
		} else if role == service.RoleUser {
			c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: normalUser.ID, Concurrency: normalUser.Concurrency})
			c.Set(string(middleware2.ContextKeyUserRole), service.RoleUser)
		}
		c.Next()
	})
	userRouter.Use(middleware2.BackendModeUserGuard(settingSvc))
	userRouter.Use(middleware2.UserSelfServiceAPIKeysGuard(settingSvc))
	userRouter.GET("/api/v1/groups/available", apiKeyHandler.GetAvailableGroups)
	userRouter.POST("/api/v1/keys", apiKeyHandler.Create)

	// 1a. 普通用户在双开关开启下严格 403
	for _, ep := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/groups/available", ""},
		{http.MethodPost, "/api/v1/keys", `{"name":"user-mj","group_id":9501}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(ep.method, ep.path, bytes.NewBufferString(ep.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Role", service.RoleUser)
		userRouter.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code, "normal user must be blocked on %s %s", ep.method, ep.path)
	}

	// 1b. 普通用户即便直接调用 Service 也无法绑定专属 midjourney 分组
	_, err := apiKeySvc.Create(context.Background(), normalUser.ID, service.CreateAPIKeyRequest{
		Name:    "user-cannot-bind-exclusive",
		GroupID: &mjGroup.ID,
	})
	require.ErrorIs(t, err, service.ErrGroupNotAllowed)

	// 1c. 管理员可查到专属 midjourney 分组并直接创建绑定该分组的 API Key
	wGroups := httptest.NewRecorder()
	reqGroups := httptest.NewRequest(http.MethodGet, "/api/v1/groups/available", nil)
	reqGroups.Header.Set("X-Test-Role", service.RoleAdmin)
	userRouter.ServeHTTP(wGroups, reqGroups)
	require.Equal(t, http.StatusOK, wGroups.Code, wGroups.Body.String())
	var groupsEnvelope struct {
		Data []struct {
			ID          int64  `json:"id"`
			Platform    string `json:"platform"`
			IsExclusive bool   `json:"is_exclusive"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wGroups.Body.Bytes(), &groupsEnvelope))
	require.Len(t, groupsEnvelope.Data, 1)
	require.Equal(t, mjGroup.ID, groupsEnvelope.Data[0].ID)
	require.Equal(t, service.PlatformMidjourney, groupsEnvelope.Data[0].Platform)
	require.True(t, groupsEnvelope.Data[0].IsExclusive)

	wCreateKey := httptest.NewRecorder()
	reqCreateKey := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"admin-mj-downstream","group_id":9501}`))
	reqCreateKey.Header.Set("Content-Type", "application/json")
	reqCreateKey.Header.Set("X-Test-Role", service.RoleAdmin)
	userRouter.ServeHTTP(wCreateKey, reqCreateKey)
	require.Equal(t, http.StatusOK, wCreateKey.Code, wCreateKey.Body.String())
	var keyEnvelope struct {
		Data struct {
			ID      int64  `json:"id"`
			Key     string `json:"key"`
			GroupID *int64 `json:"group_id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wCreateKey.Body.Bytes(), &keyEnvelope))
	require.NotEmpty(t, keyEnvelope.Data.Key)
	require.NotNil(t, keyEnvelope.Data.GroupID)
	require.Equal(t, mjGroup.ID, *keyEnvelope.Data.GroupID)
	adminKeySecret := keyEnvelope.Data.Key

	// 2. 网关数据面路由（挂载真实 NewAPIKeyAuthMiddleware + MediaGatewayHandler）
	gwRouter := gin.New()
	gwRouter.Use(gin.HandlerFunc(middleware2.NewAPIKeyAuthMiddleware(apiKeySvc, nil, cfg)))
	gwRouter.GET("/v1/images/models", mediaHandler.ListImageModels)
	gwRouter.POST("/v1/images/quote", mediaHandler.ImageQuote)
	gwRouter.POST("/v1/images/tasks", mediaHandler.CreateImageTask)
	gwRouter.GET("/v1/images/tasks", mediaHandler.ListImageTasks)
	gwRouter.POST("/v1/images/tasks/:task_id/cancel", mediaHandler.CancelImageTask)
	gwRouter.DELETE("/v1/images/tasks/:task_id", mediaHandler.CancelImageTask)

	// 2a. GET /v1/images/models 返回 midjourney-v9 且带分组按次价格摘要
	wModels := httptest.NewRecorder()
	reqModels := httptest.NewRequest(http.MethodGet, "/v1/images/models", nil)
	reqModels.Header.Set("Authorization", "Bearer "+adminKeySecret)
	gwRouter.ServeHTTP(wModels, reqModels)
	require.Equal(t, http.StatusOK, wModels.Code, wModels.Body.String())
	var modelsResp service.PublicImageModelsListResponse
	require.NoError(t, json.Unmarshal(wModels.Body.Bytes(), &modelsResp))
	require.Len(t, modelsResp.Data, 1)
	require.Equal(t, service.ImageModelMidjourneyV9, modelsResp.Data[0].ID)
	require.True(t, modelsResp.Data[0].SupportsGridUpscale)
	require.Contains(t, modelsResp.Data[0].PricingSummary, "0.45")
	require.Contains(t, modelsResp.Data[0].PricingSummary, "0.90")

	// 2b. POST /v1/images/quote 校验四宫格 1K 与 4K 放大均按分组价返回
	wQuoteGen := httptest.NewRecorder()
	reqQuoteGen := httptest.NewRequest(http.MethodPost, "/v1/images/quote", bytes.NewBufferString(`{"model":"midjourney-v9","action":"generate","params":{"ratio":"16:9"}}`))
	reqQuoteGen.Header.Set("Content-Type", "application/json")
	reqQuoteGen.Header.Set("Authorization", "Bearer "+adminKeySecret)
	gwRouter.ServeHTTP(wQuoteGen, reqQuoteGen)
	require.Equal(t, http.StatusOK, wQuoteGen.Code, wQuoteGen.Body.String())
	var quoteGenResp service.MediaQuoteResponse
	require.NoError(t, json.Unmarshal(wQuoteGen.Body.Bytes(), &quoteGenResp))
	require.Equal(t, "CNY", quoteGenResp.Currency)
	require.InDelta(t, 0.45, quoteGenResp.EstimatedCost, 1e-6)
	require.InDelta(t, 0.45, quoteGenResp.HoldAmount, 1e-6)

	wQuoteUp := httptest.NewRecorder()
	reqQuoteUp := httptest.NewRequest(http.MethodPost, "/v1/images/quote", bytes.NewBufferString(`{"model":"midjourney-v9","action":"upscale","params":{"upscale_index":2}}`))
	reqQuoteUp.Header.Set("Content-Type", "application/json")
	reqQuoteUp.Header.Set("Authorization", "Bearer "+adminKeySecret)
	gwRouter.ServeHTTP(wQuoteUp, reqQuoteUp)
	require.Equal(t, http.StatusOK, wQuoteUp.Code, wQuoteUp.Body.String())
	var quoteUpResp service.MediaQuoteResponse
	require.NoError(t, json.Unmarshal(wQuoteUp.Body.Bytes(), &quoteUpResp))
	require.InDelta(t, 0.90, quoteUpResp.EstimatedCost, 1e-6)

	// 2c. POST /v1/images/tasks 下单创建任务并按分组价预冻结管理员余额
	wTask := httptest.NewRecorder()
	reqTask := httptest.NewRequest(http.MethodPost, "/v1/images/tasks", bytes.NewBufferString(`{"model":"midjourney-v9","prompt":"minimalist ceramic lamp in soft morning sunlight","ratio":"16:9"}`))
	reqTask.Header.Set("Content-Type", "application/json")
	reqTask.Header.Set("Authorization", "Bearer "+adminKeySecret)
	reqTask.Header.Set("Idempotency-Key", "idem-admin-mj-001")
	gwRouter.ServeHTTP(wTask, reqTask)
	require.Equal(t, http.StatusAccepted, wTask.Code, wTask.Body.String())
	var createTaskResp service.CreateMediaTaskResponse
	require.NoError(t, json.Unmarshal(wTask.Body.Bytes(), &createTaskResp))
	require.NotEmpty(t, createTaskResp.TaskID)
	require.InDelta(t, 0.45, createTaskResp.EstimatedCost, 1e-6)
	require.InDelta(t, 0.45, createTaskResp.HoldAmount, 1e-6)

	storedTask, err := taskRepo.GetTaskByID(context.Background(), createTaskResp.TaskID)
	require.NoError(t, err)
	require.NotNil(t, storedTask.GroupID)
	require.Equal(t, mjGroup.ID, *storedTask.GroupID)
	require.Equal(t, "group", storedTask.BillingMeta["pricing_source"])
	require.InDelta(t, 0.45, storedTask.BillingMeta["group_settled_price"], 1e-6)

	userAfterHold, err := userRepo.GetByID(context.Background(), adminUser.ID)
	require.NoError(t, err)
	require.InDelta(t, 9.55, userAfterHold.Balance, 1e-6)
	require.InDelta(t, 0.45, userAfterHold.FrozenBalance, 1e-6)

	// 2d. 余额归零后：只读目录、报价、任务列表与撤单放行，真正新建生图任务仍严格 403
	userRepo.mu.Lock()
	adminUser.Balance = 0
	userRepo.mu.Unlock()

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/v1/images/models", ""},
		{http.MethodPost, "/v1/images/quote", `{"model":"midjourney-v9","action":"generate"}`},
		{http.MethodGet, "/v1/images/tasks", ""},
		{http.MethodPost, "/v1/images/tasks/" + createTaskResp.TaskID + "/cancel", ""},
		{http.MethodDelete, "/v1/images/tasks/" + createTaskResp.TaskID, ""},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", "Bearer "+adminKeySecret)
		gwRouter.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, "zero-balance exempt endpoint %s %s failed: %s", tc.method, tc.path, w.Body.String())
	}

	// 撤单已全额释放预冻结金额 0.45，再置回 0 测试新建生图拦截
	userAfterCancel, err := userRepo.GetByID(context.Background(), adminUser.ID)
	require.NoError(t, err)
	require.InDelta(t, 0.45, userAfterCancel.Balance, 1e-6)
	require.InDelta(t, 0.0, userAfterCancel.FrozenBalance, 1e-6)

	userRepo.mu.Lock()
	adminUser.Balance = 0
	userRepo.mu.Unlock()

	wZeroCreate := httptest.NewRecorder()
	reqZeroCreate := httptest.NewRequest(http.MethodPost, "/v1/images/tasks", bytes.NewBufferString(`{"model":"midjourney-v9","prompt":"should fail at zero balance"}`))
	reqZeroCreate.Header.Set("Content-Type", "application/json")
	reqZeroCreate.Header.Set("Authorization", "Bearer "+adminKeySecret)
	gwRouter.ServeHTTP(wZeroCreate, reqZeroCreate)
	require.Equal(t, http.StatusForbidden, wZeroCreate.Code)
	require.Contains(t, wZeroCreate.Body.String(), "INSUFFICIENT_BALANCE")
}
