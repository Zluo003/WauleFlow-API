//go:build unit

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type withdrawRequestsAdminRepoStub struct {
	service.AffiliateRepository

	listFilter service.AffiliateWithdrawRequestFilter
	listItems  []service.AffiliateWithdrawRequestRecord
	listTotal  int64

	markPaidCalled bool
	markPaidID     int64
	markPaidAdmin  int64
	markPaidNote   string
	markPaidRec    *service.AffiliateWithdrawRequestRecord
	markPaidErr    error

	rejectCalled bool
	rejectID     int64
	rejectAdmin  int64
	rejectNote   string
	rejectRec    *service.AffiliateWithdrawRequestRecord
	rejectErr    error
}

func (s *withdrawRequestsAdminRepoStub) ListAdminWithdrawRequests(_ context.Context, filter service.AffiliateWithdrawRequestFilter) ([]service.AffiliateWithdrawRequestRecord, int64, error) {
	s.listFilter = filter
	return s.listItems, s.listTotal, nil
}

func (s *withdrawRequestsAdminRepoStub) MarkWithdrawRequestPaid(_ context.Context, requestID, adminUserID int64, adminNote string) (*service.AffiliateWithdrawRequestRecord, error) {
	s.markPaidCalled = true
	s.markPaidID = requestID
	s.markPaidAdmin = adminUserID
	s.markPaidNote = adminNote
	return s.markPaidRec, s.markPaidErr
}

func (s *withdrawRequestsAdminRepoStub) RejectWithdrawRequest(_ context.Context, requestID, adminUserID int64, adminNote string) (*service.AffiliateWithdrawRequestRecord, error) {
	s.rejectCalled = true
	s.rejectID = requestID
	s.rejectAdmin = adminUserID
	s.rejectNote = adminNote
	return s.rejectRec, s.rejectErr
}

func setupAdminWithdrawRequestsRouter(repo *withdrawRequestsAdminRepoStub, adminUserID int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	if adminUserID > 0 {
		router.Use(func(c *gin.Context) {
			c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: adminUserID})
			c.Next()
		})
	}
	h := NewAffiliateHandler(service.NewAffiliateService(repo, nil, nil, nil), nil)
	router.GET("/api/v1/admin/affiliates/withdraw-requests", h.ListWithdrawRequests)
	router.POST("/api/v1/admin/affiliates/withdraw-requests/:id/mark-paid", h.MarkWithdrawRequestPaid)
	router.POST("/api/v1/admin/affiliates/withdraw-requests/:id/reject", h.RejectWithdrawRequest)
	return router
}

func TestAffiliateHandler_ListWithdrawRequests(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	repo := &withdrawRequestsAdminRepoStub{
		listTotal: 1,
		listItems: []service.AffiliateWithdrawRequestRecord{
			{
				ID:             12,
				UserID:         7,
				UserEmail:      "user@example.com",
				Username:       "alice",
				Channel:        "alipay",
				Amount:         120,
				AlipayAccount:  "13800138000",
				AlipayRealName: "张三",
				Status:         "pending",
				CreatedAt:      now,
				UpdatedAt:      now,
			},
		},
	}
	router := setupAdminWithdrawRequestsRouter(repo, 1)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/affiliates/withdraw-requests?page=2&page_size=15&status=pending&search=alice", nil)
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 2, repo.listFilter.Page)
	require.Equal(t, 15, repo.listFilter.PageSize)
	require.Equal(t, "pending", repo.listFilter.Status)
	require.Equal(t, "alice", repo.listFilter.Search)

	var resp withdrawQuotaResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	var page struct {
		Items []service.AffiliateWithdrawRequestRecord `json:"items"`
		Total int64                                    `json:"total"`
	}
	require.NoError(t, json.Unmarshal(resp.Data, &page))
	require.Equal(t, int64(1), page.Total)
	require.Len(t, page.Items, 1)
	require.Equal(t, "13800138000", page.Items[0].AlipayAccount)

	// 非法状态过滤返回 400
	badRec := httptest.NewRecorder()
	badReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/affiliates/withdraw-requests?status=invalid", nil)
	router.ServeHTTP(badRec, badReq)
	require.Equal(t, http.StatusBadRequest, badRec.Code)
}

