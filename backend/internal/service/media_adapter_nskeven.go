package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultNSKevenBaseURL           = "https://newapi.nskeven.uk"
	nskevenUpstreamModelKling480    = "kling-4.5-preview"
	nskevenUpstreamModelKling108    = "kling-4.5-preview-1080p"
	nskevenUpstreamModelHappyWanEco = "happywan-nn"
	nskevenUpstreamModelMagi25Eco   = "magi-2.5"
)

// NSKevenVideoAdapter 适配 NSKeven 视频生成协议（POST /v1/video/generations、GET /v1/video/generations/{id}、GET /v1/videos/{id}/content）。
// 核心约束：
// 1. kling-4.5-preview-eco：按分辨率自动映射双上游模型（480p -> kling-4.5-preview，1080p -> kling-4.5-preview-1080p），支持账号自定义上游覆盖，仅支持文生与首/首尾帧；
// 2. happywan-eco：默认上游模型 happywan-nn（支持管理员自定义上游模型名），能力对齐官方 HappyWan（480p/720p/1080p、4-45s、首尾帧及多模态参考）；
// 3. magi-2.5-eco：默认上游模型 magi-2.5（支持管理员自定义上游模型名），仅支持 1080p、4-30s、原声人脸与 50 图/10 视频/10 音频参考；
// 4. 按 NSKeven 文档 4.1/4.2/4.3 根据上游模型前缀自动匹配素材字段位置；seconds 必须以字符串发送（如 "5"、"8"），绝不传数字；
// 5. 严禁样片转正（拒绝 draft_task_id）与发送 draft / generate_audio / seed / watermark；严禁传入 asset:// URI；
// 6. 轮询严格仅以 data.status（大写枚举）判定成败，绝不依据 data.data.status / progress / fail_reason 是否为空判断；
// 7. 成功终态强制走带 Bearer 鉴权的 GET /v1/videos/{id}/content 下载成片转存 OSS，避免裸连 result_url 触发 401。
type NSKevenVideoAdapter struct {
	httpClient *http.Client
}

func NewNSKevenVideoAdapter(client *http.Client) *NSKevenVideoAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &NSKevenVideoAdapter{httpClient: client}
}

func (a *NSKevenVideoAdapter) Type() string {
	return VideoAdapterNSKeven
}

func (a *NSKevenVideoAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		return defaultNSKevenBaseURL
	}
	for {
		trimmed := u
		trimmed = strings.TrimSuffix(trimmed, "/v1/video/generations")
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
		return defaultNSKevenBaseURL
	}
	return u
}

func isNSKevenKlingModel(logicalModel, configuredUpstream string) bool {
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

func isNSKevenDoubaoSeedanceUpstream(upstreamModel string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(upstreamModel)), "doubao-seedance-")
}

func isNSKevenFastLineUpstream(upstreamModel string) bool {
	lower := strings.ToLower(strings.TrimSpace(upstreamModel))
	return strings.HasPrefix(lower, "sd-2-") ||
		strings.HasPrefix(lower, "sd-2.5-") ||
		strings.HasPrefix(lower, "wan-3.0-")
}

