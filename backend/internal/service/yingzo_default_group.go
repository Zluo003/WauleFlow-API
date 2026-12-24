package service

import (
	"context"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

// DefaultYingzoGroupName 是系统内置默认全模态聚合分组名称（LLM / 图片 / 视频 / 音频）。
const DefaultYingzoGroupName = "yingzo"

// 客户端外部 LLM API 默认分组标识（对应 OpenAI / Gemini / Claude 三个独立分组）。
const (
	ClientLLMSlotOpenAI = "openai"
	ClientLLMSlotGemini = "gemini"
	ClientLLMSlotClaude = "claude"
)

// ClientLLMSlotSpec 描述一个客户端外部 LLM 默认分组槽位。
type ClientLLMSlotSpec struct {
	Slot        string
	Label       string
	GroupName   string
	Platform    string
	DefaultName string
}

var orderedClientLLMSlots = []ClientLLMSlotSpec{
	{
		Slot:        ClientLLMSlotOpenAI,
		Label:       "OpenAI",
		GroupName:   "openai",
		Platform:    PlatformOpenAI,
		DefaultName: "WauleFlow OpenAI API Key",
	},
	{
		Slot:        ClientLLMSlotGemini,
		Label:       "Gemini",
		GroupName:   "gemini",
		Platform:    PlatformGemini,
		DefaultName: "WauleFlow Gemini API Key",
	},
	{
		Slot:        ClientLLMSlotClaude,
		Label:       "Claude",
		GroupName:   "claude",
		Platform:    PlatformAnthropic,
		DefaultName: "WauleFlow Claude API Key",
	},
}

// ClientLLMSlotSpecs 返回按展示顺序排列的全部客户端外部 LLM 槽位定义。
func ClientLLMSlotSpecs() []ClientLLMSlotSpec {
	out := make([]ClientLLMSlotSpec, len(orderedClientLLMSlots))
	copy(out, orderedClientLLMSlots)
	return out
}

// NormalizeClientLLMSlot 将平台/槽位入参规范化为 openai / gemini / claude（兼容 anthropic 别名）。
func NormalizeClientLLMSlot(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ClientLLMSlotOpenAI:
		return ClientLLMSlotOpenAI
	case ClientLLMSlotGemini:
		return ClientLLMSlotGemini
	case ClientLLMSlotClaude, PlatformAnthropic:
		return ClientLLMSlotClaude
	default:
		return ""
	}
}

// GetClientLLMSlotSpec 按槽位名获取规格定义。
func GetClientLLMSlotSpec(raw string) (ClientLLMSlotSpec, bool) {
	slot := NormalizeClientLLMSlot(raw)
	for _, spec := range orderedClientLLMSlots {
		if spec.Slot == slot {
			return spec, true
		}
	}
	return ClientLLMSlotSpec{}, false
}

// ClientLLMSlotForGroup 判断分组是否对应内置的 openai / gemini / claude 外部 LLM 默认分组。
func ClientLLMSlotForGroup(group *Group) (ClientLLMSlotSpec, bool) {
	if group == nil || group.IsSubscriptionType() {
		return ClientLLMSlotSpec{}, false
	}
	name := strings.ToLower(strings.TrimSpace(group.Name))
	platform := strings.ToLower(strings.TrimSpace(group.Platform))
	for _, spec := range orderedClientLLMSlots {
		if name == spec.GroupName && platform == spec.Platform {
			return spec, true
		}
	}
	return ClientLLMSlotSpec{}, false
}

// IsDefaultClientLLMGroup 判断分组是否为系统内置的 openai / gemini / claude 外部 LLM 分组。
func IsDefaultClientLLMGroup(group *Group) bool {
	_, ok := ClientLLMSlotForGroup(group)
	return ok
}

