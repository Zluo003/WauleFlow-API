//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWave14_CatalogAndAll8ModelSeries(t *testing.T) {
	// 1. GPT Image 2.5（1K/2K/4K, 14 比例, 4 条规则，不含 complexity）
	m25 := buildAccountImageCatalogModelWithTiers("gpt-image-2.5-flare", nil)
	require.Equal(t, "GPT Image 2.5 Flare", m25.Label)
	require.Equal(t, []string{"1K", "2K", "4K"}, m25.ImageSizes)
	require.Len(t, m25.ImageRatios, 14)
	require.Len(t, m25.Rules, 4)
	require.Equal(t, "quality", m25.Rules[0]["field"])
	require.Equal(t, "background", m25.Rules[1]["field"])
	require.Equal(t, "output_format", m25.Rules[2]["field"])
	require.Equal(t, "input_fidelity", m25.Rules[3]["field"])
	for _, r := range m25.Rules {
		props, ok := r["props"].(map[string]any)
		require.True(t, ok, "all select rules must carry props.teleported=false")
		require.Equal(t, false, props["teleported"])
	}

	// 2. GPT Image 2.6（额外第 5 条 complexity）
	m26 := buildAccountImageCatalogModelWithTiers("gpt-image-2.6-blaze", nil)
	require.Equal(t, "GPT Image 2.6 Blaze", m26.Label)
	require.Equal(t, []string{"1K", "2K", "4K"}, m26.ImageSizes)
	require.Len(t, m26.ImageRatios, 14)
	require.Len(t, m26.Rules, 5)
	require.Equal(t, "complexity", m26.Rules[4]["field"])
	require.Equal(t, "构图复杂度", m26.Rules[4]["title"])

	// 3. Gemini 3 Pro Image / Nano Banana 2.1 / Gemini 3.1 Flash Image（1K/2K/4K + Google 官方 14 比例）
	for _, id := range []string{"gemini-3-pro-image-preview", "nano-banana-2.1", "gemini-3.1-flash-image-preview"} {
		m := buildAccountImageCatalogModelWithTiers(id, nil)
		require.Equal(t, []string{"1K", "2K", "4K"}, m.ImageSizes, "model=%s", id)
		require.Len(t, m.ImageRatios, 14, "model=%s", id)
		require.Contains(t, m.ImageRatios, "4:1", "model=%s", id)
		require.Contains(t, m.ImageRatios, "1:4", "model=%s", id)
		require.Contains(t, m.ImageRatios, "8:1", "model=%s", id)
		require.Contains(t, m.ImageRatios, "1:8", "model=%s", id)
	}

	// 4. Nano Banana 3（原生 1K/2K/4K/8K + Google 官方 14 比例）
	nb3 := buildAccountImageCatalogModelWithTiers("nano-banana-3", nil)
	require.Equal(t, "Nano Banana 3", nb3.Label)
	require.Equal(t, []string{"1K", "2K", "4K", "8K"}, nb3.ImageSizes)
	require.Len(t, nb3.ImageRatios, 14)
	require.Contains(t, nb3.ImageRatios, "8:1")

	// 5. Seedream 5.5 别名（doubao-seedream-5-5 -> seedream-5.5）与 14 比例 + 图层拆解规则
	srSpec, ok := GetBuiltinImageModelSpec("doubao-seedream-5-5")
	require.True(t, ok)
	require.Equal(t, ImageModelSeedream55, srSpec.ID)
	srFromAccount := buildAccountImageCatalogModelWithTiers("doubao-seedream-5-5", nil)
	require.Equal(t, "doubao-seedream-5-5", srFromAccount.ID)
	require.Equal(t, []string{"1K", "1.5K", "2K", "3K"}, srFromAccount.ImageSizes)
	require.Len(t, srFromAccount.ImageRatios, 14)
	require.Len(t, srFromAccount.Rules, 1)
	require.Equal(t, "layer", srFromAccount.Rules[0]["field"])

	// 6. Account Extra openai_image_size_tiers 过滤（GetAppCatalogForAPIKey）
	yingzoGroup := Group{
		ID:                   10,
		Name:                 DefaultYingzoGroupName,
		Platform:             PlatformComposite,
		Status:               StatusActive,
		RateMultiplier:       1.0,
		AllowImageGeneration: true,
		ImagePrice1K:         wave14FloatPtr(0.04),
		ImagePrice2K:         wave14FloatPtr(0.08),
		ImagePrice4K:         wave14FloatPtr(0.16),
	}
	groupRepo := newYingzoTestGroupRepo(yingzoGroup)
	accRepo := newYingzoTestAccountRepo()
	require.NoError(t, accRepo.Create(context.Background(), &Account{
		ID:          201,
		Name:        "openai-limited-tiers",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    1,
		Credentials: map[string]any{
			"base_url": "https://api.example.com",
			"api_key":  "sk-test-limited",
			"model_mapping": map[string]any{
				"gpt-image-2.5-flare": "gpt-image-2.5-flare",
				"gpt-image-2.6-blaze": "gpt-image-2.6-blaze",
			},
		},
		Extra: map[string]any{
			AccountExtraOpenAIImageSizeTiers: []any{"1K", "2K"},
		},
	}))
	require.NoError(t, accRepo.BindGroups(context.Background(), 201, []int64{10}))

	svc := NewMediaTaskService(newMemMediaTaskRepo(), nil, nil, nil, nil, NewMediaProviderRegistry(), accRepo)
	svc.SetGroupRepository(groupRepo)
	gid := yingzoGroup.ID
	apiKey := &APIKey{ID: 1, UserID: 1, GroupID: &gid, Group: &yingzoGroup}
	cat, err := svc.GetAppCatalogForAPIKey(context.Background(), apiKey)
	require.NoError(t, err)
	require.Len(t, cat.ImageModels, 2)
	for _, im := range cat.ImageModels {
		require.Equal(t, []string{"1K", "2K"}, im.ImageSizes, "extra.openai_image_size_tiers must filter out 4K for %s", im.ID)
	}

	// 7. 视频模型别名解析、magi-2 规格、Rules（task_type / camera_fixed / seed）及别名归并
	aliasCases := map[string]string{
		"seedance-2.0":        VideoModelSeedance20,
		"doubao-seedance-2-0": VideoModelSeedance20,
		"seedance-2.0-fast":   VideoModelSeedance20Fast,
		"seedance-2.0-mini":   VideoModelSeedance20Mini,
		"seedance-2.5":        VideoModelSeedance25,
		"doubao-seedance-2-5": VideoModelSeedance25,
		"seedance-2.5-flash":  VideoModelSeedance25Flash,
		"happywan_prime":      VideoModelHappyWanPrime,
		"magi-2":              VideoModelMagi2,
		"sand-magi-2":         VideoModelMagi2,
		"magi-2-video":        VideoModelMagi2,
		"magi_2":              VideoModelMagi2,
	}
	for alias, wantID := range aliasCases {
		spec, found := GetBuiltinVideoModelSpec(alias)
		require.True(t, found, "alias=%s must resolve", alias)
		require.Equal(t, wantID, spec.ID, "alias=%s", alias)
	}

	magiSpec, ok := GetBuiltinVideoModelSpec(VideoModelMagi2)
	require.True(t, ok)
	require.Equal(t, "Magi-2", magiSpec.Label)
	require.Equal(t, "magi", magiSpec.Family)
	require.Equal(t, VideoBillingModePerSecond, magiSpec.BillingMode)
	require.Equal(t, []string{"1080p"}, magiSpec.Resolutions)
	require.Equal(t, 4, magiSpec.MinDuration)
	require.Equal(t, 30, magiSpec.MaxDuration)
	require.Equal(t, 10, magiSpec.MaxRefImages)
	require.Equal(t, 5, magiSpec.MaxRefVideos)
	require.Equal(t, 5, magiSpec.MaxRefAudios)
	require.InDelta(t, 0.80, magiSpec.PricePerSecond["1080p"], 1e-6)

	// 检查 Seedance 2.5 / Seedance 2.0 / HappyWan / Magi-2 的 Rules 字段组合（所有视频模型均已移除 seed 与 audio 开关）
	sd25Spec, _ := GetBuiltinVideoModelSpec(VideoModelSeedance25)
	sd25Model := sd25Spec.BuildCatalogMediaModel(nil)
	require.Len(t, sd25Model.Rules, 2)
	require.Equal(t, "task_type", sd25Model.Rules[0]["field"])
	require.Equal(t, "camera_fixed", sd25Model.Rules[1]["field"])
	require.Nil(t, sd25Model.Audio)

	sd20Spec, _ := GetBuiltinVideoModelSpec(VideoModelSeedance20)
	sd20Model := sd20Spec.BuildCatalogMediaModel(nil)
	require.Len(t, sd20Model.Rules, 1)
	require.Equal(t, "camera_fixed", sd20Model.Rules[0]["field"])
	require.Nil(t, sd20Model.Audio)

	hwSpec, _ := GetBuiltinVideoModelSpec(VideoModelHappyWan)
	hwModel := hwSpec.BuildCatalogMediaModel(nil)
	require.Len(t, hwModel.Rules, 1)
	require.Equal(t, "task_type", hwModel.Rules[0]["field"])
	require.Nil(t, hwModel.Audio)

	magiModel := magiSpec.BuildCatalogMediaModel(nil)
	require.Empty(t, magiModel.Rules)
	require.Nil(t, magiModel.Audio)

	// 核验全部内置视频模型目录均不暴露 seed/generate_audio/audio/sound 规则且不下发 audio 字段
	for _, s := range builtinVideoModelSpecs {
		cm := s.BuildCatalogMediaModel(nil)
		require.Nil(t, cm.Audio, "video catalog model %s must omit audio toggle", s.ID)
		for _, r := range cm.Rules {
			field, _ := r["field"].(string)
			require.NotContains(t, []string{"seed", "generate_audio", "audio", "sound"}, field, "video catalog model %s must not expose %s rule", s.ID, field)
		}
		raw, err := json.Marshal(cm)
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(raw, &decoded))
		_, hasAudioKey := decoded["audio"]
		require.False(t, hasAudioKey, "video catalog model %s JSON must omit audio key", s.ID)
	}

	// 自定义扩展视频模型同样不暴露 audio 字段与 seed 规则
	aggCustom := AggregateActiveVideoCatalogModels([]MediaAccountRecord{
		{
			ID:          99,
			Modality:    MediaModalityVideo,
			Status:      MediaAccountStatusActive,
			Schedulable: true,
			SupportedModels: []MediaAccountModelBinding{
				{LogicalModel: "custom-video-model", AllowedResolutions: []string{"720p"}, Enabled: true},
			},
		},
	})
	require.Len(t, aggCustom, 1)
	require.Nil(t, aggCustom[0].Audio)
	require.Empty(t, aggCustom[0].Rules)

	// 账号绑定别名时目录聚合不丢项且 findEnabledBinding 支持双向别名匹配
	aggVideo := AggregateActiveVideoCatalogModels([]MediaAccountRecord{
		{
			ID:          1,
			Modality:    MediaModalityVideo,
			Status:      MediaAccountStatusActive,
			Schedulable: true,
			SupportedModels: []MediaAccountModelBinding{
				{LogicalModel: "seedance-2.5", AllowedResolutions: []string{"720p", "1080p"}, Enabled: true},
				{LogicalModel: "sand-magi-2", AllowedResolutions: []string{"1080p"}, Enabled: true},
			},
		},
	})
	require.Len(t, aggVideo, 2)
	require.Equal(t, VideoModelSeedance25, aggVideo[0].ID)
	require.Equal(t, VideoModelMagi2, aggVideo[1].ID)

	matchedBinding, matched := findEnabledBinding(
		[]MediaAccountModelBinding{{LogicalModel: VideoModelSeedance25, AllowedResolutions: []string{"1080p"}, Enabled: true}},
		"seedance-2.5",
		"1080p",
	)
	require.True(t, matched)
	require.Equal(t, VideoModelSeedance25, matchedBinding.LogicalModel)

	aggImg := AggregateActiveImageCatalogModels([]MediaAccountRecord{
		{
			ID:          2,
			Modality:    MediaModalityImage,
			Status:      MediaAccountStatusActive,
			Schedulable: true,
			SupportedModels: []MediaAccountModelBinding{
				{LogicalModel: "doubao-seedream-5-5", AllowedResolutions: []string{"1K", "2K"}, Enabled: true},
			},
		},
	})
	require.Len(t, aggImg, 1)
	require.Equal(t, ImageModelSeedream55, aggImg[0].ID)
}

