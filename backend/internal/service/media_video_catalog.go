package service

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	VideoBillingModeToken      = "token"
	VideoBillingModePerSecond  = "per_second"
	VideoBillingModePerRequest = "per_request"

	VideoModelSeedance20         = "doubao-seedance-2-0-260128"
	VideoModelSeedance20Fast     = "doubao-seedance-2-0-fast-260128"
	VideoModelSeedance20Mini     = "doubao-seedance-2-0-mini-260615"
	VideoModelSeedance25         = "doubao-seedance-2-5-260628"
	VideoModelSeedance25Flash    = "doubao-seedance-2-5-flash-261115"
	VideoModelSeedance26         = "seedance-2.6"
	VideoModelSeedance26Flash    = "seedance-2.6-flash"
	VideoModelSeedance26Eco      = "seedance-2.6-eco"
	VideoModelSeedance26FlashEco = "seedance-2.6-flash-eco"
	VideoModelHappyWan           = "happywan"
	VideoModelHappyWanPrime      = "happywan-prime"
	VideoModelHappyWanEco        = "happywan-eco"
	VideoModelHappyWanPrimeEco   = "happywan-prime-eco"
	VideoModelMagi2              = "magi-2"
	VideoModelMagi25Eco          = "magi-2.5-eco"
	VideoModelKling45Preview     = "kling-4.5-preview"
	VideoModelKling45PreviewEco  = "kling-4.5-preview-eco"
	VideoModelMuseVideo20        = "muse-video-2.0"
)

// VideoAdapterCatalogItem 描述 Admin 端可选视频上游适配器元数据。
type VideoAdapterCatalogItem struct {
	Type                    string              `json:"type"`
	Name                    string              `json:"name"`
	Description             string              `json:"description"`
	DefaultBaseURL          string              `json:"default_base_url"`
	DefaultModels           []string            `json:"default_models"`
	RecommendedModels       []string            `json:"recommended_models"`
	DefaultUpstreamModels   map[string]string   `json:"default_upstream_models,omitempty"`
	DefaultModelResolutions map[string][]string `json:"default_model_resolutions,omitempty"`
}

// VideoAdminModelCatalogItem 描述 Admin 端展示的内置视频逻辑模型规格摘要。
type VideoAdminModelCatalogItem struct {
	ID                  string   `json:"id"`
	Label               string   `json:"label"`
	Family              string   `json:"family"`
	BillingMode         string   `json:"billing_mode"`
	Currency            string   `json:"currency"`
	MinDuration         int      `json:"min_duration"`
	MaxDuration         int      `json:"max_duration"`
	Resolutions         []string `json:"resolutions"`
	Ratios              []string `json:"ratios"`
	SupportsRetake      bool     `json:"supports_retake"`
	SupportsAudio       bool     `json:"supports_audio"`
	SupportsDraftMode   bool     `json:"supports_draft_mode,omitempty"`
	FrameModeOmitsRatio bool     `json:"frame_mode_omits_ratio,omitempty"`
	PricingSummary      string   `json:"pricing_summary"`
	SupportedAdapters   []string `json:"supported_adapters"`
}

// MediaAccountCatalogResponse 对应 GET /api/v1/admin/media-accounts/catalog?modality=video|image|audio 响应 data。
// 顶层 adapters / models 随 modality 切换，同时始终附带 video_*、image_* 与 audio_* 全量列表便于前端弹窗瞬切模态。
type MediaAccountCatalogResponse struct {
	Adapters      any                          `json:"adapters"`
	Models        any                          `json:"models"`
	VideoAdapters []VideoAdapterCatalogItem    `json:"video_adapters"`
	VideoModels   []VideoAdminModelCatalogItem `json:"video_models"`
	ImageAdapters []ImageAdapterCatalogItem    `json:"image_adapters"`
	ImageModels   []ImageAdminModelCatalogItem `json:"image_models"`
	AudioAdapters []AudioAdapterCatalogItem    `json:"audio_adapters"`
	AudioModels   []AudioAdminModelCatalogItem `json:"audio_models"`
}

// VideoTokenTierPrice 记录某个分辨率下不含/含参考视频的百万 Token 基准价（CNY/M）。
type VideoTokenTierPrice struct {
	WithoutVideoRef float64
	WithVideoRef    float64
}

// BuiltinVideoModelSpec 描述一个内置标准视频逻辑模型的完整能力、约束与基准定价。
type BuiltinVideoModelSpec struct {
	ID                         string
	Label                      string
	Family                     string // "seedance" | "happywan"
	Description                string
	BillingMode                string // "token" | "per_second"
	Currency                   string // "CNY"
	MinDuration                int
	MaxDuration                int
	DefaultDuration            int
	DefaultResolution          string
	Resolutions                []string
	Ratios                     []string
	SupportsRetake             bool
	SupportsAudio              bool
	SupportsReferenceOrder     bool
	SupportsDraftMode          bool
	SupportsPerRequestBilling  bool
	FrameModeOmitsRatio        bool
	MaxRefImages               int
	MaxRefVideos               int
	MaxRefAudios               int
	MaxTotalRefs               int
	TokenPricePerMillion       map[string]VideoTokenTierPrice
	PricePerSecond             map[string]float64
	PricePerSecondWithVideoRef map[string]float64
	OutputDurationOnlyBilling  bool
	PricingSummary             string
	SupportedAdapters          []string
}

