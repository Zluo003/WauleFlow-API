package midjourney

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyurl"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyutil"
	"github.com/gorilla/websocket"
	_ "golang.org/x/image/webp"
	"golang.org/x/net/proxy"
)

const (
	discordBrowserUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"
	discordBrowserVersion   = "134.0.0.0"
	discordClientBuildNum   = 378420
)

var discordSuperPropertiesHeader = buildSuperPropertiesHeader()

func buildSuperPropertiesHeader() string {
	payload := map[string]any{
		"os":                       "Mac OS X",
		"browser":                  "Chrome",
		"device":                   "",
		"system_locale":            "en-US",
		"browser_user_agent":       discordBrowserUserAgent,
		"browser_version":          discordBrowserVersion,
		"os_version":               "10.15.7",
		"referrer":                 "",
		"referring_domain":         "",
		"referrer_current":         "",
		"referring_domain_current": "",
		"release_channel":          "stable",
		"client_build_number":      discordClientBuildNum,
		"client_event_source":      nil,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// buildHTTPClients 为指定代理配置构建 REST 专用与图片下载专用 http.Client。
func buildHTTPClients(rawProxy string) (apiClient *http.Client, downloadClient *http.Client, parsedProxy *url.URL, err error) {
	proxySecrets := extractProxySecrets(rawProxy)
	_, parsedProxy, err = proxyurl.Parse(rawProxy)
	if err != nil {
		return nil, nil, nil, &ProtocolError{
			Code:       "MJ_INVALID_PROXY",
			Message:    "代理配置无效: " + redactSecret(err.Error(), proxySecrets...),
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidCredentials,
		}
	}

	makeTransport := func() (*http.Transport, error) {
		tr := &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   15 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          32,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
		}
		if parsedProxy != nil {
			if cfgErr := proxyutil.ConfigureTransportProxy(tr, parsedProxy); cfgErr != nil {
				return nil, cfgErr
			}
		}
		return tr, nil
	}

	apiTr, err := makeTransport()
	if err != nil {
		return nil, nil, nil, &ProtocolError{
			Code:       "MJ_INVALID_PROXY",
			Message:    "初始化 REST 代理失败: " + redactSecret(err.Error(), proxySecrets...),
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidCredentials,
		}
	}
	dlTr, err := makeTransport()
	if err != nil {
		apiTr.CloseIdleConnections()
		return nil, nil, nil, &ProtocolError{
			Code:       "MJ_INVALID_PROXY",
			Message:    "初始化下载代理失败: " + redactSecret(err.Error(), proxySecrets...),
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidCredentials,
		}
	}

	apiClient = &http.Client{
		Transport: apiTr,
		Timeout:   defaultHTTPTimeout,
	}
	downloadClient = &http.Client{
		Transport: dlTr,
		Timeout:   defaultDownloadTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			// 跨域 302 强制剥离认证头，避免敏感凭据泄露。
			if len(via) > 0 && !sameOrigin(via[0].URL, req.URL) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
				req.Header.Del("X-Super-Properties")
			}
			return nil
		},
	}
	return apiClient, downloadClient, parsedProxy, nil
}

// buildWSDialer 为指定代理配置构建支持 HTTP/HTTPS/SOCKS5/SOCKS5H 的 WebSocket Dialer。
func buildWSDialer(parsedProxy *url.URL) (*websocket.Dialer, error) {
	dialer := &websocket.Dialer{
		HandshakeTimeout: 20 * time.Second,
		ReadBufferSize:   64 * 1024,
		WriteBufferSize:  16 * 1024,
		NetDialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
	}
	if parsedProxy == nil {
		return dialer, nil
	}

	switch strings.ToLower(parsedProxy.Scheme) {
	case "http", "https":
		dialer.Proxy = http.ProxyURL(parsedProxy)
		return dialer, nil
	case "socks5", "socks5h":
		forward := &net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}
		pDialer, err := proxy.FromURL(parsedProxy, forward)
		if err != nil {
			return nil, fmt.Errorf("create socks5 ws dialer: %w", err)
		}
		if ctxDialer, ok := pDialer.(proxy.ContextDialer); ok {
			dialer.NetDialContext = ctxDialer.DialContext
		} else {
			dialer.NetDialContext = func(_ context.Context, network, addr string) (net.Conn, error) {
				return pDialer.Dial(network, addr)
			}
		}
		dialer.Proxy = nil
		return dialer, nil
	default:
		return nil, fmt.Errorf("unsupported proxy scheme: %s", parsedProxy.Scheme)
	}
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

