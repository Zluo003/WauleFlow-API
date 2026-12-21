//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type memMediaAccountRepo struct {
	mu       sync.Mutex
	nextID   int64
	accounts map[int64]*MediaAccountRecord
	taskRepo *memMediaTaskRepo
}

func newMemMediaAccountRepo(taskRepo *memMediaTaskRepo) *memMediaAccountRepo {
	return &memMediaAccountRepo{
		nextID:   1,
		accounts: map[int64]*MediaAccountRecord{},
		taskRepo: taskRepo,
	}
}

func (r *memMediaAccountRepo) Create(_ context.Context, rec *MediaAccountRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	rec.ID = r.nextID
	r.nextID++
	rec.CreatedAt = now
	rec.UpdatedAt = now
	cp := cloneMediaAccountRecordForMem(rec)
	r.accounts[rec.ID] = &cp
	return nil
}

func cloneMediaAccountRecordForMem(rec *MediaAccountRecord) MediaAccountRecord {
	cp := *rec
	if rec.GroupIDs != nil {
		cp.GroupIDs = append([]int64(nil), rec.GroupIDs...)
	} else {
		cp.GroupIDs = []int64{}
	}
	if rec.Groups != nil {
		cp.Groups = append([]MediaAccountGroupBrief(nil), rec.Groups...)
	} else {
		cp.Groups = []MediaAccountGroupBrief{}
	}
	return cp
}

func (r *memMediaAccountRepo) Update(_ context.Context, rec *MediaAccountRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.accounts[rec.ID]; !ok {
		return ErrMediaAccountNotFound
	}
	rec.UpdatedAt = time.Now().UTC()
	cp := cloneMediaAccountRecordForMem(rec)
	r.accounts[rec.ID] = &cp
	return nil
}

func (r *memMediaAccountRepo) GetByID(_ context.Context, id int64) (*MediaAccountRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, ok := r.accounts[id]
	if !ok {
		return nil, nil
	}
	cp := cloneMediaAccountRecordForMem(acc)
	return &cp, nil
}

func (r *memMediaAccountRepo) List(_ context.Context, filter MediaAccountListFilter) ([]MediaAccountRecord, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]MediaAccountRecord, 0, len(r.accounts))
	for _, acc := range r.accounts {
		if filter.Modality != "" && acc.Modality != filter.Modality {
			continue
		}
		if filter.AdapterType != "" && acc.AdapterType != filter.AdapterType {
			continue
		}
		if filter.Status != "" && acc.Status != filter.Status {
			continue
		}
		if filter.GroupID != nil && *filter.GroupID > 0 && !MediaAccountHasGroupID(*acc, *filter.GroupID) {
			continue
		}
		if filter.LogicalModel != "" {
			found := false
			for _, b := range acc.SupportedModels {
				if strings.EqualFold(b.LogicalModel, filter.LogicalModel) {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		out = append(out, cloneMediaAccountRecordForMem(acc))
	}
	return out, int64(len(out)), nil
}

func (r *memMediaAccountRepo) ListAllByModality(_ context.Context, modality string) ([]MediaAccountRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]MediaAccountRecord, 0, len(r.accounts))
	for _, acc := range r.accounts {
		if modality == "" || acc.Modality == modality {
			out = append(out, cloneMediaAccountRecordForMem(acc))
		}
	}
	return out, nil
}

func (r *memMediaAccountRepo) UpdateStatus(_ context.Context, id int64, status *string, schedulable *bool, clearCooldown bool) (*MediaAccountRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, ok := r.accounts[id]
	if !ok {
		return nil, ErrMediaAccountNotFound
	}
	if status != nil {
		acc.Status = *status
	}
	if schedulable != nil {
		acc.Schedulable = *schedulable
	}
	if clearCooldown {
		acc.TempUnschedulableUntil = nil
		acc.TempUnschedulableReason = ""
		acc.LastError = ""
	}
	cp := *acc
	return &cp, nil
}

func (r *memMediaAccountRepo) Delete(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.accounts[id]; !ok {
		return ErrMediaAccountNotFound
	}
	delete(r.accounts, id)
	return nil
}

