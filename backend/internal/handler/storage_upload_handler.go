package handler

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// StorageUploadHandler 处理客户端 100% 直传阿里云 OSS 控制面接口。
type StorageUploadHandler struct {
	ossService *service.OSSStorageService
}

func NewStorageUploadHandler(ossService *service.OSSStorageService) *StorageUploadHandler {
	return &StorageUploadHandler{ossService: ossService}
}

// InitUpload POST /api/v1/storage/uploads/init
func (h *StorageUploadHandler) InitUpload(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req service.InitUploadInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	res, err := h.ossService.InitUpload(c.Request.Context(), subject.UserID, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// CompleteUpload POST /api/v1/storage/uploads/:session_id/complete
func (h *StorageUploadHandler) CompleteUpload(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	sessionID := strings.TrimSpace(c.Param("session_id"))
	if sessionID == "" {
		response.BadRequest(c, "session_id is required")
		return
	}
	var req service.CompleteUploadInput
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			response.BadRequest(c, "Invalid request: "+err.Error())
			return
		}
	}
	res, err := h.ossService.CompleteUpload(c.Request.Context(), subject.UserID, sessionID, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}
