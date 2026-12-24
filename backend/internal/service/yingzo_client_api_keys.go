package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// YingzoClientAPIKeyGroupConfig 描述单个外部 LLM 默认分组（openai / gemini / claude）的客户端开放开关。
type YingzoClientAPIKeyGroupConfig struct {
	Enabled bool `json:"enabled"`
}

// YingzoClientAPIKeysConfig 控制客户端是否向用户自动签发并展示 OpenAI / Gemini / Claude 外部 API Key。
type YingzoClientAPIKeysConfig struct {
	OpenAI           YingzoClientAPIKeyGroupConfig `json:"openai"`
	Gemini           YingzoClientAPIKeyGroupConfig `json:"gemini"`
	Claude           YingzoClientAPIKeyGroupConfig `json:"claude"`
	RequireRecharged bool                          `json:"require_recharged"`
}

// YingzoClientAPIKeyGroupStatus 返回单个外部 LLM 默认分组的实时就绪状态（供管理端与客户端复用）。
type YingzoClientAPIKeyGroupStatus struct {
	Slot              string   `json:"slot"`
	Label             string   `json:"label"`
	Platform          string   `json:"platform"`
	GroupID           int64    `json:"group_id"`
	GroupName         string   `json:"group_name"`
	GroupExists       bool     `json:"group_exists"`
	GroupActive       bool     `json:"group_active"`
	Enabled           bool     `json:"enabled"`
	PriceConfigured   bool     `json:"price_configured"`
	Ready             bool     `json:"ready"`
	Reason            string   `json:"reason,omitempty"`
	ActiveAccounts    int64    `json:"active_accounts"`
	EnabledModelCount int      `json:"enabled_model_count"`
	PricedModelCount  int      `json:"priced_model_count"`
	AvailableModels   []string `json:"available_models"`
}

// IsSlotEnabled 返回指定外部 LLM 槽位在配置中的开关状态。
func (c YingzoClientAPIKeysConfig) IsSlotEnabled(rawSlot string) bool {
	switch NormalizeClientLLMSlot(rawSlot) {
	case ClientLLMSlotOpenAI:
		return c.OpenAI.Enabled
	case ClientLLMSlotGemini:
		return c.Gemini.Enabled
	case ClientLLMSlotClaude:
		return c.Claude.Enabled
	default:
		return false
	}
}

// SetSlotEnabled 设置指定外部 LLM 槽位的开关状态。
func (c *YingzoClientAPIKeysConfig) SetSlotEnabled(rawSlot string, enabled bool) {
	if c == nil {
		return
	}
	switch NormalizeClientLLMSlot(rawSlot) {
	case ClientLLMSlotOpenAI:
		c.OpenAI.Enabled = enabled
	case ClientLLMSlotGemini:
		c.Gemini.Enabled = enabled
	case ClientLLMSlotClaude:
		c.Claude.Enabled = enabled
	}
}

func isLLMModelDisabledInConfig(cfg YingzoPricingConfig, modelID string) bool {
	key := normalizeYingzoLLMModelKey(modelID)
	if key == "" || len(cfg.DisabledModels.LLM) == 0 {
		return false
	}
	stripped := ""
	if base, hasTag := normalizePricingModelNameForLookup(key); hasTag {
		stripped = normalizeYingzoLLMModelKey(base)
	}
	return disabledModelMatches(cfg.DisabledModels.LLM, key, stripped)
}

func resolveExplicitMultiplierInTier(tierCfg YingzoTierPricingConfig, modelID string) (float64, bool) {
	key := normalizeYingzoLLMModelKey(modelID)
	if key == "" || len(tierCfg.LLM.ModelMultipliers) == 0 {
		return 0, false
	}
	if v, ok := tierCfg.LLM.ModelMultipliers[key]; ok {
		return v, true
	}
	if base, hasTag := normalizePricingModelNameForLookup(key); hasTag {
		if nb := normalizeYingzoLLMModelKey(base); nb != "" {
			if v, ok := tierCfg.LLM.ModelMultipliers[nb]; ok {
				return v, true
			}
		}
	}
	return 0, false
}

