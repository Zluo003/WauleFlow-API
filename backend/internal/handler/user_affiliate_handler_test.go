//go:build unit

package handler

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

type userAffiliateRepoStub struct {
	service.AffiliateRepository

	ensureCalled bool
	summary      *service.AffiliateSummary
	invitees     []service.AffiliateInvitee
	pendingQuota float64

	transferCalled bool
	transferAmount *float64
	transferResult *service.AffiliateTransferResult
	transferErr    error

	rebateItems []service.UserAffiliateRebateItem
	rebateTotal int64
	rebatePage  int
	rebateSize  int

	withdrawalItems []service.UserAffiliateWithdrawalItem
	withdrawalTotal int64
	withdrawalPage  int
	withdrawalSize  int

	createReqCalled bool
	createReqAmount float64
	createReqAcct   string
	createReqName   string
	createReqResult *service.AffiliateWithdrawRequestResult
	createReqErr    error
}

func (r *userAffiliateRepoStub) ThawFrozenQuota(context.Context, int64) (float64, error) {
	return 0, nil
}

func (r *userAffiliateRepoStub) EnsureUserAffiliate(_ context.Context, userID int64) (*service.AffiliateSummary, error) {
	r.ensureCalled = true
	if r.summary != nil {
		cp := *r.summary
		return &cp, nil
	}
	return &service.AffiliateSummary{UserID: userID, AffCode: "MYCODE01"}, nil
}

func (r *userAffiliateRepoStub) ListInvitees(context.Context, int64, int) ([]service.AffiliateInvitee, error) {
	return r.invitees, nil
}

func (r *userAffiliateRepoStub) GetPendingWithdrawQuota(context.Context, int64) (float64, error) {
	return r.pendingQuota, nil
}

func (r *userAffiliateRepoStub) TransferQuotaToBalanceAmount(_ context.Context, _ int64, amount *float64) (*service.AffiliateTransferResult, error) {
	r.transferCalled = true
	if amount != nil {
		v := *amount
		r.transferAmount = &v
	} else {
		r.transferAmount = nil
	}
	return r.transferResult, r.transferErr
}

func (r *userAffiliateRepoStub) ListUserRebateRecords(_ context.Context, _ int64, page, pageSize int) ([]service.UserAffiliateRebateItem, int64, error) {
	r.rebatePage = page
	r.rebateSize = pageSize
	return r.rebateItems, r.rebateTotal, nil
}

func (r *userAffiliateRepoStub) ListUserWithdrawalRecords(_ context.Context, _ int64, page, pageSize int) ([]service.UserAffiliateWithdrawalItem, int64, error) {
	r.withdrawalPage = page
	r.withdrawalSize = pageSize
	return r.withdrawalItems, r.withdrawalTotal, nil
}

func (r *userAffiliateRepoStub) CreateWithdrawRequest(_ context.Context, _ int64, amount float64, alipayAccount, alipayRealName string) (*service.AffiliateWithdrawRequestResult, error) {
	r.createReqCalled = true
	r.createReqAmount = amount
	r.createReqAcct = alipayAccount
	r.createReqName = alipayRealName
	return r.createReqResult, r.createReqErr
}

type userAffiliateTeamReaderStub struct {
	membership *service.TeamActiveMembership
}

func (s *userAffiliateTeamReaderStub) GetActiveMembershipByUserID(context.Context, int64) (*service.TeamActiveMembership, error) {
	return s.membership, nil
}

