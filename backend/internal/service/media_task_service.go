package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
)

var (
	ErrMediaTaskNotFound        = infraerrors.NotFound("MEDIA_TASK_NOT_FOUND", "media task not found")
	ErrMediaInvalidRequest      = infraerrors.BadRequest("MEDIA_INVALID_REQUEST", "invalid media request")
	ErrMediaProviderUnavailable = infraerrors.New(http.StatusNotImplemented, "MEDIA_PROVIDER_NOT_CONFIGURED", "no media provider driver is registered for the requested model")
)

// MediaTaskRecord 对应 media_tasks 表记录。
type MediaTaskRecord struct {
	ID             int64             `json:"-"`
	TaskID         string            `json:"task_id"`
	ClientTaskID   string            `json:"client_task_id,omitempty"`
	IdempotencyKey string            `json:"-"`
	UserID         int64             `json:"-"`
	APIKeyID       *int64            `json:"-"`
	GroupID        *int64            `json:"-"`
	LedgerScope    string            `json:"-"`
	TeamID         *int64            `json:"-"`
	TeamMemberID   *int64            `json:"-"`
	Modality       string            `json:"modality"`
	Action         string            `json:"action"`
	Model          string            `json:"model"`
	MediaAccountID *int64            `json:"-"`
	AdapterType    string            `json:"-"`
	UpstreamModel  string            `json:"-"`
	ProviderName   string            `json:"-"`
	UpstreamTaskID string            `json:"-"`
	Status         string            `json:"status"`
	Progress       int               `json:"progress"`
	Input          MediaTaskInput    `json:"-"`
	Params         map[string]any    `json:"-"`
	Outputs        []MediaTaskOutput `json:"outputs,omitempty"`
	BillingMeta    map[string]any    `json:"-"`
	HoldID         string            `json:"-"`
	EstimatedCost  float64           `json:"estimated_cost"`
	HoldAmount     float64           `json:"hold_amount"`
	ActualCost     float64           `json:"actual_cost"`
	ErrorCode      string            `json:"-"`
	ErrorMessage   string            `json:"-"`
	Error          *MediaTaskError   `json:"error,omitempty"`
	RetryCount     int               `json:"-"`
	NextPollAt     *time.Time        `json:"-"`
	StartedAt      *time.Time        `json:"started_at,omitempty"`
	CompletedAt    *time.Time        `json:"completed_at,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at"`
}

// MediaTaskError 对齐前端与桌面端错误块。
type MediaTaskError struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

// CreateMediaTaskRequest 是 POST /v1/media/tasks 请求（兼容顶层 task_type 与 input_meta）。
type CreateMediaTaskRequest struct {
	ClientTaskID string         `json:"client_task_id"`
	Modality     string         `json:"modality"`
	Action       string         `json:"action"`
	TaskType     string         `json:"task_type,omitempty"`
	Model        string         `json:"model"`
	Input        MediaTaskInput `json:"input"`
	Params       map[string]any `json:"params,omitempty"`
	InputMeta    map[string]any `json:"input_meta,omitempty"`
}

// CreateMediaTaskResponse 是 POST /v1/media/tasks 与 POST /v1/videos 202 响应。
type CreateMediaTaskResponse struct {
	ID            string  `json:"id,omitempty"`
	TaskID        string  `json:"task_id"`
	Object        string  `json:"object,omitempty"`
	ClientTaskID  string  `json:"client_task_id,omitempty"`
	Modality      string  `json:"modality,omitempty"`
	TaskType      string  `json:"task_type,omitempty"`
	Model         string  `json:"model,omitempty"`
	Status        string  `json:"status"`
	Draft         bool    `json:"draft,omitempty"`
	EstimatedCost float64 `json:"estimated_cost"`
	HoldAmount    float64 `json:"hold_amount"`
}