var (
	standardVideoRatios   = []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "adaptive"}
	noAdaptiveVideoRatios = []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"}
	klingVideoRatios      = []string{"16:9", "4:3", "1:1", "3:4", "9:16", "21:9"}
	museVideoRatios       = []string{"16:9", "9:16", "1:1", "4:3", "3:4", "adaptive"}

	builtinVideoAdapters = []VideoAdapterCatalogItem{
		{
			Type:           VideoAdapterSeedanceOfficial,
			Name:           "Seedance 官方协议",
			Description:    "火山方舟 / NewToken 任务协议（/api/v3/contents/generations/tasks），统一公网 URL 传输，不使用 asset://",
			DefaultBaseURL: "https://api.newtoken.club",
			DefaultModels: []string{
				VideoModelSeedance20,
				VideoModelSeedance20Fast,
				VideoModelSeedance20Mini,
				VideoModelSeedance25,
				VideoModelSeedance25Flash,
			},
			RecommendedModels: []string{
				VideoModelSeedance20,
				VideoModelSeedance20Fast,
				VideoModelSeedance20Mini,
				VideoModelSeedance25,
				VideoModelSeedance25Flash,
				VideoModelMagi2,
			},
		},
		{
			Type:           VideoAdapterMaiTokenSDJ,
			Name:           "MaiToken SDJ",
			Description:    "MaiToken sdj分组协议（/v1/videos），自动映射 Seedance 2.0 / 2.5 / 2.6 全系 7 款模型并支持按实际成片秒数结算",
			DefaultBaseURL: "https://api.mai-token.com",
			DefaultModels: []string{
				VideoModelSeedance20,
				VideoModelSeedance20Fast,
				VideoModelSeedance20Mini,
				VideoModelSeedance25,
				VideoModelSeedance25Flash,
				VideoModelSeedance26,
				VideoModelSeedance26Flash,
			},
			RecommendedModels: []string{
				VideoModelSeedance20,
				VideoModelSeedance20Fast,
				VideoModelSeedance20Mini,
				VideoModelSeedance25,
				VideoModelSeedance25Flash,
				VideoModelSeedance26,
				VideoModelSeedance26Flash,
			},
			DefaultUpstreamModels: map[string]string{
				VideoModelSeedance20:      SDJUpstreamModel20,
				VideoModelSeedance20Fast:  SDJUpstreamModel20Fast,
				VideoModelSeedance20Mini:  SDJUpstreamModel20Mini,
				VideoModelSeedance25:      SDJUpstreamModel25,
				VideoModelSeedance25Flash: SDJUpstreamModel25Flash,
				VideoModelSeedance26:      SDJUpstreamModel26,
				VideoModelSeedance26Flash: SDJUpstreamModel26Flash,
			},
			DefaultModelResolutions: map[string][]string{
				VideoModelSeedance20:      {"480p", "720p", "1080p", "4k"},
				VideoModelSeedance20Fast:  {"480p", "720p"},
				VideoModelSeedance20Mini:  {"480p", "720p"},
				VideoModelSeedance25:      {"480p", "720p", "1080p", "4k"},
				VideoModelSeedance25Flash: {"480p", "720p"},
				VideoModelSeedance26:      {"720p", "1080p", "4k"},
				VideoModelSeedance26Flash: {"480p", "720p", "1080p"},
			},
		},
		{
			Type:           VideoAdapterMaiTokenKling,
			Name:           "MaiToken Kling",
			Description:    "MaiToken kling4.5官方分组协议（/v1/videos），原生支持 Kling 4.5 Preview 1080p 直出、4-45 秒长时长、首尾帧、多图参考（1-9 张）及 480p 样片→1080p 一键转正",
			DefaultBaseURL: "https://api.mai-token.com",
			DefaultModels: []string{
				VideoModelKling45Preview,
			},
			RecommendedModels: []string{
				VideoModelKling45Preview,
			},
			DefaultUpstreamModels: map[string]string{
				VideoModelKling45Preview: VideoModelKling45Preview,
			},
			DefaultModelResolutions: map[string][]string{
				VideoModelKling45Preview: {"480p", "1080p"},
			},
		},
		{
			Type:           VideoAdapterNSKeven,
			Name:           "NSKeven",
			Description:    "NSKeven 视频协议（/v1/video/generations & /v1/videos/{id}/content），支持 Kling 4.5 Preview 特价（480p/1080p 双上游自动路由）、HappyWan 特价（默认上游 happywan-nn）与 Magi-2.5 特价（默认上游 magi-2.5），均支持自定义上游模型名",
			DefaultBaseURL: "https://newapi.nskeven.uk",
			DefaultModels: []string{
				VideoModelKling45PreviewEco,
				VideoModelHappyWanEco,
				VideoModelMagi25Eco,
			},
			RecommendedModels: []string{
				VideoModelKling45PreviewEco,
				VideoModelHappyWanEco,
				VideoModelMagi25Eco,
			},
			DefaultUpstreamModels: map[string]string{
				VideoModelKling45PreviewEco: VideoModelKling45Preview,
				VideoModelHappyWanEco:       nskevenUpstreamModelHappyWanEco,
				VideoModelMagi25Eco:         nskevenUpstreamModelMagi25Eco,
			},
			DefaultModelResolutions: map[string][]string{
				VideoModelKling45PreviewEco: {"480p", "1080p"},
				VideoModelHappyWanEco:       {"480p", "720p", "1080p"},
				VideoModelMagi25Eco:         {"1080p"},
			},
		},
		{
			Type:           VideoAdapterVipPrompt,
			Name:           "VipPrompt",
			Description:    "狼帧统一视频协议（/v1/videos & /v1/videos/tasks/{id}），支持 Kling 4.5 Preview 特价、HappyWan 特价、HappyWan Prime 特价、Seedance 2.6 特价与 Seedance 2.6 Flash 特价，均可在高级设置中自由修改上游模型 ID",
			DefaultBaseURL: defaultVipPromptBaseURL,
			DefaultModels: []string{
				VideoModelKling45PreviewEco,
				VideoModelHappyWanEco,
				VideoModelHappyWanPrimeEco,
				VideoModelSeedance26Eco,
				VideoModelSeedance26FlashEco,
			},
			RecommendedModels: []string{
				VideoModelKling45PreviewEco,
				VideoModelHappyWanEco,
				VideoModelHappyWanPrimeEco,
				VideoModelSeedance26Eco,
				VideoModelSeedance26FlashEco,
			},
			DefaultUpstreamModels: map[string]string{
				VideoModelKling45PreviewEco:  vippromptUpstreamModelKling45Eco,
				VideoModelHappyWanEco:        vippromptUpstreamModelHappyWanEco,
				VideoModelHappyWanPrimeEco:   vippromptUpstreamModelHappyWanPrimeEco,
				VideoModelSeedance26Eco:      vippromptUpstreamModelSeedance26Eco,
				VideoModelSeedance26FlashEco: vippromptUpstreamModelSeedance26FlashEco,
			},
			DefaultModelResolutions: map[string][]string{
				VideoModelKling45PreviewEco:  {"480p", "1080p"},
				VideoModelHappyWanEco:        {"480p", "720p", "1080p"},
				VideoModelHappyWanPrimeEco:   {"480p", "720p", "1080p"},
				VideoModelSeedance26Eco:      {"720p", "1080p", "4k"},
				VideoModelSeedance26FlashEco: {"480p", "720p", "1080p"},
			},
		},
		{
			Type:           VideoAdapterMaiToken,
			Name:           "MaiToken",
			Description:    "MaiToken 全能视频协议（/v1/videos），原生支持 HappyWan、HappyWan Prime 与 Muse Video 2.0 按秒计费",
			DefaultBaseURL: "https://api.mai-token.com",
			DefaultModels: []string{
				VideoModelHappyWan,
				VideoModelHappyWanPrime,
				VideoModelMuseVideo20,
			},
			RecommendedModels: []string{
				VideoModelHappyWan,
				VideoModelHappyWanPrime,
				VideoModelMuseVideo20,
				VideoModelMagi2,
			},
		},
		{
			Type:           VideoAdapterOairegbox,
			Name:           "Oairegbox",
			Description:    "Oairegbox 视频协议（/v1/videos），支持 Muse Video 2.0（720p 4-30 秒原生直出、首尾帧及多模态参考，不支持 21:9）",
			DefaultBaseURL: "https://api.oairegbox.cc",
			DefaultModels: []string{
				VideoModelMuseVideo20,
			},
			RecommendedModels: []string{
				VideoModelMuseVideo20,
			},
			DefaultUpstreamModels: map[string]string{
				VideoModelMuseVideo20: VideoModelMuseVideo20,
			},
			DefaultModelResolutions: map[string][]string{
				VideoModelMuseVideo20: {"720p"},
			},
		},
		{
			Type:           VideoAdapterXingAPI,
			Name:           "XingAPI",
			Description:    "XingAPI 统一视频聚合协议（/v1/videos/generations），支持 HappyWan 及多渠道视频模型",
			DefaultBaseURL: "https://xingapi.top/v1",
			DefaultModels: []string{
				VideoModelHappyWan,
			},
			RecommendedModels: []string{
				VideoModelHappyWan,
				VideoModelHappyWanPrime,
				VideoModelMagi2,
				VideoModelSeedance20,
				VideoModelSeedance20Fast,
				VideoModelSeedance20Mini,
				VideoModelSeedance25,
				VideoModelSeedance25Flash,
			},
		},
	}

	builtinVideoModelSpecs = []BuiltinVideoModelSpec{
		{
			ID:                     VideoModelSeedance20,
			Label:                  "Seedance 2.0",
			Family:                 "seedance",
			Description:            "旗舰级多模态参考视频生成，支持 480p/720p/1080p/4K 与 4-15 秒输出",
			BillingMode:            VideoBillingModeToken,
			Currency:               "CNY",
			MinDuration:            4,
			MaxDuration:            15,
			DefaultDuration:        5,
			DefaultResolution:      "720p",
			Resolutions:            []string{"480p", "720p", "1080p", "4k"},
			Ratios:                 standardVideoRatios,
			SupportsRetake:         false,
			SupportsAudio:          true,
			SupportsReferenceOrder: true,
			MaxRefImages:           9,
			MaxRefVideos:           3,
			MaxRefAudios:           3,
			TokenPricePerMillion: map[string]VideoTokenTierPrice{
				"480p":  {WithoutVideoRef: 46, WithVideoRef: 28},
				"720p":  {WithoutVideoRef: 46, WithVideoRef: 28},
				"1080p": {WithoutVideoRef: 51, WithVideoRef: 31},
				"4k":    {WithoutVideoRef: 26, WithVideoRef: 16},
			},
			PricingSummary:    "480p/720p: 46/28元/M · 1080p: 51/31元/M · 4K: 26/16元/M",
			SupportedAdapters: []string{VideoAdapterSeedanceOfficial, VideoAdapterMaiTokenSDJ, VideoAdapterXingAPI},
		},
		{
			ID:                     VideoModelSeedance20Fast,
			Label:                  "Seedance 2.0 Fast",
			Family:                 "seedance",
			Description:            "高速版 Seedance 2.0，支持 480p/720p 与 4-15 秒输出",
			BillingMode:            VideoBillingModeToken,
			Currency:               "CNY",
			MinDuration:            4,
			MaxDuration:            15,
			DefaultDuration:        5,
			DefaultResolution:      "720p",
			Resolutions:            []string{"480p", "720p"},
			Ratios:                 standardVideoRatios,
			SupportsRetake:         false,
			SupportsAudio:          true,
			SupportsReferenceOrder: true,
			MaxRefImages:           9,
			MaxRefVideos:           3,
			MaxRefAudios:           3,
			TokenPricePerMillion: map[string]VideoTokenTierPrice{
				"480p": {WithoutVideoRef: 37, WithVideoRef: 22},
				"720p": {WithoutVideoRef: 37, WithVideoRef: 22},
			},
			PricingSummary:    "480p/720p: 37/22元/M",
			SupportedAdapters: []string{VideoAdapterSeedanceOfficial, VideoAdapterMaiTokenSDJ, VideoAdapterXingAPI},
		},
		{
			ID:                     VideoModelSeedance20Mini,
			Label:                  "Seedance 2.0 Mini",
			Family:                 "seedance",
			Description:            "轻量高性价比 Seedance 2.0，支持 480p/720p 与 4-15 秒输出",
			BillingMode:            VideoBillingModeToken,
			Currency:               "CNY",
			MinDuration:            4,
			MaxDuration:            15,
			DefaultDuration:        5,
			DefaultResolution:      "720p",
			Resolutions:            []string{"480p", "720p"},
			Ratios:                 standardVideoRatios,
			SupportsRetake:         false,
			SupportsAudio:          true,
			SupportsReferenceOrder: true,
			MaxRefImages:           9,
			MaxRefVideos:           3,
			MaxRefAudios:           3,
			TokenPricePerMillion: map[string]VideoTokenTierPrice{
				"480p": {WithoutVideoRef: 23, WithVideoRef: 14},
				"720p": {WithoutVideoRef: 23, WithVideoRef: 14},
			},
			PricingSummary:    "480p/720p: 23/14元/M",
			SupportedAdapters: []string{VideoAdapterSeedanceOfficial, VideoAdapterMaiTokenSDJ, VideoAdapterXingAPI},
		},
		{
			ID:                     VideoModelSeedance25,
			Label:                  "Seedance 2.5",
			Family:                 "seedance",
			Description:            "新一代旗舰视频模型，支持 4-30 秒、480p/720p/1080p/4K 及编辑/延长模式",
			BillingMode:            VideoBillingModeToken,
			Currency:               "CNY",
			MinDuration:            4,
			MaxDuration:            30,
			DefaultDuration:        5,
			DefaultResolution:      "720p",
			Resolutions:            []string{"480p", "720p", "1080p", "4k"},
			Ratios:                 standardVideoRatios,
			SupportsRetake:         true,
			SupportsAudio:          true,
			SupportsReferenceOrder: true,
			MaxRefImages:           9,
			MaxRefVideos:           3,
			MaxRefAudios:           3,
			TokenPricePerMillion: map[string]VideoTokenTierPrice{
				"480p":  {WithoutVideoRef: 70, WithVideoRef: 42},
				"720p":  {WithoutVideoRef: 70, WithVideoRef: 42},
				"1080p": {WithoutVideoRef: 77, WithVideoRef: 46},
				"4k":    {WithoutVideoRef: 31, WithVideoRef: 19},
			},
			PricingSummary:    "480p/720p: 70/42元/M · 1080p: 77/46元/M · 4K: 31/19元/M",
			SupportedAdapters: []string{VideoAdapterSeedanceOfficial, VideoAdapterMaiTokenSDJ, VideoAdapterXingAPI},
		},
		{
			ID:                     VideoModelSeedance25Flash,
			Label:                  "Seedance 2.5 Flash",
			Family:                 "seedance",
			Description:            "疾速版 Seedance 2.5，支持 4-30 秒、480p/720p/1080p 及编辑/延长模式",
			BillingMode:            VideoBillingModeToken,
			Currency:               "CNY",
			MinDuration:            4,
			MaxDuration:            30,
			DefaultDuration:        5,
			DefaultResolution:      "720p",
			Resolutions:            []string{"480p", "720p", "1080p"},
			Ratios:                 standardVideoRatios,
			SupportsRetake:         true,
			SupportsAudio:          true,
			SupportsReferenceOrder: true,
			MaxRefImages:           9,
			MaxRefVideos:           3,
			MaxRefAudios:           3,
			TokenPricePerMillion: map[string]VideoTokenTierPrice{
				"480p":  {WithoutVideoRef: 46, WithVideoRef: 28},
				"720p":  {WithoutVideoRef: 46, WithVideoRef: 28},
				"1080p": {WithoutVideoRef: 51, WithVideoRef: 31},
			},
			PricingSummary:    "480p/720p: 46/28元/M · 1080p: 51/31元/M",
			SupportedAdapters: []string{VideoAdapterSeedanceOfficial, VideoAdapterMaiTokenSDJ, VideoAdapterXingAPI},
		},
		{
			ID:                        VideoModelSeedance26,
			Label:                     "Seedance 2.6",
			Family:                    "seedance",
			Description:               "高清旗舰多模态视频生成模型，支持 720p/1080p/4K、4-30 秒直出、最多 30 图/10 视频/10 音频参考及视频编辑与延长",
			BillingMode:               VideoBillingModePerSecond,
			Currency:                  "CNY",
			MinDuration:               4,
			MaxDuration:               30,
			DefaultDuration:           5,
			DefaultResolution:         "720p",
			Resolutions:               []string{"720p", "1080p", "4k"},
			Ratios:                    noAdaptiveVideoRatios,
			SupportsRetake:            true,
			SupportsAudio:             true,
			SupportsReferenceOrder:    true,
			MaxRefImages:              30,
			MaxRefVideos:              10,
			MaxRefAudios:              10,
			MaxTotalRefs:              50,
			OutputDurationOnlyBilling: true,
			PricePerSecond: map[string]float64{
				"720p":  0.338,
				"1080p": 1.235,
				"4k":    1.95,
			},
			PricePerSecondWithVideoRef: map[string]float64{
				"720p":  0.494,
				"1080p": 2.47,
				"4k":    3.90,
			},
			PricingSummary:    "720p: ¥0.338/0.494/秒 · 1080p: ¥1.235/2.47/秒 · 4K: ¥1.95/3.90/秒",
			SupportedAdapters: []string{VideoAdapterMaiTokenSDJ},
		},
		{
			ID:                        VideoModelSeedance26Flash,
			Label:                     "Seedance 2.6 Flash",
			Family:                    "seedance",
			Description:               "极速高性价比多模态视频生成模型，支持 480p/720p/1080p、4-30 秒直出、最多 10 图/5 视频/5 音频参考及视频编辑与延长",
			BillingMode:               VideoBillingModePerSecond,
			Currency:                  "CNY",
			MinDuration:               4,
			MaxDuration:               30,
			DefaultDuration:           5,
			DefaultResolution:         "720p",
			Resolutions:               []string{"480p", "720p", "1080p"},
			Ratios:                    noAdaptiveVideoRatios,
			SupportsRetake:            true,
			SupportsAudio:             true,
			SupportsReferenceOrder:    true,
			MaxRefImages:              10,
			MaxRefVideos:              5,
			MaxRefAudios:              5,
			MaxTotalRefs:              20,
			OutputDurationOnlyBilling: true,
			PricePerSecond: map[string]float64{
				"480p":  0.052,
				"720p":  0.078,
				"1080p": 0.351,
			},
			PricePerSecondWithVideoRef: map[string]float64{
				"480p":  0.104,
				"720p":  0.156,
				"1080p": 0.689,
			},
			PricingSummary:    "480p: ¥0.052/0.104/秒 · 720p: ¥0.078/0.156/秒 · 1080p: ¥0.351/0.689/秒",
			SupportedAdapters: []string{VideoAdapterMaiTokenSDJ},
		},
		{
			ID:                        VideoModelSeedance26Eco,
			Label:                     "Seedance 2.6 特价",
			Family:                    "seedance",
			Description:               "Seedance 2.6 特价高清旗舰多模态视频模型（VipPrompt 渠道），能力对齐官方 Seedance 2.6：支持 720p/1080p/4K、4-30 秒直出、最多 30 图/10 视频/10 音频参考（总上限 50）及视频编辑与延长（可自定义上游模型 ID）",
			BillingMode:               VideoBillingModePerSecond,
			Currency:                  "CNY",
			MinDuration:               4,
			MaxDuration:               30,
			DefaultDuration:           5,
			DefaultResolution:         "720p",
			Resolutions:               []string{"720p", "1080p", "4k"},
			Ratios:                    noAdaptiveVideoRatios,
			SupportsRetake:            true,
			SupportsAudio:             true,
			SupportsReferenceOrder:    true,
			SupportsDraftMode:         false,
			SupportsPerRequestBilling: true,
			MaxRefImages:              30,
			MaxRefVideos:              10,
			MaxRefAudios:              10,
			MaxTotalRefs:              50,
			OutputDurationOnlyBilling: true,
			PricePerSecond: map[string]float64{
				"720p":  0.20,
				"1080p": 0.70,
				"4k":    1.20,
			},
			PricePerSecondWithVideoRef: map[string]float64{
				"720p":  0.30,
				"1080p": 1.40,
				"4k":    2.40,
			},
			PricingSummary:    "720p: ¥0.20/0.30/秒 · 1080p: ¥0.70/1.40/秒 · 4K: ¥1.20/2.40/秒（支持按次计费）",
			SupportedAdapters: []string{VideoAdapterVipPrompt},
		},
		{
			ID:                        VideoModelSeedance26FlashEco,
			Label:                     "Seedance 2.6 Flash 特价",
			Family:                    "seedance",
			Description:               "Seedance 2.6 Flash 特价极速高性价比多模态视频模型（VipPrompt 渠道），能力对齐官方 Seedance 2.6 Flash：支持 480p/720p/1080p、4-30 秒直出、最多 10 图/5 视频/5 音频参考（总上限 20）及视频编辑与延长（可自定义上游模型 ID）",
			BillingMode:               VideoBillingModePerSecond,
			Currency:                  "CNY",
			MinDuration:               4,
			MaxDuration:               30,
			DefaultDuration:           5,
			DefaultResolution:         "720p",
			Resolutions:               []string{"480p", "720p", "1080p"},
			Ratios:                    noAdaptiveVideoRatios,
			SupportsRetake:            true,
			SupportsAudio:             true,
			SupportsReferenceOrder:    true,
			SupportsDraftMode:         false,
			SupportsPerRequestBilling: true,
			MaxRefImages:              10,
			MaxRefVideos:              5,
			MaxRefAudios:              5,
			MaxTotalRefs:              20,
			OutputDurationOnlyBilling: true,
			PricePerSecond: map[string]float64{
				"480p":  0.04,
				"720p":  0.06,
				"1080p": 0.25,
			},
			PricePerSecondWithVideoRef: map[string]float64{
				"480p":  0.08,
				"720p":  0.12,
				"1080p": 0.50,
			},
			PricingSummary:    "480p: ¥0.04/0.08/秒 · 720p: ¥0.06/0.12/秒 · 1080p: ¥0.25/0.50/秒（支持按次计费）",
			SupportedAdapters: []string{VideoAdapterVipPrompt},
		},
		{
			ID:                     VideoModelHappyWan,
			Label:                  "HappyWan",
			Family:                 "happywan",
			Description:            "全能长时长视频生成，支持 4-45 秒、最多 50 图/10 视频/10 音频参考及编辑/延长",
			BillingMode:            VideoBillingModePerSecond,
			Currency:               "CNY",
			MinDuration:            4,
			MaxDuration:            45,
			DefaultDuration:        5,
			DefaultResolution:      "720p",
			Resolutions:            []string{"480p", "720p", "1080p"},
			Ratios:                 standardVideoRatios,
			SupportsRetake:         true,
			SupportsAudio:          true,
			SupportsReferenceOrder: true,
			MaxRefImages:           50,
			MaxRefVideos:           10,
			MaxRefAudios:           10,
			PricePerSecond: map[string]float64{
				"480p":  0.30,
				"720p":  0.60,
				"1080p": 1.00,
			},
			PricingSummary:    "480p: 0.30元/秒 · 720p: 0.60元/秒 · 1080p: 1.00元/秒",
			SupportedAdapters: []string{VideoAdapterMaiToken, VideoAdapterXingAPI},
		},
		{
			ID:                     VideoModelHappyWanPrime,
			Label:                  "HappyWan Prime",
			Family:                 "happywan",
			Description:            "优速全能长时长视频生成，支持 4-45 秒、多模态参考及编辑/延长，按秒精准计费",
			BillingMode:            VideoBillingModePerSecond,
			Currency:               "CNY",
			MinDuration:            4,
			MaxDuration:            45,
			DefaultDuration:        5,
			DefaultResolution:      "720p",
			Resolutions:            []string{"480p", "720p", "1080p"},
			Ratios:                 standardVideoRatios,
			SupportsRetake:         true,
			SupportsAudio:          true,
			SupportsReferenceOrder: true,
			MaxRefImages:           50,
			MaxRefVideos:           10,
			MaxRefAudios:           10,
			PricePerSecond: map[string]float64{
				"480p":  0.20,
				"720p":  0.40,
				"1080p": 0.70,
			},
			PricingSummary:    "480p: 0.20元/秒 · 720p: 0.40元/秒 · 1080p: 0.70元/秒",
			SupportedAdapters: []string{VideoAdapterMaiToken, VideoAdapterXingAPI},
		},
		{
			ID:                        VideoModelHappyWanEco,
			Label:                     "HappyWan 特价",
			Family:                    "happywan",
			Description:               "HappyWan 特价全能长时长视频生成，能力对齐官方 HappyWan：支持 480p/720p/1080p、4-45 秒、最多 50 图/10 视频/10 音频参考及编辑/延长（支持 NSKeven / VipPrompt 渠道，可自定义上游模型 ID）",
			BillingMode:               VideoBillingModePerSecond,
			Currency:                  "CNY",
			MinDuration:               4,
			MaxDuration:               45,
			DefaultDuration:           5,
			DefaultResolution:         "720p",
			Resolutions:               []string{"480p", "720p", "1080p"},
			Ratios:                    standardVideoRatios,
			SupportsRetake:            true,
			SupportsAudio:             true,
			SupportsReferenceOrder:    true,
			SupportsDraftMode:         false,
			SupportsPerRequestBilling: true,
			MaxRefImages:              50,
			MaxRefVideos:              10,
			MaxRefAudios:              10,
			PricePerSecond: map[string]float64{
				"480p":  0.15,
				"720p":  0.30,
				"1080p": 0.50,
			},
			PricingSummary:    "480p: 0.15元/秒 · 720p: 0.30元/秒 · 1080p: 0.50元/秒（支持按次计费）",
			SupportedAdapters: []string{VideoAdapterNSKeven, VideoAdapterVipPrompt},
		},
		{
			ID:                        VideoModelHappyWanPrimeEco,
			Label:                     "HappyWan Prime 特价",
			Family:                    "happywan",
			Description:               "HappyWan Prime 特价优速全能长时长视频生成，能力对齐官方 HappyWan Prime：支持 480p/720p/1080p、4-45 秒、最多 50 图/10 视频/10 音频参考及编辑/延长（VipPrompt 渠道，可自定义上游模型 ID）",
			BillingMode:               VideoBillingModePerSecond,
			Currency:                  "CNY",
			MinDuration:               4,
			MaxDuration:               45,
			DefaultDuration:           5,
			DefaultResolution:         "720p",
			Resolutions:               []string{"480p", "720p", "1080p"},
			Ratios:                    standardVideoRatios,
			SupportsRetake:            true,
			SupportsAudio:             true,
			SupportsReferenceOrder:    true,
			SupportsDraftMode:         false,
			SupportsPerRequestBilling: true,
			MaxRefImages:              50,
			MaxRefVideos:              10,
			MaxRefAudios:              10,
			PricePerSecond: map[string]float64{
				"480p":  0.12,
				"720p":  0.24,
				"1080p": 0.42,
			},
			PricingSummary:    "480p: 0.12元/秒 · 720p: 0.24元/秒 · 1080p: 0.42元/秒（支持按次计费）",
			SupportedAdapters: []string{VideoAdapterVipPrompt},
		},
		{
			ID:                     VideoModelMagi2,
			Label:                  "Magi-2",
			Family:                 "magi",
			Description:            "新一代原生 1080p/25fps 电影级多模态视频生成，支持 4-30 秒、音画同步与多模态参考",
			BillingMode:            VideoBillingModePerSecond,
			Currency:               "CNY",
			MinDuration:            4,
			MaxDuration:            30,
			DefaultDuration:        5,
			DefaultResolution:      "1080p",
			Resolutions:            []string{"1080p"},
			Ratios:                 standardVideoRatios,
			SupportsRetake:         false,
			SupportsAudio:          true,
			SupportsReferenceOrder: true,
			MaxRefImages:           10,
			MaxRefVideos:           5,
			MaxRefAudios:           5,
			PricePerSecond: map[string]float64{
				"1080p": 0.80,
			},
			PricingSummary:    "1080p 原生 25fps: 0.80元/秒",
			SupportedAdapters: []string{VideoAdapterXingAPI, VideoAdapterMaiToken, VideoAdapterSeedanceOfficial},
		},
		{
			ID:                        VideoModelMagi25Eco,
			Label:                     "Magi-2.5 特价",
			Family:                    "magi",
			Description:               "Magi-2.5 特价原生 1080p 电影级多模态视频模型（NSKeven 渠道），支持 4-30 秒、原声人脸同步、最多 50 图/10 视频/10 音频参考及视频编辑/延长（默认上游 magi-2.5，可自定义）",
			BillingMode:               VideoBillingModePerSecond,
			Currency:                  "CNY",
			MinDuration:               4,
			MaxDuration:               30,
			DefaultDuration:           5,
			DefaultResolution:         "1080p",
			Resolutions:               []string{"1080p"},
			Ratios:                    standardVideoRatios,
			SupportsRetake:            true,
			SupportsAudio:             true,
			SupportsReferenceOrder:    true,
			SupportsDraftMode:         false,
			SupportsPerRequestBilling: true,
			MaxRefImages:              50,
			MaxRefVideos:              10,
			MaxRefAudios:              10,
			MaxTotalRefs:              70,
			PricePerSecond: map[string]float64{
				"1080p": 0.60,
			},
			PricingSummary:    "1080p: 0.60元/秒（支持按次计费）",
			SupportedAdapters: []string{VideoAdapterNSKeven},
		},
		{
			ID:                     VideoModelKling45Preview,
			Label:                  "Kling 4.5 Preview",
			Family:                 "kling",
			Description:            "可灵 4.5 Preview 官方异步视频模型，原生 1080p 高清画质、4-45 秒长视频直出，支持文生、首帧/首尾帧过渡、多图参考（1-9 张）及 480p 样片预演→1080p 一键转正",
			BillingMode:            VideoBillingModePerSecond,
			Currency:               "CNY",
			MinDuration:            4,
			MaxDuration:            45,
			DefaultDuration:        5,
			DefaultResolution:      "1080p",
			Resolutions:            []string{"480p", "1080p"},
			Ratios:                 klingVideoRatios,
			SupportsRetake:         false,
			SupportsAudio:          true,
			SupportsReferenceOrder: true,
			SupportsDraftMode:      true,
			MaxRefImages:           9,
			MaxRefVideos:           0,
			MaxRefAudios:           0,
			PricePerSecond: map[string]float64{
				"480p":  0.40,
				"1080p": 1.20,
			},
			PricingSummary:    "480p 样片: 0.40元/秒 · 1080p 正片: 1.20元/秒",
			SupportedAdapters: []string{VideoAdapterMaiTokenKling},
		},
		{
			ID:                        VideoModelKling45PreviewEco,
			Label:                     "Kling 4.5 Preview 特价",
			Family:                    "kling",
			Description:               "可灵 4.5 Preview 特价视频模型，支持 480p/1080p 直出、4-45 秒长时长及文生/首帧/首尾帧过渡（不支持样片转正）",
			BillingMode:               VideoBillingModePerSecond,
			Currency:                  "CNY",
			MinDuration:               4,
			MaxDuration:               45,
			DefaultDuration:           5,
			DefaultResolution:         "1080p",
			Resolutions:               []string{"480p", "1080p"},
			Ratios:                    klingVideoRatios,
			SupportsRetake:            false,
			SupportsAudio:             true,
			SupportsReferenceOrder:    false,
			SupportsDraftMode:         false,
			SupportsPerRequestBilling: true,
			MaxRefImages:              0,
			MaxRefVideos:              0,
			MaxRefAudios:              0,
			PricePerSecond: map[string]float64{
				"480p":  0.25,
				"1080p": 0.75,
			},
			PricingSummary:    "480p: 0.25元/秒 · 1080p: 0.75元/秒（支持按次计费）",
			SupportedAdapters: []string{VideoAdapterNSKeven, VideoAdapterVipPrompt},
		},
		{
			ID:                        VideoModelMuseVideo20,
			Label:                     "Muse Video 2.0",
			Family:                    "muse",
			Description:               "720p 多模态参考视频模型，支持 4-30 秒直出、最多 30 个参考素材（20 图/5 视频/5 音频）与首尾帧过渡",
			BillingMode:               VideoBillingModePerSecond,
			Currency:                  "CNY",
			MinDuration:               4,
			MaxDuration:               30,
			DefaultDuration:           5,
			DefaultResolution:         "720p",
			Resolutions:               []string{"720p"},
			Ratios:                    museVideoRatios,
			SupportsRetake:            false,
			SupportsAudio:             false,
			SupportsReferenceOrder:    true,
			SupportsDraftMode:         false,
			FrameModeOmitsRatio:       true,
			MaxRefImages:              20,
			MaxRefVideos:              5,
			MaxRefAudios:              5,
			MaxTotalRefs:              30,
			OutputDurationOnlyBilling: true,
			PricePerSecond: map[string]float64{
				"720p": 0.07,
			},
			PricePerSecondWithVideoRef: map[string]float64{
				"720p": 0.07,
			},
			PricingSummary:    "720p: 0.07元/秒",
			SupportedAdapters: []string{VideoAdapterMaiToken, VideoAdapterOairegbox},
		},
	}

	builtinVideoModelMap = func() map[string]BuiltinVideoModelSpec {
		m := make(map[string]BuiltinVideoModelSpec, len(builtinVideoModelSpecs))
		for _, spec := range builtinVideoModelSpecs {
			m[spec.ID] = spec
		}
		return m
	}()

	builtinVideoAdapterMap = func() map[string]VideoAdapterCatalogItem {
		m := make(map[string]VideoAdapterCatalogItem, len(builtinVideoAdapters))
		for _, item := range builtinVideoAdapters {
			m[item.Type] = item
		}
		return m
	}()
)

