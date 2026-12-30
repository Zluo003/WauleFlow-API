//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVipPromptCatalogAndAccountDefaults(t *testing.T) {
	meta, ok := GetVideoAdapterCatalogItem(VideoAdapterVipPrompt)
	require.True(t, ok)
	require.Equal(t, "VipPrompt", meta.Name)
	require.Equal(t, "https://vipprompt.cn", meta.DefaultBaseURL)
	expectedModels := []string{
		VideoModelKling45PreviewEco,
		VideoModelHappyWanEco,
		VideoModelHappyWanPrimeEco,
		VideoModelSeedance26Eco,
		VideoModelSeedance26FlashEco,
	}
	require.Equal(t, expectedModels, meta.DefaultModels)
	require.Equal(t, expectedModels, meta.RecommendedModels)
	require.Equal(t, vippromptUpstreamModelKling45Eco, meta.DefaultUpstreamModels[VideoModelKling45PreviewEco])
	require.Equal(t, vippromptUpstreamModelHappyWanEco, meta.DefaultUpstreamModels[VideoModelHappyWanEco])
	require.Equal(t, vippromptUpstreamModelHappyWanPrimeEco, meta.DefaultUpstreamModels[VideoModelHappyWanPrimeEco])
	require.Equal(t, vippromptUpstreamModelSeedance26Eco, meta.DefaultUpstreamModels[VideoModelSeedance26Eco])
	require.Equal(t, vippromptUpstreamModelSeedance26FlashEco, meta.DefaultUpstreamModels[VideoModelSeedance26FlashEco])
	require.Equal(t, []string{"480p", "1080p"}, meta.DefaultModelResolutions[VideoModelKling45PreviewEco])
	require.Equal(t, []string{"480p", "720p", "1080p"}, meta.DefaultModelResolutions[VideoModelHappyWanEco])
	require.Equal(t, []string{"480p", "720p", "1080p"}, meta.DefaultModelResolutions[VideoModelHappyWanPrimeEco])
	require.Equal(t, []string{"720p", "1080p", "4k"}, meta.DefaultModelResolutions[VideoModelSeedance26Eco])
	require.Equal(t, []string{"480p", "720p", "1080p"}, meta.DefaultModelResolutions[VideoModelSeedance26FlashEco])

	spec, ok := GetBuiltinVideoModelSpec(VideoModelKling45PreviewEco)
	require.True(t, ok)
	require.Equal(t, []string{VideoAdapterNSKeven, VideoAdapterVipPrompt}, spec.SupportedAdapters)
	require.Equal(t, 0, spec.MaxRefImages)
	require.Equal(t, 0, spec.MaxRefVideos)
	require.Equal(t, 0, spec.MaxRefAudios)
	require.False(t, spec.SupportsDraftMode)

	// 验证四款全能特价模型能力与对应官方版完全一致
	capabilityPairs := []struct {
		officialID string
		ecoID      string
		label      string
		adapters   []string
	}{
		{VideoModelHappyWan, VideoModelHappyWanEco, "HappyWan 特价", []string{VideoAdapterNSKeven, VideoAdapterVipPrompt}},
		{VideoModelHappyWanPrime, VideoModelHappyWanPrimeEco, "HappyWan Prime 特价", []string{VideoAdapterVipPrompt}},
		{VideoModelSeedance26, VideoModelSeedance26Eco, "Seedance 2.6 特价", []string{VideoAdapterVipPrompt}},
		{VideoModelSeedance26Flash, VideoModelSeedance26FlashEco, "Seedance 2.6 Flash 特价", []string{VideoAdapterVipPrompt}},
	}
	for _, pair := range capabilityPairs {
		officialSpec, ok := GetBuiltinVideoModelSpec(pair.officialID)
		require.True(t, ok, pair.officialID)
		ecoSpec, ok := GetBuiltinVideoModelSpec(pair.ecoID)
		require.True(t, ok, pair.ecoID)
		require.Equal(t, pair.label, ecoSpec.Label)
		require.Equal(t, pair.label, lookupFriendlyModelLabel(pair.ecoID))
		require.Equal(t, officialSpec.Family, ecoSpec.Family)
		require.Equal(t, officialSpec.MinDuration, ecoSpec.MinDuration)
		require.Equal(t, officialSpec.MaxDuration, ecoSpec.MaxDuration)
		require.Equal(t, officialSpec.DefaultDuration, ecoSpec.DefaultDuration)
		require.Equal(t, officialSpec.DefaultResolution, ecoSpec.DefaultResolution)
		require.Equal(t, officialSpec.Resolutions, ecoSpec.Resolutions)
		require.Equal(t, officialSpec.Ratios, ecoSpec.Ratios)
		require.Equal(t, officialSpec.SupportsRetake, ecoSpec.SupportsRetake)
		require.Equal(t, officialSpec.SupportsAudio, ecoSpec.SupportsAudio)
		require.Equal(t, officialSpec.SupportsReferenceOrder, ecoSpec.SupportsReferenceOrder)
		require.Equal(t, officialSpec.MaxRefImages, ecoSpec.MaxRefImages)
		require.Equal(t, officialSpec.MaxRefVideos, ecoSpec.MaxRefVideos)
		require.Equal(t, officialSpec.MaxRefAudios, ecoSpec.MaxRefAudios)
		require.Equal(t, officialSpec.MaxTotalRefs, ecoSpec.MaxTotalRefs)
		require.Equal(t, officialSpec.OutputDurationOnlyBilling, ecoSpec.OutputDurationOnlyBilling)
		require.Equal(t, pair.adapters, ecoSpec.SupportedAdapters)
		require.True(t, ecoSpec.SupportsPerRequestBilling)
		require.False(t, ecoSpec.SupportsDraftMode)
	}

	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})

	acc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "vipprompt-default",
		Modality:    MediaModalityVideo,
		AdapterType: VideoAdapterVipPrompt,
		APIKey:      "sk-vipprompt-key",
	})
	require.NoError(t, err)
	require.Equal(t, "https://vipprompt.cn", acc.BaseURL)
	require.Len(t, acc.SupportedModels, 5)
	require.Equal(t, VideoModelKling45PreviewEco, acc.SupportedModels[0].LogicalModel)
	require.Equal(t, "Lz-kling-4.5-条", acc.SupportedModels[0].UpstreamModel)
	require.Equal(t, []string{"480p", "1080p"}, acc.SupportedModels[0].AllowedResolutions)
	require.Equal(t, VideoModelHappyWanEco, acc.SupportedModels[1].LogicalModel)
	require.Equal(t, "happywan-官key", acc.SupportedModels[1].UpstreamModel)
	require.Equal(t, []string{"480p", "720p", "1080p"}, acc.SupportedModels[1].AllowedResolutions)
	require.Equal(t, VideoModelHappyWanPrimeEco, acc.SupportedModels[2].LogicalModel)
	require.Equal(t, "happywan-prime-官key", acc.SupportedModels[2].UpstreamModel)
	require.Equal(t, []string{"480p", "720p", "1080p"}, acc.SupportedModels[2].AllowedResolutions)
	require.Equal(t, VideoModelSeedance26Eco, acc.SupportedModels[3].LogicalModel)
	require.Equal(t, "Lz-sd-2.6", acc.SupportedModels[3].UpstreamModel)
	require.Equal(t, []string{"720p", "1080p", "4k"}, acc.SupportedModels[3].AllowedResolutions)
	require.Equal(t, VideoModelSeedance26FlashEco, acc.SupportedModels[4].LogicalModel)
	require.Equal(t, "Lz-sd-2.6-flash", acc.SupportedModels[4].UpstreamModel)
	require.Equal(t, []string{"480p", "720p", "1080p"}, acc.SupportedModels[4].AllowedResolutions)
	for _, m := range acc.SupportedModels {
		require.True(t, m.Enabled)
	}
}

