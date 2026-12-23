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
	SDJUpstreamModel20      = "sdj-2.0"
	SDJUpstreamModel20Fast  = "sdj-2.0-fast"
	SDJUpstreamModel20Mini  = "sdj-2.0-mini"
	SDJUpstreamModel25      = "sdj-2.5"
	SDJUpstreamModel25Flash = "sdj-2.5-flash"
	SDJUpstreamModel26      = "sdj-2.6"
	SDJUpstreamModel26Flash = "sdj-2.6-flash"
)

type sdjModelCapabilities struct {
	UpstreamModel             string
	AllowedResolutions        []string
	MinDuration               int
	MinDurationWithVideo      int
	MaxDuration               int
	SupportsTaskType          bool
	SupportsReferenceTaskType bool
	SupportsEdit              bool
	SupportsExtend            bool
	SupportsAutoDuration      bool
	SupportsAdaptiveRatio     bool
}

var (
	sdjDefaultUpstreamModels = map[string]string{
		VideoModelSeedance20:      SDJUpstreamModel20,
		VideoModelSeedance20Fast:  SDJUpstreamModel20Fast,
		VideoModelSeedance20Mini:  SDJUpstreamModel20Mini,
		VideoModelSeedance25:      SDJUpstreamModel25,
		VideoModelSeedance25Flash: SDJUpstreamModel25Flash,
		VideoModelSeedance26:      SDJUpstreamModel26,
		VideoModelSeedance26Flash: SDJUpstreamModel26Flash,
	}

	sdjDefaultModelResolutions = map[string][]string{
		VideoModelSeedance20:      {"480p", "720p", "1080p", "4k"},
		VideoModelSeedance20Fast:  {"480p", "720p"},
		VideoModelSeedance20Mini:  {"480p", "720p"},
		VideoModelSeedance25:      {"480p", "720p", "1080p", "4k"},
		VideoModelSeedance25Flash: {"480p", "720p"},
		VideoModelSeedance26:      {"720p", "1080p", "4k"},
		VideoModelSeedance26Flash: {"480p", "720p", "1080p"},
	}

	sdjCapabilitiesByUpstream = map[string]sdjModelCapabilities{
		SDJUpstreamModel20: {
			UpstreamModel:             SDJUpstreamModel20,
			AllowedResolutions:        []string{"480p", "720p", "1080p", "4k"},
			MinDuration:               4,
			MinDurationWithVideo:      4,
			MaxDuration:               15,
			SupportsTaskType:          false,
			SupportsReferenceTaskType: false,
			SupportsEdit:              false,
			SupportsExtend:            false,
			SupportsAutoDuration:      true,
			SupportsAdaptiveRatio:     true,
		},
		SDJUpstreamModel20Fast: {
			UpstreamModel:             SDJUpstreamModel20Fast,
			AllowedResolutions:        []string{"480p", "720p"},
			MinDuration:               4,
			MinDurationWithVideo:      4,
			MaxDuration:               15,
			SupportsTaskType:          false,
			SupportsReferenceTaskType: false,
			SupportsEdit:              false,
			SupportsExtend:            false,
			SupportsAutoDuration:      true,
			SupportsAdaptiveRatio:     true,
		},
		SDJUpstreamModel20Mini: {
			UpstreamModel:             SDJUpstreamModel20Mini,
			AllowedResolutions:        []string{"480p", "720p"},
			MinDuration:               4,
			MinDurationWithVideo:      5,
			MaxDuration:               15,
			SupportsTaskType:          false,
			SupportsReferenceTaskType: false,
			SupportsEdit:              false,
			SupportsExtend:            false,
			SupportsAutoDuration:      true,
			SupportsAdaptiveRatio:     true,
		},
		SDJUpstreamModel25: {
			UpstreamModel:             SDJUpstreamModel25,
			AllowedResolutions:        []string{"480p", "720p", "1080p", "4k"},
			MinDuration:               4,
			MinDurationWithVideo:      4,
			MaxDuration:               30,
			SupportsTaskType:          true,
			SupportsReferenceTaskType: false,
			SupportsEdit:              true,
			SupportsExtend:            true,
			SupportsAutoDuration:      true,
			SupportsAdaptiveRatio:     true,
		},
		SDJUpstreamModel25Flash: {
			UpstreamModel:             SDJUpstreamModel25Flash,
			AllowedResolutions:        []string{"480p", "720p"},
			MinDuration:               4,
			MinDurationWithVideo:      4,
			MaxDuration:               30,
			SupportsTaskType:          true,
			SupportsReferenceTaskType: false,
			SupportsEdit:              true,
			SupportsExtend:            false,
			SupportsAutoDuration:      true,
			SupportsAdaptiveRatio:     true,
		},
		SDJUpstreamModel26: {
			UpstreamModel:             SDJUpstreamModel26,
			AllowedResolutions:        []string{"720p", "1080p", "4k"},
			MinDuration:               4,
			MinDurationWithVideo:      4,
			MaxDuration:               30,
			SupportsTaskType:          true,
			SupportsReferenceTaskType: true,
			SupportsEdit:              true,
			SupportsExtend:            true,
			SupportsAutoDuration:      false,
			SupportsAdaptiveRatio:     false,
		},
		SDJUpstreamModel26Flash: {
			UpstreamModel:             SDJUpstreamModel26Flash,
			AllowedResolutions:        []string{"480p", "720p", "1080p"},
			MinDuration:               4,
			MinDurationWithVideo:      4,
			MaxDuration:               30,
			SupportsTaskType:          true,
			SupportsReferenceTaskType: true,
			SupportsEdit:              true,
			SupportsExtend:            true,
			SupportsAutoDuration:      false,
			SupportsAdaptiveRatio:     false,
		},
	}
)

