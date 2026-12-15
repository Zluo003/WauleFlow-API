package service

import (
	"context"
	"database/sql"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

const defaultTeamInvitationTTL = 7 * 24 * time.Hour

// TeamSignalPublisher 将团队邀请、成员与额度变更通过内部协作通道实时推送到目标用户在线客户端。
type TeamSignalPublisher func(ctx context.Context, targetUserID int64, eventType string, payload map[string]any)

// TeamService 负责个人/团队生命周期、主从双账本额度划拨、缓存失效广播与隐私账单查询。
type TeamService struct {
	repo                 TeamRepository
	settingService       *SettingService
	billingCacheService  *BillingCacheService
	authCacheInvalidator APIKeyAuthCacheInvalidator
	signalPublisher      TeamSignalPublisher
}

func NewTeamService(
	repo TeamRepository,
	settingService *SettingService,
	billingCacheService *BillingCacheService,
	authCacheInvalidator APIKeyAuthCacheInvalidator,
) *TeamService {
	return &TeamService{
		repo:                 repo,
		settingService:       settingService,
		billingCacheService:  billingCacheService,
		authCacheInvalidator: authCacheInvalidator,
	}
}

func (s *TeamService) SetSignalPublisher(publisher TeamSignalPublisher) {
	if s == nil {
		return
	}
	s.signalPublisher = publisher
}

func (s *TeamService) publishSignal(ctx context.Context, targetUserID int64, eventType string, payload map[string]any) {
	if s == nil || s.signalPublisher == nil || targetUserID <= 0 || strings.TrimSpace(eventType) == "" {
		return
	}
	s.signalPublisher(ctx, targetUserID, eventType, payload)
}

func (s *TeamService) GetActiveMembershipByUserID(ctx context.Context, userID int64) (*TeamActiveMembership, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	return s.repo.GetActiveMembershipByUserID(ctx, userID)
}

func (s *TeamService) invalidateUserAuthAndBalance(ctx context.Context, userID int64, teamMemberID int64) {
	if s == nil {
		return
	}
	if s.billingCacheService != nil {
		if userID > 0 {
			_ = s.billingCacheService.InvalidateUserBalance(ctx, userID)
		}
		if teamMemberID > 0 {
			_ = s.billingCacheService.InvalidateTeamMemberBalance(ctx, teamMemberID)
		}
	}
	if s.authCacheInvalidator != nil && userID > 0 {
		s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, userID)
	}
}

// GetUserProfileTeamSummary 构建 GET /api/v1/auth/me 与 GET /api/v1/user/profile 的个人/团队三字段契约。
func (s *TeamService) GetUserProfileTeamSummary(ctx context.Context, user *User) *UserProfileTeamSummary {
	personalBal := 0.0
	personalFrozen := 0.0
	if user != nil {
		personalBal = user.Balance
		personalFrozen = user.FrozenBalance
	}
	summary := &UserProfileTeamSummary{
		AccountType:            AccountTypePersonal,
		PersonalBalance:        personalBal,
		PersonalFrozenBalance:  personalFrozen,
		EffectiveBalance:       personalBal,
		EffectiveFrozenBalance: personalFrozen,
		AvailableBalance:       personalBal,
		FrozenBalance:          personalFrozen,
		TotalAllocatedBalance:  QuantizeUsageBillingAmount(personalBal + personalFrozen),
		RechargeAllowed:        true,
	}
	if s == nil || s.repo == nil || user == nil || user.ID <= 0 {
		return summary
	}

	if membership, err := s.repo.GetActiveMembershipByUserID(ctx, user.ID); err == nil && membership != nil {
		teamCtx := &TeamProfileContext{
			TeamID:       membership.TeamID,
			TeamName:     membership.TeamName,
			OwnerEmail:   membership.OwnerEmail,
			TeamMemberID: membership.TeamMemberID,
			Role:         membership.Role,
			Status:       membership.Status,
		}
		if membership.Role == TeamRoleOwner {
			summary.AccountType = AccountTypeTeamOwner
			summary.RechargeAllowed = true
			teamCtx.AvailableBalance = personalBal
			teamCtx.FrozenBalance = personalFrozen
			teamCtx.TotalAllocatedBalance = QuantizeUsageBillingAmount(personalBal + personalFrozen)
		} else {
			summary.AccountType = AccountTypeTeamMember
			summary.RechargeAllowed = false
			summary.EffectiveBalance = membership.AllocatedBalance
			summary.EffectiveFrozenBalance = membership.FrozenBalance
			summary.AvailableBalance = membership.AllocatedBalance
			summary.FrozenBalance = membership.FrozenBalance
			summary.TotalAllocatedBalance = QuantizeUsageBillingAmount(membership.AllocatedBalance + membership.FrozenBalance)
			teamCtx.AvailableBalance = membership.AllocatedBalance
			teamCtx.FrozenBalance = membership.FrozenBalance
			teamCtx.TotalAllocatedBalance = summary.TotalAllocatedBalance
		}
		summary.Team = teamCtx
	}

	if cnt, err := s.repo.CountPendingReceivedInvitations(ctx, user.ID); err == nil {
		summary.PendingInvitationsCnt = cnt
	}
	if app, err := s.repo.GetLatestApplicationByApplicant(ctx, user.ID); err == nil && app != nil && app.Status == TeamApplicationStatusPending {
		summary.PendingTeamApplication = app
	}
	return summary
}

