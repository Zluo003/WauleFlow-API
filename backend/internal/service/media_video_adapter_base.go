package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	maxUpstreamErrorBodyBytes = 8 * 1024
	videoDownloadTimeout      = 10 * time.Minute
)

// VideoAccountCredentials 封装解密后的上游多模态供应商访问凭证（绝不落日志、绝不出响应）。
type VideoAccountCredentials struct {
	AccountID   int64
	AdapterType string
	BaseURL     string
	APIKey      string
	Extra       map[string]any
}

// UpstreamVideoError 携带结构化的上游 HTTP 错误特征，供多供应商账号池决定 Failover / 冷却 / 退避策略。
type UpstreamVideoError struct {
	HTTPStatus        int
	Code              string
	Message           string
	RetryAfterSeconds int
	ShouldFailover    bool
	ShouldCooldown    bool
	Transient         bool
}

func (e *UpstreamVideoError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return fmt.Sprintf("upstream status %d (%s): %s", e.HTTPStatus, e.Code, e.Message)
	}
	return fmt.Sprintf("upstream status %d (%s)", e.HTTPStatus, e.Code)
}

// VideoUpstreamAdapter 定义三大视频上游协议（Seedance Official / MaiToken / XingAPI）的统一适配接口。
type VideoUpstreamAdapter interface {
	Type() string
	Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedVideoJobSpec) (*MediaProviderSubmitResult, error)
	Poll(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string, spec *UnifiedVideoJobSpec) (*MediaProviderPollResult, error)
	DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, error)
	Cancel(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) error
	TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error)
}

// newVideoDownloadHTTPClient 构建跨域 302 跳转时强制剥离 Authorization / Cookie 的安全下载客户端。
func newVideoDownloadHTTPClient(base *http.Client) *http.Client {
	transport := http.DefaultTransport
	if base != nil && base.Transport != nil {
		transport = base.Transport
	}
	return &http.Client{
		Transport: transport,
		Timeout:   videoDownloadTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			if len(via) > 0 && !sameOriginHostPort(via[0].URL, req.URL) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
			}
			return nil
		},
	}
}

func sameOriginHostPort(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

// downloadVideoBinary 发起 GET 请求下载视频成片，强制校验 HTTP 200 及 Content-Type 为 video/* 或 application/octet-stream，
// 防止把上游 JSON 错误或 HTML 页面误存为 MP4；跨域 302 自动剥离 Authorization。
func downloadVideoBinary(ctx context.Context, baseClient *http.Client, targetURL string, bearerToken string) ([]byte, string, error) {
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
			HTTPStatus:     http.StatusBadGateway,
			Code:           "UPSTREAM_DOWNLOAD_NETWORK_ERROR",
			Message:        err.Error(),
			ShouldFailover: false,
			Transient:      true,
		}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamErrorBodyBytes))
		return nil, "", classifyUpstreamHTTPError(resp.StatusCode, resp.Header, body)
	}

	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !isValidVideoContentType(ct) {
		return nil, "", fmt.Errorf("downloaded content is not a video binary (content-type: %q)", ct)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", &UpstreamVideoError{
			HTTPStatus:     http.StatusBadGateway,
			Code:           "UPSTREAM_DOWNLOAD_READ_ERROR",
			Message:        err.Error(),
			ShouldFailover: false,
			Transient:      true,
		}
	}
	if len(data) == 0 {
		return nil, "", errors.New("downloaded video response body is empty")
	}

	mimeType := "video/mp4"
	if strings.HasPrefix(ct, "video/") {
		if semi := strings.Index(ct, ";"); semi > 0 {
			mimeType = strings.TrimSpace(ct[:semi])
		} else {
			mimeType = ct
		}
	}
	return data, mimeType, nil
}

func isValidVideoContentType(ct string) bool {
	lower := strings.ToLower(strings.TrimSpace(ct))
	if strings.HasPrefix(lower, "video/") {
		return true
	}
	if strings.Contains(lower, "application/octet-stream") {
		return true
	}
	return false
}