func TestWave14_OpenAIImageDimensionsAndSeedream14Ratios(t *testing.T) {
	// 1. OpenAI 1K/2K/4K × 14 比例全部 16px 对齐、单边<=3840、总像素<=8,294,400 且精确落入 ClassifyImageBillingTier
	ratios14 := []string{"1:1", "4:3", "3:4", "16:9", "9:16", "3:2", "2:3", "4:5", "5:4", "21:9", "2:1", "1:2", "3:1", "1:3"}
	for _, tier := range []string{"1K", "2K", "4K"} {
		for _, ratio := range ratios14 {
			w, h, sizeStr, resolvedTier := resolveOpenAIImageDimensions(tier, ratio)
			require.Equal(t, tier, resolvedTier, "tier=%s ratio=%s", tier, ratio)
			require.Equal(t, 0, w%16, "width must be 16px aligned: tier=%s ratio=%s size=%s", tier, ratio, sizeStr)
			require.Equal(t, 0, h%16, "height must be 16px aligned: tier=%s ratio=%s size=%s", tier, ratio, sizeStr)
			require.LessOrEqual(t, w, 3840, "width <= 3840: tier=%s ratio=%s size=%s", tier, ratio, sizeStr)
			require.LessOrEqual(t, h, 3840, "height <= 3840: tier=%s ratio=%s size=%s", tier, ratio, sizeStr)
			require.LessOrEqual(t, w*h, 8_294_400, "pixels <= 8,294,400: tier=%s ratio=%s size=%s", tier, ratio, sizeStr)
			classified, ok := ClassifyImageBillingTier(sizeStr)
			require.True(t, ok, "ClassifyImageBillingTier failed for %s", sizeStr)
			require.Equal(t, tier, classified, "tier=%s ratio=%s size=%s classified=%s", tier, ratio, sizeStr, classified)
		}
	}
	// 特别校验 1K 4:5 -> 768x960（16px 对齐，避免 800x1000）
	w45, h45, size45, _ := resolveOpenAIImageDimensions("1K", "4:5")
	require.Equal(t, 768, w45)
	require.Equal(t, 960, h45)
	require.Equal(t, "768x960", size45)

	// 2. Seedream 5.5 1K/1.5K/2K × 14 比例全部满足像素上下界与 2,601,123 计费阶梯；新增 6 比例精确 16px 对齐
	newSeedreamRatios := map[string]bool{"4:5": true, "5:4": true, "2:1": true, "1:2": true, "3:1": true, "1:3": true}
	for _, tier := range []string{"1K", "1.5K", "2K"} {
		for _, ratio := range ratios14 {
			res, resolvedTier, w, h, err := ResolveSeedreamResolution(tier, ratio)
			require.NoError(t, err, "seedream tier=%s ratio=%s", tier, ratio)
			require.Equal(t, tier, resolvedTier)
			if newSeedreamRatios[ratio] {
				require.Equal(t, 0, w%16, "seedream new ratio width 16px: tier=%s ratio=%s res=%s", tier, ratio, res)
				require.Equal(t, 0, h%16, "seedream new ratio height 16px: tier=%s ratio=%s res=%s", tier, ratio, res)
			}
			px := w * h
			require.GreaterOrEqual(t, px, SeedreamMinTotalPixels, "seedream min px: tier=%s ratio=%s res=%s", tier, ratio, res)
			require.LessOrEqual(t, px, SeedreamMaxTotalPixels, "seedream max px: tier=%s ratio=%s res=%s", tier, ratio, res)
			if tier == "2K" {
				require.Greater(t, px, SeedreamTier1KMaxPixels, "seedream 2K must exceed 1K cap: ratio=%s res=%s", ratio, res)
			} else {
				require.LessOrEqual(t, px, SeedreamTier1KMaxPixels, "seedream %s must stay in 1K billing tier: ratio=%s res=%s", tier, ratio, res)
			}
		}
	}
}