// ListBuiltinVideoModelSpecs 返回全部内置标准视频模型规格副本。
func ListBuiltinVideoModelSpecs() []BuiltinVideoModelSpec {
	out := make([]BuiltinVideoModelSpec, len(builtinVideoModelSpecs))
	copy(out, builtinVideoModelSpecs)
	return out
}

// GetBuiltinVideoModelSpec 按逻辑模型 ID 或无日期简称别名查找内置视频模型规格（忽略大小写与首尾空白）。
func GetBuiltinVideoModelSpec(modelID string) (BuiltinVideoModelSpec, bool) {
	normalized := strings.ToLower(strings.TrimSpace(modelID))
	switch normalized {
	case "seedance-2.0", "seedance-2-0", "doubao-seedance-2-0":
		normalized = VideoModelSeedance20
	case "seedance-2.0-fast", "seedance-2-0-fast", "doubao-seedance-2-0-fast":
		normalized = VideoModelSeedance20Fast
	case "seedance-2.0-mini", "seedance-2-0-mini", "doubao-seedance-2-0-mini":
		normalized = VideoModelSeedance20Mini
	case "seedance-2.5", "seedance-2-5", "doubao-seedance-2-5":
		normalized = VideoModelSeedance25
	case "seedance-2.5-flash", "seedance-2-5-flash", "doubao-seedance-2-5-flash":
		normalized = VideoModelSeedance25Flash
	case "seedance-2-6", "doubao-seedance-2-6", "doubao-seedance-2.6", "sdj-2.6":
		normalized = VideoModelSeedance26
	case "seedance-2-6-flash", "doubao-seedance-2-6-flash", "doubao-seedance-2.6-flash", "sdj-2.6-flash":
		normalized = VideoModelSeedance26Flash
	case "seedance-2-6-eco", "seedance_2_6_eco", "doubao-seedance-2.6-eco", "seedance-2.6-lite", "seedance-2.6-special":
		normalized = VideoModelSeedance26Eco
	case "seedance-2-6-flash-eco", "seedance_2_6_flash_eco", "doubao-seedance-2.6-flash-eco", "seedance-2.6-flash-lite", "seedance-2.6-flash-special":
		normalized = VideoModelSeedance26FlashEco
	case "happywan_prime":
		normalized = VideoModelHappyWanPrime
	case "happywan_eco", "happy-wan-eco", "happywan-lite", "happywan-special":
		normalized = VideoModelHappyWanEco
	case "happywan_prime_eco", "happy-wan-prime-eco", "happywan-prime-lite", "happywan-prime-special":
		normalized = VideoModelHappyWanPrimeEco
	case "sand-magi-2", "magi-2-video", "magi_2":
		normalized = VideoModelMagi2
	case "magi-2.5", "magi-2-5", "magi_2_5", "magi-2.5-lite", "magi_2_5_eco", "sand-magi-2.5":
		normalized = VideoModelMagi25Eco
	case "kling-4.5", "kling-4-5-preview", "kling_4_5_preview", "kling4.5", "kling4.5-preview":
		normalized = VideoModelKling45Preview
	case "kling-4.5-eco", "kling-4.5-preview-lite", "kling-4-5-preview-eco", "kling_4_5_preview_eco", "kling4.5-eco":
		normalized = VideoModelKling45PreviewEco
	case "muse-video-2", "muse-video-2-0", "muse_video_2_0", "muse-video-2.0-video":
		normalized = VideoModelMuseVideo20
	}
	spec, ok := builtinVideoModelMap[normalized]
	return spec, ok
}

