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
	apimartDefaultBaseURL   = "https://api.apimart.ai"
	apimartMusicModelName   = "ai-music"
	apimartMusicGenerations = "/v1/music/generations"
	apimartMusicTasksPrefix = "/v1/music/tasks/"
)

// APIMartAudioAdapter 适配 APIMart 官方 Suno V6 / V6.1 音乐生成协议：
// - 仅调用 POST /v1/music/generations 与 GET /v1/music/tasks/{task_id}?language=zh；
// - 严格白名单 version 仅限 "v6" / "v6.1"，绝不发送 wild/mini/custom_model_id/persona_id/max_mode/auto_lyrics；
// - 轮询遇到 status="unknown" 或 429/5xx 严格保号退避重试，绝不重发收费 POST；
// - 成品音轨直链下载剥离鉴权头并按 Content-Type / 魔数 / URL 精准识别 mp3/m4a/wav 转存 OSS；
// - TestConnection 使用免费任务探活接口验证 Bearer Token，严禁提交扣费生成请求。
type APIMartAudioAdapter struct {
	httpClient *http.Client
}

func NewAPIMartAudioAdapter(client *http.Client) *APIMartAudioAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &APIMartAudioAdapter{httpClient: client}
}

func (a *APIMartAudioAdapter) Type() string {
	return AudioAdapterAPIMart
}

func (a *APIMartAudioAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		u = apimartDefaultBaseURL
	}
	u = strings.TrimSuffix(u, apimartMusicGenerations)
	u = strings.TrimSuffix(u, "/v1/music/tasks")
	u = strings.TrimSuffix(u, "/v1")
	return strings.TrimRight(u, "/")
}

func classifyAPIMartAudioHTTPError(status int, header http.Header, body []byte) *UpstreamVideoError {
	upErr := classifyUpstreamHTTPError(status, header, body)
	switch status {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden:
		// 密钥失效、无权限或上游余额不足时立即触发 failover 并冷却问题账号
		upErr.ShouldFailover = true
		upErr.ShouldCooldown = true
	}
	return upErr
}

func (a *APIMartAudioAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedAudioJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("audio job spec is required")
	}
	version, err := ResolveSunoUpstreamVersion(spec.LogicalModel, spec.UpstreamModel)
	if err != nil {
		return nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "UNSUPPORTED_VERSION",
			Message:        err.Error(),
			ShouldFailover: false,
		}
	}

	// 按 APIMart 官方文档构造最小纯净请求体，严禁透传 max_mode / custom_model_id / persona_id / auto_lyrics 等未接入字段
	body := map[string]any{
		"model":   apimartMusicModelName,
		"version": version,
		"custom":  spec.Custom,
	}
	if spec.Instrumental {
		body["instrumental"] = true
	}
	if !spec.Custom {
		prompt := strings.TrimSpace(spec.Prompt)
		if prompt == "" {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "PROMPT_REQUIRED",
				Message:        "prompt is required in inspiration mode",
				ShouldFailover: false,
			}
		}
		body["prompt"] = prompt
	} else {
		style := strings.TrimSpace(spec.Style)
		if style == "" {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "STYLE_REQUIRED",
				Message:        "style is required in custom mode",
				ShouldFailover: false,
			}
		}
		body["style"] = style
		prompt := strings.TrimSpace(spec.Prompt)
		if !spec.Instrumental && prompt == "" {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "PROMPT_REQUIRED",
				Message:        "lyrics prompt is required in custom song mode",
				ShouldFailover: false,
			}
		}
		// 自定义歌曲必填歌词；自定义纯音乐若填写结构性提示词则原样透传，为空时省略该字段
		if prompt != "" {
			body["prompt"] = prompt
		}
		if title := strings.TrimSpace(spec.Title); title != "" {
			body["title"] = title
		}
		if neg := strings.TrimSpace(spec.NegativeTags); neg != "" {
			body["negative_tags"] = neg
		}
		if spec.Duration >= SunoMusicMinDurationSeconds && spec.Duration <= SunoMusicMaxDurationSeconds {
			body["duration"] = spec.Duration
		}
	}
	if !spec.Instrumental && strings.TrimSpace(spec.VocalGender) != "" {
		body["vocal_gender"] = strings.TrimSpace(spec.VocalGender)
	}
	if format := strings.TrimSpace(spec.AudioFormat); format != "" {
		body["audio_format"] = strings.ToLower(format)
	}

	endpoint := a.normalizeBaseURL(creds.BaseURL) + apimartMusicGenerations
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodPost, endpoint, creds.APIKey, nil, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, classifyAPIMartAudioHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("invalid apimart music create response: %w", err)
	}
	if bizCode := videoAsInt(parsed["code"]); bizCode != 0 && (bizCode < 200 || bizCode >= 300) {
		return nil, classifyAPIMartAudioHTTPError(bizCode, hdr, respBody)
	}

	upstreamID := extractMaiTokenAudioTaskID(parsed)
	if upstreamID == "" {
		return nil, errors.New("apimart music create response missing task_id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func (a *APIMartAudioAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedAudioJobSpec) (*MediaProviderPollResult, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + apimartMusicTasksPrefix + url.PathEscape(upstreamTaskID) + "?language=zh"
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
		return nil, classifyAPIMartAudioHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return &MediaProviderPollResult{
			Status:         MediaTaskStatusRunning,
			TransientRetry: true,
		}, nil
	}
	if bizCode := videoAsInt(parsed["code"]); bizCode != 0 && (bizCode < 200 || bizCode >= 300) {
		if bizCode == http.StatusTooManyRequests || bizCode >= 500 {
			return &MediaProviderPollResult{
				Status:            MediaTaskStatusRunning,
				TransientRetry:    true,
				RetryAfterSeconds: parseRetryAfterSeconds(hdr),
			}, nil
		}
		return nil, classifyAPIMartAudioHTTPError(bizCode, hdr, respBody)
	}
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		parsed = dataObj
	}

	rawStatus := strings.ToLower(videoAsString(parsed["status"]))
	res := &MediaProviderPollResult{
		Progress: videoAsInt(parsed["progress"]),
	}

	switch rawStatus {
	case "pending", "queued", "submitted":
		res.Status = MediaTaskStatusQueued
	case "processing", "running", "in_progress":
		res.Status = MediaTaskStatusRunning
	case "unknown":
		// APIMart 文档明确要求：status="unknown" 时保号退避重试，切勿判失败或新建收费任务
		res.Status = MediaTaskStatusRunning
		res.TransientRetry = true
	case "completed", "succeeded", "success", "done", "finished":
		blobs, totalDuration := parseAPIMartMusicOutputs(parsed)
		if len(blobs) == 0 {
			res.Status = MediaTaskStatusFailed
			res.ErrorCode = "UPSTREAM_EMPTY_OUTPUT"
			res.ErrorMessage = "upstream music task completed without downloadable audio"
			return res, nil
		}
		res.Status = MediaTaskStatusSucceeded
		res.Progress = 100
		res.Outputs = blobs
		res.Usage = &MediaTaskUsage{
			BillingMode:         AudioBillingModePerRequest,
			OutputAudioDuration: math.Round(totalDuration*100) / 100,
			AudioCount:          len(blobs),
			Currency:            "CNY",
		}
	case "failed", "failure", "error":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), videoAsString(errObj["type"]), "UPSTREAM_FAILED")
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(parsed["error"]),
			videoAsString(parsed["message"]),
			"upstream music generation failed",
		)
	case "cancelled", "canceled", "expired":
		res.Status = MediaTaskStatusCancelled
		res.ErrorMessage = "upstream music task cancelled"
	default:
		res.Status = MediaTaskStatusRunning
	}

	return res, nil
}