func TestVipPromptSubmit_TextAndFrames_ConstraintsAndCustomUpstream(t *testing.T) {
	var capturedBodies []map[string]any
	var capturedHeaders []http.Header

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v1/videos", r.URL.Path)
		require.Equal(t, "Bearer sk-vipprompt-secret", r.Header.Get("Authorization"))
		capturedHeaders = append(capturedHeaders, r.Header.Clone())

		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		capturedBodies = append(capturedBodies, body)

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Task-Id", "lf-task-header-fallback")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":             true,
			"status":         "accepted",
			"id":             "lf-task-001",
			"task_id":        "lf-task-001",
			"taskId":         "lf-task-001",
			"phase":          "preparing",
			"upstreamTaskId": "",
		})
	}))
	defer srv.Close()

	adapter := NewVipPromptVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{BaseURL: srv.URL + "/v1", APIKey: "sk-vipprompt-secret"}

	// 1. 480p 文生：默认上游 Lz-kling-4.5-条、大写 480P、整数 duration、合法 X-LF-Task-ID，严禁多余字段
	res1, err := adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		TaskID:           "med_task_20261230_001",
		LogicalModel:     VideoModelKling45PreviewEco,
		UpstreamModel:    VideoModelKling45PreviewEco,
		Prompt:           "雨夜霓虹巷口，镜头缓慢推进",
		Resolution:       "480p",
		Duration:         8,
		DurationExplicit: true,
		Ratio:            "16:9",
	})
	require.NoError(t, err)
	require.Equal(t, "lf-task-001", res1.UpstreamTaskID)
	require.Equal(t, "med_task_20261230_001", capturedHeaders[0].Get("X-LF-Task-ID"))
	require.Empty(t, capturedHeaders[0].Get("Idempotency-Key"))
	require.Equal(t, "Lz-kling-4.5-条", capturedBodies[0]["model"])
	require.Equal(t, "480P", capturedBodies[0]["resolution"])
	require.Equal(t, float64(8), capturedBodies[0]["duration"])
	require.Equal(t, "16:9", capturedBodies[0]["ratio"])
	for _, forbidden := range []string{"first_frame_url", "last_frame_url", "media", "video_mode", "videoUrls", "draft", "generate_audio", "seed", "watermark", "seconds"} {
		_, exists := capturedBodies[0][forbidden]
		require.Falsef(t, exists, "vipprompt text submit must not send %q", forbidden)
	}

	// 2. 1080p 首尾帧 + 自定义上游模型名
	res2, err := adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		TaskID:           "med_task_20261230_002",
		LogicalModel:     VideoModelKling45PreviewEco,
		UpstreamModel:    "Lz-kling-4.5-pro-条",
		Prompt:           "首帧起势，尾帧定格收招",
		Resolution:       "1080p",
		Duration:         10,
		DurationExplicit: true,
		Ratio:            "9:16",
		FirstFrameURL:    "https://oss.example.com/first.jpg",
		LastFrameURL:     "https://oss.example.com/last.jpg",
	})
	require.NoError(t, err)
	require.Equal(t, "lf-task-001", res2.UpstreamTaskID)
	require.Equal(t, "Lz-kling-4.5-pro-条", capturedBodies[1]["model"])
	require.Equal(t, "1080P", capturedBodies[1]["resolution"])
	require.Equal(t, float64(10), capturedBodies[1]["duration"])
	require.Equal(t, "https://oss.example.com/first.jpg", capturedBodies[1]["first_frame_url"])
	require.Equal(t, "https://oss.example.com/last.jpg", capturedBodies[1]["last_frame_url"])
	_, hasMedia := capturedBodies[1]["media"]
	require.False(t, hasMedia)

	// 3. 拒绝参考图/视频/音频、拒绝单独尾帧、拒绝样片转正、拒绝非 480p/1080p
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel: VideoModelKling45PreviewEco,
		Prompt:       "ref",
		Resolution:   "1080p",
		Duration:     5,
		ImageURLs:    []string{"https://oss.example.com/ref.jpg"},
	})
	require.Error(t, err)
	var upErr *UpstreamVideoError
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, "VIPPROMPT_UNSUPPORTED_REFERENCES", upErr.Code)

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel: VideoModelKling45PreviewEco,
		Prompt:       "last only",
		Resolution:   "1080p",
		Duration:     5,
		LastFrameURL: "https://oss.example.com/last.jpg",
	})
	require.Error(t, err)
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, "FIRST_FRAME_REQUIRED", upErr.Code)

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel: VideoModelKling45PreviewEco,
		Prompt:       "draft upgrade",
		Resolution:   "1080p",
		DraftTaskID:  "draft-123",
	})
	require.Error(t, err)
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, "DRAFT_MODE_NOT_SUPPORTED", upErr.Code)

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel: VideoModelKling45PreviewEco,
		Prompt:       "720p invalid",
		Resolution:   "720p",
		Duration:     5,
	})
	require.Error(t, err)
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, "INVALID_RESOLUTION", upErr.Code)
}

