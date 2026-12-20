//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func makeTinyTestPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 120, G: 180, B: 240, A: 255})
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestMuseImage20_CatalogAliasesAndValidation(t *testing.T) {
	// 1. 内置规格与别名解析
	for _, alias := range []string{
		ImageModelMuseImage20,
		"muse-image-2",
		"muse-image-2-0",
		"muse_image_2_0",
	} {
		spec, ok := GetBuiltinImageModelSpec(alias)
		require.True(t, ok, "alias %q should resolve", alias)
		require.Equal(t, ImageModelMuseImage20, spec.ID)
		require.Equal(t, "Muse Image 2.0", spec.Label)
		require.Equal(t, "muse", spec.Family)
		require.Equal(t, "CNY", spec.Currency)
		require.Equal(t, "2K", spec.DefaultSize)
		require.Equal(t, []string{"2K"}, spec.Resolutions)
		require.Equal(t, []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3"}, spec.Ratios)
		require.NotContains(t, spec.Ratios, "21:9")
		require.Equal(t, 20, spec.MaxRefImages)
		require.False(t, spec.SupportsLayer)
		require.InDelta(t, 0.0, spec.RefImagePrice, 1e-6)
		require.InDelta(t, 0.03, spec.Tier2KPrice, 1e-6)
		require.Equal(t, "2K: 0.03元/张", spec.PricingSummary)
		require.Equal(t, []string{VideoAdapterOairegbox}, spec.SupportedAdapters)
	}

	// 2. 图片适配器元数据与默认账号创建
	adapterMeta, ok := GetImageAdapterCatalogItem(VideoAdapterOairegbox)
	require.True(t, ok)
	require.Equal(t, MediaModalityImage, adapterMeta.Modality)
	require.Equal(t, "Oairegbox（Muse 生图协议）", adapterMeta.Name)
	require.Equal(t, "https://api.oairegbox.cc", adapterMeta.DefaultBaseURL)
	require.Equal(t, []string{ImageModelMuseImage20}, adapterMeta.DefaultModels)
	require.Equal(t, []string{ImageModelMuseImage20}, adapterMeta.RecommendedModels)

	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	acc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Oairegbox-Image-Muse",
		Modality:    MediaModalityImage,
		AdapterType: VideoAdapterOairegbox,
		APIKey:      "sk-oa-img-key",
	})
	require.NoError(t, err)
	require.Equal(t, MediaModalityImage, acc.Modality)
	require.Equal(t, "https://api.oairegbox.cc", acc.BaseURL)
	require.Len(t, acc.SupportedModels, 1)
	require.Equal(t, ImageModelMuseImage20, acc.SupportedModels[0].LogicalModel)
	require.Equal(t, []string{"2K"}, acc.SupportedModels[0].AllowedResolutions)

	spec, _ := GetBuiltinImageModelSpec(ImageModelMuseImage20)
	cm := spec.BuildCatalogMediaModel(nil)
	require.Equal(t, []string{"2K"}, cm.ImageSizes)
	require.Equal(t, []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3"}, cm.ImageRatios)
	require.Empty(t, cm.Rules, "Muse Image 2.0 must not expose layer rules")

	// 3. 分辨率与 7 画幅精确尺寸映射
	wantDims := map[string][2]int{
		"":     {1600, 1600},
		"auto": {1600, 1600},
		"1:1":  {1600, 1600},
		"16:9": {2048, 1152},
		"9:16": {1152, 2048},
		"4:3":  {1856, 1392},
		"3:4":  {1392, 1856},
		"3:2":  {1968, 1312},
		"2:3":  {1312, 1968},
	}
	for ratio, dims := range wantDims {
		res, tier, resolvedRatio, w, h, resErr := ResolveBuiltinImageResolution(spec, "2K", ratio, false)
		require.NoError(t, resErr, "ratio=%q", ratio)
		require.Equal(t, "2K", res)
		require.Equal(t, "2K", tier)
		if ratio == "" || ratio == "auto" {
			require.Equal(t, "1:1", resolvedRatio)
		} else {
			require.Equal(t, ratio, resolvedRatio)
		}
		require.Equal(t, dims[0], w)
		require.Equal(t, dims[1], h)
	}
	for _, okRes := range []string{"", "2K", "2k", "auto"} {
		_, tier, _, _, _, resErr := ResolveBuiltinImageResolution(spec, okRes, "16:9", false)
		require.NoError(t, resErr, "res=%q", okRes)
		require.Equal(t, "2K", tier)
	}

	// 4. 参数校验拒绝：非 2K 分辨率、21:9/非法画幅、n>4、参考图 >20、layer=true
	imgKey := "transit/inputs/2026/12/20/1/ref.jpg"
	for _, badRes := range []string{"1K", "1.5K", "4K", "8K", "1024x1024"} {
		err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
			Modality: MediaModalityImage,
			Model:    ImageModelMuseImage20,
			Input:    MediaTaskInput{Prompt: "sunset"},
			Params:   map[string]any{"resolution": badRes, "ratio": "16:9"},
		}, false)
		require.Error(t, err, "resolution %q must be rejected", badRes)
		require.Contains(t, err.Error(), "INVALID_RESOLUTION")
	}
	for _, badRatio := range []string{"21:9", "4:5", "2:1"} {
		err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
			Modality: MediaModalityImage,
			Model:    ImageModelMuseImage20,
			Input:    MediaTaskInput{Prompt: "sunset"},
			Params:   map[string]any{"resolution": "2K", "ratio": badRatio},
		}, false)
		require.Error(t, err, "ratio %q must be rejected", badRatio)
		require.Contains(t, err.Error(), "INVALID_RATIO")
	}

	// n=1..4 放行，n=0 或 n=5 拒绝
	require.NoError(t, ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelMuseImage20,
		Input:    MediaTaskInput{Prompt: "four variants", InputObjectKeys: makeRepeatedStrings(imgKey, 20)},
		Params:   map[string]any{"resolution": "2K", "ratio": "16:9", "n": 4},
	}, false))
	for _, badN := range []int{0, 5, 8} {
		err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
			Modality: MediaModalityImage,
			Model:    ImageModelMuseImage20,
			Input:    MediaTaskInput{Prompt: "too many images"},
			Params:   map[string]any{"n": badN},
		}, false)
		require.Error(t, err)
		require.Contains(t, err.Error(), "INVALID_IMAGE_COUNT")
	}

	// 参考图 > 20 拒绝
	err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelMuseImage20,
		Input:    MediaTaskInput{Prompt: "too many refs", InputObjectKeys: makeRepeatedStrings(imgKey, 21)},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "TOO_MANY_REFERENCE_IMAGES")

	// layer=true 无论是否传参考图均明确拒绝 LAYER_NOT_SUPPORTED
	err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelMuseImage20,
		Input:    MediaTaskInput{Prompt: "layer forbidden"},
		Params:   map[string]any{"layer": true},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "LAYER_NOT_SUPPORTED")
}

