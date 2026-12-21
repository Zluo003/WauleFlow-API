package midjourney

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// 已知无参布尔型 Midjourney 参数（不吞后续普通提示词）。
var mjBoolFlags = map[string]struct{}{
	"fast":      {},
	"relax":     {},
	"turbo":     {},
	"draft":     {},
	"hd":        {},
	"sd":        {},
	"raw":       {},
	"thinking":  {},
	"tile":      {},
	"stealth":   {},
	"public":    {},
	"video":     {},
	"uplight":   {},
	"upbeta":    {},
	"upanime":   {},
	"loop":      {},
	"end":       {},
	"test":      {},
	"testp":     {},
	"creative":  {},
	"same_seed": {},
	"sameseed":  {},
}

// 已知精确单值 Midjourney 参数（吞掉后续 1 个非 flag 词元）。
var mjSingleValueFlags = map[string]struct{}{
	"v":           {},
	"version":     {},
	"ar":          {},
	"aspect":      {},
	"c":           {},
	"chaos":       {},
	"s":           {},
	"stylize":     {},
	"w":           {},
	"weird":       {},
	"q":           {},
	"quality":     {},
	"r":           {},
	"repeat":      {},
	"iw":          {},
	"sw":          {},
	"ow":          {},
	"cw":          {},
	"seed":        {},
	"stop":        {},
	"exp":         {},
	"sv":          {},
	"motion":      {},
	"bs":          {},
	"oref_weight": {},
	"cref_weight": {},
	"sref_weight": {},
}

// 已知多值引用类参数（可跟多个 URL/代码/权重）。
var mjMultiRefFlags = map[string]struct{}{
	"sref": {},
	"oref": {},
	"cref": {},
}

// 已知 --style 枚举风格关键词。
var mjStyleKeywords = map[string]struct{}{
	"raw":        {},
	"cute":       {},
	"scenic":     {},
	"expressive": {},
	"original":   {},
	"random":     {},
}

var (
	// 匹配非 URL 词元内部粘连的 --<flag>（例如 "cat--v"、"猫--ar"、"scene,--hd"）。
	reAttachedFlag = regexp.MustCompile(`([^\s-])(--+[a-zA-Z])`)
	// 匹配标准 --<flag> 或 --<flag>=<value>。
	reFlagToken = regexp.MustCompile(`^--+([a-zA-Z][a-zA-Z0-9_-]*)(?:=(.*))?$`)
	// 匹配紧凑数字写法，如 --v9、--v6.1、--ar16:9、--c50、--s250、--q2、--w100、--r4、--iw2、--sw100、--cw100、--ow100、--stop80、--niji6、--exp50。
	reCompactInlineFlag = regexp.MustCompile(`^(?i)(v|version|niji|ar|aspect|c|chaos|s|stylize|w|weird|q|quality|r|repeat|iw|sw|ow|cw|seed|stop|exp|sv|bs)(\d+(?:[:.]\d+)?)$`)
	// 匹配数字/小数/比例/版本号/权重等常见参数值。
	reNumericOrRatioValue = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d+)?|\.\d+)(?::\d+(?:\.\d+)?)?$`)
	// 匹配合法画幅比例（如 1:1、16:9、21:9）。
	reValidAspectRatio = regexp.MustCompile(`^(\d+):(\d+)$`)
	// 匹配 --p / --profile 的 code（字母数字组合，通常含数字且长度 >= 4，或带连字符）。
	reProfileCode = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{3,31}$`)
)

// normalizePromptDashes 将全角/中文/Unicode 破折号归一化为标准双横线 "--"。
// 先替换双字符破折号避免 "——" 被拆成 "----"，再替换单字符破折号。
func normalizePromptDashes(raw string) string {
	replacer := strings.NewReplacer(
		"\u2014\u2014", "--", // 中文双破折号 ——
		"\u2013\u2013", "--", // 双 en-dash ––
		"\u2015\u2015", "--", // 双 horizontal bar ――
		"\uff0d\uff0d", "--", // 双全角减号 －－
		"\u2212\u2212", "--", // 双数学减号 −−
		"\u2014", "--", // em-dash —
		"\u2013", "--", // en-dash –
		"\u2015", "--", // horizontal bar ―
	)
	return replacer.Replace(raw)
}

