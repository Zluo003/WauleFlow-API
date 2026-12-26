//go:build unit

package service

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type teamUnitSettingRepo struct {
	SettingRepository
	values map[string]string
}

func (r *teamUnitSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	if v, ok := r.values[key]; ok {
		return v, nil
	}
	return "", ErrSettingNotFound
}

func (r *teamUnitSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

type teamUnitActiveReader struct {
	byUser map[int64]*TeamActiveMembership
}

func (r *teamUnitActiveReader) GetActiveMembershipByUserID(_ context.Context, userID int64) (*TeamActiveMembership, error) {
	if r == nil || r.byUser == nil {
		return nil, nil
	}
	m := r.byUser[userID]
	if m == nil {
		return nil, nil
	}
	cp := *m
	return &cp, nil
}

type teamUnitRedeemRepo struct {
	RedeemCodeRepository
	codes map[string]*RedeemCode
}

func (r *teamUnitRedeemRepo) GetByCode(_ context.Context, code string) (*RedeemCode, error) {
	c, ok := r.codes[code]
	if !ok || c == nil {
		return nil, ErrRedeemCodeNotFound
	}
	cp := *c
	return &cp, nil
}

type teamUnitAffiliateRepo struct {
	AffiliateRepository
	transferCalled bool
}

func (r *teamUnitAffiliateRepo) TransferQuotaToBalance(context.Context, int64) (float64, float64, error) {
	r.transferCalled = true
	return 10, 10, nil
}

type teamUnitEmailCache struct {
	EmailCache
	mu    sync.Mutex
	codes map[string]*VerificationCodeData
}

func (c *teamUnitEmailCache) GetVerificationCode(_ context.Context, email string) (*VerificationCodeData, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.codes[email]
	if !ok || d == nil {
		return nil, nil
	}
	cp := *d
	return &cp, nil
}

func (c *teamUnitEmailCache) SetVerificationCode(_ context.Context, email string, data *VerificationCodeData, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.codes == nil {
		c.codes = map[string]*VerificationCodeData{}
	}
	cp := *data
	c.codes[email] = &cp
	return nil
}

func (c *teamUnitEmailCache) DeleteVerificationCode(_ context.Context, email string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.codes, email)
	return nil
}

func (c *teamUnitEmailCache) IncrVerificationCodeAttempts(_ context.Context, email string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.codes[email]
	if !ok || d == nil {
		return 0, ErrInvalidVerifyCode
	}
	d.Attempts++
	return d.Attempts, nil
}

type teamUnitUserRepo struct {
	UserRepository
	users           map[string]*User
	updatedPassword string
}

