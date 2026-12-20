//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMuseVideo20_CatalogAndBindings(t *testing.T) {
	// 1. 规范与别名解析
	for _, alias := range []string{
		VideoModelMuseVideo20,
		"muse-video-2",
		"muse-video-2-0",
		"muse_video_2_0",
		"muse-video-2.0-video",
	} {
		spec, ok := GetBuiltinVideoModelSpec(alias)
		require.True(t, ok, "alias %q should resolve", alias)
		require.Equal(t, VideoModelMuseVideo20, spec.ID)
		require.Equal(t, "Muse Video 2.0", spec.Label)
		require.Equal(t, "muse", spec.Family)
		require.Equal(t, VideoBillingModePerSecond, spec.BillingMode)
		require.Equal(t, "CNY", spec.Currency)
		require.Equal(t, 4, spec.MinDuration)
		require.Equal(t, 30, spec.MaxDuration)
		require.Equal(t, 5, spec.DefaultDuration)
		require.Equal(t, "720p", spec.DefaultResolution)
		require.Equal(t, []string{"720p"}, spec.Resolutions)
		require.Equal(t, []string{"16:9", "9:16", "1:1", "4:3", "3:4", "adaptive"}, spec.Ratios)
		require.NotContains(t, spec.Ratios, "21:9")
		require.False(t, spec.SupportsRetake)
		require.False(t, spec.SupportsAudio)
		require.True(t, spec.SupportsReferenceOrder)
		require.False(t, spec.SupportsDraftMode)
		require.True(t, spec.FrameModeOmitsRatio)
		require.Equal(t, 20, spec.MaxRefImages)
		require.Equal(t, 5, spec.MaxRefVideos)
		require.Equal(t, 5, spec.MaxRefAudios)
		require.Equal(t, 30, spec.MaxTotalRefs)
		require.True(t, spec.OutputDurationOnlyBilling)
		require.InDelta(t, 0.07, spec.PricePerSecond["720p"], 1e-6)
		require.InDelta(t, 0.07, spec.PricePerSecondWithVideoRef["720p"], 1e-6)
		require.Equal(t, []string{VideoAdapterMaiToken, VideoAdapterOairegbox}, spec.SupportedAdapters)
	}

	// 2. BuildCatalogMediaModel 与跨端 JSON 契约（frame_mode_omits_ratio / 4..30 / 仅 720p / 无 seed/camera_fixed / 20/5/5）
	spec, ok := GetBuiltinVideoModelSpec(VideoModelMuseVideo20)
	require.True(t, ok)
	cm := spec.BuildCatalogMediaModel(nil)
	require.Equal(t, VideoModelMuseVideo20, cm.ID)
	require.True(t, cm.FrameModeOmitsRatio)
	require.False(t, cm.SupportsRetake)
	require.False(t, cm.SupportsDraftMode)
	require.True(t, cm.SupportsReferenceOrder)
	require.Nil(t, cm.Audio)
	require.Empty(t, cm.Rules, "Muse Video 2.0 must not expose task_type/camera_fixed/watermark/seed rules")
	require.Len(t, cm.DurationResolutionMap, 1)
	require.Equal(t, []string{"720p"}, cm.DurationResolutionMap[0].Resolution)
	require.Equal(t, []string{"16:9", "9:16", "1:1", "4:3", "3:4", "adaptive"}, cm.DurationResolutionMap[0].Ratio)
	require.NotContains(t, cm.DurationResolutionMap[0].Ratio, "21:9")
	require.Len(t, cm.DurationResolutionMap[0].Duration, 27) // 4..30 inclusive
	require.Equal(t, 4, cm.DurationResolutionMap[0].Duration[0])
	require.Equal(t, 30, cm.DurationResolutionMap[0].Duration[len(cm.DurationResolutionMap[0].Duration)-1])

	modes, ok := cm.Mode.([]any)
	require.True(t, ok)
	require.Len(t, modes, 4)
	require.Equal(t, []string{"imageReference:20", "videoReference:5", "audioReference:5"}, modes[3])

	rawJSON, err := json.Marshal(cm)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(rawJSON, &decoded))
	require.Equal(t, true, decoded["frame_mode_omits_ratio"])
	_, hasRules := decoded["rules"]
	require.False(t, hasRules)
	_, hasAudio := decoded["audio"]
	require.False(t, hasAudio)

	// 3. MaiToken 默认适配器目录与默认账号绑定包含 muse-video-2.0
	adapterMeta, ok := GetVideoAdapterCatalogItem(VideoAdapterMaiToken)
	require.True(t, ok)
	require.Contains(t, adapterMeta.DefaultModels, VideoModelMuseVideo20)
	require.Contains(t, adapterMeta.RecommendedModels, VideoModelMuseVideo20)
	require.Contains(t, adapterMeta.Description, "Muse Video 2.0")

	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	acc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-Default-Muse",
		AdapterType: VideoAdapterMaiToken,
		APIKey:      "sk-maitoken-muse-test",
	})
	require.NoError(t, err)
	require.Equal(t, "https://api.mai-token.com", acc.BaseURL)
	bindingByLogical := make(map[string]MediaAccountModelBinding, len(acc.SupportedModels))
	for _, b := range acc.SupportedModels {
		bindingByLogical[b.LogicalModel] = b
	}
	museBinding, exists := bindingByLogical[VideoModelMuseVideo20]
	require.True(t, exists)
	require.Equal(t, VideoModelMuseVideo20, museBinding.UpstreamModel)
	require.Equal(t, []string{"720p"}, museBinding.AllowedResolutions)

	activeModels, err := accSvc.ListActiveCatalogVideoModels(context.Background())
	require.NoError(t, err)
	foundMuse := false
	for _, m := range activeModels {
		if m.ID == VideoModelMuseVideo20 {
			foundMuse = true
			require.True(t, m.FrameModeOmitsRatio)
			require.Equal(t, []string{"720p"}, m.DurationResolutionMap[0].Resolution)
		}
	}
	require.True(t, foundMuse)
}