// IsBuiltinVideoModel 判断逻辑模型 ID 或别名是否属于内置标准视频模型目录。
func IsBuiltinVideoModel(modelID string) bool {
	_, ok := GetBuiltinVideoModelSpec(modelID)
	return ok
}

// SupportsVideoPerRequestBilling 判断视频模型是否属于支持在价格配置中心切换「按次计费」的特价视频模型。
func SupportsVideoPerRequestBilling(modelID string) bool {
	if spec, ok := GetBuiltinVideoModelSpec(modelID); ok {
		return spec.SupportsPerRequestBilling
	}
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return strings.HasSuffix(lower, "-eco")
}

// GetVideoAdapterCatalogItem 按适配器类型返回元数据。
func GetVideoAdapterCatalogItem(adapterType string) (VideoAdapterCatalogItem, bool) {
	item, ok := builtinVideoAdapterMap[strings.ToLower(strings.TrimSpace(adapterType))]
	return item, ok
}

// GetMediaAccountAdminCatalog 构建默认（视频模态）Admin 目录响应，同时附带图片目录。
func GetMediaAccountAdminCatalog() *MediaAccountCatalogResponse {
	return GetMediaAccountAdminCatalogByModality(MediaModalityVideo)
}

// GetMediaAccountAdminCatalogByModality 按 modality（video|image）构建 GET /api/v1/admin/media-accounts/catalog 响应体。
func GetMediaAccountAdminCatalogByModality(modality string) *MediaAccountCatalogResponse {
	videoAdapters := make([]VideoAdapterCatalogItem, 0, len(builtinVideoAdapters))
	for _, item := range builtinVideoAdapters {
		cp := VideoAdapterCatalogItem{
			Type:              item.Type,
			Name:              item.Name,
			Description:       item.Description,
			DefaultBaseURL:    item.DefaultBaseURL,
			DefaultModels:     copyVideoStrings(item.DefaultModels),
			RecommendedModels: copyVideoStrings(item.RecommendedModels),
		}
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
		videoAdapters = append(videoAdapters, cp)
	}

	videoModels := make([]VideoAdminModelCatalogItem, 0, len(builtinVideoModelSpecs))
	for _, spec := range builtinVideoModelSpecs {
		videoModels = append(videoModels, VideoAdminModelCatalogItem{
			ID:                  spec.ID,
			Label:               spec.Label,
			Family:              spec.Family,
			BillingMode:         spec.BillingMode,
			Currency:            spec.Currency,
			MinDuration:         spec.MinDuration,
			MaxDuration:         spec.MaxDuration,
			Resolutions:         copyVideoStrings(spec.Resolutions),
			Ratios:              copyVideoStrings(spec.Ratios),
			SupportsRetake:      spec.SupportsRetake,
			SupportsAudio:       spec.SupportsAudio,
			SupportsDraftMode:   spec.SupportsDraftMode,
			FrameModeOmitsRatio: spec.FrameModeOmitsRatio,
			PricingSummary:      spec.PricingSummary,
			SupportedAdapters:   copyVideoStrings(spec.SupportedAdapters),
		})
	}

	imageAdapters, imageModels := GetImageAdminCatalogItems()
	audioAdapters, audioModels := GetAudioAdminCatalogItems()

	resp := &MediaAccountCatalogResponse{
		Adapters:      videoAdapters,
		Models:        videoModels,
		VideoAdapters: videoAdapters,
		VideoModels:   videoModels,
		ImageAdapters: imageAdapters,
		ImageModels:   imageModels,
		AudioAdapters: audioAdapters,
		AudioModels:   audioModels,
	}
	switch strings.ToLower(strings.TrimSpace(modality)) {
	case MediaModalityImage:
		resp.Adapters = imageAdapters
		resp.Models = imageModels
	case MediaModalityAudio:
		resp.Adapters = audioAdapters
		resp.Models = audioModels
	}
	return resp
}