func (r *memMediaAccountRepo) CountActiveTasksByAccountIDs(_ context.Context, accountIDs []int64) (map[int64]int, error) {
	out := make(map[int64]int, len(accountIDs))
	if r.taskRepo == nil {
		return out, nil
	}
	r.taskRepo.mu.Lock()
	defer r.taskRepo.mu.Unlock()
	idSet := make(map[int64]struct{}, len(accountIDs))
	for _, id := range accountIDs {
		idSet[id] = struct{}{}
	}
	for _, t := range r.taskRepo.tasks {
		if t.MediaAccountID == nil {
			continue
		}
		if _, ok := idSet[*t.MediaAccountID]; !ok {
			continue
		}
		switch t.Status {
		case MediaTaskStatusQueued, MediaTaskStatusSubmitted, MediaTaskStatusRunning, MediaTaskStatusPersisting:
			out[*t.MediaAccountID]++
		}
	}
	return out, nil
}

func (r *memMediaAccountRepo) CountActiveTasksByAccountID(ctx context.Context, accountID int64) (int, error) {
	m, err := r.CountActiveTasksByAccountIDs(ctx, []int64{accountID})
	return m[accountID], err
}

func (r *memMediaAccountRepo) MarkUsed(_ context.Context, id int64, usedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if acc, ok := r.accounts[id]; ok {
		acc.LastUsedAt = &usedAt
	}
	return nil
}

func (r *memMediaAccountRepo) MarkErrorAndCooldown(_ context.Context, id int64, errMsg string, cooldownUntil *time.Time, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if acc, ok := r.accounts[id]; ok {
		acc.LastError = errMsg
		if cooldownUntil != nil {
			acc.TempUnschedulableUntil = cooldownUntil
			acc.TempUnschedulableReason = reason
		}
	}
	return nil
}

func newTestOSSServiceForVideo(t *testing.T) (*OSSStorageService, *httptest.Server) {
	t.Helper()
	var putCount atomic.Int32
	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			putCount.Add(1)
			w.Header().Set("ETag", `"video-etag-1"`)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(ossSrv.Close)

	settings := newTestOSSSettingRepo()
	ossSvc := NewOSSStorageService(settings, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
	ossSvc.SetHTTPClient(ossSrv.Client())
	_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:                   true,
		Region:                    "oss-cn-hangzhou",
		Bucket:                    "yingzo-video-bucket",
		AccessKeyID:               "ak-video",
		AccessKeySecret:           "sk-video",
		Endpoint:                  ossSrv.URL,
		InternalEndpoint:          ossSrv.URL,
		AccelerateEndpoint:        ossSrv.URL,
		UplinkAccelerateEnabled:   true,
		DownlinkAccelerateEnabled: true,
	})
	require.NoError(t, err)
	return ossSvc, ossSrv
}

