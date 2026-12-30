package service

import (
	"context"
	"net/url"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	VideoAdapterSeedanceOfficial    = "seedance_official"
	VideoAdapterMaiTokenSDJ         = "maitoken_sdj"
	VideoAdapterMaiTokenKling       = "maitoken_kling"
	VideoAdapterMaiToken            = "maitoken"
	VideoAdapterOairegbox           = "oairegbox"
	VideoAdapterXingAPI             = "xingapi"
	VideoAdapterNSKeven             = "nskeven"
	VideoAdapterVipPrompt           = "vipprompt"
	ImageAdapterOpenAIImages        = "openai_images"
	ImageAdapterMidjourney          = "midjourney_discord"
	ImageAdapterMaiTokenSeedreamEco = "maitoken_seedream_eco"
	AudioAdapterAPIMart             = "apimart"

	MediaAccountStatusActive   = "active"
	MediaAccountStatusDisabled = "disabled"
	MediaAccountStatusError    = "error"

	MediaOutputStorageRuleFollowGlobal = "follow_global"
	MediaOutputStorageRuleForwardURL   = "forward_url"

	mediaAccountExtraKeyOutputStorageRule = "output_storage_rule"
	mediaAccountExtraKeyServerID          = "server_id"
	mediaAccountExtraKeyChannelID         = "channel_id"
	mediaAccountExtraKeyProxyURL          = "proxy_url"
)

// NormalizeMediaOutputStorageRule 校验并规范化视频/图片/音频账号产物存储规则（空值默认 follow_global）。
func NormalizeMediaOutputStorageRule(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", MediaOutputStorageRuleFollowGlobal:
		return MediaOutputStorageRuleFollowGlobal, nil
	case MediaOutputStorageRuleForwardURL:
		return MediaOutputStorageRuleForwardURL, nil
	default:
		return "", infraerrors.BadRequest("INVALID_OUTPUT_STORAGE_RULE", "output_storage_rule must be follow_global or forward_url")
	}
}

var (
	ErrMediaAccountNotFound = infraerrors.NotFound("MEDIA_ACCOUNT_NOT_FOUND", "media account not found")
	ErrMediaAccountInUse    = infraerrors.Conflict("MEDIA_ACCOUNT_IN_USE", "media account has active in-flight tasks")
)

// MediaAccountModelBinding 描述一个多模态供应商账号对单个逻辑模型的绑定配置。
type MediaAccountModelBinding struct {
	LogicalModel       string   `json:"logical_model"`
	UpstreamModel      string   `json:"upstream_model"`
	AllowedResolutions []string `json:"allowed_resolutions,omitempty"`
	Enabled            bool     `json:"enabled"`
}

// MediaAccountGroupBrief 描述媒体账号绑定的分组摘要信息（供管理后台标签渲染）。
type MediaAccountGroupBrief struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

// MediaGroupScope 描述媒体目录聚合与账号调度时的分组隔离规则。
// Enforce=false 表示不启用分组过滤（兼容既有单测与无上下文调用）；
// Enforce=true 时：IncludeUnassigned=false 严格仅匹配显式绑定了 GroupID 的账号（自建分组隔离）；
// IncludeUnassigned=true 匹配绑定了 GroupID 或未绑定任何分组（len(GroupIDs)==0）的全局默认账号（yingzo/vip/svip 与无分组 App Key）。
type MediaGroupScope struct {
	Enforce           bool
	GroupID           int64
	IncludeUnassigned bool
}

// normalizeMediaAccountGroupIDs 校验并保序去重媒体账号绑定的分组 ID 列表。
func normalizeMediaAccountGroupIDs(ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return []int64{}, nil
	}
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, infraerrors.BadRequest("INVALID_GROUP_IDS", "group_ids must contain positive integers")
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

// MediaAccountHasGroupID 判断媒体账号是否显式绑定了指定分组。
func MediaAccountHasGroupID(acc MediaAccountRecord, groupID int64) bool {
	if groupID <= 0 {
		return false
	}
	for _, gid := range acc.GroupIDs {
		if gid == groupID {
			return true
		}
	}
	return false
}

