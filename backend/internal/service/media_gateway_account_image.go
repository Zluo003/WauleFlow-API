package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

const (
	accountImageDefaultUnitPriceUSD = 0.04
	accountImageDefaultSize         = "1024x1024"
	accountImageUpstreamTimeout     = 300 * time.Second

	openAIImageMaxEdgePixels  = 3840
	openAIImageMaxTotalPixels = 8_294_400 // 3840 * 2160
)

var (
	openaiDefaultDisplayNames = func() map[string]string {
		m := make(map[string]string, len(openai.DefaultModels))
		for _, item := range openai.DefaultModels {
			id := strings.ToLower(strings.TrimSpace(item.ID))
			if id != "" && strings.TrimSpace(item.DisplayName) != "" {
				m[id] = strings.TrimSpace(item.DisplayName)
			}
		}
		return m
	}()

	accountImageSizes  = []string{"1024x1024", "1536x1024", "1024x1536"}
	accountImageRatios = []string{"1:1", "3:2", "2:3"}

	gptImage25Sizes  = []string{"1K", "2K", "4K"}
	gptImage25Ratios = []string{
		"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3",
		"4:5", "5:4", "21:9", "2:1", "1:2", "3:1", "1:3",
	}

	googleImageRatios = []string{
		"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3",
		"4:5", "5:4", "21:9", "4:1", "1:4", "8:1", "1:8",
	}
	googleImage3ProSizes  = []string{"1K", "2K", "4K"}
	nanoBanana3ImageSizes = []string{"1K", "2K", "4K", "8K"}

	// OpenAI / GPT-Image 2.5 & 2.6 精确 (1K/2K/4K + 14 比例) -> WxH 像素映射表：
	// 全表两边均为 16 的整数倍、单边 <= 3840、总像素 <= 8,294,400，且严格落入 ClassifyImageBillingTier：
	// 1K: maxEdge <= 1024；2K: 1024 < maxEdge <= 2048；4K: 2048 < maxEdge <= 3840。
	openAIImagePresetResolutionMap = map[string]map[string]imageDimensions{
		"1K": {
			"1:1":  {1024, 1024},
			"16:9": {1024, 576},
			"9:16": {576, 1024},
			"3:2":  {1008, 672},
			"2:3":  {672, 1008},
			"4:3":  {1024, 768},
			"3:4":  {768, 1024},
			"4:5":  {768, 960},
			"5:4":  {960, 768},
			"21:9": {1008, 432},
			"2:1":  {1024, 512},
			"1:2":  {512, 1024},
			"3:1":  {1008, 336},
			"1:3":  {336, 1008},
		},
		"2K": {
			"1:1":  {2048, 2048},
			"16:9": {2048, 1152},
			"9:16": {1152, 2048},
			"3:2":  {2016, 1344},
			"2:3":  {1344, 2016},
			"4:3":  {2048, 1536},
			"3:4":  {1536, 2048},
			"4:5":  {1600, 2000},
			"5:4":  {2000, 1600},
			"21:9": {2016, 864},
			"2:1":  {2048, 1024},
			"1:2":  {1024, 2048},
			"3:1":  {2016, 672},
			"1:3":  {672, 2016},
		},
		"4K": {
			"1:1":  {2880, 2880},
			"16:9": {3840, 2160},
			"9:16": {2160, 3840},
			"3:2":  {3504, 2336},
			"2:3":  {2336, 3504},
			"4:3":  {3312, 2480},
			"3:4":  {2480, 3312},
			"4:5":  {2560, 3200},
			"5:4":  {3200, 2560},
			"21:9": {3808, 1632},
			"2:1":  {3840, 1920},
			"1:2":  {1920, 3840},
			"3:1":  {3840, 1280},
			"1:3":  {1280, 3840},
		},
	}
)

// isAccountImageGenerationModel 识别由通用 accounts 账号承载的生图模型 ID，避免被误分类为纯文本 LLM。
func isAccountImageGenerationModel(modelID string) bool {
	m := strings.ToLower(strings.TrimSpace(modelID))
	if m == "" {
		return false
	}
	if strings.HasPrefix(m, "gpt-image-") ||
		strings.HasPrefix(m, "dall-e-") ||
		strings.HasPrefix(m, "chatgpt-image-") ||
		strings.HasPrefix(m, "grok-imagine") ||
		strings.HasPrefix(m, "grok-2-image") ||
		strings.HasPrefix(m, "imagen-") ||
		strings.HasPrefix(m, "nano-banana") ||
		strings.HasPrefix(m, "nano_banana") ||
		strings.HasPrefix(m, "gemini-nano-banana") ||
		strings.HasPrefix(m, "nanobanana") ||
		strings.HasPrefix(m, "seedream") ||
		strings.HasPrefix(m, "doubao-seedream") {
		return true
	}
	if strings.HasPrefix(m, "gemini-") && strings.Contains(m, "-image") {
		return true
	}
	return false
}

func isGPTImage25Model(modelID string) bool {
	m := strings.ToLower(strings.TrimSpace(modelID))
	return m == "gpt-image-2.5" || strings.HasPrefix(m, "gpt-image-2.5-")
}

func isNanoBanana3Model(modelID string) bool {
	m := strings.ToLower(strings.TrimSpace(modelID))
	return m == "nano-banana-3" || strings.HasPrefix(m, "nano-banana-3-") ||
		m == "gemini-nano-banana-3" || strings.HasPrefix(m, "gemini-nano-banana-3-") ||
		m == "nano_banana_3" || strings.HasPrefix(m, "nano_banana_3_") ||
		m == "nanobanana-3" || strings.HasPrefix(m, "nanobanana-3-")
}

func isGemini3ProOrNanoBanana21Model(modelID string) bool {
	m := strings.ToLower(strings.TrimSpace(modelID))
	if strings.HasPrefix(m, "gemini-3-pro-image") || strings.HasPrefix(m, "gemini-3.1-flash-image") {
		return true
	}
	return m == "nano-banana-2.1" || strings.HasPrefix(m, "nano-banana-2.1-") ||
		m == "gemini-nano-banana-2.1" || strings.HasPrefix(m, "gemini-nano-banana-2.1-") ||
		m == "nano_banana_2_1" || strings.HasPrefix(m, "nano_banana_2_1_") ||
		m == "nano-banana-2-1" || strings.HasPrefix(m, "nano-banana-2-1-") ||
		m == "nanobanana-2.1" || m == "nanobanana-2-1"
}

func filterCatalogImageSizeTiers(defaultSizes, allowedTiers []string) []string {
	if len(allowedTiers) == 0 {
		return copyVideoStrings(defaultSizes)
	}
	allowedSet := make(map[string]struct{}, len(allowedTiers))
	for _, t := range allowedTiers {
		u := strings.ToUpper(strings.TrimSpace(t))
		if u != "" {
			allowedSet[u] = struct{}{}
		}
	}
	out := make([]string, 0, len(defaultSizes))
	for _, sz := range defaultSizes {
		u := strings.ToUpper(strings.TrimSpace(sz))
		if _, ok := allowedSet[u]; ok {
			out = append(out, sz)
			continue
		}
		if tier, ok := ClassifyImageBillingTier(sz); ok {
			if _, okTier := allowedSet[strings.ToUpper(tier)]; okTier {
				out = append(out, sz)
			}
		}
	}
	if len(out) == 0 {
		return copyVideoStrings(defaultSizes)
	}
	return out
}

