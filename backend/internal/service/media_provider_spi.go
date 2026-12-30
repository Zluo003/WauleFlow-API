package service

import (
	"context"
	"strings"
	"sync"
)

const (
	MediaModalityImage = "image"
	MediaModalityVideo = "video"
	MediaModalityAudio = "audio"

	MediaTaskStatusQueued     = "queued"
	MediaTaskStatusSubmitted  = "submitted"
	MediaTaskStatusRunning    = "running"
	MediaTaskStatusPersisting = "persisting"
	MediaTaskStatusSucceeded  = "succeeded"
	MediaTaskStatusFailed     = "failed"
	MediaTaskStatusCancelled  = "cancelled"
	MediaTaskStatusExpired    = "expired"
)

// CatalogTextModel 描述脱敏后的可用文本模型目录条目（对齐 NewYingzoApp catalog.ts）。
type CatalogTextModel struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	Protocol        string   `json:"protocol"` // "openai-completions" | "openai-responses" | "anthropic-messages"
	ContextWindow   int      `json:"context_window,omitempty"`
	MaxOutputTokens int      `json:"max_output_tokens,omitempty"`
	Description     string   `json:"description,omitempty"`
	InputPricePerM  *float64 `json:"input_price_per_m,omitempty"`
	OutputPricePerM *float64 `json:"output_price_per_m,omitempty"`
	PricingSummary  string   `json:"pricing_summary,omitempty"`
}

// VideoDurationResolutionRule 描述单个视频模型支持的时长、分辨率与画幅比例组合规则。
type VideoDurationResolutionRule struct {
	Duration   []int    `json:"duration"`
	Resolution []string `json:"resolution"`
	Ratio      []string `json:"ratio,omitempty"`
}

// CatalogAudioVoice 描述音频模型单个官方可用音色及分类标签。
type CatalogAudioVoice struct {
	Title    string `json:"title"`
	Voice    string `json:"voice"`
	Gender   string `json:"gender,omitempty"`
	Age      string `json:"age,omitempty"`
	Language string `json:"language,omitempty"`
	Style    string `json:"style,omitempty"`
}

// CatalogAudioScenarioLimit 描述音频模型在单个场景下的输入约束。
type CatalogAudioScenarioLimit struct {
	MaxPromptLength              int  `json:"max_prompt_length"`
	VoiceRequired                bool `json:"voice_required"`
	MaxImages                    int  `json:"max_images"`
	MaxAudios                    int  `json:"max_audios"`
	MaxVideos                    int  `json:"max_videos"`
	ImageExclusiveWithAudioVideo bool `json:"image_exclusive_with_audio_video"`
}

// CatalogAudioMusicLimit 描述音乐生成模型（如 Suno V6 / V6.1）的输入字数与目标时长约束。
type CatalogAudioMusicLimit struct {
	PromptMaxChars       int `json:"prompt_max_chars"`
	LyricsMaxChars       int `json:"lyrics_max_chars"`
	StyleMaxChars        int `json:"style_max_chars"`
	TitleMaxChars        int `json:"title_max_chars"`
	NegativeTagsMaxChars int `json:"negative_tags_max_chars"`
	MinDurationSeconds   int `json:"min_duration_seconds"`
	MaxDurationSeconds   int `json:"max_duration_seconds"`
}

// CatalogMediaModel 描述脱敏后的可用多模态模型及能力标志（含 supports_reference_order / supports_retake）。
type CatalogMediaModel struct {
	ID                      string                               `json:"id"`
	Label                   string                               `json:"label"`
	Modality                string                               `json:"modality"` // "image" | "video" | "audio"
	Family                  string                               `json:"family,omitempty"`
	SupportsPrice           bool                                 `json:"supports_price"`
	SupportsReferenceOrder  bool                                 `json:"supports_reference_order"`
	SupportsRetake          bool                                 `json:"supports_retake"`
	SupportsDraftMode       bool                                 `json:"supports_draft_mode,omitempty"`
	SupportsGridUpscale     bool                                 `json:"supports_grid_upscale,omitempty"`
	SupportsMusicGeneration bool                                 `json:"supports_music_generation,omitempty"`
	FrameModeOmitsRatio     bool                                 `json:"frame_mode_omits_ratio,omitempty"`
	ImageSizes              []string                             `json:"image_sizes,omitempty"`
	ImageRatios             []string                             `json:"image_ratios,omitempty"`
	DurationResolutionMap   []VideoDurationResolutionRule        `json:"duration_resolution_map,omitempty"`
	Mode                    any                                  `json:"mode,omitempty"`
	Audio                   any                                  `json:"audio,omitempty"`
	Voices                  []any                                `json:"voices,omitempty"`
	Scenarios               []string                             `json:"scenarios,omitempty"`
	SupportsVoiceDesign     bool                                 `json:"supports_voice_design,omitempty"`
	ScenarioLimits          map[string]CatalogAudioScenarioLimit `json:"scenario_limits,omitempty"`
	MusicLimits             *CatalogAudioMusicLimit              `json:"music_limits,omitempty"`
	Rules                   []map[string]any                     `json:"rules,omitempty"`
	Description             string                               `json:"description,omitempty"`
	PricingSummary          string                               `json:"pricing_summary,omitempty"`
}

