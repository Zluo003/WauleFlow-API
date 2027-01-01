//go:build unit

package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type memIPBanRepo struct {
	mu      sync.Mutex
	nextID  int64
	records map[string]IPBanRecord
}

func newMemIPBanRepo() *memIPBanRepo {
	return &memIPBanRepo{
		nextID:  1,
		records: make(map[string]IPBanRecord),
	}
}

func (r *memIPBanRepo) List(_ context.Context, filter IPBanListFilter) ([]IPBanRecord, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	out := make([]IPBanRecord, 0, len(r.records))
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	for _, rec := range r.records {
		if !filter.IncludeExpired && rec.ExpiresAt != nil && !now.Before(*rec.ExpiresAt) {
			continue
		}
		if q != "" &&
			!strings.Contains(strings.ToLower(rec.IPOrCIDR), q) &&
			!strings.Contains(strings.ToLower(rec.Reason), q) &&
			!strings.Contains(strings.ToLower(rec.BannedByEmail), q) {
			continue
		}
		out = append(out, rec)
	}
	total := int64(len(out))
	start := (filter.Page - 1) * filter.PageSize
	if start >= len(out) {
		return []IPBanRecord{}, total, nil
	}
	end := start + filter.PageSize
	if end > len(out) {
		end = len(out)
	}
	return out[start:end], total, nil
}