// SanitizePrompt 强制清洗用户提示词，剥离所有双横线参数（含全角/中文破折号变体）及其参数值。
// 设计原则：仅允许服务端统一控制 --ar 与 --v 9，任何用户手写的 --fast/--hd/--v/--chaos/--stylize/--oref/--no 等全部剔除。
func SanitizePrompt(raw string) string {
	normalized := normalizePromptDashes(raw)
	rawTokens := strings.Fields(normalized)
	if len(rawTokens) == 0 {
		return ""
	}

	// 将非 URL 词元中粘连的 --flag 拆成独立词元，防止如 "赛博猫--v 6" 或 "cat—ar 16:9" 绕过剥离。
	tokens := make([]string, 0, len(rawTokens))
	for _, tok := range rawTokens {
		if isHTTPURL(tok) {
			tokens = append(tokens, tok)
			continue
		}
		expanded := reAttachedFlag.ReplaceAllString(tok, "$1 $2")
		parts := strings.Fields(expanded)
		tokens = append(tokens, parts...)
	}

	kept := make([]string, 0, len(tokens))
	for i := 0; i < len(tokens); {
		tok := tokens[i]

		// 处理 "-- v 9" / "— ar 16:9" 这种破折号和参数名之间意外带空格的写法。
		if isBareMultiDash(tok) && i+1 < len(tokens) && isKnownFlagName(strings.ToLower(tokens[i+1])) {
			merged := "--" + tokens[i+1]
			i = consumeFlag(tokens, i+1, merged)
			continue
		}

		if strings.HasPrefix(tok, "--") && reFlagToken.MatchString(tok) {
			i = consumeFlag(tokens, i, tok)
			continue
		}

		kept = append(kept, tok)
		i++
	}

	result := strings.Join(kept, " ")
	// 若因为剥离尾部参数导致末尾残留孤立的逗号分隔符，仅做轻微空白清理，不破坏正常句末标点。
	return strings.TrimSpace(result)
}

// BuildImaginePrompt 清洗提示词并按协议格式组装最终发送给 Midjourney V9 的提示词：
// [参考图URL列表空格分隔] <清洗后提示词> [--ar <ratio>(仅当显式传入且非空/非auto)] --v 9
func BuildImaginePrompt(rawPrompt string, aspectRatio string, referenceURLs []string) (string, error) {
	cleaned := SanitizePrompt(rawPrompt)
	if cleaned == "" {
		return "", &ProtocolError{
			Code:       "MJ_INVALID_PROMPT",
			Message:    "提示词清洗后不能为空",
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidPrompt,
		}
	}

	validRefs := make([]string, 0, len(referenceURLs))
	for _, rawRef := range referenceURLs {
		ref := strings.TrimSpace(rawRef)
		if ref == "" {
			continue
		}
		if err := validateReferenceURL(ref); err != nil {
			return "", err
		}
		validRefs = append(validRefs, ref)
	}

	ratio := strings.TrimSpace(aspectRatio)
	if ratio != "" && !strings.EqualFold(ratio, "auto") {
		if !isValidAspectRatio(ratio) {
			return "", &ProtocolError{
				Code:       "MJ_INVALID_ASPECT_RATIO",
				Message:    "画幅比例格式无效，仅支持正整数 W:H 格式（如 16:9）",
				HTTPStatus: http.StatusBadRequest,
				Sentinel:   ErrInvalidPrompt,
			}
		}
	} else {
		ratio = ""
	}

	parts := make([]string, 0, len(validRefs)+4)
	parts = append(parts, validRefs...)
	parts = append(parts, cleaned)
	if ratio != "" {
		parts = append(parts, "--ar", ratio)
	}
	parts = append(parts, "--v", "9")
	return strings.Join(parts, " "), nil
}

