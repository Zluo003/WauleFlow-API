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
	require.Len(t, acc.SupportedModels, 5)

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

	// 下游脱敏目录仍保持标准 Seedance 逻辑模型名，且 2.5 Flash 动态收敛为 480p/720p
	activeModels, err := accSvc.ListActiveCatalogVideoModels(context.Background())
	require.NoError(t, err)
	require.Len(t, activeModels, 5)
	modelByID := make(map[string]CatalogMediaModel, len(activeModels))
	for _, m := range activeModels {
		modelByID[m.ID] = m
	}
	require.Contains(t, modelByID, VideoModelSeedance20)
	require.Contains(t, modelByID, VideoModelSeedance20Fast)
	require.Contains(t, modelByID, VideoModelSeedance20Mini)
	require.Contains(t, modelByID, VideoModelSeedance25)
	require.Contains(t, modelByID, VideoModelSeedance25Flash)
	require.Equal(t, []string{"480p", "720p"}, modelByID[VideoModelSeedance25Flash].DurationResolutionMap[0].Resolution)
	require.Equal(t, []string{"480p", "720p", "1080p", "4k"}, modelByID[VideoModelSeedance25].DurationResolutionMap[0].Resolution)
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