func buildGPTImageRules(includeComplexity bool) []map[string]any {
	rules := []map[string]any{
		{
			"type":  "select",
			"field": "quality",
			"title": "画质",
			"value": "auto",
			"props": map[string]any{"teleported": false},
			"options": []map[string]any{
				{"label": "自动", "value": "auto"},
				{"label": "低", "value": "low"},
				{"label": "中", "value": "medium"},
				{"label": "高", "value": "high"},
				{"label": "超高", "value": "xhigh"},
				{"label": "极致", "value": "max"},
			},
		},
		{
			"type":  "select",
			"field": "background",
			"title": "背景",
			"value": "auto",
			"props": map[string]any{"teleported": false},
			"options": []map[string]any{
				{"label": "自动", "value": "auto"},
				{"label": "透明背景", "value": "transparent"},
				{"label": "不透明", "value": "opaque"},
			},
		},
		{
			"type":  "select",
			"field": "output_format",
			"title": "输出格式",
			"value": "png",
			"props": map[string]any{"teleported": false},
			"options": []map[string]any{
				{"label": "PNG", "value": "png"},
				{"label": "WebP", "value": "webp"},
				{"label": "JPEG", "value": "jpeg"},
			},
		},
		{
			"type":  "select",
			"field": "input_fidelity",
			"title": "参考图保真度",
			"value": "auto",
			"props": map[string]any{"teleported": false},
			"options": []map[string]any{
				{"label": "自动", "value": "auto"},
				{"label": "高保真", "value": "high"},
				{"label": "低保真", "value": "low"},
			},
		},
	}
	if includeComplexity {
		rules = append(rules, map[string]any{
			"type":  "select",
			"field": "complexity",
			"title": "构图复杂度",
			"value": "auto",
			"props": map[string]any{"teleported": false},
			"options": []map[string]any{
				{"label": "自动", "value": "auto"},
				{"label": "低", "value": "low"},
				{"label": "中", "value": "medium"},
				{"label": "高", "value": "high"},
			},
		})
	}
	return rules
}

// buildAccountImageCatalogModelWithTiers 为 accounts 承载的图片模型构造脱敏 CatalogMediaModel（严格符合 @form-create/element-ui 规范）。
func buildAccountImageCatalogModelWithTiers(modelID string, allowedTiers []string) CatalogMediaModel {
	id := strings.TrimSpace(modelID)

	// 1. Seedream 5.5（含 doubao-seedream-5-5 别名）直接复用内置 Seedream 5.5 完整规格
	if spec, ok := GetBuiltinImageModelSpec(id); ok {
		model := spec.BuildCatalogMediaModel(allowedTiers)
		model.ID = id
		return model
	}

	label := lookupFriendlyModelLabel(id)

	// 2. GPT Image 2.6 系列（继承 2.5 全部能力 + complexity 构图复杂度）
	if isGPTImage26Model(id) {
		return CatalogMediaModel{
			ID:            id,
			Label:         label,
			Modality:      MediaModalityImage,
			SupportsPrice: true,
			ImageSizes:    filterCatalogImageSizeTiers(gptImage25Sizes, allowedTiers),
			ImageRatios:   copyVideoStrings(gptImage25Ratios),
			Mode:          []any{"text", "singleImage", "multiReference"},
			Rules:         buildGPTImageRules(true),
			Description:   label + " 新一代高清图片生成与编辑模型，支持 1K/2K/4K、5 档画质、透明背景与构图复杂度控制",
		}
	}

	// 3. GPT Image 2.5 系列（1K/2K/4K、14 比例、5 档画质、透明背景、输出格式、参考图保真度）
	if isGPTImage25Model(id) {
		return CatalogMediaModel{
			ID:            id,
			Label:         label,
			Modality:      MediaModalityImage,
			SupportsPrice: true,
			ImageSizes:    filterCatalogImageSizeTiers(gptImage25Sizes, allowedTiers),
			ImageRatios:   copyVideoStrings(gptImage25Ratios),
			Mode:          []any{"text", "singleImage", "multiReference"},
			Rules:         buildGPTImageRules(false),
			Description:   label + " 高清图片生成与编辑模型，支持 1K/2K/4K、14 种比例、5 档画质与透明背景",
		}
	}

	// 4. Nano Banana 3 系列（原生支持 1K/2K/4K/8K + Google 官方 14 种比例）
	if isNanoBanana3Model(id) {
		return CatalogMediaModel{
			ID:            id,
			Label:         label,
			Modality:      MediaModalityImage,
			SupportsPrice: true,
			ImageSizes:    filterCatalogImageSizeTiers(nanoBanana3ImageSizes, allowedTiers),
			ImageRatios:   copyVideoStrings(googleImageRatios),
			Mode:          []any{"text", "singleImage", "multiReference"},
			Description:   label + " 超清多模态图像生成模型，原生支持 1K/2K/4K/8K 与 14 种画幅比例",
		}
	}

	// 5. Gemini 3 Pro Image 与 Nano Banana 2.1 / Gemini 3.1 Flash Image 系列（1K/2K/4K + Google 14 比例）
	if isGemini3ProOrNanoBanana21Model(id) {
		return CatalogMediaModel{
			ID:            id,
			Label:         label,
			Modality:      MediaModalityImage,
			SupportsPrice: true,
			ImageSizes:    filterCatalogImageSizeTiers(googleImage3ProSizes, allowedTiers),
			ImageRatios:   copyVideoStrings(googleImageRatios),
			Mode:          []any{"text", "singleImage", "multiReference"},
			Description:   label + " 高清多模态图像生成与编辑模型，支持 1K/2K/4K 与 14 种画幅比例",
		}
	}

	// 6. 其他经典 OpenAI / Grok / Gemini 图片模型
	return CatalogMediaModel{
		ID:            id,
		Label:         label,
		Modality:      MediaModalityImage,
		SupportsPrice: true,
		ImageSizes:    filterCatalogImageSizeTiers(accountImageSizes, allowedTiers),
		ImageRatios:   copyVideoStrings(accountImageRatios),
		Mode:          []any{"text", "singleImage", "multiReference"},
		Rules: []map[string]any{
			{
				"type":  "select",
				"field": "quality",
				"title": "画质",
				"value": "auto",
				"props": map[string]any{
					"teleported": false,
				},
				"options": []map[string]any{
					{"label": "自动", "value": "auto"},
					{"label": "标准", "value": "medium"},
					{"label": "高清", "value": "high"},
					{"label": "极速", "value": "low"},
				},
			},
		},
		Description: label + " 图片生成与编辑模型",
	}
}

