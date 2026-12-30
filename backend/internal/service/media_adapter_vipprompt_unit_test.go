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
	require.Equal(t, []string{VideoModelKling45PreviewEco}, meta.DefaultModels)
	require.Equal(t, vippromptUpstreamModelKling45Eco, meta.DefaultUpstreamModels[VideoModelKling45PreviewEco])
	require.Equal(t, []string{"480p", "1080p"}, meta.DefaultModelResolutions[VideoModelKling45PreviewEco])

	spec, ok := GetBuiltinVideoModelSpec(VideoModelKling45PreviewEco)
	require.True(t, ok)
	require.Equal(t, []string{VideoAdapterNSKeven, VideoAdapterVipPrompt}, spec.SupportedAdapters)
	require.Equal(t, 0, spec.MaxRefImages)
	require.Equal(t, 0, spec.MaxRefVideos)
	require.Equal(t, 0, spec.MaxRefAudios)
	require.False(t, spec.SupportsDraftMode)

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
	require.Len(t, acc.SupportedModels, 1)
	require.Equal(t, VideoModelKling45PreviewEco, acc.SupportedModels[0].LogicalModel)
	require.Equal(t, "Lz-kling-4.5-条", acc.SupportedModels[0].UpstreamModel)
	require.Equal(t, []string{"480p", "1080p"}, acc.SupportedModels[0].AllowedResolutions)
	require.True(t, acc.SupportedModels[0].Enabled)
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
