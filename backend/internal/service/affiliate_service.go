package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

var (
	ErrAffiliateProfileNotFound = infraerrors.NotFound("AFFILIATE_PROFILE_NOT_FOUND", "affiliate profile not found")
	ErrAffiliateCodeInvalid     = infraerrors.BadRequest("AFFILIATE_CODE_INVALID", "invalid affiliate code")
	ErrAffiliateCodeTaken       = infraerrors.Conflict("AFFILIATE_CODE_TAKEN", "affiliate code already in use")
	ErrAffiliateAlreadyBound    = infraerrors.Conflict("AFFILIATE_ALREADY_BOUND", "affiliate inviter already bound")
	ErrAffiliateQuotaEmpty      = infraerrors.BadRequest("AFFILIATE_QUOTA_EMPTY", "no affiliate quota available to transfer")

	ErrAffiliateQuotaInsufficient        = infraerrors.BadRequest("AFFILIATE_QUOTA_INSUFFICIENT", "insufficient available affiliate quota")
	ErrAffiliateWithdrawAmountInvalid    = infraerrors.BadRequest("AFFILIATE_WITHDRAW_AMOUNT_INVALID", "invalid offline withdrawal amount")
	ErrAffiliateTransferAmountInvalid    = infraerrors.BadRequest("AFFILIATE_TRANSFER_AMOUNT_INVALID", "转入金额必须大于 0 且最多保留 2 位小数")
	ErrAffiliateAlipayMinAmount          = infraerrors.BadRequest("AFFILIATE_ALIPAY_MIN_AMOUNT", "支付宝提现最低金额为 100 元")
	ErrAffiliateAlipayInfoInvalid        = infraerrors.BadRequest("AFFILIATE_ALIPAY_INFO_INVALID", "支付宝账号或实名姓名格式不正确")
	ErrAffiliateWithdrawRequestNotFound  = infraerrors.NotFound("AFFILIATE_WITHDRAW_NOT_FOUND", "withdraw request not found")
	ErrAffiliateWithdrawAlreadyProcessed = infraerrors.Conflict("AFFILIATE_WITHDRAW_ALREADY_PROCESSED", "withdraw request has already been processed")
	ErrAffiliateRejectReasonRequired     = infraerrors.BadRequest("AFFILIATE_WITHDRAW_REJECT_REASON_REQUIRED", "请填写驳回原因")
	ErrAffiliateAdminNoteTooLong         = infraerrors.BadRequest("AFFILIATE_ADMIN_NOTE_TOO_LONG", "备注长度不能超过 500 字")
	ErrAffiliateWithdrawStatusInvalid    = infraerrors.BadRequest("AFFILIATE_WITHDRAW_STATUS_INVALID", "invalid withdraw request status")
	ErrTeamMemberAffiliateDisabled       = infraerrors.Forbidden("TEAM_MEMBER_AFFILIATE_DISABLED", "普通团队成员不可使用邀请返利功能")
)

const (
	affiliateInviteesLimit = 100
	// AffiliateCodeMinLength / AffiliateCodeMaxLength bound both system-generated
	// 12-char codes and admin-customized codes (e.g. "VIP2026").
	AffiliateCodeMinLength = 4
	AffiliateCodeMaxLength = 32

	// AffiliateAlipayMinWithdrawAmount 是用户申请支付宝线下提现的最低金额门槛（元）。
	AffiliateAlipayMinWithdrawAmount = 100.0
	// affiliateMaxDecimalAmount 对应 DECIMAL(20,8) 安全上限，防止超大浮点数溢出。
	affiliateMaxDecimalAmount = 1e12

	AffiliateWithdrawChannelAlipay   = "alipay"
	AffiliateWithdrawStatusPending   = "pending"
	AffiliateWithdrawStatusPaid      = "paid"
	AffiliateWithdrawStatusRejected  = "rejected"
	AffiliateWithdrawStatusCompleted = "completed"

	AffiliateWithdrawRecordTypeAlipay  = "alipay_withdraw"
	AffiliateWithdrawRecordTypeBalance = "balance_transfer"
	AffiliateWithdrawRecordTypeOffline = "offline_withdraw"

	AffiliateAlipayAccountMinLength  = 3
	AffiliateAlipayAccountMaxLength  = 128
	AffiliateAlipayRealNameMinLength = 2
	AffiliateAlipayRealNameMaxLength = 64
	AffiliateAdminNoteMaxLength      = 500
)

// affiliateCodeValidChar accepts uppercase letters, digits, underscore and dash.
// All input passes through strings.ToUpper before validation, so lowercase from
// users is normalized — admins may supply mixed case in their UI.
var affiliateCodeValidChar = func() [256]bool {
	var tbl [256]bool
	for c := byte('A'); c <= 'Z'; c++ {
		tbl[c] = true
	}
	for c := byte('0'); c <= '9'; c++ {
		tbl[c] = true
	}
	tbl['_'] = true
	tbl['-'] = true
	return tbl
}()

// isValidAffiliateCodeFormat validates code format for both binding (user input)
// and admin updates. Caller is expected to upper-case the input first.
func isValidAffiliateCodeFormat(code string) bool {
	if len(code) < AffiliateCodeMinLength || len(code) > AffiliateCodeMaxLength {
		return false
	}
	for i := 0; i < len(code); i++ {
		if !affiliateCodeValidChar[code[i]] {
			return false
		}
	}
	return true
}

