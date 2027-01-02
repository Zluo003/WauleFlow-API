package middleware

import (
	"net/http"
	"path"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// isIPBanProtectedPath 判断请求路径是否属于受 IP 封禁保护的敏感管理与认证接口。
// 仅拦截管理后台（/api/v1/admin、/api/v1/plugin-ui）、认证登录（/api/v1/auth）
// 及管理型 MCP / OAuth（/api/v1/mcp），放行官网页面、静态资源、公开配置、
// 客户端下载升级、支付回调与正常模型转发接口。
func isIPBanProtectedPath(rawPath string) bool {
	if rawPath == "" {
		return false
	}
	cleaned := strings.ToLower(path.Clean("/" + rawPath))
	return hasPathPrefix(cleaned, "/api/v1/admin") ||
		hasPathPrefix(cleaned, "/api/v1/auth") ||
		hasPathPrefix(cleaned, "/api/v1/mcp") ||
		hasPathPrefix(cleaned, "/api/v1/plugin-ui")
}

func hasPathPrefix(cleanedPath, prefix string) bool {
	return cleanedPath == prefix || strings.HasPrefix(cleanedPath, prefix+"/")
}

// IPBanGuard 入站 IP 封禁拦截中间件。
// 挂载在 SessionBindingContext 之后，仅针对管理接口（/api/v1/admin/*、/api/v1/plugin-ui/*）、
// 认证登录接口（/api/v1/auth/*）及管理 MCP 接口（/api/v1/mcp/*）生效，
// 不影响网站首页、静态资源、客户端下载升级与正常模型网关调用。
func IPBanGuard(ipBanService *service.IPBanService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if ipBanService == nil || c.Request == nil || c.Request.URL == nil {
			c.Next()
			return
		}
		if !isIPBanProtectedPath(c.Request.URL.Path) {
			c.Next()
			return
		}
		securityIP := SecurityClientIP(c)
		remoteIP := c.Request.RemoteAddr
		if ipBanService.IsAnyIPBanned(securityIP, remoteIP) {
			MarkIngressRejected(c, IngressRejectIPBanned)
			recordIngressReject(c, IngressRejectIPBanned)
			c.Header("Connection", "close")
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"code":    http.StatusForbidden,
				"message": "Access denied: your IP address has been banned.",
				"error": gin.H{
					"type":    "ip_banned",
					"code":    "IP_BANNED",
					"message": "Access denied: your IP address has been banned.",
				},
			})
			return
		}
		c.Next()
	}
}
