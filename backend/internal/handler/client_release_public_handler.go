package handler

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ClientReleasePublicHandler 处理面向客户端与公开下载页的免登录分发及热升级接口。
type ClientReleasePublicHandler struct {
	service *service.ClientReleaseService
}

func NewClientReleasePublicHandler(svc *service.ClientReleaseService) *ClientReleasePublicHandler {
	return &ClientReleasePublicHandler{service: svc}
}

// GetLatest GET /api/v1/client-releases/latest
func (h *ClientReleasePublicHandler) GetLatest(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h == nil || h.service == nil {
		response.NotFound(c, "Client release service unavailable")
		return
	}
	latest, err := h.service.GetPublicLatest(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, latest)
}

// DownloadInstaller GET/HEAD /api/v1/client-releases/download/:target
func (h *ClientReleasePublicHandler) DownloadInstaller(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h == nil || h.service == nil {
		response.NotFound(c, "Client release service unavailable")
		return
	}
	downloadURL, err := h.service.ResolveInstallerDownloadURL(c.Request.Context(), c.Param("target"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Location", downloadURL)
	c.Status(http.StatusFound)
}

// ServeUpdateFile GET/HEAD /api/v1/client-releases/updates/:filename
func (h *ClientReleasePublicHandler) ServeUpdateFile(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h == nil || h.service == nil {
		response.NotFound(c, "Client release service unavailable")
		return
	}
	res, err := h.service.ResolveUpdateFile(c.Request.Context(), c.Param("filename"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if res.RedirectURL != "" {
		c.Header("Location", res.RedirectURL)
		c.Status(http.StatusFound)
		return
	}
	contentType := res.ContentType
	if contentType == "" {
		contentType = "application/json; charset=utf-8"
	}
	c.Header("Content-Type", contentType)
	c.Header("Content-Length", strconv.Itoa(len(res.InlineBody)))
	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}
	c.Data(http.StatusOK, contentType, res.InlineBody)
}