// accountThrottler 为单账号交互类请求施加最小时间间隔与随机抖动，降低触发风控的概率。
type accountThrottler struct {
	mu      sync.Mutex
	minWait time.Duration
	maxWait time.Duration
	nextAt  time.Time
}

func newAccountThrottler(minWait, maxWait time.Duration) *accountThrottler {
	if minWait < 0 {
		minWait = 0
	}
	if maxWait < minWait {
		maxWait = minWait
	}
	return &accountThrottler{
		minWait: minWait,
		maxWait: maxWait,
	}
}

func (t *accountThrottler) wait(ctx context.Context) error {
	if t == nil || t.maxWait <= 0 {
		return nil
	}

	t.mu.Lock()
	now := time.Now()
	var sleepDur time.Duration
	if now.Before(t.nextAt) {
		sleepDur = t.nextAt.Sub(now)
	}
	gap := randomDuration(t.minWait, t.maxWait)
	base := now
	if t.nextAt.After(base) {
		base = t.nextAt
	}
	t.nextAt = base.Add(gap)
	t.mu.Unlock()

	if sleepDur <= 0 {
		return nil
	}
	timer := time.NewTimer(sleepDur)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func randomDuration(minD, maxD time.Duration) time.Duration {
	if maxD <= minD {
		return minD
	}
	diff := int64(maxD - minD)
	n, err := rand.Int(rand.Reader, big.NewInt(diff+1))
	if err != nil {
		return minD
	}
	return minD + time.Duration(n.Int64())
}

// restClient 封装 Discord REST v9 协议交互与成品图下载。
type restClient struct {
	apiBaseURL     string
	creds          AccountCredentials
	httpClient     *http.Client
	downloadClient *http.Client
	throttler      *accountThrottler
	maxImageBytes  int64
	maxRefBytes    int64
}

func newRESTClient(
	apiBaseURL string,
	creds AccountCredentials,
	httpClient *http.Client,
	downloadClient *http.Client,
	throttler *accountThrottler,
) *restClient {
	base := strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	if base == "" {
		base = DefaultAPIBaseURL
	}
	return &restClient{
		apiBaseURL:     base,
		creds:          creds,
		httpClient:     httpClient,
		downloadClient: downloadClient,
		throttler:      throttler,
		maxImageBytes:  defaultMaxImageBytes,
		maxRefBytes:    defaultMaxRefUploadBytes,
	}
}

func (r *restClient) redact(msg string) string {
	return redactSecret(msg, r.creds.redactionSecrets()...)
}

func (r *restClient) closeIdleConnections() {
	if r == nil {
		return
	}
	if r.httpClient != nil {
		r.httpClient.CloseIdleConnections()
	}
	if r.downloadClient != nil && r.downloadClient != r.httpClient {
		r.downloadClient.CloseIdleConnections()
	}
}

func (r *restClient) applyDiscordHeaders(req *http.Request) {
	req.Header.Set("Authorization", r.creds.Token)
	req.Header.Set("User-Agent", discordBrowserUserAgent)
	if discordSuperPropertiesHeader != "" {
		req.Header.Set("X-Super-Properties", discordSuperPropertiesHeader)
	}
	req.Header.Set("X-Discord-Locale", "en-US")
	req.Header.Set("X-Discord-Timezone", "UTC")
	req.Header.Set("Origin", "https://discord.com")
	req.Header.Set("Referer", fmt.Sprintf("https://discord.com/channels/%s/%s", r.creds.ServerID, r.creds.ChannelID))
	req.Header.Set("Accept", "*/*")
}

func (r *restClient) doDiscordJSON(ctx context.Context, method string, path string, payload any, throttle bool) (int, http.Header, []byte, error) {
	if throttle && r.throttler != nil {
		if err := r.throttler.wait(ctx); err != nil {
			return 0, nil, nil, err
		}
	}

	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}

	endpoint := r.apiBaseURL + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return 0, nil, nil, err
	}
	r.applyDiscordHeaders(req)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	//nolint:gosec // 信任边界：apiBaseURL 为固定常量 DefaultAPIBaseURL（或单元测试注入的本地 mock 地址），path 为受控内部拼接路径。
	resp, err := r.httpClient.Do(req)
	if err != nil {
		return 0, nil, nil, &ProtocolError{
			Code:           "MJ_DISCORD_NETWORK_ERROR",
			Message:        r.redact(err.Error()),
			HTTPStatus:     http.StatusBadGateway,
			ShouldFailover: true,
			ShouldCooldown: false,
			Transient:      true,
		}
	}
	defer func() { _ = resp.Body.Close() }()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if readErr != nil {
		return resp.StatusCode, resp.Header, nil, &ProtocolError{
			Code:           "MJ_DISCORD_READ_ERROR",
			Message:        r.redact(readErr.Error()),
			HTTPStatus:     http.StatusBadGateway,
			ShouldFailover: true,
			Transient:      true,
		}
	}
	return resp.StatusCode, resp.Header, body, nil
}