func lookupFriendlyModelLabel(modelID string) string {
	trimmed := strings.TrimSpace(modelID)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if name, ok := openaiDefaultDisplayNames[lower]; ok {
		return name
	}
	switch {
	case lower == "gpt-image-2.5":
		return "GPT Image 2.5"
	case strings.HasPrefix(lower, "gpt-image-2.5-"):
		return formatGPTImageVariantLabel("GPT Image 2.5", strings.TrimPrefix(lower, "gpt-image-2.5-"))
	case lower == "gpt-image-2.6":
		return "GPT Image 2.6"
	case strings.HasPrefix(lower, "gpt-image-2.6-"):
		return formatGPTImageVariantLabel("GPT Image 2.6", strings.TrimPrefix(lower, "gpt-image-2.6-"))
	case strings.HasPrefix(lower, "gemini-3-pro-image"):
		return "Gemini 3 Pro Image"
	case strings.HasPrefix(lower, "gemini-3.1-flash-image"):
		return "Gemini 3.1 Flash Image"
	case isNanoBanana3Model(lower):
		return "Nano Banana 3"
	case isGemini3ProOrNanoBanana21Model(lower):
		return "Nano Banana 2.1"
	case lower == "seedream-5.5" || lower == "doubao-seedream-5-5":
		return "Seedream 5.5"
	case lower == "muse-image-2.0" || lower == "muse-image-2" || lower == "muse-image-2-0" || lower == "muse_image_2_0":
		return "Muse Image 2.0"
	case lower == "midjourney-v9" || lower == "mj-v9" || lower == "midjourney_v9":
		return "Midjourney V9"
	case lower == "seed-audio-1.5" || lower == "seed-audio-1-5" || lower == "doubao-seed-audio-1.5":
		return "Seed Audio 1.5"
	case lower == "suno-v6" || lower == "suno_v6":
		return "Suno V6"
	case lower == "suno-v6.1" || lower == "suno-v6-1" || lower == "suno_v6_1":
		return "Suno V6.1"
	case lower == "happywan" || lower == "happy-wan":
		return "HappyWan"
	case lower == "happywan-prime" || lower == "happy-wan-prime" || lower == "happywan_prime":
		return "HappyWan Prime"
	case lower == "happywan-eco" || lower == "happywan_eco" || lower == "happy-wan-eco" || lower == "happywan-lite" || lower == "happywan-special":
		return "HappyWan 特价"
	case lower == "happywan-prime-eco" || lower == "happywan_prime_eco" || lower == "happy-wan-prime-eco" || lower == "happywan-prime-lite" || lower == "happywan-prime-special":
		return "HappyWan Prime 特价"
	case lower == "seedance-2.6-eco" || lower == "seedance-2-6-eco" || lower == "seedance_2_6_eco" || lower == "doubao-seedance-2.6-eco" || lower == "seedance-2.6-lite" || lower == "seedance-2.6-special":
		return "Seedance 2.6 特价"
	case lower == "seedance-2.6-flash-eco" || lower == "seedance-2-6-flash-eco" || lower == "seedance_2_6_flash_eco" || lower == "doubao-seedance-2.6-flash-eco" || lower == "seedance-2.6-flash-lite" || lower == "seedance-2.6-flash-special":
		return "Seedance 2.6 Flash 特价"
	case lower == "magi-2.5-eco" || lower == "magi-2.5" || lower == "magi-2-5" || lower == "magi_2_5" || lower == "magi-2.5-lite" || lower == "magi_2_5_eco" || lower == "sand-magi-2.5":
		return "Magi-2.5 特价"
	case lower == "kling-4.5-preview" || lower == "kling-4.5" || lower == "kling-4-5-preview" || lower == "kling_4_5_preview" || lower == "kling4.5" || lower == "kling4.5-preview":
		return "Kling 4.5 Preview"
	case lower == "kling-4.5-preview-eco" || lower == "kling-4.5-eco" || lower == "kling-4.5-preview-lite" || lower == "kling-4-5-preview-eco" || lower == "kling_4_5_preview_eco" || lower == "kling4.5-eco":
		return "Kling 4.5 Preview 特价"
	}
	// 复用内置默认文本模型元数据中的友好名称
	for _, platform := range []string{PlatformAnthropic, PlatformOpenAI, PlatformGemini} {
		for _, item := range defaultModelsForPlatform(platform) {
			if strings.EqualFold(item.ID, trimmed) && item.Label != "" {
				return item.Label
			}
		}
	}
	return trimmed
}

func formatGPTImageVariantLabel(base, suffix string) string {
	parts := strings.Split(strings.TrimSpace(suffix), "-")
	if len(parts) == 0 || parts[0] == "" {
		return base
	}
	word := parts[0]
	// 若首段为纯数字（如日期快照 2026-...），直接返回基础名
	if _, err := strconv.Atoi(word); err == nil {
		return base
	}
	return base + " " + strings.ToUpper(word[:1]) + word[1:]
}

func lookupCatalogTextModelMeta(modelID, protocol string) CatalogTextModel {
	trimmed := strings.TrimSpace(modelID)
	for _, platform := range []string{PlatformAnthropic, PlatformOpenAI, PlatformGemini} {
		for _, item := range defaultModelsForPlatform(platform) {
			if strings.EqualFold(item.ID, trimmed) {
				item.ID = trimmed
				item.Protocol = protocol
				return item
			}
		}
	}
	return CatalogTextModel{
		ID:       trimmed,
		Label:    lookupFriendlyModelLabel(trimmed),
		Protocol: protocol,
	}
}

// inferCatalogProtocolForAccount 根据账号平台与端点能力精确推断桌面端调用协议。
func inferCatalogProtocolForAccount(acc *Account) string {
	if acc == nil {
		return "openai-completions"
	}
	switch strings.ToLower(strings.TrimSpace(acc.Platform)) {
	case PlatformAnthropic:
		return "anthropic-messages"
	case PlatformOpenAI:
		if acc.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityResponses) {
			return "openai-responses"
		}
		return "openai-completions"
	default:
		return "openai-completions"
	}
}

func isDomesticMultiProtocolAPIKeyPlatform(platform string) bool {
	p := strings.ToLower(strings.TrimSpace(platform))
	if p == "" {
		return false
	}
	return domain.IsCNProviderPlatform(p) || IsMultiProtocolAPIKeyProvider(p)
}

// extractCatalogModelIDsForAccount 提取单个账号真实允许对外暴露的模型 ID 列表。
func extractCatalogModelIDsForAccount(acc *Account) []string {
	if acc == nil {
		return nil
	}
	if acc.Platform == PlatformOllamaCloud {
		return ollamaCloudOutboundModelNames(acc)
	}

	mapping := acc.GetModelMapping()
	useMapping := len(mapping) > 0 && (!acc.IsOpenAIPassthroughEnabled() || acc.IsOpenAIPassthroughModelFilterEnabled())
	if useMapping {
		seen := make(map[string]struct{}, len(mapping))
		out := make([]string, 0, len(mapping))
		hasWildcard := false
		for rawKey := range mapping {
			k := strings.TrimSpace(rawKey)
			if k == "" {
				continue
			}
			if k == "*" {
				hasWildcard = true
				continue
			}
			// 跳过带通配符的非具体可调用模式串（例如 "gpt-*"）
			if strings.Contains(k, "*") {
				continue
			}
			lk := strings.ToLower(k)
			if _, dup := seen[lk]; dup {
				continue
			}
			seen[lk] = struct{}{}
			out = append(out, k)
		}
		if hasWildcard && !isDomesticMultiProtocolAPIKeyPlatform(acc.Platform) {
			for _, m := range defaultModelsForPlatform(acc.Platform) {
				lk := strings.ToLower(m.ID)
				if _, dup := seen[lk]; dup {
					continue
				}
				seen[lk] = struct{}{}
				out = append(out, m.ID)
			}
		}
		sort.Strings(out)
		return out
	}

	if isDomesticMultiProtocolAPIKeyPlatform(acc.Platform) {
		return nil
	}
	defaults := defaultModelsForPlatform(acc.Platform)
	out := make([]string, 0, len(defaults))
	for _, m := range defaults {
		out = append(out, m.ID)
	}
	return out
}

