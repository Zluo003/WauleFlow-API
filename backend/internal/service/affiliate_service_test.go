//go:build unit

package service

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestResolveRebateRatePercent_PerUserOverride verifies that per-inviter
// AffRebateRatePercent overrides the global rate, that NULL falls back to the
// global rate, and that out-of-range exclusive rates are clamped silently.
//
// SettingService is left nil here so globalRebateRatePercent returns the
// documented default (AffiliateRebateRateDefault = 20%) — this exercises the
// fallback path without spinning up a settings stub.
func TestResolveRebateRatePercent_PerUserOverride(t *testing.T) {
	t.Parallel()
	svc := &AffiliateService{}

	// nil exclusive rate → falls back to global default (20%)
	require.InDelta(t, AffiliateRebateRateDefault,
		svc.resolveRebateRatePercent(context.Background(), &AffiliateSummary{}), 1e-9)

	// exclusive rate set → overrides global
	rate := 50.0
	require.InDelta(t, 50.0,
		svc.resolveRebateRatePercent(context.Background(), &AffiliateSummary{AffRebateRatePercent: &rate}), 1e-9)

	// exclusive rate 0 → returns 0 (no rebate, intentional)
	zero := 0.0
	require.InDelta(t, 0.0,
		svc.resolveRebateRatePercent(context.Background(), &AffiliateSummary{AffRebateRatePercent: &zero}), 1e-9)

	// exclusive rate above max → clamped to Max
	tooHigh := 250.0
	require.InDelta(t, AffiliateRebateRateMax,
		svc.resolveRebateRatePercent(context.Background(), &AffiliateSummary{AffRebateRatePercent: &tooHigh}), 1e-9)

	// exclusive rate below min → clamped to Min
	tooLow := -5.0
	require.InDelta(t, AffiliateRebateRateMin,
		svc.resolveRebateRatePercent(context.Background(), &AffiliateSummary{AffRebateRatePercent: &tooLow}), 1e-9)
}

// TestIsEnabled_NilSettingServiceReturnsDefault verifies that IsEnabled
// safely handles a nil settingService dependency by returning the default
// (off). This protects callers from nil-pointer crashes in misconfigured
// environments.
func TestIsEnabled_NilSettingServiceReturnsDefault(t *testing.T) {
	t.Parallel()
	svc := &AffiliateService{}
	require.False(t, svc.IsEnabled(context.Background()))
	require.Equal(t, AffiliateEnabledDefault, svc.IsEnabled(context.Background()))
}

// TestValidateExclusiveRate_BoundaryAndInvalid covers the validator used by
// admin-facing rate setters: nil is always valid (clear), in-range values
// are accepted, NaN/Inf and out-of-range values produce a typed BadRequest.
func TestValidateExclusiveRate_BoundaryAndInvalid(t *testing.T) {
	t.Parallel()
	require.NoError(t, validateExclusiveRate(nil))

	for _, v := range []float64{0, 0.01, 50, 99.99, 100} {
		v := v
		require.NoError(t, validateExclusiveRate(&v), "value %v should be valid", v)
	}

	for _, v := range []float64{-0.01, 100.01, -100, 200} {
		v := v
		require.Error(t, validateExclusiveRate(&v), "value %v should be rejected", v)
	}

	nan := math.NaN()
	require.Error(t, validateExclusiveRate(&nan))
	posInf := math.Inf(1)
	require.Error(t, validateExclusiveRate(&posInf))
	negInf := math.Inf(-1)
	require.Error(t, validateExclusiveRate(&negInf))
}

func TestMaskEmail(t *testing.T) {
	t.Parallel()
	require.Equal(t, "a***@g***.com", maskEmail("alice@gmail.com"))
	require.Equal(t, "x***@d***", maskEmail("x@domain"))
	require.Equal(t, "", maskEmail(""))
}

func TestIsValidAffiliateCodeFormat(t *testing.T) {
	t.Parallel()

	// 邀请码格式校验同时服务于：
	// 1) 系统自动生成的 12 位随机码（A-Z 去 I/O，2-9 去 0/1）
	// 2) 管理员设置的自定义专属码（如 "VIP2026"、"NEW_USER-1"）
	// 因此校验放宽到 [A-Z0-9_-]{4,32}（要求调用方先 ToUpper）。
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"valid canonical 12-char", "ABCDEFGHJKLM", true},
		{"valid all digits 2-9", "234567892345", true},
		{"valid mixed", "A2B3C4D5E6F7", true},
		{"valid admin custom short", "VIP1", true},
		{"valid admin custom with hyphen", "NEW-USER", true},
		{"valid admin custom with underscore", "VIP_2026", true},
		{"valid 32-char max", "ABCDEFGHIJKLMNOPQRSTUVWXYZ012345", true},
		// Previously-excluded chars (I/O/0/1) are now allowed since admins may use them.
		{"letter I now allowed", "IBCDEFGHJKLM", true},
		{"letter O now allowed", "OBCDEFGHJKLM", true},
		{"digit 0 now allowed", "0BCDEFGHJKLM", true},
		{"digit 1 now allowed", "1BCDEFGHJKLM", true},
		{"too short (3 chars)", "ABC", false},
		{"too long (33 chars)", "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456", false},
		{"lowercase rejected (caller must ToUpper first)", "abcdefghjklm", false},
		{"empty", "", false},
		{"utf8 non-ascii", "ÄÄÄÄÄÄ", false}, // bytes out of charset
		{"ascii punctuation .", "ABCDEFGHJK.M", false},
		{"whitespace", "ABCDEFGHJK M", false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, isValidAffiliateCodeFormat(tc.in))
		})
	}
}

