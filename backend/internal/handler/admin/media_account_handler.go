package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// MediaAccountHandler 提供多供应商视频账号池的 Admin 管理与连通性测试端点（/api/v1/admin/media-accounts*）。
type MediaAccountHandler struct {
	accountService *service.MediaAccountService
}

func NewMediaAccountHandler(accountService *service.MediaAccountService) *MediaAccountHandler {
	return &MediaAccountHandler{accountService: accountService}
}

// GetCatalog GET /api/v1/admin/media-accounts/catalog?modality=video|image
func (h *MediaAccountHandler) GetCatalog(c *gin.Context) {
	modality := strings.TrimSpace(c.Query("modality"))
	response.Success(c, h.accountService.GetCatalogByModality(modality))
}

// List GET /api/v1/admin/media-accounts
func (h *MediaAccountHandler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	var groupID *int64
	if rawGroupID := strings.TrimSpace(c.Query("group_id")); rawGroupID != "" {
		parsed, err := strconv.ParseInt(rawGroupID, 10, 64)
		if err != nil || parsed <= 0 {
			response.BadRequest(c, "Invalid group_id parameter")
			return
		}
		groupID = &parsed
	}
	res, err := h.accountService.List(c.Request.Context(), service.MediaAccountListFilter{
		Modality:     strings.TrimSpace(c.DefaultQuery("modality", service.MediaModalityVideo)),
		AdapterType:  strings.TrimSpace(c.Query("adapter_type")),
		LogicalModel: strings.TrimSpace(c.Query("logical_model")),
		Status:       strings.TrimSpace(c.Query("status")),
		Search:       strings.TrimSpace(c.Query("search")),
		GroupID:      groupID,
		Page:         page,
		PageSize:     pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// Create POST /api/v1/admin/media-accounts
func (h *MediaAccountHandler) Create(c *gin.Context) {
	var req service.CreateMediaAccountInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	rec, err := h.accountService.Create(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, rec)
}

// Update PUT /api/v1/admin/media-accounts/:id
func (h *MediaAccountHandler) Update(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid media account ID")
		return
	}
	var req service.UpdateMediaAccountInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	rec, err := h.accountService.Update(c.Request.Context(), id, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, rec)
}

// UpdateStatus PATCH /api/v1/admin/media-accounts/:id/status
func (h *MediaAccountHandler) UpdateStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid media account ID")
		return
	}
	var req service.UpdateMediaAccountStatusInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	rec, err := h.accountService.UpdateStatus(c.Request.Context(), id, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, rec)
}

// Delete DELETE /api/v1/admin/media-accounts/:id
func (h *MediaAccountHandler) Delete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid media account ID")
		return
	}
	if err := h.accountService.Delete(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

// TestDraft POST /api/v1/admin/media-accounts/test
func (h *MediaAccountHandler) TestDraft(c *gin.Context) {
	var req service.TestMediaAccountInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	res, err := h.accountService.TestDraft(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// TestByID POST /api/v1/admin/media-accounts/:id/test
func (h *MediaAccountHandler) TestByID(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid media account ID")
		return
	}
	res, err := h.accountService.TestByID(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}