// BuildCatalogMediaModel 将内置视频模型规格转换为脱敏的下游 CatalogMediaModel（受活跃账号允许分辨率并集约束）。
func (spec BuiltinVideoModelSpec) BuildCatalogMediaModel(allowedResolutions []string) CatalogMediaModel {
	resolutions := filterAllowedResolutions(spec.Resolutions, allowedResolutions)
	if len(resolutions) == 0 {
		resolutions = copyVideoStrings(spec.Resolutions)
	}
	durations := makeIntRange(spec.MinDuration, spec.MaxDuration)

	var mode []any
	if spec.MaxRefImages == 0 && spec.MaxRefVideos == 0 && spec.MaxRefAudios == 0 {
		// 仅支持文生、单首帧及首尾帧过渡（严禁多图/音视频全能参考，如 Kling 4.5 Preview 特价）
		mode = []any{
			"text",
			"endFrameOptional",
		}
	} else {
		refCaps := make([]string, 0, 3)
		if spec.MaxRefImages > 0 {
			refCaps = append(refCaps, fmt.Sprintf("imageReference:%d", spec.MaxRefImages))
		}
		if spec.MaxRefVideos > 0 {
			refCaps = append(refCaps, fmt.Sprintf("videoReference:%d", spec.MaxRefVideos))
		}
		if spec.MaxRefAudios > 0 {
			refCaps = append(refCaps, fmt.Sprintf("audioReference:%d", spec.MaxRefAudios))
		}
		mode = []any{
			"text",
			"singleImage",
			"endFrameOptional",
			refCaps,
		}
	}

	rules := make([]map[string]any, 0, 3)
	if spec.SupportsRetake {
		rules = append(rules, map[string]any{
			"type":  "select",
			"field": "task_type",
			"title": "任务模式",
			"value": "auto",
			"props": map[string]any{"teleported": false},
			"options": []map[string]any{
				{"label": "自动识别", "value": "auto"},
				{"label": "全能参考", "value": "reference"},
				{"label": "视频编辑", "value": "edit"},
				{"label": "视频延长", "value": "extend"},
			},
		})
	}
	if spec.Family == "seedance" {
		rules = append(rules, map[string]any{
			"type":  "switch",
			"field": "camera_fixed",
			"title": "固定镜头",
			"value": false,
		})
	}
	if spec.Family == "kling" && spec.SupportsDraftMode {
		rules = append(rules, map[string]any{
			"type":  "switch",
			"field": "watermark",
			"title": "添加水印",
			"value": false,
		})
	}

	// 所有视频模型不再向客户端下发随机种子(seed)规则与独立生成音频开关(audio)，
	// 默认不向上游传递生成音频参数，交由上游模型按默认行为决定。
	return CatalogMediaModel{
		ID:                     spec.ID,
		Label:                  spec.Label,
		Modality:               MediaModalityVideo,
		SupportsPrice:          true,
		SupportsReferenceOrder: spec.SupportsReferenceOrder,
		SupportsRetake:         spec.SupportsRetake,
		SupportsDraftMode:      spec.SupportsDraftMode,
		FrameModeOmitsRatio:    spec.FrameModeOmitsRatio,
		DurationResolutionMap: []VideoDurationResolutionRule{
			{
				Duration:   durations,
				Resolution: resolutions,
				Ratio:      copyVideoStrings(spec.Ratios),
			},
		},
		Mode:        mode,
		Rules:       rules,
		Description: spec.Description,
	}
}