// resolveNSKevenUpstreamModel 解析最终发往 NSKeven 的上游模型名：
// - kling-4.5-preview-eco：留空或保持 kling-4.5-preview / 逻辑名时，480p -> kling-4.5-preview、1080p -> kling-4.5-preview-1080p；自定义上游名原样保留；
// - happywan-eco：管理员自定义了非逻辑名上游时原样保留，留空或与逻辑名同名时默认使用 happywan-nn；
// - 其他模型：优先使用 configuredUpstream，否则回退 logicalModel。
func resolveNSKevenUpstreamModel(configuredUpstream, logicalModel, resolution string) string {
	trimmed := strings.TrimSpace(configuredUpstream)
	lower := strings.ToLower(trimmed)
	logicalTrimmed := strings.TrimSpace(logicalModel)

	if isNSKevenKlingModel(logicalTrimmed, trimmed) {
		isDefaultAuto := trimmed == "" ||
			lower == VideoModelKling45Preview ||
			lower == VideoModelKling45PreviewEco ||
			(logicalTrimmed != "" && strings.EqualFold(trimmed, logicalTrimmed))
		if !isDefaultAuto {
			return trimmed
		}
		if strings.EqualFold(strings.TrimSpace(resolution), "480p") {
			return nskevenUpstreamModelKling480
		}
		return nskevenUpstreamModelKling108
	}

	if spec, ok := GetBuiltinVideoModelSpec(logicalTrimmed); ok {
		switch spec.ID {
		case VideoModelHappyWanEco:
			if trimmed == "" || strings.EqualFold(trimmed, VideoModelHappyWanEco) || strings.EqualFold(trimmed, logicalTrimmed) {
				return nskevenUpstreamModelHappyWanEco
			}
			return trimmed
		case VideoModelMagi25Eco:
			if trimmed == "" || strings.EqualFold(trimmed, VideoModelMagi25Eco) || strings.EqualFold(trimmed, logicalTrimmed) {
				return nskevenUpstreamModelMagi25Eco
			}
			return trimmed
		}
	}

	if trimmed != "" {
		return trimmed
	}
	return logicalTrimmed
}

// classifyNSKevenHTTPError 按 NSKeven 第八章错误特征分类：
// - 以 error.message 为准（error.code 可能为空字符串）；
// - 403 区分「提交任务超时 / timeout」（可 failover、暂态不永久拉黑）与余额/权限不足（可 failover 并冷却问题账号）；
// - 503 model_not_found / 429 / 5xx 均标记 ShouldFailover。
func classifyNSKevenHTTPError(status int, header http.Header, body []byte) *UpstreamVideoError {
	code, msg := extractNSKevenErrorFields(body)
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

	lowerMsg := strings.ToLower(msg)
	lowerCode := strings.ToLower(code)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusPaymentRequired:
		upErr.ShouldFailover = true
		upErr.ShouldCooldown = true
	case status == http.StatusForbidden:
		upErr.ShouldFailover = true
		if isNSKevenTimeoutMessage(lowerMsg, lowerCode) {
			// 提交任务超时属于瞬态上游超时：触发切换候选账号，不将其误判为额度不足而长时间冷却
			upErr.Transient = true
			upErr.ShouldCooldown = false
		} else {
			// 额度不足 / 权限不足：切换候选账号并冷却当前问题账号
			upErr.Transient = false
			upErr.ShouldCooldown = true
		}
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
		if status == http.StatusServiceUnavailable && (strings.Contains(lowerCode, "model_not_found") || strings.Contains(lowerMsg, "model_not_found") || strings.Contains(lowerMsg, "无可用渠道")) {
			upErr.Code = "model_not_found"
		}
	}
	return upErr
}

func isNSKevenTimeoutMessage(lowerMsg, lowerCode string) bool {
	return strings.Contains(lowerMsg, "提交任务超时") ||
		strings.Contains(lowerMsg, "timeout") ||
		strings.Contains(lowerMsg, "timed out") ||
		strings.Contains(lowerMsg, "deadline exceeded") ||
		strings.Contains(lowerCode, "timeout")
}

func extractNSKevenErrorFields(body []byte) (string, string) {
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
	if msg := firstNonEmpty(videoAsString(m["message"]), videoAsString(m["fail_reason"]), videoAsString(m["error_message"])); msg != "" {
		code := firstNonEmpty(videoAsString(m["code"]), videoAsString(m["error"]))
		return code, msg
	}
	return extractUpstreamErrorFields(body)
}

