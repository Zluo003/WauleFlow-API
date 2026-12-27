package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ImageUpstreamAdapter 定义上游图片供应商适配接口（Seedream 等异步多图/图层拆解协议）。
type ImageUpstreamAdapter interface {
	Type() string
	Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedImageJobSpec) (*MediaProviderSubmitResult, error)
	Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, spec *UnifiedImageJobSpec) (*MediaProviderPollResult, error)
	DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, int, int, error)
	TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error)
}

// MaiTokenImageAdapter 适配 MaiToken 官方 Seedream 生图与透明图层拆解协议（/v1/images/tasks）。
// 铁律：严禁发送 ratio / aspect_ratio、支持 layer:true 免 prompt、轮询 429/5xx 保号退避绝不重提 POST、
// 成品直链下载不带 Authorization、/content 跨域 302 强制剥离 Authorization 且校验真实图片内容。
type MaiTokenImageAdapter struct {
	httpClient *http.Client
}

func NewMaiTokenImageAdapter(client *http.Client) *MaiTokenImageAdapter {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &MaiTokenImageAdapter{httpClient: client}
}

func (a *MaiTokenImageAdapter) Type() string {
	return VideoAdapterMaiToken
}

func (a *MaiTokenImageAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		u = "https://api.mai-token.com"
	}
	u = strings.TrimSuffix(u, "/v1/images/tasks")
	u = strings.TrimSuffix(u, "/v1/images/generations")
	u = strings.TrimSuffix(u, "/v1")
	return strings.TrimRight(u, "/")
}

