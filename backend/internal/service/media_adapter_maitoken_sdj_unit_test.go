//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMaiTokenSDJAdapter_DefaultBindingsAndDynamicCatalog(t *testing.T) {
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})

	acc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-SDJ-Main",
		AdapterType: VideoAdapterMaiTokenSDJ,
		APIKey:      "sk-sdj-test-key-1234",
	})
	require.NoError(t, err)
	require.Equal(t, "https://api.mai-token.com", acc.BaseURL)
	require.Len(t, acc.SupportedModels, 7)

	bindingByLogical := make(map[string]MediaAccountModelBinding, len(acc.SupportedModels))
	for _, b := range acc.SupportedModels {
		bindingByLogical[b.LogicalModel] = b
	}
	require.Equal(t, SDJUpstreamModel20, bindingByLogical[VideoModelSeedance20].UpstreamModel)
	require.Equal(t, []string{"480p", "720p", "1080p", "4k"}, bindingByLogical[VideoModelSeedance20].AllowedResolutions)
	require.Equal(t, SDJUpstreamModel20Fast, bindingByLogical[VideoModelSeedance20Fast].UpstreamModel)
	require.Equal(t, []string{"480p", "720p"}, bindingByLogical[VideoModelSeedance20Fast].AllowedResolutions)
	require.Equal(t, SDJUpstreamModel20Mini, bindingByLogical[VideoModelSeedance20Mini].UpstreamModel)
	require.Equal(t, []string{"480p", "720p"}, bindingByLogical[VideoModelSeedance20Mini].AllowedResolutions)
	require.Equal(t, SDJUpstreamModel25, bindingByLogical[VideoModelSeedance25].UpstreamModel)
	require.Equal(t, []string{"480p", "720p", "1080p", "4k"}, bindingByLogical[VideoModelSeedance25].AllowedResolutions)
	require.Equal(t, SDJUpstreamModel25Flash, bindingByLogical[VideoModelSeedance25Flash].UpstreamModel)
	require.Equal(t, []string{"480p", "720p"}, bindingByLogical[VideoModelSeedance25Flash].AllowedResolutions)
	require.Equal(t, SDJUpstreamModel26, bindingByLogical[VideoModelSeedance26].UpstreamModel)
	require.Equal(t, []string{"720p", "1080p", "4k"}, bindingByLogical[VideoModelSeedance26].AllowedResolutions)
	require.Equal(t, SDJUpstreamModel26Flash, bindingByLogical[VideoModelSeedance26Flash].UpstreamModel)
	require.Equal(t, []string{"480p", "720p", "1080p"}, bindingByLogical[VideoModelSeedance26Flash].AllowedResolutions)

	// 别名映射校验（sdj-2.6 / seedance-2-6 / sdj-2.6-flash 等）
	for _, alias := range []string{"seedance-2.6", "seedance-2-6", "doubao-seedance-2.6", "sdj-2.6"} {
		up, ok := DefaultSDJUpstreamModelForLogical(alias)
		require.True(t, ok, "alias=%s", alias)
		require.Equal(t, SDJUpstreamModel26, up)
		res, ok := DefaultSDJResolutionsForLogical(alias)
		require.True(t, ok)
		require.Equal(t, []string{"720p", "1080p", "4k"}, res)
	}
	for _, alias := range []string{"seedance-2.6-flash", "seedance-2-6-flash", "doubao-seedance-2.6-flash", "sdj-2.6-flash"} {
		up, ok := DefaultSDJUpstreamModelForLogical(alias)
		require.True(t, ok, "alias=%s", alias)
		require.Equal(t, SDJUpstreamModel26Flash, up)
		res, ok := DefaultSDJResolutionsForLogical(alias)
		require.True(t, ok)
		require.Equal(t, []string{"480p", "720p", "1080p"}, res)
	}

	// 下游脱敏目录仍保持标准 Seedance 逻辑模型名，2.5 Flash 动态收敛为 480p/720p，2.6 系列不含 adaptive 且带正确素材上限
	activeModels, err := accSvc.ListActiveCatalogVideoModels(context.Background())
	require.NoError(t, err)
	require.Len(t, activeModels, 7)
	modelByID := make(map[string]CatalogMediaModel, len(activeModels))
	for _, m := range activeModels {
		modelByID[m.ID] = m
	}
	require.Contains(t, modelByID, VideoModelSeedance20)
	require.Contains(t, modelByID, VideoModelSeedance20Fast)
	require.Contains(t, modelByID, VideoModelSeedance20Mini)
	require.Contains(t, modelByID, VideoModelSeedance25)
	require.Contains(t, modelByID, VideoModelSeedance25Flash)
	require.Contains(t, modelByID, VideoModelSeedance26)
	require.Contains(t, modelByID, VideoModelSeedance26Flash)
	require.Equal(t, []string{"480p", "720p"}, modelByID[VideoModelSeedance25Flash].DurationResolutionMap[0].Resolution)
	require.Equal(t, []string{"480p", "720p", "1080p", "4k"}, modelByID[VideoModelSeedance25].DurationResolutionMap[0].Resolution)

	m26 := modelByID[VideoModelSeedance26]
	require.Equal(t, []string{"720p", "1080p", "4k"}, m26.DurationResolutionMap[0].Resolution)
	require.Equal(t, []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"}, m26.DurationResolutionMap[0].Ratio)
	require.NotContains(t, m26.DurationResolutionMap[0].Ratio, "adaptive")
	require.Equal(t, 4, m26.DurationResolutionMap[0].Duration[0])
	require.Equal(t, 30, m26.DurationResolutionMap[0].Duration[len(m26.DurationResolutionMap[0].Duration)-1])
	require.True(t, m26.SupportsRetake)
	require.False(t, m26.SupportsDraftMode)
	m26Modes, ok := m26.Mode.([]any)
	require.True(t, ok)
	require.Len(t, m26Modes, 4)
	require.Equal(t, []string{"imageReference:30", "videoReference:10", "audioReference:10"}, m26Modes[3])

	m26Flash := modelByID[VideoModelSeedance26Flash]
	require.Equal(t, []string{"480p", "720p", "1080p"}, m26Flash.DurationResolutionMap[0].Resolution)
	require.Equal(t, []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"}, m26Flash.DurationResolutionMap[0].Ratio)
	require.NotContains(t, m26Flash.DurationResolutionMap[0].Ratio, "adaptive")
	require.Equal(t, 4, m26Flash.DurationResolutionMap[0].Duration[0])
	require.Equal(t, 30, m26Flash.DurationResolutionMap[0].Duration[len(m26Flash.DurationResolutionMap[0].Duration)-1])
	require.True(t, m26Flash.SupportsRetake)
	require.False(t, m26Flash.SupportsDraftMode)
	m26FlashModes, ok := m26Flash.Mode.([]any)
	require.True(t, ok)
	require.Len(t, m26FlashModes, 4)
	require.Equal(t, []string{"imageReference:10", "videoReference:5", "audioReference:5"}, m26FlashModes[3])
}

func TestMaiTokenSDJAdapter_EndToEnd_Seedance25_4K_Edit_AndSettlement(t *testing.T) {
	var capturedCreate map[string]any
	var capturedIdemKey string
	pollCount := 0

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("fake-sdj-25-4k-mp4"))
	}))
	defer cdnSrv.Close()

	sdjSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			require.Equal(t, "Bearer sk-sdj-live", r.Header.Get("Authorization"))
			capturedIdemKey = r.Header.Get("Idempotency-Key")
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &capturedCreate)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task_sdj_25_001","task_id":"task_sdj_25_001","object":"video","model":"sdj-2.5","status":"queued","progress":0}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/task_sdj_25_001":
			pollCount++
			w.Header().Set("Content-Type", "application/json")
			if pollCount == 1 {
				_, _ = w.Write([]byte(`{"id":"task_sdj_25_001","object":"video","model":"sdj-2.5","status":"in_progress","progress":95}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":           "task_sdj_25_001",
				"object":       "video",
				"model":        "sdj-2.5",
				"status":       "completed",
				"progress":     100,
				"seconds":      "6",
				"video_url":    cdnSrv.URL + "/sdj-25.mp4",
				"jm_video_url": cdnSrv.URL + "/sdj-25-jm.mp4",
				"usage": map[string]any{
					"output_video_duration": 6,
					"billing_seconds":       6,
					"seconds":               6,
					"video_count":           1,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"sdj-2.5"},{"id":"sdj-2.5-flash"},{"id":"sdj-2.0"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer sdjSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(sdjSrv.Client())

	acc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:           "MaiToken-SDJ",
		AdapterType:    VideoAdapterMaiTokenSDJ,
		BaseURL:        sdjSrv.URL,
		APIKey:         "sk-sdj-live",
		RateMultiplier: 1.0,
	})
	require.NoError(t, err)

	// 连通性测试
	probe, err := accSvc.TestByID(context.Background(), acc.ID)
	require.NoError(t, err)
	require.True(t, probe.OK)
	require.Contains(t, probe.DetectedModels, SDJUpstreamModel25)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	camFixed := true
	genAudio := true
	seedVal := int64(42)
	uniReq := UnifiedVideoRequest{
		Model:         VideoModelSeedance25,
		TaskType:      VideoTaskTypeEdit,
		Prompt:        "将 {{ref 1}} 中人物外套改为红色风衣",
		Resolution:    "4K",
		Ratio:         "adaptive",
		Duration:      intPtr(-1),
		GenerateAudio: &genAudio,
		CameraFixed:   &camFixed,
		Seed:          &seedVal,
		Videos:        []string{"transit/inputs/2026/12/17/1/clip.mp4"},
		ReferenceOrder: []any{
			map[string]any{"type": "video", "index": 0},
		},
		InputMeta: map[string]any{
			"video_count":     1,
			"video_durations": []float64{6.0},
		},
	}

	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-sdj-25-1", uniReq.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.Equal(t, VideoModelSeedance25, created.Model)

	// 1) 提交至上游 sdj-2.5
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.NotNil(t, capturedCreate)
	require.Equal(t, "idem-sdj-25-1", capturedIdemKey)
	require.Equal(t, SDJUpstreamModel25, capturedCreate["model"])
	require.Equal(t, "4k", capturedCreate["resolution"], "sdj-2.5 must preserve 4k resolution without downgrading")
	require.Equal(t, "edit", capturedCreate["omni_reference_task_type"])
	require.Equal(t, "adaptive", capturedCreate["ratio"])
	require.Equal(t, float64(-1), capturedCreate["duration"])
	require.Equal(t, true, capturedCreate["generate_audio"])
	require.Equal(t, true, capturedCreate["camera_fixed"])
	require.Equal(t, float64(42), capturedCreate["seed"])
	require.Nil(t, capturedCreate["referenceImages"])
	require.Nil(t, capturedCreate["draft"])
	rawBody, _ := json.Marshal(capturedCreate)
	require.Contains(t, string(rawBody), "@视频1")
	require.NotContains(t, string(rawBody), "asset://")

	// 2) 第 1 次轮询：in_progress 95% -> 对外归一 running
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	midTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusRunning, ToPublicVideoTaskView(midTask).Status)
	require.Equal(t, 95, midTask.Progress)

	// 3) 第 2 次轮询：完成并落盘 OSS，下游模型名和协议完全脱敏不变
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.Equal(t, VideoModelSeedance25, doneTask.Model)
	require.Equal(t, SDJUpstreamModel25, doneTask.UpstreamModel)
	require.Greater(t, doneTask.ActualCost, 0.0)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)

	pub := ToPublicVideoTaskView(doneTask)
	require.Equal(t, VideoModelSeedance25, pub.Model)
	require.Equal(t, MediaTaskStatusSucceeded, pub.Status)
	require.NotEmpty(t, pub.VideoURL)
	require.NotContains(t, pub.VideoURL, "mai-token")
}

func TestMaiTokenSDJAdapter_ModelSpecificGuards_AndContentFallback(t *testing.T) {
	var capturedBodies []map[string]any
	var cdnGotAuth string

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnGotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("sdj-content-fallback-mp4"))
	}))
	defer cdnSrv.Close()

	sdjSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			raw, _ := io.ReadAll(r.Body)
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			capturedBodies = append(capturedBodies, m)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task_sdj_guard_1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/task_sdj_guard_1":
			w.Header().Set("Content-Type", "application/json")
			// 仅返回 jm_video_url 缺失 video_url，或测试降级走 /content
			_, _ = w.Write([]byte(`{"id":"task_sdj_guard_1","status":"completed","progress":100,"seconds":"5","jm_video_url":"` + cdnSrv.URL + `/jm.mp4","usage":{"output_video_duration":5,"billing_seconds":5}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/task_sdj_content_only":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task_sdj_content_only","status":"completed","progress":100,"seconds":"5"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/task_sdj_content_only/content":
			require.Equal(t, "Bearer sk-sdj-secret", r.Header.Get("Authorization"))
			http.Redirect(w, r, cdnSrv.URL+"/redirected.mp4", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer sdjSrv.Close()

	adapter := NewMaiTokenSDJVideoAdapter(sdjSrv.Client())
	creds := VideoAccountCredentials{
		AdapterType: VideoAdapterMaiTokenSDJ,
		BaseURL:     sdjSrv.URL + "/v1/videos",
		APIKey:      "sk-sdj-secret",
	}

	// 1. sdj-2.0-mini 携带参考视频传 duration=4 -> 自动钳位为 5；严禁发 omni_reference_task_type
	_, err := adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance20Mini,
		UpstreamModel:    VideoModelSeedance20Mini, // 验证即使传入逻辑名也自动映射为 sdj-2.0-mini
		TaskType:         VideoTaskTypeReference,
		TranslatedPrompt: "参考 @视频1 运镜",
		Resolution:       "720p",
		Ratio:            "adaptive",
		Duration:         4,
		DurationExplicit: true,
		VideoURLs:        []string{"https://cdn.example.com/ref.mp4"},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 1)
	require.Equal(t, SDJUpstreamModel20Mini, capturedBodies[0]["model"])
	require.Equal(t, float64(5), capturedBodies[0]["duration"], "sdj-2.0-mini with reference video requires duration >= 5")
	require.Equal(t, "adaptive", capturedBodies[0]["ratio"])
	require.Nil(t, capturedBodies[0]["omni_reference_task_type"], "sdj-2.0-mini must never send omni_reference_task_type")

	// 2. sdj-2.0-fast 首尾帧 + ratio=adaptive + 不带参考视频传 duration=-1 -> 映射 sdj-2.0-fast，安全回退 duration=5，保留 adaptive
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance20Fast,
		UpstreamModel:    "",
		TaskType:         VideoTaskTypeAuto,
		TranslatedPrompt: "首尾帧过渡",
		Resolution:       "480p",
		Ratio:            "adaptive",
		Duration:         -1,
		FirstFrameURL:    "https://cdn.example.com/first.png",
		LastFrameURL:     "https://cdn.example.com/last.png",
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 2)
	require.Equal(t, SDJUpstreamModel20Fast, capturedBodies[1]["model"])
	require.Equal(t, float64(5), capturedBodies[1]["duration"], "without reference video duration must not be -1")
	require.Equal(t, "adaptive", capturedBodies[1]["ratio"], "SDJ supports adaptive ratio on first/last frame")
	require.Nil(t, capturedBodies[1]["omni_reference_task_type"])

	// 3. sdj-2.0 支持 4k 且不发 omni_reference_task_type
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance20,
		UpstreamModel:    SDJUpstreamModel20,
		TaskType:         VideoTaskTypeAuto,
		TranslatedPrompt: "4K 航拍",
		Resolution:       "4k",
		Ratio:            "16:9",
		Duration:         10,
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 3)
	require.Equal(t, SDJUpstreamModel20, capturedBodies[2]["model"])
	require.Equal(t, "4k", capturedBodies[2]["resolution"])
	require.Nil(t, capturedBodies[2]["omni_reference_task_type"])

	// 4. sdj-2.5-flash 支持 edit 并透传显式 ratio="9:16"，但拒绝 extend（可 Failover 且不冷却账号）
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance25Flash,
		UpstreamModel:    SDJUpstreamModel25Flash,
		TaskType:         VideoTaskTypeEdit,
		TranslatedPrompt: "修改 @视频1 夜景",
		Resolution:       "720p",
		Ratio:            "9:16",
		Duration:         8,
		DurationExplicit: true,
		VideoURLs:        []string{"https://cdn.example.com/clip.mp4"},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 4)
	require.Equal(t, SDJUpstreamModel25Flash, capturedBodies[3]["model"])
	require.Equal(t, "edit", capturedBodies[3]["omni_reference_task_type"])
	require.Equal(t, "9:16", capturedBodies[3]["ratio"])
	require.Equal(t, float64(8), capturedBodies[3]["duration"])

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance25Flash,
		UpstreamModel:    SDJUpstreamModel25Flash,
		TaskType:         VideoTaskTypeExtend,
		TranslatedPrompt: "延长 @视频1",
		Resolution:       "720p",
		Duration:         5,
		VideoURLs:        []string{"https://cdn.example.com/clip.mp4"},
	})
	var upErr *UpstreamVideoError
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, http.StatusBadRequest, upErr.HTTPStatus)
	require.True(t, upErr.ShouldFailover)
	require.False(t, upErr.ShouldCooldown)

	// 5. sdj-2.5-flash 收到 1080p 时拒绝并允许透明 Failover
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance25Flash,
		UpstreamModel:    SDJUpstreamModel25Flash,
		TranslatedPrompt: "高清测试",
		Resolution:       "1080p",
		Duration:         5,
	})
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, "SDJ_UNSUPPORTED_RESOLUTION", upErr.Code)
	require.True(t, upErr.ShouldFailover)
	require.False(t, upErr.ShouldCooldown)

	// 6. Poll 兜底 jm_video_url 与 /content 跨域 302 剥离 Authorization
	poll1, err := adapter.Poll(context.Background(), creds, "task_sdj_guard_1", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, poll1.Status)
	require.Len(t, poll1.Outputs, 1)
	require.Equal(t, cdnSrv.URL+"/jm.mp4", poll1.Outputs[0].SourceURL)

	poll2, err := adapter.Poll(context.Background(), creds, "task_sdj_content_only", nil)
	require.NoError(t, err)
	require.True(t, poll2.NeedsContentDownload)

	data, mime, err := adapter.DownloadContent(context.Background(), creds, "task_sdj_content_only")
	require.NoError(t, err)
	require.Equal(t, "video/mp4", mime)
	require.Equal(t, []byte("sdj-content-fallback-mp4"), data)
	require.Empty(t, cdnGotAuth, "cross-origin redirect must strip Authorization header")
}