type AffiliateSummary struct {
	UserID               int64     `json:"user_id"`
	AffCode              string    `json:"aff_code"`
	AffCodeCustom        bool      `json:"aff_code_custom"`
	AffRebateRatePercent *float64  `json:"aff_rebate_rate_percent,omitempty"`
	InviterID            *int64    `json:"inviter_id,omitempty"`
	AffCount             int       `json:"aff_count"`
	AffQuota             float64   `json:"aff_quota"`
	AffFrozenQuota       float64   `json:"aff_frozen_quota"`
	AffHistoryQuota      float64   `json:"aff_history_quota"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

type AffiliateInvitee struct {
	UserID      int64      `json:"user_id"`
	Email       string     `json:"email"`
	Username    string     `json:"username"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	TotalRebate float64    `json:"total_rebate"`
}

type AffiliateDetail struct {
	UserID          int64   `json:"user_id"`
	AffCode         string  `json:"aff_code"`
	InviterID       *int64  `json:"inviter_id,omitempty"`
	AffCount        int     `json:"aff_count"`
	AffQuota        float64 `json:"aff_quota"`
	AffFrozenQuota  float64 `json:"aff_frozen_quota"`
	AffHistoryQuota float64 `json:"aff_history_quota"`
	// EffectiveRebateRatePercent 是当前用户作为邀请人时实际生效的返利比例：
	// 优先用户自己的专属比例（aff_rebate_rate_percent），否则回退到全局比例。
	// 用于在用户的 /affiliate 页面直观展示「分享后能拿到多少」。
	EffectiveRebateRatePercent float64            `json:"effective_rebate_rate_percent"`
	Enabled                    bool               `json:"enabled"`
	FreezeHours                int                `json:"freeze_hours"`
	AlipayMinWithdrawAmount    float64            `json:"alipay_min_withdraw_amount"`
	PendingWithdrawQuota       float64            `json:"pending_withdraw_quota"`
	Invitees                   []AffiliateInvitee `json:"invitees"`
}

// AffiliateTransferResult 表示返利转入账户余额完成后的结果。
type AffiliateTransferResult struct {
	TransferredQuota float64 `json:"transferred_quota"`
	Balance          float64 `json:"balance"`
	RemainingQuota   float64 `json:"remaining_quota"`
}

// UserAffiliateRebateItem 表示用户侧看到的单条返利入账明细（邮箱已脱敏）。
type UserAffiliateRebateItem struct {
	ID              int64      `json:"id"`
	InviteeID       *int64     `json:"invitee_id"`
	InviteeEmail    string     `json:"invitee_email"`
	InviteeUsername string     `json:"invitee_username"`
	OrderID         *int64     `json:"order_id"`
	OrderAmount     *float64   `json:"order_amount"`
	RebateAmount    float64    `json:"rebate_amount"`
	FrozenUntil     *time.Time `json:"frozen_until"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
}

// UserAffiliateWithdrawalItem 表示用户侧看到的提现与转出记录（联合支付宝申请、转余额、线下提现）。
type UserAffiliateWithdrawalItem struct {
	ID             int64      `json:"id"`
	RecordType     string     `json:"record_type"`
	Channel        string     `json:"channel"`
	Amount         float64    `json:"amount"`
	AlipayAccount  string     `json:"alipay_account"`
	AlipayRealName string     `json:"alipay_real_name"`
	Status         string     `json:"status"`
	AdminNote      string     `json:"admin_note"`
	ProcessedAt    *time.Time `json:"processed_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

// CreateAffiliateWithdrawRequestInput 是用户提交支付宝提现申请的入参。
type CreateAffiliateWithdrawRequestInput struct {
	Amount         float64
	AlipayAccount  string
	AlipayRealName string
}

// AffiliateWithdrawRequestResult 是用户提交支付宝提现申请后的返回结果（扁平含申请单字段与最新额度）。
type AffiliateWithdrawRequestResult struct {
	ID                   int64     `json:"id"`
	UserID               int64     `json:"user_id"`
	Channel              string    `json:"channel"`
	Amount               float64   `json:"amount"`
	AlipayAccount        string    `json:"alipay_account"`
	AlipayRealName       string    `json:"alipay_real_name"`
	Status               string    `json:"status"`
	AdminNote            string    `json:"admin_note"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
	RemainingQuota       float64   `json:"remaining_quota"`
	PendingWithdrawQuota float64   `json:"pending_withdraw_quota"`
}

// AffiliateWithdrawRequestRecord 是管理端查看与处理的支付宝提现申请完整记录。
type AffiliateWithdrawRequestRecord struct {
	ID               int64      `json:"id"`
	UserID           int64      `json:"user_id"`
	UserEmail        string     `json:"user_email"`
	Username         string     `json:"username"`
	Channel          string     `json:"channel"`
	Amount           float64    `json:"amount"`
	AlipayAccount    string     `json:"alipay_account"`
	AlipayRealName   string     `json:"alipay_real_name"`
	Status           string     `json:"status"`
	AdminNote        string     `json:"admin_note"`
	ProcessedBy      *int64     `json:"processed_by"`
	ProcessedByEmail string     `json:"processed_by_email"`
	ProcessedAt      *time.Time `json:"processed_at"`
	LedgerID         *int64     `json:"ledger_id"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// AffiliateWithdrawRequestFilter 是管理端查询提现申请的筛选条件。
type AffiliateWithdrawRequestFilter struct {
	Status   string
	Search   string
	Page     int
	PageSize int
	StartAt  *time.Time
	EndAt    *time.Time
}

type AffiliateRepository interface {
	EnsureUserAffiliate(ctx context.Context, userID int64) (*AffiliateSummary, error)
	GetAffiliateByCode(ctx context.Context, code string) (*AffiliateSummary, error)
	BindInviter(ctx context.Context, userID, inviterID int64) (bool, error)
	AccrueQuota(ctx context.Context, inviterID, inviteeUserID int64, amount float64, freezeHours int, sourceOrderID *int64) (bool, error)
	GetAccruedRebateFromInvitee(ctx context.Context, inviterID, inviteeUserID int64) (float64, error)
	ThawFrozenQuota(ctx context.Context, userID int64) (float64, error)
	GetPendingWithdrawQuota(ctx context.Context, userID int64) (float64, error)
	TransferQuotaToBalance(ctx context.Context, userID int64) (float64, float64, error)
	TransferQuotaToBalanceAmount(ctx context.Context, userID int64, amount *float64) (*AffiliateTransferResult, error)
	WithdrawQuota(ctx context.Context, userID int64, amount float64, operationID string) (*AffiliateWithdrawResult, error)
	ListInvitees(ctx context.Context, inviterID int64, limit int) ([]AffiliateInvitee, error)
	ListUserRebateRecords(ctx context.Context, userID int64, page, pageSize int) ([]UserAffiliateRebateItem, int64, error)
	ListUserWithdrawalRecords(ctx context.Context, userID int64, page, pageSize int) ([]UserAffiliateWithdrawalItem, int64, error)
	CreateWithdrawRequest(ctx context.Context, userID int64, amount float64, alipayAccount, alipayRealName string) (*AffiliateWithdrawRequestResult, error)

	// 管理端：用户级专属配置与提现申请审核
	UpdateUserAffCode(ctx context.Context, userID int64, newCode string) error
	ResetUserAffCode(ctx context.Context, userID int64) (string, error)
	SetUserRebateRate(ctx context.Context, userID int64, ratePercent *float64) error
	BatchSetUserRebateRate(ctx context.Context, userIDs []int64, ratePercent *float64) error
	ListUsersWithCustomSettings(ctx context.Context, filter AffiliateAdminFilter) ([]AffiliateAdminEntry, int64, error)
	ListAffiliateInviteRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateInviteRecord, int64, error)
	ListAffiliateRebateRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateRebateRecord, int64, error)
	ListAffiliateTransferRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateTransferRecord, int64, error)
	GetAffiliateUserOverview(ctx context.Context, userID int64) (*AffiliateUserOverview, error)
	ListAdminWithdrawRequests(ctx context.Context, filter AffiliateWithdrawRequestFilter) ([]AffiliateWithdrawRequestRecord, int64, error)
	MarkWithdrawRequestPaid(ctx context.Context, requestID, adminUserID int64, adminNote string) (*AffiliateWithdrawRequestRecord, error)
	RejectWithdrawRequest(ctx context.Context, requestID, adminUserID int64, adminNote string) (*AffiliateWithdrawRequestRecord, error)
}