// getCurrentUser 调用 GET /users/@me 验证 Token 有效性。
func (r *restClient) getCurrentUser(ctx context.Context) (*discordUser, int, error) {
	status, header, body, err := r.doDiscordJSON(ctx, http.MethodGet, "/users/@me", nil, false)
	if err != nil {
		return nil, status, err
	}
	if status != http.StatusOK {
		return nil, status, r.classifyHTTPError(status, header, body)
	}
	var user discordUser
	if err := json.Unmarshal(body, &user); err != nil {
		return nil, status, &ProtocolError{
			Code:       "MJ_DISCORD_BAD_RESPONSE",
			Message:    "解析 Discord 用户信息失败",
			HTTPStatus: http.StatusBadGateway,
		}
	}
	return &user, status, nil
}

// getChannel 调用 GET /channels/{channel_id} 验证频道访问权限及所属服务器。
func (r *restClient) getChannel(ctx context.Context, channelID string) (*discordChannel, int, error) {
	status, header, body, err := r.doDiscordJSON(ctx, http.MethodGet, "/channels/"+url.PathEscape(channelID), nil, false)
	if err != nil {
		return nil, status, err
	}
	if status != http.StatusOK {
		return nil, status, r.classifyHTTPError(status, header, body)
	}
	var ch discordChannel
	if err := json.Unmarshal(body, &ch); err != nil {
		return nil, status, &ProtocolError{
			Code:       "MJ_DISCORD_BAD_RESPONSE",
			Message:    "解析 Discord 频道信息失败",
			HTTPStatus: http.StatusBadGateway,
		}
	}
	return &ch, status, nil
}

// fetchImagineCommand 查询指定 Guild 下的 Midjourney Bot (936929561302675456) /imagine 命令元数据。
// 严格按 application_id == MidjourneyBotID 过滤，避免误匹配服务器内其他 Bot 的同名命令。
func (r *restClient) fetchImagineCommand(ctx context.Context, serverID string) (*discordApplicationCommand, int, error) {
	path := fmt.Sprintf("/guilds/%s/application-command-index", url.PathEscape(serverID))
	status, header, body, err := r.doDiscordJSON(ctx, http.MethodGet, path, nil, false)
	if err != nil {
		return nil, status, err
	}
	if status != http.StatusOK {
		return nil, status, r.classifyHTTPError(status, header, body)
	}

	var idxResp discordCommandIndexResponse
	if err := json.Unmarshal(body, &idxResp); err != nil {
		return nil, status, &ProtocolError{
			Code:       "MJ_DISCORD_BAD_RESPONSE",
			Message:    "解析 application-command-index 响应失败",
			HTTPStatus: http.StatusBadGateway,
		}
	}

	for _, rawCmd := range idxResp.ApplicationCommands {
		var cmd discordApplicationCommand
		if err := json.Unmarshal(rawCmd, &cmd); err != nil {
			continue
		}
		if cmd.ApplicationID != MidjourneyBotID {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(cmd.Name), "imagine") {
			continue
		}
		if cmd.Type != 0 && cmd.Type != 1 {
			continue
		}
		cmd.Raw = append(json.RawMessage(nil), rawCmd...)
		return &cmd, status, nil
	}

	return nil, status, &ProtocolError{
		Code:           "MJ_COMMAND_NOT_FOUND",
		Message:        "目标 Discord 服务器中未找到 Midjourney Bot 的 /imagine 命令，请确认已将官方 Midjourney Bot 加入该服务器",
		HTTPStatus:     http.StatusFailedDependency,
		ShouldFailover: true,
		ShouldCooldown: true,
		Sentinel:       ErrCommandNotFound,
	}
}

