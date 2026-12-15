package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// TeamHandler 管理端团队主账号申请审核与团队管理处理器。
type TeamHandler struct {
	teamService *service.TeamService
}

func NewTeamHandler(teamService *service.TeamService) *TeamHandler {
	return &TeamHandler{teamService: teamService}
}

// ListApplications GET /api/v1/admin/team-applications
func (h *TeamHandler) ListApplications(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	items, res, err := h.teamService.ListApplicationsAdmin(c.Request.Context(), c.Query("status"), c.Query("search"), pagination.PaginationParams{
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, res.Total, page, pageSize)
}

type approveTeamApplicationRequest struct {
	MaxMembers *int `json:"max_members"`
}

// ApproveApplication POST /api/v1/admin/team-applications/:id/approve
func (h *TeamHandler) ApproveApplication(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Admin not authenticated")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid application ID")
		return
	}
	var req approveTeamApplicationRequest
	_ = c.ShouldBindJSON(&req)
	app, team, err := h.teamService.ApproveApplicationAdmin(c.Request.Context(), id, subject.UserID, req.MaxMembers)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"application": app,
		"team":        team,
	})
}

type rejectTeamApplicationRequest struct {
	RejectReason string `json:"reject_reason"`
	Reason       string `json:"reason"`
}

// RejectApplication POST /api/v1/admin/team-applications/:id/reject
func (h *TeamHandler) RejectApplication(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Admin not authenticated")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid application ID")
		return
	}
	var req rejectTeamApplicationRequest
	_ = c.ShouldBindJSON(&req)
	reason := strings.TrimSpace(req.RejectReason)
	if reason == "" {
		reason = strings.TrimSpace(req.Reason)
	}
	app, err := h.teamService.RejectApplicationAdmin(c.Request.Context(), id, subject.UserID, reason)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, app)
}

// ListTeams GET /api/v1/admin/teams
func (h *TeamHandler) ListTeams(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	items, res, err := h.teamService.ListTeamsAdmin(c.Request.Context(), c.Query("status"), c.Query("search"), pagination.PaginationParams{
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, res.Total, page, pageSize)
}

type updateTeamAdminRequest struct {
	Name       *string `json:"name"`
	MaxMembers *int    `json:"max_members"`
	Status     *string `json:"status"`
}

// UpdateTeam PATCH /api/v1/admin/teams/:id
func (h *TeamHandler) UpdateTeam(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid team ID")
		return
	}
	var req updateTeamAdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	team, err := h.teamService.UpdateTeamAdmin(c.Request.Context(), id, req.Name, req.MaxMembers, req.Status)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, team)
}
