package service

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ImageModelSeedream55              = "seedream-5.5"
	ImageModelMuseImage20             = "muse-image-2.0"
	ImageModelMidjourneyV9            = "midjourney-v9"
	ImageBillingModePerImagePixelTier = "per_image_pixel_tier"
	ImageBillingModePerRequest        = "per_request"

	midjourneyUpscaleTTL = 7 * 24 * time.Hour

	SeedreamMinEdgePixels     = 64
	SeedreamMinTotalPixels    = 921_600
	SeedreamTier1KMaxPixels   = 2_610_000
	SeedreamTier2KMaxPixels   = 6_000_000
	SeedreamMaxTotalPixels    = 8_294_400
	SeedreamEcoMaxTotalPixels = 16_777_216
	SeedreamEcoMaxEdgePixels  = 8192
	SeedreamMaxAspectRatio    = 16.0
	SeedreamDefaultLayerCount = 8
	SeedreamMinLayerCount     = 2
	SeedreamMaxLayerCount     = 30
)

// ImageAdapterCatalogItem 描述 Admin 端可选图片上游适配器元数据。
type ImageAdapterCatalogItem struct {
	Type                    string              `json:"type"`
	Modality                string              `json:"modality"`
	Name                    string              `json:"name"`
	Description             string              `json:"description"`
	DefaultBaseURL          string              `json:"default_base_url"`
	DefaultModels           []string            `json:"default_models"`
	RecommendedModels       []string            `json:"recommended_models"`
	DefaultUpstreamModels   map[string]string   `json:"default_upstream_models,omitempty"`
	DefaultModelResolutions map[string][]string `json:"default_model_resolutions,omitempty"`
}

// ImageAdminModelCatalogItem 描述 Admin 端展示的内置图片逻辑模型规格摘要。
type ImageAdminModelCatalogItem struct {
	ID                string   `json:"id"`
	Label             string   `json:"label"`
	Modality          string   `json:"modality"`
	Family            string   `json:"family"`
	BillingMode       string   `json:"billing_mode"`
	Currency          string   `json:"currency"`
	Resolutions       []string `json:"resolutions"`
	Ratios            []string `json:"ratios"`
	MaxRefImages      int      `json:"max_ref_images"`
	SupportsLayer     bool     `json:"supports_layer"`
	LayerMaxCountMin  int      `json:"layer_max_count_min"`
	LayerMaxCountMax  int      `json:"layer_max_count_max"`
	PricingSummary    string   `json:"pricing_summary"`
	SupportedAdapters []string `json:"supported_adapters"`
}

// BuiltinImageModelSpec 描述内置标准图片逻辑模型的完整规格、约束与像素分档定价。
type BuiltinImageModelSpec struct {
	ID                  string
	Label               string
	Family              string
	Description         string
	BillingMode         string
	Currency            string
	DefaultSize         string
	Resolutions         []string
	Ratios              []string
	MaxRefImages        int
	SupportsLayer       bool
	SupportsGridUpscale bool
	LayerMaxCountMin    int
	LayerMaxCountMax    int
	MinPixels           int
	Tier1KMaxPixels     int
	Tier2KMaxPixels     int
	MaxPixels           int
	RefImagePrice       float64
	Tier1KPrice         float64
	Tier2KPrice         float64
	Tier3KPrice         float64
	PricingSummary      string
	SupportedAdapters   []string
}

type imageDimensions struct {
	Width  int
	Height int
}

