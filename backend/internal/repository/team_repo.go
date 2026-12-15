package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type teamRepository struct {
	db *sql.DB
}

func NewTeamRepository(sqlDB *sql.DB) service.TeamRepository {
	return &teamRepository{db: sqlDB}
}

func (r *teamRepository) requireDB() error {
	if r == nil || r.db == nil {
		return errors.New("team repository database is nil")
	}
	return nil
}

// GetActiveMembershipByUserID 读取用户当前活跃的团队成员关系（含 owner 与 member）。
func (r *teamRepository) GetActiveMembershipByUserID(ctx context.Context, userID int64) (*service.TeamActiveMembership, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return nil, nil
	}
	var m service.TeamActiveMembership
	err := r.db.QueryRowContext(ctx, `
		SELECT tm.team_id, t.name, t.status, t.owner_user_id, COALESCE(ou.email, ''),
		       tm.id, tm.role, tm.status, tm.allocated_balance, tm.frozen_balance
		FROM team_members tm
		JOIN teams t ON t.id = tm.team_id
		LEFT JOIN users ou ON ou.id = t.owner_user_id
		WHERE tm.user_id = $1
		  AND tm.status = $2
		  AND t.status <> $3
		LIMIT 1
	`, userID, service.TeamMemberStatusActive, service.TeamStatusDissolved).Scan(
		&m.TeamID, &m.TeamName, &m.TeamStatus, &m.OwnerUserID, &m.OwnerEmail,
		&m.TeamMemberID, &m.Role, &m.Status, &m.AllocatedBalance, &m.FrozenBalance,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *teamRepository) GetTeamMemberAllocatedBalance(ctx context.Context, teamMemberID int64) (float64, error) {
	if err := r.requireDB(); err != nil {
		return 0, err
	}
	var balance float64
	err := r.db.QueryRowContext(ctx, `
		SELECT allocated_balance
		FROM team_members
		WHERE id = $1 AND status = $2
	`, teamMemberID, service.TeamMemberStatusActive).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, service.ErrTeamMemberNotFound
	}
	return balance, err
}

func (r *teamRepository) GetTeamByOwner(ctx context.Context, ownerUserID int64) (*service.Team, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	var t service.Team
	err := r.db.QueryRowContext(ctx, `
		SELECT t.id, t.name, t.owner_user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
		       t.status, t.max_members, t.created_at, t.updated_at
		FROM teams t
		LEFT JOIN users u ON u.id = t.owner_user_id
		WHERE t.owner_user_id = $1 AND t.status <> $2
		LIMIT 1
	`, ownerUserID, service.TeamStatusDissolved).Scan(
		&t.ID, &t.Name, &t.OwnerUserID, &t.OwnerEmail, &t.OwnerUsername,
		&t.Status, &t.MaxMembers, &t.CreatedAt, &t.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamNotFound
	}
	if err != nil {
		return nil, err
	}
	t.FillCompatFields()
	return &t, nil
}

func (r *teamRepository) GetTeamByID(ctx context.Context, teamID int64) (*service.Team, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	var t service.Team
	err := r.db.QueryRowContext(ctx, `
		SELECT t.id, t.name, t.owner_user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
		       t.status, t.max_members,
		       COALESCE((SELECT COUNT(*) FROM team_members tm WHERE tm.team_id = t.id AND tm.status = 'active'), 0),
		       t.created_at, t.updated_at
		FROM teams t
		LEFT JOIN users u ON u.id = t.owner_user_id
		WHERE t.id = $1
	`, teamID).Scan(
		&t.ID, &t.Name, &t.OwnerUserID, &t.OwnerEmail, &t.OwnerUsername,
		&t.Status, &t.MaxMembers, &t.ActiveMembersCount, &t.CreatedAt, &t.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamNotFound
	}
	if err != nil {
		return nil, err
	}
	t.FillCompatFields()
	return &t, nil
}

func (r *teamRepository) UpdateTeamName(ctx context.Context, teamID, ownerUserID int64, name string) (*service.Team, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE teams
		SET name = $1, updated_at = NOW()
		WHERE id = $2 AND owner_user_id = $3 AND status <> $4
	`, strings.TrimSpace(name), teamID, ownerUserID, service.TeamStatusDissolved)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, service.ErrTeamNotFound
	}
	return r.GetTeamByID(ctx, teamID)
}

func (r *teamRepository) GetTeamOverview(ctx context.Context, ownerUserID int64) (*service.TeamOverview, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	var ov service.TeamOverview
	err := r.db.QueryRowContext(ctx, `
		SELECT t.id, t.name, t.status, t.owner_user_id, COALESCE(u.email, ''), t.max_members,
		       COALESCE(u.balance, 0), COALESCE(u.frozen_balance, 0), t.created_at,
		       COALESCE((SELECT COUNT(*) FROM team_members tm WHERE tm.team_id = t.id AND tm.status = 'active'), 0),
		       COALESCE((SELECT COUNT(*) FROM team_members tm WHERE tm.team_id = t.id AND tm.status = 'leaving'), 0),
		       COALESCE((SELECT COUNT(*) FROM team_invitations ti WHERE ti.team_id = t.id AND ti.status = 'pending' AND ti.expires_at > NOW()), 0),
		       COALESCE((SELECT SUM(tm.allocated_balance) FROM team_members tm WHERE tm.team_id = t.id AND tm.role = 'member' AND tm.status = 'active'), 0),
		       COALESCE((SELECT SUM(tm.frozen_balance) FROM team_members tm WHERE tm.team_id = t.id AND tm.role = 'member' AND tm.status IN ('active', 'leaving')), 0)
		FROM teams t
		JOIN users u ON u.id = t.owner_user_id
		WHERE t.owner_user_id = $1 AND t.status <> $2
		LIMIT 1
	`, ownerUserID, service.TeamStatusDissolved).Scan(
		&ov.TeamID, &ov.TeamName, &ov.Status, &ov.OwnerUserID, &ov.OwnerEmail, &ov.MaxMembers,
		&ov.OwnerAvailableBalance, &ov.OwnerFrozenBalance, &ov.CreatedAt,
		&ov.ActiveMemberCount, &ov.LeavingMemberCount, &ov.PendingInvitationCount,
		&ov.TotalMemberAvailableQuota, &ov.TotalMemberFrozenQuota,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamNotFound
	}
	if err != nil {
		return nil, err
	}
	return &ov, nil
}

// SubmitApplication 提交个人账号升级团队主账号申请。
// 开启 autoApprove 时，在同一事务中锁申请人 users 行 → 校验非活跃团队成员 → 建团 + 插入 owner 成员行 + 审批通过。
func (r *teamRepository) SubmitApplication(
	ctx context.Context,
	applicantUserID int64,
	teamName, reason string,
	autoApprove bool,
	maxMembers int,
) (*service.TeamApplication, *service.Team, error) {
	if err := r.requireDB(); err != nil {
		return nil, nil, err
	}
	if maxMembers < 1 {
		maxMembers = 20
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 锁序：锁申请人 users 行，串行化「申请建团」与「同意他人入团邀请」的并发竞态
	var existsID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, applicantUserID).Scan(&existsID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, service.ErrUserNotFound
		}
		return nil, nil, err
	}

	// 校验当前未加入任何活跃团队（包含已是主账号或活跃成员）
	var activeCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_members WHERE user_id = $1 AND status = 'active'`, applicantUserID).Scan(&activeCount); err != nil {
		return nil, nil, err
	}
	if activeCount > 0 {
		return nil, nil, service.ErrAlreadyInTeam
	}

	// 校验不存在未处理的待审批申请
	var pendingCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_applications WHERE applicant_user_id = $1 AND status = 'pending'`, applicantUserID).Scan(&pendingCount); err != nil {
		return nil, nil, err
	}
	if pendingCount > 0 {
		return nil, nil, service.ErrTeamApplicationPending
	}

	var createdTeam *service.Team
	var createdTeamID *int64
	appStatus := service.TeamApplicationStatusPending
	var reviewedAt *time.Time

	if autoApprove {
		team, createErr := createTeamWithOwnerTx(ctx, tx, applicantUserID, teamName, maxMembers)
		if createErr != nil {
			return nil, nil, createErr
		}
		createdTeam = team
		tid := team.ID
		createdTeamID = &tid
		appStatus = service.TeamApplicationStatusApproved
		now := time.Now().UTC()
		reviewedAt = &now
	}

	var app service.TeamApplication
	err = tx.QueryRowContext(ctx, `
		INSERT INTO team_applications (
			applicant_user_id, team_name, reason, status, auto_approved,
			reviewed_at, created_team_id, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW())
		RETURNING id, applicant_user_id, team_name, reason, status, auto_approved,
		          reviewed_by, reviewed_at, reject_reason, created_team_id, created_at, updated_at
	`, applicantUserID, strings.TrimSpace(teamName), strings.TrimSpace(reason), appStatus, autoApprove, reviewedAt, createdTeamID).Scan(
		&app.ID, &app.ApplicantUserID, &app.TeamName, &app.Reason, &app.Status, &app.AutoApproved,
		&app.ReviewedBy, &app.ReviewedAt, &app.RejectReason, &app.CreatedTeamID, &app.CreatedAt, &app.UpdatedAt,
	)
	if err != nil {
		return nil, nil, err
	}

	if autoApprove {
		// 自动建团成功后取消该用户收到的所有待处理团队邀请
		if _, err := tx.ExecContext(ctx, `
			UPDATE team_invitations
			SET status = 'cancelled', responded_at = NOW(), updated_at = NOW()
			WHERE invitee_user_id = $1 AND status = 'pending'
		`, applicantUserID); err != nil {
			return nil, nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	app.FillCompatFields()
	if createdTeam != nil {
		createdTeam.ActiveMembersCount = 1
		createdTeam.FillCompatFields()
	}
	return &app, createdTeam, nil
}

func createTeamWithOwnerTx(ctx context.Context, tx *sql.Tx, ownerUserID int64, teamName string, maxMembers int) (*service.Team, error) {
	var team service.Team
	err := tx.QueryRowContext(ctx, `
		INSERT INTO teams (name, owner_user_id, status, max_members, created_at, updated_at)
		VALUES ($1, $2, 'active', $3, NOW(), NOW())
		RETURNING id, name, owner_user_id, status, max_members, created_at, updated_at
	`, strings.TrimSpace(teamName), ownerUserID, maxMembers).Scan(
		&team.ID, &team.Name, &team.OwnerUserID, &team.Status, &team.MaxMembers, &team.CreatedAt, &team.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	// 同步写入 owner 的 team_members 活跃记录，由 uq_team_members_active_user 统一锁死跨团竞态
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO team_members (
			team_id, user_id, role, status, allocated_balance, frozen_balance, joined_at, created_at, updated_at
		) VALUES ($1, $2, 'owner', 'active', 0, 0, NOW(), NOW(), NOW())
	`, team.ID, ownerUserID); err != nil {
		return nil, err
	}
	return &team, nil
}