func TestVipPromptPoll_StatusRules_404_ReleasePending_And_RedirectDownload(t *testing.T) {
	var cdnAuthSeen atomic.Value
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnAuthSeen.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("vipprompt-mp4-bytes"))
	}))
	defer cdnSrv.Close()

	var pollCount int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v/lf-task-999.mp4" {
			http.Redirect(w, r, cdnSrv.URL+"/final.mp4", http.StatusFound)
			return
		}
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/v1/videos/tasks/lf-task-999", r.URL.Path)
		require.Equal(t, "Bearer sk-vip-poll", r.Header.Get("Authorization"))
		require.Equal(t, "lf-task-999", r.Header.Get("X-LF-Task-ID"))

		n := atomic.AddInt32(&pollCount, 1)
		w.Header().Set("Content-Type", "application/json")
		switch n {
		case 1:
			// 文档红线：单次 404 不得判失败，保持运行继续轮询
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "task not found yet"})
		case 2:
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     true,
				"status": "accepted",
				"phase":  "queued",
				"id":     "lf-task-999",
			})
		case 3:
			// 文档红线：succeeded 但无视频地址时不得判失败或无输出成功
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     true,
				"status": "succeeded",
				"id":     "lf-task-999",
			})
		case 4:
			// 相对路径 /v/... 自动拼接站点地址，且下载跟随 302 剥离跨域 Authorization
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":            true,
				"status":        "succeeded",
				"id":            "lf-task-999",
				"video_url":     "/v/lf-task-999.mp4",
				"billingStatus": "settled",
			})
		case 5:
			// 文档红线：failed 但 billingStatus=release_pending 仍需继续查询
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":            true,
				"status":        "failed",
				"id":            "lf-task-999",
				"error":         "内容未通过安全检查",
				"billingStatus": "release_pending",
			})
		default:
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":            true,
				"status":        "failed",
				"id":            "lf-task-999",
				"error":         "内容未通过安全检查",
				"billingStatus": "released",
			})
		}
	}))
	defer srv.Close()

	adapter := NewVipPromptVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{BaseURL: srv.URL, APIKey: "sk-vip-poll"}

	p1, err := adapter.Poll(context.Background(), creds, "lf-task-999", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusRunning, p1.Status)
	require.True(t, p1.TransientRetry)

	p2, err := adapter.Poll(context.Background(), creds, "lf-task-999", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusQueued, p2.Status)
	require.Equal(t, 25, p2.Progress)

	p3, err := adapter.Poll(context.Background(), creds, "lf-task-999", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusRunning, p3.Status)
	require.True(t, p3.TransientRetry)

	p4, err := adapter.Poll(context.Background(), creds, "lf-task-999", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, p4.Status)
	require.Len(t, p4.Outputs, 1)
	require.Equal(t, srv.URL+"/v/lf-task-999.mp4", p4.Outputs[0].SourceURL)

	// 验证跨域 302 下载不向跳转目标泄露 API Key
	bin, mime, err := downloadVideoBinary(context.Background(), srv.Client(), p4.Outputs[0].SourceURL, creds.APIKey)
	require.NoError(t, err)
	require.Equal(t, "video/mp4", mime)
	require.Equal(t, []byte("vipprompt-mp4-bytes"), bin)
	require.Equal(t, "", cdnAuthSeen.Load())

	p5, err := adapter.Poll(context.Background(), creds, "lf-task-999", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusRunning, p5.Status)
	require.True(t, p5.TransientRetry)

	p6, err := adapter.Poll(context.Background(), creds, "lf-task-999", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, p6.Status)
	require.Equal(t, "内容未通过安全检查", p6.ErrorMessage)
}