var (
	standardImageRatios = []string{
		"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3",
		"4:5", "5:4", "21:9", "2:1", "1:2", "3:1", "1:3",
	}

	// Muse Image 2.0 严格支持的 7 种常用画幅比例（不含 21:9）与原生 2K 输出像素映射。
	museImageRatios = []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3"}

	// Midjourney V9 支持的 8 种标准画幅比例（首轮默认 1K 四宫格，放大固定 4K）。
	midjourneyImageRatios = []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"}

	// MaiToken（特价渠道）doubao-seedream-5.5 严格支持的 8 种标准画幅比例。
	seedreamEcoImageRatios = []string{"1:1", "4:3", "3:4", "16:9", "9:16", "3:2", "2:3", "21:9"}

	museImagePresetDimensions = map[string]imageDimensions{
		"1:1":  {1600, 1600},
		"16:9": {2048, 1152},
		"9:16": {1152, 2048},
		"4:3":  {1856, 1392},
		"3:4":  {1392, 1856},
		"3:2":  {1968, 1312},
		"2:3":  {1312, 1968},
	}

	// Seedream 5.5 精确 (档位 + 14 比例) -> WxH 像素映射表：
	// 1K 与 1.5K 全部 <= 2,610,000 px（1K/1.5K 档），2K 全部在 (2,610,000, 6,000,000]（2K 档），3K 全部在 (6,000,000, 8,294,400]（3K 档，同时兼容官方与特价渠道）。
	seedreamPresetResolutionMap = map[string]map[string]imageDimensions{
		"1K": {
			"1:1":  {1024, 1024},
			"16:9": {1366, 768},
			"9:16": {768, 1366},
			"4:3":  {1152, 864},
			"3:4":  {864, 1152},
			"3:2":  {1248, 832},
			"2:3":  {832, 1248},
			"4:5":  {960, 1200},
			"5:4":  {1200, 960},
			"21:9": {1568, 672},
			"2:1":  {1440, 720},
			"1:2":  {720, 1440},
			"3:1":  {1728, 576},
			"1:3":  {576, 1728},
		},
		"1.5K": {
			"1:1":  {1536, 1536},
			"16:9": {1920, 1080},
			"9:16": {1080, 1920},
			"4:3":  {1728, 1296},
			"3:4":  {1296, 1728},
			"3:2":  {1800, 1200},
			"2:3":  {1200, 1800},
			"4:5":  {1344, 1680},
			"5:4":  {1680, 1344},
			"21:9": {2352, 1008},
			"2:1":  {2112, 1056},
			"1:2":  {1056, 2112},
			"3:1":  {2592, 864},
			"1:3":  {864, 2592},
		},
		"2K": {
			"1:1":  {2048, 2048},
			"16:9": {2560, 1440},
			"9:16": {1440, 2560},
			"4:3":  {2304, 1728},
			"3:4":  {1728, 2304},
			"3:2":  {2400, 1600},
			"2:3":  {1600, 2400},
			"4:5":  {1792, 2240},
			"5:4":  {2240, 1792},
			"21:9": {3024, 1296},
			"2:1":  {2880, 1440},
			"1:2":  {1440, 2880},
			"3:1":  {3456, 1152},
			"1:3":  {1152, 3456},
		},
		"3K": {
			"1:1":  {2880, 2880},
			"16:9": {3840, 2160},
			"9:16": {2160, 3840},
			"4:3":  {3264, 2448},
			"3:4":  {2448, 3264},
			"3:2":  {3504, 2336},
			"2:3":  {2336, 3504},
			"4:5":  {2560, 3200},
			"5:4":  {3200, 2560},
			"21:9": {4368, 1872},
			"2:1":  {4064, 2032},
			"1:2":  {2032, 4064},
			"3:1":  {4944, 1648},
			"1:3":  {1648, 4944},
		},
	}

	builtinImageAdapters = []ImageAdapterCatalogItem{
		{
			Type:              VideoAdapterMaiToken,
			Modality:          MediaModalityImage,
			Name:              "MaiToken（Seedream 官方生图协议）",
			Description:       "MaiToken 官方 Seedream 生图与图层拆解协议（/v1/images/tasks），支持文生图、最多 14 张参考图编辑、透明图层拆解与 3K(≤8.29M px) 画质",
			DefaultBaseURL:    "https://api.mai-token.com",
			DefaultModels:     []string{ImageModelSeedream55},
			RecommendedModels: []string{ImageModelSeedream55},
			DefaultUpstreamModels: map[string]string{
				ImageModelSeedream55: ImageModelSeedream55,
			},
			DefaultModelResolutions: map[string][]string{
				ImageModelSeedream55: {"1K", "1.5K", "2K", "3K"},
			},
		},
		{
			Type:           ImageAdapterOpenAIImages,
			Modality:       MediaModalityImage,
			Name:           "OpenAI 标准生图协议",
			Description:    "标准 /v1/images/generations 与 /v1/images/edits 协议，支持 GPT Image 2.5/2.6、Gemini 3 Pro Image、Nano Banana 2.1/3 及兼容聚合上游",
			DefaultBaseURL: "https://api.openai.com",
			DefaultModels: []string{
				"gpt-image-2.5-flare",
				"gpt-image-2.5-sunburst",
				"gpt-image-2.6-flare",
				"gpt-image-2.6-sunburst",
			},
			RecommendedModels: []string{
				"gpt-image-2.5-flare",
				"gpt-image-2.5-sunburst",
				"gpt-image-2.6-flare",
				"gpt-image-2.6-sunburst",
				"gemini-3-pro-image",
				"nano-banana-2.1",
				"nano-banana-3",
				ImageModelSeedream55,
			},
		},
		{
			Type:              VideoAdapterOairegbox,
			Modality:          MediaModalityImage,
			Name:              "Oairegbox（Muse 生图协议）",
			Description:       "Oairegbox 生图与多图编辑协议（/v1/images/generations），支持 Muse Image 2.0 原生 2K 画质与最多 20 张参考图编辑",
			DefaultBaseURL:    "https://api.oairegbox.cc",
			DefaultModels:     []string{ImageModelMuseImage20},
			RecommendedModels: []string{ImageModelMuseImage20},
		},
		{
			Type:              ImageAdapterMidjourney,
			Modality:          MediaModalityImage,
			Name:              "Midjourney (Discord)",
			Description:       "原生 Discord Gateway + Interactions v9 协议直连 Midjourney V9，支持四宫格生图（1K）与一步 4K 选图放大，强制转存 OSS",
			DefaultBaseURL:    "",
			DefaultModels:     []string{ImageModelMidjourneyV9},
			RecommendedModels: []string{ImageModelMidjourneyV9},
		},
		{
			Type:              ImageAdapterMaiTokenSeedreamEco,
			Modality:          MediaModalityImage,
			Name:              "MaiToken（特价渠道）",
			Description:       "MaiToken 特价渠道（/v1/images/generations · doubao-seedream-5.5），支持 1K/1.5K/2K/3K、8 种标准比例与最多 10 张参考图；遇到图层拆解或超范围参数自动切换官方渠道",
			DefaultBaseURL:    "https://api.mai-token.com",
			DefaultModels:     []string{ImageModelSeedream55},
			RecommendedModels: []string{ImageModelSeedream55},
			DefaultUpstreamModels: map[string]string{
				ImageModelSeedream55: "doubao-seedream-5.5",
			},
			DefaultModelResolutions: map[string][]string{
				ImageModelSeedream55: {"1K", "1.5K", "2K", "3K"},
			},
		},
	}

	builtinImageModelSpecs = []BuiltinImageModelSpec{
		{
			ID:                ImageModelSeedream55,
			Label:             "Seedream 5.5",
			Family:            "seedream",
			Description:       "新一代高质量文生图、多图参考编辑与原生透明图层拆解模型，支持 1K/1.5K/2K/3K 及自定义像素",
			BillingMode:       ImageBillingModePerImagePixelTier,
			Currency:          "CNY",
			DefaultSize:       "1K",
			Resolutions:       []string{"1K", "1.5K", "2K", "3K"},
			Ratios:            standardImageRatios,
			MaxRefImages:      14,
			SupportsLayer:     true,
			LayerMaxCountMin:  SeedreamMinLayerCount,
			LayerMaxCountMax:  SeedreamMaxLayerCount,
			MinPixels:         SeedreamMinTotalPixels,
			Tier1KMaxPixels:   SeedreamTier1KMaxPixels,
			Tier2KMaxPixels:   SeedreamTier2KMaxPixels,
			MaxPixels:         SeedreamEcoMaxTotalPixels,
			RefImagePrice:     0.05,
			Tier1KPrice:       0.25,
			Tier2KPrice:       0.45,
			Tier3KPrice:       0.65,
			PricingSummary:    "1K/1.5K(≤2.61M px): 0.25元/张 · 2K(≤6M px): 0.45元/张 · 3K(>6M px): 0.65元/张 · 参考图: 0.05元/张",
			SupportedAdapters: []string{VideoAdapterMaiToken, ImageAdapterMaiTokenSeedreamEco, ImageAdapterOpenAIImages},
		},
		{
			ID:                ImageModelMuseImage20,
			Label:             "Muse Image 2.0",
			Family:            "muse",
			Description:       "2K 原生高清文生图与多图编辑模型，支持最多 20 张参考图与 7 种常用画幅比例",
			BillingMode:       ImageBillingModePerImagePixelTier,
			Currency:          "CNY",
			DefaultSize:       "2K",
			Resolutions:       []string{"2K"},
			Ratios:            museImageRatios,
			MaxRefImages:      20,
			SupportsLayer:     false,
			LayerMaxCountMin:  0,
			LayerMaxCountMax:  0,
			RefImagePrice:     0,
			Tier1KPrice:       0.03,
			Tier2KPrice:       0.03,
			PricingSummary:    "2K: 0.03元/张",
			SupportedAdapters: []string{VideoAdapterOairegbox},
		},
		{
			ID:                  ImageModelMidjourneyV9,
			Label:               "Midjourney V9",
			Family:              "midjourney",
			Description:         "Midjourney V9 原生文生图与垫图模型，首轮输出 1K 四宫格并支持一键选图 4K 放大",
			BillingMode:         ImageBillingModePerRequest,
			Currency:            "CNY",
			DefaultSize:         "1K",
			Resolutions:         []string{"1K"},
			Ratios:              midjourneyImageRatios,
			MaxRefImages:        10,
			SupportsLayer:       false,
			SupportsGridUpscale: true,
			LayerMaxCountMin:    0,
			LayerMaxCountMax:    0,
			RefImagePrice:       0,
			Tier1KPrice:         0.30,
			Tier2KPrice:         0.60,
			PricingSummary:      "四宫格生图(1K): ¥0.30/次 · 选图放大(4K): ¥0.60/次",
			SupportedAdapters:   []string{ImageAdapterMidjourney},
		},
	}

	builtinImageModelMap = func() map[string]BuiltinImageModelSpec {
		m := make(map[string]BuiltinImageModelSpec, len(builtinImageModelSpecs))
		for _, spec := range builtinImageModelSpecs {
			m[spec.ID] = spec
		}
		return m
	}()

	builtinImageAdapterMap = func() map[string]ImageAdapterCatalogItem {
		m := make(map[string]ImageAdapterCatalogItem, len(builtinImageAdapters))
		for _, item := range builtinImageAdapters {
			m[item.Type] = item
		}
		return m
	}()
)

