package middleware

import (
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/wire"
)

// JWTAuthMiddleware JWT 认证中间件类型
type JWTAuthMiddleware gin.HandlerFunc

// OptionalJWTAuthMiddleware 可选 JWT 认证中间件类型：匿名放行，带 token 严格校验
type OptionalJWTAuthMiddleware gin.HandlerFunc

// AdminAuthMiddleware 管理员认证中间件类型
type AdminAuthMiddleware gin.HandlerFunc

// APIKeyAuthMiddleware API Key 认证中间件类型
type APIKeyAuthMiddleware gin.HandlerFunc

// ProvideAPIKeyAuthMiddleware 在中间件层将 AuthService 与 TeamRepository 注入到 APIKeyService，
// 支撑方案 C（App 短效 User JWT 网关鉴权）与双账本团队余额快照，避免 service 层产生循环依赖。
func ProvideAPIKeyAuthMiddleware(
	apiKeyService *service.APIKeyService,
	authService *service.AuthService,
	teamRepo service.TeamRepository,
	subscriptionService *service.SubscriptionService,
	cfg *config.Config,
) APIKeyAuthMiddleware {
	if apiKeyService != nil {
		apiKeyService.SetAppJWTAuthDeps(authService, teamRepo)
	}
	return NewAPIKeyAuthMiddleware(apiKeyService, subscriptionService, cfg)
}

// ProviderSet 中间件层的依赖注入
var ProviderSet = wire.NewSet(
	NewJWTAuthMiddleware,
	NewOptionalJWTAuthMiddleware,
	NewAdminAuthMiddleware,
	ProvideAPIKeyAuthMiddleware,
	NewAuditLogMiddleware,
	NewStepUpAuthMiddleware,
)