// collectClientLLMAdminModels 汇总挂在 openai / gemini / claude 默认分组下的活跃账号与渠道模型，供价格配置页展示。
func (s *YingzoPricingService) collectClientLLMAdminModels(ctx context.Context, addLLM func(rawID, platform string)) {
	if s == nil || s.groupRepo == nil || addLLM == nil {
		return
	}
	for _, spec := range ClientLLMSlotSpecs() {
		grp := FindClientLLMGroupBySlot(ctx, s.groupRepo, spec.Slot)
		if grp == nil || grp.ID <= 0 {
			continue
		}
		if s.accountRepo != nil {
			if accounts, err := s.accountRepo.ListByGroup(ctx, grp.ID); err == nil {
				for i := range accounts {
					acc := accounts[i]
					if !acc.IsActive() {
						continue
					}
					for _, m := range extractCatalogModelIDsForAccount(&acc) {
						if !isAccountImageGenerationModel(m) {
							addLLM(m, spec.Platform)
						}
					}
				}
			}
		}
		if s.channelService != nil {
			if ch, err := s.channelService.GetChannelForGroup(ctx, grp.ID); err == nil && ch != nil {
				for _, mp := range ch.ModelPricing {
					if mp.BillingMode == BillingModeImage || mp.BillingMode == BillingModeVideo {
						continue
					}
					for _, m := range mp.Models {
						if !strings.Contains(m, "*") && !isAccountImageGenerationModel(m) {
							addLLM(m, spec.Platform)
						}
					}
				}
			}
		}
	}
}