// NormalizeResolution 将分辨率规范为小写（如 "720P" -> "720p"、"4K" -> "4k"）。
func NormalizeVideoResolution(raw, fallback string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return strings.ToLower(strings.TrimSpace(fallback))
	}
	return v
}

// EstimateSeedanceTokens 使用火山方舟像素帧经验公式估算视频 Token 用量（上游未返回 usage.total_tokens 时的兜底及报价估算）。
func EstimateSeedanceTokens(resolution string, totalSeconds float64) int64 {
	if totalSeconds <= 0 {
		totalSeconds = 5
	}
	res := strings.ToLower(strings.TrimSpace(resolution))
	var width, height float64
	switch res {
	case "480p":
		width, height = 854, 480
	case "1080p":
		width, height = 1920, 1080
	case "4k":
		width, height = 3840, 2160
	default:
		// 720p 官方实测 6s ≈ 93,366 tokens (~15,561/s)，对应 1088x608 有效编码面
		width, height = 1088, 608
	}
	const fps = 24.0
	tokens := width * height * fps * totalSeconds / 1024.0
	if tokens < 1 {
		return 1
	}
	return int64(math.Round(tokens))
}

// CalculateBuiltinVideoQuote 依据 7 模型精准定价矩阵计算预估费用与预冻结额度。
func CalculateBuiltinVideoQuote(
	spec BuiltinVideoModelSpec,
	resolution string,
	duration int,
	hasRefVideo bool,
	inputVideoDurations []float64,
	rateMultiplier float64,
	pricingOverride map[string]any,
) (*MediaQuoteResponse, MediaTaskUsage) {
	if rateMultiplier <= 0 {
		rateMultiplier = 1.0
	}
	res := NormalizeVideoResolution(resolution, spec.DefaultResolution)
	if !videoStringsContainsIgnoreCase(spec.Resolutions, res) {
		res = spec.DefaultResolution
	}
	if duration <= 0 {
		duration = spec.DefaultDuration
	}
	if duration < spec.MinDuration {
		duration = spec.MinDuration
	}
	if duration > spec.MaxDuration {
		duration = spec.MaxDuration
	}

	inputVideoSum := 0.0
	for _, d := range inputVideoDurations {
		if d > 0 && !math.IsNaN(d) && !math.IsInf(d, 0) {
			inputVideoSum += d
		}
	}
	if inputVideoSum > 0 {
		hasRefVideo = true
	}

	usage := MediaTaskUsage{
		BillingMode:       spec.BillingMode,
		DurationSeconds:   duration,
		InputVideoSeconds: math.Round(inputVideoSum*100) / 100,
		Currency:          spec.Currency,
	}

	var estimated float64
	var rule string
	resLabel := formatVideoResolutionLabel(res)
	switch spec.BillingMode {
	case VideoBillingModePerRequest:
		unitPrice := resolvePerSecondUnitPrice(spec, res, hasRefVideo, pricingOverride)
		effectiveUnit := unitPrice * rateMultiplier
		estimated = QuantizeUsageBillingAmount(effectiveUnit)
		priceStr := formatVideoUnitPrice(effectiveUnit)
		if hasRefVideo {
			rule = fmt.Sprintf("按次计费（%s，含参考视频）：¥%s/次", resLabel, priceStr)
		} else {
			rule = fmt.Sprintf("按次计费（%s，无参考视频）：¥%s/次", resLabel, priceStr)
		}
	case VideoBillingModePerSecond:
		refRounded := int(math.Round(inputVideoSum))
		billingSec := duration
		if !spec.OutputDurationOnlyBilling {
			billingSec = duration + refRounded
		}
		if billingSec < 1 {
			billingSec = duration
		}
		usage.BillingSeconds = billingSec
		unitPrice := resolvePerSecondUnitPrice(spec, res, hasRefVideo, pricingOverride)
		effectiveUnit := unitPrice * rateMultiplier
		estimated = QuantizeUsageBillingAmount(float64(billingSec) * effectiveUnit)
		priceStr := formatVideoUnitPrice(effectiveUnit)
		if spec.OutputDurationOnlyBilling {
			if hasRefVideo {
				rule = fmt.Sprintf("按秒计费（%s，含参考视频，仅按输出时长结算）：输出 %d 秒 × ¥%s/秒", resLabel, duration, priceStr)
			} else {
				rule = fmt.Sprintf("按秒计费（%s，无参考视频）：输出 %d 秒 × ¥%s/秒", resLabel, duration, priceStr)
			}
		} else if refRounded > 0 {
			rule = fmt.Sprintf("按秒计费（%s）：输出 %d 秒 + 参考视频 %d 秒，¥%s/秒", resLabel, duration, refRounded, priceStr)
		} else {
			rule = fmt.Sprintf("按秒计费（%s）：输出 %d 秒 × ¥%s/秒", resLabel, duration, priceStr)
		}
	default:
		totalSec := float64(duration) + inputVideoSum
		estTokens := EstimateSeedanceTokens(res, totalSec)
		usage.TotalTokens = estTokens
		unitPerM := resolveTokenPricePerMillion(spec, res, hasRefVideo, pricingOverride)
		effectivePerM := unitPerM * rateMultiplier
		estimated = QuantizeUsageBillingAmount(float64(estTokens) / 1_000_000.0 * effectivePerM)
		refLabel := "无参考视频"
		if hasRefVideo {
			refLabel = "含参考视频"
		}
		rule = fmt.Sprintf("按量预估（%s，%s）：约 %.1f 万 Token，¥%.2f/百万 Token", resLabel, refLabel, float64(estTokens)/10000.0, effectivePerM)
	}

	hold := QuantizeUsageBillingAmount(estimated)
	if hold < estimated {
		hold = estimated
	}
	return &MediaQuoteResponse{
		Currency:      spec.Currency,
		BillingMode:   spec.BillingMode,
		EstimatedCost: estimated,
		HoldAmount:    hold,
		PricingRule:   rule,
	}, usage
}

