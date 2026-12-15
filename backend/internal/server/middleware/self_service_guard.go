package middleware

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// UserSelfServiceAPIKeysGuard 当 disable_user_self_service_api_keys 开启时，
// 拦截非管理员访问自助 API Key、分组/渠道探查、通道监控、MCP 与模型广场接口。
// 必须挂在 JWT / OptionalJWT 中间件之后。
func UserSelfServiceAPIKeysGuard(settingService *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if settingService == nil || !settingService.IsDisableUserSelfServiceAPIKeys(c.Request.Context()) {
			c.Next()
			return
		}
		role, _ := GetUserRoleFromContext(c)
		if role == "admin" {
			c.Next()
			return
		}
		response.ErrorWithDetails(c, http.StatusForbidden,
			"User self-service API keys and channel inspection are disabled.",
			"SELF_SERVICE_API_KEYS_DISABLED", nil)
		c.Abort()
	}
}

// SubscriptionFeatureGuard 当 subscription_enabled 为 false（纯充值模式）时，
// 硬拦截用户侧订阅套餐查询接口。
func SubscriptionFeatureGuard(settingService *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if settingService == nil || settingService.IsSubscriptionEnabled(c.Request.Context()) {
			c.Next()
			return
		}
		response.ErrorWithDetails(c, http.StatusForbidden,
			"Subscription feature is disabled.",
			"SUBSCRIPTION_DISABLED", nil)
		c.Abort()
	}
}
