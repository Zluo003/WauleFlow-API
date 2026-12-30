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
	klingDraftUpgradeTTL = 7 * 24 * time.Hour
	klingMaxRefImages    = 9
	klingMaxPromptRunes  = 22000
)

// MaiTokenKlingVideoAdapter 适配 MaiToken kling4.5官方 分组视频生成协议（/v1/videos），
// 原生支持 Kling 4.5 Preview（kling-4.5-preview）1080p 直出、4-45 秒长时长、首帧/首尾帧过渡、多图参考（1-9 张 reference_image）及 480p 样片→1080p 转正工作流。
type MaiTokenKlingVideoAdapter struct {
	httpClient *http.Client
}

func NewMaiTokenKlingVideoAdapter(client *http.Client) *MaiTokenKlingVideoAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &MaiTokenKlingVideoAdapter{httpClient: client}
}

func (a *MaiTokenKlingVideoAdapter) Type() string {
	return VideoAdapterMaiTokenKling
}

func (a *MaiTokenKlingVideoAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		u = "https://api.mai-token.com"
	}
	for _, suffix := range []string{
		"/v1/videos",
		"/v1",
	} {
		if strings.HasSuffix(u, suffix) {
			u = strings.TrimSuffix(u, suffix)
			break
		}
	}
	return strings.TrimRight(u, "/")
}

func (a *MaiTokenKlingVideoAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedVideoJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("video job spec is required")
	}
	upstreamModel := strings.TrimSpace(spec.UpstreamModel)
	if upstreamModel == "" {
		upstreamModel = VideoModelKling45Preview
	}

	var body map[string]any
	if draftTaskID := strings.TrimSpace(spec.DraftTaskID); draftTaskID != "" {
		// 样片转正模式：严格只允许 1080p，禁止混传 draft/content/ratio/duration/generate_audio/媒体素材
		if spec.FirstFrameURL != "" || spec.LastFrameURL != "" || len(spec.ImageURLs) > 0 || len(spec.VideoURLs) > 0 || len(spec.AudioURLs) > 0 {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_DRAFT_UPGRADE_PARAMS",
				Message:        "kling-4.5-preview draft upgrade must not include first_frame, last_frame, or reference media",
				ShouldFailover: false,
			}
		}
		res := NormalizeVideoResolution(spec.Resolution, "1080p")
		if res != "1080p" {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "KLING_DRAFT_UPGRADE_INVALID_RESOLUTION",
				Message:        "kling-4.5-preview draft upgrade only supports 1080p resolution",
				ShouldFailover: false,
			}
		}
		body = map[string]any{
			"model":         upstreamModel,
			"draft_task_id": draftTaskID,
			"resolution":    "1080p",
		}
		if spec.ReturnLastFrame != nil {
			body["return_last_frame"] = *spec.ReturnLastFrame
		}
		if spec.Watermark != nil {
			body["watermark"] = *spec.Watermark
		}
	} else {
		imageURLs := compactNonEmptyStrings(spec.ImageURLs)
		assetURLs := make([]string, 0, 2+len(imageURLs))
		assetURLs = append(assetURLs, spec.FirstFrameURL, spec.LastFrameURL)
		assetURLs = append(assetURLs, imageURLs...)
		if err := assertNoAssetURIs(assetURLs...); err != nil {
			return nil, err
		}
		if len(spec.VideoURLs) > 0 || len(spec.AudioURLs) > 0 {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "KLING_UNSUPPORTED_REFERENCES",
				Message:        "kling-4.5-preview supports first_frame/last_frame or up to 9 reference images, not reference videos or audios",
				ShouldFailover: false,
			}
		}
		if len(imageURLs) > klingMaxRefImages {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "TOO_MANY_REFERENCE_IMAGES",
				Message:        fmt.Sprintf("kling-4.5-preview supports at most %d reference images", klingMaxRefImages),
				ShouldFailover: false,
			}
		}
		if len(imageURLs) > 0 && (spec.FirstFrameURL != "" || spec.LastFrameURL != "") {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "CONFLICTING_FRAME_AND_REFERENCES",
				Message:        "kling-4.5-preview cannot mix reference images with first_frame or last_frame",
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

		// 分辨率与样片模式严格校验
		var res string
		if spec.Draft {
			res = NormalizeVideoResolution(spec.Resolution, "480p")
			if res != "480p" {
				return nil, &UpstreamVideoError{
					HTTPStatus:     http.StatusBadRequest,
					Code:           "KLING_DRAFT_REQUIRES_480P",
					Message:        "kling-4.5-preview draft mode only supports 480p resolution",
					ShouldFailover: false,
				}
			}
		} else {
			res = NormalizeVideoResolution(spec.Resolution, "1080p")
			if res != "1080p" {
				return nil, &UpstreamVideoError{
					HTTPStatus:     http.StatusBadRequest,
					Code:           "KLING_UNSUPPORTED_RESOLUTION",
					Message:        fmt.Sprintf("kling-4.5-preview regular mode only supports 1080p resolution (got %q)", res),
					ShouldFailover: false,
				}
			}
		}

		// 时长严格校验：4..45 整数秒，不支持 -1
		dur := spec.Duration
		if !spec.DurationExplicit && dur <= 0 {
			dur = 5
		}
		if dur < 4 || dur > 45 {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_DURATION",
				Message:        "kling-4.5-preview duration must be an integer between 4 and 45 seconds",
				ShouldFailover: false,
			}
		}

		// 画幅比例严格校验：仅 16:9 / 4:3 / 1:1 / 3:4 / 9:16 / 21:9，不支持 adaptive/auto
		ratio := strings.ToLower(strings.TrimSpace(spec.Ratio))
		if ratio == "" {
			ratio = "16:9"
		}
		if !videoStringsContainsIgnoreCase(klingVideoRatios, ratio) {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_RATIO",
				Message:        fmt.Sprintf("kling-4.5-preview does not support ratio %q", ratio),
				ShouldFailover: false,
			}
		}

		// Kling 多图参考在提示词中要求以 @图片1 / @图片2 指代传入的 reference_image
		promptText := strings.TrimSpace(TranslateRefPlaceholdersWithImagePrefix(
			spec.Prompt,
			spec.ReferenceOrder,
			len(imageURLs),
			0,
			0,
			"@图片",
		))
		if promptText == "" {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "PROMPT_REQUIRED",
				Message:        "kling-4.5-preview requires a non-empty text prompt",
				ShouldFailover: false,
			}
		}
		if utf8.RuneCountInString(promptText) > klingMaxPromptRunes {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "PROMPT_TOO_LONG",
				Message:        fmt.Sprintf("kling-4.5-preview prompt must be at most %d characters", klingMaxPromptRunes),
				ShouldFailover: false,
			}
		}

		content := make([]map[string]any, 0, 1+2+len(imageURLs))
		content = append(content, map[string]any{
			"type": "text",
			"text": promptText,
		})
		if spec.FirstFrameURL != "" {
			content = append(content, map[string]any{
				"type":      "image_url",
				"role":      "first_frame",
				"image_url": map[string]any{"url": spec.FirstFrameURL},
			})
		}
		if spec.LastFrameURL != "" {
			content = append(content, map[string]any{
				"type":      "image_url",
				"role":      "last_frame",
				"image_url": map[string]any{"url": spec.LastFrameURL},
			})
		}
		for _, imgURL := range imageURLs {
			content = append(content, map[string]any{
				"type":      "image_url",
				"role":      "reference_image",
				"image_url": map[string]any{"url": imgURL},
			})
		}

		body = map[string]any{
			"model":      upstreamModel,
			"content":    content,
			"resolution": res,
			"ratio":      ratio,
			"duration":   dur,
		}
		if spec.Draft {
			body["draft"] = true
		}
		if spec.GenerateAudio != nil {
			body["generate_audio"] = *spec.GenerateAudio
		}
		if spec.ReturnLastFrame != nil {
			body["return_last_frame"] = *spec.ReturnLastFrame
		}
		if spec.Watermark != nil {
			body["watermark"] = *spec.Watermark
		}
	}

	headers := map[string]string{}
	if spec.IdempotencyKey != "" {
		headers["Idempotency-Key"] = spec.IdempotencyKey
	}

	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/videos"
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodPost, endpoint, creds.APIKey, headers, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("invalid maitoken kling create response: %w", err)
	}
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		parsed = dataObj
	}
	upstreamID := firstNonEmpty(videoAsString(parsed["id"]), videoAsString(parsed["task_id"]))
	if upstreamID == "" {
		return nil, errors.New("maitoken kling create response missing task id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func (a *MaiTokenKlingVideoAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedVideoJobSpec) (*MediaProviderPollResult, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/videos/" + url.PathEscape(upstreamTaskID)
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
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return &MediaProviderPollResult{Status: MediaTaskStatusRunning, TransientRetry: true}, nil
	}
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		parsed = dataObj
	}

	usageObj := videoAsMap(parsed["usage"])
	actualDur := firstPositiveInt(
		videoAsInt(usageObj["output_video_duration"]),
		videoAsInt(usageObj["billing_seconds"]),
		videoAsInt(usageObj["seconds"]),
		videoAsInt(parsed["duration"]),
		videoAsInt(parsed["seconds"]),
	)

	res := &MediaProviderPollResult{
		Progress:         videoAsInt(parsed["progress"]),
		ActualDuration:   actualDur,
		ActualResolution: strings.ToLower(videoAsString(parsed["resolution"])),
		ActualRatio:      videoAsString(parsed["ratio"]),
	}

	rawStatus := strings.ToLower(videoAsString(parsed["status"]))
	switch rawStatus {
	case "queued", "pending", "submitted":
		res.Status = MediaTaskStatusQueued
	case "in_progress", "processing", "running":
		res.Status = MediaTaskStatusRunning
	case "completed", "succeeded", "success", "done", "finished":
		res.Status = MediaTaskStatusSucceeded
		res.Progress = 100

		resultObj := videoAsMap(parsed["result"])
		contentObj := videoAsMap(parsed["content"])
		metaObj := videoAsMap(parsed["metadata"])
		videoURL := firstNonEmpty(
			videoAsString(parsed["video_url"]),
			videoAsString(resultObj["video_url"]),
			videoAsString(contentObj["video_url"]),
			videoAsString(metaObj["url"]),
		)
		if videoURL != "" {
			res.Outputs = []MediaProviderOutputBlob{{
				Index:      0,
				MimeType:   "video/mp4",
				SourceURL:  videoURL,
				DurationMS: int64(actualDur) * 1000,
			}}
		} else {
			res.NeedsContentDownload = true
		}

		res.LastFrameURL = firstNonEmpty(
			videoAsString(parsed["last_frame_url"]),
			videoAsString(resultObj["last_frame_url"]),
			videoAsString(contentObj["last_frame_url"]),
		)

		if draftMeta := parseKlingDraftMeta(parsed, actualDur, res.ActualRatio); draftMeta != nil {
			res.Draft = draftMeta
		}

		if usageObj != nil || actualDur > 0 {
			outDur := firstPositiveInt(
				videoAsInt(usageObj["output_video_duration"]),
				videoAsInt(usageObj["seconds"]),
				actualDur,
			)
			billSec := firstPositiveInt(
				videoAsInt(usageObj["billing_seconds"]),
				outDur,
			)
			res.Usage = &MediaTaskUsage{
				BillingMode:     VideoBillingModePerSecond,
				DurationSeconds: outDur,
				BillingSeconds:  billSec,
				Currency:        "CNY",
			}
		}
	case "failed", "failure", "error":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), videoAsString(parsed["code"]), "UPSTREAM_FAILED")
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(parsed["error"]),
			videoAsString(parsed["message"]),
			"upstream task failed",
		)
	case "timeout", "timed_out":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), videoAsString(parsed["code"]), "UPSTREAM_TIMEOUT")
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(parsed["error"]),
			videoAsString(parsed["message"]),
			"upstream task timed out",
		)
	case "cancelled", "canceled", "expired":
		res.Status = MediaTaskStatusCancelled
		res.ErrorMessage = "upstream task cancelled"
	default:
		res.Status = MediaTaskStatusRunning
	}

	return res, nil
}

