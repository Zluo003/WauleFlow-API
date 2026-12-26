//go:build unit

package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAffiliateRoutes_RegisteredBehindAuthMiddlewares(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("user affiliate routes require jwt auth", func(t *testing.T) {
		router := gin.New()
		handlers := &handler.Handlers{
			User:             &handler.UserHandler{},
			APIKey:           &handler.APIKeyHandler{},
			AvailableChannel: &handler.AvailableChannelHandler{},
			Usage:            &handler.UsageHandler{},
			Announcement:     &handler.AnnouncementHandler{},
			Redeem:           &handler.RedeemHandler{},
			Subscription:     &handler.SubscriptionHandler{},
			Totp:             &handler.TotpHandler{},
			Passkey:          &handler.PasskeyHandler{},
			ChannelMonitor:   &handler.ChannelMonitorUserHandler{},
			ChannelMonitorV2: &handler.ChannelMonitorV2Handler{},
		}
		jwtAuth := servermiddleware.JWTAuthMiddleware(func(c *gin.Context) {
			servermiddleware.AbortWithError(c, http.StatusUnauthorized, "UNAUTHORIZED", "JWT required")
		})
		auditLog := servermiddleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() })
		RegisterUserRoutes(router.Group("/api/v1"), handlers, jwtAuth, auditLog, nil, nil)

		cases := []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/api/v1/user/aff"},
			{http.MethodPost, "/api/v1/user/aff/transfer"},
			{http.MethodGet, "/api/v1/user/aff/rebates"},
			{http.MethodGet, "/api/v1/user/aff/withdrawals"},
			{http.MethodPost, "/api/v1/user/aff/withdraw-requests"},
		}
		for _, tc := range cases {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusUnauthorized, rec.Code, "%s %s should be registered behind JWT middleware", tc.method, tc.path)
		}
	})

	t.Run("admin withdraw request routes require admin auth", func(t *testing.T) {
		router := gin.New()
		handlers := &handler.Handlers{
			Admin: &handler.AdminHandlers{
				Affiliate: &adminhandler.AffiliateHandler{},
			},
		}
		adminAuth := servermiddleware.AdminAuthMiddleware(func(c *gin.Context) {
			servermiddleware.AbortWithError(c, http.StatusForbidden, "FORBIDDEN", "Admin required")
		})
		auditLog := servermiddleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() })
		stepUp := servermiddleware.StepUpAuthMiddleware(func(c *gin.Context) { c.Next() })
		RegisterAdminRoutes(router.Group("/api/v1"), handlers, adminAuth, auditLog, stepUp, nil, nil)

		cases := []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/api/v1/admin/affiliates/withdraw-requests"},
			{http.MethodPost, "/api/v1/admin/affiliates/withdraw-requests/1/mark-paid"},
			{http.MethodPost, "/api/v1/admin/affiliates/withdraw-requests/1/reject"},
		}
		for _, tc := range cases {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusForbidden, rec.Code, "%s %s should be registered behind Admin middleware", tc.method, tc.path)
		}
	})
}