func TestAffiliateHandler_MarkWithdrawRequestPaid(t *testing.T) {
	t.Run("requires admin auth", func(t *testing.T) {
		repo := &withdrawRequestsAdminRepoStub{}
		router := setupAdminWithdrawRequestsRouter(repo, 0)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/affiliates/withdraw-requests/12/mark-paid", nil)
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		require.False(t, repo.markPaidCalled)
	})

	t.Run("allows empty body and records admin id", func(t *testing.T) {
		ledgerID := int64(99)
		adminID := int64(5)
		repo := &withdrawRequestsAdminRepoStub{
			markPaidRec: &service.AffiliateWithdrawRequestRecord{
				ID:          12,
				Status:      "paid",
				ProcessedBy: &adminID,
				LedgerID:    &ledgerID,
			},
		}
		router := setupAdminWithdrawRequestsRouter(repo, 5)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/affiliates/withdraw-requests/12/mark-paid", nil)
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.True(t, repo.markPaidCalled)
		require.Equal(t, int64(12), repo.markPaidID)
		require.Equal(t, int64(5), repo.markPaidAdmin)
		require.Equal(t, "", repo.markPaidNote)
	})

	t.Run("already processed returns 409 AFFILIATE_WITHDRAW_ALREADY_PROCESSED", func(t *testing.T) {
		repo := &withdrawRequestsAdminRepoStub{markPaidErr: service.ErrAffiliateWithdrawAlreadyProcessed}
		router := setupAdminWithdrawRequestsRouter(repo, 5)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/affiliates/withdraw-requests/12/mark-paid",
			bytes.NewBufferString(`{"admin_note":"流水号 123"}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusConflict, rec.Code)
		var resp withdrawQuotaResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Equal(t, "AFFILIATE_WITHDRAW_ALREADY_PROCESSED", resp.Reason)
	})
}

func TestAffiliateHandler_RejectWithdrawRequest(t *testing.T) {
	t.Run("empty reject reason returns 400", func(t *testing.T) {
		repo := &withdrawRequestsAdminRepoStub{}
		router := setupAdminWithdrawRequestsRouter(repo, 5)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/affiliates/withdraw-requests/12/reject",
			bytes.NewBufferString(`{"admin_note":"   "}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusBadRequest, rec.Code)
		var resp withdrawQuotaResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Equal(t, "AFFILIATE_WITHDRAW_REJECT_REASON_REQUIRED", resp.Reason)
		require.False(t, repo.rejectCalled)
	})

	t.Run("valid reject reason updates status and records admin id", func(t *testing.T) {
		repo := &withdrawRequestsAdminRepoStub{
			rejectRec: &service.AffiliateWithdrawRequestRecord{
				ID:        12,
				Status:    "rejected",
				AdminNote: "实名不一致",
			},
		}
		router := setupAdminWithdrawRequestsRouter(repo, 5)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/affiliates/withdraw-requests/12/reject",
			bytes.NewBufferString(`{"admin_note":" 实名不一致 "}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.True(t, repo.rejectCalled)
		require.Equal(t, int64(12), repo.rejectID)
		require.Equal(t, int64(5), repo.rejectAdmin)
		require.Equal(t, "实名不一致", repo.rejectNote)
	})

	t.Run("not found returns 404", func(t *testing.T) {
		repo := &withdrawRequestsAdminRepoStub{rejectErr: service.ErrAffiliateWithdrawRequestNotFound}
		router := setupAdminWithdrawRequestsRouter(repo, 5)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/affiliates/withdraw-requests/999/reject",
			bytes.NewBufferString(`{"admin_note":"不存在"}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusNotFound, rec.Code)
		var resp withdrawQuotaResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Equal(t, "AFFILIATE_WITHDRAW_NOT_FOUND", resp.Reason)
	})
}

type adminAffiliateTeamReaderStub struct {
	membership *service.TeamActiveMembership
}

func (s *adminAffiliateTeamReaderStub) GetActiveMembershipByUserID(context.Context, int64) (*service.TeamActiveMembership, error) {
	return s.membership, nil
}

func TestAffiliateHandler_AdminUpdateAndResetAffCode_BlocksActiveTeamMember(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &withdrawRequestsAdminRepoStub{}
	svc := service.NewAffiliateService(repo, nil, nil, nil)
	svc.SetTeamAuthReader(&adminAffiliateTeamReaderStub{
		membership: &service.TeamActiveMembership{
			Status: service.TeamMemberStatusActive,
			Role:   service.TeamRoleMember,
		},
	})
	h := NewAffiliateHandler(svc, nil)
	router := gin.New()
	router.PUT("/api/v1/admin/affiliates/users/:user_id", h.UpdateUserSettings)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/affiliates/users/101", bytes.NewBufferString(`{"aff_code":"VIP2026"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusForbidden, rec.Code)
	var resp withdrawQuotaResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, "TEAM_MEMBER_AFFILIATE_DISABLED", resp.Reason)
}
