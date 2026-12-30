package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultVipPromptBaseURL                  = "https://vipprompt.cn"
	vippromptUpstreamModelKling45Eco         = "Lz-kling-4.5-条"
	vippromptUpstreamModelHappyWanEco        = "happywan-官key"
	vippromptUpstreamModelHappyWanPrimeEco   = "happywan-prime-官key"
	vippromptUpstreamModelSeedance26Eco      = "Lz-sd-2.6"
	vippromptUpstreamModelSeedance26FlashEco = "Lz-sd-2.6-flash"
	vippromptMaxTaskIDLen                    = 120
)

// VipPromptVideoAdapter 适配狼帧统一视频生成协议（POST /v1/videos、GET /v1/videos/tasks/{id}）。
// 核心约束：
//  1. 支持 Kling 4.5 Preview 特价（默认 Lz-kling-4.5-条，仅文生与首/首尾帧，不支持参考模式与样片转正）；
//  2. 支持 HappyWan 特价（默认 happywan-官key）、HappyWan Prime 特价（默认 happywan-prime-官key）、
//     Seedance 2.6 特价（默认 Lz-sd-2.6）与 Seedance 2.6 Flash 特价（默认 Lz-sd-2.6-flash），能力对齐对应官方版：
//     支持文生、首/首尾帧、全能多模态参考（media 数组）与视频编辑（video_mode: "edit" + videoUrls）；
//  3. 所有模型均支持管理员自定义上游模型 ID（完整保留中文/标点/大小写）；
//  4. 严格按狼帧协议发送大写分辨率（480P / 720P / 1080P / 4K）、整数 duration、合法 X-LF-Task-ID，绝不发送 draft / generate_audio / seed / watermark；
//  5. 受理同时兼容 HTTP 200/202 且校验 ok/status，任务号按 id -> task_id -> taskId -> X-Task-Id 读取，不等待 upstreamTaskId；
//  6. 查询严格遵守狼帧文档红线：单次 404、succeeded 但无视频地址、failed 但 billingStatus == release_pending 均继续轮询而非提前终止；
//  7. 视频地址若为相对路径（如 /v/xxx.mp4）自动拼接站点地址，下载跟随 302 且跨域自动剥离 Authorization。
type VipPromptVideoAdapter struct {
	httpClient *http.Client
}

func NewVipPromptVideoAdapter(client *http.Client) *VipPromptVideoAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &VipPromptVideoAdapter{httpClient: client}
}

func (a *VipPromptVideoAdapter) Type() string {
	return VideoAdapterVipPrompt
}

func (a *VipPromptVideoAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		return defaultVipPromptBaseURL
	}
	for {
		trimmed := u
		trimmed = strings.TrimSuffix(trimmed, "/v1/videos/tasks")
		trimmed = strings.TrimRight(trimmed, "/")
		trimmed = strings.TrimSuffix(trimmed, "/v1/videos")
		trimmed = strings.TrimRight(trimmed, "/")
		trimmed = strings.TrimSuffix(trimmed, "/v1")
		trimmed = strings.TrimRight(trimmed, "/")
		if trimmed == u {
			break
		}
		u = trimmed
	}
	if u == "" {
		return defaultVipPromptBaseURL
	}
	return u
}

func isVipPromptKlingModel(logicalModel, configuredUpstream string) bool {
	if spec, ok := GetBuiltinVideoModelSpec(logicalModel); ok {
		return spec.ID == VideoModelKling45PreviewEco || spec.ID == VideoModelKling45Preview
	}
	lowerLogical := strings.ToLower(strings.TrimSpace(logicalModel))
	if lowerLogical != "" {
		return strings.Contains(lowerLogical, "kling")
	}
	lowerUp := strings.ToLower(strings.TrimSpace(configuredUpstream))
	return lowerUp == "" || strings.Contains(lowerUp, "kling")
}

