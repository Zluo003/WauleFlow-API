package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	YingzoTierDefault = "yingzo"
	YingzoTierVIP     = "vip"
	YingzoTierSVIP    = "svip"

	yingzoPricingSettingKey = "yingzo_model_pricing_v1"
	yingzoPricingCacheTTL   = 5 * time.Second
)

var orderedYingzoTiers = []string{YingzoTierDefault, YingzoTierVIP, YingzoTierSVIP}

// NormalizeYingzoTier 将等级名称规范为 yingzo / vip / svip（非法值回退 yingzo）。
func NormalizeYingzoTier(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case YingzoTierSVIP:
		return YingzoTierSVIP
	case YingzoTierVIP:
		return YingzoTierVIP
	default:
		return YingzoTierDefault
	}
}

// IsValidYingzoTier 判断等级值是否合法。
func IsValidYingzoTier(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case YingzoTierDefault, YingzoTierVIP, YingzoTierSVIP:
		return true
	default:
		return false
	}
}

// YingzoLLMPricingConfig 描述单个等级下的 LLM 倍率配置（实际价格 = 渠道官方原价 × 倍率）。
type YingzoLLMPricingConfig struct {
	DefaultMultiplier float64            `json:"default_multiplier"`
	ModelMultipliers  map[string]float64 `json:"model_multipliers"`
}

// YingzoImageModelPricing 描述单个图片模型在某个等级下的人民币按分辨率张数定价。
type YingzoImageModelPricing struct {
	ResolutionPrices map[string]float64 `json:"resolution_prices"` // "1K" / "2K" / "4K" / "8K" -> 元/张
	RefImagePrice    *float64           `json:"ref_image_price,omitempty"`
	FreeRefImages    *int               `json:"free_ref_images,omitempty"`
}

// YingzoVideoTierPrice 描述视频模型单个分辨率档位下无/有参考视频的每秒人民币单价。
type YingzoVideoTierPrice struct {
	WithoutVideoRef float64 `json:"without_video_ref"`
	WithVideoRef    float64 `json:"with_video_ref"`
}

// YingzoVideoModelPricing 描述单个视频模型在某个等级下的人民币定价（支持按秒或特价模型按次计费）。
type YingzoVideoModelPricing struct {
	BillingMode      string                          `json:"billing_mode,omitempty"` // "per_second"（默认）| "per_request"（特价模型可选按次计费）
	ResolutionPrices map[string]YingzoVideoTierPrice `json:"resolution_prices"`      // "480p" / "720p" / "1080p" / "4k"
}

// YingzoAudioModelPricing 描述单个音频模型在某个等级下的人民币定价（按秒两档 no_video/with_video 或按次 price_per_request）。
type YingzoAudioModelPricing struct {
	NoVideo         float64  `json:"no_video"`
	WithVideo       float64  `json:"with_video"`
	PricePerRequest *float64 `json:"price_per_request,omitempty"`
}

// YingzoTierPricingConfig 描述一个会员等级（yingzo / vip / svip）的完整价格配置。
type YingzoTierPricingConfig struct {
	LLM    YingzoLLMPricingConfig             `json:"llm"`
	Images map[string]YingzoImageModelPricing `json:"images"`
	Videos map[string]YingzoVideoModelPricing `json:"videos"`
	Audios map[string]YingzoAudioModelPricing `json:"audios"`
}

// YingzoDisabledModels 记录在 WauleFlow 价格配置中心被关闭的模型列表（未在列表中的模型默认处于开启状态）。
type YingzoDisabledModels struct {
	LLM    []string `json:"llm,omitempty"`
	Images []string `json:"images,omitempty"`
	Videos []string `json:"videos,omitempty"`
	Audios []string `json:"audios,omitempty"`
}

// YingzoPricingConfig 是全站 WauleFlow 多等级模型价格配置（统一人民币 CNY 口径）。
type YingzoPricingConfig struct {
	Version        int                                `json:"version"`
	Currency       string                             `json:"currency"`
	UpdatedAt      string                             `json:"updated_at,omitempty"`
	Tiers          map[string]YingzoTierPricingConfig `json:"tiers"`
	DisabledModels YingzoDisabledModels               `json:"disabled_models,omitempty"`
	ClientAPIKeys  YingzoClientAPIKeysConfig          `json:"client_api_keys"`
}

// YingzoAdminLLMModelItem 为管理端 LLM 倍率表格提供渠道官方原价预览。
type YingzoAdminLLMModelItem struct {
	ID                      string   `json:"id"`
	Label                   string   `json:"label"`
	Platform                string   `json:"platform,omitempty"`
	ChannelInputPricePerM   *float64 `json:"channel_input_price_per_m,omitempty"`
	ChannelOutputPricePerM  *float64 `json:"channel_output_price_per_m,omitempty"`
	ChannelCacheReadPerM    *float64 `json:"channel_cache_read_per_m,omitempty"`
	ChannelCacheWritePerM   *float64 `json:"channel_cache_write_per_m,omitempty"`
	PricingSource           string   `json:"pricing_source,omitempty"`
	HasExplicitChannelPrice bool     `json:"has_explicit_channel_price"`
}

// YingzoAdminImageModelItem 为管理端图片定价表提供模型支持的分辨率与 Seedream 特性标志。
type YingzoAdminImageModelItem struct {
	ID                 string   `json:"id"`
	Label              string   `json:"label"`
	Resolutions        []string `json:"resolutions"`
	SupportsRefPricing bool     `json:"supports_ref_pricing"`
	SupportsLayer      bool     `json:"supports_layer"`
}

// YingzoAdminVideoModelItem 为管理端视频定价表提供模型支持的分辨率档位与计费能力。
type YingzoAdminVideoModelItem struct {
	ID                        string   `json:"id"`
	Label                     string   `json:"label"`
	Resolutions               []string `json:"resolutions"`
	OutputDurationOnlyBilling bool     `json:"output_duration_only_billing,omitempty"`
	SupportsPerRequestBilling bool     `json:"supports_per_request_billing,omitempty"`
}

// YingzoAdminAudioModelItem 为管理端音频定价表提供模型元数据摘要。
type YingzoAdminAudioModelItem struct {
	ID                      string   `json:"id"`
	Label                   string   `json:"label"`
	BillingMode             string   `json:"billing_mode"` // "per_second" | "per_request"
	Scenarios               []string `json:"scenarios,omitempty"`
	VoiceCount              int      `json:"voice_count,omitempty"`
	SupportsVoiceDesign     bool     `json:"supports_voice_design,omitempty"`
	SupportsMusicGeneration bool     `json:"supports_music_generation,omitempty"`
}

// YingzoTierGroupMeta 返回 yingzo / vip / svip 分组的 ID 元数据。
type YingzoTierGroupMeta struct {
	Tier    string `json:"tier"`
	GroupID int64  `json:"group_id"`
	Name    string `json:"name"`
}

// YingzoAdminPricingResponse 是 GET /api/v1/admin/yingzo-pricing 响应体。
type YingzoAdminPricingResponse struct {
	Config               YingzoPricingConfig             `json:"config"`
	LLMModels            []YingzoAdminLLMModelItem       `json:"llm_models"`
	ImageModels          []YingzoAdminImageModelItem     `json:"image_models"`
	VideoModels          []YingzoAdminVideoModelItem     `json:"video_models"`
	AudioModels          []YingzoAdminAudioModelItem     `json:"audio_models"`
	TierGroups           []YingzoTierGroupMeta           `json:"tier_groups"`
	ClientAPIKeyStatuses []YingzoClientAPIKeyGroupStatus `json:"client_api_key_statuses"`
}

type cachedTierGroupIDs struct {
	yingzoID  int64
	vipID     int64
	svipID    int64
	expiresAt time.Time
}

type cachedUserTier struct {
	tier      string
	expiresAt time.Time
}

// YingzoPricingService 管理 WauleFlow 专属三档价格体系（yingzo / vip / svip，统一人民币口径）与出资方等级解析。
type YingzoPricingService struct {
	settingRepo     SettingRepository
	groupRepo       GroupRepository
	userRepo        UserRepository
	userSubRepo     UserSubscriptionRepository
	teamAuthReader  TeamActiveMemberReader
	accountRepo     AccountRepository
	mediaAccountSvc *MediaAccountService
	pricingResolver *ModelPricingResolver
	channelService  *ChannelService

	mu                         sync.RWMutex
	cachedCfg                  *YingzoPricingConfig
	cfgExpiresAt               time.Time
	clientKeyStatuses          []YingzoClientAPIKeyGroupStatus
	clientKeyStatusesExpiresAt time.Time
	tierGroups                 cachedTierGroupIDs
	userTierCache              map[int64]cachedUserTier
}

func NewYingzoPricingService(
	settingRepo SettingRepository,
	groupRepo GroupRepository,
	userRepo UserRepository,
	userSubRepo UserSubscriptionRepository,
	accountRepo AccountRepository,
	mediaAccountSvc *MediaAccountService,
	pricingResolver *ModelPricingResolver,
	channelService *ChannelService,
) *YingzoPricingService {
	return &YingzoPricingService{
		settingRepo:     settingRepo,
		groupRepo:       groupRepo,
		userRepo:        userRepo,
		userSubRepo:     userSubRepo,
		accountRepo:     accountRepo,
		mediaAccountSvc: mediaAccountSvc,
		pricingResolver: pricingResolver,
		channelService:  channelService,
		userTierCache:   make(map[int64]cachedUserTier),
	}
}

func (s *YingzoPricingService) SetTeamAuthReader(reader TeamActiveMemberReader) {
	if s == nil {
		return
	}
	s.teamAuthReader = reader
}

// IsYingzoManagedGroup 判断给定分组是否属于 WauleFlow 定价托管体系（yingzo / vip / svip 以及默认外部 LLM 分组 openai / gemini / claude）。
func (s *YingzoPricingService) IsYingzoManagedGroup(group *Group) bool {
	if group == nil {
		return false
	}
	name := strings.ToLower(strings.TrimSpace(group.Name))
	if name == YingzoTierDefault || name == YingzoTierVIP || name == YingzoTierSVIP {
		return true
	}
	return IsDefaultClientLLMGroup(group)
}

func disabledModelMatches(disabled []string, candidates ...string) bool {
	if len(disabled) == 0 {
		return false
	}
	for _, d := range disabled {
		if d == "" {
			continue
		}
		for _, c := range candidates {
			if c != "" && d == c {
				return true
			}
		}
	}
	return false
}

// IsLLMModelEnabled 判断指定 LLM 模型在 WauleFlow 价格配置中是否处于开启状态。
func (s *YingzoPricingService) IsLLMModelEnabled(ctx context.Context, modelID string) bool {
	if s == nil {
		return true
	}
	key := normalizeYingzoLLMModelKey(modelID)
	if key == "" {
		return true
	}
	cfg := s.GetConfig(ctx)
	if len(cfg.DisabledModels.LLM) == 0 {
		return true
	}
	stripped := ""
	if base, hasTag := normalizePricingModelNameForLookup(key); hasTag {
		stripped = normalizeYingzoLLMModelKey(base)
	}
	return !disabledModelMatches(cfg.DisabledModels.LLM, key, stripped)
}

// IsImageModelEnabled 判断指定图片模型在 WauleFlow 价格配置中是否处于开启状态。
func (s *YingzoPricingService) IsImageModelEnabled(ctx context.Context, modelID string) bool {
	if s == nil {
		return true
	}
	raw := normalizeYingzoLLMModelKey(modelID)
	canonical := canonicalYingzoImageModelKey(raw)
	if raw == "" && canonical == "" {
		return true
	}
	cfg := s.GetConfig(ctx)
	if len(cfg.DisabledModels.Images) == 0 {
		return true
	}
	return !disabledModelMatches(cfg.DisabledModels.Images, canonical, raw)
}

// IsVideoModelEnabled 判断指定视频模型在 WauleFlow 价格配置中是否处于开启状态。
func (s *YingzoPricingService) IsVideoModelEnabled(ctx context.Context, modelID string) bool {
	if s == nil {
		return true
	}
	raw := normalizeYingzoLLMModelKey(modelID)
	canonical := canonicalYingzoVideoModelKey(raw)
	if raw == "" && canonical == "" {
		return true
	}
	cfg := s.GetConfig(ctx)
	if len(cfg.DisabledModels.Videos) == 0 {
		return true
	}
	return !disabledModelMatches(cfg.DisabledModels.Videos, canonical, raw)
}

