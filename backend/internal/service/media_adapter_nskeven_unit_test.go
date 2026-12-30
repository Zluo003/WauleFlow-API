//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNSKevenKling45PreviewEco_Catalog_Aliases_And_Pricing(t *testing.T) {
	// 1. 适配器目录校验
	meta, ok := GetVideoAdapterCatalogItem(VideoAdapterNSKeven)
	require.True(t, ok)
	require.Equal(t, "NSKeven", meta.Name)
	require.Equal(t, "https://newapi.nskeven.uk", meta.DefaultBaseURL)
	require.Equal(t, []string{VideoModelKling45PreviewEco, VideoModelHappyWanEco, VideoModelMagi25Eco}, meta.DefaultModels)
	require.Equal(t, VideoModelKling45Preview, meta.DefaultUpstreamModels[VideoModelKling45PreviewEco])
	require.Equal(t, nskevenUpstreamModelHappyWanEco, meta.DefaultUpstreamModels[VideoModelHappyWanEco])
	require.Equal(t, nskevenUpstreamModelMagi25Eco, meta.DefaultUpstreamModels[VideoModelMagi25Eco])
	require.Equal(t, []string{"480p", "1080p"}, meta.DefaultModelResolutions[VideoModelKling45PreviewEco])
	require.Equal(t, []string{"480p", "720p", "1080p"}, meta.DefaultModelResolutions[VideoModelHappyWanEco])
	require.Equal(t, []string{"1080p"}, meta.DefaultModelResolutions[VideoModelMagi25Eco])

	// 2. 逻辑模型规格与别名归一校验
	spec, ok := GetBuiltinVideoModelSpec(VideoModelKling45PreviewEco)
	require.True(t, ok)
	require.Equal(t, "Kling 4.5 Preview 特价", spec.Label)
	require.Equal(t, "kling", spec.Family)
	require.Equal(t, 4, spec.MinDuration)
	require.Equal(t, 45, spec.MaxDuration)
	require.Equal(t, 5, spec.DefaultDuration)
	require.Equal(t, "1080p", spec.DefaultResolution)
	require.Equal(t, []string{"480p", "1080p"}, spec.Resolutions)
	require.Equal(t, []string{"16:9", "4:3", "1:1", "3:4", "9:16", "21:9"}, spec.Ratios)
	require.Equal(t, 0, spec.MaxRefImages)
	require.Equal(t, 0, spec.MaxRefVideos)
	require.Equal(t, 0, spec.MaxRefAudios)
	require.True(t, spec.SupportsAudio)
	require.False(t, spec.SupportsReferenceOrder)
	require.False(t, spec.SupportsRetake)
	require.False(t, spec.SupportsDraftMode)
	require.Equal(t, []string{VideoAdapterNSKeven, VideoAdapterVipPrompt}, spec.SupportedAdapters)
	require.InDelta(t, 0.25, spec.PricePerSecond["480p"], 1e-6)
	require.InDelta(t, 0.75, spec.PricePerSecond["1080p"], 1e-6)

	for _, alias := range []string{
		"kling-4.5-eco",
		"kling-4.5-preview-lite",
		"kling-4-5-preview-eco",
		"kling_4_5_preview_eco",
		"kling4.5-eco",
		"KLING-4.5-PREVIEW-ECO",
	} {
		resolved, found := GetBuiltinVideoModelSpec(alias)
		require.Truef(t, found, "alias %q should resolve", alias)
		require.Equal(t, VideoModelKling45PreviewEco, resolved.ID)
	}

	// 3. 下游脱敏目录：特价版必须暴露 mode:["text","endFrameOptional"]、supports_draft_mode=false、且绝不附加 watermark 规则
	cm := spec.BuildCatalogMediaModel(nil)
	require.Equal(t, VideoModelKling45PreviewEco, cm.ID)
	require.Equal(t, "Kling 4.5 Preview 特价", cm.Label)
	require.False(t, cm.SupportsDraftMode)
	require.Equal(t, []any{"text", "endFrameOptional"}, cm.Mode)
	for _, r := range cm.Rules {
		require.NotEqual(t, "watermark", r["field"], "kling-4.5-preview-eco must not expose watermark rule")
		require.NotEqual(t, "seed", r["field"])
		require.NotEqual(t, "audio", r["field"])
	}
	// 官方版继续保留 watermark 规则不受影响
	officialSpec, ok := GetBuiltinVideoModelSpec(VideoModelKling45Preview)
	require.True(t, ok)
	officialCM := officialSpec.BuildCatalogMediaModel(nil)
	require.True(t, officialCM.SupportsDraftMode)
	hasWatermark := false
	for _, r := range officialCM.Rules {
		if r["field"] == "watermark" {
			hasWatermark = true
		}
	}
	require.True(t, hasWatermark, "official kling-4.5-preview must keep watermark rule")

	// 4. 价格配置中心：默认单价 + 存量 backfill + Admin 模型列表
	settingRepo := newSeedAudioMemSettingRepo()
	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, nil, nil, nil)
	ctx := context.Background()

	q480, _ := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelKling45PreviewEco, "480p", 5, false, nil)
	require.InDelta(t, 1.25, q480.EstimatedCost, 1e-6)
	q1080, _ := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelKling45PreviewEco, "1080p", 5, false, nil)
	require.InDelta(t, 3.75, q1080.EstimatedCost, 1e-6)

	adminPricing, err := pricingSvc.GetAdminCatalogAndConfig(ctx)
	require.NoError(t, err)
	foundAdminVid := false
	for _, vm := range adminPricing.VideoModels {
		if vm.ID == VideoModelKling45PreviewEco {
			foundAdminVid = true
			require.Equal(t, "Kling 4.5 Preview 特价", vm.Label)
			require.Equal(t, []string{"480p", "1080p"}, vm.Resolutions)
		}
	}
	require.True(t, foundAdminVid, "admin pricing must include kling-4.5-preview-eco")

	// 5. 账号创建默认填充
	accRepo := newMemMediaAccountRepo(newMemMediaTaskRepo())
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	acc, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "nskeven-default",
		Modality:    MediaModalityVideo,
		AdapterType: VideoAdapterNSKeven,
		APIKey:      "sk-nskeven-key",
	})
	require.NoError(t, err)
	require.Equal(t, "https://newapi.nskeven.uk", acc.BaseURL)
	require.Len(t, acc.SupportedModels, 3)
	require.Equal(t, VideoModelKling45PreviewEco, acc.SupportedModels[0].LogicalModel)
	require.Equal(t, VideoModelKling45Preview, acc.SupportedModels[0].UpstreamModel)
	require.Equal(t, []string{"480p", "1080p"}, acc.SupportedModels[0].AllowedResolutions)
	require.Equal(t, VideoModelHappyWanEco, acc.SupportedModels[1].LogicalModel)
	require.Equal(t, "happywan-nn", acc.SupportedModels[1].UpstreamModel)
	require.Equal(t, []string{"480p", "720p", "1080p"}, acc.SupportedModels[1].AllowedResolutions)
	require.Equal(t, VideoModelMagi25Eco, acc.SupportedModels[2].LogicalModel)
	require.Equal(t, "magi-2.5", acc.SupportedModels[2].UpstreamModel)
	require.Equal(t, []string{"1080p"}, acc.SupportedModels[2].AllowedResolutions)
}