func (a *MaiTokenImageAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedImageJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("image job spec is required")
	}
	if err := assertNoAssetURIs(spec.ReferenceImageURLs...); err != nil {
		return nil, err
	}
	for _, refURL := range spec.ReferenceImageURLs {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(refURL)), "data:") {
			return nil, errors.New("data: base64 uri is forbidden for seedream reference_images")
		}
	}

	// 严格遵守 Seedream 官方协议（/v1/images/tasks）：
	// 1. 绝不发送 ratio / aspect_ratio，绝不发送 "high" 或 "3K"（官方实测拒绝二者，仅接受 1K/1.5K/2K 或 <=8,294,400 px 的 WxH）；
	// 2. 显式自定义 WxH 超出官方像素上限（8,294,400 px）时返回能力不兼容错误，不冷却账号并透明切换至特价渠道；
	// 3. 常规生图选 3K（或 high）：发送按比例换算好的精确 WxH（如 16:9 -> "3840x2160"），未传比例时回退 "2880x2880"；
	// 4. 图层拆解（layer:true）：1K / 1.5K / 2K / auto 保持原样，3K（或 high）发送 "2880x2880"；
	// 5. 1K / 1.5K / 2K 常规生图保持原有行为不变。
	const seedreamOfficial3KFallbackWxH = "2880x2880"
	resolution := strings.TrimSpace(spec.Resolution)
	rawW, rawH, isExplicitWxH := ParseWxH(spec.RawResolutionInput)
	if !spec.Layer && isExplicitWxH {
		if rawW*rawH > SeedreamMaxTotalPixels {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "CAPABILITY_NOT_SUPPORTED",
				Message:        fmt.Sprintf("custom resolution %dx%d exceeds official Seedream 5.5 limit (%d px)", rawW, rawH, SeedreamMaxTotalPixels),
				ShouldFailover: true,
				ShouldCooldown: false,
			}
		}
		resolution = fmt.Sprintf("%dx%d", rawW, rawH)
	} else if spec.Layer {
		switch strings.ToUpper(resolution) {
		case "AUTO":
			resolution = "auto"
		case "1K", "1.5K", "2K":
			resolution = strings.ToUpper(resolution)
		case "3K", "HIGH":
			resolution = seedreamOfficial3KFallbackWxH
		default:
			fallbackTier := normalizeSeedreamTierLabel(firstNonEmpty(spec.Tier, "1K"))
			switch fallbackTier {
			case "3K":
				resolution = seedreamOfficial3KFallbackWxH
			case "1K", "1.5K", "2K":
				resolution = fallbackTier
			default:
				resolution = "1K"
			}
		}
	} else if strings.EqualFold(normalizeSeedreamTierLabel(spec.Tier), "3K") || strings.EqualFold(resolution, "3K") || strings.EqualFold(resolution, "HIGH") {
		if rw, rh, ok := ParseWxH(resolution); ok && rw*rh <= SeedreamMaxTotalPixels {
			resolution = fmt.Sprintf("%dx%d", rw, rh)
		} else {
			resolution = seedreamOfficial3KFallbackWxH
		}
	}
	body := map[string]any{
		"model":      spec.UpstreamModel,
		"resolution": resolution,
	}
	if strings.TrimSpace(spec.TranslatedPrompt) != "" {
		body["prompt"] = spec.TranslatedPrompt
	}
	if len(spec.ReferenceImageURLs) > 0 {
		body["reference_images"] = spec.ReferenceImageURLs
	}
	if !spec.Layer && spec.N > 1 {
		body["n"] = spec.N
	}
	if spec.Layer {
		po := map[string]any{
			"layer": true,
		}
		if spec.HasLayerMaxCount && spec.LayerMaxCount >= SeedreamMinLayerCount && spec.LayerMaxCount <= SeedreamMaxLayerCount {
			po["layer_max_count"] = spec.LayerMaxCount
		}
		body["provider_options"] = po
	}

	headers := map[string]string{}
	if spec.IdempotencyKey != "" {
		headers["Idempotency-Key"] = spec.IdempotencyKey
	}

	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/images/tasks"
	status, hdr, respBody, err := doJSONRequest(ctx, a.httpClient, http.MethodPost, endpoint, creds.APIKey, headers, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, classifyUpstreamHTTPError(status, hdr, respBody)
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("invalid maitoken image create response: %w", err)
	}
	if dataObj := videoAsMap(parsed["data"]); dataObj != nil {
		parsed = dataObj
	}
	upstreamID := firstNonEmpty(videoAsString(parsed["id"]), videoAsString(parsed["task_id"]))
	if upstreamID == "" {
		return nil, errors.New("maitoken image create response missing task id")
	}

	return &MediaProviderSubmitResult{
		UpstreamTaskID: upstreamID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func (a *MaiTokenImageAdapter) Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, _ *UnifiedImageJobSpec) (*MediaProviderPollResult, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/images/tasks/" + url.PathEscape(upstreamTaskID)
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
		// 仅当顶层没有 status 且 data 是对象包装时解包（普通响应中 data 是图片数组）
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
		res.Status = MediaTaskStatusRunning
	}

	return res, nil
}