type affiliateWithdrawCall struct {
	userID      int64
	amount      float64
	operationID string
}

type affiliateWithdrawRepoStub struct {
	AffiliateRepository
	calls  []affiliateWithdrawCall
	result *AffiliateWithdrawResult
	err    error
}

func (s *affiliateWithdrawRepoStub) WithdrawQuota(_ context.Context, userID int64, amount float64, operationID string) (*AffiliateWithdrawResult, error) {
	s.calls = append(s.calls, affiliateWithdrawCall{userID: userID, amount: amount, operationID: operationID})
	return s.result, s.err
}

const testAffiliateWithdrawKey = "affiliate-withdraw-7-3f2b8c1e"

// TestAdminWithdrawQuota_RejectsInvalidAmount 覆盖线下提现金额校验：非正数、
// NaN/Inf、舍入到 8 位小数后为 0 或溢出的金额都在服务层拒绝，不进入仓储。
func TestAdminWithdrawQuota_RejectsInvalidAmount(t *testing.T) {
	t.Parallel()
	for _, amount := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1), 1e-9, math.MaxFloat64} {
		repo := &affiliateWithdrawRepoStub{}
		svc := &AffiliateService{repo: repo}
		_, err := svc.AdminWithdrawQuota(context.Background(), 1, amount, testAffiliateWithdrawKey)
		require.ErrorIs(t, err, ErrAffiliateWithdrawAmountInvalid, "amount %v", amount)
		require.Empty(t, repo.calls, "amount %v must not reach repository", amount)
	}
}

// TestAdminWithdrawQuota_RejectsInvalidUser 验证缺少目标用户时直接拒绝。
func TestAdminWithdrawQuota_RejectsInvalidUser(t *testing.T) {
	t.Parallel()
	repo := &affiliateWithdrawRepoStub{}
	svc := &AffiliateService{repo: repo}
	_, err := svc.AdminWithdrawQuota(context.Background(), 0, 1, testAffiliateWithdrawKey)
	require.Error(t, err)
	require.Empty(t, repo.calls)
}

// TestAdminWithdrawQuota_RequiresValidIdempotencyKey 验证幂等键必填且须为
// 可见 ASCII、不超过 128 字符；不合格的键不进入仓储。
func TestAdminWithdrawQuota_RequiresValidIdempotencyKey(t *testing.T) {
	t.Parallel()
	cases := []struct {
		key  string
		want error
	}{
		{key: "", want: ErrIdempotencyKeyRequired},
		{key: "   ", want: ErrIdempotencyKeyRequired},
		{key: "has space", want: ErrIdempotencyKeyInvalid},
		{key: "登记", want: ErrIdempotencyKeyInvalid},
		{key: strings.Repeat("k", 129), want: ErrIdempotencyKeyInvalid},
	}
	for _, tc := range cases {
		repo := &affiliateWithdrawRepoStub{}
		svc := &AffiliateService{repo: repo}
		_, err := svc.AdminWithdrawQuota(context.Background(), 1, 1, tc.key)
		require.ErrorIs(t, err, tc.want, "key %q", tc.key)
		require.Empty(t, repo.calls, "key %q must not reach repository", tc.key)
	}
}

// TestAdminWithdrawQuota_DerivesStableOperationID 验证仓储收到的 operation_id
// 由幂等键确定性派生：同一个键（含首尾空白）得到同一个值，不同的键得到不同的值，
// 且不是原始键本身。
func TestAdminWithdrawQuota_DerivesStableOperationID(t *testing.T) {
	t.Parallel()
	repo := &affiliateWithdrawRepoStub{result: &AffiliateWithdrawResult{LedgerID: 1}}
	svc := &AffiliateService{repo: repo}

	for _, key := range []string{testAffiliateWithdrawKey, "  " + testAffiliateWithdrawKey + " ", testAffiliateWithdrawKey + "-2"} {
		_, err := svc.AdminWithdrawQuota(context.Background(), 42, 10, key)
		require.NoError(t, err)
	}

	require.Len(t, repo.calls, 3)
	first := repo.calls[0].operationID
	require.Regexp(t, `^[0-9a-f]{64}$`, first)
	require.NotEqual(t, testAffiliateWithdrawKey, first)
	require.Equal(t, first, repo.calls[1].operationID)
	require.NotEqual(t, first, repo.calls[2].operationID)
}