func TestVipPromptErrorClassification_TestConnection_And_Sanitize(t *testing.T) {
	// 402 积分不足应触发 Failover 与冷却
	err402 := classifyVipPromptHTTPError(http.StatusPaymentRequired, nil, []byte(`{"error":{"message":"积分不足","type":"insufficient_quota"}}`))
	require.True(t, err402.ShouldFailover)
	require.True(t, err402.ShouldCooldown)
	require.Equal(t, "积分不足", err402.Message)

	// 400 参数错误不应 Failover
	err400 := classifyVipPromptHTTPError(http.StatusBadRequest, nil, []byte(`{"error":"invalid ratio"}`))
	require.False(t, err400.ShouldFailover)
	require.Equal(t, "invalid ratio", err400.Message)

	// 敏感词脱敏保护
	require.Equal(t, "video generation failed", sanitizePublicErrorText("vipprompt upstream error", "video generation failed"))
	require.Equal(t, "video generation failed", sanitizePublicErrorText("狼帧服务暂不可用", "video generation failed"))

	// TestConnection GET /v1/models
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/v1/models", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data": []map[string]any{
				{"id": "Lz-kling-4.5-条", "object": "model", "owned_by": "langframe"},
			},
		})
	}))
	defer srv.Close()

	adapter := NewVipPromptVideoAdapter(srv.Client())
	res, err := adapter.TestConnection(context.Background(), VideoAccountCredentials{BaseURL: srv.URL, APIKey: "sk-test"})
	require.NoError(t, err)
	require.True(t, res.OK)
	require.Contains(t, res.DetectedModels, "Lz-kling-4.5-条")
}