func TestMuseVideo20_ValidationRules(t *testing.T) {
	imgKey := "transit/inputs/2026/12/20/1/img.jpg"
	vidKey := "transit/inputs/2026/12/20/1/vid.mp4"
	audKey := "transit/inputs/2026/12/20/1/aud.mp3"

	// 1. 分辨率：仅允许 720p
	require.NoError(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		Input:    MediaTaskInput{Prompt: "sunrise ocean"},
		Params:   map[string]any{"resolution": "720p", "duration": 5, "ratio": "16:9"},
	}, false))
	for _, badRes := range []string{"480p", "1080p", "4k", "2k"} {
		err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelMuseVideo20,
			Input:    MediaTaskInput{Prompt: "sunrise ocean"},
			Params:   map[string]any{"resolution": badRes, "duration": 5},
		}, false)
		require.Error(t, err, "muse-video-2.0 must reject resolution %s", badRes)
		require.Contains(t, err.Error(), "INVALID_RESOLUTION")
	}

	// 2. 时长：严格 4..30 整数（含 edit 下 -1 以及 >30 如 31/60 均拒）
	for _, okDur := range []int{4, 5, 15, 30} {
		require.NoError(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelMuseVideo20,
			Input:    MediaTaskInput{Prompt: "long shot"},
			Params:   map[string]any{"resolution": "720p", "duration": okDur},
		}, false), "duration=%d should pass", okDur)
	}
	for _, badDur := range []int{-1, 0, 3, 31, 60} {
		err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelMuseVideo20,
			Input:    MediaTaskInput{Prompt: "bad duration"},
			Params:   map[string]any{"resolution": "720p", "duration": badDur},
		}, false)
		require.Error(t, err, "duration=%d should fail", badDur)
		require.Contains(t, err.Error(), "INVALID_DURATION")
	}
	err := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		TaskType: VideoTaskTypeEdit,
		Input:    MediaTaskInput{Prompt: "edit negative duration", VideosKeys: []string{vidKey}},
		Params:   map[string]any{"resolution": "720p", "duration": -1},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "INVALID_DURATION")

	// 3. 画幅：非首尾帧支持 6 比例（不含 21:9）与 auto，拒绝 21:9 及非法比例；不影响其他模型 21:9；首尾帧模式允许旧客户端遗留 ratio 且不报错，规范化时清空
	for _, okRatio := range []string{"16:9", "9:16", "1:1", "4:3", "3:4", "adaptive", "auto"} {
		require.NoError(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelMuseVideo20,
			Input:    MediaTaskInput{Prompt: "ratio ok"},
			Params:   map[string]any{"resolution": "720p", "ratio": okRatio},
		}, false), "ratio=%s should pass", okRatio)
	}
	for _, badRatio := range []string{"21:9", "4:5"} {
		err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelMuseVideo20,
			Input:    MediaTaskInput{Prompt: "bad ratio"},
			Params:   map[string]any{"resolution": "720p", "ratio": badRatio},
		}, false)
		require.Error(t, err, "muse-video-2.0 must reject ratio %s", badRatio)
		require.Contains(t, err.Error(), "INVALID_RATIO")

		errAspect := ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    VideoModelMuseVideo20,
			Input:    MediaTaskInput{Prompt: "bad aspect_ratio"},
			Params:   map[string]any{"resolution": "720p", "aspect_ratio": badRatio},
		}, false)
		require.Error(t, errAspect, "muse-video-2.0 must reject aspect_ratio %s", badRatio)
		require.Contains(t, errAspect.Error(), "INVALID_RATIO")
	}
	// 其他模型（Seedance / HappyWan / Kling）继续支持 21:9
	for _, otherModel := range []string{VideoModelSeedance26, VideoModelHappyWan, VideoModelKling45Preview} {
		res := "720p"
		if otherModel == VideoModelKling45Preview {
			res = "1080p"
		}
		require.NoError(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
			Modality: MediaModalityVideo,
			Model:    otherModel,
			Input:    MediaTaskInput{Prompt: "other model 21:9"},
			Params:   map[string]any{"resolution": res, "ratio": "21:9"},
		}, false), "%s must keep 21:9 support", otherModel)
	}

	frameReq := CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		Input: MediaTaskInput{
			Prompt:        "smooth transition",
			FirstFrameKey: imgKey,
			LastFrameKey:  imgKey,
		},
		Params: map[string]any{"resolution": "720p", "duration": 5, "ratio": "16:9"},
	}
	require.NoError(t, ValidateUnifiedVideoRequest(frameReq, false))

	spec, err := BuildUnifiedVideoJobSpec(context.Background(), nil, &MediaTaskRecord{
		TaskID: "med_muse_frame_norm",
		Model:  VideoModelMuseVideo20,
		Input: MediaTaskInput{
			Prompt:        "smooth transition",
			FirstFrameKey: "https://cdn.example.com/first.jpg",
			LastFrameKey:  "https://cdn.example.com/last.jpg",
		},
		Params: map[string]any{"resolution": "720p", "duration": 5, "ratio": "16:9"},
	}, VideoModelMuseVideo20, false)
	require.NoError(t, err)
	require.Empty(t, spec.Ratio, "BuildUnifiedVideoJobSpec must strip ratio when frame_mode_omits_ratio is true")

	// 4. 素材上限：20 图 / 5 视频 / 5 音频（合计 30）放行，超限拒绝；纯参考音频放行（不误拦 Muse，且不放松 Seedance）
	require.NoError(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		Input: MediaTaskInput{
			Prompt:          "max refs",
			InputObjectKeys: makeRepeatedStrings(imgKey, 20),
			VideosKeys:      makeRepeatedStrings(vidKey, 5),
			AudiosKeys:      makeRepeatedStrings(audKey, 5),
		},
		Params: map[string]any{"resolution": "720p", "duration": 10},
	}, false))

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		Input:    MediaTaskInput{Prompt: "too many images", InputObjectKeys: makeRepeatedStrings(imgKey, 21)},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TOO_MANY_REFERENCE_IMAGES")

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		Input:    MediaTaskInput{Prompt: "too many videos", VideosKeys: makeRepeatedStrings(vidKey, 6)},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TOO_MANY_REFERENCE_VIDEOS")

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		Input:    MediaTaskInput{Prompt: "too many audios", AudiosKeys: makeRepeatedStrings(audKey, 6)},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TOO_MANY_REFERENCE_AUDIOS")

	// 纯参考音频（无参考图/视频）：Muse 放行，Seedance 2.5 仍拦截
	require.NoError(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		Input:    MediaTaskInput{Prompt: "audio rhythm only", AudiosKeys: []string{audKey}},
		Params:   map[string]any{"resolution": "720p", "duration": 5},
	}, false))
	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance25,
		Input:    MediaTaskInput{Prompt: "audio only on seedance", AudiosKeys: []string{audKey}},
		Params:   map[string]any{"resolution": "720p", "duration": 5},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "AUDIO_REQUIRES_VISUAL_REFERENCE")

	// 5. 首尾帧与参考素材互斥、单传尾帧拒绝、不支持 draft
	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		Input:    MediaTaskInput{Prompt: "only last", LastFrameKey: imgKey},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "FIRST_FRAME_REQUIRED")

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		Input: MediaTaskInput{
			Prompt:          "frame + ref",
			FirstFrameKey:   imgKey,
			InputObjectKeys: []string{imgKey},
		},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "CONFLICTING_FRAME_AND_REFERENCES")

	err = ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelMuseVideo20,
		Input:    MediaTaskInput{Prompt: "draft forbidden"},
		Params:   map[string]any{"draft": true},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "DRAFT_MODE_NOT_SUPPORTED")

	// 6. UnifiedVideoRequest 扁平字段 referenceImages/referenceVideos/referenceAudios 与 first_image/last_image 解析
	uniRef := UnifiedVideoRequest{
		Model:           VideoModelMuseVideo20,
		Prompt:          "multi-modal",
		ReferenceImages: []string{imgKey},
		ReferenceVideos: []string{vidKey},
		ReferenceAudios: []string{audKey},
	}
	converted := uniRef.ToCreateMediaTaskRequest()
	require.Equal(t, []string{imgKey}, converted.Input.InputObjectKeys)
	require.Equal(t, []string{vidKey}, converted.Input.VideosKeys)
	require.Equal(t, []string{audKey}, converted.Input.AudiosKeys)
}

