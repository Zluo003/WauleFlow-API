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

// XingAPIVideoAdapter 适配 XingAPI 统一视频聚合协议（POST /v1/videos/generations, GET /v1/videos/{id}, GET /v1/videos/{id}/content）。
// 铁律：扁平 images/videos/audios（首尾帧按序进 images，绝不发 seconds/aspect_ratio/audio 别名）、
// 兼容顶层与 {"data":{...}} 解包、保留完整任务号并 url.PathEscape、429/5xx 轮询保号退避绝不重提 POST、
// /content 跨域 302 剥离 Authorization 且强校验 200 + video/* 或 application/octet-stream。
type XingAPIVideoAdapter struct {
	httpClient *http.Client
}

func NewXingAPIVideoAdapter(client *http.Client) *XingAPIVideoAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &XingAPIVideoAdapter{httpClient: client}
}

func (a *XingAPIVideoAdapter) Type() string {
	return VideoAdapterXingAPI
}

// normalizeBaseURL 规范化 XingAPI BaseURL，避免重复拼接 /v1。
func (a *XingAPIVideoAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		return "https://xingapi.top/v1"
	}
	u = strings.TrimSuffix(u, "/videos/generations")
	u = strings.TrimRight(u, "/")
	if !strings.HasSuffix(u, "/v1") {
		u += "/v1"
	}
	return u
}

func unwrapXingAPIObject(body []byte) (map[string]any, error) {
	var top map[string]any
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, err
	}
	if dataObj := videoAsMap(top["data"]); dataObj != nil {
		return dataObj, nil
	}
	return top, nil
}

