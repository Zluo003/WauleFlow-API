package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// IPBanHandler 管理后台 HTTP/HTTPS (80/443) 入口 IP 封禁管理接口。
type IPBanHandler struct {
	ipBanService *service.IPBanService
}

// NewIPBanHandler 创建 IP 封禁管理处理器。
func NewIPBanHandler(ipBanService *service.IPBanService) *IPBanHandler {
	return &IPBanHandler{ipBanService: ipBanService}
}

// List 分页查询已封禁 IP 列表。
// GET /api/v1/admin/ip-bans
func (h *IPBanHandler) List(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	if pageSize > 200 {
		pageSize = 200
	}
	includeExpired := strings.EqualFold(strings.TrimSpace(c.Query("include_expired")), "true")
	res, err := h.ipBanService.List(c.Request.Context(), service.IPBanListFilter{
		Page:           page,
		PageSize:       pageSize,
		Query:          strings.TrimSpace(c.Query("q")),
		IncludeExpired: includeExpired,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, res.Items, res.Total, res.Page, res.PageSize)
}

// Check 查询指定客户端 IP 当前是否被封禁及是否为操作者自身 IP。
// GET /api/v1/admin/ip-bans/check?ip=1.2.3.4
func (h *IPBanHandler) Check(c *gin.Context) {
	targetIP := strings.TrimSpace(c.Query("ip"))
	if targetIP == "" {
		response.BadRequest(c, "ip query parameter is required")
		return
	}
	operatorIP := middleware.SecurityClientIP(c)
	status, err := h.ipBanService.CheckStatus(c.Request.Context(), targetIP, operatorIP)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}

type createIPBanRequest struct {
	IPOrCIDR         string `json:"ip_or_cidr" binding:"required"`
	Reason           string `json:"reason"`
	DurationSeconds  int64  `json:"duration_seconds"`
	Source           string `json:"source"`
	SourceAuditLogID *int64 `json:"source_audit_log_id"`
}

// Create 新增或更新封禁 IP / CIDR 规则。
// POST /api/v1/admin/ip-bans
func (h *IPBanHandler) Create(c *gin.Context) {
	var req createIPBanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	var operatorUserID *int64
	if subject, ok := middleware.GetAuthSubjectFromContext(c); ok && subject.UserID > 0 {
		uid := subject.UserID
		operatorUserID = &uid
	}
	operatorEmail := c.GetString(middleware.ContextKeyAuthEmail)
	operatorIP := middleware.SecurityClientIP(c)

	saved, err := h.ipBanService.Ban(c.Request.Context(), service.BanIPInput{
		IPOrCIDR:         req.IPOrCIDR,
		Reason:           req.Reason,
		Source:           req.Source,
		SourceAuditLogID: req.SourceAuditLogID,
		DurationSeconds:  req.DurationSeconds,
		OperatorUserID:   operatorUserID,
		OperatorEmail:    operatorEmail,
		OperatorIP:       operatorIP,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, saved)
}

// Delete 按记录 ID 取消封禁。
// DELETE /api/v1/admin/ip-bans/:id
func (h *IPBanHandler) Delete(c *gin.Context) {
	id, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid ip ban id")
		return
	}
	deleted, err := h.ipBanService.UnbanByID(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, deleted)
}

type unbanIPRequest struct {
	IPOrCIDR string `json:"ip_or_cidr" binding:"required"`
}

// UnbanByIP 按 IP 或 CIDR 取消封禁（供操作日志详情快捷解封）。
// POST /api/v1/admin/ip-bans/unban
func (h *IPBanHandler) UnbanByIP(c *gin.Context) {
	var req unbanIPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	deleted, err := h.ipBanService.UnbanByIP(c.Request.Context(), req.IPOrCIDR)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, deleted)
}