func (r *teamRepository) GetLatestApplicationByApplicant(ctx context.Context, applicantUserID int64) (*service.TeamApplication, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	var app service.TeamApplication
	err := r.db.QueryRowContext(ctx, `
		SELECT ta.id, ta.applicant_user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
		       ta.team_name, ta.reason, ta.status, ta.auto_approved,
		       ta.reviewed_by, ta.reviewed_at, ta.reject_reason, ta.created_team_id, ta.created_at, ta.updated_at
		FROM team_applications ta
		LEFT JOIN users u ON u.id = ta.applicant_user_id
		WHERE ta.applicant_user_id = $1
		ORDER BY ta.created_at DESC, ta.id DESC
		LIMIT 1
	`, applicantUserID).Scan(
		&app.ID, &app.ApplicantUserID, &app.ApplicantEmail, &app.ApplicantUsername,
		&app.TeamName, &app.Reason, &app.Status, &app.AutoApproved,
		&app.ReviewedBy, &app.ReviewedAt, &app.RejectReason, &app.CreatedTeamID, &app.CreatedAt, &app.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	app.FillCompatFields()
	return &app, nil
}

func (r *teamRepository) CancelApplication(ctx context.Context, applicationID, applicantUserID int64) (*service.TeamApplication, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	var app service.TeamApplication
	err := r.db.QueryRowContext(ctx, `
		UPDATE team_applications
		SET status = 'cancelled', updated_at = NOW()
		WHERE id = $1 AND applicant_user_id = $2 AND status = 'pending'
		RETURNING id, applicant_user_id, team_name, reason, status, auto_approved,
		          reviewed_by, reviewed_at, reject_reason, created_team_id, created_at, updated_at
	`, applicationID, applicantUserID).Scan(
		&app.ID, &app.ApplicantUserID, &app.TeamName, &app.Reason, &app.Status, &app.AutoApproved,
		&app.ReviewedBy, &app.ReviewedAt, &app.RejectReason, &app.CreatedTeamID, &app.CreatedAt, &app.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamApplicationNotPending
	}
	if err != nil {
		return nil, err
	}
	app.FillCompatFields()
	return &app, nil
}

func (r *teamRepository) ListApplicationsAdmin(ctx context.Context, status, search string, params pagination.PaginationParams) ([]service.TeamApplication, *pagination.PaginationResult, error) {
	if err := r.requireDB(); err != nil {
		return nil, nil, err
	}
	where := "WHERE 1=1"
	args := []any{}
	if s := strings.TrimSpace(status); s != "" {
		args = append(args, s)
		where += fmt.Sprintf(" AND ta.status = $%d", len(args))
	}
	if kw := strings.TrimSpace(search); kw != "" {
		args = append(args, "%"+strings.ToLower(kw)+"%")
		where += fmt.Sprintf(" AND (LOWER(ta.team_name) LIKE $%d OR LOWER(COALESCE(u.email, '')) LIKE $%d OR LOWER(COALESCE(u.username, '')) LIKE $%d)", len(args), len(args), len(args))
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM team_applications ta LEFT JOIN users u ON u.id = ta.applicant_user_id "+where, args...).Scan(&total); err != nil {
		return nil, nil, err
	}

	args = append(args, params.Limit(), params.Offset())
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT ta.id, ta.applicant_user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
		       ta.team_name, ta.reason, ta.status, ta.auto_approved,
		       ta.reviewed_by, ta.reviewed_at, ta.reject_reason, ta.created_team_id, ta.created_at, ta.updated_at
		FROM team_applications ta
		LEFT JOIN users u ON u.id = ta.applicant_user_id
		%s
		ORDER BY ta.created_at DESC, ta.id DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.TeamApplication, 0)
	for rows.Next() {
		var app service.TeamApplication
		if err := rows.Scan(
			&app.ID, &app.ApplicantUserID, &app.ApplicantEmail, &app.ApplicantUsername,
			&app.TeamName, &app.Reason, &app.Status, &app.AutoApproved,
			&app.ReviewedBy, &app.ReviewedAt, &app.RejectReason, &app.CreatedTeamID, &app.CreatedAt, &app.UpdatedAt,
		); err != nil {
			return nil, nil, err
		}
		app.FillCompatFields()
		items = append(items, app)
	}
	return items, paginationResultFromTotal(total, params), rows.Err()
}

func (r *teamRepository) ApproveApplicationAdmin(ctx context.Context, applicationID, reviewerUserID int64, maxMembers int) (*service.TeamApplication, *service.Team, error) {
	if err := r.requireDB(); err != nil {
		return nil, nil, err
	}
	if maxMembers < 1 {
		maxMembers = 20
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var app service.TeamApplication
	err = tx.QueryRowContext(ctx, `
		SELECT id, applicant_user_id, team_name, reason, status
		FROM team_applications
		WHERE id = $1
		FOR UPDATE
	`, applicationID).Scan(&app.ID, &app.ApplicantUserID, &app.TeamName, &app.Reason, &app.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, service.ErrTeamApplicationNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if app.Status != service.TeamApplicationStatusPending {
		return nil, nil, service.ErrTeamApplicationNotPending
	}

	// 锁申请人 users 行防止审批与受邀入团并发竞态
	var uid int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, app.ApplicantUserID).Scan(&uid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, service.ErrUserNotFound
		}
		return nil, nil, err
	}

	var activeCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_members WHERE user_id = $1 AND status = 'active'`, app.ApplicantUserID).Scan(&activeCount); err != nil {
		return nil, nil, err
	}
	if activeCount > 0 {
		return nil, nil, service.ErrAlreadyInTeam
	}

	team, err := createTeamWithOwnerTx(ctx, tx, app.ApplicantUserID, app.TeamName, maxMembers)
	if err != nil {
		return nil, nil, err
	}

	err = tx.QueryRowContext(ctx, `
		UPDATE team_applications
		SET status = 'approved', reviewed_by = $1, reviewed_at = NOW(), created_team_id = $2, updated_at = NOW()
		WHERE id = $3
		RETURNING id, applicant_user_id, team_name, reason, status, auto_approved,
		          reviewed_by, reviewed_at, reject_reason, created_team_id, created_at, updated_at
	`, reviewerUserID, team.ID, applicationID).Scan(
		&app.ID, &app.ApplicantUserID, &app.TeamName, &app.Reason, &app.Status, &app.AutoApproved,
		&app.ReviewedBy, &app.ReviewedAt, &app.RejectReason, &app.CreatedTeamID, &app.CreatedAt, &app.UpdatedAt,
	)
	if err != nil {
		return nil, nil, err
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE team_invitations
		SET status = 'cancelled', responded_at = NOW(), updated_at = NOW()
		WHERE invitee_user_id = $1 AND status = 'pending'
	`, app.ApplicantUserID); err != nil {
		return nil, nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	app.FillCompatFields()
	if team != nil {
		team.ActiveMembersCount = 1
		team.FillCompatFields()
	}
	return &app, team, nil
}

func (r *teamRepository) RejectApplicationAdmin(ctx context.Context, applicationID, reviewerUserID int64, rejectReason string) (*service.TeamApplication, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	var app service.TeamApplication
	err := r.db.QueryRowContext(ctx, `
		UPDATE team_applications
		SET status = 'rejected', reviewed_by = $1, reviewed_at = NOW(), reject_reason = $2, updated_at = NOW()
		WHERE id = $3 AND status = 'pending'
		RETURNING id, applicant_user_id, team_name, reason, status, auto_approved,
		          reviewed_by, reviewed_at, reject_reason, created_team_id, created_at, updated_at
	`, reviewerUserID, strings.TrimSpace(rejectReason), applicationID).Scan(
		&app.ID, &app.ApplicantUserID, &app.TeamName, &app.Reason, &app.Status, &app.AutoApproved,
		&app.ReviewedBy, &app.ReviewedAt, &app.RejectReason, &app.CreatedTeamID, &app.CreatedAt, &app.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamApplicationNotPending
	}
	if err != nil {
		return nil, err
	}
	app.FillCompatFields()
	return &app, nil
}

