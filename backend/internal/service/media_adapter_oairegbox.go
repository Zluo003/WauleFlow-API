package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const defaultOairegboxBaseURL = "https://api.oairegbox.cc"

var (
	// oairegboxAllowedAspectRatios 严格限定支持画幅，绝不向上游发送 21:9 或 adaptive。
	oairegboxAllowedAspectRatios = []string{"16:9", "9:16", "1:1", "4:3", "3:4"}

	oairegboxImageRefRegex = regexp.MustCompile(`@(?:图片|图)(\d+)`)
	oairegboxVideoRefRegex = regexp.MustCompile(`@视频(\d+)`)
	oairegboxAudioRefRegex = regexp.MustCompile(`@音频(\d+)`)
)

// OairegboxVideoAdapter 适配 Oairegbox 视频协议（/v1/videos），支持 Muse Video 2.0（720p 4-30 秒直出、首尾帧及多模态参考，不支持 21:9）。
// 协议铁律：
// 1. seconds 必须发送字符串（"4".."30"）；
// 2. 首尾帧使用蛇形字段 first_frame / last_frame 且严禁发送 aspect_ratio / ratio 或混发多参考；
// 3. 非首尾帧使用蛇形字段 reference_images / reference_videos / reference_audios，提示词中 @图N/@图片N/@视频N/@音频N 转为 @ImageN/@VideoN/@AudioN；
// 4. adaptive/auto/空画幅省略 aspect_ratio；21:9 及其他不支持比例严禁透传，安全回退 "16:9"；
// 5. 显式固定传入 style_preset="none" 与 skill_preset="none"（彻底关闭内置画风与电影学技能注入，不透传 custom_style/custom_skill）。
type OairegboxVideoAdapter struct {
	httpClient *http.Client
}

func NewOairegboxVideoAdapter(client *http.Client) *OairegboxVideoAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &OairegboxVideoAdapter{httpClient: client}
}

func (a *OairegboxVideoAdapter) Type() string {
	return VideoAdapterOairegbox
}

func (a *OairegboxVideoAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		return defaultOairegboxBaseURL
	}
	for {
		trimmed := u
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
		return defaultOairegboxBaseURL
	}
	return u
}

func translatePromptRefsForOairegbox(prompt string) string {
	if !strings.Contains(prompt, "@") {
		return prompt
	}
	out := oairegboxImageRefRegex.ReplaceAllString(prompt, "@Image$1")
	out = oairegboxVideoRefRegex.ReplaceAllString(out, "@Video$1")
	out = oairegboxAudioRefRegex.ReplaceAllString(out, "@Audio$1")
	return out
}

func resolveOairegboxSeconds(spec *UnifiedVideoJobSpec) string {
	return strconv.Itoa(resolveMuseDuration(spec))
}

func resolveOairegboxAspectRatio(raw string) (string, bool) {
	r := strings.ToLower(strings.TrimSpace(raw))
	if r == "" || r == "adaptive" || r == "auto" {
		return "", false
	}
	if videoStringsContainsIgnoreCase(oairegboxAllowedAspectRatios, r) {
		return r, true
	}
	// 严禁向 Oairegbox 发送 21:9 或非法画幅，安全回退 16:9
	return "16:9", true
}

func buildOairegboxSubmitBody(spec *UnifiedVideoJobSpec) map[string]any {
	upstreamModel := firstNonEmpty(strings.TrimSpace(spec.UpstreamModel), VideoModelMuseVideo20)
	prompt := translatePromptRefsForOairegbox(firstNonEmpty(strings.TrimSpace(spec.TranslatedPrompt), strings.TrimSpace(spec.Prompt)))

	body := map[string]any{
		"model":        upstreamModel,
		"prompt":       prompt,
		"seconds":      resolveOairegboxSeconds(spec),
		"style_preset": "none",
		"skill_preset": "none",
	}
	if neg := strings.TrimSpace(spec.NegativePrompt); neg != "" {
		body["negative_prompt"] = neg
	}
	if spec.Seed != nil && *spec.Seed >= 0 {
		body["seed"] = *spec.Seed
	}

	hasFrames := spec.FirstFrameURL != "" || spec.LastFrameURL != ""
	if hasFrames {
		// 首尾帧模式严格使用蛇形 first_frame / last_frame，严禁发送 aspect_ratio/ratio 且不混发多参考
		if spec.FirstFrameURL != "" {
			body["first_frame"] = spec.FirstFrameURL
		}
		if spec.LastFrameURL != "" {
			body["last_frame"] = spec.LastFrameURL
		}
		return body
	}

	if ratio, ok := resolveOairegboxAspectRatio(spec.Ratio); ok {
		body["aspect_ratio"] = ratio
	}
	if len(spec.ImageURLs) > 0 {
		body["reference_images"] = spec.ImageURLs
	}
	if len(spec.VideoURLs) > 0 {
		body["reference_videos"] = spec.VideoURLs
	}
	if len(spec.AudioURLs) > 0 {
		body["reference_audios"] = spec.AudioURLs
	}
	return body
}