// IsAudioModelEnabled 判断指定音频模型在 WauleFlow 价格配置中是否处于开启状态。
func (s *YingzoPricingService) IsAudioModelEnabled(ctx context.Context, modelID string) bool {
	if s == nil {
		return true
	}
	raw := normalizeYingzoLLMModelKey(modelID)
	canonical := canonicalYingzoAudioModelKey(raw)
	if raw == "" && canonical == "" {
		return true
	}
	cfg := s.GetConfig(ctx)
	if len(cfg.DisabledModels.Audios) == 0 {
		return true
	}
	return !disabledModelMatches(cfg.DisabledModels.Audios, canonical, raw)
}

// IsModelEnabledForModality 按多模态类型判定指定模型是否开启。
func (s *YingzoPricingService) IsModelEnabledForModality(ctx context.Context, modality, modelID string) bool {
	if s == nil {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(modality)) {
	case MediaModalityImage:
		return s.IsImageModelEnabled(ctx, modelID)
	case MediaModalityVideo:
		return s.IsVideoModelEnabled(ctx, modelID)
	case MediaModalityAudio:
		return s.IsAudioModelEnabled(ctx, modelID)
	default:
		return s.IsLLMModelEnabled(ctx, modelID) && s.IsImageModelEnabled(ctx, modelID) && s.IsVideoModelEnabled(ctx, modelID) && s.IsAudioModelEnabled(ctx, modelID)
	}
}

// IsModelEnabledForEndpoint 按网关入口路径判定模型是否开启。
func (s *YingzoPricingService) IsModelEnabledForEndpoint(ctx context.Context, endpointPath, modelID string) bool {
	if s == nil || strings.TrimSpace(modelID) == "" {
		return true
	}
	lowerPath := strings.ToLower(strings.TrimSpace(endpointPath))
	switch {
	case strings.Contains(lowerPath, "/images"):
		return s.IsImageModelEnabled(ctx, modelID)
	case strings.Contains(lowerPath, "/videos") || strings.Contains(lowerPath, "/contents/generations/tasks"):
		return s.IsVideoModelEnabled(ctx, modelID)
	case strings.Contains(lowerPath, "/audio"):
		return s.IsAudioModelEnabled(ctx, modelID)
	default:
		return s.IsLLMModelEnabled(ctx, modelID) && s.IsImageModelEnabled(ctx, modelID) && s.IsVideoModelEnabled(ctx, modelID) && s.IsAudioModelEnabled(ctx, modelID)
	}
}

// FilterEnabledModelIDs 从标准模型 ID 列表中剔除在 WauleFlow 价格配置中已关闭的模型。
func (s *YingzoPricingService) FilterEnabledModelIDs(ctx context.Context, modelIDs []string) []string {
	if s == nil || len(modelIDs) == 0 {
		return modelIDs
	}
	cfg := s.GetConfig(ctx)
	if len(cfg.DisabledModels.LLM) == 0 && len(cfg.DisabledModels.Images) == 0 && len(cfg.DisabledModels.Videos) == 0 && len(cfg.DisabledModels.Audios) == 0 {
		return modelIDs
	}
	filtered := make([]string, 0, len(modelIDs))
	for _, id := range modelIDs {
		if s.IsLLMModelEnabled(ctx, id) && s.IsImageModelEnabled(ctx, id) && s.IsVideoModelEnabled(ctx, id) && s.IsAudioModelEnabled(ctx, id) {
			filtered = append(filtered, id)
		}
	}
	return filtered
}

func defaultYingzoTierPricingConfig() YingzoTierPricingConfig {
	refPrice := 0.05
	freeRefs := 0
	museRefPrice := 0.0
	museFreeRefs := 20
	return YingzoTierPricingConfig{
		LLM: YingzoLLMPricingConfig{
			DefaultMultiplier: 1.0,
			ModelMultipliers:  map[string]float64{},
		},
		Images: map[string]YingzoImageModelPricing{
			ImageModelSeedream55: {
				ResolutionPrices: map[string]float64{
					"1K": 0.25,
					"2K": 0.45,
					"3K": 0.65,
				},
				RefImagePrice: &refPrice,
				FreeRefImages: &freeRefs,
			},
			ImageModelMuseImage20: {
				ResolutionPrices: map[string]float64{
					"2K": 0.03,
				},
				RefImagePrice: &museRefPrice,
				FreeRefImages: &museFreeRefs,
			},
			ImageModelMidjourneyV9: {
				ResolutionPrices: map[string]float64{
					"1K": 0.30, // 首轮四宫格生图（按次）
					"4K": 0.60, // 二阶段选图 4K 放大（按次）
				},
			},
			"gpt-image-2.5-flare": {
				ResolutionPrices: map[string]float64{"1K": 0.30, "2K": 0.50, "4K": 0.90},
			},
			"gpt-image-2.5-sunburst": {
				ResolutionPrices: map[string]float64{"1K": 0.30, "2K": 0.50, "4K": 0.90},
			},
			"gpt-image-2.6-flare": {
				ResolutionPrices: map[string]float64{"1K": 0.30, "2K": 0.50, "4K": 0.90},
			},
			"gpt-image-2.6-sunburst": {
				ResolutionPrices: map[string]float64{"1K": 0.30, "2K": 0.50, "4K": 0.90},
			},
			"gemini-3-pro-image": {
				ResolutionPrices: map[string]float64{"1K": 0.30, "2K": 0.50, "4K": 0.90},
			},
			"nano-banana-2.1": {
				ResolutionPrices: map[string]float64{"1K": 0.30, "2K": 0.50, "4K": 0.90},
			},
			"nano-banana-3": {
				ResolutionPrices: map[string]float64{"1K": 0.30, "2K": 0.50, "4K": 0.90},
			},
			"*": {
				ResolutionPrices: map[string]float64{"1K": 0.30, "2K": 0.50, "3K": 0.70, "4K": 0.90, "8K": 1.80},
			},
		},
		Videos: map[string]YingzoVideoModelPricing{
			VideoModelSeedance20: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 0.70, WithVideoRef: 0.50},
					"720p":  {WithoutVideoRef: 1.00, WithVideoRef: 0.70},
					"1080p": {WithoutVideoRef: 1.80, WithVideoRef: 1.20},
					"4k":    {WithoutVideoRef: 3.20, WithVideoRef: 2.20},
				},
			},
			VideoModelSeedance20Fast: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p": {WithoutVideoRef: 0.55, WithVideoRef: 0.38},
					"720p": {WithoutVideoRef: 0.80, WithVideoRef: 0.55},
				},
			},
			VideoModelSeedance20Mini: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p": {WithoutVideoRef: 0.35, WithVideoRef: 0.25},
					"720p": {WithoutVideoRef: 0.50, WithVideoRef: 0.35},
				},
			},
			VideoModelSeedance25: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 1.00, WithVideoRef: 0.70},
					"720p":  {WithoutVideoRef: 1.50, WithVideoRef: 1.00},
					"1080p": {WithoutVideoRef: 2.60, WithVideoRef: 1.80},
					"4k":    {WithoutVideoRef: 4.50, WithVideoRef: 3.00},
				},
			},
			VideoModelSeedance25Flash: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 0.70, WithVideoRef: 0.50},
					"720p":  {WithoutVideoRef: 1.00, WithVideoRef: 0.70},
					"1080p": {WithoutVideoRef: 1.80, WithVideoRef: 1.20},
				},
			},
			VideoModelSeedance26: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"720p":  {WithoutVideoRef: 0.338, WithVideoRef: 0.494},
					"1080p": {WithoutVideoRef: 1.235, WithVideoRef: 2.47},
					"4k":    {WithoutVideoRef: 1.95, WithVideoRef: 3.90},
				},
			},
			VideoModelSeedance26Flash: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 0.052, WithVideoRef: 0.104},
					"720p":  {WithoutVideoRef: 0.078, WithVideoRef: 0.156},
					"1080p": {WithoutVideoRef: 0.351, WithVideoRef: 0.689},
				},
			},
			VideoModelSeedance26Eco: {
				BillingMode: VideoBillingModePerSecond,
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"720p":  {WithoutVideoRef: 0.20, WithVideoRef: 0.30},
					"1080p": {WithoutVideoRef: 0.70, WithVideoRef: 1.40},
					"4k":    {WithoutVideoRef: 1.20, WithVideoRef: 2.40},
				},
			},
			VideoModelSeedance26FlashEco: {
				BillingMode: VideoBillingModePerSecond,
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 0.04, WithVideoRef: 0.08},
					"720p":  {WithoutVideoRef: 0.06, WithVideoRef: 0.12},
					"1080p": {WithoutVideoRef: 0.25, WithVideoRef: 0.50},
				},
			},
			VideoModelHappyWan: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 0.30, WithVideoRef: 0.30},
					"720p":  {WithoutVideoRef: 0.60, WithVideoRef: 0.60},
					"1080p": {WithoutVideoRef: 1.00, WithVideoRef: 1.00},
				},
			},
			VideoModelHappyWanPrime: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 0.20, WithVideoRef: 0.20},
					"720p":  {WithoutVideoRef: 0.40, WithVideoRef: 0.40},
					"1080p": {WithoutVideoRef: 0.70, WithVideoRef: 0.70},
				},
			},
			VideoModelHappyWanEco: {
				BillingMode: VideoBillingModePerSecond,
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 0.15, WithVideoRef: 0.15},
					"720p":  {WithoutVideoRef: 0.30, WithVideoRef: 0.30},
					"1080p": {WithoutVideoRef: 0.50, WithVideoRef: 0.50},
				},
			},
			VideoModelHappyWanPrimeEco: {
				BillingMode: VideoBillingModePerSecond,
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 0.12, WithVideoRef: 0.12},
					"720p":  {WithoutVideoRef: 0.24, WithVideoRef: 0.24},
					"1080p": {WithoutVideoRef: 0.42, WithVideoRef: 0.42},
				},
			},
			VideoModelMagi2: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"720p":  {WithoutVideoRef: 0.80, WithVideoRef: 0.60},
					"1080p": {WithoutVideoRef: 1.40, WithVideoRef: 1.00},
				},
			},
			VideoModelMagi25Eco: {
				BillingMode: VideoBillingModePerSecond,
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"1080p": {WithoutVideoRef: 0.60, WithVideoRef: 0.60},
				},
			},
			VideoModelKling45Preview: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 0.40, WithVideoRef: 0.40},
					"1080p": {WithoutVideoRef: 1.20, WithVideoRef: 1.20},
				},
			},
			VideoModelKling45PreviewEco: {
				BillingMode: VideoBillingModePerSecond,
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"480p":  {WithoutVideoRef: 0.25, WithVideoRef: 0.25},
					"1080p": {WithoutVideoRef: 0.75, WithVideoRef: 0.75},
				},
			},
			VideoModelMuseVideo20: {
				ResolutionPrices: map[string]YingzoVideoTierPrice{
					"720p": {WithoutVideoRef: 0.07, WithVideoRef: 0.07},
				},
			},
		},
		Audios: map[string]YingzoAudioModelPricing{
			AudioModelSeedAudio15: {
				NoVideo:   SeedAudio15DefaultNoVideoPrice,
				WithVideo: SeedAudio15DefaultWithVideoPrice,
			},
			AudioModelSunoV6: {
				PricePerRequest: yingzoFloat64Ptr(SunoV6DefaultPricePerRequest),
			},
			AudioModelSunoV61: {
				PricePerRequest: yingzoFloat64Ptr(SunoV61DefaultPricePerRequest),
			},
		},
	}
}

func defaultYingzoPricingConfig() YingzoPricingConfig {
	return YingzoPricingConfig{
		Version:  1,
		Currency: "CNY",
		Tiers: map[string]YingzoTierPricingConfig{
			YingzoTierDefault: defaultYingzoTierPricingConfig(),
			YingzoTierVIP:     defaultYingzoTierPricingConfig(),
			YingzoTierSVIP:    defaultYingzoTierPricingConfig(),
		},
	}
}

func normalizeYingzoLLMModelKey(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(trimmed), "models/") {
		trimmed = strings.TrimSpace(trimmed[len("models/"):])
	}
	lower := strings.ToLower(trimmed)
	if lower == "" || lower == "*" {
		return ""
	}
	return lower
}

func normalizeYingzoDisabledList(items []string, canonicalize func(string) string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		key := canonicalize(raw)
		if key == "" || key == "*" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, key)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