// TestAdminWithdrawQuota_RoundsAmountToLedgerPrecision 验证金额按 8 位小数舍入后
// 交给仓储，仓储结果原样返回。
func TestAdminWithdrawQuota_RoundsAmountToLedgerPrecision(t *testing.T) {
	t.Parallel()
	want := &AffiliateWithdrawResult{LedgerID: 9, UserID: 42, Amount: 12.34567891}
	repo := &affiliateWithdrawRepoStub{result: want}
	svc := &AffiliateService{repo: repo}

	got, err := svc.AdminWithdrawQuota(context.Background(), 42, 12.3456789149, testAffiliateWithdrawKey)
	require.NoError(t, err)
	require.Same(t, want, got)
	require.Len(t, repo.calls, 1)
	require.Equal(t, int64(42), repo.calls[0].userID)
	require.Equal(t, 12.34567891, repo.calls[0].amount)
}

// TestAdminWithdrawQuota_PropagatesRepositoryErrors 验证额度不足与同键不同参数
// 由仓储判定，服务层原样返回，前端据错误码提示。
func TestAdminWithdrawQuota_PropagatesRepositoryErrors(t *testing.T) {
	t.Parallel()
	for _, want := range []error{ErrAffiliateQuotaInsufficient, ErrIdempotencyKeyConflict} {
		repo := &affiliateWithdrawRepoStub{err: want}
		svc := &AffiliateService{repo: repo}
		_, err := svc.AdminWithdrawQuota(context.Background(), 1, 1, testAffiliateWithdrawKey)
		require.ErrorIs(t, err, want)
	}
}

type affiliateFlowSettingRepoStub struct {
	SettingRepository
	values map[string]string
}

func (s *affiliateFlowSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	if s.values != nil {
		if v, ok := s.values[key]; ok {
			return v, nil
		}
	}
	return "", ErrSettingNotFound
}

type affiliateAuthCacheInvalidatorStub struct {
	invalidated []int64
}

func (s *affiliateAuthCacheInvalidatorStub) InvalidateAuthCacheByKey(context.Context, string) {}

func (s *affiliateAuthCacheInvalidatorStub) InvalidateAuthCacheByUserID(_ context.Context, userID int64) {
	s.invalidated = append(s.invalidated, userID)
}

func (s *affiliateAuthCacheInvalidatorStub) InvalidateAuthCacheByGroupID(context.Context, int64) {}

type affiliateTeamMemberReaderStub struct {
	membership *TeamActiveMembership
	byUser     map[int64]*TeamActiveMembership
}

func (s *affiliateTeamMemberReaderStub) GetActiveMembershipByUserID(_ context.Context, userID int64) (*TeamActiveMembership, error) {
	if s.byUser != nil {
		return s.byUser[userID], nil
	}
	return s.membership, nil
}

type affiliateFlowRepoStub struct {
	AffiliateRepository

	thawCalls    []int64
	ensureCalls  []int64
	summary      *AffiliateSummary
	codeOwners   map[string]*AffiliateSummary
	boundInviter map[int64]int64
	updatedCodes map[int64]string
	resetCalls   []int64
	invitees     []AffiliateInvitee
	pendingQuota float64

	transferCalled bool
	transferUserID int64
	transferAmount *float64
	transferResult *AffiliateTransferResult
	transferErr    error

	rebateItems []UserAffiliateRebateItem
	rebateTotal int64
	rebatePage  int
	rebateSize  int

	withdrawalItems []UserAffiliateWithdrawalItem
	withdrawalTotal int64
	withdrawalPage  int
	withdrawalSize  int

	createReqCalled bool
	createReqUserID int64
	createReqAmount float64
	createReqAcct   string
	createReqName   string
	createReqResult *AffiliateWithdrawRequestResult
	createReqErr    error

	adminListFilter AffiliateWithdrawRequestFilter
	adminListItems  []AffiliateWithdrawRequestRecord
	adminListTotal  int64

	markPaidID    int64
	markPaidAdmin int64
	markPaidNote  string
	markPaidRec   *AffiliateWithdrawRequestRecord
	markPaidErr   error

	rejectID    int64
	rejectAdmin int64
	rejectNote  string
	rejectRec   *AffiliateWithdrawRequestRecord
	rejectErr   error
}

func (r *affiliateFlowRepoStub) ThawFrozenQuota(_ context.Context, userID int64) (float64, error) {
	r.thawCalls = append(r.thawCalls, userID)
	return 0, nil
}

func (r *affiliateFlowRepoStub) EnsureUserAffiliate(_ context.Context, userID int64) (*AffiliateSummary, error) {
	r.ensureCalls = append(r.ensureCalls, userID)
	if r.summary != nil {
		cp := *r.summary
		return &cp, nil
	}
	return &AffiliateSummary{UserID: userID, AffCode: "CODE12345678"}, nil
}

func (r *affiliateFlowRepoStub) GetAffiliateByCode(_ context.Context, code string) (*AffiliateSummary, error) {
	if r.codeOwners != nil {
		if s, ok := r.codeOwners[strings.ToUpper(strings.TrimSpace(code))]; ok && s != nil {
			cp := *s
			return &cp, nil
		}
	}
	return nil, ErrAffiliateProfileNotFound
}

func (r *affiliateFlowRepoStub) BindInviter(_ context.Context, userID, inviterID int64) (bool, error) {
	if r.boundInviter == nil {
		r.boundInviter = map[int64]int64{}
	}
	r.boundInviter[userID] = inviterID
	return true, nil
}

