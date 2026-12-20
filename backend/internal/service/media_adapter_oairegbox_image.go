package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OairegboxImageAdapter 适配 Oairegbox 生图与多图编辑协议（/v1/images/generations），
// 支持 Muse Image 2.0（原生 2K、7 种常用画幅比例不含 21:9、最多 20 张参考图、n=1..4）。
// 协议铁律：
// 1. 严禁发送 asset://、style、layer、layer_max_count；
// 2. aspect_ratio 仅允许 7 种合法画幅（默认 "1:1"），绝不发送 "21:9" 或 "1024x1024"；
// 3. 兼容同步直出（data[].url / data[].b64_json）与异步任务轮询（GET /v1/images/generations/{task_id}）。
type OairegboxImageAdapter struct {
	httpClient *http.Client
}

func NewOairegboxImageAdapter(client *http.Client) *OairegboxImageAdapter {
	if client == nil {
		client = &http.Client{Timeout: accountImageUpstreamTimeout}
	}
	return &OairegboxImageAdapter{httpClient: client}
}

func (a *OairegboxImageAdapter) Type() string {
	return VideoAdapterOairegbox
}

func (a *OairegboxImageAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		return defaultOairegboxBaseURL
	}
	for {
		trimmed := u
		trimmed = strings.TrimSuffix(trimmed, "/v1/images/generations")
		trimmed = strings.TrimRight(trimmed, "/")
		trimmed = strings.TrimSuffix(trimmed, "/v1/images/edits")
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

func resolveOairegboxImageAspectRatio(raw string) string {
	r := strings.TrimSpace(raw)
	if _, ok := museImagePresetDimensions[r]; ok {
		return r
	}
	return "1:1"
}

func normalizeOairegboxImageOutputFormat(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "png":
		return "png"
	case "jpeg", "jpg":
		return "jpeg"
	case "webp":
		return "webp"
	default:
		return ""
	}
}

func buildOairegboxImageSubmitBody(spec *UnifiedImageJobSpec) map[string]any {
	upstreamModel := firstNonEmpty(strings.TrimSpace(spec.UpstreamModel), ImageModelMuseImage20)
	prompt := firstNonEmpty(strings.TrimSpace(spec.TranslatedPrompt), strings.TrimSpace(spec.Prompt))

	nVal := spec.N
	if nVal < 1 {
		nVal = 1
	}
	if nVal > 4 {
		nVal = 4
	}

	rawRatio := firstNonEmpty(spec.Ratio, stringFromParams(spec.Params, "ratio"), stringFromParams(spec.Params, "aspect_ratio"))
	body := map[string]any{
		"model":           upstreamModel,
		"prompt":          prompt,
		"aspect_ratio":    resolveOairegboxImageAspectRatio(rawRatio),
		"n":               nVal,
		"response_format": "url",
	}

	if len(spec.ReferenceImageURLs) > 0 {
		refs := spec.ReferenceImageURLs
		if len(refs) > 20 {
			refs = refs[:20]
		}
		body["images"] = refs
	}

	if neg := firstNonEmpty(strings.TrimSpace(spec.NegativePrompt), stringFromParams(spec.Params, "negative_prompt")); neg != "" {
		body["negative_prompt"] = neg
	}
	if seed, hasSeed := optionalInt64FromParams(spec.Params, "seed"); hasSeed && seed >= 0 {
		body["seed"] = seed
	}
	if outFmt := normalizeOairegboxImageOutputFormat(stringFromParams(spec.Params, "output_format")); outFmt != "" {
		body["output_format"] = outFmt
	}
	return body
}

func decodeOairegboxB64Image(raw string) ([]byte, string, int, int, error) {
	cleaned := strings.TrimSpace(raw)
	if comma := strings.Index(cleaned, ","); strings.HasPrefix(strings.ToLower(cleaned), "data:") && comma > 0 {
		cleaned = strings.TrimSpace(cleaned[comma+1:])
	}
	data, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(cleaned)
		if err != nil {
			return nil, "", 0, 0, err
		}
	}
	mimeType := http.DetectContentType(data)
	if !strings.HasPrefix(mimeType, "image/") {
		mimeType = "image/png"
	}
	w, h, _ := decodeImageDimensions(data)
	return data, mimeType, w, h, nil
}

func extractOairegboxImageOutputs(root, parsed map[string]any) ([]MediaProviderOutputBlob, error) {
	var rawItems []any
	if arr, ok := parsed["data"].([]any); ok && len(arr) > 0 {
		rawItems = arr
	} else if arr, ok := root["data"].([]any); ok && len(arr) > 0 {
		rawItems = arr
	} else if arr, ok := parsed["images"].([]any); ok && len(arr) > 0 {
		rawItems = arr
	}

	blobs := make([]MediaProviderOutputBlob, 0, len(rawItems))
	for idx, rawItem := range rawItems {
		switch item := rawItem.(type) {
		case map[string]any:
			if b64 := videoAsString(item["b64_json"]); b64 != "" {
				data, mimeType, w, h, err := decodeOairegboxB64Image(b64)
				if err != nil {
					return nil, fmt.Errorf("decode oairegbox image b64_json[%d]: %w", idx, err)
				}
				blobs = append(blobs, MediaProviderOutputBlob{
					Index:    idx,
					MimeType: mimeType,
					Data:     data,
					Width:    w,
					Height:   h,
				})
				continue
			}
			if imgURL := firstNonEmpty(videoAsString(item["url"]), videoAsString(item["image_url"])); imgURL != "" {
				blobs = append(blobs, MediaProviderOutputBlob{
					Index:     idx,
					SourceURL: imgURL,
					Width:     videoAsInt(item["width"]),
					Height:    videoAsInt(item["height"]),
				})
			}
		case string:
			if u := strings.TrimSpace(item); u != "" {
				blobs = append(blobs, MediaProviderOutputBlob{
					Index:     idx,
					SourceURL: u,
				})
			}
		}
	}

	if len(blobs) == 0 {
		if b64 := firstNonEmpty(videoAsString(parsed["b64_json"]), videoAsString(root["b64_json"])); b64 != "" {
			data, mimeType, w, h, err := decodeOairegboxB64Image(b64)
			if err != nil {
				return nil, fmt.Errorf("decode oairegbox image b64_json: %w", err)
			}
			blobs = append(blobs, MediaProviderOutputBlob{
				Index:    0,
				MimeType: mimeType,
				Data:     data,
				Width:    w,
				Height:   h,
			})
		} else if imgURL := firstNonEmpty(
			videoAsString(parsed["image_url"]),
			videoAsString(parsed["url"]),
			videoAsString(root["image_url"]),
			videoAsString(root["url"]),
		); imgURL != "" {
			blobs = append(blobs, MediaProviderOutputBlob{
				Index:     0,
				SourceURL: imgURL,
			})
		}
	}
	return blobs, nil
}

