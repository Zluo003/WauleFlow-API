//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestSeedream55_3KResolutionAndOfficialWxHMapping(t *testing.T) {
	// 1. 验证 3K 与 high 归档及 14 比例预期像素全部 16px 对齐且严格落入 (6M, 8.2944M] 官方兼容区间
	ratios14 := []string{"1:1", "4:3", "3:4", "16:9", "9:16", "3:2", "2:3", "4:5", "5:4", "21:9", "2:1", "1:2", "3:1", "1:3"}
	for _, inputRes := range []string{"3K", "3k", "high", "HIGH"} {
		resNoRatio, tierNoRatio, w0, h0, err := ResolveSeedreamResolution(inputRes, "")
		require.NoError(t, err)
		require.Equal(t, "3K", resNoRatio)
		require.Equal(t, "3K", tierNoRatio)
		require.Equal(t, 2880, w0)
		require.Equal(t, 2880, h0)

		for _, ratio := range ratios14 {
			res, tier, w, h, err := ResolveSeedreamResolution(inputRes, ratio)
			require.NoError(t, err, "input=%s ratio=%s", inputRes, ratio)
			require.Equal(t, "3K", tier)
			require.Contains(t, res, "x")
			require.Equal(t, 0, w%16)
			require.Equal(t, 0, h%16)
			px := w * h
			require.Greater(t, px, SeedreamTier2KMaxPixels, "3K %s must exceed 6M px", ratio)
			require.LessOrEqual(t, px, SeedreamMaxTotalPixels, "3K %s must not exceed official 8.2944M px limit", ratio)
		}
	}

	// 验证自定义 A:B 比例推算 3K 同样严格落在 (6M, 8.2944M] 区间
	for _, customRatio := range []string{"16:10", "7:5", "5:3", "10:16"} {
		res, tier, w, h, err := ResolveSeedreamResolution("3K", customRatio)
		require.NoError(t, err, customRatio)
		require.Equal(t, "3K", tier, customRatio)
		require.Contains(t, res, "x")
		require.Equal(t, 0, w%16)
		require.Equal(t, 0, h%16)
		px := w * h
		require.Greater(t, px, SeedreamTier2KMaxPixels, "custom 3K %s must exceed 6M px", customRatio)
		require.LessOrEqual(t, px, SeedreamMaxTotalPixels, "custom 3K %s must not exceed 8.2944M px", customRatio)
	}

	// 2. 验证自定义 WxH 在 [921,600 .. 16,777,216] 像素范围内的三档归类边界
	for _, tc := range []struct {
		raw      string
		wantTier string
	}{
		{"2048x1152", "1K"}, // 2,359,296 <= 2,610,000
		{"2560x1440", "2K"}, // 3,686,400 ∈ (2.61M, 6M]
		{"3000x2000", "2K"}, // 6,000,000 == 6M
		{"2880x2880", "3K"}, // 8,294,400 == 官方 8.29M 上限
		{"3840x2160", "3K"}, // 8,294,400 == 官方 8.29M 上限
		{"3072x3072", "3K"}, // 9,437,184 > 官方上限但特价渠道合法
		{"4096x4096", "3K"}, // 16,777,216 == 16.77M 特价上限
	} {
		res, tier, _, _, err := ResolveSeedreamResolution(tc.raw, "")
		require.NoError(t, err, tc.raw)
		require.Equal(t, tc.raw, res)
		require.Equal(t, tc.wantTier, tier, tc.raw)
	}

	// 3. 验证老渠道（maitoken · /v1/images/tasks）在 3K / high / layer+3K 下发送精确 WxH（<=8.29M px）且绝不传 "high"、"3K" 或 ratio / aspect_ratio，
	//    1K / 1.5K / 2K 保持原有行为，自定义大像素（>8,294,400 px，如 3072x3072）返回可 Failover 且不冷却账号的 CAPABILITY_NOT_SUPPORTED。
	var mu sync.Mutex
	var capturedPayloads []map[string]any
	officialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v1/images/tasks", r.URL.Path)
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		require.NoError(t, json.Unmarshal(raw, &body))
		mu.Lock()
		capturedPayloads = append(capturedPayloads, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"mt_official_001","status":"queued"}`))
	}))
	defer officialSrv.Close()

	adapter := NewMaiTokenImageAdapter(officialSrv.Client())
	creds := VideoAccountCredentials{BaseURL: officialSrv.URL, APIKey: "sk-official"}

	cases := []struct {
		name           string
		rawRes         string
		ratio          string
		layer          bool
		wantResolution string
	}{
		{"3K with 16:9 sends 3840x2160", "3K", "16:9", false, "3840x2160"},
		{"3K with 9:16 sends 2160x3840", "3K", "9:16", false, "2160x3840"},
		{"3K without ratio sends 2880x2880", "3K", "", false, "2880x2880"},
		{"high with 4:3 sends 3264x2448", "high", "4:3", false, "3264x2448"},
		{"layer with 3K sends 2880x2880", "3K", "16:9", true, "2880x2880"},
		{"explicit 3840x2160 accepted by official", "3840x2160", "", false, "3840x2160"},
		{"1K with 16:9 unchanged", "1K", "16:9", false, "1366x768"},
		{"1.5K with 16:9 unchanged", "1.5K", "16:9", false, "1920x1080"},
		{"2K with 16:9 unchanged", "2K", "16:9", false, "2560x1440"},
		{"2K without ratio unchanged", "2K", "", false, "2K"},
	}

	for _, tc := range cases {
		task := &MediaTaskRecord{
			TaskID: "med_official_test",
			Model:  ImageModelSeedream55,
			Input:  MediaTaskInput{Prompt: "test prompt"},
			Params: map[string]any{"resolution": tc.rawRes, "ratio": tc.ratio, "layer": tc.layer},
		}
		jobSpec, err := BuildUnifiedImageJobSpec(context.Background(), nil, task, ImageModelSeedream55, true)
		require.NoError(t, err, tc.name)
		res, err := adapter.Submit(context.Background(), creds, jobSpec)
		require.NoError(t, err, tc.name)
		require.Equal(t, "mt_official_001", res.UpstreamTaskID)

		mu.Lock()
		got := capturedPayloads[len(capturedPayloads)-1]
		mu.Unlock()
		require.Equal(t, ImageModelSeedream55, got["model"], tc.name)
		require.Equal(t, tc.wantResolution, got["resolution"], tc.name)
		require.NotEqual(t, "3K", got["resolution"], tc.name)
		require.NotEqual(t, "high", got["resolution"], tc.name)
		require.Nil(t, got["ratio"], tc.name)
		require.Nil(t, got["aspect_ratio"], tc.name)
	}

	// 官方渠道遇到超过 8,294,400 px 的显式自定义 WxH（如 3072x3072 = 9.43M px）：返回 CAPABILITY_NOT_SUPPORTED 且不冷却账号，允许 failover 给特价渠道
	customBigTask := &MediaTaskRecord{
		TaskID: "med_official_big_wxh",
		Model:  ImageModelSeedream55,
		Input:  MediaTaskInput{Prompt: "big custom"},
		Params: map[string]any{"resolution": "3072x3072"},
	}
	bigSpec, err := BuildUnifiedImageJobSpec(context.Background(), nil, customBigTask, ImageModelSeedream55, true)
	require.NoError(t, err)
	_, err = adapter.Submit(context.Background(), creds, bigSpec)
	require.Error(t, err)
	var upErr *UpstreamVideoError
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, http.StatusBadRequest, upErr.HTTPStatus)
	require.Equal(t, "CAPABILITY_NOT_SUPPORTED", upErr.Code)
	require.True(t, upErr.ShouldFailover)
	require.False(t, upErr.ShouldCooldown)
}

func TestMaiTokenSeedreamEcoAdapter_Protocol_504Recovery_Sync200_AndProbe(t *testing.T) {
	png3K := encodeSolidTestPNG(t, 3840, 2160) // 8,294,400 px -> 3K 档

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Empty(t, r.Header.Get("Authorization"), "CDN download must not carry Authorization")
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(png3K)
	}))
	defer cdnSrv.Close()

	var mode atomic.Int32 // 0=202 async, 1=504 with X-Task-ID, 2=200 sync direct output
	var pollStep atomic.Int32
	var lastReqBody map[string]any
	var lastIdemKey string
	var probeStatus atomic.Int32
	probeStatus.Store(http.StatusNotFound)

	ecoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			require.Equal(t, "Bearer sk-eco-key", r.Header.Get("Authorization"))
			lastIdemKey = r.Header.Get("Idempotency-Key")
			raw, _ := io.ReadAll(r.Body)
			var reqBody map[string]any
			_ = json.Unmarshal(raw, &reqBody)
			lastReqBody = reqBody
			switch mode.Load() {
			case 1:
				w.Header().Set("X-Task-ID", "eco_504_task_99")
				w.WriteHeader(http.StatusGatewayTimeout)
				_, _ = w.Write([]byte(`{"error":{"message":"gateway timeout"}}`))
			case 2:
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Task-ID", "eco_sync_200_task")
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"created": 1700000000,
					"data": []map[string]any{
						{"url": cdnSrv.URL + "/sync3k.png", "size": "3840x2160"},
					},
				})
			default:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"task_id":"eco_async_001","status":"queued"}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/generations/eco_async_001":
			step := pollStep.Add(1)
			if step == 1 {
				w.Header().Set("Retry-After", "5")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"too many requests"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if step == 2 {
				// 完成后返回直链
				_ = json.NewEncoder(w).Encode(map[string]any{
					"task_id": "eco_async_001",
					"status":  "completed",
					"data":    []map[string]any{{"url": cdnSrv.URL + "/async3k.png", "size": "3840x2160"}},
				})
				return
			}
			// 无直链时触发 NeedsContentDownload 降级 /content
			_, _ = w.Write([]byte(`{"task_id":"eco_async_001","status":"completed"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/eco_async_001/content":
			require.Equal(t, "Bearer sk-eco-key", r.Header.Get("Authorization"))
			w.Header().Set("Content-Type", "image/png")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(png3K)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/generations/probe_auth_check":
			w.WriteHeader(int(probeStatus.Load()))
			_, _ = w.Write([]byte(`{"error":{"message":"not found"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ecoSrv.Close()

	adapter := NewMaiTokenSeedreamEcoImageAdapter(ecoSrv.Client())
	creds := VideoAccountCredentials{BaseURL: ecoSrv.URL, APIKey: "sk-eco-key"}

	// 1. 验证 3K + 16:9 异步 202 提交字段精准契约（resolution="3K", size="16:9", model="doubao-seedream-5.5"）
	mode.Store(0)
	spec3K := &UnifiedImageJobSpec{
		TaskID:             "med_eco_1",
		LogicalModel:       ImageModelSeedream55,
		UpstreamModel:      ImageModelSeedream55, // 未显式配置时自动映射为 doubao-seedream-5.5
		TranslatedPrompt:   "赛博朋克都市霓虹",
		RawResolutionInput: "3K",
		Resolution:         "3840x2160",
		Tier:               "3K",
		Ratio:              "16:9",
		N:                  1,
		ReferenceImageURLs: []string{"https://oss.example.com/r1.png", "https://oss.example.com/r2.png"},
		IdempotencyKey:     "idem-eco-3k",
	}
	subRes, err := adapter.Submit(context.Background(), creds, spec3K)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSubmitted, subRes.Status)
	require.Equal(t, "eco_async_001", subRes.UpstreamTaskID)
	require.Equal(t, "idem-eco-3k", lastIdemKey)
	require.Equal(t, "doubao-seedream-5.5", lastReqBody["model"])
	require.Equal(t, "3K", lastReqBody["resolution"])
	require.Equal(t, "16:9", lastReqBody["size"])
	require.Equal(t, true, lastReqBody["async"])
	require.Equal(t, float64(1), lastReqBody["n"])
	require.Equal(t, "png", lastReqBody["output_format"])
	require.Equal(t, false, lastReqBody["watermark"])
	require.Len(t, lastReqBody["image_urls"], 2)

	// 2. 验证显式自定义 WxH 只传 size 不传 resolution（无冲突）
	specWxH := &UnifiedImageJobSpec{
		TaskID:             "med_eco_wxh",
		LogicalModel:       ImageModelSeedream55,
		UpstreamModel:      "doubao-seedream-5.5",
		TranslatedPrompt:   "宽幅建筑",
		RawResolutionInput: "3072x3072",
		Resolution:         "3072x3072",
		Tier:               "3K",
		Ratio:              "1:1",
		N:                  1,
	}
	_, err = adapter.Submit(context.Background(), creds, specWxH)
	require.NoError(t, err)
	require.Equal(t, "3072x3072", lastReqBody["size"])
	require.Nil(t, lastReqBody["resolution"], "explicit WxH must NOT send resolution")

	// 3. 验证 HTTP 504 + X-Task-ID 直接转异步轮询（绝不重提）
	mode.Store(1)
	res504, err := adapter.Submit(context.Background(), creds, spec3K)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSubmitted, res504.Status)
	require.Equal(t, "eco_504_task_99", res504.UpstreamTaskID)

	// 4. 验证 HTTP 200 同步直出兼容
	mode.Store(2)
	res200, err := adapter.Submit(context.Background(), creds, spec3K)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, res200.Status)
	require.Equal(t, "eco_sync_200_task", res200.UpstreamTaskID)
	require.Len(t, res200.Outputs, 1)
	require.Equal(t, 3840, res200.Outputs[0].Width)
	require.Equal(t, 2160, res200.Outputs[0].Height)

	// 5. 验证轮询：429 保号退避 + completed 返回直链 + 无直链降级 DownloadContent
	p1, err := adapter.Poll(context.Background(), creds, "eco_async_001", nil)
	require.NoError(t, err)
	require.True(t, p1.TransientRetry)
	require.Equal(t, 5, p1.RetryAfterSeconds)

	p2, err := adapter.Poll(context.Background(), creds, "eco_async_001", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, p2.Status)
	require.Len(t, p2.Outputs, 1)
	require.False(t, p2.NeedsContentDownload)

	p3, err := adapter.Poll(context.Background(), creds, "eco_async_001", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, p3.Status)
	require.True(t, p3.NeedsContentDownload)

	dlBytes, dlMime, dlW, dlH, err := adapter.DownloadContent(context.Background(), creds, "eco_async_001")
	require.NoError(t, err)
	require.Equal(t, "image/png", dlMime)
	require.Equal(t, 3840, dlW)
	require.Equal(t, 2160, dlH)
	require.NotEmpty(t, dlBytes)

	// 6. 验证连通性探测 TestConnection：404 鉴权通过，401 鉴权失败
	probeOK, err := adapter.TestConnection(context.Background(), creds)
	require.NoError(t, err)
	require.True(t, probeOK.OK)
	require.Equal(t, []string{ImageModelSeedream55}, probeOK.DetectedModels)

	probeStatus.Store(http.StatusUnauthorized)
	probeFail, err := adapter.TestConnection(context.Background(), creds)
	require.NoError(t, err)
	require.False(t, probeFail.OK)
	require.Equal(t, http.StatusUnauthorized, probeFail.HTTPStatus)
}

func TestSeedream55_PriorityRouting_TransparentFailover_AndUnifiedBilling(t *testing.T) {
	png3K := encodeSolidTestPNG(t, 3840, 2160) // 8,294,400 px -> 3K 档 (0.65)
	png2K := encodeSolidTestPNG(t, 2560, 1440) // 3,686,400 px -> 2K 档 (0.45)

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "2k") {
			_, _ = w.Write(png2K)
			return
		}
		_, _ = w.Write(png3K)
	}))
	defer cdnSrv.Close()

	var ecoShouldFail502 atomic.Bool
	var ecoPostCount atomic.Int32
	var officialPostCount atomic.Int32
	var mu sync.Mutex
	var lastEcoBody map[string]any
	var lastOfficialBody map[string]any

	ecoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			ecoPostCount.Add(1)
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			lastEcoBody = body
			mu.Unlock()
			if ecoShouldFail502.Load() {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"error":{"message":"upstream bad gateway"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"task_id":"eco_job_1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/generations/eco_job_1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"task_id": "eco_job_1",
				"status":  "completed",
				"data":    []map[string]any{{"url": cdnSrv.URL + "/eco3k.png", "size": "3840x2160"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ecoSrv.Close()

	officialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/tasks":
			officialPostCount.Add(1)
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			lastOfficialBody = body
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"off_job_1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/tasks/off_job_1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "off_job_1",
				"status": "succeeded",
				"images": []map[string]any{{"url": cdnSrv.URL + "/official3k.png", "size": "3840x2160"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer officialSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[11] = 100.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(ecoSrv.Client())
	pricingSvc := NewYingzoPricingService(newTestOSSSettingRepo(), nil, nil, nil, nil, accSvc, nil, nil)

	// 创建特价渠道（priority=1，不传 SupportedModels 验证自动默认绑定 doubao-seedream-5.5 + 1K/1.5K/2K/3K）
	ecoAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-Seedream-Eco",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMaiTokenSeedreamEco,
		BaseURL:     ecoSrv.URL,
		APIKey:      "sk-eco",
		Priority:    1,
		Weight:      100,
	})
	require.NoError(t, err)
	require.Len(t, ecoAcc.SupportedModels, 1)
	require.Equal(t, ImageModelSeedream55, ecoAcc.SupportedModels[0].LogicalModel)
	require.Equal(t, "doubao-seedream-5.5", ecoAcc.SupportedModels[0].UpstreamModel)
	require.Equal(t, []string{"1K", "1.5K", "2K", "3K"}, ecoAcc.SupportedModels[0].AllowedResolutions)

	// 创建官方渠道（priority=2，留足并发以便多场景连续验证）
	officialAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:             "MaiToken-Seedream-Official",
		Modality:         MediaModalityImage,
		AdapterType:      VideoAdapterMaiToken,
		BaseURL:          officialSrv.URL,
		APIKey:           "sk-official",
		Priority:         2,
		Weight:           100,
		ConcurrencyLimit: 20,
	})
	require.NoError(t, err)
	require.Equal(t, ImageModelSeedream55, officialAcc.SupportedModels[0].UpstreamModel)
	require.Equal(t, []string{"1K", "1.5K", "2K", "3K"}, officialAcc.SupportedModels[0].AllowedResolutions)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetYingzoPricingService(pricingSvc)
	svc.SetHTTPClient(ecoSrv.Client())

	// 场景 A：普通 3K + 16:9 + 2 张参考图 -> 优先命中特价渠道；收费统一按 seedream-5.5 价目表 (0.65 + 2*0.05 = 0.75)，绝不免参考图费
	createdEco, err := svc.CreateTask(context.Background(), 11, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-route-eco-3k", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input: MediaTaskInput{
			Prompt:          "海边日落",
			InputObjectKeys: []string{"transit/inputs/2026/12/27/11/a.png", "transit/inputs/2026/12/27/11/b.png"},
		},
		Params: map[string]any{"resolution": "3K", "ratio": "16:9"},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.75, createdEco.EstimatedCost, 1e-6)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdEco.TaskID)) // Submit
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdEco.TaskID)) // Poll & Settle

	tEcoDone, err := taskRepo.GetTaskByID(context.Background(), createdEco.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, tEcoDone.Status)
	require.Equal(t, ImageAdapterMaiTokenSeedreamEco, tEcoDone.AdapterType)
	require.InDelta(t, 0.75, tEcoDone.ActualCost, 1e-6)
	ecoView := ToPublicVideoTaskView(tEcoDone)
	require.NotNil(t, ecoView.Usage)
	require.Equal(t, 1, ecoView.Usage.Tier3KCount)
	require.Equal(t, 2, ecoView.Usage.RefImages)
	mu.Lock()
	require.Equal(t, "3K", lastEcoBody["resolution"])
	require.Equal(t, "16:9", lastEcoBody["size"])
	mu.Unlock()

	// 场景 B：能力不兼容（layer:true / ratio:2:1 / 11 张参考图 / n:2 / 5001 字提示词）-> 透明切换官方渠道成功，且特价账号不被冷却也不记错
	incompatCases := []struct {
		name   string
		req    CreateMediaTaskRequest
		verify func(t *testing.T, offBody map[string]any)
	}{
		{
			name: "layer decomposition falls back to official",
			req: CreateMediaTaskRequest{
				Modality: MediaModalityImage,
				Model:    ImageModelSeedream55,
				Input:    MediaTaskInput{InputObjectKeys: []string{"transit/inputs/2026/12/27/11/a.png"}},
				Params:   map[string]any{"resolution": "3K", "layer": true, "layer_max_count": 4},
			},
			verify: func(t *testing.T, offBody map[string]any) {
				require.Equal(t, "2880x2880", offBody["resolution"])
				po := videoAsMap(offBody["provider_options"])
				require.Equal(t, true, po["layer"])
			},
		},
		{
			name: "unsupported ratio 2:1 falls back to official",
			req: CreateMediaTaskRequest{
				Modality: MediaModalityImage,
				Model:    ImageModelSeedream55,
				Input:    MediaTaskInput{Prompt: "宽景"},
				Params:   map[string]any{"resolution": "3K", "ratio": "2:1"},
			},
			verify: func(t *testing.T, offBody map[string]any) {
				require.Equal(t, "4064x2032", offBody["resolution"])
				require.Nil(t, offBody["ratio"])
			},
		},
		{
			name: "11 reference images falls back to official",
			req: CreateMediaTaskRequest{
				Modality: MediaModalityImage,
				Model:    ImageModelSeedream55,
				Input: MediaTaskInput{
					Prompt: "多图融合",
					InputObjectKeys: []string{
						"transit/inputs/2026/12/27/11/1.png",
						"transit/inputs/2026/12/27/11/2.png",
						"transit/inputs/2026/12/27/11/3.png",
						"transit/inputs/2026/12/27/11/4.png",
						"transit/inputs/2026/12/27/11/5.png",
						"transit/inputs/2026/12/27/11/6.png",
						"transit/inputs/2026/12/27/11/7.png",
						"transit/inputs/2026/12/27/11/8.png",
						"transit/inputs/2026/12/27/11/9.png",
						"transit/inputs/2026/12/27/11/10.png",
						"transit/inputs/2026/12/27/11/11.png",
					},
				},
				Params: map[string]any{"resolution": "2K", "ratio": "16:9"},
			},
			verify: func(t *testing.T, offBody map[string]any) {
				require.Equal(t, "2560x1440", offBody["resolution"])
				require.Len(t, offBody["reference_images"], 11)
			},
		},
		{
			name: "n=2 falls back to official",
			req: CreateMediaTaskRequest{
				Modality: MediaModalityImage,
				Model:    ImageModelSeedream55,
				Input:    MediaTaskInput{Prompt: "双图对比"},
				Params:   map[string]any{"resolution": "1K", "ratio": "1:1", "n": 2},
			},
			verify: func(t *testing.T, offBody map[string]any) {
				require.Equal(t, float64(2), offBody["n"])
			},
		},
		{
			name: "prompt > 5000 runes falls back to official",
			req: CreateMediaTaskRequest{
				Modality: MediaModalityImage,
				Model:    ImageModelSeedream55,
				Input:    MediaTaskInput{Prompt: strings.Repeat("画", 5001)},
				Params:   map[string]any{"resolution": "3K", "ratio": "1:1"},
			},
			verify: func(t *testing.T, offBody map[string]any) {
				require.Equal(t, "2880x2880", offBody["resolution"])
			},
		},
	}

	ecoPostsBeforeIncompat := ecoPostCount.Load()
	for i, tc := range incompatCases {
		created, err := svc.CreateTask(context.Background(), 11, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-incompat-"+string(rune('a'+i)), tc.req)
		require.NoError(t, err, tc.name)
		require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID), tc.name)
		taskRec, err := taskRepo.GetTaskByID(context.Background(), created.TaskID)
		require.NoError(t, err, tc.name)
		require.Equal(t, MediaTaskStatusSubmitted, taskRec.Status, tc.name)
		require.Equal(t, VideoAdapterMaiToken, taskRec.AdapterType, tc.name)
		mu.Lock()
		tc.verify(t, lastOfficialBody)
		mu.Unlock()
	}
	// 能力前置拦截未对特价渠道发无效 HTTP 请求，且特价账号完全保持健康零冷却
	require.Equal(t, ecoPostsBeforeIncompat, ecoPostCount.Load())
	ecoAccState, err := accRepo.GetByID(context.Background(), ecoAcc.ID)
	require.NoError(t, err)
	require.Equal(t, MediaAccountStatusActive, ecoAccState.Status)
	require.Empty(t, ecoAccState.LastError)
	require.Nil(t, ecoAccState.TempUnschedulableUntil)

	// 场景 C：特价渠道返回 502 故障 -> 自动 Failover 至官方渠道（提交精确 WxH "3840x2160"）并完成，下游实结同为 0.75 元（不因渠道变价）
	ecoShouldFail502.Store(true)
	createdFailover, err := svc.CreateTask(context.Background(), 11, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-failover-502", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input: MediaTaskInput{
			Prompt:          "雪山晨雾",
			InputObjectKeys: []string{"transit/inputs/2026/12/27/11/a.png", "transit/inputs/2026/12/27/11/b.png"},
		},
		Params: map[string]any{"resolution": "3K", "ratio": "16:9"},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.75, createdFailover.EstimatedCost, 1e-6)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdFailover.TaskID)) // 特价 502 -> failover 官方
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdFailover.TaskID)) // 官方轮询完成
	tFailoverDone, err := taskRepo.GetTaskByID(context.Background(), createdFailover.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, tFailoverDone.Status)
	require.Equal(t, VideoAdapterMaiToken, tFailoverDone.AdapterType)
	require.InDelta(t, 0.75, tFailoverDone.ActualCost, 1e-6) // 与场景 A 特价渠道 0.75 元 100% 一致
	mu.Lock()
	require.Equal(t, "3840x2160", lastOfficialBody["resolution"])
	require.Nil(t, lastOfficialBody["ratio"])
	mu.Unlock()
	require.GreaterOrEqual(t, officialPostCount.Load(), int32(6))
}

func TestSeedream55_CatalogAggregation_And3KPricingMigration(t *testing.T) {
	// 1. 仅启用特价渠道账号：自动收敛为 8 比例且隐藏 layer 开关，分辨率包含 3K
	ecoOnly := AggregateActiveImageCatalogModels([]MediaAccountRecord{
		{
			ID:          1,
			Status:      MediaAccountStatusActive,
			Schedulable: true,
			AdapterType: ImageAdapterMaiTokenSeedreamEco,
			SupportedModels: []MediaAccountModelBinding{
				{LogicalModel: ImageModelSeedream55, UpstreamModel: "doubao-seedream-5.5", AllowedResolutions: []string{"1K", "1.5K", "2K", "3K"}, Enabled: true},
			},
		},
	})
	require.Len(t, ecoOnly, 1)
	require.Equal(t, ImageModelSeedream55, ecoOnly[0].ID)
	require.Equal(t, []string{"1K", "1.5K", "2K", "3K"}, ecoOnly[0].ImageSizes)
	require.Equal(t, []string{"1:1", "4:3", "3:4", "16:9", "9:16", "3:2", "2:3", "21:9"}, ecoOnly[0].ImageRatios)
	require.Empty(t, ecoOnly[0].Rules, "eco-only catalog must not expose layer decomposition rule")

	// 2. 同时启用特价与官方渠道：按并集开放 14 比例、layer 开关与全量分辨率并集
	dualMode := AggregateActiveImageCatalogModels([]MediaAccountRecord{
		{
			ID:          1,
			Status:      MediaAccountStatusActive,
			Schedulable: true,
			AdapterType: ImageAdapterMaiTokenSeedreamEco,
			SupportedModels: []MediaAccountModelBinding{
				{LogicalModel: ImageModelSeedream55, AllowedResolutions: []string{"1K", "2K", "3K"}, Enabled: true},
			},
		},
		{
			ID:          2,
			Status:      MediaAccountStatusActive,
			Schedulable: true,
			AdapterType: VideoAdapterMaiToken,
			SupportedModels: []MediaAccountModelBinding{
				{LogicalModel: ImageModelSeedream55, AllowedResolutions: []string{"1K", "1.5K", "2K"}, Enabled: true},
			},
		},
	})
	require.Len(t, dualMode, 1)
	require.Equal(t, []string{"1K", "1.5K", "2K", "3K"}, dualMode[0].ImageSizes)
	require.Len(t, dualMode[0].ImageRatios, 14)
	require.Len(t, dualMode[0].Rules, 1)
	require.Equal(t, "layer", dualMode[0].Rules[0]["field"])

	// 3. 存量定价配置（仅有 1K/2K 自定义价，且兜底 "*" 缺 3K）自动补齐 3K 默认单价且不覆盖管理员已自定义的既有价格
	defaultCfg := NewYingzoPricingService(newTestOSSSettingRepo(), nil, nil, nil, nil, nil, nil, nil).GetConfig(context.Background())
	require.InDelta(t, 0.70, defaultCfg.Tiers[YingzoTierDefault].Images["*"].ResolutionPrices["3K"], 1e-6)

	legacyRepo := newTestOSSSettingRepo()
	legacyPricingJSON := `{
		"tiers": {
			"yingzo": {
				"llm": {"default_multiplier": 1.0, "model_multipliers": {}},
				"images": {
					"seedream-5.5": {
						"resolution_prices": {"1K": 0.28, "2K": 0.48},
						"ref_image_price": 0.06,
						"free_ref_images": 0
					},
					"*": {
						"resolution_prices": {"1K": 0.35, "2K": 0.55, "4K": 0.95, "8K": 1.90}
					}
				},
				"videos": {},
				"audios": {}
			},
			"vip": {"llm": {"default_multiplier": 0.9, "model_multipliers": {}}, "images": {}, "videos": {}, "audios": {}},
			"svip": {"llm": {"default_multiplier": 0.8, "model_multipliers": {}}, "images": {}, "videos": {}, "audios": {}}
		}
	}`
	require.NoError(t, legacyRepo.Set(context.Background(), yingzoPricingSettingKey, legacyPricingJSON))
	pricingSvc := NewYingzoPricingService(legacyRepo, nil, nil, nil, nil, nil, nil, nil)

	cfg := pricingSvc.GetConfig(context.Background())
	sdPricing := cfg.Tiers[YingzoTierDefault].Images[ImageModelSeedream55]
	require.InDelta(t, 0.28, sdPricing.ResolutionPrices["1K"], 1e-6)
	require.InDelta(t, 0.48, sdPricing.ResolutionPrices["2K"], 1e-6)
	require.InDelta(t, 0.65, sdPricing.ResolutionPrices["3K"], 1e-6)

	wildcardPricing := cfg.Tiers[YingzoTierDefault].Images["*"]
	require.InDelta(t, 0.35, wildcardPricing.ResolutionPrices["1K"], 1e-6)
	require.InDelta(t, 0.55, wildcardPricing.ResolutionPrices["2K"], 1e-6)
	require.InDelta(t, 0.70, wildcardPricing.ResolutionPrices["3K"], 1e-6)
	require.InDelta(t, 0.95, wildcardPricing.ResolutionPrices["4K"], 1e-6)
	require.InDelta(t, 1.90, wildcardPricing.ResolutionPrices["8K"], 1e-6)

	// 若存量配置中 "*" 已显式自定义 3K 价格，绝不覆盖
	customWildcardRepo := newTestOSSSettingRepo()
	require.NoError(t, customWildcardRepo.Set(context.Background(), yingzoPricingSettingKey, `{
		"tiers": {
			"yingzo": {
				"llm": {"default_multiplier": 1.0, "model_multipliers": {}},
				"images": {
					"*": {"resolution_prices": {"1K": 0.30, "2K": 0.50, "3K": 0.80, "4K": 0.90, "8K": 1.80}}
				},
				"videos": {},
				"audios": {}
			}
		}
	}`))
	customWildcardCfg := NewYingzoPricingService(customWildcardRepo, nil, nil, nil, nil, nil, nil, nil).GetConfig(context.Background())
	require.InDelta(t, 0.80, customWildcardCfg.Tiers[YingzoTierDefault].Images["*"].ResolutionPrices["3K"], 1e-6)

	// 报价与像素分档实结（3 张混档：1K + 2K + 3K + 2 张参考图）
	q3k, u3k := pricingSvc.QuoteImage(context.Background(), YingzoTierDefault, ImageModelSeedream55, 3840, 2160, 2, 1, false, 0, "3K")
	require.InDelta(t, 0.65+2*0.06, q3k.EstimatedCost, 1e-6)
	require.Equal(t, 1, u3k.Tier3KCount)
	require.Equal(t, 0, u3k.Tier2KCount)
	require.Equal(t, 0, u3k.Tier1KCount)

	actual, actualUsage := pricingSvc.SettleImageActualCost(context.Background(), YingzoTierDefault, ImageModelSeedream55, 2, []MediaTaskOutput{
		{Width: 1536, Height: 1536}, // 2,359,296 <= 2.61M -> 1K (0.28)
		{Width: 2560, Height: 1440}, // 3,686,400 <= 6.00M -> 2K (0.48)
		{Width: 3840, Height: 2160}, // 8,294,400 >  6.00M -> 3K (0.65)
	}, 1024, 1024, "3K")
	require.InDelta(t, 0.28+0.48+0.65+2*0.06, actual, 1e-6)
	require.Equal(t, 1, actualUsage.Tier1KCount)
	require.Equal(t, 1, actualUsage.Tier2KCount)
	require.Equal(t, 1, actualUsage.Tier3KCount)

	// Admin 价格目录必须包含 "3K"（绝不被 unionOrderedStrings 过滤掉）
	adminResp, err := pricingSvc.GetAdminCatalogAndConfig(context.Background())
	require.NoError(t, err)
	var foundSeedream *YingzoAdminImageModelItem
	for i := range adminResp.ImageModels {
		if adminResp.ImageModels[i].ID == ImageModelSeedream55 {
			foundSeedream = &adminResp.ImageModels[i]
			break
		}
	}
	require.NotNil(t, foundSeedream)
	require.Equal(t, []string{"1K", "2K", "3K"}, foundSeedream.Resolutions)

	// 计费摘要包含 3K
	summary := pricingSvc.BuildImagePricingSummary(context.Background(), YingzoTierDefault, ImageModelSeedream55, []string{"1K", "1.5K", "2K", "3K"})
	require.Contains(t, summary, "1K/1.5K: ¥0.28/张")
	require.Contains(t, summary, "2K: ¥0.48/张")
	require.Contains(t, summary, "3K: ¥0.65/张")
}

func TestSeedream55_OfficialBigWxHFailoverToEco_AndContentFallback(t *testing.T) {
	png3K := encodeSolidTestPNG(t, 3072, 3072) // 9,437,184 px -> 3K 档

	// 模拟直链 CDN 返回 502，强制触发特价渠道降级走 /v1/images/{task_id}/content
	brokenCDN := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gateway"))
	}))
	defer brokenCDN.Close()

	var contentDownloads atomic.Int32
	var capturedEcoBody map[string]any
	ecoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &capturedEcoBody)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"task_id":"eco_big_1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/generations/eco_big_1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"task_id": "eco_big_1",
				"status":  "completed",
				"data":    []map[string]any{{"url": brokenCDN.URL + "/broken.png"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/eco_big_1/content":
			contentDownloads.Add(1)
			require.Equal(t, "Bearer sk-eco-fallback", r.Header.Get("Authorization"))
			w.Header().Set("Content-Type", "image/png")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(png3K)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ecoSrv.Close()

	var officialCalls atomic.Int32
	officialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		officialCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer officialSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[21] = 100.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(ecoSrv.Client())
	pricingSvc := NewYingzoPricingService(newTestOSSSettingRepo(), nil, nil, nil, nil, accSvc, nil, nil)

	// 官方优先级更高（priority=1），特价备选（priority=2）
	offAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Official-P1",
		Modality:    MediaModalityImage,
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     officialSrv.URL,
		APIKey:      "sk-off",
		Priority:    1,
		Weight:      100,
	})
	require.NoError(t, err)
	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Eco-P2",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMaiTokenSeedreamEco,
		BaseURL:     ecoSrv.URL,
		APIKey:      "sk-eco-fallback",
		Priority:    2,
		Weight:      100,
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetYingzoPricingService(pricingSvc)
	svc.SetHTTPClient(ecoSrv.Client())

	created, err := svc.CreateTask(context.Background(), 21, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-big-wxh", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input:    MediaTaskInput{Prompt: "超大画幅插画"},
		Params:   map[string]any{"resolution": "3072x3072"},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.65, created.EstimatedCost, 1e-6)

	// 官方前置检测到 3072x3072 (9.43M px) > 8.2944M px 官方上限，不发请求且不冷却账号，透明切换至特价渠道
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.Equal(t, int32(0), officialCalls.Load())
	offAccState, err := accRepo.GetByID(context.Background(), offAcc.ID)
	require.NoError(t, err)
	require.Equal(t, MediaAccountStatusActive, offAccState.Status)
	require.Empty(t, offAccState.LastError)
	require.Nil(t, offAccState.TempUnschedulableUntil)
	require.Equal(t, "3072x3072", capturedEcoBody["size"])
	require.Nil(t, capturedEcoBody["resolution"])

	// 轮询完成：直链 502 自动降级走 /v1/images/eco_big_1/content 并按 3K 结算 0.65 元
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.Equal(t, int32(1), contentDownloads.Load())
	doneTask, err := taskRepo.GetTaskByID(context.Background(), created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.InDelta(t, 0.65, doneTask.ActualCost, 1e-6)
	view := ToPublicVideoTaskView(doneTask)
	require.NotNil(t, view.Usage)
	require.Equal(t, 1, view.Usage.Tier3KCount)
}

type recordingMediaUsageRecorder struct {
	mu      sync.Mutex
	records []MediaUsageLogInput
}

func (r *recordingMediaUsageRecorder) RecordMediaUsageLog(_ context.Context, rec MediaUsageLogInput) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec)
	return nil
}

func (r *recordingMediaUsageRecorder) snapshot() []MediaUsageLogInput {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]MediaUsageLogInput, len(r.records))
	copy(out, r.records)
	return out
}

func TestSeedream55_UsageLogImageSizeMatches267MigrationCheck(t *testing.T) {
	content, err := migrations.FS.ReadFile("267_usage_logs_allow_3k_image_size.sql")
	require.NoError(t, err)
	normalizedSQL := strings.Join(strings.Fields(string(content)), " ")
	re := regexp.MustCompile(`image_size IN \(([^)]+)\)`)
	matches := re.FindStringSubmatch(normalizedSQL)
	require.Len(t, matches, 2)

	allowed := make(map[string]struct{})
	for _, token := range strings.Split(matches[1], ",") {
		allowed[strings.Trim(strings.TrimSpace(token), "'")] = struct{}{}
	}

	// 1. normalizeUsageLogImageSize 的全部返回值必须 100% 落入 267 迁移约束白名单
	for _, raw := range []string{"", "1k", "1K", "1.5k", "1.5K", "2K", "3k", "3K", "high", "HIGH", "4K", "8K", "auto", "unknown"} {
		got := normalizeUsageLogImageSize(raw)
		_, ok := allowed[got]
		require.True(t, ok, "normalizeUsageLogImageSize(%q) = %q must be allowed by 267 CHECK constraint", raw, got)
	}

	// 2. buildMediaTaskUsageLogInput 对 seedream-5.5 各类 1K/1.5K/2K/3K/自定义像素输出均准确且落入白名单
	cases := []struct {
		res      string
		wantSize string
	}{
		{"1K", "1K"},
		{"1.5K", "1.5K"},
		{"2K", "2K"},
		{"3K", "3K"},
		{"high", "3K"},
		{"3072x3072", "3K"},
		{"2560x1440", "2K"},
		{"2048x1152", "1K"},
	}
	for _, tc := range cases {
		task := &MediaTaskRecord{
			TaskID:        "med_check_size",
			UserID:        1,
			Modality:      MediaModalityImage,
			Model:         ImageModelSeedream55,
			UpstreamModel: "doubao-seedream-5.5",
			Params:        map[string]any{"resolution": tc.res, "ratio": "16:9"},
		}
		in := buildMediaTaskUsageLogInput(task, 0.65, 0.65, nil, map[string]any{"billing_stage": "settled"})
		require.NotNil(t, in.ImageSize, tc.res)
		require.Equal(t, tc.wantSize, *in.ImageSize, tc.res)
		_, ok := allowed[*in.ImageSize]
		require.True(t, ok, "built image_size %q must be allowed by 267 CHECK constraint", *in.ImageSize)
	}
}

func TestSeedream55_EcoSync200AndAsync202_BillingAndUsageLogRecorded(t *testing.T) {
	png3K := encodeSolidTestPNG(t, 3840, 2160) // 8,294,400 px -> 3K 档 (0.65)
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(png3K)
	}))
	defer cdnSrv.Close()

	var returnSync200 atomic.Bool
	ecoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			w.Header().Set("Content-Type", "application/json")
			if returnSync200.Load() {
				w.Header().Set("X-Task-ID", "eco_sync_billing_1")
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"created": 1700000000,
					"data":    []map[string]any{{"url": cdnSrv.URL + "/sync3k.png", "size": "3840x2160"}},
				})
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"task_id":"eco_async_billing_1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/generations/eco_async_billing_1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"task_id": "eco_async_billing_1",
				"status":  "completed",
				"data":    []map[string]any{{"url": cdnSrv.URL + "/async3k.png", "size": "3840x2160"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ecoSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[31] = 50.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(ecoSrv.Client())
	pricingSvc := NewYingzoPricingService(newTestOSSSettingRepo(), nil, nil, nil, nil, accSvc, nil, nil)
	usageRec := &recordingMediaUsageRecorder{}

	_, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Eco-Billing-Check",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMaiTokenSeedreamEco,
		BaseURL:     ecoSrv.URL,
		APIKey:      "sk-eco-billing",
		Priority:    1,
		Weight:      100,
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, usageRec, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetYingzoPricingService(pricingSvc)
	svc.SetHTTPClient(ecoSrv.Client())

	apiKeyID := int64(88)

	// 1. 异步 202 路径：3K + 2 张参考图 = 0.65 + 0.10 = 0.75 CNY
	returnSync200.Store(false)
	asyncCreated, err := svc.CreateTask(context.Background(), 31, &apiKeyID, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-eco-async-log", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input: MediaTaskInput{
			Prompt:          "异步3K记账测试",
			InputObjectKeys: []string{"transit/inputs/2026/12/27/31/r1.png", "transit/inputs/2026/12/27/31/r2.png"},
		},
		Params: map[string]any{"resolution": "3K", "ratio": "16:9"},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.75, asyncCreated.EstimatedCost, 1e-6)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), asyncCreated.TaskID)) // Submit
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), asyncCreated.TaskID)) // Poll & Settle

	// 2. 同步 200 直出路径：3K + 2 张参考图 = 0.75 CNY
	returnSync200.Store(true)
	syncCreated, err := svc.CreateTask(context.Background(), 31, &apiKeyID, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-eco-sync-log", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input: MediaTaskInput{
			Prompt:          "同步200直出3K记账测试",
			InputObjectKeys: []string{"transit/inputs/2026/12/27/31/r1.png", "transit/inputs/2026/12/27/31/r2.png"},
		},
		Params: map[string]any{"resolution": "3K", "ratio": "16:9"},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.75, syncCreated.EstimatedCost, 1e-6)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), syncCreated.TaskID)) // Submit 200 -> 一步结算落盘

	// 核验真实余额两次准确扣款 0.75 * 2 = 1.50，冻结归 0
	require.InDelta(t, 48.50, holdRepo.userBalances[31], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[31], 1e-6)

	// 核验 usage_logs 记录：两条任务均完整写入 precharged -> settled，且 image_size="3K", actual_cost=0.75, upstream_model="doubao-seedream-5.5"
	recs := usageRec.snapshot()
	byTask := make(map[string][]MediaUsageLogInput)
	for _, r := range recs {
		byTask[r.MediaTaskID] = append(byTask[r.MediaTaskID], r)
	}
	require.Len(t, byTask[asyncCreated.TaskID], 3) // precharged -> running -> settled
	require.Len(t, byTask[syncCreated.TaskID], 2)  // precharged -> settled

	for _, tid := range []string{asyncCreated.TaskID, syncCreated.TaskID} {
		list := byTask[tid]
		first := list[0]
		last := list[len(list)-1]
		require.Equal(t, apiKeyID, first.APIKeyID)
		require.Equal(t, "precharged", first.BillingMetadata["billing_stage"])
		require.NotNil(t, first.ImageSize)
		require.Equal(t, "3K", *first.ImageSize)

		require.Equal(t, apiKeyID, last.APIKeyID)
		require.Equal(t, "settled", last.BillingMetadata["billing_stage"])
		require.Equal(t, ImageAdapterMaiTokenSeedreamEco, last.BillingMetadata["adapter_type"])
		require.NotNil(t, last.UpstreamModel)
		require.Equal(t, "doubao-seedream-5.5", *last.UpstreamModel)
		require.NotNil(t, last.ImageSize)
		require.Equal(t, "3K", *last.ImageSize)
		require.Equal(t, 1, last.ImageCount)
		require.Equal(t, string(BillingModeImage), last.BillingMode)
		require.InDelta(t, 0.75, last.ActualCost, 1e-6)
	}
}