func (r *affiliateFlowRepoStub) UpdateUserAffCode(_ context.Context, userID int64, newCode string) error {
	if r.updatedCodes == nil {
		r.updatedCodes = map[int64]string{}
	}
	r.updatedCodes[userID] = newCode
	return nil
}

func (r *affiliateFlowRepoStub) ResetUserAffCode(_ context.Context, userID int64) (string, error) {
	r.resetCalls = append(r.resetCalls, userID)
	return "NEWCODE12345", nil
}

func (r *affiliateFlowRepoStub) ListInvitees(context.Context, int64, int) ([]AffiliateInvitee, error) {
	out := make([]AffiliateInvitee, len(r.invitees))
	copy(out, r.invitees)
	return out, nil
}

func (r *affiliateFlowRepoStub) GetPendingWithdrawQuota(context.Context, int64) (float64, error) {
	return r.pendingQuota, nil
}

func (r *affiliateFlowRepoStub) TransferQuotaToBalanceAmount(_ context.Context, userID int64, amount *float64) (*AffiliateTransferResult, error) {
	r.transferCalled = true
	r.transferUserID = userID
	if amount != nil {
		v := *amount
		r.transferAmount = &v
	} else {
		r.transferAmount = nil
	}
	return r.transferResult, r.transferErr
}

func (r *affiliateFlowRepoStub) ListUserRebateRecords(_ context.Context, _ int64, page, pageSize int) ([]UserAffiliateRebateItem, int64, error) {
	r.rebatePage = page
	r.rebateSize = pageSize
	out := make([]UserAffiliateRebateItem, len(r.rebateItems))
	copy(out, r.rebateItems)
	return out, r.rebateTotal, nil
}

func (r *affiliateFlowRepoStub) ListUserWithdrawalRecords(_ context.Context, _ int64, page, pageSize int) ([]UserAffiliateWithdrawalItem, int64, error) {
	r.withdrawalPage = page
	r.withdrawalSize = pageSize
	out := make([]UserAffiliateWithdrawalItem, len(r.withdrawalItems))
	copy(out, r.withdrawalItems)
	return out, r.withdrawalTotal, nil
}

func (r *affiliateFlowRepoStub) CreateWithdrawRequest(_ context.Context, userID int64, amount float64, alipayAccount, alipayRealName string) (*AffiliateWithdrawRequestResult, error) {
	r.createReqCalled = true
	r.createReqUserID = userID
	r.createReqAmount = amount
	r.createReqAcct = alipayAccount
	r.createReqName = alipayRealName
	return r.createReqResult, r.createReqErr
}

func (r *affiliateFlowRepoStub) ListAdminWithdrawRequests(_ context.Context, filter AffiliateWithdrawRequestFilter) ([]AffiliateWithdrawRequestRecord, int64, error) {
	r.adminListFilter = filter
	return r.adminListItems, r.adminListTotal, nil
}

func (r *affiliateFlowRepoStub) MarkWithdrawRequestPaid(_ context.Context, requestID, adminUserID int64, adminNote string) (*AffiliateWithdrawRequestRecord, error) {
	r.markPaidID = requestID
	r.markPaidAdmin = adminUserID
	r.markPaidNote = adminNote
	return r.markPaidRec, r.markPaidErr
}

func (r *affiliateFlowRepoStub) RejectWithdrawRequest(_ context.Context, requestID, adminUserID int64, adminNote string) (*AffiliateWithdrawRequestRecord, error) {
	r.rejectID = requestID
	r.rejectAdmin = adminUserID
	r.rejectNote = adminNote
	return r.rejectRec, r.rejectErr
}

func TestGetAffiliateDetail_EnrichesSettingsAndPendingQuota(t *testing.T) {
	t.Parallel()
	settingSvc := NewSettingService(&affiliateFlowSettingRepoStub{
		values: map[string]string{
			SettingKeyAffiliateEnabled:           "true",
			SettingKeyAffiliateRebateRate:        "15",
			SettingKeyAffiliateRebateFreezeHours: "72",
		},
	}, nil)
	repo := &affiliateFlowRepoStub{
		summary: &AffiliateSummary{
			UserID:          7,
			AffCode:         "VIP2026",
			AffCount:        2,
			AffQuota:        128.5,
			AffFrozenQuota:  40.0,
			AffHistoryQuota: 300.0,
		},
		pendingQuota: 100.0,
		invitees: []AffiliateInvitee{
			{UserID: 11, Email: "alice@example.com", Username: "alice", TotalRebate: 25.5},
		},
	}
	svc := NewAffiliateService(repo, settingSvc, nil, nil)

	detail, err := svc.GetAffiliateDetail(context.Background(), 7)
	require.NoError(t, err)
	require.Equal(t, []int64{7}, repo.thawCalls)
	require.True(t, detail.Enabled)
	require.Equal(t, 72, detail.FreezeHours)
	require.InDelta(t, 100.0, detail.AlipayMinWithdrawAmount, 1e-9)
	require.InDelta(t, 100.0, detail.PendingWithdrawQuota, 1e-9)
	require.InDelta(t, 15.0, detail.EffectiveRebateRatePercent, 1e-9)
	require.Len(t, detail.Invitees, 1)
	require.Equal(t, "a***@e***.com", detail.Invitees[0].Email)
}