func TestOairegboxImageAdapter_SubmitSyncURLB64AsyncPollAndGuards(t *testing.T) {
	tinyPNG := makeTinyTestPNGBytes(t, 64, 36)
	tinyB64 := base64.StdEncoding.EncodeToString(tinyPNG)

	var captured []map[string]any
	mode := "sync_url"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"muse-image-2.0"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			raw, _ := io.ReadAll(r.Body)
			var m map[string]any
			require.NoError(t, json.Unmarshal(raw, &m))
			captured = append(captured, m)
			w.Header().Set("Content-Type", "application/json")
			switch mode {
			case "sync_url":
				_, _ = w.Write([]byte(`{"created":1730000000,"data":[{"url":"https://muse.ai/files/img1.webp"},{"url":"https://muse.ai/files/img2.webp"}]}`))
			case "sync_b64":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{{"b64_json": tinyB64}},
				})
			case "async":
				_, _ = w.Write([]byte(`{"id":"img_task_async_1","status":"queued"}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/generations/img_task_async_1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"img_task_async_1","status":"completed","data":[{"url":"https://muse.ai/files/async_ok.png"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/generations/img_task_408":
			w.WriteHeader(http.StatusRequestTimeout)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/generations/img_task_429":
			w.WriteHeader(http.StatusTooManyRequests)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/generations/img_task_502":
			w.WriteHeader(http.StatusBadGateway)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/generations/img_task_failed":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"img_task_failed","status":"failed","error":{"code":"policy_denied","message":"blocked"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := NewOairegboxImageAdapter(srv.Client())
	require.Equal(t, VideoAdapterOairegbox, adapter.Type())
	require.Equal(t, "https://api.oairegbox.cc", adapter.normalizeBaseURL("https://api.oairegbox.cc/v1/images/generations/"))
	require.Equal(t, "https://api.oairegbox.cc", adapter.normalizeBaseURL("https://api.oairegbox.cc/v1/images/edits"))

	creds := VideoAccountCredentials{
		AdapterType: VideoAdapterOairegbox,
		BaseURL:     srv.URL + "/v1",
		APIKey:      "sk-oa-img",
	}

	// TestConnection
	probe, err := adapter.TestConnection(context.Background(), creds)
	require.NoError(t, err)
	require.True(t, probe.OK)
	require.Equal(t, []string{ImageModelMuseImage20}, probe.DetectedModels)

	// 1. 同步 URL 返回 + 多图参考 + 可选参数 + 禁止 style/layer/21:9
	resURL, err := adapter.Submit(context.Background(), creds, &UnifiedImageJobSpec{
		LogicalModel:       ImageModelMuseImage20,
		UpstreamModel:      ImageModelMuseImage20,
		TranslatedPrompt:   "赛博朋克雨夜霓虹街道",
		NegativePrompt:     "blurry, text",
		Ratio:              "16:9",
		N:                  2,
		ReferenceImageURLs: []string{"https://cdn.example.com/r1.png", "https://cdn.example.com/r2.png"},
		Params: map[string]any{
			"seed":          int64(12345),
			"output_format": "PNG",
			"style":         "anime", // 严禁透传
		},
	})
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, resURL.Status)
	require.Len(t, resURL.Outputs, 2)
	require.Equal(t, "https://muse.ai/files/img1.webp", resURL.Outputs[0].SourceURL)
	require.Equal(t, "https://muse.ai/files/img2.webp", resURL.Outputs[1].SourceURL)

	b0 := captured[0]
	require.Equal(t, ImageModelMuseImage20, b0["model"])
	require.Equal(t, "赛博朋克雨夜霓虹街道", b0["prompt"])
	require.Equal(t, "16:9", b0["aspect_ratio"])
	require.Equal(t, float64(2), b0["n"])
	require.Equal(t, "url", b0["response_format"])
	require.Equal(t, "blurry, text", b0["negative_prompt"])
	require.Equal(t, float64(12345), b0["seed"])
	require.Equal(t, "png", b0["output_format"])
	require.Equal(t, []any{"https://cdn.example.com/r1.png", "https://cdn.example.com/r2.png"}, b0["images"])
	for _, forbidden := range []string{"style", "style_preset", "skill_preset", "layer", "layer_max_count", "size", "ratio"} {
		_, exists := b0[forbidden]
		require.False(t, exists, "Oairegbox image payload must not contain %q", forbidden)
	}

	// 2. 同步 b64_json 解码 + 非法 21:9/1024x1024 防线回退 1:1
	mode = "sync_b64"
	resB64, err := adapter.Submit(context.Background(), creds, &UnifiedImageJobSpec{
		LogicalModel:     ImageModelMuseImage20,
		TranslatedPrompt: "b64 output",
		Ratio:            "21:9", // 适配器最后防线：绝不发 21:9，回退 1:1
		N:                1,
	})
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, resB64.Status)
	require.Len(t, resB64.Outputs, 1)
	require.Equal(t, "image/png", resB64.Outputs[0].MimeType)
	require.Equal(t, 64, resB64.Outputs[0].Width)
	require.Equal(t, 36, resB64.Outputs[0].Height)
	require.Equal(t, "1:1", captured[1]["aspect_ratio"])

	// 3. 异步任务提交与轮询 + 408/429/502 重试 + failed 映射
	mode = "async"
	resAsync, err := adapter.Submit(context.Background(), creds, &UnifiedImageJobSpec{
		LogicalModel:     ImageModelMuseImage20,
		TranslatedPrompt: "async image",
		Ratio:            "3:2",
		N:                1,
	})
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSubmitted, resAsync.Status)
	require.Equal(t, "img_task_async_1", resAsync.UpstreamTaskID)

	pollOK, err := adapter.Poll(context.Background(), creds, "img_task_async_1", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, pollOK.Status)
	require.Len(t, pollOK.Outputs, 1)
	require.Equal(t, "https://muse.ai/files/async_ok.png", pollOK.Outputs[0].SourceURL)

	for _, id := range []string{"img_task_408", "img_task_429", "img_task_502"} {
		pollRetry, err := adapter.Poll(context.Background(), creds, id, nil)
		require.NoError(t, err)
		require.True(t, pollRetry.TransientRetry, "id=%s must return TransientRetry", id)
	}
	pollFail, err := adapter.Poll(context.Background(), creds, "img_task_failed", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, pollFail.Status)
	require.Equal(t, "policy_denied", pollFail.ErrorCode)

	// 4. 严禁 asset:// 且不发 HTTP
	before := len(captured)
	_, err = adapter.Submit(context.Background(), creds, &UnifiedImageJobSpec{
		LogicalModel:       ImageModelMuseImage20,
		TranslatedPrompt:   "bad asset",
		ReferenceImageURLs: []string{"asset://local/1.png"},
	})
	require.Error(t, err)
	require.Equal(t, before, len(captured))
}

func TestMuseImage20_PricingBackfillAndEndToEndSettlement(t *testing.T) {
	// 1. 独立内置定价：20 张参考图仍仅收 0.03 元/张，2 张产出收 0.06 元
	spec, ok := GetBuiltinImageModelSpec(ImageModelMuseImage20)
	require.True(t, ok)

	q1, u1 := CalculateBuiltinImageQuote(spec, 1600, 1600, 20, 1, false, 0, 1.0, nil)
	require.InDelta(t, 0.03, q1.EstimatedCost, 1e-6)
	require.Equal(t, 1, u1.Tier2KCount)
	require.Equal(t, 0, u1.Tier1KCount)

	q2, u2 := CalculateBuiltinImageQuote(spec, 2048, 1152, 20, 2, false, 0, 1.0, nil)
	require.InDelta(t, 0.06, q2.EstimatedCost, 1e-6)
	require.Equal(t, 2, u2.Tier2KCount)

	// 2. YingzoPricingService 旧配置自动回填 + 报价/结算均为 0.03 元/张 + 管理端定价目录显示 2K 单档位
	settingRepo := newTestOSSSettingRepo()
	legacyJSON := `{"version":1,"currency":"CNY","tiers":{"yingzo":{"llm":{"default_multiplier":1},"images":{"seedream-5.5":{"resolution_prices":{"1K":0.25,"2K":0.45}}},"videos":{},"audios":{}},"vip":{"llm":{"default_multiplier":1},"images":{},"videos":{},"audios":{}},"svip":{"llm":{"default_multiplier":1},"images":{},"videos":{},"audios":{}}}}`
	require.NoError(t, settingRepo.Set(context.Background(), yingzoPricingSettingKey, legacyJSON))

	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, nil, nil, nil)
	cfg := pricingSvc.GetConfig(context.Background())
	musePricing, exists := cfg.Tiers[YingzoTierDefault].Images[ImageModelMuseImage20]
	require.True(t, exists, "legacy pricing config must backfill muse-image-2.0")
	require.InDelta(t, 0.03, musePricing.ResolutionPrices["2K"], 1e-6)
	require.NotNil(t, musePricing.RefImagePrice)
	require.InDelta(t, 0.0, *musePricing.RefImagePrice, 1e-6)
	require.NotNil(t, musePricing.FreeRefImages)
	require.Equal(t, 20, *musePricing.FreeRefImages)

	// 即使 1:1 (1600x1600 <= 2.6M px) + 20 张参考图，仍严格命中 2K 档 0.03 元/张
	yq, yu := pricingSvc.QuoteImage(context.Background(), YingzoTierDefault, ImageModelMuseImage20, 1600, 1600, 20, 1, false, 0, "2K")
	require.InDelta(t, 0.03, yq.EstimatedCost, 1e-6)
	require.Equal(t, 1, yu.Tier2KCount)
	require.Equal(t, 0, yu.Tier1KCount)

	settled, su := pricingSvc.SettleImageActualCost(
		context.Background(), YingzoTierDefault, ImageModelMuseImage20, 20,
		[]MediaTaskOutput{{Width: 1600, Height: 1600}, {Width: 2048, Height: 1152}},
		1600, 1600, "2K",
	)
	require.InDelta(t, 0.06, settled, 1e-6)
	require.Equal(t, 2, su.Tier2KCount)

	summary := pricingSvc.BuildImagePricingSummary(context.Background(), YingzoTierDefault, ImageModelMuseImage20, []string{"2K"})
	require.Equal(t, "2K: ¥0.03/张", summary)

	adminPricing, err := pricingSvc.GetAdminCatalogAndConfig(context.Background())
	require.NoError(t, err)
	var foundAdminMuse *YingzoAdminImageModelItem
	for i := range adminPricing.ImageModels {
		if adminPricing.ImageModels[i].ID == ImageModelMuseImage20 {
			foundAdminMuse = &adminPricing.ImageModels[i]
			break
		}
	}
	require.NotNil(t, foundAdminMuse)
	require.Equal(t, []string{"2K"}, foundAdminMuse.Resolutions)
	require.False(t, foundAdminMuse.SupportsRefPricing)
	require.False(t, foundAdminMuse.SupportsLayer)

	// 3. 端到端 MediaTaskService + OairegboxImageAdapter + YingzoPricingService + OSS 落盘结算
	pngBytes := makeTinyTestPNGBytes(t, 1600, 1600)
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer cdnSrv.Close()

	var submittedBody map[string]any
	oaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations" {
			raw, _ := io.ReadAll(r.Body)
			require.NoError(t, json.Unmarshal(raw, &submittedBody))
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"url": cdnSrv.URL + "/muse-1.png"},
					{"url": cdnSrv.URL + "/muse-2.png"},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer oaSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(oaSrv.Client())

	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Oairegbox-Img-E2E",
		Modality:    MediaModalityImage,
		AdapterType: VideoAdapterOairegbox,
		BaseURL:     oaSrv.URL,
		APIKey:      "sk-oa-img-e2e",
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetYingzoPricingService(pricingSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	nTwo := 2
	req := UnifiedImageRequest{
		Model:      ImageModelMuseImage20,
		Prompt:     "多图参考角色立绘",
		Resolution: "2K",
		Ratio:      "16:9",
		N:          &nTwo,
		Images:     makeRepeatedStrings("transit/inputs/2026/12/20/1/ref.jpg", 20),
	}
	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-muse-img-e2e", req.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.InDelta(t, 0.06, created.EstimatedCost, 1e-6)
	require.InDelta(t, 0.06, created.HoldAmount, 1e-6)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID)) // 同步直出 -> 下载落盘 -> 结算
	require.Equal(t, ImageModelMuseImage20, submittedBody["model"])
	require.Equal(t, "16:9", submittedBody["aspect_ratio"])
	require.Equal(t, float64(2), submittedBody["n"])
	require.Len(t, submittedBody["images"], 20)
	_, hasStyle := submittedBody["style"]
	require.False(t, hasStyle)

	done, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, done.Status)
	require.Len(t, done.Outputs, 2)
	require.InDelta(t, 0.06, done.ActualCost, 1e-6)
	require.InDelta(t, 99.94, holdRepo.userBalances[1], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)
	require.True(t, strings.HasPrefix(done.Outputs[0].ObjectKey, "transit/outputs/"))
}
