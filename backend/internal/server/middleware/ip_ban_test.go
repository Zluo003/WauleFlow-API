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

func TestIPBanGuard_BlocksHTTPAndAPIAndReleasesAfterUnban(t *testing.T) {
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
	r.GET("/health", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/v1/models", func(c *gin.Context) { c.String(http.StatusOK, "models") })

	// 1. 被封禁 IP 通过 X-Forwarded-For 访问直接 403 且带 Connection: close
	req1 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req1.RemoteAddr = "10.0.0.2:12345"
	req1.Header.Set("X-Forwarded-For", "203.0.113.88")
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	require.Equal(t, http.StatusForbidden, w1.Code)
	require.Equal(t, "close", w1.Header().Get("Connection"))
	require.Contains(t, w1.Body.String(), "IP_BANNED")

	// 2. 被封禁直连 IP 即使伪造 X-Forwarded-For 也照样被拦截
	req2 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req2.RemoteAddr = "203.0.113.88:54321"
	req2.Header.Set("X-Forwarded-For", "198.51.100.77")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	require.Equal(t, http.StatusForbidden, w2.Code)

	// 3. 正常 IP 与本地回环健康检查放行
	req3 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req3.RemoteAddr = "10.0.0.2:12345"
	req3.Header.Set("X-Forwarded-For", "198.51.100.77")
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	require.Equal(t, http.StatusOK, w3.Code)

	reqHealth := httptest.NewRequest(http.MethodGet, "/health", nil)
	reqHealth.RemoteAddr = "127.0.0.1:44444"
	wHealth := httptest.NewRecorder()
	r.ServeHTTP(wHealth, reqHealth)
	require.Equal(t, http.StatusOK, wHealth.Code)

	// 4. 取消封禁后立即放行
	_, err = ipBanSvc.UnbanByID(context.Background(), banned.ID)
	require.NoError(t, err)

	req4 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req4.RemoteAddr = "203.0.113.88:54321"
	w4 := httptest.NewRecorder()
	r.ServeHTTP(w4, req4)
	require.Equal(t, http.StatusOK, w4.Code)
}