// AffiliateAdminFilter 列表筛选条件
type AffiliateAdminFilter struct {
	Search   string
	Page     int
	PageSize int
}

// AffiliateAdminEntry 专属用户列表条目
type AffiliateAdminEntry struct {
	UserID               int64    `json:"user_id"`
	Email                string   `json:"email"`
	Username             string   `json:"username"`
	AffCode              string   `json:"aff_code"`
	AffCodeCustom        bool     `json:"aff_code_custom"`
	AffRebateRatePercent *float64 `json:"aff_rebate_rate_percent,omitempty"`
	AffCount             int      `json:"aff_count"`
}

type AffiliateRecordFilter struct {
	Search   string
	Page     int
	PageSize int
	StartAt  *time.Time
	EndAt    *time.Time
	SortBy   string
	SortDesc bool
}

type AffiliateInviteRecord struct {
	InviterID       int64     `json:"inviter_id"`
	InviterEmail    string    `json:"inviter_email"`
	InviterUsername string    `json:"inviter_username"`
	InviteeID       int64     `json:"invitee_id"`
	InviteeEmail    string    `json:"invitee_email"`
	InviteeUsername string    `json:"invitee_username"`
	AffCode         string    `json:"aff_code"`
	TotalRebate     float64   `json:"total_rebate"`
	CreatedAt       time.Time `json:"created_at"`
}

// AffiliateRebateRecord 是一笔返利入账流水。非订单来源（兑换码、管理员充值）
// 的流水没有订单信息，OrderID/OrderAmount/PayAmount 为 nil；被邀请人账号被删除时
// InviteeID 为 nil。
type AffiliateRebateRecord struct {
	OrderID         *int64    `json:"order_id"`
	OutTradeNo      string    `json:"out_trade_no"`
	InviterID       int64     `json:"inviter_id"`
	InviterEmail    string    `json:"inviter_email"`
	InviterUsername string    `json:"inviter_username"`
	InviteeID       *int64    `json:"invitee_id"`
	InviteeEmail    string    `json:"invitee_email"`
	InviteeUsername string    `json:"invitee_username"`
	OrderAmount     *float64  `json:"order_amount"`
	PayAmount       *float64  `json:"pay_amount"`
	RebateAmount    float64   `json:"rebate_amount"`
	PaymentType     string    `json:"payment_type"`
	OrderStatus     string    `json:"order_status"`
	CreatedAt       time.Time `json:"created_at"`
}