func (s *MediaTaskService) resolveCatalogTargetGroup(ctx context.Context, apiKey *APIKey) *Group {
	if apiKey != nil {
		if apiKey.Group != nil {
			return apiKey.Group
		}
		if apiKey.GroupID != nil && *apiKey.GroupID > 0 && s.groupRepo != nil {
			if g, err := s.groupRepo.GetByID(ctx, *apiKey.GroupID); err == nil && g != nil {
				return g
			}
		}
	}
	return FindActiveYingzoCompositeGroup(ctx, s.groupRepo)
}

func (s *MediaTaskService) listCatalogCandidateAccounts(ctx context.Context, targetGroup *Group) []Account {
	if s == nil || s.accountRepo == nil {
		return nil
	}
	var raw []Account
	var err error
	if targetGroup != nil {
		raw, err = s.accountRepo.ListByGroup(ctx, targetGroup.ID)
	} else if s.groupRepo == nil {
		// 仅在无分组仓库（旧单测轻量 mock）时回退 ListActive
		raw, err = s.accountRepo.ListActive(ctx)
	} else {
		return nil
	}
	if err != nil || len(raw) == 0 {
		return nil
	}
	active := make([]Account, 0, len(raw))
	for i := range raw {
		acc := raw[i]
		if !acc.IsActive() || !acc.Schedulable {
			continue
		}
		active = append(active, acc)
	}
	sort.SliceStable(active, func(i, j int) bool {
		if active[i].Priority != active[j].Priority {
			return active[i].Priority < active[j].Priority
		}
		return active[i].ID < active[j].ID
	})
	return active
}

func (s *MediaTaskService) selectAccountImageCandidates(ctx context.Context, model string) ([]Account, *Group) {
	if s == nil || s.accountRepo == nil || !isAccountImageGenerationModel(model) {
		return nil, nil
	}
	targetGroup := FindActiveYingzoCompositeGroup(ctx, s.groupRepo)
	if !GroupAllowsImageGeneration(targetGroup) {
		return nil, targetGroup
	}
	accounts := s.listCatalogCandidateAccounts(ctx, targetGroup)
	matched := make([]Account, 0, len(accounts))
	for i := range accounts {
		acc := accounts[i]
		if !accountSupportsCatalogModel(&acc, model) {
			continue
		}
		matched = append(matched, acc)
	}
	return matched, targetGroup
}

func accountSupportsCatalogModel(acc *Account, requestedModel string) bool {
	if acc == nil {
		return false
	}
	trimmed := strings.TrimSpace(requestedModel)
	if trimmed == "" {
		return false
	}
	// 先精确检查 model_mapping 声明的公开模型键名（避免被 OAuth/通用分支误判）
	mapping := acc.GetModelMapping()
	useMapping := len(mapping) > 0 && (!acc.IsOpenAIPassthroughEnabled() || acc.IsOpenAIPassthroughModelFilterEnabled())
	if useMapping {
		for k := range mapping {
			tk := strings.TrimSpace(k)
			if strings.EqualFold(tk, trimmed) || tk == "*" {
				return true
			}
		}
		return acc.IsModelSupported(trimmed)
	}
	return acc.IsModelSupported(trimmed)
}

func (s *MediaTaskService) hasAccountImageModelConfigured(ctx context.Context, model string) bool {
	candidates, _ := s.selectAccountImageCandidates(ctx, model)
	return len(candidates) > 0
}

// resolveOpenAIImageDimensions 将 (sizeOrTier, ratio) 精确换算为满足 OpenAI / GPT-Image 规格的 WxH：
// 两边均为 16 的整数倍、单边 <= 3840、总像素 <= 8,294,400，且严格落入 ClassifyImageBillingTier 对应档位。
func resolveOpenAIImageDimensions(sizeOrTier, ratio string) (width int, height int, sizeStr string, tier string) {
	rawSize := strings.TrimSpace(sizeOrTier)
	rawRatio := strings.TrimSpace(ratio)

	if w, h, ok := ParseWxH(rawSize); ok {
		t, _ := ClassifyImageBillingTier(rawSize)
		if t == "" {
			t = ImageBillingSize1K
		}
		return w, h, fmt.Sprintf("%dx%d", w, h), t
	}

	upper := strings.ToUpper(rawSize)
	switch upper {
	case "", "AUTO", "1K":
		tier = ImageBillingSize1K
	case "1.5K", "2K":
		tier = ImageBillingSize2K
	case "4K", "8K":
		tier = ImageBillingSize4K
	default:
		if parsedTier, ok := ClassifyImageBillingTier(rawSize); ok {
			tier = parsedTier
		} else {
			tier = ImageBillingSize1K
		}
	}

	if rawRatio == "" || strings.EqualFold(rawRatio, "auto") || strings.EqualFold(rawRatio, "adaptive") {
		rawRatio = "1:1"
	}

	if ratioMap, ok := openAIImagePresetResolutionMap[tier]; ok {
		if dim, found := ratioMap[rawRatio]; found {
			return dim.Width, dim.Height, fmt.Sprintf("%dx%d", dim.Width, dim.Height), tier
		}
	}

	// 非表内自定义 A:B 比例：按目标档位动态求 16px 对齐尺寸并严守单边 <= 3840、总像素 <= 8,294,400 与档位上限
	rw, rh, ok := parseAspectRatioPair(rawRatio)
	if !ok {
		dim := openAIImagePresetResolutionMap[tier]["1:1"]
		return dim.Width, dim.Height, fmt.Sprintf("%dx%d", dim.Width, dim.Height), tier
	}
	aspect := rw / rh
	maxEdgeCap := 1024
	switch tier {
	case ImageBillingSize2K:
		maxEdgeCap = 2048
	case ImageBillingSize4K:
		maxEdgeCap = openAIImageMaxEdgePixels
	}

	var wFloat, hFloat float64
	if aspect >= 1.0 {
		wFloat = float64(maxEdgeCap)
		hFloat = wFloat / aspect
	} else {
		hFloat = float64(maxEdgeCap)
		wFloat = hFloat * aspect
	}
	// 受总像素 <= 8,294,400 约束
	if wFloat*hFloat > float64(openAIImageMaxTotalPixels) {
		scale := math.Sqrt(float64(openAIImageMaxTotalPixels) / (wFloat * hFloat))
		wFloat *= scale
		hFloat *= scale
	}

	w := int(math.Floor(wFloat/16.0)) * 16
	h := int(math.Floor(hFloat/16.0)) * 16
	if w < 64 {
		w = 64
	}
	if h < 64 {
		h = 64
	}
	if w > maxEdgeCap {
		w = (maxEdgeCap / 16) * 16
	}
	if h > maxEdgeCap {
		h = (maxEdgeCap / 16) * 16
	}
	for w*h > openAIImageMaxTotalPixels && w > 64 && h > 64 {
		if w >= h {
			w -= 16
		} else {
			h -= 16
		}
	}
	return w, h, fmt.Sprintf("%dx%d", w, h), tier
}