type userAffiliateEnvelope struct {
	Code    int             `json:"code"`
	Reason  string          `json:"reason"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func setupUserAffiliateRouter(affSvc *service.AffiliateService, userID int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if userID > 0 {
		r.Use(func(c *gin.Context) {
			c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
			c.Next()
		})
	}
	h := NewUserHandler(nil, nil, nil, nil, affSvc, nil)
	r.GET("/api/v1/user/aff", h.GetAffiliate)
	r.POST("/api/v1/user/aff/transfer", h.TransferAffiliateQuota)
	r.GET("/api/v1/user/aff/rebates", h.ListAffiliateRebates)
	r.GET("/api/v1/user/aff/withdrawals", h.ListAffiliateWithdrawals)
	r.POST("/api/v1/user/aff/withdraw-requests", h.CreateAffiliateWithdrawRequest)
	return r
}

func TestUserHandler_GetAffiliate_ReturnsExtendedFields(t *testing.T) {
	repo := &userAffiliateRepoStub{
		summary: &service.AffiliateSummary{
			UserID:          42,
			AffCode:         "INVITE42",
			AffCount:        3,
			AffQuota:        120,
			AffFrozenQuota:  30,
			AffHistoryQuota: 250,
		},
		pendingQuota: 100,
	}
	affSvc := service.NewAffiliateService(repo, nil, nil, nil)
	router := setupUserAffiliateRouter(affSvc, 42)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/user/aff", nil)
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var env userAffiliateEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
	require.Equal(t, 0, env.Code)

	var detail service.AffiliateDetail
	require.NoError(t, json.Unmarshal(env.Data, &detail))
	require.Equal(t, int64(42), detail.UserID)
	require.Equal(t, "INVITE42", detail.AffCode)
	require.InDelta(t, 100.0, detail.AlipayMinWithdrawAmount, 1e-9)
	require.InDelta(t, 100.0, detail.PendingWithdrawQuota, 1e-9)
}

func TestUserHandler_TransferAffiliateQuota_EmptyFullAndPartial(t *testing.T) {
	t.Run("empty body triggers full transfer", func(t *testing.T) {
		repo := &userAffiliateRepoStub{
			transferResult: &service.AffiliateTransferResult{
				TransferredQuota: 66.5,
				Balance:          166.5,
				RemainingQuota:   0,
			},
		}
		router := setupUserAffiliateRouter(service.NewAffiliateService(repo, nil, nil, nil), 42)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/aff/transfer", nil)
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.True(t, repo.transferCalled)
		require.Nil(t, repo.transferAmount)

		var env userAffiliateEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		var data service.AffiliateTransferResult
		require.NoError(t, json.Unmarshal(env.Data, &data))
		require.InDelta(t, 66.5, data.TransferredQuota, 1e-9)
		require.InDelta(t, 166.5, data.Balance, 1e-9)
		require.InDelta(t, 0, data.RemainingQuota, 1e-9)
	})

	t.Run("empty json object triggers full transfer", func(t *testing.T) {
		repo := &userAffiliateRepoStub{
			transferResult: &service.AffiliateTransferResult{
				TransferredQuota: 20,
				Balance:          20,
				RemainingQuota:   0,
			},
		}
		router := setupUserAffiliateRouter(service.NewAffiliateService(repo, nil, nil, nil), 42)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/aff/transfer", bytes.NewBufferString(`{}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.True(t, repo.transferCalled)
		require.Nil(t, repo.transferAmount)
	})

	t.Run("specified amount triggers partial transfer", func(t *testing.T) {
		repo := &userAffiliateRepoStub{
			transferResult: &service.AffiliateTransferResult{
				TransferredQuota: 35.5,
				Balance:          135.5,
				RemainingQuota:   64.5,
			},
		}
		router := setupUserAffiliateRouter(service.NewAffiliateService(repo, nil, nil, nil), 42)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/aff/transfer", bytes.NewBufferString(`{"amount":35.5}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.NotNil(t, repo.transferAmount)
		require.InDelta(t, 35.5, *repo.transferAmount, 1e-9)
	})

	t.Run("team member gets 403 TEAM_MEMBER_AFFILIATE_DISABLED", func(t *testing.T) {
		repo := &userAffiliateRepoStub{}
		affSvc := service.NewAffiliateService(repo, nil, nil, nil)
		affSvc.SetTeamAuthReader(&userAffiliateTeamReaderStub{
			membership: &service.TeamActiveMembership{
				Status: service.TeamMemberStatusActive,
				Role:   service.TeamRoleMember,
			},
		})
		router := setupUserAffiliateRouter(affSvc, 42)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/aff/transfer", bytes.NewBufferString(`{"amount":10}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusForbidden, rec.Code)
		var env userAffiliateEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.Equal(t, "TEAM_MEMBER_AFFILIATE_DISABLED", env.Reason)
	})
}