func resolveVipPromptUpstreamModel(configuredUpstream, logicalModel string) string {
	trimmed := strings.TrimSpace(configuredUpstream)
	logicalTrimmed := strings.TrimSpace(logicalModel)
	if isVipPromptKlingModel(logicalTrimmed, trimmed) {
		if trimmed == "" ||
			strings.EqualFold(trimmed, VideoModelKling45PreviewEco) ||
			strings.EqualFold(trimmed, VideoModelKling45Preview) ||
			(logicalTrimmed != "" && strings.EqualFold(trimmed, logicalTrimmed)) {
			return vippromptUpstreamModelKling45Eco
		}
		return trimmed
	}
	if spec, ok := GetBuiltinVideoModelSpec(logicalTrimmed); ok {
		switch spec.ID {
		case VideoModelHappyWanEco:
			if trimmed == "" || strings.EqualFold(trimmed, VideoModelHappyWanEco) || strings.EqualFold(trimmed, logicalTrimmed) {
				return vippromptUpstreamModelHappyWanEco
			}
			return trimmed
		case VideoModelHappyWanPrimeEco:
			if trimmed == "" || strings.EqualFold(trimmed, VideoModelHappyWanPrimeEco) || strings.EqualFold(trimmed, logicalTrimmed) {
				return vippromptUpstreamModelHappyWanPrimeEco
			}
			return trimmed
		case VideoModelSeedance26Eco:
			if trimmed == "" || strings.EqualFold(trimmed, VideoModelSeedance26Eco) || strings.EqualFold(trimmed, logicalTrimmed) {
				return vippromptUpstreamModelSeedance26Eco
			}
			return trimmed
		case VideoModelSeedance26FlashEco:
			if trimmed == "" || strings.EqualFold(trimmed, VideoModelSeedance26FlashEco) || strings.EqualFold(trimmed, logicalTrimmed) {
				return vippromptUpstreamModelSeedance26FlashEco
			}
			return trimmed
		}
	}
	if trimmed != "" {
		return trimmed
	}
	return logicalTrimmed
}

// formatVipPromptResolution 按狼帧文档约定将分辨率转为大写后缀（如 480p -> 480P、1080p -> 1080P）。
func formatVipPromptResolution(res string) string {
	return strings.ToUpper(strings.TrimSpace(res))
}

// sanitizeVipPromptTaskID 规范化狼帧 X-LF-Task-ID 请求头：
// 仅保留英文字母、数字、点、下划线、冒号、短横线，首位须为英文字母或数字，最长 120 字符。
func sanitizeVipPromptTaskID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	buf := make([]byte, 0, len(trimmed))
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		isAlnum := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
		isAllowedPunct := ch == '.' || ch == '_' || ch == ':' || ch == '-'
		if isAlnum || isAllowedPunct {
			buf = append(buf, ch)
		} else {
			buf = append(buf, '-')
		}
	}
	s := string(buf)
	for len(s) > 0 {
		ch := s[0]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			break
		}
		s = s[1:]
	}
	if s == "" {
		return ""
	}
	if len(s) > vippromptMaxTaskIDLen {
		s = s[:vippromptMaxTaskIDLen]
	}
	return s
}

func resolveVipPromptURL(baseURL, rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return trimmed
	}
	if strings.HasPrefix(trimmed, "/") {
		return strings.TrimRight(baseURL, "/") + trimmed
	}
	return strings.TrimRight(baseURL, "/") + "/" + trimmed
}

func extractVipPromptErrorFields(body []byte) (string, string) {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return "", ""
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		if len(trimmed) > 300 {
			trimmed = trimmed[:300]
		}
		return "", trimmed
	}
	if errObj := videoAsMap(m["error"]); errObj != nil {
		msg := firstNonEmpty(videoAsString(errObj["message"]), videoAsString(m["message"]))
		code := firstNonEmpty(videoAsString(errObj["code"]), videoAsString(errObj["type"]))
		return code, msg
	}
	if errStr := videoAsString(m["error"]); errStr != "" {
		code := firstNonEmpty(videoAsString(m["code"]), videoAsString(m["type"]))
		return code, errStr
	}
	if msg := firstNonEmpty(videoAsString(m["message"]), videoAsString(m["detail"])); msg != "" {
		code := firstNonEmpty(videoAsString(m["code"]), videoAsString(m["type"]))
		return code, msg
	}
	return extractUpstreamErrorFields(body)
}