func TestVipPromptSubmit_HappyWanEco_And_PrimeEco_OmniRef_Frames_Edit_And_Pricing(t *testing.T) {
	var capturedBodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v1/videos", r.URL.Path)
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		capturedBodies = append(capturedBodies, body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": "accepted", "id": "lf-hw-001"})
	}))
	defer srv.Close()

	adapter := NewVipPromptVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{BaseURL: srv.URL, APIKey: "sk-vip-hw"}

	// 1. happywan-eco 全能多模态参考（默认上游 happywan-官key -> media 数组）
	_, err := adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		TaskID:           "med_hw_omni_1",
		LogicalModel:     VideoModelHappyWanEco,
		Prompt:           "人物参考 @图1，动作参考 @视频1，配音参考 @音频1",
		Resolution:       "720p",
		Duration:         10,
		DurationExplicit: true,
		Ratio:            "16:9",
		ImageURLs:        []string{"https://oss.example.com/char.png"},
		VideoURLs:        []string{"https://oss.example.com/motion.mp4"},
		AudioURLs:        []string{"https://oss.example.com/voice.wav"},
	})
	require.NoError(t, err)

	// 2. happywan-prime-eco 首尾帧 + 自定义上游模型 ID
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		TaskID:           "med_hwp_frames_1",
		LogicalModel:     VideoModelHappyWanPrimeEco,
		UpstreamModel:    "Lz-HappyWan-Prime-VIP",
		Prompt:           "从首帧平滑过渡至尾帧",
		Resolution:       "1080p",
		Duration:         15,
		DurationExplicit: true,
		Ratio:            "9:16",
		FirstFrameURL:    "https://oss.example.com/start.jpg",
		LastFrameURL:     "https://oss.example.com/end.jpg",
	})
	require.NoError(t, err)

	// 3. happywan-prime-eco 视频编辑模式（原片 5.2s 向上取整为 6s，固定 ratio=adaptive、video_mode=edit、videoUrls）
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		TaskID:              "med_hwp_edit_1",
		LogicalModel:        VideoModelHappyWanPrimeEco,
		TaskType:            VideoTaskTypeEdit,
		Prompt:              "把视频1中的晴天改为暴雨夜戏",
		Resolution:          "720p",
		Duration:            -1,
		DurationExplicit:    true,
		Ratio:               "16:9",
		VideoURLs:           []string{"https://oss.example.com/src.mp4"},
		InputVideoDurations: []float64{5.2},
	})
	require.NoError(t, err)

	// 4. 首尾帧与参考素材混用应直接拒绝
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:  VideoModelHappyWanPrimeEco,
		Prompt:        "conflict test",
		Resolution:    "720p",
		Duration:      5,
		FirstFrameURL: "https://oss.example.com/start.jpg",
		ImageURLs:     []string{"https://oss.example.com/ref.jpg"},
	})
	require.Error(t, err)
	var upErr *UpstreamVideoError
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, "CONFLICTING_FRAME_AND_REFERENCES", upErr.Code)

	require.Len(t, capturedBodies, 3)
	require.Equal(t, "happywan-官key", capturedBodies[0]["model"])
	require.Equal(t, "720P", capturedBodies[0]["resolution"])
	require.Equal(t, float64(10), capturedBodies[0]["duration"])
	media0, ok := capturedBodies[0]["media"].([]any)
	require.True(t, ok)
	require.Len(t, media0, 3)
	require.Equal(t, map[string]any{"type": "reference_image", "url": "https://oss.example.com/char.png"}, media0[0])
	require.Equal(t, map[string]any{"type": "reference_video", "url": "https://oss.example.com/motion.mp4"}, media0[1])
	require.Equal(t, map[string]any{"type": "reference_audio", "url": "https://oss.example.com/voice.wav"}, media0[2])
	_, hasVideoMode0 := capturedBodies[0]["video_mode"]
	require.False(t, hasVideoMode0)

	require.Equal(t, "Lz-HappyWan-Prime-VIP", capturedBodies[1]["model"])
	require.Equal(t, "1080P", capturedBodies[1]["resolution"])
	require.Equal(t, "https://oss.example.com/start.jpg", capturedBodies[1]["first_frame_url"])
	require.Equal(t, "https://oss.example.com/end.jpg", capturedBodies[1]["last_frame_url"])
	_, hasMedia1 := capturedBodies[1]["media"]
	require.False(t, hasMedia1)

	require.Equal(t, "happywan-prime-官key", capturedBodies[2]["model"])
	require.Equal(t, "edit", capturedBodies[2]["video_mode"])
	require.Equal(t, []any{"https://oss.example.com/src.mp4"}, capturedBodies[2]["videoUrls"])
	require.Equal(t, "adaptive", capturedBodies[2]["ratio"])
	require.Equal(t, float64(6), capturedBodies[2]["duration"])
	_, hasMedia2 := capturedBodies[2]["media"]
	require.False(t, hasMedia2)

	// 5. 价格配置中心默认报价与按次计费校验
	settingRepo := newSeedAudioMemSettingRepo()
	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, nil, nil, nil)
	ctx := context.Background()
	qDefault, _ := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelHappyWanPrimeEco, "1080p", 10, false, nil)
	require.InDelta(t, 4.20, qDefault.EstimatedCost, 1e-6)

	cfg := pricingSvc.GetConfig(ctx)
	entry := cfg.Tiers[YingzoTierDefault].Videos[VideoModelHappyWanPrimeEco]
	entry.BillingMode = VideoBillingModePerRequest
	entry.ResolutionPrices["1080p"] = YingzoVideoTierPrice{WithoutVideoRef: 3.5, WithVideoRef: 4.5}
	cfg.Tiers[YingzoTierDefault].Videos[VideoModelHappyWanPrimeEco] = entry
	_, err = pricingSvc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)
	qPerReq, uPerReq := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelHappyWanPrimeEco, "1080p", 30, false, nil)
	require.InDelta(t, 3.5, qPerReq.EstimatedCost, 1e-6)
	require.Equal(t, VideoBillingModePerRequest, uPerReq.BillingMode)
}