func (r *teamUnitUserRepo) GetByEmail(_ context.Context, email string) (*User, error) {
	u, ok := r.users[email]
	if !ok || u == nil {
		return nil, ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

func (r *teamUnitUserRepo) Update(_ context.Context, user *User, fields UserUpdateFields) error {
	if fields.PasswordHash {
		r.updatedPassword = user.PasswordHash
		if existing := r.users[user.Email]; existing != nil {
			existing.PasswordHash = user.PasswordHash
		}
	}
	return nil
}

type teamUnitRefreshCache struct {
	RefreshTokenCache
	revokedUserIDs []int64
}

func (c *teamUnitRefreshCache) DeleteUserRefreshTokens(_ context.Context, userID int64) error {
	c.revokedUserIDs = append(c.revokedUserIDs, userID)
	return nil
}

type teamUnitRepo struct {
	TeamRepository
	membership    *TeamActiveMembership
	pendingInvCnt int
	latestApp     *TeamApplication
}

func (r *teamUnitRepo) GetActiveMembershipByUserID(context.Context, int64) (*TeamActiveMembership, error) {
	if r.membership == nil {
		return nil, nil
	}
	cp := *r.membership
	return &cp, nil
}

func (r *teamUnitRepo) CountPendingReceivedInvitations(context.Context, int64) (int, error) {
	return r.pendingInvCnt, nil
}

func (r *teamUnitRepo) GetLatestApplicationByApplicant(context.Context, int64) (*TeamApplication, error) {
	if r.latestApp == nil {
		return nil, nil
	}
	cp := *r.latestApp
	return &cp, nil
}

type teamUnitBillingBatchRepo struct {
	mu      sync.Mutex
	batches [][]UsageBillingCommand
}

func (r *teamUnitBillingBatchRepo) Apply(_ context.Context, cmd *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	r.mu.Lock()
	r.batches = append(r.batches, []UsageBillingCommand{*cmd})
	r.mu.Unlock()
	return &UsageBillingApplyResult{Applied: true}, nil
}

func (r *teamUnitBillingBatchRepo) ApplyBatch(_ context.Context, cmds []*UsageBillingCommand) ([]UsageBillingBatchOutcome, error) {
	batch := make([]UsageBillingCommand, 0, len(cmds))
	outcomes := make([]UsageBillingBatchOutcome, len(cmds))
	for i, cmd := range cmds {
		batch = append(batch, *cmd)
		outcomes[i] = UsageBillingBatchOutcome{Result: &UsageBillingApplyResult{Applied: true}}
	}
	r.mu.Lock()
	r.batches = append(r.batches, batch)
	r.mu.Unlock()
	return outcomes, nil
}

func (r *teamUnitBillingBatchRepo) ReserveBatchImageBalance(context.Context, *BatchImageBalanceHoldCommand) (*BatchImageBalanceHoldResult, error) {
	return nil, nil
}

func (r *teamUnitBillingBatchRepo) CaptureBatchImageBalance(context.Context, *BatchImageBalanceHoldCommand) (*BatchImageBalanceHoldResult, error) {
	return nil, nil
}

func (r *teamUnitBillingBatchRepo) ReleaseBatchImageBalance(context.Context, *BatchImageBalanceHoldCommand) (*BatchImageBalanceHoldResult, error) {
	return nil, nil
}

func TestUsageBillingLaneCombiner_IsolatesPersonalAndTeamMemberLanes(t *testing.T) {
	repo := &teamUnitBillingBatchRepo{}
	combiner := NewUsageBillingLaneCombiner(repo)
	teamID := int64(10)
	tmID := int64(88)

	personalCmd := &UsageBillingCommand{
		RequestID:          "req-personal-1",
		APIKeyID:           100,
		UserID:             42,
		BillingType:        BillingTypeBalance,
		BalanceCost:        1.25,
		BillingLedgerScope: BillingLedgerScopePersonal,
	}
	teamCmd := &UsageBillingCommand{
		RequestID:          "req-team-1",
		APIKeyID:           100,
		UserID:             42,
		BillingType:        BillingTypeBalance,
		BalanceCost:        2.50,
		BillingLedgerScope: BillingLedgerScopeTeamMember,
		TeamID:             &teamID,
		TeamMemberID:       &tmID,
	}

	require.NotEqual(t, laneKeyForCommand(personalCmd), laneKeyForCommand(teamCmd))
	require.NotEqual(t, buildUsageBillingFingerprint(personalCmd), buildUsageBillingFingerprint(teamCmd))
	require.False(t, personalCmd.IsTeamMemberLedger())
	require.True(t, teamCmd.IsTeamMemberLedger())

	// 同一 UserID 的个人和团队账本并发执行时必须走各自独立的 lane，绝不混入同一批
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		res, err := combiner.Apply(context.Background(), personalCmd)
		require.NoError(t, err)
		require.True(t, res.Applied)
	}()
	go func() {
		defer wg.Done()
		res, err := combiner.Apply(context.Background(), teamCmd)
		require.NoError(t, err)
		require.True(t, res.Applied)
	}()
	wg.Wait()

	repo.mu.Lock()
	defer repo.mu.Unlock()
	for _, batch := range repo.batches {
		if len(batch) > 1 {
			firstScope := batch[0].NormalizedLedgerScope()
			for _, item := range batch[1:] {
				require.Equal(t, firstScope, item.NormalizedLedgerScope(), "personal and team_member ledgers must never mix in one batch")
			}
		}
	}
}

func TestPureRechargeHardGuards_PaymentRedeemAndAffiliate(t *testing.T) {
	ctx := context.Background()
	settingSvc := NewSettingService(&teamUnitSettingRepo{
		values: map[string]string{
			SettingKeySubscriptionEnabled: "false",
		},
	}, &config.Config{})

	teamMemberReader := &teamUnitActiveReader{
		byUser: map[int64]*TeamActiveMembership{
			301: {
				TeamID:       10,
				TeamStatus:   TeamStatusActive,
				OwnerUserID:  99,
				TeamMemberID: 501,
				Role:         TeamRoleMember,
				Status:       TeamMemberStatusActive,
			},
		},
	}

	t.Run("payment validateOrderInput blocks subscription when disabled and blocks team member recharge", func(t *testing.T) {
		paySvc := &PaymentService{}
		paySvc.SetPolicyDeps(settingSvc, teamMemberReader)
		payCfg := &PaymentConfig{Enabled: true, MinAmount: 1, MaxAmount: 1000}

		_, errSub := paySvc.validateOrderInput(ctx, CreateOrderRequest{
			UserID:      100,
			OrderType:   payment.OrderTypeSubscription,
			PlanID:      1,
			PaymentType: payment.TypeAlipay,
		}, payCfg)
		require.Error(t, errSub)
		var appErr *infraerrors.ApplicationError
		require.ErrorAs(t, errSub, &appErr)
		require.Equal(t, int32(http.StatusForbidden), appErr.Code)
		require.Equal(t, "SUBSCRIPTION_DISABLED", appErr.Reason)

		_, errTeam := paySvc.validateOrderInput(ctx, CreateOrderRequest{
			UserID:      301,
			OrderType:   payment.OrderTypeBalance,
			Amount:      10,
			PaymentType: payment.TypeAlipay,
		}, payCfg)
		require.Error(t, errTeam)
		require.ErrorAs(t, errTeam, &appErr)
		require.Equal(t, int32(http.StatusForbidden), appErr.Code)
		require.Equal(t, "TEAM_MEMBER_RECHARGE_DISABLED", appErr.Reason)
	})

	t.Run("redeem blocks subscription code when disabled and blocks balance code for team member", func(t *testing.T) {
		gid := int64(5)
		redeemRepo := &teamUnitRedeemRepo{
			codes: map[string]*RedeemCode{
				"SUB-CODE-1": {ID: 1, Code: "SUB-CODE-1", Type: RedeemTypeSubscription, GroupID: &gid, Status: StatusUnused, Value: 30},
				"BAL-CODE-1": {ID: 2, Code: "BAL-CODE-1", Type: RedeemTypeBalance, Status: StatusUnused, Value: 20},
			},
		}
		redeemSvc := NewRedeemService(redeemRepo, nil, nil, nil, nil, nil, nil, nil)
		redeemSvc.SetPolicyDeps(settingSvc, teamMemberReader)

		_, errSub := redeemSvc.Redeem(ctx, 100, "SUB-CODE-1")
		require.Error(t, errSub)
		var appErr *infraerrors.ApplicationError
		require.ErrorAs(t, errSub, &appErr)
		require.Equal(t, int32(http.StatusForbidden), appErr.Code)
		require.Equal(t, "SUBSCRIPTION_DISABLED", appErr.Reason)

		_, errTeam := redeemSvc.Redeem(ctx, 301, "BAL-CODE-1")
		require.Error(t, errTeam)
		require.ErrorAs(t, errTeam, &appErr)
		require.Equal(t, int32(http.StatusForbidden), appErr.Code)
		require.Equal(t, "TEAM_MEMBER_RECHARGE_DISABLED", appErr.Reason)
	})

	t.Run("affiliate transfer blocks team member with 403 TEAM_MEMBER_AFFILIATE_DISABLED", func(t *testing.T) {
		affRepo := &teamUnitAffiliateRepo{}
		affSvc := NewAffiliateService(affRepo, settingSvc, nil, nil)
		affSvc.SetTeamAuthReader(teamMemberReader)

		_, _, err := affSvc.TransferAffiliateQuota(ctx, 301)
		require.Error(t, err)
		var appErr *infraerrors.ApplicationError
		require.ErrorAs(t, err, &appErr)
		require.Equal(t, int32(http.StatusForbidden), appErr.Code)
		require.Equal(t, "TEAM_MEMBER_AFFILIATE_DISABLED", appErr.Reason)
		require.False(t, affRepo.transferCalled)
	})
}

func TestResetPasswordByCode_UsesIsolatedCacheKeyAndRevokesSessions(t *testing.T) {
	ctx := context.Background()
	email := "reset-user@example.com"
	settingRepo := &teamUnitSettingRepo{
		values: map[string]string{
			SettingKeyEmailVerifyEnabled:   "true",
			SettingKeyPasswordResetEnabled: "true",
		},
	}
	settingSvc := NewSettingService(settingRepo, &config.Config{})

	emailCache := &teamUnitEmailCache{
		codes: map[string]*VerificationCodeData{
			// 注册场景同邮箱验证码，绝不能被重置密码接口误用
			email: {
				Code:      "111111",
				CreatedAt: time.Now(),
				ExpiresAt: time.Now().Add(10 * time.Minute),
			},
			// 重置密码隔离缓存键 pwdreset:<email>
			PasswordResetVerifyCodeCacheKey(email): {
				Code:      "654321",
				CreatedAt: time.Now(),
				ExpiresAt: time.Now().Add(10 * time.Minute),
			},
		},
	}
	emailSvc := NewEmailService(settingRepo, emailCache)

	userRepo := &teamUnitUserRepo{
		users: map[string]*User{
			email: {
				ID:           701,
				Email:        email,
				Status:       StatusActive,
				PasswordHash: "old-hash",
			},
		},
	}
	refreshCache := &teamUnitRefreshCache{}
	authSvc := NewAuthService(nil, userRepo, nil, refreshCache, &config.Config{}, settingSvc, emailSvc, nil, nil, nil, nil, nil, nil)

	// 注册场景验证码不能用于重置密码
	errWrongScene := authSvc.ResetPasswordByCode(ctx, email, "111111", "NewStrongPass!2026")
	require.Error(t, errWrongScene)
	require.Empty(t, userRepo.updatedPassword)

	// 重置密码隔离验证码成功修改密码并吊销全端 Refresh Session
	errOK := authSvc.ResetPasswordByCode(ctx, email, "654321", "NewStrongPass!2026")
	require.NoError(t, errOK)
	require.NotEmpty(t, userRepo.updatedPassword)
	require.NotEqual(t, "old-hash", userRepo.updatedPassword)
	require.Equal(t, []int64{701}, refreshCache.revokedUserIDs)

	// 验证码消费后立即失效，不能重放
	errReplay := authSvc.ResetPasswordByCode(ctx, email, "654321", "AnotherPass!2026")
	require.Error(t, errReplay)
}

func TestTeamService_GetUserProfileTeamSummary_ThreeFieldIdentity(t *testing.T) {
	ctx := context.Background()

	t.Run("personal user", func(t *testing.T) {
		svc := NewTeamService(&teamUnitRepo{pendingInvCnt: 2}, nil, nil, nil)
		s := svc.GetUserProfileTeamSummary(ctx, &User{ID: 1, Balance: 80, FrozenBalance: 20})
		require.Equal(t, AccountTypePersonal, s.AccountType)
		require.True(t, s.RechargeAllowed)
		require.Equal(t, 80.0, s.AvailableBalance)
		require.Equal(t, 20.0, s.FrozenBalance)
		require.Equal(t, 100.0, s.TotalAllocatedBalance)
		require.Equal(t, 2, s.PendingInvitationsCnt)
		require.Nil(t, s.Team)
	})

	t.Run("team owner", func(t *testing.T) {
		svc := NewTeamService(&teamUnitRepo{
			membership: &TeamActiveMembership{
				TeamID:       10,
				TeamName:     "Alpha Studio",
				TeamStatus:   TeamStatusActive,
				OwnerUserID:  2,
				OwnerEmail:   "owner@example.com",
				TeamMemberID: 100,
				Role:         TeamRoleOwner,
				Status:       TeamMemberStatusActive,
			},
		}, nil, nil, nil)
		s := svc.GetUserProfileTeamSummary(ctx, &User{ID: 2, Balance: 500, FrozenBalance: 50})
		require.Equal(t, AccountTypeTeamOwner, s.AccountType)
		require.True(t, s.RechargeAllowed)
		require.Equal(t, 500.0, s.AvailableBalance)
		require.Equal(t, 50.0, s.FrozenBalance)
		require.Equal(t, 550.0, s.TotalAllocatedBalance)
		require.NotNil(t, s.Team)
		require.Equal(t, TeamRoleOwner, s.Team.Role)
		require.Equal(t, 550.0, s.Team.TotalAllocatedBalance)
	})

	t.Run("team member", func(t *testing.T) {
		svc := NewTeamService(&teamUnitRepo{
			membership: &TeamActiveMembership{
				TeamID:           10,
				TeamName:         "Alpha Studio",
				TeamStatus:       TeamStatusActive,
				OwnerUserID:      2,
				OwnerEmail:       "owner@example.com",
				TeamMemberID:     101,
				Role:             TeamRoleMember,
				Status:           TeamMemberStatusActive,
				AllocatedBalance: 35.5,
				FrozenBalance:    4.5,
			},
		}, nil, nil, nil)
		s := svc.GetUserProfileTeamSummary(ctx, &User{ID: 3, Balance: 999, FrozenBalance: 0})
		require.Equal(t, AccountTypeTeamMember, s.AccountType)
		require.False(t, s.RechargeAllowed)
		// 成员界面与计费统一以团队三字段为准，不混入个人 999 余额
		require.Equal(t, 999.0, s.PersonalBalance)
		require.Equal(t, 35.5, s.AvailableBalance)
		require.Equal(t, 4.5, s.FrozenBalance)
		require.Equal(t, 40.0, s.TotalAllocatedBalance)
		require.NotNil(t, s.Team)
		require.Equal(t, 35.5, s.Team.AvailableBalance)
		require.Equal(t, 4.5, s.Team.FrozenBalance)
		require.Equal(t, 40.0, s.Team.TotalAllocatedBalance)
	})
}
