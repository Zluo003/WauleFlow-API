package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	seedreamEcoDefaultUpstreamModel = "doubao-seedream-5.5"
	seedreamEcoMaxRefImages         = 10
	seedreamEcoMaxPromptRunes       = 5000
)

var seedreamEcoSupportedRatioSet = map[string]struct{}{
	"1:1":  {},
	"4:3":  {},
	"3:4":  {},
	"16:9": {},
	"9:16": {},
	"3:2":  {},
	"2:3":  {},
	"21:9": {},
}

// MaiTokenSeedreamEcoImageAdapter 适配 MaiToken 特价渠道（POST /v1/images/generations · doubao-seedream-5.5）。
// 关键契约：
//   - 支持 1K / 1.5K / 2K / 3K（档位+标准8比例同传 resolution + size="<ratio>"；显式自定义 WxH 只传 size="<WxH>"，避免参数冲突）；
//   - 不支持图层拆解、非 8 比例、n > 1、参考图 > 10、提示词 > 5000 字符或越界自定义像素：命中时返回 CAPABILITY_NOT_SUPPORTED（HTTP 400, ShouldFailover=true, ShouldCooldown=false），
//     不冷却账号健康状态并由网关透明切换至下一优先级渠道（如官方 maitoken 渠道）；
//   - 提交遇 HTTP 504 且响应头携带 X-Task-ID 时直接转异步轮询（绝不重复提交）；
//   - 兼容 HTTP 202 异步受理与 HTTP 200 同步直出成品图，轮询 429/5xx 保号退避。
type MaiTokenSeedreamEcoImageAdapter struct {
	httpClient *http.Client
}

func NewMaiTokenSeedreamEcoImageAdapter(client *http.Client) *MaiTokenSeedreamEcoImageAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &MaiTokenSeedreamEcoImageAdapter{httpClient: client}
}

func (a *MaiTokenSeedreamEcoImageAdapter) Type() string {
	return ImageAdapterMaiTokenSeedreamEco
}

func (a *MaiTokenSeedreamEcoImageAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		u = "https://api.mai-token.com"
	}
	u = strings.TrimSuffix(u, "/v1/images/generations")
	u = strings.TrimSuffix(u, "/v1/images/tasks")
	u = strings.TrimSuffix(u, "/v1")
	return strings.TrimRight(u, "/")
}

func seedreamEcoCapabilityUnsupportedError(reason string) error {
	return &UpstreamVideoError{
		HTTPStatus:     http.StatusBadRequest,
		Code:           "CAPABILITY_NOT_SUPPORTED",
		Message:        reason,
		ShouldFailover: true,
		ShouldCooldown: false,
	}
}

func isSeedreamEcoSupportedRatio(ratio string) bool {
	_, ok := seedreamEcoSupportedRatioSet[strings.TrimSpace(ratio)]
	return ok
}

func normalizeSeedreamEcoOutputFormat(params map[string]any) string {
	if params == nil {
		return "png"
	}
	raw := strings.ToLower(strings.TrimSpace(stringFromParams(params, "output_format")))
	switch raw {
	case "png", "jpeg", "jpg":
		return raw
	default:
		return "png"
	}
}

func (a *MaiTokenSeedreamEcoImageAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedImageJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("image job spec is required")
	}

	// 1. 能力前置校验：不兼容时返回可 Failover 且不冷却账号的 400 错误，透明让给官方渠道
	if spec.Layer {
		return nil, seedreamEcoCapabilityUnsupportedError("maitoken_seedream_eco does not support layer decomposition")
	}
	if spec.N > 1 {
		return nil, seedreamEcoCapabilityUnsupportedError("maitoken_seedream_eco only supports n=1")
	}
	if len(spec.ReferenceImageURLs) > seedreamEcoMaxRefImages {
		return nil, seedreamEcoCapabilityUnsupportedError(fmt.Sprintf("maitoken_seedream_eco supports at most %d reference images", seedreamEcoMaxRefImages))
	}
	if utf8.RuneCountInString(spec.TranslatedPrompt) > seedreamEcoMaxPromptRunes {
		return nil, seedreamEcoCapabilityUnsupportedError(fmt.Sprintf("maitoken_seedream_eco prompt exceeds %d characters", seedreamEcoMaxPromptRunes))
	}

	rawW, rawH, isExplicitWxH := ParseWxH(spec.RawResolutionInput)
	ratio := strings.TrimSpace(spec.Ratio)
	if isExplicitWxH {
		if rawW < 1 || rawW > SeedreamEcoMaxEdgePixels || rawH < 1 || rawH > SeedreamEcoMaxEdgePixels {
			return nil, seedreamEcoCapabilityUnsupportedError(fmt.Sprintf("custom resolution %dx%d edge exceeds [1, %d]", rawW, rawH, SeedreamEcoMaxEdgePixels))
		}
		if rawW*rawH > SeedreamEcoMaxTotalPixels {
			return nil, seedreamEcoCapabilityUnsupportedError(fmt.Sprintf("custom resolution %dx%d exceeds max pixels %d", rawW, rawH, SeedreamEcoMaxTotalPixels))
		}
		aspect := float64(rawW) / float64(rawH)
		if aspect < 1.0/SeedreamMaxAspectRatio || aspect > SeedreamMaxAspectRatio {
			return nil, seedreamEcoCapabilityUnsupportedError(fmt.Sprintf("custom resolution %dx%d aspect ratio out of [1/16, 16]", rawW, rawH))
		}
	} else if ratio != "" && !strings.EqualFold(ratio, "auto") {
		if !isSeedreamEcoSupportedRatio(ratio) {
			return nil, seedreamEcoCapabilityUnsupportedError(fmt.Sprintf("maitoken_seedream_eco does not support aspect ratio %q", ratio))
		}
	}

	if err := assertNoAssetURIs(spec.ReferenceImageURLs...); err != nil {
		return nil, err
	}
	for _, refURL := range spec.ReferenceImageURLs {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(refURL)), "data:") {
			return nil, errors.New("data: base64 uri is forbidden for seedream reference_images")
		}
	}

	// 2. 构造 POST /v1/images/generations 请求体（严格遵循 size 与 resolution 无冲突规则）
	upstreamModel := strings.TrimSpace(spec.UpstreamModel)
	if upstreamModel == "" || strings.EqualFold(upstreamModel, ImageModelSeedream55) {
		upstreamModel = seedreamEcoDefaultUpstreamModel
	}

	watermark := false
	if wm, ok := optionalBoolFromParams(spec.Params, "watermark"); ok {
		watermark = wm
	}

	body := map[string]any{
		"model":         upstreamModel,
		"prompt":        spec.TranslatedPrompt,
		"async":         true,
		"n":             1,
		"output_format": normalizeSeedreamEcoOutputFormat(spec.Params),
		"watermark":     watermark,
	}

	if isExplicitWxH {
		// 显式自定义 WxH：只传 size，绝不与 resolution 同传
		body["size"] = fmt.Sprintf("%dx%d", rawW, rawH)
	} else {
		tier := normalizeSeedreamTierLabel(firstNonEmpty(spec.Tier, "1K"))
		switch tier {
		case "1K", "1.5K", "2K", "3K":
		default:
			tier = "1K"
		}
		body["resolution"] = tier
		if ratio != "" && !strings.EqualFold(ratio, "auto") {
			body["size"] = ratio
		}
	}

	if len(spec.ReferenceImageURLs) > 0 {
		body["image_urls"] = spec.ReferenceImageURLs
	}

	headers := map[string]string{}
	if spec.IdempotencyKey != "" {
		headers["Idempotency-Key"] = spec.IdempotencyKey
	}

	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/images/generations"
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodPost, endpoint, creds.APIKey, headers, body)
	if err != nil {
		return nil, err
	}

	// 3. HTTP 504 且响应头携带 X-Task-ID：上游已受理进入后台生成，直接转异步轮询（绝不重提）
	if status == http.StatusGatewayTimeout {
		if headerTaskID := strings.TrimSpace(hdr.Get("X-Task-ID")); headerTaskID != "" {
			return &MediaProviderSubmitResult{
				UpstreamTaskID: headerTaskID,
				Status:         MediaTaskStatusSubmitted,
			}, nil
		}
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	if status < 200 || status >= 300 {
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("invalid maitoken_seedream_eco create response: %w", err)
	}

	headerTaskID := strings.TrimSpace(hdr.Get("X-Task-ID"))
	unwrapped := parsed
	unwrappedFromDataObj := false
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		// 仅当 data 为对象且顶层无 status/task_id 时解包（避免误解 OpenAI 同步数组 data[]）
		if videoAsString(parsed["status"]) == "" && videoAsString(parsed["task_id"]) == "" && videoAsString(parsed["id"]) == "" {
			unwrapped = dataObj
			unwrappedFromDataObj = true
		}
	}
	upstreamID := firstNonEmpty(
		videoAsString(unwrapped["task_id"]),
		videoAsString(unwrapped["id"]),
		videoAsString(parsed["task_id"]),
		videoAsString(parsed["id"]),
		headerTaskID,
	)

	// 4. 兼容 HTTP 200 同步直出成品图（data[] 含 url/b64_json）
	rawStatus := strings.ToLower(videoAsString(unwrapped["status"]))
	isInFlightStatus := rawStatus == "queued" || rawStatus == "pending" || rawStatus == "submitted" || rawStatus == "processing" || rawStatus == "in_progress" || rawStatus == "running"
	if !isInFlightStatus {
		blobs := parseMaiTokenImageOutputs(unwrapped)
		if len(blobs) == 0 && unwrappedFromDataObj {
			blobs = parseMaiTokenImageOutputs(parsed)
		}
		if len(blobs) > 0 {
			return &MediaProviderSubmitResult{
				UpstreamTaskID: upstreamID,
				Status:         MediaTaskStatusSucceeded,
				Outputs:        blobs,
			}, nil
		}
	}

	if upstreamID == "" {
		return nil, errors.New("maitoken_seedream_eco create response missing task_id")
	}
	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func (a *MaiTokenSeedreamEcoImageAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedImageJobSpec) (*MediaProviderPollResult, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/images/generations/" + url.PathEscape(upstreamTaskID)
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
	if status == http.StatusTooManyRequests || status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout || status >= 500 {
		return &MediaProviderPollResult{
			Status:            MediaTaskStatusRunning,
			TransientRetry:    true,
			RetryAfterSeconds: parseRetryAfterSeconds(hdr),
		}, nil
	}
	if status < 200 || status >= 300 {
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return &MediaProviderPollResult{
			Status:         MediaTaskStatusRunning,
			TransientRetry: true,
		}, nil
	}
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		if videoAsString(parsed["status"]) == "" {
			parsed = dataObj
		}
	}

	rawStatus := strings.ToLower(videoAsString(parsed["status"]))
	res := &MediaProviderPollResult{
		Progress: videoAsInt(parsed["progress"]),
	}

	switch rawStatus {
	case "queued", "pending", "submitted":
		res.Status = MediaTaskStatusQueued
	case "processing", "running", "in_progress":
		res.Status = MediaTaskStatusRunning
	case "completed", "succeeded", "success", "done", "finished":
		res.Status = MediaTaskStatusSucceeded
		res.Progress = 100
		blobs := parseMaiTokenImageOutputs(parsed)
		if len(blobs) > 0 {
			res.Outputs = blobs
		} else {
			res.NeedsContentDownload = true
		}
	case "failed", "failure", "error":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), "UPSTREAM_FAILED")
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(parsed["error"]),
			videoAsString(parsed["message"]),
			"upstream image generation failed",
		)
	case "cancelled", "canceled", "expired":
		res.Status = MediaTaskStatusCancelled
		res.ErrorMessage = "upstream task cancelled"
	default:
		// 若无 status 字段但已直接返回 data[] 图片数组，视作完成
		if blobs := parseMaiTokenImageOutputs(parsed); len(blobs) > 0 {
			res.Status = MediaTaskStatusSucceeded
			res.Progress = 100
			res.Outputs = blobs
		} else {
			res.Status = MediaTaskStatusRunning
		}
	}

	return res, nil
}

func (a *MaiTokenSeedreamEcoImageAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, int, int, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/images/" + url.PathEscape(upstreamTaskID) + "/content"
	return downloadImageBinary(ctx, a.httpClient, endpoint, creds.APIKey)
}

// TestConnection 免扣费探测特价渠道鉴权与连通性（GET /v1/images/generations/probe_auth_check，200/404 均判鉴权通过，401/403 判失败）。
func (a *MaiTokenSeedreamEcoImageAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
	start := time.Now()
	base := a.normalizeBaseURL(creds.BaseURL)
	probeURL := base + "/v1/images/generations/probe_auth_check"

	status, _, body, err := doJSONRequest(ctx, a.httpClient, http.MethodGet, probeURL, creds.APIKey, nil, nil)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  latency,
			HTTPStatus: http.StatusBadGateway,
			Message:    "网络不可达: " + err.Error(),
		}, nil
	}
	if status == http.StatusOK || status == http.StatusNotFound {
		return &MediaAccountTestResult{
			OK:             true,
			LatencyMS:      latency,
			HTTPStatus:     status,
			Message:        "连接正常，鉴权通过",
			DetectedModels: []string{ImageModelSeedream55},
		}, nil
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		_, msg := extractUpstreamErrorFields(body)
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  latency,
			HTTPStatus: status,
			Message:    firstNonEmpty("鉴权失败: "+msg, "API Key 无效或无权限"),
		}, nil
	}
	_, msg := extractUpstreamErrorFields(body)
	return &MediaAccountTestResult{
		OK:         false,
		LatencyMS:  latency,
		HTTPStatus: status,
		Message:    firstNonEmpty(msg, fmt.Sprintf("上游返回 HTTP %d", status)),
	}, nil
}