// InferClientLLMSlotForModel 根据显式平台或模型名称前缀推断其归属的外部 LLM 槽位。
func InferClientLLMSlotForModel(modelID, platform string) string {
	if slot := NormalizeClientLLMSlot(platform); slot != "" {
		return slot
	}
	lower := strings.ToLower(strings.TrimSpace(modelID))
	if lower == "" {
		return ""
	}
	// 去除供应商前缀（如 openai/gpt-5、google/gemini-2.5-pro、anthropic/claude-sonnet-4）
	if slash := strings.LastIndex(lower, "/"); slash >= 0 && slash < len(lower)-1 {
		prefix := lower[:slash]
		if slot := NormalizeClientLLMSlot(prefix); slot != "" {
			return slot
		}
		if prefix == "google" {
			return ClientLLMSlotGemini
		}
		lower = lower[slash+1:]
	}
	switch {
	case strings.HasPrefix(lower, "claude"):
		return ClientLLMSlotClaude
	case strings.HasPrefix(lower, "gemini"), strings.HasPrefix(lower, "gemma"):
		return ClientLLMSlotGemini
	case strings.HasPrefix(lower, "gpt-"),
		strings.HasPrefix(lower, "gpt5"),
		strings.HasPrefix(lower, "chatgpt"),
		strings.HasPrefix(lower, "codex"),
		strings.HasPrefix(lower, "o1"),
		strings.HasPrefix(lower, "o3"),
		strings.HasPrefix(lower, "o4"):
		return ClientLLMSlotOpenAI
	default:
		return ""
	}
}

// FindClientLLMGroupBySlot 查找系统内置外部 LLM 默认分组（含 disabled 状态，便于后台开关控制与状态同步）。
func FindClientLLMGroupBySlot(ctx context.Context, groupRepo GroupRepository, rawSlot string) *Group {
	if groupRepo == nil {
		return nil
	}
	spec, ok := GetClientLLMSlotSpec(rawSlot)
	if !ok {
		return nil
	}
	groups, _, err := groupRepo.ListWithFilters(
		ctx,
		pagination.PaginationParams{Page: 1, PageSize: 100},
		spec.Platform,
		"",
		spec.GroupName,
		nil,
	)
	if err == nil {
		for i := range groups {
			g := &groups[i]
			if strings.EqualFold(strings.TrimSpace(g.Name), spec.GroupName) &&
				strings.EqualFold(strings.TrimSpace(g.Platform), spec.Platform) &&
				!g.IsSubscriptionType() {
				cp := *g
				return &cp
			}
		}
	}
	// 兼容仅实现 ListActive 的单测轻量 stub
	activeGroups, activeErr := groupRepo.ListActive(ctx)
	if activeErr == nil {
		for i := range activeGroups {
			g := &activeGroups[i]
			if strings.EqualFold(strings.TrimSpace(g.Name), spec.GroupName) &&
				strings.EqualFold(strings.TrimSpace(g.Platform), spec.Platform) &&
				!g.IsSubscriptionType() {
				cp := *g
				return &cp
			}
		}
	}
	return nil
}

// FindActiveYingzoCompositeGroup 查找活跃且非订阅制的默认 yingzo 聚合分组。
// 未配置 groupRepo 或未找到时返回 nil（兼容旧单测轻量 mock）。
func FindActiveYingzoCompositeGroup(ctx context.Context, groupRepo GroupRepository) *Group {
	if groupRepo == nil {
		return nil
	}
	groups, err := groupRepo.ListActive(ctx)
	if err != nil || len(groups) == 0 {
		return nil
	}
	for i := range groups {
		g := &groups[i]
		if strings.EqualFold(strings.TrimSpace(g.Name), DefaultYingzoGroupName) &&
			g.Platform == PlatformComposite &&
			g.IsActive() &&
			!g.IsSubscriptionType() {
			cp := *g
			return &cp
		}
	}
	return nil
}

// MergeDefaultYingzoGroupID 在找到活跃默认 yingzo 聚合分组时将其 ID 去重并入 groupIDs；
// 若未找到默认 yingzo 分组（例如旧单测 mock），原样返回 groupIDs 不破坏既有行为。
func MergeDefaultYingzoGroupID(ctx context.Context, groupRepo GroupRepository, groupIDs []int64) []int64 {
	yingzo := FindActiveYingzoCompositeGroup(ctx, groupRepo)
	if yingzo == nil || yingzo.ID <= 0 {
		return groupIDs
	}
	for _, id := range groupIDs {
		if id == yingzo.ID {
			return groupIDs
		}
	}
	merged := make([]int64, 0, len(groupIDs)+1)
	merged = append(merged, groupIDs...)
	merged = append(merged, yingzo.ID)
	return merged
}