// AffiliateTransferRecord 是一笔返利额度流出：Action 为 transfer（用户转入余额）
// 或 withdraw（管理员登记的线下提现）。
type AffiliateTransferRecord struct {
	LedgerID            int64     `json:"ledger_id"`
	Action              string    `json:"action"`
	UserID              int64     `json:"user_id"`
	UserEmail           string    `json:"user_email"`
	Username            string    `json:"username"`
	Amount              float64   `json:"amount"`
	BalanceAfter        *float64  `json:"balance_after,omitempty"`
	AvailableQuotaAfter *float64  `json:"available_quota_after,omitempty"`
	FrozenQuotaAfter    *float64  `json:"frozen_quota_after,omitempty"`
	HistoryQuotaAfter   *float64  `json:"history_quota_after,omitempty"`
	SnapshotAvailable   bool      `json:"snapshot_available"`
	CurrentBalance      float64   `json:"-"`
	RemainingQuota      float64   `json:"-"`
	FrozenQuota         float64   `json:"-"`
	HistoryQuota        float64   `json:"-"`
	CreatedAt           time.Time `json:"created_at"`
}

// AffiliateWithdrawResult 是线下提现登记完成后的流水 ID 与额度快照。
// Replayed 表示本次请求命中了同一幂等标识的已有登记，返回的是首次登记的结果。
type AffiliateWithdrawResult struct {
	LedgerID            int64   `json:"ledger_id"`
	UserID              int64   `json:"user_id"`
	Amount              float64 `json:"amount"`
	AvailableQuotaAfter float64 `json:"available_quota_after"`
	FrozenQuotaAfter    float64 `json:"frozen_quota_after"`
	HistoryQuotaAfter   float64 `json:"history_quota_after"`
	Replayed            bool    `json:"-"`
}

type AffiliateUserOverview struct {
	UserID              int64   `json:"user_id"`
	Email               string  `json:"email"`
	Username            string  `json:"username"`
	AffCode             string  `json:"aff_code"`
	RebateRatePercent   float64 `json:"rebate_rate_percent"`
	RebateRateCustom    bool    `json:"-"`
	InvitedCount        int     `json:"invited_count"`
	RebatedInviteeCount int     `json:"rebated_invitee_count"`
	AvailableQuota      float64 `json:"available_quota"`
	HistoryQuota        float64 `json:"history_quota"`
}

type AffiliateService struct {
	repo                 AffiliateRepository
	settingService       *SettingService
	authCacheInvalidator APIKeyAuthCacheInvalidator
	billingCacheService  *BillingCacheService
	teamAuthReader       TeamActiveMemberReader
}

func (s *AffiliateService) SetTeamAuthReader(teamAuthReader TeamActiveMemberReader) {
	if s == nil {
		return
	}
	s.teamAuthReader = teamAuthReader
}

func NewAffiliateService(repo AffiliateRepository, settingService *SettingService, authCacheInvalidator APIKeyAuthCacheInvalidator, billingCacheService *BillingCacheService) *AffiliateService {
	return &AffiliateService{
		repo:                 repo,
		settingService:       settingService,
		authCacheInvalidator: authCacheInvalidator,
		billingCacheService:  billingCacheService,
	}
}

// IsEnabled reports whether the affiliate (邀请返利) feature is turned on.
func (s *AffiliateService) IsEnabled(ctx context.Context) bool {
	if s == nil || s.settingService == nil {
		return AffiliateEnabledDefault
	}
	return s.settingService.IsAffiliateEnabled(ctx)
}

func (s *AffiliateService) EnsureUserAffiliate(ctx context.Context, userID int64) (*AffiliateSummary, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.EnsureUserAffiliate(ctx, userID)
}

