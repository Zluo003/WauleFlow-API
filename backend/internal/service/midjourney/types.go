package midjourney

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyurl"
)

const (
	// MidjourneyBotID 是官方 Midjourney Bot 的 Discord Application ID。
	MidjourneyBotID = "936929561302675456"

	// DefaultAPIBaseURL 是 Discord REST v9 默认地址。
	DefaultAPIBaseURL = "https://discord.com/api/v9"
	// DefaultGatewayURL 是 Discord Gateway v9 默认 WebSocket 地址。
	DefaultGatewayURL = "wss://gateway.discord.gg/?v=9&encoding=json"

	// 任务状态常量（对齐网关侧 media_tasks 约定）。
	TaskStatusQueued    = "queued"
	TaskStatusRunning   = "running"
	TaskStatusSucceeded = "succeeded"
	TaskStatusFailed    = "failed"
	TaskStatusCancelled = "cancelled"

	// 任务动作类型常量。
	ActionImagine   = "imagine"
	ActionUpscale4K = "upscale4k"

	// 任务执行阶段常量。
	StageQueued          = "queued"
	StageSubmitting      = "submitting"
	StageGenerating      = "generating"
	StageSelectingSingle = "selecting_single"
	StageUpscaling4K     = "upscaling_4k"
	StageSucceeded       = "succeeded"
	StageFailed          = "failed"
	StageCancelled       = "cancelled"

	// 默认超时与缓存常量。
	defaultTaskTimeout        = 10 * time.Minute
	defaultReadyTimeout       = 25 * time.Second
	defaultHTTPTimeout        = 45 * time.Second
	defaultDownloadTimeout    = 3 * time.Minute
	defaultCommandCacheTTL    = 12 * time.Hour
	defaultTaskRetentionTTL   = 1 * time.Hour
	defaultThrottleMin        = 1200 * time.Millisecond
	defaultThrottleMax        = 2500 * time.Millisecond
	defaultMaxImageBytes      = 64 * 1024 * 1024 // 64MB 成品图下载上限
	defaultMaxRefUploadBytes  = 20 * 1024 * 1024 // 20MB 参考图上传上限
	defaultMaxErrorBodyBytes  = 16 * 1024        // 错误体截断上限
	discordEpochMillis        = int64(1420070400000)
	discordMessageFlagEphemer = 1 << 6

	// Discord Gateway Opcodes。
	gatewayOpDispatch            = 0
	gatewayOpHeartbeat           = 1
	gatewayOpIdentify            = 2
	gatewayOpResume              = 6
	gatewayOpReconnect           = 7
	gatewayOpInvalidSession      = 9
	gatewayOpHello               = 10
	gatewayOpHeartbeatAck        = 11
	gatewayCloseAuthFailed       = 4004
	gatewayCloseInvalidShard     = 4010
	gatewayCloseShardingRequired = 4011
	gatewayCloseInvalidAPIVer    = 4012
	gatewayCloseInvalidIntents   = 4013
	gatewayCloseDisallowedIntent = 4014

	// Discord Interaction 与组件类型。
	interactionTypeAppCommand = 2
	interactionTypeComponent  = 3
	componentTypeActionRow    = 1
	componentTypeButton       = 2
	buttonStyleLink           = 5
)

// 导出哨兵错误，供网关侧使用 errors.Is / errors.As[*ProtocolError] 做精确分支处理。
var (
	ErrInvalidCredentials    = errors.New("midjourney: invalid credentials")
	ErrInvalidPrompt         = errors.New("midjourney: invalid prompt")
	ErrInvalidUpscaleRequest = errors.New("midjourney: invalid upscale request")
	ErrAccountAuthFailed     = errors.New("midjourney: discord account auth failed")
	ErrAccountVerifyRequired = errors.New("midjourney: discord human verification or action required")
	ErrRateLimited           = errors.New("midjourney: discord rate limited")
	ErrPromptModerated       = errors.New("midjourney: prompt rejected by midjourney")
	ErrQueueFull             = errors.New("midjourney: midjourney job queue full")
	ErrSubscriptionRequired  = errors.New("midjourney: midjourney subscription or quota unavailable")
	ErrReferenceImageFailed  = errors.New("midjourney: failed to load reference image")
	ErrCommandNotFound       = errors.New("midjourney: imagine command not found in server")
	ErrUpscaleButtonNotFound = errors.New("midjourney: 4k upscale button not found")
	ErrTaskTimeout           = errors.New("midjourney: task timed out")
	ErrTaskCancelled         = errors.New("midjourney: task cancelled")
	ErrClientClosed          = errors.New("midjourney: client closed")
)