func TestWave14_OpenAIParamsTransparentCorrectionAndGeminiMutex(t *testing.T) {
	// 1. 直接验证 buildGeminiImageConfig 互斥约束
	cfgTier := buildGeminiImageConfig("8K", "4:1")
	require.Equal(t, map[string]any{"imageSize": "8K", "aspectRatio": "4:1"}, cfgTier)

	cfgWxH := buildGeminiImageConfig("2048x1152", "16:9")
	require.Equal(t, map[string]any{"imageSize": "2048x1152"}, cfgWxH)
	_, hasAspect := cfgWxH["aspectRatio"]
	require.False(t, hasAspect, "WxH imageSize must never include aspectRatio")

	// 2. 直接验证 buildAccountImageUpstreamParams 透明背景 + jpeg -> png 纠偏
	up26 := buildAccountImageUpstreamParams("gpt-image-2.6-blaze", map[string]any{
		"size":           "2K",
		"ratio":          "16:9",
		"quality":        "xhigh",
		"background":     "transparent",
		"output_format":  "jpeg",
		"complexity":     "high",
		"input_fidelity": "high",
	})
	require.Equal(t, "2048x1152", up26.Size)
	require.Equal(t, "xhigh", up26.Quality)
	require.Equal(t, "transparent", up26.Background)
	require.Equal(t, "png", up26.OutputFormat, "transparent + jpeg must auto-correct to png")
	require.Equal(t, "high", up26.Complexity)
	require.Equal(t, "high", up26.InputFidelity)
	require.True(t, up26.IsGPTImage26)

	// 3. HTTP 级验证：2.6 发送 complexity + 纠偏 png；2.5 不发送 complexity 且 auto 字段不发；edits 透传 input_fidelity
	tinyPNG := makeWave14TinyPNG(t, 16, 16)
	tinyB64 := base64.StdEncoding.EncodeToString(tinyPNG)

	var capturedGenBodies []map[string]any
	var capturedEditFidelity string
	var capturedEditOutputFmt string
	openAISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/images/generations":
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			capturedGenBodies = append(capturedGenBodies, body)
		case "/v1/images/edits":
			require.NoError(t, r.ParseMultipartForm(4<<20))
			capturedEditFidelity = r.FormValue("input_fidelity")
			capturedEditOutputFmt = r.FormValue("output_format")
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + tinyB64 + `"}]}`))
	}))
	defer openAISrv.Close()

	svc := NewMediaTaskService(newMemMediaTaskRepo(), nil, nil, nil, nil, NewMediaProviderRegistry(), nil)
	acc := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}

	// 2.6 generation
	_, status26, err := svc.callAccountImageUpstream(context.Background(), acc, openAISrv.URL, "sk-test", "gpt-image-2.6-blaze", "test 2.6", up26, 1, nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status26)
	require.Len(t, capturedGenBodies, 1)
	require.Equal(t, "2048x1152", capturedGenBodies[0]["size"])
	require.Equal(t, "xhigh", capturedGenBodies[0]["quality"])
	require.Equal(t, "transparent", capturedGenBodies[0]["background"])
	require.Equal(t, "png", capturedGenBodies[0]["output_format"])
	require.Equal(t, "high", capturedGenBodies[0]["complexity"])

	// 2.5 generation（auto 不发 + 2.5 不发 complexity）
	up25 := buildAccountImageUpstreamParams("gpt-image-2.5-flare", map[string]any{
		"size":          "1K",
		"ratio":         "1:1",
		"quality":       "auto",
		"background":    "auto",
		"output_format": "auto",
		"complexity":    "high",
	})
	_, status25, err := svc.callAccountImageUpstream(context.Background(), acc, openAISrv.URL, "sk-test", "gpt-image-2.5-flare", "test 2.5", up25, 1, nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status25)
	require.Len(t, capturedGenBodies, 2)
	_, hasQ := capturedGenBodies[1]["quality"]
	_, hasBg := capturedGenBodies[1]["background"]
	_, hasFmt := capturedGenBodies[1]["output_format"]
	_, hasCx := capturedGenBodies[1]["complexity"]
	require.False(t, hasQ)
	require.False(t, hasBg)
	require.False(t, hasFmt)
	require.False(t, hasCx, "gpt-image-2.5 must never send complexity")

	// 2.5 edits（透传 input_fidelity + transparent/jpg 纠偏为 png）
	upEdit := buildAccountImageUpstreamParams("gpt-image-2.5-flare", map[string]any{
		"size":           "1K",
		"background":     "transparent",
		"output_format":  "jpg",
		"input_fidelity": "high",
	})
	_, statusEdit, err := svc.callAccountImageUpstream(
		context.Background(),
		acc,
		openAISrv.URL,
		"sk-test",
		"gpt-image-2.5-flare",
		"edit prompt",
		upEdit,
		1,
		[]accountImageRefBlob{{Filename: "ref_1.png", MimeType: "image/png", Data: tinyPNG}},
	)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, statusEdit)
	require.Equal(t, "high", capturedEditFidelity)
	require.Equal(t, "png", capturedEditOutputFmt)

	// 4. Gemini 原生 :generateContent HTTP 级互斥实测
	var capturedGeminiConfigs []map[string]any
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		genCfg, _ := body["generationConfig"].(map[string]any)
		imgCfg, _ := genCfg["imageConfig"].(map[string]any)
		capturedGeminiConfigs = append(capturedGeminiConfigs, imgCfg)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"` + tinyB64 + `"}}]}}]}`))
	}))
	defer geminiSrv.Close()

	gemAcc := &Account{
		ID:       2,
		Platform: PlatformGemini,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url": geminiSrv.URL,
			"api_key":  "AIza-test",
		},
	}
	_, st1, err := svc.callGeminiNativeImageUpstream(context.Background(), gemAcc, "nano-banana-3", "8k panorama", "8K", "4:1", nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, st1)
	_, st2, err := svc.callGeminiNativeImageUpstream(context.Background(), gemAcc, "gemini-3.1-flash-image", "exact px", "2048x1152", "16:9", nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, st2)

	require.Len(t, capturedGeminiConfigs, 2)
	require.Equal(t, "8K", capturedGeminiConfigs[0]["imageSize"])
	require.Equal(t, "4:1", capturedGeminiConfigs[0]["aspectRatio"])
	require.Equal(t, "2048x1152", capturedGeminiConfigs[1]["imageSize"])
	_, wxhHasAspect := capturedGeminiConfigs[1]["aspectRatio"]
	require.False(t, wxhHasAspect, "Gemini native WxH must omit aspectRatio")
}

func TestWave14_VideoSeedNegativeOneOmitted_CameraFixedAndMagi2(t *testing.T) {
	// 1. UnifiedVideoRequest -> CreateMediaTaskRequest -> BuildUnifiedVideoJobSpec：seed=-1 转为 nil，camera_fixed=true 保留
	negOne := int64(-1)
	camFixed := true
	req := UnifiedVideoRequest{
		Model:       "seedance-2.5",
		Prompt:      "cyberpunk city at dusk",
		Resolution:  "1080p",
		Ratio:       "16:9",
		CameraFixed: &camFixed,
		Seed:        &negOne,
	}
	createReq := req.ToCreateMediaTaskRequest()
	require.Equal(t, true, createReq.Params["camera_fixed"])
	require.Equal(t, int64(-1), createReq.Params["seed"])

	task := &MediaTaskRecord{
		TaskID: "med_wave14_video_1",
		Model:  createReq.Model,
		Input:  createReq.Input,
		Params: createReq.Params,
	}
	jobSpec, err := BuildUnifiedVideoJobSpec(context.Background(), nil, task, VideoModelSeedance25, true)
	require.NoError(t, err)
	require.Nil(t, jobSpec.Seed, "seed=-1 must be normalized to nil")
	require.NotNil(t, jobSpec.CameraFixed)
	require.True(t, *jobSpec.CameraFixed)

	// 2. 三大视频适配器即使收到 spec.Seed = -1 也绝不发送 seed；收到 seed = 42 正确发送；Seedance 透传 camera_fixed
	var lastBody map[string]any
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		lastBody = body
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"up_vid_wave14_1"}`))
	}))
	defer mockSrv.Close()

	seedNeg := int64(-1)
	seedPos := int64(42)

	// SeedanceOfficialAdapter
	sdAdapter := NewSeedanceOfficialAdapter(mockSrv.Client())
	sdCreds := VideoAccountCredentials{BaseURL: mockSrv.URL, APIKey: "sk-sd"}
	_, err = sdAdapter.Submit(context.Background(), sdCreds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance25,
		UpstreamModel:    VideoModelSeedance25,
		TranslatedPrompt: "test",
		Resolution:       "720p",
		Ratio:            "16:9",
		Duration:         5,
		CameraFixed:      &camFixed,
		Seed:             &seedNeg,
	})
	require.NoError(t, err)
	_, hasSeed := lastBody["seed"]
	require.False(t, hasSeed, "SeedanceOfficialAdapter must omit seed when seed==-1")
	require.Equal(t, true, lastBody["camera_fixed"])

	_, err = sdAdapter.Submit(context.Background(), sdCreds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelSeedance25,
		UpstreamModel:    VideoModelSeedance25,
		TranslatedPrompt: "test",
		Resolution:       "720p",
		Duration:         5,
		Seed:             &seedPos,
	})
	require.NoError(t, err)
	require.Equal(t, float64(42), lastBody["seed"])

	// MaiTokenVideoAdapter
	mtAdapter := NewMaiTokenVideoAdapter(mockSrv.Client())
	mtCreds := VideoAccountCredentials{BaseURL: mockSrv.URL, APIKey: "sk-mt"}
	_, err = mtAdapter.Submit(context.Background(), mtCreds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelHappyWan,
		UpstreamModel:    VideoModelHappyWan,
		TranslatedPrompt: "test",
		Resolution:       "720p",
		Duration:         5,
		Seed:             &seedNeg,
	})
	require.NoError(t, err)
	_, hasSeed = lastBody["seed"]
	require.False(t, hasSeed, "MaiTokenVideoAdapter must omit seed when seed==-1")

	_, err = mtAdapter.Submit(context.Background(), mtCreds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelHappyWan,
		UpstreamModel:    VideoModelHappyWan,
		TranslatedPrompt: "test",
		Resolution:       "720p",
		Duration:         5,
		Seed:             &seedPos,
	})
	require.NoError(t, err)
	require.Equal(t, float64(42), lastBody["seed"])

	// XingAPIVideoAdapter
	xaAdapter := NewXingAPIVideoAdapter(mockSrv.Client())
	xaCreds := VideoAccountCredentials{BaseURL: mockSrv.URL, APIKey: "sk-xa"}
	_, err = xaAdapter.Submit(context.Background(), xaCreds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMagi2,
		UpstreamModel:    VideoModelMagi2,
		TranslatedPrompt: "test magi-2",
		Resolution:       "1080p",
		Duration:         10,
		Seed:             &seedNeg,
	})
	require.NoError(t, err)
	_, hasSeed = lastBody["seed"]
	require.False(t, hasSeed, "XingAPIVideoAdapter must omit seed when seed==-1")

	_, err = xaAdapter.Submit(context.Background(), xaCreds, &UnifiedVideoJobSpec{
		LogicalModel:     VideoModelMagi2,
		UpstreamModel:    VideoModelMagi2,
		TranslatedPrompt: "test magi-2",
		Resolution:       "1080p",
		Duration:         10,
		Seed:             &seedPos,
	})
	require.NoError(t, err)
	require.Equal(t, float64(42), lastBody["seed"])
}