func TestVideoAccountPool_Seedance25Flash_ExtendFailoverFromSDJToOfficial(t *testing.T) {
	var sdjPostCount atomic.Int32
	var officialCaptured map[string]any

	sdjSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sdjPostCount.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer sdjSrv.Close()

	officialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v3/contents/generations/tasks" {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &officialCaptured)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"official_extend_001"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer officialSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(officialSrv.Client())

	// 高优先级 MaiToken SDJ（priority=10），低优先级 Seedance Official（priority=20）
	sdjAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-SDJ-P1",
		AdapterType: VideoAdapterMaiTokenSDJ,
		BaseURL:     sdjSrv.URL,
		APIKey:      "sk-sdj-p1",
		Priority:    10,
	})
	require.NoError(t, err)

	officialAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Seedance-Official-P2",
		AdapterType: VideoAdapterSeedanceOfficial,
		BaseURL:     officialSrv.URL,
		APIKey:      "sk-off-p2",
		Priority:    20,
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetAllowLoopbackURLsForTest(true)

	// 场景 A：2.5 Flash 请求 720p + extend -> SDJ 识别不支持 extend 且不发起多余请求、不冷却账号，平滑 Failover 到 Official
	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-sdj-ext-1", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance25Flash,
		TaskType: VideoTaskTypeExtend,
		Input: MediaTaskInput{
			Prompt:     "延续 {{ref 1}} 镜头",
			VideosKeys: []string{"transit/inputs/2026/12/17/1/src.mp4"},
		},
		Params: map[string]any{"resolution": "720p", "duration": 6},
	})
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))

	task, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSubmitted, task.Status)
	require.NotNil(t, task.MediaAccountID)
	require.Equal(t, officialAcc.ID, *task.MediaAccountID)
	require.Equal(t, VideoAdapterSeedanceOfficial, task.AdapterType)
	require.Equal(t, "extend", officialCaptured["omni_reference_task_type"])
	require.Equal(t, int32(0), sdjPostCount.Load(), "SDJ adapter should reject unsupported extend before hitting upstream HTTP")

	// 健康 SDJ 账号未被污染 last_error 或进入冷却
	refreshedSDJ, err := accRepo.GetByID(context.Background(), sdjAcc.ID)
	require.NoError(t, err)
	require.Empty(t, refreshedSDJ.LastError)
	require.Nil(t, refreshedSDJ.TempUnschedulableUntil)

	// 场景 B：2.5 Flash 请求 1080p -> 调度器凭 AllowedResolutions 直接过滤掉 SDJ，只选 Official
	cands, err := accSvc.SelectCandidates(context.Background(), VideoModelSeedance25Flash, "1080p")
	require.NoError(t, err)
	require.Len(t, cands, 1)
	require.Equal(t, officialAcc.ID, cands[0].Account.ID)

	// 场景 C：2.5 Flash 请求 720p -> SDJ 优先于 Official
	cands720, err := accSvc.SelectCandidates(context.Background(), VideoModelSeedance25Flash, "720p")
	require.NoError(t, err)
	require.Len(t, cands720, 2)
	require.Equal(t, sdjAcc.ID, cands720[0].Account.ID)
	require.Equal(t, officialAcc.ID, cands720[1].Account.ID)
	require.True(t, strings.EqualFold(SDJUpstreamModel25Flash, cands720[0].UpstreamModel))
}