// EvaluateClientAPIKeyGroupStatus 评估指定外部 LLM 槽位（openai / gemini / claude）的分组状态、价格就绪状态与可用模型。
// checkExplicitSave 表示本次是否正在执行保存校验（即使 cfg.UpdatedAt 尚未写入，也视为管理员显式提交的配置）。
func (s *YingzoPricingService) EvaluateClientAPIKeyGroupStatus(
	ctx context.Context,
	cfg YingzoPricingConfig,
	rawSlot string,
	checkExplicitSave bool,
) YingzoClientAPIKeyGroupStatus {
	spec, ok := GetClientLLMSlotSpec(rawSlot)
	if !ok {
		return YingzoClientAPIKeyGroupStatus{
			Slot:   strings.ToLower(strings.TrimSpace(rawSlot)),
			Reason: "不支持的外部 LLM 分组类型",
		}
	}

	status := YingzoClientAPIKeyGroupStatus{
		Slot:            spec.Slot,
		Label:           spec.Label,
		Platform:        spec.Platform,
		GroupName:       spec.GroupName,
		Enabled:         cfg.ClientAPIKeys.IsSlotEnabled(spec.Slot),
		AvailableModels: []string{},
	}

	grp := FindClientLLMGroupBySlot(ctx, s.groupRepo, spec.Slot)
	if grp == nil || grp.ID <= 0 {
		status.Reason = fmt.Sprintf("未找到默认 %s 分组（platform=%s），请先执行数据库迁移或在分组管理中创建", spec.GroupName, spec.Platform)
		return status
	}

	status.GroupExists = true
	status.GroupID = grp.ID
	status.GroupName = grp.Name
	status.GroupActive = grp.IsActive()
	if s.groupRepo != nil {
		if _, activeCnt, err := s.groupRepo.GetAccountCount(ctx, grp.ID); err == nil {
			status.ActiveAccounts = activeCnt
		}
	}

	yingzoGroup := FindActiveYingzoCompositeGroup(ctx, s.groupRepo)
	defaultTierCfg := cfg.Tiers[YingzoTierDefault]
	defaultMult := defaultTierCfg.LLM.DefaultMultiplier
	configExplicitlySaved := checkExplicitSave || strings.TrimSpace(cfg.UpdatedAt) != ""

	// 汇总候选模型：优先来自当前默认分组的活跃账号与渠道定价，同时包含默认档显式配置了独立倍率且归属该平台的模型。
	modelSeen := make(map[string]string) // lower -> displayID
	addCandidate := func(rawModel string) {
		trimmed := strings.TrimSpace(rawModel)
		if trimmed == "" || strings.Contains(trimmed, "*") || isAccountImageGenerationModel(trimmed) {
			return
		}
		if isLLMModelDisabledInConfig(cfg, trimmed) {
			return
		}
		lower := normalizeYingzoLLMModelKey(trimmed)
		if lower == "" {
			return
		}
		if _, dup := modelSeen[lower]; !dup {
			modelSeen[lower] = trimmed
		}
	}

	// 1. 当前默认分组绑定的活跃账号模型
	if s.accountRepo != nil {
		if accounts, err := s.accountRepo.ListByGroup(ctx, grp.ID); err == nil {
			for i := range accounts {
				acc := accounts[i]
				if !acc.IsActive() {
					continue
				}
				for _, m := range extractCatalogModelIDsForAccount(&acc) {
					addCandidate(m)
				}
			}
		}
	}

	// 2. 当前默认分组关联渠道的模型定价条目
	if s.channelService != nil {
		if ch, err := s.channelService.GetChannelForGroup(ctx, grp.ID); err == nil && ch != nil {
			for _, mp := range ch.ModelPricing {
				if mp.BillingMode == BillingModeImage || mp.BillingMode == BillingModeVideo {
					continue
				}
				if mp.Platform != "" && NormalizeClientLLMSlot(mp.Platform) != "" && NormalizeClientLLMSlot(mp.Platform) != spec.Slot {
					continue
				}
				for _, m := range mp.Models {
					addCandidate(m)
				}
			}
		}
	}

	// 3. yingzo 聚合分组中归属该平台的活跃账号与渠道模型（便于仅先在价格配置页配置完再绑号池的运营流程）
	if s.accountRepo != nil && yingzoGroup != nil && yingzoGroup.ID > 0 {
		if accounts, err := s.accountRepo.ListByGroup(ctx, yingzoGroup.ID); err == nil {
			for i := range accounts {
				acc := accounts[i]
				if !acc.IsActive() || NormalizeClientLLMSlot(acc.Platform) != spec.Slot {
					continue
				}
				for _, m := range extractCatalogModelIDsForAccount(&acc) {
					addCandidate(m)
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
					if InferClientLLMSlotForModel(m, mp.Platform) == spec.Slot {
						addCandidate(m)
					}
				}
			}
		}
	}

	// 4. 在默认档中管理员显式配置了独立倍率、且归属该平台的模型
	for modelKey := range defaultTierCfg.LLM.ModelMultipliers {
		if InferClientLLMSlotForModel(modelKey, "") == spec.Slot {
			addCandidate(modelKey)
		}
	}

	available := make([]string, 0, len(modelSeen))
	pricedCount := 0
	for _, modelID := range modelSeen {
		available = append(available, modelID)

		inM, outM, _, _, _, hasExplicitChannel := s.ResolveLLMChannelPricePerM(ctx, grp, modelID)
		if !hasExplicitChannel && yingzoGroup != nil && yingzoGroup.ID != grp.ID {
			in2, out2, _, _, _, explicit2 := s.ResolveLLMChannelPricePerM(ctx, yingzoGroup, modelID)
			if explicit2 || (inM == nil && outM == nil && (in2 != nil || out2 != nil)) {
				inM, outM, hasExplicitChannel = in2, out2, explicit2
			}
		}
		hasPositiveBasePrice := (inM != nil && *inM > 0) || (outM != nil && *outM > 0)

		explicitMult, hasExplicitMult := resolveExplicitMultiplierInTier(defaultTierCfg, modelID)
		effectiveMult := defaultMult
		if hasExplicitMult {
			effectiveMult = explicitMult
		}

		// 价格就绪判定（防止未配置人民币价格且保留默认 1.0 倍率直接裸奔扣费）：
		//   1) 有显式渠道/分组定价且生效倍率 > 0；
		//   2) 管理员在默认档为该模型显式设置了 > 0 的独立倍率；
		//   3) 模型具备正基础单价，且管理员已显式保存过非出厂默认 1.0 的等级默认倍率（例如汇率加价倍率）。
		modelPriced := (hasExplicitChannel && effectiveMult > 0) ||
			(hasExplicitMult && explicitMult > 0) ||
			(hasPositiveBasePrice && configExplicitlySaved && defaultMult > 0 && defaultMult != 1.0)
		if modelPriced {
			pricedCount++
		}
	}
	sort.Strings(available)

	status.EnabledModelCount = len(available)
	status.PricedModelCount = pricedCount
	status.AvailableModels = available
	status.PriceConfigured = len(available) > 0 && pricedCount > 0
	status.Ready = status.GroupExists && status.GroupActive && status.Enabled && status.PriceConfigured

	switch {
	case len(available) == 0:
		status.Reason = fmt.Sprintf("未发现 %s 平台的可用 LLM 模型，请先绑定账号或在下方 LLM 倍率配置中添加该平台模型并设置价格", spec.Label)
	case !status.PriceConfigured:
		status.Reason = fmt.Sprintf("尚未为 %s 平台配置价格：请先在「渠道官方定价」设置人民币单价，或在下方「LLM 模型倍率」为 %s 模型设置独立倍率（>0）或非 1.0 的等级默认倍率", spec.Label, spec.Label)
	case !status.Enabled:
		status.Reason = "网关开放开关未开启"
	case !status.GroupActive:
		status.Reason = fmt.Sprintf("分组 %s 当前处于停用状态", status.GroupName)
	}
	return status
}