func (a *OairegboxVideoAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedVideoJobSpec) (*MediaProviderSubmitResult, error) {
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

	body := buildOairegboxSubmitBody(spec)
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

	var root map[string]any
	if err := json.Unmarshal(respBody, &root); err != nil {
		return nil, fmt.Errorf("invalid oairegbox create response: %w", err)
	}
	parsed := root
	if dataObj := videoAsMap(root["data"]); dataObj != nil {
		parsed = dataObj
	}

	upstreamID := firstNonEmpty(
		videoAsString(parsed["id"]),
		videoAsString(parsed["task_id"]),
		videoAsString(root["id"]),
		videoAsString(root["task_id"]),
	)
	rawStatus := strings.ToLower(firstNonEmpty(videoAsString(parsed["status"]), videoAsString(root["status"])))
	videoURL := extractOairegboxVideoURL(root, parsed)
	actualDur := extractOairegboxDuration(root, parsed)

	if videoURL != "" && (isOairegboxSucceededStatus(rawStatus) || upstreamID == "") {
		var usage *MediaTaskUsage
		if actualDur > 0 {
			usage = &MediaTaskUsage{
				BillingMode:     VideoBillingModePerSecond,
				DurationSeconds: actualDur,
				BillingSeconds:  actualDur,
				Currency:        "CNY",
			}
		}
		return &MediaProviderSubmitResult{
			UpstreamTaskID: upstreamID,
			Status:         MediaTaskStatusSucceeded,
			Outputs: []MediaProviderOutputBlob{{
				Index:      0,
				MimeType:   "video/mp4",
				SourceURL:  videoURL,
				DurationMS: int64(actualDur) * 1000,
			}},
			Usage: usage,
		}, nil
	}

	if upstreamID == "" {
		return nil, errors.New("oairegbox create response missing task id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func isOairegboxSucceededStatus(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completed", "succeeded", "success", "done", "finished":
		return true
	default:
		return false
	}
}

func extractOairegboxDataFirstURL(m map[string]any) string {
	if m == nil {
		return ""
	}
	arr, ok := m["data"].([]any)
	if !ok || len(arr) == 0 {
		return ""
	}
	first := videoAsMap(arr[0])
	if first == nil {
		return ""
	}
	return firstNonEmpty(videoAsString(first["url"]), videoAsString(first["video_url"]))
}

func extractOairegboxVideoURL(root, parsed map[string]any) string {
	resultObj := videoAsMap(parsed["result"])
	if resultObj == nil {
		resultObj = videoAsMap(root["result"])
	}
	contentObj := videoAsMap(parsed["content"])
	if contentObj == nil {
		contentObj = videoAsMap(root["content"])
	}
	metaObj := videoAsMap(parsed["metadata"])
	if metaObj == nil {
		metaObj = videoAsMap(root["metadata"])
	}
	return firstNonEmpty(
		videoAsString(parsed["video_url"]),
		videoAsString(root["video_url"]),
		videoAsString(parsed["url"]),
		videoAsString(root["url"]),
		extractOairegboxDataFirstURL(parsed),
		extractOairegboxDataFirstURL(root),
		videoAsString(parsed["share_url"]),
		videoAsString(root["share_url"]),
		videoAsString(parsed["proxy_url"]),
		videoAsString(root["proxy_url"]),
		videoAsString(resultObj["video_url"]),
		videoAsString(resultObj["url"]),
		videoAsString(contentObj["video_url"]),
		videoAsString(metaObj["url"]),
	)
}

func parseOairegboxSecondsValue(v any) int {
	if n := videoAsInt(v); n > 0 {
		return n
	}
	if f := videoAsFloat(v); f > 0 {
		return int(math.Round(f))
	}
	return 0
}

func extractOairegboxDuration(root, parsed map[string]any) int {
	usageObj := videoAsMap(parsed["usage"])
	if usageObj == nil {
		usageObj = videoAsMap(root["usage"])
	}
	return firstPositiveInt(
		parseOairegboxSecondsValue(parsed["seconds"]),
		parseOairegboxSecondsValue(parsed["duration"]),
		parseOairegboxSecondsValue(root["seconds"]),
		parseOairegboxSecondsValue(root["duration"]),
		parseOairegboxSecondsValue(usageObj["output_video_duration"]),
		parseOairegboxSecondsValue(usageObj["seconds"]),
		parseOairegboxSecondsValue(usageObj["billing_seconds"]),
	)
}

func (a *OairegboxVideoAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedVideoJobSpec) (*MediaProviderPollResult, error) {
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

	var root map[string]any
	if err := json.Unmarshal(respBody, &root); err != nil {
		return &MediaProviderPollResult{Status: MediaTaskStatusRunning, TransientRetry: true}, nil
	}
	parsed := root
	if dataObj := videoAsMap(root["data"]); dataObj != nil {
		parsed = dataObj
	}

	rawStatus := strings.ToLower(firstNonEmpty(videoAsString(parsed["status"]), videoAsString(root["status"])))
	actualDur := extractOairegboxDuration(root, parsed)
	progress := videoAsInt(parsed["progress"])
	if progress == 0 {
		progress = videoAsInt(root["progress"])
	}
	res := &MediaProviderPollResult{
		Progress:         progress,
		ActualDuration:   actualDur,
		ActualResolution: strings.ToLower(firstNonEmpty(videoAsString(parsed["resolution"]), videoAsString(root["resolution"]), "720p")),
		ActualRatio:      firstNonEmpty(videoAsString(parsed["aspect_ratio"]), videoAsString(parsed["ratio"]), videoAsString(root["aspect_ratio"])),
	}

	switch rawStatus {
	case "completed", "succeeded", "success", "done", "finished":
		res.Status = MediaTaskStatusSucceeded
		res.Progress = 100
		videoURL := extractOairegboxVideoURL(root, parsed)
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

		usageObj := videoAsMap(parsed["usage"])
		if usageObj == nil {
			usageObj = videoAsMap(root["usage"])
		}
		if usageObj != nil || actualDur > 0 {
			outDur := firstPositiveInt(
				parseOairegboxSecondsValue(usageObj["output_video_duration"]),
				parseOairegboxSecondsValue(usageObj["seconds"]),
				actualDur,
			)
			billSec := firstPositiveInt(
				parseOairegboxSecondsValue(usageObj["billing_seconds"]),
				outDur,
			)
			res.Usage = &MediaTaskUsage{
				BillingMode:       VideoBillingModePerSecond,
				DurationSeconds:   outDur,
				InputVideoSeconds: videoAsFloat(usageObj["input_video_duration"]),
				BillingSeconds:    billSec,
				Currency:          "CNY",
			}
		}
	case "failed", "failure", "error":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		if errObj == nil {
			errObj = videoAsMap(root["error"])
		}
		res.ErrorCode = firstNonEmpty(
			videoAsString(errObj["code"]),
			videoAsString(errObj["type"]),
			videoAsString(parsed["code"]),
			videoAsString(root["code"]),
			"UPSTREAM_FAILED",
		)
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(parsed["error"]),
			videoAsString(root["error"]),
			videoAsString(parsed["message"]),
			videoAsString(root["message"]),
			"upstream task failed",
		)
	case "timeout", "timed_out":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		if errObj == nil {
			errObj = videoAsMap(root["error"])
		}
		res.ErrorCode = firstNonEmpty(
			videoAsString(errObj["code"]),
			videoAsString(parsed["code"]),
			videoAsString(root["code"]),
			"UPSTREAM_TIMEOUT",
		)
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(parsed["error"]),
			videoAsString(root["error"]),
			videoAsString(parsed["message"]),
			videoAsString(root["message"]),
			"upstream task timed out",
		)
	case "cancelled", "canceled", "expired":
		res.Status = MediaTaskStatusCancelled
		res.ErrorMessage = firstNonEmpty(videoAsString(parsed["message"]), videoAsString(root["message"]), "upstream task cancelled")
	default:
		// 其余中间态（queued/in_progress/processing/running/pending/submitted/generating/tool_running/stitching/merging 等）统一归为 Running
		res.Status = MediaTaskStatusRunning
	}

	return res, nil
}

func (a *OairegboxVideoAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/videos/" + url.PathEscape(upstreamTaskID) + "/content"
	return downloadVideoBinary(ctx, a.httpClient, endpoint, creds.APIKey)
}

func (a *OairegboxVideoAdapter) Cancel(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) error {
	if strings.TrimSpace(upstreamTaskID) == "" {
		return nil
	}
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/videos/" + url.PathEscape(upstreamTaskID)
	status, hdr, body, err := doJSONRequest(ctx, a.httpClient, http.MethodDelete, endpoint, creds.APIKey, nil, nil)
	if err != nil {
		return err
	}
	if (status >= 200 && status < 300) || status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		return nil
	}
	return classifyUpstreamHTTPError(status, hdr, body)
}

func (a *OairegboxVideoAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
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
		return &MediaAccountTestResult{
			OK:             true,
			LatencyMS:      latency,
			HTTPStatus:     status,
			Message:        "连接正常，鉴权通过",
			DetectedModels: extractModelsFromOpenAIModelsBody(body),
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
