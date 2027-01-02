//go:build unit

package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubIPBanRepo struct {
	mu      sync.Mutex
	nextID  int64
	records map[string]service.IPBanRecord
}

func newStubIPBanRepo() *stubIPBanRepo {
	return &stubIPBanRepo{nextID: 1, records: make(map[string]service.IPBanRecord)}
}

func (r *stubIPBanRepo) List(_ context.Context, _ service.IPBanListFilter) ([]service.IPBanRecord, int64, error) {
	return nil, 0, nil
}

func (r *stubIPBanRepo) ListActive(_ context.Context, now time.Time) ([]service.IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]service.IPBanRecord, 0, len(r.records))
	for _, rec := range r.records {
		if rec.ExpiresAt != nil && !now.Before(*rec.ExpiresAt) {
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}

func (r *stubIPBanRepo) GetByID(_ context.Context, _ int64) (*service.IPBanRecord, error) {
	return nil, nil
}

func (r *stubIPBanRepo) GetActiveByIPOrCIDR(_ context.Context, _ string, _ time.Time) (*service.IPBanRecord, error) {
	return nil, nil
}

func (r *stubIPBanRepo) Upsert(_ context.Context, rec *service.IPBanRecord) (*service.IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *rec
	cp.ID = r.nextID
	r.nextID++
	r.records[cp.IPOrCIDR] = cp
	return &cp, nil
}

func (r *stubIPBanRepo) DeleteByID(_ context.Context, id int64) (*service.IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, rec := range r.records {
		if rec.ID == id {
			delete(r.records, k)
			cp := rec
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *stubIPBanRepo) DeleteByIPOrCIDR(_ context.Context, ipOrCIDR string) (*service.IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[ipOrCIDR]
	if !ok {
		return nil, nil
	}
	delete(r.records, ipOrCIDR)
	cp := rec
	return &cp, nil
}

func TestIPBanGuard_BlocksProtectedAuthAndAdminOnlyAndReleasesAfterUnban(t *testing.T) {
	gin.SetMode(gin.TestMode)

	repo := newStubIPBanRepo()
	ipBanSvc := service.NewIPBanService(repo, nil, nil)
	defer ipBanSvc.Stop()

	banned, err := ipBanSvc.Ban(context.Background(), service.BanIPInput{
		IPOrCIDR:   "203.0.113.88",
		Reason:     "abuse",
		OperatorIP: "198.51.100.1",
	})
	require.NoError(t, err)

	cfg := &config.Config{}
	r := gin.New()
	r.Use(SessionBindingContext(cfg))
	r.Use(IPBanGuard(ipBanSvc))
	r.GET("/", func(c *gin.Context) { c.String(http.StatusOK, "home") })
	r.GET("/assets/app.js", func(c *gin.Context) { c.String(http.StatusOK, "js") })
	r.GET("/health", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/v1/models", func(c *gin.Context) { c.String(http.StatusOK, "models") })
	r.GET("/api/v1/settings/public", func(c *gin.Context) { c.String(http.StatusOK, "public") })
	r.GET("/api/v1/client-releases/latest", func(c *gin.Context) { c.String(http.StatusOK, "latest") })
	r.POST("/api/v1/payment/webhook/alipay", func(c *gin.Context) { c.String(http.StatusOK, "webhook") })
	r.GET("/api/v1/admin/users", func(c *gin.Context) { c.String(http.StatusOK, "admin-users") })
	r.POST("/api/v1/auth/admin/login", func(c *gin.Context) { c.String(http.StatusOK, "admin-login") })
	r.POST("/api/v1/auth/login", func(c *gin.Context) { c.String(http.StatusOK, "login") })
	r.POST("/api/v1/mcp/oauth/token", func(c *gin.Context) { c.String(http.StatusOK, "mcp-token") })
	r.GET("/api/v1/plugin-ui/tok/index.html", func(c *gin.Context) { c.String(http.StatusOK, "plugin-ui") })

	// 1. 被封禁 IP 访问受保护的管理/认证/MCP/插件接口直接 403 且带 Connection: close
	blockedCases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/admin/users"},
		{http.MethodPost, "/api/v1/auth/admin/login"},
		{http.MethodPost, "/api/v1/auth/login"},
		{http.MethodPost, "/api/v1/mcp/oauth/token"},
		{http.MethodGet, "/api/v1/plugin-ui/tok/index.html"},
		// 路径归一化防绕过：双斜杠、路径穿越、大小写变体
		{http.MethodGet, "//api/v1/admin/users"},
		{http.MethodPost, "/api/v1/public/../auth/admin/login"},
		{http.MethodGet, "/API/V1/ADMIN/users"},
	}
	for _, tc := range blockedCases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.RemoteAddr = "10.0.0.2:12345"
		req.Header.Set("X-Forwarded-For", "203.0.113.88")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code, "expected 403 for %s %s", tc.method, tc.path)
		require.Equal(t, "close", w.Header().Get("Connection"), "expected Connection: close for %s", tc.path)
		require.Contains(t, w.Body.String(), "IP_BANNED", "expected IP_BANNED for %s", tc.path)
	}

	// 2. 被封禁直连 IP 即使伪造 X-Forwarded-For 访问管理/认证接口也照样被拦截
	reqSpoof := httptest.NewRequest(http.MethodPost, "/api/v1/auth/admin/login", nil)
	reqSpoof.RemoteAddr = "203.0.113.88:54321"
	reqSpoof.Header.Set("X-Forwarded-For", "198.51.100.77")
	wSpoof := httptest.NewRecorder()
	r.ServeHTTP(wSpoof, reqSpoof)
	require.Equal(t, http.StatusForbidden, wSpoof.Code)

	// 3. 被封禁 IP 访问网站页面、公开配置、客户端下载、支付回调与模型代理接口均放行
	allowedCases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/"},
		{http.MethodGet, "/assets/app.js"},
		{http.MethodGet, "/health"},
		{http.MethodGet, "/v1/models"},
		{http.MethodGet, "/api/v1/settings/public"},
		{http.MethodGet, "/api/v1/client-releases/latest"},
		{http.MethodPost, "/api/v1/payment/webhook/alipay"},
	}
	for _, tc := range allowedCases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.RemoteAddr = "203.0.113.88:54321"
		req.Header.Set("X-Forwarded-For", "203.0.113.88")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, "expected 200 for allowed path %s %s", tc.method, tc.path)
	}

	// 4. 正常 IP 访问管理与认证接口放行
	reqNormal := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	reqNormal.RemoteAddr = "10.0.0.2:12345"
	reqNormal.Header.Set("X-Forwarded-For", "198.51.100.77")
	wNormal := httptest.NewRecorder()
	r.ServeHTTP(wNormal, reqNormal)
	require.Equal(t, http.StatusOK, wNormal.Code)

	// 5. 取消封禁后受保护接口立即恢复放行
	_, err = ipBanSvc.UnbanByID(context.Background(), banned.ID)
	require.NoError(t, err)

	reqAfterUnban := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	reqAfterUnban.RemoteAddr = "203.0.113.88:54321"
	wAfterUnban := httptest.NewRecorder()
	r.ServeHTTP(wAfterUnban, reqAfterUnban)
	require.Equal(t, http.StatusOK, wAfterUnban.Code)
}