// CreateInvitation 团队主账号按邮箱邀请其他个人账号（不预扣主账号余额）。
func (r *teamRepository) CreateInvitation(ctx context.Context, ownerUserID int64, inviteeEmail string, initialQuota float64, expiresAt time.Time) (*service.TeamInvitation, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	normalizedEmail := strings.ToLower(strings.TrimSpace(inviteeEmail))
	if normalizedEmail == "" {
		return nil, service.ErrUserNotFound
	}
	initialQuota = service.QuantizeUsageBillingAmount(initialQuota)
	if initialQuota < 0 || math.IsNaN(initialQuota) || math.IsInf(initialQuota, 0) {
		return nil, service.ErrTeamInvalidAmount
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 锁序 1: teams
	var teamID int64
	var teamName, teamStatus string
	var maxMembers int
	err = tx.QueryRowContext(ctx, `
		SELECT id, name, status, max_members
		FROM teams
		WHERE owner_user_id = $1 AND status <> 'dissolved'
		FOR UPDATE
	`, ownerUserID).Scan(&teamID, &teamName, &teamStatus, &maxMembers)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamPermissionDenied
	}
	if err != nil {
		return nil, err
	}
	if teamStatus != service.TeamStatusActive {
		return nil, service.ErrTeamNotActive
	}

	// 检查团队人数上限（含 owner）
	var currentCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_members WHERE team_id = $1 AND status = 'active'`, teamID).Scan(&currentCount); err != nil {
		return nil, err
	}
	if currentCount >= maxMembers {
		return nil, service.ErrTeamMemberLimitReached
	}

	// 查找受邀人
	var inviteeID int64
	var inviteeStatus, inviteeUsername string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status, COALESCE(username, '')
		FROM users
		WHERE LOWER(email) = $1 AND deleted_at IS NULL
		LIMIT 1
	`, normalizedEmail).Scan(&inviteeID, &inviteeStatus, &inviteeUsername)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	if inviteeID == ownerUserID {
		return nil, service.ErrTeamCannotInviteSelf
	}
	if inviteeStatus != service.StatusActive {
		return nil, service.ErrUserNotActive
	}

	// 校验受邀人当前不处于任何活跃团队，且在本团没有未收口的 leaving 记录
	var activeOther int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_members WHERE user_id = $1 AND status = 'active'`, inviteeID).Scan(&activeOther); err != nil {
		return nil, err
	}
	if activeOther > 0 {
		return nil, service.ErrAlreadyInTeam
	}
	var leavingSame int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_members WHERE team_id = $1 AND user_id = $2 AND status = 'leaving'`, teamID, inviteeID).Scan(&leavingSame); err != nil {
		return nil, err
	}
	if leavingSame > 0 {
		return nil, service.ErrTeamMemberLeavingConflict
	}

	// 清理已过期邀请再校验重复 pending
	_, _ = tx.ExecContext(ctx, `
		UPDATE team_invitations
		SET status = 'expired', updated_at = NOW()
		WHERE team_id = $1 AND invitee_user_id = $2 AND status = 'pending' AND expires_at <= NOW()
	`, teamID, inviteeID)

	var pendingInv int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_invitations WHERE team_id = $1 AND invitee_user_id = $2 AND status = 'pending'`, teamID, inviteeID).Scan(&pendingInv); err != nil {
		return nil, err
	}
	if pendingInv > 0 {
		return nil, service.ErrTeamInvitationAlreadyExists
	}

	var inv service.TeamInvitation
	err = tx.QueryRowContext(ctx, `
		INSERT INTO team_invitations (
			team_id, inviter_user_id, invitee_email, invitee_user_id,
			initial_quota, status, expires_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, 'pending', $6, NOW(), NOW())
		RETURNING id, team_id, inviter_user_id, invitee_email, invitee_user_id,
		          initial_quota, status, expires_at, responded_at, created_at, updated_at
	`, teamID, ownerUserID, normalizedEmail, inviteeID, initialQuota, expiresAt).Scan(
		&inv.ID, &inv.TeamID, &inv.InviterUserID, &inv.InviteeEmail, &inv.InviteeUserID,
		&inv.InitialQuota, &inv.Status, &inv.ExpiresAt, &inv.RespondedAt, &inv.CreatedAt, &inv.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	inv.TeamName = teamName
	inv.InviteeUsername = inviteeUsername

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &inv, nil
}

func (r *teamRepository) ListTeamInvitations(ctx context.Context, ownerUserID int64, status string, params pagination.PaginationParams) ([]service.TeamInvitation, *pagination.PaginationResult, error) {
	if err := r.requireDB(); err != nil {
		return nil, nil, err
	}
	team, err := r.GetTeamByOwner(ctx, ownerUserID)
	if err != nil {
		return nil, nil, err
	}

	where := "WHERE ti.team_id = $1"
	args := []any{team.ID}
	if s := strings.TrimSpace(status); s != "" {
		args = append(args, s)
		where += fmt.Sprintf(" AND ti.status = $%d", len(args))
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM team_invitations ti "+where, args...).Scan(&total); err != nil {
		return nil, nil, err
	}

	args = append(args, params.Limit(), params.Offset())
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT ti.id, ti.team_id, t.name, ti.inviter_user_id, COALESCE(iu.email, ''),
		       ti.invitee_email, ti.invitee_user_id, COALESCE(eu.username, ''),
		       ti.initial_quota, ti.status, ti.expires_at, ti.responded_at, ti.created_at, ti.updated_at
		FROM team_invitations ti
		JOIN teams t ON t.id = ti.team_id
		LEFT JOIN users iu ON iu.id = ti.inviter_user_id
		LEFT JOIN users eu ON eu.id = ti.invitee_user_id
		%s
		ORDER BY ti.created_at DESC, ti.id DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.TeamInvitation, 0)
	for rows.Next() {
		var inv service.TeamInvitation
		if err := rows.Scan(
			&inv.ID, &inv.TeamID, &inv.TeamName, &inv.InviterUserID, &inv.InviterEmail,
			&inv.InviteeEmail, &inv.InviteeUserID, &inv.InviteeUsername,
			&inv.InitialQuota, &inv.Status, &inv.ExpiresAt, &inv.RespondedAt, &inv.CreatedAt, &inv.UpdatedAt,
		); err != nil {
			return nil, nil, err
		}
		items = append(items, inv)
	}
	return items, paginationResultFromTotal(total, params), rows.Err()
}

func (r *teamRepository) GetInvitationByID(ctx context.Context, invitationID int64) (*service.TeamInvitation, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	var inv service.TeamInvitation
	err := r.db.QueryRowContext(ctx, `
		SELECT ti.id, ti.team_id, t.name, ti.inviter_user_id, COALESCE(iu.email, ''),
		       ti.invitee_email, ti.invitee_user_id, COALESCE(eu.username, ''),
		       ti.initial_quota, ti.status, ti.expires_at, ti.responded_at, ti.created_at, ti.updated_at
		FROM team_invitations ti
		JOIN teams t ON t.id = ti.team_id
		LEFT JOIN users iu ON iu.id = ti.inviter_user_id
		LEFT JOIN users eu ON eu.id = ti.invitee_user_id
		WHERE ti.id = $1
		LIMIT 1
	`, invitationID).Scan(
		&inv.ID, &inv.TeamID, &inv.TeamName, &inv.InviterUserID, &inv.InviterEmail,
		&inv.InviteeEmail, &inv.InviteeUserID, &inv.InviteeUsername,
		&inv.InitialQuota, &inv.Status, &inv.ExpiresAt, &inv.RespondedAt, &inv.CreatedAt, &inv.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamInvitationNotFound
	}
	if err != nil {
		return nil, err
	}
	return &inv, nil
}

func (r *teamRepository) RevokeInvitation(ctx context.Context, invitationID, ownerUserID int64) error {
	if err := r.requireDB(); err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE team_invitations ti
		SET status = 'cancelled', responded_at = NOW(), updated_at = NOW()
		FROM teams t
		WHERE ti.id = $1 AND ti.team_id = t.id AND t.owner_user_id = $2 AND ti.status = 'pending'
	`, invitationID, ownerUserID)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return service.ErrTeamInvitationNotPending
	}
	return nil
}

func (r *teamRepository) ListReceivedInvitations(ctx context.Context, inviteeUserID int64, status string) ([]service.TeamInvitation, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	where := "WHERE ti.invitee_user_id = $1"
	args := []any{inviteeUserID}
	if s := strings.TrimSpace(status); s != "" {
		args = append(args, s)
		where += fmt.Sprintf(" AND ti.status = $%d", len(args))
	} else {
		where += " AND ti.status = 'pending' AND ti.expires_at > NOW()"
	}

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT ti.id, ti.team_id, t.name, ti.inviter_user_id, COALESCE(iu.email, ''),
		       ti.invitee_email, ti.invitee_user_id, COALESCE(eu.username, ''),
		       ti.initial_quota, ti.status, ti.expires_at, ti.responded_at, ti.created_at, ti.updated_at
		FROM team_invitations ti
		JOIN teams t ON t.id = ti.team_id
		LEFT JOIN users iu ON iu.id = ti.inviter_user_id
		LEFT JOIN users eu ON eu.id = ti.invitee_user_id
		%s
		ORDER BY ti.created_at DESC, ti.id DESC
	`, where), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.TeamInvitation, 0)
	for rows.Next() {
		var inv service.TeamInvitation
		if err := rows.Scan(
			&inv.ID, &inv.TeamID, &inv.TeamName, &inv.InviterUserID, &inv.InviterEmail,
			&inv.InviteeEmail, &inv.InviteeUserID, &inv.InviteeUsername,
			&inv.InitialQuota, &inv.Status, &inv.ExpiresAt, &inv.RespondedAt, &inv.CreatedAt, &inv.UpdatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, inv)
	}
	return items, rows.Err()
}

func (r *teamRepository) CountPendingReceivedInvitations(ctx context.Context, inviteeUserID int64) (int, error) {
	if err := r.requireDB(); err != nil {
		return 0, err
	}
	var count int
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM team_invitations ti
		JOIN teams t ON t.id = ti.team_id
		WHERE ti.invitee_user_id = $1 AND ti.status = 'pending' AND ti.expires_at > NOW() AND t.status = 'active'
	`, inviteeUserID).Scan(&count)
	return count, err
}

