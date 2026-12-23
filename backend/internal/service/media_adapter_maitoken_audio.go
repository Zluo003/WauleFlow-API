package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AudioUpstreamAdapter 定义上游音频供应商适配接口（Seed Audio 1.5 异步语音生成与多模态配音协议）。
type AudioUpstreamAdapter interface {
	Type() string
	Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedAudioJobSpec) (*MediaProviderSubmitResult, error)
	Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, spec *UnifiedAudioJobSpec) (*MediaProviderPollResult, error)
	DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, error)
	TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error)
}

// MaiTokenAudioAdapter 适配 MaiToken 官方 Seed Audio 1.5 语音生成与多模态配音协议（/v1/audio/generations & /v1/audio/tasks/{id}）。
// 铁律：严格按文档场景约束发送字段、不透传多余 UI 字段、轮询 429/5xx 保号退避绝不重提 POST、
// 成品音频直链下载不带 Authorization、/content 跨域 302 自动剥离 Authorization 且拒绝 JSON/HTML 错误页。
type MaiTokenAudioAdapter struct {
	httpClient *http.Client
}

func NewMaiTokenAudioAdapter(client *http.Client) *MaiTokenAudioAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &MaiTokenAudioAdapter{httpClient: client}
}

func (a *MaiTokenAudioAdapter) Type() string {
	return VideoAdapterMaiToken
}

func (a *MaiTokenAudioAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		u = "https://api.mai-token.com"
	}
	u = strings.TrimSuffix(u, "/v1/audio/generations")
	u = strings.TrimSuffix(u, "/v1/audio/tasks")
	u = strings.TrimSuffix(u, "/v1")
	return strings.TrimRight(u, "/")
}

func (a *MaiTokenAudioAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedAudioJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("audio job spec is required")
	}
	if err := assertNoAssetURIs(spec.ImageURLs...); err != nil {
		return nil, err
	}
	if err := assertNoAssetURIs(spec.AudioURLs...); err != nil {
		return nil, err
	}
	if err := assertNoAssetURIs(spec.VideoURLs...); err != nil {
		return nil, err
	}
	if err := ValidateSeedAudioScenarioConstraints(
		spec.Scenario,
		spec.Prompt,
		spec.VoiceID,
		len(spec.ImageURLs),
		len(spec.AudioURLs),
		len(spec.VideoURLs),
	); err != nil {
		return nil, err
	}

	upstreamModel := strings.TrimSpace(spec.UpstreamModel)
	if upstreamModel == "" {
		upstreamModel = AudioModelSeedAudio15
	}
	body := map[string]any{
		"model":    upstreamModel,
		"scenario": spec.Scenario,
		"prompt":   spec.Prompt,
	}
	if strings.TrimSpace(spec.VoiceID) != "" {
		body["voice_id"] = strings.TrimSpace(spec.VoiceID)
	}
	if spec.Scenario == AudioScenarioOmniDubbing {
		if len(spec.ImageURLs) > 0 {
			body["image_urls"] = spec.ImageURLs
		}
		if len(spec.AudioURLs) > 0 {
			body["audio_urls"] = spec.AudioURLs
		}
		if len(spec.VideoURLs) > 0 {
			body["video_urls"] = spec.VideoURLs
		}
	}
	if strings.TrimSpace(spec.CallbackURL) != "" {
		body["callback_url"] = strings.TrimSpace(spec.CallbackURL)
	}

	headers := map[string]string{}
	if spec.IdempotencyKey != "" {
		headers["Idempotency-Key"] = spec.IdempotencyKey
	}

	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/audio/generations"
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodPost, endpoint, creds.APIKey, headers, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("invalid maitoken audio create response: %w", err)
	}
	if bizCode := videoAsInt(parsed["code"]); bizCode != 0 && (bizCode < 200 || bizCode >= 300) {
		return nil, classifyUpstreamHTTPError(bizCode, hdr, respBody)
	}

	upstreamID := extractMaiTokenAudioTaskID(parsed)
	if upstreamID == "" {
		return nil, errors.New("maitoken audio create response missing task_id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

// extractMaiTokenAudioTaskID 兼容数组 data: [{ task_id }]、对象 data: { task_id } 及顶层 task_id/id 形态。
func extractMaiTokenAudioTaskID(parsed map[string]any) string {
	if len(parsed) == 0 {
		return ""
	}
	if dataList, ok := parsed["data"].([]any); ok && len(dataList) > 0 {
		if firstObj := videoAsMap(dataList[0]); firstObj != nil {
			if id := firstNonEmpty(videoAsString(firstObj["task_id"]), videoAsString(firstObj["id"])); id != "" {
				return id
			}
		}
	}
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		if id := firstNonEmpty(videoAsString(dataObj["task_id"]), videoAsString(dataObj["id"])); id != "" {
			return id
		}
	}
	return firstNonEmpty(videoAsString(parsed["task_id"]), videoAsString(parsed["id"]))
}

func (a *MaiTokenAudioAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedAudioJobSpec) (*MediaProviderPollResult, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/audio/tasks/" + url.PathEscape(upstreamTaskID)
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
	if status == http.StatusTooManyRequests || status >= 500 {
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
		parsed = dataObj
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
		blobs, firstDuration := parseMaiTokenAudioOutputs(parsed)
		if len(blobs) > 0 {
			res.Outputs = blobs
		} else {
			res.NeedsContentDownload = true
		}

		var outAudioDur float64
		var billingSec int
		var seconds int
		var audioCount int
		if usageObj := videoAsMap(parsed["usage"]); usageObj != nil {
			outAudioDur = videoAsFloat(usageObj["output_audio_duration"])
			billingSec = videoAsInt(usageObj["billing_seconds"])
			seconds = videoAsInt(usageObj["seconds"])
			audioCount = videoAsInt(usageObj["audio_count"])
		}
		if outAudioDur <= 0 {
			outAudioDur = firstDuration
		}
		if audioCount <= 0 {
			if len(blobs) > 0 {
				audioCount = len(blobs)
			} else {
				audioCount = 1
			}
		}

		resolvedBillingSec := billingSec
		if resolvedBillingSec <= 0 {
			resolvedBillingSec = seconds
		}
		if resolvedBillingSec <= 0 && outAudioDur > 0 {
			resolvedBillingSec = int(math.Ceil(outAudioDur))
		}
		if resolvedBillingSec < 1 && (outAudioDur > 0 || len(blobs) > 0) {
			resolvedBillingSec = 1
		}

		res.ActualDuration = resolvedBillingSec
		res.Usage = &MediaTaskUsage{
			BillingMode:         AudioBillingModePerSecond,
			DurationSeconds:     resolvedBillingSec,
			OutputAudioDuration: math.Round(outAudioDur*100) / 100,
			BillingSeconds:      resolvedBillingSec,
			AudioCount:          audioCount,
			Currency:            "CNY",
		}
	case "failed", "failure", "error":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), "UPSTREAM_FAILED")
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(parsed["error"]),
			videoAsString(parsed["message"]),
			"upstream audio generation failed",
		)
	case "cancelled", "canceled", "expired":
		res.Status = MediaTaskStatusCancelled
		res.ErrorMessage = "upstream task cancelled"
	default:
		res.Status = MediaTaskStatusRunning
	}

	return res, nil
}