func parseMaiTokenImageOutputs(parsed map[string]any) []MediaProviderOutputBlob {
	// 优先读取 images[]（含完整 size 与 layer 元数据），次选 data[]，再次 urls[]
	if list, ok := parsed["images"].([]any); ok && len(list) > 0 {
		out := make([]MediaProviderOutputBlob, 0, len(list))
		for i, raw := range list {
			item := videoAsMap(raw)
			if item == nil {
				continue
			}
			imgURL := firstNonEmpty(videoAsString(item["url"]), videoAsString(item["image_url"]))
			if imgURL == "" {
				continue
			}
			w, h, _ := ParseWxH(videoAsString(item["size"]))
			if w <= 0 {
				w = videoAsInt(item["width"])
			}
			if h <= 0 {
				h = videoAsInt(item["height"])
			}
			out = append(out, MediaProviderOutputBlob{
				Index:     i,
				MimeType:  "image/png",
				SourceURL: imgURL,
				Width:     w,
				Height:    h,
				Layer:     parseImageLayerMeta(item["layer"]),
			})
		}
		if len(out) > 0 {
			return out
		}
	}

	if list, ok := parsed["data"].([]any); ok && len(list) > 0 {
		out := make([]MediaProviderOutputBlob, 0, len(list))
		for i, raw := range list {
			item := videoAsMap(raw)
			if item == nil {
				continue
			}
			imgURL := firstNonEmpty(videoAsString(item["url"]), videoAsString(item["image_url"]))
			w, h, _ := ParseWxH(videoAsString(item["size"]))
			if w <= 0 {
				w = videoAsInt(item["width"])
			}
			if h <= 0 {
				h = videoAsInt(item["height"])
			}
			if imgURL != "" {
				out = append(out, MediaProviderOutputBlob{
					Index:     i,
					MimeType:  "image/png",
					SourceURL: imgURL,
					Width:     w,
					Height:    h,
					Layer:     parseImageLayerMeta(item["layer"]),
				})
				continue
			}
			if b64 := strings.TrimSpace(videoAsString(item["b64_json"])); b64 != "" {
				if decoded, err := base64.StdEncoding.DecodeString(b64); err == nil && len(decoded) > 0 {
					dw, dh, detectedFmt := decodeImageDimensions(decoded)
					if w <= 0 {
						w = dw
					}
					if h <= 0 {
						h = dh
					}
					out = append(out, MediaProviderOutputBlob{
						Index:    i,
						MimeType: resolveImageMimeType("", detectedFmt, decoded),
						Data:     decoded,
						Width:    w,
						Height:   h,
						Layer:    parseImageLayerMeta(item["layer"]),
					})
				}
			}
		}
		if len(out) > 0 {
			return out
		}
	}

	if list, ok := parsed["urls"].([]any); ok && len(list) > 0 {
		out := make([]MediaProviderOutputBlob, 0, len(list))
		for i, raw := range list {
			if imgURL := videoAsString(raw); imgURL != "" {
				out = append(out, MediaProviderOutputBlob{
					Index:     i,
					MimeType:  "image/png",
					SourceURL: imgURL,
				})
			}
		}
		return out
	}

	return nil
}

func parseImageLayerMeta(raw any) *MediaImageLayerMeta {
	m := videoAsMap(raw)
	if len(m) == 0 {
		return nil
	}
	meta := &MediaImageLayerMeta{
		ZIndex:      videoAsInt(m["z_index"]),
		Background:  videoAsString(m["background"]),
		Name:        videoAsString(m["name"]),
		Description: videoAsString(m["description"]),
	}
	if bb := videoAsMap(m["bounding_box"]); len(bb) > 0 {
		abs := parseIntSlice(bb["absolute"])
		norm := parseIntSlice(bb["normalized"])
		if len(abs) > 0 || len(norm) > 0 {
			meta.BoundingBox = &MediaImageBoundingBox{
				Absolute:   abs,
				Normalized: norm,
			}
		}
	}
	return meta
}

func parseIntSlice(raw any) []int {
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return nil
	}
	out := make([]int, 0, len(list))
	for _, item := range list {
		out = append(out, videoAsInt(item))
	}
	return out
}

func (a *MaiTokenImageAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, int, int, error) {
	endpoint := a.normalizeBaseURL(creds.BaseURL) + "/v1/images/" + url.PathEscape(upstreamTaskID) + "/content"
	return downloadImageBinary(ctx, a.httpClient, endpoint, creds.APIKey)
}