func classifyVipPromptHTTPError(status int, header http.Header, body []byte) *UpstreamVideoError {
	code, msg := extractVipPromptErrorFields(body)
	if msg == "" {
		msg = http.StatusText(status)
	}
	if code == "" {
		code = fmt.Sprintf("UPSTREAM_HTTP_%d", status)
	}
	retryAfter := parseRetryAfterSeconds(header)

	upErr := &UpstreamVideoError{
		HTTPStatus:        status,
		Code:              code,
		Message:           msg,
		RetryAfterSeconds: retryAfter,
	}

	switch {
	case status == http.StatusUnauthorized || status == http.StatusPaymentRequired || status == http.StatusForbidden:
		upErr.ShouldFailover = true
		upErr.ShouldCooldown = true
	case status == http.StatusNotFound:
		// 模型未授权或分组不可用时允许切换候选账号
		upErr.ShouldFailover = true
	case status == http.StatusRequestTimeout:
		upErr.ShouldFailover = true
		upErr.Transient = true
	case status == http.StatusTooManyRequests:
		upErr.ShouldFailover = true
		upErr.ShouldCooldown = true
		upErr.Transient = true
	case status >= 500:
		upErr.ShouldFailover = true
		upErr.ShouldCooldown = true
		upErr.Transient = true
	}
	return upErr
}

func vippromptPhaseProgress(status, phase string) int {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case "preparing":
		return 10
	case "submitting":
		return 15
	case "confirming":
		return 20
	case "queued":
		return 25
	case "generating":
		return 55
	case "saving":
		return 85
	case "settling":
		return 95
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "accepted", "queued":
		return 15
	case "running":
		return 50
	case "succeeded":
		return 100
	default:
		return 0
	}
}