// ListBuiltinImageModelSpecs 返回全部内置图片模型规格副本。
func ListBuiltinImageModelSpecs() []BuiltinImageModelSpec {
	out := make([]BuiltinImageModelSpec, len(builtinImageModelSpecs))
	copy(out, builtinImageModelSpecs)
	return out
}

// GetBuiltinImageModelSpec 按逻辑模型 ID 或别名查找内置图片模型规格（忽略大小写）。
func GetBuiltinImageModelSpec(modelID string) (BuiltinImageModelSpec, bool) {
	normalized := strings.ToLower(strings.TrimSpace(modelID))
	switch normalized {
	case "doubao-seedream-5-5", "doubao-seedream-5.5", "seedream-5-5":
		normalized = ImageModelSeedream55
	case "muse-image-2", "muse-image-2-0", "muse_image_2_0":
		normalized = ImageModelMuseImage20
	case "midjourney-v9", "mj-v9", "midjourney_v9":
		normalized = ImageModelMidjourneyV9
	}
	spec, ok := builtinImageModelMap[normalized]
	return spec, ok
}

// IsMidjourneyImageModel 判断逻辑模型 ID 是否为内置 Midjourney V9 模型（含别名）。
func IsMidjourneyImageModel(modelID string) bool {
	spec, ok := GetBuiltinImageModelSpec(modelID)
	return ok && spec.ID == ImageModelMidjourneyV9
}

// IsBuiltinImageModel 判断逻辑模型 ID 是否属于内置图片模型目录。
func IsBuiltinImageModel(modelID string) bool {
	_, ok := GetBuiltinImageModelSpec(modelID)
	return ok
}

// GetImageAdapterCatalogItem 按适配器类型返回图片适配器元数据。
func GetImageAdapterCatalogItem(adapterType string) (ImageAdapterCatalogItem, bool) {
	item, ok := builtinImageAdapterMap[strings.ToLower(strings.TrimSpace(adapterType))]
	return item, ok
}