func TestTransferAffiliateQuotaAmount_FullPartialAndValidation(t *testing.T) {
	t.Parallel()

	t.Run("nil amount transfers full available quota and invalidates cache", func(t *testing.T) {
		repo := &affiliateFlowRepoStub{
			transferResult: &AffiliateTransferResult{
				TransferredQuota: 88.125,
				Balance:          188.125,
				RemainingQuota:   0,
			},
		}
		cache := &affiliateAuthCacheInvalidatorStub{}
		svc := NewAffiliateService(repo, nil, cache, nil)

		res, err := svc.TransferAffiliateQuotaAmount(context.Background(), 9, nil)
		require.NoError(t, err)
		require.True(t, repo.transferCalled)
		require.Nil(t, repo.transferAmount)
		require.InDelta(t, 88.125, res.TransferredQuota, 1e-9)
		require.InDelta(t, 0, res.RemainingQuota, 1e-9)
		require.Equal(t, []int64{9}, cache.invalidated)
	})

	t.Run("partial amount passes rounded 2-decimal value", func(t *testing.T) {
		repo := &affiliateFlowRepoStub{
			transferResult: &AffiliateTransferResult{
				TransferredQuota: 50.25,
				Balance:          150.25,
				RemainingQuota:   49.75,
			},
		}
		svc := NewAffiliateService(repo, nil, nil, nil)
		amt := 50.25
		res, err := svc.TransferAffiliateQuotaAmount(context.Background(), 9, &amt)
		require.NoError(t, err)
		require.NotNil(t, repo.transferAmount)
		require.InDelta(t, 50.25, *repo.transferAmount, 1e-9)
		require.InDelta(t, 49.75, res.RemainingQuota, 1e-9)
	})

	t.Run("rejects invalid partial amounts", func(t *testing.T) {
		for _, amt := range []float64{0, -1, math.NaN(), math.Inf(1), 10.123, 0.001, 1e12} {
			repo := &affiliateFlowRepoStub{}
			svc := NewAffiliateService(repo, nil, nil, nil)
			v := amt
			_, err := svc.TransferAffiliateQuotaAmount(context.Background(), 9, &v)
			require.ErrorIs(t, err, ErrAffiliateTransferAmountInvalid, "amount=%v", amt)
			require.False(t, repo.transferCalled)
		}
	})

	t.Run("blocks active team member from transferring to personal balance", func(t *testing.T) {
		repo := &affiliateFlowRepoStub{}
		svc := NewAffiliateService(repo, nil, nil, nil)
		svc.SetTeamAuthReader(&affiliateTeamMemberReaderStub{
			membership: &TeamActiveMembership{
				Status: TeamMemberStatusActive,
				Role:   TeamRoleMember,
			},
		})
		_, err := svc.TransferAffiliateQuotaAmount(context.Background(), 9, nil)
		require.ErrorIs(t, err, ErrTeamMemberAffiliateDisabled)
		require.False(t, repo.transferCalled)
	})
}

func TestListUserRebateRecords_MasksEmailAndComputesStatus(t *testing.T) {
	t.Parallel()
	future := time.Now().Add(24 * time.Hour)
	past := time.Now().Add(-2 * time.Hour)
	repo := &affiliateFlowRepoStub{
		rebateTotal: 3,
		rebateItems: []UserAffiliateRebateItem{
			{ID: 1, InviteeEmail: "alice@example.com", FrozenUntil: &future, RebateAmount: 10},
			{ID: 2, InviteeEmail: "bob@test.org", FrozenUntil: &past, RebateAmount: 20},
			{ID: 3, InviteeEmail: "carol@mail.cn", FrozenUntil: nil, RebateAmount: 30},
		},
	}
	svc := NewAffiliateService(repo, nil, nil, nil)

	items, total, err := svc.ListUserRebateRecords(context.Background(), 7, 0, 200)
	require.NoError(t, err)
	require.Equal(t, []int64{7}, repo.thawCalls)
	require.Equal(t, 1, repo.rebatePage)
	require.Equal(t, 100, repo.rebateSize)
	require.Equal(t, int64(3), total)
	require.Len(t, items, 3)

	require.Equal(t, "a***@e***.com", items[0].InviteeEmail)
	require.Equal(t, "frozen", items[0].Status)
	require.Equal(t, "b***@t***.org", items[1].InviteeEmail)
	require.Equal(t, "available", items[1].Status)
	require.Equal(t, "c***@m***.cn", items[2].InviteeEmail)
	require.Equal(t, "available", items[2].Status)
}

func TestListUserWithdrawalRecords_NormalizesPagination(t *testing.T) {
	t.Parallel()
	repo := &affiliateFlowRepoStub{
		withdrawalTotal: 2,
		withdrawalItems: []UserAffiliateWithdrawalItem{
			{ID: 1, RecordType: AffiliateWithdrawRecordTypeAlipay, Channel: AffiliateWithdrawChannelAlipay, Amount: 120, Status: AffiliateWithdrawStatusPending},
			{ID: 2, RecordType: AffiliateWithdrawRecordTypeBalance, Channel: "balance", Amount: 30, Status: AffiliateWithdrawStatusCompleted},
		},
	}
	svc := NewAffiliateService(repo, nil, nil, nil)

	items, total, err := svc.ListUserWithdrawalRecords(context.Background(), 7, -1, 500)
	require.NoError(t, err)
	require.Equal(t, 1, repo.withdrawalPage)
	require.Equal(t, 100, repo.withdrawalSize)
	require.Equal(t, int64(2), total)
	require.Len(t, items, 2)
}