func doJSONRequest(
	ctx context.Context,
	client *http.Client,
	method string,
	endpoint string,
	bearerToken string,
	extraHeaders map[string]string,
	payload any,
) (int, http.Header, []byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return 0, nil, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(bearerToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(bearerToken))
	}
	for k, v := range extraHeaders {
		if strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadGateway,
			Code:           "UPSTREAM_NETWORK_ERROR",
			Message:        err.Error(),
			ShouldFailover: true,
			ShouldCooldown: true,
			Transient:      true,
		}
	}
	defer func() { _ = resp.Body.Close() }()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if readErr != nil {
		return resp.StatusCode, resp.Header, nil, &UpstreamVideoError{
			HTTPStatus:     resp.StatusCode,
			Code:           "UPSTREAM_READ_ERROR",
			Message:        readErr.Error(),
			ShouldFailover: true,
			ShouldCooldown: true,
			Transient:      true,
		}
	}
	return resp.StatusCode, resp.Header, body, nil
}

func classifyUpstreamHTTPError(status int, header http.Header, body []byte) *UpstreamVideoError {
	code, msg := extractUpstreamErrorFields(body)
	if msg == "" {
		msg = http.StatusText(status)
	}
	if code == "" {
		code = fmt.Sprintf("UPSTREAM_HTTP_%d", status)
	}
	retryAfter := parseRetryAfterSeconds(header)

	upErr := &UpstreamVideoError{
		HTTPStatus:        status,
		Code:              code,
		Message:           msg,
		RetryAfterSeconds: retryAfter,
	}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusPaymentRequired || status == http.StatusForbidden:
		upErr.ShouldFailover = true
	case status == http.StatusRequestTimeout:
		upErr.ShouldFailover = true
		upErr.Transient = true
	case status == http.StatusTooManyRequests:
		upErr.ShouldFailover = true
		upErr.ShouldCooldown = true
		upErr.Transient = true
	case status >= 500:
		upErr.ShouldFailover = true
		upErr.ShouldCooldown = true
		upErr.Transient = true
	}
	return upErr
}

func extractUpstreamErrorFields(body []byte) (string, string) {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return "", ""
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		if len(trimmed) > 300 {
			trimmed = trimmed[:300]
		}
		return "", trimmed
	}
	if errObj, ok := m["error"].(map[string]any); ok {
		return firstNonEmpty(videoAsString(errObj["code"]), videoAsString(errObj["type"])),
			firstNonEmpty(videoAsString(errObj["message"]), videoAsString(m["message"]))
	}
	if errStr := videoAsString(m["error"]); errStr != "" {
		return videoAsString(m["code"]), errStr
	}
	return videoAsString(m["code"]), firstNonEmpty(videoAsString(m["message"]), videoAsString(m["error_message"]))
}

func parseRetryAfterSeconds(h http.Header) int {
	if h == nil {
		return 0
	}
	val := strings.TrimSpace(h.Get("Retry-After"))
	if val == "" {
		return 0
	}
	if secs, err := strconv.Atoi(val); err == nil && secs > 0 {
		return secs
	}
	return 0
}

func videoAsString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func videoAsMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func videoAsInt(v any) int {
	if f, ok := toFloat64(v); ok {
		return int(f)
	}
	if s, ok := v.(string); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return n
		}
	}
	return 0
}

func videoAsInt64(v any) int64 {
	if f, ok := toFloat64(v); ok {
		return int64(f)
	}
	if s, ok := v.(string); ok {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func videoAsFloat(v any) float64 {
	if f, ok := toFloat64(v); ok {
		return f
	}
	if s, ok := v.(string); ok {
		if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
			return f
		}
	}
	return 0
}

func extractModelsFromOpenAIModelsBody(body []byte) []string {
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	out := make([]string, 0, len(parsed.Data))
	seen := make(map[string]struct{}, len(parsed.Data))
	for _, item := range parsed.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func assertNoAssetURIs(urls ...string) error {
	for _, u := range urls {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(u)), "asset://") {
			return errors.New("asset:// uri is strictly forbidden; must pass public https url")
		}
	}
	return nil
}