// triggerImagine 发送 /imagine 斜杠命令交互，严格绑定当前 Gateway READY 的真实 session_id。
func (r *restClient) triggerImagine(
	ctx context.Context,
	sessionID string,
	nonce string,
	prompt string,
	cmd *discordApplicationCommand,
) error {
	if cmd == nil || cmd.ID == "" || cmd.Version == "" {
		return &ProtocolError{
			Code:       "MJ_COMMAND_NOT_FOUND",
			Message:    "Midjourney imagine 命令元数据为空",
			HTTPStatus: http.StatusFailedDependency,
			Sentinel:   ErrCommandNotFound,
		}
	}

	var appCmdField any = cmd
	if len(cmd.Raw) > 0 {
		appCmdField = cmd.Raw
	}

	payload := map[string]any{
		"type":           interactionTypeAppCommand,
		"application_id": MidjourneyBotID,
		"guild_id":       r.creds.ServerID,
		"channel_id":     r.creds.ChannelID,
		"session_id":     sessionID,
		"nonce":          nonce,
		"data": map[string]any{
			"version": cmd.Version,
			"id":      cmd.ID,
			"name":    "imagine",
			"type":    1,
			"options": []map[string]any{
				{
					"type":  3,
					"name":  "prompt",
					"value": prompt,
				},
			},
			"application_command": appCmdField,
			"attachments":         []any{},
		},
	}

	status, header, body, err := r.doDiscordJSON(ctx, http.MethodPost, "/interactions", payload, true)
	if err != nil {
		return err
	}
	if status == http.StatusNoContent || status == http.StatusOK || status == http.StatusAccepted {
		return nil
	}
	return r.classifyHTTPError(status, header, body)
}

// triggerComponent 发送组件按钮点击交互（例如点击四宫格 U1-U4 或单图 4K Upscale）。
func (r *restClient) triggerComponent(
	ctx context.Context,
	sessionID string,
	nonce string,
	messageID string,
	messageFlags int,
	customID string,
) error {
	payload := map[string]any{
		"type":           interactionTypeComponent,
		"nonce":          nonce,
		"guild_id":       r.creds.ServerID,
		"channel_id":     r.creds.ChannelID,
		"message_flags":  messageFlags,
		"message_id":     messageID,
		"application_id": MidjourneyBotID,
		"session_id":     sessionID,
		"data": map[string]any{
			"component_type": componentTypeButton,
			"custom_id":      customID,
		},
	}

	status, header, body, err := r.doDiscordJSON(ctx, http.MethodPost, "/interactions", payload, true)
	if err != nil {
		return err
	}
	if status == http.StatusNoContent || status == http.StatusOK || status == http.StatusAccepted {
		return nil
	}
	return r.classifyHTTPError(status, header, body)
}

