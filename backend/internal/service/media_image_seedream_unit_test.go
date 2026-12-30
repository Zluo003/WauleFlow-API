//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func encodeSolidTestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestSeedreamResolutionAndRefTranslation(t *testing.T) {
	// 1. 验证 3 档 (1K/1.5K/2K) × 8 种比例的精确 WxH 换算及档位像素边界铁律
	ratios := []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"}
	for _, tier := range []string{"1K", "1.5K", "2K"} {
		for _, ratio := range ratios {
			upstreamRes, resolvedTier, w, h, err := ResolveSeedreamResolution(tier, ratio)
			require.NoError(t, err, "tier=%s ratio=%s", tier, ratio)
			require.Equal(t, tier, resolvedTier)
			require.Contains(t, upstreamRes, "x")
			px := w * h
			require.GreaterOrEqual(t, px, SeedreamMinTotalPixels)
			require.LessOrEqual(t, px, SeedreamMaxTotalPixels)
			if tier == "2K" {
				require.Greater(t, px, SeedreamTier1KMaxPixels, "2K %s must be > 1K tier threshold", ratio)
			} else {
				require.LessOrEqual(t, px, SeedreamTier1KMaxPixels, "%s %s must be <= 1K tier threshold", tier, ratio)
			}
		}
	}

	// 核验关键规格点
	res, tier, w, h, err := ResolveSeedreamResolution("2K", "16:9")
	require.NoError(t, err)
	require.Equal(t, "2560x1440", res)
	require.Equal(t, "2K", tier)
	require.Equal(t, 2560, w)
	require.Equal(t, 1440, h)

	res, tier, w, h, err = ResolveSeedreamResolution("1.5K", "16:9")
	require.NoError(t, err)
	require.Equal(t, "1920x1080", res)
	require.Equal(t, "1.5K", tier)
	require.Equal(t, 1920, w)
	require.Equal(t, 1080, h)

	// 合法自定义 WxH 原样保留并自动归类像素档位
	res, tier, w, h, err = ResolveSeedreamResolution("2048x1152", "16:9")
	require.NoError(t, err)
	require.Equal(t, "2048x1152", res)
	require.Equal(t, "1K", tier) // 2,359,296 <= 2,601,123
	require.Equal(t, 2048, w)
	require.Equal(t, 1152, h)

	// 非法档位与越界像素必须被拒绝
	for _, bad := range []string{"4K", "512x512", "4097x4097", "32x30000", "2560x64"} {
		_, _, _, _, err = ResolveSeedreamResolution(bad, "1:1")
		require.Error(t, err, "expected invalid resolution %s to fail", bad)
	}

	// 2. 验证 {{ref N}} -> 图N 翻译（含按 reference_order 映射）
	translated := TranslateImageRefPlaceholders("把 {{ref 1}} 的角色放到 {{ref 2}} 的背景里", []any{"image:1", "image:0"}, 2)
	require.Equal(t, "把 图2 的角色放到 图1 的背景里", translated)
	translatedDefault := TranslateImageRefPlaceholders("融合 {{ref 1}} 与 {{ref 2}}", nil, 2)
	require.Equal(t, "融合 图1 与 图2", translatedDefault)

	// 3. 验证普通模式与图层拆解模式校验规则（免 prompt、1 张参考图、禁 n>1、layer_max_count 2..30、禁 asset:// / data: / 私网）
	// 3.1 普通模式空 prompt 拒绝
	err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input:    MediaTaskInput{Prompt: "   "},
		Params:   map[string]any{"size": "1K", "ratio": "1:1"},
	}, false)
	require.Error(t, err)

	// 3.2 图层拆解免 prompt + 恰好 1 张参考图通过
	err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input:    MediaTaskInput{Prompt: "", InputObjectKeys: []string{"transit/inputs/2026/12/10/1/poster.png"}},
		Params:   map[string]any{"size": "1K", "ratio": "1:1", "layer": true, "layer_max_count": 6},
	}, false)
	require.NoError(t, err)

	// 3.3 图层拆解缺少参考图或参考图 > 1 必须拒绝
	err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input:    MediaTaskInput{Prompt: ""},
		Params:   map[string]any{"size": "1K", "layer": true},
	}, false)
	require.Error(t, err)

	err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input:    MediaTaskInput{InputObjectKeys: []string{"transit/inputs/a.png", "transit/inputs/b.png"}},
		Params:   map[string]any{"size": "1K", "layer": true},
	}, false)
	require.Error(t, err)

	// 3.4 图层拆解禁 n > 1，layer_max_count 越界（1 / 31）拒绝
	err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input:    MediaTaskInput{InputObjectKeys: []string{"transit/inputs/a.png"}},
		Params:   map[string]any{"size": "1K", "layer": true, "n": 2},
	}, false)
	require.Error(t, err)

	for _, badCount := range []int{1, 31} {
		err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
			Modality: MediaModalityImage,
			Model:    ImageModelSeedream55,
			Input:    MediaTaskInput{InputObjectKeys: []string{"transit/inputs/a.png"}},
			Params:   map[string]any{"size": "1K", "layer": true, "layer_max_count": badCount},
		}, false)
		require.Error(t, err, "layer_max_count=%d should fail", badCount)
	}

	// 3.5 硬拒 asset://、data: Base64、内网地址及超过 14 张参考图
	for _, badRef := range []string{
		"asset://local/1.png",
		"data:image/png;base64,iVBORw0KGgo=",
		"http://127.0.0.1:8080/internal.png",
		"https://169.254.169.254/latest/meta-data",
	} {
		err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
			Modality: MediaModalityImage,
			Model:    ImageModelSeedream55,
			Input:    MediaTaskInput{Prompt: "ok", InputObjectKeys: []string{badRef}},
			Params:   map[string]any{"size": "1K"},
		}, false)
		require.Error(t, err, "bad ref %s must be rejected", badRef)
	}

	tooManyRefs := make([]string, 15)
	for i := range tooManyRefs {
		tooManyRefs[i] = "transit/inputs/2026/12/10/1/ref.png"
	}
	err = ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input:    MediaTaskInput{Prompt: "merge all", InputObjectKeys: tooManyRefs},
		Params:   map[string]any{"size": "1K"},
	}, false)
	require.Error(t, err)
}