// AcceptInvitation 个人账号同意团队邀请（全局锁序：teams -> users(id ASC) -> team_members）。
func (r *teamRepository) AcceptInvitation(ctx context.Context, invitationID, inviteeUserID int64) (*service.TeamMember, int64, error) {
	if err := r.requireDB(); err != nil {
		return nil, 0, err
	}

	// 预读 team_id 与 owner_user_id 以确定全局加锁顺序
	var preTeamID, preOwnerID int64
	err := r.db.QueryRowContext(ctx, `
		SELECT ti.team_id, t.owner_user_id
		FROM team_invitations ti
		JOIN teams t ON t.id = ti.team_id
		WHERE ti.id = $1 AND ti.invitee_user_id = $2
	`, invitationID, inviteeUserID).Scan(&preTeamID, &preOwnerID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, service.ErrTeamInvitationNotFound
	}
	if err != nil {
		return nil, 0, err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	// 锁序 1: teams
	var teamStatus string
	var ownerUserID int64
	var maxMembers int
	err = tx.QueryRowContext(ctx, `
		SELECT owner_user_id, status, max_members
		FROM teams
		WHERE id = $1
		FOR UPDATE
	`, preTeamID).Scan(&ownerUserID, &teamStatus, &maxMembers)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, service.ErrTeamNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if teamStatus != service.TeamStatusActive {
		return nil, 0, service.ErrTeamNotActive
	}

	// 锁序 2: users 按 id 升序锁定 owner 与 invitee，杜绝 AB-BA 死锁
	firstUID, secondUID := ownerUserID, inviteeUserID
	if firstUID > secondUID {
		firstUID, secondUID = secondUID, firstUID
	}
	var ownerBalance float64
	for _, uid := range []int64{firstUID, secondUID} {
		var bal float64
		if err := tx.QueryRowContext(ctx, `SELECT balance FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, uid).Scan(&bal); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, 0, service.ErrUserNotFound
			}
			return nil, 0, err
		}
		if uid == ownerUserID {
			ownerBalance = bal
		}
	}

	// 锁定并二次校验邀请记录
	var invStatus string
	var initialQuota float64
	var expiresAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT status, initial_quota, expires_at
		FROM team_invitations
		WHERE id = $1 AND team_id = $2 AND invitee_user_id = $3
		FOR UPDATE
	`, invitationID, preTeamID, inviteeUserID).Scan(&invStatus, &initialQuota, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, service.ErrTeamInvitationNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if invStatus != service.TeamInvitationStatusPending {
		return nil, 0, service.ErrTeamInvitationNotPending
	}
	if time.Now().After(expiresAt) {
		_, _ = tx.ExecContext(ctx, `UPDATE team_invitations SET status = 'expired', updated_at = NOW() WHERE id = $1`, invitationID)
		_ = tx.Commit()
		return nil, 0, service.ErrTeamInvitationExpired
	}

	// 校验人数上限与受邀人唯一归属约束
	var activeMembers int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_members WHERE team_id = $1 AND status = 'active'`, preTeamID).Scan(&activeMembers); err != nil {
		return nil, 0, err
	}
	if activeMembers >= maxMembers {
		return nil, 0, service.ErrTeamMemberLimitReached
	}

	var activeUserTeams int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_members WHERE user_id = $1 AND status = 'active'`, inviteeUserID).Scan(&activeUserTeams); err != nil {
		return nil, 0, err
	}
	if activeUserTeams > 0 {
		return nil, 0, service.ErrAlreadyInTeam
	}
	var leavingSame int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_members WHERE team_id = $1 AND user_id = $2 AND status = 'leaving'`, preTeamID, inviteeUserID).Scan(&leavingSame); err != nil {
		return nil, 0, err
	}
	if leavingSame > 0 {
		return nil, 0, service.ErrTeamMemberLeavingConflict
	}

	initialQuota = service.QuantizeUsageBillingAmount(initialQuota)
	ownerBalanceAfter := ownerBalance
	if initialQuota > 0 {
		if ownerBalance < initialQuota {
			return nil, 0, service.ErrOwnerInsufficientBalance
		}
		err = tx.QueryRowContext(ctx, `
			UPDATE users
			SET balance = balance - $1, updated_at = NOW()
			WHERE id = $2 AND balance >= $1
			RETURNING balance
		`, initialQuota, ownerUserID).Scan(&ownerBalanceAfter)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, service.ErrOwnerInsufficientBalance
		}
		if err != nil {
			return nil, 0, err
		}
	}

	var member service.TeamMember
	err = tx.QueryRowContext(ctx, `
		INSERT INTO team_members (
			team_id, user_id, role, status, allocated_balance, frozen_balance, joined_at, created_at, updated_at
		) VALUES ($1, $2, 'member', 'active', $3, 0, NOW(), NOW(), NOW())
		RETURNING id, team_id, user_id, role, status, leave_reason, allocated_balance, frozen_balance, joined_at, leaving_at, left_at, created_at, updated_at
	`, preTeamID, inviteeUserID, initialQuota).Scan(
		&member.ID, &member.TeamID, &member.UserID, &member.Role, &member.Status, &member.LeaveReason,
		&member.AvailableBalance, &member.FrozenBalance, &member.JoinedAt, &member.LeavingAt, &member.LeftAt,
		&member.CreatedAt, &member.UpdatedAt,
	)
	if err != nil {
		return nil, 0, err
	}
	member.TotalAllocatedBalance = service.QuantizeUsageBillingAmount(member.AvailableBalance + member.FrozenBalance)

	if initialQuota > 0 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO team_quota_ledger (
				team_id, team_member_id, owner_user_id, member_user_id, operator_user_id,
				action, amount, owner_balance_before, owner_balance_after,
				member_allocated_before, member_allocated_after, note, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 0, $10, 'initial quota on invitation accept', NOW())
		`, preTeamID, member.ID, ownerUserID, inviteeUserID, ownerUserID,
			service.TeamQuotaActionAllocate, initialQuota, ownerBalance, ownerBalanceAfter, member.AvailableBalance,
		); err != nil {
			return nil, 0, err
		}
	}

	// 标记本邀请为 accepted，并取消受邀人其他 pending 邀请及待审核建团申请
	if _, err := tx.ExecContext(ctx, `
		UPDATE team_invitations
		SET status = 'accepted', responded_at = NOW(), updated_at = NOW()
		WHERE id = $1
	`, invitationID); err != nil {
		return nil, 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE team_invitations
		SET status = 'cancelled', responded_at = NOW(), updated_at = NOW()
		WHERE invitee_user_id = $1 AND status = 'pending' AND id <> $2
	`, inviteeUserID, invitationID); err != nil {
		return nil, 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE team_applications
		SET status = 'cancelled', updated_at = NOW()
		WHERE applicant_user_id = $1 AND status = 'pending'
	`, inviteeUserID); err != nil {
		return nil, 0, err
	}

	// 清理受邀人名下未支付的 PENDING 充值订单，防止入团后产生入账歧义
	_, _ = tx.ExecContext(ctx, `
		UPDATE payment_orders
		SET status = 'CANCELLED', updated_at = NOW()
		WHERE user_id = $1 AND status = 'PENDING'
	`, inviteeUserID)

	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return &member, ownerUserID, nil
}

func (r *teamRepository) RejectInvitation(ctx context.Context, invitationID, inviteeUserID int64) error {
	if err := r.requireDB(); err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE team_invitations
		SET status = 'rejected', responded_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND invitee_user_id = $2 AND status = 'pending'
	`, invitationID, inviteeUserID)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return service.ErrTeamInvitationNotPending
	}
	return nil
}

func (r *teamRepository) ListTeamMembers(ctx context.Context, ownerUserID int64, includeInactive bool) ([]service.TeamMember, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	team, err := r.GetTeamByOwner(ctx, ownerUserID)
	if err != nil {
		return nil, err
	}

	statusFilter := "AND tm.status IN ('active', 'leaving')"
	if includeInactive {
		statusFilter = ""
	}

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT tm.id, tm.team_id, tm.user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
		       tm.role, tm.status, tm.leave_reason, tm.allocated_balance, tm.frozen_balance,
		       COALESCE((
		           SELECT SUM(ul.actual_cost)
		           FROM usage_logs ul
		           WHERE ul.team_id = tm.team_id
		             AND (ul.team_member_id = tm.id OR (ul.team_member_id IS NULL AND ul.user_id = tm.user_id))
		       ), 0),
		       tm.joined_at, tm.leaving_at, tm.left_at, tm.created_at, tm.updated_at
		FROM team_members tm
		LEFT JOIN users u ON u.id = tm.user_id
		WHERE tm.team_id = $1 %s
		ORDER BY CASE WHEN tm.role = 'owner' THEN 0 ELSE 1 END,
		         CASE WHEN tm.status = 'active' THEN 0 WHEN tm.status = 'leaving' THEN 1 ELSE 2 END,
		         tm.joined_at ASC
	`, statusFilter), team.ID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	members := make([]service.TeamMember, 0)
	for rows.Next() {
		var m service.TeamMember
		if err := rows.Scan(
			&m.ID, &m.TeamID, &m.UserID, &m.Email, &m.Username,
			&m.Role, &m.Status, &m.LeaveReason, &m.AvailableBalance, &m.FrozenBalance, &m.TotalConsumed,
			&m.JoinedAt, &m.LeavingAt, &m.LeftAt, &m.CreatedAt, &m.UpdatedAt,
		); err != nil {
			return nil, err
		}
		m.TotalAllocatedBalance = service.QuantizeUsageBillingAmount(m.AvailableBalance + m.FrozenBalance)
		members = append(members, m)
	}
	return members, rows.Err()
}

