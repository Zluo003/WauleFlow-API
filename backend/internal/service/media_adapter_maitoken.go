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
)

// MaiTokenVideoAdapter 适配 MaiToken 全能视频协议（/v1/videos），原生支持 HappyWan / HappyWan Prime（content[] 协议）与 Muse Video 2.0（扁平协议）。
// HappyWan 铁律：纯 content[] 提交（绝不混发顶层 referenceImages）、绝不发 draft、绝不发 duration=-1、无参考视频绝不发 adaptive。
// Muse Video 2.0 铁律：扁平 prompt/duration(4..30)/resolution(720p) 提交，首尾帧使用 first_image/last_image 且严禁发 ratio，多参考使用 referenceImages/referenceVideos/referenceAudios。
type MaiTokenVideoAdapter struct {
	httpClient *http.Client
}

func NewMaiTokenVideoAdapter(client *http.Client) *MaiTokenVideoAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &MaiTokenVideoAdapter{httpClient: client}
}

func (a *MaiTokenVideoAdapter) Type() string {
	return VideoAdapterMaiToken
}

func (a *MaiTokenVideoAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		u = "https://api.mai-token.com"
	}
	u = strings.TrimSuffix(u, "/v1/videos")
	u = strings.TrimSuffix(u, "/v1")
	return strings.TrimRight(u, "/")
}