func TestSubmitAlipayWithdrawRequest_ValidationAndSuccess(t *testing.T) {
	t.Parallel()

	t.Run("below minimum 100 returns AFFILIATE_ALIPAY_MIN_AMOUNT", func(t *testing.T) {
		for _, amt := range []float64{0, -10, 50, 99.99} {
			repo := &affiliateFlowRepoStub{}
			svc := NewAffiliateService(repo, nil, nil, nil)
			_, err := svc.SubmitAlipayWithdrawRequest(context.Background(), 7, CreateAffiliateWithdrawRequestInput{
				Amount:         amt,
				AlipayAccount:  "user@example.com",
				AlipayRealName: "张三",
			})
			require.ErrorIs(t, err, ErrAffiliateAlipayMinAmount, "amount=%v", amt)
			require.False(t, repo.createReqCalled)
		}
	})

	t.Run("invalid precision or non-finite returns AFFILIATE_WITHDRAW_AMOUNT_INVALID", func(t *testing.T) {
		for _, amt := range []float64{100.123, math.NaN(), math.Inf(1), 1e12} {
			repo := &affiliateFlowRepoStub{}
			svc := NewAffiliateService(repo, nil, nil, nil)
			_, err := svc.SubmitAlipayWithdrawRequest(context.Background(), 7, CreateAffiliateWithdrawRequestInput{
				Amount:         amt,
				AlipayAccount:  "user@example.com",
				AlipayRealName: "张三",
			})
			require.ErrorIs(t, err, ErrAffiliateWithdrawAmountInvalid, "amount=%v", amt)
			require.False(t, repo.createReqCalled)
		}
	})

	t.Run("invalid alipay account or real name length returns AFFILIATE_ALIPAY_INFO_INVALID", func(t *testing.T) {
		cases := []CreateAffiliateWithdrawRequestInput{
			{Amount: 100, AlipayAccount: "ab", AlipayRealName: "张三"},
			{Amount: 100, AlipayAccount: strings.Repeat("a", 129), AlipayRealName: "张三"},
			{Amount: 100, AlipayAccount: "13800138000", AlipayRealName: "张"},
			{Amount: 100, AlipayAccount: "13800138000", AlipayRealName: strings.Repeat("张", 65)},
		}
		for _, tc := range cases {
			repo := &affiliateFlowRepoStub{}
			svc := NewAffiliateService(repo, nil, nil, nil)
			_, err := svc.SubmitAlipayWithdrawRequest(context.Background(), 7, tc)
			require.ErrorIs(t, err, ErrAffiliateAlipayInfoInvalid)
			require.False(t, repo.createReqCalled)
		}
	})

	t.Run("valid request for team owner trims fields and delegates to repository", func(t *testing.T) {
		want := &AffiliateWithdrawRequestResult{
			ID:                   15,
			UserID:               7,
			Channel:              AffiliateWithdrawChannelAlipay,
			Amount:               150.5,
			AlipayAccount:        "13800138000",
			AlipayRealName:       "张三",
			Status:               AffiliateWithdrawStatusPending,
			RemainingQuota:       49.5,
			PendingWithdrawQuota: 150.5,
		}
		repo := &affiliateFlowRepoStub{createReqResult: want}
		svc := NewAffiliateService(repo, nil, nil, nil)
		// 团队管理员允许正常提交支付宝提现申请
		svc.SetTeamAuthReader(&affiliateTeamMemberReaderStub{
			membership: &TeamActiveMembership{Status: TeamMemberStatusActive, Role: TeamRoleOwner},
		})

		got, err := svc.SubmitAlipayWithdrawRequest(context.Background(), 7, CreateAffiliateWithdrawRequestInput{
			Amount:         150.5,
			AlipayAccount:  "  13800138000  ",
			AlipayRealName: " 张三 ",
		})
		require.NoError(t, err)
		require.Same(t, want, got)
		require.True(t, repo.createReqCalled)
		require.Equal(t, int64(7), repo.createReqUserID)
		require.InDelta(t, 150.5, repo.createReqAmount, 1e-9)
		require.Equal(t, "13800138000", repo.createReqAcct)
		require.Equal(t, "张三", repo.createReqName)
	})

	t.Run("blocks active team member from submitting alipay withdraw request", func(t *testing.T) {
		repo := &affiliateFlowRepoStub{}
		svc := NewAffiliateService(repo, nil, nil, nil)
		svc.SetTeamAuthReader(&affiliateTeamMemberReaderStub{
			membership: &TeamActiveMembership{Status: TeamMemberStatusActive, Role: TeamRoleMember},
		})

		_, err := svc.SubmitAlipayWithdrawRequest(context.Background(), 7, CreateAffiliateWithdrawRequestInput{
			Amount:         150,
			AlipayAccount:  "13800138000",
			AlipayRealName: "张三",
		})
		require.ErrorIs(t, err, ErrTeamMemberAffiliateDisabled)
		require.False(t, repo.createReqCalled)
	})
}