// MediaAccountMatchesGroupScope 判断媒体账号是否命中给定的分组作用域规则。
func MediaAccountMatchesGroupScope(acc MediaAccountRecord, scope MediaGroupScope) bool {
	if !scope.Enforce {
		return true
	}
	if scope.GroupID > 0 && MediaAccountHasGroupID(acc, scope.GroupID) {
		return true
	}
	if scope.IncludeUnassigned && len(acc.GroupIDs) == 0 {
		return true
	}
	return false
}

func filterMediaAccountsByGroupScope(accounts []MediaAccountRecord, scope MediaGroupScope) []MediaAccountRecord {
	if !scope.Enforce || len(accounts) == 0 {
		return accounts
	}
	out := make([]MediaAccountRecord, 0, len(accounts))
	for _, acc := range accounts {
		if MediaAccountMatchesGroupScope(acc, scope) {
			out = append(out, acc)
		}
	}
	return out
}

// MediaAccountRecord 对应 PostgreSQL media_accounts 表记录（同时复用为 Admin 列表脱敏视图）。
type MediaAccountRecord struct {
	ID                      int64                      `json:"id"`
	Name                    string                     `json:"name"`
	Modality                string                     `json:"modality"`
	AdapterType             string                     `json:"adapter_type"`
	BaseURL                 string                     `json:"base_url"`
	APIKeyEncrypted         string                     `json:"-"`
	APIKeyConfigured        bool                       `json:"api_key_configured"`
	APIKeyMasked            string                     `json:"api_key_masked"`
	SupportedModels         []MediaAccountModelBinding `json:"supported_models"`
	GroupIDs                []int64                    `json:"group_ids"`
	Groups                  []MediaAccountGroupBrief   `json:"groups"`
	ConcurrencyLimit        int                        `json:"concurrency_limit"`
	ActiveTasks             int                        `json:"active_tasks"`
	Priority                int                        `json:"priority"`
	Weight                  int                        `json:"weight"`
	RateMultiplier          float64                    `json:"rate_multiplier"`
	PricingOverride         map[string]any             `json:"pricing_override"`
	OutputStorageRule       string                     `json:"output_storage_rule"`
	Status                  string                     `json:"status"`
	Schedulable             bool                       `json:"schedulable"`
	TempUnschedulableUntil  *time.Time                 `json:"temp_unschedulable_until"`
	TempUnschedulableReason string                     `json:"temp_unschedulable_reason"`
	LastUsedAt              *time.Time                 `json:"last_used_at"`
	LastError               string                     `json:"last_error"`
	Notes                   string                     `json:"notes"`
	Extra                   map[string]any             `json:"extra,omitempty"`
	CreatedAt               time.Time                  `json:"created_at"`
	UpdatedAt               time.Time                  `json:"updated_at"`
}

// ResolveOutputStorageRule 解析账号生效的产物存储规则（优先顶层字段，其次 extra，默认 follow_global）。
// 注意：midjourney_discord 与 apimart 强制转存阿里云 OSS，绝不允许 forward_url 透传易过期或暴露上游域名的直链。
func (r *MediaAccountRecord) ResolveOutputStorageRule() string {
	if r == nil {
		return MediaOutputStorageRuleFollowGlobal
	}
	if strings.EqualFold(strings.TrimSpace(r.AdapterType), ImageAdapterMidjourney) ||
		strings.EqualFold(strings.TrimSpace(r.AdapterType), AudioAdapterAPIMart) {
		return MediaOutputStorageRuleFollowGlobal
	}
	if strings.EqualFold(strings.TrimSpace(r.OutputStorageRule), MediaOutputStorageRuleForwardURL) {
		return MediaOutputStorageRuleForwardURL
	}
	if r.Extra != nil {
		if raw, ok := r.Extra[mediaAccountExtraKeyOutputStorageRule].(string); ok {
			if strings.EqualFold(strings.TrimSpace(raw), MediaOutputStorageRuleForwardURL) {
				return MediaOutputStorageRuleForwardURL
			}
		}
	}
	return MediaOutputStorageRuleFollowGlobal
}

