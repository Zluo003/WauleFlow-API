//go:build unit

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubAdminIPBanRepo struct {
	mu      sync.Mutex
	nextID  int64
	records map[string]service.IPBanRecord
}

func newStubAdminIPBanRepo() *stubAdminIPBanRepo {
	return &stubAdminIPBanRepo{nextID: 1, records: make(map[string]service.IPBanRecord)}
}

func (r *stubAdminIPBanRepo) List(_ context.Context, filter service.IPBanListFilter) ([]service.IPBanRecord, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]service.IPBanRecord, 0, len(r.records))
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	for _, rec := range r.records {
		if q != "" && !strings.Contains(strings.ToLower(rec.IPOrCIDR), q) {
			continue
		}
		out = append(out, rec)
	}
	return out, int64(len(out)), nil
}

func (r *stubAdminIPBanRepo) ListActive(_ context.Context, now time.Time) ([]service.IPBanRecord, error) {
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

func (r *stubAdminIPBanRepo) GetByID(_ context.Context, id int64) (*service.IPBanRecord, error) {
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

func (r *stubAdminIPBanRepo) GetActiveByIPOrCIDR(_ context.Context, ipOrCIDR string, _ time.Time) (*service.IPBanRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[ipOrCIDR]
	if !ok {
		return nil, nil
	}
	cp := rec
	return &cp, nil
}

func (r *stubAdminIPBanRepo) Upsert(_ context.Context, rec *service.IPBanRecord) (*service.IPBanRecord, error) {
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

func (r *stubAdminIPBanRepo) DeleteByID(_ context.Context, id int64) (*service.IPBanRecord, error) {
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

func (r *stubAdminIPBanRepo) DeleteByIPOrCIDR(_ context.Context, ipOrCIDR string) (*service.IPBanRecord, error) {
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

func TestIPBanHandler_CRUD_Check_And_SelfProtection(t *testing.T) {
	gin.SetMode(gin.TestMode)

	repo := newStubAdminIPBanRepo()
	svc := service.NewIPBanService(repo, nil, nil)
	defer svc.Stop()

	h := NewIPBanHandler(svc)
	r := gin.New()
	r.Use(middleware.SessionBindingContext(&config.Config{}))
	r.Use(func(c *gin.Context) {
		c.Set(middleware.ContextKeyAuthEmail, "admin@example.com")
		c.Next()
	})
	g := r.Group("/api/v1/admin/ip-bans")
	g.GET("", h.List)
	g.GET("/check", h.Check)
	g.POST("", h.Create)
	g.POST("/unban", h.UnbanByIP)
	g.DELETE("/:id", h.Delete)

	// 1. 禁止封禁自身 IP
	selfBody, _ := json.Marshal(map[string]any{"ip_or_cidr": "144.34.152.51", "reason": "oops"})
	reqSelf := httptest.NewRequest(http.MethodPost, "/api/v1/admin/ip-bans", bytes.NewReader(selfBody))
	reqSelf.Header.Set("Content-Type", "application/json")
	reqSelf.Header.Set("X-Forwarded-For", "144.34.152.51")
	wSelf := httptest.NewRecorder()
	r.ServeHTTP(wSelf, reqSelf)
	require.Equal(t, http.StatusBadRequest, wSelf.Code)
	require.Contains(t, wSelf.Body.String(), "IP_BAN_CANNOT_BAN_SELF")

	// 2. 正常封禁目标 IP
	createBody, _ := json.Marshal(map[string]any{
		"ip_or_cidr":          "203.0.113.66",
		"reason":              "异常请求",
		"source":              "audit_log",
		"source_audit_log_id": 123,
	})
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/admin/ip-bans", bytes.NewReader(createBody))
	reqCreate.Header.Set("Content-Type", "application/json")
	reqCreate.Header.Set("X-Forwarded-For", "144.34.152.51")
	wCreate := httptest.NewRecorder()
	r.ServeHTTP(wCreate, reqCreate)
	require.Equal(t, http.StatusOK, wCreate.Code)

	var createResp struct {
		Data service.IPBanRecord `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wCreate.Body.Bytes(), &createResp))
	require.Equal(t, "203.0.113.66", createResp.Data.IPOrCIDR)
	require.Equal(t, "admin@example.com", createResp.Data.BannedByEmail)
	require.Greater(t, createResp.Data.ID, int64(0))

	// 3. Check 查询已封禁状态
	reqCheck := httptest.NewRequest(http.MethodGet, "/api/v1/admin/ip-bans/check?ip=203.0.113.66", nil)
	reqCheck.Header.Set("X-Forwarded-For", "144.34.152.51")
	wCheck := httptest.NewRecorder()
	r.ServeHTTP(wCheck, reqCheck)
	require.Equal(t, http.StatusOK, wCheck.Code)
	require.Contains(t, wCheck.Body.String(), `"banned":true`)

	// 4. List 分页查询
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/admin/ip-bans?q=203.0.113", nil)
	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, reqList)
	require.Equal(t, http.StatusOK, wList.Code)
	require.Contains(t, wList.Body.String(), `"203.0.113.66"`)

	// 5. Delete 取消封禁
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/ip-bans/"+strconv.FormatInt(createResp.Data.ID, 10), nil)
	wDel := httptest.NewRecorder()
	r.ServeHTTP(wDel, reqDel)
	require.Equal(t, http.StatusOK, wDel.Code)
	require.False(t, svc.IsIPBanned("203.0.113.66"))
}
