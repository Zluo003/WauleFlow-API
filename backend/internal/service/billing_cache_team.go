package service

import (
	"context"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// TeamMemberBalanceCache 是 BillingCache 的可选扩展子接口，提供隔离键 billing:balance:tm:{teamMemberID}。
type TeamMemberBalanceCache interface {
	GetTeamMemberBalance(ctx context.Context, teamMemberID int64) (float64, error)
	SetTeamMemberBalance(ctx context.Context, teamMemberID int64, balance float64) error
	DeductTeamMemberBalance(ctx context.Context, teamMemberID int64, amount float64) error
	InvalidateTeamMemberBalance(ctx context.Context, teamMemberID int64) error
}

// TeamMemberBalanceReader 在团队成员余额缓存未命中时回源读取 team_members.allocated_balance。
type TeamMemberBalanceReader interface {
	GetTeamMemberAllocatedBalance(ctx context.Context, teamMemberID int64) (float64, error)
}

func (s *BillingCacheService) SetTeamBalanceReader(reader TeamMemberBalanceReader) {
	if s == nil {
		return
	}
	s.teamBalanceReader = reader
}

func (s *BillingCacheService) teamMemberCache() (TeamMemberBalanceCache, bool) {
	if s == nil || s.cache == nil {
		return nil, false
	}
	tmCache, ok := s.cache.(TeamMemberBalanceCache)
	return tmCache, ok && tmCache != nil
}

// GetTeamMemberBalance 获取团队成员未冻结可用额度（优先走隔离缓存 billing:balance:tm:{teamMemberID}）。
func (s *BillingCacheService) GetTeamMemberBalance(ctx context.Context, teamMemberID int64) (float64, error) {
	if teamMemberID <= 0 {
		return 0, ErrTeamMemberNotFound
	}
	if tmCache, ok := s.teamMemberCache(); ok {
		if bal, err := tmCache.GetTeamMemberBalance(ctx, teamMemberID); err == nil {
			return bal, nil
		}
	}
	if s.teamBalanceReader == nil {
		return 0, ErrTeamMemberNotFound
	}
	sfKey := fmt.Sprintf("tm:%d", teamMemberID)
	val, err, _ := s.balanceLoadSF.Do(sfKey, func() (any, error) {
		dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), balanceLoadTimeout)
		defer cancel()
		bal, dbErr := s.teamBalanceReader.GetTeamMemberAllocatedBalance(dbCtx, teamMemberID)
		if dbErr != nil {
			return 0.0, dbErr
		}
		if tmCache, ok := s.teamMemberCache(); ok {
			_ = tmCache.SetTeamMemberBalance(dbCtx, teamMemberID, bal)
		}
		return bal, nil
	})
	if err != nil {
		return 0, err
	}
	bal, ok := val.(float64)
	if !ok {
		return 0, fmt.Errorf("unexpected team balance type %T", val)
	}
	return bal, nil
}

func (s *BillingCacheService) DeductTeamMemberBalanceCache(ctx context.Context, teamMemberID int64, amount float64) error {
	if teamMemberID <= 0 {
		return nil
	}
	if tmCache, ok := s.teamMemberCache(); ok {
		return tmCache.DeductTeamMemberBalance(ctx, teamMemberID, amount)
	}
	return nil
}

func (s *BillingCacheService) InvalidateTeamMemberBalance(ctx context.Context, teamMemberID int64) error {
	if teamMemberID <= 0 {
		return nil
	}
	if tmCache, ok := s.teamMemberCache(); ok {
		return tmCache.InvalidateTeamMemberBalance(ctx, teamMemberID)
	}
	return nil
}

func (s *BillingCacheService) checkTeamMemberBalanceEligibility(ctx context.Context, teamMemberID int64) error {
	balance, err := s.GetTeamMemberBalance(ctx, teamMemberID)
	if err != nil {
		if s.circuitBreaker != nil {
			s.circuitBreaker.OnFailure(err)
		}
		logger.LegacyPrintf("service.billing_cache", "ALERT: billing team member balance check failed for tm %d: %v", teamMemberID, err)
		return ErrBillingServiceUnavailable.WithCause(err)
	}
	if s.circuitBreaker != nil {
		s.circuitBreaker.OnSuccess()
	}
	if s.balanceBelowEligibilityThreshold(balance) {
		return ErrInsufficientBalance
	}
	return nil
}