func resolveImageBillingTierForQuote(params map[string]any) string {
	rawSize := strings.TrimSpace(firstNonEmpty(stringFromParams(params, "size"), stringFromParams(params, "resolution")))
	upper := strings.ToUpper(rawSize)
	switch upper {
	case "8K":
		return "8K"
	case "4K":
		return ImageBillingSize4K
	case "3K", "HIGH":
		return "3K"
	case "2K":
		return ImageBillingSize2K
	case "1K":
		return ImageBillingSize1K
	case "1.5K":
		return ImageBillingSize2K
	}
	if tier, ok := ClassifyImageBillingTier(rawSize); ok {
		return tier
	}
	return ImageBillingSize1K
}

func qualityPriceMultiplierAndLabel(rawQuality string) (float64, string) {
	switch strings.ToLower(strings.TrimSpace(rawQuality)) {
	case "low":
		return 0.75, "低画质"
	case "medium":
		return 1.0, "标准画质"
	case "high":
		return 1.25, "高清"
	case "xhigh":
		return 1.5, "超高画质"
	case "max":
		return 1.8, "极致画质"
	default:
		return 1.0, "自动画质"
	}
}

func (s *MediaTaskService) quoteAccountImageModel(ctx context.Context, model string, params map[string]any) *MediaQuoteResponse {
	count := intFromParams(params, "n", 1)
	if count < 1 {
		count = 1
	}

	tier := resolveImageBillingTierForQuote(params)
	unitUSD := accountImageDefaultUnitPriceUSD
	switch tier {
	case ImageBillingSize2K:
		unitUSD = 0.06
	case ImageBillingSize4K:
		unitUSD = 0.12
	case "8K":
		unitUSD = 0.24
	}

	multiplier := 1.0
	if targetGroup := FindActiveYingzoCompositeGroup(ctx, s.groupRepo); targetGroup != nil {
		// 优先读取分组级 1K/2K/4K 图片定价
		switch tier {
		case ImageBillingSize1K:
			if targetGroup.ImagePrice1K != nil && *targetGroup.ImagePrice1K > 0 {
				unitUSD = *targetGroup.ImagePrice1K
			}
		case ImageBillingSize2K:
			if targetGroup.ImagePrice2K != nil && *targetGroup.ImagePrice2K > 0 {
				unitUSD = *targetGroup.ImagePrice2K
			}
		case ImageBillingSize4K:
			if targetGroup.ImagePrice4K != nil && *targetGroup.ImagePrice4K > 0 {
				unitUSD = *targetGroup.ImagePrice4K
			}
		case "8K":
			if targetGroup.ImagePrice4K != nil && *targetGroup.ImagePrice4K > 0 {
				unitUSD = *targetGroup.ImagePrice4K * 2.0
			}
		}

		if targetGroup.ImageRateIndependent && targetGroup.ImageRateMultiplier > 0 {
			multiplier = targetGroup.ImageRateMultiplier
		} else if targetGroup.RateMultiplier > 0 {
			multiplier = targetGroup.RateMultiplier
		}
	}

	qualityMult, qualityLabel := qualityPriceMultiplierAndLabel(stringFromParams(params, "quality"))
	estimated := QuantizeUsageBillingAmount(unitUSD * qualityMult * multiplier * float64(count))

	parts := []string{"按张计费", tier}
	if strings.TrimSpace(stringFromParams(params, "quality")) != "" && !strings.EqualFold(strings.TrimSpace(stringFromParams(params, "quality")), "auto") {
		parts = append(parts, qualityLabel)
	}
	if count > 1 {
		parts = append(parts, fmt.Sprintf("%d张", count))
	}
	pricingRule := strings.Join(parts, " · ") + "（预估费用，以实际结算为准）"

	return &MediaQuoteResponse{
		Currency:      "CNY",
		EstimatedCost: estimated,
		HoldAmount:    estimated,
		PricingRule:   pricingRule,
	}
}

func resolveAccountImageEndpointAndKey(acc *Account) (baseURL string, apiKey string) {
	if acc == nil {
		return "", ""
	}
	if acc.Platform == PlatformOpenAI {
		baseURL = strings.TrimSpace(acc.GetOpenAIBaseURL())
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(acc.GetBaseURL())
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(acc.GetCredential("base_url"))
	}
	if baseURL == "" {
		baseURL = "https://api.openai.com"
	}
	baseURL = strings.TrimRight(baseURL, "/")
	baseURL = strings.TrimSuffix(baseURL, "/v1/images/generations")
	baseURL = strings.TrimSuffix(baseURL, "/v1/images/edits")
	baseURL = strings.TrimSuffix(baseURL, "/v1")
	baseURL = strings.TrimRight(baseURL, "/")

	apiKey = strings.TrimSpace(acc.GetCredential("api_key"))
	if apiKey == "" {
		apiKey = strings.TrimSpace(acc.GetCredential("access_token"))
	}
	return baseURL, apiKey
}

func resolveAccountImageSize(model string, params map[string]any) string {
	rawSize := strings.TrimSpace(firstNonEmpty(stringFromParams(params, "size"), stringFromParams(params, "resolution")))
	rawRatio := strings.TrimSpace(firstNonEmpty(stringFromParams(params, "ratio"), stringFromParams(params, "aspect_ratio")))

	if _, _, ok := ParseWxH(rawSize); ok {
		return rawSize
	}
	upperSize := strings.ToUpper(rawSize)
	if isGPTImage25Model(model) || isGPTImage26Model(model) || upperSize == "1K" || upperSize == "1.5K" || upperSize == "2K" || upperSize == "4K" || upperSize == "8K" {
		_, _, sizeStr, _ := resolveOpenAIImageDimensions(rawSize, rawRatio)
		return sizeStr
	}

	switch rawRatio {
	case "3:2", "16:9", "4:3", "21:9":
		return "1536x1024"
	case "2:3", "9:16", "3:4":
		return "1024x1536"
	default:
		if rawSize == "" || strings.EqualFold(rawSize, "auto") {
			return accountImageDefaultSize
		}
		return rawSize
	}
}

type accountImageUpstreamParams struct {
	Size          string
	Quality       string
	Background    string
	OutputFormat  string
	Complexity    string
	InputFidelity string
	IsGPTImage26  bool
}

func buildAccountImageUpstreamParams(model string, params map[string]any) accountImageUpstreamParams {
	bg := strings.ToLower(strings.TrimSpace(stringFromParams(params, "background")))
	outFmt := strings.ToLower(strings.TrimSpace(stringFromParams(params, "output_format")))
	// 强约束：透明背景与 JPEG 互斥，自动纠偏为 PNG 避免上游 400 或丢失透明通道
	if bg == "transparent" && (outFmt == "jpeg" || outFmt == "jpg") {
		outFmt = "png"
	}
	return accountImageUpstreamParams{
		Size:          resolveAccountImageSize(model, params),
		Quality:       strings.ToLower(strings.TrimSpace(stringFromParams(params, "quality"))),
		Background:    bg,
		OutputFormat:  outFmt,
		Complexity:    strings.ToLower(strings.TrimSpace(stringFromParams(params, "complexity"))),
		InputFidelity: strings.ToLower(strings.TrimSpace(stringFromParams(params, "input_fidelity"))),
		IsGPTImage26:  isGPTImage26Model(model),
	}
}