func (s *AffiliateService) GetAffiliateDetail(ctx context.Context, userID int64) (*AffiliateDetail, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := s.checkAffiliateAccessAllowed(ctx, userID); err != nil {
		return nil, err
	}
	// Lazy thaw: move any matured frozen quota to available before reading.
	// best-effort: thaw failure is non-fatal
	_, _ = s.repo.ThawFrozenQuota(ctx, userID)

	summary, err := s.EnsureUserAffiliate(ctx, userID)
	if err != nil {
		return nil, err
	}
	invitees, err := s.listInvitees(ctx, userID)
	if err != nil {
		return nil, err
	}
	pendingWithdrawQuota, err := s.repo.GetPendingWithdrawQuota(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &AffiliateDetail{
		UserID:                     summary.UserID,
		AffCode:                    summary.AffCode,
		InviterID:                  summary.InviterID,
		AffCount:                   summary.AffCount,
		AffQuota:                   summary.AffQuota,
		AffFrozenQuota:             summary.AffFrozenQuota,
		AffHistoryQuota:            summary.AffHistoryQuota,
		EffectiveRebateRatePercent: s.resolveRebateRatePercent(ctx, summary),
		Enabled:                    s.IsEnabled(ctx),
		FreezeHours:                s.globalRebateFreezeHours(ctx),
		AlipayMinWithdrawAmount:    AffiliateAlipayMinWithdrawAmount,
		PendingWithdrawQuota:       pendingWithdrawQuota,
		Invitees:                   invitees,
	}, nil
}

func (s *AffiliateService) BindInviterByCode(ctx context.Context, userID int64, rawCode string) error {
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if code == "" {
		return nil
	}
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	// 总开关关闭时，注册阶段静默忽略 aff 参数（不报错，避免阻断注册流程）
	if !s.IsEnabled(ctx) {
		return nil
	}
	if !isValidAffiliateCodeFormat(code) {
		return ErrAffiliateCodeInvalid
	}

	selfSummary, err := s.repo.EnsureUserAffiliate(ctx, userID)
	if err != nil {
		return err
	}
	if selfSummary.InviterID != nil {
		return nil
	}

	inviterSummary, err := s.repo.GetAffiliateByCode(ctx, code)
	if err != nil {
		if errors.Is(err, ErrAffiliateProfileNotFound) {
			return ErrAffiliateCodeInvalid
		}
		return err
	}
	if inviterSummary == nil || inviterSummary.UserID <= 0 || inviterSummary.UserID == userID {
		return ErrAffiliateCodeInvalid
	}
	// 普通团队成员无邀请返利资格，其历史邀请码在团期间不可用于新绑定（不删库，离团后恢复可用）。
	if s.isActiveTeamMember(ctx, inviterSummary.UserID) {
		return ErrAffiliateCodeInvalid
	}

	bound, err := s.repo.BindInviter(ctx, userID, inviterSummary.UserID)
	if err != nil {
		return err
	}
	if !bound {
		return ErrAffiliateAlreadyBound
	}
	return nil
}

func (s *AffiliateService) AccrueInviteRebate(ctx context.Context, inviteeUserID int64, baseRechargeAmount float64) (float64, error) {
	return s.AccrueInviteRebateForOrder(ctx, inviteeUserID, baseRechargeAmount, nil)
}

func (s *AffiliateService) AccrueInviteRebateForOrder(ctx context.Context, inviteeUserID int64, baseRechargeAmount float64, sourceOrderID *int64) (float64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	if inviteeUserID <= 0 || baseRechargeAmount <= 0 || math.IsNaN(baseRechargeAmount) || math.IsInf(baseRechargeAmount, 0) {
		return 0, nil
	}
	// 总开关关闭时，新充值不再产生返利
	if !s.IsEnabled(ctx) {
		return 0, nil
	}

	inviteeSummary, err := s.repo.EnsureUserAffiliate(ctx, inviteeUserID)
	if err != nil {
		return 0, err
	}
	if inviteeSummary.InviterID == nil || *inviteeSummary.InviterID <= 0 {
		return 0, nil
	}

	// 加载邀请人 profile，优先使用专属比例（覆盖全局）
	inviterSummary, err := s.repo.EnsureUserAffiliate(ctx, *inviteeSummary.InviterID)
	if err != nil {
		return 0, err
	}
	// 有效期检查：超过返利有效期后不再产生返利
	if s.settingService != nil {
		if durationDays := s.settingService.GetAffiliateRebateDurationDays(ctx); durationDays > 0 {
			if time.Now().After(inviteeSummary.CreatedAt.AddDate(0, 0, durationDays)) {
				return 0, nil
			}
		}
	}

	rebateRatePercent := s.resolveRebateRatePercent(ctx, inviterSummary)
	rebate := roundTo(baseRechargeAmount*(rebateRatePercent/100), 8)
	if rebate <= 0 {
		return 0, nil
	}

	// 单人上限检查：精确截断到剩余额度
	if s.settingService != nil {
		if perInviteeCap := s.settingService.GetAffiliateRebatePerInviteeCap(ctx); perInviteeCap > 0 {
			existing, err := s.repo.GetAccruedRebateFromInvitee(ctx, *inviteeSummary.InviterID, inviteeUserID)
			if err != nil {
				return 0, err
			}
			if existing >= perInviteeCap {
				return 0, nil
			}
			if remaining := perInviteeCap - existing; rebate > remaining {
				rebate = roundTo(remaining, 8)
			}
		}
	}

	var freezeHours int
	if s.settingService != nil {
		freezeHours = s.settingService.GetAffiliateRebateFreezeHours(ctx)
	}

	applied, err := s.repo.AccrueQuota(ctx, *inviteeSummary.InviterID, inviteeUserID, rebate, freezeHours, sourceOrderID)
	if err != nil {
		return 0, err
	}
	if !applied {
		return 0, nil
	}
	return rebate, nil
}

// resolveRebateRatePercent returns the inviter's exclusive rate when set,
// otherwise the global setting value (clamped to [Min, Max]).
func (s *AffiliateService) resolveRebateRatePercent(ctx context.Context, inviter *AffiliateSummary) float64 {
	if inviter != nil && inviter.AffRebateRatePercent != nil {
		v := *inviter.AffRebateRatePercent
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return s.globalRebateRatePercent(ctx)
		}
		return clampAffiliateRebateRate(v)
	}
	return s.globalRebateRatePercent(ctx)
}

// globalRebateRatePercent reads the system-wide rebate rate via SettingService,
// returning the documented default when SettingService is unavailable.
func (s *AffiliateService) globalRebateRatePercent(ctx context.Context) float64 {
	if s == nil || s.settingService == nil {
		return AffiliateRebateRateDefault
	}
	return s.settingService.GetAffiliateRebateRatePercent(ctx)
}

// globalRebateFreezeHours 读取全局返利冻结小时数；SettingService 未配置时返回默认值。
func (s *AffiliateService) globalRebateFreezeHours(ctx context.Context) int {
	if s == nil || s.settingService == nil {
		return AffiliateRebateFreezeHoursDefault
	}
	return s.settingService.GetAffiliateRebateFreezeHours(ctx)
}