func (a *MaiTokenVideoAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedVideoJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("video job spec is required")
	}
	if err := assertNoAssetURIs(spec.FirstFrameURL, spec.LastFrameURL); err != nil {
		return nil, err
	}
	if err := assertNoAssetURIs(spec.ImageURLs...); err != nil {
		return nil, err
	}
	if err := assertNoAssetURIs(spec.VideoURLs...); err != nil {
		return nil, err
	}
	if err := assertNoAssetURIs(spec.AudioURLs...); err != nil {
		return nil, err
	}

	var body map[string]any
	if isMuseVideo20Spec(spec) {
		body = buildMuseSubmitBody(spec)
	} else {
		content := make([]map[string]any, 0, 1+len(spec.ImageURLs)+len(spec.VideoURLs)+len(spec.AudioURLs)+2)
		content = append(content, map[string]any{
			"type": "text",
			"text": spec.TranslatedPrompt,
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
		for _, imgURL := range spec.ImageURLs {
			content = append(content, map[string]any{
				"type":      "image_url",
				"role":      "reference_image",
				"image_url": map[string]any{"url": imgURL},
			})
		}
		for _, vidURL := range spec.VideoURLs {
			content = append(content, map[string]any{
				"type":      "video_url",
				"role":      "reference_video",
				"video_url": map[string]any{"url": vidURL},
			})
		}
		for _, audURL := range spec.AudioURLs {
			content = append(content, map[string]any{
				"type":      "audio_url",
				"role":      "reference_audio",
				"audio_url": map[string]any{"url": audURL},
			})
		}

		res := NormalizeVideoResolution(spec.Resolution, "720p")
		if res == "4k" {
			res = "1080p"
		}
		duration := ResolveHappyWanDuration(spec)
		ratio := ResolveSafeRatioForNonVideoAdaptive(spec.Ratio, len(spec.VideoURLs) > 0, spec.InputMeta)

		body = map[string]any{
			"model":      spec.UpstreamModel,
			"content":    content,
			"resolution": res,
			"duration":   duration,
		}
		if ratio != "" {
			body["ratio"] = ratio
		}
		if spec.TaskType != "" && spec.TaskType != VideoTaskTypeAuto {
			body["omni_reference_task_type"] = spec.TaskType
		}
		if spec.GenerateAudio != nil {
			body["generate_audio"] = *spec.GenerateAudio
		}
		if spec.Seed != nil && *spec.Seed >= 0 {
			body["seed"] = *spec.Seed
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
		return nil, fmt.Errorf("invalid maitoken create response: %w", err)
	}
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		parsed = dataObj
	}
	upstreamID := firstNonEmpty(videoAsString(parsed["id"]), videoAsString(parsed["task_id"]))
	if upstreamID == "" {
		return nil, errors.New("maitoken create response missing task id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func isMuseVideo20Spec(spec *UnifiedVideoJobSpec) bool {
	if spec == nil {
		return false
	}
	if builtin, ok := GetBuiltinVideoModelSpec(spec.LogicalModel); ok && builtin.ID == VideoModelMuseVideo20 {
		return true
	}
	if builtin, ok := GetBuiltinVideoModelSpec(spec.UpstreamModel); ok && builtin.ID == VideoModelMuseVideo20 {
		return true
	}
	return false
}

func resolveMuseDuration(spec *UnifiedVideoJobSpec) int {
	dur := spec.Duration
	if dur <= 0 {
		dur = 5
	}
	if dur < 4 {
		dur = 4
	}
	if dur > 30 {
		dur = 30
	}
	return dur
}

func resolveMuseRatio(raw string) string {
	r := strings.ToLower(strings.TrimSpace(raw))
	if r == "auto" {
		return "adaptive"
	}
	if r != "" && videoStringsContainsIgnoreCase(museVideoRatios, r) {
		return r
	}
	return "16:9"
}

func buildMuseSubmitBody(spec *UnifiedVideoJobSpec) map[string]any {
	upstreamModel := firstNonEmpty(strings.TrimSpace(spec.UpstreamModel), VideoModelMuseVideo20)
	prompt := firstNonEmpty(strings.TrimSpace(spec.TranslatedPrompt), strings.TrimSpace(spec.Prompt))
	body := map[string]any{
		"model":      upstreamModel,
		"prompt":     prompt,
		"duration":   resolveMuseDuration(spec),
		"resolution": "720p",
	}
	hasFrames := spec.FirstFrameURL != "" || spec.LastFrameURL != ""
	if hasFrames {
		// 首尾帧模式下严禁发送 ratio，且与多参考素材互斥
		if spec.FirstFrameURL != "" {
			body["first_image"] = spec.FirstFrameURL
		}
		if spec.LastFrameURL != "" {
			body["last_image"] = spec.LastFrameURL
		}
		return body
	}
	body["ratio"] = resolveMuseRatio(spec.Ratio)
	if len(spec.ImageURLs) > 0 {
		body["referenceImages"] = spec.ImageURLs
	}
	if len(spec.VideoURLs) > 0 {
		body["referenceVideos"] = spec.VideoURLs
	}
	if len(spec.AudioURLs) > 0 {
		body["referenceAudios"] = spec.AudioURLs
	}
	return body
}

func (a *MaiTokenVideoAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedVideoJobSpec) (*MediaProviderPollResult, error) {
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

	rawStatus := strings.ToLower(videoAsString(parsed["status"]))
	actualDur := videoAsInt(parsed["duration"])
	if actualDur <= 0 {
		actualDur = videoAsInt(parsed["seconds"])
	}
	res := &MediaProviderPollResult{
		Progress:         videoAsInt(parsed["progress"]),
		ActualDuration:   actualDur,
		ActualResolution: strings.ToLower(videoAsString(parsed["resolution"])),
		ActualRatio:      videoAsString(parsed["ratio"]),
	}

	switch rawStatus {
	case "queued", "pending", "submitted":
		res.Status = MediaTaskStatusQueued
	case "in_progress", "processing", "running", "stitching", "merging", "rendering", "preparing":
		res.Status = MediaTaskStatusRunning
	case "completed", "succeeded", "success", "done", "finished":
		res.Status = MediaTaskStatusSucceeded
		res.Progress = 100
		resultObj := videoAsMap(parsed["result"])
		metaObj := videoAsMap(parsed["metadata"])
		contentObj := videoAsMap(parsed["content"])
		videoURL := firstNonEmpty(
			videoAsString(parsed["video_url"]),
			videoAsString(parsed["url"]),
			videoAsString(resultObj["video_url"]),
			videoAsString(resultObj["url"]),
			videoAsString(metaObj["url"]),
			videoAsString(metaObj["video_url"]),
			videoAsString(contentObj["video_url"]),
			videoAsString(contentObj["url"]),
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

		if usageObj := videoAsMap(parsed["usage"]); usageObj != nil {
			outDur := videoAsInt(usageObj["output_video_duration"])
			if outDur <= 0 {
				outDur = videoAsInt(usageObj["seconds"])
			}
			if outDur <= 0 {
				outDur = actualDur
			}
			inDur := videoAsFloat(usageObj["input_video_duration"])
			billSec := videoAsInt(usageObj["billing_seconds"])
			res.Usage = &MediaTaskUsage{
				BillingMode:       VideoBillingModePerSecond,
				DurationSeconds:   outDur,
				InputVideoSeconds: inDur,
				BillingSeconds:    billSec,
				Currency:          "CNY",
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

func (a *MaiTokenVideoAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/videos/" + url.PathEscape(upstreamTaskID) + "/content"
	return downloadVideoBinary(ctx, a.httpClient, endpoint, creds.APIKey)
}

func (a *MaiTokenVideoAdapter) Cancel(_ context.Context, _ VideoAccountCredentials, _ string) error {
	return nil
}

func (a *MaiTokenVideoAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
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