func (a *XingAPIVideoAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedVideoJobSpec) (*MediaProviderSubmitResult, error) {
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

	// 扁平数组：首尾帧按序放入 images，否则放入参考图 images
	images := make([]string, 0, len(spec.ImageURLs)+2)
	if spec.FirstFrameURL != "" {
		images = append(images, spec.FirstFrameURL)
	}
	if spec.LastFrameURL != "" {
		images = append(images, spec.LastFrameURL)
	}
	if len(images) == 0 && len(spec.ImageURLs) > 0 {
		images = append(images, spec.ImageURLs...)
	}

	duration := spec.Duration
	if strings.HasPrefix(strings.ToLower(spec.LogicalModel), "happywan") || duration <= 0 {
		duration = ResolveHappyWanDuration(spec)
	}
	ratio := ResolveSafeRatioForNonVideoAdaptive(spec.Ratio, len(spec.VideoURLs) > 0, spec.InputMeta)
	res := NormalizeVideoResolution(spec.Resolution, "720p")

	// 严格仅发送标准字段：绝不发 seconds / aspect_ratio / audio 冲突别名
	body := map[string]any{
		"model":      spec.UpstreamModel,
		"prompt":     spec.TranslatedPrompt,
		"duration":   duration,
		"resolution": res,
	}
	if ratio != "" {
		body["ratio"] = ratio
	}
	if len(images) > 0 {
		body["images"] = images
	}
	if len(spec.VideoURLs) > 0 {
		body["videos"] = spec.VideoURLs
	}
	if len(spec.AudioURLs) > 0 {
		body["audios"] = spec.AudioURLs
	}
	if spec.GenerateAudio != nil {
		body["generate_audio"] = *spec.GenerateAudio
	}
	if spec.Seed != nil && *spec.Seed >= 0 {
		body["seed"] = *spec.Seed
	}

	headers := map[string]string{}
	if spec.IdempotencyKey != "" {
		headers["X-Client-Request-Id"] = spec.IdempotencyKey
	}

	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/videos/generations"
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodPost, endpoint, creds.APIKey, headers, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	created, err := unwrapXingAPIObject(respBody)
	if err != nil {
		return nil, fmt.Errorf("invalid xingapi create response: %w", err)
	}
	// 按 id -> task_id -> request_id 顺序提取完整原始任务号（严禁截断前缀）
	upstreamID := firstNonEmpty(
		videoAsString(created["id"]),
		videoAsString(created["task_id"]),
		videoAsString(created["request_id"]),
	)
	if upstreamID == "" {
		return nil, errors.New("xingapi create response missing id/task_id/request_id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func (a *XingAPIVideoAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedVideoJobSpec) (*MediaProviderPollResult, error) {
	base := a.normalizeBaseURL(creds.BaseURL)
	endpoint := base + "/videos/" + url.PathEscape(upstreamTaskID)

	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodGet, endpoint, creds.APIKey, nil, nil)
	if err != nil {
		// 轮询遇临时网络异常：保留原任务号退避重试，绝不重提 POST
		return &MediaProviderPollResult{
			Status:         MediaTaskStatusRunning,
			TransientRetry: true,
		}, nil
	}
	if status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout || status >= 500 {
		return &MediaProviderPollResult{
			Status:            MediaTaskStatusRunning,
			TransientRetry:    true,
			RetryAfterSeconds: parseRetryAfterSeconds(hdr),
		}, nil
	}
	if status < 200 || status >= 300 {
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	task, err := unwrapXingAPIObject(respBody)
	if err != nil {
		return &MediaProviderPollResult{
			Status:         MediaTaskStatusRunning,
			TransientRetry: true,
		}, nil
	}

	rawStatus := strings.ToLower(videoAsString(task["status"]))
	actualDur := videoAsInt(task["duration"])
	if actualDur <= 0 {
		actualDur = videoAsInt(task["seconds"])
	}
	res := &MediaProviderPollResult{
		Progress:         videoAsInt(task["progress"]),
		ActualDuration:   actualDur,
		ActualResolution: strings.ToLower(videoAsString(task["resolution"])),
		ActualRatio:      videoAsString(task["ratio"]),
	}

	switch rawStatus {
	case "preparing", "queued", "pending", "submitted":
		res.Status = MediaTaskStatusQueued
	case "running", "processing", "in_progress":
		res.Status = MediaTaskStatusRunning
	case "completed", "succeeded", "success", "done", "finished":
		res.Status = MediaTaskStatusSucceeded
		res.Progress = 100

		contentObj := videoAsMap(task["content"])
		metaObj := videoAsMap(task["metadata"])
		directURL := firstNonEmpty(
			videoAsString(task["video_url"]),
			videoAsString(task["download_url"]),
			videoAsString(task["content_url"]),
			videoAsString(task["url"]),
			videoAsString(contentObj["video_url"]),
			videoAsString(metaObj["url"]),
		)

		// 若无直链或直链本身指向同域 /content 鉴权端点，直接走 DownloadContent（带 Bearer + 跨域 302 剥离）
		if directURL == "" || isXingAPIAuthContentURL(base, directURL) {
			res.NeedsContentDownload = true
		} else {
			res.Outputs = []MediaProviderOutputBlob{{
				Index:      0,
				MimeType:   "video/mp4",
				SourceURL:  directURL,
				DurationMS: int64(actualDur) * 1000,
			}}
		}

		if usageObj := videoAsMap(task["usage"]); usageObj != nil {
			totalTokens := videoAsInt64(usageObj["total_tokens"])
			if totalTokens <= 0 {
				totalTokens = videoAsInt64(usageObj["completion_tokens"])
			}
			billSec := videoAsInt(usageObj["billing_seconds"])
			outDur := videoAsInt(usageObj["output_video_duration"])
			if outDur <= 0 {
				outDur = videoAsInt(usageObj["seconds"])
			}
			if outDur <= 0 {
				outDur = actualDur
			}
			inDur := videoAsFloat(usageObj["input_video_duration"])
			mode := VideoBillingModePerSecond
			if totalTokens > 0 && billSec <= 0 {
				mode = VideoBillingModeToken
			}
			res.Usage = &MediaTaskUsage{
				BillingMode:       mode,
				DurationSeconds:   outDur,
				InputVideoSeconds: inDur,
				BillingSeconds:    billSec,
				TotalTokens:       totalTokens,
				Currency:          "CNY",
			}
		}
	case "failed", "failure", "error":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(task["error"])
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), videoAsString(task["code"]), "UPSTREAM_FAILED")
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(task["error"]),
			videoAsString(task["message"]),
			videoAsString(task["error_message"]),
			"upstream task failed",
		)
	case "timeout", "timed_out":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(task["error"])
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), videoAsString(task["code"]), "UPSTREAM_TIMEOUT")
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(task["error"]),
			videoAsString(task["message"]),
			videoAsString(task["error_message"]),
			"upstream task timed out",
		)
	case "cancelled", "canceled", "expired":
		res.Status = MediaTaskStatusCancelled
		res.ErrorMessage = "upstream task cancelled or expired"
	default:
		res.Status = MediaTaskStatusRunning
	}

	return res, nil
}

func (a *XingAPIVideoAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/videos/" + url.PathEscape(upstreamTaskID) + "/content"
	return downloadVideoBinary(ctx, a.httpClient, endpoint, creds.APIKey)
}

func (a *XingAPIVideoAdapter) Cancel(_ context.Context, _ VideoAccountCredentials, _ string) error {
	return nil
}

func (a *XingAPIVideoAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
	start := time.Now()
	base := a.normalizeBaseURL(creds.BaseURL)

	status, _, body, err := doJSONRequest(ctx, a.httpClient, http.MethodGet, base+"/models", creds.APIKey, nil, nil)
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
		models := extractModelsFromOpenAIModelsBody(body)
		return &MediaAccountTestResult{
			OK:             true,
			LatencyMS:      latency,
			HTTPStatus:     status,
			Message:        "连接正常，鉴权通过",
			DetectedModels: models,
		}, nil
	}
	_, msg := extractUpstreamErrorFields(body)
	return &MediaAccountTestResult{
		OK:         false,
		LatencyMS:  latency,
		HTTPStatus: status,
		Message:    firstNonEmpty("鉴权或接口探测失败: "+msg, fmt.Sprintf("上游返回 HTTP %d", status)),
	}, nil
}

func isXingAPIAuthContentURL(base, rawURL string) bool {
	uBase, err1 := url.Parse(base)
	uTarget, err2 := url.Parse(rawURL)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(uBase.Host, uTarget.Host) && strings.HasSuffix(strings.TrimRight(uTarget.Path, "/"), "/content")
}
