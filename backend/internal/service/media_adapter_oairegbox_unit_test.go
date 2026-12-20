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

func TestOairegboxAdapter_CatalogAndBindings(t *testing.T) {
	// 1. 适配器目录元数据与 Muse Video 2.0 绑定
	meta, ok := GetVideoAdapterCatalogItem(VideoAdapterOairegbox)
	require.True(t, ok)
	require.Equal(t, VideoAdapterOairegbox, meta.Type)
	require.Equal(t, "Oairegbox", meta.Name)
	require.Equal(t, "https://api.oairegbox.cc", meta.DefaultBaseURL)
	require.Equal(t, []string{VideoModelMuseVideo20}, meta.DefaultModels)
	require.Equal(t, []string{VideoModelMuseVideo20}, meta.RecommendedModels)
	require.Equal(t, VideoModelMuseVideo20, meta.DefaultUpstreamModels[VideoModelMuseVideo20])
	require.Equal(t, []string{"720p"}, meta.DefaultModelResolutions[VideoModelMuseVideo20])
	require.Contains(t, meta.Description, "不支持 21:9")

	spec, ok := GetBuiltinVideoModelSpec(VideoModelMuseVideo20)
	require.True(t, ok)
	require.Equal(t, []string{VideoAdapterMaiToken, VideoAdapterOairegbox}, spec.SupportedAdapters)
	require.Equal(t, 30, spec.MaxDuration)
	require.NotContains(t, spec.Ratios, "21:9")

	// 2. 创建默认 Oairegbox 账号：自动填充 BaseURL 与 muse-video-2.0 (720p)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	acc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Oairegbox-Muse",
		AdapterType: VideoAdapterOairegbox,
		APIKey:      "sk-oairegbox-test-key",
	})
	require.NoError(t, err)
	require.Equal(t, "https://api.oairegbox.cc", acc.BaseURL)
	require.Len(t, acc.SupportedModels, 1)
	require.Equal(t, VideoModelMuseVideo20, acc.SupportedModels[0].LogicalModel)
	require.Equal(t, VideoModelMuseVideo20, acc.SupportedModels[0].UpstreamModel)
	require.Equal(t, []string{"720p"}, acc.SupportedModels[0].AllowedResolutions)

	// 3. normalizeBaseURL 防重复 /v1 拼接
	adapter := NewOairegboxVideoAdapter(nil)
	require.Equal(t, VideoAdapterOairegbox, adapter.Type())
	require.Equal(t, "https://api.oairegbox.cc", adapter.normalizeBaseURL(""))
	require.Equal(t, "https://api.oairegbox.cc", adapter.normalizeBaseURL("https://api.oairegbox.cc/"))
	require.Equal(t, "https://api.oairegbox.cc", adapter.normalizeBaseURL("https://api.oairegbox.cc/v1"))
	require.Equal(t, "https://api.oairegbox.cc", adapter.normalizeBaseURL("https://api.oairegbox.cc/v1/v1/"))
	require.Equal(t, "https://api.oairegbox.cc", adapter.normalizeBaseURL("https://api.oairegbox.cc/v1/videos/"))

	// 4. TestConnection -> GET /v1/models
	var seenAuth string
	modelsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if seenAuth == "Bearer sk-bad" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"muse-video-2.0"},{"id":"muse-video"}]}`))
	}))
	defer modelsSrv.Close()

	testAdapter := NewOairegboxVideoAdapter(modelsSrv.Client())
	resOK, err := testAdapter.TestConnection(context.Background(), VideoAccountCredentials{
		AdapterType: VideoAdapterOairegbox,
		BaseURL:     modelsSrv.URL + "/v1",
		APIKey:      "sk-ok",
	})
	require.NoError(t, err)
	require.True(t, resOK.OK)
	require.Equal(t, "Bearer sk-ok", seenAuth)
	require.Equal(t, []string{"muse-video-2.0", "muse-video"}, resOK.DetectedModels)

	resBad, err := testAdapter.TestConnection(context.Background(), VideoAccountCredentials{
		AdapterType: VideoAdapterOairegbox,
		BaseURL:     modelsSrv.URL,
		APIKey:      "sk-bad",
	})
	require.NoError(t, err)
	require.False(t, resBad.OK)
	require.Equal(t, http.StatusUnauthorized, resBad.HTTPStatus)
}

func TestOairegboxAdapter_SubmitPayloadsAndGuards(t *testing.T) {
	var captured []map[string]any
	var returnSync atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/videos" {
			raw, _ := io.ReadAll(r.Body)
			var m map[string]any
			require.NoError(t, json.Unmarshal(raw, &m))
			captured = append(captured, m)
			w.Header().Set("Content-Type", "application/json")
			if returnSync.Load() {
				_, _ = w.Write([]byte(`{"id":"oa_sync_1","status":"completed","seconds":"8","video_url":"https://muse.ai/files/sync.mp4"}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"oa_task_001","status":"queued"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	adapter := NewOairegboxVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{
		AdapterType: VideoAdapterOairegbox,
		BaseURL:     srv.URL + "/v1",
		APIKey:      "sk-oa-submit",
	}

	seedVal := int64(77)
	trueVal := true

	// 1. 文生视频：seconds 为字符串 "15"，显式 style_preset="none" & skill_preset="none"，绝不含 custom_style/custom_skill 及无关字段
	subRes, err := adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		UpstreamModel:    VideoModelMuseVideo20,
		TranslatedPrompt: "雨夜灯笼茶馆门前缓慢推镜",
		NegativePrompt:   "blurry, watermark",
		Resolution:       "720p",
		Ratio:            "16:9",
		Duration:         15,
		Seed:             &seedVal,
		Draft:            true,
		CameraFixed:      &trueVal,
		Watermark:        &trueVal,
		TaskType:         VideoTaskTypeReference,
	})
	require.NoError(t, err)
	require.Equal(t, "oa_task_001", subRes.UpstreamTaskID)
	require.Equal(t, MediaTaskStatusSubmitted, subRes.Status)
	require.Len(t, captured, 1)
	b0 := captured[0]
	require.Equal(t, VideoModelMuseVideo20, b0["model"])
	require.Equal(t, "雨夜灯笼茶馆门前缓慢推镜", b0["prompt"])
	require.Equal(t, "blurry, watermark", b0["negative_prompt"])
	require.Equal(t, float64(77), b0["seed"])
	require.Equal(t, "15", b0["seconds"], "Oairegbox seconds MUST be a JSON string")
	require.Equal(t, "16:9", b0["aspect_ratio"])
	require.Equal(t, "none", b0["style_preset"])
	require.Equal(t, "none", b0["skill_preset"])
	for _, forbidden := range []string{
		"custom_style", "custom_skill", "content", "draft", "omni_reference_task_type",
		"camera_fixed", "watermark", "ratio", "first_frame", "last_frame",
		"first_image", "last_image", "reference_images", "reference_videos", "reference_audios",
		"referenceImages", "referenceVideos", "referenceAudios",
	} {
		_, exists := b0[forbidden]
		require.False(t, exists, "Oairegbox text-to-video payload must not contain %q", forbidden)
	}

	// 2. 多模态参考：蛇形字段 + @图N/@图片N/@视频N/@音频N -> @ImageN/@VideoN/@AudioN + style/skill_preset="none"
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		UpstreamModel:    VideoModelMuseVideo20,
		TranslatedPrompt: "参考 @图1 人物脸部与 @图片2 服装，跟随 @视频1 运镜，配合 @音频1 节奏（保留 @Image3）",
		Ratio:            "9:16",
		Duration:         10,
		ImageURLs:        []string{"https://cdn.example.com/1.jpg", "https://cdn.example.com/2.jpg"},
		VideoURLs:        []string{"https://cdn.example.com/1.mp4"},
		AudioURLs:        []string{"https://cdn.example.com/1.mp3"},
	})
	require.NoError(t, err)
	b1 := captured[1]
	require.Equal(t, "参考 @Image1 人物脸部与 @Image2 服装，跟随 @Video1 运镜，配合 @Audio1 节奏（保留 @Image3）", b1["prompt"])
	require.Equal(t, "10", b1["seconds"])
	require.Equal(t, "9:16", b1["aspect_ratio"])
	require.Equal(t, "none", b1["style_preset"])
	require.Equal(t, "none", b1["skill_preset"])
	require.Equal(t, []any{"https://cdn.example.com/1.jpg", "https://cdn.example.com/2.jpg"}, b1["reference_images"])
	require.Equal(t, []any{"https://cdn.example.com/1.mp4"}, b1["reference_videos"])
	require.Equal(t, []any{"https://cdn.example.com/1.mp3"}, b1["reference_audios"])
	for _, forbidden := range []string{"custom_style", "custom_skill", "referenceImages", "referenceVideos", "referenceAudios", "content"} {
		_, exists := b1[forbidden]
		require.False(t, exists, "Oairegbox multi-ref payload must not contain %q", forbidden)
	}

	// 3. 首尾帧模式：使用 first_frame / last_frame，绝不发 aspect_ratio/ratio 或多参考数组，仍固定 style/skill_preset="none"
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		UpstreamModel:    VideoModelMuseVideo20,
		TranslatedPrompt: "首尾帧无缝平滑转场",
		Ratio:            "16:9",
		Duration:         5,
		FirstFrameURL:    "https://cdn.example.com/first.jpg",
		LastFrameURL:     "https://cdn.example.com/last.jpg",
		ImageURLs:        []string{"https://cdn.example.com/should_not_send.jpg"},
	})
	require.NoError(t, err)
	b2 := captured[2]
	require.Equal(t, "https://cdn.example.com/first.jpg", b2["first_frame"])
	require.Equal(t, "https://cdn.example.com/last.jpg", b2["last_frame"])
	require.Equal(t, "5", b2["seconds"])
	require.Equal(t, "none", b2["style_preset"])
	require.Equal(t, "none", b2["skill_preset"])
	for _, forbidden := range []string{
		"aspect_ratio", "ratio", "first_image", "last_image",
		"reference_images", "reference_videos", "reference_audios",
		"custom_style", "custom_skill", "content",
	} {
		_, exists := b2[forbidden]
		require.False(t, exists, "Oairegbox frame-mode payload must not contain %q", forbidden)
	}

	// 4. 画幅规则与时长钳位：adaptive/auto/空省略 aspect_ratio；21:9 严禁发送并回退 16:9；seconds 严格 [4, 30] 字符串
	for _, omitRatio := range []string{"", "adaptive", "auto"} {
		b := buildOairegboxSubmitBody(&UnifiedVideoJobSpec{
			LogicalModel:     VideoModelMuseVideo20,
			TranslatedPrompt: "omit ratio",
			Ratio:            omitRatio,
			Duration:         5,
		})
		_, hasAR := b["aspect_ratio"]
		require.False(t, hasAR, "ratio=%q must omit aspect_ratio", omitRatio)
		require.Equal(t, "none", b["style_preset"])
		require.Equal(t, "none", b["skill_preset"])
	}
	for _, badRatio := range []string{"21:9", "4:5"} {
		b := buildOairegboxSubmitBody(&UnifiedVideoJobSpec{
			LogicalModel:     VideoModelMuseVideo20,
			TranslatedPrompt: "fallback ratio",
			Ratio:            badRatio,
			Duration:         5,
		})
		require.Equal(t, "16:9", b["aspect_ratio"], "ratio=%q must never be forwarded and should fallback to 16:9", badRatio)
	}
	for _, okRatio := range []string{"16:9", "9:16", "1:1", "4:3", "3:4"} {
		b := buildOairegboxSubmitBody(&UnifiedVideoJobSpec{
			LogicalModel:     VideoModelMuseVideo20,
			TranslatedPrompt: "ok ratio",
			Ratio:            okRatio,
			Duration:         5,
		})
		require.Equal(t, okRatio, b["aspect_ratio"])
	}
	require.Equal(t, "5", resolveOairegboxSeconds(&UnifiedVideoJobSpec{Duration: 0}))
	require.Equal(t, "5", resolveOairegboxSeconds(&UnifiedVideoJobSpec{Duration: -1}))
	require.Equal(t, "4", resolveOairegboxSeconds(&UnifiedVideoJobSpec{Duration: 2}))
	require.Equal(t, "30", resolveOairegboxSeconds(&UnifiedVideoJobSpec{Duration: 30}))
	require.Equal(t, "30", resolveOairegboxSeconds(&UnifiedVideoJobSpec{Duration: 60}))

	// 5. 同步直出成片响应兼容
	returnSync.Store(true)
	syncRes, err := adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		TranslatedPrompt: "sync return",
		Duration:         8,
	})
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, syncRes.Status)
	require.Len(t, syncRes.Outputs, 1)
	require.Equal(t, "https://muse.ai/files/sync.mp4", syncRes.Outputs[0].SourceURL)
	require.Equal(t, int64(8000), syncRes.Outputs[0].DurationMS)

	// 6. 严禁 asset:// 且不触发 HTTP
	before := len(captured)
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		TranslatedPrompt: "forbidden asset",
		FirstFrameURL:    "asset://local/frame.jpg",
	})
	require.Error(t, err)
	require.Equal(t, before, len(captured))
}