func (s *AffiliateService) TransferAffiliateQuota(ctx context.Context, userID int64) (float64, float64, error) {
	if s == nil || s.repo == nil {
		return 0, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := s.checkAffiliateAccessAllowed(ctx, userID); err != nil {
		return 0, 0, err
	}

	transferred, balance, err := s.repo.TransferQuotaToBalance(ctx, userID)
	if err != nil {
		return 0, 0, err
	}
	if transferred > 0 {
		s.invalidateAffiliateCaches(ctx, userID)
	}
	return transferred, balance, nil
}

// TransferAffiliateQuotaAmount 将已解冻的返利额度转入用户余额。
// amount == nil 表示全部转出；amount != nil 表示指定金额部分转出（要求 > 0 且最多 2 位小数）。
func (s *AffiliateService) TransferAffiliateQuotaAmount(ctx context.Context, userID int64, amount *float64) (*AffiliateTransferResult, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := s.checkAffiliateAccessAllowed(ctx, userID); err != nil {
		return nil, err
	}

	var normalizedAmount *float64
	if amount != nil {
		v := *amount
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v >= affiliateMaxDecimalAmount || !isAtMostTwoDecimals(v) {
			return nil, ErrAffiliateTransferAmountInvalid
		}
		rounded := roundTo(v, 2)
		if rounded <= 0 {
			return nil, ErrAffiliateTransferAmountInvalid
		}
		normalizedAmount = &rounded
	}

	res, err := s.repo.TransferQuotaToBalanceAmount(ctx, userID, normalizedAmount)
	if err != nil {
		return nil, err
	}
	if res != nil && res.TransferredQuota > 0 {
		s.invalidateAffiliateCaches(ctx, userID)
	}
	return res, nil
}

// isActiveTeamMember 判断用户当前是否为活跃普通团队成员（TeamRoleMember）。
// 个人账号与团队管理员（TeamRoleOwner）返回 false，可正常使用邀请返利。
func (s *AffiliateService) isActiveTeamMember(ctx context.Context, userID int64) bool {
	if s == nil || s.teamAuthReader == nil || userID <= 0 {
		return false
	}
	m, err := s.teamAuthReader.GetActiveMembershipByUserID(ctx, userID)
	return err == nil && m != nil && m.Status == TeamMemberStatusActive && m.Role == TeamRoleMember
}

// checkAffiliateAccessAllowed 校验用户是否允许访问邀请返利能力。
// 仅拦截活跃普通团队成员（TeamRoleMember），放行个人账号与团队管理员（TeamRoleOwner）。
func (s *AffiliateService) checkAffiliateAccessAllowed(ctx context.Context, userID int64) error {
	if s.isActiveTeamMember(ctx, userID) {
		return ErrTeamMemberAffiliateDisabled
	}
	return nil
}

// ListUserRebateRecords 分页返回当前用户的返利入账明细（先懒解冻，邮箱脱敏并标注冻结/可提现状态）。
func (s *AffiliateService) ListUserRebateRecords(ctx context.Context, userID int64, page, pageSize int) ([]UserAffiliateRebateItem, int64, error) {
	if userID <= 0 {
		return nil, 0, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := s.checkAffiliateAccessAllowed(ctx, userID); err != nil {
		return nil, 0, err
	}
	// 先懒解冻已到期的冻结返利（尽力而为，不阻断查询）
	_, _ = s.repo.ThawFrozenQuota(ctx, userID)

	page, pageSize = normalizeAffiliatePagination(page, pageSize)
	items, total, err := s.repo.ListUserRebateRecords(ctx, userID, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	now := time.Now()
	for i := range items {
		items[i].InviteeEmail = maskEmail(items[i].InviteeEmail)
		if items[i].FrozenUntil != nil && now.Before(*items[i].FrozenUntil) {
			items[i].Status = "frozen"
		} else {
			items[i].Status = "available"
		}
	}
	return items, total, nil
}

// ListUserWithdrawalRecords 分页返回当前用户的提现申请、转余额与旧线下提现记录（已去重）。
func (s *AffiliateService) ListUserWithdrawalRecords(ctx context.Context, userID int64, page, pageSize int) ([]UserAffiliateWithdrawalItem, int64, error) {
	if userID <= 0 {
		return nil, 0, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := s.checkAffiliateAccessAllowed(ctx, userID); err != nil {
		return nil, 0, err
	}
	page, pageSize = normalizeAffiliatePagination(page, pageSize)
	return s.repo.ListUserWithdrawalRecords(ctx, userID, page, pageSize)
}

// SubmitAlipayWithdrawRequest 校验入参并提交用户支付宝提现申请（单事务防并发双花）。
func (s *AffiliateService) SubmitAlipayWithdrawRequest(ctx context.Context, userID int64, input CreateAffiliateWithdrawRequestInput) (*AffiliateWithdrawRequestResult, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := s.checkAffiliateAccessAllowed(ctx, userID); err != nil {
		return nil, err
	}
	if math.IsNaN(input.Amount) || math.IsInf(input.Amount, 0) || input.Amount >= affiliateMaxDecimalAmount || !isAtMostTwoDecimals(input.Amount) {
		return nil, ErrAffiliateWithdrawAmountInvalid
	}
	amount := roundTo(input.Amount, 2)
	if amount < AffiliateAlipayMinWithdrawAmount {
		return nil, ErrAffiliateAlipayMinAmount
	}

	account := strings.TrimSpace(input.AlipayAccount)
	realName := strings.TrimSpace(input.AlipayRealName)
	accountLen := utf8.RuneCountInString(account)
	realNameLen := utf8.RuneCountInString(realName)
	if accountLen < AffiliateAlipayAccountMinLength || accountLen > AffiliateAlipayAccountMaxLength ||
		realNameLen < AffiliateAlipayRealNameMinLength || realNameLen > AffiliateAlipayRealNameMaxLength {
		return nil, ErrAffiliateAlipayInfoInvalid
	}

	return s.repo.CreateWithdrawRequest(ctx, userID, amount, account, realName)
}

func isAtMostTwoDecimals(v float64) bool {
	scaled := v * 100
	return math.Abs(scaled-math.Round(scaled)) < 1e-6
}

func normalizeAffiliatePagination(page, pageSize int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func (s *AffiliateService) listInvitees(ctx context.Context, inviterID int64) ([]AffiliateInvitee, error) {
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	invitees, err := s.repo.ListInvitees(ctx, inviterID, affiliateInviteesLimit)
	if err != nil {
		return nil, err
	}
	for i := range invitees {
		invitees[i].Email = maskEmail(invitees[i].Email)
	}
	return invitees, nil
}

func roundTo(v float64, scale int) float64 {
	factor := math.Pow10(scale)
	return math.Round(v*factor) / factor
}

func maskEmail(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return ""
	}
	at := strings.Index(email, "@")
	if at <= 0 || at >= len(email)-1 {
		return "***"
	}

	local := email[:at]
	domain := email[at+1:]
	dot := strings.LastIndex(domain, ".")

	maskedLocal := maskSegment(local)
	if dot <= 0 || dot >= len(domain)-1 {
		return maskedLocal + "@" + maskSegment(domain)
	}

	domainName := domain[:dot]
	tld := domain[dot:]
	return maskedLocal + "@" + maskSegment(domainName) + tld
}

func maskSegment(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return "***"
	}
	if len(r) == 1 {
		return string(r[0]) + "***"
	}
	return string(r[0]) + "***"
}

func (s *AffiliateService) invalidateAffiliateCaches(ctx context.Context, userID int64) {
	if s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, userID)
	}
	if s.billingCacheService != nil {
		if err := s.billingCacheService.InvalidateUserBalance(ctx, userID); err != nil {
			logger.LegacyPrintf("service.affiliate", "[Affiliate] Failed to invalidate billing cache for user %d: %v", userID, err)
		}
	}
}

// =========================
// Admin: 专属配置管理
// =========================

// validateExclusiveRate ensures a per-user override is finite and within
// [Min, Max]. nil is always valid (means "clear / fall back to global").
func validateExclusiveRate(ratePercent *float64) error {
	if ratePercent == nil {
		return nil
	}
	v := *ratePercent
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return infraerrors.BadRequest("INVALID_RATE", "invalid rebate rate")
	}
	if v < AffiliateRebateRateMin || v > AffiliateRebateRateMax {
		return infraerrors.BadRequest("INVALID_RATE", "rebate rate out of range")
	}
	return nil
}