// consumeFlag 消费位于 idx 的参数 token 及其跟随参数值，返回下一个待处理的下标。
func consumeFlag(tokens []string, idx int, flagTok string) int {
	matches := reFlagToken.FindStringSubmatch(flagTok)
	if len(matches) < 2 {
		return idx + 1
	}
	name := strings.ToLower(matches[1])
	hasInlineEq := strings.Contains(flagTok, "=")

	// 内联赋值（--ar=16:9）或紧凑数字写法（--v9、--ar16:9、--c50）已在当前词元包含参数值，不吞后续词元。
	if hasInlineEq || reCompactInlineFlag.MatchString(name) {
		return idx + 1
	}

	next := idx + 1
	if next >= len(tokens) {
		return next
	}

	// 1. 已知布尔无参开关：绝不吞掉后面的普通提示词。
	if _, ok := mjBoolFlags[name]; ok {
		return next
	}

	// 2. --no：吞掉直到下一个 --flag 之前的所有负向描述词元。
	if name == "no" {
		for next < len(tokens) && !isFlagStart(tokens, next) {
			next++
		}
		return next
	}

	// 3. --niji：可选跟版本号（如 5/6/7）。
	if name == "niji" {
		if !isFlagStart(tokens, next) && (reNumericOrRatioValue.MatchString(tokens[next]) || strings.EqualFold(tokens[next], "journey")) {
			return next + 1
		}
		return next
	}

	// 4. 已知单值参数：吞 1 个非 flag 词元。
	if _, ok := mjSingleValueFlags[name]; ok {
		if !isFlagStart(tokens, next) {
			return next + 1
		}
		return next
	}

	// 5. 多值引用类参数（--sref / --oref / --cref）：至少吞 1 个值，后续若仍是 URL/数字/random/权重继续吞。
	if _, ok := mjMultiRefFlags[name]; ok {
		if isFlagStart(tokens, next) {
			return next
		}
		next++
		for next < len(tokens) && !isFlagStart(tokens, next) && isMultiRefContinuation(tokens[next]) {
			next++
		}
		return next
	}

	// 6. --style：吞 1 个非 flag 值，后续若是明确 style 关键字或短 style code 则继续吞。
	if name == "style" {
		if isFlagStart(tokens, next) {
			return next
		}
		next++
		for next < len(tokens) && !isFlagStart(tokens, next) && isStyleContinuation(tokens[next]) {
			next++
		}
		return next
	}

	// 7. --p / --profile：--profile 至少吞 1 个值；--p 吞掉符合 code 特征的词元，
	// 或位于参数边界（行尾/下一个 --flag 前）的单个纯 ASCII 标识符，同时避免误吞 "--p a cute cat" 中的自然语言。
	if name == "p" || name == "profile" {
		if isFlagStart(tokens, next) {
			return next
		}
		if name == "profile" {
			next++
			for next < len(tokens) && !isFlagStart(tokens, next) && isProfileCodeToken(tokens[next]) {
				next++
			}
			return next
		}
		if isProfileCodeToken(tokens[next]) || isTrailingASCIIIdentifier(tokens, next) {
			next++
			for next < len(tokens) && !isFlagStart(tokens, next) && isProfileCodeToken(tokens[next]) {
				next++
			}
		}
		return next
	}

	// 8. 未知双横线参数（前向兼容）：若下一词元明显是参数值（数字/比例/URL/布尔/权重）则一并剔除。
	if !isFlagStart(tokens, next) && isLikelyGenericFlagValue(tokens[next]) {
		return next + 1
	}
	return next
}

func isBareMultiDash(tok string) bool {
	if len(tok) < 2 {
		return false
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] != '-' {
			return false
		}
	}
	return true
}

