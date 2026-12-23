package middleware

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type memoryClientAttestationCache struct {
	mu         sync.Mutex
	challenges map[string]string
	codeCounts map[string]int
}

func newMemoryClientAttestationCache() *memoryClientAttestationCache {
	return &memoryClientAttestationCache{
		challenges: make(map[string]string),
		codeCounts: make(map[string]int),
	}
}

func (c *memoryClientAttestationCache) SaveChallenge(_ context.Context, nonce, payload string, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.challenges[nonce] = payload
	return nil
}

func (c *memoryClientAttestationCache) ConsumeChallenge(_ context.Context, nonce string) (string, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.challenges[nonce]
	if ok {
		delete(c.challenges, nonce)
	}
	return v, ok, nil
}

func (c *memoryClientAttestationCache) AllowDeviceVerifyCode(_ context.Context, deviceID string, limit int) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.codeCounts[deviceID] >= limit {
		return false, nil
	}
	c.codeCounts[deviceID]++
	return true, nil
}

type clientAuthSettingRepoStub struct {
	values map[string]string
}

func (r *clientAuthSettingRepoStub) Get(_ context.Context, key string) (*service.Setting, error) {
	v, ok := r.values[key]
	if !ok {
		return nil, service.ErrSettingNotFound
	}
	return &service.Setting{Key: key, Value: v}, nil
}

func (r *clientAuthSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	v, ok := r.values[key]
	if !ok {
		return "", service.ErrSettingNotFound
	}
	return v, nil
}

func (r *clientAuthSettingRepoStub) Set(_ context.Context, key, value string) error {
	r.values[key] = value
	return nil
}

func (r *clientAuthSettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (r *clientAuthSettingRepoStub) SetMultiple(_ context.Context, settings map[string]string) error {
	for k, v := range settings {
		r.values[k] = v
	}
	return nil
}

func (r *clientAuthSettingRepoStub) GetAll(_ context.Context) (map[string]string, error) {
	out := make(map[string]string, len(r.values))
	for k, v := range r.values {
		out[k] = v
	}
	return out, nil
}

func (r *clientAuthSettingRepoStub) Delete(_ context.Context, key string) error {
	delete(r.values, key)
	return nil
}

func signTestClientRequest(t *testing.T, cache service.ClientAttestationCache, method, path, deviceID, version string, body []byte) *http.Request {
	t.Helper()
	nonce, _, _, err := service.IssueClientAuthChallenge(context.Background(), cache, service.WauleFlowDesktopClientID, deviceID)
	require.NoError(t, err)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	secret, ok := service.ResolveClientAttestationSecret(service.WauleFlowDefaultClientKeyID)
	require.True(t, ok)
	sig := service.ComputeClientAttestationSignature(secret, method, path, ts, nonce, deviceID, version, body)

	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(service.HeaderWauleFlowClient, service.WauleFlowDesktopClientID)
	req.Header.Set(service.HeaderWauleFlowVersion, version)
	req.Header.Set(service.HeaderWauleFlowKeyID, service.WauleFlowDefaultClientKeyID)
	req.Header.Set(service.HeaderWauleFlowDevice, deviceID)
	req.Header.Set(service.HeaderWauleFlowTs, ts)
	req.Header.Set(service.HeaderWauleFlowNonce, nonce)
	req.Header.Set(service.HeaderWauleFlowSig, sig)
	return req
}

func TestClientAuthGuardEnforcesRegistrationAndProtectsLegacyLogin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cache := newMemoryClientAttestationCache()
	repo := &clientAuthSettingRepoStub{values: map[string]string{}}
	settingSvc := service.NewSettingService(repo, nil)

	r := gin.New()
	var capturedIdentity *service.VerifiedClientIdentity
	r.POST("/api/v1/auth/register", ClientAuthGuard(settingSvc, cache, ClientAuthScopeRegister), func(c *gin.Context) {
		id, _ := service.VerifiedClientIdentityFromContext(c.Request.Context())
		capturedIdentity = id
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.POST("/api/v1/auth/send-verify-code", ClientAuthGuard(settingSvc, cache, ClientAuthScopeDynamicVerifyCode), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.POST("/api/v1/auth/login", ClientAuthGuard(settingSvc, cache, ClientAuthScopeLoginReset), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	deviceID := strings.Repeat("a", 64)

	// 1. 默认未签名注册被拦截（403）
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"a@qq.com"}`))
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Contains(t, w.Body.String(), "CLIENT_AUTH_REQUIRED")

	// 2. 发送注册验证码未签名被拦截（403），而重置密码验证码在过渡期允许旧客户端（无 Origin）通过
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/send-verify-code", strings.NewReader(`{"email":"a@qq.com","scene":"register"}`))
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/send-verify-code", strings.NewReader(`{"email":"a@qq.com","scene":"reset_password"}`))
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	// 3. 网页带 Origin 调普通登录直接 403；存量旧客户端无 Origin 过渡期放行
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"a@qq.com"}`))
	req.Header.Set("Origin", "https://flow.waule.ai")
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Contains(t, w.Body.String(), "WEB_AUTH_DISABLED")

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"a@qq.com"}`))
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	// 4. 后台开启强制登录签名后，旧客户端无签名登录也被 403 拦截
	repo.values[service.SettingKeyClientAuthRequireForLoginReset] = "true"
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"a@qq.com"}`))
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)

	// 5. 合法客户端动态签名通过并注入 VerifiedClientIdentity；重放同一 nonce 被拒绝
	body := []byte(`{"email":"ok@qq.com"}`)
	signedReq := signTestClientRequest(t, cache, http.MethodPost, "/api/v1/auth/register", deviceID, "0.1.18", body)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, signedReq)
	require.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, capturedIdentity)
	require.Equal(t, deviceID, capturedIdentity.DeviceID)
	require.Equal(t, "0.1.18", capturedIdentity.ClientVersion)

	replayReq := signedReq.Clone(context.Background())
	replayReq.Body = http.NoBody
	replayReq = httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(body))
	replayReq.Header = signedReq.Header.Clone()
	w = httptest.NewRecorder()
	r.ServeHTTP(w, replayReq)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Contains(t, w.Body.String(), "CLIENT_AUTH_INVALID")

	// 6. 低于最低允许版本号被拒绝（403 CLIENT_VERSION_TOO_OLD）
	repo.values[service.SettingKeyClientAuthMinVersion] = "0.1.19"
	oldVerReq := signTestClientRequest(t, cache, http.MethodPost, "/api/v1/auth/register", deviceID, "0.1.18", body)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, oldVerReq)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Contains(t, w.Body.String(), "CLIENT_VERSION_TOO_OLD")
}
