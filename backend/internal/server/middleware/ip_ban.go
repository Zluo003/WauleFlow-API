package middleware

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// IPBanGuard 全局 80/443 入站 IP 封禁拦截中间件。
// 必须挂载在 SessionBindingContext 之后、所有前端静态页面与业务/管理/网关路由之前，
// 以便第一时间阻断被封禁 IP 的全部 HTTP/HTTPS 访问。
func IPBanGuard(ipBanService *service.IPBanService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if ipBanService == nil {
			c.Next()
			return
		}
		securityIP := SecurityClientIP(c)
		remoteIP := ""
		if c.Request != nil {
			remoteIP = c.Request.RemoteAddr
		}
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