func isFlagStart(tokens []string, idx int) bool {
	if idx < 0 || idx >= len(tokens) {
		return false
	}
	tok := tokens[idx]
	if strings.HasPrefix(tok, "--") && reFlagToken.MatchString(tok) {
		return true
	}
	if isBareMultiDash(tok) && idx+1 < len(tokens) && isKnownFlagName(strings.ToLower(tokens[idx+1])) {
		return true
	}
	return false
}

func isKnownFlagName(name string) bool {
	if _, ok := mjBoolFlags[name]; ok {
		return true
	}
	if _, ok := mjSingleValueFlags[name]; ok {
		return true
	}
	if _, ok := mjMultiRefFlags[name]; ok {
		return true
	}
	switch name {
	case "no", "niji", "style", "p", "profile":
		return true
	}
	return reCompactInlineFlag.MatchString(name)
}

func isHTTPURL(tok string) bool {
	lower := strings.ToLower(tok)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func isMultiRefContinuation(tok string) bool {
	if isHTTPURL(tok) {
		return true
	}
	if strings.EqualFold(tok, "random") {
		return true
	}
	if strings.Contains(tok, "::") {
		return true
	}
	return reNumericOrRatioValue.MatchString(tok)
}

func isStyleContinuation(tok string) bool {
	lower := strings.ToLower(tok)
	if _, ok := mjStyleKeywords[lower]; ok {
		return true
	}
	if strings.HasPrefix(lower, "random-") {
		return true
	}
	// 短 style code 如 4a / 4b / 4c（含数字且长度 <= 16）。
	return isProfileCodeToken(tok)
}

func isProfileCodeToken(tok string) bool {
	if !reProfileCode.MatchString(tok) {
		return false
	}
	hasDigit := false
	for i := 0; i < len(tok); i++ {
		if tok[i] >= '0' && tok[i] <= '9' {
			hasDigit = true
			break
		}
	}
	return hasDigit
}

func isTrailingASCIIIdentifier(tokens []string, idx int) bool {
	if idx < 0 || idx >= len(tokens) {
		return false
	}
	atBoundary := idx == len(tokens)-1 || isFlagStart(tokens, idx+1)
	if !atBoundary {
		return false
	}
	return reProfileCode.MatchString(tokens[idx])
}

func isLikelyGenericFlagValue(tok string) bool {
	if isHTTPURL(tok) {
		return true
	}
	if reNumericOrRatioValue.MatchString(tok) {
		return true
	}
	if strings.Contains(tok, "::") {
		return true
	}
	switch strings.ToLower(tok) {
	case "true", "false", "on", "off", "low", "medium", "high", "auto", "random":
		return true
	}
	return false
}

func isValidAspectRatio(ratio string) bool {
	m := reValidAspectRatio.FindStringSubmatch(ratio)
	if len(m) != 3 {
		return false
	}
	w, errW := strconv.Atoi(m[1])
	h, errH := strconv.Atoi(m[2])
	return errW == nil && errH == nil && w > 0 && h > 0 && w <= 10000 && h <= 10000
}

func validateReferenceURL(raw string) error {
	for i := 0; i < len(raw); i++ {
		if raw[i] <= 0x20 || raw[i] == 0x7f {
			return &ProtocolError{
				Code:       "MJ_INVALID_REFERENCE_URL",
				Message:    "参考图 URL 不能包含空白或控制字符",
				HTTPStatus: http.StatusBadRequest,
				Sentinel:   ErrInvalidPrompt,
			}
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return &ProtocolError{
			Code:       "MJ_INVALID_REFERENCE_URL",
			Message:    "参考图 URL 格式无效",
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidPrompt,
		}
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return &ProtocolError{
			Code:       "MJ_INVALID_REFERENCE_URL",
			Message:    "参考图 URL 仅支持 http/https 协议",
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidPrompt,
		}
	}
	return nil
}