// DefaultSDJUpstreamModelForLogical 将 Seedance 标准逻辑模型名（或别名）映射为 MaiToken sdj分组 上游模型名。
func DefaultSDJUpstreamModelForLogical(logicalModel string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(logicalModel))
	if spec, ok := GetBuiltinVideoModelSpec(key); ok {
		key = spec.ID
	}
	upstream, ok := sdjDefaultUpstreamModels[key]
	return upstream, ok
}

// DefaultSDJResolutionsForLogical 返回指定 Seedance 逻辑模型在 MaiToken sdj分组 下的默认支持分辨率。
func DefaultSDJResolutionsForLogical(logicalModel string) ([]string, bool) {
	key := strings.ToLower(strings.TrimSpace(logicalModel))
	if spec, ok := GetBuiltinVideoModelSpec(key); ok {
		key = spec.ID
	}
	res, ok := sdjDefaultModelResolutions[key]
	if !ok {
		return nil, false
	}
	return copyVideoStrings(res), true
}

func resolveSDJModelAndCapabilities(logicalModel, upstreamModel string) (string, sdjModelCapabilities) {
	upTrim := strings.TrimSpace(upstreamModel)
	upLower := strings.ToLower(upTrim)

	// 1. 显式配置了已知 sdj-* 上游模型名时直接使用
	if caps, ok := sdjCapabilitiesByUpstream[upLower]; ok {
		return caps.UpstreamModel, caps
	}

	// 2. 若上游模型为空或为 Seedance 逻辑模型名/别名，自动映射至对应 sdj-* 上游模型
	if mapped, ok := DefaultSDJUpstreamModelForLogical(upLower); ok {
		return mapped, sdjCapabilitiesByUpstream[mapped]
	}
	if upTrim == "" {
		if mapped, ok := DefaultSDJUpstreamModelForLogical(logicalModel); ok {
			return mapped, sdjCapabilitiesByUpstream[mapped]
		}
	}

	// 3. 管理员配置了自定义上游模型名时保留原值，能力规格按逻辑模型回退
	if mapped, ok := DefaultSDJUpstreamModelForLogical(logicalModel); ok {
		caps := sdjCapabilitiesByUpstream[mapped]
		if upTrim != "" {
			caps.UpstreamModel = upTrim
		}
		return caps.UpstreamModel, caps
	}

	fallbackModel := firstNonEmpty(upTrim, strings.TrimSpace(logicalModel))
	return fallbackModel, sdjModelCapabilities{
		UpstreamModel:             fallbackModel,
		AllowedResolutions:        []string{"480p", "720p", "1080p", "4k"},
		MinDuration:               4,
		MinDurationWithVideo:      4,
		MaxDuration:               30,
		SupportsTaskType:          true,
		SupportsReferenceTaskType: false,
		SupportsEdit:              true,
		SupportsExtend:            true,
		SupportsAutoDuration:      true,
		SupportsAdaptiveRatio:     true,
	}
}

// MaiTokenSDJVideoAdapter 适配 MaiToken sdj分组 视频生成协议（/v1/videos），覆盖 Seedance 2.0 / 2.5 / 2.6 全系 7 款模型。
// 铁律：纯 content[] 提交（绝不混发顶层 referenceImages）、绝不发 draft、严禁 asset://、严格按模型隔离
// resolution / ratio / duration / omni_reference_task_type，对下游保持 Seedance 标准逻辑模型名与协议完全不变。
type MaiTokenSDJVideoAdapter struct {
	httpClient *http.Client
}