// downloadImage 通过当前账号代理下载图片并解析真实 MIME 类型及像素宽高。
// 下载外部 CDN 绝不携带 Discord Authorization 或 X-Super-Properties。
func (r *restClient) downloadImage(ctx context.Context, imageURL string) ([]byte, string, int, int, error) {
	if err := validateReferenceURL(imageURL); err != nil {
		return nil, "", 0, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(imageURL), nil)
	if err != nil {
		return nil, "", 0, 0, err
	}
	req.Header.Set("User-Agent", discordBrowserUserAgent)
	req.Header.Set("Accept", "image/*,*/*;q=0.8")

	//nolint:gosec // 信任边界：imageURL 已经由 validateReferenceURL 校验协议为 http/https，用于拉取 Discord CDN 成品图或网关签发参考图。
	resp, err := r.downloadClient.Do(req)
	if err != nil {
		return nil, "", 0, 0, &ProtocolError{
			Code:           "MJ_IMAGE_DOWNLOAD_NETWORK_ERROR",
			Message:        r.redact(err.Error()),
			HTTPStatus:     http.StatusBadGateway,
			ShouldFailover: false,
			Transient:      true,
		}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, defaultMaxErrorBodyBytes))
		return nil, "", 0, 0, &ProtocolError{
			Code:       fmt.Sprintf("MJ_IMAGE_DOWNLOAD_HTTP_%d", resp.StatusCode),
			Message:    fmt.Sprintf("下载图片返回 HTTP %d: %s", resp.StatusCode, truncateString(r.redact(string(body)), 200)),
			HTTPStatus: resp.StatusCode,
			Transient:  resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests,
		}
	}

	limit := r.maxImageBytes
	if limit <= 0 {
		limit = defaultMaxImageBytes
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", 0, 0, &ProtocolError{
			Code:       "MJ_IMAGE_DOWNLOAD_READ_ERROR",
			Message:    r.redact(err.Error()),
			HTTPStatus: http.StatusBadGateway,
			Transient:  true,
		}
	}
	if len(data) == 0 {
		return nil, "", 0, 0, &ProtocolError{
			Code:       "MJ_IMAGE_EMPTY",
			Message:    "下载的图片内容为空",
			HTTPStatus: http.StatusBadGateway,
		}
	}
	if int64(len(data)) > limit {
		return nil, "", 0, 0, &ProtocolError{
			Code:       "MJ_IMAGE_TOO_LARGE",
			Message:    fmt.Sprintf("图片体积超过上限 (%d bytes)", limit),
			HTTPStatus: http.StatusRequestEntityTooLarge,
		}
	}

	mimeType := normalizeImageMIME(resp.Header.Get("Content-Type"), data)
	if mimeType == "" {
		return nil, "", 0, 0, &ProtocolError{
			Code:       "MJ_IMAGE_INVALID_CONTENT",
			Message:    "下载响应不是有效的图片二进制内容",
			HTTPStatus: http.StatusBadGateway,
		}
	}
	w, h := decodeImageDimensions(data)
	return data, mimeType, w, h, nil
}

func normalizeImageMIME(headerCT string, data []byte) string {
	ct := strings.ToLower(strings.TrimSpace(headerCT))
	if semi := strings.Index(ct, ";"); semi > 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	if strings.HasPrefix(ct, "image/") {
		return ct
	}
	detected := strings.ToLower(http.DetectContentType(data))
	if semi := strings.Index(detected, ";"); semi > 0 {
		detected = strings.TrimSpace(detected[:semi])
	}
	if strings.HasPrefix(detected, "image/") {
		return detected
	}
	return ""
}

func decodeImageDimensions(data []byte) (int, int) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// classifyHTTPError 将 Discord REST 错误分类为结构化 ProtocolError，绝不绕过人机验证，绝不泄露 Token 或代理账密。
func (r *restClient) classifyHTTPError(status int, header http.Header, body []byte) *ProtocolError {
	safeBody := r.redact(string(body))
	lowerBody := strings.ToLower(safeBody)

	var parsed struct {
		Code           int     `json:"code"`
		Message        string  `json:"message"`
		RetryAfter     float64 `json:"retry_after"`
		CaptchaKey     any     `json:"captcha_key"`
		CaptchaSiteKey string  `json:"captcha_sitekey"`
	}
	_ = json.Unmarshal(body, &parsed)

	msg := strings.TrimSpace(r.redact(parsed.Message))
	if msg == "" {
		msg = truncateString(strings.TrimSpace(safeBody), 240)
	}
	if msg == "" {
		msg = http.StatusText(status)
	}

	// 风控 / 人机验证码拦截：严禁尝试绕过，立即回报冷却账号。
	if parsed.CaptchaKey != nil ||
		parsed.CaptchaSiteKey != "" ||
		containsVerifySignal(lowerBody) {
		return &ProtocolError{
			Code:           "MJ_ACCOUNT_VERIFY_REQUIRED",
			Message:        "Discord 触发人机验证或风控动作，请人工介入处理账号: " + msg,
			HTTPStatus:     status,
			ShouldFailover: true,
			ShouldCooldown: true,
			Transient:      false,
			Sentinel:       ErrAccountVerifyRequired,
		}
	}

	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return &ProtocolError{
			Code:           "MJ_ACCOUNT_AUTH_FAILED",
			Message:        fmt.Sprintf("Discord 鉴权或权限失败 (HTTP %d): %s", status, msg),
			HTTPStatus:     status,
			ShouldFailover: true,
			ShouldCooldown: true,
			Transient:      false,
			Sentinel:       ErrAccountAuthFailed,
		}
	}

	if status == http.StatusTooManyRequests {
		retryAfter := parseRetryAfter(header, parsed.RetryAfter)
		return &ProtocolError{
			Code:              "MJ_RATE_LIMITED",
			Message:           "Discord 接口触发限流 (HTTP 429): " + msg,
			HTTPStatus:        status,
			RetryAfterSeconds: retryAfter,
			ShouldFailover:    true,
			ShouldCooldown:    true,
			Transient:         true,
			Sentinel:          ErrRateLimited,
		}
	}

	if status >= 500 {
		return &ProtocolError{
			Code:           fmt.Sprintf("MJ_DISCORD_HTTP_%d", status),
			Message:        msg,
			HTTPStatus:     status,
			ShouldFailover: true,
			ShouldCooldown: false,
			Transient:      true,
		}
	}

	return &ProtocolError{
		Code:           fmt.Sprintf("MJ_DISCORD_HTTP_%d", status),
		Message:        msg,
		HTTPStatus:     status,
		ShouldFailover: false,
		ShouldCooldown: false,
		Transient:      false,
	}
}