// submitImageTaskViaAccountBridge 桥接执行由分组内通用 accounts 承载的图片模型任务（OpenAI 原生 /v1/images/* 或 Gemini 原生 :generateContent）。
func (s *MediaTaskService) submitImageTaskViaAccountBridge(ctx context.Context, task *MediaTaskRecord) (bool, error) {
	if !isAccountImageGenerationModel(task.Model) {
		return false, nil
	}
	candidates, _ := s.selectAccountImageCandidates(ctx, task.Model)
	if len(candidates) == 0 {
		if s.registry != nil && s.registry.Resolve(task.Modality, task.Model) != nil {
			return false, nil
		}
		return true, s.failTaskAndRelease(ctx, task, "IMAGE_NO_AVAILABLE_ACCOUNT", "no available image account in yingzo group for model "+task.Model)
	}

	now := time.Now().UTC()
	task.StartedAt = &now

	nVal := intFromParams(task.Params, "n", 1)
	if nVal < 1 {
		nVal = 1
	}
	upParams := buildAccountImageUpstreamParams(task.Model, task.Params)
	rawSizeOrTier := strings.TrimSpace(firstNonEmpty(stringFromParams(task.Params, "size"), stringFromParams(task.Params, "resolution")))
	rawRatio := strings.TrimSpace(firstNonEmpty(stringFromParams(task.Params, "ratio"), stringFromParams(task.Params, "aspect_ratio")))
	refKeys := collectImageReferenceKeys(task.Input)
	prompt := TranslateImageRefPlaceholders(strings.TrimSpace(task.Input.Prompt), task.Input.ReferenceOrder, len(refKeys))

	// 预先下载参考图（如有），避免多候选 Failover 时重复拉取 OSS
	var refBlobs []accountImageRefBlob
	if len(refKeys) > 0 {
		var err error
		refBlobs, err = s.loadAccountImageRefBlobs(ctx, refKeys)
		if err != nil {
			return true, s.failTaskAndRelease(ctx, task, "PREPARE_INPUT_FAILED", err.Error())
		}
	}

	var lastErr error
	for idx := range candidates {
		acc := candidates[idx]
		upstreamModel := strings.TrimSpace(acc.GetMappedModel(task.Model))
		if upstreamModel == "" {
			upstreamModel = task.Model
		}

		var blobs []MediaProviderOutputBlob
		var httpStatus int
		var callErr error
		if acc.Platform == PlatformGemini && isGeminiNativeImageModel(task.Model, upstreamModel) {
			blobs, httpStatus, callErr = s.callGeminiNativeImageUpstream(ctx, &acc, upstreamModel, prompt, rawSizeOrTier, rawRatio, refBlobs)
		} else {
			baseURL, apiKey := resolveAccountImageEndpointAndKey(&acc)
			if apiKey == "" {
				lastErr = fmt.Errorf("account %d missing api_key", acc.ID)
				continue
			}
			blobs, httpStatus, callErr = s.callAccountImageUpstream(ctx, &acc, baseURL, apiKey, upstreamModel, prompt, upParams, nVal, refBlobs)
		}
		if callErr != nil {
			lastErr = callErr
			shouldFailover := httpStatus == 0 || httpStatus == http.StatusUnauthorized || httpStatus == http.StatusPaymentRequired ||
				httpStatus == http.StatusForbidden || httpStatus == http.StatusTooManyRequests || httpStatus >= 500
			if shouldFailover && idx < len(candidates)-1 {
				_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
					TaskID:    task.TaskID,
					EventType: "failover",
					Message:   fmt.Sprintf("account %d (%s) returned HTTP %d, failing over to next candidate", acc.ID, acc.Platform, httpStatus),
				})
				continue
			}
			if !shouldFailover {
				return true, s.failTaskAndRelease(ctx, task, "INVALID_UPSTREAM_PARAMETERS", sanitizePublicErrorText(callErr.Error(), "image generation request rejected"))
			}
			continue
		}

		task.ProviderName = "account:" + acc.Platform
		task.AdapterType = acc.Platform
		task.UpstreamModel = upstreamModel
		actualCost := task.EstimatedCost
		var finalUsage MediaTaskUsage
		if s.yingzoPricingSvc != nil {
			tier := s.resolveEffectiveTierForTask(ctx, task)
			tempOutputs := make([]MediaTaskOutput, 0, len(blobs))
			for _, b := range blobs {
				tempOutputs = append(tempOutputs, MediaTaskOutput{Width: b.Width, Height: b.Height})
			}
			actualCost, finalUsage = s.yingzoPricingSvc.SettleImageActualCost(ctx, tier, task.Model, len(refBlobs), tempOutputs, 0, 0, resolveImageBillingTierForQuote(task.Params))
			if task.BillingMeta == nil {
				task.BillingMeta = map[string]any{}
			}
			task.BillingMeta["effective_tier"] = tier
		} else {
			if len(blobs) > 0 && nVal > 0 && len(blobs) != nVal {
				actualCost = QuantizeUsageBillingAmount(task.EstimatedCost * float64(len(blobs)) / float64(nVal))
			}
			finalUsage = MediaTaskUsage{
				BillingMode:  "per_image",
				Currency:     "CNY",
				OutputImages: len(blobs),
				RefImages:    len(refBlobs),
			}
		}
		if task.BillingMeta == nil {
			task.BillingMeta = map[string]any{}
		}
		if acc.ID > 0 {
			task.BillingMeta["account_id"] = acc.ID
		}
		task.BillingMeta["billing_mode"] = "per_image"
		task.BillingMeta["currency"] = "CNY"
		task.BillingMeta["usage"] = finalUsage
		return true, s.persistOutputsAndSettle(ctx, task, blobs, actualCost)
	}

	msg := "all upstream image channels are temporarily unavailable, please retry later"
	if lastErr != nil {
		msg = sanitizePublicErrorText(lastErr.Error(), msg)
	}
	return true, s.failTaskAndRelease(ctx, task, "IMAGE_UPSTREAM_UNAVAILABLE", msg)
}

type accountImageRefBlob struct {
	Filename string
	MimeType string
	Data     []byte
}

func (s *MediaTaskService) loadAccountImageRefBlobs(ctx context.Context, refKeys []string) ([]accountImageRefBlob, error) {
	out := make([]accountImageRefBlob, 0, len(refKeys))
	for i, key := range refKeys {
		u, err := ResolveMediaAssetURL(ctx, s.ossService, key, s.allowLoopbackURLs)
		if err != nil {
			return nil, err
		}
		data, mimeType, _, _, dlErr := downloadImageBinary(ctx, s.httpClient, u, "")
		if dlErr != nil {
			return nil, fmt.Errorf("download reference image %d: %w", i+1, dlErr)
		}
		ext := outputExtForMime(mimeType)
		if ext == "" || ext == ".bin" {
			ext = ".png"
		}
		out = append(out, accountImageRefBlob{
			Filename: fmt.Sprintf("ref_%d%s", i+1, ext),
			MimeType: mimeType,
			Data:     data,
		})
	}
	return out, nil
}

