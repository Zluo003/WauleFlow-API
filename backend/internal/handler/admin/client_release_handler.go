package admin

import (
	"io"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const maxClientReleaseRelayBodyBytes = 32 * 1024 * 1024

// ClientReleaseAdminHandler 处理管理端客户端独立 OSS 配置、上传会话与版本发布接口。
type ClientReleaseAdminHandler struct {
	service *service.ClientReleaseService
}

func NewClientReleaseAdminHandler(svc *service.ClientReleaseService) *ClientReleaseAdminHandler {
	return &ClientReleaseAdminHandler{service: svc}
}

// GetOSSConfig GET /api/v1/admin/client-releases/oss
func (h *ClientReleaseAdminHandler) GetOSSConfig(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	cfg, err := h.service.GetOSSAdminConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

// UpdateOSSConfig PUT /api/v1/admin/client-releases/oss
func (h *ClientReleaseAdminHandler) UpdateOSSConfig(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	var req service.UpdateClientReleaseOSSConfigInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	updated, err := h.service.UpdateOSSAdminConfig(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// TestOSSConfig POST /api/v1/admin/client-releases/oss/test
func (h *ClientReleaseAdminHandler) TestOSSConfig(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	var req service.UpdateClientReleaseOSSConfigInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	result, err := h.service.TestOSSAdminConfig(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// GetOverview GET /api/v1/admin/client-releases
func (h *ClientReleaseAdminHandler) GetOverview(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	overview, err := h.service.GetAdminOverview(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, overview)
}

// InitUpload POST /api/v1/admin/client-releases/uploads/init
func (h *ClientReleaseAdminHandler) InitUpload(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	var req service.InitClientReleaseUploadInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	resp, err := h.service.InitUpload(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, resp)
}

// RelayUploadPart PUT /api/v1/admin/client-releases/uploads/:session_id/parts/:part_number
func (h *ClientReleaseAdminHandler) RelayUploadPart(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	sessionID := c.Param("session_id")
	partNumber, err := strconv.Atoi(c.Param("part_number"))
	if err != nil || partNumber <= 0 {
		response.BadRequest(c, "Invalid part_number")
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxClientReleaseRelayBodyBytes+1))
	if err != nil {
		response.BadRequest(c, "Failed to read upload body: "+err.Error())
		return
	}
	if len(body) == 0 {
		response.BadRequest(c, "Upload part body is empty")
		return
	}
	if len(body) > maxClientReleaseRelayBodyBytes {
		response.BadRequest(c, "Upload part exceeds 32 MB limit")
		return
	}
	etag, err := h.service.RelayUploadPart(c.Request.Context(), sessionID, partNumber, body)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"part_number": partNumber,
		"etag":        etag,
	})
}

// CompleteUpload POST /api/v1/admin/client-releases/uploads/:session_id/complete
func (h *ClientReleaseAdminHandler) CompleteUpload(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	sessionID := c.Param("session_id")
	var req service.CompleteClientReleaseUploadInput
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			response.BadRequest(c, "Invalid request: "+err.Error())
			return
		}
	}
	resp, err := h.service.CompleteUpload(c.Request.Context(), sessionID, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, resp)
}

// PublishRelease POST /api/v1/admin/client-releases
func (h *ClientReleaseAdminHandler) PublishRelease(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	var req service.PublishClientReleaseInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	rec, err := h.service.PublishRelease(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, rec)
}

type setActiveClientReleaseRequest struct {
	ReleaseID string `json:"release_id"`
}

// SetActiveRelease PUT /api/v1/admin/client-releases/targets/:target/active
func (h *ClientReleaseAdminHandler) SetActiveRelease(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	target := c.Param("target")
	var req setActiveClientReleaseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	updated, err := h.service.SetActiveRelease(c.Request.Context(), target, req.ReleaseID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// DeleteRelease DELETE /api/v1/admin/client-releases/targets/:target/releases/:release_id
func (h *ClientReleaseAdminHandler) DeleteRelease(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	target := c.Param("target")
	releaseID := c.Param("release_id")
	updated, err := h.service.DeleteRelease(c.Request.Context(), target, releaseID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

type updateClientTargetTogglesRequest struct {
	DownloadEnabled bool `json:"download_enabled"`
	UpdateEnabled   bool `json:"update_enabled"`
}

// UpdateTargetToggles PUT /api/v1/admin/client-releases/targets/:target/toggles
func (h *ClientReleaseAdminHandler) UpdateTargetToggles(c *gin.Context) {
	if h == nil || h.service == nil {
		response.BadRequest(c, "Client release service unavailable")
		return
	}
	target := c.Param("target")
	var req updateClientTargetTogglesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	updated, err := h.service.UpdateTargetToggles(c.Request.Context(), target, req.DownloadEnabled, req.UpdateEnabled)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}
