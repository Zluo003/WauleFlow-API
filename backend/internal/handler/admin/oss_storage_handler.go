package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// OSSStorageHandler 处理管理端阿里云 OSS 加速存储配置与三段连通性探测。
type OSSStorageHandler struct {
	ossService *service.OSSStorageService
}

func NewOSSStorageHandler(ossService *service.OSSStorageService) *OSSStorageHandler {
	return &OSSStorageHandler{ossService: ossService}
}

// GetConfig GET /api/v1/admin/storage/oss
func (h *OSSStorageHandler) GetConfig(c *gin.Context) {
	cfg, err := h.ossService.GetAdminConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

// UpdateConfig PUT /api/v1/admin/storage/oss (protected by stepUpAuth 2FA)
func (h *OSSStorageHandler) UpdateConfig(c *gin.Context) {
	var req service.UpdateOSSStorageConfigInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	updated, err := h.ossService.UpdateAdminConfig(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// TestConnection POST /api/v1/admin/storage/oss/test
func (h *OSSStorageHandler) TestConnection(c *gin.Context) {
	var req service.UpdateOSSStorageConfigInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	result, err := h.ossService.TestAdminConfig(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
