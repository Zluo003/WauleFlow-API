package handler

import (
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// TeamHandler 处理用户侧个人/团队账号生命周期、成员额度管理与团队账单请求。
type TeamHandler struct {
	teamService *service.TeamService
}

func NewTeamHandler(teamService *service.TeamService) *TeamHandler {
	return &TeamHandler{teamService: teamService}
}

type submitTeamApplicationRequest struct {
	TeamName string `json:"team_name" binding:"required"`
	Reason   string `json:"reason"`
}

// SubmitApplication POST /api/v1/team/applications
func (h *TeamHandler) SubmitApplication(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req submitTeamApplicationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	app, team, err := h.teamService.SubmitApplication(c.Request.Context(), subject.UserID, req.TeamName, req.Reason)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"application": app,
		"team":        team,
	})
}

// GetMyApplication GET /api/v1/team/applications/me
func (h *TeamHandler) GetMyApplication(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	app, err := h.teamService.GetMyLatestApplication(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, app)
}

// CancelApplication POST /api/v1/team/applications/:id/cancel
func (h *TeamHandler) CancelApplication(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid application ID")
		return
	}
	app, err := h.teamService.CancelApplication(c.Request.Context(), id, subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, app)
}

type createTeamInvitationRequest struct {
	Email        string  `json:"email" binding:"required,email"`
	InitialQuota float64 `json:"initial_quota"`
}

// CreateInvitation POST /api/v1/team/invitations
func (h *TeamHandler) CreateInvitation(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req createTeamInvitationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	inv, err := h.teamService.CreateInvitation(c.Request.Context(), subject.UserID, req.Email, req.InitialQuota)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, inv)
}

// ListTeamInvitations GET /api/v1/team/invitations
func (h *TeamHandler) ListTeamInvitations(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, res, err := h.teamService.ListTeamInvitations(c.Request.Context(), subject.UserID, c.Query("status"), pagination.PaginationParams{
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, res.Total, page, pageSize)
}

// RevokeInvitation DELETE /api/v1/team/invitations/:id
func (h *TeamHandler) RevokeInvitation(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid invitation ID")
		return
	}
	if err := h.teamService.RevokeInvitation(c.Request.Context(), id, subject.UserID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"message": "Invitation revoked"})
}

// ListReceivedInvitations GET /api/v1/team/invitations/received
func (h *TeamHandler) ListReceivedInvitations(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	items, err := h.teamService.ListReceivedInvitations(c.Request.Context(), subject.UserID, c.Query("status"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

// AcceptInvitation POST /api/v1/team/invitations/:id/accept
func (h *TeamHandler) AcceptInvitation(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid invitation ID")
		return
	}
	member, err := h.teamService.AcceptInvitation(c.Request.Context(), id, subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, member)
}

// RejectInvitation POST /api/v1/team/invitations/:id/reject
func (h *TeamHandler) RejectInvitation(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid invitation ID")
		return
	}
	if err := h.teamService.RejectInvitation(c.Request.Context(), id, subject.UserID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"message": "Invitation rejected"})
}

// GetOverview GET /api/v1/team/overview
func (h *TeamHandler) GetOverview(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	ov, err := h.teamService.GetTeamOverview(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, ov)
}

type updateTeamRequest struct {
	Name string `json:"name" binding:"required"`
}

// UpdateTeam PATCH /api/v1/team
func (h *TeamHandler) UpdateTeam(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req updateTeamRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	team, err := h.teamService.UpdateTeamName(c.Request.Context(), subject.UserID, req.Name)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, team)
}

// ListMembers GET /api/v1/team/members
func (h *TeamHandler) ListMembers(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	includeInactive := strings.EqualFold(strings.TrimSpace(c.Query("include_inactive")), "true")
	members, err := h.teamService.ListTeamMembers(c.Request.Context(), subject.UserID, includeInactive)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": members})
}

type adjustMemberQuotaRequest struct {
	Amount         float64 `json:"amount" binding:"required,gt=0"`
	IdempotencyKey string  `json:"idempotency_key"`
	Note           string  `json:"note"`
}