// AllocateQuota 主账号增加成员额度：严格遵循 teams -> users(owner) -> team_members 锁序。
func (r *teamRepository) AllocateQuota(ctx context.Context, ownerUserID, teamMemberID int64, amount float64, idempotencyKey, note string) (*service.TeamQuotaAdjustResult, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	amount = service.QuantizeUsageBillingAmount(amount)
	if amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil, service.ErrTeamInvalidAmount
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 锁序 1: teams
	var teamID int64
	var teamStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status
		FROM teams
		WHERE owner_user_id = $1 AND status <> 'dissolved'
		FOR UPDATE
	`, ownerUserID).Scan(&teamID, &teamStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamPermissionDenied
	}
	if err != nil {
		return nil, err
	}
	if teamStatus != service.TeamStatusActive {
		return nil, service.ErrTeamNotActive
	}

	// 幂等重放检测
	trimmedKey := strings.TrimSpace(idempotencyKey)
	var idemPtr *string
	if trimmedKey != "" {
		idemPtr = &trimmedKey
		if replay, found, rErr := findQuotaLedgerReplayTx(ctx, tx, teamID, trimmedKey); rErr != nil {
			return nil, rErr
		} else if found {
			return replay, nil
		}
	}

	// 锁序 2: users(owner)
	var ownerBefore float64
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, ownerUserID).Scan(&ownerBefore); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrUserNotFound
		}
		return nil, err
	}
	if ownerBefore < amount {
		return nil, service.ErrOwnerInsufficientBalance
	}

	// 锁序 3: team_members
	var memberUserID int64
	var memberBefore, memberFrozen float64
	err = tx.QueryRowContext(ctx, `
		SELECT user_id, allocated_balance, frozen_balance
		FROM team_members
		WHERE id = $1 AND team_id = $2 AND role = 'member' AND status = 'active'
		FOR UPDATE
	`, teamMemberID, teamID).Scan(&memberUserID, &memberBefore, &memberFrozen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamMemberNotFound
	}
	if err != nil {
		return nil, err
	}

	var ownerAfter, memberAfter float64
	if err := tx.QueryRowContext(ctx, `
		UPDATE users
		SET balance = balance - $1, updated_at = NOW()
		WHERE id = $2 AND balance >= $1
		RETURNING balance
	`, amount, ownerUserID).Scan(&ownerAfter); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrOwnerInsufficientBalance
		}
		return nil, err
	}
	if err := tx.QueryRowContext(ctx, `
		UPDATE team_members
		SET allocated_balance = allocated_balance + $1, updated_at = NOW()
		WHERE id = $2
		RETURNING allocated_balance
	`, amount, teamMemberID).Scan(&memberAfter); err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO team_quota_ledger (
			team_id, team_member_id, owner_user_id, member_user_id, operator_user_id,
			action, amount, owner_balance_before, owner_balance_after,
			member_allocated_before, member_allocated_after, idempotency_key, note, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, NOW())
	`, teamID, teamMemberID, ownerUserID, memberUserID, ownerUserID,
		service.TeamQuotaActionAllocate, amount, ownerBefore, ownerAfter, memberBefore, memberAfter,
		idemPtr, strings.TrimSpace(note),
	); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &service.TeamQuotaAdjustResult{
		TeamID:                teamID,
		TeamMemberID:          teamMemberID,
		MemberUserID:          memberUserID,
		Action:                service.TeamQuotaActionAllocate,
		Amount:                amount,
		OwnerAvailableBalance: ownerAfter,
		AvailableBalance:      memberAfter,
		FrozenBalance:         memberFrozen,
		TotalAllocatedBalance: service.QuantizeUsageBillingAmount(memberAfter + memberFrozen),
	}, nil
}

// ReclaimQuota 主账号调减成员未冻结可用额度：严格遵循 teams -> users(owner) -> team_members 锁序，绝不触碰 frozen_balance。
func (r *teamRepository) ReclaimQuota(ctx context.Context, ownerUserID, teamMemberID int64, amount float64, idempotencyKey, note string) (*service.TeamQuotaAdjustResult, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	amount = service.QuantizeUsageBillingAmount(amount)
	if amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil, service.ErrTeamInvalidAmount
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 锁序 1: teams
	var teamID int64
	var teamStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status
		FROM teams
		WHERE owner_user_id = $1 AND status <> 'dissolved'
		FOR UPDATE
	`, ownerUserID).Scan(&teamID, &teamStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamPermissionDenied
	}
	if err != nil {
		return nil, err
	}
	if teamStatus != service.TeamStatusActive {
		return nil, service.ErrTeamNotActive
	}

	trimmedKey := strings.TrimSpace(idempotencyKey)
	var idemPtr *string
	if trimmedKey != "" {
		idemPtr = &trimmedKey
		if replay, found, rErr := findQuotaLedgerReplayTx(ctx, tx, teamID, trimmedKey); rErr != nil {
			return nil, rErr
		} else if found {
			return replay, nil
		}
	}

	// 锁序 2: users(owner)
	var ownerBefore float64
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, ownerUserID).Scan(&ownerBefore); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrUserNotFound
		}
		return nil, err
	}

	// 锁序 3: team_members
	var memberUserID int64
	var memberBefore, memberFrozen float64
	err = tx.QueryRowContext(ctx, `
		SELECT user_id, allocated_balance, frozen_balance
		FROM team_members
		WHERE id = $1 AND team_id = $2 AND role = 'member' AND status = 'active'
		FOR UPDATE
	`, teamMemberID, teamID).Scan(&memberUserID, &memberBefore, &memberFrozen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamMemberNotFound
	}
	if err != nil {
		return nil, err
	}
	if memberBefore < amount {
		return nil, service.ErrReclaimExceedsAvailable.WithMetadata(map[string]string{
			"available_balance": fmt.Sprintf("%.8f", math.Max(0, memberBefore)),
			"frozen_balance":    fmt.Sprintf("%.8f", memberFrozen),
		})
	}

	var memberAfter, ownerAfter float64
	if err := tx.QueryRowContext(ctx, `
		UPDATE team_members
		SET allocated_balance = allocated_balance - $1, updated_at = NOW()
		WHERE id = $2 AND allocated_balance >= $1
		RETURNING allocated_balance
	`, amount, teamMemberID).Scan(&memberAfter); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrReclaimExceedsAvailable
		}
		return nil, err
	}
	if err := tx.QueryRowContext(ctx, `
		UPDATE users
		SET balance = balance + $1, updated_at = NOW()
		WHERE id = $2
		RETURNING balance
	`, amount, ownerUserID).Scan(&ownerAfter); err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO team_quota_ledger (
			team_id, team_member_id, owner_user_id, member_user_id, operator_user_id,
			action, amount, owner_balance_before, owner_balance_after,
			member_allocated_before, member_allocated_after, idempotency_key, note, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, NOW())
	`, teamID, teamMemberID, ownerUserID, memberUserID, ownerUserID,
		service.TeamQuotaActionReclaim, amount, ownerBefore, ownerAfter, memberBefore, memberAfter,
		idemPtr, strings.TrimSpace(note),
	); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &service.TeamQuotaAdjustResult{
		TeamID:                teamID,
		TeamMemberID:          teamMemberID,
		MemberUserID:          memberUserID,
		Action:                service.TeamQuotaActionReclaim,
		Amount:                amount,
		OwnerAvailableBalance: ownerAfter,
		AvailableBalance:      memberAfter,
		FrozenBalance:         memberFrozen,
		TotalAllocatedBalance: service.QuantizeUsageBillingAmount(memberAfter + memberFrozen),
	}, nil
}