// ProtocolError 封装 Midjourney/Discord 协议层的结构化错误，供网关决定故障转移、账号冷却与重试策略。
type ProtocolError struct {
	Code              string
	Message           string
	HTTPStatus        int
	RetryAfterSeconds int
	ShouldFailover    bool
	ShouldCooldown    bool
	Transient         bool
	Sentinel          error
}

func (e *ProtocolError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	if e.Sentinel != nil {
		return e.Sentinel.Error()
	}
	return e.Code
}

func (e *ProtocolError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Sentinel
}

// AccountCredentials 封装单个 Discord 账号的访问凭据与代理设置。
// 安全铁律：Token 字段严禁出现在任何日志、JSON 序列化输出或错误信息中。
type AccountCredentials struct {
	AccountID          int64
	Token              string `json:"-"`
	ServerID           string
	ChannelID          string
	ProxyURL           string
	UploadRefToDiscord bool
}

// String 返回脱敏后的账号描述，防止 fmt.Printf("%v", creds) 意外泄露 Token。
func (c AccountCredentials) String() string {
	return fmt.Sprintf(
		"AccountCredentials{AccountID:%d, ServerID:%s, ChannelID:%s, HasToken:%t, HasProxy:%t, UploadRefToDiscord:%t}",
		c.AccountID,
		strings.TrimSpace(c.ServerID),
		strings.TrimSpace(c.ChannelID),
		strings.TrimSpace(c.Token) != "",
		strings.TrimSpace(c.ProxyURL) != "",
		c.UploadRefToDiscord,
	)
}

// GoString 返回脱敏后的 Go 语法表示，防止 fmt.Printf("%#v", creds) 意外泄露 Token。
func (c AccountCredentials) GoString() string {
	return c.String()
}

// normalized 返回去除首尾空白并经代理规范化后的凭据副本。
func (c AccountCredentials) normalized() (AccountCredentials, error) {
	out := AccountCredentials{
		AccountID:          c.AccountID,
		Token:              strings.TrimSpace(c.Token),
		ServerID:           strings.TrimSpace(c.ServerID),
		ChannelID:          strings.TrimSpace(c.ChannelID),
		UploadRefToDiscord: c.UploadRefToDiscord,
	}
	if out.Token == "" {
		return AccountCredentials{}, &ProtocolError{
			Code:       "MJ_INVALID_CREDENTIALS",
			Message:    "Discord Token 不能为空",
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidCredentials,
		}
	}
	if !isDigitsOnly(out.ServerID) {
		return AccountCredentials{}, &ProtocolError{
			Code:       "MJ_INVALID_CREDENTIALS",
			Message:    "Discord ServerID 必须为非空纯数字字符串",
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidCredentials,
		}
	}
	if !isDigitsOnly(out.ChannelID) {
		return AccountCredentials{}, &ProtocolError{
			Code:       "MJ_INVALID_CREDENTIALS",
			Message:    "Discord ChannelID 必须为非空纯数字字符串",
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidCredentials,
		}
	}
	normalizedProxy, _, err := proxyurl.Parse(c.ProxyURL)
	if err != nil {
		return AccountCredentials{}, &ProtocolError{
			Code:       "MJ_INVALID_PROXY",
			Message:    "代理配置无效: " + redactSecret(err.Error(), c.redactionSecrets()...),
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidCredentials,
		}
	}
	out.ProxyURL = normalizedProxy
	return out, nil
}