func TestOairegboxAdapter_PollCancelAndDownload(t *testing.T) {
	var cdnGotAuth string
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnGotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("cross-domain-mp4-data"))
	}))
	defer cdnSrv.Close()

	responses := map[string]struct {
		code int
		body string
	}{
		"p_video_url":     {200, `{"id":"p_video_url","status":"completed","seconds":"12","video_url":"https://muse.ai/files/video_url.mp4","url":"https://muse.ai/files/top_url.mp4"}`},
		"p_top_url":       {200, `{"id":"p_top_url","status":"succeeded","duration":10,"url":"https://muse.ai/files/top_url.mp4","share_url":"https://muse.ai/files/share.mp4"}`},
		"p_data_arr":      {200, `{"id":"p_data_arr","status":"completed","seconds":"15.0","data":[{"url":"https://muse.ai/files/data0.mp4"}]}`},
		"p_share_url":     {200, `{"id":"p_share_url","status":"done","seconds":8,"share_url":"https://muse.ai/files/share.mp4","proxy_url":"https://oa.example/proxy.mp4"}`},
		"p_proxy_url":     {200, `{"id":"p_proxy_url","status":"completed","seconds":"6","proxy_url":"https://oa.example/proxy.mp4"}`},
		"p_result_vurl":   {200, `{"id":"p_result_vurl","status":"completed","seconds":"5","result":{"video_url":"https://oa.example/res_v.mp4"}}`},
		"p_result_url":    {200, `{"id":"p_result_url","status":"completed","seconds":"5","result":{"url":"https://oa.example/res.mp4"}}`},
		"p_content_vurl":  {200, `{"id":"p_content_vurl","status":"completed","seconds":"5","content":{"video_url":"https://oa.example/cnt.mp4"}}`},
		"p_meta_url":      {200, `{"id":"p_meta_url","status":"completed","seconds":"5","metadata":{"url":"https://oa.example/meta.mp4"}}`},
		"p_no_url":        {200, `{"id":"p_no_url","status":"completed","seconds":"9"}`},
		"p_queued":        {200, `{"id":"p_queued","status":"queued","progress":5}`},
		"p_tool_running":  {200, `{"id":"p_tool_running","status":"tool_running","progress":40}`},
		"p_generating":    {200, `{"id":"p_generating","status":"generating","progress":70}`},
		"p_stitching":     {200, `{"id":"p_stitching","status":"stitching","progress":85}`},
		"p_failed_policy": {200, `{"id":"p_failed_policy","status":"failed","error":{"code":"content_policy_violation","message":"upstream replied with text only (no video attached): violent scene rejected"}}`},
		"p_timeout":       {200, `{"id":"p_timeout","status":"timeout","error":{"message":"upstream generation timed out"}}`},
		"p_cancelled":     {200, `{"id":"p_cancelled","status":"cancelled"}`},
		"p_http_408":      {http.StatusRequestTimeout, `timeout`},
		"p_http_429":      {http.StatusTooManyRequests, `rate limit`},
		"p_http_502":      {http.StatusBadGateway, `bad gateway`},
	}

	var cancelCalls []string
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/videos/") {
			id := strings.TrimPrefix(r.URL.Path, "/v1/videos/")
			cancelCalls = append(cancelCalls, id)
			switch id {
			case "c_ok":
				w.WriteHeader(http.StatusOK)
			case "c_404":
				w.WriteHeader(http.StatusNotFound)
			case "c_405":
				w.WriteHeader(http.StatusMethodNotAllowed)
			default:
				w.WriteHeader(http.StatusInternalServerError)
			}
			return
		}
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/content") {
			require.Equal(t, "Bearer sk-oa-poll", r.Header.Get("Authorization"))
			http.Redirect(w, r, cdnSrv.URL+"/final.mp4", http.StatusFound)
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/videos/") {
			id := strings.TrimPrefix(r.URL.Path, "/v1/videos/")
			item, ok := responses[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(item.code)
			_, _ = w.Write([]byte(item.body))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer apiSrv.Close()

	adapter := NewOairegboxVideoAdapter(apiSrv.Client())
	creds := VideoAccountCredentials{AdapterType: VideoAdapterOairegbox, BaseURL: apiSrv.URL, APIKey: "sk-oa-poll"}

	// 1. 直链优先级验证
	wantURLs := map[string]string{
		"p_video_url":    "https://muse.ai/files/video_url.mp4",
		"p_top_url":      "https://muse.ai/files/top_url.mp4",
		"p_data_arr":     "https://muse.ai/files/data0.mp4",
		"p_share_url":    "https://muse.ai/files/share.mp4",
		"p_proxy_url":    "https://oa.example/proxy.mp4",
		"p_result_vurl":  "https://oa.example/res_v.mp4",
		"p_result_url":   "https://oa.example/res.mp4",
		"p_content_vurl": "https://oa.example/cnt.mp4",
		"p_meta_url":     "https://oa.example/meta.mp4",
	}
	for id, want := range wantURLs {
		res, err := adapter.Poll(context.Background(), creds, id, nil)
		require.NoError(t, err, "id=%s", id)
		require.Equal(t, MediaTaskStatusSucceeded, res.Status)
		require.Len(t, res.Outputs, 1)
		require.Equal(t, want, res.Outputs[0].SourceURL)
		require.False(t, res.NeedsContentDownload)
	}
	resDataArr, _ := adapter.Poll(context.Background(), creds, "p_data_arr", nil)
	require.Equal(t, 15, resDataArr.ActualDuration)

	noURL, err := adapter.Poll(context.Background(), creds, "p_no_url", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, noURL.Status)
	require.True(t, noURL.NeedsContentDownload)
	require.Equal(t, 9, noURL.ActualDuration)

	// 2. 中间态均映射为 Running
	for _, id := range []string{"p_queued", "p_tool_running", "p_generating", "p_stitching"} {
		res, err := adapter.Poll(context.Background(), creds, id, nil)
		require.NoError(t, err, "id=%s", id)
		require.Equal(t, MediaTaskStatusRunning, res.Status, "id=%s should map to running", id)
	}

	// 3. failed（保留内容策略拒绝说明）/ timeout / cancelled
	fRes, err := adapter.Poll(context.Background(), creds, "p_failed_policy", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, fRes.Status)
	require.Equal(t, "content_policy_violation", fRes.ErrorCode)
	require.Contains(t, fRes.ErrorMessage, "upstream replied with text only (no video attached)")

	toRes, err := adapter.Poll(context.Background(), creds, "p_timeout", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, toRes.Status)
	require.Equal(t, "UPSTREAM_TIMEOUT", toRes.ErrorCode)

	cRes, err := adapter.Poll(context.Background(), creds, "p_cancelled", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusCancelled, cRes.Status)

	// 4. HTTP 408 / 429 / 502 -> TransientRetry
	for _, id := range []string{"p_http_408", "p_http_429", "p_http_502"} {
		res, err := adapter.Poll(context.Background(), creds, id, nil)
		require.NoError(t, err, "id=%s", id)
		require.True(t, res.TransientRetry, "id=%s must return TransientRetry", id)
		require.Equal(t, MediaTaskStatusRunning, res.Status)
	}

	// 5. Cancel -> DELETE 200 / 404 / 405 均幂等返回 nil
	require.NoError(t, adapter.Cancel(context.Background(), creds, "c_ok"))
	require.NoError(t, adapter.Cancel(context.Background(), creds, "c_404"))
	require.NoError(t, adapter.Cancel(context.Background(), creds, "c_405"))
	require.Equal(t, []string{"c_ok", "c_404", "c_405"}, cancelCalls)

	// 6. DownloadContent -> 跨域 302 自动剥离 Authorization
	data, mime, err := adapter.DownloadContent(context.Background(), creds, "p_no_url")
	require.NoError(t, err)
	require.Equal(t, "video/mp4", mime)
	require.Equal(t, []byte("cross-domain-mp4-data"), data)
	require.Empty(t, cdnGotAuth, "cross-origin redirect MUST strip Authorization header")
}