// ShouldForwardOutputURL 判断账号是否配置为直接向客户端转发上游产物 URL（对视频、图片及音频账号生效）。
func (r *MediaAccountRecord) ShouldForwardOutputURL() bool {
	if r == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(r.AdapterType), ImageAdapterMidjourney) ||
		strings.EqualFold(strings.TrimSpace(r.AdapterType), AudioAdapterAPIMart) {
		return false
	}
	modality := strings.ToLower(strings.TrimSpace(r.Modality))
	if modality != "" && modality != MediaModalityVideo && modality != MediaModalityImage && modality != MediaModalityAudio {
		return false
	}
	return r.ResolveOutputStorageRule() == MediaOutputStorageRuleForwardURL
}

// MediaAccountListFilter 描述 Admin 账号列表查询过滤条件。
type MediaAccountListFilter struct {
	Modality     string
	AdapterType  string
	LogicalModel string
	Status       string
	Search       string
	GroupID      *int64
	Page         int
	PageSize     int
}

// VideoModelCoverageItem 描述单个逻辑模型在当前视频账号池中的活跃供应商覆盖情况。
type VideoModelCoverageItem struct {
	LogicalModel   string   `json:"logical_model"`
	Label          string   `json:"label"`
	ActiveAccounts int      `json:"active_accounts"`
	Adapters       []string `json:"adapters"`
}

// MediaAccountListResponse 对应 GET /api/v1/admin/media-accounts 响应 data。
type MediaAccountListResponse struct {
	Items         []MediaAccountRecord     `json:"items"`
	Total         int64                    `json:"total"`
	Page          int                      `json:"page"`
	PageSize      int                      `json:"page_size"`
	ModelCoverage []VideoModelCoverageItem `json:"model_coverage"`
}

// CreateMediaAccountInput 对应 POST /api/v1/admin/media-accounts 请求体。
type CreateMediaAccountInput struct {
	Name              string                     `json:"name"`
	Modality          string                     `json:"modality"`
	AdapterType       string                     `json:"adapter_type"`
	BaseURL           string                     `json:"base_url"`
	APIKey            string                     `json:"api_key"`
	SupportedModels   []MediaAccountModelBinding `json:"supported_models"`
	GroupIDs          []int64                    `json:"group_ids"`
	ConcurrencyLimit  int                        `json:"concurrency_limit"`
	Priority          int                        `json:"priority"`
	Weight            int                        `json:"weight"`
	RateMultiplier    float64                    `json:"rate_multiplier"`
	PricingOverride   map[string]any             `json:"pricing_override"`
	OutputStorageRule string                     `json:"output_storage_rule"`
	Status            string                     `json:"status"`
	Schedulable       *bool                      `json:"schedulable"`
	Notes             string                     `json:"notes"`
	Extra             map[string]any             `json:"extra,omitempty"`
}

// UpdateMediaAccountInput 对应 PUT /api/v1/admin/media-accounts/:id 请求体（api_key 为空保持原密钥不变；group_ids 省略保持不变，传 [] 清空，传非空全量替换）。
type UpdateMediaAccountInput struct {
	Name              string                     `json:"name"`
	Modality          string                     `json:"modality"`
	AdapterType       string                     `json:"adapter_type"`
	BaseURL           string                     `json:"base_url"`
	APIKey            string                     `json:"api_key"`
	SupportedModels   []MediaAccountModelBinding `json:"supported_models"`
	GroupIDs          *[]int64                   `json:"group_ids"`
	ConcurrencyLimit  int                        `json:"concurrency_limit"`
	Priority          int                        `json:"priority"`
	Weight            int                        `json:"weight"`
	RateMultiplier    float64                    `json:"rate_multiplier"`
	PricingOverride   map[string]any             `json:"pricing_override"`
	OutputStorageRule string                     `json:"output_storage_rule"`
	Status            string                     `json:"status"`
	Schedulable       *bool                      `json:"schedulable"`
	Notes             string                     `json:"notes"`
	Extra             map[string]any             `json:"extra,omitempty"`
}