// AllocateMemberQuota POST /api/v1/team/members/:memberId/allocate
func (h *TeamHandler) AllocateMemberQuota(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	memberID, err := strconv.ParseInt(c.Param("memberId"), 10, 64)
	if err != nil || memberID <= 0 {
		response.BadRequest(c, "Invalid member ID")
		return
	}
	var req adjustMemberQuotaRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	res, err := h.teamService.AllocateQuota(c.Request.Context(), subject.UserID, memberID, req.Amount, req.IdempotencyKey, req.Note)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// ReclaimMemberQuota POST /api/v1/team/members/:memberId/reclaim
func (h *TeamHandler) ReclaimMemberQuota(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	memberID, err := strconv.ParseInt(c.Param("memberId"), 10, 64)
	if err != nil || memberID <= 0 {
		response.BadRequest(c, "Invalid member ID")
		return
	}
	var req adjustMemberQuotaRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	res, err := h.teamService.ReclaimQuota(c.Request.Context(), subject.UserID, memberID, req.Amount, req.IdempotencyKey, req.Note)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// RemoveMember DELETE /api/v1/team/members/:memberId
func (h *TeamHandler) RemoveMember(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	memberID, err := strconv.ParseInt(c.Param("memberId"), 10, 64)
	if err != nil || memberID <= 0 {
		response.BadRequest(c, "Invalid member ID")
		return
	}
	res, err := h.teamService.RemoveMember(c.Request.Context(), subject.UserID, memberID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// LeaveTeam POST /api/v1/team/leave
func (h *TeamHandler) LeaveTeam(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	res, err := h.teamService.LeaveTeam(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// ListQuotaLedger GET /api/v1/team/quota-ledger
func (h *TeamHandler) ListQuotaLedger(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	page, pageSize := response.ParsePagination(c)
	var memberUserID *int64
	if raw := strings.TrimSpace(c.Query("member_user_id")); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			response.BadRequest(c, "Invalid member_user_id")
			return
		}
		memberUserID = &n
	}
	items, res, err := h.teamService.ListQuotaLedger(c.Request.Context(), subject.UserID, memberUserID, pagination.PaginationParams{
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, res.Total, page, pageSize)
}

func parseTeamUsageFilter(c *gin.Context) (service.TeamUsageFilter, bool) {
	filter := service.TeamUsageFilter{
		Model:       strings.TrimSpace(c.Query("model")),
		BillingMode: strings.TrimSpace(c.Query("billing_mode")),
	}
	if raw := strings.TrimSpace(c.Query("member_user_id")); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			response.BadRequest(c, "Invalid member_user_id")
			return filter, false
		}
		filter.MemberUserID = &n
	}
	userTZ := c.Query("timezone")
	if startDateStr := strings.TrimSpace(c.Query("start_date")); startDateStr != "" {
		t, err := timezone.ParseInUserLocation("2006-01-02", startDateStr, userTZ)
		if err != nil {
			response.BadRequest(c, "Invalid start_date format, use YYYY-MM-DD")
			return filter, false
		}
		filter.StartTime = &t
	}
	if endDateStr := strings.TrimSpace(c.Query("end_date")); endDateStr != "" {
		t, err := timezone.ParseInUserLocation("2006-01-02", endDateStr, userTZ)
		if err != nil {
			response.BadRequest(c, "Invalid end_date format, use YYYY-MM-DD")
			return filter, false
		}
		end := t.AddDate(0, 0, 1)
		filter.EndTime = &end
	}
	if filter.StartTime == nil && filter.EndTime == nil {
		if period := strings.TrimSpace(c.Query("period")); period != "" {
			now := timezone.NowInUserLocation(userTZ)
			var start time.Time
			switch period {
			case "today":
				start = timezone.StartOfDayInUserLocation(now, userTZ)
			case "week":
				start = now.AddDate(0, 0, -7)
			case "month":
				start = now.AddDate(0, -1, 0)
			}
			if !start.IsZero() {
				filter.StartTime = &start
				filter.EndTime = &now
			}
		}
	}
	return filter, true
}

// ListTeamUsage GET /api/v1/team/usage
func (h *TeamHandler) ListTeamUsage(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	filter, ok := parseTeamUsageFilter(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, res, err := h.teamService.ListTeamUsage(c.Request.Context(), subject.UserID, filter, pagination.PaginationParams{
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, res.Total, page, pageSize)
}

// GetTeamUsageStats GET /api/v1/team/usage/stats
func (h *TeamHandler) GetTeamUsageStats(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	filter, ok := parseTeamUsageFilter(c)
	if !ok {
		return
	}
	stats, err := h.teamService.GetTeamUsageStats(c.Request.Context(), subject.UserID, filter)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, stats)
}

// GetTeamUsageByMember GET /api/v1/team/usage/by-member
func (h *TeamHandler) GetTeamUsageByMember(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	filter, ok := parseTeamUsageFilter(c)
	if !ok {
		return
	}
	items, err := h.teamService.GetTeamUsageByMember(c.Request.Context(), subject.UserID, filter)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}