func (s *TeamService) SubmitApplication(ctx context.Context, userID int64, teamName, reason string) (*TeamApplication, *Team, error) {
	name := strings.TrimSpace(teamName)
	if name == "" || len([]rune(name)) > 64 {
		return nil, nil, infraerrors.BadRequest("INVALID_TEAM_NAME", "team_name is required and must be within 64 characters")
	}
	autoApprove := false
	maxMembers := 20
	if s.settingService != nil {
		autoApprove = s.settingService.IsTeamApplicationAutoApprove(ctx)
		maxMembers = s.settingService.GetTeamMaxMembersDefault(ctx)
	}
	app, team, err := s.repo.SubmitApplication(ctx, userID, name, reason, autoApprove, maxMembers)
	if err != nil {
		return nil, nil, err
	}
	if team != nil {
		s.invalidateUserAuthAndBalance(ctx, userID, 0)
		s.publishSignal(ctx, userID, "team.membership_changed", map[string]any{
			"action":    "created",
			"team_id":   team.ID,
			"team_name": team.Name,
		})
	}
	return app, team, nil
}

func (s *TeamService) GetMyLatestApplication(ctx context.Context, userID int64) (*TeamApplication, error) {
	return s.repo.GetLatestApplicationByApplicant(ctx, userID)
}

func (s *TeamService) CancelApplication(ctx context.Context, applicationID, userID int64) (*TeamApplication, error) {
	return s.repo.CancelApplication(ctx, applicationID, userID)
}

func (s *TeamService) ListApplicationsAdmin(ctx context.Context, status, search string, params pagination.PaginationParams) ([]TeamApplication, *pagination.PaginationResult, error) {
	return s.repo.ListApplicationsAdmin(ctx, status, search, params)
}

func (s *TeamService) ApproveApplicationAdmin(ctx context.Context, applicationID, reviewerUserID int64, maxMembersOverride *int) (*TeamApplication, *Team, error) {
	maxMembers := 20
	if s.settingService != nil {
		maxMembers = s.settingService.GetTeamMaxMembersDefault(ctx)
	}
	if maxMembersOverride != nil {
		if *maxMembersOverride < 1 || *maxMembersOverride > maxTeamMaxMembers {
			return nil, nil, infraerrors.BadRequest("INVALID_MAX_MEMBERS", "max_members must be between 1 and 10000")
		}
		maxMembers = *maxMembersOverride
	}
	app, team, err := s.repo.ApproveApplicationAdmin(ctx, applicationID, reviewerUserID, maxMembers)
	if err != nil {
		return nil, nil, err
	}
	if app != nil {
		s.invalidateUserAuthAndBalance(ctx, app.ApplicantUserID, 0)
		if team != nil {
			s.publishSignal(ctx, app.ApplicantUserID, "team.membership_changed", map[string]any{
				"action":    "application_approved",
				"team_id":   team.ID,
				"team_name": team.Name,
			})
		}
	}
	return app, team, nil
}

func (s *TeamService) RejectApplicationAdmin(ctx context.Context, applicationID, reviewerUserID int64, rejectReason string) (*TeamApplication, error) {
	return s.repo.RejectApplicationAdmin(ctx, applicationID, reviewerUserID, rejectReason)
}