func findQuotaLedgerReplayTx(ctx context.Context, tx *sql.Tx, teamID int64, idempotencyKey string) (*service.TeamQuotaAdjustResult, bool, error) {
	var res service.TeamQuotaAdjustResult
	var frozen float64
	err := tx.QueryRowContext(ctx, `
		SELECT l.team_id, l.team_member_id, l.member_user_id, l.action, l.amount,
		       l.owner_balance_after, l.member_allocated_after, COALESCE(tm.frozen_balance, 0)
		FROM team_quota_ledger l
		LEFT JOIN team_members tm ON tm.id = l.team_member_id
		WHERE l.team_id = $1 AND l.idempotency_key = $2
		LIMIT 1
	`, teamID, idempotencyKey).Scan(
		&res.TeamID, &res.TeamMemberID, &res.MemberUserID, &res.Action, &res.Amount,
		&res.OwnerAvailableBalance, &res.AvailableBalance, &frozen,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	res.FrozenBalance = frozen
	res.TotalAllocatedBalance = service.QuantizeUsageBillingAmount(res.AvailableBalance + frozen)
	res.IdempotentReplay = true
	return &res, true, nil
}

// LeaveTeam 团队成员主动退出团队。
func (r *teamRepository) LeaveTeam(ctx context.Context, memberUserID int64) (*service.TeamLeaveResult, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	var teamID, teamMemberID, ownerUserID int64
	var role string
	err := r.db.QueryRowContext(ctx, `
		SELECT tm.team_id, tm.id, t.owner_user_id, tm.role
		FROM team_members tm
		JOIN teams t ON t.id = tm.team_id
		WHERE tm.user_id = $1 AND tm.status = 'active'
		LIMIT 1
	`, memberUserID).Scan(&teamID, &teamMemberID, &ownerUserID, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamMemberNotFound
	}
	if err != nil {
		return nil, err
	}
	if role == service.TeamRoleOwner {
		return nil, service.ErrTeamOwnerCannotLeave
	}
	return r.exitMemberTx(ctx, teamID, ownerUserID, teamMemberID, memberUserID, service.TeamMemberStatusLeft, service.TeamQuotaActionLeaveRefund)
}

// RemoveMember 团队主账号移除成员。
func (r *teamRepository) RemoveMember(ctx context.Context, ownerUserID, teamMemberID int64) (*service.TeamLeaveResult, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	var teamID int64
	err := r.db.QueryRowContext(ctx, `
		SELECT id FROM teams WHERE owner_user_id = $1 AND status <> 'dissolved' LIMIT 1
	`, ownerUserID).Scan(&teamID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamPermissionDenied
	}
	if err != nil {
		return nil, err
	}
	return r.exitMemberTx(ctx, teamID, ownerUserID, teamMemberID, ownerUserID, service.TeamMemberStatusRemoved, service.TeamQuotaActionRemoveRefund)
}

// exitMemberTx 执行退团/移除零资损状态机（锁序：teams -> users(owner) -> team_members）。
func (r *teamRepository) exitMemberTx(ctx context.Context, teamID, ownerUserID, teamMemberID, operatorUserID int64, terminalStatus, refundAction string) (*service.TeamLeaveResult, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 锁序 1: teams
	var lockedOwnerID int64
	if err := tx.QueryRowContext(ctx, `SELECT owner_user_id FROM teams WHERE id = $1 FOR UPDATE`, teamID).Scan(&lockedOwnerID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrTeamNotFound
		}
		return nil, err
	}
	if lockedOwnerID != ownerUserID {
		return nil, service.ErrTeamPermissionDenied
	}

	// 锁序 2: users(owner)
	var ownerBefore float64
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, ownerUserID).Scan(&ownerBefore); err != nil {
		return nil, err
	}

	// 锁序 3: team_members
	var memberUserID int64
	var allocatedBefore, frozenBefore float64
	err = tx.QueryRowContext(ctx, `
		SELECT user_id, allocated_balance, frozen_balance
		FROM team_members
		WHERE id = $1 AND team_id = $2 AND role = 'member' AND status = 'active'
		FOR UPDATE
	`, teamMemberID, teamID).Scan(&memberUserID, &allocatedBefore, &frozenBefore)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTeamMemberNotFound
	}
	if err != nil {
		return nil, err
	}

	ownerAfter := ownerBefore
	refunded := 0.0
	if allocatedBefore > 0 {
		refunded = service.QuantizeUsageBillingAmount(allocatedBefore)
		if err := tx.QueryRowContext(ctx, `
			UPDATE users SET balance = balance + $1, updated_at = NOW() WHERE id = $2 RETURNING balance
		`, refunded, ownerUserID).Scan(&ownerAfter); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO team_quota_ledger (
				team_id, team_member_id, owner_user_id, member_user_id, operator_user_id,
				action, amount, owner_balance_before, owner_balance_after,
				member_allocated_before, member_allocated_after, note, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 0, 'refund unused quota on member exit', NOW())
		`, teamID, teamMemberID, ownerUserID, memberUserID, operatorUserID,
			refundAction, refunded, ownerBefore, ownerAfter, allocatedBefore,
		); err != nil {
			return nil, err
		}
	} else if allocatedBefore < 0 {
		// 成员在途流式扣费产生极小负透支：由主账号兜底吸收并清零，绝不转嫁成员个人钱包
		absorb := service.QuantizeUsageBillingAmount(-allocatedBefore)
		if err := tx.QueryRowContext(ctx, `
			UPDATE users SET balance = balance - $1, updated_at = NOW() WHERE id = $2 RETURNING balance
		`, absorb, ownerUserID).Scan(&ownerAfter); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO team_quota_ledger (
				team_id, team_member_id, owner_user_id, member_user_id, operator_user_id,
				action, amount, owner_balance_before, owner_balance_after,
				member_allocated_before, member_allocated_after, note, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 0, 'absorb negative overdraft on member exit', NOW())
		`, teamID, teamMemberID, ownerUserID, memberUserID, operatorUserID,
			service.TeamQuotaActionLeavingOverdraftAbsorb, absorb, ownerBefore, ownerAfter, allocatedBefore,
		); err != nil {
			return nil, err
		}
	}

	newStatus := terminalStatus
	if frozenBefore > 0 {
		// 存在在途冻结任务：进入 leaving 过渡态，立即释放 active 唯一索引让成员回归个人模式，
		// 后续在途任务结算完毕后由 SettleTeamMemberHoldTx / ReleaseTeamMemberHoldTx 原子收口。
		newStatus = service.TeamMemberStatusLeaving
		if _, err := tx.ExecContext(ctx, `
			UPDATE team_members
			SET allocated_balance = 0,
			    status = 'leaving',
			    leave_reason = $1,
			    leaving_at = NOW(),
			    updated_at = NOW()
			WHERE id = $2
		`, terminalStatus, teamMemberID); err != nil {
			return nil, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			UPDATE team_members
			SET allocated_balance = 0,
			    status = $1,
			    leave_reason = $1,
			    left_at = NOW(),
			    updated_at = NOW()
			WHERE id = $2
		`, terminalStatus, teamMemberID); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &service.TeamLeaveResult{
		TeamID:          teamID,
		TeamMemberID:    teamMemberID,
		MemberUserID:    memberUserID,
		OwnerUserID:     ownerUserID,
		NewStatus:       newStatus,
		RefundedAmount:  refunded,
		RemainingFrozen: frozenBefore,
	}, nil
}

// ReserveTeamMemberBalanceTx 供 Wave 2 多模态 balance_holds 在同一事务中预冻结成员团队额度。
func (r *teamRepository) ReserveTeamMemberBalanceTx(ctx context.Context, tx *sql.Tx, teamMemberID int64, holdAmount float64) (float64, float64, error) {
	holdAmount = service.QuantizeUsageBillingAmount(holdAmount)
	if holdAmount <= 0 {
		return 0, 0, nil
	}
	var availableAfter, frozenAfter float64
	err := tx.QueryRowContext(ctx, `
		UPDATE team_members
		SET allocated_balance = allocated_balance - $1,
		    frozen_balance = frozen_balance + $1,
		    updated_at = NOW()
		WHERE id = $2 AND role = 'member' AND status = 'active' AND allocated_balance >= $1
		RETURNING allocated_balance, frozen_balance
	`, holdAmount, teamMemberID).Scan(&availableAfter, &frozenAfter)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, service.ErrInsufficientBalance
	}
	if err != nil {
		return 0, 0, err
	}
	return availableAfter, frozenAfter, nil
}

// SettleTeamMemberHoldTx 供 Wave 2 多模态 balance_holds 结算（含 leaving 态零资损自动退回主账号与终态收口）。
// 严格遵循全局唯一锁序：teams -> users(owner) -> team_members（调用方应在随后更新 balance_holds）。
func (r *teamRepository) SettleTeamMemberHoldTx(
	ctx context.Context,
	tx *sql.Tx,
	teamID, ownerUserID, teamMemberID int64,
	holdID string,
	holdAmount, actualCost float64,
	hasRemainingActiveHolds bool,
) (*service.TeamBalanceHoldSettlement, error) {
	holdAmount = service.QuantizeUsageBillingAmount(holdAmount)
	actualCost = service.QuantizeUsageBillingAmount(actualCost)
	if holdAmount < 0 || actualCost < 0 {
		return nil, service.ErrTeamInvalidAmount
	}

	// 锁序 1: teams
	var lockedOwnerID int64
	if err := tx.QueryRowContext(ctx, `SELECT owner_user_id FROM teams WHERE id = $1 FOR UPDATE`, teamID).Scan(&lockedOwnerID); err != nil {
		return nil, err
	}
	if ownerUserID <= 0 {
		ownerUserID = lockedOwnerID
	}

	// 锁序 2: users(owner)
	var ownerBefore float64
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, ownerUserID).Scan(&ownerBefore); err != nil {
		return nil, err
	}

	// 锁序 3: team_members
	var memberUserID int64
	var status string
	var leaveReason sql.NullString
	var allocatedBefore, frozenBefore float64
	err := tx.QueryRowContext(ctx, `
		SELECT user_id, status, leave_reason, allocated_balance, frozen_balance
		FROM team_members
		WHERE id = $1 AND team_id = $2
		FOR UPDATE
	`, teamMemberID, teamID).Scan(&memberUserID, &status, &leaveReason, &allocatedBefore, &frozenBefore)
	if err != nil {
		return nil, err
	}

	diff := service.QuantizeUsageBillingAmount(holdAmount - actualCost)
	newFrozen := service.QuantizeUsageBillingAmount(frozenBefore - holdAmount)
	if newFrozen < 0 {
		newFrozen = 0
	}

	out := &service.TeamBalanceHoldSettlement{
		TeamMemberStatus:    status,
		NewAvailableBalance: allocatedBefore,
		NewFrozenBalance:    newFrozen,
	}

	var holdIDPtr *string
	if trimmed := strings.TrimSpace(holdID); trimmed != "" {
		holdIDPtr = &trimmed
	}

	if status == service.TeamMemberStatusActive {
		newAvail := service.QuantizeUsageBillingAmount(allocatedBefore + diff)
		if _, err := tx.ExecContext(ctx, `
			UPDATE team_members
			SET allocated_balance = $1, frozen_balance = $2, updated_at = NOW()
			WHERE id = $3
		`, newAvail, newFrozen, teamMemberID); err != nil {
			return nil, err
		}
		out.NewAvailableBalance = newAvail
		return out, nil
	}

	// leaving 或已退团态：多退余款直接退回主账号，少补直接从主账号吸收，绝不触碰成员个人钱包
	ownerAfter := ownerBefore
	if diff > 0 {
		if err := tx.QueryRowContext(ctx, `
			UPDATE users SET balance = balance + $1, updated_at = NOW() WHERE id = $2 RETURNING balance
		`, diff, ownerUserID).Scan(&ownerAfter); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO team_quota_ledger (
				team_id, team_member_id, owner_user_id, member_user_id,
				action, amount, owner_balance_before, owner_balance_after,
				member_allocated_before, member_allocated_after, ref_hold_id, note, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9, $10, 'refund leaving member hold remainder to owner', NOW())
		`, teamID, teamMemberID, ownerUserID, memberUserID,
			service.TeamQuotaActionLeavingHoldRefund, diff, ownerBefore, ownerAfter, allocatedBefore, holdIDPtr,
		); err != nil {
			return nil, err
		}
		out.OwnerRefundAmount = diff
	} else if diff < 0 {
		absorb := service.QuantizeUsageBillingAmount(-diff)
		if err := tx.QueryRowContext(ctx, `
			UPDATE users SET balance = balance - $1, updated_at = NOW() WHERE id = $2 RETURNING balance
		`, absorb, ownerUserID).Scan(&ownerAfter); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO team_quota_ledger (
				team_id, team_member_id, owner_user_id, member_user_id,
				action, amount, owner_balance_before, owner_balance_after,
				member_allocated_before, member_allocated_after, ref_hold_id, note, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9, $10, 'absorb leaving member hold overage by owner', NOW())
		`, teamID, teamMemberID, ownerUserID, memberUserID,
			service.TeamQuotaActionLeavingOverdraftAbsorb, absorb, ownerBefore, ownerAfter, allocatedBefore, holdIDPtr,
		); err != nil {
			return nil, err
		}
		out.OwnerAbsorbedOverdraft = absorb
	}

	if status == service.TeamMemberStatusLeaving && newFrozen == 0 && !hasRemainingActiveHolds {
		finalStatus := service.TeamMemberStatusLeft
		if leaveReason.Valid && (leaveReason.String == service.TeamMemberStatusLeft || leaveReason.String == service.TeamMemberStatusRemoved) {
			finalStatus = leaveReason.String
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE team_members
			SET frozen_balance = 0, status = $1, left_at = NOW(), updated_at = NOW()
			WHERE id = $2
		`, finalStatus, teamMemberID); err != nil {
			return nil, err
		}
		out.TeamMemberStatus = finalStatus
		out.FinalizedLeave = true
	} else {
		if _, err := tx.ExecContext(ctx, `
			UPDATE team_members
			SET frozen_balance = $1, updated_at = NOW()
			WHERE id = $2
		`, newFrozen, teamMemberID); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// ReleaseTeamMemberHoldTx 释放团队成员冻结额（任务取消/失败/超时兜底，actualCost = 0）。
func (r *teamRepository) ReleaseTeamMemberHoldTx(
	ctx context.Context,
	tx *sql.Tx,
	teamID, ownerUserID, teamMemberID int64,
	holdID string,
	holdAmount float64,
	hasRemainingActiveHolds bool,
) (*service.TeamBalanceHoldSettlement, error) {
	return r.SettleTeamMemberHoldTx(ctx, tx, teamID, ownerUserID, teamMemberID, holdID, holdAmount, 0, hasRemainingActiveHolds)
}

func (r *teamRepository) ListQuotaLedger(ctx context.Context, ownerUserID int64, memberUserID *int64, params pagination.PaginationParams) ([]service.TeamQuotaLedger, *pagination.PaginationResult, error) {
	if err := r.requireDB(); err != nil {
		return nil, nil, err
	}
	team, err := r.GetTeamByOwner(ctx, ownerUserID)
	if err != nil {
		return nil, nil, err
	}

	where := "WHERE l.team_id = $1"
	args := []any{team.ID}
	if memberUserID != nil && *memberUserID > 0 {
		args = append(args, *memberUserID)
		where += fmt.Sprintf(" AND l.member_user_id = $%d", len(args))
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM team_quota_ledger l "+where, args...).Scan(&total); err != nil {
		return nil, nil, err
	}

	args = append(args, params.Limit(), params.Offset())
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT l.id, l.team_id, l.team_member_id, l.owner_user_id, l.member_user_id, COALESCE(mu.email, ''), COALESCE(mu.username, ''),
		       l.operator_user_id, l.action, l.amount, l.owner_balance_before, l.owner_balance_after,
		       l.member_allocated_before, l.member_allocated_after, l.ref_hold_id, l.idempotency_key, l.note, l.created_at
		FROM team_quota_ledger l
		LEFT JOIN users mu ON mu.id = l.member_user_id
		%s
		ORDER BY l.created_at DESC, l.id DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.TeamQuotaLedger, 0)
	for rows.Next() {
		var item service.TeamQuotaLedger
		if err := rows.Scan(
			&item.ID, &item.TeamID, &item.TeamMemberID, &item.OwnerUserID, &item.MemberUserID, &item.MemberEmail, &item.MemberUsername,
			&item.OperatorUserID, &item.Action, &item.Amount, &item.OwnerBalanceBefore, &item.OwnerBalanceAfter,
			&item.MemberAllocatedBefore, &item.MemberAllocatedAfter, &item.RefHoldID, &item.IdempotencyKey, &item.Note, &item.CreatedAt,
		); err != nil {
			return nil, nil, err
		}
		items = append(items, item)
	}
	return items, paginationResultFromTotal(total, params), rows.Err()
}