func TestMaiTokenImageAdapter_Generate_LayerDecomp_NoAuthCDN_AndPixelTierRefund(t *testing.T) {
	png1K := encodeSolidTestPNG(t, 1024, 1024) // 1,048,576 px -> 1K 档 (0.25)
	png2K := encodeSolidTestPNG(t, 2400, 1600) // 3,840,000 px -> 2K 档 (0.45)

	// 1. 独立第三方 CDN：严格校验下载图片绝不携带 Authorization，且能测试 HTML 伪装拒绝
	var cdnAuthHeaders []string
	var cdnMu sync.Mutex
	var serveHTMLOnCDN atomic.Bool
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnMu.Lock()
		cdnAuthHeaders = append(cdnAuthHeaders, r.Header.Get("Authorization"))
		cdnMu.Unlock()
		if serveHTMLOnCDN.Load() {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html><body>access denied</body></html>"))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		if strings.Contains(r.URL.Path, "2k") {
			_, _ = w.Write(png2K)
			return
		}
		_, _ = w.Write(png1K)
	}))
	defer cdnSrv.Close()

	// 2. 模拟 MaiToken Seedream 上游：
	//    - 核验 POST /v1/images/tasks 带 Authorization 与 Idempotency-Key，且绝不发 ratio / aspect_ratio
	//    - 第 1 次 GET 轮询返 429 + Retry-After，验证保号退避绝不重提 POST
	//    - 第 2 次 GET 轮询返 3 层图层（2 张 1K 档 + 1 张未带 size 字段需靠真实 PNG DecodeConfig 识别为 2K 档）
	//    - GET /v1/images/tasks/{id}/content 返 302 跳到第三方 CDN，验证剥离 Authorization
	var postCount atomic.Int32
	var pollCount atomic.Int32
	var capturedCreate map[string]any
	var capturedIdemKey string
	var capturedAuth string

	maiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/tasks":
			postCount.Add(1)
			capturedAuth = r.Header.Get("Authorization")
			capturedIdemKey = r.Header.Get("Idempotency-Key")
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &capturedCreate)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"mt_img_layer_001","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/tasks/mt_img_layer_001":
			n := pollCount.Add(1)
			if n == 1 {
				w.Header().Set("Retry-After", "8")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			// 3 张图层：layer0 声明 1024x1024(1K)、layer1 声明 1536x1536(1K)、layer2 故意不填 size 字段但真实下载为 2400x1600(2K)
			payload := map[string]any{
				"id":     "mt_img_layer_001",
				"status": "succeeded",
				"images": []map[string]any{
					{
						"url":  cdnSrv.URL + "/layer0_1k.png",
						"size": "1024x1024",
						"layer": map[string]any{
							"z_index":     0,
							"background":  "opaque",
							"name":        "背景层",
							"description": "纯色背景",
							"bounding_box": map[string]any{
								"absolute":   []int{0, 0, 1024, 1024},
								"normalized": []int{0, 0, 1000, 1000},
							},
						},
					},
					{
						"url":  cdnSrv.URL + "/layer1_1k.png",
						"size": "1536x1536",
						"layer": map[string]any{
							"z_index":    1,
							"background": "transparent",
							"name":       "主体层",
						},
					},
					{
						"url": cdnSrv.URL + "/layer2_2k.png",
						// 故意省略 size，验证通过标准库 PNG DecodeConfig 识别出 2400x1600 -> 2K 档
						"layer": map[string]any{
							"z_index":    2,
							"background": "transparent",
							"name":       "前景标题层",
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(payload)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/mt_img_layer_001/content":
			require.Equal(t, "Bearer sk-maitoken-img-key", r.Header.Get("Authorization"))
			http.Redirect(w, r, cdnSrv.URL+"/fallback_2k.png", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer maiSrv.Close()

	// 3. 验证 /content 跨域 302 剥离 Authorization 与 HTML 伪装拒绝
	imgAdapter := NewMaiTokenImageAdapter(maiSrv.Client())
	creds := VideoAccountCredentials{
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     maiSrv.URL + "/v1",
		APIKey:      "sk-maitoken-img-key",
	}
	rawBytes, mime, dw, dh, err := imgAdapter.DownloadContent(context.Background(), creds, "mt_img_layer_001")
	require.NoError(t, err)
	require.Equal(t, "image/png", mime)
	require.Equal(t, 2400, dw)
	require.Equal(t, 1600, dh)
	require.Equal(t, png2K, rawBytes)
	cdnMu.Lock()
	require.NotEmpty(t, cdnAuthHeaders)
	require.Empty(t, cdnAuthHeaders[len(cdnAuthHeaders)-1], "cross-origin 302 MUST strip Authorization")
	cdnMu.Unlock()

	serveHTMLOnCDN.Store(true)
	_, _, _, _, err = imgAdapter.DownloadContent(context.Background(), creds, "mt_img_layer_001")
	require.Error(t, err)
	require.Contains(t, err.Error(), "not an image binary")
	serveHTMLOnCDN.Store(false)

	// 4. 完整端到端链路测试（MediaTaskService + MediaAccountService + OSS + Hold 预扣 & 真实像素分档多退少补）
	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[7] = 100.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(maiSrv.Client())

	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-Seedream-Primary",
		Modality:    MediaModalityImage,
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     maiSrv.URL,
		APIKey:      "sk-maitoken-img-key",
		Priority:    10,
		Weight:      100,
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: ImageModelSeedream55, AllowedResolutions: []string{"1K", "1.5K", "2K"}, Enabled: true},
		},
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(maiSrv.Client())

	// 创建图层拆解任务：省略 prompt、1 张 OSS transit/* 参考图、2K + 16:9、layer=true、layer_max_count=5
	// 预扣估算：1 张参考图 0.05 + 5 层 * 0.45(2K档) = 2.30 CNY
	created, err := svc.CreateTask(context.Background(), 7, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-seedream-layer-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input: MediaTaskInput{
			Prompt:          "",
			InputObjectKeys: []string{"transit/inputs/2026/12/10/7/source.png"},
		},
		Params: map[string]any{
			"size":            "2K",
			"ratio":           "16:9",
			"layer":           true,
			"layer_max_count": 5,
		},
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(created.TaskID, "med_"))
	require.Equal(t, "image.task", created.Object)
	require.InDelta(t, 2.30, created.EstimatedCost, 1e-6)

	// Step 1: 提交至上游 MaiToken
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.Equal(t, int32(1), postCount.Load())
	require.Equal(t, "Bearer sk-maitoken-img-key", capturedAuth)
	require.Equal(t, "idem-seedream-layer-1", capturedIdemKey)
	require.Equal(t, "seedream-5.5", capturedCreate["model"])
	require.Equal(t, "2K", capturedCreate["resolution"], "layer decomposition MUST send 1K/1.5K/2K/auto rather than WxH")
	require.Nil(t, capturedCreate["ratio"], "MUST NEVER send ratio to MaiToken Seedream")
	require.Nil(t, capturedCreate["aspect_ratio"], "MUST NEVER send aspect_ratio to MaiToken Seedream")
	require.Nil(t, capturedCreate["prompt"], "layer decomposition with empty prompt should omit prompt")
	po, ok := capturedCreate["provider_options"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, po["layer"])
	require.Equal(t, float64(5), po["layer_max_count"])

	// 验证参考图被自动签发为 2 小时（7200s）OSS 预签名 URL
	refs, ok := capturedCreate["reference_images"].([]any)
	require.True(t, ok)
	require.Len(t, refs, 1)
	parsedRefURL, err := url.Parse(refs[0].(string))
	require.NoError(t, err)
	require.Equal(t, "7200", parsedRefURL.Query().Get("x-oss-expires"))

	// Step 2: 第 1 次轮询遇 429 -> 必须保号退避（遵循 Retry-After: 8）、对外视图为 running，且绝不重提 POST
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.Equal(t, int32(1), postCount.Load())
	tRunning, err := svc.GetTask(context.Background(), 7, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSubmitted, tRunning.Status)
	require.Equal(t, "running", ToPublicVideoTaskView(tRunning).Status)
	require.NotNil(t, tRunning.NextPollAt)
	require.True(t, tRunning.NextPollAt.After(time.Now().UTC().Add(5*time.Second)))

	// Step 3: 第 2 次轮询成功 -> 下载 3 张真实 PNG 到自有 OSS，按真实像素分档重算多退少补！
	// 实际产出：1 张参考图 0.05 + 2 张 1K 档 (2*0.25=0.50) + 1 张 2K 档 (2400x1600, 0.45) = 1.00 CNY
	// 相比预扣 2.30 CNY 自动少扣并退回 1.30 CNY！
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.Equal(t, int32(1), postCount.Load())

	// 核验全部 3 次 CDN 下载均未携带 Authorization
	cdnMu.Lock()
	for _, h := range cdnAuthHeaders {
		require.Empty(t, h, "direct CDN image download must NEVER send Authorization header")
	}
	cdnMu.Unlock()

	tDone, err := svc.GetTask(context.Background(), 7, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, tDone.Status)
	require.InDelta(t, 1.00, tDone.ActualCost, 1e-6)
	require.Len(t, tDone.Outputs, 3)

	// 验证图层元数据和 PNG 真实解码宽高
	require.NotNil(t, tDone.Outputs[0].Layer)
	require.Equal(t, 0, tDone.Outputs[0].Layer.ZIndex)
	require.Equal(t, "opaque", tDone.Outputs[0].Layer.Background)
	require.Equal(t, "背景层", tDone.Outputs[0].Layer.Name)
	require.NotNil(t, tDone.Outputs[0].Layer.BoundingBox)
	require.Equal(t, []int{0, 0, 1024, 1024}, tDone.Outputs[0].Layer.BoundingBox.Absolute)
	require.Equal(t, []int{0, 0, 1000, 1000}, tDone.Outputs[0].Layer.BoundingBox.Normalized)

	require.Equal(t, 2400, tDone.Outputs[2].Width)
	require.Equal(t, 1600, tDone.Outputs[2].Height)
	require.NotNil(t, tDone.Outputs[2].Layer)
	require.Equal(t, 2, tDone.Outputs[2].Layer.ZIndex)
	require.Equal(t, "前景标题层", tDone.Outputs[2].Layer.Name)

	// 验证 Hold 账务精准结算为 1.00 CNY（预扣 2.30 后自动多退 1.30 -> 余额 99.00、冻结清零）
	hold, err := holdRepo.GetBalanceHold(context.Background(), tDone.HoldID)
	require.NoError(t, err)
	require.Equal(t, BalanceHoldStatusSettled, hold.Status)
	require.InDelta(t, 1.00, hold.SettledAmount, 1e-6)
	require.InDelta(t, 99.00, holdRepo.userBalances[7], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[7], 1e-6)

	// 验证脱敏下游视图：object="image.task"，outputs/images/data/urls 全部指向本平台 OSS 且零上游泄露
	view := ToPublicVideoTaskView(tDone)
	require.Equal(t, "image.task", view.Object)
	require.Len(t, view.Outputs, 3)
	require.Len(t, view.Images, 3)
	require.Len(t, view.Data, 3)
	require.Len(t, view.URLs, 3)
	require.NotNil(t, view.Usage)
	require.Equal(t, 3, view.Usage.OutputImages)
	require.Equal(t, 1, view.Usage.RefImages)
	require.Equal(t, 2, view.Usage.Tier1KCount)
	require.Equal(t, 1, view.Usage.Tier2KCount)
	for i := 0; i < 3; i++ {
		require.NotContains(t, view.Outputs[i].DownloadURL, cdnSrv.URL)
		require.NotContains(t, view.Outputs[i].DownloadURL, maiSrv.URL)
		require.Equal(t, view.Outputs[i].DownloadURL, view.Images[i].URL)
		require.Equal(t, view.Outputs[i].DownloadURL, view.Data[i].URL)
		require.Equal(t, view.Outputs[i].DownloadURL, view.URLs[i])
	}
	rawView, err := json.Marshal(view)
	require.NoError(t, err)
	require.NotContains(t, string(rawView), "maitoken")
	require.NotContains(t, string(rawView), "mt_img_layer_001")
}

func TestImageAccountPool_429Failover_CatalogAndConnectionProbe(t *testing.T) {
	// 1. 验证双模态 Admin Catalog（video + image 均附带完整字段）与 seedream-5.5 的 @form-create 规则
	imgCatalog := GetMediaAccountAdminCatalogByModality(MediaModalityImage)
	topAdapters, ok := imgCatalog.Adapters.([]ImageAdapterCatalogItem)
	require.True(t, ok)
	require.Len(t, topAdapters, 5)
	require.Equal(t, VideoAdapterMaiToken, topAdapters[0].Type)
	require.Equal(t, ImageAdapterOpenAIImages, topAdapters[1].Type)
	require.Equal(t, VideoAdapterOairegbox, topAdapters[2].Type)
	require.Equal(t, ImageAdapterMidjourney, topAdapters[3].Type)
	require.Equal(t, ImageAdapterMaiTokenSeedreamEco, topAdapters[4].Type)
	topModels, ok := imgCatalog.Models.([]ImageAdminModelCatalogItem)
	require.True(t, ok)
	require.Len(t, topModels, 3)
	require.Len(t, imgCatalog.VideoAdapters, 8)
	require.Len(t, imgCatalog.VideoModels, 18)
	require.Len(t, imgCatalog.ImageAdapters, 5)
	require.Len(t, imgCatalog.ImageModels, 3)
	require.Equal(t, ImageModelSeedream55, imgCatalog.ImageModels[0].ID)
	require.True(t, imgCatalog.ImageModels[0].SupportsLayer)
	require.Equal(t, 14, imgCatalog.ImageModels[0].MaxRefImages)

	spec, ok := GetBuiltinImageModelSpec(ImageModelSeedream55)
	require.True(t, ok)
	appModel := spec.BuildCatalogMediaModel([]string{"1K", "2K"})
	require.Equal(t, []string{"1K", "2K"}, appModel.ImageSizes)
	require.Len(t, appModel.ImageRatios, 14)
	require.Len(t, appModel.Rules, 1)
	require.Equal(t, "switch", appModel.Rules[0]["type"])
	require.Equal(t, "layer", appModel.Rules[0]["field"])
	require.Equal(t, "透明图层拆解", appModel.Rules[0]["title"])
	require.Equal(t, false, appModel.Rules[0]["value"])
	ctrls, ok := appModel.Rules[0]["control"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, ctrls, 1)
	subRules, ok := ctrls[0]["rule"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, subRules, 1)
	require.Equal(t, "inputNumber", subRules[0]["type"])
	require.Equal(t, "layer_max_count", subRules[0]["field"])
	require.Equal(t, 6, subRules[0]["value"])

	// 2. 模拟免扣费探针与 429 Failover
	var probeStatus atomic.Int32
	probeStatus.Store(http.StatusNotFound) // 404 表示鉴权通过且任务不存在，零扣费
	probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/images/tasks/probe_auth_check" {
			w.WriteHeader(int(probeStatus.Load()))
			_, _ = w.Write([]byte(`{"error":{"message":"task not found"}}`))
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v1/images/tasks" {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"rate limit"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer probeSrv.Close()

	backupSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/images/tasks" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"mt_backup_img_88","status":"queued"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer backupSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[9] = 100.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(probeSrv.Client())

	// 2.1 免扣费草稿连通性探测：404 判 OK=true，401 判 OK=false
	resOK, err := accSvc.TestDraft(context.Background(), TestMediaAccountInput{
		Modality:    MediaModalityImage,
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     probeSrv.URL,
		APIKey:      "sk-valid-key",
	})
	require.NoError(t, err)
	require.True(t, resOK.OK)

	probeStatus.Store(http.StatusUnauthorized)
	resDenied, err := accSvc.TestDraft(context.Background(), TestMediaAccountInput{
		Modality:    MediaModalityImage,
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     probeSrv.URL,
		APIKey:      "sk-invalid-key",
	})
	require.NoError(t, err)
	require.False(t, resDenied.OK)

	// 2.2 创建主备两个图片账号，验证 model_coverage 与 429 自动 Failover
	primaryAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-Image-P1",
		Modality:    MediaModalityImage,
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     probeSrv.URL,
		APIKey:      "sk-img-p1",
		Priority:    10,
		Weight:      100,
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: ImageModelSeedream55, AllowedResolutions: []string{"1K", "2K"}, Enabled: true},
		},
	})
	require.NoError(t, err)

	backupAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-Image-P2",
		Modality:    MediaModalityImage,
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     backupSrv.URL,
		APIKey:      "sk-img-p2",
		Priority:    20,
		Weight:      100,
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: ImageModelSeedream55, AllowedResolutions: []string{"1K", "1.5K", "2K"}, Enabled: true},
		},
	})
	require.NoError(t, err)

	listed, err := accSvc.List(context.Background(), MediaAccountListFilter{Modality: MediaModalityImage})
	require.NoError(t, err)
	require.Equal(t, int64(2), listed.Total)
	require.Len(t, listed.ModelCoverage, 3)
	require.Equal(t, ImageModelSeedream55, listed.ModelCoverage[0].LogicalModel)
	require.Equal(t, 2, listed.ModelCoverage[0].ActiveAccounts)
	require.Equal(t, ImageModelMuseImage20, listed.ModelCoverage[1].LogicalModel)
	require.Equal(t, 0, listed.ModelCoverage[1].ActiveAccounts)
	require.Equal(t, ImageModelMidjourneyV9, listed.ModelCoverage[2].LogicalModel)
	require.Equal(t, 0, listed.ModelCoverage[2].ActiveAccounts)

	// 验证 /v1/app/catalog 动态聚合 image_models
	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(probeSrv.Client())

	appCat, err := svc.GetAppCatalog(context.Background())
	require.NoError(t, err)
	require.Len(t, appCat.ImageModels, 1)
	require.Equal(t, ImageModelSeedream55, appCat.ImageModels[0].ID)
	require.Equal(t, []string{"1K", "1.5K", "2K"}, appCat.ImageModels[0].ImageSizes)

	// 创建生图任务并触发 429 Failover：P1 进 60s 冷却，P2 自动接盘并锁号
	created, err := svc.CreateTask(context.Background(), 9, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-img-failover-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input:    MediaTaskInput{Prompt: "neon cyberpunk skyline"},
		Params:   map[string]any{"size": "1K", "ratio": "16:9"},
	})
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))

	task, err := svc.GetTask(context.Background(), 9, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSubmitted, task.Status)
	require.NotNil(t, task.MediaAccountID)
	require.Equal(t, backupAcc.ID, *task.MediaAccountID)
	require.Equal(t, "mt_backup_img_88", task.UpstreamTaskID)

	p1After, err := accRepo.GetByID(context.Background(), primaryAcc.ID)
	require.NoError(t, err)
	require.NotNil(t, p1After.TempUnschedulableUntil)
	require.True(t, p1After.TempUnschedulableUntil.After(time.Now().UTC()))
}