func (a *VipPromptVideoAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedVideoJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("video job spec is required")
	}
	isKlingEco := isVipPromptKlingModel(spec.LogicalModel, spec.UpstreamModel)
	logicalLabel := firstNonEmpty(strings.TrimSpace(spec.LogicalModel), VideoModelKling45PreviewEco)

	if strings.TrimSpace(spec.DraftTaskID) != "" {
		return nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "DRAFT_MODE_NOT_SUPPORTED",
			Message:        fmt.Sprintf("%s does not support draft upgrade", logicalLabel),
			ShouldFailover: false,
		}
	}

	imageURLs := compactNonEmptyStrings(spec.ImageURLs)
	videoURLs := compactNonEmptyStrings(spec.VideoURLs)
	audioURLs := compactNonEmptyStrings(spec.AudioURLs)

	allAssetURLs := make([]string, 0, 2+len(imageURLs)+len(videoURLs)+len(audioURLs))
	allAssetURLs = append(allAssetURLs, spec.FirstFrameURL, spec.LastFrameURL)
	allAssetURLs = append(allAssetURLs, imageURLs...)
	allAssetURLs = append(allAssetURLs, videoURLs...)
	allAssetURLs = append(allAssetURLs, audioURLs...)
	if err := assertNoAssetURIs(allAssetURLs...); err != nil {
		return nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "INVALID_MEDIA_URI",
			Message:        err.Error(),
			ShouldFailover: false,
		}
	}
	if spec.LastFrameURL != "" && spec.FirstFrameURL == "" {
		return nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "FIRST_FRAME_REQUIRED",
			Message:        "last_frame requires first_frame",
			ShouldFailover: false,
		}
	}
	hasFrames := spec.FirstFrameURL != "" || spec.LastFrameURL != ""
	hasRefs := len(imageURLs) > 0 || len(videoURLs) > 0 || len(audioURLs) > 0
	if isKlingEco {
		if hasRefs {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "VIPPROMPT_UNSUPPORTED_REFERENCES",
				Message:        "kling-4.5-preview-eco only supports first_frame and last_frame images, not reference images, videos, or audios",
				ShouldFailover: false,
			}
		}
	} else if hasFrames && hasRefs {
		return nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "CONFLICTING_FRAME_AND_REFERENCES",
			Message:        "first_frame/last_frame cannot be mixed with reference images, videos, or audios",
			ShouldFailover: false,
		}
	}

	prompt := strings.TrimSpace(firstNonEmpty(spec.TranslatedPrompt, spec.Prompt))
	if prompt == "" {
		return nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "PROMPT_REQUIRED",
			Message:        "prompt is required for video generation",
			ShouldFailover: false,
		}
	}

	var res string
	var dur int
	var ratio string
	isEditMode := false
	if isKlingEco {
		res = NormalizeVideoResolution(spec.Resolution, "1080p")
		if res != "480p" && res != "1080p" {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_RESOLUTION",
				Message:        fmt.Sprintf("kling-4.5-preview-eco only supports 480p or 1080p resolution (got %q)", res),
				ShouldFailover: false,
			}
		}
		dur = spec.Duration
		if !spec.DurationExplicit && dur <= 0 {
			dur = 5
		}
		if dur < 4 || dur > 45 {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_DURATION",
				Message:        "kling-4.5-preview-eco duration must be an integer between 4 and 45 seconds",
				ShouldFailover: false,
			}
		}
		ratio = strings.ToLower(strings.TrimSpace(spec.Ratio))
		if ratio == "" {
			ratio = "16:9"
		}
		if !videoStringsContainsIgnoreCase(klingVideoRatios, ratio) {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_RATIO",
				Message:        fmt.Sprintf("kling-4.5-preview-eco does not support ratio %q", ratio),
				ShouldFailover: false,
			}
		}
	} else {
		builtinSpec, hasBuiltin := GetBuiltinVideoModelSpec(spec.LogicalModel)
		defaultRes := "720p"
		minDur, maxDur := 4, 45
		if hasBuiltin {
			if builtinSpec.DefaultResolution != "" {
				defaultRes = builtinSpec.DefaultResolution
			}
			if builtinSpec.MinDuration > 0 {
				minDur = builtinSpec.MinDuration
			}
			if builtinSpec.MaxDuration > 0 {
				maxDur = builtinSpec.MaxDuration
			}
			if builtinSpec.MaxRefImages > 0 && len(imageURLs) > builtinSpec.MaxRefImages {
				return nil, &UpstreamVideoError{
					HTTPStatus:     http.StatusBadRequest,
					Code:           "TOO_MANY_REFERENCE_IMAGES",
					Message:        fmt.Sprintf("%s supports at most %d reference images", logicalLabel, builtinSpec.MaxRefImages),
					ShouldFailover: false,
				}
			}
			if builtinSpec.MaxRefVideos > 0 && len(videoURLs) > builtinSpec.MaxRefVideos {
				return nil, &UpstreamVideoError{
					HTTPStatus:     http.StatusBadRequest,
					Code:           "TOO_MANY_REFERENCE_VIDEOS",
					Message:        fmt.Sprintf("%s supports at most %d reference videos", logicalLabel, builtinSpec.MaxRefVideos),
					ShouldFailover: false,
				}
			}
			if builtinSpec.MaxRefAudios > 0 && len(audioURLs) > builtinSpec.MaxRefAudios {
				return nil, &UpstreamVideoError{
					HTTPStatus:     http.StatusBadRequest,
					Code:           "TOO_MANY_REFERENCE_AUDIOS",
					Message:        fmt.Sprintf("%s supports at most %d reference audios", logicalLabel, builtinSpec.MaxRefAudios),
					ShouldFailover: false,
				}
			}
			if builtinSpec.MaxTotalRefs > 0 && len(imageURLs)+len(videoURLs)+len(audioURLs) > builtinSpec.MaxTotalRefs {
				return nil, &UpstreamVideoError{
					HTTPStatus:     http.StatusBadRequest,
					Code:           "TOO_MANY_REFERENCES",
					Message:        fmt.Sprintf("%s supports at most %d total references", logicalLabel, builtinSpec.MaxTotalRefs),
					ShouldFailover: false,
				}
			}
		}
		res = NormalizeVideoResolution(spec.Resolution, defaultRes)
		if hasBuiltin && len(builtinSpec.Resolutions) > 0 {
			if !videoStringsContainsIgnoreCase(builtinSpec.Resolutions, res) {
				return nil, &UpstreamVideoError{
					HTTPStatus:     http.StatusBadRequest,
					Code:           "INVALID_RESOLUTION",
					Message:        fmt.Sprintf("%s does not support resolution %q", logicalLabel, res),
					ShouldFailover: false,
				}
			}
		} else if res != "480p" && res != "720p" && res != "1080p" && res != "4k" {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_RESOLUTION",
				Message:        fmt.Sprintf("%s does not support resolution %q", logicalLabel, res),
				ShouldFailover: false,
			}
		}

		isEditMode = strings.EqualFold(strings.TrimSpace(spec.TaskType), "edit") && len(videoURLs) > 0 && !hasFrames
		if spec.DurationExplicit && spec.Duration > 0 && (spec.Duration < minDur || spec.Duration > maxDur) {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_DURATION",
				Message:        fmt.Sprintf("%s duration must be an integer between %d and %d seconds", logicalLabel, minDur, maxDur),
				ShouldFailover: false,
			}
		}
		if isEditMode && (!spec.DurationExplicit || spec.Duration <= 0) && len(spec.InputVideoDurations) > 0 && spec.InputVideoDurations[0] > 0 {
			// 狼帧文档 4.5：视频编辑模式按原视频实测时长向上取整为整数秒
			dur = int(math.Ceil(spec.InputVideoDurations[0]))
		} else {
			dur = ResolveHappyWanDuration(spec)
		}
		if dur < minDur {
			dur = minDur
		}
		if dur > maxDur {
			dur = maxDur
		}

		if isEditMode {
			// 狼帧文档 4.5：编辑模式固定填 adaptive 跟随原片画幅
			ratio = "adaptive"
		} else {
			allowedRatios := standardVideoRatios
			if hasBuiltin && len(builtinSpec.Ratios) > 0 {
				allowedRatios = builtinSpec.Ratios
			}
			rawRatio := strings.ToLower(strings.TrimSpace(spec.Ratio))
			if rawRatio == "auto" {
				rawRatio = "adaptive"
			}
			if rawRatio != "" && !videoStringsContainsIgnoreCase(allowedRatios, rawRatio) {
				return nil, &UpstreamVideoError{
					HTTPStatus:     http.StatusBadRequest,
					Code:           "INVALID_RATIO",
					Message:        fmt.Sprintf("%s does not support ratio %q", logicalLabel, rawRatio),
					ShouldFailover: false,
				}
			}
			ratio = ResolveSafeRatioForNonVideoAdaptive(rawRatio, len(videoURLs) > 0, spec.InputMeta)
			if !videoStringsContainsIgnoreCase(allowedRatios, ratio) {
				ratio = "16:9"
			}
		}
	}

	upstreamModel := resolveVipPromptUpstreamModel(spec.UpstreamModel, spec.LogicalModel)
	// 严格遵守狼帧统一视频协议：
	// - resolution 使用大写 P（如 480P / 720P / 1080P），duration 为整数；
	// - 绝不发送 draft / generate_audio / seed / watermark。
	body := map[string]any{
		"model":      upstreamModel,
		"prompt":     prompt,
		"resolution": formatVipPromptResolution(res),
		"duration":   dur,
		"ratio":      ratio,
	}
	switch {
	case isEditMode:
		// 狼帧文档 4.5：视频编辑模式顶层填 video_mode="edit" 与 videoUrls=["原片地址"]，不重复放进 media
		body["video_mode"] = "edit"
		body["videoUrls"] = []string{videoURLs[0]}
	case hasFrames:
		// 狼帧文档 4.3：指定首帧或首尾帧，省略 media / video_mode / videoUrls
		if spec.FirstFrameURL != "" {
			body["first_frame_url"] = spec.FirstFrameURL
		}
		if spec.LastFrameURL != "" {
			body["last_frame_url"] = spec.LastFrameURL
		}
	case hasRefs:
		// 狼帧文档 4.2 & 4.4：全能参考（图/视频/音频）统一放入顶层 media 数组
		mediaItems := make([]map[string]any, 0, len(imageURLs)+len(videoURLs)+len(audioURLs))
		for _, u := range imageURLs {
			mediaItems = append(mediaItems, map[string]any{"type": "reference_image", "url": u})
		}
		for _, u := range videoURLs {
			mediaItems = append(mediaItems, map[string]any{"type": "reference_video", "url": u})
		}
		for _, u := range audioURLs {
			mediaItems = append(mediaItems, map[string]any{"type": "reference_audio", "url": u})
		}
		body["media"] = mediaItems
	}

	headers := map[string]string{}
	if lfTaskID := sanitizeVipPromptTaskID(firstNonEmpty(spec.TaskID, spec.IdempotencyKey)); lfTaskID != "" {
		headers["X-LF-Task-ID"] = lfTaskID
	}

	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/videos"
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodPost, endpoint, creds.APIKey, headers, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, classifyVipPromptHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("invalid vipprompt create response: %w", err)
	}
	if okVal, hasOK := parsed["ok"].(bool); hasOK && !okVal {
		_, msg := extractVipPromptErrorFields(respBody)
		return nil, &UpstreamVideoError{
			HTTPStatus:     status,
			Code:           "UPSTREAM_REJECTED",
			Message:        firstNonEmpty(msg, "vipprompt rejected video task"),
			ShouldFailover: false,
		}
	}
	rawStatus := strings.ToLower(strings.TrimSpace(videoAsString(parsed["status"])))
	if rawStatus == "failed" {
		_, msg := extractVipPromptErrorFields(respBody)
		return nil, &UpstreamVideoError{
			HTTPStatus:     status,
			Code:           "UPSTREAM_FAILED",
			Message:        firstNonEmpty(msg, "vipprompt video generation failed"),
			ShouldFailover: false,
		}
	}

	upstreamID := firstNonEmpty(
		videoAsString(parsed["id"]),
		videoAsString(parsed["task_id"]),
		videoAsString(parsed["taskId"]),
		strings.TrimSpace(hdr.Get("X-Task-Id")),
	)
	if upstreamID == "" {
		return nil, errors.New("vipprompt create response missing task id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func (a *VipPromptVideoAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedVideoJobSpec) (*MediaProviderPollResult, error) {
	base := a.normalizeBaseURL(creds.BaseURL)
	endpoint := base + "/v1/videos/tasks/" + url.PathEscape(upstreamTaskID)
	headers := map[string]string{}
	if lfTaskID := sanitizeVipPromptTaskID(upstreamTaskID); lfTaskID != "" {
		headers["X-LF-Task-ID"] = lfTaskID
	}

	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodGet, endpoint, creds.APIKey, headers, nil)
	if err != nil {
		var upErr *UpstreamVideoError
		if errors.As(err, &upErr) && upErr.Transient {
			return &MediaProviderPollResult{
				Status:            MediaTaskStatusRunning,
				TransientRetry:    true,
				RetryAfterSeconds: upErr.RetryAfterSeconds,
			}, nil
		}
		return nil, err
	}
	// 狼帧文档 5.2 & 6.1：单次 404 不得作为生成失败或退款凭证，原请求可能仍在落库传输，应保持状态继续轮询
	if status == http.StatusNotFound || status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 {
		return &MediaProviderPollResult{
			Status:            MediaTaskStatusRunning,
			TransientRetry:    true,
			RetryAfterSeconds: parseRetryAfterSeconds(hdr),
		}, nil
	}
	if status != http.StatusOK && status != http.StatusAccepted {
		return nil, classifyVipPromptHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return &MediaProviderPollResult{Status: MediaTaskStatusRunning, TransientRetry: true}, nil
	}

	rawStatus := strings.ToLower(strings.TrimSpace(videoAsString(parsed["status"])))
	phase := strings.ToLower(strings.TrimSpace(videoAsString(parsed["phase"])))
	billingStatus := strings.ToLower(strings.TrimSpace(videoAsString(parsed["billingStatus"])))

	if okVal, hasOK := parsed["ok"].(bool); hasOK && !okVal && rawStatus != "failed" {
		return &MediaProviderPollResult{Status: MediaTaskStatusRunning, TransientRetry: true}, nil
	}

	actualDur := firstPositiveInt(
		videoAsInt(parsed["duration"]),
		videoAsInt(parsed["seconds"]),
	)
	res := &MediaProviderPollResult{
		Progress:         vippromptPhaseProgress(rawStatus, phase),
		ActualDuration:   actualDur,
		ActualResolution: strings.ToLower(strings.TrimSpace(videoAsString(parsed["resolution"]))),
		ActualRatio:      strings.TrimSpace(videoAsString(parsed["ratio"])),
	}

	switch rawStatus {
	case "accepted", "queued":
		res.Status = MediaTaskStatusQueued
	case "running", "":
		res.Status = MediaTaskStatusRunning
	case "succeeded":
		videoURL := resolveVipPromptURL(base, firstNonEmpty(
			videoAsString(parsed["video_url"]),
			videoAsString(parsed["download_url"]),
		))
		// 狼帧文档 5.2 & 5.5：succeeded 但结果地址为空时保留原单继续轮询，不得误判失败
		if videoURL == "" {
			res.Status = MediaTaskStatusRunning
			res.TransientRetry = true
			return res, nil
		}
		res.Status = MediaTaskStatusSucceeded
		res.Progress = 100
		res.Outputs = []MediaProviderOutputBlob{{
			Index:      0,
			MimeType:   "video/mp4",
			SourceURL:  videoURL,
			DurationMS: int64(actualDur) * 1000,
		}}
		if actualDur > 0 {
			res.Usage = &MediaTaskUsage{
				BillingMode:     VideoBillingModePerSecond,
				DurationSeconds: actualDur,
				BillingSeconds:  actualDur,
				Currency:        "CNY",
			}
		}
	case "failed":
		// 狼帧文档 5.4 & 5.5：billingStatus 为 release_pending 时退款尚在处理，继续查原单直到释放完成
		if billingStatus == "release_pending" {
			res.Status = MediaTaskStatusRunning
			res.TransientRetry = true
			return res, nil
		}
		res.Status = MediaTaskStatusFailed
		res.ErrorCode = "UPSTREAM_FAILED"
		_, errMsg := extractVipPromptErrorFields(respBody)
		res.ErrorMessage = firstNonEmpty(errMsg, "upstream video generation failed")
	default:
		res.Status = MediaTaskStatusRunning
	}

	return res, nil
}