func (r *teamRepository) ListTeamsAdmin(ctx context.Context, status, search string, params pagination.PaginationParams) ([]service.Team, *pagination.PaginationResult, error) {
	if err := r.requireDB(); err != nil {
		return nil, nil, err
	}
	where := "WHERE 1=1"
	args := []any{}
	if s := strings.TrimSpace(status); s != "" {
		args = append(args, s)
		where += fmt.Sprintf(" AND t.status = $%d", len(args))
	}
	if kw := strings.TrimSpace(search); kw != "" {
		args = append(args, "%"+strings.ToLower(kw)+"%")
		where += fmt.Sprintf(" AND (LOWER(t.name) LIKE $%d OR LOWER(COALESCE(u.email, '')) LIKE $%d)", len(args), len(args))
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM teams t LEFT JOIN users u ON u.id = t.owner_user_id "+where, args...).Scan(&total); err != nil {
		return nil, nil, err
	}

	args = append(args, params.Limit(), params.Offset())
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT t.id, t.name, t.owner_user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
		       t.status, t.max_members,
		       COALESCE((SELECT COUNT(*) FROM team_members tm WHERE tm.team_id = t.id AND tm.status = 'active'), 0),
		       t.created_at, t.updated_at
		FROM teams t
		LEFT JOIN users u ON u.id = t.owner_user_id
		%s
		ORDER BY t.created_at DESC, t.id DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.Team, 0)
	for rows.Next() {
		var t service.Team
		if err := rows.Scan(
			&t.ID, &t.Name, &t.OwnerUserID, &t.OwnerEmail, &t.OwnerUsername,
			&t.Status, &t.MaxMembers, &t.ActiveMembersCount, &t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, nil, err
		}
		t.FillCompatFields()
		items = append(items, t)
	}
	return items, paginationResultFromTotal(total, params), rows.Err()
}

func (r *teamRepository) UpdateTeamAdmin(ctx context.Context, teamID int64, name *string, maxMembers *int, status *string) (*service.Team, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	sets := []string{"updated_at = NOW()"}
	args := []any{}
	if name != nil {
		args = append(args, strings.TrimSpace(*name))
		sets = append(sets, fmt.Sprintf("name = $%d", len(args)))
	}
	if maxMembers != nil {
		args = append(args, *maxMembers)
		sets = append(sets, fmt.Sprintf("max_members = $%d", len(args)))
	}
	if status != nil {
		args = append(args, strings.TrimSpace(*status))
		sets = append(sets, fmt.Sprintf("status = $%d", len(args)))
	}
	args = append(args, teamID)
	res, err := r.db.ExecContext(ctx, fmt.Sprintf("UPDATE teams SET %s WHERE id = $%d", strings.Join(sets, ", "), len(args)), args...)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, service.ErrTeamNotFound
	}
	return r.GetTeamByID(ctx, teamID)
}