func TestWave14_ChinesePricingRulesAndOpenAIImagesAdapter(t *testing.T) {
	svc := NewMediaTaskService(newMemMediaTaskRepo(), nil, nil, nil, nil, NewMediaProviderRegistry(), nil)

	// 1. Seedream 5.5 报价中文 PricingRule（普通 + 透明图层拆解）
	qSR, err := svc.Quote(context.Background(), MediaQuoteRequest{
		Modality: MediaModalityImage,
		Model:    "doubao-seedream-5-5",
		Params:   map[string]any{"size": "2K", "ratio": "16:9", "n": 2},
	})
	require.NoError(t, err)
	require.Equal(t, "CNY", qSR.Currency)
	require.Contains(t, qSR.PricingRule, "按像素分档计费")
	require.NotContains(t, qSR.PricingRule, "image_seedream:")

	qSRLayer, err := svc.Quote(context.Background(), MediaQuoteRequest{
		Modality: MediaModalityImage,
		Model:    "seedream-5.5",
		Params:   map[string]any{"size": "1K", "layer": true, "layer_max_count": 6},
	})
	require.NoError(t, err)
	require.Contains(t, qSRLayer.PricingRule, "透明图层拆解")
	require.NotContains(t, qSRLayer.PricingRule, "image_seedream:")

	// 2. GPT Image 2.5 / Nano Banana 3 分档报价 + 中文 PricingRule
	q25, err := svc.Quote(context.Background(), MediaQuoteRequest{
		Modality: MediaModalityImage,
		Model:    "gpt-image-2.5-flare",
		Params:   map[string]any{"size": "4K", "quality": "xhigh", "n": 1},
	})
	require.NoError(t, err)
	require.Equal(t, "CNY", q25.Currency)
	require.InDelta(t, 0.18, q25.EstimatedCost, 1e-6) // 4K default 0.12 * xhigh 1.5 = 0.18
	require.Contains(t, q25.PricingRule, "4K")
	require.Contains(t, q25.PricingRule, "超高画质")
	require.NotContains(t, q25.PricingRule, "account_image:")

	qNB3, err := svc.Quote(context.Background(), MediaQuoteRequest{
		Modality: MediaModalityImage,
		Model:    "nano-banana-3",
		Params:   map[string]any{"size": "8K", "n": 1},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.24, qNB3.EstimatedCost, 1e-6)
	require.Contains(t, qNB3.PricingRule, "8K")

	// 3. 视频模型报价中文 PricingRule（Magi-2 按秒 0.80 元/秒、Seedance 2.5 按量 Token）
	qMagi, err := svc.Quote(context.Background(), MediaQuoteRequest{
		Modality:  MediaModalityVideo,
		Model:     "sand-magi-2",
		Params:    map[string]any{"resolution": "1080p", "duration": 10},
		InputMeta: map[string]any{"video_durations": []any{5.0}},
	})
	require.NoError(t, err)
	require.Equal(t, "CNY", qMagi.Currency)
	require.InDelta(t, 12.00, qMagi.EstimatedCost, 1e-6) // (10 + 5) * 0.80 = 12.00
	require.Contains(t, qMagi.PricingRule, "按秒计费")
	require.Contains(t, qMagi.PricingRule, "参考视频")
	require.NotContains(t, qMagi.PricingRule, "video_per_second:")

	qSD25, err := svc.Quote(context.Background(), MediaQuoteRequest{
		Modality: MediaModalityVideo,
		Model:    "seedance-2.5",
		Params:   map[string]any{"resolution": "1080p", "duration": 6},
	})
	require.NoError(t, err)
	require.Equal(t, "CNY", qSD25.Currency)
	require.Contains(t, qSD25.PricingRule, "按量预估")
	require.Contains(t, qSD25.PricingRule, "百万 Token")
	require.NotContains(t, qSD25.PricingRule, "video_token:")

	// 4. Admin OpenAIImagesMediaAdapter 免扣费 TestConnection + Submit 参数透传与纠偏
	tinyPNG := makeWave14TinyPNG(t, 16, 16)
	tinyB64 := base64.StdEncoding.EncodeToString(tinyPNG)
	var modelsHits atomic.Int32
	var genPayload map[string]any
	adapterSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			modelsHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"gpt-image-2.6-blaze"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			require.NoError(t, json.NewDecoder(r.Body).Decode(&genPayload))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + tinyB64 + `"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer adapterSrv.Close()

	oaAdapter := NewOpenAIImagesMediaAdapter(adapterSrv.Client())
	oaCreds := VideoAccountCredentials{BaseURL: adapterSrv.URL, APIKey: "sk-oa-pool"}
	probeRes, err := oaAdapter.TestConnection(context.Background(), oaCreds)
	require.NoError(t, err)
	require.True(t, probeRes.OK)
	require.Equal(t, int32(1), modelsHits.Load())

	subRes, err := oaAdapter.Submit(context.Background(), oaCreds, &UnifiedImageJobSpec{
		LogicalModel:     "gpt-image-2.6-blaze",
		UpstreamModel:    "gpt-image-2.6-blaze",
		TranslatedPrompt: "neon lotus",
		Resolution:       "2048x1152",
		Tier:             "2K",
		N:                1,
		Params: map[string]any{
			"quality":       "high",
			"background":    "transparent",
			"output_format": "jpeg",
			"complexity":    "medium",
		},
	})
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, subRes.Status)
	require.Len(t, subRes.Outputs, 1)
	require.Equal(t, "2048x1152", genPayload["size"])
	require.Equal(t, "high", genPayload["quality"])
	require.Equal(t, "transparent", genPayload["background"])
	require.Equal(t, "png", genPayload["output_format"])
	require.Equal(t, "medium", genPayload["complexity"])
}

func TestVideoAdapters_DefaultOmitGenerateAudioAndSeedAndKeepStandardPricing(t *testing.T) {
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastBody = nil
		require.NoError(t, json.NewDecoder(r.Body).Decode(&lastBody))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"vid_default_audio_test_001"}`))
	}))
	defer srv.Close()

	creds := VideoAccountCredentials{BaseURL: srv.URL, APIKey: "sk-video-default-test"}
	assertOmitsAudioAndSeed := func(t *testing.T, adapterName string, body map[string]any) {
		t.Helper()
		require.NotNil(t, body, "%s must submit JSON body", adapterName)
		for _, forbidden := range []string{"generate_audio", "audio", "sound", "seed"} {
			_, exists := body[forbidden]
			require.False(t, exists, "%s must omit %q by default when caller does not specify it (body=%v)", adapterName, forbidden, body)
		}
	}

	buildSpec := func(t *testing.T, model string, resolution string, duration int, ratio string) *UnifiedVideoJobSpec {
		t.Helper()
		dur := duration
		uReq := UnifiedVideoRequest{
			Model:      model,
			Prompt:     "sunlit ocean waves crashing on basalt cliffs",
			Resolution: resolution,
			Duration:   &dur,
			Ratio:      ratio,
		}
		createReq := uReq.ToCreateMediaTaskRequest()
		require.NoError(t, ValidateUnifiedVideoRequest(createReq, true))
		task := &MediaTaskRecord{
			TaskID:   "med_no_audio_seed_" + model,
			Modality: MediaModalityVideo,
			Model:    model,
			Input:    createReq.Input,
			Params:   createReq.Params,
		}
		spec, err := BuildUnifiedVideoJobSpec(context.Background(), nil, task, model, true)
		require.NoError(t, err)
		require.Nil(t, spec.GenerateAudio, "model %s must keep GenerateAudio nil when omitted", model)
		require.Nil(t, spec.Seed, "model %s must keep Seed nil when omitted", model)
		return spec
	}

	adapters := []struct {
		name       string
		adapter    VideoUpstreamAdapter
		model      string
		resolution string
		duration   int
		ratio      string
	}{
		{
			name:       "seedance_official",
			adapter:    NewSeedanceOfficialAdapter(srv.Client()),
			model:      VideoModelSeedance25,
			resolution: "720p",
			duration:   5,
			ratio:      "16:9",
		},
		{
			name:       "maitoken_sdj_seedance_26_flash",
			adapter:    NewMaiTokenSDJVideoAdapter(srv.Client()),
			model:      VideoModelSeedance26Flash,
			resolution: "720p",
			duration:   5,
			ratio:      "16:9",
		},
		{
			name:       "maitoken_happywan",
			adapter:    NewMaiTokenVideoAdapter(srv.Client()),
			model:      VideoModelHappyWan,
			resolution: "720p",
			duration:   5,
			ratio:      "16:9",
		},
		{
			name:       "maitoken_muse",
			adapter:    NewMaiTokenVideoAdapter(srv.Client()),
			model:      VideoModelMuseVideo20,
			resolution: "720p",
			duration:   5,
			ratio:      "16:9",
		},
		{
			name:       "maitoken_kling",
			adapter:    NewMaiTokenKlingVideoAdapter(srv.Client()),
			model:      VideoModelKling45Preview,
			resolution: "1080p",
			duration:   5,
			ratio:      "16:9",
		},
		{
			name:       "xingapi",
			adapter:    NewXingAPIVideoAdapter(srv.Client()),
			model:      VideoModelHappyWan,
			resolution: "720p",
			duration:   5,
			ratio:      "16:9",
		},
		{
			name:       "oairegbox_muse",
			adapter:    NewOairegboxVideoAdapter(srv.Client()),
			model:      VideoModelMuseVideo20,
			resolution: "720p",
			duration:   5,
			ratio:      "16:9",
		},
		{
			name:       "nskeven_kling_eco",
			adapter:    NewNSKevenVideoAdapter(srv.Client()),
			model:      VideoModelKling45PreviewEco,
			resolution: "1080p",
			duration:   5,
			ratio:      "16:9",
		},
	}

	for _, tc := range adapters {
		t.Run(tc.name, func(t *testing.T) {
			spec := buildSpec(t, tc.model, tc.resolution, tc.duration, tc.ratio)
			_, err := tc.adapter.Submit(context.Background(), creds, spec)
			require.NoError(t, err)
			assertOmitsAudioAndSeed(t, tc.name, lastBody)
		})
	}

	// 验证未传 generate_audio 时，计费按模型标准（默认含音频）单价询价与结算，不发生降价漂移
	pricingSvc := NewYingzoPricingService(nil, nil, nil, nil, nil, nil, nil, nil)
	quote, usage := pricingSvc.QuoteVideo(context.Background(), YingzoTierDefault, VideoModelSeedance26Flash, "720p", 5, false, nil)
	require.Equal(t, "CNY", quote.Currency)
	require.Greater(t, quote.EstimatedCost, 0.0)
	require.Equal(t, quote.EstimatedCost, quote.HoldAmount)
	require.Equal(t, 5, usage.BillingSeconds)
	settled, settledUsage := pricingSvc.SettleVideoActualCost(context.Background(), YingzoTierDefault, VideoModelSeedance26Flash, "720p", 5, false, 0, nil)
	require.InDelta(t, quote.EstimatedCost, settled, 1e-6)
	require.Equal(t, 5, settledUsage.BillingSeconds)
}

func wave14FloatPtr(v float64) *float64 {
	return &v
}

func makeWave14TinyPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))))
	return buf.Bytes()
}