// DownloadContent 作为成片直链下载失败时的降级通道：先重查原任务获取最新结果地址，再跟随 302 下载（跨域自动剥离 Authorization）。
func (a *VipPromptVideoAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, error) {
	poll, err := a.Poll(ctx, creds, upstreamTaskID, nil)
	if err != nil {
		return nil, "", err
	}
	if len(poll.Outputs) == 0 || strings.TrimSpace(poll.Outputs[0].SourceURL) == "" {
		return nil, "", errors.New("vipprompt video output url is empty")
	}
	return downloadVideoBinary(ctx, a.httpClient, poll.Outputs[0].SourceURL, creds.APIKey)
}

func (a *VipPromptVideoAdapter) Cancel(_ context.Context, _ VideoAccountCredentials, _ string) error {
	return nil
}

// TestConnection 零扣费探测狼帧 Bearer 鉴权与连通性（GET /v1/models）。
func (a *VipPromptVideoAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
	start := time.Now()
	base := a.normalizeBaseURL(creds.BaseURL)

	status, _, body, err := doJSONRequest(ctx, a.httpClient, http.MethodGet, base+"/v1/models", creds.APIKey, nil, nil)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  latency,
			HTTPStatus: http.StatusBadGateway,
			Message:    "网络不可达: " + err.Error(),
		}, nil
	}
	if status == http.StatusOK {
		detected := extractModelsFromOpenAIModelsBody(body)
		if len(detected) == 0 {
			detected = []string{vippromptUpstreamModelKling45Eco}
		}
		return &MediaAccountTestResult{
			OK:             true,
			LatencyMS:      latency,
			HTTPStatus:     status,
			Message:        "连接正常，鉴权通过",
			DetectedModels: detected,
		}, nil
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusPaymentRequired {
		_, msg := extractVipPromptErrorFields(body)
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  latency,
			HTTPStatus: status,
			Message:    firstNonEmpty("鉴权失败: "+msg, "API Key 无效或无权限"),
		}, nil
	}
	_, msg := extractVipPromptErrorFields(body)
	return &MediaAccountTestResult{
		OK:         false,
		LatencyMS:  latency,
		HTTPStatus: status,
		Message:    firstNonEmpty(msg, fmt.Sprintf("上游返回 HTTP %d", status)),
	}, nil
}