func TestMuseVideo20_SubmitPayloads_TextRefFramesAnd30s(t *testing.T) {
	var captured []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/videos" {
			raw, _ := io.ReadAll(r.Body)
			var m map[string]any
			require.NoError(t, json.Unmarshal(raw, &m))
			captured = append(captured, m)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"muse_task_001","status":"queued"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	adapter := NewMaiTokenVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     srv.URL,
		APIKey:      "sk-muse-test",
	}

	seedVal := int64(42)
	trueVal := true

	// 1. 文生视频：扁平 JSON，不发送 content/draft/omni_reference_task_type/camera_fixed/seed/watermark/generate_audio
	_, err := adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		UpstreamModel:    VideoModelMuseVideo20,
		TaskType:         VideoTaskTypeReference,
		TranslatedPrompt: "清晨阳光洒在平静的海面上",
		Resolution:       "720p",
		Ratio:            "16:9",
		Duration:         5,
		Draft:            true,
		CameraFixed:      &trueVal,
		Seed:             &seedVal,
		Watermark:        &trueVal,
		GenerateAudio:    &trueVal,
	})
	require.NoError(t, err)
	require.Len(t, captured, 1)
	b0 := captured[0]
	require.Equal(t, VideoModelMuseVideo20, b0["model"])
	require.Equal(t, "清晨阳光洒在平静的海面上", b0["prompt"])
	require.Equal(t, float64(5), b0["duration"])
	require.Equal(t, "720p", b0["resolution"])
	require.Equal(t, "16:9", b0["ratio"])
	for _, forbidden := range []string{
		"content", "draft", "omni_reference_task_type", "camera_fixed",
		"seed", "watermark", "generate_audio", "first_image", "last_image",
		"referenceImages", "referenceVideos", "referenceAudios",
	} {
		_, exists := b0[forbidden]
		require.False(t, exists, "Muse text-to-video payload must not contain %q", forbidden)
	}

	// 2. 多模态参考（图+视+音），ratio=auto 归一为 adaptive
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     "muse-video-2", // 验证别名也走 Muse 扁平协议
		UpstreamModel:    "",
		TranslatedPrompt: "结合参考图与视频运镜、音频节奏",
		Resolution:       "720p",
		Ratio:            "auto",
		Duration:         10,
		ImageURLs:        []string{"https://cdn.example.com/1.jpg"},
		VideoURLs:        []string{"https://cdn.example.com/1.mp4"},
		AudioURLs:        []string{"https://cdn.example.com/1.mp3"},
	})
	require.NoError(t, err)
	require.Len(t, captured, 2)
	b1 := captured[1]
	require.Equal(t, VideoModelMuseVideo20, b1["model"])
	require.Equal(t, "adaptive", b1["ratio"])
	require.Equal(t, float64(10), b1["duration"])
	require.Equal(t, []any{"https://cdn.example.com/1.jpg"}, b1["referenceImages"])
	require.Equal(t, []any{"https://cdn.example.com/1.mp4"}, b1["referenceVideos"])
	require.Equal(t, []any{"https://cdn.example.com/1.mp3"}, b1["referenceAudios"])
	_, hasContent := b1["content"]
	require.False(t, hasContent)

	// 3. 首尾帧模式（即使 spec.Ratio 非空，请求体绝对不含 ratio 键）
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		UpstreamModel:    VideoModelMuseVideo20,
		TranslatedPrompt: "从首帧平滑过渡到尾帧",
		Resolution:       "720p",
		Ratio:            "16:9",
		Duration:         5,
		FirstFrameURL:    "https://cdn.example.com/first.jpg",
		LastFrameURL:     "https://cdn.example.com/last.jpg",
	})
	require.NoError(t, err)
	require.Len(t, captured, 3)
	b2 := captured[2]
	require.Equal(t, "https://cdn.example.com/first.jpg", b2["first_image"])
	require.Equal(t, "https://cdn.example.com/last.jpg", b2["last_image"])
	_, hasRatio := b2["ratio"]
	require.False(t, hasRatio, "Muse frame mode MUST NOT send ratio key")
	_, hasContent = b2["content"]
	require.False(t, hasContent)

	// 4. 30 秒上限与边界钳位（<=0 -> 5, 2 -> 4, 30 -> 30, 31/60/90 -> 30; 21:9 及非法 ratio -> 16:9）
	require.Equal(t, "16:9", resolveMuseRatio("21:9"))
	body219 := buildMuseSubmitBody(&UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		UpstreamModel:    VideoModelMuseVideo20,
		TranslatedPrompt: "21:9 fallback",
		Resolution:       "720p",
		Ratio:            "21:9",
		Duration:         5,
	})
	require.Equal(t, "16:9", body219["ratio"], "Muse submit body must never send 21:9 and should fallback to 16:9")

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		UpstreamModel:    VideoModelMuseVideo20,
		TranslatedPrompt: "30s epic montage",
		Resolution:       "720p",
		Ratio:            "21:9",
		Duration:         30,
	})
	require.NoError(t, err)
	require.Len(t, captured, 4)
	require.Equal(t, float64(30), captured[3]["duration"], "Muse must preserve 30s duration")
	require.Equal(t, "16:9", captured[3]["ratio"], "Muse submit must fallback 21:9 to 16:9")

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		UpstreamModel:    VideoModelMuseVideo20,
		TranslatedPrompt: "clamp check",
		Duration:         -1,
	})
	require.NoError(t, err)
	require.Equal(t, float64(5), captured[4]["duration"])

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		UpstreamModel:    VideoModelMuseVideo20,
		TranslatedPrompt: "clamp lower",
		Duration:         2,
	})
	require.NoError(t, err)
	require.Equal(t, float64(4), captured[5]["duration"])

	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		UpstreamModel:    VideoModelMuseVideo20,
		TranslatedPrompt: "clamp upper",
		Duration:         60,
	})
	require.NoError(t, err)
	require.Equal(t, float64(30), captured[6]["duration"])
	require.Equal(t, 30, resolveMuseDuration(&UnifiedVideoJobSpec{Duration: 31}))
	require.Equal(t, 30, resolveMuseDuration(&UnifiedVideoJobSpec{Duration: 90}))

	// 5. 拒绝 asset:// 且不触发上游 HTTP
	before := len(captured)
	_, err = adapter.Submit(context.Background(), creds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMuseVideo20,
		TranslatedPrompt: "forbidden asset",
		FirstFrameURL:    "asset://local/1.jpg",
	})
	require.Error(t, err)
	require.Equal(t, before, len(captured))
}