// classifyBotMessageError 检查 Midjourney Bot 发回的消息/Embed 是否包含风控、审核拒绝、队列满或参考图失败错误。
func classifyBotMessageError(msg *discordMessage, secrets ...string) *ProtocolError {
	if msg == nil {
		return nil
	}

	var parts []string
	if strings.TrimSpace(msg.Content) != "" {
		parts = append(parts, strings.TrimSpace(msg.Content))
	}
	for _, emb := range msg.Embeds {
		if strings.TrimSpace(emb.Title) != "" {
			parts = append(parts, strings.TrimSpace(emb.Title))
		}
		if strings.TrimSpace(emb.Description) != "" {
			parts = append(parts, strings.TrimSpace(emb.Description))
		}
		if emb.Footer != nil && strings.TrimSpace(emb.Footer.Text) != "" {
			parts = append(parts, strings.TrimSpace(emb.Footer.Text))
		}
	}
	combined := redactSecret(strings.Join(parts, " | "), secrets...)
	if combined == "" {
		return nil
	}
	lower := strings.ToLower(combined)

	// 1. 风控/人机验证（最高优先级，无论是否带附件都立即中止并要求冷却）。
	if containsVerifySignal(lower) {
		return &ProtocolError{
			Code:           "MJ_ACCOUNT_VERIFY_REQUIRED",
			Message:        "Midjourney/Discord 触发人机验证或账号风控: " + truncateString(combined, 260),
			HTTPStatus:     http.StatusForbidden,
			ShouldFailover: true,
			ShouldCooldown: true,
			Transient:      false,
			Sentinel:       ErrAccountVerifyRequired,
		}
	}

	// 若消息携带成图附件且非 ephemeral，正常情况下为生图结果而非错误。
	isEphemeral := (msg.Flags & discordMessageFlagEphemer) != 0
	if len(msg.Attachments) > 0 && !isEphemeral {
		return nil
	}

	// 2. 订阅/额度不足。
	subscriptionSignals := []string{
		"subscription required",
		"out of fast hours",
		"no fast hours",
		"plan does not allow",
		"renew your subscription",
		"you have reached the limit of your trial",
		"fast time exhausted",
	}
	for _, sig := range subscriptionSignals {
		if strings.Contains(lower, sig) {
			return &ProtocolError{
				Code:           "MJ_SUBSCRIPTION_REQUIRED",
				Message:        "Midjourney 账号订阅或可用时长不足: " + truncateString(combined, 260),
				HTTPStatus:     http.StatusPaymentRequired,
				ShouldFailover: true,
				ShouldCooldown: true,
				Transient:      false,
				Sentinel:       ErrSubscriptionRequired,
			}
		}
	}

	// 3. 队列满 / 并发超限（注意绝不能误伤正常的 "(Waiting to start)"）。
	queueSignals := []string{
		"queue full",
		"job queue full",
		"maximum allowed number of concurrent jobs",
		"too many concurrent jobs",
		"your job queue is full",
	}
	for _, sig := range queueSignals {
		if strings.Contains(lower, sig) {
			return &ProtocolError{
				Code:           "MJ_QUEUE_FULL",
				Message:        "Midjourney 账号当前并发队列已满: " + truncateString(combined, 260),
				HTTPStatus:     http.StatusTooManyRequests,
				ShouldFailover: true,
				ShouldCooldown: false,
				Transient:      true,
				Sentinel:       ErrQueueFull,
			}
		}
	}

	// 4. 参考图拉取失败（触发外层自动回退上传至 Discord /attachments）。
	refSignals := []string{
		"invalid link",
		"could not validate this link",
		"unable to load image",
		"failed to download image",
		"failed to fetch image",
		"image link is invalid",
		"could not download",
	}
	for _, sig := range refSignals {
		if strings.Contains(lower, sig) {
			return &ProtocolError{
				Code:           "MJ_REFERENCE_IMAGE_FAILED",
				Message:        "Midjourney 无法读取参考图链接: " + truncateString(combined, 260),
				HTTPStatus:     http.StatusBadRequest,
				ShouldFailover: false,
				ShouldCooldown: false,
				Transient:      false,
				Sentinel:       ErrReferenceImageFailed,
			}
		}
	}

	// 5. 提示词审核或参数错误（用户侧输入问题，不惩罚账号）。
	moderationSignals := []string{
		"banned prompt",
		"banned prompt detected",
		"against our community standards",
		"blocked by our ai moderator",
		"inappropriate content",
		"invalid parameter",
		"unrecognized argument",
		"failed to process your command",
		"internal error",
		"job action restricted",
		"request cancelled due to image filters",
	}
	for _, sig := range moderationSignals {
		if strings.Contains(lower, sig) {
			return &ProtocolError{
				Code:           "MJ_PROMPT_MODERATED",
				Message:        "Midjourney 拒绝了本次生成请求: " + truncateString(combined, 260),
				HTTPStatus:     http.StatusBadRequest,
				ShouldFailover: false,
				ShouldCooldown: false,
				Transient:      false,
				Sentinel:       ErrPromptModerated,
			}
		}
	}

	// 6. 兜底检测红色错误 Embed（且无附件）或明确标注 Error 的 ephemeral 消息。
	for _, emb := range msg.Embeds {
		lowerTitle := strings.ToLower(emb.Title)
		if strings.Contains(lowerTitle, "error") ||
			strings.Contains(lowerTitle, "failed") ||
			strings.Contains(lowerTitle, "invalid") ||
			strings.Contains(lowerTitle, "banned") ||
			strings.Contains(lowerTitle, "blocked") {
			return &ProtocolError{
				Code:           "MJ_BOT_ERROR",
				Message:        truncateString(combined, 260),
				HTTPStatus:     http.StatusBadRequest,
				ShouldFailover: false,
				ShouldCooldown: false,
				Transient:      false,
				Sentinel:       ErrPromptModerated,
			}
		}
	}

	return nil
}

func containsVerifySignal(lower string) bool {
	signals := []string{
		"verify you're human",
		"verify you are human",
		"action needed",
		"human verification",
		"complete the captcha",
		"captcha_key",
		"account has been disabled",
		"account suspended",
		"banned from midjourney",
		"you need to verify your account",
		"phone verification required",
		"please verify your email",
		"click here to verify",
	}
	for _, sig := range signals {
		if strings.Contains(lower, sig) {
			return true
		}
	}
	return false
}

func parseRetryAfter(header http.Header, bodyRetryAfter float64) int {
	if bodyRetryAfter > 0 {
		secs := int(bodyRetryAfter + 0.999)
		if secs < 1 {
			secs = 1
		}
		return secs
	}
	if header == nil {
		return 0
	}
	raw := strings.TrimSpace(header.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if v, err := strconv.ParseFloat(raw, 64); err == nil && v > 0 {
		secs := int(v + 0.999)
		if secs < 1 {
			secs = 1
		}
		return secs
	}
	return 0
}

func truncateString(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}