func makeRepeatedStrings(val string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = val
	}
	return out
}

func TestMaiTokenSDJAdapter_Seedance26_ValidationRules(t *testing.T) {
	// 1. 分辨率校验：2.6 拒绝 480p/2k，放行 720p/1080p/4k；2.6-flash 拒绝 480p/2k/4k，放行 720p/1080p
	for _, badRes := range []string{"480p", "2k"} {
		err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelSeedance26,
			Input:    MediaTaskInput{Prompt: "paper plane"},
			Params:   map[string]any{"resolution": badRes, "duration": 5, "ratio": "16:9"},
		}, false)
		require.Error(t, err, "2.6 must reject resolution %s", badRes)
		require.Contains(t, err.Error(), "INVALID_RESOLUTION")
	}
	for _, okRes := range []string{"720p", "1080p", "4k", "4K"} {
		err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelSeedance26,
			Input:    MediaTaskInput{Prompt: "paper plane"},
			Params:   map[string]any{"resolution": okRes, "duration": 5, "ratio": "16:9"},
		}, false)
		require.NoError(t, err, "2.6 must accept resolution %s", okRes)
	}
	for _, badRes := range []string{"2k", "4k", "4K"} {
		err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelSeedance26Flash,
			Input:    MediaTaskInput{Prompt: "paper plane"},
			Params:   map[string]any{"resolution": badRes, "duration": 5, "ratio": "16:9"},
		}, false)
		require.Error(t, err, "2.6-flash must reject resolution %s", badRes)
		require.Contains(t, err.Error(), "INVALID_RESOLUTION")
	}
	for _, okRes := range []string{"480p", "480P", "720p", "1080p"} {
		err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelSeedance26Flash,
			Input:    MediaTaskInput{Prompt: "paper plane"},
			Params:   map[string]any{"resolution": okRes, "duration": 5, "ratio": "16:9"},
		}, false)
		require.NoError(t, err, "2.6-flash must accept resolution %s", okRes)
	}

	// 2. 画幅比例校验：2.6 / 2.6-flash 拒绝 adaptive / auto / 非法比例，放行 6 种标准比例与省略；2.5 仍放行 adaptive / auto
	for _, modelID := range []string{VideoModelSeedance26, VideoModelSeedance26Flash} {
		for _, badRatio := range []string{"adaptive", "auto", "AUTO", "4:5", "2:3"} {
			err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
				Modality: MediaModalityVideo,
				Model:    modelID,
				Input:    MediaTaskInput{Prompt: "paper plane"},
				Params:   map[string]any{"resolution": "720p", "ratio": badRatio},
			}, false)
			require.Error(t, err, "%s must reject ratio %s", modelID, badRatio)
			require.Contains(t, err.Error(), "INVALID_RATIO")

			errAspect := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
				Modality: MediaModalityVideo,
				Model:    modelID,
				Input:    MediaTaskInput{Prompt: "paper plane"},
				Params:   map[string]any{"resolution": "720p", "aspect_ratio": badRatio},
			}, false)
			require.Error(t, errAspect, "%s must reject aspect_ratio %s", modelID, badRatio)
			require.Contains(t, errAspect.Error(), "INVALID_RATIO")
		}
		for _, okRatio := range []string{"", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16"} {
			err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
				Modality: MediaModalityVideo,
				Model:    modelID,
				Input:    MediaTaskInput{Prompt: "paper plane"},
				Params:   map[string]any{"resolution": "720p", "ratio": okRatio},
			}, false)
			require.NoError(t, err, "%s must accept ratio %q", modelID, okRatio)
		}
	}
	for _, okAdaptive := range []string{"adaptive", "auto"} {
		err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelSeedance25,
			Input:    MediaTaskInput{Prompt: "paper plane"},
			Params:   map[string]any{"resolution": "720p", "ratio": okAdaptive},
		}, false)
		require.NoError(t, err, "2.5 must still accept ratio %s", okAdaptive)
	}

	// 3. 不支持 draft 样片模式 / draft_task_id
	for _, modelID := range []string{VideoModelSeedance26, VideoModelSeedance26Flash} {
		err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    modelID,
			Input:    MediaTaskInput{Prompt: "draft test"},
			Params:   map[string]any{"resolution": "720p", "draft": true},
		}, false)
		require.Error(t, err)
		require.Contains(t, err.Error(), "DRAFT_MODE_NOT_SUPPORTED")

		errUpgrade := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    modelID,
			Params:   map[string]any{"resolution": "1080p", "draft_task_id": "med_draft_001"},
		}, false)
		require.Error(t, errUpgrade)
		require.Contains(t, errUpgrade.Error(), "DRAFT_MODE_NOT_SUPPORTED")
	}

	// 4. 单独传尾帧、首尾帧与参考素材互斥、extend 缺参考视频、时长 4..30 边界
	err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance26,
		Input:    MediaTaskInput{Prompt: "only last frame", LastFrameKey: "transit/inputs/2026/12/18/1/end.jpg"},
		Params:   map[string]any{"resolution": "720p"},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "FIRST_FRAME_REQUIRED")

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance26,
		Input: MediaTaskInput{
			Prompt:          "conflict",
			FirstFrameKey:   "transit/inputs/2026/12/18/1/start.jpg",
			InputObjectKeys: []string{"transit/inputs/2026/12/18/1/ref.jpg"},
		},
		Params: map[string]any{"resolution": "720p"},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "CONFLICTING_FRAME_AND_REFERENCES")

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance26Flash,
		TaskType: VideoTaskTypeExtend,
		Input:    MediaTaskInput{Prompt: "extend without video"},
		Params:   map[string]any{"resolution": "720p", "duration": 4},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "REFERENCE_VIDEO_REQUIRED")

	for _, badDur := range []int{-1, 0, 3, 31} {
		err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelSeedance26,
			Input:    MediaTaskInput{Prompt: "duration guard"},
			Params:   map[string]any{"resolution": "720p", "duration": badDur},
		}, false)
		require.Error(t, err, "duration=%d must be rejected", badDur)
		require.Contains(t, err.Error(), "INVALID_DURATION")
	}
	for _, okDur := range []int{4, 5, 30} {
		err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelSeedance26,
			Input:    MediaTaskInput{Prompt: "duration ok"},
			Params:   map[string]any{"resolution": "720p", "duration": okDur},
		}, false)
		require.NoError(t, err, "duration=%d must be accepted", okDur)
	}

	// 5. 参考素材单类上限与总数上限校验
	imgKey := "transit/inputs/2026/12/18/1/img.jpg"
	vidKey := "transit/inputs/2026/12/18/1/vid.mp4"
	audKey := "transit/inputs/2026/12/18/1/aud.mp3"

	// 2.6: 30图 + 10视频 + 10音频 = 50 放行；超过单类上限拒绝
	require.NoError(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance26,
		Input: MediaTaskInput{
			Prompt:          "max refs 2.6",
			InputObjectKeys: makeRepeatedStrings(imgKey, 30),
			VideosKeys:      makeRepeatedStrings(vidKey, 10),
			AudiosKeys:      makeRepeatedStrings(audKey, 10),
		},
		Params: map[string]any{"resolution": "720p", "duration": 5},
	}, false))
	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance26,
		Input:    MediaTaskInput{Prompt: "too many images", InputObjectKeys: makeRepeatedStrings(imgKey, 31)},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TOO_MANY_REFERENCE_IMAGES")

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance26,
		Input:    MediaTaskInput{Prompt: "too many videos", VideosKeys: makeRepeatedStrings(vidKey, 11)},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TOO_MANY_REFERENCE_VIDEOS")

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance26,
		Input:    MediaTaskInput{Prompt: "too many audios", InputObjectKeys: []string{imgKey}, AudiosKeys: makeRepeatedStrings(audKey, 11)},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TOO_MANY_REFERENCE_AUDIOS")

	// 2.6-flash: 10图 + 5视频 + 5音频 = 20 放行；超过单类上限拒绝
	require.NoError(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance26Flash,
		Input: MediaTaskInput{
			Prompt:          "max refs 2.6-flash",
			InputObjectKeys: makeRepeatedStrings(imgKey, 10),
			VideosKeys:      makeRepeatedStrings(vidKey, 5),
			AudiosKeys:      makeRepeatedStrings(audKey, 5),
		},
		Params: map[string]any{"resolution": "720p", "duration": 5},
	}, false))
	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance26Flash,
		Input:    MediaTaskInput{Prompt: "too many images flash", InputObjectKeys: makeRepeatedStrings(imgKey, 11)},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TOO_MANY_REFERENCE_IMAGES")

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance26Flash,
		Input:    MediaTaskInput{Prompt: "too many videos flash", VideosKeys: makeRepeatedStrings(vidKey, 6)},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TOO_MANY_REFERENCE_VIDEOS")

	// 专门验证 MaxTotalRefs 总数超限分支返回 TOO_MANY_REFERENCE_ASSETS
	const testTotalCapModel = "test-seedance-total-cap-guard"
	builtinVideoModelMap[testTotalCapModel] = BuiltinVideoModelSpec{
		ID:           testTotalCapModel,
		MinDuration:  4,
		MaxDuration:  30,
		Resolutions:  []string{"720p"},
		Ratios:       noAdaptiveVideoRatios,
		MaxRefImages: 5,
		MaxRefVideos: 5,
		MaxRefAudios: 5,
		MaxTotalRefs: 6,
	}
	defer delete(builtinVideoModelMap, testTotalCapModel)

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    testTotalCapModel,
		Input: MediaTaskInput{
			Prompt:          "total cap exceeded",
			InputObjectKeys: makeRepeatedStrings(imgKey, 4),
			VideosKeys:      makeRepeatedStrings(vidKey, 3),
		},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TOO_MANY_REFERENCE_ASSETS")
}