func parseKlingDraftMeta(parsed map[string]any, actualDur int, actualRatio string) *MediaTaskDraftMeta {
	rawDraft, exists := parsed["draft"]
	if !exists || rawDraft == nil {
		return nil
	}
	defaultExpires := time.Now().UTC().Add(klingDraftUpgradeTTL).Format(time.RFC3339)
	switch v := rawDraft.(type) {
	case bool:
		if !v {
			return nil
		}
		return &MediaTaskDraftMeta{
			IsDraft:           true,
			CanUpgrade:        true,
			UpgradeResolution: "1080p",
			UpgradeExpiresAt:  defaultExpires,
			DurationSeconds:   actualDur,
			Ratio:             actualRatio,
		}
	case map[string]any:
		isDraft := true
		if b, ok := v["is_draft"].(bool); ok {
			isDraft = b
		} else if b, ok := v["enabled"].(bool); ok {
			isDraft = b
		}
		if !isDraft {
			return nil
		}
		canUpgrade := true
		if b, ok := v["can_upgrade"].(bool); ok {
			canUpgrade = b
		} else if b, ok := v["upgradable"].(bool); ok {
			canUpgrade = b
		}
		expiresAt := firstNonEmpty(
			videoAsString(v["upgrade_expires_at"]),
			videoAsString(v["expires_at"]),
			defaultExpires,
		)
		return &MediaTaskDraftMeta{
			IsDraft:           true,
			CanUpgrade:        canUpgrade,
			UpgradeResolution: "1080p",
			UpgradeExpiresAt:  expiresAt,
			DurationSeconds:   actualDur,
			Ratio:             actualRatio,
		}
	default:
		return nil
	}
}

func (a *MaiTokenKlingVideoAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/videos/" + url.PathEscape(upstreamTaskID) + "/content"
	return downloadVideoBinary(ctx, a.httpClient, endpoint, creds.APIKey)
}

func (a *MaiTokenKlingVideoAdapter) Cancel(_ context.Context, _ VideoAccountCredentials, _ string) error {
	return nil
}

func (a *MaiTokenKlingVideoAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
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
		return &MediaAccountTestResult{
			OK:             true,
			LatencyMS:      time.Since(start).Milliseconds(),
			HTTPStatus:     status,
			Message:        "连接正常，鉴权通过",
			DetectedModels: extractModelsFromOpenAIModelsBody(body),
		}, nil
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		_, msg := extractUpstreamErrorFields(body)
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  time.Since(start).Milliseconds(),
			HTTPStatus: status,
			Message:    firstNonEmpty("鉴权失败: "+msg, "API Key 无效或无权限"),
		}, nil
	}

	probeURL := base + "/v1/videos/probe_connection_check_000"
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
			OK:         true,
			LatencyMS:  latency,
			HTTPStatus: status2,
			Message:    "连接正常，鉴权通过",
		}, nil
	}
	_, msg2 := extractUpstreamErrorFields(body2)
	return &MediaAccountTestResult{
		OK:         false,
		LatencyMS:  latency,
		HTTPStatus: status2,
		Message:    firstNonEmpty(msg2, fmt.Sprintf("上游返回 HTTP %d", status2)),
	}, nil
}
