package midjourney

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	// 匹配四宫格 U1-U4 按钮文案。
	reGridULabel = regexp.MustCompile(`(?i)^U([1-4])$`)
	// 匹配四宫格 U1-U4 的标准 custom_id（如 MJ::JOB::upsample::2::<job_id>）。
	reGridUCustomID = regexp.MustCompile(`(?i)MJ::JOB::upsample::([1-4])::`)
	// 匹配 MJ 进度文本中的百分比，例如 "(31%)"、"(62%)"。
	reProgressPercent = regexp.MustCompile(`\((\d{1,3})%\)`)
	// 匹配单图返回文案中的象限标记，例如 "Image #2"。
	reSingleImageIndex = regexp.MustCompile(`(?i)Image\s*#\s*([1-4])\b`)
	// 匹配按钮文案中的 V1-V4 / U1-U4。
	reGridUVLabel = regexp.MustCompile(`(?i)^[UV][1-4]$`)
)

// ExtractGridUButtons 从四宫格完成消息的 components 中提取 U1..U4 按钮的动态 custom_id。
func ExtractGridUButtons(rows []discordActionRow) map[int]string {
	result := make(map[int]string, 4)
	for _, row := range rows {
		for _, comp := range row.Components {
			if comp.Type != componentTypeButton || comp.Disabled || comp.Style == buttonStyleLink {
				continue
			}
			cid := strings.TrimSpace(comp.CustomID)
			if cid == "" {
				continue
			}
			label := strings.TrimSpace(comp.Label)
			if m := reGridULabel.FindStringSubmatch(label); len(m) == 2 {
				if idx, err := strconv.Atoi(m[1]); err == nil && idx >= 1 && idx <= 4 {
					result[idx] = cid
					continue
				}
			}
			if m := reGridUCustomID.FindStringSubmatch(cid); len(m) == 2 {
				if idx, err := strconv.Atoi(m[1]); err == nil && idx >= 1 && idx <= 4 {
					if _, exists := result[idx]; !exists {
						result[idx] = cid
					}
				}
			}
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

type upscaleCandidate struct {
	priority int
	customID string
	label    string
}

// FindUpscale4KButton 从单图消息的 components 中动态查找 Midjourney V9 4K Upscale 按钮。
// 兼容策略：
//  1. 严格排除禁用按钮、外链按钮、旧四宫格 U1-U4、V1-V4、Vary/Variation、Pan、Zoom、Reroll、Video/Animate 等非放大按钮；
//  2. 优先匹配显式包含 "4K" 的 Upscale 按钮（Subtle/默认 优先于 Creative，确保忠实原图）；
//  3. 其次匹配包含 "Upscale"（或 custom_id 含 upsample/upscale 且非四宫格选图）的 Subtle / 通用 Upscale 按钮。
func FindUpscale4KButton(rows []discordActionRow) (customID string, label string, ok bool) {
	var best *upscaleCandidate

	for _, row := range rows {
		for _, comp := range row.Components {
			if comp.Type != componentTypeButton || comp.Disabled || comp.Style == buttonStyleLink {
				continue
			}
			cid := strings.TrimSpace(comp.CustomID)
			if cid == "" {
				continue
			}
			lbl := strings.TrimSpace(comp.Label)
			if isExcludedFromUpscale4K(lbl, cid) {
				continue
			}

			prio := scoreUpscale4KButton(lbl, cid)
			if prio <= 0 {
				continue
			}
			if best == nil || prio > best.priority {
				best = &upscaleCandidate{
					priority: prio,
					customID: cid,
					label:    lbl,
				}
			}
		}
	}

	if best == nil {
		return "", "", false
	}
	return best.customID, best.label, true
}

func isExcludedFromUpscale4K(label string, customID string) bool {
	if reGridUVLabel.MatchString(label) {
		return true
	}
	// 四宫格选图按钮（MJ::JOB::upsample::1..4::...）绝不能当成二次 4K 放大按钮。
	if reGridUCustomID.MatchString(customID) {
		return true
	}

	lowerLabel := strings.ToLower(label)
	lowerCID := strings.ToLower(customID)

	excludedLabelTokens := []string{
		"vary", "variation", "pan", "zoom", "outpaint", "reroll",
		"remix", "region", "inpaint", "animate", "video", "web",
		"bookmark", "favorite", "heart", "cancel", "delete", "redo",
	}
	for _, kw := range excludedLabelTokens {
		if strings.Contains(lowerLabel, kw) {
			return true
		}
	}

	excludedCIDTokens := []string{
		"variation", "high_variation", "low_variation", "pan_", "outpaint",
		"custom_zoom", "zoom", "reroll", "inpaint", "region", "video",
		"animate", "bookmark", "cancel", "solo_low_variation", "solo_high_variation",
	}
	for _, kw := range excludedCIDTokens {
		if strings.Contains(lowerCID, kw) {
			return true
		}
	}
	return false
}

func scoreUpscale4KButton(label string, customID string) int {
	lowerLabel := strings.ToLower(label)
	lowerCID := strings.ToLower(customID)

	has4KLabel := strings.Contains(lowerLabel, "4k")
	has4KCID := strings.Contains(lowerCID, "4k")
	hasUpscaleLabel := strings.Contains(lowerLabel, "upscale")
	hasUpscaleCID := strings.Contains(lowerCID, "upsample") || strings.Contains(lowerCID, "upscale")
	isCreative := strings.Contains(lowerLabel, "creative") || strings.Contains(lowerCID, "creative")
	isSubtle := strings.Contains(lowerLabel, "subtle") || strings.Contains(lowerCID, "subtle")

	// 优先级 1：明确标识 4K 的放大按钮（默认/Subtle 高于 Creative）。
	if (has4KLabel || has4KCID) && (has4KLabel || hasUpscaleLabel || hasUpscaleCID) {
		switch {
		case isSubtle:
			return 100
		case !isCreative:
			return 95
		default:
			return 85
		}
	}

	// 优先级 2：包含 Upscale 文案或 upsample/upscale custom_id 的按钮（V9 若调整文案为 "Upscale (Subtle)" / "Upscale" 同样兼容）。
	if hasUpscaleLabel || hasUpscaleCID {
		switch {
		case isSubtle:
			return 75
		case !isCreative:
			return 70
		default:
			return 60
		}
	}

	return 0
}

// ExtractProgressPercent 解析 Midjourney 消息中的百分比进度（0..100）。
func ExtractProgressPercent(content string) (int, bool) {
	m := reProgressPercent.FindStringSubmatch(content)
	if len(m) != 2 {
		return 0, false
	}
	v, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return v, true
}

// extractSingleImageIndex 解析单图消息内容中的象限编号（例如 "Image #2"）。
func extractSingleImageIndex(content string) (int, bool) {
	m := reSingleImageIndex.FindStringSubmatch(content)
	if len(m) != 2 {
		return 0, false
	}
	idx, err := strconv.Atoi(m[1])
	if err != nil || idx < 1 || idx > 4 {
		return 0, false
	}
	return idx, true
}

// isWaitingOrProgressContent 判断消息内容是否仍处于排队或生成中状态。
func isWaitingOrProgressContent(content string) bool {
	lower := strings.ToLower(content)
	if strings.Contains(lower, "(waiting to start)") ||
		strings.Contains(lower, "(paused)") ||
		strings.Contains(lower, "(stopped)") {
		return true
	}
	if pct, ok := ExtractProgressPercent(content); ok && pct < 100 {
		return true
	}
	return false
}

// pickMessageImageAttachment 从 Discord 消息附件中提取主图附件。
func pickMessageImageAttachment(msg *discordMessage) *discordAttachment {
	if msg == nil {
		return nil
	}
	for i := range msg.Attachments {
		att := &msg.Attachments[i]
		if strings.TrimSpace(att.URL) == "" {
			continue
		}
		ct := strings.ToLower(strings.TrimSpace(att.ContentType))
		if ct == "" || strings.HasPrefix(ct, "image/") {
			return att
		}
	}
	return nil
}