func TestSeedreamLayerDecompositionResolutionAndMaiTokenPayload(t *testing.T) {
	// 1. ResolveSeedreamEffectiveResolution：layer=true 时完全忽略 ratio，仅输出 auto / 1K / 1.5K / 2K
	res, tier, w, h, err := ResolveSeedreamEffectiveResolution("2K", "16:9", true)
	require.NoError(t, err)
	require.Equal(t, "2K", res)
	require.Equal(t, "2K", tier)
	require.Equal(t, 2048, w)
	require.Equal(t, 2048, h)

	res, tier, w, h, err = ResolveSeedreamEffectiveResolution("1.5k", "21:9", true)
	require.NoError(t, err)
	require.Equal(t, "1.5K", res)
	require.Equal(t, "1.5K", tier)
	require.Equal(t, 1536, w)
	require.Equal(t, 1536, h)

	res, tier, w, h, err = ResolveSeedreamEffectiveResolution("", "16:9", true)
	require.NoError(t, err)
	require.Equal(t, "1K", res)
	require.Equal(t, "1K", tier)
	require.Equal(t, 1024, w)
	require.Equal(t, 1024, h)

	res, tier, w, h, err = ResolveSeedreamEffectiveResolution("AUTO", "9:16", true)
	require.NoError(t, err)
	require.Equal(t, "auto", res)
	require.Equal(t, "1K", tier)
	require.Equal(t, 1024, w)
	require.Equal(t, 1024, h)

	// 兼容外部 API 直调传合法 WxH -> 收敛为 1K / 2K 档位
	res, tier, w, h, err = ResolveSeedreamEffectiveResolution("2048x2048", "1:1", true)
	require.NoError(t, err)
	require.Equal(t, "2K", res)
	require.Equal(t, "2K", tier)
	require.Equal(t, 2048, w)
	require.Equal(t, 2048, h)

	res, tier, w, h, err = ResolveSeedreamEffectiveResolution("1280x960", "4:3", true)
	require.NoError(t, err)
	require.Equal(t, "1K", res)
	require.Equal(t, "1K", tier)

	// 非法 4K 在 layer=true 时被明确拒绝
	_, _, _, _, err = ResolveSeedreamEffectiveResolution("4K", "16:9", true)
	require.Error(t, err)
	require.Contains(t, err.Error(), "seedream layer decomposition resolution must be auto, 1K, 1.5K, 2K or 3K")

	// layer=false 时普通生图仍精确换算为 WxH
	resNormal, _, _, _, err := ResolveSeedreamEffectiveResolution("2K", "16:9", false)
	require.NoError(t, err)
	require.Equal(t, "2560x1440", resNormal)

	// 2. 端到端校验 ValidateUnifiedImageRequest + BuildUnifiedImageJobSpec + MaiTokenImageAdapter.Submit
	var capturedBodies []map[string]any
	mtSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		capturedBodies = append(capturedBodies, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"mt_layer_fix_001"}`))
	}))
	defer mtSrv.Close()

	// 场景 A：layer=true + size:"2K" + ratio:"16:9" + layer_max_count:2 + prompt:""
	createReq := CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input: MediaTaskInput{
			Prompt:          "",
			InputObjectKeys: []string{mtSrv.URL + "/ref.png"},
		},
		Params: map[string]any{
			"size":            "2K",
			"ratio":           "16:9",
			"layer":           true,
			"layer_max_count": 2,
		},
	}
	require.NoError(t, ValidateUnifiedImageRequest(createReq, true))
	task := &MediaTaskRecord{
		TaskID: "med_layer_res_2k",
		Model:  createReq.Model,
		Input:  createReq.Input,
		Params: createReq.Params,
	}
	jobSpec, err := BuildUnifiedImageJobSpec(context.Background(), nil, task, ImageModelSeedream55, true)
	require.NoError(t, err)
	require.True(t, jobSpec.Layer)
	require.Equal(t, "2K", jobSpec.Resolution)
	require.Equal(t, "2K", jobSpec.Tier)

	adapter := NewMaiTokenImageAdapter(mtSrv.Client())
	creds := VideoAccountCredentials{BaseURL: mtSrv.URL, APIKey: "sk-mt-layer"}
	_, err = adapter.Submit(context.Background(), creds, jobSpec)
	require.NoError(t, err)
	require.Len(t, capturedBodies, 1)
	require.Equal(t, "2K", capturedBodies[0]["resolution"])
	require.NotContains(t, capturedBodies[0]["resolution"], "x")
	_, hasRatio := capturedBodies[0]["ratio"]
	require.False(t, hasRatio)
	_, hasPrompt := capturedBodies[0]["prompt"]
	require.False(t, hasPrompt)
	po, ok := capturedBodies[0]["provider_options"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, po["layer"])
	require.Equal(t, float64(2), po["layer_max_count"])

	// 场景 B：size:"auto" 透传小写 "auto"
	taskAuto := &MediaTaskRecord{
		TaskID: "med_layer_res_auto",
		Model:  ImageModelSeedream55,
		Input:  MediaTaskInput{InputObjectKeys: []string{mtSrv.URL + "/ref.png"}},
		Params: map[string]any{"size": "AUTO", "ratio": "16:9", "layer": true},
	}
	jobAuto, err := BuildUnifiedImageJobSpec(context.Background(), nil, taskAuto, ImageModelSeedream55, true)
	require.NoError(t, err)
	require.Equal(t, "auto", jobAuto.Resolution)
	_, err = adapter.Submit(context.Background(), creds, jobAuto)
	require.NoError(t, err)
	require.Equal(t, "auto", capturedBodies[1]["resolution"])

	// 场景 C：适配器最后防线，即便直接收到 WxH 也收敛为档位
	_, err = adapter.Submit(context.Background(), creds, &UnifiedImageJobSpec{
		LogicalModel:       ImageModelSeedream55,
		UpstreamModel:      ImageModelSeedream55,
		Resolution:         "2560x1440",
		Tier:               "2K",
		Layer:              true,
		ReferenceImageURLs: []string{mtSrv.URL + "/ref.png"},
	})
	require.NoError(t, err)
	require.Equal(t, "2K", capturedBodies[2]["resolution"])
}