func (s *TeamService) CreateInvitation(ctx context.Context, ownerUserID int64, email string, initialQuota float64) (*TeamInvitation, error) {
	inv, err := s.repo.CreateInvitation(ctx, ownerUserID, email, initialQuota, time.Now().UTC().Add(defaultTeamInvitationTTL))
	if err != nil {
		return nil, err
	}
	if inv != nil && inv.InviteeUserID > 0 {
		s.publishSignal(ctx, inv.InviteeUserID, "team.invitation", map[string]any{
			"invitation_id":   inv.ID,
			"team_id":         inv.TeamID,
			"team_name":       inv.TeamName,
			"inviter_user_id": inv.InviterUserID,
			"inviter_email":   inv.InviterEmail,
			"initial_quota":   inv.InitialQuota,
			"expires_at":      inv.ExpiresAt,
			"created_at":      inv.CreatedAt,
		})
	}
	return inv, nil
}

func (s *TeamService) ListTeamInvitations(ctx context.Context, ownerUserID int64, status string, params pagination.PaginationParams) ([]TeamInvitation, *pagination.PaginationResult, error) {
	return s.repo.ListTeamInvitations(ctx, ownerUserID, status, params)
}

func (s *TeamService) RevokeInvitation(ctx context.Context, invitationID, ownerUserID int64) error {
	inv, _ := s.repo.GetInvitationByID(ctx, invitationID)
	if err := s.repo.RevokeInvitation(ctx, invitationID, ownerUserID); err != nil {
		return err
	}
	if inv != nil && inv.InviteeUserID > 0 {
		s.publishSignal(ctx, inv.InviteeUserID, "team.invitation_revoked", map[string]any{
			"invitation_id": inv.ID,
			"team_id":       inv.TeamID,
			"team_name":     inv.TeamName,
		})
	}
	return nil
}

func (s *TeamService) ListReceivedInvitations(ctx context.Context, inviteeUserID int64, status string) ([]TeamInvitation, error) {
	return s.repo.ListReceivedInvitations(ctx, inviteeUserID, status)
}

func (s *TeamService) AcceptInvitation(ctx context.Context, invitationID, inviteeUserID int64) (*TeamMember, error) {
	inv, _ := s.repo.GetInvitationByID(ctx, invitationID)
	member, ownerUserID, err := s.repo.AcceptInvitation(ctx, invitationID, inviteeUserID)
	if err != nil {
		return nil, err
	}
	s.invalidateUserAuthAndBalance(ctx, ownerUserID, 0)
	s.invalidateUserAuthAndBalance(ctx, inviteeUserID, member.ID)
	payload := map[string]any{
		"action":         "accepted",
		"invitation_id":  invitationID,
		"team_id":        member.TeamID,
		"member_user_id": inviteeUserID,
		"owner_user_id":  ownerUserID,
	}
	if inv != nil {
		payload["team_name"] = inv.TeamName
		payload["invitee_email"] = inv.InviteeEmail
	}
	s.publishSignal(ctx, ownerUserID, "team.membership_changed", payload)
	s.publishSignal(ctx, inviteeUserID, "team.membership_changed", payload)
	return member, nil
}

func (s *TeamService) RejectInvitation(ctx context.Context, invitationID, inviteeUserID int64) error {
	inv, _ := s.repo.GetInvitationByID(ctx, invitationID)
	if err := s.repo.RejectInvitation(ctx, invitationID, inviteeUserID); err != nil {
		return err
	}
	if inv != nil && inv.InviterUserID > 0 {
		s.publishSignal(ctx, inv.InviterUserID, "team.invitation_rejected", map[string]any{
			"invitation_id":   inv.ID,
			"team_id":         inv.TeamID,
			"team_name":       inv.TeamName,
			"invitee_user_id": inviteeUserID,
			"invitee_email":   inv.InviteeEmail,
		})
	}
	return nil
}

func (s *TeamService) GetTeamOverview(ctx context.Context, ownerUserID int64) (*TeamOverview, error) {
	return s.repo.GetTeamOverview(ctx, ownerUserID)
}

func (s *TeamService) UpdateTeamName(ctx context.Context, ownerUserID int64, name string) (*Team, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || len([]rune(trimmed)) > 64 {
		return nil, infraerrors.BadRequest("INVALID_TEAM_NAME", "team name is required and must be within 64 characters")
	}
	team, err := s.repo.GetTeamByOwner(ctx, ownerUserID)
	if err != nil {
		return nil, err
	}
	return s.repo.UpdateTeamName(ctx, team.ID, ownerUserID, trimmed)
}