func TestOairegboxAdapter_EndToEnd_CDNFallbackToContentAndAccountPoolFailover(t *testing.T) {
	// 场景 A：第三方 CDN（如海外 muse.ai）返回 503，网关自动降级调用 Oairegbox /content 拉回并结算
	var badCDNHits atomic.Int32
	badCDNSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		badCDNHits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer badCDNSrv.Close()

	var contentFallbackHits atomic.Int32
	var oaMode atomic.Int32 // 0=normal, 1=return 429 on submit (for failover test)
	oaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			if oaMode.Load() == 1 {
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"oairegbox rate limited"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"oa_e2e_1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/oa_e2e_1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":        "oa_e2e_1",
				"status":    "completed",
				"seconds":   "10",
				"video_url": badCDNSrv.URL + "/muse.ai/files/unreachable.mp4",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/oa_e2e_1/content":
			contentFallbackHits.Add(1)
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("oairegbox-content-fallback-mp4"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer oaSrv.Close()

	// 备选 MaiToken 渠道（用于场景 B Failover）
	mtCDNSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("maitoken-failover-mp4"))
	}))
	defer mtCDNSrv.Close()

	var mtSubmitHits atomic.Int32
	mtSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			mtSubmitHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"mt_fallback_1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/mt_fallback_1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "mt_fallback_1",
				"status":   "completed",
				"duration": 5,
				"url":      mtCDNSrv.URL + "/ok.mp4",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mtSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(oaSrv.Client())

	// 高优先级 Oairegbox（Priority=10），次优先级 MaiToken（Priority=50）
	oaAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Oairegbox-Primary",
		AdapterType: VideoAdapterOairegbox,
		BaseURL:     oaSrv.URL,
		APIKey:      "sk-oa-primary",
		Priority:    10,
	})
	require.NoError(t, err)
	mtAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-Backup",
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     mtSrv.URL,
		APIKey:      "sk-mt-backup",
		Priority:    50,
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(badCDNSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	// 场景 A：Oairegbox 接单 -> 第三方 CDN 503 -> 自动降级 /content 落盘并按 10s 结算 0.70 元
	reqA := UnifiedVideoRequest{
		Model:      VideoModelMuseVideo20,
		Prompt:     "测试第三方 CDN 失败自动降级 /content",
		Resolution: "720p",
		Ratio:      "16:9",
		Duration:   intPtr(10),
	}
	createdA, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-oa-fallback", reqA.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdA.TaskID)) // Submit -> Oairegbox
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdA.TaskID)) // Poll -> badCDN 503 -> /content OK

	doneA, err := svc.GetTask(context.Background(), 1, createdA.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneA.Status)
	require.Equal(t, VideoAdapterOairegbox, doneA.AdapterType)
	require.NotNil(t, doneA.MediaAccountID)
	require.Equal(t, oaAcc.ID, *doneA.MediaAccountID)
	require.Equal(t, int32(1), badCDNHits.Load())
	require.Equal(t, int32(1), contentFallbackHits.Load(), "failed 3rd-party CDN fetch MUST fallback to Oairegbox /content")
	require.InDelta(t, 0.70, doneA.ActualCost, 1e-6)
	require.InDelta(t, 99.30, holdRepo.userBalances[1], 1e-6)

	// 场景 B：Oairegbox 提交遇 429 -> 自动 Failover 至 MaiToken 备选账号并正常完成结算 0.35 元
	oaMode.Store(1)
	reqB := UnifiedVideoRequest{
		Model:      VideoModelMuseVideo20,
		Prompt:     "测试 Oairegbox 429 自动故障转移至 MaiToken",
		Resolution: "720p",
		Ratio:      "16:9",
		Duration:   intPtr(5),
	}
	createdB, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-oa-failover", reqB.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdB.TaskID)) // Submit -> Oairegbox 429 -> MaiToken OK
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdB.TaskID)) // Poll -> MaiToken completed

	doneB, err := svc.GetTask(context.Background(), 1, createdB.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneB.Status)
	require.Equal(t, VideoAdapterMaiToken, doneB.AdapterType)
	require.NotNil(t, doneB.MediaAccountID)
	require.Equal(t, mtAcc.ID, *doneB.MediaAccountID)
	require.Equal(t, int32(1), mtSubmitHits.Load())
	require.InDelta(t, 0.35, doneB.ActualCost, 1e-6)
	require.InDelta(t, 98.95, holdRepo.userBalances[1], 1e-6)
}