func (a *OairegboxImageAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedImageJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("image job spec is required")
	}
	if err := assertNoAssetURIs(spec.ReferenceImageURLs...); err != nil {
		return nil, err
	}

	body := buildOairegboxImageSubmitBody(spec)
	headers := map[string]string{}
	if spec.IdempotencyKey != "" {
		headers["Idempotency-Key"] = spec.IdempotencyKey
	}

	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/images/generations"
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodPost, endpoint, creds.APIKey, headers, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	var root map[string]any
	if err := json.Unmarshal(respBody, &root); err != nil {
		return nil, fmt.Errorf("invalid oairegbox image response: %w", err)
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
	if rawStatus == "failed" || rawStatus == "failure" || rawStatus == "error" {
		errCode, errMsg := extractUpstreamErrorFields(respBody)
		return nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadGateway,
			Code:           firstNonEmpty(errCode, "UPSTREAM_FAILED"),
			Message:        firstNonEmpty(errMsg, "upstream image generation failed"),
			ShouldFailover: false,
		}
	}

	blobs, decErr := extractOairegboxImageOutputs(root, parsed)
	if decErr != nil {
		return nil, decErr
	}
	if len(blobs) > 0 && (rawStatus == "" || isOairegboxSucceededStatus(rawStatus)) {
		return &MediaProviderSubmitResult{
			UpstreamTaskID: upstreamID,
			Status:         MediaTaskStatusSucceeded,
			Outputs:        blobs,
		}, nil
	}

	if upstreamID != "" {
		return &MediaProviderSubmitResult{
			UpstreamTaskID: upstreamID,
			Status:         MediaTaskStatusSubmitted,
		}, nil
	}

	return nil, errors.New("oairegbox image response contained neither outputs nor task id")
}

func (a *OairegboxImageAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedImageJobSpec) (*MediaProviderPollResult, error) {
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
	progress := videoAsInt(parsed["progress"])
	if progress == 0 {
		progress = videoAsInt(root["progress"])
	}
	res := &MediaProviderPollResult{Progress: progress}

	switch rawStatus {
	case "completed", "succeeded", "success", "done", "finished":
		blobs, decErr := extractOairegboxImageOutputs(root, parsed)
		if decErr != nil {
			return nil, decErr
		}
		res.Status = MediaTaskStatusSucceeded
		res.Progress = 100
		res.Outputs = blobs
	case "failed", "failure", "error":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		if errObj == nil {
			errObj = videoAsMap(root["error"])
		}
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), videoAsString(parsed["code"]), videoAsString(root["code"]), "UPSTREAM_FAILED")
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(parsed["error"]),
			videoAsString(root["error"]),
			videoAsString(parsed["message"]),
			videoAsString(root["message"]),
			"upstream image generation failed",
		)
	case "timeout", "timed_out":
		res.Status = MediaTaskStatusFailed
		errObj := videoAsMap(parsed["error"])
		if errObj == nil {
			errObj = videoAsMap(root["error"])
		}
		res.ErrorCode = firstNonEmpty(videoAsString(errObj["code"]), videoAsString(parsed["code"]), videoAsString(root["code"]), "UPSTREAM_TIMEOUT")
		res.ErrorMessage = firstNonEmpty(
			videoAsString(errObj["message"]),
			videoAsString(parsed["error"]),
			videoAsString(root["error"]),
			videoAsString(parsed["message"]),
			videoAsString(root["message"]),
			"upstream image generation timed out",
		)
	case "cancelled", "canceled", "expired":
		res.Status = MediaTaskStatusCancelled
		res.ErrorMessage = firstNonEmpty(videoAsString(parsed["message"]), videoAsString(root["message"]), "upstream task cancelled")
	default:
		// 若某些上游轮询接口完成时省略 status 但直接返回了 data 数组，也兼容判定成功
		if rawStatus == "" {
			blobs, decErr := extractOairegboxImageOutputs(root, parsed)
			if decErr == nil && len(blobs) > 0 {
				res.Status = MediaTaskStatusSucceeded
				res.Progress = 100
				res.Outputs = blobs
				return res, nil
			}
		}
		res.Status = MediaTaskStatusRunning
	}
	return res, nil
}

func (a *OairegboxImageAdapter) DownloadContent(_ context.Context, _ VideoAccountCredentials, _ string) ([]byte, string, int, int, error) {
	return nil, "", 0, 0, errors.New("oairegbox image adapter delivers image URLs or b64_json directly without /content endpoint")
}

func (a *OairegboxImageAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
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