func TestVipPromptSubmit_Seedance26Eco_And_FlashEco_4K_RefLimits_And_Pricing(t *testing.T) {
	var capturedBodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		capturedBodies = append(capturedBodies, body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": "accepted", "id": "lf-sd26-001"})
	}))
	defer srv.Close()

	adapter := NewVipPromptVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{BaseURL: srv.URL, APIKey: "sk-vip-sd26"}

	// 1. seedance-2.6-eco 默认上游 Lz-sd-2.6 + 4K 大写分辨率 + 多模态参考
	_, err := adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		TaskID:           "med_sd26_eco_1",
		LogicalModel:     VideoModelSeedance26Eco,
		Prompt:           "按 @图1 生成 4K 电影级镜头",
		Resolution:       "4k",
		Duration:         12,
		DurationExplicit: true,
		Ratio:            "21:9",
		ImageURLs:        []string{"https://oss.example.com/hero.png"},
	})
	require.NoError(t, err)

	// 2. seedance-2.6-flash-eco 自定义上游 + 480P
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		TaskID:           "med_sd26_flash_eco_1",
		LogicalModel:     VideoModelSeedance26FlashEco,
		UpstreamModel:    "Lz-sd-2.6-flash-官KEY",
		Prompt:           "快速分镜预览",
		Resolution:       "480p",
		Duration:         8,
		DurationExplicit: true,
		Ratio:            "16:9",
	})
	require.NoError(t, err)

	// 3. seedance-2.6-eco 视频编辑模式（即使普通画幅不支持 adaptive，编辑模式仍合法发送 adaptive）
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		TaskID:              "med_sd26_eco_edit",
		LogicalModel:        VideoModelSeedance26Eco,
		TaskType:            VideoTaskTypeEdit,
		Prompt:              "替换背景为雪山",
		Resolution:          "1080p",
		VideoURLs:           []string{"https://oss.example.com/clip.mp4"},
		InputVideoDurations: []float64{7.4},
	})
	require.NoError(t, err)

	require.Len(t, capturedBodies, 3)
	require.Equal(t, "Lz-sd-2.6", capturedBodies[0]["model"])
	require.Equal(t, "4K", capturedBodies[0]["resolution"])
	require.Equal(t, "21:9", capturedBodies[0]["ratio"])
	require.Equal(t, float64(12), capturedBodies[0]["duration"])
	require.Equal(t, "Lz-sd-2.6-flash-官KEY", capturedBodies[1]["model"])
	require.Equal(t, "480P", capturedBodies[1]["resolution"])
	require.Equal(t, "edit", capturedBodies[2]["video_mode"])
	require.Equal(t, "adaptive", capturedBodies[2]["ratio"])
	require.Equal(t, float64(8), capturedBodies[2]["duration"])

	// 4. 能力边界负向校验（与官方 Seedance 2.6 / 2.6 Flash 完全一致）
	var upErr *UpstreamVideoError
	// 2.6 不支持 480p
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel: VideoModelSeedance26Eco,
		Prompt:       "bad res",
		Resolution:   "480p",
		Duration:     5,
	})
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, "INVALID_RESOLUTION", upErr.Code)

	// 2.6 Flash 不支持 4K
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel: VideoModelSeedance26FlashEco,
		Prompt:       "bad res",
		Resolution:   "4k",
		Duration:     5,
	})
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, "INVALID_RESOLUTION", upErr.Code)

	// 非编辑模式禁止 adaptive
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel: VideoModelSeedance26Eco,
		Prompt:       "bad ratio",
		Resolution:   "720p",
		Ratio:        "adaptive",
		Duration:     5,
	})
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, "INVALID_RATIO", upErr.Code)

	// 2.6 Flash 超过 10 张参考图被拒
	tooManyImgs := make([]string, 11)
	for i := range tooManyImgs {
		tooManyImgs[i] = "https://oss.example.com/img.png"
	}
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel: VideoModelSeedance26FlashEco,
		Prompt:       "too many imgs",
		Resolution:   "720p",
		Duration:     5,
		ImageURLs:    tooManyImgs,
	})
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, "TOO_MANY_REFERENCE_IMAGES", upErr.Code)

	// 5. 价格配置中心：仅按输出时长结算（忽略输入参考视频时长）且支持按次计费
	settingRepo := newSeedAudioMemSettingRepo()
	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, nil, nil, nil)
	ctx := context.Background()
	// seedance-2.6-eco 含参考视频 1080p：单价 1.40/s * 输出 5s = 7.00（不叠加 10s 输入视频时长）
	q26, _ := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelSeedance26Eco, "1080p", 5, true, []float64{10})
	require.InDelta(t, 7.00, q26.EstimatedCost, 1e-6)
	// seedance-2.6-flash-eco 480p 无参考视频：0.04/s * 10s = 0.40
	qFlash, _ := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelSeedance26FlashEco, "480p", 10, false, nil)
	require.InDelta(t, 0.40, qFlash.EstimatedCost, 1e-6)

	// 别名解析与下游目录规则核验（含 task_type 与 camera_fixed）
	for _, tc := range []struct {
		alias string
		want  string
	}{
		{"seedance-2-6-eco", VideoModelSeedance26Eco},
		{"seedance-2.6-lite", VideoModelSeedance26Eco},
		{"seedance-2-6-flash-eco", VideoModelSeedance26FlashEco},
		{"seedance-2.6-flash-lite", VideoModelSeedance26FlashEco},
		{"happywan-prime-lite", VideoModelHappyWanPrimeEco},
	} {
		resolved, ok := GetBuiltinVideoModelSpec(tc.alias)
		require.True(t, ok, tc.alias)
		require.Equal(t, tc.want, resolved.ID)
	}
	sd26EcoSpec, _ := GetBuiltinVideoModelSpec(VideoModelSeedance26Eco)
	cm := sd26EcoSpec.BuildCatalogMediaModel(nil)
	require.Equal(t, VideoModelSeedance26Eco, cm.ID)
	require.Len(t, cm.Rules, 2)
	require.Equal(t, "task_type", cm.Rules[0]["field"])
	require.Equal(t, "camera_fixed", cm.Rules[1]["field"])
}