func parseMaiTokenAudioOutputs(parsed map[string]any) ([]MediaProviderOutputBlob, float64) {
	var rawList []any
	if resultObj := videoAsMap(parsed["result"]); resultObj != nil {
		if list, ok := resultObj["audios"].([]any); ok && len(list) > 0 {
			rawList = list
		}
	}
	if len(rawList) == 0 {
		if list, ok := parsed["audios"].([]any); ok && len(list) > 0 {
			rawList = list
		}
	}

	if len(rawList) > 0 {
		out := make([]MediaProviderOutputBlob, 0, len(rawList))
		firstDuration := 0.0
		for i, raw := range rawList {
			item := videoAsMap(raw)
			if item == nil {
				continue
			}
			audioURL := firstNonEmpty(videoAsString(item["url"]), videoAsString(item["audio_url"]))
			if audioURL == "" {
				continue
			}
			durSec := videoAsFloat(item["duration"])
			if i == 0 && durSec > 0 {
				firstDuration = durSec
			}
			out = append(out, MediaProviderOutputBlob{
				Index:      i,
				MimeType:   inferAudioMimeFromURL(audioURL),
				SourceURL:  audioURL,
				DurationMS: int64(math.Round(durSec * 1000)),
			})
		}
		if len(out) > 0 {
			return out, firstDuration
		}
	}

	if singleURL := firstNonEmpty(videoAsString(parsed["audio_url"]), videoAsString(parsed["url"])); singleURL != "" {
		durSec := videoAsFloat(parsed["duration"])
		return []MediaProviderOutputBlob{{
			Index:      0,
			MimeType:   inferAudioMimeFromURL(singleURL),
			SourceURL:  singleURL,
			DurationMS: int64(math.Round(durSec * 1000)),
		}}, durSec
	}

	return nil, 0
}

func inferAudioMimeFromURL(rawURL string) string {
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	if q := strings.IndexByte(lower, '?'); q >= 0 {
		lower = lower[:q]
	}
	switch {
	case strings.HasSuffix(lower, ".wav"):
		return "audio/wav"
	case strings.HasSuffix(lower, ".ogg"), strings.HasSuffix(lower, ".opus"):
		return "audio/ogg"
	case strings.HasSuffix(lower, ".flac"):
		return "audio/flac"
	case strings.HasSuffix(lower, ".aac"):
		return "audio/aac"
	case strings.HasSuffix(lower, ".m4a"):
		return "audio/mp4"
	case strings.HasSuffix(lower, ".webm"):
		return "audio/webm"
	default:
		return "audio/mpeg"
	}
}