func TestVideoCatalogAndRefPlaceholderTranslationAndValidation(t *testing.T) {
	// 1. 12 模型内置目录、切片结构与 task_type/camera_fixed/seed 规则（零 omni_reference_task_type 暴露）
	adminCat := GetMediaAccountAdminCatalog()
	require.Len(t, adminCat.Adapters, 6)
	require.Len(t, adminCat.Models, 12)

	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})

	_, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Seedance-A",
		AdapterType: VideoAdapterSeedanceOfficial,
		APIKey:      "sk-seedance-12345678",
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: VideoModelSeedance25, AllowedResolutions: []string{"720p", "1080p"}, Enabled: true},
		},
	})
	require.NoError(t, err)
	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-B",
		AdapterType: VideoAdapterMaiToken,
		APIKey:      "sk-maitoken-12345678",
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: VideoModelHappyWan, AllowedResolutions: []string{"480p", "720p"}, Enabled: true},
		},
	})
	require.NoError(t, err)

	activeModels, err := accSvc.ListActiveCatalogVideoModels(context.Background())
	require.NoError(t, err)
	require.Len(t, activeModels, 2)
	require.Equal(t, VideoModelSeedance25, activeModels[0].ID)
	require.Len(t, activeModels[0].DurationResolutionMap, 1)
	require.Equal(t, []string{"720p", "1080p"}, activeModels[0].DurationResolutionMap[0].Resolution)
	require.True(t, activeModels[0].SupportsRetake)
	require.NotEmpty(t, activeModels[0].Rules)
	require.Equal(t, "select", activeModels[0].Rules[0]["type"])
	require.Equal(t, "task_type", activeModels[0].Rules[0]["field"])
	require.Equal(t, "任务模式", activeModels[0].Rules[0]["title"])
	require.Equal(t, "auto", activeModels[0].Rules[0]["value"])
	ruleProps, ok := activeModels[0].Rules[0]["props"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, false, ruleProps["teleported"])
	rawJSON, err := json.Marshal(activeModels)
	require.NoError(t, err)
	require.NotContains(t, string(rawJSON), "omni_reference_task_type")

	// 2. {{ref N}} 翻译验证
	translated := TranslateRefPlaceholders(
		"让 {{ref 1}} 在 {{ref 2}} 里跟随 {{ref 3}} 动作，配合 {{ref 4}} 音效",
		[]any{
			map[string]any{"type": "image", "index": 0},
			map[string]any{"type": "image", "index": 1},
			map[string]any{"type": "video", "index": 0},
			map[string]any{"type": "audio", "index": 0},
		},
		2, 1, 1,
	)
	require.Equal(t, "让 @图1 在 @图2 里跟随 @视频1 动作，配合 @音频1 音效", translated)

	// 3. 严禁 asset:// 与私网 SSRF URL
	require.Error(t, ValidateMediaAssetRef("asset://ast-123456", false))
	require.Error(t, ValidateMediaAssetRef("https://127.0.0.1/secret.mp4", false))
	require.Error(t, ValidateMediaAssetRef("https://10.0.0.1/internal.png", false))
	require.Error(t, ValidateMediaAssetRef("http://example.com/insecure.png", false))
	require.NoError(t, ValidateMediaAssetRef("https://cdn.example.com/public.png", false))
	require.NoError(t, ValidateMediaAssetRef("transit/inputs/2026/12/10/1/ref.png", false))
}

func TestSeedanceOfficialAdapter_NoAssetURI_EditMode_AndTokenSettlement(t *testing.T) {
	var capturedCreate map[string]any
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("fake-seedance-mp4-bytes"))
	}))
	defer cdnSrv.Close()

	seedanceSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v3/contents/generations/tasks":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &capturedCreate)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"ultra720_test_001"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/contents/generations/tasks/ultra720_test_001":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "ultra720_test_001",
				"model":      VideoModelSeedance25,
				"status":     "succeeded",
				"resolution": "720p",
				"duration":   6,
				"ratio":      "adaptive",
				"content":    map[string]any{"video_url": cdnSrv.URL + "/result.mp4"},
				"usage": map[string]any{
					"completion_tokens": 100000,
					"total_tokens":      100000,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"doubao-seedance-2-5-260628"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer seedanceSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(seedanceSrv.Client())

	acc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:           "Seedance Official",
		AdapterType:    VideoAdapterSeedanceOfficial,
		BaseURL:        seedanceSrv.URL,
		APIKey:         "sk-seedance-test",
		RateMultiplier: 1.0,
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: VideoModelSeedance25, AllowedResolutions: []string{"720p", "1080p"}, Enabled: true},
		},
	})
	require.NoError(t, err)

	// 连通性测试（免扣费）
	probe, err := accSvc.TestByID(context.Background(), acc.ID)
	require.NoError(t, err)
	require.True(t, probe.OK)
	require.Contains(t, probe.DetectedModels, VideoModelSeedance25)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	// 通过扁平 UnifiedVideoRequest 创建 edit 模式任务（duration=-1 对 2.5 应映射为 -1 + adaptive）
	uniReq := UnifiedVideoRequest{
		Model:      VideoModelSeedance25,
		TaskType:   VideoTaskTypeEdit,
		Prompt:     "把 {{ref 1}} 里的风衣换色",
		Resolution: "720P",
		Duration:   intPtr(-1),
		Videos:     []string{"transit/inputs/2026/12/10/1/src.mp4"},
		ReferenceOrder: []any{
			map[string]any{"type": "video", "index": 0},
		},
		InputMeta: map[string]any{
			"video_count":     1,
			"video_durations": []float64{6.0},
		},
	}
	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-sd-edit-1", uniReq.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(created.TaskID, "med_"))

	// 1) 提交任务
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.NotNil(t, capturedCreate)
	require.Equal(t, "edit", capturedCreate["omni_reference_task_type"])
	require.Equal(t, "adaptive", capturedCreate["ratio"])
	require.Equal(t, float64(-1), capturedCreate["duration"])
	rawBody, _ := json.Marshal(capturedCreate)
	require.NotContains(t, string(rawBody), "asset://")
	require.Contains(t, string(rawBody), "@视频1")
	require.Contains(t, string(rawBody), "x-oss-expires=7200")

	// 2) 轮询完成并按 usage.total_tokens = 100,000 精准结算：
	// Seedance 2.5 720p 含参考视频基准价 = 42 元/M => 100,000 / 1,000,000 * 42 = 4.20 CNY
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.InDelta(t, 4.20, doneTask.ActualCost, 1e-6)
	require.InDelta(t, 95.80, holdRepo.userBalances[1], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)

	pub := ToPublicVideoTaskView(doneTask)
	require.Equal(t, "video.task", pub.Object)
	require.Equal(t, created.TaskID, pub.ID)
	require.Equal(t, MediaTaskStatusSucceeded, pub.Status)
	require.NotEmpty(t, pub.VideoURL)
	require.NotNil(t, pub.Usage)
	require.Equal(t, int64(100000), pub.Usage.TotalTokens)
	require.Equal(t, "CNY", pub.Usage.Currency)

	// 3) GET /v1/videos/:id/content 302 跳转链接
	redirectURL, err := svc.GetVideoContentRedirectURL(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Contains(t, redirectURL, "transit/outputs/")
}