func TestMaiTokenSDJAdapter_Seedance26_SubmitPayloadsAndGuards(t *testing.T) {
	var capturedBodies []map[string]any
	sdjSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/videos" {
			raw, _ := io.ReadAll(r.Body)
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			capturedBodies = append(capturedBodies, m)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task_sdj_26_ok","status":"queued"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer sdjSrv.Close()

	adapter := NewMaiTokenSDJVideoAdapter(sdjSrv.Client())
	creds := VideoAccountCredentials{
		AdapterType: VideoAdapterMaiTokenSDJ,
		BaseURL:     sdjSrv.URL,
		APIKey:      "sk-sdj-26-secret",
	}

	// 1. sdj-2.6 reference 模式：带图/视频/音频参考 -> 发送 omni_reference_task_type="reference"，绝不发 draft/referenceImages/asset://
	_, err := adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance26,
		UpstreamModel:    "",
		TaskType:         VideoTaskTypeReference,
		TranslatedPrompt: "沿用 @图1 造型，参考 @视频1 运镜，配合 @音频1 剪辑",
		Resolution:       "4k",
		Ratio:            "21:9",
		Duration:         10,
		DurationExplicit: true,
		Draft:            true, // 即使强行设置，SDJ 也绝不发送 draft
		ImageURLs:        []string{"https://cdn.example.com/ref.jpg"},
		VideoURLs:        []string{"https://cdn.example.com/motion.mp4"},
		AudioURLs:        []string{"https://cdn.example.com/bgm.mp3"},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 1)
	b0 := capturedBodies[0]
	require.Equal(t, SDJUpstreamModel26, b0["model"])
	require.Equal(t, "reference", b0["omni_reference_task_type"])
	require.Equal(t, "4k", b0["resolution"])
	require.Equal(t, "21:9", b0["ratio"])
	require.Equal(t, float64(10), b0["duration"])
	require.Nil(t, b0["draft"])
	require.Nil(t, b0["referenceImages"])
	raw0, _ := json.Marshal(b0)
	require.NotContains(t, string(raw0), "asset://")
	require.Contains(t, string(raw0), `"role":"reference_image"`)
	require.Contains(t, string(raw0), `"role":"reference_video"`)
	require.Contains(t, string(raw0), `"role":"reference_audio"`)

	// 2. sdj-2.6 reference 模式但无任何参考素材 -> 不发送 omni_reference_task_type
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance26,
		UpstreamModel:    SDJUpstreamModel26,
		TaskType:         VideoTaskTypeReference,
		TranslatedPrompt: "纯文生",
		Resolution:       "720p",
		Ratio:            "",
		Duration:         5,
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 2)
	require.Nil(t, capturedBodies[1]["omni_reference_task_type"])
	require.Equal(t, "16:9", capturedBodies[1]["ratio"], "omitted ratio on 2.6 defaults to 16:9")

	// 3. sdj-2.6 edit 模式：duration=-1 + 未传 ratio + 有 InputVideoDurations/InputMeta -> 绝不发 -1 和 adaptive，改用四舍五入时长与近邻比例
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:        VideoModelSeedance26,
		UpstreamModel:       SDJUpstreamModel26,
		TaskType:            VideoTaskTypeEdit,
		TranslatedPrompt:    "将晴天背景改为雨夜赛博霓虹街头",
		Resolution:          "1080p",
		Ratio:               "",
		Duration:            -1,
		VideoURLs:           []string{"https://cdn.example.com/source.mp4"},
		InputVideoDurations: []float64{8.6},
		InputMeta:           map[string]any{"width": 1080, "height": 1920},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 3)
	b2 := capturedBodies[2]
	require.Equal(t, SDJUpstreamModel26, b2["model"])
	require.Equal(t, "edit", b2["omni_reference_task_type"])
	require.Equal(t, float64(9), b2["duration"], "2.6 must never send -1; rounds InputVideoDurations[0]")
	require.Equal(t, "9:16", b2["ratio"], "2.6 edit without ratio must infer nearest ratio from InputMeta, never adaptive")
	require.Nil(t, b2["draft"])

	// 4. sdj-2.6 edit 模式：duration=-1 无 InputVideoDurations 且无 InputMeta -> 回退 5 秒与 16:9；过长/过短输入时长钳位到 [4, 30]
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance26,
		UpstreamModel:    SDJUpstreamModel26,
		TaskType:         VideoTaskTypeEdit,
		TranslatedPrompt: "fallback edit",
		Resolution:       "720p",
		Duration:         -1,
		VideoURLs:        []string{"https://cdn.example.com/source.mp4"},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 4)
	require.Equal(t, float64(5), capturedBodies[3]["duration"])
	require.Equal(t, "16:9", capturedBodies[3]["ratio"])

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:        VideoModelSeedance26,
		UpstreamModel:       SDJUpstreamModel26,
		TaskType:            VideoTaskTypeEdit,
		TranslatedPrompt:    "clamp max",
		Resolution:          "720p",
		Duration:            0,
		VideoURLs:           []string{"https://cdn.example.com/long.mp4"},
		InputVideoDurations: []float64{45.0},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 5)
	require.Equal(t, float64(30), capturedBodies[4]["duration"])

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:        VideoModelSeedance26,
		UpstreamModel:       SDJUpstreamModel26,
		TaskType:            VideoTaskTypeEdit,
		TranslatedPrompt:    "clamp min",
		Resolution:          "720p",
		Duration:            0,
		VideoURLs:           []string{"https://cdn.example.com/short.mp4"},
		InputVideoDurations: []float64{2.0},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 6)
	require.Equal(t, float64(4), capturedBodies[5]["duration"])

	// 5. sdj-2.6-flash 支持 extend 与 edit，且 extend 未传 ratio 时绝不发 adaptive
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance26Flash,
		UpstreamModel:    "",
		TaskType:         VideoTaskTypeExtend,
		TranslatedPrompt: "继续滑翔穿过云层",
		Resolution:       "1080p",
		Ratio:            "",
		Duration:         4,
		DurationExplicit: true,
		VideoURLs:        []string{"https://cdn.example.com/flight.mp4"},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 7)
	require.Equal(t, SDJUpstreamModel26Flash, capturedBodies[6]["model"])
	require.Equal(t, "extend", capturedBodies[6]["omni_reference_task_type"])
	require.Equal(t, "1080p", capturedBodies[6]["resolution"])
	require.Equal(t, float64(4), capturedBodies[6]["duration"])
	require.Equal(t, "16:9", capturedBodies[6]["ratio"], "2.6-flash extend must never send adaptive")

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance26Flash,
		UpstreamModel:    SDJUpstreamModel26Flash,
		TaskType:         VideoTaskTypeEdit,
		TranslatedPrompt: "替换成夜景",
		Resolution:       "720p",
		Ratio:            "4:3",
		Duration:         6,
		VideoURLs:        []string{"https://cdn.example.com/src.mp4"},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 8)
	require.Equal(t, "edit", capturedBodies[7]["omni_reference_task_type"])
	require.Equal(t, "4:3", capturedBodies[7]["ratio"])

	// 5b. sdj-2.6-flash 支持 480p（自动归一化小写 480p，绝不混发 draft / generate_audio / seed）
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance26Flash,
		UpstreamModel:    "",
		TranslatedPrompt: "快节奏都市霓虹延时",
		Resolution:       "480P",
		Ratio:            "16:9",
		Duration:         5,
		DurationExplicit: true,
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 9)
	require.Equal(t, SDJUpstreamModel26Flash, capturedBodies[8]["model"])
	require.Equal(t, "480p", capturedBodies[8]["resolution"])
	require.Equal(t, "16:9", capturedBodies[8]["ratio"])
	require.Equal(t, float64(5), capturedBodies[8]["duration"])
	require.Nil(t, capturedBodies[8]["draft"])
	require.Nil(t, capturedBodies[8]["generate_audio"])
	require.Nil(t, capturedBodies[8]["seed"])

	// 6. 适配器层防护：2.6 / 2.6-flash 传入 adaptive / auto / 非法比例 -> 返回 400 INVALID_RATIO 且 ShouldFailover=false（不发上游请求）
	beforeCount := len(capturedBodies)
	for _, modelID := range []string{VideoModelSeedance26, VideoModelSeedance26Flash} {
		for _, badRatio := range []string{"adaptive", "auto", "4:5"} {
			_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
				LogicalModel:     modelID,
				TranslatedPrompt: "bad ratio",
				Resolution:       "720p",
				Ratio:            badRatio,
				Duration:         5,
			})
			var upErr *UpstreamVideoError
			require.ErrorAs(t, err, &upErr)
			require.Equal(t, http.StatusBadRequest, upErr.HTTPStatus)
			require.Equal(t, "INVALID_RATIO", upErr.Code)
			require.False(t, upErr.ShouldFailover, "INVALID_RATIO must not failover")
			require.False(t, upErr.ShouldCooldown)
		}
	}

	// 7. 适配器层防护：非法分辨率与 asset:// 均直接拒绝且不发上游请求
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance26Flash,
		TranslatedPrompt: "4k rejected on flash",
		Resolution:       "4k",
		Ratio:            "16:9",
		Duration:         5,
	})
	var resErr *UpstreamVideoError
	require.ErrorAs(t, err, &resErr)
	require.Equal(t, "SDJ_UNSUPPORTED_RESOLUTION", resErr.Code)

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance26,
		TranslatedPrompt: "asset rejected",
		Resolution:       "720p",
		Ratio:            "16:9",
		Duration:         5,
		ImageURLs:        []string{"asset://local/forbidden.png"},
	})
	require.Error(t, err)
	require.Equal(t, beforeCount, len(capturedBodies), "rejected submits must never hit upstream HTTP")
}