type openAIImageResponse struct {
	Data []struct {
		URL     string `json:"url"`
		B64JSON string `json:"b64_json"`
	} `json:"data"`
	Error *struct {
		Message string `json:"message"`
		Code    any    `json:"code"`
	} `json:"error"`
}

func (s *MediaTaskService) accountImageHTTPClient() *http.Client {
	var transport http.RoundTripper
	if s != nil && s.httpClient != nil {
		transport = s.httpClient.Transport
	}
	return &http.Client{
		Transport: transport,
		Timeout:   accountImageUpstreamTimeout,
	}
}

func applyAccountImageCustomHeaders(acc *Account, req *http.Request) {
	if acc == nil || req == nil {
		return
	}
	// 兼容账号 Credentials 中的 custom_headers（不覆写核心认证头）
	if rawCustom, ok := acc.Credentials["custom_headers"].(map[string]any); ok {
		for k, v := range rawCustom {
			hk := strings.TrimSpace(k)
			hv := strings.TrimSpace(fmt.Sprint(v))
			if hk == "" || hv == "" || strings.EqualFold(hk, "authorization") || strings.EqualFold(hk, "x-goog-api-key") {
				continue
			}
			req.Header.Set(hk, hv)
		}
	}
	acc.ApplyHeaderOverrides(req.Context(), req.Header)
}

func isGeminiNativeImageModel(logicalModel, upstreamModel string) bool {
	for _, m := range []string{logicalModel, upstreamModel} {
		lm := strings.ToLower(strings.TrimSpace(m))
		if (strings.HasPrefix(lm, "gemini-") && strings.Contains(lm, "-image")) ||
			strings.HasPrefix(lm, "nano-banana") ||
			strings.HasPrefix(lm, "nano_banana") ||
			strings.HasPrefix(lm, "gemini-nano-banana") ||
			strings.HasPrefix(lm, "nanobanana") {
			return true
		}
	}
	return false
}

func resolveAccountGeminiBaseURLAndAuth(acc *Account) (baseURL string, apiKey string, bearerToken string) {
	if acc == nil {
		return "", "", ""
	}
	baseURL = strings.TrimSpace(acc.GetGeminiBaseURL("https://generativelanguage.googleapis.com"))
	baseURL = strings.TrimRight(baseURL, "/")
	baseURL = strings.TrimSuffix(baseURL, "/v1beta")
	baseURL = strings.TrimRight(baseURL, "/")
	if acc.Type == AccountTypeAPIKey {
		apiKey = strings.TrimSpace(acc.GetCredential("api_key"))
	}
	if apiKey == "" {
		bearerToken = strings.TrimSpace(acc.GetCredential("access_token"))
		if bearerToken == "" {
			apiKey = strings.TrimSpace(acc.GetCredential("api_key"))
		}
	}
	return baseURL, apiKey, bearerToken
}

// buildGeminiImageConfig 严格遵守 Google 原生互斥约束：
// - 若 imageSize 为 "1K"|"2K"|"4K"|"8K" 档位：同时允许传递 aspectRatio（非空非 auto/adaptive）与 imageSize；
// - 若 imageSize 为自定义 "WxH" 像素尺寸：仅传 imageSize，绝不同时传 aspectRatio。
func buildGeminiImageConfig(rawSizeOrTier, rawRatio string) map[string]any {
	sizeTrim := strings.TrimSpace(rawSizeOrTier)
	ratioTrim := strings.TrimSpace(rawRatio)
	hasRatio := ratioTrim != "" && !strings.EqualFold(ratioTrim, "auto") && !strings.EqualFold(ratioTrim, "adaptive")

	if _, _, isWxH := ParseWxH(sizeTrim); isWxH {
		return map[string]any{
			"imageSize": sizeTrim,
		}
	}

	cfg := map[string]any{}
	upper := strings.ToUpper(sizeTrim)
	switch upper {
	case "1K", "2K", "4K", "8K":
		cfg["imageSize"] = upper
	}
	if hasRatio {
		cfg["aspectRatio"] = ratioTrim
	}
	if len(cfg) == 0 {
		return nil
	}
	return cfg
}

type geminiGenerateContentResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text       string `json:"text,omitempty"`
				InlineData *struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"inlineData,omitempty"`
				InlineDataSnake *struct {
					MimeType string `json:"mime_type"`
					Data     string `json:"data"`
				} `json:"inline_data,omitempty"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error,omitempty"`
}

func (s *MediaTaskService) callGeminiNativeImageUpstream(
	ctx context.Context,
	acc *Account,
	upstreamModel string,
	prompt string,
	rawSizeOrTier string,
	rawRatio string,
	refBlobs []accountImageRefBlob,
) ([]MediaProviderOutputBlob, int, error) {
	baseURL, apiKey, bearerToken := resolveAccountGeminiBaseURLAndAuth(acc)
	if apiKey == "" && bearerToken == "" {
		return nil, 0, fmt.Errorf("gemini account %d missing api_key/access_token", acc.ID)
	}

	parts := make([]map[string]any, 0, len(refBlobs)+1)
	for _, ref := range refBlobs {
		mimeType := strings.TrimSpace(ref.MimeType)
		if mimeType == "" {
			mimeType = "image/png"
		}
		parts = append(parts, map[string]any{
			"inlineData": map[string]any{
				"mimeType": mimeType,
				"data":     base64.StdEncoding.EncodeToString(ref.Data),
			},
		})
	}
	if prompt != "" {
		parts = append(parts, map[string]any{"text": prompt})
	}
	genConfig := map[string]any{
		"responseModalities": []string{"TEXT", "IMAGE"},
	}
	if imgCfg := buildGeminiImageConfig(rawSizeOrTier, rawRatio); len(imgCfg) > 0 {
		genConfig["imageConfig"] = imgCfg
	}
	payload := map[string]any{
		"contents": []map[string]any{
			{
				"role":  "user",
				"parts": parts,
			},
		},
		"generationConfig": genConfig,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}

	endpoint := baseURL + "/v1beta/models/" + url.PathEscape(upstreamModel) + ":generateContent"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("x-goog-api-key", apiKey)
	} else {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	applyAccountImageCustomHeaders(acc, req)

	client := s.accountImageHTTPClient()
	resp, doErr := client.Do(req)
	if doErr != nil {
		return nil, 0, doErr
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamErrorBodyBytes))
		var errResp geminiGenerateContentResponse
		if json.Unmarshal(errBody, &errResp) == nil && errResp.Error != nil && strings.TrimSpace(errResp.Error.Message) != "" {
			return nil, resp.StatusCode, errors.New(strings.TrimSpace(errResp.Error.Message))
		}
		return nil, resp.StatusCode, fmt.Errorf("gemini image endpoint returned HTTP %d", resp.StatusCode)
	}
	respBody, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, resp.StatusCode, readErr
	}

	var parsed geminiGenerateContentResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("decode gemini image response: %w", err)
	}

	blobs := make([]MediaProviderOutputBlob, 0)
	for _, cand := range parsed.Candidates {
		for _, part := range cand.Content.Parts {
			var b64Data, mimeType string
			if part.InlineData != nil && strings.TrimSpace(part.InlineData.Data) != "" {
				b64Data = strings.TrimSpace(part.InlineData.Data)
				mimeType = strings.TrimSpace(part.InlineData.MimeType)
			} else if part.InlineDataSnake != nil && strings.TrimSpace(part.InlineDataSnake.Data) != "" {
				b64Data = strings.TrimSpace(part.InlineDataSnake.Data)
				mimeType = strings.TrimSpace(part.InlineDataSnake.MimeType)
			}
			if b64Data == "" {
				continue
			}
			rawBytes, decErr := base64.StdEncoding.DecodeString(b64Data)
			if decErr != nil {
				return nil, resp.StatusCode, fmt.Errorf("decode gemini inlineData[%d]: %w", len(blobs), decErr)
			}
			if mimeType == "" {
				mimeType = http.DetectContentType(rawBytes)
			}
			if !strings.HasPrefix(mimeType, "image/") {
				mimeType = "image/png"
			}
			w, h, _ := decodeImageDimensions(rawBytes)
			blobs = append(blobs, MediaProviderOutputBlob{
				Index:    len(blobs),
				MimeType: mimeType,
				Data:     rawBytes,
				Width:    w,
				Height:   h,
			})
		}
	}
	if len(blobs) == 0 {
		return nil, resp.StatusCode, errors.New("gemini generateContent response contained no inline image data")
	}
	return blobs, resp.StatusCode, nil
}

