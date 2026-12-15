package service

import (
	"context"
	"strings"
)

// DefaultYingzoGroupName 是系统内置默认全模态聚合分组名称（LLM / 图片 / 视频 / 音频）。
const DefaultYingzoGroupName = "yingzo"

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