func (s *TeamService) ListTeamMembers(ctx context.Context, ownerUserID int64, includeInactive bool) ([]TeamMember, error) {
	return s.repo.ListTeamMembers(ctx, ownerUserID, includeInactive)
}

func (s *TeamService) AllocateQuota(ctx context.Context, ownerUserID, teamMemberID int64, amount float64, idempotencyKey, note string) (*TeamQuotaAdjustResult, error) {
	res, err := s.repo.AllocateQuota(ctx, ownerUserID, teamMemberID, amount, idempotencyKey, note)
	if err != nil {
		return nil, err
	}
	if !res.IdempotentReplay {
		s.invalidateUserAuthAndBalance(ctx, ownerUserID, 0)
		s.invalidateUserAuthAndBalance(ctx, res.MemberUserID, res.TeamMemberID)
		s.publishSignal(ctx, res.MemberUserID, "team.quota_changed", map[string]any{
			"action":            res.Action,
			"team_id":           res.TeamID,
			"amount":            res.Amount,
			"available_balance": res.AvailableBalance,
		})
	}
	return res, nil
}

func (s *TeamService) ReclaimQuota(ctx context.Context, ownerUserID, teamMemberID int64, amount float64, idempotencyKey, note string) (*TeamQuotaAdjustResult, error) {
	res, err := s.repo.ReclaimQuota(ctx, ownerUserID, teamMemberID, amount, idempotencyKey, note)
	if err != nil {
		return nil, err
	}
	if !res.IdempotentReplay {
		s.invalidateUserAuthAndBalance(ctx, ownerUserID, 0)
		s.invalidateUserAuthAndBalance(ctx, res.MemberUserID, res.TeamMemberID)
		s.publishSignal(ctx, res.MemberUserID, "team.quota_changed", map[string]any{
			"action":            res.Action,
			"team_id":           res.TeamID,
			"amount":            res.Amount,
			"available_balance": res.AvailableBalance,
		})
	}
	return res, nil
}

func (s *TeamService) LeaveTeam(ctx context.Context, memberUserID int64) (*TeamLeaveResult, error) {
	res, err := s.repo.LeaveTeam(ctx, memberUserID)
	if err != nil {
		return nil, err
	}
	s.invalidateUserAuthAndBalance(ctx, res.OwnerUserID, 0)
	s.invalidateUserAuthAndBalance(ctx, res.MemberUserID, res.TeamMemberID)
	payload := map[string]any{
		"action":         "left",
		"team_id":        res.TeamID,
		"member_user_id": res.MemberUserID,
		"owner_user_id":  res.OwnerUserID,
		"status":         res.NewStatus,
	}
	s.publishSignal(ctx, res.OwnerUserID, "team.membership_changed", payload)
	s.publishSignal(ctx, res.MemberUserID, "team.membership_changed", payload)
	return res, nil
}

func (s *TeamService) RemoveMember(ctx context.Context, ownerUserID, teamMemberID int64) (*TeamLeaveResult, error) {
	res, err := s.repo.RemoveMember(ctx, ownerUserID, teamMemberID)
	if err != nil {
		return nil, err
	}
	s.invalidateUserAuthAndBalance(ctx, res.OwnerUserID, 0)
	s.invalidateUserAuthAndBalance(ctx, res.MemberUserID, res.TeamMemberID)
	payload := map[string]any{
		"action":         "removed",
		"team_id":        res.TeamID,
		"member_user_id": res.MemberUserID,
		"owner_user_id":  res.OwnerUserID,
		"status":         res.NewStatus,
	}
	s.publishSignal(ctx, res.OwnerUserID, "team.membership_changed", payload)
	s.publishSignal(ctx, res.MemberUserID, "team.membership_changed", payload)
	return res, nil
}

func (s *TeamService) ListQuotaLedger(ctx context.Context, ownerUserID int64, memberUserID *int64, params pagination.PaginationParams) ([]TeamQuotaLedger, *pagination.PaginationResult, error) {
	return s.repo.ListQuotaLedger(ctx, ownerUserID, memberUserID, params)
}