func TestNSKevenVideoAdapter_Submit_DualModelMapping_Validation_And_ForbiddenFields(t *testing.T) {
	var mu sync.Mutex
	var capturedBodies []map[string]any
	var capturedRawJSON []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v1/video/generations", r.URL.Path)
		require.Equal(t, "Bearer sk-nskeven-secret", r.Header.Get("Authorization"))
		raw, _ := io.ReadAll(r.Body)
		var parsed map[string]any
		require.NoError(t, json.Unmarshal(raw, &parsed))
		mu.Lock()
		capturedBodies = append(capturedBodies, parsed)
		capturedRawJSON = append(capturedRawJSON, string(raw))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"task_id":"nsk_task_001"}`))
	}))
	defer srv.Close()

	adapter := NewNSKevenVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{BaseURL: srv.URL + "/v1", APIKey: "sk-nskeven-secret"}
	ctx := context.Background()

	boolTrue := true
	seedVal := int64(42)

	// 1. 480p 默认映射到 kling-4.5-preview，seconds 必须是字符串，绝不发送 draft/generate_audio/seed/watermark
	res480, err := adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelKling45PreviewEco,
		UpstreamModel:    VideoModelKling45Preview,
		Prompt:           "dawn mist over bamboo forest",
		Resolution:       "480p",
		Ratio:            "21:9",
		Duration:         8,
		DurationExplicit: true,
		Draft:            true, // 即使上层误置 Draft=true 也绝不发给上游
		GenerateAudio:    &boolTrue,
		Seed:             &seedVal,
		Watermark:        &boolTrue,
	})
	require.NoError(t, err)
	require.Equal(t, "nsk_task_001", res480.UpstreamTaskID)

	// 2. 1080p 默认映射到 kling-4.5-preview-1080p + 首尾帧 first_frame_url / last_frame_url
	_, err = adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelKling45PreviewEco,
		UpstreamModel:    VideoModelKling45Preview,
		Prompt:           "camera glides smoothly between frames",
		Resolution:       "1080p",
		Ratio:            "16:9",
		Duration:         15,
		DurationExplicit: true,
		FirstFrameURL:    "https://oss.example.com/first.png",
		LastFrameURL:     "https://oss.example.com/last.png",
	})
	require.NoError(t, err)

	// 3. 管理员配置了自定义上游模型名时保留自定义覆盖
	_, err = adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelKling45PreviewEco,
		UpstreamModel:    "custom-kling-4.5-channel",
		Prompt:           "custom override test",
		Resolution:       "1080p",
		Ratio:            "9:16",
		Duration:         5,
		DurationExplicit: true,
	})
	require.NoError(t, err)

	mu.Lock()
	require.Len(t, capturedBodies, 3)

	b0 := capturedBodies[0]
	require.Equal(t, "kling-4.5-preview", b0["model"])
	require.Equal(t, "480p", b0["resolution"])
	require.Equal(t, "21:9", b0["aspect_ratio"])
	sec0, okStr0 := b0["seconds"].(string)
	require.True(t, okStr0, "seconds MUST be JSON string, raw=%s", capturedRawJSON[0])
	require.Equal(t, "8", sec0)
	for _, forbidden := range []string{"draft", "draft_task_id", "generate_audio", "audio", "sound", "seed", "watermark"} {
		_, exists := b0[forbidden]
		require.Falsef(t, exists, "nskeven submit must never send %q", forbidden)
	}

	b1 := capturedBodies[1]
	require.Equal(t, "kling-4.5-preview-1080p", b1["model"])
	require.Equal(t, "1080p", b1["resolution"])
	sec1, okStr1 := b1["seconds"].(string)
	require.True(t, okStr1, "seconds MUST be JSON string, raw=%s", capturedRawJSON[1])
	require.Equal(t, "15", sec1)
	require.Equal(t, "https://oss.example.com/first.png", b1["first_frame_url"])
	require.Equal(t, "https://oss.example.com/last.png", b1["last_frame_url"])

	b2 := capturedBodies[2]
	require.Equal(t, "custom-kling-4.5-channel", b2["model"])
	mu.Unlock()

	// 4. 负向校验：draft_task_id / asset:// / 多图 / 音视频 / 仅有尾帧无首帧 / 非法时长 / 非法分辨率 / 非法画幅 均返回 400 且不 failover
	badCases := []struct {
		name string
		spec *UnifiedVideoJobSpec
	}{
		{
			name: "reject_draft_upgrade",
			spec: &UnifiedVideoJobSpec{LogicalModel: VideoModelKling45PreviewEco, DraftTaskID: "med_draft_1", Prompt: "x", Resolution: "1080p", Duration: 5},
		},
		{
			name: "reject_asset_uri",
			spec: &UnifiedVideoJobSpec{LogicalModel: VideoModelKling45PreviewEco, Prompt: "x", Resolution: "1080p", Duration: 5, FirstFrameURL: "asset://foo"},
		},
		{
			name: "reject_ref_images",
			spec: &UnifiedVideoJobSpec{LogicalModel: VideoModelKling45PreviewEco, Prompt: "x", Resolution: "1080p", Duration: 5, ImageURLs: []string{"https://a.com/1.png"}},
		},
		{
			name: "reject_ref_videos",
			spec: &UnifiedVideoJobSpec{LogicalModel: VideoModelKling45PreviewEco, Prompt: "x", Resolution: "1080p", Duration: 5, VideoURLs: []string{"https://a.com/1.mp4"}},
		},
		{
			name: "reject_ref_audios",
			spec: &UnifiedVideoJobSpec{LogicalModel: VideoModelKling45PreviewEco, Prompt: "x", Resolution: "1080p", Duration: 5, AudioURLs: []string{"https://a.com/1.mp3"}},
		},
		{
			name: "reject_last_without_first",
			spec: &UnifiedVideoJobSpec{LogicalModel: VideoModelKling45PreviewEco, Prompt: "x", Resolution: "1080p", Duration: 5, LastFrameURL: "https://a.com/last.png"},
		},
		{
			name: "reject_duration_below_4",
			spec: &UnifiedVideoJobSpec{LogicalModel: VideoModelKling45PreviewEco, Prompt: "x", Resolution: "1080p", Duration: 3, DurationExplicit: true},
		},
		{
			name: "reject_duration_above_45",
			spec: &UnifiedVideoJobSpec{LogicalModel: VideoModelKling45PreviewEco, Prompt: "x", Resolution: "1080p", Duration: 46, DurationExplicit: true},
		},
		{
			name: "reject_720p",
			spec: &UnifiedVideoJobSpec{LogicalModel: VideoModelKling45PreviewEco, Prompt: "x", Resolution: "720p", Duration: 5, DurationExplicit: true},
		},
		{
			name: "reject_adaptive_ratio",
			spec: &UnifiedVideoJobSpec{LogicalModel: VideoModelKling45PreviewEco, Prompt: "x", Resolution: "1080p", Ratio: "adaptive", Duration: 5, DurationExplicit: true},
		},
	}
	for _, tc := range badCases {
		_, badErr := adapter.Submit(ctx, creds, tc.spec)
		require.Errorf(t, badErr, "case %s must fail", tc.name)
		var upErr *UpstreamVideoError
		require.ErrorAs(t, badErr, &upErr)
		require.Equal(t, http.StatusBadRequest, upErr.HTTPStatus, "case %s", tc.name)
		require.False(t, upErr.ShouldFailover, "case %s must not failover", tc.name)
	}
}

func TestNSKevenVideoAdapter_Poll_StrictDataStatus_ErrorClassification_And_DownloadAuth(t *testing.T) {
	var pollStep atomic.Int32
	var lastContentAuth string
	var cdnAuth string

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("nskeven-real-mp4-binary"))
	}))
	defer cdnSrv.Close()

	var forceSubmitStatus atomic.Int32
	var forceSubmitBody atomic.Value
	forceSubmitBody.Store("")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/video/generations":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(int(forceSubmitStatus.Load()))
			_, _ = w.Write([]byte(forceSubmitBody.Load().(string)))

		case r.Method == http.MethodGet && r.URL.Path == "/v1/video/generations/nsk_poll_1":
			require.Equal(t, "Bearer sk-nskeven-poll", r.Header.Get("Authorization"))
			w.Header().Set("Content-Type", "application/json")
			step := pollStep.Add(1)
			switch step {
			case 1:
				// data.status=IN_PROGRESS，即使内层 data.data.status=SUCCESS、progress=100、fail_reason 非空也必须判为运行中！
				_, _ = w.Write([]byte(`{
					"code": "success",
					"data": {
						"task_id": "nsk_poll_1",
						"status": "IN_PROGRESS",
						"progress": "100%",
						"fail_reason": "transient warning",
						"data": {"status": "SUCCESS"}
					}
				}`))
			case 2:
				// NOT_START / QUEUED / UNKNOWN 枚举均保持排队/运行
				_, _ = w.Write([]byte(`{"code":"success","data":{"task_id":"nsk_poll_1","status":"NOT_START","progress":"0%"}}`))
			case 3:
				// SUCCESS 即使携带非空 fail_reason 也必须判为成功，且走 NeedsContentDownload（绝不直接裸连 result_url）
				_, _ = w.Write([]byte(`{
					"code": "success",
					"data": {
						"task_id": "nsk_poll_1",
						"status": "SUCCESS",
						"progress": "100%",
						"fail_reason": "non-empty stale reason",
						"duration": 8,
						"resolution": "480p",
						"data": {
							"status": "FAILED",
							"result_url": "https://private-nskeven.invalid/protected.mp4"
						}
					}
				}`))
			case 4:
				// FAILURE 必须原样透传 data.fail_reason
				_, _ = w.Write([]byte(`{
					"code": "success",
					"data": {
						"task_id": "nsk_poll_1",
						"status": "FAILURE",
						"progress": "0%",
						"fail_reason": "内容触发平台安全审核"
					}
				}`))
			}

		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/nsk_poll_1/content":
			lastContentAuth = r.Header.Get("Authorization")
			if lastContentAuth != "Bearer sk-nskeven-poll" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			// 模拟 302 跨域重定向到 CDN，验证 Authorization 在源站存在且在跨域 CDN 自动剥离
			http.Redirect(w, r, cdnSrv.URL+"/video.mp4", http.StatusFound)

		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			if r.Header.Get("Authorization") != "Bearer sk-nskeven-poll" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"code":"","message":"无效的令牌"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"kling-4.5-preview"},{"id":"kling-4.5-preview-1080p"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := NewNSKevenVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{BaseURL: srv.URL, APIKey: "sk-nskeven-poll"}
	ctx := context.Background()

	// 1. Poll 严格以 data.status 为唯一判据
	p1, err := adapter.Poll(ctx, creds, "nsk_poll_1", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusRunning, p1.Status)

	p2, err := adapter.Poll(ctx, creds, "nsk_poll_1", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusQueued, p2.Status)

	p3, err := adapter.Poll(ctx, creds, "nsk_poll_1", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, p3.Status)
	require.True(t, p3.NeedsContentDownload, "nskeven SUCCESS must use authenticated /v1/videos/{id}/content")
	require.Empty(t, p3.Outputs)
	require.Equal(t, 8, p3.ActualDuration)

	p4, err := adapter.Poll(ctx, creds, "nsk_poll_1", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, p4.Status)
	require.Equal(t, "内容触发平台安全审核", p4.ErrorMessage)

	// 2. DownloadContent 携带 Bearer 鉴权且跨域 302 自动剥离 Authorization
	bin, mime, err := adapter.DownloadContent(ctx, creds, "nsk_poll_1")
	require.NoError(t, err)
	require.Equal(t, "video/mp4", mime)
	require.Equal(t, []byte("nskeven-real-mp4-binary"), bin)
	require.Equal(t, "Bearer sk-nskeven-poll", lastContentAuth)
	require.Empty(t, cdnAuth, "cross-origin redirect must strip Authorization")

	// 3. 第八章错误分类：error.code 为空时按 error.message 区分 403 超时 vs 403 额度不足，以及 503 model_not_found / 429
	errCases := []struct {
		name     string
		status   int
		body     string
		failover bool
		cooldown bool
		trans    bool
		wantMsg  string
		wantCode string
	}{
		{
			name:     "403_submit_timeout",
			status:   http.StatusForbidden,
			body:     `{"error":{"code":"","type":"new_api_error","message":"提交任务超时，请稍后重试"}}`,
			failover: true,
			cooldown: false,
			trans:    true,
			wantMsg:  "提交任务超时，请稍后重试",
		},
		{
			name:     "403_insufficient_quota",
			status:   http.StatusForbidden,
			body:     `{"error":{"code":"","type":"insufficient_user_quota","message":"用户额度不足"}}`,
			failover: true,
			cooldown: true,
			trans:    false,
			wantMsg:  "用户额度不足",
		},
		{
			name:     "503_model_not_found",
			status:   http.StatusServiceUnavailable,
			body:     `{"error":{"code":"model_not_found","message":"当前分组下对于模型 kling-4.5-preview-1080p 无可用渠道"}}`,
			failover: true,
			cooldown: true,
			trans:    true,
			wantCode: "model_not_found",
		},
		{
			name:     "429_rate_limit",
			status:   http.StatusTooManyRequests,
			body:     `{"error":{"code":"","message":"请求过于频繁"}}`,
			failover: true,
			cooldown: true,
			trans:    true,
		},
	}
	for _, tc := range errCases {
		forceSubmitStatus.Store(int32(tc.status))
		forceSubmitBody.Store(tc.body)
		_, subErr := adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
			LogicalModel:     VideoModelKling45PreviewEco,
			Prompt:           "err test",
			Resolution:       "1080p",
			Duration:         5,
			DurationExplicit: true,
		})
		require.Error(t, subErr, tc.name)
		var upErr *UpstreamVideoError
		require.ErrorAs(t, subErr, &upErr, tc.name)
		require.Equal(t, tc.failover, upErr.ShouldFailover, tc.name)
		require.Equal(t, tc.cooldown, upErr.ShouldCooldown, tc.name)
		require.Equal(t, tc.trans, upErr.Transient, tc.name)
		if tc.wantMsg != "" {
			require.Equal(t, tc.wantMsg, upErr.Message, tc.name)
		}
		if tc.wantCode != "" {
			require.Equal(t, tc.wantCode, upErr.Code, tc.name)
		}
	}

	// 4. TestConnection 正常与 401 失败
	okRes, err := adapter.TestConnection(ctx, creds)
	require.NoError(t, err)
	require.True(t, okRes.OK)
	require.Equal(t, []string{"kling-4.5-preview", "kling-4.5-preview-1080p"}, okRes.DetectedModels)

	badRes, err := adapter.TestConnection(ctx, VideoAccountCredentials{BaseURL: srv.URL, APIKey: "wrong-key"})
	require.NoError(t, err)
	require.False(t, badRes.OK)
	require.Equal(t, http.StatusUnauthorized, badRes.HTTPStatus)
}

func TestNSKevenKling45PreviewEco_EndToEnd_NoDraftMeta_And_AuthenticatedOSSPersist(t *testing.T) {
	var contentAuthSeen string
	var submittedModel string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/video/generations":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			submittedModel, _ = body["model"].(string)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"task_id":"nsk_e2e_480"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/video/generations/nsk_e2e_480":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":"success","data":{"task_id":"nsk_e2e_480","status":"SUCCESS","progress":"100%","duration":6,"resolution":"480p"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/nsk_e2e_480/content":
			contentAuthSeen = r.Header.Get("Authorization")
			require.Equal(t, "Bearer sk-nskeven-e2e", contentAuthSeen)
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("nskeven-e2e-480p-mp4"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	ossSvc, _ := newTestOSSServiceForVideo(t)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(srv.Client())

	_, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "NSKeven-Eco-1",
		Modality:    MediaModalityVideo,
		AdapterType: VideoAdapterNSKeven,
		BaseURL:     srv.URL,
		APIKey:      "sk-nskeven-e2e",
		Status:      MediaAccountStatusActive,
	})
	require.NoError(t, err)

	settingRepo := newSeedAudioMemSettingRepo()
	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, accSvc, nil, nil)
	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[12] = 100.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)

	mediaSvc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	mediaSvc.SetMediaAccountService(accSvc)
	mediaSvc.SetYingzoPricingService(pricingSvc)
	mediaSvc.SetHTTPClient(srv.Client())

	// 1. 建单拒绝 draft=true 与 draft_task_id
	_, err = mediaSvc.CreateTask(ctx, 12, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-eco-draft", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45PreviewEco,
		Input:    MediaTaskInput{Prompt: "test draft rejected"},
		Params:   map[string]any{"resolution": "480p", "duration": 6, "draft": true},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "draft")

	// 2. 正常 480p 建单 + 提交 + 轮询 + 带鉴权下载转存 OSS + 按 480p 单价(0.25*6=1.50)结算
	created, err := mediaSvc.CreateTask(ctx, 12, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-eco-480", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45PreviewEco,
		Input:    MediaTaskInput{Prompt: "calm river under sunset"},
		Params:   map[string]any{"resolution": "480p", "duration": 6, "ratio": "16:9"},
	})
	require.NoError(t, err)
	require.InDelta(t, 1.50, created.EstimatedCost, 1e-6)

	taskRec, err := taskRepo.GetTaskByID(ctx, created.TaskID)
	require.NoError(t, err)
	handled, err := mediaSvc.submitVideoTaskViaAccountPool(ctx, taskRec)
	require.NoError(t, err)
	require.True(t, handled)
	require.Equal(t, "kling-4.5-preview", submittedModel)

	// 即使参数/poll 误注入 draft 字段，applyCompletedVideoDraftAndExtraMeta 也绝不写入 BillingMeta["draft"]
	taskRec.Params["draft"] = true
	require.NoError(t, mediaSvc.pollVideoTaskViaLockedAccount(ctx, taskRec))
	require.Equal(t, MediaTaskStatusSucceeded, taskRec.Status)
	require.Equal(t, "Bearer sk-nskeven-e2e", contentAuthSeen)
	require.InDelta(t, 1.50, taskRec.ActualCost, 1e-6)
	require.Len(t, taskRec.Outputs, 1)
	require.Equal(t, "video/mp4", taskRec.Outputs[0].MimeType)

	view := ToPublicMediaTaskView(taskRec)
	require.Nil(t, view.Draft, "kling-4.5-preview-eco 480p output must NEVER expose draft metadata")

	// 验证脱敏错误文本屏蔽 nskeven
	require.Equal(t, "video generation failed", sanitizePublicErrorText("nskeven upstream error", "video generation failed"))
}

func TestNSKevenHappyWanEco_Spec_SubmitLayouts_And_PerRequestBilling(t *testing.T) {
	ctx := context.Background()

	// 1. 规格与官方 HappyWan 能力完全对齐
	official, ok := GetBuiltinVideoModelSpec(VideoModelHappyWan)
	require.True(t, ok)
	eco, ok := GetBuiltinVideoModelSpec(VideoModelHappyWanEco)
	require.True(t, ok)
	require.Equal(t, "HappyWan 特价", eco.Label)
	require.Equal(t, official.Family, eco.Family)
	require.Equal(t, official.MinDuration, eco.MinDuration)
	require.Equal(t, official.MaxDuration, eco.MaxDuration)
	require.Equal(t, official.DefaultDuration, eco.DefaultDuration)
	require.Equal(t, official.DefaultResolution, eco.DefaultResolution)
	require.Equal(t, official.Resolutions, eco.Resolutions)
	require.Equal(t, official.Ratios, eco.Ratios)
	require.Equal(t, official.SupportsRetake, eco.SupportsRetake)
	require.Equal(t, official.SupportsAudio, eco.SupportsAudio)
	require.Equal(t, official.SupportsReferenceOrder, eco.SupportsReferenceOrder)
	require.Equal(t, official.MaxRefImages, eco.MaxRefImages)
	require.Equal(t, official.MaxRefVideos, eco.MaxRefVideos)
	require.Equal(t, official.MaxRefAudios, eco.MaxRefAudios)
	require.True(t, eco.SupportsPerRequestBilling)
	require.False(t, eco.SupportsDraftMode)
	require.Equal(t, []string{VideoAdapterNSKeven, VideoAdapterVipPrompt}, eco.SupportedAdapters)

	for _, alias := range []string{"happywan_eco", "happy-wan-eco", "happywan-lite", "happywan-special", "HAPPYWAN-ECO"} {
		resolved, found := GetBuiltinVideoModelSpec(alias)
		require.Truef(t, found, "alias %q should resolve", alias)
		require.Equal(t, VideoModelHappyWanEco, resolved.ID)
	}
	require.Equal(t, "HappyWan 特价", lookupFriendlyModelLabel("happywan-eco"))
	require.True(t, SupportsVideoPerRequestBilling(VideoModelHappyWanEco))
	require.True(t, SupportsVideoPerRequestBilling(VideoModelKling45PreviewEco))
	require.True(t, SupportsVideoPerRequestBilling("custom-model-eco"))
	require.False(t, SupportsVideoPerRequestBilling(VideoModelHappyWan))
	require.False(t, SupportsVideoPerRequestBilling(VideoModelKling45Preview))

	// 2. Submit 协议验证：默认 happywan-nn（4.1 扁平字段）、自定义 wan-3.0-1080（4.3 metadata.videos/audios）、自定义 doubao-seedance-*（4.2 metadata.content）
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/video/generations":
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			mu.Lock()
			bodies = append(bodies, body)
			idx := len(bodies)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"task_id":"nsk_hw_` + string(rune('0'+idx)) + `"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/video/generations/nsk_hw_4":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":"success","data":{"task_id":"nsk_hw_4","status":"SUCCESS","progress":"100%","duration":15,"resolution":"1080p"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/nsk_hw_4/content":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("happywan-eco-mp4"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := NewNSKevenVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{BaseURL: srv.URL, APIKey: "sk-nskeven-hw"}

	// 2a. 默认上游 happywan-nn + 4.1 扁平多模态参考
	_, err := adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelHappyWanEco,
		Prompt:           "按 @图1 与 @视频1 生成电影镜头",
		TranslatedPrompt: "按 @图1 与 @视频1 生成电影镜头",
		Resolution:       "720p",
		Ratio:            "16:9",
		Duration:         8,
		DurationExplicit: true,
		ImageURLs:        []string{"https://cdn.example.com/ref1.png"},
		VideoURLs:        []string{"https://cdn.example.com/ref1.mp4"},
		AudioURLs:        []string{"https://cdn.example.com/ref1.mp3"},
	})
	require.NoError(t, err)

	// 2b. 自定义上游 wan-3.0-1080（4.3 快线布局：images 顶层，videos/audios 在 metadata 内）
	_, err = adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelHappyWanEco,
		UpstreamModel:    "wan-3.0-1080",
		Prompt:           "快线参考生成",
		Resolution:       "1080p",
		Ratio:            "9:16",
		Duration:         10,
		DurationExplicit: true,
		ImageURLs:        []string{"https://cdn.example.com/a.png"},
		VideoURLs:        []string{"https://cdn.example.com/v.mp4"},
		AudioURLs:        []string{"https://cdn.example.com/a.mp3"},
	})
	require.NoError(t, err)

	// 2c. 自定义上游 doubao-seedance-2-0-fast-260128（4.2 metadata.content 布局）
	_, err = adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelHappyWanEco,
		UpstreamModel:    "doubao-seedance-2-0-fast-260128",
		Prompt:           "豆包通道自定义路由",
		Resolution:       "720p",
		Ratio:            "1:1",
		Duration:         6,
		DurationExplicit: true,
		ImageURLs:        []string{"https://cdn.example.com/d.png"},
		VideoURLs:        []string{"https://cdn.example.com/d.mp4"},
	})
	require.NoError(t, err)

	// 2d. 校验边界：禁止 asset:// 与首尾帧/多参考混用
	_, err = adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel: VideoModelHappyWanEco,
		Prompt:       "bad asset",
		ImageURLs:    []string{"asset://ast-123"},
	})
	require.Error(t, err)
	_, err = adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:  VideoModelHappyWanEco,
		Prompt:        "mix frame and ref",
		FirstFrameURL: "https://cdn.example.com/first.png",
		ImageURLs:     []string{"https://cdn.example.com/ref.png"},
	})
	require.Error(t, err)

	mu.Lock()
	require.Len(t, bodies, 3)
	// 验证 2a
	require.Equal(t, "happywan-nn", bodies[0]["model"])
	require.Equal(t, "8", bodies[0]["seconds"])
	require.Equal(t, "720p", bodies[0]["resolution"])
	require.Equal(t, "16:9", bodies[0]["aspect_ratio"])
	require.Equal(t, []any{"https://cdn.example.com/ref1.png"}, bodies[0]["images"])
	require.Equal(t, []any{"https://cdn.example.com/ref1.mp4"}, bodies[0]["videos"])
	require.Equal(t, []any{"https://cdn.example.com/ref1.mp3"}, bodies[0]["audios"])
	require.Nil(t, bodies[0]["metadata"])
	require.Nil(t, bodies[0]["generate_audio"])
	require.Nil(t, bodies[0]["seed"])
	// 验证 2b
	require.Equal(t, "wan-3.0-1080", bodies[1]["model"])
	require.Equal(t, "10", bodies[1]["seconds"])
	require.Equal(t, []any{"https://cdn.example.com/a.png"}, bodies[1]["images"])
	require.Nil(t, bodies[1]["videos"])
	require.Nil(t, bodies[1]["audios"])
	meta1, ok := bodies[1]["metadata"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, []any{"https://cdn.example.com/v.mp4"}, meta1["videos"])
	require.Equal(t, []any{"https://cdn.example.com/a.mp3"}, meta1["audios"])
	// 验证 2c
	require.Equal(t, "doubao-seedance-2-0-fast-260128", bodies[2]["model"])
	require.Nil(t, bodies[2]["images"])
	require.Nil(t, bodies[2]["resolution"])
	meta2, ok := bodies[2]["metadata"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "720p", meta2["resolution"])
	require.Equal(t, "1:1", meta2["ratio"])
	content2, ok := meta2["content"].([]any)
	require.True(t, ok)
	require.Len(t, content2, 2)
	mu.Unlock()

	// 3. 特价视频模型按次计费配置、报价、VIP 继承与任务端到端按次结算（不随时长变化）
	settingRepo := newSeedAudioMemSettingRepo()
	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, nil, nil, nil)
	adminRes, err := pricingSvc.GetAdminCatalogAndConfig(ctx)
	require.NoError(t, err)

	foundHappyWanEco := false
	foundKlingEco := false
	for _, vm := range adminRes.VideoModels {
		switch vm.ID {
		case VideoModelHappyWanEco:
			foundHappyWanEco = true
			require.True(t, vm.SupportsPerRequestBilling)
			require.Equal(t, []string{"480p", "720p", "1080p"}, vm.Resolutions)
		case VideoModelKling45PreviewEco:
			foundKlingEco = true
			require.True(t, vm.SupportsPerRequestBilling)
		case VideoModelHappyWan:
			require.False(t, vm.SupportsPerRequestBilling)
		}
	}
	require.True(t, foundHappyWanEco)
	require.True(t, foundKlingEco)

	// 将 happywan-eco 与 kling-4.5-preview-eco 切换为按次计费，且非特价 happywan 尝试传 per_request 应被忽略回退按秒
	cfg := pricingSvc.GetConfig(ctx)
	hwCfg := cfg.Tiers[YingzoTierDefault].Videos[VideoModelHappyWanEco]
	hwCfg.BillingMode = VideoBillingModePerRequest
	hwCfg.ResolutionPrices["1080p"] = YingzoVideoTierPrice{WithoutVideoRef: 2.50, WithVideoRef: 3.80}
	cfg.Tiers[YingzoTierDefault].Videos[VideoModelHappyWanEco] = hwCfg

	klingCfg := cfg.Tiers[YingzoTierDefault].Videos[VideoModelKling45PreviewEco]
	klingCfg.BillingMode = VideoBillingModePerRequest
	klingCfg.ResolutionPrices["480p"] = YingzoVideoTierPrice{WithoutVideoRef: 1.20, WithVideoRef: 1.20}
	cfg.Tiers[YingzoTierDefault].Videos[VideoModelKling45PreviewEco] = klingCfg

	// VIP 档仅配置单价未单独填 BillingMode，应自动继承 yingzo 档的 per_request
	cfg.Tiers[YingzoTierVIP].Videos[VideoModelHappyWanEco] = YingzoVideoModelPricing{
		ResolutionPrices: map[string]YingzoVideoTierPrice{
			"1080p": {WithoutVideoRef: 2.00, WithVideoRef: 3.00},
		},
	}

	// 非特价模型传 per_request 会被规范化为 per_second
	officialCfg := cfg.Tiers[YingzoTierDefault].Videos[VideoModelHappyWan]
	officialCfg.BillingMode = VideoBillingModePerRequest
	cfg.Tiers[YingzoTierDefault].Videos[VideoModelHappyWan] = officialCfg

	savedCfg, err := pricingSvc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)
	require.Equal(t, VideoBillingModePerRequest, savedCfg.Tiers[YingzoTierDefault].Videos[VideoModelHappyWanEco].BillingMode)
	require.Equal(t, VideoBillingModePerRequest, savedCfg.Tiers[YingzoTierDefault].Videos[VideoModelKling45PreviewEco].BillingMode)
	require.Equal(t, VideoBillingModePerSecond, savedCfg.Tiers[YingzoTierDefault].Videos[VideoModelHappyWan].BillingMode)

	// 按次报价：5 秒与 30 秒应得出完全相同费用
	q5, u5 := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelHappyWanEco, "1080p", 5, false, nil)
	q30, u30 := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelHappyWanEco, "1080p", 30, false, nil)
	require.InDelta(t, 2.50, q5.EstimatedCost, 1e-6)
	require.InDelta(t, 2.50, q30.EstimatedCost, 1e-6)
	require.Equal(t, VideoBillingModePerRequest, u5.BillingMode)
	require.Equal(t, 0, u5.BillingSeconds)
	require.Equal(t, VideoBillingModePerRequest, u30.BillingMode)
	require.Contains(t, q5.PricingRule, "按次计费")

	// 含参考视频按 WithVideoRef 按次计费
	qRef, _ := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelHappyWanEco, "1080p", 15, true, []float64{10})
	require.InDelta(t, 3.80, qRef.EstimatedCost, 1e-6)

	// VIP 档继承 per_request 并采用 VIP 单次价
	qVip, uVip := pricingSvc.QuoteVideo(ctx, YingzoTierVIP, VideoModelHappyWanEco, "1080p", 20, false, nil)
	require.InDelta(t, 2.00, qVip.EstimatedCost, 1e-6)
	require.Equal(t, VideoBillingModePerRequest, uVip.BillingMode)

	// Kling 特价同样支持按次计费
	qKling, uKling := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelKling45PreviewEco, "480p", 45, false, nil)
	require.InDelta(t, 1.20, qKling.EstimatedCost, 1e-6)
	require.Equal(t, VideoBillingModePerRequest, uKling.BillingMode)

	// 端到端任务按次结算：即使实际产出 15 秒，仍按 1080p 按次单价 2.50 结算
	ossSvc, _ := newTestOSSServiceForVideo(t)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(srv.Client())
	_, err = accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "NSKeven-HappyWan-Eco",
		Modality:    MediaModalityVideo,
		AdapterType: VideoAdapterNSKeven,
		BaseURL:     srv.URL,
		APIKey:      "sk-nskeven-hw",
		Status:      MediaAccountStatusActive,
		SupportedModels: []MediaAccountModelBinding{
			{
				LogicalModel:       VideoModelHappyWanEco,
				UpstreamModel:      "happywan-custom-v2",
				AllowedResolutions: []string{"480p", "720p", "1080p"},
				Enabled:            true,
			},
		},
	})
	require.NoError(t, err)

	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[15] = 50.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	mediaSvc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	mediaSvc.SetMediaAccountService(accSvc)
	mediaSvc.SetYingzoPricingService(pricingSvc)
	mediaSvc.SetHTTPClient(srv.Client())

	created, err := mediaSvc.CreateTask(ctx, 15, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-hw-eco-per-req", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelHappyWanEco,
		Input:    MediaTaskInput{Prompt: "cinematic mountain sunrise"},
		Params:   map[string]any{"resolution": "1080p", "duration": 15, "ratio": "16:9"},
	})
	require.NoError(t, err)
	require.InDelta(t, 2.50, created.EstimatedCost, 1e-6)

	taskRec, err := taskRepo.GetTaskByID(ctx, created.TaskID)
	require.NoError(t, err)
	handled, err := mediaSvc.submitVideoTaskViaAccountPool(ctx, taskRec)
	require.NoError(t, err)
	require.True(t, handled)
	require.NoError(t, mediaSvc.pollVideoTaskViaLockedAccount(ctx, taskRec))
	require.Equal(t, MediaTaskStatusSucceeded, taskRec.Status)
	require.InDelta(t, 2.50, taskRec.ActualCost, 1e-6)
	require.Equal(t, VideoBillingModePerRequest, taskRec.BillingMeta["billing_mode"])

	mu.Lock()
	require.Len(t, bodies, 4)
	require.Equal(t, "happywan-custom-v2", bodies[3]["model"])
	require.Equal(t, "15", bodies[3]["seconds"])
	mu.Unlock()
}

func TestNSKevenMagi25Eco_Spec_Submit_And_PerRequestBilling(t *testing.T) {
	ctx := context.Background()

	// 1. 规格校验：4-30s、仅 1080p、50 图 / 10 视频 / 10 音频、70 总上限、标准 6 画幅 + adaptive、支持原声与按次计费
	spec, ok := GetBuiltinVideoModelSpec(VideoModelMagi25Eco)
	require.True(t, ok)
	require.Equal(t, "Magi-2.5 特价", spec.Label)
	require.Equal(t, "magi", spec.Family)
	require.Equal(t, 4, spec.MinDuration)
	require.Equal(t, 30, spec.MaxDuration)
	require.Equal(t, "1080p", spec.DefaultResolution)
	require.Equal(t, []string{"1080p"}, spec.Resolutions)
	require.Equal(t, []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "adaptive"}, spec.Ratios)
	require.Equal(t, 50, spec.MaxRefImages)
	require.Equal(t, 10, spec.MaxRefVideos)
	require.Equal(t, 10, spec.MaxRefAudios)
	require.Equal(t, 70, spec.MaxTotalRefs)
	require.True(t, spec.SupportsAudio)
	require.True(t, spec.SupportsRetake)
	require.True(t, spec.SupportsReferenceOrder)
	require.True(t, spec.SupportsPerRequestBilling)
	require.False(t, spec.SupportsDraftMode)
	require.Equal(t, []string{VideoAdapterNSKeven}, spec.SupportedAdapters)

	for _, alias := range []string{"magi-2.5", "magi-2-5", "magi_2_5", "magi-2.5-lite", "sand-magi-2.5", "MAGI-2.5-ECO"} {
		resolved, found := GetBuiltinVideoModelSpec(alias)
		require.Truef(t, found, "alias %q should resolve", alias)
		require.Equal(t, VideoModelMagi25Eco, resolved.ID)
	}
	require.Equal(t, "Magi-2.5 特价", lookupFriendlyModelLabel("magi-2.5-eco"))
	require.True(t, SupportsVideoPerRequestBilling(VideoModelMagi25Eco))

	// 2. Submit 校验：默认上游 magi-2.5 + 支持自定义上游名；仅允许 1080p；4..30s；拒绝 720p 与 31s
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"task_id":"nsk_magi25_1"}`))
	}))
	defer srv.Close()

	adapter := NewNSKevenVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{BaseURL: srv.URL, APIKey: "sk-nskeven-magi"}

	// 默认上游 magi-2.5 + 1080p + 21:9 + 多模态参考
	_, err := adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMagi25Eco,
		Prompt:           "主角 @图1 伴随 @音频1 与 @视频1 运镜穿过雨夜长街",
		TranslatedPrompt: "主角 @图1 伴随 @音频1 与 @视频1 运镜穿过雨夜长街",
		Resolution:       "1080p",
		Ratio:            "21:9",
		Duration:         12,
		DurationExplicit: true,
		ImageURLs:        []string{"https://cdn.example.com/face.png"},
		VideoURLs:        []string{"https://cdn.example.com/cam.mp4"},
		AudioURLs:        []string{"https://cdn.example.com/voice.mp3"},
	})
	require.NoError(t, err)

	// 自定义上游模型名
	_, err = adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMagi25Eco,
		UpstreamModel:    "magi-2.5-turbo",
		Prompt:           "自定义上游测试",
		Resolution:       "1080p",
		Ratio:            "9:16",
		Duration:         30,
		DurationExplicit: true,
	})
	require.NoError(t, err)

	// 拒绝 720p 与超 30s
	_, err = adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMagi25Eco,
		Prompt:           "720p should fail",
		Resolution:       "720p",
		Duration:         10,
		DurationExplicit: true,
	})
	require.Error(t, err)
	_, err = adapter.Submit(ctx, creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMagi25Eco,
		Prompt:           "31s should fail",
		Resolution:       "1080p",
		Duration:         31,
		DurationExplicit: true,
	})
	require.Error(t, err)

	mu.Lock()
	require.Len(t, bodies, 2)
	require.Equal(t, "magi-2.5", bodies[0]["model"])
	require.Equal(t, "1080p", bodies[0]["resolution"])
	require.Equal(t, "21:9", bodies[0]["aspect_ratio"])
	require.Equal(t, "12", bodies[0]["seconds"])
	require.Equal(t, []any{"https://cdn.example.com/face.png"}, bodies[0]["images"])
	require.Equal(t, []any{"https://cdn.example.com/cam.mp4"}, bodies[0]["videos"])
	require.Equal(t, []any{"https://cdn.example.com/voice.mp3"}, bodies[0]["audios"])
	require.Equal(t, "magi-2.5-turbo", bodies[1]["model"])
	require.Equal(t, "30", bodies[1]["seconds"])
	mu.Unlock()

	// 3. 价格配置与按次计费校验
	settingRepo := newSeedAudioMemSettingRepo()
	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, nil, nil, nil)
	adminRes, err := pricingSvc.GetAdminCatalogAndConfig(ctx)
	require.NoError(t, err)
	found := false
	for _, vm := range adminRes.VideoModels {
		if vm.ID == VideoModelMagi25Eco {
			found = true
			require.Equal(t, "Magi-2.5 特价", vm.Label)
			require.Equal(t, []string{"1080p"}, vm.Resolutions)
			require.True(t, vm.SupportsPerRequestBilling)
		}
	}
	require.True(t, found)

	cfg := pricingSvc.GetConfig(ctx)
	mCfg := cfg.Tiers[YingzoTierDefault].Videos[VideoModelMagi25Eco]
	mCfg.BillingMode = VideoBillingModePerRequest
	mCfg.ResolutionPrices["1080p"] = YingzoVideoTierPrice{WithoutVideoRef: 4.50, WithVideoRef: 6.00}
	cfg.Tiers[YingzoTierDefault].Videos[VideoModelMagi25Eco] = mCfg
	_, err = pricingSvc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)

	q5, u5 := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelMagi25Eco, "1080p", 5, false, nil)
	q30, _ := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelMagi25Eco, "1080p", 30, false, nil)
	require.InDelta(t, 4.50, q5.EstimatedCost, 1e-6)
	require.InDelta(t, 4.50, q30.EstimatedCost, 1e-6)
	require.Equal(t, VideoBillingModePerRequest, q5.BillingMode)
	require.Equal(t, VideoBillingModePerRequest, u5.BillingMode)
	qRef, _ := pricingSvc.QuoteVideo(ctx, YingzoTierDefault, VideoModelMagi25Eco, "1080p", 20, true, []float64{8})
	require.InDelta(t, 6.00, qRef.EstimatedCost, 1e-6)
	require.Equal(t, VideoBillingModePerRequest, qRef.BillingMode)
	summary := pricingSvc.BuildVideoPricingSummary(ctx, YingzoTierDefault, VideoModelMagi25Eco, []string{"1080p"})
	require.Contains(t, summary, "/次")
	require.NotContains(t, summary, "/秒")
}
