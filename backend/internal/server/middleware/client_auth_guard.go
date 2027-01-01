package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ClientAuthScope 控制客户端动态签名守卫的作用域。
type ClientAuthScope int

const (
	// ClientAuthScopeRegister 注册类接口（默认强制仅限官方签名客户端）。
	ClientAuthScopeRegister ClientAuthScope = iota + 1
	// ClientAuthScopeLoginReset 普通用户登录与忘记/重置密码接口（拦截网页直调，支持后台开关强制仅限签名客户端）。
	ClientAuthScopeLoginReset
	// ClientAuthScopeDynamicVerifyCode 发送邮箱验证码接口：按 body.scene 区分 register / reset_password。
	ClientAuthScopeDynamicVerifyCode
)

const clientAuthMaxBodyBytes = 1 << 20 // 1 MiB

// ClientAuthGuard 校验官方 WauleFlow 客户端动态挑战签名并拒绝非客户端直调。
// 可选传入 onLoginBlocked 回调：当未签名或浏览器直调登录接口被拦截时触发，用于记录登录风控失败次数。
func ClientAuthGuard(settingService *service.SettingService, cache service.ClientAttestationCache, scope ClientAuthScope, onLoginBlocked ...func(c *gin.Context, rawBody []byte)) gin.HandlerFunc {
	var loginBlockedHook func(c *gin.Context, rawBody []byte)
	if len(onLoginBlocked) > 0 {
		loginBlockedHook = onLoginBlocked[0]
	}
	return func(c *gin.Context) {
		// 仅当单元测试未装配 settingService 时跳过，生产环境始终注入 settingService。
		if settingService == nil {
			c.Next()
			return
		}

		rawBody, err := readAndRestoreRequestBody(c, clientAuthMaxBodyBytes)
		if err != nil {
			response.BadRequest(c, "Invalid request body")
			c.Abort()
			return
		}

		effectiveScope := scope
		if scope == ClientAuthScopeDynamicVerifyCode {
			effectiveScope = resolveVerifyCodeAuthScope(rawBody)
		}

		sig := strings.TrimSpace(c.GetHeader(service.HeaderWauleFlowSig))
		clientID := strings.TrimSpace(c.GetHeader(service.HeaderWauleFlowClient))
		hasClientAuthHeaders := sig != "" || clientID != ""

		// 只要携带了客户端签名头，一律严格验签并将经验签的身份写入 context。
		if hasClientAuthHeaders {
			minVersion := settingService.GetClientAuthMinVersion(c.Request.Context())
			identity, verifyErr := service.VerifyAndConsumeClientAuthRequest(
				c.Request.Context(),
				cache,
				minVersion,
				c.Request.Method,
				c.Request.URL.Path,
				rawBody,
				clientID,
				c.GetHeader(service.HeaderWauleFlowVersion),
				c.GetHeader(service.HeaderWauleFlowKeyID),
				c.GetHeader(service.HeaderWauleFlowDevice),
				c.GetHeader(service.HeaderWauleFlowTs),
				c.GetHeader(service.HeaderWauleFlowNonce),
				sig,
			)
			if verifyErr != nil {
				response.ErrorFrom(c, verifyErr)
				c.Abort()
				return
			}
			c.Request = c.Request.WithContext(service.WithVerifiedClientIdentity(c.Request.Context(), identity))
			c.Next()
			return
		}

		// 未携带客户端签名头时的拦截策略：
		switch effectiveScope {
		case ClientAuthScopeRegister:
			if settingService.IsClientAuthRequireForRegister(c.Request.Context()) {
				response.ErrorFrom(c, service.ErrClientAuthRequired)
				c.Abort()
				return
			}
		case ClientAuthScopeLoginReset:
			// 网关网页端明确不开放普通用户登录或找回密码（管理员使用独立 /auth/admin/login 入口）；
			// 带浏览器 Origin / Sec-Fetch-Mode 的网页直调始终拒绝。
			if isBrowserOriginRequest(c) {
				if loginBlockedHook != nil && isLoginEndpointPath(c.Request.URL.Path) {
					loginBlockedHook(c, rawBody)
				}
				response.ErrorFrom(c, service.ErrWebAuthDisabled)
				c.Abort()
				return
			}
			if settingService.IsClientAuthRequireForLoginReset(c.Request.Context()) {
				if loginBlockedHook != nil && isLoginEndpointPath(c.Request.URL.Path) {
					loginBlockedHook(c, rawBody)
				}
				response.ErrorFrom(c, service.ErrClientAuthRequired)
				c.Abort()
				return
			}
		}

		c.Next()
	}
}

func readAndRestoreRequestBody(c *gin.Context, maxBytes int64) ([]byte, error) {
	if c.Request == nil || c.Request.Body == nil {
		return nil, nil
	}
	limited := io.LimitReader(c.Request.Body, maxBytes+1)
	raw, err := io.ReadAll(limited)
	_ = c.Request.Body.Close()
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, io.ErrShortBuffer
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	return raw, nil
}

func resolveVerifyCodeAuthScope(rawBody []byte) ClientAuthScope {
	var payload struct {
		Scene string `json:"scene"`
	}
	if len(rawBody) > 0 && json.Unmarshal(rawBody, &payload) == nil {
		if strings.EqualFold(strings.TrimSpace(payload.Scene), service.VerifyCodeSceneResetPassword) {
			return ClientAuthScopeLoginReset
		}
	}
	return ClientAuthScopeRegister
}

func isLoginEndpointPath(path string) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(path), "/")
	return strings.HasSuffix(trimmed, "/auth/login") || strings.HasSuffix(trimmed, "/auth/login/2fa")
}

func isBrowserOriginRequest(c *gin.Context) bool {
	if strings.TrimSpace(c.GetHeader("Origin")) != "" {
		return true
	}
	if strings.TrimSpace(c.GetHeader("Sec-Fetch-Mode")) != "" {
		return true
	}
	if strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")) != "" {
		return true
	}
	return false
}