func (a *MaiTokenAudioAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/audio/tasks/" + url.PathEscape(upstreamTaskID) + "/content"
	return downloadAudioBinary(ctx, a.httpClient, endpoint, creds.APIKey)
}

// TestConnection 免扣费探测音频鉴权与连通性（GET /v1/audio/tasks/probe_auth_check，200/404 均判鉴权通过，401/403 判失败）。
func (a *MaiTokenAudioAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
	start := time.Now()
	base := a.normalizeBaseURL(creds.BaseURL)
	probeURL := base + "/v1/audio/tasks/probe_auth_check"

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
	if status == http.StatusOK || status == http.StatusNotFound || status == http.StatusBadRequest {
		return &MediaAccountTestResult{
			OK:             true,
			LatencyMS:      latency,
			HTTPStatus:     status,
			Message:        "连接正常，鉴权通过",
			DetectedModels: []string{AudioModelSeedAudio15},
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

// downloadAudioBinary 安全下载成品音频字节：
// - bearerToken 为空时绝不发送 Authorization 头（适用于 CDN 直链）；
// - bearerToken 非空时（/content 端点）经跨域 302 自动剥离 Authorization；
// - 强制校验 HTTP 200 + audio/* 或 application/octet-stream，拒绝 JSON/HTML 错误页。
func downloadAudioBinary(ctx context.Context, baseClient *http.Client, targetURL string, bearerToken string) ([]byte, string, error) {
	dlClient := newVideoDownloadHTTPClient(baseClient)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(bearerToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(bearerToken))
	}
	resp, err := dlClient.Do(req)
	if err != nil {
		return nil, "", &UpstreamVideoError{
			HTTPStatus: http.StatusBadGateway,
			Code:       "UPSTREAM_AUDIO_DOWNLOAD_ERROR",
			Message:    err.Error(),
			Transient:  true,
		}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamErrorBodyBytes))
		return nil, "", classifyUpstreamHTTPError(resp.StatusCode, resp.Header, body)
	}

	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !isValidAudioContentType(ct) {
		return nil, "", fmt.Errorf("downloaded content is not an audio binary (content-type: %q)", ct)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 {
		return nil, "", errors.New("downloaded audio response body is empty")
	}
	if looksLikeTextErrorPayload(data) {
		return nil, "", errors.New("downloaded audio body looks like JSON or HTML error payload")
	}

	mimeType := resolveAudioMimeType(ct, targetURL, data)
	return data, mimeType, nil
}

func isValidAudioContentType(ct string) bool {
	lower := strings.ToLower(strings.TrimSpace(ct))
	if lower == "" {
		return true
	}
	return strings.HasPrefix(lower, "audio/") ||
		strings.HasPrefix(lower, "video/mp4") ||
		strings.Contains(lower, "application/octet-stream") ||
		strings.Contains(lower, "binary/octet-stream")
}

func normalizeAudioMimeAlias(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if semi := strings.Index(lower, ";"); semi > 0 {
		lower = strings.TrimSpace(lower[:semi])
	}
	switch lower {
	case "audio/mp3", "audio/mpeg":
		return "audio/mpeg"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "audio/wav"
	case "audio/mp4", "audio/m4a", "audio/x-m4a", "video/mp4":
		return "audio/mp4"
	case "audio/ogg", "audio/opus":
		return "audio/ogg"
	case "audio/flac", "audio/x-flac":
		return "audio/flac"
	case "audio/aac", "audio/x-aac":
		return "audio/aac"
	case "audio/webm":
		return "audio/webm"
	default:
		if strings.HasPrefix(lower, "audio/") {
			return lower
		}
		return ""
	}
}

func detectAudioMimeFromMagic(data []byte) string {
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WAVE" {
		return "audio/wav"
	}
	// ISO Base Media File Format (.m4a / MP4 audio container): bytes[4:8] == "ftyp"
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		return "audio/mp4"
	}
	if len(data) >= 4 && string(data[0:4]) == "OggS" {
		return "audio/ogg"
	}
	if len(data) >= 4 && string(data[0:4]) == "fLaC" {
		return "audio/flac"
	}
	if len(data) >= 3 && string(data[0:3]) == "ID3" {
		return "audio/mpeg"
	}
	if len(data) >= 2 && data[0] == 0xff && (data[1]&0xe0) == 0xe0 {
		return "audio/mpeg"
	}
	return ""
}

func resolveAudioMimeType(contentType, targetURL string, data []byte) string {
	// 1. 优先采纳明确的音频 Content-Type（规范化常见别名如 audio/x-m4a -> audio/mp4）
	if norm := normalizeAudioMimeAlias(contentType); norm != "" {
		return norm
	}
	// 2. Content-Type 为 octet-stream / 空时按文件头魔数精确判别（支持 .wav/.m4a/.ogg/.flac/.mp3）
	if magic := detectAudioMimeFromMagic(data); magic != "" {
		return magic
	}
	detected := http.DetectContentType(data)
	if norm := normalizeAudioMimeAlias(detected); norm != "" {
		return norm
	}
	return inferAudioMimeFromURL(targetURL)
}