// CalculateBuiltinVideoActualCost 任务成功后根据真实上游用量（total_tokens 或 billing_seconds）精准结算。
func CalculateBuiltinVideoActualCost(
	spec BuiltinVideoModelSpec,
	resolution string,
	duration int,
	hasRefVideo bool,
	inputVideoSeconds float64,
	usage *MediaTaskUsage,
	rateMultiplier float64,
	pricingOverride map[string]any,
) (float64, MediaTaskUsage) {
	if rateMultiplier <= 0 {
		rateMultiplier = 1.0
	}
	res := NormalizeVideoResolution(resolution, spec.DefaultResolution)
	if !videoStringsContainsIgnoreCase(spec.Resolutions, res) {
		res = spec.DefaultResolution
	}
	if duration <= 0 {
		duration = spec.DefaultDuration
	}

	outUsage := MediaTaskUsage{
		BillingMode:       spec.BillingMode,
		DurationSeconds:   duration,
		InputVideoSeconds: math.Round(inputVideoSeconds*100) / 100,
		Currency:          spec.Currency,
	}
	if usage != nil {
		if usage.DurationSeconds > 0 {
			outUsage.DurationSeconds = usage.DurationSeconds
		}
		if usage.InputVideoSeconds > 0 {
			outUsage.InputVideoSeconds = usage.InputVideoSeconds
			hasRefVideo = true
		}
		if usage.BillingSeconds > 0 {
			outUsage.BillingSeconds = usage.BillingSeconds
		}
		if usage.TotalTokens > 0 {
			outUsage.TotalTokens = usage.TotalTokens
		}
	}

	switch spec.BillingMode {
	case VideoBillingModePerRequest:
		outUsage.BillingSeconds = 0
		unitPrice := resolvePerSecondUnitPrice(spec, res, hasRefVideo, pricingOverride)
		cost := QuantizeUsageBillingAmount(unitPrice * rateMultiplier)
		return cost, outUsage
	case VideoBillingModePerSecond:
		var billingSec int
		if spec.OutputDurationOnlyBilling {
			billingSec = outUsage.DurationSeconds
			if billingSec < 1 {
				billingSec = duration
			}
		} else {
			billingSec = outUsage.BillingSeconds
			if billingSec <= 0 {
				billingSec = outUsage.DurationSeconds + int(math.Round(outUsage.InputVideoSeconds))
			}
			if billingSec < 1 {
				billingSec = duration
			}
		}
		outUsage.BillingSeconds = billingSec
		unitPrice := resolvePerSecondUnitPrice(spec, res, hasRefVideo, pricingOverride)
		cost := QuantizeUsageBillingAmount(float64(billingSec) * unitPrice * rateMultiplier)
		return cost, outUsage
	default:
		tokens := outUsage.TotalTokens
		if tokens <= 0 {
			tokens = EstimateSeedanceTokens(res, float64(outUsage.DurationSeconds)+outUsage.InputVideoSeconds)
			outUsage.TotalTokens = tokens
		}
		unitPerM := resolveTokenPricePerMillion(spec, res, hasRefVideo, pricingOverride)
		cost := QuantizeUsageBillingAmount(float64(tokens) / 1_000_000.0 * unitPerM * rateMultiplier)
		return cost, outUsage
	}
}