func TestMaiTokenSDJAdapter_Seedance26_OutputDurationOnlyBillingAndYingzoPricing(t *testing.T) {
	// 1. 独立内置定价矩阵核验（2.6 与 2.6-flash 全分辨率，无参考 vs 带 8 秒参考视频输出 4 秒，严格仅按输出秒数结算）
	type priceCase struct {
		modelID    string
		resolution string
		noRefUnit  float64
		refUnit    float64
	}
	cases := []priceCase{
		{VideoModelSeedance26, "720p", 0.338, 0.494},
		{VideoModelSeedance26, "1080p", 1.235, 2.47},
		{VideoModelSeedance26, "4k", 1.95, 3.90},
		{VideoModelSeedance26Flash, "480p", 0.052, 0.104},
		{VideoModelSeedance26Flash, "720p", 0.078, 0.156},
		{VideoModelSeedance26Flash, "1080p", 0.351, 0.689},
	}

	for _, tc := range cases {
		spec, ok := GetBuiltinVideoModelSpec(tc.modelID)
		require.True(t, ok)
		require.True(t, spec.OutputDurationOnlyBilling)

		// 无参考视频：输出 5 秒 -> 5 * noRefUnit
		qNoRef, uNoRef := CalculateBuiltinVideoQuote(spec, tc.resolution, 5, false, nil, 1.0, nil)
		require.InDelta(t, QuantizeUsageBillingAmount(5*tc.noRefUnit), qNoRef.EstimatedCost, 1e-6, "%s %s no-ref quote", tc.modelID, tc.resolution)
		require.Equal(t, 5, uNoRef.BillingSeconds)
		require.Equal(t, 5, uNoRef.DurationSeconds)

		// 带 8 秒参考视频，输出 4 秒：仅按 4 秒 * refUnit，绝不加输入 8 秒
		qWithRef, uWithRef := CalculateBuiltinVideoQuote(spec, tc.resolution, 4, true, []float64{8.0}, 1.0, nil)
		require.InDelta(t, QuantizeUsageBillingAmount(4*tc.refUnit), qWithRef.EstimatedCost, 1e-6, "%s %s with-ref quote", tc.modelID, tc.resolution)
		require.Equal(t, 4, uWithRef.BillingSeconds, "input reference video seconds must NOT be added to billing_seconds")
		require.Equal(t, 4, uWithRef.DurationSeconds)
		require.InDelta(t, 8.0, uWithRef.InputVideoSeconds, 1e-6)

		// 实际结算：即使上游 usage.BillingSeconds 误填 12（输出4+输入8），仍严格按输出 4 秒 * refUnit 结算
		actualCost, actualUsage := CalculateBuiltinVideoActualCost(
			spec,
			tc.resolution,
			4,
			true,
			8.0,
			&MediaTaskUsage{
				DurationSeconds:   4,
				InputVideoSeconds: 8.0,
				BillingSeconds:    12,
			},
			1.0,
			nil,
		)
		require.InDelta(t, QuantizeUsageBillingAmount(4*tc.refUnit), actualCost, 1e-6, "%s %s with-ref settle", tc.modelID, tc.resolution)
		require.Equal(t, 4, actualUsage.BillingSeconds)
		require.Equal(t, 4, actualUsage.DurationSeconds)
	}

	// 2. YingzoPricingService 历史旧配置自动回填 + 多等级定价 + 仅按输出秒数结算
	settingRepo := newTestOSSSettingRepo()
	legacyJSON := `{
		"version": 1,
		"currency": "CNY",
		"tiers": {
			"yingzo": {
				"llm": {"default_multiplier": 1.0, "model_multipliers": {}},
				"images": {},
				"videos": {
					"doubao-seedance-2-0-260128": {
						"resolution_prices": {
							"720p": {"without_video_ref": 1.00, "with_video_ref": 0.70}
						}
					}
				},
				"audios": {}
			},
			"vip": {
				"llm": {"default_multiplier": 0.9, "model_multipliers": {}},
				"images": {},
				"videos": {},
				"audios": {}
			},
			"svip": {
				"llm": {"default_multiplier": 0.8, "model_multipliers": {}},
				"images": {},
				"videos": {},
				"audios": {}
			}
		}
	}`
	require.NoError(t, settingRepo.Set(context.Background(), yingzoPricingSettingKey, legacyJSON))

	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, nil, nil, nil)
	loadedCfg := pricingSvc.GetConfig(context.Background())

	// 历史旧配置自动回填 seedance-2.6 与 seedance-2.6-flash 默认单价
	p26, exists26 := loadedCfg.Tiers[YingzoTierDefault].Videos[VideoModelSeedance26]
	require.True(t, exists26, "legacy config must auto-backfill seedance-2.6")
	require.InDelta(t, 0.338, p26.ResolutionPrices["720p"].WithoutVideoRef, 1e-6)
	require.InDelta(t, 0.494, p26.ResolutionPrices["720p"].WithVideoRef, 1e-6)
	require.InDelta(t, 1.235, p26.ResolutionPrices["1080p"].WithoutVideoRef, 1e-6)
	require.InDelta(t, 2.47, p26.ResolutionPrices["1080p"].WithVideoRef, 1e-6)
	require.InDelta(t, 1.95, p26.ResolutionPrices["4k"].WithoutVideoRef, 1e-6)
	require.InDelta(t, 3.90, p26.ResolutionPrices["4k"].WithVideoRef, 1e-6)

	p26F, exists26F := loadedCfg.Tiers[YingzoTierDefault].Videos[VideoModelSeedance26Flash]
	require.True(t, exists26F, "legacy config must auto-backfill seedance-2.6-flash")
	require.InDelta(t, 0.052, p26F.ResolutionPrices["480p"].WithoutVideoRef, 1e-6)
	require.InDelta(t, 0.104, p26F.ResolutionPrices["480p"].WithVideoRef, 1e-6)
	require.InDelta(t, 0.078, p26F.ResolutionPrices["720p"].WithoutVideoRef, 1e-6)
	require.InDelta(t, 0.156, p26F.ResolutionPrices["720p"].WithVideoRef, 1e-6)
	require.InDelta(t, 0.351, p26F.ResolutionPrices["1080p"].WithoutVideoRef, 1e-6)
	require.InDelta(t, 0.689, p26F.ResolutionPrices["1080p"].WithVideoRef, 1e-6)

	// 2b. 存量已配置 seedance-2.6-flash（仅含自定义 720p/1080p、缺失 480p）时：
	// 自动补齐 480p 默认单价，且绝不覆盖管理员已自定义的 720p/1080p 价格；VIP 未单独配 480p 时自动继承 yingzo 档 480p
	partialFlashRepo := newTestOSSSettingRepo()
	partialFlashJSON := `{
		"version": 1,
		"currency": "CNY",
		"tiers": {
			"yingzo": {
				"llm": {"default_multiplier": 1.0, "model_multipliers": {}},
				"images": {},
				"videos": {
					"seedance-2.6-flash": {
						"resolution_prices": {
							"720p": {"without_video_ref": 0.09, "with_video_ref": 0.18},
							"1080p": {"without_video_ref": 0.40, "with_video_ref": 0.80}
						}
					}
				},
				"audios": {}
			},
			"vip": {
				"llm": {"default_multiplier": 0.9, "model_multipliers": {}},
				"images": {},
				"videos": {
					"seedance-2.6-flash": {
						"resolution_prices": {
							"720p": {"without_video_ref": 0.07, "with_video_ref": 0.14}
						}
					}
				},
				"audios": {}
			},
			"svip": {
				"llm": {"default_multiplier": 0.8, "model_multipliers": {}},
				"images": {},
				"videos": {},
				"audios": {}
			}
		}
	}`
	require.NoError(t, partialFlashRepo.Set(context.Background(), yingzoPricingSettingKey, partialFlashJSON))
	partialPricingSvc := NewYingzoPricingService(partialFlashRepo, nil, nil, nil, nil, nil, nil, nil)
	partialCfg := partialPricingSvc.GetConfig(context.Background())
	partialFlash := partialCfg.Tiers[YingzoTierDefault].Videos[VideoModelSeedance26Flash]
	require.InDelta(t, 0.052, partialFlash.ResolutionPrices["480p"].WithoutVideoRef, 1e-6)
	require.InDelta(t, 0.104, partialFlash.ResolutionPrices["480p"].WithVideoRef, 1e-6)
	require.InDelta(t, 0.09, partialFlash.ResolutionPrices["720p"].WithoutVideoRef, 1e-6)
	require.InDelta(t, 0.18, partialFlash.ResolutionPrices["720p"].WithVideoRef, 1e-6)
	require.InDelta(t, 0.40, partialFlash.ResolutionPrices["1080p"].WithoutVideoRef, 1e-6)
	require.InDelta(t, 0.80, partialFlash.ResolutionPrices["1080p"].WithVideoRef, 1e-6)
	vipFlash480Q, _ := partialPricingSvc.QuoteVideo(context.Background(), YingzoTierVIP, VideoModelSeedance26Flash, "480p", 5, false, nil)
	require.InDelta(t, 0.26, vipFlash480Q.EstimatedCost, 1e-6) // 5 * 0.052 = 0.26
	vipFlash480RefQ, _ := partialPricingSvc.QuoteVideo(context.Background(), YingzoTierVIP, VideoModelSeedance26Flash, "480p", 4, true, []float64{8.0})
	require.InDelta(t, 0.416, vipFlash480RefQ.EstimatedCost, 1e-6) // 4 * 0.104 = 0.416
	summary26F := partialPricingSvc.BuildVideoPricingSummary(context.Background(), YingzoTierDefault, VideoModelSeedance26Flash, []string{"480p", "720p", "1080p"})
	require.Contains(t, summary26F, "480p: 无参考¥0.052/秒 / 有参考¥0.104/秒")
	require.Contains(t, summary26F, "720p: 无参考¥0.09/秒 / 有参考¥0.18/秒")

	// 验证管理端价格配置目录暴露 OutputDurationOnlyBilling=true 与 480p/720p/1080p
	adminResp, err := pricingSvc.GetAdminCatalogAndConfig(context.Background())
	require.NoError(t, err)
	vidMetaByID := make(map[string]YingzoAdminVideoModelItem, len(adminResp.VideoModels))
	for _, vm := range adminResp.VideoModels {
		vidMetaByID[vm.ID] = vm
	}
	require.True(t, vidMetaByID[VideoModelSeedance26].OutputDurationOnlyBilling)
	require.True(t, vidMetaByID[VideoModelSeedance26Flash].OutputDurationOnlyBilling)
	require.Equal(t, []string{"480p", "720p", "1080p"}, vidMetaByID[VideoModelSeedance26Flash].Resolutions)
	require.False(t, vidMetaByID[VideoModelSeedance25].OutputDurationOnlyBilling)

	// 验证 VIP 自定义多等级价格独立生效，且带参考视频仅按输出秒数结算
	loadedCfg.Tiers[YingzoTierVIP].Videos[VideoModelSeedance26] = YingzoVideoModelPricing{
		ResolutionPrices: map[string]YingzoVideoTierPrice{
			"720p":  {WithoutVideoRef: 0.30, WithVideoRef: 0.45},
			"1080p": {WithoutVideoRef: 1.10, WithVideoRef: 2.20},
			"4k":    {WithoutVideoRef: 1.80, WithVideoRef: 3.50},
		},
	}
	_, err = pricingSvc.UpdateConfig(context.Background(), loadedCfg)
	require.NoError(t, err)

	for _, tc := range cases {
		yq, yu := pricingSvc.QuoteVideo(context.Background(), YingzoTierDefault, tc.modelID, tc.resolution, 4, true, []float64{8.0})
		require.InDelta(t, QuantizeUsageBillingAmount(4*tc.refUnit), yq.EstimatedCost, 1e-6, "yingzo tier quote %s %s", tc.modelID, tc.resolution)
		require.Equal(t, 4, yu.BillingSeconds)

		ys, ysu := pricingSvc.SettleVideoActualCost(
			context.Background(),
			YingzoTierDefault,
			tc.modelID,
			tc.resolution,
			4,
			true,
			8.0,
			&MediaTaskUsage{DurationSeconds: 4, InputVideoSeconds: 8.0, BillingSeconds: 12},
		)
		require.InDelta(t, QuantizeUsageBillingAmount(4*tc.refUnit), ys, 1e-6, "yingzo tier settle %s %s", tc.modelID, tc.resolution)
		require.Equal(t, 4, ysu.BillingSeconds)
	}

	vipQ, vipU := pricingSvc.QuoteVideo(context.Background(), YingzoTierVIP, VideoModelSeedance26, "1080p", 4, true, []float64{8.0})
	require.InDelta(t, 8.80, vipQ.EstimatedCost, 1e-6) // 4 * 2.20 = 8.80（绝非 12 * 2.20）
	require.Equal(t, 4, vipU.BillingSeconds)

	// 3. 端到端 MediaTaskService + MaiTokenSDJVideoAdapter + YingzoPricingService：
	//    给 8 秒视频用 seedance-2.6 1080p extend 续写 4 秒 -> 预扣 4 * 2.47 = 9.88，实际成片 4 秒结算 9.88（忽略输入 8 秒）
	var capturedExtendBody map[string]any
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("fake-sdj-26-extend-mp4"))
	}))
	defer cdnSrv.Close()

	sdjSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &capturedExtendBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task_sdj_26_ext_001","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/task_sdj_26_ext_001":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "task_sdj_26_ext_001",
				"status":     "succeeded",
				"progress":   100,
				"resolution": "1080p",
				"duration":   4,
				"video_url":  cdnSrv.URL + "/sdj-26-ext.mp4",
				"usage": map[string]any{
					"output_video_duration": 4,
					"input_video_duration":  8,
					"billing_seconds":       12,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer sdjSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(sdjSrv.Client())

	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-SDJ-26",
		AdapterType: VideoAdapterMaiTokenSDJ,
		BaseURL:     sdjSrv.URL,
		APIKey:      "sk-sdj-26-live",
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetYingzoPricingService(pricingSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	extReq := UnifiedVideoRequest{
		Model:      VideoModelSeedance26,
		TaskType:   VideoTaskTypeExtend,
		Prompt:     "纸飞机保持原速度继续滑翔穿过云层",
		Resolution: "1080p",
		Duration:   intPtr(4),
		Videos:     []string{"transit/inputs/2026/12/18/1/flight.mp4"},
		InputMeta: map[string]any{
			"video_count":     1,
			"video_durations": []float64{8.0},
		},
	}
	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-sdj-26-ext-1", extReq.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.InDelta(t, 9.88, created.EstimatedCost, 1e-6) // 4 * 2.47 = 9.88
	require.InDelta(t, 9.88, created.HoldAmount, 1e-6)

	// 提交至上游 sdj-2.6
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.Equal(t, SDJUpstreamModel26, capturedExtendBody["model"])
	require.Equal(t, "extend", capturedExtendBody["omni_reference_task_type"])
	require.Equal(t, "1080p", capturedExtendBody["resolution"])
	require.Equal(t, float64(4), capturedExtendBody["duration"])
	require.Equal(t, "16:9", capturedExtendBody["ratio"])
	require.Nil(t, capturedExtendBody["draft"])

	// 轮询完成并精准按输出 4 秒结算 9.88 CNY
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.Equal(t, VideoModelSeedance26, doneTask.Model)
	require.Equal(t, SDJUpstreamModel26, doneTask.UpstreamModel)
	require.InDelta(t, 9.88, doneTask.ActualCost, 1e-6)
	require.InDelta(t, 90.12, holdRepo.userBalances[1], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)

	pub := ToPublicVideoTaskView(doneTask)
	require.NotNil(t, pub.Usage)
	require.Equal(t, 4, pub.Usage.DurationSeconds)
	require.Equal(t, 4, pub.Usage.BillingSeconds)
	require.InDelta(t, 8.0, pub.Usage.InputVideoSeconds, 1e-6)
}
