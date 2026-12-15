package service

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

const (
	BillingLedgerScopePersonal   = "personal"
	BillingLedgerScopeTeamMember = "team_member"

	TeamRoleOwner  = "owner"
	TeamRoleMember = "member"

	TeamStatusActive    = "active"
	TeamStatusSuspended = "suspended"
	TeamStatusDissolved = "dissolved"

	TeamMemberStatusActive  = "active"
	TeamMemberStatusLeaving = "leaving"
	TeamMemberStatusLeft    = "left"
	TeamMemberStatusRemoved = "removed"
)

// BillingLedgerContext 记录一次网关/多模态请求所绑定的计费账本与团队归属快照。
//   - 个人账号：Scope="personal", TeamID=nil
//   - 团队主账号：Scope="personal", TeamID=&teamID（扣主账号 users.balance，账单归入团队）
//   - 团队成员：Scope="team_member", TeamID=&teamID, TeamMemberID=&tmID, OwnerUserID=&ownerID
type BillingLedgerContext struct {
	Scope        string
	TeamID       *int64
	TeamMemberID *int64
	OwnerUserID  *int64
	MemberUserID int64
}

func (c BillingLedgerContext) NormalizedScope() string {
	if c.Scope == BillingLedgerScopeTeamMember && c.TeamMemberID != nil && *c.TeamMemberID > 0 {
		return BillingLedgerScopeTeamMember
	}
	return BillingLedgerScopePersonal
}

func (c BillingLedgerContext) IsTeamMember() bool {
	return c.NormalizedScope() == BillingLedgerScopeTeamMember
}

// TeamActiveMembership 描述用户当前活跃的团队成员关系（用于鉴权热路径与余额隔离）。
type TeamActiveMembership struct {
	TeamID           int64
	TeamName         string
	TeamStatus       string
	OwnerUserID      int64
	OwnerEmail       string
	TeamMemberID     int64
	Role             string
	Status           string
	AllocatedBalance float64
	FrozenBalance    float64
}

// TeamActiveMemberReader 供鉴权中间件、缓存、支付、兑换、返利模块只读查询活跃团队归属。
type TeamActiveMemberReader interface {
	GetActiveMembershipByUserID(ctx context.Context, userID int64) (*TeamActiveMembership, error)
}

func WithBillingLedgerContext(ctx context.Context, ledger BillingLedgerContext) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, ctxkey.BillingLedger, ledger)
}

func BillingLedgerContextFromContext(ctx context.Context) (BillingLedgerContext, bool) {
	if ctx == nil {
		return BillingLedgerContext{}, false
	}
	val, ok := ctx.Value(ctxkey.BillingLedger).(BillingLedgerContext)
	return val, ok
}

// AttachActiveTeamToUser 将活跃团队归属快照挂载到 User 运行时字段。
func AttachActiveTeamToUser(u *User, m *TeamActiveMembership) {
	if u == nil {
		return
	}
	if m == nil || m.Status != TeamMemberStatusActive {
		u.ActiveTeamID = nil
		u.ActiveTeamMemberID = nil
		u.ActiveTeamRole = ""
		u.ActiveTeamOwnerUserID = nil
		u.ActiveTeamAllocatedBalance = 0
		u.ActiveTeamFrozenBalance = 0
		return
	}
	teamID := m.TeamID
	memberID := m.TeamMemberID
	ownerID := m.OwnerUserID
	u.ActiveTeamID = &teamID
	u.ActiveTeamMemberID = &memberID
	u.ActiveTeamRole = m.Role
	u.ActiveTeamOwnerUserID = &ownerID
	u.ActiveTeamAllocatedBalance = m.AllocatedBalance
	u.ActiveTeamFrozenBalance = m.FrozenBalance
}

// applyUsageLogTeamContext 统一将请求入站时冻结的 BillingLedgerContext（优先）或用户运行时快照
// 写入 UsageLog.TeamID / TeamMemberID，防止任一网关路径漏写团队归属导致团队账单查不到明细。
func applyUsageLogTeamContext(ctx context.Context, usageLog *UsageLog, user *User) {
	if usageLog == nil {
		return
	}
	if lc, ok := BillingLedgerContextFromContext(ctx); ok {
		if lc.TeamID != nil && *lc.TeamID > 0 {
			teamID := *lc.TeamID
			usageLog.TeamID = &teamID
		}
		if lc.TeamMemberID != nil && *lc.TeamMemberID > 0 {
			memberID := *lc.TeamMemberID
			usageLog.TeamMemberID = &memberID
		}
	}
	if user == nil {
		return
	}
	lc := user.BillingLedgerContext()
	if usageLog.TeamID == nil && lc.TeamID != nil && *lc.TeamID > 0 {
		teamID := *lc.TeamID
		usageLog.TeamID = &teamID
	}
	if usageLog.TeamMemberID == nil && lc.TeamMemberID != nil && *lc.TeamMemberID > 0 {
		if usageLog.TeamID == nil || (lc.TeamID != nil && *usageLog.TeamID == *lc.TeamID) {
			memberID := *lc.TeamMemberID
			usageLog.TeamMemberID = &memberID
		}
	}
}