// AdminUpdateUserAffCode 管理员改写用户的邀请码（专属邀请码）。
func (s *AffiliateService) AdminUpdateUserAffCode(ctx context.Context, userID int64, rawCode string) error {
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := s.checkAffiliateAccessAllowed(ctx, userID); err != nil {
		return err
	}
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if !isValidAffiliateCodeFormat(code) {
		return ErrAffiliateCodeInvalid
	}
	return s.repo.UpdateUserAffCode(ctx, userID, code)
}

// AdminResetUserAffCode 重置用户邀请码为系统随机码。
func (s *AffiliateService) AdminResetUserAffCode(ctx context.Context, userID int64) (string, error) {
	if s == nil || s.repo == nil {
		return "", infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := s.checkAffiliateAccessAllowed(ctx, userID); err != nil {
		return "", err
	}
	return s.repo.ResetUserAffCode(ctx, userID)
}

// AdminSetUserRebateRate 设置/清除用户专属返利比例。ratePercent==nil 表示清除。
func (s *AffiliateService) AdminSetUserRebateRate(ctx context.Context, userID int64, ratePercent *float64) error {
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := validateExclusiveRate(ratePercent); err != nil {
		return err
	}
	return s.repo.SetUserRebateRate(ctx, userID, ratePercent)
}

// AdminBatchSetUserRebateRate 批量设置/清除用户专属返利比例。
func (s *AffiliateService) AdminBatchSetUserRebateRate(ctx context.Context, userIDs []int64, ratePercent *float64) error {
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := validateExclusiveRate(ratePercent); err != nil {
		return err
	}
	cleaned := make([]int64, 0, len(userIDs))
	for _, uid := range userIDs {
		if uid > 0 {
			cleaned = append(cleaned, uid)
		}
	}
	if len(cleaned) == 0 {
		return nil
	}
	return s.repo.BatchSetUserRebateRate(ctx, cleaned, ratePercent)
}

// AdminWithdrawQuota 登记一笔已在站外打款的线下提现：从用户可提取返利额度
// 中扣除 amount，并写入 action=withdraw 的流水。冻结期内的额度不可扣除。
// 金额按返利流水精度保留 8 位小数，舍入后必须为正。
//
// idempotencyKey 标识一次登记且必填：同一个键只扣减一次，重复请求在用户与金额
// 一致时返回首次登记的结果，不一致时返回 ErrIdempotencyKeyConflict。
func (s *AffiliateService) AdminWithdrawQuota(ctx context.Context, userID int64, amount float64, idempotencyKey string) (*AffiliateWithdrawResult, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	key, err := NormalizeIdempotencyKey(idempotencyKey)
	if err != nil {
		return nil, err
	}
	if key == "" {
		return nil, ErrIdempotencyKeyRequired
	}
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil, ErrAffiliateWithdrawAmountInvalid
	}
	amount = roundTo(amount, 8)
	if amount <= 0 || math.IsInf(amount, 0) {
		return nil, ErrAffiliateWithdrawAmountInvalid
	}
	return s.repo.WithdrawQuota(ctx, userID, amount, affiliateWithdrawOperationID(key))
}