func TestAdminWithdrawRequests_ValidationAndActions(t *testing.T) {
	t.Parallel()

	t.Run("list validates status filter", func(t *testing.T) {
		repo := &affiliateFlowRepoStub{
			adminListTotal: 1,
			adminListItems: []AffiliateWithdrawRequestRecord{{ID: 10, Status: AffiliateWithdrawStatusPending}},
		}
		svc := NewAffiliateService(repo, nil, nil, nil)

		_, _, err := svc.AdminListWithdrawRequests(context.Background(), AffiliateWithdrawRequestFilter{Status: "unknown"})
		require.ErrorIs(t, err, ErrAffiliateWithdrawStatusInvalid)

		items, total, err := svc.AdminListWithdrawRequests(context.Background(), AffiliateWithdrawRequestFilter{Status: " PENDING ", Page: 0, PageSize: 200})
		require.NoError(t, err)
		require.Equal(t, int64(1), total)
		require.Len(t, items, 1)
		require.Equal(t, "pending", repo.adminListFilter.Status)
		require.Equal(t, 1, repo.adminListFilter.Page)
		require.Equal(t, 100, repo.adminListFilter.PageSize)
	})

	t.Run("mark paid trims note and enforces length <= 500", func(t *testing.T) {
		repo := &affiliateFlowRepoStub{markPaidRec: &AffiliateWithdrawRequestRecord{ID: 3, Status: AffiliateWithdrawStatusPaid}}
		svc := NewAffiliateService(repo, nil, nil, nil)

		_, err := svc.AdminMarkWithdrawRequestPaid(context.Background(), 3, 1, strings.Repeat("注", 501))
		require.ErrorIs(t, err, ErrAffiliateAdminNoteTooLong)

		rec, err := svc.AdminMarkWithdrawRequestPaid(context.Background(), 3, 1, "  支付宝流水号 20261226  ")
		require.NoError(t, err)
		require.Equal(t, AffiliateWithdrawStatusPaid, rec.Status)
		require.Equal(t, int64(3), repo.markPaidID)
		require.Equal(t, int64(1), repo.markPaidAdmin)
		require.Equal(t, "支付宝流水号 20261226", repo.markPaidNote)

		repoErr := &affiliateFlowRepoStub{markPaidErr: ErrAffiliateWithdrawAlreadyProcessed}
		svcErr := NewAffiliateService(repoErr, nil, nil, nil)
		_, err = svcErr.AdminMarkWithdrawRequestPaid(context.Background(), 3, 1, "")
		require.ErrorIs(t, err, ErrAffiliateWithdrawAlreadyProcessed)
	})

	t.Run("reject requires non-empty reason within 500 chars", func(t *testing.T) {
		repo := &affiliateFlowRepoStub{rejectRec: &AffiliateWithdrawRequestRecord{ID: 4, Status: AffiliateWithdrawStatusRejected}}
		svc := NewAffiliateService(repo, nil, nil, nil)

		_, err := svc.AdminRejectWithdrawRequest(context.Background(), 4, 1, "   ")
		require.ErrorIs(t, err, ErrAffiliateRejectReasonRequired)

		_, err = svc.AdminRejectWithdrawRequest(context.Background(), 4, 1, strings.Repeat("错", 501))
		require.ErrorIs(t, err, ErrAffiliateAdminNoteTooLong)

		rec, err := svc.AdminRejectWithdrawRequest(context.Background(), 4, 1, " 支付宝账号与实名不符 ")
		require.NoError(t, err)
		require.Equal(t, AffiliateWithdrawStatusRejected, rec.Status)
		require.Equal(t, int64(4), repo.rejectID)
		require.Equal(t, int64(1), repo.rejectAdmin)
		require.Equal(t, "支付宝账号与实名不符", repo.rejectNote)

		repoErr := &affiliateFlowRepoStub{rejectErr: ErrAffiliateWithdrawRequestNotFound}
		svcErr := NewAffiliateService(repoErr, nil, nil, nil)
		_, err = svcErr.AdminRejectWithdrawRequest(context.Background(), 999, 1, "不存在")
		require.ErrorIs(t, err, ErrAffiliateWithdrawRequestNotFound)
	})
}