func TestMuseVideo20_PollURLVariantsAndFailure(t *testing.T) {
	responses := map[string]string{
		"task_top_url":      `{"id":"task_top_url","status":"completed","duration":10,"url":"https://cdn.example.com/top.mp4"}`,
		"task_video_url":    `{"id":"task_video_url","status":"completed","duration":8,"video_url":"https://cdn.example.com/video_url.mp4"}`,
		"task_result_url":   `{"id":"task_result_url","status":"completed","duration":6,"result":{"url":"https://cdn.example.com/result_url.mp4"}}`,
		"task_result_vurl":  `{"id":"task_result_vurl","status":"completed","duration":6,"result":{"video_url":"https://cdn.example.com/result_vurl.mp4"}}`,
		"task_meta_url":     `{"id":"task_meta_url","status":"completed","duration":5,"metadata":{"url":"https://cdn.example.com/meta.mp4"}}`,
		"task_content_vurl": `{"id":"task_content_vurl","status":"completed","duration":5,"content":{"video_url":"https://cdn.example.com/content.mp4"}}`,
		"task_no_url":       `{"id":"task_no_url","status":"completed","duration":5}`,
		"task_queued":       `{"id":"task_queued","status":"queued","progress":0}`,
		"task_running":      `{"id":"task_running","status":"in_progress","progress":55}`,
		"task_failed":       `{"id":"task_failed","status":"failed","error":{"code":"GENERATION_ERROR","message":"prompt rejected"}}`,
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Path[len("/v1/videos/"):]
		body, ok := responses[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	adapter := NewMaiTokenVideoAdapter(srv.Client())
	creds := VideoAccountCredentials{AdapterType: VideoAdapterMaiToken, BaseURL: srv.URL, APIKey: "sk-poll"}

	urlCases := map[string]string{
		"task_top_url":      "https://cdn.example.com/top.mp4",
		"task_video_url":    "https://cdn.example.com/video_url.mp4",
		"task_result_url":   "https://cdn.example.com/result_url.mp4",
		"task_result_vurl":  "https://cdn.example.com/result_vurl.mp4",
		"task_meta_url":     "https://cdn.example.com/meta.mp4",
		"task_content_vurl": "https://cdn.example.com/content.mp4",
	}
	for id, wantURL := range urlCases {
		res, err := adapter.Poll(context.Background(), creds, id, nil)
		require.NoError(t, err, "id=%s", id)
		require.Equal(t, MediaTaskStatusSucceeded, res.Status)
		require.Len(t, res.Outputs, 1)
		require.Equal(t, wantURL, res.Outputs[0].SourceURL)
		require.False(t, res.NeedsContentDownload)
	}

	noURL, err := adapter.Poll(context.Background(), creds, "task_no_url", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, noURL.Status)
	require.True(t, noURL.NeedsContentDownload)

	qRes, err := adapter.Poll(context.Background(), creds, "task_queued", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusQueued, qRes.Status)

	rRes, err := adapter.Poll(context.Background(), creds, "task_running", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusRunning, rRes.Status)
	require.Equal(t, 55, rRes.Progress)

	fRes, err := adapter.Poll(context.Background(), creds, "task_failed", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, fRes.Status)
	require.Equal(t, "GENERATION_ERROR", fRes.ErrorCode)
	require.Equal(t, "prompt rejected", fRes.ErrorMessage)
}

func TestMuseVideo20_PricingAndEndToEndSettlement(t *testing.T) {
	// 1. 独立内置定价验证（0.07/s，仅按输出秒数结算，不把参考视频秒数计入计费秒数）
	spec, ok := GetBuiltinVideoModelSpec(VideoModelMuseVideo20)
	require.True(t, ok)

	q5, u5 := CalculateBuiltinVideoQuote(spec, "720p", 5, false, nil, 1.0, nil)
	require.InDelta(t, 0.35, q5.EstimatedCost, 1e-6)
	require.Equal(t, 5, u5.BillingSeconds)

	q30, u30 := CalculateBuiltinVideoQuote(spec, "720p", 30, false, nil, 1.0, nil)
	require.InDelta(t, 2.10, q30.EstimatedCost, 1e-6)
	require.Equal(t, 30, u30.BillingSeconds)

	// 10 秒输出 + 12 秒参考视频 -> 仅按输出 10 秒 * 0.07 = 0.70 元
	qRef, uRef := CalculateBuiltinVideoQuote(spec, "720p", 10, true, []float64{12.0}, 1.0, nil)
	require.InDelta(t, 0.70, qRef.EstimatedCost, 1e-6)
	require.Equal(t, 10, uRef.BillingSeconds)
	require.Equal(t, 10, uRef.DurationSeconds)
	require.InDelta(t, 12.0, uRef.InputVideoSeconds, 1e-6)

	actual, actualUsage := CalculateBuiltinVideoActualCost(
		spec, "720p", 10, true, 12.0,
		&MediaTaskUsage{DurationSeconds: 10, InputVideoSeconds: 12.0, BillingSeconds: 22},
		1.0, nil,
	)
	require.InDelta(t, 0.70, actual, 1e-6)
	require.Equal(t, 10, actualUsage.BillingSeconds)

	// 2. YingzoPricingService 旧配置自动回填 + 仅按输出秒数结算
	settingRepo := newTestOSSSettingRepo()
	legacyJSON := `{"version":1,"currency":"CNY","tiers":{"yingzo":{"llm":{"default_multiplier":1},"images":{},"videos":{},"audios":{}},"vip":{"llm":{"default_multiplier":1},"images":{},"videos":{},"audios":{}},"svip":{"llm":{"default_multiplier":1},"images":{},"videos":{},"audios":{}}}}`
	require.NoError(t, settingRepo.Set(context.Background(), yingzoPricingSettingKey, legacyJSON))

	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, nil, nil, nil)
	cfg := pricingSvc.GetConfig(context.Background())
	museTier, exists := cfg.Tiers[YingzoTierDefault].Videos[VideoModelMuseVideo20]
	require.True(t, exists, "legacy pricing config must backfill muse-video-2.0")
	require.InDelta(t, 0.07, museTier.ResolutionPrices["720p"].WithoutVideoRef, 1e-6)
	require.InDelta(t, 0.07, museTier.ResolutionPrices["720p"].WithVideoRef, 1e-6)

	yq, yu := pricingSvc.QuoteVideo(context.Background(), YingzoTierDefault, VideoModelMuseVideo20, "720p", 10, true, []float64{12.0})
	require.InDelta(t, 0.70, yq.EstimatedCost, 1e-6)
	require.Equal(t, 10, yu.BillingSeconds)

	ys, ysu := pricingSvc.SettleVideoActualCost(
		context.Background(), YingzoTierDefault, VideoModelMuseVideo20, "720p", 10, true, 12.0,
		&MediaTaskUsage{DurationSeconds: 10, InputVideoSeconds: 12.0, BillingSeconds: 22},
	)
	require.InDelta(t, 0.70, ys, 1e-6)
	require.Equal(t, 10, ysu.BillingSeconds)

	// 3. 端到端 MediaTaskService + MaiTokenVideoAdapter + YingzoPricingService：
	//    场景 A：10 秒多模态参考（含 12 秒参考视频）-> 顶层 url 完成 -> 结算 0.70 元
	//    场景 B：首尾帧模式（旧客户端仍带 ratio=16:9）-> 上游绝不收 ratio -> 上游失败全额退还 0.35 元
	var submittedBodies []map[string]any
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("muse-20-mp4-bytes"))
	}))
	defer cdnSrv.Close()

	museSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			raw, _ := io.ReadAll(r.Body)
			var m map[string]any
			require.NoError(t, json.Unmarshal(raw, &m))
			submittedBodies = append(submittedBodies, m)
			w.Header().Set("Content-Type", "application/json")
			if len(submittedBodies) == 1 {
				_, _ = w.Write([]byte(`{"id":"muse_e2e_ok","status":"queued"}`))
			} else {
				_, _ = w.Write([]byte(`{"id":"muse_e2e_fail","status":"queued"}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/muse_e2e_ok":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "muse_e2e_ok",
				"status":     "completed",
				"duration":   10,
				"resolution": "720p",
				"url":        cdnSrv.URL + "/muse-ok.mp4",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/muse_e2e_fail":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"muse_e2e_fail","status":"failed","error":{"message":"upstream failed"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer museSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(museSrv.Client())

	_, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-Muse",
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     museSrv.URL,
		APIKey:      "sk-muse-live",
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetYingzoPricingService(pricingSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	// 场景 A：多模态参考 10s + 12s 参考视频
	reqA := UnifiedVideoRequest{
		Model:      VideoModelMuseVideo20,
		Prompt:     "结合参考图与参考视频生成连续镜头",
		Resolution: "720p",
		Ratio:      "16:9",
		Duration:   intPtr(10),
		Images:     []string{"transit/inputs/2026/12/20/1/ref.jpg"},
		Videos:     []string{"transit/inputs/2026/12/20/1/ref.mp4"},
		Audios:     []string{"transit/inputs/2026/12/20/1/ref.mp3"},
		InputMeta: map[string]any{
			"video_count":     1,
			"video_durations": []float64{12.0},
		},
	}
	createdA, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-muse-a", reqA.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.InDelta(t, 0.70, createdA.EstimatedCost, 1e-6)
	require.InDelta(t, 0.70, createdA.HoldAmount, 1e-6)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdA.TaskID))
	require.Len(t, submittedBodies, 1)
	require.Equal(t, VideoModelMuseVideo20, submittedBodies[0]["model"])
	require.Equal(t, "16:9", submittedBodies[0]["ratio"])
	require.Equal(t, float64(10), submittedBodies[0]["duration"])
	require.Len(t, submittedBodies[0]["referenceImages"], 1)
	require.Len(t, submittedBodies[0]["referenceVideos"], 1)
	require.Len(t, submittedBodies[0]["referenceAudios"], 1)
	_, hasContentA := submittedBodies[0]["content"]
	require.False(t, hasContentA)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdA.TaskID))
	doneA, err := svc.GetTask(context.Background(), 1, createdA.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneA.Status)
	require.InDelta(t, 0.70, doneA.ActualCost, 1e-6)
	require.InDelta(t, 99.30, holdRepo.userBalances[1], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)
	pubA := ToPublicVideoTaskView(doneA)
	require.NotEmpty(t, pubA.VideoURL)
	require.NotNil(t, pubA.Usage)
	require.Equal(t, 10, pubA.Usage.BillingSeconds)

	// 场景 B：首尾帧模式（旧客户端仍带 ratio="16:9"）-> 发往上游严格不含 ratio -> 失败全额退费
	reqB := UnifiedVideoRequest{
		Model:      VideoModelMuseVideo20,
		Prompt:     "首尾帧平滑过渡",
		Resolution: "720p",
		Ratio:      "16:9",
		Duration:   intPtr(5),
		FirstImage: "transit/inputs/2026/12/20/1/first.jpg",
		LastImage:  "transit/inputs/2026/12/20/1/last.jpg",
	}
	createdB, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-muse-b", reqB.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.InDelta(t, 0.35, createdB.EstimatedCost, 1e-6)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdB.TaskID))
	require.Len(t, submittedBodies, 2)
	_, hasRatioB := submittedBodies[1]["ratio"]
	require.False(t, hasRatioB, "Muse frame mode request to upstream must omit ratio")
	require.NotEmpty(t, submittedBodies[1]["first_image"])
	require.NotEmpty(t, submittedBodies[1]["last_image"])

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdB.TaskID))
	failedB, err := svc.GetTask(context.Background(), 1, createdB.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, failedB.Status)
	require.InDelta(t, 99.30, holdRepo.userBalances[1], 1e-6, "failed task must refund full hold amount")
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)
}