func cloneYingzoPricingConfig(src YingzoPricingConfig) YingzoPricingConfig {
	out := YingzoPricingConfig{
		Version:   src.Version,
		Currency:  "CNY",
		UpdatedAt: src.UpdatedAt,
		Tiers:     make(map[string]YingzoTierPricingConfig, len(orderedYingzoTiers)),
		DisabledModels: YingzoDisabledModels{
			LLM:    normalizeYingzoDisabledList(src.DisabledModels.LLM, normalizeYingzoLLMModelKey),
			Images: normalizeYingzoDisabledList(src.DisabledModels.Images, canonicalYingzoImageModelKey),
			Videos: normalizeYingzoDisabledList(src.DisabledModels.Videos, canonicalYingzoVideoModelKey),
			Audios: normalizeYingzoDisabledList(src.DisabledModels.Audios, canonicalYingzoAudioModelKey),
		},
		ClientAPIKeys: src.ClientAPIKeys,
	}
	defaults := defaultYingzoTierPricingConfig()
	for _, tier := range orderedYingzoTiers {
		rawTier, exists := src.Tiers[tier]
		if !exists {
			rawTier = defaults
		}
		llmMults := make(map[string]float64, len(rawTier.LLM.ModelMultipliers))
		for k, v := range rawTier.LLM.ModelMultipliers {
			nk := strings.ToLower(strings.TrimSpace(k))
			if nk != "" && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
				llmMults[nk] = v
			}
		}
		defMult := rawTier.LLM.DefaultMultiplier
		if math.IsNaN(defMult) || math.IsInf(defMult, 0) || defMult < 0 {
			defMult = 1.0
		}
		images := make(map[string]YingzoImageModelPricing, len(rawTier.Images))
		for k, img := range rawTier.Images {
			nk := canonicalYingzoImageModelKey(k)
			if nk == "" {
				continue
			}
			resMap := make(map[string]float64, len(img.ResolutionPrices))
			for rk, rv := range img.ResolutionPrices {
				nr := normalizeYingzoImageTierKey(rk)
				if nr != "" && !math.IsNaN(rv) && !math.IsInf(rv, 0) && rv >= 0 {
					resMap[nr] = rv
				}
			}
			entry := YingzoImageModelPricing{ResolutionPrices: resMap}
			if img.RefImagePrice != nil && !math.IsNaN(*img.RefImagePrice) && !math.IsInf(*img.RefImagePrice, 0) && *img.RefImagePrice >= 0 {
				v := *img.RefImagePrice
				entry.RefImagePrice = &v
			}
			if img.FreeRefImages != nil && *img.FreeRefImages >= 0 {
				v := *img.FreeRefImages
				entry.FreeRefImages = &v
			}
			images[nk] = entry
		}
		if tier == YingzoTierDefault {
			for defModel, defImg := range defaults.Images {
				if defModel != "*" && !IsBuiltinImageModel(defModel) {
					continue
				}
				existing, exists := images[defModel]
				if !exists {
					cpRes := make(map[string]float64, len(defImg.ResolutionPrices))
					for rk, rv := range defImg.ResolutionPrices {
						cpRes[rk] = rv
					}
					entry := YingzoImageModelPricing{ResolutionPrices: cpRes}
					if defImg.RefImagePrice != nil {
						v := *defImg.RefImagePrice
						entry.RefImagePrice = &v
					}
					if defImg.FreeRefImages != nil {
						v := *defImg.FreeRefImages
						entry.FreeRefImages = &v
					}
					images[defModel] = entry
					continue
				}
				// 存量配置中该模型已存在但缺少新增分辨率（如 seedream-5.5 新增 3K）时，
				// 自动补齐缺失分辨率默认单价，不覆盖管理员已自定义的既有分辨率价格。
				if existing.ResolutionPrices == nil {
					existing.ResolutionPrices = make(map[string]float64, len(defImg.ResolutionPrices))
				}
				for rk, rv := range defImg.ResolutionPrices {
					if _, hasRes := existing.ResolutionPrices[rk]; !hasRes {
						existing.ResolutionPrices[rk] = rv
					}
				}
				images[defModel] = existing
			}
		}
		videos := make(map[string]YingzoVideoModelPricing, len(rawTier.Videos))
		for k, vid := range rawTier.Videos {
			nk := canonicalYingzoVideoModelKey(k)
			if nk == "" {
				continue
			}
			resMap := make(map[string]YingzoVideoTierPrice, len(vid.ResolutionPrices))
			for rk, rv := range vid.ResolutionPrices {
				nr := NormalizeVideoResolution(rk, "")
				if nr == "" {
					continue
				}
				wo := rv.WithoutVideoRef
				wi := rv.WithVideoRef
				if math.IsNaN(wo) || math.IsInf(wo, 0) || wo < 0 {
					wo = 0
				}
				if math.IsNaN(wi) || math.IsInf(wi, 0) || wi < 0 {
					wi = 0
				}
				resMap[nr] = YingzoVideoTierPrice{WithoutVideoRef: wo, WithVideoRef: wi}
			}
			billingMode := normalizeYingzoVideoBillingMode(nk, vid.BillingMode)
			videos[nk] = YingzoVideoModelPricing{
				BillingMode:      billingMode,
				ResolutionPrices: resMap,
			}
		}
		if tier == YingzoTierDefault {
			for defModel, defVid := range defaults.Videos {
				existing, exists := videos[defModel]
				if !exists {
					cpRes := make(map[string]YingzoVideoTierPrice, len(defVid.ResolutionPrices))
					for rk, rv := range defVid.ResolutionPrices {
						cpRes[rk] = rv
					}
					videos[defModel] = YingzoVideoModelPricing{
						BillingMode:      normalizeYingzoVideoBillingMode(defModel, defVid.BillingMode),
						ResolutionPrices: cpRes,
					}
					continue
				}
				// 存量配置中该模型已存在但缺少新增分辨率（如 seedance-2.6-flash 新增 480p）时，
				// 自动补齐缺失分辨率默认单价，不覆盖管理员已自定义的既有分辨率价格。
				if existing.ResolutionPrices == nil {
					existing.ResolutionPrices = make(map[string]YingzoVideoTierPrice, len(defVid.ResolutionPrices))
				}
				for rk, rv := range defVid.ResolutionPrices {
					if _, hasRes := existing.ResolutionPrices[rk]; !hasRes {
						existing.ResolutionPrices[rk] = rv
					}
				}
				if existing.BillingMode == "" && defVid.BillingMode != "" {
					existing.BillingMode = normalizeYingzoVideoBillingMode(defModel, defVid.BillingMode)
				}
				videos[defModel] = existing
			}
		}
		audios := make(map[string]YingzoAudioModelPricing, len(rawTier.Audios))
		for k, aud := range rawTier.Audios {
			nk := canonicalYingzoAudioModelKey(k)
			if nk == "" {
				continue
			}
			nv := aud.NoVideo
			wv := aud.WithVideo
			if math.IsNaN(nv) || math.IsInf(nv, 0) || nv < 0 {
				nv = 0
			}
			if math.IsNaN(wv) || math.IsInf(wv, 0) || wv < 0 {
				wv = 0
			}
			entry := YingzoAudioModelPricing{NoVideo: nv, WithVideo: wv}
			if aud.PricePerRequest != nil && !math.IsNaN(*aud.PricePerRequest) && !math.IsInf(*aud.PricePerRequest, 0) && *aud.PricePerRequest >= 0 {
				v := *aud.PricePerRequest
				entry.PricePerRequest = &v
			}
			audios[nk] = entry
		}
		if tier == YingzoTierDefault {
			// 为存量 yingzo_model_pricing_v1 自动补齐新增内置音频模型（如 suno-v6 / suno-v6.1），绝不覆盖既有 seed-audio-1.5 或已自定义价格
			for defModel, defAud := range defaults.Audios {
				existing, exists := audios[defModel]
				if !exists {
					audios[defModel] = cloneYingzoAudioModelPricing(defAud)
					continue
				}
				if defAud.PricePerRequest != nil && existing.PricePerRequest == nil {
					v := *defAud.PricePerRequest
					existing.PricePerRequest = &v
					audios[defModel] = existing
				}
			}
		} else if len(audios) == 0 && len(defaults.Audios) > 0 {
			for k, aud := range defaults.Audios {
				audios[k] = cloneYingzoAudioModelPricing(aud)
			}
		}
		out.Tiers[tier] = YingzoTierPricingConfig{
			LLM: YingzoLLMPricingConfig{
				DefaultMultiplier: defMult,
				ModelMultipliers:  llmMults,
			},
			Images: images,
			Videos: videos,
			Audios: audios,
		}
	}
	return out
}

func canonicalYingzoImageModelKey(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ""
	}
	if spec, ok := GetBuiltinImageModelSpec(trimmed); ok {
		return spec.ID
	}
	return trimmed
}

func canonicalYingzoVideoModelKey(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ""
	}
	if spec, ok := GetBuiltinVideoModelSpec(trimmed); ok {
		return spec.ID
	}
	return trimmed
}

func canonicalYingzoAudioModelKey(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ""
	}
	if spec, ok := GetBuiltinAudioModelSpec(trimmed); ok {
		return spec.ID
	}
	return trimmed
}

func normalizeYingzoImageTierKey(raw string) string {
	upper := strings.ToUpper(strings.TrimSpace(raw))
	switch upper {
	case "1K", "1.5K":
		return "1K"
	case "2K":
		return "2K"
	case "3K", "HIGH":
		return "3K"
	case "4K":
		return "4K"
	case "8K":
		return "8K"
	default:
		if tier, ok := ClassifyImageBillingTier(raw); ok {
			return strings.ToUpper(tier)
		}
		return ""
	}
}

// GetConfig 读取最新价格配置（带 5 秒进程内缓存）。
func (s *YingzoPricingService) GetConfig(ctx context.Context) YingzoPricingConfig {
	if s == nil {
		return defaultYingzoPricingConfig()
	}
	now := time.Now()
	s.mu.RLock()
	if s.cachedCfg != nil && now.Before(s.cfgExpiresAt) {
		cp := cloneYingzoPricingConfig(*s.cachedCfg)
		s.mu.RUnlock()
		return cp
	}
	s.mu.RUnlock()

	cfg := defaultYingzoPricingConfig()
	if s.settingRepo != nil {
		if raw, err := s.settingRepo.GetValue(ctx, yingzoPricingSettingKey); err == nil && strings.TrimSpace(raw) != "" {
			var parsed YingzoPricingConfig
			if jsonErr := json.Unmarshal([]byte(raw), &parsed); jsonErr == nil {
				cfg = cloneYingzoPricingConfig(parsed)
			}
		}
	}

	s.mu.Lock()
	cp := cloneYingzoPricingConfig(cfg)
	s.cachedCfg = &cp
	s.cfgExpiresAt = now.Add(yingzoPricingCacheTTL)
	s.mu.Unlock()
	return cfg
}