func (r *memIPBanRepo) ListActive(_ context.Context, now time.Time) ([]IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]IPBanRecord, 0, len(r.records))
	for _, rec := range r.records {
		if rec.ExpiresAt != nil && !now.Before(*rec.ExpiresAt) {
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}

func (r *memIPBanRepo) GetByID(_ context.Context, id int64) (*IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.records {
		if rec.ID == id {
			cp := rec
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *memIPBanRepo) GetActiveByIPOrCIDR(_ context.Context, ipOrCIDR string, now time.Time) (*IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[ipOrCIDR]
	if !ok {
		return nil, nil
	}
	if rec.ExpiresAt != nil && !now.Before(*rec.ExpiresAt) {
		return nil, nil
	}
	cp := rec
	return &cp, nil
}

func (r *memIPBanRepo) Upsert(_ context.Context, rec *IPBanRecord) (*IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	existing, ok := r.records[rec.IPOrCIDR]
	saved := *rec
	if ok {
		saved.ID = existing.ID
		saved.CreatedAt = existing.CreatedAt
		saved.UpdatedAt = now
	} else {
		saved.ID = r.nextID
		r.nextID++
		saved.CreatedAt = now
		saved.UpdatedAt = now
	}
	r.records[saved.IPOrCIDR] = saved
	cp := saved
	return &cp, nil
}

func (r *memIPBanRepo) DeleteByID(_ context.Context, id int64) (*IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, rec := range r.records {
		if rec.ID == id {
			delete(r.records, key)
			cp := rec
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *memIPBanRepo) DeleteByIPOrCIDR(_ context.Context, ipOrCIDR string) (*IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[ipOrCIDR]
	if !ok {
		return nil, nil
	}
	delete(r.records, ipOrCIDR)
	cp := rec
	return &cp, nil
}

func TestNormalizeAndValidateBanTarget(t *testing.T) {
	// 正常单 IP、带端口、IPv4-mapped IPv6、CIDR 规范化
	target, err := NormalizeAndValidateBanTarget(" 203.0.113.5:54321 ", "198.51.100.10")
	require.NoError(t, err)
	require.Equal(t, "203.0.113.5", target)

	target, err = NormalizeAndValidateBanTarget("::ffff:203.0.113.9", "198.51.100.10")
	require.NoError(t, err)
	require.Equal(t, "203.0.113.9", target)

	target, err = NormalizeAndValidateBanTarget("203.0.113.77/24", "198.51.100.10")
	require.NoError(t, err)
	require.Equal(t, "203.0.113.0/24", target)

	// 禁止封禁自身 IP（精确匹配或 CIDR 覆盖）
	_, err = NormalizeAndValidateBanTarget("198.51.100.10", "198.51.100.10")
	require.ErrorIs(t, err, ErrIPBanCannotBanSelf)

	_, err = NormalizeAndValidateBanTarget("198.51.100.0/24", "198.51.100.10")
	require.ErrorIs(t, err, ErrIPBanCannotBanSelf)

	// 禁止回环、未指定地址、过宽网段与非法格式
	for _, protected := range []string{"127.0.0.1", "127.0.0.0/24", "::1", "0.0.0.0", "169.254.1.1"} {
		_, err = NormalizeAndValidateBanTarget(protected, "198.51.100.10")
		require.ErrorIs(t, err, ErrIPBanProtectedTarget, "target=%s", protected)
	}
	for _, wide := range []string{"0.0.0.0/0", "203.0.0.0/8", "2001:db8::/32"} {
		_, err = NormalizeAndValidateBanTarget(wide, "198.51.100.10")
		require.ErrorIs(t, err, ErrIPBanPrefixTooWide, "target=%s", wide)
	}
	for _, invalid := range []string{"", "not-an-ip", "999.999.1.1", "203.0.113.1/33"} {
		_, err = NormalizeAndValidateBanTarget(invalid, "198.51.100.10")
		require.ErrorIs(t, err, ErrIPBanInvalidTarget, "target=%s", invalid)
	}
}

func TestIPBanService_Ban_Check_CIDR_Expiry_And_Unban(t *testing.T) {
	ctx := context.Background()
	repo := newMemIPBanRepo()
	svc := NewIPBanService(repo, nil, nil)
	defer svc.Stop()

	auditID := int64(8801)
	adminID := int64(1)

	// 1. 封禁单个 IP（来源操作日志）
	banned, err := svc.Ban(ctx, BanIPInput{
		IPOrCIDR:         "203.0.113.42",
		Reason:           "异常高频探测",
		Source:           IPBanSourceAuditLog,
		SourceAuditLogID: &auditID,
		OperatorUserID:   &adminID,
		OperatorEmail:    "admin@example.com",
		OperatorIP:       "198.51.100.10",
	})
	require.NoError(t, err)
	require.Equal(t, "203.0.113.42", banned.IPOrCIDR)
	require.Equal(t, IPBanSourceAuditLog, banned.Source)
	require.True(t, svc.IsIPBanned("203.0.113.42"))
	require.True(t, svc.IsIPBanned("::ffff:203.0.113.42"))
	require.True(t, svc.IsIPBanned("203.0.113.42:12345"))
	require.False(t, svc.IsIPBanned("203.0.113.43"))
	require.False(t, svc.IsIPBanned("127.0.0.1"))

	// CheckStatus 核验精确命中 & 自身保护
	st, err := svc.CheckStatus(ctx, "203.0.113.42", "198.51.100.10")
	require.NoError(t, err)
	require.True(t, st.Banned)
	require.Equal(t, "203.0.113.42", st.MatchedRule)
	require.NotNil(t, st.Ban)
	require.False(t, st.IsSelf)

	selfSt, err := svc.CheckStatus(ctx, "198.51.100.10", "198.51.100.10")
	require.NoError(t, err)
	require.False(t, selfSt.Banned)
	require.True(t, selfSt.IsSelf)

	// 2. 封禁 CIDR 网段，CheckStatus 应能识别命中的网段规则
	cidrBan, err := svc.Ban(ctx, BanIPInput{
		IPOrCIDR:      "198.51.101.99/24",
		Reason:        "恶意网段",
		Source:        IPBanSourceManual,
		OperatorEmail: "admin@example.com",
		OperatorIP:    "198.51.100.10",
	})
	require.NoError(t, err)
	require.Equal(t, "198.51.101.0/24", cidrBan.IPOrCIDR)
	require.True(t, svc.IsIPBanned("198.51.101.55"))

	cidrCheck, err := svc.CheckStatus(ctx, "198.51.101.55", "198.51.100.10")
	require.NoError(t, err)
	require.True(t, cidrCheck.Banned)
	require.Equal(t, "198.51.101.0/24", cidrCheck.MatchedRule)
	require.NotNil(t, cidrCheck.Ban)
	require.Equal(t, cidrBan.ID, cidrCheck.Ban.ID)

	// 3. 定时封禁过期后无需等待后台轮询即可自动失效
	past := time.Now().UTC().Add(-time.Second)
	_, err = repo.Upsert(ctx, &IPBanRecord{
		IPOrCIDR:  "203.0.113.99",
		Reason:    "expired",
		Source:    IPBanSourceManual,
		ExpiresAt: &past,
	})
	require.NoError(t, err)
	require.NoError(t, svc.Reload(ctx))
	require.False(t, svc.IsIPBanned("203.0.113.99"))

	// 4. 分页搜索与解封
	listRes, err := svc.List(ctx, IPBanListFilter{Page: 1, PageSize: 20, Query: "203.0.113.42"})
	require.NoError(t, err)
	require.Equal(t, int64(1), listRes.Total)
	require.Len(t, listRes.Items, 1)

	removed, err := svc.UnbanByID(ctx, banned.ID)
	require.NoError(t, err)
	require.Equal(t, "203.0.113.42", removed.IPOrCIDR)
	require.False(t, svc.IsIPBanned("203.0.113.42"))

	// 按 CIDR 解封
	removedCIDR, err := svc.UnbanByIP(ctx, "198.51.101.0/24")
	require.NoError(t, err)
	require.Equal(t, "198.51.101.0/24", removedCIDR.IPOrCIDR)
	require.False(t, svc.IsIPBanned("198.51.101.55"))

	// 重复解封返回 404
	_, err = svc.UnbanByID(ctx, banned.ID)
	require.ErrorIs(t, err, ErrIPBanNotFound)
}

func TestIPBanService_NonAdminWebLoginAutoBan_3Failures_And_Reset(t *testing.T) {
	ctx := context.Background()
	repo := newMemIPBanRepo()
	svc := NewIPBanService(repo, nil, nil)
	defer svc.Stop()

	// 1. 回环地址豁免，失败多少次都不会封禁
	for i := 0; i < 5; i++ {
		banned, _, err := svc.RecordNonAdminWebLoginFailure(ctx, "127.0.0.1", "hacker@example.com", "admin_login_failed")
		require.NoError(t, err)
		require.False(t, banned)
	}
	require.False(t, svc.IsIPBanned("127.0.0.1"))

	// 2. 同一公网 IP 连续失败 2 次仍放行，第 3 次触发自动永久封禁
	banned1, cnt1, err := svc.RecordNonAdminWebLoginFailure(ctx, "203.0.113.77", "fake1@example.com", "admin_login_failed")
	require.NoError(t, err)
	require.False(t, banned1)
	require.Equal(t, int64(1), cnt1)
	require.False(t, svc.IsIPBanned("203.0.113.77"))

	banned2, cnt2, err := svc.RecordNonAdminWebLoginFailure(ctx, "203.0.113.77", "fake2@example.com", "admin_login_failed")
	require.NoError(t, err)
	require.False(t, banned2)
	require.Equal(t, int64(2), cnt2)
	require.False(t, svc.IsIPBanned("203.0.113.77"))

	banned3, cnt3, err := svc.RecordNonAdminWebLoginFailure(ctx, "203.0.113.77", "user@example.com", "admin_login_non_admin")
	require.NoError(t, err)
	require.True(t, banned3)
	require.Equal(t, int64(3), cnt3)
	require.True(t, svc.IsIPBanned("203.0.113.77"))

	st, err := svc.CheckStatus(ctx, "203.0.113.77", "198.51.100.1")
	require.NoError(t, err)
	require.True(t, st.Banned)
	require.NotNil(t, st.Ban)
	require.Equal(t, IPBanSourceAutoLoginGuard, st.Ban.Source)
	require.Equal(t, "system", st.Ban.BannedByEmail)
	require.Nil(t, st.Ban.ExpiresAt)
	require.Contains(t, st.Ban.Reason, "user@example.com")

	// 3. 人工解封后计数自动重置，再次失败 1 次不会立刻重封
	_, err = svc.UnbanByID(ctx, st.Ban.ID)
	require.NoError(t, err)
	require.False(t, svc.IsIPBanned("203.0.113.77"))

	bannedAfterUnban, cntAfterUnban, err := svc.RecordNonAdminWebLoginFailure(ctx, "203.0.113.77", "again@example.com", "admin_login_failed")
	require.NoError(t, err)
	require.False(t, bannedAfterUnban)
	require.Equal(t, int64(1), cntAfterUnban)

	// 4. 管理员登录成功清零同 IP 计数
	svc.ClearNonAdminWebLoginFailures(ctx, "203.0.113.77")
	_, cntAfterClear, err := svc.RecordNonAdminWebLoginFailure(ctx, "203.0.113.77", "after-clear@example.com", "admin_login_failed")
	require.NoError(t, err)
	require.Equal(t, int64(1), cntAfterClear)
}