func buildTeamUsageWhere(filter service.TeamUsageFilter) (string, []any) {
	where := "WHERE ul.team_id = $1"
	args := []any{filter.TeamID}
	if filter.MemberUserID != nil && *filter.MemberUserID > 0 {
		args = append(args, *filter.MemberUserID)
		where += fmt.Sprintf(" AND ul.user_id = $%d", len(args))
	}
	if m := strings.TrimSpace(filter.Model); m != "" {
		args = append(args, m)
		where += fmt.Sprintf(" AND COALESCE(NULLIF(ul.requested_model, ''), ul.model) = $%d", len(args))
	}
	if bm := strings.TrimSpace(filter.BillingMode); bm != "" {
		args = append(args, bm)
		where += fmt.Sprintf(" AND ul.billing_mode = $%d", len(args))
	}
	if filter.StartTime != nil {
		args = append(args, *filter.StartTime)
		where += fmt.Sprintf(" AND ul.created_at >= $%d", len(args))
	}
	if filter.EndTime != nil {
		args = append(args, *filter.EndTime)
		where += fmt.Sprintf(" AND ul.created_at < $%d", len(args))
	}
	return where, args
}

func (r *teamRepository) ListTeamUsage(ctx context.Context, filter service.TeamUsageFilter, params pagination.PaginationParams) ([]service.TeamUsageRecord, *pagination.PaginationResult, error) {
	if err := r.requireDB(); err != nil {
		return nil, nil, err
	}
	where, args := buildTeamUsageWhere(filter)

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM usage_logs ul "+where, args...).Scan(&total); err != nil {
		return nil, nil, err
	}

	args = append(args, params.Limit(), params.Offset())
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT ul.id, ul.team_id, ul.team_member_id, ul.user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
		       ul.request_id, COALESCE(NULLIF(ul.requested_model, ''), ul.model), COALESCE(ul.billing_mode, 'token'),
		       ul.media_task_id, ul.media_modality, ul.duration_ms, ul.billing_metadata,
		       ul.input_tokens, ul.output_tokens, ul.total_cost, ul.actual_cost, ul.created_at
		FROM usage_logs ul
		LEFT JOIN users u ON u.id = ul.user_id
		%s
		ORDER BY ul.created_at DESC, ul.id DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.TeamUsageRecord, 0)
	for rows.Next() {
		var rec service.TeamUsageRecord
		var mediaTaskID, mediaModality sql.NullString
		var durationMs sql.NullInt64
		var billingMetaRaw []byte
		if err := rows.Scan(
			&rec.ID, &rec.TeamID, &rec.TeamMemberID, &rec.UserID, &rec.UserEmail, &rec.Username,
			&rec.RequestID, &rec.Model, &rec.BillingMode,
			&mediaTaskID, &mediaModality, &durationMs, &billingMetaRaw,
			&rec.InputTokens, &rec.OutputTokens, &rec.TotalCost, &rec.ActualCost, &rec.CreatedAt,
		); err != nil {
			return nil, nil, err
		}
		if mediaTaskID.Valid && strings.TrimSpace(mediaTaskID.String) != "" {
			v := mediaTaskID.String
			rec.MediaTaskID = &v
		}
		if mediaModality.Valid && strings.TrimSpace(mediaModality.String) != "" {
			v := mediaModality.String
			rec.MediaModality = &v
		}
		if durationMs.Valid {
			v := int(durationMs.Int64)
			rec.DurationMs = &v
		}
		if len(billingMetaRaw) > 0 {
			var parsed map[string]any
			if unmarshalErr := json.Unmarshal(billingMetaRaw, &parsed); unmarshalErr == nil && len(parsed) > 0 {
				rec.BillingMetadata = sanitizePublicTeamBillingMeta(parsed)
			}
		}
		items = append(items, rec)
	}
	return items, paginationResultFromTotal(total, params), rows.Err()
}

func sanitizePublicTeamBillingMeta(src map[string]any) map[string]any {
	if len(src) == 0 {
		return nil
	}
	allowed := map[string]struct{}{
		"billing_stage":   {},
		"task_status":     {},
		"modality":        {},
		"action":          {},
		"currency":        {},
		"effective_tier":  {},
		"pricing_rule":    {},
		"estimated_cost":  {},
		"precharged_cost": {},
		"settled_cost":    {},
		"refunded_cost":   {},
		"supplement_cost": {},
		"output_count":    {},
		"client_task_id":  {},
		"usage":           {},
		"error_code":      {},
		"error_message":   {},
		"completed_at":    {},
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		if _, ok := allowed[k]; ok {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (r *teamRepository) GetTeamUsageStats(ctx context.Context, filter service.TeamUsageFilter) (*service.TeamUsageStats, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	where, args := buildTeamUsageWhere(filter)
	stats := &service.TeamUsageStats{
		ByModel:    make([]service.TeamUsageModelStat, 0),
		DailyTrend: make([]service.TeamUsageDailyPoint, 0),
	}

	if err := r.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT COUNT(*), COALESCE(SUM(ul.total_cost), 0), COALESCE(SUM(ul.actual_cost), 0),
		       COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens), 0)
		FROM usage_logs ul
		%s
	`, where), args...).Scan(&stats.TotalRequests, &stats.TotalCost, &stats.ActualCost, &stats.TotalTokens); err != nil {
		return nil, err
	}

	modelRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT COALESCE(NULLIF(ul.requested_model, ''), ul.model) AS m, COUNT(*), COALESCE(SUM(ul.actual_cost), 0)
		FROM usage_logs ul
		%s
		GROUP BY m
		ORDER BY SUM(ul.actual_cost) DESC
		LIMIT 50
	`, where), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = modelRows.Close() }()
	for modelRows.Next() {
		var item service.TeamUsageModelStat
		if err := modelRows.Scan(&item.Model, &item.Requests, &item.ActualCost); err != nil {
			return nil, err
		}
		stats.ByModel = append(stats.ByModel, item)
	}
	if err := modelRows.Err(); err != nil {
		return nil, err
	}

	trendRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT TO_CHAR(ul.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS d, COUNT(*), COALESCE(SUM(ul.actual_cost), 0)
		FROM usage_logs ul
		%s
		GROUP BY d
		ORDER BY d ASC
	`, where), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = trendRows.Close() }()
	for trendRows.Next() {
		var pt service.TeamUsageDailyPoint
		if err := trendRows.Scan(&pt.Date, &pt.Requests, &pt.ActualCost); err != nil {
			return nil, err
		}
		stats.DailyTrend = append(stats.DailyTrend, pt)
	}
	return stats, trendRows.Err()
}

func (r *teamRepository) GetTeamUsageByMember(ctx context.Context, filter service.TeamUsageFilter) ([]service.TeamMemberUsageSummary, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	// 时间过滤仅作用于 usage_logs 聚合，保证零消耗的活跃成员也能完整展示
	logConds := []string{"ul.team_id = $1"}
	args := []any{filter.TeamID}
	if filter.StartTime != nil {
		args = append(args, *filter.StartTime)
		logConds = append(logConds, fmt.Sprintf("ul.created_at >= $%d", len(args)))
	}
	if filter.EndTime != nil {
		args = append(args, *filter.EndTime)
		logConds = append(logConds, fmt.Sprintf("ul.created_at < $%d", len(args)))
	}

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		WITH latest_tm AS (
			SELECT DISTINCT ON (user_id)
				id, user_id, role, status, allocated_balance, frozen_balance
			FROM team_members
			WHERE team_id = $1
			ORDER BY user_id, CASE WHEN status = 'active' THEN 0 WHEN status = 'leaving' THEN 1 ELSE 2 END, id DESC
		),
		usage_agg AS (
			SELECT ul.user_id, COUNT(*) AS requests,
			       COALESCE(SUM(ul.total_cost), 0) AS total_cost,
			       COALESCE(SUM(ul.actual_cost), 0) AS actual_cost
			FROM usage_logs ul
			WHERE %s
			GROUP BY ul.user_id
		)
		SELECT tm.id, tm.user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
		       tm.role, tm.status, tm.allocated_balance, tm.frozen_balance,
		       COALESCE(ua.requests, 0), COALESCE(ua.total_cost, 0), COALESCE(ua.actual_cost, 0)
		FROM latest_tm tm
		LEFT JOIN users u ON u.id = tm.user_id
		LEFT JOIN usage_agg ua ON ua.user_id = tm.user_id
		ORDER BY COALESCE(ua.actual_cost, 0) DESC, CASE WHEN tm.role = 'owner' THEN 0 ELSE 1 END, tm.id ASC
	`, strings.Join(logConds, " AND ")), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.TeamMemberUsageSummary, 0)
	for rows.Next() {
		var item service.TeamMemberUsageSummary
		if err := rows.Scan(
			&item.TeamMemberID, &item.UserID, &item.Email, &item.Username,
			&item.Role, &item.Status, &item.AvailableBalance, &item.FrozenBalance,
			&item.Requests, &item.TotalCost, &item.ActualCost,
		); err != nil {
			return nil, err
		}
		item.TotalAllocatedBalance = service.QuantizeUsageBillingAmount(item.AvailableBalance + item.FrozenBalance)
		items = append(items, item)
	}
	return items, rows.Err()
}
