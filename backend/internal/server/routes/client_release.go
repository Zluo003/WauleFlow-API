package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/gin-gonic/gin"
)

// RegisterClientReleaseRoutes 注册公开客户端下载与桌面端应用内自动升级路由。
func RegisterClientReleaseRoutes(v1 *gin.RouterGroup, h *handler.Handlers) {
	if h == nil || h.ClientRelease == nil {
		return
	}
	cr := v1.Group("/client-releases")
	{
		cr.GET("/latest", h.ClientRelease.GetLatest)
		cr.GET("/download/:target", h.ClientRelease.DownloadInstaller)
		cr.HEAD("/download/:target", h.ClientRelease.DownloadInstaller)
		cr.GET("/updates/:filename", h.ClientRelease.ServeUpdateFile)
		cr.HEAD("/updates/:filename", h.ClientRelease.ServeUpdateFile)
	}
}