func (s *TeamService) ListTeamsAdmin(ctx context.Context, status, search string, params pagination.PaginationParams) ([]Team, *pagination.PaginationResult, error) {
	return s.repo.ListTeamsAdmin(ctx, status, search, params)
}

func (s *TeamService) UpdateTeamAdmin(ctx context.Context, teamID int64, name *string, maxMembers *int, status *string) (*Team, error) {
	var trimmedName *string
	if name != nil {
		v := strings.TrimSpace(*name)
		if v == "" || len([]rune(v)) > 64 {
			return nil, infraerrors.BadRequest("INVALID_TEAM_NAME", "team name is required and must be within 64 characters")
		}
		trimmedName = &v
	}
	if maxMembers != nil && (*maxMembers < 1 || *maxMembers > maxTeamMaxMembers) {
		return nil, infraerrors.BadRequest("INVALID_MAX_MEMBERS", "max_members must be between 1 and 10000")
	}
	if status != nil {
		switch strings.TrimSpace(*status) {
		case TeamStatusActive, TeamStatusSuspended:
		default:
			return nil, infraerrors.BadRequest("INVALID_TEAM_STATUS", "status must be active or suspended")
		}
	}
	return s.repo.UpdateTeamAdmin(ctx, teamID, trimmedName, maxMembers, status)
}

func (s *TeamService) ListTeamUsage(ctx context.Context, ownerUserID int64, filter TeamUsageFilter, params pagination.PaginationParams) ([]TeamUsageRecord, *pagination.PaginationResult, error) {
	team, err := s.repo.GetTeamByOwner(ctx, ownerUserID)
	if err != nil {
		return nil, nil, err
	}
	filter.TeamID = team.ID
	return s.repo.ListTeamUsage(ctx, filter, params)
}

func (s *TeamService) GetTeamUsageStats(ctx context.Context, ownerUserID int64, filter TeamUsageFilter) (*TeamUsageStats, error) {
	team, err := s.repo.GetTeamByOwner(ctx, ownerUserID)
	if err != nil {
		return nil, err
	}
	filter.TeamID = team.ID
	return s.repo.GetTeamUsageStats(ctx, filter)
}

func (s *TeamService) GetTeamUsageByMember(ctx context.Context, ownerUserID int64, filter TeamUsageFilter) ([]TeamMemberUsageSummary, error) {
	team, err := s.repo.GetTeamByOwner(ctx, ownerUserID)
	if err != nil {
		return nil, err
	}
	filter.TeamID = team.ID
	return s.repo.GetTeamUsageByMember(ctx, filter)
}

// ===== Wave 2 多模态异步任务 balance_holds 冻结/结算/释放直接复用钩子 =====

func (s *TeamService) ReserveTeamMemberBalanceTx(ctx context.Context, tx *sql.Tx, teamMemberID int64, holdAmount float64) (float64, float64, error) {
	return s.repo.ReserveTeamMemberBalanceTx(ctx, tx, teamMemberID, holdAmount)
}

func (s *TeamService) SettleTeamMemberHoldTx(ctx context.Context, tx *sql.Tx, teamID, ownerUserID, teamMemberID int64, holdID string, holdAmount, actualCost float64, hasRemainingActiveHolds bool) (*TeamBalanceHoldSettlement, error) {
	return s.repo.SettleTeamMemberHoldTx(ctx, tx, teamID, ownerUserID, teamMemberID, holdID, holdAmount, actualCost, hasRemainingActiveHolds)
}

func (s *TeamService) ReleaseTeamMemberHoldTx(ctx context.Context, tx *sql.Tx, teamID, ownerUserID, teamMemberID int64, holdID string, holdAmount float64, hasRemainingActiveHolds bool) (*TeamBalanceHoldSettlement, error) {
	return s.repo.ReleaseTeamMemberHoldTx(ctx, tx, teamID, ownerUserID, teamMemberID, holdID, holdAmount, hasRemainingActiveHolds)
}

// InvalidateAfterTeamHoldSettlement 供 Wave 2 在 balance_holds 事务提交后穿透失效双方缓存。
func (s *TeamService) InvalidateAfterTeamHoldSettlement(ctx context.Context, ownerUserID, memberUserID, teamMemberID int64) {
	s.invalidateUserAuthAndBalance(ctx, ownerUserID, 0)
	s.invalidateUserAuthAndBalance(ctx, memberUserID, teamMemberID)
}