func NewMaiTokenSDJVideoAdapter(client *http.Client) *MaiTokenSDJVideoAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &MaiTokenSDJVideoAdapter{httpClient: client}
}

func (a *MaiTokenSDJVideoAdapter) Type() string {
	return VideoAdapterMaiTokenSDJ
}

func (a *MaiTokenSDJVideoAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		u = "https://api.mai-token.com"
	}
	for _, suffix := range []string{
		"/api/v3/contents/generations/tasks",
		"/api/v3",
		"/v1/video/generations",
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

func (a *MaiTokenSDJVideoAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedVideoJobSpec) (*MediaProviderSubmitResult, error) {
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

	upstreamModel, caps := resolveSDJModelAndCapabilities(spec.LogicalModel, spec.UpstreamModel)
	res := NormalizeVideoResolution(spec.Resolution, "720p")
	if len(caps.AllowedResolutions) > 0 && !videoStringsContainsIgnoreCase(caps.AllowedResolutions, res) {
		return nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "SDJ_UNSUPPORTED_RESOLUTION",
			Message:        fmt.Sprintf("resolution %q is not supported by upstream model %s", res, upstreamModel),
			ShouldFailover: true,
			ShouldCooldown: false,
		}
	}

	hasRefAssets := len(spec.ImageURLs) > 0 || len(spec.VideoURLs) > 0 || len(spec.AudioURLs) > 0
	hasRefVideos := len(spec.VideoURLs) > 0
	taskType := strings.ToLower(strings.TrimSpace(spec.TaskType))

	// 严格校验并决定 omni_reference_task_type：
	// - sdj-2.0 / 2.0-fast / 2.0-mini 传入任何 omni_reference_task_type 均会返回 HTTP 400，必须省略
	// - sdj-2.5-flash 仅支持 auto/edit，不支持 extend（传 extend 会 400）
	// - sdj-2.5 支持 auto/edit/extend（edit/extend 需携带参考视频）
	// - sdj-2.6 / sdj-2.6-flash 支持 reference（至少 1 份参考素材）/ edit / extend（edit/extend 需携带参考视频）
	var upstreamTaskType string
	switch taskType {
	case VideoTaskTypeReference:
		if caps.SupportsTaskType && caps.SupportsReferenceTaskType && hasRefAssets {
			upstreamTaskType = VideoTaskTypeReference
		}
	case VideoTaskTypeEdit:
		if !caps.SupportsEdit {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "SDJ_UNSUPPORTED_TASK_TYPE",
				Message:        fmt.Sprintf("task_type %q is not supported by upstream model %s", taskType, upstreamModel),
				ShouldFailover: true,
				ShouldCooldown: false,
			}
		}
		if hasRefVideos && caps.SupportsTaskType {
			upstreamTaskType = VideoTaskTypeEdit
		}
	case VideoTaskTypeExtend:
		if !caps.SupportsExtend {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "SDJ_UNSUPPORTED_TASK_TYPE",
				Message:        fmt.Sprintf("task_type %q is not supported by upstream model %s", taskType, upstreamModel),
				ShouldFailover: true,
				ShouldCooldown: false,
			}
		}
		if hasRefVideos && caps.SupportsTaskType {
			upstreamTaskType = VideoTaskTypeExtend
		}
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

	duration := resolveSDJDuration(spec, caps, hasRefVideos, upstreamTaskType)
	ratio, err := resolveSDJRatio(spec.Ratio, caps, hasRefVideos, upstreamTaskType, spec.InputMeta)
	if err != nil {
		return nil, err
	}

	body := map[string]any{
		"model":      upstreamModel,
		"content":    content,
		"resolution": res,
		"duration":   duration,
	}
	if ratio != "" {
		body["ratio"] = ratio
	}
	if upstreamTaskType != "" {
		body["omni_reference_task_type"] = upstreamTaskType
	}
	if spec.GenerateAudio != nil {
		body["generate_audio"] = *spec.GenerateAudio
	}
	if spec.CameraFixed != nil {
		body["camera_fixed"] = *spec.CameraFixed
	}
	if spec.NegativePrompt != "" {
		body["negative_prompt"] = spec.NegativePrompt
	}
	if spec.Seed != nil && *spec.Seed >= 0 {
		body["seed"] = *spec.Seed
	}
	if spec.Watermark != nil {
		body["watermark"] = *spec.Watermark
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
		return nil, fmt.Errorf("invalid maitoken sdj create response: %w", err)
	}
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		parsed = dataObj
	}
	upstreamID := firstNonEmpty(videoAsString(parsed["id"]), videoAsString(parsed["task_id"]))
	if upstreamID == "" {
		return nil, errors.New("maitoken sdj create response missing task id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func resolveSDJDuration(spec *UnifiedVideoJobSpec, caps sdjModelCapabilities, hasRefVideos bool, upstreamTaskType string) int {
	minDur := caps.MinDuration
	if minDur <= 0 {
		minDur = 4
	}
	if hasRefVideos && caps.MinDurationWithVideo > minDur {
		minDur = caps.MinDurationWithVideo
	}
	maxDur := caps.MaxDuration
	if maxDur < minDur {
		maxDur = 15
	}

	// 仅支持 -1 自动时长的模型（2.0 / 2.5）携带参考视频时允许发送 -1；2.6 / 2.6-flash 绝不发送 -1
	if caps.SupportsAutoDuration && hasRefVideos {
		if spec.Duration < 0 {
			return -1
		}
		if upstreamTaskType == VideoTaskTypeEdit && (!spec.DurationExplicit || spec.Duration <= 0) {
			return -1
		}
	}

	dur := spec.Duration
	if dur <= 0 {
		if !caps.SupportsAutoDuration && len(spec.InputVideoDurations) > 0 && spec.InputVideoDurations[0] > 0 &&
			!math.IsNaN(spec.InputVideoDurations[0]) && !math.IsInf(spec.InputVideoDurations[0], 0) {
			dur = int(math.Round(spec.InputVideoDurations[0]))
		} else {
			dur = 5
		}
	}
	if dur < minDur {
		dur = minDur
	}
	if dur > maxDur {
		dur = maxDur
	}
	return dur
}

func resolveSDJRatio(rawRatio string, caps sdjModelCapabilities, hasRefVideos bool, upstreamTaskType string, inputMeta map[string]any) (string, error) {
	r := strings.ToLower(strings.TrimSpace(rawRatio))
	if !caps.SupportsAdaptiveRatio {
		if r == "" {
			if inputMeta != nil {
				w, okW := toFloat64(inputMeta["width"])
				h, okH := toFloat64(inputMeta["height"])
				if okW && okH && w > 0 && h > 0 && !math.IsNaN(w) && !math.IsInf(w, 0) && !math.IsNaN(h) && !math.IsInf(h, 0) {
					return nearestStandardVideoRatio(w / h), nil
				}
			}
			return "16:9", nil
		}
		if !videoStringsContainsIgnoreCase(noAdaptiveVideoRatios, r) {
			return "", &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_RATIO",
				Message:        fmt.Sprintf("ratio %q is not supported by upstream model %s", r, caps.UpstreamModel),
				ShouldFailover: false,
				ShouldCooldown: false,
			}
		}
		return r, nil
	}

	if r == "auto" {
		r = "adaptive"
	}
	if r != "" {
		return r, nil
	}
	if hasRefVideos && (upstreamTaskType == VideoTaskTypeEdit || upstreamTaskType == VideoTaskTypeExtend) {
		return "adaptive", nil
	}
	return "", nil
}

func (a *MaiTokenSDJVideoAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedVideoJobSpec) (*MediaProviderPollResult, error) {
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
		videoAsInt(parsed["duration"]),
		videoAsInt(parsed["seconds"]),
		videoAsInt(usageObj["output_video_duration"]),
		videoAsInt(usageObj["seconds"]),
		videoAsInt(usageObj["billing_seconds"]),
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
			videoAsString(parsed["jm_video_url"]),
			videoAsString(resultObj["jm_video_url"]),
			videoAsString(contentObj["jm_video_url"]),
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

		if usageObj != nil {
			outDur := firstPositiveInt(
				videoAsInt(usageObj["output_video_duration"]),
				videoAsInt(usageObj["seconds"]),
				actualDur,
			)
			billSec := firstPositiveInt(
				videoAsInt(usageObj["billing_seconds"]),
				outDur,
			)
			inDur := videoAsFloat(usageObj["input_video_duration"])
			totalTokens := videoAsInt64(usageObj["total_tokens"])
			if totalTokens <= 0 {
				totalTokens = videoAsInt64(usageObj["completion_tokens"])
			}
			mode := VideoBillingModePerSecond
			if totalTokens > 0 && videoAsInt(usageObj["billing_seconds"]) <= 0 {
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

func firstPositiveInt(values ...int) int {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

func (a *MaiTokenSDJVideoAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/videos/" + url.PathEscape(upstreamTaskID) + "/content"
	return downloadVideoBinary(ctx, a.httpClient, endpoint, creds.APIKey)
}

func (a *MaiTokenSDJVideoAdapter) Cancel(_ context.Context, _ VideoAccountCredentials, _ string) error {
	return nil
}

func (a *MaiTokenSDJVideoAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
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