// UpdateMediaAccountStatusInput 对应 PATCH /api/v1/admin/media-accounts/:id/status 请求体。
type UpdateMediaAccountStatusInput struct {
	Status        *string `json:"status"`
	Schedulable   *bool   `json:"schedulable"`
	ClearCooldown bool    `json:"clear_cooldown"`
}

// TestMediaAccountInput 对应 POST /api/v1/admin/media-accounts/test 免落库探测请求体。
type TestMediaAccountInput struct {
	Modality    string         `json:"modality"`
	AdapterType string         `json:"adapter_type"`
	BaseURL     string         `json:"base_url"`
	APIKey      string         `json:"api_key"`
	AccountID   int64          `json:"account_id"`
	Extra       map[string]any `json:"extra,omitempty"`
}

// isValidDiscordSnowflake 校验 Discord Server ID / Channel ID 是否为纯数字字符串（1..32 位）。
func isValidDiscordSnowflake(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) == 0 || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// validateMidjourneyProxyURL 校验可选代理地址，协议仅允许 http/https/socks5/socks5h 且必须含有效主机名。
func validateMidjourneyProxyURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", infraerrors.BadRequest("INVALID_PROXY_URL", "extra.proxy_url is not a valid URL")
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", infraerrors.BadRequest("INVALID_PROXY_URL", "extra.proxy_url scheme must be http, https, socks5, or socks5h")
	}
	if strings.TrimSpace(parsed.Hostname()) == "" {
		return "", infraerrors.BadRequest("INVALID_PROXY_URL", "extra.proxy_url must include a valid host")
	}
	return trimmed, nil
}

// validateAndExtractMidjourneyExtra 校验并提取 midjourney_discord 账号的极简扩展配置。
func validateAndExtractMidjourneyExtra(extra map[string]any) (serverID, channelID, proxyURL string, err error) {
	serverID = strings.TrimSpace(videoAsString(extra[mediaAccountExtraKeyServerID]))
	if !isValidDiscordSnowflake(serverID) {
		return "", "", "", infraerrors.BadRequest("INVALID_SERVER_ID", "extra.server_id is required and must be a numeric Discord Server ID")
	}
	channelID = strings.TrimSpace(videoAsString(extra[mediaAccountExtraKeyChannelID]))
	if !isValidDiscordSnowflake(channelID) {
		return "", "", "", infraerrors.BadRequest("INVALID_CHANNEL_ID", "extra.channel_id is required and must be a numeric Discord Channel ID")
	}
	proxyURL, err = validateMidjourneyProxyURL(videoAsString(extra[mediaAccountExtraKeyProxyURL]))
	if err != nil {
		return "", "", "", err
	}
	return serverID, channelID, proxyURL, nil
}

func cloneAnyMap(src map[string]any) map[string]any {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// MediaAccountTestResult 对应连通性测试响应 data。
type MediaAccountTestResult struct {
	OK             bool     `json:"ok"`
	LatencyMS      int64    `json:"latency_ms"`
	HTTPStatus     int      `json:"http_status"`
	Message        string   `json:"message"`
	DetectedModels []string `json:"detected_models"`
}

// MediaAccountRepository 封装 media_accounts 表持久化与在途任务统计。
type MediaAccountRepository interface {
	Create(ctx context.Context, rec *MediaAccountRecord) error
	Update(ctx context.Context, rec *MediaAccountRecord) error
	GetByID(ctx context.Context, id int64) (*MediaAccountRecord, error)
	List(ctx context.Context, filter MediaAccountListFilter) ([]MediaAccountRecord, int64, error)
	ListAllByModality(ctx context.Context, modality string) ([]MediaAccountRecord, error)
	UpdateStatus(ctx context.Context, id int64, status *string, schedulable *bool, clearCooldown bool) (*MediaAccountRecord, error)
	Delete(ctx context.Context, id int64) error
	CountActiveTasksByAccountIDs(ctx context.Context, accountIDs []int64) (map[int64]int, error)
	CountActiveTasksByAccountID(ctx context.Context, accountID int64) (int, error)
	MarkUsed(ctx context.Context, id int64, usedAt time.Time) error
	MarkErrorAndCooldown(ctx context.Context, id int64, errMsg string, cooldownUntil *time.Time, reason string) error
}