// parseAPIMartMusicOutputs 按实际返回长度解析 data.result.music[] 全部有效音轨（不写死曲目数），
// 仅保留脱敏文本元数据（title / tags / lyrics / duration_ms），严禁带出 audio_id / image_url / 上游域名。
func parseAPIMartMusicOutputs(parsed map[string]any) ([]MediaProviderOutputBlob, float64) {
	var rawList []any
	if resultObj := videoAsMap(parsed["result"]); resultObj != nil {
		if list, ok := resultObj["music"].([]any); ok && len(list) > 0 {
			rawList = list
		}
	}
	if len(rawList) == 0 {
		if list, ok := parsed["music"].([]any); ok && len(list) > 0 {
			rawList = list
		}
	}
	if len(rawList) == 0 {
		return nil, 0
	}

	out := make([]MediaProviderOutputBlob, 0, len(rawList))
	firstDuration := 0.0
	for _, raw := range rawList {
		item := videoAsMap(raw)
		if item == nil {
			continue
		}
		audioURL := firstNonEmpty(videoAsString(item["audio_url"]), videoAsString(item["url"]))
		if audioURL == "" {
			continue
		}
		durSec := videoAsFloat(item["duration"])
		if len(out) == 0 && durSec > 0 {
			firstDuration = durSec
		}
		tags := firstNonEmpty(videoAsString(item["display_tags"]), videoAsString(item["tags"]))
		out = append(out, MediaProviderOutputBlob{
			Index:      len(out),
			MimeType:   inferAudioMimeFromURL(audioURL),
			SourceURL:  audioURL,
			DurationMS: int64(math.Round(durSec * 1000)),
			Title:      strings.TrimSpace(videoAsString(item["title"])),
			Tags:       strings.TrimSpace(tags),
			Lyrics:     strings.TrimSpace(videoAsString(item["lyrics"])),
		})
	}
	return out, firstDuration
}

// DownloadContent APIMart 音乐成品通过 Poll 返回的 audio_url 直链下载，不支持 /content 端点。
func (a *APIMartAudioAdapter) DownloadContent(_ context.Context, _ VideoAccountCredentials, _ string) ([]byte, string, error) {
	return nil, "", errors.New("apimart audio adapter downloads outputs via audio_url directly")
}

// TestConnection 零扣费探测 APIMart Bearer Token 鉴权与连通性（GET /v1/music/tasks/probe_auth_check?language=zh），
// 200/400/404 均表明鉴权通过且任务查询链路通畅，401/402/403 判为失败，绝不提交收费生成请求。
func (a *APIMartAudioAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
	start := time.Now()
	base := a.normalizeBaseURL(creds.BaseURL)
	probeURL := base + apimartMusicTasksPrefix + "probe_auth_check?language=zh"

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
			DetectedModels: []string{AudioModelSunoV6, AudioModelSunoV61},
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
	if status == http.StatusPaymentRequired {
		_, msg := extractUpstreamErrorFields(body)
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  latency,
			HTTPStatus: status,
			Message:    firstNonEmpty("账户余额不足: "+msg, "上游账户余额不足"),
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