// MediaTaskListResponse 是 GET /v1/media/tasks 列表响应。
type MediaTaskListResponse struct {
	Items    []MediaTaskRecord `json:"items"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

// MediaTaskEventRecord 对应 media_task_events 审计事件。
type MediaTaskEventRecord struct {
	TaskID     string
	EventType  string
	FromStatus string
	ToStatus   string
	Message    string
	Payload    map[string]any
}

// MediaTaskRepository 持久化多模态任务与审计事件。
type MediaTaskRepository interface {
	CreateTask(ctx context.Context, task *MediaTaskRecord) error
	GetTaskByID(ctx context.Context, taskID string) (*MediaTaskRecord, error)
	GetTaskByIdempotencyKey(ctx context.Context, userID int64, idempotencyKey string) (*MediaTaskRecord, error)
	GetTaskByUpstreamID(ctx context.Context, providerName, upstreamTaskID string) (*MediaTaskRecord, error)
	ListTasksByUser(ctx context.Context, userID int64, clientTaskID string, page, pageSize int) ([]MediaTaskRecord, int64, error)
	ListTasksByUserAndModality(ctx context.Context, userID int64, modality, clientTaskID string, page, pageSize int) ([]MediaTaskRecord, int64, error)
	UpdateTaskState(ctx context.Context, task *MediaTaskRecord) error
	ListDueTasks(ctx context.Context, now time.Time, limit int) ([]MediaTaskRecord, error)
	AppendEvent(ctx context.Context, ev MediaTaskEventRecord) error
	MarkTaskExpiredByHoldID(ctx context.Context, holdID string) error
}

// MediaTaskQueue 定义多模态异步任务 Redis 队列端口（由 repository 层实现，满足 depguard）。
type MediaTaskQueue interface {
	EnqueueTask(ctx context.Context, taskID string) error
	PopTask(ctx context.Context, timeout time.Duration) (string, error)
}

// MediaUsageRecorder 写入 usage_logs（带 media_task_id / media_modality / billing_metadata / team_id / team_member_id）。
type MediaUsageRecorder interface {
	RecordMediaUsageLog(ctx context.Context, rec MediaUsageLogInput) error
}

// MediaUsageLogInput 描述一次多模态预扣、结算或退还落盘的 usage_logs 摘要。
type MediaUsageLogInput struct {
	UserID               int64
	APIKeyID             int64
	AccountID            int64
	TeamID               *int64
	TeamMemberID         *int64
	RequestID            string
	Model                string
	UpstreamModel        *string
	BillingMode          string
	MediaTaskID          string
	MediaModality        string
	ImageCount           int
	ImageSize            *string
	VideoCount           int
	VideoResolution      *string
	VideoDurationSeconds *int
	DurationMs           *int
	InboundEndpoint      *string
	TotalCost            float64
	ActualCost           float64
	BillingMetadata      map[string]any
	CreatedAt            time.Time
}

// MediaTaskService 负责多模态脱敏目录、报价、异步任务编排、Webhook/轮询状态机、音频端点与预冻结结算。
type MediaTaskService struct {
	repo               MediaTaskRepository
	queue              MediaTaskQueue
	usageRecorder      MediaUsageRecorder
	holdService        *BalanceHoldService
	ossService         *OSSStorageService
	registry           *MediaProviderRegistry
	accountRepo        AccountRepository
	groupRepo          GroupRepository
	mediaAccountSvc    *MediaAccountService
	yingzoPricingSvc   *YingzoPricingService
	httpClient         *http.Client
	downloadHTTPClient *http.Client
	nowFunc            func() time.Time
	allowLoopbackURLs  bool

	workerStopOnce sync.Once
	workerCancel   context.CancelFunc
	workerWG       sync.WaitGroup

	wakeCh        chan struct{}
	imageSlotMu   sync.Mutex
	imageInFlight map[int64]int
}

const (
	imageQueueRetryInterval = 2 * time.Second
	imageQueueMaxWait       = 30 * time.Minute
)

// imageCancelableAdapter 允许支持异步取消的图片上游适配器（如 Midjourney Discord）响应撤单。
type imageCancelableAdapter interface {
	Cancel(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) error
}

func NewMediaTaskService(
	repo MediaTaskRepository,
	queue MediaTaskQueue,
	usageRecorder MediaUsageRecorder,
	holdService *BalanceHoldService,
	ossService *OSSStorageService,
	registry *MediaProviderRegistry,
	accountRepo AccountRepository,
) *MediaTaskService {
	if registry == nil {
		registry = NewMediaProviderRegistry()
	}
	baseHTTPClient := &http.Client{Timeout: 60 * time.Second}
	return &MediaTaskService{
		repo:               repo,
		queue:              queue,
		usageRecorder:      usageRecorder,
		holdService:        holdService,
		ossService:         ossService,
		registry:           registry,
		accountRepo:        accountRepo,
		httpClient:         baseHTTPClient,
		downloadHTTPClient: newVideoDownloadHTTPClient(baseHTTPClient),
		wakeCh:             make(chan struct{}, 1),
		imageInFlight:      make(map[int64]int),
	}
}

func (s *MediaTaskService) Registry() *MediaProviderRegistry {
	return s.registry
}

// SetMediaAccountService 注入多供应商视频账号池服务，启用 7 模型动态目录、加权调度与 Failover。
func (s *MediaTaskService) SetMediaAccountService(svc *MediaAccountService) {
	if s == nil {
		return
	}
	s.mediaAccountSvc = svc
}

// SetGroupRepository 注入分组仓储，用于按 APIKey 绑定分组（默认 yingzo 聚合分组）精准聚合可用模型目录与账号生图桥接。
func (s *MediaTaskService) SetGroupRepository(repo GroupRepository) {
	if s == nil {
		return
	}
	s.groupRepo = repo
}

// SetYingzoPricingService 注入 WauleFlow 多等级人民币定价服务（yingzo / vip / svip）。
func (s *MediaTaskService) SetYingzoPricingService(svc *YingzoPricingService) {
	if s == nil {
		return
	}
	s.yingzoPricingSvc = svc
}

type mediaGatewayGroupCtxKey struct{}

// WithMediaGatewayGroupContext 将当前网关请求 APIKey 绑定的分组注入 context，供目录过滤、分组隔离调度与分组定价使用。
func WithMediaGatewayGroupContext(ctx context.Context, group *Group) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if group == nil {
		return ctx
	}
	return context.WithValue(ctx, mediaGatewayGroupCtxKey{}, group)
}

// MediaGatewayGroupFromContext 提取当前网关请求绑定的分组（无分组时返回 nil, false）。
func MediaGatewayGroupFromContext(ctx context.Context) (*Group, bool) {
	if ctx == nil {
		return nil, false
	}
	group, ok := ctx.Value(mediaGatewayGroupCtxKey{}).(*Group)
	if !ok || group == nil {
		return nil, false
	}
	return group, true
}

func (s *MediaTaskService) isYingzoManagedGroup(group *Group) bool {
	if group == nil {
		return false
	}
	if s != nil && s.yingzoPricingSvc != nil {
		return s.yingzoPricingSvc.IsYingzoManagedGroup(group)
	}
	name := strings.ToLower(strings.TrimSpace(group.Name))
	return name == YingzoTierDefault || name == YingzoTierVIP || name == YingzoTierSVIP
}

func (s *MediaTaskService) resolveMediaGroupScopeForGroup(group *Group) MediaGroupScope {
	if group == nil {
		return MediaGroupScope{
			Enforce:           true,
			GroupID:           0,
			IncludeUnassigned: true,
		}
	}
	return MediaGroupScope{
		Enforce:           true,
		GroupID:           group.ID,
		IncludeUnassigned: s.isYingzoManagedGroup(group),
	}
}

func (s *MediaTaskService) resolveTaskMediaGroupScope(ctx context.Context, task *MediaTaskRecord) MediaGroupScope {
	if task == nil {
		return MediaGroupScope{}
	}
	if task.GroupID != nil && *task.GroupID > 0 {
		if includeUnassigned, ok := optionalBoolFromParams(task.Params, "_group_scope_include_unassigned"); ok {
			return MediaGroupScope{
				Enforce:           true,
				GroupID:           *task.GroupID,
				IncludeUnassigned: includeUnassigned,
			}
		}
		if s != nil && s.groupRepo != nil {
			if g, err := s.groupRepo.GetByID(ctx, *task.GroupID); err == nil && g != nil {
				return s.resolveMediaGroupScopeForGroup(g)
			}
		}
		return MediaGroupScope{
			Enforce:           true,
			GroupID:           *task.GroupID,
			IncludeUnassigned: false,
		}
	}
	return MediaGroupScope{
		Enforce:           true,
		GroupID:           0,
		IncludeUnassigned: true,
	}
}

func (s *MediaTaskService) validateGatewayGroupAccess(group *Group, modality, model string) error {
	if group == nil {
		return nil
	}
	if modality == MediaModalityImage && !GroupAllowsImageGeneration(group) {
		return infraerrors.Forbidden("IMAGE_GENERATION_DISABLED", ImageGenerationPermissionMessage())
	}
	if group.ModelAllowlistEnabled() && !group.ModelAllowlist.Allows(model) {
		return infraerrors.NotFound("MODEL_NOT_ALLOWED", fmt.Sprintf("Model %q is not available for this group", model))
	}
	return nil
}

func effectiveGroupImageMultiplier(group *Group) float64 {
	if group == nil {
		return 1.0
	}
	if group.ImageRateIndependent {
		if group.ImageRateMultiplier >= 0 {
			return group.ImageRateMultiplier
		}
		return 1.0
	}
	if group.RateMultiplier > 0 {
		return group.RateMultiplier
	}
	return 1.0
}

func (s *MediaTaskService) resolveMidjourneyGroupUnitPrice(
	ctx context.Context,
	group *Group,
	spec BuiltinImageModelSpec,
	isUpscale bool,
) (basePrice float64, effMult float64, finalPrice float64) {
	if isUpscale {
		if group != nil && group.ImagePrice4K != nil && *group.ImagePrice4K >= 0 {
			basePrice = *group.ImagePrice4K
		} else if s != nil && s.yingzoPricingSvc != nil {
			q, _ := s.yingzoPricingSvc.QuoteImage(ctx, YingzoTierDefault, spec.ID, 4096, 4096, 0, 1, false, 0, "4K")
			basePrice = q.EstimatedCost
		} else {
			basePrice = spec.Tier2KPrice
		}
	} else {
		if group != nil && group.ImagePrice1K != nil && *group.ImagePrice1K >= 0 {
			basePrice = *group.ImagePrice1K
		} else if s != nil && s.yingzoPricingSvc != nil {
			q, _ := s.yingzoPricingSvc.QuoteImage(ctx, YingzoTierDefault, spec.ID, 1024, 1024, 0, 1, false, 0, "1K")
			basePrice = q.EstimatedCost
		} else {
			basePrice = spec.Tier1KPrice
		}
	}
	effMult = effectiveGroupImageMultiplier(group)
	finalPrice = QuantizeUsageBillingAmount(basePrice * effMult)
	return basePrice, effMult, finalPrice
}

func (s *MediaTaskService) quoteMidjourneyForGroup(
	ctx context.Context,
	group *Group,
	spec BuiltinImageModelSpec,
	isUpscale bool,
	refCount int,
) (*MediaQuoteResponse, MediaTaskUsage, map[string]any) {
	if group != nil && !s.isYingzoManagedGroup(group) {
		basePrice, effMult, finalPrice := s.resolveMidjourneyGroupUnitPrice(ctx, group, spec, isUpscale)
		tierLabel := "四宫格生图(1K)"
		tier1KCount := 1
		if isUpscale {
			tierLabel = "选图放大(4K)"
			tier1KCount = 0
		}
		var rule string
		if math.Abs(effMult-1.0) < 0.0001 {
			rule = fmt.Sprintf("分组按次计费 · %s（¥%.2f/次）", tierLabel, finalPrice)
		} else {
			rule = fmt.Sprintf("分组按次计费 · %s（¥%.2f × %s = ¥%.2f/次）", tierLabel, basePrice, strconv.FormatFloat(effMult, 'f', -1, 64), finalPrice)
		}
		usage := MediaTaskUsage{
			BillingMode:  ImageBillingModePerRequest,
			OutputImages: 1,
			RefImages:    refCount,
			Tier1KCount:  tier1KCount,
			Currency:     "CNY",
		}
		pricingMeta := map[string]any{
			"pricing_source":        "group",
			"group_id":              group.ID,
			"group_unit_price":      basePrice,
			"group_rate_multiplier": effMult,
			"group_settled_price":   finalPrice,
			"currency":              "CNY",
		}
		return &MediaQuoteResponse{
			Currency:      "CNY",
			EstimatedCost: finalPrice,
			HoldAmount:    finalPrice,
			PricingRule:   rule,
		}, usage, pricingMeta
	}

	if s != nil && s.yingzoPricingSvc != nil {
		effTier := s.resolveEffectiveTierFromContext(ctx, nil)
		if isUpscale {
			quote, usage := s.yingzoPricingSvc.QuoteImage(ctx, effTier, spec.ID, 4096, 4096, 0, 1, false, 0, "4K")
			return quote, usage, nil
		}
		quote, usage := s.yingzoPricingSvc.QuoteImage(ctx, effTier, spec.ID, 1024, 1024, refCount, 1, false, 0, "1K")
		return quote, usage, nil
	}

	rateMult, pricingOverride := 1.0, map[string]any(nil)
	if s != nil && s.mediaAccountSvc != nil {
		tierHint := "1K"
		if isUpscale {
			tierHint = ""
		}
		rateMult, pricingOverride = s.mediaAccountSvc.PreviewImageAccountPricing(ctx, spec.ID, tierHint)
	}
	quote, usage := CalculateMidjourneyQuote(spec, isUpscale, rateMult, pricingOverride)
	return quote, usage, nil
}

func (s *MediaTaskService) buildMidjourneyGroupPricingSummary(ctx context.Context, group *Group, spec BuiltinImageModelSpec) string {
	_, _, p1k := s.resolveMidjourneyGroupUnitPrice(ctx, group, spec, false)
	_, _, p4k := s.resolveMidjourneyGroupUnitPrice(ctx, group, spec, true)
	return fmt.Sprintf("四宫格生图(1K): ¥%.2f/次 · 选图放大(4K): ¥%.2f/次", p1k, p4k)
}

func (s *MediaTaskService) resolveEffectiveTierFromContext(ctx context.Context, apiKey *APIKey) string {
	if s == nil || s.yingzoPricingSvc == nil {
		return YingzoTierDefault
	}
	var user *User
	if apiKey != nil {
		user = apiKey.User
	}
	ledger, ok := BillingLedgerContextFromContext(ctx)
	if !ok && user != nil {
		ledger = user.BillingLedgerContext()
	}
	if ledger.MemberUserID <= 0 && apiKey != nil && apiKey.UserID > 0 {
		ledger.MemberUserID = apiKey.UserID
	}
	return s.yingzoPricingSvc.ResolveEffectiveTier(ctx, user, ledger)
}

func (s *MediaTaskService) resolveEffectiveTierForTask(ctx context.Context, task *MediaTaskRecord) string {
	if task != nil && task.BillingMeta != nil {
		if raw, ok := task.BillingMeta["effective_tier"].(string); ok && IsValidYingzoTier(raw) {
			return NormalizeYingzoTier(raw)
		}
	}
	if s == nil || s.yingzoPricingSvc == nil || task == nil {
		return YingzoTierDefault
	}
	ledger := BillingLedgerContext{
		Scope:        task.LedgerScope,
		TeamID:       task.TeamID,
		TeamMemberID: task.TeamMemberID,
		MemberUserID: task.UserID,
	}
	return s.yingzoPricingSvc.ResolveEffectiveTier(ctx, nil, ledger)
}

func formatCatalogCNYPerM(v float64) string {
	rounded := math.Round(v*1_000_000) / 1_000_000
	s := strconv.FormatFloat(rounded, 'f', 6, 64)
	s = strings.TrimRight(s, "0")
	if strings.HasSuffix(s, ".") {
		s += "00"
	} else if dot := strings.IndexByte(s, '.'); dot >= 0 && len(s)-dot-1 < 2 {
		s += strings.Repeat("0", 2-(len(s)-dot-1))
	}
	return "¥" + s
}

// SetHTTPClient 允许测试替换下载/外部请求的 HTTP Client（同时刷新视频长超时下载客户端的 Transport）。
func (s *MediaTaskService) SetHTTPClient(client *http.Client) {
	if s == nil || client == nil {
		return
	}
	s.httpClient = client
	s.downloadHTTPClient = newVideoDownloadHTTPClient(client)
}

func (s *MediaTaskService) videoDownloadClient() *http.Client {
	if s != nil && s.downloadHTTPClient != nil {
		return s.downloadHTTPClient
	}
	if s != nil && s.httpClient != nil {
		return newVideoDownloadHTTPClient(s.httpClient)
	}
	return newVideoDownloadHTTPClient(nil)
}

func (s *MediaTaskService) nowUTC() time.Time {
	if s != nil && s.nowFunc != nil {
		return s.nowFunc().UTC()
	}
	return time.Now().UTC()
}

func balanceHoldTTLForModality(modality string) time.Duration {
	if strings.EqualFold(strings.TrimSpace(modality), MediaModalityVideo) {
		return VideoBalanceHoldTTL
	}
	return DefaultBalanceHoldTTL
}

func (s *MediaTaskService) renewVideoHoldLease(ctx context.Context, task *MediaTaskRecord) {
	if s == nil || s.holdService == nil || task == nil {
		return
	}
	if task.Modality != MediaModalityVideo || strings.TrimSpace(task.HoldID) == "" {
		return
	}
	_ = s.holdService.ExtendBalanceHold(ctx, task.HoldID, s.nowUTC().Add(VideoBalanceHoldTTL))
}

func (s *MediaTaskService) renewMediaHoldLease(ctx context.Context, task *MediaTaskRecord) {
	if s == nil || s.holdService == nil || task == nil || strings.TrimSpace(task.HoldID) == "" {
		return
	}
	ttl := balanceHoldTTLForModality(task.Modality)
	_ = s.holdService.ExtendBalanceHold(ctx, task.HoldID, s.nowUTC().Add(ttl))
}

// SetAllowLoopbackURLsForTest 仅用于单元测试允许 httptest.Server 的 127.0.0.1 媒体直链。
func (s *MediaTaskService) SetAllowLoopbackURLsForTest(allow bool) {
	if s == nil {
		return
	}
	s.allowLoopbackURLs = allow
}

// IsUnifiedVideoModel 判断请求的视频模型是否由统一视频目录/视频账号池或 MediaProviderRegistry 承接。
func (s *MediaTaskService) IsUnifiedVideoModel(ctx context.Context, model string) bool {
	m := strings.TrimSpace(model)
	if m == "" {
		return false
	}
	if IsBuiltinVideoModel(m) {
		return true
	}
	if s != nil && s.mediaAccountSvc != nil && s.mediaAccountSvc.HasModelConfigured(ctx, m) {
		return true
	}
	if s != nil && s.registry != nil && s.registry.Resolve(MediaModalityVideo, m) != nil {
		return true
	}
	return false
}

// IsUnifiedImageModel 判断请求的图片模型是否由统一图片目录/图片账号池、yingzo 分组账号生图桥接或 MediaProviderRegistry 承接。
func (s *MediaTaskService) IsUnifiedImageModel(ctx context.Context, model string) bool {
	m := strings.TrimSpace(model)
	if m == "" {
		return false
	}
	if IsBuiltinImageModel(m) {
		return true
	}
	if s != nil && s.mediaAccountSvc != nil && s.mediaAccountSvc.HasImageModelConfigured(ctx, m) {
		return true
	}
	if s != nil && s.hasAccountImageModelConfigured(ctx, m) {
		return true
	}
	if s != nil && s.registry != nil && s.registry.Resolve(MediaModalityImage, m) != nil {
		return true
	}
	return false
}

// IsUnifiedAudioModel 判断请求的音频模型是否由统一音频目录/音频账号池或 MediaProviderRegistry 承接。
func (s *MediaTaskService) IsUnifiedAudioModel(ctx context.Context, model string) bool {
	m := strings.TrimSpace(model)
	if m == "" {
		return false
	}
	if IsBuiltinAudioModel(m) {
		return true
	}
	if s != nil && s.mediaAccountSvc != nil && s.mediaAccountSvc.HasAudioModelConfigured(ctx, m) {
		return true
	}
	if s != nil && s.registry != nil && s.registry.Resolve(MediaModalityAudio, m) != nil {
		return true
	}
	return false
}

// StartWorkers 启动 MediaTaskWorker 与 MediaHoldRecoveryWorker。
func (s *MediaTaskService) StartWorkers() {
	if s == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.workerCancel = cancel

	// Worker 1: 消费 Redis 队列 + PG 兜底轮询
	s.workerWG.Add(1)
	go func() {
		defer s.workerWG.Done()
		s.runTaskWorkerLoop(ctx)
	}()

	// Worker 2: 超时 balance_holds 巡检自动释放（含 leaving 退团成员自动清算回主账号）
	s.workerWG.Add(1)
	go func() {
		defer s.workerWG.Done()
		s.runHoldRecoveryLoop(ctx)
	}()
}

// StopWorkers 优雅停止后台 Worker，并关闭媒体账号池长连接（如 Midjourney Discord Gateway）。
func (s *MediaTaskService) StopWorkers() {
	if s == nil {
		return
	}
	s.workerStopOnce.Do(func() {
		if s.workerCancel != nil {
			s.workerCancel()
		}
		s.workerWG.Wait()
		if s.mediaAccountSvc != nil {
			s.mediaAccountSvc.Close()
		}
	})
}

// GetAppCatalog 返回完全脱敏的文本与多模态模型目录（默认基于 yingzo 聚合分组聚合，兼容全部既有调用）。
func (s *MediaTaskService) GetAppCatalog(ctx context.Context) (*AppCatalogResponse, error) {
	return s.GetAppCatalogForAPIKey(ctx, nil)
}

// GetAppCatalogForAPIKey 按调用方 APIKey 绑定分组（缺省默认 yingzo 聚合分组）精准聚合脱敏文本与多模态模型目录。
func (s *MediaTaskService) GetAppCatalogForAPIKey(ctx context.Context, apiKey *APIKey) (*AppCatalogResponse, error) {
	resp := &AppCatalogResponse{
		TextModels:  make([]CatalogTextModel, 0),
		ImageModels: make([]CatalogMediaModel, 0),
		VideoModels: make([]CatalogMediaModel, 0),
		AudioModels: make([]CatalogMediaModel, 0),
	}

	targetGroup := s.resolveCatalogTargetGroup(ctx, apiKey)
	allowImageGen := GroupAllowsImageGeneration(targetGroup)
	mediaGroupScope := s.resolveMediaGroupScopeForGroup(targetGroup)

	// 1) 优先从活跃可调度 media_accounts 按分组隔离规则动态聚合脱敏视频、图片与音频模型目录（含分辨率并集与联动 rules）
	seenVideo := make(map[string]struct{})
	seenImage := make(map[string]struct{})
	seenAudio := make(map[string]struct{})
	if s.mediaAccountSvc != nil {
		if activeVideoModels, err := s.mediaAccountSvc.ListActiveCatalogVideoModelsForGroup(ctx, mediaGroupScope); err == nil {
			for _, vm := range activeVideoModels {
				seenVideo[strings.ToLower(vm.ID)] = struct{}{}
				resp.VideoModels = append(resp.VideoModels, vm)
			}
		}
		if allowImageGen {
			if activeImageModels, err := s.mediaAccountSvc.ListActiveCatalogImageModelsForGroup(ctx, mediaGroupScope); err == nil {
				for _, im := range activeImageModels {
					seenImage[strings.ToLower(im.ID)] = struct{}{}
					resp.ImageModels = append(resp.ImageModels, im)
				}
			}
		}
		if activeAudioModels, err := s.mediaAccountSvc.ListActiveCatalogAudioModelsForGroup(ctx, mediaGroupScope); err == nil {
			for _, am := range activeAudioModels {
				seenAudio[strings.ToLower(am.ID)] = struct{}{}
				resp.AudioModels = append(resp.AudioModels, am)
			}
		}
	}

	// 2) 基于目标分组内活跃可调度 accounts 提取真实公开模型列表，并按文本 vs 图片模型精准分流（支持 extra.openai_image_size_tiers 档位并集过滤）
	seenText := make(map[string]struct{})
	type accImgTierAgg struct {
		displayID string
		unbounded bool
		tiers     map[string]struct{}
	}
	accImgByLower := make(map[string]*accImgTierAgg)
	for _, acc := range s.listCatalogCandidateAccounts(ctx, targetGroup) {
		accCopy := acc
		protocol := inferCatalogProtocolForAccount(&accCopy)
		accTiers := accCopy.OpenAIImageSizeTiers()
		for _, modelID := range extractCatalogModelIDsForAccount(&accCopy) {
			trimmedID := strings.TrimSpace(modelID)
			if trimmedID == "" {
				continue
			}
			lowerID := strings.ToLower(trimmedID)
			if isAccountImageGenerationModel(trimmedID) {
				if allowImageGen {
					if _, dup := seenImage[lowerID]; !dup {
						agg, exists := accImgByLower[lowerID]
						if !exists {
							agg = &accImgTierAgg{
								displayID: trimmedID,
								tiers:     make(map[string]struct{}),
							}
							accImgByLower[lowerID] = agg
						}
						if len(accTiers) == 0 {
							agg.unbounded = true
						} else if !agg.unbounded {
							for _, t := range accTiers {
								agg.tiers[t] = struct{}{}
							}
						}
					}
				}
				continue
			}
			if _, dup := seenText[lowerID]; dup {
				continue
			}
			seenText[lowerID] = struct{}{}
			resp.TextModels = append(resp.TextModels, lookupCatalogTextModelMeta(trimmedID, protocol))
		}
	}
	accountImageModels := make([]CatalogMediaModel, 0, len(accImgByLower))
	for lowerID, agg := range accImgByLower {
		seenImage[lowerID] = struct{}{}
		var allowed []string
		if !agg.unbounded && len(agg.tiers) > 0 {
			for t := range agg.tiers {
				allowed = append(allowed, t)
			}
		}
		accountImageModels = append(accountImageModels, buildAccountImageCatalogModelWithTiers(agg.displayID, allowed))
	}
	sort.Slice(resp.TextModels, func(i, j int) bool { return resp.TextModels[i].ID < resp.TextModels[j].ID })
	sort.Slice(accountImageModels, func(i, j int) bool { return accountImageModels[i].ID < accountImageModels[j].ID })
	resp.ImageModels = append(resp.ImageModels, accountImageModels...)

	// 3) 聚合 MediaProviderRegistry 注册的全部多模态模型及能力标志（去重追加）
	if s.registry != nil {
		for _, mm := range s.registry.ListCatalogModels(ctx) {
			switch strings.ToLower(mm.Modality) {
			case MediaModalityImage:
				if allowImageGen {
					if _, dup := seenImage[strings.ToLower(mm.ID)]; !dup {
						seenImage[strings.ToLower(mm.ID)] = struct{}{}
						resp.ImageModels = append(resp.ImageModels, mm)
					}
				}
			case MediaModalityVideo:
				if _, dup := seenVideo[strings.ToLower(mm.ID)]; !dup {
					seenVideo[strings.ToLower(mm.ID)] = struct{}{}
					resp.VideoModels = append(resp.VideoModels, mm)
				}
			case MediaModalityAudio:
				if _, dup := seenAudio[strings.ToLower(mm.ID)]; !dup {
					seenAudio[strings.ToLower(mm.ID)] = struct{}{}
					resp.AudioModels = append(resp.AudioModels, mm)
				}
			}
		}
	}

	// 4) 若已注入 YingzoPricingService，先按模型开关过滤已关闭模型，再按生效等级（svip > vip > yingzo）回填人民币价格与计费摘要
	if s.yingzoPricingSvc != nil {
		if targetGroup == nil || s.yingzoPricingSvc.IsYingzoManagedGroup(targetGroup) {
			enabledText := make([]CatalogTextModel, 0, len(resp.TextModels))
			for _, tm := range resp.TextModels {
				if s.yingzoPricingSvc.IsLLMModelEnabled(ctx, tm.ID) {
					enabledText = append(enabledText, tm)
				}
			}
			resp.TextModels = enabledText

			enabledImages := make([]CatalogMediaModel, 0, len(resp.ImageModels))
			for _, im := range resp.ImageModels {
				if s.yingzoPricingSvc.IsImageModelEnabled(ctx, im.ID) {
					enabledImages = append(enabledImages, im)
				}
			}
			resp.ImageModels = enabledImages

			enabledVideos := make([]CatalogMediaModel, 0, len(resp.VideoModels))
			for _, vm := range resp.VideoModels {
				if s.yingzoPricingSvc.IsVideoModelEnabled(ctx, vm.ID) {
					enabledVideos = append(enabledVideos, vm)
				}
			}
			resp.VideoModels = enabledVideos

			enabledAudios := make([]CatalogMediaModel, 0, len(resp.AudioModels))
			for _, am := range resp.AudioModels {
				if s.yingzoPricingSvc.IsAudioModelEnabled(ctx, am.ID) {
					enabledAudios = append(enabledAudios, am)
				}
			}
			resp.AudioModels = enabledAudios
		}
		tier := s.resolveEffectiveTierFromContext(ctx, apiKey)
		resp.EffectiveTier = tier
		for i := range resp.TextModels {
			tm := &resp.TextModels[i]
			inPerM, outPerM, _, _, _, _ := s.yingzoPricingSvc.ResolveLLMChannelPricePerM(ctx, targetGroup, tm.ID)
			mult := s.yingzoPricingSvc.ResolveLLMMultiplier(ctx, tier, []string{tm.ID}, 1.0)
			if inPerM != nil {
				effIn := math.Round((*inPerM)*mult*1_000_000) / 1_000_000
				tm.InputPricePerM = &effIn
			}
			if outPerM != nil {
				effOut := math.Round((*outPerM)*mult*1_000_000) / 1_000_000
				tm.OutputPricePerM = &effOut
			}
			if tm.InputPricePerM != nil && tm.OutputPricePerM != nil {
				tm.PricingSummary = fmt.Sprintf("输入 %s / 输出 %s（每百万Token）", formatCatalogCNYPerM(*tm.InputPricePerM), formatCatalogCNYPerM(*tm.OutputPricePerM))
			} else if tm.InputPricePerM != nil {
				tm.PricingSummary = fmt.Sprintf("输入 %s / 百万Token", formatCatalogCNYPerM(*tm.InputPricePerM))
			} else if tm.OutputPricePerM != nil {
				tm.PricingSummary = fmt.Sprintf("输出 %s / 百万Token", formatCatalogCNYPerM(*tm.OutputPricePerM))
			}
		}
		for i := range resp.ImageModels {
			im := &resp.ImageModels[i]
			if targetGroup != nil && !s.isYingzoManagedGroup(targetGroup) && IsMidjourneyImageModel(im.ID) {
				if mjSpec, ok := GetBuiltinImageModelSpec(im.ID); ok {
					im.PricingSummary = s.buildMidjourneyGroupPricingSummary(ctx, targetGroup, mjSpec)
					continue
				}
			}
			im.PricingSummary = s.yingzoPricingSvc.BuildImagePricingSummary(ctx, tier, im.ID, im.ImageSizes)
		}
		for i := range resp.VideoModels {
			vm := &resp.VideoModels[i]
			resSet := make(map[string]struct{})
			resList := make([]string, 0, 4)
			for _, rule := range vm.DurationResolutionMap {
				for _, r := range rule.Resolution {
					nr := NormalizeVideoResolution(r, "")
					if nr == "" {
						continue
					}
					if _, dup := resSet[nr]; !dup {
						resSet[nr] = struct{}{}
						resList = append(resList, nr)
					}
				}
			}
			vm.PricingSummary = s.yingzoPricingSvc.BuildVideoPricingSummary(ctx, tier, vm.ID, resList)
		}
		for i := range resp.AudioModels {
			am := &resp.AudioModels[i]
			am.PricingSummary = s.yingzoPricingSvc.BuildAudioPricingSummary(ctx, tier, am.ID)
		}
	}

	// 若目标分组非 yingzo 体系且未注入 YingzoPricingService，同样按分组定价填充 Midjourney V9 摘要
	if s.yingzoPricingSvc == nil && targetGroup != nil && !s.isYingzoManagedGroup(targetGroup) {
		for i := range resp.ImageModels {
			im := &resp.ImageModels[i]
			if IsMidjourneyImageModel(im.ID) {
				if mjSpec, ok := GetBuiltinImageModelSpec(im.ID); ok {
					im.PricingSummary = s.buildMidjourneyGroupPricingSummary(ctx, targetGroup, mjSpec)
				}
			}
		}
	}

	// 若目标分组启用了模型白名单，按白名单过滤对外可见的多模态模型
	if targetGroup != nil && targetGroup.ModelAllowlistEnabled() {
		filterMedia := func(in []CatalogMediaModel) []CatalogMediaModel {
			out := make([]CatalogMediaModel, 0, len(in))
			for _, m := range in {
				if targetGroup.ModelAllowlist.Allows(m.ID) {
					out = append(out, m)
				}
			}
			return out
		}
		resp.ImageModels = filterMedia(resp.ImageModels)
		resp.VideoModels = filterMedia(resp.VideoModels)
		resp.AudioModels = filterMedia(resp.AudioModels)
	}

	return resp, nil
}

// ListVideoModels 返回脱敏后的活跃视频模型目录（供 GET /v1/videos/models 使用）。
func (s *MediaTaskService) ListVideoModels(ctx context.Context) ([]CatalogMediaModel, error) {
	return s.ListVideoModelsForAPIKey(ctx, nil)
}

// ListVideoModelsForAPIKey 按 APIKey 所属分组返回活跃视频模型目录。
func (s *MediaTaskService) ListVideoModelsForAPIKey(ctx context.Context, apiKey *APIKey) ([]CatalogMediaModel, error) {
	cat, err := s.GetAppCatalogForAPIKey(ctx, apiKey)
	if err != nil {
		return nil, err
	}
	if cat.VideoModels == nil {
		return []CatalogMediaModel{}, nil
	}
	return cat.VideoModels, nil
}

// ListImageModels 返回脱敏后的活跃图片模型目录（供 GET /v1/images/models 使用）。
func (s *MediaTaskService) ListImageModels(ctx context.Context) ([]CatalogMediaModel, error) {
	return s.ListImageModelsForAPIKey(ctx, nil)
}

// ListImageModelsForAPIKey 按 APIKey 所属分组返回活跃图片模型目录（合并 media_accounts 与 accounts 承载图片模型）。
func (s *MediaTaskService) ListImageModelsForAPIKey(ctx context.Context, apiKey *APIKey) ([]CatalogMediaModel, error) {
	cat, err := s.GetAppCatalogForAPIKey(ctx, apiKey)
	if err != nil {
		return nil, err
	}
	if cat.ImageModels == nil {
		return []CatalogMediaModel{}, nil
	}
	return cat.ImageModels, nil
}

// ListAudioModels 返回脱敏后的活跃音频模型目录（供 GET /v1/audio/models 使用）。
func (s *MediaTaskService) ListAudioModels(ctx context.Context) ([]CatalogMediaModel, error) {
	return s.ListAudioModelsForAPIKey(ctx, nil)
}

// ListAudioModelsForAPIKey 按 APIKey 所属分组返回活跃音频模型目录。
func (s *MediaTaskService) ListAudioModelsForAPIKey(ctx context.Context, apiKey *APIKey) ([]CatalogMediaModel, error) {
	cat, err := s.GetAppCatalogForAPIKey(ctx, apiKey)
	if err != nil {
		return nil, err
	}
	if cat.AudioModels == nil {
		return []CatalogMediaModel{}, nil
	}
	return cat.AudioModels, nil
}

func defaultModelsForPlatform(platform string) []CatalogTextModel {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case PlatformAnthropic:
		return []CatalogTextModel{
			{ID: "claude-sonnet-4-5", Label: "Claude Sonnet 4.5", ContextWindow: 200000, MaxOutputTokens: 16384},
			{ID: "claude-opus-4-1", Label: "Claude Opus 4.1", ContextWindow: 200000, MaxOutputTokens: 16384},
		}
	case PlatformOpenAI:
		return []CatalogTextModel{
			{ID: "gpt-4o", Label: "GPT-4o", ContextWindow: 128000, MaxOutputTokens: 16384},
			{ID: "gpt-4.1", Label: "GPT-4.1", ContextWindow: 1000000, MaxOutputTokens: 32768},
		}
	case PlatformGemini, PlatformAntigravity:
		return []CatalogTextModel{
			{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro", ContextWindow: 1000000, MaxOutputTokens: 65536},
			{ID: "gemini-2.5-flash", Label: "Gemini 2.5 Flash", ContextWindow: 1000000, MaxOutputTokens: 65536},
		}
	default:
		return nil
	}
}

// Quote 计算多模态预估费用与预冻结额度。
func (s *MediaTaskService) Quote(ctx context.Context, req MediaQuoteRequest) (*MediaQuoteResponse, error) {
	modality := strings.ToLower(strings.TrimSpace(req.Modality))
	model := strings.TrimSpace(req.Model)
	if modality != MediaModalityImage && modality != MediaModalityVideo && modality != MediaModalityAudio {
		return nil, infraerrors.BadRequest("INVALID_MODALITY", "modality must be image, video, or audio")
	}
	if model == "" {
		return nil, infraerrors.BadRequest("MODEL_REQUIRED", "model is required")
	}
	gatewayGroup, _ := MediaGatewayGroupFromContext(ctx)
	if err := s.validateGatewayGroupAccess(gatewayGroup, modality, model); err != nil {
		return nil, err
	}
	if s.yingzoPricingSvc != nil && (gatewayGroup == nil || s.isYingzoManagedGroup(gatewayGroup)) && !s.yingzoPricingSvc.IsModelEnabledForModality(ctx, modality, model) {
		return nil, infraerrors.NotFound("MODEL_DISABLED", fmt.Sprintf("Model %q is currently disabled", model))
	}
	if modality == MediaModalityImage {
		if spec, ok := GetBuiltinImageModelSpec(model); ok {
			if spec.ID == ImageModelMidjourneyV9 {
				action := strings.ToLower(strings.TrimSpace(firstNonEmpty(req.Action, stringFromParams(req.Params, "action"))))
				if action == "" && strings.TrimSpace(stringFromParams(req.Params, "source_task_id")) != "" {
					action = "upscale"
				}
				isUpscale := action == "upscale"
				if isUpscale {
					if idx, hasIdx := optionalIntFromParams(req.Params, "upscale_index"); hasIdx && (idx < 1 || idx > 4) {
						return nil, infraerrors.BadRequest("INVALID_UPSCALE_INDEX", "params.upscale_index must be an integer between 1 and 4")
					}
					quote, _, _ := s.quoteMidjourneyForGroup(ctx, gatewayGroup, spec, true, 0)
					return quote, nil
				}
				sizeOrRes := firstNonEmpty(stringFromParams(req.Params, "resolution"), stringFromParams(req.Params, "size"))
				if sizeOrRes != "" && !strings.EqualFold(sizeOrRes, "1K") && !strings.EqualFold(sizeOrRes, "auto") {
					return nil, infraerrors.BadRequest("INVALID_RESOLUTION", fmt.Sprintf("resolution %q is not supported by %s initial generation (only 1K is supported)", sizeOrRes, spec.ID))
				}
				ratio := firstNonEmpty(stringFromParams(req.Params, "ratio"), stringFromParams(req.Params, "aspect_ratio"))
				if _, _, _, _, _, err := ResolveBuiltinImageResolution(spec, sizeOrRes, ratio, false); err != nil {
					if strings.HasPrefix(err.Error(), "ratio ") {
						return nil, infraerrors.BadRequest("INVALID_RATIO", err.Error())
					}
					return nil, infraerrors.BadRequest("INVALID_RESOLUTION", err.Error())
				}
				if nVal, hasN := optionalIntFromParams(req.Params, "n"); hasN && nVal != 1 {
					return nil, infraerrors.BadRequest("INVALID_IMAGE_COUNT", "n must be 1 for midjourney-v9")
				}
				refCount := intFromParams(req.InputMeta, "image_count", 0)
				quote, _, _ := s.quoteMidjourneyForGroup(ctx, gatewayGroup, spec, false, refCount)
				return quote, nil
			}
			sizeOrRes := firstNonEmpty(stringFromParams(req.Params, "resolution"), stringFromParams(req.Params, "size"))
			ratio := firstNonEmpty(stringFromParams(req.Params, "ratio"), stringFromParams(req.Params, "aspect_ratio"))
			layer, layerMaxCount, hasLayerMaxCount := ExtractImageLayerOptions(req.Params)
			if layer && !spec.SupportsLayer {
				return nil, infraerrors.BadRequest("LAYER_NOT_SUPPORTED", fmt.Sprintf("model %s does not support layer decomposition", spec.ID))
			}
			_, tierKey, _, w, h, err := ResolveBuiltinImageResolution(spec, sizeOrRes, ratio, layer)
			if err != nil {
				if strings.HasPrefix(err.Error(), "ratio ") {
					return nil, infraerrors.BadRequest("INVALID_RATIO", err.Error())
				}
				return nil, infraerrors.BadRequest("INVALID_RESOLUTION", err.Error())
			}
			if layer && hasLayerMaxCount && (layerMaxCount < SeedreamMinLayerCount || layerMaxCount > SeedreamMaxLayerCount) {
				return nil, infraerrors.BadRequest("INVALID_LAYER_MAX_COUNT", fmt.Sprintf("layer_max_count must be between %d and %d", SeedreamMinLayerCount, SeedreamMaxLayerCount))
			}
			nVal := intFromParams(req.Params, "n", 1)
			if spec.ID == ImageModelMuseImage20 && (nVal < 1 || nVal > 4) {
				return nil, infraerrors.BadRequest("INVALID_IMAGE_COUNT", "n must be between 1 and 4")
			}
			refCount := intFromParams(req.InputMeta, "image_count", 0)
			if refCount == 0 && layer {
				refCount = 1
			}
			if s.yingzoPricingSvc != nil {
				effTier := s.resolveEffectiveTierFromContext(ctx, nil)
				quote, _ := s.yingzoPricingSvc.QuoteImage(ctx, effTier, spec.ID, w, h, refCount, nVal, layer, layerMaxCount, tierKey)
				return quote, nil
			}
			rateMult, pricingOverride := 1.0, map[string]any(nil)
			if s.mediaAccountSvc != nil {
				rateMult, pricingOverride = s.mediaAccountSvc.PreviewImageAccountPricing(ctx, spec.ID, tierKey)
			}
			quote, _ := CalculateBuiltinImageQuote(spec, w, h, refCount, nVal, layer, layerMaxCount, rateMult, pricingOverride)
			return quote, nil
		}
		if s.yingzoPricingSvc != nil && (isAccountImageGenerationModel(model) || s.hasAccountImageModelConfigured(ctx, model) || (s.mediaAccountSvc != nil && s.mediaAccountSvc.HasImageModelConfigured(ctx, model)) || s.registry.Resolve(modality, model) == nil) {
			effTier := s.resolveEffectiveTierFromContext(ctx, nil)
			rawTier := resolveImageBillingTierForQuote(req.Params)
			nVal := intFromParams(req.Params, "n", 1)
			refCount := intFromParams(req.InputMeta, "image_count", 0)
			quote, _ := s.yingzoPricingSvc.QuoteImage(ctx, effTier, model, 0, 0, refCount, nVal, false, 0, rawTier)
			return quote, nil
		}
		if isAccountImageGenerationModel(model) && (s.hasAccountImageModelConfigured(ctx, model) || (s.mediaAccountSvc != nil && s.mediaAccountSvc.HasImageModelConfigured(ctx, model)) || s.registry.Resolve(modality, model) == nil) {
			return s.quoteAccountImageModel(ctx, model, req.Params), nil
		}
	}
	if modality == MediaModalityVideo {
		if spec, ok := GetBuiltinVideoModelSpec(model); ok {
			defaultRes := spec.DefaultResolution
			draftFlag, _ := optionalBoolFromParams(req.Params, "draft")
			draftTaskID := strings.TrimSpace(stringFromParams(req.Params, "draft_task_id"))
			if spec.SupportsDraftMode {
				if draftFlag {
					defaultRes = "480p"
				} else if draftTaskID != "" {
					defaultRes = "1080p"
				}
			}
			res := NormalizeVideoResolution(stringFromParams(req.Params, "resolution"), defaultRes)
			if !videoStringsContainsIgnoreCase(spec.Resolutions, res) {
				return nil, infraerrors.BadRequest("INVALID_RESOLUTION", fmt.Sprintf("resolution %q is not supported by model %s", res, spec.ID))
			}
			if spec.SupportsDraftMode {
				if draftTaskID != "" && res != "1080p" {
					return nil, infraerrors.BadRequest("INVALID_RESOLUTION", fmt.Sprintf("draft upgrade for %s only supports 1080p resolution", spec.ID))
				}
				if draftTaskID == "" && draftFlag && res != "480p" {
					return nil, infraerrors.BadRequest("INVALID_RESOLUTION", fmt.Sprintf("draft mode for %s only supports 480p resolution", spec.ID))
				}
			}
			dur := intFromParams(req.Params, "duration", 0)
			if dur <= 0 {
				dur = intFromParams(req.Params, "seconds", 0)
			}
			if dur <= 0 && draftTaskID != "" {
				dur = intFromParams(req.InputMeta, "draft_duration", 0)
				if dur <= 0 && s.repo != nil {
					if src, srcErr := s.repo.GetTaskByID(ctx, draftTaskID); srcErr == nil && src != nil {
						ledger, hasLedger := BillingLedgerContextFromContext(ctx)
						if !hasLedger || ledger.MemberUserID <= 0 || src.UserID == ledger.MemberUserID {
							dur = resolveDraftTaskDuration(src)
						}
					}
				}
			}
			videoDurs := extractVideoDurationsFromInputMeta(req.InputMeta)
			hasRefVideo := len(videoDurs) > 0 || intFromParams(req.InputMeta, "video_count", 0) > 0
			if dur <= 0 {
				if len(videoDurs) > 0 {
					dur = int(videoDurs[0] + 0.5)
				} else {
					dur = spec.DefaultDuration
				}
			}
			if s.yingzoPricingSvc != nil {
				effTier := s.resolveEffectiveTierFromContext(ctx, nil)
				quote, _ := s.yingzoPricingSvc.QuoteVideo(ctx, effTier, spec.ID, res, dur, hasRefVideo, videoDurs)
				return quote, nil
			}
			rateMult, pricingOverride := 1.0, map[string]any(nil)
			if s.mediaAccountSvc != nil {
				rateMult, pricingOverride = s.mediaAccountSvc.PreviewAccountPricing(ctx, spec.ID, res)
			}
			quote, _ := CalculateBuiltinVideoQuote(spec, res, dur, hasRefVideo, videoDurs, rateMult, pricingOverride)
			return quote, nil
		}
		if s.yingzoPricingSvc != nil && s.registry.Resolve(modality, model) == nil {
			res := NormalizeVideoResolution(stringFromParams(req.Params, "resolution"), "720p")
			dur := intFromParams(req.Params, "duration", 0)
			if dur <= 0 {
				dur = intFromParams(req.Params, "seconds", 0)
			}
			videoDurs := extractVideoDurationsFromInputMeta(req.InputMeta)
			hasRefVideo := len(videoDurs) > 0 || intFromParams(req.InputMeta, "video_count", 0) > 0
			if dur <= 0 {
				if len(videoDurs) > 0 {
					dur = int(videoDurs[0] + 0.5)
				} else {
					dur = 5
				}
			}
			effTier := s.resolveEffectiveTierFromContext(ctx, nil)
			quote, _ := s.yingzoPricingSvc.QuoteVideo(ctx, effTier, model, res, dur, hasRefVideo, videoDurs)
			return quote, nil
		}
	}
	if modality == MediaModalityAudio {
		if spec, ok := GetBuiltinAudioModelSpec(model); ok {
			scenario := ExtractAudioScenario(req.Params, MediaTaskInput{}, req.InputMeta)
			promptChars := intFromParams(req.InputMeta, "prompt_length", 0)
			if promptChars <= 0 {
				promptChars = intFromParams(req.InputMeta, "text_length", 0)
			}
			if promptChars <= 0 {
				promptChars = utf8.RuneCountInString(strings.TrimSpace(stringFromParams(req.Params, "prompt")))
			}
			videoDurs := extractVideoDurationsFromInputMeta(req.InputMeta)
			hasRefVideo := len(videoDurs) > 0 || intFromParams(req.InputMeta, "video_count", 0) > 0
			if hasVidFlag, okFlag := optionalBoolFromParams(req.Params, "has_video"); okFlag && hasVidFlag {
				hasRefVideo = true
			}
			if scenario == AudioScenarioTextReading {
				hasRefVideo = false
			}
			if s.yingzoPricingSvc != nil {
				effTier := s.resolveEffectiveTierFromContext(ctx, nil)
				quote, _ := s.yingzoPricingSvc.QuoteAudio(ctx, effTier, spec.ID, scenario, promptChars, hasRefVideo, videoDurs)
				return quote, nil
			}
			rateMult, pricingOverride := 1.0, map[string]any(nil)
			if s.mediaAccountSvc != nil {
				rateMult, pricingOverride = s.mediaAccountSvc.PreviewAudioAccountPricing(ctx, spec.ID)
			}
			quote, _ := CalculateBuiltinAudioQuote(spec, scenario, promptChars, hasRefVideo, videoDurs, rateMult, pricingOverride)
			return quote, nil
		}
		if s.yingzoPricingSvc != nil && (s.registry.Resolve(modality, model) == nil || (s.mediaAccountSvc != nil && s.mediaAccountSvc.HasAudioModelConfigured(ctx, model))) {
			scenario := ExtractAudioScenario(req.Params, MediaTaskInput{}, req.InputMeta)
			promptChars := intFromParams(req.InputMeta, "prompt_length", 0)
			if promptChars <= 0 {
				promptChars = utf8.RuneCountInString(strings.TrimSpace(stringFromParams(req.Params, "prompt")))
			}
			videoDurs := extractVideoDurationsFromInputMeta(req.InputMeta)
			hasRefVideo := len(videoDurs) > 0 || intFromParams(req.InputMeta, "video_count", 0) > 0
			if scenario == AudioScenarioTextReading {
				hasRefVideo = false
			}
			effTier := s.resolveEffectiveTierFromContext(ctx, nil)
			quote, _ := s.yingzoPricingSvc.QuoteAudio(ctx, effTier, model, scenario, promptChars, hasRefVideo, videoDurs)
			return quote, nil
		}
	}
	if p := s.registry.Resolve(modality, model); p != nil {
		return p.Quote(ctx, req)
	}
	return estimateDefaultMediaQuote(modality, model, req.Params), nil
}

func estimateDefaultMediaQuote(modality, model string, params map[string]any) *MediaQuoteResponse {
	var estimated float64
	var rule string
	switch modality {
	case MediaModalityImage:
		count := intFromParams(params, "n", 1)
		if count < 1 {
			count = 1
		}
		unit := 0.04
		if strings.Contains(strings.ToLower(stringFromParams(params, "size")), "4k") {
			unit = 0.08
		}
		estimated = QuantizeUsageBillingAmount(unit * float64(count))
		rule = fmt.Sprintf("图片按张计费：默认单价 ¥%.2f × %d 张", unit, count)
	case MediaModalityVideo:
		duration := intFromParams(params, "duration", 5)
		if duration < 1 {
			duration = 5
		}
		perSec := 1.00
		res := strings.ToLower(stringFromParams(params, "resolution"))
		resLabel := "720p"
		if strings.Contains(res, "1080") {
			perSec = 2.00
			resLabel = "1080p"
		} else if strings.Contains(res, "4k") {
			perSec = 3.60
			resLabel = "4K"
		}
		estimated = QuantizeUsageBillingAmount(perSec * float64(duration))
		rule = fmt.Sprintf("视频按秒计费（%s）：¥%.2f/秒 × %d 秒", resLabel, perSec, duration)
	case MediaModalityAudio:
		estimated = 0.05
		rule = "音频标准计费：¥0.05/次"
	}
	hold := QuantizeUsageBillingAmount(estimated)
	if hold < estimated {
		hold = estimated
	}
	return &MediaQuoteResponse{
		Currency:      "CNY",
		EstimatedCost: estimated,
		HoldAmount:    hold,
		PricingRule:   rule,
	}
}

func intFromParams(params map[string]any, key string, fallback int) int {
	if params == nil {
		return fallback
	}
	v, ok := params[key]
	if !ok || v == nil {
		return fallback
	}
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return fallback
	}
}

func stringFromParams(params map[string]any, key string) string {
	if params == nil {
		return ""
	}
	if s, ok := params[key].(string); ok {
		return s
	}
	return ""
}

func validateMediaInputKeys(input MediaTaskInput) error {
	check := func(key string) error {
		if strings.TrimSpace(key) == "" {
			return nil
		}
		if !ValidateAllowedObjectKey(key, "transit/inputs/", "transit/relay/", "transit/outputs/") {
			return infraerrors.BadRequest("INVALID_OBJECT_KEY", fmt.Sprintf("object_key %q is not in an allowed OSS prefix", key))
		}
		return nil
	}
	for _, k := range input.InputObjectKeys {
		if err := check(k); err != nil {
			return err
		}
	}
	if err := check(input.FirstFrameKey); err != nil {
		return err
	}
	if err := check(input.LastFrameKey); err != nil {
		return err
	}
	if err := check(input.MaskKey); err != nil {
		return err
	}
	for _, k := range input.VideosKeys {
		if err := check(k); err != nil {
			return err
		}
	}
	for _, k := range input.AudiosKeys {
		if err := check(k); err != nil {
			return err
		}
	}
	return nil
}

// CreateTask 原子幂等创建多模态任务：预冻结 -> 写入 PG media_tasks -> 推入 Redis 队列。
func (s *MediaTaskService) CreateTask(
	ctx context.Context,
	userID int64,
	apiKeyID *int64,
	ledger BillingLedgerContext,
	idempotencyKey string,
	req CreateMediaTaskRequest,
) (*CreateMediaTaskResponse, error) {
	if userID <= 0 {
		return nil, infraerrors.Unauthorized("UNAUTHORIZED", "authentication required")
	}
	modality := strings.ToLower(strings.TrimSpace(req.Modality))
	if modality != MediaModalityImage && modality != MediaModalityVideo && modality != MediaModalityAudio {
		return nil, infraerrors.BadRequest("INVALID_MODALITY", "modality must be image, video, or audio")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		return nil, infraerrors.BadRequest("MODEL_REQUIRED", "model is required")
	}
	gatewayGroup, _ := MediaGatewayGroupFromContext(ctx)
	if err := s.validateGatewayGroupAccess(gatewayGroup, modality, model); err != nil {
		return nil, err
	}
	if s.yingzoPricingSvc != nil && (gatewayGroup == nil || s.isYingzoManagedGroup(gatewayGroup)) && !s.yingzoPricingSvc.IsModelEnabledForModality(ctx, modality, model) {
		return nil, infraerrors.NotFound("MODEL_DISABLED", fmt.Sprintf("Model %q is currently disabled", model))
	}
	switch modality {
	case MediaModalityVideo:
		if err := ValidateUnifiedVideoRequest(req, s.allowLoopbackURLs); err != nil {
			return nil, err
		}
	case MediaModalityImage:
		if err := ValidateUnifiedImageRequest(req, s.allowLoopbackURLs); err != nil {
			return nil, err
		}
	case MediaModalityAudio:
		if err := ValidateUnifiedAudioRequest(req, s.allowLoopbackURLs); err != nil {
			return nil, err
		}
	default:
		if err := validateMediaInputKeys(req.Input); err != nil {
			return nil, err
		}
	}

	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = "generate"
	}
	taskType := ""
	if modality == MediaModalityVideo {
		taskType = ResolveTaskType(action, req.Params, req.TaskType)
	}

	// 规范化 params（保留原始参数并写入标准字段与 input_meta 供异步 Worker/结算使用）
	normParams := make(map[string]any, len(req.Params)+3)
	for k, v := range req.Params {
		normParams[k] = v
	}
	switch modality {
	case MediaModalityVideo:
		normParams["task_type"] = taskType
		builtinVideoSpec, isBuiltinVideo := GetBuiltinVideoModelSpec(model)
		if draftFlag, _ := optionalBoolFromParams(normParams, "draft"); draftFlag {
			if isBuiltinVideo && builtinVideoSpec.SupportsDraftMode {
				if NormalizeVideoResolution(stringFromParams(normParams, "resolution"), "") == "" {
					normParams["resolution"] = "480p"
				}
			} else {
				delete(normParams, "draft")
			}
		}
		if res := NormalizeVideoResolution(stringFromParams(normParams, "resolution"), ""); res != "" {
			normParams["resolution"] = res
		}
		if len(req.InputMeta) > 0 {
			normParams["_input_meta"] = req.InputMeta
		}
	case MediaModalityImage:
		if req.InputMeta == nil {
			req.InputMeta = map[string]any{}
		}
		refCount := len(collectImageReferenceKeys(req.Input))
		if intFromParams(req.InputMeta, "image_count", 0) == 0 && refCount > 0 {
			req.InputMeta["image_count"] = refCount
		}
		if len(req.InputMeta) > 0 {
			normParams["_input_meta"] = req.InputMeta
		}
	case MediaModalityAudio:
		if req.InputMeta == nil {
			req.InputMeta = map[string]any{}
		}
		promptLen := utf8.RuneCountInString(strings.TrimSpace(req.Input.Prompt))
		if promptLen > 0 && intFromParams(req.InputMeta, "prompt_length", 0) <= 0 {
			req.InputMeta["prompt_length"] = promptLen
		}
		if IsMusicAudioModel(model) {
			if norm, normErr := ExtractAndValidateSunoMusicParams(normParams, req.Input.Prompt, 0, 0, 0); normErr == nil {
				normParams["custom"] = norm.Custom
				normParams["instrumental"] = norm.Instrumental
				if norm.Style != "" {
					normParams["style"] = norm.Style
				}
				if norm.Title != "" {
					normParams["title"] = norm.Title
				}
				if norm.NegativeTags != "" {
					normParams["negative_tags"] = norm.NegativeTags
				}
				if norm.VocalGender != "" {
					normParams["vocal_gender"] = norm.VocalGender
				} else {
					delete(normParams, "vocal_gender")
				}
				if norm.HasDuration {
					normParams["duration"] = norm.Duration
				} else {
					delete(normParams, "duration")
				}
				if norm.AudioFormat != "" {
					normParams["audio_format"] = norm.AudioFormat
				}
			}
			if len(req.InputMeta) > 0 {
				normParams["_input_meta"] = req.InputMeta
			}
			break
		}
		imgCount := len(collectAudioImageKeys(req.Input))
		if intFromParams(req.InputMeta, "image_count", 0) == 0 && imgCount > 0 {
			req.InputMeta["image_count"] = imgCount
		}
		audCount := len(compactNonEmptyStrings(req.Input.AudiosKeys))
		if intFromParams(req.InputMeta, "audio_count", 0) == 0 && audCount > 0 {
			req.InputMeta["audio_count"] = audCount
		}
		vidCount := len(compactNonEmptyStrings(req.Input.VideosKeys))
		if intFromParams(req.InputMeta, "video_count", 0) == 0 && vidCount > 0 {
			req.InputMeta["video_count"] = vidCount
		}
		if IsBuiltinAudioModel(model) || extractExplicitAudioScenario(normParams) != "" {
			normParams["scenario"] = ExtractAudioScenario(normParams, req.Input, req.InputMeta)
		}
		if voiceID := ExtractAudioVoiceID(normParams); voiceID != "" {
			normParams["voice_id"] = voiceID
		}
		if len(req.InputMeta) > 0 {
			normParams["_input_meta"] = req.InputMeta
		}
	}
	req.Params = normParams

	idemKey := strings.TrimSpace(idempotencyKey)
	if idemKey == "" {
		idemKey = strings.TrimSpace(req.ClientTaskID)
	}
	if idemKey == "" {
		idemKey = "mt_idem_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	}

	// 幂等重放检查
	if s.repo != nil {
		if existing, err := s.repo.GetTaskByIdempotencyKey(ctx, userID, idemKey); err == nil && existing != nil {
			objType := publicObjectTypeForModality(existing.Modality)
			existingTaskType := ""
			if existing.Modality == MediaModalityVideo {
				existingTaskType = ResolveTaskType(existing.Action, existing.Params)
			}
			existingDraft, _ := optionalBoolFromParams(existing.Params, "draft")
			return &CreateMediaTaskResponse{
				ID:            existing.TaskID,
				TaskID:        existing.TaskID,
				Object:        objType,
				ClientTaskID:  existing.ClientTaskID,
				Modality:      existing.Modality,
				TaskType:      existingTaskType,
				Model:         existing.Model,
				Status:        NormalizePublicMediaStatus(existing.Status),
				Draft:         existingDraft,
				EstimatedCost: existing.EstimatedCost,
				HoldAmount:    existing.HoldAmount,
			}, nil
		}
	}

	// 样片转正（draft_task_id）：校验归属、同模型、7天有效期、防重复转正，并锁定源样片账号与上游任务ID
	var sourceDraftTask *MediaTaskRecord
	if modality == MediaModalityVideo {
		if draftTaskID := strings.TrimSpace(stringFromParams(req.Params, "draft_task_id")); draftTaskID != "" {
			src, draftDur, prepErr := s.prepareDraftUpgradeSource(ctx, userID, model, draftTaskID)
			if prepErr != nil {
				return nil, prepErr
			}
			sourceDraftTask = src
			req.Params["resolution"] = "1080p"
			req.Params["duration"] = draftDur
			req.Params["_locked_media_account_id"] = *src.MediaAccountID
			req.Params["_upstream_draft_task_id"] = src.UpstreamTaskID
			req.Params["_source_draft_task_id"] = src.TaskID
		}
	}

	// Midjourney V9 二阶段选图 4K 放大（action == "upscale"）：校验源四宫格归属、状态、7 天窗口及 Discord 按钮元数据，锁定原账号
	if modality == MediaModalityImage && IsMidjourneyImageModel(model) && strings.EqualFold(action, "upscale") {
		src, prepMeta, prepErr := s.prepareMidjourneyUpscaleSource(ctx, userID, model, req.Params)
		if prepErr != nil {
			return nil, prepErr
		}
		req.Params["resolution"] = "4K"
		req.Params["size"] = "4K"
		req.Params["_locked_media_account_id"] = *src.MediaAccountID
		req.Params["_mj_source_message_id"] = prepMeta.messageID
		req.Params["_mj_source_flags"] = prepMeta.flags
		req.Params["_mj_u_custom_id"] = prepMeta.uCustomID
		req.Params["_mj_source_task_id"] = src.TaskID
		req.Params["_mj_upscale_index"] = prepMeta.upscaleIndex
	}

	var taskGroupID *int64
	if gatewayGroup != nil && gatewayGroup.ID > 0 {
		gid := gatewayGroup.ID
		taskGroupID = &gid
		scope := s.resolveMediaGroupScopeForGroup(gatewayGroup)
		req.Params["_group_scope_include_unassigned"] = scope.IncludeUnassigned
	}

	quoteCtx := WithBillingLedgerContext(ctx, ledger)
	quote, err := s.Quote(quoteCtx, MediaQuoteRequest{
		Modality:  modality,
		Action:    action,
		Model:     model,
		Params:    req.Params,
		InputMeta: req.InputMeta,
	})
	if err != nil {
		return nil, err
	}
	effectiveTier := s.resolveEffectiveTierFromContext(quoteCtx, nil)
	billingMeta := map[string]any{
		"currency":       quote.Currency,
		"pricing_rule":   quote.PricingRule,
		"effective_tier": effectiveTier,
	}
	if taskGroupID != nil {
		billingMeta["group_id"] = *taskGroupID
	}
	// 若命中非 yingzo 托管分组的 Midjourney 分组按次定价，写入定价快照保障异步结算与建单预冻结 100% 一致
	if modality == MediaModalityImage && IsMidjourneyImageModel(model) && gatewayGroup != nil && !s.isYingzoManagedGroup(gatewayGroup) {
		if mjSpec, ok := GetBuiltinImageModelSpec(model); ok {
			isUpscale := strings.EqualFold(action, "upscale")
			refCount := intFromParams(req.InputMeta, "image_count", 0)
			_, _, groupPricingMeta := s.quoteMidjourneyForGroup(quoteCtx, gatewayGroup, mjSpec, isUpscale, refCount)
			for k, v := range groupPricingMeta {
				billingMeta[k] = v
			}
		}
	}

	taskIDPrefix := "mt_"
	if modality == MediaModalityVideo || modality == MediaModalityImage || modality == MediaModalityAudio {
		taskIDPrefix = "med_"
	}
	holdAmount := quote.HoldAmount
	if holdAmount <= 0 && quote.EstimatedCost > 0 {
		holdAmount = quote.EstimatedCost
	}
	taskID := taskIDPrefix + strings.ReplaceAll(uuid.NewString(), "-", "")
	hold, err := s.holdService.ReserveBalanceHold(ctx, ReserveBalanceHoldInput{
		UserID:         userID,
		Ledger:         ledger,
		BizType:        "media_task",
		BizID:          taskID,
		IdempotencyKey: "media:" + idemKey,
		HoldAmount:     holdAmount,
		TTL:            balanceHoldTTLForModality(modality),
		Metadata: map[string]any{
			"task_id":  taskID,
			"modality": modality,
			"model":    model,
		},
	})
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	providerName := ""
	if p := s.registry.Resolve(modality, model); p != nil {
		providerName = p.Name()
	}

	task := &MediaTaskRecord{
		TaskID:         taskID,
		ClientTaskID:   strings.TrimSpace(req.ClientTaskID),
		IdempotencyKey: idemKey,
		UserID:         userID,
		APIKeyID:       apiKeyID,
		GroupID:        taskGroupID,
		LedgerScope:    ledger.NormalizedScope(),
		TeamID:         ledger.TeamID,
		TeamMemberID:   ledger.TeamMemberID,
		Modality:       modality,
		Action:         action,
		Model:          model,
		ProviderName:   providerName,
		Status:         MediaTaskStatusQueued,
		Progress:       0,
		Input:          req.Input,
		Params:         req.Params,
		Outputs:        []MediaTaskOutput{},
		BillingMeta:    billingMeta,
		HoldID:         hold.HoldID,
		EstimatedCost:  quote.EstimatedCost,
		HoldAmount:     hold.HoldAmount,
		NextPollAt:     &now,
	}
	if err := s.repo.CreateTask(ctx, task); err != nil {
		// 创建任务写库失败时立即释放预冻结资金，保证资金零泄漏
		_, _ = s.holdService.ReleaseBalanceHold(ctx, hold.HoldID, BalanceHoldStatusReleased)
		return nil, err
	}
	if sourceDraftTask != nil {
		s.lockDraftUpgradeSource(ctx, sourceDraftTask, task.TaskID)
	}
	_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
		TaskID:    task.TaskID,
		EventType: "created",
		ToStatus:  MediaTaskStatusQueued,
		Message:   "media task queued",
		Payload:   map[string]any{"hold_id": hold.HoldID, "hold_amount": hold.HoldAmount},
	})
	s.recordTaskPrechargeUsage(ctx, task)
	if s.queue != nil {
		_ = s.queue.EnqueueTask(ctx, task.TaskID)
	}

	objType := publicObjectTypeForModality(modality)
	isDraft, _ := optionalBoolFromParams(task.Params, "draft")
	return &CreateMediaTaskResponse{
		ID:            task.TaskID,
		TaskID:        task.TaskID,
		Object:        objType,
		ClientTaskID:  task.ClientTaskID,
		Modality:      task.Modality,
		TaskType:      taskType,
		Model:         task.Model,
		Status:        NormalizePublicMediaStatus(task.Status),
		Draft:         isDraft,
		EstimatedCost: task.EstimatedCost,
		HoldAmount:    task.HoldAmount,
	}, nil
}

func publicObjectTypeForModality(modality string) string {
	switch strings.ToLower(strings.TrimSpace(modality)) {
	case MediaModalityVideo:
		return "video.task"
	case MediaModalityImage:
		return "image.task"
	case MediaModalityAudio:
		return "audio.task"
	default:
		return "media.task"
	}
}

// GetTask 查询单个任务并动态经下行通道签发成品 download_url。
func (s *MediaTaskService) GetTask(ctx context.Context, userID int64, taskID string) (*MediaTaskRecord, error) {
	task, err := s.repo.GetTaskByID(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return nil, err
	}
	if task == nil || task.UserID != userID {
		return nil, ErrMediaTaskNotFound
	}
	s.enrichTaskView(ctx, task)
	return task, nil
}

// ListTasks 按用户（及可选 client_task_id，支持客户端崩溃恢复找回）分页查询任务。
func (s *MediaTaskService) ListTasks(ctx context.Context, userID int64, clientTaskID string, page, pageSize int) (*MediaTaskListResponse, error) {
	return s.ListTasksByModality(ctx, userID, "", clientTaskID, page, pageSize)
}

// ListTasksByModality 按用户与可选模态分页查询任务（供 GET /v1/videos 与 GET /v1/media/tasks 共用）。
func (s *MediaTaskService) ListTasksByModality(ctx context.Context, userID int64, modality, clientTaskID string, page, pageSize int) (*MediaTaskListResponse, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	var (
		items []MediaTaskRecord
		total int64
		err   error
	)
	if strings.TrimSpace(modality) == "" {
		items, total, err = s.repo.ListTasksByUser(ctx, userID, strings.TrimSpace(clientTaskID), page, pageSize)
	} else {
		items, total, err = s.repo.ListTasksByUserAndModality(ctx, userID, strings.TrimSpace(modality), strings.TrimSpace(clientTaskID), page, pageSize)
	}
	if err != nil {
		return nil, err
	}
	for i := range items {
		s.enrichTaskView(ctx, &items[i])
	}
	return &MediaTaskListResponse{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

// GetVideoContentRedirectURL 为 GET /v1/videos/:task_id/content 生成 OSS 下行加速预签名跳转链接（零字节穿网关）。
func (s *MediaTaskService) GetVideoContentRedirectURL(ctx context.Context, userID int64, taskID string) (string, error) {
	return s.GetMediaContentRedirectURL(ctx, userID, taskID, 0)
}

// GetMediaContentRedirectURL 为视频或图片/多图层任务的指定输出下标生成 OSS 下行加速预签名跳转链接（零字节穿网关）。
func (s *MediaTaskService) GetMediaContentRedirectURL(ctx context.Context, userID int64, taskID string, index int) (string, error) {
	task, err := s.repo.GetTaskByID(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return "", err
	}
	if task == nil || task.UserID != userID {
		return "", ErrMediaTaskNotFound
	}
	if task.Status != MediaTaskStatusSucceeded {
		return "", infraerrors.Conflict("TASK_NOT_READY", "media task has not completed yet")
	}
	if len(task.Outputs) == 0 {
		return "", infraerrors.NotFound("MEDIA_OUTPUT_NOT_FOUND", "media task output is unavailable")
	}
	if index < 0 || index >= len(task.Outputs) {
		return "", infraerrors.BadRequest("INVALID_OUTPUT_INDEX", fmt.Sprintf("output index %d out of range [0, %d)", index, len(task.Outputs)))
	}
	out := task.Outputs[index]
	if out.ObjectKey != "" && s.ossService != nil && s.ossService.IsEnabled(ctx) {
		presigned, signErr := s.ossService.PresignDownlinkGet(ctx, out.ObjectKey, 0)
		if signErr != nil {
			return "", signErr
		}
		if presigned != nil && presigned.URL != "" {
			return presigned.URL, nil
		}
	}
	if out.DownloadURL != "" {
		return out.DownloadURL, nil
	}
	return "", infraerrors.NotFound("MEDIA_OUTPUT_NOT_FOUND", "media download url is unavailable")
}

// CancelTask 撤单并幂等释放预冻结额度。
func (s *MediaTaskService) CancelTask(ctx context.Context, userID int64, taskID string) (*MediaTaskRecord, error) {
	task, err := s.repo.GetTaskByID(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return nil, err
	}
	if task == nil || task.UserID != userID {
		return nil, ErrMediaTaskNotFound
	}
	if isTerminalMediaTaskStatus(task.Status) {
		s.enrichTaskView(ctx, task)
		return task, nil
	}

	if task.UpstreamTaskID != "" {
		if task.MediaAccountID != nil && *task.MediaAccountID > 0 && s.mediaAccountSvc != nil {
			switch task.Modality {
			case MediaModalityVideo:
				if _, creds, adapter, credErr := s.mediaAccountSvc.GetCredentialsByAccountID(ctx, *task.MediaAccountID); credErr == nil && adapter != nil {
					_ = adapter.Cancel(ctx, creds, task.UpstreamTaskID)
				}
			case MediaModalityImage:
				if _, creds, adapter, credErr := s.mediaAccountSvc.GetImageCredentialsByAccountID(ctx, *task.MediaAccountID); credErr == nil && adapter != nil {
					if cancelable, ok := adapter.(imageCancelableAdapter); ok {
						_ = cancelable.Cancel(ctx, creds, task.UpstreamTaskID)
					}
				}
			}
		} else if task.ProviderName != "" {
			if p := s.registry.GetByName(task.ProviderName); p != nil {
				_ = p.CancelTask(ctx, task.UpstreamTaskID)
			}
		}
	}

	fromStatus := task.Status
	now := time.Now().UTC()
	task.Status = MediaTaskStatusCancelled
	task.CompletedAt = &now
	task.NextPollAt = nil
	if err := s.repo.UpdateTaskState(ctx, task); err != nil {
		return nil, err
	}
	_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
		TaskID:     task.TaskID,
		EventType:  "cancelled",
		FromStatus: fromStatus,
		ToStatus:   MediaTaskStatusCancelled,
		Message:    "cancelled by user",
	})
	if task.HoldID != "" {
		_, _ = s.holdService.ReleaseBalanceHold(ctx, task.HoldID, BalanceHoldStatusReleased)
	}
	s.releaseDraftUpgradeLock(ctx, task)
	s.recordTaskRefundedUsage(ctx, task, MediaTaskStatusCancelled, "TASK_CANCELLED", "用户已取消任务，预扣费用已全额退还")
	s.wakeQueuedTasksForAccountRelease(ctx, task)
	s.enrichTaskView(ctx, task)
	return task, nil
}

// HandleProviderWebhook 处理异构上游供应商 Webhook 异步回调（Hybrid Webhook + 轮询状态机）。
func (s *MediaTaskService) HandleProviderWebhook(ctx context.Context, providerName, upstreamTaskID string, poll MediaProviderPollResult) error {
	task, err := s.repo.GetTaskByUpstreamID(ctx, providerName, upstreamTaskID)
	if err != nil || task == nil {
		return ErrMediaTaskNotFound
	}
	if isTerminalMediaTaskStatus(task.Status) {
		return nil
	}
	return s.applyPollResult(ctx, task, &poll)
}

// SynthesizeSpeech 处理纯 JSON POST /v1/audio/speech（TTS 结果落盘 OSS 并签发短期下载链接）。
func (s *MediaTaskService) SynthesizeSpeech(
	ctx context.Context,
	userID int64,
	apiKeyID *int64,
	ledger BillingLedgerContext,
	req AudioSpeechRequest,
) (*AudioSpeechResult, error) {
	if strings.TrimSpace(req.Input) == "" {
		return nil, infraerrors.BadRequest("INPUT_REQUIRED", "input text is required")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "tts-1"
	}
	provider := s.registry.Resolve(MediaModalityAudio, model)
	if provider == nil {
		return nil, ErrMediaProviderUnavailable
	}

	quote, err := s.Quote(ctx, MediaQuoteRequest{Modality: MediaModalityAudio, Model: model})
	if err != nil {
		return nil, err
	}
	hold, err := s.holdService.ReserveBalanceHold(ctx, ReserveBalanceHoldInput{
		UserID:         userID,
		Ledger:         ledger,
		BizType:        "audio_speech",
		BizID:          uuid.NewString(),
		IdempotencyKey: "tts:" + uuid.NewString(),
		HoldAmount:     quote.HoldAmount,
		TTL:            5 * time.Minute,
	})
	if err != nil {
		return nil, err
	}

	blob, actualCost, err := provider.SynthesizeSpeech(ctx, req)
	if err != nil {
		_, _ = s.holdService.ReleaseBalanceHold(ctx, hold.HoldID, BalanceHoldStatusReleased)
		return nil, err
	}
	if actualCost <= 0 {
		actualCost = quote.EstimatedCost
	}
	mimeType := blob.MimeType
	if mimeType == "" {
		mimeType = "audio/mpeg"
	}
	outKey := fmt.Sprintf("transit/outputs/%s/%d/tts-%s.mp3", time.Now().UTC().Format("2006/01/02"), userID, strings.ReplaceAll(uuid.NewString(), "-", ""))
	if s.ossService != nil && len(blob.Data) > 0 {
		if _, putErr := s.ossService.PutOutputObject(ctx, outKey, mimeType, blob.Data); putErr != nil {
			_, _ = s.holdService.ReleaseBalanceHold(ctx, hold.HoldID, BalanceHoldStatusReleased)
			return nil, putErr
		}
	}
	_, _ = s.holdService.SettleBalanceHold(ctx, hold.HoldID, actualCost)
	s.recordUsage(ctx, userID, apiKeyID, ledger, model, hold.BizID, MediaModalityAudio, actualCost, map[string]any{"action": "speech"})

	downloadURL := ""
	if s.ossService != nil {
		if presigned, signErr := s.ossService.PresignDownlinkGet(ctx, outKey, 0); signErr == nil && presigned != nil {
			downloadURL = presigned.URL
		}
	}
	return &AudioSpeechResult{
		ObjectKey:   outKey,
		DownloadURL: downloadURL,
		MimeType:    mimeType,
		SizeBytes:   int64(len(blob.Data)),
		ActualCost:  actualCost,
	}, nil
}

// TranscribeAudio 处理纯 JSON POST /v1/audio/transcriptions（输入仅收直传 OSS 后的 input_object_key）。
func (s *MediaTaskService) TranscribeAudio(
	ctx context.Context,
	userID int64,
	apiKeyID *int64,
	ledger BillingLedgerContext,
	req AudioTranscriptionRequest,
) (*AudioTranscriptionResult, error) {
	key := strings.TrimSpace(req.InputObjectKey)
	if !ValidateAllowedObjectKey(key, "transit/inputs/", "transit/relay/") {
		return nil, infraerrors.BadRequest("INVALID_OBJECT_KEY", "input_object_key must be a valid OSS object_key under transit/inputs/")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "whisper-1"
	}
	provider := s.registry.Resolve(MediaModalityAudio, model)
	if provider == nil {
		return nil, ErrMediaProviderUnavailable
	}
	if s.ossService == nil {
		return nil, ErrOSSNotConfigured
	}
	relayURL, err := s.ossService.PresignRelayGet(ctx, key)
	if err != nil {
		return nil, err
	}

	quote, err := s.Quote(ctx, MediaQuoteRequest{Modality: MediaModalityAudio, Model: model})
	if err != nil {
		return nil, err
	}
	hold, err := s.holdService.ReserveBalanceHold(ctx, ReserveBalanceHoldInput{
		UserID:         userID,
		Ledger:         ledger,
		BizType:        "audio_transcription",
		BizID:          uuid.NewString(),
		IdempotencyKey: "asr:" + uuid.NewString(),
		HoldAmount:     quote.HoldAmount,
		TTL:            5 * time.Minute,
	})
	if err != nil {
		return nil, err
	}

	res, err := provider.TranscribeAudio(ctx, relayURL.URL, req)
	if err != nil {
		_, _ = s.holdService.ReleaseBalanceHold(ctx, hold.HoldID, BalanceHoldStatusReleased)
		return nil, err
	}
	actualCost := res.ActualCost
	if actualCost <= 0 {
		actualCost = quote.EstimatedCost
	}
	_, _ = s.holdService.SettleBalanceHold(ctx, hold.HoldID, actualCost)
	s.recordUsage(ctx, userID, apiKeyID, ledger, model, hold.BizID, MediaModalityAudio, actualCost, map[string]any{"action": "transcription", "duration": res.Duration})
	return res, nil
}

// ProcessTaskOnce 执行单个异步媒体任务的一次状态推进（供 Worker 与单元测试直接调用）。
func (s *MediaTaskService) ProcessTaskOnce(ctx context.Context, taskID string) error {
	task, err := s.repo.GetTaskByID(ctx, taskID)
	if err != nil || task == nil {
		return err
	}
	if isTerminalMediaTaskStatus(task.Status) {
		return nil
	}

	switch task.Status {
	case MediaTaskStatusQueued:
		return s.submitQueuedTask(ctx, task)
	case MediaTaskStatusSubmitted, MediaTaskStatusRunning:
		return s.pollRunningTask(ctx, task)
	default:
		return nil
	}
}

func (s *MediaTaskService) submitQueuedTask(ctx context.Context, task *MediaTaskRecord) error {
	if task.Modality == MediaModalityVideo && s.mediaAccountSvc != nil {
		handled, err := s.submitVideoTaskViaAccountPool(ctx, task)
		if handled {
			return err
		}
	}
	if task.Modality == MediaModalityImage {
		useMediaPool := IsBuiltinImageModel(task.Model) || (s.mediaAccountSvc != nil && s.mediaAccountSvc.HasImageModelConfigured(ctx, task.Model))
		if useMediaPool && s.mediaAccountSvc != nil {
			handled, err := s.submitImageTaskViaAccountPool(ctx, task)
			if handled {
				return err
			}
		}
		if isAccountImageGenerationModel(task.Model) {
			handled, err := s.submitImageTaskViaAccountBridge(ctx, task)
			if handled {
				return err
			}
		}
	}
	if task.Modality == MediaModalityAudio && s.mediaAccountSvc != nil {
		handled, err := s.submitAudioTaskViaAccountPool(ctx, task)
		if handled {
			return err
		}
	}

	provider := s.registry.Resolve(task.Modality, task.Model)
	if provider == nil {
		return s.failTaskAndRelease(ctx, task, "MEDIA_PROVIDER_NOT_CONFIGURED", "no upstream media provider driver registered for model "+task.Model)
	}

	submitReq, err := s.buildProviderSubmitRequest(ctx, task)
	if err != nil {
		return s.failTaskAndRelease(ctx, task, "PREPARE_INPUT_FAILED", err.Error())
	}

	now := time.Now().UTC()
	task.ProviderName = provider.Name()
	task.StartedAt = &now

	res, err := provider.SubmitTask(ctx, submitReq)
	if err != nil {
		return s.failTaskAndRelease(ctx, task, "UPSTREAM_SUBMIT_FAILED", err.Error())
	}

	if res.Status == MediaTaskStatusSucceeded {
		return s.persistOutputsAndSettle(ctx, task, res.Outputs, res.ActualCost)
	}

	nextPoll := now.Add(3 * time.Second)
	from := task.Status
	task.UpstreamTaskID = res.UpstreamTaskID
	task.Status = MediaTaskStatusRunning
	if res.Status == MediaTaskStatusSubmitted {
		task.Status = MediaTaskStatusSubmitted
	}
	task.NextPollAt = &nextPoll
	if err := s.repo.UpdateTaskState(ctx, task); err != nil {
		return err
	}
	_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
		TaskID:     task.TaskID,
		EventType:  "submitted",
		FromStatus: from,
		ToStatus:   task.Status,
		Message:    "submitted to provider " + provider.Name(),
		Payload:    map[string]any{"upstream_task_id": res.UpstreamTaskID},
	})
	s.recordTaskRunningUsage(ctx, task)
	return nil
}

// submitVideoTaskViaAccountPool 从多供应商视频账号池按优先级与权重选号，遇 401/402/403/429/5xx 自动 Failover 下一候选。
// 若任务携带 _locked_media_account_id（如 Kling 4.5 样片转正必须使用同账号同 Key），则严格锁定该源账号绝不切换。
func (s *MediaTaskService) submitVideoTaskViaAccountPool(ctx context.Context, task *MediaTaskRecord) (bool, error) {
	var candidates []VideoDispatchCandidate
	if lockedAccID, hasLocked := optionalInt64FromParams(task.Params, "_locked_media_account_id"); hasLocked && lockedAccID > 0 {
		acc, creds, adapter, err := s.mediaAccountSvc.GetCredentialsByAccountID(ctx, lockedAccID)
		if err != nil || acc == nil || adapter == nil {
			return true, s.failTaskAndRelease(ctx, task, "DRAFT_ACCOUNT_UNAVAILABLE", "the original video account used for the draft task is no longer available")
		}
		if acc.Status != MediaAccountStatusActive {
			return true, s.failTaskAndRelease(ctx, task, "DRAFT_ACCOUNT_DISABLED", "the original video account used for the draft task is disabled")
		}
		upstreamModel := task.Model
		if binding, ok := findEnabledBinding(acc.SupportedModels, task.Model, "1080p"); ok && strings.TrimSpace(binding.UpstreamModel) != "" {
			upstreamModel = binding.UpstreamModel
		}
		candidates = []VideoDispatchCandidate{{
			Account:       *acc,
			Creds:         creds,
			Adapter:       adapter,
			UpstreamModel: upstreamModel,
		}}
	} else {
		res := NormalizeVideoResolution(stringFromParams(task.Params, "resolution"), "")
		var err error
		candidates, err = s.mediaAccountSvc.SelectCandidatesForGroup(ctx, task.Model, res, s.resolveTaskMediaGroupScope(ctx, task))
		if err != nil {
			return true, s.failTaskAndRelease(ctx, task, "VIDEO_DISPATCH_ERROR", "failed to schedule video generation task")
		}
	}
	if len(candidates) == 0 {
		// 若旧版 registry 注册了对应模型驱动则回退，否则明确报错并释放冻结
		if s.registry != nil && s.registry.Resolve(task.Modality, task.Model) != nil {
			return false, nil
		}
		return true, s.failTaskAndRelease(ctx, task, "VIDEO_NO_AVAILABLE_ACCOUNT", "no available video channel for model "+task.Model)
	}

	now := time.Now().UTC()
	var lastErr error
	for idx, cand := range candidates {
		jobSpec, prepErr := BuildUnifiedVideoJobSpec(ctx, s.ossService, task, cand.UpstreamModel, s.allowLoopbackURLs)
		if prepErr != nil {
			return true, s.failTaskAndRelease(ctx, task, "PREPARE_INPUT_FAILED", prepErr.Error())
		}
		submitRes, submitErr := cand.Adapter.Submit(ctx, cand.Creds, jobSpec)
		if submitErr != nil {
			lastErr = submitErr
			var upErr *UpstreamVideoError
			if errors.As(submitErr, &upErr) {
				// 仅当不是“单次能力不兼容透明切换下一渠道”时才记入账号失败状态，避免污染健康账号
				if !upErr.ShouldFailover || upErr.ShouldCooldown || upErr.HTTPStatus != http.StatusBadRequest {
					s.mediaAccountSvc.RecordSubmitFailure(ctx, cand.Account.ID, upErr)
				}
				if upErr.ShouldFailover && idx < len(candidates)-1 {
					_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
						TaskID:    task.TaskID,
						EventType: "failover",
						Message:   fmt.Sprintf("account %d (%s) returned HTTP %d, failing over to next candidate", cand.Account.ID, cand.Account.AdapterType, upErr.HTTPStatus),
						Payload: map[string]any{
							"failed_account_id": cand.Account.ID,
							"adapter_type":      cand.Account.AdapterType,
							"http_status":       upErr.HTTPStatus,
						},
					})
					continue
				}
				if !upErr.ShouldFailover {
					// 400/422 属于业务参数错误，直接失败不再盲目切换其他供应商
					return true, s.failTaskAndRelease(ctx, task, "INVALID_UPSTREAM_PARAMETERS", sanitizePublicUpstreamMessage(upErr))
				}
				continue
			}
			// 非结构化错误：记录并继续尝试下一个候选
			s.mediaAccountSvc.RecordSubmitFailure(ctx, cand.Account.ID, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadGateway,
				Code:           "UPSTREAM_ERROR",
				Message:        submitErr.Error(),
				ShouldFailover: true,
				ShouldCooldown: true,
			})
			continue
		}

		// 接单成功：锁定 media_account_id 用于后续全部轮询、下载与取消
		accID := cand.Account.ID
		from := task.Status
		task.MediaAccountID = &accID
		task.AdapterType = cand.Account.AdapterType
		task.UpstreamModel = cand.UpstreamModel
		task.ProviderName = cand.Account.AdapterType
		task.UpstreamTaskID = submitRes.UpstreamTaskID
		task.StartedAt = &now
		s.mediaAccountSvc.RecordSubmitSuccess(ctx, accID)

		if submitRes.Status == MediaTaskStatusSucceeded {
			blobs := submitRes.Outputs
			if cand.Account.ShouldForwardOutputURL() {
				if forwarded, ok := tryPrepareForwardURLOutputs(blobs, MediaModalityVideo); ok {
					blobs = forwarded
				}
			}
			actualCost := s.resolveVideoActualCost(ctx, task, &cand.Account, submitRes.Usage, 0, "")
			return true, s.persistOutputsAndSettle(ctx, task, blobs, actualCost)
		}

		nextPoll := now.Add(5 * time.Second)
		task.Status = MediaTaskStatusSubmitted
		task.NextPollAt = &nextPoll
		if err := s.repo.UpdateTaskState(ctx, task); err != nil {
			return true, err
		}
		_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
			TaskID:     task.TaskID,
			EventType:  "submitted",
			FromStatus: from,
			ToStatus:   task.Status,
			Message:    fmt.Sprintf("submitted via video account %d (%s)", accID, cand.Account.AdapterType),
			Payload: map[string]any{
				"media_account_id": accID,
				"adapter_type":     cand.Account.AdapterType,
				"upstream_model":   cand.UpstreamModel,
				"upstream_task_id": submitRes.UpstreamTaskID,
			},
		})
		s.recordTaskRunningUsage(ctx, task)
		return true, nil
	}

	errCode := "VIDEO_UPSTREAM_UNAVAILABLE"
	errMsg := "all upstream video channels are temporarily unavailable, please retry later"
	var upErr *UpstreamVideoError
	if errors.As(lastErr, &upErr) && upErr.HTTPStatus == http.StatusBadRequest {
		errCode = "INVALID_UPSTREAM_PARAMETERS"
		errMsg = sanitizePublicUpstreamMessage(upErr)
	}
	return true, s.failTaskAndRelease(ctx, task, errCode, errMsg)
}

func (s *MediaTaskService) pollRunningTask(ctx context.Context, task *MediaTaskRecord) error {
	if task.MediaAccountID != nil && *task.MediaAccountID > 0 && s.mediaAccountSvc != nil {
		if task.Modality == MediaModalityImage {
			return s.pollImageTaskViaLockedAccount(ctx, task)
		}
		if task.Modality == MediaModalityAudio {
			return s.pollAudioTaskViaLockedAccount(ctx, task)
		}
		return s.pollVideoTaskViaLockedAccount(ctx, task)
	}

	provider := s.registry.GetByName(task.ProviderName)
	if provider == nil {
		provider = s.registry.Resolve(task.Modality, task.Model)
	}
	if provider == nil {
		return s.failTaskAndRelease(ctx, task, "MEDIA_PROVIDER_NOT_CONFIGURED", "provider driver unavailable")
	}

	poll, err := provider.PollTask(ctx, task.UpstreamTaskID)
	if err != nil {
		task.RetryCount++
		nextPoll := time.Now().UTC().Add(time.Duration(minInt(30, 3+task.RetryCount*2)) * time.Second)
		task.NextPollAt = &nextPoll
		return s.repo.UpdateTaskState(ctx, task)
	}
	return s.applyPollResult(ctx, task, poll)
}

func (s *MediaTaskService) pollVideoTaskViaLockedAccount(ctx context.Context, task *MediaTaskRecord) error {
	acc, creds, adapter, err := s.mediaAccountSvc.GetCredentialsByAccountID(ctx, *task.MediaAccountID)
	if err != nil || adapter == nil {
		return s.failTaskAndRelease(ctx, task, "VIDEO_ACCOUNT_UNAVAILABLE", "assigned video channel is no longer available")
	}

	poll, err := adapter.Poll(ctx, creds, task.UpstreamTaskID, nil)
	if err != nil {
		var upErr *UpstreamVideoError
		if errors.As(err, &upErr) && !upErr.Transient && upErr.HTTPStatus >= 400 && upErr.HTTPStatus < 500 && upErr.HTTPStatus != http.StatusTooManyRequests {
			return s.failTaskAndRelease(ctx, task, "UPSTREAM_POLL_FAILED", sanitizePublicUpstreamMessage(upErr))
		}
		// 临时错误：保留原任务号，按 10s -> 30s -> 60s 退避继续轮询，绝不重提 POST
		return s.schedulePollBackoff(ctx, task, 0)
	}
	if poll == nil {
		return s.schedulePollBackoff(ctx, task, 0)
	}
	if poll.TransientRetry {
		return s.schedulePollBackoff(ctx, task, poll.RetryAfterSeconds)
	}

	switch poll.Status {
	case MediaTaskStatusSucceeded:
		// 即将下载并转存大体积成片前顺延一次冻结有效期，防止下载中途撞上超时巡检
		s.renewVideoHoldLease(ctx, task)
		blobs, dlErr := s.fetchVideoOutputsForPersistence(ctx, task, acc, creds, adapter, poll)
		if dlErr != nil {
			var upErr *UpstreamVideoError
			if errors.As(dlErr, &upErr) && upErr.Transient && task.RetryCount < 6 {
				return s.schedulePollBackoff(ctx, task, upErr.RetryAfterSeconds)
			}
			return s.failTaskAndRelease(ctx, task, "VIDEO_PERSIST_FAILED", "failed to download generated video output")
		}
		actualCost := s.resolveVideoActualCost(ctx, task, acc, poll.Usage, poll.ActualDuration, poll.ActualResolution)
		s.applyCompletedVideoDraftAndExtraMeta(task, poll)
		return s.persistOutputsAndSettle(ctx, task, blobs, actualCost)
	case MediaTaskStatusFailed:
		return s.failTaskAndRelease(ctx, task, firstNonEmpty(poll.ErrorCode, "VIDEO_GENERATION_FAILED"), sanitizePublicErrorText(poll.ErrorMessage, "video generation failed"))
	case MediaTaskStatusCancelled, MediaTaskStatusExpired:
		now := s.nowUTC()
		from := task.Status
		finalStatus := MediaTaskStatusCancelled
		eventType := "cancelled"
		errCode := "TASK_CANCELLED"
		refundMsg := "上游任务已取消，预扣费用已全额退还"
		if poll.Status == MediaTaskStatusExpired {
			finalStatus = MediaTaskStatusExpired
			eventType = "expired"
			errCode = "UPSTREAM_EXPIRED"
			refundMsg = "上游任务已超时过期，预扣费用已全额退还"
		}
		task.Status = finalStatus
		task.CompletedAt = &now
		task.NextPollAt = nil
		if err := s.repo.UpdateTaskState(ctx, task); err != nil {
			return err
		}
		_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
			TaskID:     task.TaskID,
			EventType:  eventType,
			FromStatus: from,
			ToStatus:   finalStatus,
			Message:    firstNonEmpty(poll.ErrorMessage, "upstream task "+eventType),
		})
		if task.HoldID != "" {
			holdTarget := BalanceHoldStatusReleased
			if finalStatus == MediaTaskStatusExpired {
				holdTarget = BalanceHoldStatusExpired
			}
			_, _ = s.holdService.ReleaseBalanceHold(ctx, task.HoldID, holdTarget)
		}
		s.releaseDraftUpgradeLock(ctx, task)
		s.recordTaskRefundedUsage(ctx, task, finalStatus, errCode, refundMsg)
		return nil
	default:
		nextPoll := s.nowUTC().Add(5 * time.Second)
		task.Status = MediaTaskStatusRunning
		task.RetryCount = 0
		if poll.Progress > task.Progress && poll.Progress <= 99 {
			task.Progress = poll.Progress
		}
		task.NextPollAt = &nextPoll
		s.renewVideoHoldLease(ctx, task)
		return s.repo.UpdateTaskState(ctx, task)
	}
}

func (s *MediaTaskService) schedulePollBackoff(ctx context.Context, task *MediaTaskRecord, retryAfter int) error {
	task.RetryCount++
	backoffCycle := []int{10, 30, 60}
	waitSec := backoffCycle[(task.RetryCount-1)%len(backoffCycle)]
	if retryAfter > waitSec {
		waitSec = retryAfter
	}
	nextPoll := s.nowUTC().Add(time.Duration(waitSec) * time.Second)
	task.NextPollAt = &nextPoll
	return s.repo.UpdateTaskState(ctx, task)
}

func (s *MediaTaskService) fetchVideoOutputsForPersistence(
	ctx context.Context,
	task *MediaTaskRecord,
	acc *MediaAccountRecord,
	creds VideoAccountCredentials,
	adapter VideoUpstreamAdapter,
	poll *MediaProviderPollResult,
) ([]MediaProviderOutputBlob, error) {
	if acc.ShouldForwardOutputURL() && !poll.NeedsContentDownload && len(poll.Outputs) > 0 {
		if forwarded, ok := tryPrepareForwardURLOutputs(poll.Outputs, MediaModalityVideo); ok {
			return forwarded, nil
		}
	}
	if !poll.NeedsContentDownload && len(poll.Outputs) > 0 {
		out := poll.Outputs[0]
		if len(out.Data) > 0 {
			return poll.Outputs, nil
		}
		if strings.TrimSpace(out.SourceURL) != "" {
			// 第三方 CDN 直链下载使用 10 分钟独立长超时客户端，绝不附带供应商 API Key，且强制校验 200 + video/* 或 application/octet-stream
			data, mimeType, err := downloadVideoBinary(ctx, s.videoDownloadClient(), out.SourceURL, "")
			if err == nil {
				out.Data = data
				out.MimeType = mimeType
				out.SourceURL = ""
				return []MediaProviderOutputBlob{out}, nil
			}
			// 若第三方链接下载失败且适配器支持 /content 或重查回源（如 XingAPI / MaiToken / MaiToken SDJ / MaiToken Kling / Oairegbox / NSKeven / VipPrompt），降级走带鉴权 + 跨域剥离的 DownloadContent
			if adapter.Type() == VideoAdapterXingAPI || adapter.Type() == VideoAdapterMaiToken || adapter.Type() == VideoAdapterMaiTokenSDJ || adapter.Type() == VideoAdapterMaiTokenKling || adapter.Type() == VideoAdapterOairegbox || adapter.Type() == VideoAdapterNSKeven || adapter.Type() == VideoAdapterVipPrompt {
				data2, mime2, err2 := adapter.DownloadContent(ctx, creds, task.UpstreamTaskID)
				if err2 == nil {
					return []MediaProviderOutputBlob{{
						Index:      0,
						MimeType:   mime2,
						Data:       data2,
						DurationMS: int64(poll.ActualDuration) * 1000,
					}}, nil
				}
				return nil, err2
			}
			return nil, err
		}
	}

	// 需要通过 /videos/{id}/content 下载（带 Bearer 且跨域 302 自动剥离 Authorization）
	data, mimeType, err := adapter.DownloadContent(ctx, creds, task.UpstreamTaskID)
	if err != nil {
		return nil, err
	}
	return []MediaProviderOutputBlob{{
		Index:      0,
		MimeType:   mimeType,
		Data:       data,
		DurationMS: int64(poll.ActualDuration) * 1000,
	}}, nil
}

func (s *MediaTaskService) resolveVideoActualCost(
	ctx context.Context,
	task *MediaTaskRecord,
	acc *MediaAccountRecord,
	upstreamUsage *MediaTaskUsage,
	actualDuration int,
	actualResolution string,
) float64 {
	spec, hasBuiltin := GetBuiltinVideoModelSpec(task.Model)
	defaultRes := "720p"
	defaultDur := 5
	if hasBuiltin {
		defaultRes = spec.DefaultResolution
		defaultDur = spec.DefaultDuration
	}
	res := NormalizeVideoResolution(firstNonEmpty(actualResolution, stringFromParams(task.Params, "resolution")), defaultRes)
	dur := actualDuration
	if dur <= 0 {
		dur = intFromParams(task.Params, "duration", defaultDur)
	}
	inputMeta := extractInputMetaFromParams(task.Params)
	videoDurs := extractVideoDurationsFromInputMeta(inputMeta)
	inputVideoSum := 0.0
	for _, d := range videoDurs {
		inputVideoSum += d
	}
	hasRefVideo := len(compactNonEmptyStrings(task.Input.VideosKeys)) > 0 || inputVideoSum > 0

	if s.yingzoPricingSvc != nil {
		tier := s.resolveEffectiveTierForTask(ctx, task)
		cost, finalUsage := s.yingzoPricingSvc.SettleVideoActualCost(ctx, tier, task.Model, res, dur, hasRefVideo, inputVideoSum, upstreamUsage)
		if task.BillingMeta == nil {
			task.BillingMeta = map[string]any{}
		}
		task.BillingMeta["billing_mode"] = finalUsage.BillingMode
		task.BillingMeta["currency"] = "CNY"
		task.BillingMeta["effective_tier"] = tier
		task.BillingMeta["usage"] = finalUsage
		return cost
	}
	if !hasBuiltin {
		return task.EstimatedCost
	}

	rateMult := 1.0
	var pricingOverride map[string]any
	if acc != nil {
		if acc.RateMultiplier > 0 {
			rateMult = acc.RateMultiplier
		}
		pricingOverride = acc.PricingOverride
	}

	cost, finalUsage := CalculateBuiltinVideoActualCost(spec, res, dur, hasRefVideo, inputVideoSum, upstreamUsage, rateMult, pricingOverride)
	if task.BillingMeta == nil {
		task.BillingMeta = map[string]any{}
	}
	task.BillingMeta["billing_mode"] = finalUsage.BillingMode
	task.BillingMeta["currency"] = finalUsage.Currency
	task.BillingMeta["rate_multiplier"] = rateMult
	task.BillingMeta["usage"] = finalUsage
	return cost
}

func (s *MediaTaskService) tryReserveLocalImageSlot(accountID int64, dbActive, limit int) bool {
	if limit <= 0 || accountID <= 0 {
		return true
	}
	s.imageSlotMu.Lock()
	defer s.imageSlotMu.Unlock()
	if s.imageInFlight == nil {
		s.imageInFlight = make(map[int64]int)
	}
	if dbActive+s.imageInFlight[accountID] >= limit {
		return false
	}
	s.imageInFlight[accountID]++
	return true
}

func (s *MediaTaskService) releaseLocalImageSlot(accountID int64) {
	if accountID <= 0 {
		return
	}
	s.imageSlotMu.Lock()
	defer s.imageSlotMu.Unlock()
	if cur := s.imageInFlight[accountID]; cur > 1 {
		s.imageInFlight[accountID] = cur - 1
	} else {
		delete(s.imageInFlight, accountID)
	}
}

func (s *MediaTaskService) requeueBusyImageTask(ctx context.Context, task *MediaTaskRecord, reason string) error {
	now := s.nowUTC()
	if !task.CreatedAt.IsZero() && now.Sub(task.CreatedAt) > imageQueueMaxWait {
		return s.failTaskAndRelease(ctx, task, "IMAGE_QUEUE_TIMEOUT", "image generation channels remained busy past queue timeout")
	}
	s.renewMediaHoldLease(ctx, task)
	nextPoll := now.Add(imageQueueRetryInterval)
	task.Status = MediaTaskStatusQueued
	task.MediaAccountID = nil
	task.NextPollAt = &nextPoll
	if task.BillingMeta == nil {
		task.BillingMeta = map[string]any{}
	}
	firstWaitLog := false
	if logged, ok := task.BillingMeta["_queue_wait_logged"].(bool); !ok || !logged {
		task.BillingMeta["_queue_wait_logged"] = true
		firstWaitLog = true
	}
	if err := s.repo.UpdateTaskState(ctx, task); err != nil {
		return err
	}
	if firstWaitLog {
		_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
			TaskID:     task.TaskID,
			EventType:  "queued_waiting",
			FromStatus: MediaTaskStatusQueued,
			ToStatus:   MediaTaskStatusQueued,
			Message:    reason,
		})
	}
	return nil
}

func (s *MediaTaskService) wakeQueuedTasksForAccountRelease(ctx context.Context, finished *MediaTaskRecord) {
	if s == nil || finished == nil || finished.MediaAccountID == nil || *finished.MediaAccountID <= 0 {
		return
	}
	releasedAccID := *finished.MediaAccountID
	now := s.nowUTC()
	if s.repo != nil {
		due, err := s.repo.ListDueTasks(ctx, now.Add(imageQueueRetryInterval+time.Second), 100)
		if err == nil && len(due) > 0 {
			lockedMatched := make([]MediaTaskRecord, 0, len(due))
			poolMatched := make([]MediaTaskRecord, 0, len(due))
			for _, item := range due {
				if item.TaskID == finished.TaskID || item.Status != MediaTaskStatusQueued || item.Modality != finished.Modality {
					continue
				}
				if lockedID, ok := optionalInt64FromParams(item.Params, "_locked_media_account_id"); ok && lockedID > 0 {
					if lockedID == releasedAccID {
						lockedMatched = append(lockedMatched, item)
					}
					continue
				}
				poolMatched = append(poolMatched, item)
			}
			toWake := append(lockedMatched, poolMatched...)
			if len(toWake) > 5 {
				toWake = toWake[:5]
			}
			for i := range toWake {
				t := toWake[i]
				if s.queue != nil {
					_ = s.queue.EnqueueTask(ctx, t.TaskID)
				} else {
					t.NextPollAt = &now
					_ = s.repo.UpdateTaskState(ctx, &t)
				}
			}
		}
	}
	if s.wakeCh != nil {
		select {
		case s.wakeCh <- struct{}{}:
		default:
		}
	}
}

func (s *MediaTaskService) submitImageTaskViaAccountPool(ctx context.Context, task *MediaTaskRecord) (bool, error) {
	isMJ := IsMidjourneyImageModel(task.Model)
	isUpscale := strings.EqualFold(task.Action, "upscale")

	var (
		candidates []ImageDispatchCandidate
		lockedMode bool
	)

	if lockedAccID, hasLocked := optionalInt64FromParams(task.Params, "_locked_media_account_id"); hasLocked && lockedAccID > 0 {
		lockedMode = true
		check, checkErr := s.mediaAccountSvc.CheckLockedImageAccount(ctx, lockedAccID, task.Model)
		if checkErr != nil {
			return true, s.failTaskAndRelease(ctx, task, "IMAGE_DISPATCH_ERROR", "failed to inspect locked image account")
		}
		if check.Busy {
			return true, s.requeueBusyImageTask(ctx, task, fmt.Sprintf("locked image account %d reached concurrency limit, waiting in queue", lockedAccID))
		}
		if check.Candidate == nil {
			errCode := "MIDJOURNEY_SOURCE_ACCOUNT_UNAVAILABLE"
			errMsg := "the original image account is no longer available"
			switch check.Reason {
			case "disabled", "unschedulable":
				errCode = "MIDJOURNEY_SOURCE_ACCOUNT_DISABLED"
				errMsg = "the original image account is disabled"
			case "cooldown":
				errCode = "MIDJOURNEY_SOURCE_ACCOUNT_COOLDOWN"
				errMsg = "the original image account is temporarily cooling down, please retry later"
			}
			return true, s.failTaskAndRelease(ctx, task, errCode, errMsg)
		}
		candidates = []ImageDispatchCandidate{*check.Candidate}
	} else {
		sizeOrRes := firstNonEmpty(stringFromParams(task.Params, "resolution"), stringFromParams(task.Params, "size"))
		ratio := firstNonEmpty(stringFromParams(task.Params, "ratio"), stringFromParams(task.Params, "aspect_ratio"))
		var tier string
		if builtinSpec, ok := GetBuiltinImageModelSpec(task.Model); ok {
			if isMJ {
				if isUpscale {
					tier = ""
				} else {
					tier = "1K"
				}
			} else {
				layer, _, _ := ExtractImageLayerOptions(task.Params)
				var resErr error
				_, tier, _, _, _, resErr = ResolveBuiltinImageResolution(builtinSpec, sizeOrRes, ratio, layer)
				if resErr != nil {
					return true, s.failTaskAndRelease(ctx, task, "INVALID_RESOLUTION", resErr.Error())
				}
			}
		} else {
			tier = resolveImageBillingTierForQuote(task.Params)
		}

		scope := s.resolveTaskMediaGroupScope(ctx, task)
		sel, err := s.mediaAccountSvc.SelectImageCandidatesWithStatusForGroup(ctx, task.Model, tier, scope)
		if err != nil {
			return true, s.failTaskAndRelease(ctx, task, "IMAGE_DISPATCH_ERROR", "failed to schedule image generation task")
		}
		if len(sel.Candidates) == 0 {
			// 池中存在健康启用账号但全部达到并发上限：保持 queued 自动排队等待，绝不标为失败或退单
			if sel.BusyHealthyAccounts > 0 {
				return true, s.requeueBusyImageTask(ctx, task, fmt.Sprintf("all %d healthy image accounts for %s are at concurrency limit, waiting in queue", sel.BusyHealthyAccounts, task.Model))
			}
			if s.registry != nil && s.registry.Resolve(task.Modality, task.Model) != nil {
				return false, nil
			}
			return true, s.failTaskAndRelease(ctx, task, "IMAGE_NO_AVAILABLE_ACCOUNT", "no available image channel for model "+task.Model)
		}
		candidates = sel.Candidates
	}

	now := s.nowUTC()
	var (
		lastErr              error
		localBusyCount       int
		queueFullEncountered bool
	)
	for idx, cand := range candidates {
		if !s.tryReserveLocalImageSlot(cand.Account.ID, cand.Account.ActiveTasks, cand.Account.ConcurrencyLimit) {
			localBusyCount++
			continue
		}

		jobSpec, prepErr := BuildUnifiedImageJobSpec(ctx, s.ossService, task, cand.UpstreamModel, s.allowLoopbackURLs)
		if prepErr != nil {
			s.releaseLocalImageSlot(cand.Account.ID)
			return true, s.failTaskAndRelease(ctx, task, "PREPARE_INPUT_FAILED", prepErr.Error())
		}
		submitRes, submitErr := cand.Adapter.Submit(ctx, cand.Creds, jobSpec)
		if submitErr != nil {
			s.releaseLocalImageSlot(cand.Account.ID)
			lastErr = submitErr
			var upErr *UpstreamVideoError
			if errors.As(submitErr, &upErr) {
				// MJ 上游单号队列满属于临时并发满载，不污染账号健康状态；锁号或无其他可用号时入列等待
				if strings.EqualFold(upErr.Code, "MIDJOURNEY_QUEUE_FULL") {
					queueFullEncountered = true
					if lockedMode {
						return true, s.requeueBusyImageTask(ctx, task, fmt.Sprintf("locked Midjourney account %d upstream job queue is full, waiting in queue", cand.Account.ID))
					}
					continue
				}
				// 仅当不是“单次能力不兼容透明切换下一渠道”时才记入账号失败状态，避免污染健康账号
				if !upErr.ShouldFailover || upErr.ShouldCooldown || upErr.HTTPStatus != http.StatusBadRequest {
					s.mediaAccountSvc.RecordSubmitFailure(ctx, cand.Account.ID, upErr)
				}
				if lockedMode {
					errCode := firstNonEmpty(upErr.Code, "IMAGE_UPSTREAM_UNAVAILABLE")
					if upErr.HTTPStatus == http.StatusBadRequest {
						errCode = "INVALID_UPSTREAM_PARAMETERS"
					}
					return true, s.failTaskAndRelease(ctx, task, errCode, sanitizePublicUpstreamMessage(upErr))
				}
				if upErr.ShouldFailover && idx < len(candidates)-1 {
					_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
						TaskID:    task.TaskID,
						EventType: "failover",
						Message:   fmt.Sprintf("image account %d (%s) returned HTTP %d, failing over to next candidate", cand.Account.ID, cand.Account.AdapterType, upErr.HTTPStatus),
						Payload: map[string]any{
							"failed_account_id": cand.Account.ID,
							"adapter_type":      cand.Account.AdapterType,
							"http_status":       upErr.HTTPStatus,
						},
					})
					continue
				}
				if !upErr.ShouldFailover {
					return true, s.failTaskAndRelease(ctx, task, "INVALID_UPSTREAM_PARAMETERS", sanitizePublicUpstreamMessage(upErr))
				}
				continue
			}
			s.mediaAccountSvc.RecordSubmitFailure(ctx, cand.Account.ID, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadGateway,
				Code:           "UPSTREAM_ERROR",
				Message:        submitErr.Error(),
				ShouldFailover: true,
				ShouldCooldown: true,
			})
			if lockedMode {
				return true, s.failTaskAndRelease(ctx, task, "IMAGE_UPSTREAM_UNAVAILABLE", "the original image channel failed to accept the request")
			}
			continue
		}

		// 接单成功：锁定 media_account_id 用于后续轮询、多图转存与结算
		accID := cand.Account.ID
		from := task.Status
		task.MediaAccountID = &accID
		task.AdapterType = cand.Account.AdapterType
		task.UpstreamModel = cand.UpstreamModel
		task.ProviderName = cand.Account.AdapterType
		task.UpstreamTaskID = submitRes.UpstreamTaskID
		task.StartedAt = &now
		s.mediaAccountSvc.RecordSubmitSuccess(ctx, accID)

		if submitRes.Status == MediaTaskStatusSucceeded {
			s.releaseLocalImageSlot(accID)
			blobs, dlErr := s.fetchImageOutputsForPersistence(ctx, task, &cand.Account, cand.Creds, cand.Adapter, &MediaProviderPollResult{Outputs: submitRes.Outputs})
			if dlErr != nil {
				return true, s.failTaskAndRelease(ctx, task, "IMAGE_PERSIST_FAILED", "failed to download generated image output")
			}
			s.applyCompletedMidjourneyMeta(task, &MediaProviderPollResult{BillingMeta: submitRes.BillingMeta})
			actualCost := s.resolveImageActualCost(ctx, task, &cand.Account, blobs)
			if err := s.persistOutputsAndSettle(ctx, task, blobs, actualCost); err != nil {
				return true, err
			}
			s.recordMidjourneyParentUpscaledIfNeeded(ctx, task)
			return true, nil
		}

		nextPoll := now.Add(2 * time.Second)
		task.Status = MediaTaskStatusSubmitted
		task.NextPollAt = &nextPoll
		updateErr := s.repo.UpdateTaskState(ctx, task)
		s.releaseLocalImageSlot(accID)
		if updateErr != nil {
			return true, updateErr
		}
		_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
			TaskID:     task.TaskID,
			EventType:  "submitted",
			FromStatus: from,
			ToStatus:   task.Status,
			Message:    fmt.Sprintf("submitted via image account %d (%s)", accID, cand.Account.AdapterType),
			Payload: map[string]any{
				"media_account_id": accID,
				"adapter_type":     cand.Account.AdapterType,
				"upstream_model":   cand.UpstreamModel,
				"upstream_task_id": submitRes.UpstreamTaskID,
			},
		})
		s.recordTaskRunningUsage(ctx, task)
		return true, nil
	}

	if queueFullEncountered || (localBusyCount > 0 && lastErr == nil) {
		return true, s.requeueBusyImageTask(ctx, task, fmt.Sprintf("all candidate image accounts for %s are currently busy, waiting in queue", task.Model))
	}

	errCode := "IMAGE_UPSTREAM_UNAVAILABLE"
	errMsg := "all upstream image channels are temporarily unavailable, please retry later"
	var upErr *UpstreamVideoError
	if errors.As(lastErr, &upErr) && upErr.HTTPStatus == http.StatusBadRequest {
		errCode = "INVALID_UPSTREAM_PARAMETERS"
		errMsg = sanitizePublicUpstreamMessage(upErr)
	}
	return true, s.failTaskAndRelease(ctx, task, errCode, errMsg)
}

func (s *MediaTaskService) pollImageTaskViaLockedAccount(ctx context.Context, task *MediaTaskRecord) error {
	acc, creds, adapter, err := s.mediaAccountSvc.GetImageCredentialsByAccountID(ctx, *task.MediaAccountID)
	if err != nil || adapter == nil {
		return s.failTaskAndRelease(ctx, task, "IMAGE_ACCOUNT_UNAVAILABLE", "assigned image channel is no longer available")
	}

	poll, err := adapter.Poll(ctx, creds, task.UpstreamTaskID, nil)
	if err != nil {
		var upErr *UpstreamVideoError
		if errors.As(err, &upErr) && !upErr.Transient && upErr.HTTPStatus >= 400 && upErr.HTTPStatus < 500 && upErr.HTTPStatus != http.StatusTooManyRequests {
			return s.failTaskAndRelease(ctx, task, "UPSTREAM_POLL_FAILED", sanitizePublicUpstreamMessage(upErr))
		}
		return s.schedulePollBackoff(ctx, task, 0)
	}
	if poll == nil {
		return s.schedulePollBackoff(ctx, task, 0)
	}
	if poll.TransientRetry {
		return s.schedulePollBackoff(ctx, task, poll.RetryAfterSeconds)
	}

	switch poll.Status {
	case MediaTaskStatusSucceeded:
		s.renewMediaHoldLease(ctx, task)
		blobs, dlErr := s.fetchImageOutputsForPersistence(ctx, task, acc, creds, adapter, poll)
		if dlErr != nil {
			var upErr *UpstreamVideoError
			if errors.As(dlErr, &upErr) && upErr.Transient && task.RetryCount < 6 {
				return s.schedulePollBackoff(ctx, task, upErr.RetryAfterSeconds)
			}
			return s.failTaskAndRelease(ctx, task, "IMAGE_PERSIST_FAILED", "failed to download generated image output")
		}
		s.applyCompletedMidjourneyMeta(task, poll)
		actualCost := s.resolveImageActualCost(ctx, task, acc, blobs)
		if err := s.persistOutputsAndSettle(ctx, task, blobs, actualCost); err != nil {
			return err
		}
		s.recordMidjourneyParentUpscaledIfNeeded(ctx, task)
		return nil
	case MediaTaskStatusFailed:
		if poll.CooldownAccount && task.MediaAccountID != nil && *task.MediaAccountID > 0 && s.mediaAccountSvc != nil {
			s.mediaAccountSvc.RecordSubmitFailure(ctx, *task.MediaAccountID, &UpstreamVideoError{
				HTTPStatus:        http.StatusForbidden,
				Code:              firstNonEmpty(poll.ErrorCode, "UPSTREAM_COOLDOWN"),
				Message:           firstNonEmpty(poll.CooldownReason, poll.ErrorMessage),
				RetryAfterSeconds: poll.RetryAfterSeconds,
				ShouldCooldown:    true,
			})
		}
		return s.failTaskAndRelease(ctx, task, firstNonEmpty(poll.ErrorCode, "IMAGE_GENERATION_FAILED"), sanitizePublicErrorText(poll.ErrorMessage, "image generation failed"))
	case MediaTaskStatusCancelled:
		now := s.nowUTC()
		from := task.Status
		task.Status = MediaTaskStatusCancelled
		task.CompletedAt = &now
		task.NextPollAt = nil
		if err := s.repo.UpdateTaskState(ctx, task); err != nil {
			return err
		}
		_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
			TaskID:     task.TaskID,
			EventType:  "cancelled",
			FromStatus: from,
			ToStatus:   MediaTaskStatusCancelled,
			Message:    "upstream task cancelled",
		})
		if task.HoldID != "" {
			_, _ = s.holdService.ReleaseBalanceHold(ctx, task.HoldID, BalanceHoldStatusReleased)
		}
		s.releaseDraftUpgradeLock(ctx, task)
		s.recordTaskRefundedUsage(ctx, task, MediaTaskStatusCancelled, "TASK_CANCELLED", "上游任务已取消，预扣费用已全额退还")
		s.wakeQueuedTasksForAccountRelease(ctx, task)
		return nil
	default:
		nextPoll := s.nowUTC().Add(2 * time.Second)
		task.Status = MediaTaskStatusRunning
		if poll.Progress > task.Progress && poll.Progress <= 99 {
			task.Progress = poll.Progress
		}
		task.NextPollAt = &nextPoll
		s.renewMediaHoldLease(ctx, task)
		return s.repo.UpdateTaskState(ctx, task)
	}
}

func (s *MediaTaskService) fetchImageOutputsForPersistence(
	ctx context.Context,
	task *MediaTaskRecord,
	acc *MediaAccountRecord,
	creds VideoAccountCredentials,
	adapter ImageUpstreamAdapter,
	poll *MediaProviderPollResult,
) ([]MediaProviderOutputBlob, error) {
	if acc.ShouldForwardOutputURL() && !poll.NeedsContentDownload && len(poll.Outputs) > 0 {
		if forwarded, ok := tryPrepareForwardURLOutputs(poll.Outputs, MediaModalityImage); ok {
			return forwarded, nil
		}
	}
	if !poll.NeedsContentDownload && len(poll.Outputs) > 0 {
		out := make([]MediaProviderOutputBlob, 0, len(poll.Outputs))
		for i, item := range poll.Outputs {
			blob := item
			if blob.Index == 0 && i > 0 {
				blob.Index = i
			}
			if len(blob.Data) == 0 && strings.TrimSpace(blob.SourceURL) != "" {
				// 成品图直链下载绝不附带供应商 Authorization 头，强校验 200 + image/* 或 octet-stream + 非文本错误页
				data, mimeType, decodedW, decodedH, dlErr := downloadImageBinary(ctx, s.httpClient, blob.SourceURL, "")
				if dlErr != nil {
					// 特价渠道直链下载失败时自动降级走 /v1/images/{task_id}/content
					if acc != nil && acc.AdapterType == ImageAdapterMaiTokenSeedreamEco && len(poll.Outputs) == 1 && strings.TrimSpace(task.UpstreamTaskID) != "" {
						data, mimeType, decodedW, decodedH, dlErr = adapter.DownloadContent(ctx, creds, task.UpstreamTaskID)
					}
					if dlErr != nil {
						return nil, dlErr
					}
				}
				blob.Data = data
				blob.MimeType = mimeType
				blob.SourceURL = ""
				if blob.Width <= 0 && decodedW > 0 {
					blob.Width = decodedW
				}
				if blob.Height <= 0 && decodedH > 0 {
					blob.Height = decodedH
				}
			} else if len(blob.Data) > 0 && (blob.Width <= 0 || blob.Height <= 0) {
				if w, h, _ := decodeImageDimensions(blob.Data); w > 0 && h > 0 {
					blob.Width = w
					blob.Height = h
				}
			}
			out = append(out, blob)
		}
		return out, nil
	}

	// 降级走 /v1/images/{id}/content（带 Bearer 且跨域 302 强制剥离 Authorization）
	data, mimeType, w, h, err := adapter.DownloadContent(ctx, creds, task.UpstreamTaskID)
	if err != nil {
		return nil, err
	}
	return []MediaProviderOutputBlob{{
		Index:    0,
		MimeType: mimeType,
		Data:     data,
		Width:    w,
		Height:   h,
	}}, nil
}

func (s *MediaTaskService) resolveImageActualCost(
	ctx context.Context,
	task *MediaTaskRecord,
	acc *MediaAccountRecord,
	blobs []MediaProviderOutputBlob,
) float64 {
	spec, hasBuiltin := GetBuiltinImageModelSpec(task.Model)
	if hasBuiltin && spec.ID == ImageModelMidjourneyV9 {
		isUpscale := strings.EqualFold(task.Action, "upscale")
		mjTier := "1K"
		fallbackW, fallbackH := 1024, 1024
		if isUpscale {
			mjTier = "4K"
			fallbackW, fallbackH = 4096, 4096
		}
		refCount := len(collectImageReferenceKeys(task.Input))
		tempOutputs := make([]MediaTaskOutput, 0, len(blobs))
		for _, b := range blobs {
			tempOutputs = append(tempOutputs, MediaTaskOutput{Width: b.Width, Height: b.Height})
		}
		if task.BillingMeta != nil && strings.EqualFold(strings.TrimSpace(videoAsString(task.BillingMeta["pricing_source"])), "group") {
			if settledPrice, ok := toFloat64(task.BillingMeta["group_settled_price"]); ok && settledPrice >= 0 {
				tier1KCount := 1
				if isUpscale {
					tier1KCount = 0
				}
				finalUsage := MediaTaskUsage{
					BillingMode:  ImageBillingModePerRequest,
					OutputImages: 1,
					RefImages:    refCount,
					Tier1KCount:  tier1KCount,
					Currency:     "CNY",
				}
				task.BillingMeta["billing_mode"] = finalUsage.BillingMode
				task.BillingMeta["currency"] = "CNY"
				task.BillingMeta["usage"] = finalUsage
				return QuantizeUsageBillingAmount(settledPrice)
			}
		}
		if s.yingzoPricingSvc != nil {
			tier := s.resolveEffectiveTierForTask(ctx, task)
			cost, finalUsage := s.yingzoPricingSvc.SettleImageActualCost(ctx, tier, spec.ID, refCount, tempOutputs, fallbackW, fallbackH, mjTier)
			if task.BillingMeta == nil {
				task.BillingMeta = map[string]any{}
			}
			task.BillingMeta["billing_mode"] = finalUsage.BillingMode
			task.BillingMeta["currency"] = "CNY"
			task.BillingMeta["effective_tier"] = tier
			task.BillingMeta["usage"] = finalUsage
			return cost
		}
		rateMult := 1.0
		var pricingOverride map[string]any
		if acc != nil {
			if acc.RateMultiplier > 0 {
				rateMult = acc.RateMultiplier
			}
			pricingOverride = acc.PricingOverride
		}
		quote, finalUsage := CalculateMidjourneyQuote(spec, isUpscale, rateMult, pricingOverride)
		if task.BillingMeta == nil {
			task.BillingMeta = map[string]any{}
		}
		task.BillingMeta["billing_mode"] = finalUsage.BillingMode
		task.BillingMeta["currency"] = finalUsage.Currency
		task.BillingMeta["rate_multiplier"] = rateMult
		task.BillingMeta["usage"] = finalUsage
		return quote.EstimatedCost
	}

	sizeOrRes := firstNonEmpty(stringFromParams(task.Params, "resolution"), stringFromParams(task.Params, "size"))
	ratio := firstNonEmpty(stringFromParams(task.Params, "ratio"), stringFromParams(task.Params, "aspect_ratio"))
	layer, _, _ := ExtractImageLayerOptions(task.Params)
	var fallbackW, fallbackH int
	if hasBuiltin {
		_, _, _, fallbackW, fallbackH, _ = ResolveBuiltinImageResolution(spec, sizeOrRes, ratio, layer)
	} else {
		_, _, fallbackW, fallbackH, _ = ResolveSeedreamEffectiveResolution(sizeOrRes, ratio, layer)
	}
	if fallbackW <= 0 || fallbackH <= 0 {
		fallbackW, fallbackH = 1024, 1024
	}

	refCount := len(collectImageReferenceKeys(task.Input))
	tempOutputs := make([]MediaTaskOutput, 0, len(blobs))
	for _, b := range blobs {
		tempOutputs = append(tempOutputs, MediaTaskOutput{
			Width:  b.Width,
			Height: b.Height,
		})
	}

	if s.yingzoPricingSvc != nil {
		tier := s.resolveEffectiveTierForTask(ctx, task)
		rawTierHint := resolveImageBillingTierForQuote(task.Params)
		cost, finalUsage := s.yingzoPricingSvc.SettleImageActualCost(ctx, tier, task.Model, refCount, tempOutputs, fallbackW, fallbackH, rawTierHint)
		if task.BillingMeta == nil {
			task.BillingMeta = map[string]any{}
		}
		task.BillingMeta["billing_mode"] = finalUsage.BillingMode
		task.BillingMeta["currency"] = "CNY"
		task.BillingMeta["effective_tier"] = tier
		task.BillingMeta["usage"] = finalUsage
		return cost
	}
	if !hasBuiltin {
		return task.EstimatedCost
	}

	rateMult := 1.0
	var pricingOverride map[string]any
	if acc != nil {
		if acc.RateMultiplier > 0 {
			rateMult = acc.RateMultiplier
		}
		pricingOverride = acc.PricingOverride
	}

	cost, finalUsage := CalculateBuiltinImageActualCost(spec, refCount, tempOutputs, fallbackW, fallbackH, rateMult, pricingOverride)
	if task.BillingMeta == nil {
		task.BillingMeta = map[string]any{}
	}
	task.BillingMeta["billing_mode"] = finalUsage.BillingMode
	task.BillingMeta["currency"] = finalUsage.Currency
	task.BillingMeta["rate_multiplier"] = rateMult
	task.BillingMeta["usage"] = finalUsage
	return cost
}

func (s *MediaTaskService) submitAudioTaskViaAccountPool(ctx context.Context, task *MediaTaskRecord) (bool, error) {
	candidates, err := s.mediaAccountSvc.SelectAudioCandidatesForGroup(ctx, task.Model, s.resolveTaskMediaGroupScope(ctx, task))
	if err != nil {
		return true, s.failTaskAndRelease(ctx, task, "AUDIO_DISPATCH_ERROR", "failed to schedule audio generation task")
	}
	if len(candidates) == 0 {
		if s.registry != nil && s.registry.Resolve(task.Modality, task.Model) != nil {
			return false, nil
		}
		return true, s.failTaskAndRelease(ctx, task, "AUDIO_NO_AVAILABLE_ACCOUNT", "no available audio channel for model "+task.Model)
	}

	now := time.Now().UTC()
	var lastErr error
	for idx, cand := range candidates {
		jobSpec, prepErr := BuildUnifiedAudioJobSpec(ctx, s.ossService, task, cand.UpstreamModel, s.allowLoopbackURLs)
		if prepErr != nil {
			return true, s.failTaskAndRelease(ctx, task, "PREPARE_INPUT_FAILED", prepErr.Error())
		}
		submitRes, submitErr := cand.Adapter.Submit(ctx, cand.Creds, jobSpec)
		if submitErr != nil {
			lastErr = submitErr
			var upErr *UpstreamVideoError
			if errors.As(submitErr, &upErr) {
				// 仅当不是“单次能力不兼容透明切换下一渠道”时才记入账号失败状态，避免污染健康账号
				if !upErr.ShouldFailover || upErr.ShouldCooldown || upErr.HTTPStatus != http.StatusBadRequest {
					s.mediaAccountSvc.RecordSubmitFailure(ctx, cand.Account.ID, upErr)
				}
				if upErr.ShouldFailover && idx < len(candidates)-1 {
					_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
						TaskID:    task.TaskID,
						EventType: "failover",
						Message:   fmt.Sprintf("audio account %d (%s) returned HTTP %d, failing over to next candidate", cand.Account.ID, cand.Account.AdapterType, upErr.HTTPStatus),
						Payload: map[string]any{
							"failed_account_id": cand.Account.ID,
							"adapter_type":      cand.Account.AdapterType,
							"http_status":       upErr.HTTPStatus,
						},
					})
					continue
				}
				if !upErr.ShouldFailover {
					return true, s.failTaskAndRelease(ctx, task, "INVALID_UPSTREAM_PARAMETERS", sanitizePublicUpstreamMessage(upErr))
				}
				continue
			}
			s.mediaAccountSvc.RecordSubmitFailure(ctx, cand.Account.ID, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadGateway,
				Code:           "UPSTREAM_ERROR",
				Message:        submitErr.Error(),
				ShouldFailover: true,
				ShouldCooldown: true,
			})
			continue
		}

		// 接单成功：锁定 media_account_id 用于后续轮询、音频转存与按秒精准结算
		accID := cand.Account.ID
		from := task.Status
		task.MediaAccountID = &accID
		task.AdapterType = cand.Account.AdapterType
		task.UpstreamModel = cand.UpstreamModel
		task.ProviderName = cand.Account.AdapterType
		task.UpstreamTaskID = submitRes.UpstreamTaskID
		task.StartedAt = &now
		s.mediaAccountSvc.RecordSubmitSuccess(ctx, accID)

		if submitRes.Status == MediaTaskStatusSucceeded {
			blobs, dlErr := s.fetchAudioOutputsForPersistence(ctx, task, &cand.Account, cand.Creds, cand.Adapter, &MediaProviderPollResult{Outputs: submitRes.Outputs})
			if dlErr != nil {
				return true, s.failTaskAndRelease(ctx, task, "AUDIO_PERSIST_FAILED", "failed to download generated audio output")
			}
			actualCost := s.resolveAudioActualCost(ctx, task, &cand.Account, submitRes.Usage, blobs)
			return true, s.persistOutputsAndSettle(ctx, task, blobs, actualCost)
		}

		nextPoll := now.Add(3 * time.Second)
		task.Status = MediaTaskStatusSubmitted
		task.NextPollAt = &nextPoll
		if err := s.repo.UpdateTaskState(ctx, task); err != nil {
			return true, err
		}
		_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
			TaskID:     task.TaskID,
			EventType:  "submitted",
			FromStatus: from,
			ToStatus:   task.Status,
			Message:    fmt.Sprintf("submitted via audio account %d (%s)", accID, cand.Account.AdapterType),
			Payload: map[string]any{
				"media_account_id": accID,
				"adapter_type":     cand.Account.AdapterType,
				"upstream_model":   cand.UpstreamModel,
				"upstream_task_id": submitRes.UpstreamTaskID,
			},
		})
		s.recordTaskRunningUsage(ctx, task)
		return true, nil
	}

	errCode := "AUDIO_UPSTREAM_UNAVAILABLE"
	errMsg := "all upstream audio channels are temporarily unavailable, please retry later"
	var upErr *UpstreamVideoError
	if errors.As(lastErr, &upErr) && upErr.HTTPStatus == http.StatusBadRequest {
		errCode = "INVALID_UPSTREAM_PARAMETERS"
		errMsg = sanitizePublicUpstreamMessage(upErr)
	}
	return true, s.failTaskAndRelease(ctx, task, errCode, errMsg)
}

func (s *MediaTaskService) pollAudioTaskViaLockedAccount(ctx context.Context, task *MediaTaskRecord) error {
	acc, creds, adapter, err := s.mediaAccountSvc.GetAudioCredentialsByAccountID(ctx, *task.MediaAccountID)
	if err != nil || adapter == nil {
		return s.failTaskAndRelease(ctx, task, "AUDIO_ACCOUNT_UNAVAILABLE", "assigned audio channel is no longer available")
	}

	poll, err := adapter.Poll(ctx, creds, task.UpstreamTaskID, nil)
	if err != nil {
		var upErr *UpstreamVideoError
		if errors.As(err, &upErr) && !upErr.Transient && upErr.HTTPStatus >= 400 && upErr.HTTPStatus < 500 && upErr.HTTPStatus != http.StatusTooManyRequests {
			return s.failTaskAndRelease(ctx, task, "UPSTREAM_POLL_FAILED", sanitizePublicUpstreamMessage(upErr))
		}
		return s.schedulePollBackoff(ctx, task, 0)
	}
	if poll == nil {
		return s.schedulePollBackoff(ctx, task, 0)
	}
	if poll.TransientRetry {
		return s.schedulePollBackoff(ctx, task, poll.RetryAfterSeconds)
	}

	switch poll.Status {
	case MediaTaskStatusSucceeded:
		blobs, dlErr := s.fetchAudioOutputsForPersistence(ctx, task, acc, creds, adapter, poll)
		if dlErr != nil {
			var upErr *UpstreamVideoError
			if errors.As(dlErr, &upErr) && upErr.Transient && task.RetryCount < 6 {
				return s.schedulePollBackoff(ctx, task, upErr.RetryAfterSeconds)
			}
			return s.failTaskAndRelease(ctx, task, "AUDIO_PERSIST_FAILED", "failed to download generated audio output")
		}
		actualCost := s.resolveAudioActualCost(ctx, task, acc, poll.Usage, blobs)
		return s.persistOutputsAndSettle(ctx, task, blobs, actualCost)
	case MediaTaskStatusFailed:
		return s.failTaskAndRelease(ctx, task, "AUDIO_GENERATION_FAILED", sanitizePublicErrorText(poll.ErrorMessage, "audio generation failed"))
	case MediaTaskStatusCancelled:
		now := time.Now().UTC()
		from := task.Status
		task.Status = MediaTaskStatusCancelled
		task.CompletedAt = &now
		task.NextPollAt = nil
		if err := s.repo.UpdateTaskState(ctx, task); err != nil {
			return err
		}
		_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
			TaskID:     task.TaskID,
			EventType:  "cancelled",
			FromStatus: from,
			ToStatus:   MediaTaskStatusCancelled,
			Message:    "upstream task cancelled",
		})
		if task.HoldID != "" {
			_, _ = s.holdService.ReleaseBalanceHold(ctx, task.HoldID, BalanceHoldStatusReleased)
		}
		s.releaseDraftUpgradeLock(ctx, task)
		s.recordTaskRefundedUsage(ctx, task, MediaTaskStatusCancelled, "TASK_CANCELLED", "上游任务已取消，预扣费用已全额退还")
		return nil
	default:
		nextPoll := time.Now().UTC().Add(3 * time.Second)
		task.Status = MediaTaskStatusRunning
		if poll.Progress > task.Progress && poll.Progress <= 99 {
			task.Progress = poll.Progress
		}
		task.NextPollAt = &nextPoll
		return s.repo.UpdateTaskState(ctx, task)
	}
}

func (s *MediaTaskService) fetchAudioOutputsForPersistence(
	ctx context.Context,
	task *MediaTaskRecord,
	acc *MediaAccountRecord,
	creds VideoAccountCredentials,
	adapter AudioUpstreamAdapter,
	poll *MediaProviderPollResult,
) ([]MediaProviderOutputBlob, error) {
	if acc.ShouldForwardOutputURL() && !poll.NeedsContentDownload && len(poll.Outputs) > 0 {
		if forwarded, ok := tryPrepareForwardURLOutputs(poll.Outputs, MediaModalityAudio); ok {
			return forwarded, nil
		}
	}
	if !poll.NeedsContentDownload && len(poll.Outputs) > 0 {
		out := make([]MediaProviderOutputBlob, 0, len(poll.Outputs))
		for i, item := range poll.Outputs {
			blob := item
			if blob.Index == 0 && i > 0 {
				blob.Index = i
			}
			if len(blob.Data) == 0 && strings.TrimSpace(blob.SourceURL) != "" {
				// 成品音频 CDN 直链绝不附带供应商 API Key
				data, mimeType, dlErr := downloadAudioBinary(ctx, s.httpClient, blob.SourceURL, "")
				if dlErr == nil {
					blob.Data = data
					blob.MimeType = mimeType
					blob.SourceURL = ""
					out = append(out, blob)
					continue
				}
				// 直链下载失败且为首条输出时，仅对支持 /content 端点的适配器降级走鉴权下载
				if i == 0 && adapter != nil && !strings.EqualFold(adapter.Type(), AudioAdapterAPIMart) {
					data2, mime2, err2 := adapter.DownloadContent(ctx, creds, task.UpstreamTaskID)
					if err2 == nil {
						blob.Data = data2
						blob.MimeType = mime2
						blob.SourceURL = ""
						out = append(out, blob)
						continue
					}
					var dlUpErr *UpstreamVideoError
					if errors.As(dlErr, &dlUpErr) && dlUpErr.Transient {
						return nil, dlErr
					}
					return nil, err2
				}
				return nil, dlErr
			}
			out = append(out, blob)
		}
		return out, nil
	}

	data, mimeType, err := adapter.DownloadContent(ctx, creds, task.UpstreamTaskID)
	if err != nil {
		return nil, err
	}
	var durMS int64
	if poll.Usage != nil && poll.Usage.OutputAudioDuration > 0 {
		durMS = int64(math.Round(poll.Usage.OutputAudioDuration * 1000))
	} else if poll.ActualDuration > 0 {
		durMS = int64(poll.ActualDuration) * 1000
	}
	return []MediaProviderOutputBlob{{
		Index:      0,
		MimeType:   mimeType,
		Data:       data,
		DurationMS: durMS,
	}}, nil
}

func (s *MediaTaskService) resolveAudioActualCost(
	ctx context.Context,
	task *MediaTaskRecord,
	acc *MediaAccountRecord,
	upstreamUsage *MediaTaskUsage,
	blobs []MediaProviderOutputBlob,
) float64 {
	inputMeta := extractInputMetaFromParams(task.Params)
	scenario := ExtractAudioScenario(task.Params, task.Input, inputMeta)
	hasRefVideo := len(compactNonEmptyStrings(task.Input.VideosKeys)) > 0
	if scenario == AudioScenarioTextReading {
		hasRefVideo = false
	}

	outputDur := 0.0
	if len(blobs) > 0 && blobs[0].DurationMS > 0 {
		outputDur = float64(blobs[0].DurationMS) / 1000.0
	}
	if upstreamUsage != nil && upstreamUsage.OutputAudioDuration > 0 {
		outputDur = upstreamUsage.OutputAudioDuration
	}

	promptChars := utf8.RuneCountInString(strings.TrimSpace(task.Input.Prompt))
	videoDurs := extractVideoDurationsFromInputMeta(inputMeta)
	fallbackSec := EstimateAudioDurationSeconds(scenario, promptChars, hasRefVideo, videoDurs)

	if s.yingzoPricingSvc != nil {
		tier := s.resolveEffectiveTierForTask(ctx, task)
		cost, finalUsage := s.yingzoPricingSvc.SettleAudioActualCost(ctx, tier, task.Model, hasRefVideo, outputDur, upstreamUsage, fallbackSec)
		if task.BillingMeta == nil {
			task.BillingMeta = map[string]any{}
		}
		task.BillingMeta["billing_mode"] = finalUsage.BillingMode
		task.BillingMeta["currency"] = "CNY"
		task.BillingMeta["effective_tier"] = tier
		task.BillingMeta["usage"] = finalUsage
		return cost
	}

	spec, hasBuiltin := GetBuiltinAudioModelSpec(task.Model)
	if !hasBuiltin {
		return task.EstimatedCost
	}
	rateMult := 1.0
	var pricingOverride map[string]any
	if acc != nil {
		if acc.RateMultiplier > 0 {
			rateMult = acc.RateMultiplier
		}
		pricingOverride = acc.PricingOverride
	}
	cost, finalUsage := CalculateBuiltinAudioActualCost(spec, hasRefVideo, outputDur, upstreamUsage, fallbackSec, rateMult, pricingOverride)
	if task.BillingMeta == nil {
		task.BillingMeta = map[string]any{}
	}
	task.BillingMeta["billing_mode"] = finalUsage.BillingMode
	task.BillingMeta["currency"] = finalUsage.Currency
	task.BillingMeta["rate_multiplier"] = rateMult
	task.BillingMeta["usage"] = finalUsage
	return cost
}

func sanitizePublicUpstreamMessage(upErr *UpstreamVideoError) string {
	if upErr == nil {
		return "video generation request rejected"
	}
	return sanitizePublicErrorText(upErr.Message, "video generation request rejected")
}

func sanitizePublicErrorText(raw, fallback string) string {
	msg := strings.TrimSpace(raw)
	if msg == "" {
		return fallback
	}
	lower := strings.ToLower(msg)
	// 防止把上游域名、Key、厂商名、Discord 内部凭据或代理账密泄漏给下游客户端
	for _, sensitive := range []string{"http://", "https://", "socks5://", "socks5h://", "sk-", "bearer ", "mfa.", "authorization", "discord.com/api", "nskeven", "vipprompt", "langframe", "狼帧", "apimart", "xingapi", "mai-token", "newtoken", "maitoken", "sdj分组"} {
		if strings.Contains(lower, sensitive) {
			return fallback
		}
	}
	if len(msg) > 240 {
		msg = msg[:240]
	}
	return msg
}

func (s *MediaTaskService) applyPollResult(ctx context.Context, task *MediaTaskRecord, poll *MediaProviderPollResult) error {
	if poll == nil {
		return nil
	}
	switch poll.Status {
	case MediaTaskStatusSucceeded:
		s.renewVideoHoldLease(ctx, task)
		return s.persistOutputsAndSettle(ctx, task, poll.Outputs, poll.ActualCost)
	case MediaTaskStatusFailed:
		return s.failTaskAndRelease(ctx, task, firstNonEmpty(poll.ErrorCode, "UPSTREAM_FAILED"), firstNonEmpty(poll.ErrorMessage, "upstream task failed"))
	case MediaTaskStatusCancelled, MediaTaskStatusExpired:
		now := s.nowUTC()
		from := task.Status
		finalStatus := MediaTaskStatusCancelled
		eventType := "cancelled"
		errCode := "TASK_CANCELLED"
		refundMsg := firstNonEmpty(poll.ErrorMessage, "任务已取消，预扣费用已全额退还")
		if poll.Status == MediaTaskStatusExpired {
			finalStatus = MediaTaskStatusExpired
			eventType = "expired"
			errCode = "UPSTREAM_EXPIRED"
			refundMsg = firstNonEmpty(poll.ErrorMessage, "任务已超时过期，预扣费用已全额退还")
		}
		task.Status = finalStatus
		task.CompletedAt = &now
		task.NextPollAt = nil
		if err := s.repo.UpdateTaskState(ctx, task); err != nil {
			return err
		}
		_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
			TaskID:     task.TaskID,
			EventType:  eventType,
			FromStatus: from,
			ToStatus:   finalStatus,
			Message:    poll.ErrorMessage,
		})
		if task.HoldID != "" {
			holdTarget := BalanceHoldStatusReleased
			if finalStatus == MediaTaskStatusExpired {
				holdTarget = BalanceHoldStatusExpired
			}
			_, _ = s.holdService.ReleaseBalanceHold(ctx, task.HoldID, holdTarget)
		}
		s.recordTaskRefundedUsage(ctx, task, finalStatus, errCode, refundMsg)
		return nil
	default:
		nextPoll := s.nowUTC().Add(3 * time.Second)
		task.Status = MediaTaskStatusRunning
		task.RetryCount = 0
		if poll.Progress > task.Progress && poll.Progress <= 99 {
			task.Progress = poll.Progress
		}
		task.NextPollAt = &nextPoll
		s.renewVideoHoldLease(ctx, task)
		return s.repo.UpdateTaskState(ctx, task)
	}
}

func isForwardableOutputURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	return scheme == "https" || scheme == "http"
}

func defaultMimeTypeForModality(modality string) string {
	switch strings.ToLower(strings.TrimSpace(modality)) {
	case MediaModalityVideo:
		return "video/mp4"
	case MediaModalityImage:
		return "image/png"
	case MediaModalityAudio:
		return "audio/mpeg"
	default:
		return "application/octet-stream"
	}
}

func tryPrepareForwardURLOutputs(blobs []MediaProviderOutputBlob, modality string) ([]MediaProviderOutputBlob, bool) {
	if len(blobs) == 0 {
		return nil, false
	}
	out := make([]MediaProviderOutputBlob, 0, len(blobs))
	for i, item := range blobs {
		if len(item.Data) > 0 || !isForwardableOutputURL(item.SourceURL) {
			return nil, false
		}
		blob := item
		if blob.Index == 0 && i > 0 {
			blob.Index = i
		}
		blob.SourceURL = strings.TrimSpace(blob.SourceURL)
		if strings.TrimSpace(blob.MimeType) == "" {
			blob.MimeType = defaultMimeTypeForModality(modality)
		}
		blob.ForwardDirectURL = true
		out = append(out, blob)
	}
	return out, true
}

func (s *MediaTaskService) persistOutputsAndSettle(ctx context.Context, task *MediaTaskRecord, blobs []MediaProviderOutputBlob, actualCost float64) error {
	from := task.Status
	allForwarded := len(blobs) > 0
	for _, b := range blobs {
		if !b.ForwardDirectURL || !isForwardableOutputURL(b.SourceURL) {
			allForwarded = false
			break
		}
	}
	if !allForwarded {
		task.Status = MediaTaskStatusPersisting
		_ = s.repo.UpdateTaskState(ctx, task)
	}

	outputs := make([]MediaTaskOutput, 0, len(blobs))
	for i, blob := range blobs {
		idx := blob.Index
		if idx == 0 && i > 0 {
			idx = i
		}
		if blob.ForwardDirectURL && isForwardableOutputURL(blob.SourceURL) {
			mimeType := strings.TrimSpace(blob.MimeType)
			if mimeType == "" {
				mimeType = defaultMimeTypeForModality(task.Modality)
			}
			outputs = append(outputs, MediaTaskOutput{
				Index:       idx,
				ObjectKey:   "",
				DownloadURL: strings.TrimSpace(blob.SourceURL),
				MimeType:    mimeType,
				SizeBytes:   0,
				Width:       blob.Width,
				Height:      blob.Height,
				DurationMS:  blob.DurationMS,
				Title:       strings.TrimSpace(blob.Title),
				Tags:        strings.TrimSpace(blob.Tags),
				Lyrics:      strings.TrimSpace(blob.Lyrics),
				Layer:       blob.Layer,
			})
			continue
		}
		data := blob.Data
		mimeType := strings.TrimSpace(blob.MimeType)
		if len(data) == 0 && strings.TrimSpace(blob.SourceURL) != "" {
			downloaded, detectedMime, dlErr := s.downloadUpstreamOutput(ctx, blob.SourceURL)
			if dlErr != nil {
				return s.failTaskAndRelease(ctx, task, "PERSIST_OUTPUT_FAILED", dlErr.Error())
			}
			data = downloaded
			if mimeType == "" {
				mimeType = detectedMime
			}
		}
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		sum := sha256.Sum256(data)
		shaHex := hex.EncodeToString(sum[:])
		ext := outputExtForMime(mimeType)
		outKey := fmt.Sprintf("transit/outputs/%s/%d/%s-%d%s", time.Now().UTC().Format("2006/01/02"), task.UserID, task.TaskID, idx, ext)
		if s.ossService != nil && s.ossService.IsEnabled(ctx) && len(data) > 0 {
			if _, err := s.ossService.PutOutputObject(ctx, outKey, mimeType, data); err != nil {
				return s.failTaskAndRelease(ctx, task, "OSS_PUT_OUTPUT_FAILED", err.Error())
			}
		}
		outputs = append(outputs, MediaTaskOutput{
			Index:      idx,
			ObjectKey:  outKey,
			MimeType:   mimeType,
			SizeBytes:  int64(len(data)),
			SHA256:     shaHex,
			Width:      blob.Width,
			Height:     blob.Height,
			DurationMS: blob.DurationMS,
			Title:      strings.TrimSpace(blob.Title),
			Tags:       strings.TrimSpace(blob.Tags),
			Lyrics:     strings.TrimSpace(blob.Lyrics),
			Layer:      blob.Layer,
		})
	}

	if musicMeta := BuildPublicMusicMeta(task.Modality, task.Model, outputs, nil); musicMeta != nil {
		if task.BillingMeta == nil {
			task.BillingMeta = map[string]any{}
		}
		task.BillingMeta["music"] = musicMeta
	}

	if actualCost <= 0 {
		actualCost = task.EstimatedCost
	}
	actualCost = QuantizeUsageBillingAmount(actualCost)

	now := time.Now().UTC()
	task.Status = MediaTaskStatusSucceeded
	task.Progress = 100
	task.Outputs = outputs
	task.ActualCost = actualCost
	task.CompletedAt = &now
	task.NextPollAt = nil
	if err := s.repo.UpdateTaskState(ctx, task); err != nil {
		return err
	}
	storageMode := MediaOutputStorageRuleFollowGlobal
	if allForwarded {
		storageMode = MediaOutputStorageRuleForwardURL
	}
	_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
		TaskID:     task.TaskID,
		EventType:  "succeeded",
		FromStatus: from,
		ToStatus:   MediaTaskStatusSucceeded,
		Message:    "task succeeded and outputs persisted",
		Payload: map[string]any{
			"actual_cost":         actualCost,
			"output_count":        len(outputs),
			"output_storage_rule": storageMode,
		},
	})

	if task.HoldID != "" {
		_, _ = s.holdService.SettleBalanceHold(ctx, task.HoldID, actualCost)
	}

	s.recordTaskSettledUsage(ctx, task, actualCost)
	s.wakeQueuedTasksForAccountRelease(ctx, task)
	return nil
}

func outputExtForMime(mimeType string) string {
	m := strings.ToLower(strings.TrimSpace(mimeType))
	switch {
	case strings.HasPrefix(m, "video/mp4"):
		return ".mp4"
	case strings.HasPrefix(m, "video/webm"):
		return ".webm"
	case strings.HasPrefix(m, "video/quicktime"):
		return ".mov"
	case strings.HasPrefix(m, "image/png"):
		return ".png"
	case strings.HasPrefix(m, "image/jpeg"):
		return ".jpg"
	case strings.HasPrefix(m, "image/webp"):
		return ".webp"
	case strings.HasPrefix(m, "audio/mpeg"):
		return ".mp3"
	case strings.HasPrefix(m, "audio/wav"):
		return ".wav"
	case strings.HasPrefix(m, "audio/ogg"):
		return ".ogg"
	case strings.HasPrefix(m, "audio/flac"):
		return ".flac"
	case strings.HasPrefix(m, "audio/aac"):
		return ".aac"
	case strings.HasPrefix(m, "audio/mp4"):
		return ".m4a"
	case strings.HasPrefix(m, "audio/webm"):
		return ".webm"
	default:
		return ""
	}
}

func (s *MediaTaskService) failTaskAndRelease(ctx context.Context, task *MediaTaskRecord, errCode, errMsg string) error {
	from := task.Status
	now := time.Now().UTC()
	task.Status = MediaTaskStatusFailed
	task.ErrorCode = errCode
	task.ErrorMessage = errMsg
	task.CompletedAt = &now
	task.NextPollAt = nil
	if err := s.repo.UpdateTaskState(ctx, task); err != nil {
		return err
	}
	_ = s.repo.AppendEvent(ctx, MediaTaskEventRecord{
		TaskID:     task.TaskID,
		EventType:  "failed",
		FromStatus: from,
		ToStatus:   MediaTaskStatusFailed,
		Message:    errMsg,
		Payload:    map[string]any{"error_code": errCode},
	})
	if task.HoldID != "" {
		_, _ = s.holdService.ReleaseBalanceHold(ctx, task.HoldID, BalanceHoldStatusReleased)
	}
	s.releaseDraftUpgradeLock(ctx, task)
	s.recordTaskRefundedUsage(ctx, task, MediaTaskStatusFailed, errCode, errMsg)
	s.wakeQueuedTasksForAccountRelease(ctx, task)
	return nil
}

func resolveDraftTaskDuration(src *MediaTaskRecord) int {
	if src == nil {
		return 0
	}
	if dm := ExtractDraftMetaFromBillingMeta(src.BillingMeta); dm != nil && dm.DurationSeconds > 0 {
		return dm.DurationSeconds
	}
	if u := ExtractUsageFromBillingMeta(src.BillingMeta); u != nil {
		if u.DurationSeconds > 0 {
			return u.DurationSeconds
		}
		if u.BillingSeconds > 0 {
			return u.BillingSeconds
		}
	}
	if len(src.Outputs) > 0 && src.Outputs[0].DurationMS > 0 {
		if sec := int((src.Outputs[0].DurationMS + 500) / 1000); sec > 0 {
			return sec
		}
	}
	return intFromParams(src.Params, "duration", 5)
}

func (s *MediaTaskService) prepareDraftUpgradeSource(ctx context.Context, userID int64, targetModel, draftTaskID string) (*MediaTaskRecord, int, error) {
	if s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("MEDIA_TASK_REPO_UNAVAILABLE", "media task repository is unavailable")
	}
	src, err := s.repo.GetTaskByID(ctx, draftTaskID)
	if err != nil {
		return nil, 0, err
	}
	if src == nil || src.UserID != userID {
		return nil, 0, infraerrors.BadRequest("DRAFT_TASK_NOT_FOUND", "draft task not found or does not belong to current user")
	}
	if src.Modality != MediaModalityVideo {
		return nil, 0, infraerrors.BadRequest("DRAFT_TASK_INVALID", "source task is not a video draft task")
	}
	targetSpec, hasTarget := GetBuiltinVideoModelSpec(targetModel)
	srcSpec, hasSrc := GetBuiltinVideoModelSpec(src.Model)
	if !hasTarget || !hasSrc || targetSpec.ID != srcSpec.ID {
		return nil, 0, infraerrors.BadRequest("DRAFT_MODEL_MISMATCH", fmt.Sprintf("draft upgrade model %q must match source draft model %q", targetModel, src.Model))
	}
	if src.Status != MediaTaskStatusSucceeded {
		return nil, 0, infraerrors.BadRequest("DRAFT_TASK_NOT_READY", "source draft task has not completed yet")
	}
	srcIsDraft, _ := optionalBoolFromParams(src.Params, "draft")
	srcDraftMeta := ExtractDraftMetaFromBillingMeta(src.BillingMeta)
	if !srcIsDraft && (srcDraftMeta == nil || !srcDraftMeta.IsDraft) {
		return nil, 0, infraerrors.BadRequest("DRAFT_TASK_INVALID", "source task is not a draft video")
	}
	if src.MediaAccountID == nil || *src.MediaAccountID <= 0 || strings.TrimSpace(src.UpstreamTaskID) == "" {
		return nil, 0, infraerrors.BadRequest("DRAFT_SOURCE_UNAVAILABLE", "source draft task is missing upstream channel binding")
	}
	if srcDraftMeta != nil && srcDraftMeta.UpgradedTaskID != "" {
		return nil, 0, infraerrors.Conflict("DRAFT_TASK_ALREADY_UPGRADED", "this draft task has already been upgraded to 1080p")
	}
	// 校验 7 天有效期
	var expiresAt time.Time
	if srcDraftMeta != nil && srcDraftMeta.UpgradeExpiresAt != "" {
		if parsed, parseErr := time.Parse(time.RFC3339, srcDraftMeta.UpgradeExpiresAt); parseErr == nil {
			expiresAt = parsed
		}
	}
	if expiresAt.IsZero() && src.CompletedAt != nil {
		expiresAt = src.CompletedAt.UTC().Add(klingDraftUpgradeTTL)
	}
	if !expiresAt.IsZero() && time.Now().UTC().After(expiresAt) {
		return nil, 0, infraerrors.BadRequest("DRAFT_TASK_EXPIRED", "draft task has exceeded the 7-day upgrade window")
	}

	dur := resolveDraftTaskDuration(src)
	if dur < targetSpec.MinDuration || dur > targetSpec.MaxDuration {
		dur = targetSpec.DefaultDuration
	}
	return src, dur, nil
}

func (s *MediaTaskService) lockDraftUpgradeSource(ctx context.Context, src *MediaTaskRecord, upgradeTaskID string) {
	if s.repo == nil || src == nil || upgradeTaskID == "" {
		return
	}
	if src.BillingMeta == nil {
		src.BillingMeta = map[string]any{}
	}
	dm := ExtractDraftMetaFromBillingMeta(src.BillingMeta)
	if dm == nil {
		expiresAt := ""
		if src.CompletedAt != nil {
			expiresAt = src.CompletedAt.UTC().Add(klingDraftUpgradeTTL).Format(time.RFC3339)
		}
		dm = &MediaTaskDraftMeta{
			IsDraft:           true,
			UpgradeResolution: "1080p",
			UpgradeExpiresAt:  expiresAt,
			DurationSeconds:   resolveDraftTaskDuration(src),
			Ratio:             stringFromParams(src.Params, "ratio"),
		}
	}
	dm.CanUpgrade = false
	dm.UpgradedTaskID = upgradeTaskID
	src.BillingMeta["draft"] = dm
	_ = s.repo.UpdateTaskState(ctx, src)
}

func (s *MediaTaskService) releaseDraftUpgradeLock(ctx context.Context, upgradeTask *MediaTaskRecord) {
	if s.repo == nil || upgradeTask == nil {
		return
	}
	srcTaskID := strings.TrimSpace(stringFromParams(upgradeTask.Params, "_source_draft_task_id"))
	if srcTaskID == "" {
		return
	}
	src, err := s.repo.GetTaskByID(ctx, srcTaskID)
	if err != nil || src == nil {
		return
	}
	dm := ExtractDraftMetaFromBillingMeta(src.BillingMeta)
	if dm == nil || dm.UpgradedTaskID != upgradeTask.TaskID {
		return
	}
	dm.UpgradedTaskID = ""
	canUpgrade := true
	if dm.UpgradeExpiresAt != "" {
		if exp, parseErr := time.Parse(time.RFC3339, dm.UpgradeExpiresAt); parseErr == nil && time.Now().UTC().After(exp) {
			canUpgrade = false
		}
	}
	dm.CanUpgrade = canUpgrade
	if src.BillingMeta == nil {
		src.BillingMeta = map[string]any{}
	}
	src.BillingMeta["draft"] = dm
	_ = s.repo.UpdateTaskState(ctx, src)
}

func (s *MediaTaskService) applyCompletedVideoDraftAndExtraMeta(task *MediaTaskRecord, poll *MediaProviderPollResult) {
	if task == nil {
		return
	}
	if task.BillingMeta == nil {
		task.BillingMeta = map[string]any{}
	}
	if poll != nil && strings.TrimSpace(poll.LastFrameURL) != "" {
		task.BillingMeta["last_frame_url"] = strings.TrimSpace(poll.LastFrameURL)
	}
	if srcDraftID := strings.TrimSpace(stringFromParams(task.Params, "_source_draft_task_id")); srcDraftID != "" {
		task.BillingMeta["draft"] = &MediaTaskDraftMeta{
			IsDraft:           false,
			CanUpgrade:        false,
			SourceDraftTaskID: srcDraftID,
		}
		return
	}
	if spec, ok := GetBuiltinVideoModelSpec(task.Model); ok && !spec.SupportsDraftMode {
		delete(task.BillingMeta, "draft")
		return
	}
	isDraft, _ := optionalBoolFromParams(task.Params, "draft")
	if !isDraft && (poll == nil || poll.Draft == nil || !poll.Draft.IsDraft) {
		return
	}
	var dm MediaTaskDraftMeta
	if poll != nil && poll.Draft != nil {
		dm = *poll.Draft
	} else {
		dm = MediaTaskDraftMeta{
			IsDraft:           true,
			CanUpgrade:        true,
			UpgradeResolution: "1080p",
			UpgradeExpiresAt:  time.Now().UTC().Add(klingDraftUpgradeTTL).Format(time.RFC3339),
		}
	}
	if dm.UpgradeResolution == "" {
		dm.UpgradeResolution = "1080p"
	}
	if dm.UpgradeExpiresAt == "" {
		dm.UpgradeExpiresAt = time.Now().UTC().Add(klingDraftUpgradeTTL).Format(time.RFC3339)
	}
	if dm.DurationSeconds <= 0 {
		if poll != nil && poll.ActualDuration > 0 {
			dm.DurationSeconds = poll.ActualDuration
		} else {
			dm.DurationSeconds = resolveDraftTaskDuration(task)
		}
	}
	if dm.Ratio == "" {
		if poll != nil && poll.ActualRatio != "" {
			dm.Ratio = poll.ActualRatio
		} else {
			dm.Ratio = stringFromParams(task.Params, "ratio")
		}
	}
	task.BillingMeta["draft"] = &dm
}

type midjourneyUpscalePrepMeta struct {
	messageID    string
	flags        int
	uCustomID    string
	upscaleIndex int
}

// prepareMidjourneyUpscaleSource 校验二阶段 4K 选图放大请求的源四宫格任务与 Discord 按钮元数据（不锁死重复放大，支持多次选不同象限）。
func (s *MediaTaskService) prepareMidjourneyUpscaleSource(
	ctx context.Context,
	userID int64,
	targetModel string,
	params map[string]any,
) (*MediaTaskRecord, midjourneyUpscalePrepMeta, error) {
	if s.repo == nil {
		return nil, midjourneyUpscalePrepMeta{}, infraerrors.ServiceUnavailable("MEDIA_TASK_REPO_UNAVAILABLE", "media task repository is unavailable")
	}
	sourceTaskID := strings.TrimSpace(stringFromParams(params, "source_task_id"))
	if sourceTaskID == "" {
		return nil, midjourneyUpscalePrepMeta{}, infraerrors.BadRequest("SOURCE_TASK_ID_REQUIRED", "params.source_task_id is required for upscale action")
	}
	upscaleIdx, hasIdx := optionalIntFromParams(params, "upscale_index")
	if !hasIdx || upscaleIdx < 1 || upscaleIdx > 4 {
		return nil, midjourneyUpscalePrepMeta{}, infraerrors.BadRequest("INVALID_UPSCALE_INDEX", "params.upscale_index must be an integer between 1 and 4")
	}

	src, err := s.repo.GetTaskByID(ctx, sourceTaskID)
	if err != nil {
		return nil, midjourneyUpscalePrepMeta{}, err
	}
	if src == nil || src.UserID != userID {
		return nil, midjourneyUpscalePrepMeta{}, infraerrors.BadRequest("MIDJOURNEY_SOURCE_TASK_NOT_FOUND", "source Midjourney task not found or does not belong to current user")
	}
	if src.Modality != MediaModalityImage || !IsMidjourneyImageModel(src.Model) || !IsMidjourneyImageModel(targetModel) {
		return nil, midjourneyUpscalePrepMeta{}, infraerrors.BadRequest("MIDJOURNEY_SOURCE_MODEL_MISMATCH", "source task must be a midjourney-v9 image task")
	}
	if src.Status != MediaTaskStatusSucceeded {
		return nil, midjourneyUpscalePrepMeta{}, infraerrors.BadRequest("MIDJOURNEY_SOURCE_NOT_READY", "source Midjourney grid task has not completed yet")
	}
	if strings.EqualFold(strings.TrimSpace(src.Action), "upscale") {
		return nil, midjourneyUpscalePrepMeta{}, infraerrors.BadRequest("MIDJOURNEY_SOURCE_NOT_GRID", "cannot upscale an already upscaled image task")
	}
	if src.MediaAccountID == nil || *src.MediaAccountID <= 0 {
		return nil, midjourneyUpscalePrepMeta{}, infraerrors.BadRequest("MIDJOURNEY_SOURCE_UNAVAILABLE", "source Midjourney task is missing account binding")
	}

	// 自建分组隔离安全校验：若当前请求绑定非 yingzo 分组且与源任务分组不同，要求源账号也显式绑定了当前分组，防止跨分组越权借用专属账号
	if gatewayGroup, ok := MediaGatewayGroupFromContext(ctx); ok && gatewayGroup != nil && !s.isYingzoManagedGroup(gatewayGroup) {
		sameGroup := src.GroupID != nil && *src.GroupID == gatewayGroup.ID
		if !sameGroup {
			allowed := false
			if s.mediaAccountSvc != nil {
				if acc, _, _, accErr := s.mediaAccountSvc.GetImageCredentialsByAccountID(ctx, *src.MediaAccountID); accErr == nil && acc != nil {
					allowed = MediaAccountHasGroupID(*acc, gatewayGroup.ID)
				}
			}
			if !allowed {
				return nil, midjourneyUpscalePrepMeta{}, infraerrors.Forbidden("MIDJOURNEY_SOURCE_GROUP_MISMATCH", "source Midjourney grid task does not belong to current API key group")
			}
		}
	}

	// 校验 7 天选图放大有效期
	var expiresAt time.Time
	if mjMeta := ExtractMidjourneyMetaFromBillingMeta(src.BillingMeta); mjMeta != nil && mjMeta.ExpiresAt != "" {
		if parsed, parseErr := time.Parse(time.RFC3339, mjMeta.ExpiresAt); parseErr == nil {
			expiresAt = parsed
		}
	}
	if expiresAt.IsZero() && src.CompletedAt != nil {
		expiresAt = src.CompletedAt.UTC().Add(midjourneyUpscaleTTL)
	}
	if !expiresAt.IsZero() && s.nowUTC().After(expiresAt) {
		return nil, midjourneyUpscalePrepMeta{}, infraerrors.BadRequest("MIDJOURNEY_GRID_EXPIRED", "source Midjourney grid task has exceeded the 7-day upscale window")
	}

	// 从持久化内部 billing_meta 提取 Discord message_id、flags 与目标象限 U 按钮 custom_id
	msgID, flags, uCustomID := extractMidjourneyInternalButton(src.BillingMeta, upscaleIdx)
	if msgID == "" || uCustomID == "" {
		return nil, midjourneyUpscalePrepMeta{}, infraerrors.BadRequest("MIDJOURNEY_SOURCE_METADATA_MISSING", fmt.Sprintf("source Midjourney task is missing upscale button metadata for index %d", upscaleIdx))
	}
	return src, midjourneyUpscalePrepMeta{
		messageID:    msgID,
		flags:        flags,
		uCustomID:    uCustomID,
		upscaleIndex: upscaleIdx,
	}, nil
}

func extractMidjourneyInternalButton(billingMeta map[string]any, upscaleIdx int) (messageID string, flags int, uCustomID string) {
	if len(billingMeta) == 0 {
		return "", 0, ""
	}
	internal := videoAsMap(billingMeta["_mj_internal"])
	if len(internal) == 0 {
		// 兼容扁平存储
		internal = billingMeta
	}
	messageID = strings.TrimSpace(videoAsString(internal["message_id"]))
	if f, ok := toFloat64(internal["flags"]); ok {
		flags = int(f)
	}
	idxKey := strconv.Itoa(upscaleIdx)
	switch btns := internal["u_buttons"].(type) {
	case map[int]string:
		uCustomID = strings.TrimSpace(btns[upscaleIdx])
	case map[string]string:
		uCustomID = strings.TrimSpace(btns[idxKey])
	case map[string]any:
		uCustomID = strings.TrimSpace(videoAsString(btns[idxKey]))
	}
	return messageID, flags, uCustomID
}

func (s *MediaTaskService) applyCompletedMidjourneyMeta(task *MediaTaskRecord, poll *MediaProviderPollResult) {
	if task == nil || !IsMidjourneyImageModel(task.Model) {
		return
	}
	if task.BillingMeta == nil {
		task.BillingMeta = map[string]any{}
	}
	if strings.EqualFold(strings.TrimSpace(task.Action), "upscale") {
		srcTaskID := strings.TrimSpace(stringFromParams(task.Params, "_mj_source_task_id"))
		upscaleIdx := intFromParams(task.Params, "_mj_upscale_index", 0)
		task.BillingMeta["midjourney"] = &MediaTaskMidjourneyMeta{
			Stage:        "upscaled",
			CanUpscale:   false,
			SourceTaskID: srcTaskID,
			UpscaleIndex: upscaleIdx,
		}
		return
	}
	if poll != nil && poll.BillingMeta != nil {
		if internal, ok := poll.BillingMeta["_mj_internal"]; ok && internal != nil {
			task.BillingMeta["_mj_internal"] = internal
		}
	}
	expiresAt := s.nowUTC().Add(midjourneyUpscaleTTL).Format(time.RFC3339)
	existing := ExtractMidjourneyMetaFromBillingMeta(task.BillingMeta)
	var upscaled []int
	if existing != nil {
		upscaled = existing.UpscaledIndices
	}
	canUpscale := hasMidjourneyGridButtons(task.BillingMeta)
	task.BillingMeta["midjourney"] = &MediaTaskMidjourneyMeta{
		Stage:           "grid",
		CanUpscale:      canUpscale,
		GridCount:       4,
		UpscaledIndices: upscaled,
		ExpiresAt:       expiresAt,
	}
}

func hasMidjourneyGridButtons(billingMeta map[string]any) bool {
	for idx := 1; idx <= 4; idx++ {
		msgID, _, uCustomID := extractMidjourneyInternalButton(billingMeta, idx)
		if msgID != "" && uCustomID != "" {
			return true
		}
	}
	return false
}

func (s *MediaTaskService) recordMidjourneyParentUpscaledIfNeeded(ctx context.Context, childTask *MediaTaskRecord) {
	if s.repo == nil || childTask == nil || !IsMidjourneyImageModel(childTask.Model) || !strings.EqualFold(strings.TrimSpace(childTask.Action), "upscale") {
		return
	}
	srcTaskID := strings.TrimSpace(stringFromParams(childTask.Params, "_mj_source_task_id"))
	upscaleIdx := intFromParams(childTask.Params, "_mj_upscale_index", 0)
	if srcTaskID == "" || upscaleIdx < 1 || upscaleIdx > 4 {
		return
	}
	src, err := s.repo.GetTaskByID(ctx, srcTaskID)
	if err != nil || src == nil {
		return
	}
	if src.BillingMeta == nil {
		src.BillingMeta = map[string]any{}
	}
	mj := ExtractMidjourneyMetaFromBillingMeta(src.BillingMeta)
	if mj == nil {
		expiresAt := ""
		if src.CompletedAt != nil {
			expiresAt = src.CompletedAt.UTC().Add(midjourneyUpscaleTTL).Format(time.RFC3339)
		}
		mj = &MediaTaskMidjourneyMeta{
			Stage:      "grid",
			CanUpscale: true,
			GridCount:  4,
			ExpiresAt:  expiresAt,
		}
	}
	mj.UpscaledIndices = normalizeMidjourneyUpscaledIndices(append(mj.UpscaledIndices, upscaleIdx))
	// 保持父任务可继续对其他象限发起放大（仅受 7 天有效期控制）
	if mj.ExpiresAt != "" {
		if exp, parseErr := time.Parse(time.RFC3339, mj.ExpiresAt); parseErr == nil && s.nowUTC().After(exp) {
			mj.CanUpscale = false
		} else {
			mj.CanUpscale = true
		}
	} else {
		mj.CanUpscale = true
	}
	src.BillingMeta["midjourney"] = mj
	_ = s.repo.UpdateTaskState(ctx, src)
}

func (s *MediaTaskService) buildProviderSubmitRequest(ctx context.Context, task *MediaTaskRecord) (MediaProviderSubmitRequest, error) {
	sign := func(key string) (string, error) {
		k := strings.TrimSpace(key)
		if k == "" {
			return "", nil
		}
		if s.ossService == nil {
			return "", ErrOSSNotConfigured
		}
		p, err := s.ossService.PresignRelayGet(ctx, k)
		if err != nil {
			return "", err
		}
		return p.URL, nil
	}

	req := MediaProviderSubmitRequest{
		TaskID:         task.TaskID,
		Modality:       task.Modality,
		Action:         task.Action,
		Model:          task.Model,
		Prompt:         task.Input.Prompt,
		NegativePrompt: task.Input.NegativePrompt,
		ReferenceOrder: task.Input.ReferenceOrder,
		Params:         task.Params,
	}
	for _, k := range task.Input.InputObjectKeys {
		u, err := sign(k)
		if err != nil {
			return req, err
		}
		if u != "" {
			req.InputURLs = append(req.InputURLs, u)
		}
	}
	var err error
	if req.FirstFrameURL, err = sign(task.Input.FirstFrameKey); err != nil {
		return req, err
	}
	if req.LastFrameURL, err = sign(task.Input.LastFrameKey); err != nil {
		return req, err
	}
	if req.MaskURL, err = sign(task.Input.MaskKey); err != nil {
		return req, err
	}
	for _, k := range task.Input.VideosKeys {
		u, signErr := sign(k)
		if signErr != nil {
			return req, signErr
		}
		if u != "" {
			req.VideoURLs = append(req.VideoURLs, u)
		}
	}
	for _, k := range task.Input.AudiosKeys {
		u, signErr := sign(k)
		if signErr != nil {
			return req, signErr
		}
		if u != "" {
			req.AudioURLs = append(req.AudioURLs, u)
		}
	}
	return req, nil
}

func (s *MediaTaskService) downloadUpstreamOutput(ctx context.Context, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := s.videoDownloadClient().Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("download upstream output failed with status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func (s *MediaTaskService) enrichTaskView(ctx context.Context, task *MediaTaskRecord) {
	if task == nil {
		return
	}
	if task.ErrorMessage != "" || task.ErrorCode != "" {
		task.Error = &MediaTaskError{Code: task.ErrorCode, Message: task.ErrorMessage}
	}
	if task.Status == MediaTaskStatusSucceeded && len(task.Outputs) > 0 && s.ossService != nil && s.ossService.IsEnabled(ctx) {
		for i := range task.Outputs {
			if task.Outputs[i].ObjectKey != "" && task.Outputs[i].DownloadURL == "" {
				if presigned, err := s.ossService.PresignDownlinkGet(ctx, task.Outputs[i].ObjectKey, 0); err == nil && presigned != nil {
					task.Outputs[i].DownloadURL = presigned.URL
				}
			}
		}
	}
}

func (s *MediaTaskService) recordUsage(
	ctx context.Context,
	userID int64,
	apiKeyID *int64,
	ledger BillingLedgerContext,
	model, taskID, modality string,
	actualCost float64,
	meta map[string]any,
) {
	if s.usageRecorder == nil {
		return
	}
	var keyID int64
	if apiKeyID != nil {
		keyID = *apiKeyID
	}
	billingMode := "per_request"
	switch strings.ToLower(strings.TrimSpace(modality)) {
	case MediaModalityImage:
		billingMode = string(BillingModeImage)
	case MediaModalityVideo:
		billingMode = string(BillingModeVideo)
	}
	if err := s.usageRecorder.RecordMediaUsageLog(ctx, MediaUsageLogInput{
		UserID:          userID,
		APIKeyID:        keyID,
		TeamID:          ledger.TeamID,
		TeamMemberID:    ledger.TeamMemberID,
		RequestID:       taskID,
		Model:           model,
		BillingMode:     billingMode,
		MediaTaskID:     taskID,
		MediaModality:   modality,
		TotalCost:       actualCost,
		ActualCost:      actualCost,
		BillingMetadata: meta,
	}); err != nil {
		logger.LegacyPrintf("service.media_task", "[media_task] record usage log failed: task_id=%s err=%v", taskID, err)
	}
}

func (s *MediaTaskService) recordTaskPrechargeUsage(ctx context.Context, task *MediaTaskRecord) {
	if s.usageRecorder == nil || task == nil {
		return
	}
	precharged := QuantizeUsageBillingAmount(task.HoldAmount)
	if precharged <= 0 {
		precharged = QuantizeUsageBillingAmount(task.EstimatedCost)
	}
	meta := buildMediaTaskUsageMetadata(task, "precharged", task.Status, nil, 0, 0, "", "", nil)
	input := buildMediaTaskUsageLogInput(task, task.EstimatedCost, precharged, nil, meta)
	if err := s.usageRecorder.RecordMediaUsageLog(ctx, input); err != nil {
		logger.LegacyPrintf("service.media_task", "[media_task] record precharge usage failed: task_id=%s err=%v", task.TaskID, err)
	}
}

func (s *MediaTaskService) recordTaskRunningUsage(ctx context.Context, task *MediaTaskRecord) {
	if s.usageRecorder == nil || task == nil {
		return
	}
	precharged := QuantizeUsageBillingAmount(task.HoldAmount)
	if precharged <= 0 {
		precharged = QuantizeUsageBillingAmount(task.EstimatedCost)
	}
	meta := buildMediaTaskUsageMetadata(task, "precharged", task.Status, nil, 0, 0, "", "", nil)
	input := buildMediaTaskUsageLogInput(task, task.EstimatedCost, precharged, nil, meta)
	if err := s.usageRecorder.RecordMediaUsageLog(ctx, input); err != nil {
		logger.LegacyPrintf("service.media_task", "[media_task] record running usage failed: task_id=%s err=%v", task.TaskID, err)
	}
}

func (s *MediaTaskService) recordTaskSettledUsage(ctx context.Context, task *MediaTaskRecord, actualCost float64) {
	if s.usageRecorder == nil || task == nil {
		return
	}
	precharged := QuantizeUsageBillingAmount(task.HoldAmount)
	settled := QuantizeUsageBillingAmount(actualCost)
	refunded := 0.0
	supplement := 0.0
	if precharged > settled {
		refunded = QuantizeUsageBillingAmount(precharged - settled)
	} else if settled > precharged && precharged > 0 {
		supplement = QuantizeUsageBillingAmount(settled - precharged)
	}
	completedAt := task.CompletedAt
	if completedAt == nil {
		now := time.Now().UTC()
		completedAt = &now
	}
	durationMs := calcTaskDurationMs(task.CreatedAt, completedAt)
	meta := buildMediaTaskUsageMetadata(task, "settled", MediaTaskStatusSucceeded, &settled, refunded, supplement, "", "", completedAt)
	input := buildMediaTaskUsageLogInput(task, task.EstimatedCost, settled, durationMs, meta)
	if err := s.usageRecorder.RecordMediaUsageLog(ctx, input); err != nil {
		logger.LegacyPrintf("service.media_task", "[media_task] record settled usage failed: task_id=%s err=%v", task.TaskID, err)
	}
}

func (s *MediaTaskService) recordTaskRefundedUsage(ctx context.Context, task *MediaTaskRecord, finalStatus, errCode, errMsg string) {
	if s.usageRecorder == nil || task == nil {
		return
	}
	precharged := QuantizeUsageBillingAmount(task.HoldAmount)
	zero := 0.0
	completedAt := task.CompletedAt
	if completedAt == nil {
		now := time.Now().UTC()
		completedAt = &now
	}
	durationMs := calcTaskDurationMs(task.CreatedAt, completedAt)
	meta := buildMediaTaskUsageMetadata(task, "refunded", finalStatus, &zero, precharged, 0, errCode, errMsg, completedAt)
	input := buildMediaTaskUsageLogInput(task, task.EstimatedCost, 0, durationMs, meta)
	if err := s.usageRecorder.RecordMediaUsageLog(ctx, input); err != nil {
		logger.LegacyPrintf("service.media_task", "[media_task] record refunded usage failed: task_id=%s status=%s err=%v", task.TaskID, finalStatus, err)
	}
}

func calcTaskDurationMs(createdAt time.Time, completedAt *time.Time) *int {
	if createdAt.IsZero() || completedAt == nil || completedAt.IsZero() {
		return nil
	}
	ms := int(completedAt.Sub(createdAt).Milliseconds())
	if ms < 0 {
		ms = 0
	}
	return &ms
}

func buildMediaTaskUsageMetadata(
	task *MediaTaskRecord,
	billingStage, taskStatus string,
	settledCost *float64,
	refundedCost, supplementCost float64,
	errCode, errMsg string,
	completedAt *time.Time,
) map[string]any {
	currency := "CNY"
	pricingRule := ""
	effectiveTier := ""
	if task.BillingMeta != nil {
		if c, ok := task.BillingMeta["currency"].(string); ok && strings.TrimSpace(c) != "" {
			currency = strings.TrimSpace(c)
		}
		if r, ok := task.BillingMeta["pricing_rule"].(string); ok {
			pricingRule = strings.TrimSpace(r)
		}
		if t, ok := task.BillingMeta["effective_tier"].(string); ok {
			effectiveTier = strings.TrimSpace(t)
		}
	}
	meta := map[string]any{
		"billing_stage":   billingStage,
		"task_status":     taskStatus,
		"modality":        task.Modality,
		"action":          task.Action,
		"currency":        currency,
		"estimated_cost":  QuantizeUsageBillingAmount(task.EstimatedCost),
		"precharged_cost": QuantizeUsageBillingAmount(task.HoldAmount),
		"refunded_cost":   QuantizeUsageBillingAmount(refundedCost),
		"supplement_cost": QuantizeUsageBillingAmount(supplementCost),
		"output_count":    len(task.Outputs),
	}
	if settledCost != nil {
		meta["settled_cost"] = QuantizeUsageBillingAmount(*settledCost)
	} else {
		meta["settled_cost"] = nil
	}
	if task.ClientTaskID != "" {
		meta["client_task_id"] = task.ClientTaskID
	}
	if pricingRule != "" {
		meta["pricing_rule"] = pricingRule
	}
	if effectiveTier != "" {
		meta["effective_tier"] = effectiveTier
	}
	if task.ProviderName != "" {
		meta["provider"] = task.ProviderName
	}
	if task.MediaAccountID != nil {
		meta["media_account_id"] = *task.MediaAccountID
	}
	if task.AdapterType != "" {
		meta["adapter_type"] = task.AdapterType
	}
	if task.UpstreamModel != "" {
		meta["upstream_model"] = task.UpstreamModel
	}
	if u := ExtractUsageFromBillingMeta(task.BillingMeta); u != nil {
		meta["usage"] = u
	}
	if errCode != "" {
		meta["error_code"] = errCode
	}
	if errMsg != "" {
		meta["error_message"] = errMsg
	}
	if completedAt != nil && !completedAt.IsZero() {
		meta["completed_at"] = completedAt.UTC().Format(time.RFC3339)
	}
	return meta
}

func buildMediaTaskUsageLogInput(
	task *MediaTaskRecord,
	totalCost, actualCost float64,
	durationMs *int,
	meta map[string]any,
) MediaUsageLogInput {
	var keyID int64
	if task.APIKeyID != nil {
		keyID = *task.APIKeyID
	}
	var accountID int64
	if task.BillingMeta != nil {
		switch raw := task.BillingMeta["account_id"].(type) {
		case int64:
			accountID = raw
		case int:
			accountID = int64(raw)
		case float64:
			accountID = int64(raw)
		}
	}
	var upstreamModel *string
	if trimmed := strings.TrimSpace(task.UpstreamModel); trimmed != "" {
		upstreamModel = &trimmed
	}
	endpoint := "/v1/media/tasks"
	billingMode := "per_request"
	var imageCount int
	var imageSize *string
	var videoCount int
	var videoResolution *string
	var videoDurationSeconds *int

	switch strings.ToLower(strings.TrimSpace(task.Modality)) {
	case MediaModalityImage:
		billingMode = string(BillingModeImage)
		if IsMidjourneyImageModel(task.Model) {
			billingMode = ImageBillingModePerRequest
			imageCount = 1
			tier := "1K"
			if strings.EqualFold(strings.TrimSpace(task.Action), "upscale") {
				tier = "4K"
			}
			imageSize = &tier
		} else {
			if len(task.Outputs) > 0 {
				imageCount = len(task.Outputs)
			} else {
				imageCount = intFromParams(task.Params, "n", 1)
				if imageCount < 1 {
					imageCount = 1
				}
			}
			rawTier := ""
			if builtinSpec, ok := GetBuiltinImageModelSpec(task.Model); ok {
				sizeOrRes := firstNonEmpty(stringFromParams(task.Params, "resolution"), stringFromParams(task.Params, "size"))
				ratio := firstNonEmpty(stringFromParams(task.Params, "ratio"), stringFromParams(task.Params, "aspect_ratio"))
				layer, _, _ := ExtractImageLayerOptions(task.Params)
				if _, resolvedTier, _, _, _, resErr := ResolveBuiltinImageResolution(builtinSpec, sizeOrRes, ratio, layer); resErr == nil && resolvedTier != "" {
					rawTier = resolvedTier
				}
			}
			if rawTier == "" {
				rawTier = resolveImageBillingTierForQuote(task.Params)
			}
			if tier := normalizeUsageLogImageSize(rawTier); tier != "" {
				imageSize = &tier
			}
		}
	case MediaModalityVideo:
		billingMode = string(BillingModeVideo)
		videoCount = 1
		res := NormalizeVideoResolution(stringFromParams(task.Params, "resolution"), "720p")
		if res != "" {
			videoResolution = &res
		}
		dur := intFromParams(task.Params, "duration", 0)
		if dur <= 0 {
			dur = intFromParams(task.Params, "seconds", 0)
		}
		if u := ExtractUsageFromBillingMeta(task.BillingMeta); u != nil {
			if u.BillingSeconds > 0 {
				dur = u.BillingSeconds
			} else if u.DurationSeconds > 0 {
				dur = u.DurationSeconds
			}
		}
		if dur > 0 {
			videoDurationSeconds = &dur
		}
	case MediaModalityAudio:
		billingMode = AudioBillingModePerSecond
	}

	return MediaUsageLogInput{
		UserID:               task.UserID,
		APIKeyID:             keyID,
		AccountID:            accountID,
		TeamID:               task.TeamID,
		TeamMemberID:         task.TeamMemberID,
		RequestID:            task.TaskID,
		Model:                task.Model,
		UpstreamModel:        upstreamModel,
		BillingMode:          billingMode,
		MediaTaskID:          task.TaskID,
		MediaModality:        task.Modality,
		ImageCount:           imageCount,
		ImageSize:            imageSize,
		VideoCount:           videoCount,
		VideoResolution:      videoResolution,
		VideoDurationSeconds: videoDurationSeconds,
		DurationMs:           durationMs,
		InboundEndpoint:      &endpoint,
		TotalCost:            QuantizeUsageBillingAmount(totalCost),
		ActualCost:           QuantizeUsageBillingAmount(actualCost),
		BillingMetadata:      meta,
		CreatedAt:            task.CreatedAt,
	}
}

func normalizeUsageLogImageSize(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "1K":
		return "1K"
	case "1.5K":
		return "1.5K"
	case "2K":
		return "2K"
	case "3K", "HIGH":
		return "3K"
	case "4K":
		return "4K"
	case "8K":
		return "8K"
	default:
		return "1K"
	}
}

func (s *MediaTaskService) processDueTasksBatch(ctx context.Context) {
	if s.repo == nil {
		return
	}
	due, err := s.repo.ListDueTasks(ctx, s.nowUTC(), 20)
	if err != nil {
		return
	}
	for _, task := range due {
		if ctx.Err() != nil {
			return
		}
		_ = s.ProcessTaskOnce(ctx, task.TaskID)
	}
}

func (s *MediaTaskService) runTaskWorkerLoop(ctx context.Context) {
	pollTicker := time.NewTicker(3 * time.Second)
	defer pollTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wakeCh:
			s.processDueTasksBatch(ctx)
		case <-pollTicker.C:
			s.processDueTasksBatch(ctx)
		default:
			if s.queue != nil {
				taskID, err := s.queue.PopTask(ctx, 1*time.Second)
				if err == nil && taskID != "" {
					_ = s.ProcessTaskOnce(ctx, taskID)
				}
			} else {
				select {
				case <-ctx.Done():
					return
				case <-s.wakeCh:
					s.processDueTasksBatch(ctx)
				case <-time.After(1 * time.Second):
				}
			}
		}
	}
}

// RecoverExpiredHolds 巡检超时未结算的 balance_holds 并释放资金（同时可被单元测试直接驱动）。
func (s *MediaTaskService) RecoverExpiredHolds(ctx context.Context, now time.Time) (int, error) {
	if s.holdService == nil {
		return 0, nil
	}
	expired, err := s.holdService.ListExpiredActiveHolds(ctx, now, 100)
	if err != nil {
		return 0, err
	}
	recovered := 0
	for _, hold := range expired {
		if _, relErr := s.holdService.ReleaseBalanceHold(ctx, hold.HoldID, BalanceHoldStatusExpired); relErr == nil {
			recovered++
			if s.repo != nil {
				_ = s.repo.MarkTaskExpiredByHoldID(ctx, hold.HoldID)
				if strings.TrimSpace(hold.BizID) != "" {
					if task, getErr := s.repo.GetTaskByID(ctx, hold.BizID); getErr == nil && task != nil {
						s.recordTaskRefundedUsage(ctx, task, MediaTaskStatusExpired, "HOLD_EXPIRED", "任务超时未完成，预扣费用已全额退还")
					}
				}
			}
		}
	}
	return recovered, nil
}

func (s *MediaTaskService) runHoldRecoveryLoop(ctx context.Context) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = s.RecoverExpiredHolds(ctx, time.Now().UTC())
		}
	}
}

func isTerminalMediaTaskStatus(status string) bool {
	switch status {
	case MediaTaskStatusSucceeded, MediaTaskStatusFailed, MediaTaskStatusCancelled, MediaTaskStatusExpired:
		return true
	default:
		return false
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var _ = errors.Is