// GetImageAdminCatalogItems 返回 Admin 端图片适配器与模型列表。
func GetImageAdminCatalogItems() ([]ImageAdapterCatalogItem, []ImageAdminModelCatalogItem) {
	adapters := make([]ImageAdapterCatalogItem, 0, len(builtinImageAdapters))
	for _, item := range builtinImageAdapters {
		cp := item
		cp.DefaultModels = copyVideoStrings(item.DefaultModels)
		cp.RecommendedModels = copyVideoStrings(item.RecommendedModels)
		if len(item.DefaultUpstreamModels) > 0 {
			cp.DefaultUpstreamModels = make(map[string]string, len(item.DefaultUpstreamModels))
			for k, v := range item.DefaultUpstreamModels {
				cp.DefaultUpstreamModels[k] = v
			}
		}
		if len(item.DefaultModelResolutions) > 0 {
			cp.DefaultModelResolutions = make(map[string][]string, len(item.DefaultModelResolutions))
			for k, v := range item.DefaultModelResolutions {
				cp.DefaultModelResolutions[k] = copyVideoStrings(v)
			}
		}
		adapters = append(adapters, cp)
	}

	models := make([]ImageAdminModelCatalogItem, 0, len(builtinImageModelSpecs))
	for _, spec := range builtinImageModelSpecs {
		models = append(models, ImageAdminModelCatalogItem{
			ID:                spec.ID,
			Label:             spec.Label,
			Modality:          MediaModalityImage,
			Family:            spec.Family,
			BillingMode:       spec.BillingMode,
			Currency:          spec.Currency,
			Resolutions:       copyVideoStrings(spec.Resolutions),
			Ratios:            copyVideoStrings(spec.Ratios),
			MaxRefImages:      spec.MaxRefImages,
			SupportsLayer:     spec.SupportsLayer,
			LayerMaxCountMin:  spec.LayerMaxCountMin,
			LayerMaxCountMax:  spec.LayerMaxCountMax,
			PricingSummary:    spec.PricingSummary,
			SupportedAdapters: copyVideoStrings(spec.SupportedAdapters),
		})
	}
	return adapters, models
}

// BuildCatalogMediaModel 将内置图片模型规格转换为脱敏下游 CatalogMediaModel（含 @form-create/element-ui 图层拆解联动规则）。
func (spec BuiltinImageModelSpec) BuildCatalogMediaModel(allowedResolutions []string) CatalogMediaModel {
	sizes := filterAllowedImageResolutions(spec.Resolutions, allowedResolutions)
	if len(sizes) == 0 {
		sizes = copyVideoStrings(spec.Resolutions)
	}

	var rules []map[string]any
	if spec.SupportsLayer {
		rules = []map[string]any{
			{
				"type":  "switch",
				"field": "layer",
				"title": "透明图层拆解",
				"value": false,
				"control": []map[string]any{
					{
						"value": true,
						"rule": []map[string]any{
							{
								"type":  "inputNumber",
								"field": "layer_max_count",
								"title": "最大图层数 (2-30)",
								"value": 6,
								"props": map[string]any{
									"min":          spec.LayerMaxCountMin,
									"max":          spec.LayerMaxCountMax,
									"step":         1,
									"stepStrictly": true,
								},
							},
						},
					},
				},
			},
		}
	}

	return CatalogMediaModel{
		ID:                  spec.ID,
		Label:               spec.Label,
		Modality:            MediaModalityImage,
		SupportsPrice:       true,
		SupportsGridUpscale: spec.SupportsGridUpscale,
		ImageSizes:          sizes,
		ImageRatios:         copyVideoStrings(spec.Ratios),
		Mode:                []any{"text", "singleImage", "multiReference"},
		Rules:               rules,
		Description:         spec.Description,
	}
}

func filterAllowedImageResolutions(modelResolutions, allowed []string) []string {
	if len(allowed) == 0 {
		return copyVideoStrings(modelResolutions)
	}
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, r := range allowed {
		n := normalizeSeedreamTierLabel(r)
		if n != "" {
			allowedSet[n] = struct{}{}
		}
	}
	out := make([]string, 0, len(modelResolutions))
	for _, r := range modelResolutions {
		if _, ok := allowedSet[normalizeSeedreamTierLabel(r)]; ok {
			out = append(out, r)
		}
	}
	return out
}

// normalizeSeedreamTierLabel 将分辨率档位规范为大写（"1k" -> "1K", "1.5k" -> "1.5K", "2k" -> "2K", "3k"/"high" -> "3K"）。
func normalizeSeedreamTierLabel(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "1K":
		return "1K"
	case "1.5K":
		return "1.5K"
	case "2K":
		return "2K"
	case "3K", "HIGH":
		return "3K"
	case "4K":
		return "4K"
	case "8K":
		return "8K"
	default:
		return strings.TrimSpace(raw)
	}
}