// UpdateConfig 校验并持久化全站三档价格配置，同时立即刷新进程内缓存。
func (s *YingzoPricingService) UpdateConfig(ctx context.Context, input YingzoPricingConfig) (*YingzoPricingConfig, error) {
	if s == nil || s.settingRepo == nil {
		return nil, infraerrors.ServiceUnavailable("PRICING_SERVICE_UNAVAILABLE", "pricing storage is unavailable")
	}
	for tier, tierCfg := range input.Tiers {
		if !IsValidYingzoTier(tier) {
			return nil, infraerrors.BadRequest("INVALID_TIER", fmt.Sprintf("unsupported tier %q", tier))
		}
		if math.IsNaN(tierCfg.LLM.DefaultMultiplier) || math.IsInf(tierCfg.LLM.DefaultMultiplier, 0) || tierCfg.LLM.DefaultMultiplier < 0 {
			return nil, infraerrors.BadRequest("INVALID_MULTIPLIER", fmt.Sprintf("tier %s default_multiplier must be >= 0", tier))
		}
		for model, mult := range tierCfg.LLM.ModelMultipliers {
			if math.IsNaN(mult) || math.IsInf(mult, 0) || mult < 0 {
				return nil, infraerrors.BadRequest("INVALID_MULTIPLIER", fmt.Sprintf("tier %s model %s multiplier must be >= 0", tier, model))
			}
		}
		for model, img := range tierCfg.Images {
			for res, price := range img.ResolutionPrices {
				if math.IsNaN(price) || math.IsInf(price, 0) || price < 0 {
					return nil, infraerrors.BadRequest("INVALID_IMAGE_PRICE", fmt.Sprintf("tier %s image %s %s price must be >= 0", tier, model, res))
				}
			}
			if img.RefImagePrice != nil && (math.IsNaN(*img.RefImagePrice) || math.IsInf(*img.RefImagePrice, 0) || *img.RefImagePrice < 0) {
				return nil, infraerrors.BadRequest("INVALID_REF_IMAGE_PRICE", fmt.Sprintf("tier %s image %s ref_image_price must be >= 0", tier, model))
			}
			if img.FreeRefImages != nil && *img.FreeRefImages < 0 {
				return nil, infraerrors.BadRequest("INVALID_FREE_REF_IMAGES", fmt.Sprintf("tier %s image %s free_ref_images must be >= 0", tier, model))
			}
		}
		for model, vid := range tierCfg.Videos {
			for res, price := range vid.ResolutionPrices {
				if math.IsNaN(price.WithoutVideoRef) || math.IsInf(price.WithoutVideoRef, 0) || price.WithoutVideoRef < 0 ||
					math.IsNaN(price.WithVideoRef) || math.IsInf(price.WithVideoRef, 0) || price.WithVideoRef < 0 {
					return nil, infraerrors.BadRequest("INVALID_VIDEO_PRICE", fmt.Sprintf("tier %s video %s %s price must be >= 0", tier, model, res))
				}
			}
		}
		for model, aud := range tierCfg.Audios {
			if math.IsNaN(aud.NoVideo) || math.IsInf(aud.NoVideo, 0) || aud.NoVideo < 0 ||
				math.IsNaN(aud.WithVideo) || math.IsInf(aud.WithVideo, 0) || aud.WithVideo < 0 {
				return nil, infraerrors.BadRequest("INVALID_AUDIO_PRICE", fmt.Sprintf("tier %s audio %s price must be >= 0", tier, model))
			}
			if aud.PricePerRequest != nil && (math.IsNaN(*aud.PricePerRequest) || math.IsInf(*aud.PricePerRequest, 0) || *aud.PricePerRequest < 0) {
				return nil, infraerrors.BadRequest("INVALID_AUDIO_PRICE", fmt.Sprintf("tier %s audio %s price_per_request must be >= 0", tier, model))
			}
		}
	}

	normalized := cloneYingzoPricingConfig(input)
	if normalized.Version <= 0 {
		normalized.Version = 1
	}
	normalized.Currency = "CNY"
	normalized.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	if err := s.ValidateClientAPIKeysConfig(ctx, normalized); err != nil {
		return nil, err
	}

	data, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("marshal yingzo pricing config: %w", err)
	}
	if err := s.settingRepo.Set(ctx, yingzoPricingSettingKey, string(data)); err != nil {
		return nil, fmt.Errorf("persist yingzo pricing config: %w", err)
	}

	if _, syncErr := s.SyncClientLLMDefaultGroupStatuses(ctx, normalized); syncErr != nil {
		return nil, syncErr
	}

	s.mu.Lock()
	cp := cloneYingzoPricingConfig(normalized)
	s.cachedCfg = &cp
	s.cfgExpiresAt = time.Now().Add(yingzoPricingCacheTTL)
	s.clientKeyStatuses = nil
	s.clientKeyStatusesExpiresAt = time.Time{}
	s.mu.Unlock()
	return &normalized, nil
}

func (s *YingzoPricingService) loadTierGroupIDs(ctx context.Context) (yingzoID, vipID, svipID int64) {
	if s == nil || s.groupRepo == nil {
		return 0, 0, 0
	}
	now := time.Now()
	s.mu.RLock()
	if now.Before(s.tierGroups.expiresAt) {
		y, v, sv := s.tierGroups.yingzoID, s.tierGroups.vipID, s.tierGroups.svipID
		s.mu.RUnlock()
		return y, v, sv
	}
	s.mu.RUnlock()

	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return 0, 0, 0
	}
	for i := range groups {
		g := &groups[i]
		if !g.IsActive() {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(g.Name)) {
		case YingzoTierDefault:
			if yingzoID == 0 {
				yingzoID = g.ID
			}
		case YingzoTierVIP:
			if vipID == 0 {
				vipID = g.ID
			}
		case YingzoTierSVIP:
			if svipID == 0 {
				svipID = g.ID
			}
		}
	}
	s.mu.Lock()
	s.tierGroups = cachedTierGroupIDs{
		yingzoID:  yingzoID,
		vipID:     vipID,
		svipID:    svipID,
		expiresAt: now.Add(yingzoPricingCacheTTL),
	}
	s.mu.Unlock()
	return yingzoID, vipID, svipID
}

// ResolveEffectiveTier 按「谁出钱，按谁定级（团队成员统一继承团队主账号等级）+ svip > vip > yingzo」解析生效价格等级。
func (s *YingzoPricingService) ResolveEffectiveTier(ctx context.Context, user *User, ledger BillingLedgerContext) string {
	if s == nil {
		return YingzoTierDefault
	}
	payerUserID := int64(0)
	if ledger.IsTeamMember() && ledger.OwnerUserID != nil && *ledger.OwnerUserID > 0 {
		payerUserID = *ledger.OwnerUserID
	} else if user != nil && user.IsActiveTeamMember() && user.ActiveTeamOwnerUserID != nil && *user.ActiveTeamOwnerUserID > 0 {
		payerUserID = *user.ActiveTeamOwnerUserID
	} else {
		candidateUserID := int64(0)
		if user != nil && user.ID > 0 {
			candidateUserID = user.ID
		} else if ledger.MemberUserID > 0 {
			candidateUserID = ledger.MemberUserID
		}
		payerUserID = candidateUserID
		if candidateUserID > 0 && s.teamAuthReader != nil {
			if m, err := s.teamAuthReader.GetActiveMembershipByUserID(ctx, candidateUserID); err == nil && m != nil && m.Status == TeamMemberStatusActive && m.Role == TeamRoleMember && m.OwnerUserID > 0 {
				payerUserID = m.OwnerUserID
			}
		}
	}
	if payerUserID <= 0 {
		return YingzoTierDefault
	}

	_, vipID, svipID := s.loadTierGroupIDs(ctx)
	if vipID == 0 && svipID == 0 {
		return YingzoTierDefault
	}

	now := time.Now()
	s.mu.RLock()
	if cached, ok := s.userTierCache[payerUserID]; ok && now.Before(cached.expiresAt) {
		s.mu.RUnlock()
		return cached.tier
	}
	s.mu.RUnlock()

	tier := YingzoTierDefault
	checkGroupID := func(gid int64) {
		if svipID > 0 && gid == svipID {
			tier = YingzoTierSVIP
		} else if vipID > 0 && gid == vipID && tier != YingzoTierSVIP {
			tier = YingzoTierVIP
		}
	}

	var allowedGroups []int64
	if user != nil && user.ID == payerUserID && len(user.AllowedGroups) > 0 {
		allowedGroups = user.AllowedGroups
	} else if s.userRepo != nil {
		if loaded, err := s.userRepo.GetByID(ctx, payerUserID); err == nil && loaded != nil {
			allowedGroups = loaded.AllowedGroups
		}
	}
	for _, gid := range allowedGroups {
		checkGroupID(gid)
	}
	if tier != YingzoTierSVIP && s.userSubRepo != nil {
		if subs, err := s.userSubRepo.ListActiveByUserID(ctx, payerUserID); err == nil {
			for i := range subs {
				if subs[i].IsActive() {
					checkGroupID(subs[i].GroupID)
				}
			}
		}
	}

	s.mu.Lock()
	s.userTierCache[payerUserID] = cachedUserTier{
		tier:      tier,
		expiresAt: now.Add(yingzoPricingCacheTTL),
	}
	s.mu.Unlock()
	return tier
}

// InvalidateUserTierCache 失效用户等级缓存（userID <= 0 时清空全部）。
func (s *YingzoPricingService) InvalidateUserTierCache(userID int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if userID <= 0 {
		s.userTierCache = make(map[int64]cachedUserTier)
		s.tierGroups.expiresAt = time.Time{}
	} else {
		delete(s.userTierCache, userID)
	}
	s.mu.Unlock()
}

// SetUserTier 快速设置用户的价格等级（yingzo / vip / svip）：原子同步用户的 vip / svip 专属分组绑定。
func (s *YingzoPricingService) SetUserTier(ctx context.Context, userID int64, rawTier string) (string, error) {
	if s == nil || s.userRepo == nil || s.groupRepo == nil {
		return "", infraerrors.ServiceUnavailable("PRICING_SERVICE_UNAVAILABLE", "user tier service is unavailable")
	}
	if userID <= 0 {
		return "", infraerrors.BadRequest("INVALID_USER_ID", "invalid user id")
	}
	if !IsValidYingzoTier(rawTier) {
		return "", infraerrors.BadRequest("INVALID_TIER", fmt.Sprintf("tier must be one of yingzo, vip, svip (got %q)", rawTier))
	}
	targetTier := NormalizeYingzoTier(rawTier)

	_, vipID, svipID := s.loadTierGroupIDs(ctx)
	ensureTierGroup := func(name, desc string) (int64, error) {
		g := &Group{
			Name:                      name,
			Description:               desc,
			Platform:                  PlatformComposite,
			Status:                    StatusActive,
			SubscriptionType:          SubscriptionTypeStandard,
			RateMultiplier:            1.0,
			IsExclusive:               true,
			AllowMessagesDispatch:     true,
			AllowImageGeneration:      true,
			AllowBatchImageGeneration: true,
			AllowLive:                 true,
			MCPXMLInject:              true,
		}
		if err := s.groupRepo.Create(ctx, g); err != nil {
			return 0, err
		}
		s.InvalidateUserTierCache(0)
		return g.ID, nil
	}
	if targetTier == YingzoTierVIP && vipID == 0 {
		id, err := ensureTierGroup(YingzoTierVIP, "WauleFlow VIP 会员价格等级专属分组（共享 yingzo 模型账号池）")
		if err != nil {
			return "", fmt.Errorf("create vip group: %w", err)
		}
		vipID = id
	}
	if targetTier == YingzoTierSVIP && svipID == 0 {
		id, err := ensureTierGroup(YingzoTierSVIP, "WauleFlow SVIP 尊享价格等级专属分组（共享 yingzo 模型账号池）")
		if err != nil {
			return "", fmt.Errorf("create svip group: %w", err)
		}
		svipID = id
	}

	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return "", err
	}
	nextGroups := make([]int64, 0, len(user.AllowedGroups)+1)
	for _, gid := range user.AllowedGroups {
		if (vipID > 0 && gid == vipID) || (svipID > 0 && gid == svipID) {
			continue
		}
		nextGroups = append(nextGroups, gid)
	}
	switch targetTier {
	case YingzoTierVIP:
		if vipID > 0 {
			nextGroups = append(nextGroups, vipID)
		}
	case YingzoTierSVIP:
		if svipID > 0 {
			nextGroups = append(nextGroups, svipID)
		}
	}
	user.AllowedGroups = nextGroups
	if err := s.userRepo.Update(ctx, user, UserUpdateFields{AllowedGroups: true}); err != nil {
		return "", fmt.Errorf("update user tier groups: %w", err)
	}
	s.InvalidateUserTierCache(userID)
	return targetTier, nil
}

// ResolveLLMMultiplier 解析某个等级下指定 LLM 模型的计费倍率（优先模型专属倍率，其次等级默认倍率）。
func (s *YingzoPricingService) ResolveLLMMultiplier(ctx context.Context, tier string, candidateModels []string, fallback float64) float64 {
	if s == nil {
		return fallback
	}
	cfg := s.GetConfig(ctx)
	t := NormalizeYingzoTier(tier)
	tierCfg, ok := cfg.Tiers[t]
	if !ok {
		tierCfg = cfg.Tiers[YingzoTierDefault]
	}

	lookup := func(multMap map[string]float64) (float64, bool) {
		if len(multMap) == 0 {
			return 0, false
		}
		for _, raw := range candidateModels {
			m := strings.ToLower(strings.TrimSpace(raw))
			if m == "" {
				continue
			}
			if v, exists := multMap[m]; exists && v >= 0 {
				return v, true
			}
			if stripped, hasTag := normalizePricingModelNameForLookup(m); hasTag {
				if v, exists := multMap[strings.ToLower(stripped)]; exists && v >= 0 {
					return v, true
				}
			}
		}
		return 0, false
	}

	if v, found := lookup(tierCfg.LLM.ModelMultipliers); found {
		return v
	}
	if tierCfg.LLM.DefaultMultiplier >= 0 {
		return tierCfg.LLM.DefaultMultiplier
	}
	if fallback > 0 {
		return fallback
	}
	return 1.0
}