// TestConnection 免扣费探测图片鉴权与连通性（GET /v1/images/tasks/probe_auth_check，200/404 均判鉴权通过，401/403 判失败）。
func (a *MaiTokenImageAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
	start := time.Now()
	base := a.normalizeBaseURL(creds.BaseURL)
	probeURL := base + "/v1/images/tasks/probe_auth_check"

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

// downloadImageBinary 安全下载成品图片字节：
// - bearerToken 为空时绝不发送 Authorization 头（适用于成品图直链）；
// - bearerToken 非空时（/content 端点）经跨域 302 自动剥离 Authorization；
// - 强制校验 HTTP 200 + image/* 或 application/octet-stream，拒绝 JSON/HTML 错误页；
// - 自动通过标准库 image.DecodeConfig（及 WebP 头解析）提取真实像素宽高供 1K/2K 档精准结算。
func downloadImageBinary(ctx context.Context, baseClient *http.Client, targetURL string, bearerToken string) ([]byte, string, int, int, error) {
	dlClient := newVideoDownloadHTTPClient(baseClient)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", 0, 0, err
	}
	if strings.TrimSpace(bearerToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(bearerToken))
	}
	resp, err := dlClient.Do(req)
	if err != nil {
		return nil, "", 0, 0, &UpstreamVideoError{
			HTTPStatus: http.StatusBadGateway,
			Code:       "UPSTREAM_IMAGE_DOWNLOAD_ERROR",
			Message:    err.Error(),
			Transient:  true,
		}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamErrorBodyBytes))
		return nil, "", 0, 0, classifyUpstreamHTTPError(resp.StatusCode, resp.Header, body)
	}

	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !isValidImageContentType(ct) {
		return nil, "", 0, 0, fmt.Errorf("downloaded content is not an image binary (content-type: %q)", ct)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", 0, 0, err
	}
	if len(data) == 0 {
		return nil, "", 0, 0, errors.New("downloaded image response body is empty")
	}
	if looksLikeTextErrorPayload(data) {
		return nil, "", 0, 0, errors.New("downloaded image body looks like JSON or HTML error payload")
	}

	w, h, detectedFormat := decodeImageDimensions(data)
	mimeType := resolveImageMimeType(ct, detectedFormat, data)
	return data, mimeType, w, h, nil
}

func isValidImageContentType(ct string) bool {
	lower := strings.ToLower(strings.TrimSpace(ct))
	return strings.HasPrefix(lower, "image/") || strings.Contains(lower, "application/octet-stream")
}

func looksLikeTextErrorPayload(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return true
	}
	switch trimmed[0] {
	case '{', '[':
		return true
	case '<':
		prefix := strings.ToLower(string(trimmed[:min(len(trimmed), 32)]))
		if strings.HasPrefix(prefix, "<!doctype") || strings.HasPrefix(prefix, "<html") || strings.HasPrefix(prefix, "<?xml") {
			return true
		}
	}
	return false
}

// decodeImageDimensions 优先用标准库解码 PNG/JPEG/GIF，并内置无依赖 WebP 尺寸解码器。
func decodeImageDimensions(data []byte) (int, int, string) {
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		return cfg.Width, cfg.Height, format
	}
	if w, h, ok := parseWebPDimensions(data); ok {
		return w, h, "webp"
	}
	return 0, 0, ""
}

// parseWebPDimensions 解析 RIFF/WEBP（VP8 / VP8L / VP8X）头获取真实像素尺寸（零外部依赖）。
func parseWebPDimensions(data []byte) (int, int, bool) {
	if len(data) < 30 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, false
	}
	chunk := string(data[12:16])
	switch chunk {
	case "VP8X":
		if len(data) < 30 {
			return 0, 0, false
		}
		w := 1 + (int(data[24]) | int(data[25])<<8 | int(data[26])<<16)
		h := 1 + (int(data[27]) | int(data[28])<<8 | int(data[29])<<16)
		return w, h, w > 0 && h > 0
	case "VP8L":
		if len(data) < 25 || data[20] != 0x2f {
			return 0, 0, false
		}
		b := binary.LittleEndian.Uint32(data[21:25])
		w := int(b&0x3fff) + 1
		h := int((b>>14)&0x3fff) + 1
		return w, h, w > 0 && h > 0
	case "VP8 ":
		if len(data) < 30 || data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
			return 0, 0, false
		}
		w := int(binary.LittleEndian.Uint16(data[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(data[28:30]) & 0x3fff)
		return w, h, w > 0 && h > 0
	}
	return 0, 0, false
}

func resolveImageMimeType(contentType, format string, data []byte) string {
	switch format {
	case "png":
		return "image/png"
	case "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	}
	if strings.HasPrefix(contentType, "image/") {
		if semi := strings.Index(contentType, ";"); semi > 0 {
			return strings.TrimSpace(contentType[:semi])
		}
		return contentType
	}
	detected := http.DetectContentType(data)
	if strings.HasPrefix(detected, "image/") {
		return detected
	}
	return "image/png"
}