// AppCatalogResponse 是 GET /v1/app/catalog 脱敏响应结构。
type AppCatalogResponse struct {
	EffectiveTier string              `json:"effective_tier,omitempty"`
	TextModels    []CatalogTextModel  `json:"text_models"`
	ImageModels   []CatalogMediaModel `json:"image_models"`
	VideoModels   []CatalogMediaModel `json:"video_models"`
	AudioModels   []CatalogMediaModel `json:"audio_models"`
}

// MediaQuoteRequest 是 POST /v1/media/quote 请求。
type MediaQuoteRequest struct {
	Modality  string         `json:"modality"`
	Action    string         `json:"action,omitempty"`
	Model     string         `json:"model"`
	Params    map[string]any `json:"params,omitempty"`
	InputMeta map[string]any `json:"input_meta,omitempty"`
}

// MediaQuoteResponse 是 POST /v1/media/quote 响应。
type MediaQuoteResponse struct {
	Currency      string  `json:"currency"`
	BillingMode   string  `json:"billing_mode,omitempty"`
	EstimatedCost float64 `json:"estimated_cost"`
	HoldAmount    float64 `json:"hold_amount"`
	PricingRule   string  `json:"pricing_rule"`
}

// MediaTaskInput 是 POST /v1/media/tasks 中的输入结构（仅收 OSS object_key，零二进制）。
type MediaTaskInput struct {
	Prompt          string   `json:"prompt"`
	NegativePrompt  string   `json:"negative_prompt,omitempty"`
	InputObjectKeys []string `json:"input_object_keys,omitempty"`
	ImagesKeys      []string `json:"images_keys,omitempty"`
	FirstFrameKey   string   `json:"first_frame_key,omitempty"`
	LastFrameKey    string   `json:"last_frame_key,omitempty"`
	MaskKey         string   `json:"mask_key,omitempty"`
	VideosKeys      []string `json:"videos_keys,omitempty"`
	AudiosKeys      []string `json:"audios_keys,omitempty"`
	ReferenceOrder  []any    `json:"reference_order,omitempty"`
}

// MediaImageBoundingBox 描述图层在画布上的绝对像素坐标与归一化坐标（0..1000）。
type MediaImageBoundingBox struct {
	Absolute   []int `json:"absolute,omitempty"`
	Normalized []int `json:"normalized,omitempty"`
}

// MediaImageLayerMeta 描述透明图层拆解输出的单个图层元数据。
type MediaImageLayerMeta struct {
	ZIndex      int                    `json:"z_index"`
	Background  string                 `json:"background,omitempty"`
	Name        string                 `json:"name,omitempty"`
	Description string                 `json:"description,omitempty"`
	BoundingBox *MediaImageBoundingBox `json:"bounding_box,omitempty"`
}

// MediaTaskOutput 描述单个已落盘至 OSS transit/outputs/ 的生成结果条目。
type MediaTaskOutput struct {
	Index       int                  `json:"index"`
	ObjectKey   string               `json:"object_key"`
	DownloadURL string               `json:"download_url,omitempty"`
	MimeType    string               `json:"mime_type"`
	SizeBytes   int64                `json:"size_bytes"`
	SHA256      string               `json:"sha256,omitempty"`
	Width       int                  `json:"width,omitempty"`
	Height      int                  `json:"height,omitempty"`
	DurationMS  int64                `json:"duration_ms,omitempty"`
	Title       string               `json:"title,omitempty"`
	Tags        string               `json:"tags,omitempty"`
	Lyrics      string               `json:"lyrics,omitempty"`
	Layer       *MediaImageLayerMeta `json:"layer,omitempty"`
}

// MediaProviderSubmitRequest 传递给具体上游媒体驱动的标准化提交参数（已替换成短期 Relay 预签名 URL）。
type MediaProviderSubmitRequest struct {
	TaskID         string
	Modality       string
	Action         string
	Model          string
	Prompt         string
	NegativePrompt string
	InputURLs      []string
	FirstFrameURL  string
	LastFrameURL   string
	MaskURL        string
	VideoURLs      []string
	AudioURLs      []string
	ReferenceOrder []any
	Params         map[string]any
	WebhookURL     string
}