func (s *YingzoPricingService) resolveImagePricing(cfg YingzoPricingConfig, tier, model string) (YingzoImageModelPricing, bool) {
	t := NormalizeYingzoTier(tier)
	key := canonicalYingzoImageModelKey(model)
	defaults := defaultYingzoTierPricingConfig()

	pickFrom := func(tierName string) (YingzoImageModelPricing, bool) {
		tc, ok := cfg.Tiers[tierName]
		if !ok {
			return YingzoImageModelPricing{}, false
		}
		if entry, exists := tc.Images[key]; exists && (len(entry.ResolutionPrices) > 0 || entry.RefImagePrice != nil || entry.FreeRefImages != nil) {
			return entry, true
		}
		return YingzoImageModelPricing{}, false
	}

	primary, hasPrimary := pickFrom(t)
	base, hasBase := pickFrom(YingzoTierDefault)
	defEntry, hasDef := defaults.Images[key]
	if !hasDef {
		defEntry = defaults.Images["*"]
	}

	merged := YingzoImageModelPricing{
		ResolutionPrices: make(map[string]float64, 4),
	}
	applyBase := func(src YingzoImageModelPricing) {
		for rk, rv := range src.ResolutionPrices {
			merged.ResolutionPrices[rk] = rv
		}
		if src.RefImagePrice != nil {
			v := *src.RefImagePrice
			merged.RefImagePrice = &v
		}
		if src.FreeRefImages != nil {
			v := *src.FreeRefImages
			merged.FreeRefImages = &v
		}
	}
	applyBase(defEntry)
	if t != YingzoTierDefault {
		if wildBase, ok := cfg.Tiers[YingzoTierDefault].Images["*"]; ok {
			applyBase(wildBase)
		}
	}
	if wildCur, ok := cfg.Tiers[t].Images["*"]; ok {
		applyBase(wildCur)
	}
	if hasBase {
		applyBase(base)
	}
	if hasPrimary {
		applyBase(primary)
	}
	return merged, hasPrimary || hasBase || hasDef
}

func lookupImageResolutionUnitPrice(pricing YingzoImageModelPricing, tierKey string) float64 {
	k := normalizeYingzoImageTierKey(tierKey)
	if k == "" {
		k = "1K"
	}
	if v, ok := pricing.ResolutionPrices[k]; ok && v >= 0 {
		return v
	}
	// 按就近分辨率兜底
	fallbacks := map[string][]string{
		"1K": {"2K", "3K", "4K", "8K"},
		"2K": {"3K", "1K", "4K", "8K"},
		"3K": {"2K", "4K", "1K", "8K"},
		"4K": {"3K", "2K", "1K", "8K"},
		"8K": {"4K", "3K", "2K", "1K"},
	}
	for _, fb := range fallbacks[k] {
		if v, ok := pricing.ResolutionPrices[fb]; ok && v >= 0 {
			return v
		}
	}
	return 0.30
}

func classifyImageTierByPixels(spec BuiltinImageModelSpec, pixels int) string {
	if len(spec.Resolutions) == 1 {
		if single := normalizeYingzoImageTierKey(spec.Resolutions[0]); single != "" {
			return single
		}
	}
	if pixels <= 0 || pixels <= spec.Tier1KMaxPixels {
		return "1K"
	}
	if spec.Tier2KMaxPixels > 0 {
		if pixels <= spec.Tier2KMaxPixels {
			return "2K"
		}
		return "3K"
	}
	if pixels <= spec.MaxPixels {
		return "2K"
	}
	if pixels <= 17_000_000 {
		return "4K"
	}
	return "8K"
}

// QuoteImage 按生效等级与人民币配置计算任意图片模型（Seedream 5.5 或账号桥接模型）的预估费用。
func (s *YingzoPricingService) QuoteImage(
	ctx context.Context,
	tier, model string,
	width, height int,
	refImageCount, outputCount int,
	layer bool,
	layerMaxCount int,
	rawTierHint string,
) (*MediaQuoteResponse, MediaTaskUsage) {
	cfg := s.GetConfig(ctx)
	t := NormalizeYingzoTier(tier)
	pricing, _ := s.resolveImagePricing(cfg, t, model)

	if refImageCount < 0 {
		refImageCount = 0
	}
	if spec, isBuiltin := GetBuiltinImageModelSpec(model); isBuiltin {
		// Midjourney V9 等按次计费模型：严格按操作档位（1K=四宫格生图、4K=选图放大）按次计费，1 次 = 1 张，不按像素面积重新归档、不计参考图费
		if spec.BillingMode == ImageBillingModePerRequest {
			resTier := normalizeYingzoImageTierKey(rawTierHint)
			if resTier != "4K" {
				resTier = "1K"
			}
			unitPrice := lookupImageResolutionUnitPrice(pricing, resTier)
			estimated := QuantizeUsageBillingAmount(unitPrice)
			tierLabel := "四宫格生图(1K)"
			tier1KCount := 1
			if resTier == "4K" {
				tierLabel = "选图放大(4K)"
				tier1KCount = 0
			}
			rule := fmt.Sprintf("按次计费 · %s（¥%.2f/次）", tierLabel, unitPrice)
			usage := MediaTaskUsage{
				BillingMode:  ImageBillingModePerRequest,
				OutputImages: 1,
				RefImages:    refImageCount,
				Tier1KCount:  tier1KCount,
				Currency:     "CNY",
			}
			return &MediaQuoteResponse{
				Currency:      "CNY",
				EstimatedCost: estimated,
				HoldAmount:    estimated,
				PricingRule:   rule,
			}, usage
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

		resTier := normalizeYingzoImageTierKey(rawTierHint)
		if resTier == "" || width*height > 0 {
			resTier = classifyImageTierByPixels(spec, width*height)
		}
		unitOutPrice := lookupImageResolutionUnitPrice(pricing, resTier)
		refPrice := spec.RefImagePrice
		if pricing.RefImagePrice != nil {
			refPrice = *pricing.RefImagePrice
		}
		freeRefs := 0
		if pricing.FreeRefImages != nil && *pricing.FreeRefImages > 0 {
			freeRefs = *pricing.FreeRefImages
		}
		billableRefs := refImageCount - freeRefs
		if billableRefs < 0 {
			billableRefs = 0
		}

		rawCost := float64(estOutputs)*unitOutPrice + float64(billableRefs)*refPrice
		estimated := QuantizeUsageBillingAmount(rawCost)

		tier1KCount, tier2KCount, tier3KCount := 0, 0, 0
		switch resTier {
		case "1K":
			tier1KCount = estOutputs
		case "3K":
			tier3KCount = estOutputs
		default:
			tier2KCount = estOutputs
		}

		tierLabel := resTier + "档"
		if resTier == "1K" {
			tierLabel = "1K/1.5K档"
		}
		var rule string
		if layer {
			rule = fmt.Sprintf("透明图层拆解按生成张数计费 · %s（¥%.2f/层）· 预估 %d 层", tierLabel, unitOutPrice, estOutputs)
		} else {
			rule = fmt.Sprintf("按张计费 · %s（¥%.2f/张）· 产出 %d 张", tierLabel, unitOutPrice, estOutputs)
		}
		if refImageCount > 0 && refPrice > 0 {
			if freeRefs > 0 {
				rule += fmt.Sprintf(" · 参考图 %d 张（免 %d 张，计费 %d 张 × ¥%.2f/张）", refImageCount, min(refImageCount, freeRefs), billableRefs, refPrice)
			} else {
				rule += fmt.Sprintf(" · 参考图 %d 张（¥%.2f/张）", refImageCount, refPrice)
			}
		}
		if layer {
			rule += "（完成后按实际图层张数多退少补）"
		} else {
			rule += "（预估费用，以实际结算为准）"
		}

		usage := MediaTaskUsage{
			BillingMode:  spec.BillingMode,
			OutputImages: estOutputs,
			RefImages:    refImageCount,
			Tier1KCount:  tier1KCount,
			Tier2KCount:  tier2KCount,
			Tier3KCount:  tier3KCount,
			Currency:     "CNY",
		}
		return &MediaQuoteResponse{
			Currency:      "CNY",
			EstimatedCost: estimated,
			HoldAmount:    estimated,
			PricingRule:   rule,
		}, usage
	}

	// 普通图片模型（GPT Image / Gemini Image / Nano Banana 等）：严格按支持分辨率（1K/2K/4K/8K）按张计费（CNY）
	count := outputCount
	if count < 1 {
		count = 1
	}
	resTier := normalizeYingzoImageTierKey(rawTierHint)
	if resTier == "" {
		resTier = "1K"
	}
	unitPrice := lookupImageResolutionUnitPrice(pricing, resTier)
	estimated := QuantizeUsageBillingAmount(unitPrice * float64(count))
	rule := fmt.Sprintf("按张计费 · %s（¥%.2f/张）· %d 张（预估费用，以实际结算为准）", resTier, unitPrice, count)
	usage := MediaTaskUsage{
		BillingMode:  "per_image",
		OutputImages: count,
		RefImages:    refImageCount,
		Currency:     "CNY",
	}
	return &MediaQuoteResponse{
		Currency:      "CNY",
		EstimatedCost: estimated,
		HoldAmount:    estimated,
		PricingRule:   rule,
	}, usage
}

// SettleImageActualCost 按任务实际产出张数（含图层每层一张）及 Seedream 免费参考图规则结算实付人民币费用。
func (s *YingzoPricingService) SettleImageActualCost(
	ctx context.Context,
	tier, model string,
	refImageCount int,
	outputs []MediaTaskOutput,
	fallbackWidth, fallbackHeight int,
	rawTierHint string,
) (float64, MediaTaskUsage) {
	cfg := s.GetConfig(ctx)
	t := NormalizeYingzoTier(tier)
	pricing, _ := s.resolveImagePricing(cfg, t, model)

	if refImageCount < 0 {
		refImageCount = 0
	}
	if spec, isBuiltin := GetBuiltinImageModelSpec(model); isBuiltin {
		if spec.BillingMode == ImageBillingModePerRequest {
			resTier := normalizeYingzoImageTierKey(rawTierHint)
			if resTier != "4K" {
				resTier = "1K"
			}
			unitPrice := lookupImageResolutionUnitPrice(pricing, resTier)
			actual := QuantizeUsageBillingAmount(unitPrice)
			tier1KCount := 1
			if resTier == "4K" {
				tier1KCount = 0
			}
			return actual, MediaTaskUsage{
				BillingMode:  ImageBillingModePerRequest,
				OutputImages: 1,
				RefImages:    refImageCount,
				Tier1KCount:  tier1KCount,
				Currency:     "CNY",
			}
		}
		refPrice := spec.RefImagePrice
		if pricing.RefImagePrice != nil {
			refPrice = *pricing.RefImagePrice
		}
		freeRefs := 0
		if pricing.FreeRefImages != nil && *pricing.FreeRefImages > 0 {
			freeRefs = *pricing.FreeRefImages
		}
		billableRefs := refImageCount - freeRefs
		if billableRefs < 0 {
			billableRefs = 0
		}

		var outCost float64
		var tier1KCount, tier2KCount, tier3KCount int
		for _, out := range outputs {
			w, h := out.Width, out.Height
			if w <= 0 || h <= 0 {
				w, h = fallbackWidth, fallbackHeight
			}
			resTier := classifyImageTierByPixels(spec, w*h)
			outCost += lookupImageResolutionUnitPrice(pricing, resTier)
			switch resTier {
			case "1K":
				tier1KCount++
			case "3K":
				tier3KCount++
			default:
				tier2KCount++
			}
		}
		actual := QuantizeUsageBillingAmount(outCost + float64(billableRefs)*refPrice)
		return actual, MediaTaskUsage{
			BillingMode:  spec.BillingMode,
			OutputImages: len(outputs),
			RefImages:    refImageCount,
			Tier1KCount:  tier1KCount,
			Tier2KCount:  tier2KCount,
			Tier3KCount:  tier3KCount,
			Currency:     "CNY",
		}
	}

	outCount := len(outputs)
	if outCount < 1 {
		outCount = 1
	}
	resTier := normalizeYingzoImageTierKey(rawTierHint)
	if resTier == "" {
		resTier = "1K"
	}
	unitPrice := lookupImageResolutionUnitPrice(pricing, resTier)
	actual := QuantizeUsageBillingAmount(unitPrice * float64(outCount))
	return actual, MediaTaskUsage{
		BillingMode:  "per_image",
		OutputImages: outCount,
		RefImages:    refImageCount,
		Currency:     "CNY",
	}
}

func (s *YingzoPricingService) resolveVideoResolutionPrice(cfg YingzoPricingConfig, tier, model, resolution string) YingzoVideoTierPrice {
	t := NormalizeYingzoTier(tier)
	key := canonicalYingzoVideoModelKey(model)
	res := NormalizeVideoResolution(resolution, "720p")
	defaults := defaultYingzoTierPricingConfig()

	lookupIn := func(m map[string]YingzoVideoModelPricing) (YingzoVideoTierPrice, bool) {
		vid, ok := m[key]
		if !ok || len(vid.ResolutionPrices) == 0 {
			return YingzoVideoTierPrice{}, false
		}
		if p, exists := vid.ResolutionPrices[res]; exists {
			return p, true
		}
		return YingzoVideoTierPrice{}, false
	}

	if p, ok := lookupIn(cfg.Tiers[t].Videos); ok {
		return p
	}
	if t != YingzoTierDefault {
		if p, ok := lookupIn(cfg.Tiers[YingzoTierDefault].Videos); ok {
			return p
		}
	}
	if p, ok := lookupIn(defaults.Videos); ok {
		return p
	}
	// 同模型其他分辨率就近兜底
	for _, fallbackRes := range []string{"720p", "1080p", "480p", "4k"} {
		if vid, ok := cfg.Tiers[t].Videos[key]; ok {
			if p, exists := vid.ResolutionPrices[fallbackRes]; exists {
				return p
			}
		}
		if vid, ok := cfg.Tiers[YingzoTierDefault].Videos[key]; ok {
			if p, exists := vid.ResolutionPrices[fallbackRes]; exists {
				return p
			}
		}
		if vid, ok := defaults.Videos[key]; ok {
			if p, exists := vid.ResolutionPrices[fallbackRes]; exists {
				return p
			}
		}
	}
	return YingzoVideoTierPrice{WithoutVideoRef: 1.00, WithVideoRef: 0.70}
}

func normalizeYingzoVideoBillingMode(modelID, raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case VideoBillingModePerRequest:
		if SupportsVideoPerRequestBilling(modelID) {
			return VideoBillingModePerRequest
		}
		return VideoBillingModePerSecond
	case VideoBillingModePerSecond:
		return VideoBillingModePerSecond
	default:
		return ""
	}
}

