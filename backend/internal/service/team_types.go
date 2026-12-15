package service

import (
	"context"
	"database/sql"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

const (
	AccountTypePersonal   = "personal"
	AccountTypeTeamOwner  = "team_owner"
	AccountTypeTeamMember = "team_member"

	TeamApplicationStatusPending   = "pending"
	TeamApplicationStatusApproved  = "approved"
	TeamApplicationStatusRejected  = "rejected"
	TeamApplicationStatusCancelled = "cancelled"

	TeamInvitationStatusPending   = "pending"
	TeamInvitationStatusAccepted  = "accepted"
	TeamInvitationStatusRejected  = "rejected"
	TeamInvitationStatusCancelled = "cancelled"
	TeamInvitationStatusExpired   = "expired"

	TeamQuotaActionAllocate               = "allocate"
	TeamQuotaActionReclaim                = "reclaim"
	TeamQuotaActionLeaveRefund            = "leave_refund"
	TeamQuotaActionRemoveRefund           = "remove_refund"
	TeamQuotaActionLeavingHoldRefund      = "leaving_hold_refund"
	TeamQuotaActionLeavingOverdraftAbsorb = "leaving_overdraft_absorb"
	TeamQuotaActionPostLeaveUsageSettle   = "post_leave_usage_settle"
)

var (
	ErrTeamNotFound                = infraerrors.NotFound("TEAM_NOT_FOUND", "team not found")
	ErrTeamPermissionDenied        = infraerrors.Forbidden("TEAM_PERMISSION_DENIED", "only team owner can perform this operation")
	ErrTeamNotActive               = infraerrors.Forbidden("TEAM_NOT_ACTIVE", "team is not active")
	ErrAlreadyInTeam               = infraerrors.Conflict("ALREADY_IN_TEAM", "user already belongs to an active team")
	ErrTeamApplicationPending      = infraerrors.Conflict("TEAM_APPLICATION_PENDING", "a pending team application already exists")
	ErrTeamApplicationNotFound     = infraerrors.NotFound("TEAM_APPLICATION_NOT_FOUND", "team application not found")
	ErrTeamApplicationNotPending   = infraerrors.Conflict("TEAM_APPLICATION_NOT_PENDING", "team application is no longer pending")
	ErrTeamMemberNotFound          = infraerrors.NotFound("TEAM_MEMBER_NOT_FOUND", "team member not found")
	ErrTeamMemberLeavingConflict   = infraerrors.Conflict("TEAM_MEMBER_LEAVING", "user still has settling tasks in this team")
	ErrTeamMemberLimitReached      = infraerrors.Conflict("TEAM_MEMBER_LIMIT_REACHED", "team member limit reached")
	ErrTeamInvitationNotFound      = infraerrors.NotFound("TEAM_INVITATION_NOT_FOUND", "team invitation not found")
	ErrTeamInvitationAlreadyExists = infraerrors.Conflict("TEAM_INVITATION_EXISTS", "a pending invitation already exists for this user")
	ErrTeamInvitationExpired       = infraerrors.Conflict("TEAM_INVITATION_EXPIRED", "team invitation has expired")
	ErrTeamInvitationNotPending    = infraerrors.Conflict("TEAM_INVITATION_NOT_PENDING", "team invitation is no longer pending")
	ErrOwnerInsufficientBalance    = infraerrors.Conflict("OWNER_INSUFFICIENT_BALANCE", "team owner has insufficient available balance")
	ErrReclaimExceedsAvailable     = infraerrors.Conflict("RECLAIM_EXCEEDS_AVAILABLE", "reclaim amount exceeds member un-frozen available balance")
	ErrTeamInvalidAmount           = infraerrors.BadRequest("INVALID_AMOUNT", "amount must be a positive number")
	ErrTeamOwnerCannotLeave        = infraerrors.BadRequest("TEAM_OWNER_CANNOT_LEAVE", "team owner cannot leave the team directly")
	ErrTeamCannotInviteSelf        = infraerrors.BadRequest("TEAM_CANNOT_INVITE_SELF", "cannot invite yourself")
)

type Team struct {
	ID                 int64     `json:"id"`
	Name               string    `json:"name"`
	OwnerUserID        int64     `json:"owner_user_id"`
	OwnerEmail         string    `json:"owner_email,omitempty"`
	OwnerUsername      string    `json:"owner_username,omitempty"`
	Status             string    `json:"status"`
	MaxMembers         int       `json:"max_members"`
	ActiveMembersCount int       `json:"active_members_count,omitempty"`
	ActiveMemberCount  int       `json:"active_member_count"`
	MemberCount        int       `json:"member_count"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// FillCompatFields 同步团队成员计数的兼容别名字段，便于管理端前端无差异读取。
func (t *Team) FillCompatFields() {
	if t == nil {
		return
	}
	t.ActiveMemberCount = t.ActiveMembersCount
	t.MemberCount = t.ActiveMembersCount
}

type TeamApplication struct {
	ID                int64      `json:"id"`
	ApplicantUserID   int64      `json:"applicant_user_id"`
	ApplicantEmail    string     `json:"applicant_email,omitempty"`
	ApplicantUsername string     `json:"applicant_username,omitempty"`
	UserID            int64      `json:"user_id"`
	UserEmail         string     `json:"user_email,omitempty"`
	Username          string     `json:"username,omitempty"`
	TeamName          string     `json:"team_name"`
	Reason            string     `json:"reason"`
	Status            string     `json:"status"`
	AutoApproved      bool       `json:"auto_approved"`
	ReviewedBy        *int64     `json:"reviewed_by,omitempty"`
	ReviewedAt        *time.Time `json:"reviewed_at,omitempty"`
	RejectReason      string     `json:"reject_reason,omitempty"`
	CreatedTeamID     *int64     `json:"created_team_id,omitempty"`
	TeamID            *int64     `json:"team_id,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// FillCompatFields 同步申请人/建团 ID 的兼容别名字段，确保与前端 Admin 列表字段零摩擦对齐。
func (a *TeamApplication) FillCompatFields() {
	if a == nil {
		return
	}
	a.UserID = a.ApplicantUserID
	a.UserEmail = a.ApplicantEmail
	a.Username = a.ApplicantUsername
	a.TeamID = a.CreatedTeamID
}

// TeamMember 表示团队成员及其统一三字段额度快照。
type TeamMember struct {
	ID                    int64      `json:"id"`
	TeamID                int64      `json:"team_id"`
	UserID                int64      `json:"user_id"`
	Email                 string     `json:"email,omitempty"`
	Username              string     `json:"username,omitempty"`
	Role                  string     `json:"role"`
	Status                string     `json:"status"`
	LeaveReason           *string    `json:"leave_reason,omitempty"`
	AvailableBalance      float64    `json:"available_balance"`
	FrozenBalance         float64    `json:"frozen_balance"`
	TotalAllocatedBalance float64    `json:"total_allocated_balance"`
	TotalConsumed         float64    `json:"total_consumed"`
	JoinedAt              time.Time  `json:"joined_at"`
	LeavingAt             *time.Time `json:"leaving_at,omitempty"`
	LeftAt                *time.Time `json:"left_at,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

type TeamInvitation struct {
	ID              int64      `json:"id"`
	TeamID          int64      `json:"team_id"`
	TeamName        string     `json:"team_name,omitempty"`
	InviterUserID   int64      `json:"inviter_user_id"`
	InviterEmail    string     `json:"inviter_email,omitempty"`
	InviteeEmail    string     `json:"invitee_email"`
	InviteeUserID   int64      `json:"invitee_user_id"`
	InviteeUsername string     `json:"invitee_username,omitempty"`
	InitialQuota    float64    `json:"initial_quota"`
	Status          string     `json:"status"`
	ExpiresAt       time.Time  `json:"expires_at"`
	RespondedAt     *time.Time `json:"responded_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type TeamQuotaLedger struct {
	ID                    int64     `json:"id"`
	TeamID                int64     `json:"team_id"`
	TeamMemberID          int64     `json:"team_member_id"`
	OwnerUserID           int64     `json:"owner_user_id"`
	MemberUserID          int64     `json:"member_user_id"`
	MemberEmail           string    `json:"member_email,omitempty"`
	MemberUsername        string    `json:"member_username,omitempty"`
	OperatorUserID        *int64    `json:"operator_user_id,omitempty"`
	Action                string    `json:"action"`
	Amount                float64   `json:"amount"`
	OwnerBalanceBefore    float64   `json:"owner_balance_before"`
	OwnerBalanceAfter     float64   `json:"owner_balance_after"`
	MemberAllocatedBefore float64   `json:"member_allocated_before"`
	MemberAllocatedAfter  float64   `json:"member_allocated_after"`
	RefHoldID             *string   `json:"ref_hold_id,omitempty"`
	IdempotencyKey        *string   `json:"idempotency_key,omitempty"`
	Note                  string    `json:"note"`
	CreatedAt             time.Time `json:"created_at"`
}

type TeamOverview struct {
	TeamID                    int64     `json:"team_id"`
	TeamName                  string    `json:"team_name"`
	Status                    string    `json:"status"`
	OwnerUserID               int64     `json:"owner_user_id"`
	OwnerEmail                string    `json:"owner_email"`
	MaxMembers                int       `json:"max_members"`
	ActiveMemberCount         int       `json:"active_member_count"`
	LeavingMemberCount        int       `json:"leaving_member_count"`
	PendingInvitationCount    int       `json:"pending_invitation_count"`
	OwnerAvailableBalance     float64   `json:"owner_available_balance"`
	OwnerFrozenBalance        float64   `json:"owner_frozen_balance"`
	TotalMemberAvailableQuota float64   `json:"total_member_available_quota"`
	TotalMemberFrozenQuota    float64   `json:"total_member_frozen_quota"`
	CreatedAt                 time.Time `json:"created_at"`
}

type TeamQuotaAdjustResult struct {
	TeamID                  int64   `json:"team_id"`
	TeamMemberID            int64   `json:"team_member_id"`
	MemberUserID            int64   `json:"member_user_id"`
	Action                  string  `json:"action"`
	Amount                  float64 `json:"amount"`
	OwnerAvailableBalance   float64 `json:"owner_available_balance"`
	AvailableBalance        float64 `json:"available_balance"`
	FrozenBalance           float64 `json:"frozen_balance"`
	TotalAllocatedBalance   float64 `json:"total_allocated_balance"`
	IdempotentReplay        bool    `json:"idempotent_replay,omitempty"`
}

type TeamLeaveResult struct {
	TeamID          int64   `json:"team_id"`
	TeamMemberID    int64   `json:"team_member_id"`
	MemberUserID    int64   `json:"member_user_id"`
	OwnerUserID     int64   `json:"owner_user_id"`
	NewStatus       string  `json:"status"` // "left" | "removed" | "leaving"
	RefundedAmount  float64 `json:"refunded_amount"`
	RemainingFrozen float64 `json:"remaining_frozen"`
}

// TeamProfileContext 是 GET /api/v1/auth/me 与 GET /api/v1/user/profile 返回的团队块。
type TeamProfileContext struct {
	TeamID                int64   `json:"team_id"`
	TeamName              string  `json:"team_name"`
	OwnerEmail            string  `json:"owner_email"`
	TeamMemberID          int64   `json:"team_member_id"`
	Role                  string  `json:"role"`
	Status                string  `json:"status"`
	AvailableBalance      float64 `json:"available_balance"`
	FrozenBalance         float64 `json:"frozen_balance"`
	TotalAllocatedBalance float64 `json:"total_allocated_balance"`
	ActiveHoldCount       int     `json:"active_hold_count"`
}

type UserProfileTeamSummary struct {
	AccountType            string              `json:"account_type"`
	PersonalBalance        float64             `json:"personal_balance"`
	PersonalFrozenBalance  float64             `json:"personal_frozen_balance"`
	EffectiveBalance       float64             `json:"effective_balance"`
	EffectiveFrozenBalance float64             `json:"effective_frozen_balance"`
	AvailableBalance       float64             `json:"available_balance"`
	FrozenBalance          float64             `json:"frozen_balance"`
	TotalAllocatedBalance  float64             `json:"total_allocated_balance"`
	RechargeAllowed        bool                `json:"recharge_allowed"`
	Team                   *TeamProfileContext `json:"team"`
	PendingInvitationsCnt  int                 `json:"pending_invitations_count"`
	PendingTeamApplication *TeamApplication    `json:"pending_team_application"`
}

type TeamUsageFilter struct {
	TeamID       int64
	MemberUserID *int64
	Model        string
	BillingMode  string
	StartTime    *time.Time
	EndTime      *time.Time
}

type TeamUsageRecord struct {
	ID              int64          `json:"id"`
	TeamID          int64          `json:"team_id"`
	TeamMemberID    *int64         `json:"team_member_id,omitempty"`
	UserID          int64          `json:"user_id"`
	UserEmail       string         `json:"user_email"`
	Username        string         `json:"username"`
	RequestID       string         `json:"request_id"`
	Model           string         `json:"model"`
	BillingMode     string         `json:"billing_mode"`
	MediaTaskID     *string        `json:"media_task_id,omitempty"`
	MediaModality   *string        `json:"media_modality,omitempty"`
	DurationMs      *int           `json:"duration_ms,omitempty"`
	BillingMetadata map[string]any `json:"billing_metadata,omitempty"`
	InputTokens     int            `json:"input_tokens"`
	OutputTokens    int            `json:"output_tokens"`
	TotalCost       float64        `json:"total_cost"`
	ActualCost      float64        `json:"actual_cost"`
	CreatedAt       time.Time      `json:"created_at"`
}

type TeamUsageStats struct {
	TotalRequests int64                  `json:"total_requests"`
	TotalCost     float64                `json:"total_cost"`
	ActualCost    float64                `json:"actual_cost"`
	TotalTokens   int64                  `json:"total_tokens"`
	ByModel       []TeamUsageModelStat   `json:"by_model"`
	DailyTrend    []TeamUsageDailyPoint  `json:"daily_trend"`
}

type TeamUsageModelStat struct {
	Model      string  `json:"model"`
	Requests   int64   `json:"requests"`
	ActualCost float64 `json:"actual_cost"`
}

type TeamUsageDailyPoint struct {
	Date       string  `json:"date"`
	Requests   int64   `json:"requests"`
	ActualCost float64 `json:"actual_cost"`
}

type TeamMemberUsageSummary struct {
	TeamMemberID          int64   `json:"team_member_id"`
	UserID                int64   `json:"user_id"`
	Email                 string  `json:"email"`
	Username              string  `json:"username"`
	Role                  string  `json:"role"`
	Status                string  `json:"status"`
	AvailableBalance      float64 `json:"available_balance"`
	FrozenBalance         float64 `json:"frozen_balance"`
	TotalAllocatedBalance float64 `json:"total_allocated_balance"`
	Requests              int64   `json:"requests"`
	TotalCost             float64 `json:"total_cost"`
	ActualCost            float64 `json:"actual_cost"`
}

// TeamBalanceHoldSettlement 描述 Wave 2 多模态 balance_holds 在团队成员账本上结算/释放后的结果。
type TeamBalanceHoldSettlement struct {
	TeamMemberStatus      string
	NewAvailableBalance   float64
	NewFrozenBalance      float64
	OwnerRefundAmount     float64
	OwnerAbsorbedOverdraft float64
	FinalizedLeave        bool
}

// TeamBalanceHoldHook 暴露给 Wave 2 多模态异步任务预冻结/结算/释放直接复用的事务级钩子。
// 调用方在同一事务中按全局唯一锁序 teams -> users -> team_members -> balance_holds 调用。
type TeamBalanceHoldHook interface {
	ReserveTeamMemberBalanceTx(ctx context.Context, tx *sql.Tx, teamMemberID int64, holdAmount float64) (availableAfter, frozenAfter float64, err error)
	SettleTeamMemberHoldTx(ctx context.Context, tx *sql.Tx, teamID, ownerUserID, teamMemberID int64, holdID string, holdAmount, actualCost float64, hasRemainingActiveHolds bool) (*TeamBalanceHoldSettlement, error)
	ReleaseTeamMemberHoldTx(ctx context.Context, tx *sql.Tx, teamID, ownerUserID, teamMemberID int64, holdID string, holdAmount float64, hasRemainingActiveHolds bool) (*TeamBalanceHoldSettlement, error)
}

type TeamRepository interface {
	TeamActiveMemberReader
	TeamBalanceHoldHook

	GetTeamMemberAllocatedBalance(ctx context.Context, teamMemberID int64) (float64, error)
	GetTeamByOwner(ctx context.Context, ownerUserID int64) (*Team, error)
	GetTeamByID(ctx context.Context, teamID int64) (*Team, error)
	UpdateTeamName(ctx context.Context, teamID, ownerUserID int64, name string) (*Team, error)
	GetTeamOverview(ctx context.Context, ownerUserID int64) (*TeamOverview, error)

	SubmitApplication(ctx context.Context, applicantUserID int64, teamName, reason string, autoApprove bool, maxMembers int) (*TeamApplication, *Team, error)
	GetLatestApplicationByApplicant(ctx context.Context, applicantUserID int64) (*TeamApplication, error)
	CancelApplication(ctx context.Context, applicationID, applicantUserID int64) (*TeamApplication, error)
	ListApplicationsAdmin(ctx context.Context, status, search string, params pagination.PaginationParams) ([]TeamApplication, *pagination.PaginationResult, error)
	ApproveApplicationAdmin(ctx context.Context, applicationID, reviewerUserID int64, maxMembers int) (*TeamApplication, *Team, error)
	RejectApplicationAdmin(ctx context.Context, applicationID, reviewerUserID int64, rejectReason string) (*TeamApplication, error)

	CreateInvitation(ctx context.Context, ownerUserID int64, inviteeEmail string, initialQuota float64, expiresAt time.Time) (*TeamInvitation, error)
	GetInvitationByID(ctx context.Context, invitationID int64) (*TeamInvitation, error)
	ListTeamInvitations(ctx context.Context, ownerUserID int64, status string, params pagination.PaginationParams) ([]TeamInvitation, *pagination.PaginationResult, error)
	RevokeInvitation(ctx context.Context, invitationID, ownerUserID int64) error
	ListReceivedInvitations(ctx context.Context, inviteeUserID int64, status string) ([]TeamInvitation, error)
	CountPendingReceivedInvitations(ctx context.Context, inviteeUserID int64) (int, error)
	AcceptInvitation(ctx context.Context, invitationID, inviteeUserID int64) (*TeamMember, int64, error)
	RejectInvitation(ctx context.Context, invitationID, inviteeUserID int64) error

	ListTeamMembers(ctx context.Context, ownerUserID int64, includeInactive bool) ([]TeamMember, error)
	AllocateQuota(ctx context.Context, ownerUserID, teamMemberID int64, amount float64, idempotencyKey, note string) (*TeamQuotaAdjustResult, error)
	ReclaimQuota(ctx context.Context, ownerUserID, teamMemberID int64, amount float64, idempotencyKey, note string) (*TeamQuotaAdjustResult, error)
	LeaveTeam(ctx context.Context, memberUserID int64) (*TeamLeaveResult, error)
	RemoveMember(ctx context.Context, ownerUserID, teamMemberID int64) (*TeamLeaveResult, error)
	ListQuotaLedger(ctx context.Context, ownerUserID int64, memberUserID *int64, params pagination.PaginationParams) ([]TeamQuotaLedger, *pagination.PaginationResult, error)

	ListTeamsAdmin(ctx context.Context, status, search string, params pagination.PaginationParams) ([]Team, *pagination.PaginationResult, error)
	UpdateTeamAdmin(ctx context.Context, teamID int64, name *string, maxMembers *int, status *string) (*Team, error)

	ListTeamUsage(ctx context.Context, filter TeamUsageFilter, params pagination.PaginationParams) ([]TeamUsageRecord, *pagination.PaginationResult, error)
	GetTeamUsageStats(ctx context.Context, filter TeamUsageFilter) (*TeamUsageStats, error)
	GetTeamUsageByMember(ctx context.Context, filter TeamUsageFilter) ([]TeamMemberUsageSummary, error)
}