func (s *MediaTaskService) callAccountImageUpstream(
	ctx context.Context,
	acc *Account,
	baseURL string,
	apiKey string,
	upstreamModel string,
	prompt string,
	upParams accountImageUpstreamParams,
	nVal int,
	refBlobs []accountImageRefBlob,
) ([]MediaProviderOutputBlob, int, error) {
	client := s.accountImageHTTPClient()

	var req *http.Request
	var err error
	if len(refBlobs) == 0 {
		payload := map[string]any{
			"model":  upstreamModel,
			"prompt": prompt,
			"n":      nVal,
			"size":   upParams.Size,
		}
		if upParams.Quality != "" && upParams.Quality != "auto" {
			payload["quality"] = upParams.Quality
		}
		if upParams.Background != "" && upParams.Background != "auto" {
			payload["background"] = upParams.Background
		}
		if upParams.OutputFormat != "" && upParams.OutputFormat != "auto" {
			payload["output_format"] = upParams.OutputFormat
		}
		if upParams.IsGPTImage26 && upParams.Complexity != "" && upParams.Complexity != "auto" {
			payload["complexity"] = upParams.Complexity
		}
		raw, mErr := json.Marshal(payload)
		if mErr != nil {
			return nil, 0, mErr
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/images/generations", bytes.NewReader(raw))
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Content-Type", "application/json")
	} else {
		var bodyBuf bytes.Buffer
		writer := multipart.NewWriter(&bodyBuf)
		_ = writer.WriteField("model", upstreamModel)
		_ = writer.WriteField("prompt", prompt)
		_ = writer.WriteField("n", strconv.Itoa(nVal))
		_ = writer.WriteField("size", upParams.Size)
		if upParams.Quality != "" && upParams.Quality != "auto" {
			_ = writer.WriteField("quality", upParams.Quality)
		}
		if upParams.Background != "" && upParams.Background != "auto" {
			_ = writer.WriteField("background", upParams.Background)
		}
		if upParams.OutputFormat != "" && upParams.OutputFormat != "auto" {
			_ = writer.WriteField("output_format", upParams.OutputFormat)
		}
		if upParams.IsGPTImage26 && upParams.Complexity != "" && upParams.Complexity != "auto" {
			_ = writer.WriteField("complexity", upParams.Complexity)
		}
		if upParams.InputFidelity != "" && upParams.InputFidelity != "auto" {
			_ = writer.WriteField("input_fidelity", upParams.InputFidelity)
		}
		fieldName := "image"
		if len(refBlobs) > 1 {
			fieldName = "image[]"
		}
		for _, ref := range refBlobs {
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fieldName, ref.Filename))
			if ref.MimeType != "" {
				h.Set("Content-Type", ref.MimeType)
			} else {
				h.Set("Content-Type", "application/octet-stream")
			}
			part, pErr := writer.CreatePart(h)
			if pErr != nil {
				return nil, 0, pErr
			}
			if _, wErr := part.Write(ref.Data); wErr != nil {
				return nil, 0, wErr
			}
		}
		if cErr := writer.Close(); cErr != nil {
			return nil, 0, cErr
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/images/edits", &bodyBuf)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Content-Type", writer.FormDataContentType())
	}

	req.Header.Set("Authorization", "Bearer "+apiKey)
	applyAccountImageCustomHeaders(acc, req)
	resp, doErr := client.Do(req)
	if doErr != nil {
		return nil, 0, doErr
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamErrorBodyBytes))
		var errResp openAIImageResponse
		if json.Unmarshal(errBody, &errResp) == nil && errResp.Error != nil && strings.TrimSpace(errResp.Error.Message) != "" {
			return nil, resp.StatusCode, errors.New(strings.TrimSpace(errResp.Error.Message))
		}
		return nil, resp.StatusCode, fmt.Errorf("upstream image endpoint returned HTTP %d", resp.StatusCode)
	}
	respBody, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, resp.StatusCode, readErr
	}

	var parsed openAIImageResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("decode upstream image response: %w", err)
	}
	if len(parsed.Data) == 0 {
		return nil, resp.StatusCode, errors.New("upstream image response contained no images")
	}

	blobs := make([]MediaProviderOutputBlob, 0, len(parsed.Data))
	for idx, item := range parsed.Data {
		if b64 := strings.TrimSpace(item.B64JSON); b64 != "" {
			rawBytes, decErr := base64.StdEncoding.DecodeString(b64)
			if decErr != nil {
				return nil, resp.StatusCode, fmt.Errorf("decode image[%d] base64: %w", idx, decErr)
			}
			mimeType := http.DetectContentType(rawBytes)
			if !strings.HasPrefix(mimeType, "image/") {
				mimeType = "image/png"
			}
			w, h, _ := decodeImageDimensions(rawBytes)
			blobs = append(blobs, MediaProviderOutputBlob{
				Index:    idx,
				MimeType: mimeType,
				Data:     rawBytes,
				Width:    w,
				Height:   h,
			})
			continue
		}
		if imgURL := strings.TrimSpace(item.URL); imgURL != "" {
			rawBytes, mimeType, w, h, dlErr := downloadImageBinary(ctx, client, imgURL, "")
			if dlErr != nil {
				return nil, http.StatusBadGateway, fmt.Errorf("download image[%d] output: %w", idx, dlErr)
			}
			blobs = append(blobs, MediaProviderOutputBlob{
				Index:    idx,
				MimeType: mimeType,
				Data:     rawBytes,
				Width:    w,
				Height:   h,
			})
		}
	}
	if len(blobs) == 0 {
		return nil, resp.StatusCode, errors.New("upstream image response had neither b64_json nor url")
	}
	return blobs, resp.StatusCode, nil
}