func TestUserHandler_ListAffiliateRebatesAndWithdrawals(t *testing.T) {
	future := time.Now().Add(48 * time.Hour)
	now := time.Now()
	repo := &userAffiliateRepoStub{
		rebateTotal: 1,
		rebateItems: []service.UserAffiliateRebateItem{
			{
				ID:           101,
				InviteeEmail: "member@example.com",
				RebateAmount: 18.5,
				FrozenUntil:  &future,
				CreatedAt:    now,
			},
		},
		withdrawalTotal: 2,
		withdrawalItems: []service.UserAffiliateWithdrawalItem{
			{
				ID:             201,
				RecordType:     service.AffiliateWithdrawRecordTypeAlipay,
				Channel:        service.AffiliateWithdrawChannelAlipay,
				Amount:         120,
				AlipayAccount:  "13800138000",
				AlipayRealName: "张三",
				Status:         service.AffiliateWithdrawStatusPending,
				CreatedAt:      now,
			},
			{
				ID:          202,
				RecordType:  service.AffiliateWithdrawRecordTypeBalance,
				Channel:     "balance",
				Amount:      50,
				Status:      service.AffiliateWithdrawStatusCompleted,
				ProcessedAt: &now,
				CreatedAt:   now,
			},
		},
	}
	router := setupUserAffiliateRouter(service.NewAffiliateService(repo, nil, nil, nil), 42)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/user/aff/rebates?page=2&page_size=10", nil)
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 2, repo.rebatePage)
	require.Equal(t, 10, repo.rebateSize)

	var rebEnv userAffiliateEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &rebEnv))
	var rebPage struct {
		Items []service.UserAffiliateRebateItem `json:"items"`
		Total int64                             `json:"total"`
	}
	require.NoError(t, json.Unmarshal(rebEnv.Data, &rebPage))
	require.Equal(t, int64(1), rebPage.Total)
	require.Len(t, rebPage.Items, 1)
	require.Equal(t, "m***@e***.com", rebPage.Items[0].InviteeEmail)
	require.Equal(t, "frozen", rebPage.Items[0].Status)

	wRec := httptest.NewRecorder()
	wReq := httptest.NewRequest(http.MethodGet, "/api/v1/user/aff/withdrawals?page=1&page_size=20", nil)
	router.ServeHTTP(wRec, wReq)
	require.Equal(t, http.StatusOK, wRec.Code)
	var wEnv userAffiliateEnvelope
	require.NoError(t, json.Unmarshal(wRec.Body.Bytes(), &wEnv))
	var wPage struct {
		Items []service.UserAffiliateWithdrawalItem `json:"items"`
		Total int64                                 `json:"total"`
	}
	require.NoError(t, json.Unmarshal(wEnv.Data, &wPage))
	require.Equal(t, int64(2), wPage.Total)
	require.Equal(t, 1, repo.withdrawalPage)
	require.Equal(t, 20, repo.withdrawalSize)
	require.Len(t, wPage.Items, 2)
	require.Equal(t, "alipay_withdraw", wPage.Items[0].RecordType)
	require.Equal(t, "balance_transfer", wPage.Items[1].RecordType)
}