// affiliateWithdrawOperationID 把线下提现登记的幂等键映射为流水的 operation_id，
// 同一个键始终得到同一个值。
func affiliateWithdrawOperationID(idempotencyKey string) string {
	sum := sha256.Sum256([]byte("admin.affiliates.withdraw\x00" + idempotencyKey))
	return hex.EncodeToString(sum[:])
}

// AdminListCustomUsers 列出有专属配置的用户。
func (s *AffiliateService) AdminListCustomUsers(ctx context.Context, filter AffiliateAdminFilter) ([]AffiliateAdminEntry, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ListUsersWithCustomSettings(ctx, filter)
}

func (s *AffiliateService) AdminListInviteRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateInviteRecord, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ListAffiliateInviteRecords(ctx, normalizeAffiliateRecordFilter(filter))
}

func (s *AffiliateService) AdminListRebateRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateRebateRecord, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ListAffiliateRebateRecords(ctx, normalizeAffiliateRecordFilter(filter))
}

func (s *AffiliateService) AdminListTransferRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateTransferRecord, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ListAffiliateTransferRecords(ctx, normalizeAffiliateRecordFilter(filter))
}

func (s *AffiliateService) AdminGetUserOverview(ctx context.Context, userID int64) (*AffiliateUserOverview, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	overview, err := s.repo.GetAffiliateUserOverview(ctx, userID)
	if err != nil {
		return nil, err
	}
	if overview != nil {
		if !overview.RebateRateCustom {
			overview.RebateRatePercent = s.globalRebateRatePercent(ctx)
		}
		overview.RebateRatePercent = clampAffiliateRebateRate(overview.RebateRatePercent)
	}
	return overview, nil
}

// AdminListWithdrawRequests 分页列出支付宝提现申请。
func (s *AffiliateService) AdminListWithdrawRequests(ctx context.Context, filter AffiliateWithdrawRequestFilter) ([]AffiliateWithdrawRequestRecord, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	filter.Page, filter.PageSize = normalizeAffiliatePagination(filter.Page, filter.PageSize)
	filter.Search = strings.TrimSpace(filter.Search)
	filter.Status = strings.ToLower(strings.TrimSpace(filter.Status))
	if filter.Status != "" &&
		filter.Status != AffiliateWithdrawStatusPending &&
		filter.Status != AffiliateWithdrawStatusPaid &&
		filter.Status != AffiliateWithdrawStatusRejected {
		return nil, 0, ErrAffiliateWithdrawStatusInvalid
	}
	return s.repo.ListAdminWithdrawRequests(ctx, filter)
}

// AdminMarkWithdrawRequestPaid 管理员确认已完成线下支付宝打款，将申请置为已转账并记录提现流水。
func (s *AffiliateService) AdminMarkWithdrawRequestPaid(ctx context.Context, requestID, adminUserID int64, adminNote string) (*AffiliateWithdrawRequestRecord, error) {
	if requestID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_REQUEST_ID", "invalid withdraw request id")
	}
	if adminUserID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid admin user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	note := strings.TrimSpace(adminNote)
	if utf8.RuneCountInString(note) > AffiliateAdminNoteMaxLength {
		return nil, ErrAffiliateAdminNoteTooLong
	}
	return s.repo.MarkWithdrawRequestPaid(ctx, requestID, adminUserID, note)
}

// AdminRejectWithdrawRequest 管理员驳回提现申请并将提现金额原子退回用户可提现返利额度。
func (s *AffiliateService) AdminRejectWithdrawRequest(ctx context.Context, requestID, adminUserID int64, adminNote string) (*AffiliateWithdrawRequestRecord, error) {
	if requestID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_REQUEST_ID", "invalid withdraw request id")
	}
	if adminUserID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid admin user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	note := strings.TrimSpace(adminNote)
	noteLen := utf8.RuneCountInString(note)
	if noteLen == 0 {
		return nil, ErrAffiliateRejectReasonRequired
	}
	if noteLen > AffiliateAdminNoteMaxLength {
		return nil, ErrAffiliateAdminNoteTooLong
	}
	return s.repo.RejectWithdrawRequest(ctx, requestID, adminUserID, note)
}

func normalizeAffiliateRecordFilter(filter AffiliateRecordFilter) AffiliateRecordFilter {
	filter.Page, filter.PageSize = normalizeAffiliatePagination(filter.Page, filter.PageSize)
	filter.Search = strings.TrimSpace(filter.Search)
	filter.SortBy = strings.TrimSpace(filter.SortBy)
	return filter
}