func (a *NSKevenVideoAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedVideoJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("video job spec is required")
	}
	isKlingEco := isNSKevenKlingModel(spec.LogicalModel, spec.UpstreamModel)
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
				Code:           "NSKEVEN_UNSUPPORTED_REFERENCES",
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
		if spec.DurationExplicit && spec.Duration > 0 && (spec.Duration < minDur || spec.Duration > maxDur) {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_DURATION",
				Message:        fmt.Sprintf("%s duration must be an integer between %d and %d seconds", logicalLabel, minDur, maxDur),
				ShouldFailover: false,
			}
		}
		dur = ResolveHappyWanDuration(spec)
		if dur < minDur {
			dur = minDur
		}
		if dur > maxDur {
			dur = maxDur
		}
		rawRatio := strings.ToLower(strings.TrimSpace(spec.Ratio))
		if rawRatio == "auto" {
			rawRatio = "adaptive"
		}
		if rawRatio != "" && !videoStringsContainsIgnoreCase(standardVideoRatios, rawRatio) {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_RATIO",
				Message:        fmt.Sprintf("%s does not support ratio %q", logicalLabel, rawRatio),
				ShouldFailover: false,
			}
		}
		ratio = ResolveSafeRatioForNonVideoAdaptive(rawRatio, len(videoURLs) > 0, spec.InputMeta)
	}

	upstreamModel := resolveNSKevenUpstreamModel(spec.UpstreamModel, spec.LogicalModel, res)
	// 严格遵守 NSKeven 协议：seconds 必须为字符串；绝不发送 draft / generate_audio / seed / watermark
	body := map[string]any{
		"model":   upstreamModel,
		"prompt":  prompt,
		"seconds": strconv.Itoa(dur),
	}

	switch {
	case isNSKevenDoubaoSeedanceUpstream(upstreamModel):
		// NSKeven 文档 4.2：豆包 Seedance 系列将 resolution、ratio、content 全部置于 metadata 内
		meta := map[string]any{
			"resolution": res,
		}
		if ratio != "" && ratio != "adaptive" {
			meta["ratio"] = ratio
		}
		content := make([]map[string]any, 0, 2+len(imageURLs)+len(videoURLs)+len(audioURLs))
		if spec.FirstFrameURL != "" {
			content = append(content, map[string]any{
				"type":      "image_url",
				"image_url": map[string]any{"url": spec.FirstFrameURL},
				"role":      "first_frame",
			})
		}
		if spec.LastFrameURL != "" {
			content = append(content, map[string]any{
				"type":      "image_url",
				"image_url": map[string]any{"url": spec.LastFrameURL},
				"role":      "last_frame",
			})
		}
		for _, imgURL := range imageURLs {
			content = append(content, map[string]any{
				"type":      "image_url",
				"image_url": map[string]any{"url": imgURL},
				"role":      "reference_image",
			})
		}
		for _, vidURL := range videoURLs {
			content = append(content, map[string]any{
				"type":      "video_url",
				"video_url": map[string]any{"url": vidURL},
				"role":      "reference_video",
			})
		}
		for _, audURL := range audioURLs {
			content = append(content, map[string]any{
				"type":      "audio_url",
				"audio_url": map[string]any{"url": audURL},
				"role":      "reference_audio",
			})
		}
		if len(content) > 0 {
			meta["content"] = content
		}
		body["metadata"] = meta

	case isNSKevenFastLineUpstream(upstreamModel):
		// NSKeven 文档 4.3：快线系列（sd-2-* / sd-2.5-* / wan-3.0-*）参考图放顶层 images，参考视频/音频放 metadata.videos / metadata.audios
		body["resolution"] = res
		if ratio != "" && ratio != "adaptive" {
			body["aspect_ratio"] = ratio
		}
		if spec.FirstFrameURL != "" {
			body["first_frame_url"] = spec.FirstFrameURL
		}
		if spec.LastFrameURL != "" {
			body["last_frame_url"] = spec.LastFrameURL
		}
		if len(imageURLs) > 0 {
			body["images"] = imageURLs
		}
		meta := map[string]any{}
		if len(videoURLs) > 0 {
			meta["videos"] = videoURLs
		}
		if len(audioURLs) > 0 {
			meta["audios"] = audioURLs
		}
		if len(meta) > 0 {
			body["metadata"] = meta
		}

	default:
		// NSKeven 文档 4.1：通用扁平字段（适用于 kling-4.5-preview、happywan-nn 及大部分自定义模型）
		body["resolution"] = res
		if ratio != "" && ratio != "adaptive" {
			body["aspect_ratio"] = ratio
		}
		if spec.FirstFrameURL != "" {
			body["first_frame_url"] = spec.FirstFrameURL
		}
		if spec.LastFrameURL != "" {
			body["last_frame_url"] = spec.LastFrameURL
		}
		if len(imageURLs) > 0 {
			body["images"] = imageURLs
		}
		if len(videoURLs) > 0 {
			body["videos"] = videoURLs
		}
		if len(audioURLs) > 0 {
			body["audios"] = audioURLs
		}
	}

	headers := map[string]string{}
	if spec.IdempotencyKey != "" {
		headers["Idempotency-Key"] = spec.IdempotencyKey
	}

	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/video/generations"
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodPost, endpoint, creds.APIKey, headers, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, classifyNSKevenHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("invalid nskeven create response: %w", err)
	}
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		if id := firstNonEmpty(videoAsString(dataObj["task_id"]), videoAsString(dataObj["id"])); id != "" {
			return &MediaProviderSubmitResult{
				UpstreamTaskID: id,
				Status:         MediaTaskStatusSubmitted,
			}, nil
		}
	}
	upstreamID := firstNonEmpty(videoAsString(parsed["task_id"]), videoAsString(parsed["id"]))
	if upstreamID == "" {
		return nil, errors.New("nskeven create response missing task_id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func parseNSKevenProgress(raw any) int {
	if raw == nil {
		return 0
	}
	if f, ok := toFloat64(raw); ok {
		p := int(f)
		if p < 0 {
			return 0
		}
		if p > 100 {
			return 100
		}
		return p
	}
	if s, ok := raw.(string); ok {
		cleaned := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
		if f, err := strconv.ParseFloat(cleaned, 64); err == nil {
			p := int(f)
			if p < 0 {
				return 0
			}
			if p > 100 {
				return 100
			}
			return p
		}
	}
	return 0
}

func (a *NSKevenVideoAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedVideoJobSpec) (*MediaProviderPollResult, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/video/generations/" + url.PathEscape(upstreamTaskID)
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodGet, endpoint, creds.APIKey, nil, nil)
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
	if status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 {
		return &MediaProviderPollResult{
			Status:            MediaTaskStatusRunning,
			TransientRetry:    true,
			RetryAfterSeconds: parseRetryAfterSeconds(hdr),
		}, nil
	}
	if status < 200 || status >= 300 {
		return nil, classifyNSKevenHTTPError(status, hdr, respBody)
	}

	var root map[string]any
	if err := json.Unmarshal(respBody, &root); err != nil {
		return &MediaProviderPollResult{Status: MediaTaskStatusRunning, TransientRetry: true}, nil
	}
	// 严格仅从顶层 data 对象读取 data.status（绝不穿透到内层 data.data.status，也绝不依据 progress 或 fail_reason 判成败）
	dataObj := videoAsMap(root["data"])
	if dataObj == nil {
		dataObj = root
	}

	rawStatus := strings.ToUpper(strings.TrimSpace(videoAsString(dataObj["status"])))
	innerObj := videoAsMap(dataObj["data"])
	actualDur := firstPositiveInt(
		videoAsInt(dataObj["duration"]),
		videoAsInt(dataObj["seconds"]),
		videoAsInt(innerObj["duration"]),
		videoAsInt(innerObj["seconds"]),
	)

	res := &MediaProviderPollResult{
		Progress:         parseNSKevenProgress(dataObj["progress"]),
		ActualDuration:   actualDur,
		ActualResolution: strings.ToLower(firstNonEmpty(videoAsString(dataObj["resolution"]), videoAsString(innerObj["resolution"]))),
		ActualRatio:      firstNonEmpty(videoAsString(dataObj["aspect_ratio"]), videoAsString(dataObj["ratio"]), videoAsString(innerObj["aspect_ratio"])),
	}

	switch rawStatus {
	case "NOT_START", "SUBMITTED", "QUEUED":
		res.Status = MediaTaskStatusQueued
	case "IN_PROGRESS", "UNKNOWN", "":
		res.Status = MediaTaskStatusRunning
	case "SUCCESS":
		// 严格按 data.status == "SUCCESS" 判成功（即使 fail_reason 非空也按成功处理），
		// 强制走带 Bearer 鉴权的 /v1/videos/{task_id}/content 下载成片转存 OSS，杜绝裸连 result_url 401。
		res.Status = MediaTaskStatusSucceeded
		res.Progress = 100
		res.NeedsContentDownload = true
		if actualDur > 0 {
			res.Usage = &MediaTaskUsage{
				BillingMode:     VideoBillingModePerSecond,
				DurationSeconds: actualDur,
				BillingSeconds:  actualDur,
				Currency:        "CNY",
			}
		}
	case "FAILURE":
		res.Status = MediaTaskStatusFailed
		res.ErrorCode = "UPSTREAM_FAILED"
		res.ErrorMessage = firstNonEmpty(
			videoAsString(dataObj["fail_reason"]),
			videoAsString(root["message"]),
			"upstream video generation failed",
		)
	default:
		res.Status = MediaTaskStatusRunning
	}

	return res, nil
}