// fingerprint 计算账号配置指纹（Token 仅参与 SHA-256 哈希，不保留明文），用于判断客户端是否可复用。
func (c AccountCredentials) fingerprint() string {
	h := sha256.New()
	_, _ = h.Write([]byte(c.Token))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(c.ServerID))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(c.ChannelID))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(c.ProxyURL))
	_, _ = h.Write([]byte{0})
	if c.UploadRefToDiscord {
		_, _ = h.Write([]byte("1"))
	} else {
		_, _ = h.Write([]byte("0"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ImagineRequest 描述首轮 V9 四宫格生图请求（默认 1K SD，不传 --hd）。
type ImagineRequest struct {
	Prompt             string
	AspectRatio        string
	ReferenceImageURLs []string
	Timeout            time.Duration
}

// Upscale4KRequest 描述二阶段选图一键 4K 放大请求（内部串联点击 U{Index} → 识别并点击 V9 4K 放大按钮）。
type Upscale4KRequest struct {
	SourceMessageID string
	SourceFlags     int
	UButtonCustomID string
	Index           int
	Timeout         time.Duration
}

// BridgeTaskSnapshot 是暴露给网关层轮询的线程安全任务状态快照。
type BridgeTaskSnapshot struct {
	TaskID            string
	AccountID         int64
	Action            string
	Status            string
	Progress          int
	Stage             string
	ImageURL          string
	Width             int
	Height            int
	MessageID         string
	Flags             int
	UButtons          map[int]string
	ErrorCode         string
	ErrorMessage      string
	HTTPStatus        int
	RetryAfterSeconds int
	ShouldFailover    bool
	ShouldCooldown    bool
	Transient         bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
	CompletedAt       *time.Time
}

// clone 返回快照深拷贝，避免外部调用方修改内部状态。
func (s *BridgeTaskSnapshot) clone() *BridgeTaskSnapshot {
	if s == nil {
		return nil
	}
	cp := *s
	if len(s.UButtons) > 0 {
		cp.UButtons = make(map[int]string, len(s.UButtons))
		for k, v := range s.UButtons {
			cp.UButtons[k] = v
		}
	}
	if s.CompletedAt != nil {
		t := *s.CompletedAt
		cp.CompletedAt = &t
	}
	return &cp
}

// ConnectionTestResult 描述账号连通性探测结果。
type ConnectionTestResult struct {
	OK             bool
	LatencyMS      int64
	HTTPStatus     int
	Message        string
	BotUserID      string
	CommandID      string
	CommandVersion string
	DetectedModels []string
}

// --- 以下为 Discord Gateway / REST v9 内部协议结构 ---

// flexibleString 兼容 Discord JSON 中既可能是 string 又可能是 number 的字段（例如 message.nonce）。
type flexibleString string

func (f *flexibleString) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*f = flexibleString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err == nil {
		*f = flexibleString(n.String())
		return nil
	}
	*f = flexibleString(strings.Trim(trimmed, `"`))
	return nil
}

type discordGatewayPayload struct {
	Op   int             `json:"op"`
	Data json.RawMessage `json:"d,omitempty"`
	Seq  *int64          `json:"s,omitempty"`
	Type string          `json:"t,omitempty"`
}

type discordHelloData struct {
	HeartbeatInterval int `json:"heartbeat_interval"`
}

type discordUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Bot      bool   `json:"bot"`
}

type discordReadyData struct {
	SessionID        string      `json:"session_id"`
	ResumeGatewayURL string      `json:"resume_gateway_url"`
	User             discordUser `json:"user"`
}

type discordChannel struct {
	ID      string `json:"id"`
	GuildID string `json:"guild_id"`
	Name    string `json:"name"`
	Type    int    `json:"type"`
}

type discordAttachment struct {
	ID          string `json:"id"`
	Filename    string `json:"filename"`
	URL         string `json:"url"`
	ProxyURL    string `json:"proxy_url"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
}

type discordEmbedFooter struct {
	Text string `json:"text"`
}

type discordEmbedImage struct {
	URL      string `json:"url"`
	ProxyURL string `json:"proxy_url"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

type discordEmbed struct {
	Title       string              `json:"title"`
	Description string              `json:"description"`
	Color       int                 `json:"color"`
	Footer      *discordEmbedFooter `json:"footer,omitempty"`
	Image       *discordEmbedImage  `json:"image,omitempty"`
}

type discordEmoji struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

type discordComponent struct {
	Type     int           `json:"type"`
	Style    int           `json:"style,omitempty"`
	Label    string        `json:"label,omitempty"`
	CustomID string        `json:"custom_id,omitempty"`
	Disabled bool          `json:"disabled,omitempty"`
	URL      string        `json:"url,omitempty"`
	Emoji    *discordEmoji `json:"emoji,omitempty"`
}

type discordActionRow struct {
	Type       int                `json:"type"`
	Components []discordComponent `json:"components,omitempty"`
}

type discordMessageInteraction struct {
	ID   string      `json:"id"`
	Type int         `json:"type"`
	Name string      `json:"name"`
	User discordUser `json:"user"`
}

type discordInteractionMetadata struct {
	ID                          string      `json:"id"`
	Type                        int         `json:"type"`
	User                        discordUser `json:"user"`
	InteractedMessageID         string      `json:"interacted_message_id,omitempty"`
	OriginalResponseMessageID   string      `json:"original_response_message_id,omitempty"`
	TriggeringInteractionMetaID string      `json:"triggering_interaction_metadata_id,omitempty"`
}

type discordMessageReference struct {
	MessageID string `json:"message_id,omitempty"`
	ChannelID string `json:"channel_id,omitempty"`
	GuildID   string `json:"guild_id,omitempty"`
}

type discordMessage struct {
	ID                  string                      `json:"id"`
	ChannelID           string                      `json:"channel_id"`
	GuildID             string                      `json:"guild_id"`
	Author              discordUser                 `json:"author"`
	Content             string                      `json:"content"`
	Timestamp           string                      `json:"timestamp"`
	Flags               int                         `json:"flags"`
	Nonce               flexibleString              `json:"nonce"`
	Attachments         []discordAttachment         `json:"attachments,omitempty"`
	Embeds              []discordEmbed              `json:"embeds,omitempty"`
	Components          []discordActionRow          `json:"components,omitempty"`
	Interaction         *discordMessageInteraction  `json:"interaction,omitempty"`
	InteractionMetadata *discordInteractionMetadata `json:"interaction_metadata,omitempty"`
	MessageReference    *discordMessageReference    `json:"message_reference,omitempty"`
}

type discordMessageDelete struct {
	ID        string `json:"id"`
	ChannelID string `json:"channel_id"`
	GuildID   string `json:"guild_id"`
}

type discordInteractionEvent struct {
	ID    string         `json:"id"`
	Nonce flexibleString `json:"nonce"`
}

type discordApplicationCommand struct {
	ID            string          `json:"id"`
	ApplicationID string          `json:"application_id"`
	Version       string          `json:"version"`
	Type          int             `json:"type"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	Raw           json.RawMessage `json:"-"`
}

type discordCommandIndexResponse struct {
	ApplicationCommands []json.RawMessage `json:"application_commands"`
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// redactionSecrets 提取账号凭据中全部敏感字段（Token、代理完整串与代理账密），供脱敏函数统一剥离。
func (c AccountCredentials) redactionSecrets() []string {
	var secrets []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		for _, exist := range secrets {
			if exist == v {
				return
			}
		}
		secrets = append(secrets, v)
	}

	add(c.Token)
	for _, s := range extractProxySecrets(c.ProxyURL) {
		add(s)
	}
	return secrets
}

// extractProxySecrets 从原始代理 URL 中提取可能泄露账密的敏感片段（支持标准及非标准 URL 文本）。
func extractProxySecrets(rawProxy string) []string {
	trimmed := strings.TrimSpace(rawProxy)
	if trimmed == "" {
		return nil
	}
	var out []string
	add := func(v string) {
		if v == "" {
			return
		}
		for _, exist := range out {
			if exist == v {
				return
			}
		}
		out = append(out, v)
	}

	if parsed, err := url.Parse(trimmed); err == nil && parsed != nil && parsed.User != nil {
		add(trimmed)
		add(parsed.String())
		if strings.EqualFold(parsed.Scheme, "socks5") {
			cp := *parsed
			cp.Scheme = "socks5h"
			add(cp.String())
		}
		userInfo := parsed.User.String()
		add(userInfo)
		if pass, hasPass := parsed.User.Password(); hasPass && pass != "" {
			add(pass)
			add(url.QueryEscape(pass))
			add(url.PathEscape(pass))
		}
		return out
	}

	// 兜底：若代理 URL 本身格式非法但包含 user:pass@ 片段，同样剥离该段防止 url.Parse 报错泄露。
	if schemeIdx := strings.Index(trimmed, "://"); schemeIdx >= 0 {
		rest := trimmed[schemeIdx+3:]
		if atIdx := strings.Index(rest, "@"); atIdx > 0 {
			add(trimmed)
			credPart := rest[:atIdx]
			add(credPart)
			if colonIdx := strings.Index(credPart, ":"); colonIdx >= 0 && colonIdx+1 < len(credPart) {
				add(credPart[colonIdx+1:])
			}
		}
	}
	return out
}

// redactSecret 从任意文本中剥离敏感凭据（例如 Token 与代理账密），防止底层错误消息泄露密钥。
func redactSecret(msg string, secrets ...string) string {
	out := msg
	for _, s := range secrets {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		out = strings.ReplaceAll(out, s, "[REDACTED]")
	}
	return out
}

func asProtocolError(err error) *ProtocolError {
	if err == nil {
		return nil
	}
	var pe *ProtocolError
	if errors.As(err, &pe) {
		return pe
	}
	return nil
}