func TestAffiliateTeamRoleAccessControl(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	settingSvc := NewSettingService(&affiliateFlowSettingRepoStub{
		values: map[string]string{
			SettingKeyAffiliateEnabled: "true",
		},
	}, nil)

	teamReader := &affiliateTeamMemberReaderStub{
		byUser: map[int64]*TeamActiveMembership{
			101: {TeamID: 1, Role: TeamRoleMember, Status: TeamMemberStatusActive},
			201: {TeamID: 1, Role: TeamRoleOwner, Status: TeamMemberStatusActive},
		},
	}

	t.Run("active team member is blocked across all user affiliate endpoints and never generates aff record", func(t *testing.T) {
		repo := &affiliateFlowRepoStub{}
		svc := NewAffiliateService(repo, settingSvc, nil, nil)
		svc.SetTeamAuthReader(teamReader)

		_, err := svc.GetAffiliateDetail(ctx, 101)
		require.ErrorIs(t, err, ErrTeamMemberAffiliateDisabled)
		require.Empty(t, repo.thawCalls)
		require.Empty(t, repo.ensureCalls)

		_, _, err = svc.ListUserRebateRecords(ctx, 101, 1, 20)
		require.ErrorIs(t, err, ErrTeamMemberAffiliateDisabled)
		require.Empty(t, repo.thawCalls)

		_, _, err = svc.ListUserWithdrawalRecords(ctx, 101, 1, 20)
		require.ErrorIs(t, err, ErrTeamMemberAffiliateDisabled)

		_, err = svc.TransferAffiliateQuotaAmount(ctx, 101, nil)
		require.ErrorIs(t, err, ErrTeamMemberAffiliateDisabled)
		require.False(t, repo.transferCalled)

		_, err = svc.SubmitAlipayWithdrawRequest(ctx, 101, CreateAffiliateWithdrawRequestInput{
			Amount:         100,
			AlipayAccount:  "13800138000",
			AlipayRealName: "张三",
		})
		require.ErrorIs(t, err, ErrTeamMemberAffiliateDisabled)
		require.False(t, repo.createReqCalled)

		err = svc.AdminUpdateUserAffCode(ctx, 101, "VIP2026")
		require.ErrorIs(t, err, ErrTeamMemberAffiliateDisabled)
		require.Empty(t, repo.updatedCodes)

		_, err = svc.AdminResetUserAffCode(ctx, 101)
		require.ErrorIs(t, err, ErrTeamMemberAffiliateDisabled)
		require.Empty(t, repo.resetCalls)
	})

	t.Run("team owner and personal account are allowed on all user and admin aff code operations", func(t *testing.T) {
		for _, uid := range []int64{201, 301} {
			repo := &affiliateFlowRepoStub{
				summary:        &AffiliateSummary{UserID: uid, AffCode: "OWNER2026", AffQuota: 200},
				transferResult: &AffiliateTransferResult{TransferredQuota: 50, Balance: 50, RemainingQuota: 150},
				createReqResult: &AffiliateWithdrawRequestResult{
					ID: 1, UserID: uid, Channel: AffiliateWithdrawChannelAlipay, Amount: 100, Status: AffiliateWithdrawStatusPending,
				},
			}
			svc := NewAffiliateService(repo, settingSvc, nil, nil)
			svc.SetTeamAuthReader(teamReader)

			detail, err := svc.GetAffiliateDetail(ctx, uid)
			require.NoError(t, err, "uid=%d", uid)
			require.Equal(t, "OWNER2026", detail.AffCode)
			require.Equal(t, []int64{uid}, repo.ensureCalls)

			_, _, err = svc.ListUserRebateRecords(ctx, uid, 1, 20)
			require.NoError(t, err, "uid=%d", uid)

			_, _, err = svc.ListUserWithdrawalRecords(ctx, uid, 1, 20)
			require.NoError(t, err, "uid=%d", uid)

			_, err = svc.TransferAffiliateQuotaAmount(ctx, uid, nil)
			require.NoError(t, err, "uid=%d", uid)

			_, err = svc.SubmitAlipayWithdrawRequest(ctx, uid, CreateAffiliateWithdrawRequestInput{
				Amount:         100,
				AlipayAccount:  "owner@alipay.com",
				AlipayRealName: "李四",
			})
			require.NoError(t, err, "uid=%d", uid)

			require.NoError(t, svc.AdminUpdateUserAffCode(ctx, uid, "VIP2026"))
			require.Equal(t, "VIP2026", repo.updatedCodes[uid])

			newCode, err := svc.AdminResetUserAffCode(ctx, uid)
			require.NoError(t, err)
			require.Equal(t, "NEWCODE12345", newCode)
		}
	})

	t.Run("BindInviterByCode rejects historical code owned by active team member and accepts owner or personal", func(t *testing.T) {
		repo := &affiliateFlowRepoStub{
			codeOwners: map[string]*AffiliateSummary{
				"MEMBERCODE": {UserID: 101, AffCode: "MEMBERCODE"},
				"OWNERCODE":  {UserID: 201, AffCode: "OWNERCODE"},
				"PERSONCODE": {UserID: 301, AffCode: "PERSONCODE"},
			},
		}
		svc := NewAffiliateService(repo, settingSvc, nil, nil)
		svc.SetTeamAuthReader(teamReader)

		// 普通团队成员历史邀请码被拒绝，且不绑定
		err := svc.BindInviterByCode(ctx, 401, "MEMBERCODE")
		require.ErrorIs(t, err, ErrAffiliateCodeInvalid)
		require.Zero(t, repo.boundInviter[401])

		// 团队管理员邀请码可正常绑定
		err = svc.BindInviterByCode(ctx, 402, "OWNERCODE")
		require.NoError(t, err)
		require.Equal(t, int64(201), repo.boundInviter[402])

		// 个人账号邀请码可正常绑定
		err = svc.BindInviterByCode(ctx, 403, "PERSONCODE")
		require.NoError(t, err)
		require.Equal(t, int64(301), repo.boundInviter[403])
	})
}