// DownloadContent 调用 GET {baseURL}/v1/videos/{task_id}/content（携带 Bearer Token，跨域 302 自动剥离 Authorization）下载成片。
func (a *NSKevenVideoAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/videos/" + url.PathEscape(upstreamTaskID) + "/content"
	return downloadVideoBinary(ctx, a.httpClient, endpoint, creds.APIKey)
}

func (a *NSKevenVideoAdapter) Cancel(_ context.Context, _ VideoAccountCredentials, _ string) error {
	return nil
}

// TestConnection 零扣费探测 NSKeven Bearer 鉴权与连通性（优先 GET /v1/models，降级探测 GET /v1/video/generations/probe_connection_check_000）。
func (a *NSKevenVideoAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
	start := time.Now()
	base := a.normalizeBaseURL(creds.BaseURL)

	status, _, body, err := doJSONRequest(ctx, a.httpClient, http.MethodGet, base+"/v1/models", creds.APIKey, nil, nil)
	if err != nil {
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  time.Since(start).Milliseconds(),
			HTTPStatus: http.StatusBadGateway,
			Message:    "网络不可达: " + err.Error(),
		}, nil
	}
	if status == http.StatusOK {
		detected := extractModelsFromOpenAIModelsBody(body)
		if len(detected) == 0 {
			detected = []string{nskevenUpstreamModelKling480, nskevenUpstreamModelKling108}
		}
		return &MediaAccountTestResult{
			OK:             true,
			LatencyMS:      time.Since(start).Milliseconds(),
			HTTPStatus:     status,
			Message:        "连接正常，鉴权通过",
			DetectedModels: detected,
		}, nil
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusPaymentRequired {
		_, msg := extractNSKevenErrorFields(body)
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  time.Since(start).Milliseconds(),
			HTTPStatus: status,
			Message:    firstNonEmpty("鉴权失败: "+msg, "API Key 无效或无权限"),
		}, nil
	}

	probeURL := base + "/v1/video/generations/probe_connection_check_000"
	status2, _, body2, err2 := doJSONRequest(ctx, a.httpClient, http.MethodGet, probeURL, creds.APIKey, nil, nil)
	latency := time.Since(start).Milliseconds()
	if err2 != nil {
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  latency,
			HTTPStatus: http.StatusBadGateway,
			Message:    "网络不可达: " + err2.Error(),
		}, nil
	}
	if status2 == http.StatusOK || status2 == http.StatusNotFound || status2 == http.StatusBadRequest {
		return &MediaAccountTestResult{
			OK:             true,
			LatencyMS:      latency,
			HTTPStatus:     status2,
			Message:        "连接正常，鉴权通过",
			DetectedModels: []string{nskevenUpstreamModelKling480, nskevenUpstreamModelKling108},
		}, nil
	}
	_, msg2 := extractNSKevenErrorFields(body2)
	return &MediaAccountTestResult{
		OK:         false,
		LatencyMS:  latency,
		HTTPStatus: status2,
		Message:    firstNonEmpty(msg2, fmt.Sprintf("上游返回 HTTP %d", status2)),
	}, nil
}
