package service

import (
	"context"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

const (
	BalanceHoldStatusActive   = "active"
	BalanceHoldStatusSettled  = "settled"
	BalanceHoldStatusReleased = "released"
	BalanceHoldStatusExpired  = "expired"

	DefaultBalanceHoldTTL = 30 * time.Minute
	VideoBalanceHoldTTL   = 2 * time.Hour

	balanceHoldExtendMinDelta = 5 * time.Minute
)

var (
	ErrBalanceHoldNotFound = infraerrors.NotFound("BALANCE_HOLD_NOT_FOUND", "balance hold not found")
	ErrBalanceHoldInvalid  = infraerrors.BadRequest("BALANCE_HOLD_INVALID", "invalid balance hold parameters")
)

// BalanceHoldRecord 表示 balance_holds 表中的一条通用预冻结台账记录。
type BalanceHoldRecord struct {
	ID             int64          `json:"id"`
	HoldID         string         `json:"hold_id"`
	UserID         int64          `json:"user_id"`
	LedgerScope    string         `json:"ledger_scope"`
	TeamID         *int64         `json:"team_id,omitempty"`
	TeamMemberID   *int64         `json:"team_member_id,omitempty"`
	OwnerUserID    *int64         `json:"owner_user_id,omitempty"`
	BizType        string         `json:"biz_type"`
	BizID          string         `json:"biz_id"`
	IdempotencyKey string         `json:"idempotency_key"`
	HoldAmount     float64        `json:"hold_amount"`
	SettledAmount  float64        `json:"settled_amount"`
	Status         string         `json:"status"`
	ExpiresAt      time.Time      `json:"expires_at"`
	SettledAt      *time.Time     `json:"settled_at,omitempty"`
	ReleasedAt     *time.Time     `json:"released_at,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`

	IdempotentReplay bool `json:"-"`
}

// ReserveBalanceHoldInput 描述一次原子预冻结请求。
type ReserveBalanceHoldInput struct {
	UserID         int64
	Ledger         BillingLedgerContext
	BizType        string
	BizID          string
	IdempotencyKey string
	HoldAmount     float64
	TTL            time.Duration
	Metadata       map[string]any
}

// BalanceHoldSettlementResult 描述一次结算或释放的结果（含缓存失效所需标识）。
type BalanceHoldSettlementResult struct {
	Hold             *BalanceHoldRecord
	AlreadyFinalized bool
	TeamSettlement   *TeamBalanceHoldSettlement
}

// BalanceHoldRepository 负责 balance_holds 原子事务（严格遵循全局唯一锁序 teams -> users -> team_members -> balance_holds）。
type BalanceHoldRepository interface {
	ReserveBalanceHold(ctx context.Context, record *BalanceHoldRecord) (*BalanceHoldRecord, error)
	SettleBalanceHold(ctx context.Context, holdID string, actualCost float64) (*BalanceHoldSettlementResult, error)
	ReleaseBalanceHold(ctx context.Context, holdID string, targetStatus string) (*BalanceHoldSettlementResult, error)
	GetBalanceHold(ctx context.Context, holdID string) (*BalanceHoldRecord, error)
	ListExpiredActiveHolds(ctx context.Context, now time.Time, limit int) ([]BalanceHoldRecord, error)
	ExtendBalanceHold(ctx context.Context, holdID string, newExpiresAt time.Time) error
}

// BalanceHoldService 编排个人/团队主账号/团队成员通用三段式预冻结、结算与释放，并同步失效余额缓存。
type BalanceHoldService struct {
	repo         BalanceHoldRepository
	billingCache *BillingCacheService
	teamService  *TeamService
	nowFunc      func() time.Time
}

func NewBalanceHoldService(
	repo BalanceHoldRepository,
	billingCache *BillingCacheService,
	teamService *TeamService,
) *BalanceHoldService {
	return &BalanceHoldService{
		repo:         repo,
		billingCache: billingCache,
		teamService:  teamService,
	}
}

func (s *BalanceHoldService) ReserveBalanceHold(ctx context.Context, input ReserveBalanceHoldInput) (*BalanceHoldRecord, error) {
	if s == nil || s.repo == nil {
		return nil, infraerrors.InternalServer("BALANCE_HOLD_UNAVAILABLE", "balance hold service is not initialized")
	}
	if input.UserID <= 0 || strings.TrimSpace(input.BizType) == "" {
		return nil, ErrBalanceHoldInvalid
	}
	holdAmount := QuantizeUsageBillingAmount(input.HoldAmount)
	if holdAmount < 0 {
		return nil, ErrBalanceHoldInvalid
	}
	idemKey := strings.TrimSpace(input.IdempotencyKey)
	if idemKey == "" {
		idemKey = "hold_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	ttl := input.TTL
	if ttl <= 0 {
		ttl = DefaultBalanceHoldTTL
	}

	scope := input.Ledger.NormalizedScope()
	rec := &BalanceHoldRecord{
		HoldID:         "bh_" + strings.ReplaceAll(uuid.NewString(), "-", ""),
		UserID:         input.UserID,
		LedgerScope:    scope,
		TeamID:         input.Ledger.TeamID,
		TeamMemberID:   input.Ledger.TeamMemberID,
		OwnerUserID:    input.Ledger.OwnerUserID,
		BizType:        strings.TrimSpace(input.BizType),
		BizID:          strings.TrimSpace(input.BizID),
		IdempotencyKey: idemKey,
		HoldAmount:     holdAmount,
		Status:         BalanceHoldStatusActive,
		ExpiresAt:      s.nowUTC().Add(ttl),
		Metadata:       input.Metadata,
	}

	reserved, err := s.repo.ReserveBalanceHold(ctx, rec)
	if err != nil {
		return nil, err
	}
	if !reserved.IdempotentReplay {
		s.invalidateAfterChange(ctx, reserved)
	}
	return reserved, nil
}

func (s *BalanceHoldService) SettleBalanceHold(ctx context.Context, holdID string, actualCost float64) (*BalanceHoldSettlementResult, error) {
	if s == nil || s.repo == nil {
		return nil, infraerrors.InternalServer("BALANCE_HOLD_UNAVAILABLE", "balance hold service is not initialized")
	}
	if strings.TrimSpace(holdID) == "" {
		return nil, ErrBalanceHoldInvalid
	}
	cost := QuantizeUsageBillingAmount(actualCost)
	if cost < 0 {
		return nil, ErrBalanceHoldInvalid
	}
	res, err := s.repo.SettleBalanceHold(ctx, strings.TrimSpace(holdID), cost)
	if err != nil {
		return nil, err
	}
	if res != nil && !res.AlreadyFinalized && res.Hold != nil {
		s.invalidateAfterChange(ctx, res.Hold)
	}
	return res, nil
}

func (s *BalanceHoldService) ReleaseBalanceHold(ctx context.Context, holdID string, targetStatus string) (*BalanceHoldSettlementResult, error) {
	if s == nil || s.repo == nil {
		return nil, infraerrors.InternalServer("BALANCE_HOLD_UNAVAILABLE", "balance hold service is not initialized")
	}
	if strings.TrimSpace(holdID) == "" {
		return nil, ErrBalanceHoldInvalid
	}
	if targetStatus != BalanceHoldStatusReleased && targetStatus != BalanceHoldStatusExpired {
		targetStatus = BalanceHoldStatusReleased
	}
	res, err := s.repo.ReleaseBalanceHold(ctx, strings.TrimSpace(holdID), targetStatus)
	if err != nil {
		return nil, err
	}
	if res != nil && !res.AlreadyFinalized && res.Hold != nil {
		s.invalidateAfterChange(ctx, res.Hold)
	}
	return res, nil
}

func (s *BalanceHoldService) ListExpiredActiveHolds(ctx context.Context, now time.Time, limit int) ([]BalanceHoldRecord, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 100
	}
	return s.repo.ListExpiredActiveHolds(ctx, now, limit)
}

// ExtendBalanceHold 顺延活跃冻结记录的有效期（用于长耗时视频任务收到上游存活响应时的心跳续期）。
func (s *BalanceHoldService) ExtendBalanceHold(ctx context.Context, holdID string, newExpiresAt time.Time) error {
	if s == nil || s.repo == nil {
		return nil
	}
	id := strings.TrimSpace(holdID)
	if id == "" || newExpiresAt.IsZero() {
		return nil
	}
	return s.repo.ExtendBalanceHold(ctx, id, newExpiresAt.UTC())
}

func (s *BalanceHoldService) nowUTC() time.Time {
	if s != nil && s.nowFunc != nil {
		return s.nowFunc().UTC()
	}
	return time.Now().UTC()
}

func (s *BalanceHoldService) invalidateAfterChange(ctx context.Context, hold *BalanceHoldRecord) {
	if hold == nil {
		return
	}
	if hold.LedgerScope == BillingLedgerScopeTeamMember && hold.TeamMemberID != nil && *hold.TeamMemberID > 0 {
		if s.teamService != nil {
			var ownerID int64
			if hold.OwnerUserID != nil {
				ownerID = *hold.OwnerUserID
			}
			s.teamService.InvalidateAfterTeamHoldSettlement(ctx, ownerID, hold.UserID, *hold.TeamMemberID)
			return
		}
		if s.billingCache != nil {
			_ = s.billingCache.InvalidateTeamMemberBalance(ctx, *hold.TeamMemberID)
		}
		return
	}
	if s.billingCache != nil {
		_ = s.billingCache.InvalidateUserBalance(ctx, hold.UserID)
	}
}
