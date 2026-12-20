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

// SeedanceOfficialAdapter 适配火山方舟 / NewToken Seedance 官方任务协议（/api/v3/contents/generations/tasks）。
// 铁律：统一使用公网 HTTPS URL（含本平台 OSS 2h 预签名 URL），严禁任何 asset:// 引用。
type SeedanceOfficialAdapter struct {
	httpClient *http.Client
}

func NewSeedanceOfficialAdapter(client *http.Client) *SeedanceOfficialAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &SeedanceOfficialAdapter{httpClient: client}
}

func (a *SeedanceOfficialAdapter) Type() string {
	return VideoAdapterSeedanceOfficial
}

func (a *SeedanceOfficialAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		u = "https://api.newtoken.club"
	}
	u = strings.TrimSuffix(u, "/api/v3/contents/generations/tasks")
	u = strings.TrimSuffix(u, "/api/v3")
	return strings.TrimRight(u, "/")
}

func (a *SeedanceOfficialAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedVideoJobSpec) (*MediaProviderSubmitResult, error) {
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

	hasRefVideos := len(spec.VideoURLs) > 0
	isSeedance25 := isSeedance25Model(spec.LogicalModel) || isSeedance25Model(spec.UpstreamModel)

	ratio := ResolveSafeRatioForNonVideoAdaptive(spec.Ratio, hasRefVideos, spec.InputMeta)
	duration := spec.Duration
	if duration == 0 {
		duration = 5
	}

	body := map[string]any{
		"model":      spec.UpstreamModel,
		"content":    content,
		"resolution": NormalizeVideoResolution(spec.Resolution, "720p"),
	}

	if isSeedance25 && hasRefVideos {
		taskType := spec.TaskType
		if taskType != "" && taskType != VideoTaskTypeAuto {
			body["omni_reference_task_type"] = taskType
		}
		switch taskType {
		case VideoTaskTypeEdit:
			ratio = "adaptive"
			if spec.Duration <= 0 || !spec.DurationExplicit {
				duration = -1
			}
		case VideoTaskTypeExtend:
			ratio = "adaptive"
			if duration < 4 {
				duration = 4
			}
			if duration > 30 {
				duration = 30
			}
		}
	} else if duration <= 0 {
		duration = 5
	}

	if ratio != "" {
		body["ratio"] = ratio
	}
	body["duration"] = duration

	if spec.GenerateAudio != nil {
		body["generate_audio"] = *spec.GenerateAudio
	}
	if spec.CameraFixed != nil {
		body["camera_fixed"] = *spec.CameraFixed
	}
	if spec.Seed != nil && *spec.Seed >= 0 {
		body["seed"] = *spec.Seed
	}
	if spec.Watermark != nil {
		body["watermark"] = *spec.Watermark
	}

	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/api/v3/contents/generations/tasks"
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodPost, endpoint, creds.APIKey, nil, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("invalid seedance create response: %w", err)
	}
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		parsed = dataObj
	}
	upstreamID := firstNonEmpty(videoAsString(parsed["id"]), videoAsString(parsed["task_id"]))
	if upstreamID == "" {
		return nil, fmt.Errorf("seedance create response missing task id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func (a *SeedanceOfficialAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, spec *UnifiedVideoJobSpec) (*MediaProviderPollResult, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/api/v3/contents/generations/tasks/" + url.PathEscape(upstreamTaskID)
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
	res := &MediaProviderPollResult{
		ActualDuration:   videoAsInt(parsed["duration"]),
		ActualResolution: strings.ToLower(videoAsString(parsed["resolution"])),
		ActualRatio:      videoAsString(parsed["ratio"]),
		Progress:         videoAsInt(parsed["progress"]),
	}

	switch rawStatus {
	case "queued", "pending", "submitted":
		res.Status = MediaTaskStatusQueued
	case "processing", "running", "in_progress":
		res.Status = MediaTaskStatusRunning
	case "succeeded", "completed", "success", "done", "finished":
		res.Status = MediaTaskStatusSucceeded
		res.Progress = 100
		contentObj := videoAsMap(parsed["content"])
		videoURL := firstNonEmpty(videoAsString(contentObj["video_url"]), videoAsString(parsed["video_url"]))
		if videoURL != "" {
			res.Outputs = []MediaProviderOutputBlob{{
				Index:      0,
				MimeType:   "video/mp4",
				SourceURL:  videoURL,
				DurationMS: int64(res.ActualDuration) * 1000,
			}}
		}
		if usageObj := videoAsMap(parsed["usage"]); usageObj != nil {
			totalTokens := videoAsInt64(usageObj["total_tokens"])
			if totalTokens <= 0 {
				totalTokens = videoAsInt64(usageObj["completion_tokens"])
			}
			res.Usage = &MediaTaskUsage{
				BillingMode:     VideoBillingModeToken,
				DurationSeconds: res.ActualDuration,
				TotalTokens:     totalTokens,
				Currency:        "CNY",
			}
		}
	case "failed", "failure", "error":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), "UPSTREAM_FAILED")
		res.ErrorMessage = firstNonEmpty(videoAsString(errObj["message"]), videoAsString(parsed["message"]), "upstream task failed")
	case "timeout", "timed_out":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), "UPSTREAM_TIMEOUT")
		res.ErrorMessage = firstNonEmpty(videoAsString(errObj["message"]), videoAsString(parsed["message"]), "upstream task timed out")
	case "cancelled", "canceled", "expired":
		res.Status = MediaTaskStatusCancelled
		res.ErrorMessage = "upstream task cancelled"
	default:
		res.Status = MediaTaskStatusRunning
	}

	return res, nil
}

func (a *SeedanceOfficialAdapter) DownloadContent(_ context.Context, _ VideoAccountCredentials, _ string) ([]byte, string, error) {
	return nil, "", errors.New("seedance official protocol delivers video_url directly without /content endpoint")
}

func (a *SeedanceOfficialAdapter) Cancel(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) error {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/api/v3/contents/generations/tasks/" + url.PathEscape(upstreamTaskID)
	_, _, _, err := doJSONRequest(ctx, a.httpClient, http.MethodDelete, endpoint, creds.APIKey, nil, nil)
	return err
}

func (a *SeedanceOfficialAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
	start := time.Now()
	base := a.normalizeBaseURL(creds.BaseURL)

	// 优先尝试免扣费 GET /v1/models（NewToken / NewAPI 聚合站支持并返回可用模型列表）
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

	// 若站点未开启 /v1/models，使用免扣费只读任务探测端点校验认证有效性
	probeURL := base + "/api/v3/contents/generations/tasks/probe_connection_check_000"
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

func isSeedance25Model(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return m == VideoModelSeedance25 || m == VideoModelSeedance25Flash || strings.Contains(m, "seedance-2-5") || strings.Contains(m, "seedance-2.5")
}