func TestMaiTokenAdapter_HappyWanGuards_AndBillingSecondsSettlement(t *testing.T) {
	var capturedCreate map[string]any
	var capturedIdemKey string
	pollCount := 0

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("happywan-mp4-data"))
	}))
	defer cdnSrv.Close()

	maiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			capturedIdemKey = r.Header.Get("Idempotency-Key")
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &capturedCreate)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task_hw_001","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/task_hw_001":
			pollCount++
			w.Header().Set("Content-Type", "application/json")
			if pollCount == 1 {
				_, _ = w.Write([]byte(`{"id":"task_hw_001","status":"in_progress","progress":95}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "task_hw_001",
				"status":     "completed",
				"progress":   100,
				"resolution": "720p",
				"duration":   5,
				"metadata":   map[string]any{"url": cdnSrv.URL + "/hw.mp4"},
				"usage": map[string]any{
					"output_video_duration": 5,
					"input_video_duration":  5,
					"billing_seconds":       10,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer maiSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(maiSrv.Client())

	_, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:           "MaiToken-Main",
		AdapterType:    VideoAdapterMaiToken,
		BaseURL:        maiSrv.URL,
		APIKey:         "sk-maitoken-key",
		RateMultiplier: 1.0,
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: VideoModelHappyWan, AllowedResolutions: []string{"480p", "720p", "1080p"}, Enabled: true},
		},
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	// 无参考视频却传 adaptive + edit 模式传 duration=-1 => 必须自动安全回退 16:9 且 duration 禁止 -1（回退为 5）
	req := CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelHappyWan,
		TaskType: VideoTaskTypeEdit,
		Input: MediaTaskInput{
			Prompt:          "让 {{ref 1}} 微笑",
			InputObjectKeys: []string{"transit/inputs/2026/12/10/1/face.png"},
			ReferenceOrder:  []any{map[string]any{"type": "image", "index": 0}},
		},
		Params: map[string]any{
			"resolution": "720p",
			"ratio":      "adaptive",
			"duration":   -1,
		},
	}
	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-hw-1", req)
	require.NoError(t, err)

	// 提交检查
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.Equal(t, "idem-hw-1", capturedIdemKey)
	require.Equal(t, "16:9", capturedCreate["ratio"], "HappyWan without reference video must NOT send adaptive")
	require.Equal(t, float64(5), capturedCreate["duration"], "HappyWan must NOT send duration=-1")
	require.Nil(t, capturedCreate["referenceImages"], "MaiToken must NOT mix referenceImages with content[]")
	require.Nil(t, capturedCreate["draft"], "MaiToken must NOT send draft")

	// 未完成时 GET /content 必须返回 409 TASK_NOT_READY
	_, err = svc.GetVideoContentRedirectURL(context.Background(), 1, created.TaskID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TASK_NOT_READY")

	// 第 1 次轮询：in_progress 95% -> 归一为 running
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	midTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusRunning, ToPublicVideoTaskView(midTask).Status)
	require.Equal(t, 95, midTask.Progress)

	// 第 2 次轮询：completed，billing_seconds=10 * 0.60 CNY/s = 6.00 CNY 精准结算
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.InDelta(t, 6.00, doneTask.ActualCost, 1e-6)
	require.InDelta(t, 94.00, holdRepo.userBalances[1], 1e-6)
	pub := ToPublicVideoTaskView(doneTask)
	require.NotNil(t, pub.Usage)
	require.Equal(t, 10, pub.Usage.BillingSeconds)
}

func TestXingAPIAdapter_DataUnwrap_302StripAuth_RejectNonVideo_AndFailover(t *testing.T) {
	// 1) 独立第三方 CDN 服务器（模拟跨域 302 目标，严禁收到 Authorization 头！）
	var cdnGotAuth string
	var serveHTMLInsteadOfVideo atomic.Bool
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnGotAuth = r.Header.Get("Authorization")
		if serveHTMLInsteadOfVideo.Load() {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>error page</html>"))
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("xingapi-real-video-bytes"))
	}))
	defer cdnSrv.Close()

	// 2) XingAPI 上游：验证 data 解包、保留 videoprep_ 任务号、429 轮询不重提 POST、/content 302 跨域跳转
	var xingPostCount atomic.Int32
	var xingPollCount atomic.Int32
	var capturedXingCreate map[string]any
	xingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos/generations":
			xingPostCount.Add(1)
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &capturedXingCreate)
			w.Header().Set("Content-Type", "application/json")
			// 包装在 data 对象中并返回 task_id
			_, _ = w.Write([]byte(`{"data":{"task_id":"videoprep_abc/123","status":"queued"}}`))
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/v1/videos/videoprep_abc%2F123":
			n := xingPollCount.Add(1)
			if n == 1 {
				w.Header().Set("Retry-After", "12")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			// 完成但不返回直链，强制走 /content 端点
			_, _ = w.Write([]byte(`{"data":{"id":"videoprep_abc/123","status":"finished","duration":5,"usage":{"billing_seconds":5}}}`))
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/v1/videos/videoprep_abc%2F123/content":
			require.Equal(t, "Bearer sk-xing-secret", r.Header.Get("Authorization"))
			http.Redirect(w, r, cdnSrv.URL+"/signed-video.mp4", http.StatusFound)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"happywan"},{"id":"doubao-seedance-2-0-260128"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer xingSrv.Close()

	adapter := NewXingAPIVideoAdapter(xingSrv.Client())
	creds := VideoAccountCredentials{
		AdapterType: VideoAdapterXingAPI,
		BaseURL:     xingSrv.URL + "/v1",
		APIKey:      "sk-xing-secret",
	}

	// 测试免扣费连通性探测
	testRes, err := adapter.TestConnection(context.Background(), creds)
	require.NoError(t, err)
	require.True(t, testRes.OK)
	require.Contains(t, testRes.DetectedModels, "happywan")

	// 测试提交（首尾帧按序进 images，绝不发 seconds / aspect_ratio / audio）
	genAudio := true
	spec := &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelHappyWan,
		UpstreamModel:    VideoModelHappyWan,
		TranslatedPrompt: "smooth transition",
		Resolution:       "720p",
		Ratio:            "16:9",
		Duration:         5,
		GenerateAudio:    &genAudio,
		FirstFrameURL:    "https://cdn.example.com/first.png",
		LastFrameURL:     "https://cdn.example.com/last.png",
	}
	sub, err := adapter.Submit(context.Background(), creds, spec)
	require.NoError(t, err)
	require.Equal(t, "videoprep_abc/123", sub.UpstreamTaskID)
	require.Equal(t, []any{"https://cdn.example.com/first.png", "https://cdn.example.com/last.png"}, capturedXingCreate["images"])
	require.Nil(t, capturedXingCreate["seconds"])
	require.Nil(t, capturedXingCreate["aspect_ratio"])
	require.Nil(t, capturedXingCreate["audio"])
	require.Equal(t, true, capturedXingCreate["generate_audio"])

	// 第 1 次轮询 429：必须返回 TransientRetry 且绝不重提 POST
	p1, err := adapter.Poll(context.Background(), creds, sub.UpstreamTaskID, spec)
	require.NoError(t, err)
	require.True(t, p1.TransientRetry)
	require.Equal(t, 12, p1.RetryAfterSeconds)
	require.Equal(t, int32(1), xingPostCount.Load())

	// 第 2 次轮询 finished -> NeedsContentDownload
	p2, err := adapter.Poll(context.Background(), creds, sub.UpstreamTaskID, spec)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, p2.Status)
	require.True(t, p2.NeedsContentDownload)

	// /content 跨域 302：CDN 绝不能收到 Authorization 头！
	data, mime, err := adapter.DownloadContent(context.Background(), creds, sub.UpstreamTaskID)
	require.NoError(t, err)
	require.Equal(t, "video/mp4", mime)
	require.Equal(t, []byte("xingapi-real-video-bytes"), data)
	require.Empty(t, cdnGotAuth, "cross-origin 302 redirect MUST strip Authorization header")

	// /content 200 但返回 HTML：必须拒绝，防止存 HTML 成 MP4！
	serveHTMLInsteadOfVideo.Store(true)
	_, _, err = adapter.DownloadContent(context.Background(), creds, sub.UpstreamTaskID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "not a video binary")
}

func TestVideoAccountPool_429FailoverFromXingAPIToMaiToken_AndDeleteConflict(t *testing.T) {
	xing429Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":"rate_limit","message":"too many requests"}}`))
	}))
	defer xing429Srv.Close()

	maiOKSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/videos" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"mai_failover_999","status":"queued"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer maiOKSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(xing429Srv.Client())

	// 高优先级 XingAPI（priority=10）返回 429，低优先级 MaiToken（priority=20）接盘
	xingAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "XingAPI-Primary",
		AdapterType: VideoAdapterXingAPI,
		BaseURL:     xing429Srv.URL + "/v1",
		APIKey:      "sk-xing-p1",
		Priority:    10,
		Weight:      100,
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: VideoModelHappyWan, AllowedResolutions: []string{"720p"}, Enabled: true},
		},
	})
	require.NoError(t, err)

	maiAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-Backup",
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     maiOKSrv.URL,
		APIKey:      "sk-mai-p2",
		Priority:    20,
		Weight:      100,
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: VideoModelHappyWan, AllowedResolutions: []string{"720p"}, Enabled: true},
		},
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)

	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-failover-1", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelHappyWan,
		Input:    MediaTaskInput{Prompt: "ocean sunset"},
		Params:   map[string]any{"resolution": "720p", "duration": 5},
	})
	require.NoError(t, err)

	// 自动从 XingAPI Failover 到 MaiToken
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))

	task, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSubmitted, task.Status)
	require.NotNil(t, task.MediaAccountID)
	require.Equal(t, maiAcc.ID, *task.MediaAccountID)
	require.Equal(t, VideoAdapterMaiToken, task.AdapterType)
	require.Equal(t, "mai_failover_999", task.UpstreamTaskID)

	// 核验 XingAPI 账号已记入 last_error 并进入 60s 冷却
	updatedXing, err := accRepo.GetByID(context.Background(), xingAcc.ID)
	require.NoError(t, err)
	require.NotEmpty(t, updatedXing.LastError)
	require.NotNil(t, updatedXing.TempUnschedulableUntil)
	require.True(t, updatedXing.TempUnschedulableUntil.After(time.Now().UTC()))

	// 有在途任务的 MaiToken 账号禁止删除（返回 409 Conflict）
	err = accSvc.Delete(context.Background(), maiAcc.ID)
	require.ErrorIs(t, err, ErrMediaAccountInUse)

	// 无在途任务的 XingAPI 账号允许删除
	require.NoError(t, accSvc.Delete(context.Background(), xingAcc.ID))
}