// MediaTaskUsage 描述多模态任务结算用量明细（覆盖视频 Token/按秒、图片像素分档与音频按秒）。
type MediaTaskUsage struct {
	BillingMode         string  `json:"billing_mode"`
	DurationSeconds     int     `json:"duration_seconds,omitempty"`
	OutputAudioDuration float64 `json:"output_audio_duration,omitempty"`
	InputVideoSeconds   float64 `json:"input_video_seconds,omitempty"`
	BillingSeconds      int     `json:"billing_seconds,omitempty"`
	AudioCount          int     `json:"audio_count,omitempty"`
	TotalTokens         int64   `json:"total_tokens,omitempty"`
	OutputImages        int     `json:"output_images,omitempty"`
	RefImages           int     `json:"ref_images,omitempty"`
	Tier1KCount         int     `json:"tier_1k_count,omitempty"`
	Tier2KCount         int     `json:"tier_2k_count,omitempty"`
	Tier3KCount         int     `json:"tier_3k_count,omitempty"`
	Currency            string  `json:"currency"`
}

// MediaProviderSubmitResult 描述上游驱动提交任务后的返回（支持同步立即出结果或异步任务 ID）。
type MediaProviderSubmitResult struct {
	UpstreamTaskID string
	Status         string // "queued" | "submitted" | "running" | "succeeded"
	ActualCost     float64
	Outputs        []MediaProviderOutputBlob
	Usage          *MediaTaskUsage
	BillingMeta    map[string]any
}

// MediaProviderOutputBlob 描述上游驱动产出的字节或临时下载 URL（由 MediaTaskWorker 按账号存储规则转存 OSS 或直接转发 URL）。
type MediaProviderOutputBlob struct {
	Index            int
	MimeType         string
	Data             []byte
	SourceURL        string
	ForwardDirectURL bool
	Width            int
	Height           int
	DurationMS       int64
	Title            string
	Tags             string
	Lyrics           string
	Layer            *MediaImageLayerMeta
}