// ParseWxH 解析 "WxH" 格式尺寸字符串（兼容 x / X / × / *）。
func ParseWxH(raw string) (int, int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, 0, false
	}
	normalized := strings.NewReplacer("X", "x", "×", "x", "*", "x").Replace(s)
	parts := strings.Split(normalized, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	w, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

// ResolveSeedreamResolution 将下游 (size/resolution + ratio) 精确换算为上游 Seedream resolution 参数、档位与像素宽高。
// - 若传 WxH：严格校验单边 64..8192、921,600 <= W*H <= 16,777,216 与宽高比 [1/16, 16]，原样返回 "WxH"；
// - 若传 1K/1.5K/2K/3K/high（缺省 1K）：未传 ratio 时返回档位与默认方图尺寸；传入 ratio 时按契约像素表精确换算为 "WxH"（3K 全比例严格落在 (6M, 8.2944M] 内）。
func ResolveSeedreamResolution(rawSizeOrRes, rawRatio string) (upstreamRes string, tier string, width int, height int, err error) {
	resInput := strings.TrimSpace(rawSizeOrRes)
	ratioInput := strings.TrimSpace(rawRatio)

	if w, h, ok := ParseWxH(resInput); ok {
		if err := validateSeedreamDimensions(w, h); err != nil {
			return "", "", 0, 0, err
		}
		return fmt.Sprintf("%dx%d", w, h), classifySeedreamPixelTier(w * h), w, h, nil
	}

	if resInput == "" {
		resInput = "1K"
	}
	tier = normalizeSeedreamTierLabel(resInput)
	ratioMap, isPreset := seedreamPresetResolutionMap[tier]
	if !isPreset {
		return "", "", 0, 0, fmt.Errorf("resolution %q is not supported by seedream-5.5 (expected 1K, 1.5K, 2K, 3K, or WxH within %d..%d px)", resInput, SeedreamMinTotalPixels, SeedreamEcoMaxTotalPixels)
	}

	if ratioInput == "" || strings.EqualFold(ratioInput, "auto") {
		sq := ratioMap["1:1"]
		return tier, tier, sq.Width, sq.Height, nil
	}

	if dim, found := ratioMap[ratioInput]; found {
		return fmt.Sprintf("%dx%d", dim.Width, dim.Height), tier, dim.Width, dim.Height, nil
	}

	// 支持其他合法 A:B 自定义比例按目标档位像素面积动态推算（16px 对齐并保证严格落在合法像素与档位边界内）
	rw, rh, ok := parseAspectRatioPair(ratioInput)
	if !ok {
		return "", "", 0, 0, fmt.Errorf("invalid image ratio %q", ratioInput)
	}
	aspect := rw / rh
	if aspect < 1.0/SeedreamMaxAspectRatio || aspect > SeedreamMaxAspectRatio {
		return "", "", 0, 0, fmt.Errorf("image ratio %q exceeds allowed aspect range 1:16..16:1", ratioInput)
	}
	var targetPixels float64
	switch tier {
	case "1K":
		targetPixels = 1_048_576
	case "1.5K":
		targetPixels = 2_200_000
	case "3K":
		targetPixels = 7_800_000
	default:
		targetPixels = 3_900_000
	}
	w := int(math.Round(math.Sqrt(targetPixels*aspect)/16.0)) * 16
	h := int(math.Round(math.Sqrt(targetPixels/aspect)/16.0)) * 16
	if w < SeedreamMinEdgePixels {
		w = SeedreamMinEdgePixels
	}
	if h < SeedreamMinEdgePixels {
		h = SeedreamMinEdgePixels
	}
	if tier == "3K" {
		if w > SeedreamEcoMaxEdgePixels {
			w = SeedreamEcoMaxEdgePixels
			h = int(math.Round(float64(w)/aspect/16.0)) * 16
			if h < SeedreamMinEdgePixels {
				h = SeedreamMinEdgePixels
			}
		}
		if h > SeedreamEcoMaxEdgePixels {
			h = SeedreamEcoMaxEdgePixels
			w = int(math.Round(float64(h)*aspect/16.0)) * 16
			if w < SeedreamMinEdgePixels {
				w = SeedreamMinEdgePixels
			}
		}
		for w*h > SeedreamMaxTotalPixels {
			if w >= h && w > SeedreamMinEdgePixels {
				w -= 16
			} else if h > SeedreamMinEdgePixels {
				h -= 16
			} else {
				break
			}
		}
	}
	if err := validateSeedreamDimensions(w, h); err != nil {
		return "", "", 0, 0, err
	}
	return fmt.Sprintf("%dx%d", w, h), tier, w, h, nil
}

// ResolveSeedreamEffectiveResolution 按是否启用透明图层拆解（layer）解析上游 Seedream resolution 参数：
//   - 普通生图/图生图（layer=false）：完整保留 ResolveSeedreamResolution 的 WxH 换算行为；
//   - 透明图层拆解（layer=true）：忽略 ratio，上游 resolution 输出 "auto" | "1K" | "1.5K" | "2K" | "3K"（官方渠道提交 3K 时转换为 "2880x2880"）。
func ResolveSeedreamEffectiveResolution(rawSizeOrRes, rawRatio string, layer bool) (upstreamRes string, tier string, width int, height int, err error) {
	if !layer {
		return ResolveSeedreamResolution(rawSizeOrRes, rawRatio)
	}
	resInput := strings.TrimSpace(rawSizeOrRes)
	if resInput == "" {
		return "1K", "1K", 1024, 1024, nil
	}
	if strings.EqualFold(resInput, "auto") {
		return "auto", "1K", 1024, 1024, nil
	}
	tier = normalizeSeedreamTierLabel(resInput)
	if ratioMap, isPreset := seedreamPresetResolutionMap[tier]; isPreset {
		sq := ratioMap["1:1"]
		return tier, tier, sq.Width, sq.Height, nil
	}
	if w, h, ok := ParseWxH(resInput); ok {
		if err := validateSeedreamDimensions(w, h); err != nil {
			return "", "", 0, 0, err
		}
		tier = classifySeedreamPixelTier(w * h)
		return tier, tier, w, h, nil
	}
	return "", "", 0, 0, fmt.Errorf("seedream layer decomposition resolution must be auto, 1K, 1.5K, 2K or 3K (got %q)", resInput)
}

// ResolveBuiltinImageResolution 按内置图片模型规格统一解析分辨率、计费档位、规范化画幅与预期宽高：
//   - muse-image-2.0：分辨率仅允许 "" / "2K" / "2k" / "auto"；画幅仅允许 "" / "auto" / 7 种常用比例（不含 21:9）；
//   - seedream-5.5：完整保留原有 ResolveSeedreamEffectiveResolution 行为。
func ResolveBuiltinImageResolution(
	spec BuiltinImageModelSpec,
	rawSizeOrRes, rawRatio string,
	layer bool,
) (upstreamRes string, tier string, resolvedRatio string, width int, height int, err error) {
	if spec.ID == ImageModelMidjourneyV9 {
		resInput := strings.TrimSpace(rawSizeOrRes)
		switch {
		case resInput == "", strings.EqualFold(resInput, "1K"), strings.EqualFold(resInput, "auto"):
			tier = "1K"
			width, height = 1024, 1024
		case strings.EqualFold(resInput, "4K"):
			tier = "4K"
			width, height = 4096, 4096
		default:
			return "", "", "", 0, 0, fmt.Errorf("resolution %q is not supported by %s (expected 1K)", resInput, spec.ID)
		}
		ratioInput := strings.TrimSpace(rawRatio)
		if ratioInput == "" || strings.EqualFold(ratioInput, "auto") {
			return tier, tier, "", width, height, nil
		}
		if !videoStringsContainsIgnoreCase(midjourneyImageRatios, ratioInput) {
			return "", "", "", 0, 0, fmt.Errorf("ratio %q is not supported by %s (supported: %s)", ratioInput, spec.ID, strings.Join(midjourneyImageRatios, ", "))
		}
		return tier, tier, ratioInput, width, height, nil
	}
	if spec.ID == ImageModelMuseImage20 {
		resInput := strings.TrimSpace(rawSizeOrRes)
		if resInput != "" && !strings.EqualFold(resInput, "2K") && !strings.EqualFold(resInput, "auto") {
			return "", "", "", 0, 0, fmt.Errorf("resolution %q is not supported by %s (only 2K is supported)", resInput, spec.ID)
		}
		ratioInput := strings.TrimSpace(rawRatio)
		if ratioInput == "" || strings.EqualFold(ratioInput, "auto") {
			ratioInput = "1:1"
		}
		dim, ok := museImagePresetDimensions[ratioInput]
		if !ok {
			return "", "", "", 0, 0, fmt.Errorf("ratio %q is not supported by %s (supported: %s)", ratioInput, spec.ID, strings.Join(museImageRatios, ", "))
		}
		return "2K", "2K", ratioInput, dim.Width, dim.Height, nil
	}
	res, t, w, h, resErr := ResolveSeedreamEffectiveResolution(rawSizeOrRes, rawRatio, layer)
	if resErr != nil {
		return "", "", "", 0, 0, resErr
	}
	return res, t, strings.TrimSpace(rawRatio), w, h, nil
}

func validateSeedreamDimensions(w, h int) error {
	if w < SeedreamMinEdgePixels || h < SeedreamMinEdgePixels {
		return fmt.Errorf("resolution %dx%d edge must be >= %d px", w, h, SeedreamMinEdgePixels)
	}
	if w > SeedreamEcoMaxEdgePixels || h > SeedreamEcoMaxEdgePixels {
		return fmt.Errorf("resolution %dx%d edge must be <= %d px", w, h, SeedreamEcoMaxEdgePixels)
	}
	pixels := w * h
	if pixels < SeedreamMinTotalPixels || pixels > SeedreamEcoMaxTotalPixels {
		return fmt.Errorf("resolution %dx%d (%d px) is out of allowed range [%d, %d]", w, h, pixels, SeedreamMinTotalPixels, SeedreamEcoMaxTotalPixels)
	}
	aspect := float64(w) / float64(h)
	if aspect < 1.0/SeedreamMaxAspectRatio || aspect > SeedreamMaxAspectRatio {
		return fmt.Errorf("resolution %dx%d aspect ratio %.3f is out of allowed range [1/16, 16]", w, h, aspect)
	}
	return nil
}

func parseAspectRatioPair(raw string) (float64, float64, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	a, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	b, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err1 != nil || err2 != nil || a <= 0 || b <= 0 || math.IsNaN(a) || math.IsNaN(b) {
		return 0, 0, false
	}
	return a, b, true
}

func classifySeedreamPixelTier(pixels int) string {
	if pixels > SeedreamTier2KMaxPixels {
		return "3K"
	}
	if pixels > SeedreamTier1KMaxPixels {
		return "2K"
	}
	return "1K"
}

func classifyBuiltinImagePixelTier(spec BuiltinImageModelSpec, pixels int) string {
	if len(spec.Resolutions) == 1 && strings.EqualFold(spec.Resolutions[0], "2K") {
		return "2K"
	}
	if spec.Tier2KMaxPixels > 0 && pixels > spec.Tier2KMaxPixels {
		return "3K"
	}
	if pixels > spec.Tier1KMaxPixels {
		return "2K"
	}
	return "1K"
}

// resolveSeedreamTierPrices 解析账号 pricing_override 与模型基准价，返回 (refImagePrice, tier1KPrice, tier2KPrice, tier3KPrice)。
func resolveSeedreamTierPrices(spec BuiltinImageModelSpec, pricingOverride map[string]any) (float64, float64, float64, float64) {
	refPrice := spec.RefImagePrice
	tier1K := spec.Tier1KPrice
	tier2K := spec.Tier2KPrice
	tier3K := spec.Tier3KPrice
	if tier3K <= 0 {
		tier3K = tier2K
	}

	if len(pricingOverride) == 0 {
		return refPrice, tier1K, tier2K, tier3K
	}
	candidates := []map[string]any{pricingOverride}
	if sub, ok := pricingOverride[spec.ID].(map[string]any); ok {
		candidates = append([]map[string]any{sub}, candidates...)
	}
	for _, m := range candidates {
		if v, ok := toFloat64(m["ref_image_price"]); ok && v >= 0 {
			refPrice = v
		}
		if v, ok := toFloat64(m["tier_1k_price"]); ok && v > 0 {
			tier1K = v
		}
		if v, ok := toFloat64(m["tier_2k_price"]); ok && v > 0 {
			tier2K = v
		}
		if v, ok := toFloat64(m["tier_3k_price"]); ok && v > 0 {
			tier3K = v
		}
		// 覆盖层级命中模型级时优先采用模型级不再继续向下覆盖
		if len(candidates) > 1 {
			break
		}
	}
	return refPrice, tier1K, tier2K, tier3K
}

// CalculateBuiltinImageQuote 依据像素分档计费公式计算预估费用与预冻结额度（统一按逻辑模型定价，不因上游渠道不同而变化）。
func CalculateBuiltinImageQuote(
	spec BuiltinImageModelSpec,
	width, height int,
	refImageCount int,
	outputCount int,
	layer bool,
	layerMaxCount int,
	rateMultiplier float64,
	pricingOverride map[string]any,
) (*MediaQuoteResponse, MediaTaskUsage) {
	if rateMultiplier <= 0 {
		rateMultiplier = 1.0
	}
	if refImageCount < 0 {
		refImageCount = 0
	}
	estOutputs := outputCount
	if layer {
		if layerMaxCount > 0 {
			estOutputs = layerMaxCount
		} else {
			estOutputs = SeedreamDefaultLayerCount
		}
	} else if estOutputs < 1 {
		estOutputs = 1
	}

	refPrice, tier1KPrice, tier2KPrice, tier3KPrice := resolveSeedreamTierPrices(spec, pricingOverride)
	tierName := classifyBuiltinImagePixelTier(spec, width*height)

	var tier1KCount, tier2KCount, tier3KCount int
	var unitOutPrice float64
	tierLabel := "1K/1.5K档"
	switch tierName {
	case "3K":
		tier3KCount = estOutputs
		unitOutPrice = tier3KPrice
		tierLabel = "3K档"
	case "2K":
		tier2KCount = estOutputs
		unitOutPrice = tier2KPrice
		tierLabel = "2K档"
	default:
		tier1KCount = estOutputs
		unitOutPrice = tier1KPrice
	}

	rawCost := (float64(refImageCount)*refPrice + float64(estOutputs)*unitOutPrice) * rateMultiplier
	estimated := QuantizeUsageBillingAmount(rawCost)

	var rule string
	if layer {
		rule = fmt.Sprintf("透明图层拆解按像素分档预扣 · %s（%.2f元/层）· 预估 %d 层 · 参考图 %d 张（完成后按实际层数与像素多退少补）",
			tierLabel, unitOutPrice*rateMultiplier, estOutputs, refImageCount)
	} else {
		rule = fmt.Sprintf("按像素分档计费 · %s（%.2f元/张）· 产出 %d 张", tierLabel, unitOutPrice*rateMultiplier, estOutputs)
		if refImageCount > 0 && refPrice > 0 {
			rule += fmt.Sprintf(" · 参考图 %d 张（%.2f元/张）", refImageCount, refPrice*rateMultiplier)
		}
		rule += "（预估费用，以实际结算为准）"
	}

	usage := MediaTaskUsage{
		BillingMode:  spec.BillingMode,
		OutputImages: estOutputs,
		RefImages:    refImageCount,
		Tier1KCount:  tier1KCount,
		Tier2KCount:  tier2KCount,
		Tier3KCount:  tier3KCount,
		Currency:     spec.Currency,
	}
	return &MediaQuoteResponse{
		Currency:      spec.Currency,
		EstimatedCost: estimated,
		HoldAmount:    estimated,
		PricingRule:   rule,
	}, usage
}

// CalculateBuiltinImageActualCost 任务完成后按实际返回每张成品图的真实 width×height 逐张判定 1K/2K/3K 档重新核算实付费用（自动多退少补）。
func CalculateBuiltinImageActualCost(
	spec BuiltinImageModelSpec,
	refImageCount int,
	outputs []MediaTaskOutput,
	fallbackWidth, fallbackHeight int,
	rateMultiplier float64,
	pricingOverride map[string]any,
) (float64, MediaTaskUsage) {
	if rateMultiplier <= 0 {
		rateMultiplier = 1.0
	}
	if refImageCount < 0 {
		refImageCount = 0
	}
	refPrice, tier1KPrice, tier2KPrice, tier3KPrice := resolveSeedreamTierPrices(spec, pricingOverride)

	var tier1KCount, tier2KCount, tier3KCount int
	for _, out := range outputs {
		w, h := out.Width, out.Height
		if w <= 0 || h <= 0 {
			w, h = fallbackWidth, fallbackHeight
		}
		switch classifyBuiltinImagePixelTier(spec, w*h) {
		case "3K":
			tier3KCount++
		case "2K":
			tier2KCount++
		default:
			tier1KCount++
		}
	}

	totalOut := tier1KCount + tier2KCount + tier3KCount
	rawCost := (float64(refImageCount)*refPrice + float64(tier1KCount)*tier1KPrice + float64(tier2KCount)*tier2KPrice + float64(tier3KCount)*tier3KPrice) * rateMultiplier
	actual := QuantizeUsageBillingAmount(rawCost)

	return actual, MediaTaskUsage{
		BillingMode:  spec.BillingMode,
		OutputImages: totalOut,
		RefImages:    refImageCount,
		Tier1KCount:  tier1KCount,
		Tier2KCount:  tier2KCount,
		Tier3KCount:  tier3KCount,
		Currency:     spec.Currency,
	}
}

// CalculateMidjourneyQuote 无 YingzoPricingService 时的兜底按次计费报价（区分首轮 1K 四宫格与二阶段 4K 放大）。
func CalculateMidjourneyQuote(
	spec BuiltinImageModelSpec,
	isUpscale bool,
	rateMultiplier float64,
	pricingOverride map[string]any,
) (*MediaQuoteResponse, MediaTaskUsage) {
	if rateMultiplier <= 0 {
		rateMultiplier = 1.0
	}
	_, tier1KPrice, tier4KPrice, _ := resolveSeedreamTierPrices(spec, pricingOverride)
	if len(pricingOverride) > 0 {
		if sub, ok := pricingOverride[spec.ID].(map[string]any); ok {
			if v, ok := toFloat64(sub["tier_4k_price"]); ok && v > 0 {
				tier4KPrice = v
			}
		} else if v, ok := toFloat64(pricingOverride["tier_4k_price"]); ok && v > 0 {
			tier4KPrice = v
		}
	}
	unitPrice := tier1KPrice
	tierLabel := "四宫格生图(1K)"
	tier1KCount := 1
	if isUpscale {
		unitPrice = tier4KPrice
		tierLabel = "选图放大(4K)"
		tier1KCount = 0
	}
	estimated := QuantizeUsageBillingAmount(unitPrice * rateMultiplier)
	rule := fmt.Sprintf("按次计费 · %s（¥%.2f/次）", tierLabel, estimated)
	resp := &MediaQuoteResponse{
		Currency:      spec.Currency,
		EstimatedCost: estimated,
		HoldAmount:    estimated,
		PricingRule:   rule,
	}
	usage := MediaTaskUsage{
		BillingMode:  ImageBillingModePerRequest,
		OutputImages: 1,
		Tier1KCount:  tier1KCount,
		Currency:     spec.Currency,
	}
	return resp, usage
}

// AggregateActiveImageCatalogModels 根据活跃可调度图片账号列表，动态计算对外脱敏的 ImageModels、允许分辨率档位并集及渠道能力交并集。
func AggregateActiveImageCatalogModels(accounts []MediaAccountRecord) []CatalogMediaModel {
	if len(accounts) == 0 {
		return []CatalogMediaModel{}
	}
	resUnionByModel := make(map[string]map[string]struct{})
	adaptersByModel := make(map[string]map[string]struct{})
	customOrder := make([]string, 0)

	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		adapterType := strings.ToLower(strings.TrimSpace(acc.AdapterType))
		for _, binding := range acc.SupportedModels {
			if !binding.Enabled {
				continue
			}
			logical := strings.ToLower(strings.TrimSpace(binding.LogicalModel))
			if logical == "" {
				continue
			}
			spec, isBuiltin := GetBuiltinImageModelSpec(logical)
			key := logical
			if isBuiltin {
				key = spec.ID
			}
			set, exists := resUnionByModel[key]
			if !exists {
				set = make(map[string]struct{})
				resUnionByModel[key] = set
				if !isBuiltin {
					customOrder = append(customOrder, logical)
				}
			}
			if adapterType != "" {
				aset, ok := adaptersByModel[key]
				if !ok {
					aset = make(map[string]struct{})
					adaptersByModel[key] = aset
				}
				aset[adapterType] = struct{}{}
			}
			if len(binding.AllowedResolutions) == 0 {
				if isBuiltin {
					for _, r := range spec.Resolutions {
						set[r] = struct{}{}
					}
				}
			} else {
				for _, r := range binding.AllowedResolutions {
					rn := normalizeSeedreamTierLabel(r)
					if rn != "" {
						set[rn] = struct{}{}
					}
				}
			}
		}
	}

	out := make([]CatalogMediaModel, 0, len(resUnionByModel))
	for _, spec := range builtinImageModelSpecs {
		resSet, ok := resUnionByModel[spec.ID]
		if !ok {
			continue
		}
		allowed := make([]string, 0, len(resSet))
		for r := range resSet {
			allowed = append(allowed, r)
		}
		modelItem := spec.BuildCatalogMediaModel(allowed)
		// 若 seedream-5.5 活跃可调度账号中仅有特价渠道（maitoken_seedream_eco），自动收敛画幅为 8 比例且隐藏图层拆解开关；
		// 一旦存在官方 maitoken 或其他渠道账号，则按并集开放完整 14 比例与图层拆解能力。
		if spec.ID == ImageModelSeedream55 {
			aset := adaptersByModel[spec.ID]
			if _, hasEco := aset[ImageAdapterMaiTokenSeedreamEco]; hasEco && len(aset) == 1 {
				modelItem.ImageRatios = copyVideoStrings(seedreamEcoImageRatios)
				modelItem.Rules = nil
			}
		}
		out = append(out, modelItem)
	}

	sort.Strings(customOrder)
	for _, logical := range customOrder {
		resSet := resUnionByModel[logical]
		allowed := make([]string, 0, len(resSet))
		for r := range resSet {
			allowed = append(allowed, r)
		}
		sort.Strings(allowed)
		if isAccountImageGenerationModel(logical) {
			out = append(out, buildAccountImageCatalogModelWithTiers(logical, allowed))
			continue
		}
		if len(allowed) == 0 {
			allowed = []string{"1K"}
		}
		out = append(out, CatalogMediaModel{
			ID:            logical,
			Label:         lookupFriendlyModelLabel(logical),
			Modality:      MediaModalityImage,
			SupportsPrice: true,
			ImageSizes:    allowed,
			ImageRatios:   copyVideoStrings(standardImageRatios),
			Mode:          []any{"text", "singleImage", "multiReference"},
		})
	}
	return out
}
