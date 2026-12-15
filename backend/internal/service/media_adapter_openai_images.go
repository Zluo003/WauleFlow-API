package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OpenAIImagesMediaAdapter 适配标准 OpenAI /v1/images/generations 与 /v1/images/edits 协议，
// 供 Admin 图片账号池（media_accounts, adapter_type="openai_images"）统一纳管 GPT Image 2.5/2.6、Nano Banana、Gemini Image 等聚合上游。
type OpenAIImagesMediaAdapter struct {
	httpClient *http.Client
}

func NewOpenAIImagesMediaAdapter(client *http.Client) *OpenAIImagesMediaAdapter {
	var transport http.RoundTripper
	if client != nil {
		transport = client.Transport
	}
	return &OpenAIImagesMediaAdapter{
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   accountImageUpstreamTimeout,
		},
	}
}

func (a *OpenAIImagesMediaAdapter) Type() string {
	return ImageAdapterOpenAIImages
}

func (a *OpenAIImagesMediaAdapter) normalizeBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		u = "https://api.openai.com"
	}
	u = strings.TrimSuffix(u, "/v1/images/generations")
	u = strings.TrimSuffix(u, "/v1/images/edits")
	u = strings.TrimSuffix(u, "/v1")
	return strings.TrimRight(u, "/")
}

func (a *OpenAIImagesMediaAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedImageJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("image job spec is required")
	}
	if err := assertNoAssetURIs(spec.ReferenceImageURLs...); err != nil {
		return nil, err
	}
	base := a.normalizeBaseURL(creds.BaseURL)
	nVal := spec.N
	if nVal < 1 {
		nVal = 1
	}
	sizeStr := strings.TrimSpace(spec.Resolution)
	if _, _, ok := ParseWxH(sizeStr); !ok {
		_, _, sizeStr, _ = resolveOpenAIImageDimensions(sizeStr, "1:1")
	}

	upParams := buildAccountImageUpstreamParams(spec.UpstreamModel, spec.Params)
	payload := map[string]any{
		"model":  spec.UpstreamModel,
		"prompt": spec.TranslatedPrompt,
		"n":      nVal,
		"size":   sizeStr,
	}
	if upParams.Quality != "" && upParams.Quality != "auto" {
		payload["quality"] = upParams.Quality
	}
	if upParams.Background != "" && upParams.Background != "auto" {
		payload["background"] = upParams.Background
	}
	if upParams.OutputFormat != "" && upParams.OutputFormat != "auto" {
		payload["output_format"] = upParams.OutputFormat
	}
	if upParams.IsGPTImage26 && upParams.Complexity != "" && upParams.Complexity != "auto" {
		payload["complexity"] = upParams.Complexity
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/images/generations", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(creds.APIKey))

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamErrorBodyBytes))
		return nil, classifyUpstreamHTTPError(resp.StatusCode, resp.Header, errBody)
	}
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var parsed openAIImageResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("invalid openai_images response: %w", err)
	}
	blobs := make([]MediaProviderOutputBlob, 0, len(parsed.Data))
	for idx, item := range parsed.Data {
		if b64 := strings.TrimSpace(item.B64JSON); b64 != "" {
			data, decErr := base64.StdEncoding.DecodeString(b64)
			if decErr != nil {
				return nil, fmt.Errorf("decode openai_images b64_json[%d]: %w", idx, decErr)
			}
			mimeType := http.DetectContentType(data)
			if !strings.HasPrefix(mimeType, "image/") {
				mimeType = "image/png"
			}
			w, h, _ := decodeImageDimensions(data)
			blobs = append(blobs, MediaProviderOutputBlob{
				Index:    idx,
				MimeType: mimeType,
				Data:     data,
				Width:    w,
				Height:   h,
			})
		} else if u := strings.TrimSpace(item.URL); u != "" {
			blobs = append(blobs, MediaProviderOutputBlob{
				Index:     idx,
				SourceURL: u,
			})
		}
	}
	if len(blobs) == 0 {
		return nil, errors.New("openai_images response contained no outputs")
	}
	return &MediaProviderSubmitResult{
		Status:  MediaTaskStatusSucceeded,
		Outputs: blobs,
	}, nil
}

func (a *OpenAIImagesMediaAdapter) Poll(_ context.Context, _ VideoAccountCredentials, _ string, _ *UnifiedImageJobSpec) (*MediaProviderPollResult, error) {
	return nil, errors.New("openai_images adapter completes synchronously on submit")
}

func (a *OpenAIImagesMediaAdapter) DownloadContent(_ context.Context, _ VideoAccountCredentials, _ string) ([]byte, string, int, int, error) {
	return nil, "", 0, 0, errors.New("openai_images adapter does not expose /content endpoint")
}

// TestConnection 免扣费探测 OpenAI 兼容生图上游鉴权与模型列表（GET /v1/models）。
func (a *OpenAIImagesMediaAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
	start := time.Now()
	probeURL := a.normalizeBaseURL(creds.BaseURL) + "/v1/models"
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
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		_, msg := extractUpstreamErrorFields(body)
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  latency,
			HTTPStatus: status,
			Message:    firstNonEmpty("鉴权失败: "+msg, "API Key 无效或无权限"),
		}, nil
	}
	if status >= 200 && status < 300 {
		detected := make([]string, 0)
		var modelResp struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &modelResp) == nil {
			for _, m := range modelResp.Data {
				if isAccountImageGenerationModel(m.ID) {
					detected = append(detected, m.ID)
				}
			}
		}
		return &MediaAccountTestResult{
			OK:             true,
			LatencyMS:      latency,
			HTTPStatus:     status,
			Message:        "连接正常，鉴权通过",
			DetectedModels: detected,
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