func resolvePerSecondUnitPrice(spec BuiltinVideoModelSpec, res string, hasRefVideo bool, override map[string]any) float64 {
	if hasRefVideo {
		if v, ok := lookupPricingOverrideFloat(override, spec.ID, res, "with_video_ref"); ok && v > 0 {
			return v
		}
		if p, ok := spec.PricePerSecondWithVideoRef[res]; ok && p > 0 {
			return p
		}
		if p, ok := spec.PricePerSecondWithVideoRef[spec.DefaultResolution]; ok && p > 0 {
			return p
		}
	} else if v, ok := lookupPricingOverrideFloat(override, spec.ID, res, "without_video_ref"); ok && v > 0 {
		return v
	}
	if v, ok := lookupPricingOverrideFloat(override, spec.ID, res, "per_second"); ok && v > 0 {
		return v
	}
	if p, ok := spec.PricePerSecond[res]; ok && p > 0 {
		return p
	}
	if p, ok := spec.PricePerSecond[spec.DefaultResolution]; ok && p > 0 {
		return p
	}
	return 0.60
}

func formatVideoUnitPrice(v float64) string {
	rounded := math.Round(v*10000) / 10000
	s := fmt.Sprintf("%.4f", rounded)
	s = strings.TrimRight(s, "0")
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		fracLen := len(s) - dot - 1
		if fracLen < 2 {
			s += strings.Repeat("0", 2-fracLen)
		}
	} else {
		s += ".00"
	}
	return s
}

func resolveTokenPricePerMillion(spec BuiltinVideoModelSpec, res string, hasRefVideo bool, override map[string]any) float64 {
	field := "without_video_ref"
	if hasRefVideo {
		field = "with_video_ref"
	}
	if v, ok := lookupPricingOverrideFloat(override, spec.ID, res, field); ok && v > 0 {
		return v
	}
	tier, ok := spec.TokenPricePerMillion[res]
	if !ok {
		tier = spec.TokenPricePerMillion[spec.DefaultResolution]
	}
	if hasRefVideo && tier.WithVideoRef > 0 {
		return tier.WithVideoRef
	}
	if tier.WithoutVideoRef > 0 {
		return tier.WithoutVideoRef
	}
	return 46.0
}

func lookupPricingOverrideFloat(override map[string]any, modelID, res, field string) (float64, bool) {
	if len(override) == 0 {
		return 0, false
	}
	// 支持 {"happywan": {"720p": 0.5}} 或 {"happywan": {"720p": {"per_second": 0.5}}} 或 {"720p": 0.5}
	candidates := []map[string]any{override}
	if sub, ok := override[modelID].(map[string]any); ok {
		candidates = append([]map[string]any{sub}, candidates...)
	}
	for _, m := range candidates {
		val, exists := m[res]
		if !exists {
			continue
		}
		if f, ok := toFloat64(val); ok && f > 0 {
			return f, true
		}
		if nested, ok := val.(map[string]any); ok {
			if f, ok := toFloat64(nested[field]); ok && f > 0 {
				return f, true
			}
		}
	}
	return 0, false
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func formatVideoResolutionLabel(res string) string {
	switch strings.ToLower(strings.TrimSpace(res)) {
	case "4k":
		return "4K"
	case "2k":
		return "2K"
	case "":
		return "720p"
	default:
		return strings.ToLower(strings.TrimSpace(res))
	}
}

func makeIntRange(minVal, maxVal int) []int {
	if maxVal < minVal {
		return []int{}
	}
	out := make([]int, 0, maxVal-minVal+1)
	for i := minVal; i <= maxVal; i++ {
		out = append(out, i)
	}
	return out
}

func copyVideoStrings(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func videoStringsContainsIgnoreCase(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(item, target) {
			return true
		}
	}
	return false
}

func filterAllowedResolutions(modelResolutions, allowed []string) []string {
	if len(allowed) == 0 {
		return copyVideoStrings(modelResolutions)
	}
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, r := range allowed {
		n := strings.ToLower(strings.TrimSpace(r))
		if n != "" {
			allowedSet[n] = struct{}{}
		}
	}
	out := make([]string, 0, len(modelResolutions))
	for _, r := range modelResolutions {
		if _, ok := allowedSet[strings.ToLower(r)]; ok {
			out = append(out, r)
		}
	}
	return out
}

// AggregateActiveVideoCatalogModels 根据活跃可调度视频账号列表，动态计算对外脱敏的 VideoModels 与分辨率并集。
func AggregateActiveVideoCatalogModels(accounts []MediaAccountRecord) []CatalogMediaModel {
	if len(accounts) == 0 {
		return []CatalogMediaModel{}
	}
	resUnionByModel := make(map[string]map[string]struct{})
	customOrder := make([]string, 0)

	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		for _, binding := range acc.SupportedModels {
			if !binding.Enabled {
				continue
			}
			logical := strings.ToLower(strings.TrimSpace(binding.LogicalModel))
			if logical == "" {
				continue
			}
			spec, isBuiltin := GetBuiltinVideoModelSpec(logical)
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
			if len(binding.AllowedResolutions) == 0 {
				if isBuiltin {
					for _, r := range spec.Resolutions {
						set[r] = struct{}{}
					}
				}
			} else {
				for _, r := range binding.AllowedResolutions {
					rn := strings.ToLower(strings.TrimSpace(r))
					if rn != "" {
						set[rn] = struct{}{}
					}
				}
			}
		}
	}

	out := make([]CatalogMediaModel, 0, len(resUnionByModel))
	// 先按 7 个内置标准模型顺序输出
	for _, spec := range builtinVideoModelSpecs {
		resSet, ok := resUnionByModel[spec.ID]
		if !ok {
			continue
		}
		allowed := make([]string, 0, len(resSet))
		for r := range resSet {
			allowed = append(allowed, r)
		}
		out = append(out, spec.BuildCatalogMediaModel(allowed))
	}
	// 再按字母顺序输出任何自定义扩展视频模型
	sort.Strings(customOrder)
	for _, logical := range customOrder {
		resSet := resUnionByModel[logical]
		allowed := make([]string, 0, len(resSet))
		for r := range resSet {
			allowed = append(allowed, r)
		}
		sort.Strings(allowed)
		if len(allowed) == 0 {
			allowed = []string{"720p"}
		}
		out = append(out, CatalogMediaModel{
			ID:                     logical,
			Label:                  logical,
			Modality:               MediaModalityVideo,
			SupportsPrice:          true,
			SupportsReferenceOrder: true,
			DurationResolutionMap: []VideoDurationResolutionRule{
				{
					Duration:   makeIntRange(4, 15),
					Resolution: allowed,
					Ratio:      copyVideoStrings(standardVideoRatios),
				},
			},
			Mode: []any{"text", "singleImage", "endFrameOptional", []string{"imageReference:9", "videoReference:3", "audioReference:3"}},
		})
	}
	return out
}