func (s *YingzoPricingService) resolveVideoBillingMode(cfg YingzoPricingConfig, tier, model string) string {
	key := canonicalYingzoVideoModelKey(model)
	if !SupportsVideoPerRequestBilling(key) {
		return VideoBillingModePerSecond
	}
	t := NormalizeYingzoTier(tier)
	if vid, ok := cfg.Tiers[t].Videos[key]; ok {
		if m := normalizeYingzoVideoBillingMode(key, vid.BillingMode); m != "" {
			return m
		}
	}
	if t != YingzoTierDefault {
		if vid, ok := cfg.Tiers[YingzoTierDefault].Videos[key]; ok {
			if m := normalizeYingzoVideoBillingMode(key, vid.BillingMode); m != "" {
				return m
			}
		}
	}
	return VideoBillingModePerSecond
}

// QuoteVideo 按生效等级与计费方式（按秒或特价模型按次，区分分辨率与有/无视频参考，单位人民币）计算视频预估费用。
// 按秒模式下：有视频参考按「输出秒数 + 四舍五入输入参考视频秒数」（或仅输出时长）× 每秒单价；无视频参考按「输出秒数」× 每秒单价。
// 按次模式下（仅特价模型开启时）：直接按对应分辨率与有/无参考视频的单次固定单价结算，与视频时长无关。
func (s *YingzoPricingService) QuoteVideo(
	ctx context.Context,
	tier, model, resolution string,
	duration int,
	hasRefVideo bool,
	inputVideoDurations []float64,
) (*MediaQuoteResponse, MediaTaskUsage) {
	cfg := s.GetConfig(ctx)
	res := NormalizeVideoResolution(resolution, "720p")
	outputDurationOnly := false
	if spec, ok := GetBuiltinVideoModelSpec(model); ok {
		outputDurationOnly = spec.OutputDurationOnlyBilling
		res = NormalizeVideoResolution(resolution, spec.DefaultResolution)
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
	} else if duration <= 0 {
		duration = 5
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
	refRounded := int(math.Round(inputVideoSum))

	priceTier := s.resolveVideoResolutionPrice(cfg, tier, model, res)
	billingMode := s.resolveVideoBillingMode(cfg, tier, model)
	resLabel := formatVideoResolutionLabel(res)

	if billingMode == VideoBillingModePerRequest {
		unitPrice := priceTier.WithoutVideoRef
		refLabel := "无参考视频"
		if hasRefVideo {
			unitPrice = priceTier.WithVideoRef
			refLabel = "含参考视频"
		}
		estimated := QuantizeUsageBillingAmount(unitPrice)
		priceStr := formatVideoUnitPrice(unitPrice)
		rule := fmt.Sprintf("按次计费（%s，%s）：¥%s/次", resLabel, refLabel, priceStr)
		usage := MediaTaskUsage{
			BillingMode:       VideoBillingModePerRequest,
			DurationSeconds:   duration,
			InputVideoSeconds: math.Round(inputVideoSum*100) / 100,
			BillingSeconds:    0,
			Currency:          "CNY",
		}
		return &MediaQuoteResponse{
			Currency:      "CNY",
			BillingMode:   VideoBillingModePerRequest,
			EstimatedCost: estimated,
			HoldAmount:    estimated,
			PricingRule:   rule,
		}, usage
	}

	unitPrice := priceTier.WithoutVideoRef
	billingSec := duration
	if hasRefVideo {
		unitPrice = priceTier.WithVideoRef
		if !outputDurationOnly {
			billingSec = duration + refRounded
		}
	}
	if billingSec < 1 {
		billingSec = duration
	}
	estimated := QuantizeUsageBillingAmount(float64(billingSec) * unitPrice)

	priceStr := formatVideoUnitPrice(unitPrice)
	var rule string
	if hasRefVideo {
		if outputDurationOnly {
			rule = fmt.Sprintf("按秒计费（%s，含参考视频，仅按输出时长结算）：%d 秒 × ¥%s/秒", resLabel, billingSec, priceStr)
		} else if refRounded > 0 {
			rule = fmt.Sprintf("按秒计费（%s，含参考视频）：输出 %d 秒 + 参考 %d 秒 = %d 秒 × ¥%s/秒", resLabel, duration, refRounded, billingSec, priceStr)
		} else {
			rule = fmt.Sprintf("按秒计费（%s，含参考视频）：%d 秒 × ¥%s/秒", resLabel, billingSec, priceStr)
		}
	} else {
		rule = fmt.Sprintf("按秒计费（%s，无参考视频）：%d 秒 × ¥%s/秒", resLabel, billingSec, priceStr)
	}

	usage := MediaTaskUsage{
		BillingMode:       VideoBillingModePerSecond,
		DurationSeconds:   duration,
		InputVideoSeconds: math.Round(inputVideoSum*100) / 100,
		BillingSeconds:    billingSec,
		Currency:          "CNY",
	}
	return &MediaQuoteResponse{
		Currency:      "CNY",
		BillingMode:   VideoBillingModePerSecond,
		EstimatedCost: estimated,
		HoldAmount:    estimated,
		PricingRule:   rule,
	}, usage
}

// SettleVideoActualCost 视频任务完成后按实际输出秒数与输入参考视频秒数结算人民币实付费用。
func (s *YingzoPricingService) SettleVideoActualCost(
	ctx context.Context,
	tier, model, resolution string,
	actualDuration int,
	hasRefVideo bool,
	inputVideoSeconds float64,
	upstreamUsage *MediaTaskUsage,
) (float64, MediaTaskUsage) {
	dur := actualDuration
	if upstreamUsage != nil && upstreamUsage.DurationSeconds > 0 {
		dur = upstreamUsage.DurationSeconds
	}
	if upstreamUsage != nil && upstreamUsage.InputVideoSeconds > 0 {
		inputVideoSeconds = upstreamUsage.InputVideoSeconds
		hasRefVideo = true
	}
	quote, usage := s.QuoteVideo(ctx, tier, model, resolution, dur, hasRefVideo, []float64{inputVideoSeconds})
	return quote.EstimatedCost, usage
}

func yingzoFloat64Ptr(v float64) *float64 {
	return &v
}

func cloneYingzoAudioModelPricing(src YingzoAudioModelPricing) YingzoAudioModelPricing {
	cp := YingzoAudioModelPricing{
		NoVideo:   src.NoVideo,
		WithVideo: src.WithVideo,
	}
	if src.PricePerRequest != nil {
		v := *src.PricePerRequest
		cp.PricePerRequest = &v
	}
	return cp
}

func resolveYingzoAudioBillingMode(model string, pricing YingzoAudioModelPricing) string {
	if spec, ok := GetBuiltinAudioModelSpec(model); ok && spec.BillingMode != "" {
		return spec.BillingMode
	}
	if pricing.PricePerRequest != nil {
		return AudioBillingModePerRequest
	}
	return AudioBillingModePerSecond
}

func (s *YingzoPricingService) resolveAudioModelPrice(cfg YingzoPricingConfig, tier, model string) YingzoAudioModelPricing {
	t := NormalizeYingzoTier(tier)
	key := canonicalYingzoAudioModelKey(model)
	defaults := defaultYingzoTierPricingConfig()
	isPerRequest := IsAudioPerRequestModel(key)

	if aud, ok := cfg.Tiers[t].Audios[key]; ok {
		if !isPerRequest || aud.PricePerRequest != nil {
			return cloneYingzoAudioModelPricing(aud)
		}
	}
	if t != YingzoTierDefault {
		if aud, ok := cfg.Tiers[YingzoTierDefault].Audios[key]; ok {
			if !isPerRequest || aud.PricePerRequest != nil {
				return cloneYingzoAudioModelPricing(aud)
			}
		}
	}
	if aud, ok := defaults.Audios[key]; ok {
		return cloneYingzoAudioModelPricing(aud)
	}
	if isPerRequest {
		if spec, ok := GetBuiltinAudioModelSpec(key); ok {
			return YingzoAudioModelPricing{
				PricePerRequest: yingzoFloat64Ptr(spec.PricePerRequest),
			}
		}
	}
	return YingzoAudioModelPricing{
		NoVideo:   SeedAudio15DefaultNoVideoPrice,
		WithVideo: SeedAudio15DefaultWithVideoPrice,
	}
}

// QuoteAudio 按生效等级与音频模型计费模式（per_request 按次 / per_second 按秒两档）预估费用与预冻结额度。
func (s *YingzoPricingService) QuoteAudio(
	ctx context.Context,
	tier, model, scenario string,
	promptChars int,
	hasRefVideo bool,
	inputVideoDurations []float64,
) (*MediaQuoteResponse, MediaTaskUsage) {
	cfg := s.GetConfig(ctx)
	priceTier := s.resolveAudioModelPrice(cfg, tier, model)
	if resolveYingzoAudioBillingMode(model, priceTier) == AudioBillingModePerRequest {
		unitPrice := 0.0
		if priceTier.PricePerRequest != nil {
			unitPrice = *priceTier.PricePerRequest
		}
		estimated := QuantizeUsageBillingAmount(unitPrice)
		usage := MediaTaskUsage{
			BillingMode: AudioBillingModePerRequest,
			AudioCount:  1,
			Currency:    "CNY",
		}
		return &MediaQuoteResponse{
			Currency:      "CNY",
			EstimatedCost: estimated,
			HoldAmount:    estimated,
			PricingRule:   fmt.Sprintf("按次计费：¥%.2f/次", estimated),
		}, usage
	}

	unitPrice := priceTier.NoVideo
	tierLabel := "无参考视频"
	if hasRefVideo {
		unitPrice = priceTier.WithVideo
		tierLabel = "含参考视频"
	}
	estSeconds := EstimateAudioDurationSeconds(scenario, promptChars, hasRefVideo, inputVideoDurations)
	estimated := QuantizeUsageBillingAmount(float64(estSeconds) * unitPrice)
	rule := fmt.Sprintf("按秒计费（%s）：预估 %d 秒 × ¥%.2f/秒（完成后按实际输出整秒多退少补）", tierLabel, estSeconds, unitPrice)

	usage := MediaTaskUsage{
		BillingMode:     AudioBillingModePerSecond,
		DurationSeconds: estSeconds,
		BillingSeconds:  estSeconds,
		AudioCount:      1,
		Currency:        "CNY",
	}
	return &MediaQuoteResponse{
		Currency:      "CNY",
		EstimatedCost: estimated,
		HoldAmount:    estimated,
		PricingRule:   rule,
	}, usage
}

// SettleAudioActualCost 音频任务完成后按模型计费模式结算实付费用：
// per_request 模型按单次固定价结算；per_second 模型严格按实际输出向上取整整秒多退少补。
func (s *YingzoPricingService) SettleAudioActualCost(
	ctx context.Context,
	tier, model string,
	hasRefVideo bool,
	outputDuration float64,
	upstreamUsage *MediaTaskUsage,
	fallbackSeconds int,
) (float64, MediaTaskUsage) {
	cfg := s.GetConfig(ctx)
	priceTier := s.resolveAudioModelPrice(cfg, tier, model)
	rawOutputDur := outputDuration
	audioCount := 1
	if upstreamUsage != nil {
		if upstreamUsage.OutputAudioDuration > 0 {
			rawOutputDur = upstreamUsage.OutputAudioDuration
		}
		if upstreamUsage.AudioCount > 0 {
			audioCount = upstreamUsage.AudioCount
		}
	}
	if resolveYingzoAudioBillingMode(model, priceTier) == AudioBillingModePerRequest {
		unitPrice := 0.0
		if priceTier.PricePerRequest != nil {
			unitPrice = *priceTier.PricePerRequest
		}
		actual := QuantizeUsageBillingAmount(unitPrice)
		return actual, MediaTaskUsage{
			BillingMode:         AudioBillingModePerRequest,
			OutputAudioDuration: math.Round(rawOutputDur*100) / 100,
			AudioCount:          audioCount,
			Currency:            "CNY",
		}
	}

	unitPrice := priceTier.NoVideo
	if hasRefVideo {
		unitPrice = priceTier.WithVideo
	}
	billingSec := ResolveAudioBillingSeconds(outputDuration, upstreamUsage, fallbackSeconds)
	actual := QuantizeUsageBillingAmount(float64(billingSec) * unitPrice)
	return actual, MediaTaskUsage{
		BillingMode:         AudioBillingModePerSecond,
		DurationSeconds:     billingSec,
		OutputAudioDuration: math.Round(rawOutputDur*100) / 100,
		BillingSeconds:      billingSec,
		AudioCount:          audioCount,
		Currency:            "CNY",
	}
}

// BuildAudioPricingSummary 生成供客户端模型列表展示的人民币音频计费摘要（按次或按秒两档）。
func (s *YingzoPricingService) BuildAudioPricingSummary(ctx context.Context, tier, modelID string) string {
	cfg := s.GetConfig(ctx)
	p := s.resolveAudioModelPrice(cfg, tier, modelID)
	if resolveYingzoAudioBillingMode(modelID, p) == AudioBillingModePerRequest {
		unitPrice := 0.0
		if p.PricePerRequest != nil {
			unitPrice = *p.PricePerRequest
		}
		return fmt.Sprintf("¥%.2f/次", unitPrice)
	}
	if math.Abs(p.NoVideo-p.WithVideo) < 0.0001 {
		return fmt.Sprintf("¥%.2f/秒", p.NoVideo)
	}
	return fmt.Sprintf("无参考视频: ¥%.2f/秒 · 含参考视频: ¥%.2f/秒", p.NoVideo, p.WithVideo)
}

// ResolveLLMChannelPricePerM 返回指定 LLM 模型在 yingzo 分组的渠道官方原价（元 / 百万 Token）。
func (s *YingzoPricingService) ResolveLLMChannelPricePerM(
	ctx context.Context,
	yingzoGroup *Group,
	modelID string,
) (inputPerM, outputPerM, cacheReadPerM, cacheWritePerM *float64, source string, hasExplicitChannel bool) {
	if s == nil || s.pricingResolver == nil {
		return nil, nil, nil, nil, "", false
	}
	var groupID *int64
	if yingzoGroup != nil && yingzoGroup.ID > 0 {
		id := yingzoGroup.ID
		groupID = &id
	}
	resolved := s.pricingResolver.Resolve(ctx, PricingInput{
		Model:   modelID,
		GroupID: groupID,
		Group:   yingzoGroup,
	})
	if resolved == nil {
		return nil, nil, nil, nil, "", false
	}
	source = resolved.Source
	hasExplicitChannel = resolved.Source == PricingSourceChannel || resolved.Source == PricingSourceGroup

	toPtr := func(perToken float64) *float64 {
		v := math.Round(perToken*1_000_000*1_000_000) / 1_000_000
		return &v
	}

	if resolved.BasePricing != nil {
		inputPerM = toPtr(resolved.BasePricing.InputPricePerToken)
		outputPerM = toPtr(resolved.BasePricing.OutputPricePerToken)
		if resolved.BasePricing.CacheReadPricePerToken > 0 {
			cacheReadPerM = toPtr(resolved.BasePricing.CacheReadPricePerToken)
		}
		if resolved.BasePricing.CacheCreationPricePerToken > 0 {
			cacheWritePerM = toPtr(resolved.BasePricing.CacheCreationPricePerToken)
		}
	}
	if len(resolved.Intervals) > 0 {
		iv := resolved.Intervals[0]
		if iv.InputPrice != nil {
			inputPerM = toPtr(*iv.InputPrice)
		}
		if iv.OutputPrice != nil {
			outputPerM = toPtr(*iv.OutputPrice)
		}
		if iv.CacheReadPrice != nil {
			cacheReadPerM = toPtr(*iv.CacheReadPrice)
		}
		if iv.CacheWritePrice != nil {
			cacheWritePerM = toPtr(*iv.CacheWritePrice)
		}
	}
	return inputPerM, outputPerM, cacheReadPerM, cacheWritePerM, source, hasExplicitChannel
}

// BuildImagePricingSummary 生成供客户端模型列表展示的人民币图片计费摘要。
func (s *YingzoPricingService) BuildImagePricingSummary(ctx context.Context, tier, modelID string, allowedSizes []string) string {
	cfg := s.GetConfig(ctx)
	pricing, _ := s.resolveImagePricing(cfg, tier, modelID)
	if canonicalYingzoImageModelKey(modelID) == ImageModelMidjourneyV9 {
		p1k := lookupImageResolutionUnitPrice(pricing, "1K")
		p4k := lookupImageResolutionUnitPrice(pricing, "4K")
		return fmt.Sprintf("四宫格生图(1K): ¥%.2f/次 · 选图放大(4K): ¥%.2f/次", p1k, p4k)
	}
	sizes := allowedSizes
	if len(sizes) == 0 {
		if spec, ok := GetBuiltinImageModelSpec(modelID); ok {
			sizes = spec.Resolutions
		} else {
			sizes = []string{"1K", "2K", "4K"}
		}
	}
	seenTier := make(map[string]struct{}, 4)
	parts := make([]string, 0, 5)
	for _, raw := range sizes {
		k := normalizeYingzoImageTierKey(raw)
		if k == "" {
			continue
		}
		if _, dup := seenTier[k]; dup {
			continue
		}
		seenTier[k] = struct{}{}
		price := lookupImageResolutionUnitPrice(pricing, k)
		label := k
		if k == "1K" && IsBuiltinImageModel(modelID) {
			label = "1K/1.5K"
		}
		parts = append(parts, fmt.Sprintf("%s: ¥%.2f/张", label, price))
	}
	if spec, isBuiltin := GetBuiltinImageModelSpec(modelID); isBuiltin {
		refPrice := spec.RefImagePrice
		if pricing.RefImagePrice != nil {
			refPrice = *pricing.RefImagePrice
		}
		freeRefs := 0
		if pricing.FreeRefImages != nil && *pricing.FreeRefImages > 0 {
			freeRefs = *pricing.FreeRefImages
		}
		if refPrice > 0 {
			if freeRefs > 0 {
				parts = append(parts, fmt.Sprintf("参考图前%d张免费，超额¥%.2f/张", freeRefs, refPrice))
			} else {
				parts = append(parts, fmt.Sprintf("参考图: ¥%.2f/张", refPrice))
			}
		}
		if spec.SupportsLayer {
			parts = append(parts, "图层拆解按生成图层张数计费")
		}
	}
	return strings.Join(parts, " · ")
}

// BuildVideoPricingSummary 生成供客户端模型列表展示的人民币视频计费摘要（按秒或特价按次）。
func (s *YingzoPricingService) BuildVideoPricingSummary(ctx context.Context, tier, modelID string, resolutions []string) string {
	cfg := s.GetConfig(ctx)
	resList := resolutions
	if len(resList) == 0 {
		if spec, ok := GetBuiltinVideoModelSpec(modelID); ok {
			resList = spec.Resolutions
		} else {
			resList = []string{"720p"}
		}
	}
	unitSuffix := "/秒"
	if s.resolveVideoBillingMode(cfg, tier, modelID) == VideoBillingModePerRequest {
		unitSuffix = "/次"
	}
	parts := make([]string, 0, len(resList))
	for _, r := range resList {
		nr := NormalizeVideoResolution(r, "")
		if nr == "" {
			continue
		}
		p := s.resolveVideoResolutionPrice(cfg, tier, modelID, nr)
		label := formatVideoResolutionLabel(nr)
		if math.Abs(p.WithoutVideoRef-p.WithVideoRef) < 0.0001 {
			parts = append(parts, fmt.Sprintf("%s: ¥%s%s", label, formatVideoUnitPrice(p.WithoutVideoRef), unitSuffix))
		} else {
			parts = append(parts, fmt.Sprintf("%s: 无参考¥%s%s / 有参考¥%s%s", label, formatVideoUnitPrice(p.WithoutVideoRef), unitSuffix, formatVideoUnitPrice(p.WithVideoRef), unitSuffix))
		}
	}
	return strings.Join(parts, " · ")
}

// GetAdminCatalogAndConfig 聚合管理端模型价格配置页所需的全量模型目录、渠道官方原价与三档配置。
func (s *YingzoPricingService) GetAdminCatalogAndConfig(ctx context.Context) (*YingzoAdminPricingResponse, error) {
	cfg := s.GetConfig(ctx)
	yingzoGroup := FindActiveYingzoCompositeGroup(ctx, s.groupRepo)

	// 1) 聚合 LLM 列表（yingzo 分组活跃账号文本模型 + 渠道定价模型 + 已配置倍率模型）
	llmSeen := make(map[string]YingzoAdminLLMModelItem)
	addLLM := func(rawID, platform string) {
		id := strings.TrimSpace(rawID)
		if id == "" || id == "*" || isAccountImageGenerationModel(id) {
			return
		}
		lower := strings.ToLower(id)
		if existing, dup := llmSeen[lower]; dup {
			if existing.Platform == "" && platform != "" {
				existing.Platform = platform
				llmSeen[lower] = existing
			}
			return
		}
		inM, outM, crM, cwM, src, explicit := s.ResolveLLMChannelPricePerM(ctx, yingzoGroup, id)
		llmSeen[lower] = YingzoAdminLLMModelItem{
			ID:                      id,
			Label:                   lookupFriendlyModelLabel(id),
			Platform:                platform,
			ChannelInputPricePerM:   inM,
			ChannelOutputPricePerM:  outM,
			ChannelCacheReadPerM:    crM,
			ChannelCacheWritePerM:   cwM,
			PricingSource:           src,
			HasExplicitChannelPrice: explicit,
		}
	}

	// 聚合图片模型列表
	imageSeen := make(map[string]YingzoAdminImageModelItem)
	addImage := func(id, label string, resolutions []string, supportsRef, supportsLayer bool) {
		key := canonicalYingzoImageModelKey(id)
		if key == "" || key == "*" {
			return
		}
		normRes := normalizeAdminImageResolutions(resolutions, supportsLayer)
		if existing, dup := imageSeen[key]; dup {
			existing.Resolutions = unionOrderedStrings(existing.Resolutions, normRes, []string{"1K", "2K", "3K", "4K", "8K"})
			if supportsRef {
				existing.SupportsRefPricing = true
			}
			if supportsLayer {
				existing.SupportsLayer = true
			}
			imageSeen[key] = existing
			return
		}
		if label == "" {
			label = lookupFriendlyModelLabel(key)
		}
		imageSeen[key] = YingzoAdminImageModelItem{
			ID:                 key,
			Label:              label,
			Resolutions:        normRes,
			SupportsRefPricing: supportsRef,
			SupportsLayer:      supportsLayer,
		}
	}

	// 先置入内置图片模型（Seedream 5.5、Muse Image 2.0、Midjourney V9 等）
	for _, spec := range ListBuiltinImageModelSpecs() {
		resolutions := spec.Resolutions
		if spec.ID == ImageModelMidjourneyV9 {
			resolutions = []string{"1K", "4K"}
		}
		addImage(spec.ID, spec.Label, resolutions, spec.RefImagePrice > 0, spec.SupportsLayer)
	}

	if s.accountRepo != nil {
		var accounts []Account
		var err error
		if yingzoGroup != nil && yingzoGroup.ID > 0 {
			accounts, err = s.accountRepo.ListByGroup(ctx, yingzoGroup.ID)
		} else {
			accounts, err = s.accountRepo.ListActive(ctx)
		}
		if err == nil {
			for i := range accounts {
				acc := accounts[i]
				if !acc.IsActive() {
					continue
				}
				tiers := acc.OpenAIImageSizeTiers()
				for _, m := range extractCatalogModelIDsForAccount(&acc) {
					if isAccountImageGenerationModel(m) {
						res := tiers
						if len(res) == 0 {
							res = []string{"1K", "2K", "4K"}
						}
						addImage(m, lookupFriendlyModelLabel(m), res, false, false)
					} else {
						addLLM(m, acc.Platform)
					}
				}
			}
		}
	}

	if s.channelService != nil && yingzoGroup != nil && yingzoGroup.ID > 0 {
		if ch, err := s.channelService.GetChannelForGroup(ctx, yingzoGroup.ID); err == nil && ch != nil {
			for _, mp := range ch.ModelPricing {
				if mp.BillingMode == BillingModeImage || mp.BillingMode == BillingModeVideo {
					continue
				}
				for _, m := range mp.Models {
					if !strings.Contains(m, "*") {
						addLLM(m, mp.Platform)
					}
				}
			}
		}
	}
	s.collectClientLLMAdminModels(ctx, addLLM)

	builtinImageFlags := func(modelID string) (supportsRef bool, supportsLayer bool, defaultRes []string) {
		if spec, ok := GetBuiltinImageModelSpec(modelID); ok {
			res := spec.Resolutions
			if spec.ID == ImageModelMidjourneyV9 {
				res = []string{"1K", "4K"}
			}
			return spec.RefImagePrice > 0, spec.SupportsLayer, res
		}
		return false, false, nil
	}

	if s.mediaAccountSvc != nil {
		if activeImgs, err := s.mediaAccountSvc.ListActiveCatalogImageModels(ctx); err == nil {
			for _, im := range activeImgs {
				supportsRef, supportsLayer, _ := builtinImageFlags(im.ID)
				addImage(im.ID, im.Label, im.ImageSizes, supportsRef, supportsLayer)
			}
		}
	}

	// 将已保存在配置里的自定义模型也纳入列表
	for _, tier := range orderedYingzoTiers {
		tc := cfg.Tiers[tier]
		for m := range tc.LLM.ModelMultipliers {
			addLLM(m, "")
		}
		for m, img := range tc.Images {
			if m == "*" {
				continue
			}
			resList := make([]string, 0, len(img.ResolutionPrices))
			for r := range img.ResolutionPrices {
				resList = append(resList, r)
			}
			supportsRef, supportsLayer, defRes := builtinImageFlags(m)
			if len(resList) == 0 {
				resList = defRes
			}
			addImage(m, lookupFriendlyModelLabel(m), resList, supportsRef, supportsLayer)
		}
	}
	// 将已关闭的模型同样保留在管理端目录中，便于管理员随时重新开启
	for _, m := range cfg.DisabledModels.LLM {
		addLLM(m, "")
	}
	for _, m := range cfg.DisabledModels.Images {
		supportsRef, supportsLayer, defRes := builtinImageFlags(m)
		addImage(m, lookupFriendlyModelLabel(m), defRes, supportsRef, supportsLayer)
	}

	// 2) 聚合视频模型列表
	videoSeen := make(map[string]YingzoAdminVideoModelItem)
	addVideo := func(id, label string, resolutions []string) {
		key := canonicalYingzoVideoModelKey(id)
		if key == "" {
			return
		}
		normRes := unionOrderedStrings(nil, resolutions, []string{"480p", "720p", "1080p", "4k"})
		if len(normRes) == 0 {
			normRes = []string{"480p", "720p", "1080p"}
		}
		if existing, dup := videoSeen[key]; dup {
			existing.Resolutions = unionOrderedStrings(existing.Resolutions, normRes, []string{"480p", "720p", "1080p", "4k"})
			videoSeen[key] = existing
			return
		}
		if label == "" {
			label = lookupFriendlyModelLabel(key)
		}
		outputOnly := false
		if spec, ok := GetBuiltinVideoModelSpec(key); ok {
			outputOnly = spec.OutputDurationOnlyBilling
		}
		videoSeen[key] = YingzoAdminVideoModelItem{
			ID:                        key,
			Label:                     label,
			Resolutions:               normRes,
			OutputDurationOnlyBilling: outputOnly,
			SupportsPerRequestBilling: SupportsVideoPerRequestBilling(key),
		}
	}
	for _, spec := range ListBuiltinVideoModelSpecs() {
		addVideo(spec.ID, spec.Label, spec.Resolutions)
	}
	if s.mediaAccountSvc != nil {
		if activeVids, err := s.mediaAccountSvc.ListActiveCatalogVideoModels(ctx); err == nil {
			for _, vm := range activeVids {
				var res []string
				for _, rule := range vm.DurationResolutionMap {
					res = append(res, rule.Resolution...)
				}
				addVideo(vm.ID, vm.Label, res)
			}
		}
	}
	for _, tier := range orderedYingzoTiers {
		for m, vid := range cfg.Tiers[tier].Videos {
			res := make([]string, 0, len(vid.ResolutionPrices))
			for r := range vid.ResolutionPrices {
				res = append(res, r)
			}
			addVideo(m, m, res)
		}
	}
	for _, m := range cfg.DisabledModels.Videos {
		addVideo(m, m, nil)
	}

	// 3) 聚合音频模型列表
	audioSeen := make(map[string]YingzoAdminAudioModelItem)
	addAudio := func(id, label, billingMode string, scenarios []string, voiceCount int, supportsVoiceDesign, supportsMusicGeneration bool) {
		key := canonicalYingzoAudioModelKey(id)
		if key == "" {
			return
		}
		if billingMode == "" {
			if spec, ok := GetBuiltinAudioModelSpec(key); ok && spec.BillingMode != "" {
				billingMode = spec.BillingMode
			} else if p, ok := cfg.Tiers[YingzoTierDefault].Audios[key]; ok && p.PricePerRequest != nil {
				billingMode = AudioBillingModePerRequest
			} else {
				billingMode = AudioBillingModePerSecond
			}
		}
		if existing, dup := audioSeen[key]; dup {
			if existing.BillingMode == "" && billingMode != "" {
				existing.BillingMode = billingMode
			}
			if len(existing.Scenarios) == 0 && len(scenarios) > 0 {
				existing.Scenarios = copyVideoStrings(scenarios)
			}
			if existing.VoiceCount == 0 && voiceCount > 0 {
				existing.VoiceCount = voiceCount
			}
			if supportsVoiceDesign {
				existing.SupportsVoiceDesign = true
			}
			if supportsMusicGeneration {
				existing.SupportsMusicGeneration = true
			}
			audioSeen[key] = existing
			return
		}
		if label == "" {
			label = lookupFriendlyModelLabel(key)
		}
		audioSeen[key] = YingzoAdminAudioModelItem{
			ID:                      key,
			Label:                   label,
			BillingMode:             billingMode,
			Scenarios:               copyVideoStrings(scenarios),
			VoiceCount:              voiceCount,
			SupportsVoiceDesign:     supportsVoiceDesign,
			SupportsMusicGeneration: supportsMusicGeneration,
		}
	}
	for _, spec := range ListBuiltinAudioModelSpecs() {
		addAudio(spec.ID, spec.Label, spec.BillingMode, spec.Scenarios, len(spec.Voices), spec.SupportsVoiceDesign, spec.SupportsMusicGeneration)
	}
	if s.mediaAccountSvc != nil {
		if activeAuds, err := s.mediaAccountSvc.ListActiveCatalogAudioModels(ctx); err == nil {
			for _, am := range activeAuds {
				bm := ""
				if am.SupportsMusicGeneration {
					bm = AudioBillingModePerRequest
				}
				addAudio(am.ID, am.Label, bm, am.Scenarios, len(am.Voices), am.SupportsVoiceDesign, am.SupportsMusicGeneration)
			}
		}
	}
	for _, tier := range orderedYingzoTiers {
		for m, aud := range cfg.Tiers[tier].Audios {
			bm := ""
			if aud.PricePerRequest != nil {
				bm = AudioBillingModePerRequest
			}
			addAudio(m, lookupFriendlyModelLabel(m), bm, nil, 0, false, IsMusicAudioModel(m))
		}
	}
	for _, m := range cfg.DisabledModels.Audios {
		addAudio(m, lookupFriendlyModelLabel(m), "", nil, 0, false, IsMusicAudioModel(m))
	}

	llmList := make([]YingzoAdminLLMModelItem, 0, len(llmSeen))
	for _, item := range llmSeen {
		llmList = append(llmList, item)
	}
	sort.Slice(llmList, func(i, j int) bool { return strings.ToLower(llmList[i].ID) < strings.ToLower(llmList[j].ID) })

	imgList := make([]YingzoAdminImageModelItem, 0, len(imageSeen))
	for _, item := range imageSeen {
		imgList = append(imgList, item)
	}
	builtinImageOrder := make(map[string]int, len(builtinImageModelSpecs))
	for idx, spec := range builtinImageModelSpecs {
		builtinImageOrder[spec.ID] = idx
	}
	sort.Slice(imgList, func(i, j int) bool {
		oi, oki := builtinImageOrder[imgList[i].ID]
		oj, okj := builtinImageOrder[imgList[j].ID]
		if oki && okj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return imgList[i].ID < imgList[j].ID
	})

	vidList := make([]YingzoAdminVideoModelItem, 0, len(videoSeen))
	builtinOrder := make(map[string]int, len(builtinVideoModelSpecs))
	for idx, spec := range builtinVideoModelSpecs {
		builtinOrder[spec.ID] = idx
	}
	for _, item := range videoSeen {
		vidList = append(vidList, item)
	}
	sort.Slice(vidList, func(i, j int) bool {
		oi, oki := builtinOrder[vidList[i].ID]
		oj, okj := builtinOrder[vidList[j].ID]
		if oki && okj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return vidList[i].ID < vidList[j].ID
	})

	audList := make([]YingzoAdminAudioModelItem, 0, len(audioSeen))
	builtinAudioOrder := make(map[string]int, len(builtinAudioModelSpecs))
	for idx, spec := range builtinAudioModelSpecs {
		builtinAudioOrder[spec.ID] = idx
	}
	for _, item := range audioSeen {
		audList = append(audList, item)
	}
	sort.Slice(audList, func(i, j int) bool {
		oi, oki := builtinAudioOrder[audList[i].ID]
		oj, okj := builtinAudioOrder[audList[j].ID]
		if oki && okj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return audList[i].ID < audList[j].ID
	})

	yID, vID, svID := s.loadTierGroupIDs(ctx)
	tierGroups := []YingzoTierGroupMeta{
		{Tier: YingzoTierDefault, GroupID: yID, Name: YingzoTierDefault},
		{Tier: YingzoTierVIP, GroupID: vID, Name: YingzoTierVIP},
		{Tier: YingzoTierSVIP, GroupID: svID, Name: YingzoTierSVIP},
	}

	return &YingzoAdminPricingResponse{
		Config:               cfg,
		LLMModels:            llmList,
		ImageModels:          imgList,
		VideoModels:          vidList,
		AudioModels:          audList,
		TierGroups:           tierGroups,
		ClientAPIKeyStatuses: s.EvaluateAllClientAPIKeyGroupStatuses(ctx, cfg, false),
	}, nil
}

func normalizeAdminImageResolutions(raw []string, isSeedream bool) []string {
	out := make([]string, 0, 4)
	seen := make(map[string]struct{}, 4)
	for _, r := range raw {
		k := normalizeYingzoImageTierKey(r)
		if k == "" {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	if len(out) == 0 {
		if isSeedream {
			return []string{"1K", "2K", "3K"}
		}
		return []string{"1K", "2K", "4K"}
	}
	return unionOrderedStrings(nil, out, []string{"1K", "2K", "3K", "4K", "8K"})
}

func unionOrderedStrings(base, extra, order []string) []string {
	set := make(map[string]struct{}, len(base)+len(extra))
	for _, item := range base {
		if item != "" {
			set[strings.ToLower(item)] = struct{}{}
		}
	}
	for _, item := range extra {
		if item != "" {
			set[strings.ToLower(item)] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for _, canonical := range order {
		if _, ok := set[strings.ToLower(canonical)]; ok {
			out = append(out, canonical)
		}
	}
	return out
}