// MediaTaskMusicTrack 描述音乐生成单首曲目的对外脱敏元数据（按 index 与 outputs[] 一一对应，严禁暴露上游 URL / audio_id / 供应商标识）。
type MediaTaskMusicTrack struct {
	Index      int    `json:"index"`
	Title      string `json:"title,omitempty"`
	Tags       string `json:"tags,omitempty"`
	Lyrics     string `json:"lyrics,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
}

// MediaTaskMusicMeta 描述音乐生成任务的对外脱敏曲目集合。
type MediaTaskMusicMeta struct {
	Tracks []MediaTaskMusicTrack `json:"tracks"`
}

// MediaTaskDraftMeta 描述支持样片模式（Draft Mode）的视频任务的样片状态与升级元信息。
type MediaTaskDraftMeta struct {
	IsDraft           bool   `json:"is_draft"`
	CanUpgrade        bool   `json:"can_upgrade"`
	UpgradeResolution string `json:"upgrade_resolution,omitempty"`
	UpgradeExpiresAt  string `json:"upgrade_expires_at,omitempty"`
	DurationSeconds   int    `json:"duration_seconds,omitempty"`
	Ratio             string `json:"ratio,omitempty"`
	UpgradedTaskID    string `json:"upgraded_task_id,omitempty"`
	SourceDraftTaskID string `json:"source_draft_task_id,omitempty"`
}

// MediaTaskMidjourneyMeta 描述 Midjourney V9 四宫格与 4K 选图放大任务的对外脱敏元信息（严禁包含 Discord 内部 ID 或 Token）。
type MediaTaskMidjourneyMeta struct {
	Stage           string `json:"stage"`                      // "grid" | "upscaled"
	CanUpscale      bool   `json:"can_upscale"`                // 首轮四宫格未过期时 true；放大任务或过期时 false
	GridCount       int    `json:"grid_count,omitempty"`       // 首轮四宫格数量（固定 4）
	UpscaledIndices []int  `json:"upscaled_indices,omitempty"` // 已成功放大过的象限列表（1..4，升序去重）
	ExpiresAt       string `json:"expires_at,omitempty"`       // RFC3339，7 天放大有效期
	SourceTaskID    string `json:"source_task_id,omitempty"`   // 放大任务指向源四宫格 task_id
	UpscaleIndex    int    `json:"upscale_index,omitempty"`    // 放大任务的象限序号（1..4）
}

// MediaProviderPollResult 描述轮询上游任务状态的标准化结果。
type MediaProviderPollResult struct {
	Status               string // "queued" | "running" | "succeeded" | "failed" | "cancelled"
	Progress             int
	ActualCost           float64
	Outputs              []MediaProviderOutputBlob
	Usage                *MediaTaskUsage
	BillingMeta          map[string]any
	Draft                *MediaTaskDraftMeta
	LastFrameURL         string
	ErrorCode            string
	ErrorMessage         string
	RetryAfterSeconds    int
	TransientRetry       bool
	CooldownAccount      bool
	CooldownReason       string
	ActualDuration       int
	ActualResolution     string
	ActualRatio          string
	NeedsContentDownload bool
}

// AudioSpeechRequest 是 POST /v1/audio/speech 纯 JSON 请求。
type AudioSpeechRequest struct {
	Model          string  `json:"model"`
	Input          string  `json:"input"`
	Voice          string  `json:"voice,omitempty"`
	ResponseFormat string  `json:"response_format,omitempty"`
	Speed          float64 `json:"speed,omitempty"`
}

// AudioSpeechResult 是 TTS 输出结果（落盘至 OSS 并签发短期 download_url）。
type AudioSpeechResult struct {
	ObjectKey   string  `json:"object_key"`
	DownloadURL string  `json:"download_url"`
	MimeType    string  `json:"mime_type"`
	SizeBytes   int64   `json:"size_bytes"`
	ActualCost  float64 `json:"actual_cost"`
}

// AudioTranscriptionRequest 是 POST /v1/audio/transcriptions 纯 JSON 请求（仅收 input_object_key）。
type AudioTranscriptionRequest struct {
	InputObjectKey string `json:"input_object_key"`
	Model          string `json:"model,omitempty"`
	Language       string `json:"language,omitempty"`
	Prompt         string `json:"prompt,omitempty"`
	ResponseFormat string `json:"response_format,omitempty"`
}

// AudioTranscriptionResult 是 ASR 输出结果。
type AudioTranscriptionResult struct {
	Text       string  `json:"text"`
	Language   string  `json:"language,omitempty"`
	Duration   float64 `json:"duration,omitempty"`
	ActualCost float64 `json:"actual_cost,omitempty"`
}

// MediaProvider 是统一多模态异构上游供应商 SPI 契约（预留给后续火山/可灵/海螺/Veo/FishAudio 等驱动实现）。
type MediaProvider interface {
	Name() string
	Supports(modality, model string) bool
	ListCatalogModels(ctx context.Context) ([]CatalogMediaModel, error)
	Quote(ctx context.Context, req MediaQuoteRequest) (*MediaQuoteResponse, error)
	SubmitTask(ctx context.Context, req MediaProviderSubmitRequest) (*MediaProviderSubmitResult, error)
	PollTask(ctx context.Context, upstreamTaskID string) (*MediaProviderPollResult, error)
	CancelTask(ctx context.Context, upstreamTaskID string) error
	SynthesizeSpeech(ctx context.Context, req AudioSpeechRequest) (*MediaProviderOutputBlob, float64, error)
	TranscribeAudio(ctx context.Context, audioURL string, req AudioTranscriptionRequest) (*AudioTranscriptionResult, error)
}

// MediaProviderRegistry 管理已注册的多模态上游驱动。
type MediaProviderRegistry struct {
	mu        sync.RWMutex
	providers []MediaProvider
}

func NewMediaProviderRegistry() *MediaProviderRegistry {
	return &MediaProviderRegistry{}
}

func (r *MediaProviderRegistry) Register(p MediaProvider) {
	if r == nil || p == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, existing := range r.providers {
		if strings.EqualFold(existing.Name(), p.Name()) {
			r.providers[i] = p
			return
		}
	}
	r.providers = append(r.providers, p)
}

func (r *MediaProviderRegistry) Resolve(modality, model string) MediaProvider {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.providers {
		if p.Supports(modality, model) {
			return p
		}
	}
	return nil
}

func (r *MediaProviderRegistry) GetByName(name string) MediaProvider {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.providers {
		if strings.EqualFold(p.Name(), name) {
			return p
		}
	}
	return nil
}

func (r *MediaProviderRegistry) ListCatalogModels(ctx context.Context) []CatalogMediaModel {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	list := append([]MediaProvider(nil), r.providers...)
	r.mu.RUnlock()
	var out []CatalogMediaModel
	for _, p := range list {
		models, err := p.ListCatalogModels(ctx)
		if err != nil {
			continue
		}
		out = append(out, models...)
	}
	return out
}