func TestUserHandler_CreateAffiliateWithdrawRequest(t *testing.T) {
	t.Run("below 100 returns 400 AFFILIATE_ALIPAY_MIN_AMOUNT", func(t *testing.T) {
		repo := &userAffiliateRepoStub{}
		router := setupUserAffiliateRouter(service.NewAffiliateService(repo, nil, nil, nil), 42)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/aff/withdraw-requests",
			bytes.NewBufferString(`{"amount":99.99,"alipay_account":"13800138000","alipay_real_name":"张三"}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusBadRequest, rec.Code)
		var env userAffiliateEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.Equal(t, "AFFILIATE_ALIPAY_MIN_AMOUNT", env.Reason)
		require.False(t, repo.createReqCalled)
	})

	t.Run("insufficient quota returns 400 AFFILIATE_QUOTA_INSUFFICIENT", func(t *testing.T) {
		repo := &userAffiliateRepoStub{createReqErr: service.ErrAffiliateQuotaInsufficient}
		router := setupUserAffiliateRouter(service.NewAffiliateService(repo, nil, nil, nil), 42)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/aff/withdraw-requests",
			bytes.NewBufferString(`{"amount":200,"alipay_account":"13800138000","alipay_real_name":"张三"}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusBadRequest, rec.Code)
		var env userAffiliateEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.Equal(t, "AFFILIATE_QUOTA_INSUFFICIENT", env.Reason)
	})

	t.Run("valid request succeeds and returns flat result with quotas", func(t *testing.T) {
		now := time.Now().UTC().Truncate(time.Second)
		repo := &userAffiliateRepoStub{
			createReqResult: &service.AffiliateWithdrawRequestResult{
				ID:                   88,
				UserID:               42,
				Channel:              "alipay",
				Amount:               150,
				AlipayAccount:        "user@alipay.com",
				AlipayRealName:       "李四",
				Status:               "pending",
				CreatedAt:            now,
				UpdatedAt:            now,
				RemainingQuota:       50,
				PendingWithdrawQuota: 150,
			},
		}
		router := setupUserAffiliateRouter(service.NewAffiliateService(repo, nil, nil, nil), 42)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/aff/withdraw-requests",
			bytes.NewBufferString(`{"amount":150,"alipay_account":" user@alipay.com ","alipay_real_name":" 李四 "}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		var env userAffiliateEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		var data service.AffiliateWithdrawRequestResult
		require.NoError(t, json.Unmarshal(env.Data, &data))
		require.Equal(t, int64(88), data.ID)
		require.InDelta(t, 150.0, data.Amount, 1e-9)
		require.InDelta(t, 50.0, data.RemainingQuota, 1e-9)
		require.InDelta(t, 150.0, data.PendingWithdrawQuota, 1e-9)
		require.Equal(t, "user@alipay.com", repo.createReqAcct)
		require.Equal(t, "李四", repo.createReqName)
		require.InDelta(t, 150.0, repo.createReqAmount, 1e-9)
	})
}

func TestUserHandler_AffiliateTeamRoleAccessMatrix(t *testing.T) {
	endpoints := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/user/aff", ""},
		{http.MethodGet, "/api/v1/user/aff/rebates?page=1&page_size=20", ""},
		{http.MethodGet, "/api/v1/user/aff/withdrawals?page=1&page_size=20", ""},
		{http.MethodPost, "/api/v1/user/aff/transfer", `{}`},
		{http.MethodPost, "/api/v1/user/aff/withdraw-requests", `{"amount":100,"alipay_account":"13800138000","alipay_real_name":"张三"}`},
	}

	t.Run("team member gets 403 TEAM_MEMBER_AFFILIATE_DISABLED on all 5 endpoints without ensuring affiliate record", func(t *testing.T) {
		repo := &userAffiliateRepoStub{}
		affSvc := service.NewAffiliateService(repo, nil, nil, nil)
		affSvc.SetTeamAuthReader(&userAffiliateTeamReaderStub{
			membership: &service.TeamActiveMembership{
				Status: service.TeamMemberStatusActive,
				Role:   service.TeamRoleMember,
			},
		})
		router := setupUserAffiliateRouter(affSvc, 101)

		for _, ep := range endpoints {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(ep.method, ep.path, bytes.NewBufferString(ep.body))
			if ep.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusForbidden, rec.Code, "%s %s", ep.method, ep.path)
			var env userAffiliateEnvelope
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
			require.Equal(t, "TEAM_MEMBER_AFFILIATE_DISABLED", env.Reason, "%s %s", ep.method, ep.path)
		}
		require.False(t, repo.ensureCalled)
		require.False(t, repo.transferCalled)
		require.False(t, repo.createReqCalled)
	})

	t.Run("team owner succeeds on all 5 endpoints", func(t *testing.T) {
		repo := &userAffiliateRepoStub{
			summary:        &service.AffiliateSummary{UserID: 201, AffCode: "OWNER201", AffQuota: 200},
			transferResult: &service.AffiliateTransferResult{TransferredQuota: 100, Balance: 100, RemainingQuota: 100},
			createReqResult: &service.AffiliateWithdrawRequestResult{
				ID: 1, UserID: 201, Channel: "alipay", Amount: 100, Status: "pending", RemainingQuota: 100, PendingWithdrawQuota: 100,
			},
		}
		affSvc := service.NewAffiliateService(repo, nil, nil, nil)
		affSvc.SetTeamAuthReader(&userAffiliateTeamReaderStub{
			membership: &service.TeamActiveMembership{
				Status: service.TeamMemberStatusActive,
				Role:   service.TeamRoleOwner,
			},
		})
		router := setupUserAffiliateRouter(affSvc, 201)

		for _, ep := range endpoints {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(ep.method, ep.path, bytes.NewBufferString(ep.body))
			if ep.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, "%s %s", ep.method, ep.path)
		}
		require.True(t, repo.ensureCalled)
		require.True(t, repo.transferCalled)
		require.True(t, repo.createReqCalled)
	})
}
