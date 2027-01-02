//go:build unit

package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

type stubLoginAutoBanUserRepo struct {
	service.UserRepository
	users map[string]*service.User
}

func (r *stubLoginAutoBanUserRepo) GetByEmail(_ context.Context, email string) (*service.User, error) {
	u, ok := r.users[strings.ToLower(strings.TrimSpace(email))]
	if !ok {
		return nil, service.ErrUserNotFound
	}
	return u, nil
}

type stubLoginAutoBanSettingRepo struct {
	values map[string]string
}

func (r *stubLoginAutoBanSettingRepo) Get(_ context.Context, key string) (*service.Setting, error) {
	v, ok := r.values[key]
	if !ok {
		return nil, service.ErrSettingNotFound
	}
	return &service.Setting{Key: key, Value: v}, nil
}

func (r *stubLoginAutoBanSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	v, ok := r.values[key]
	if !ok {
		return "", service.ErrSettingNotFound
	}
	return v, nil
}

func (r *stubLoginAutoBanSettingRepo) Set(_ context.Context, key, value string) error {
	r.values[key] = value
	return nil
}

func (r *stubLoginAutoBanSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (r *stubLoginAutoBanSettingRepo) SetMultiple(_ context.Context, settings map[string]string) error {
	for k, v := range settings {
		r.values[k] = v
	}
	return nil
}

func (r *stubLoginAutoBanSettingRepo) GetAll(_ context.Context) (map[string]string, error) {
	return r.values, nil
}

func (r *stubLoginAutoBanSettingRepo) Delete(_ context.Context, key string) error {
	delete(r.values, key)
	return nil
}

type stubLoginAutoBanIPRepo struct {
	mu      sync.Mutex
	nextID  int64
	records map[string]service.IPBanRecord
}

func newStubLoginAutoBanIPRepo() *stubLoginAutoBanIPRepo {
	return &stubLoginAutoBanIPRepo{nextID: 1, records: make(map[string]service.IPBanRecord)}
}

func (r *stubLoginAutoBanIPRepo) List(_ context.Context, _ service.IPBanListFilter) ([]service.IPBanRecord, int64, error) {
	return nil, 0, nil
}

func (r *stubLoginAutoBanIPRepo) ListActive(_ context.Context, now time.Time) ([]service.IPBanRecord, error) {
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

func (r *stubLoginAutoBanIPRepo) GetByID(_ context.Context, id int64) (*service.IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.records {
		if rec.ID == id {
			cp := rec
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *stubLoginAutoBanIPRepo) GetActiveByIPOrCIDR(_ context.Context, ipOrCIDR string, _ time.Time) (*service.IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[ipOrCIDR]
	if !ok {
		return nil, nil
	}
	cp := rec
	return &cp, nil
}

func (r *stubLoginAutoBanIPRepo) Upsert(_ context.Context, rec *service.IPBanRecord) (*service.IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *rec
	if existing, ok := r.records[cp.IPOrCIDR]; ok {
		cp.ID = existing.ID
	} else {
		cp.ID = r.nextID
		r.nextID++
	}
	r.records[cp.IPOrCIDR] = cp
	return &cp, nil
}

func (r *stubLoginAutoBanIPRepo) DeleteByID(_ context.Context, id int64) (*service.IPBanRecord, error) {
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

func (r *stubLoginAutoBanIPRepo) DeleteByIPOrCIDR(_ context.Context, ipOrCIDR string) (*service.IPBanRecord, error) {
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

func TestWebLoginNonAdminAutoBanIPAfterThreeFailures(t *testing.T) {
	gin.SetMode(gin.TestMode)

	adminHash, err := bcrypt.GenerateFromPassword([]byte("AdminPass123!"), bcrypt.MinCost)
	require.NoError(t, err)
	userHash, err := bcrypt.GenerateFromPassword([]byte("UserPass123!"), bcrypt.MinCost)
	require.NoError(t, err)

	userRepo := &stubLoginAutoBanUserRepo{
		users: map[string]*service.User{
			"admin@example.com": {
				ID:           1,
				Email:        "admin@example.com",
				PasswordHash: string(adminHash),
				Role:         service.RoleAdmin,
				Status:       service.StatusActive,
			},
			"normal@example.com": {
				ID:           2,
				Email:        "normal@example.com",
				PasswordHash: string(userHash),
				Role:         service.RoleUser,
				Status:       service.StatusActive,
			},
		},
	}

	cfg := &config.Config{
		JWT: config.JWTConfig{
			Secret:     "unit-test-jwt-secret-key-32bytes!",
			ExpireHour: 24,
		},
	}
	settingSvc := service.NewSettingService(&stubLoginAutoBanSettingRepo{values: map[string]string{}}, cfg)
	authSvc := service.NewAuthService(nil, userRepo, nil, nil, cfg, settingSvc, nil, nil, nil, nil, nil, nil, nil)

	ipBanRepo := newStubLoginAutoBanIPRepo()
	ipBanSvc := service.NewIPBanService(ipBanRepo, nil, nil)
	defer ipBanSvc.Stop()

	authHandler := NewAuthHandler(cfg, authSvc, nil, settingSvc, nil, nil, nil, nil)
	authHandler.SetIPBanService(ipBanSvc)

	r := gin.New()
	r.Use(middleware2.SessionBindingContext(cfg))
	r.Use(middleware2.IPBanGuard(ipBanSvc))
	r.GET("/", func(c *gin.Context) { c.String(http.StatusOK, "home") })
	r.GET("/api/v1/admin/users", func(c *gin.Context) { c.String(http.StatusOK, "admin-users") })
	r.POST("/api/v1/auth/admin/login", authHandler.AdminLogin)
	r.POST(
		"/api/v1/auth/login",
		middleware2.ClientAuthGuard(settingSvc, nil, middleware2.ClientAuthScopeLoginReset, authHandler.RecordBlockedWebLoginAttempt),
		authHandler.Login,
	)

	postJSON := func(path, clientIP, origin string, body map[string]string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", clientIP)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1. 攻击者 IP 在 /admin/login：第 1 次不存在邮箱 + 第 2 次普通用户输错密码 + 第 3 次普通用户正确密码被拒 ADMIN_LOGIN_REQUIRED -> 自动封禁！
	w1 := postJSON("/api/v1/auth/admin/login", "203.0.113.200", "https://flow.waule.ai", map[string]string{
		"email": "ghost@example.com", "password": "wrong",
	})
	require.Equal(t, http.StatusUnauthorized, w1.Code)
	require.False(t, ipBanSvc.IsIPBanned("203.0.113.200"))

	w2 := postJSON("/api/v1/auth/admin/login", "203.0.113.200", "https://flow.waule.ai", map[string]string{
		"email": "normal@example.com", "password": "wrong",
	})
	require.Equal(t, http.StatusUnauthorized, w2.Code)
	require.False(t, ipBanSvc.IsIPBanned("203.0.113.200"))

	w3 := postJSON("/api/v1/auth/admin/login", "203.0.113.200", "https://flow.waule.ai", map[string]string{
		"email": "normal@example.com", "password": "UserPass123!",
	})
	require.Equal(t, http.StatusForbidden, w3.Code)
	require.True(t, ipBanSvc.IsIPBanned("203.0.113.200"))

	// 第 4 次访问管理登录与管理接口直接被入口 IPBanGuard 拦截，但网站首页仍正常放行
	w4 := postJSON("/api/v1/auth/admin/login", "203.0.113.200", "https://flow.waule.ai", map[string]string{
		"email": "admin@example.com", "password": "AdminPass123!",
	})
	require.Equal(t, http.StatusForbidden, w4.Code)
	require.Contains(t, w4.Body.String(), "IP_BANNED")

	reqAdmin := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	reqAdmin.Header.Set("X-Forwarded-For", "203.0.113.200")
	wAdminAPI := httptest.NewRecorder()
	r.ServeHTTP(wAdminAPI, reqAdmin)
	require.Equal(t, http.StatusForbidden, wAdminAPI.Code)
	require.Contains(t, wAdminAPI.Body.String(), "IP_BANNED")

	reqHome := httptest.NewRequest(http.MethodGet, "/", nil)
	reqHome.Header.Set("X-Forwarded-For", "203.0.113.200")
	wHome := httptest.NewRecorder()
	r.ServeHTTP(wHome, reqHome)
	require.Equal(t, http.StatusOK, wHome.Code)

	// 2. 真实管理员输错 5 次密码也不会被自动封禁
	for i := 0; i < 5; i++ {
		wAdmin := postJSON("/api/v1/auth/admin/login", "198.51.100.88", "https://flow.waule.ai", map[string]string{
			"email": "admin@example.com", "password": "wrong-password",
		})
		require.Equal(t, http.StatusUnauthorized, wAdmin.Code)
		require.False(t, ipBanSvc.IsIPBanned("198.51.100.88"))
	}

	// 3. 攻击者通过网页直调 /api/v1/auth/login（带浏览器 Origin 被 ClientAuthGuard 拦截）连续 3 次同样自动封禁
	for i := 0; i < 3; i++ {
		wWeb := postJSON("/api/v1/auth/login", "203.0.113.201", "https://flow.waule.ai", map[string]string{
			"email": "normal@example.com", "password": "bad",
		})
		require.Equal(t, http.StatusForbidden, wWeb.Code)
	}
	require.True(t, ipBanSvc.IsIPBanned("203.0.113.201"))
	wWebBlocked := postJSON("/api/v1/auth/login", "203.0.113.201", "https://flow.waule.ai", map[string]string{
		"email": "normal@example.com", "password": "bad",
	})
	require.Equal(t, http.StatusForbidden, wWebBlocked.Code)
	require.Contains(t, wWebBlocked.Body.String(), "IP_BANNED")

	// 4. 通过客户端（含尚未带签名头的旧版客户端，无浏览器 Origin 头）登录失败 5 次绝不封禁 IP
	for i := 0; i < 5; i++ {
		wClient := postJSON("/api/v1/auth/login", "198.51.100.99", "", map[string]string{
			"email": "normal@example.com", "password": "wrong-password",
		})
		require.Equal(t, http.StatusUnauthorized, wClient.Code)
		require.False(t, ipBanSvc.IsIPBanned("198.51.100.99"))
	}
}