// EvaluateAllClientAPIKeyGroupStatuses 返回 OpenAI / Gemini / Claude 三个默认分组的实时状态。
func (s *YingzoPricingService) EvaluateAllClientAPIKeyGroupStatuses(
	ctx context.Context,
	cfg YingzoPricingConfig,
	checkExplicitSave bool,
) []YingzoClientAPIKeyGroupStatus {
	specs := ClientLLMSlotSpecs()
	out := make([]YingzoClientAPIKeyGroupStatus, 0, len(specs))
	for _, spec := range specs {
		out = append(out, s.EvaluateClientAPIKeyGroupStatus(ctx, cfg, spec.Slot, checkExplicitSave))
	}
	return out
}

// GetCachedClientAPIKeyGroupStatuses 带 5 秒进程内缓存地返回 3 个外部 LLM 默认分组的就绪状态，
// 专供网关热路径准入校验使用，避免每次推理请求触发额外 DB 查询。
func (s *YingzoPricingService) GetCachedClientAPIKeyGroupStatuses(ctx context.Context) []YingzoClientAPIKeyGroupStatus {
	if s == nil {
		return nil
	}
	now := time.Now()
	s.mu.RLock()
	if s.clientKeyStatuses != nil && now.Before(s.clientKeyStatusesExpiresAt) {
		copied := make([]YingzoClientAPIKeyGroupStatus, len(s.clientKeyStatuses))
		copy(copied, s.clientKeyStatuses)
		s.mu.RUnlock()
		return copied
	}
	s.mu.RUnlock()

	cfg := s.GetConfig(ctx)
	statuses := s.EvaluateAllClientAPIKeyGroupStatuses(ctx, cfg, false)

	s.mu.Lock()
	copied := make([]YingzoClientAPIKeyGroupStatus, len(statuses))
	copy(copied, statuses)
	s.clientKeyStatuses = copied
	s.clientKeyStatusesExpiresAt = time.Now().Add(yingzoPricingCacheTTL)
	s.mu.Unlock()
	return statuses
}

// ListClientLLMGroupIDs 返回当前存在的 openai / gemini / claude 三个默认分组的 ID（用于保存配置后批量失效缓存）。
func (s *YingzoPricingService) ListClientLLMGroupIDs(ctx context.Context) []int64 {
	if s == nil || s.groupRepo == nil {
		return nil
	}
	ids := make([]int64, 0, 3)
	for _, spec := range ClientLLMSlotSpecs() {
		if grp := FindClientLLMGroupBySlot(ctx, s.groupRepo, spec.Slot); grp != nil && grp.ID > 0 {
			ids = append(ids, grp.ID)
		}
	}
	return ids
}

// ValidateClientAPIKeysConfig 保存前强校验：勾选开启任意外部 LLM 分组时，该分组必须存在且已完成价格配置。
func (s *YingzoPricingService) ValidateClientAPIKeysConfig(ctx context.Context, cfg YingzoPricingConfig) error {
	for _, spec := range ClientLLMSlotSpecs() {
		if !cfg.ClientAPIKeys.IsSlotEnabled(spec.Slot) {
			continue
		}
		st := s.EvaluateClientAPIKeyGroupStatus(ctx, cfg, spec.Slot, true)
		if !st.GroupExists {
			return infraerrors.BadRequest("CLIENT_API_KEY_GROUP_MISSING", st.Reason)
		}
		if !st.PriceConfigured {
			return infraerrors.BadRequest("CLIENT_API_KEY_PRICE_REQUIRED", st.Reason)
		}
	}
	return nil
}

// SyncClientLLMDefaultGroupStatuses 按配置开关同步更新 openai / gemini / claude 三个默认分组的启用/停用状态，
// 返回发生状态变更的分组 ID 列表供调用方失效鉴权缓存。
func (s *YingzoPricingService) SyncClientLLMDefaultGroupStatuses(ctx context.Context, cfg YingzoPricingConfig) ([]int64, error) {
	if s == nil || s.groupRepo == nil {
		return nil, nil
	}
	var changedIDs []int64
	for _, spec := range ClientLLMSlotSpecs() {
		grp := FindClientLLMGroupBySlot(ctx, s.groupRepo, spec.Slot)
		if grp == nil || grp.ID <= 0 {
			continue
		}
		desiredStatus := StatusDisabled
		if cfg.ClientAPIKeys.IsSlotEnabled(spec.Slot) {
			desiredStatus = StatusActive
		}
		if grp.Status == desiredStatus {
			continue
		}
		grp.Status = desiredStatus
		if err := s.groupRepo.Update(ctx, grp); err != nil {
			return changedIDs, fmt.Errorf("sync default client llm group %s status to %s: %w", spec.GroupName, desiredStatus, err)
		}
		changedIDs = append(changedIDs, grp.ID)
	}
	return changedIDs, nil
}
