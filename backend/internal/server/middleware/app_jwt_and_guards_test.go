//go:build unit

package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubAppJWTUserRepo struct {
	service.UserRepository
	users map[int64]*service.User
}

func (r *stubAppJWTUserRepo) GetByID(_ context.Context, id int64) (*service.User, error) {
	u, ok := r.users[id]
	if !ok || u == nil {
		return nil, service.ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

type stubAppManagedKeyRepo struct {
	service.APIKeyRepository
	byKey         map[string]*service.APIKey
	managedByUser map[int64]*service.APIKey
	createCalls   int
}

func (r *stubAppManagedKeyRepo) GetByKey(_ context.Context, key string) (*service.APIKey, error) {
	k, ok := r.byKey[key]
	if !ok || k == nil {
		return nil, service.ErrAPIKeyNotFound
	}
	cp := *k
	return &cp, nil
}

func (r *stubAppManagedKeyRepo) GetByKeyForAuth(ctx context.Context, key string) (*service.APIKey, error) {
	return r.GetByKey(ctx, key)
}

func (r *stubAppManagedKeyRepo) GetOrCreateAppManaged(_ context.Context, userID int64, groupID *int64, generatedKey, name string) (*service.APIKey, error) {
	r.createCalls++
	if existing, ok := r.managedByUser[userID]; ok && existing != nil {
		cp := *existing
		return &cp, nil
	}
	k := &service.APIKey{
		ID:      9000 + userID,
		UserID:  userID,
		Key:     generatedKey,
		Name:    name,
		Kind:    service.APIKeyKindAppManaged,
		GroupID: groupID,
		Status:  service.StatusActive,
	}
	if r.managedByUser == nil {
		r.managedByUser = map[int64]*service.APIKey{}
	}
	r.managedByUser[userID] = k
	cp := *k
	return &cp, nil
}

func (r *stubAppManagedKeyRepo) UpdateLastUsed(context.Context, int64, time.Time) error {
	return nil
}

type stubTeamActiveReader struct {
	byUser map[int64]*service.TeamActiveMembership
}

func (r *stubTeamActiveReader) GetActiveMembershipByUserID(_ context.Context, userID int64) (*service.TeamActiveMembership, error) {
	m := r.byUser[userID]
	if m == nil {
		return nil, nil
	}
	cp := *m
	return &cp, nil
}

func newTestAppJWTMiddlewareStack(
	t *testing.T,
	users map[int64]*service.User,
	keyRepo *stubAppManagedKeyRepo,
	teamReader service.TeamActiveMemberReader,
) (gin.HandlerFunc, *service.AuthService) {
	t.Helper()
	cfg := &config.Config{
		RunMode: config.RunModeStandard,
		JWT: config.JWTConfig{
			Secret:     "unit-test-app-jwt-secret-key-0123456789abcdef",
			ExpireHour: 24,
		},
	}
	userRepo := &stubAppJWTUserRepo{users: users}
	authSvc := service.NewAuthService(nil, userRepo, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	apiKeySvc := service.NewAPIKeyService(keyRepo, userRepo, nil, nil, nil, nil, cfg)
	apiKeySvc.SetAppJWTAuthDeps(authSvc, teamReader)
	return gin.HandlerFunc(NewAPIKeyAuthMiddleware(apiKeySvc, nil, cfg)), authSvc
}

func TestAPIKeyAuth_AppJWT_BypassesAPIKeyLengthLimitAndInjectsLedgerContext(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 构造较长邮箱确保签出的 JWT > 256 字节，验证方案 C 在 256B/128B 长度截断之前识别 JWT
	longEmail := "alice." + strings.Repeat("verylongtenantprefix", 6) + "@example.com"
	user := &service.User{
		ID:           101,
		Email:        longEmail,
		Role:         service.RoleUser,
		Status:       service.StatusActive,
		Balance:      25.0,
		Concurrency:  4,
		PasswordHash: "hashed-pw",
	}
	keyRepo := &stubAppManagedKeyRepo{}
	mw, authSvc := newTestAppJWTMiddlewareStack(t, map[int64]*service.User{user.ID: user}, keyRepo, nil)

	jwtToken, err := authSvc.GenerateToken(context.Background(), user)
	require.NoError(t, err)
	require.Greater(t, len(jwtToken), service.MaxAPIKeyCredentialBytes)
	require.Greater(t, len("Bearer "+jwtToken), maxAPIKeyAuthorizationHeaderBytes)

	for _, tc := range []struct {
		name   string
		header string
		value  string
	}{
		{name: "Authorization Bearer", header: "Authorization", value: "Bearer " + jwtToken},
		{name: "x-api-key compatible", header: "x-api-key", value: jwtToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotAPIKey *service.APIKey
			var gotLedger service.BillingLedgerContext
			var hasLedger bool
			var gotSubject AuthSubject
			var hasSubject bool

			r := gin.New()
			r.Use(mw)
			r.POST("/v1/chat/completions", func(c *gin.Context) {
				gotAPIKey, _ = GetAPIKeyFromContext(c)
				gotSubject, hasSubject = GetAuthSubjectFromContext(c)
				gotLedger, hasLedger = service.BillingLedgerContextFromContext(c.Request.Context())
				c.Status(http.StatusOK)
			})

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			req.Header.Set(tc.header, tc.value)
			r.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.NotNil(t, gotAPIKey)
			require.Equal(t, service.APIKeyKindAppManaged, gotAPIKey.Kind)
			require.True(t, hasSubject)
			require.Equal(t, user.ID, gotSubject.UserID)
			require.True(t, hasLedger)
			require.Equal(t, service.BillingLedgerScopePersonal, gotLedger.Scope)
			require.Equal(t, user.ID, gotLedger.MemberUserID)
		})
	}
}

func TestAPIKeyAuth_RejectsAppManagedKeyOnTraditionalPath(t *testing.T) {
	gin.SetMode(gin.TestMode)

	user := &service.User{
		ID:      102,
		Email:   "bob@example.com",
		Role:    service.RoleUser,
		Status:  service.StatusActive,
		Balance: 50,
	}
	keyRepo := &stubAppManagedKeyRepo{
		byKey: map[string]*service.APIKey{
			"appm-leaked-internal-key": {
				ID:     77,
				UserID: user.ID,
				Key:    "appm-leaked-internal-key",
				Kind:   service.APIKeyKindAppManaged,
				Status: service.StatusActive,
				User:   user,
			},
		},
	}
	mw, _ := newTestAppJWTMiddlewareStack(t, map[int64]*service.User{user.ID: user}, keyRepo, nil)

	r := gin.New()
	r.Use(mw)
	r.POST("/v1/chat/completions", func(c *gin.Context) { c.Status(http.StatusOK) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer appm-leaked-internal-key")
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Contains(t, w.Body.String(), "INVALID_API_KEY")
}

func TestAPIKeyAuth_SkipBillingExemptsCatalogQuoteTasksAndCancelAtZeroBalance(t *testing.T) {
	gin.SetMode(gin.TestMode)

	zeroUser := &service.User{
		ID:           103,
		Email:        "zero@example.com",
		Role:         service.RoleUser,
		Status:       service.StatusActive,
		Balance:      0,
		PasswordHash: "pw",
	}
	keyRepo := &stubAppManagedKeyRepo{}
	mw, authSvc := newTestAppJWTMiddlewareStack(t, map[int64]*service.User{zeroUser.ID: zeroUser}, keyRepo, nil)

	jwtToken, err := authSvc.GenerateToken(context.Background(), zeroUser)
	require.NoError(t, err)

	r := gin.New()
	r.Use(mw)
	okHandler := func(c *gin.Context) { c.Status(http.StatusOK) }
	r.GET("/v1/models", okHandler)
	r.GET("/v1/app/catalog", okHandler)
	r.POST("/v1/media/quote", okHandler)
	r.GET("/v1/media/tasks", okHandler)
	r.GET("/v1/media/tasks/:task_id", okHandler)
	r.POST("/v1/media/tasks/:task_id/cancel", okHandler)
	r.POST("/v1/media/tasks", okHandler)
	r.GET("/v1/images/models", okHandler)
	r.GET("/images/models", okHandler)
	r.POST("/v1/images/quote", okHandler)
	r.POST("/images/quote", okHandler)
	r.GET("/v1/images/tasks", okHandler)
	r.GET("/images/tasks", okHandler)
	r.GET("/v1/images/tasks/:task_id", okHandler)
	r.GET("/images/tasks/:task_id", okHandler)
	r.GET("/v1/images/tasks/:task_id/content", okHandler)
	r.GET("/v1/images/:task_id/content", okHandler)
	r.GET("/images/:task_id/content", okHandler)
	r.POST("/v1/images/tasks/:task_id/cancel", okHandler)
	r.POST("/images/tasks/:task_id/cancel", okHandler)
	r.DELETE("/v1/images/tasks/:task_id", okHandler)
	r.DELETE("/images/tasks/:task_id", okHandler)
	r.POST("/v1/images/tasks", okHandler)
	r.POST("/v1/images/generations", okHandler)
	r.GET("/v1/images/batches/:id/content", okHandler)
	r.POST("/v1/chat/completions", okHandler)

	exemptCases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/v1/models"},
		{http.MethodGet, "/v1/app/catalog"},
		{http.MethodPost, "/v1/media/quote"},
		{http.MethodGet, "/v1/media/tasks"},
		{http.MethodGet, "/v1/media/tasks/tsk_123"},
		{http.MethodPost, "/v1/media/tasks/tsk_123/cancel"},
		{http.MethodGet, "/v1/images/models"},
		{http.MethodGet, "/images/models"},
		{http.MethodPost, "/v1/images/quote"},
		{http.MethodPost, "/images/quote"},
		{http.MethodGet, "/v1/images/tasks"},
		{http.MethodGet, "/images/tasks"},
		{http.MethodGet, "/v1/images/tasks/med_123"},
		{http.MethodGet, "/images/tasks/med_123"},
		{http.MethodGet, "/v1/images/tasks/med_123/content"},
		{http.MethodGet, "/v1/images/med_123/content"},
		{http.MethodGet, "/images/med_123/content"},
		{http.MethodPost, "/v1/images/tasks/med_123/cancel"},
		{http.MethodPost, "/images/tasks/med_123/cancel"},
		{http.MethodDelete, "/v1/images/tasks/med_123"},
		{http.MethodDelete, "/images/tasks/med_123"},
	}
	for _, tc := range exemptCases {
		t.Run("exempt "+tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+jwtToken)
			r.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		})
	}

	blockedCases := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/v1/chat/completions"},
		{http.MethodPost, "/v1/media/tasks"},
		{http.MethodPost, "/v1/images/tasks"},
		{http.MethodPost, "/v1/images/generations"},
		{http.MethodPost, "/v1/audio/tasks"},
		{http.MethodPost, "/v1/audio/generations"},
		{http.MethodGet, "/v1/images/batches/123/content"},
	}
	for _, tc := range blockedCases {
		t.Run("billable endpoint still blocked at zero balance "+tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+jwtToken)
			r.ServeHTTP(w, req)
			require.Equal(t, http.StatusForbidden, w.Code)
			require.Contains(t, w.Body.String(), "INSUFFICIENT_BALANCE")
		})
	}
	require.False(t, isSkipBillingGatewayRequest(http.MethodPost, "/v1/images/tasks/cancel"))
	require.False(t, isSkipBillingGatewayRequest(http.MethodDelete, "/v1/images/tasks"))
	require.False(t, isSkipBillingGatewayRequest(http.MethodDelete, "/v1/images/tasks/a/b"))
	require.False(t, isSkipBillingGatewayRequest(http.MethodGet, "/v1/images/content"))
	require.True(t, isSkipBillingGatewayRequest(http.MethodGet, "/v1/audio/models"))
	require.True(t, isSkipBillingGatewayRequest(http.MethodPost, "/v1/audio/quote"))
	require.True(t, isSkipBillingGatewayRequest(http.MethodGet, "/v1/audio/tasks/med_123"))
	require.True(t, isSkipBillingGatewayRequest(http.MethodGet, "/v1/audio/tasks/med_123/content"))
	require.True(t, isSkipBillingGatewayRequest(http.MethodPost, "/v1/audio/tasks/med_123/cancel"))
	require.True(t, isSkipBillingGatewayRequest(http.MethodDelete, "/v1/audio/tasks/med_123"))
	require.False(t, isSkipBillingGatewayRequest(http.MethodPost, "/v1/audio/tasks"))
	require.False(t, isSkipBillingGatewayRequest(http.MethodPost, "/v1/audio/tasks/cancel"))
	require.False(t, isSkipBillingGatewayRequest(http.MethodDelete, "/v1/audio/tasks/a/b"))
}

func TestAPIKeyAuth_TeamMemberUsesIsolatedTeamAllocatedBalanceOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)

	memberWithTeamQuota := &service.User{
		ID:           201,
		Email:        "member-ok@example.com",
		Role:         service.RoleUser,
		Status:       service.StatusActive,
		Balance:      0, // 个人余额为 0，但团队分配余额 > 0
		PasswordHash: "pw",
	}
	memberEmptyTeamQuota := &service.User{
		ID:           202,
		Email:        "member-empty@example.com",
		Role:         service.RoleUser,
		Status:       service.StatusActive,
		Balance:      999.0, // 个人余额充足，但团队分配余额为 0 —— 严禁越权花个人余额
		PasswordHash: "pw",
	}
	teamReader := &stubTeamActiveReader{
		byUser: map[int64]*service.TeamActiveMembership{
			201: {
				TeamID:           10,
				TeamName:         "Studio A",
				TeamStatus:       service.TeamStatusActive,
				OwnerUserID:      99,
				TeamMemberID:     501,
				Role:             service.TeamRoleMember,
				Status:           service.TeamMemberStatusActive,
				AllocatedBalance: 15.5,
				FrozenBalance:    2.0,
			},
			202: {
				TeamID:           10,
				TeamName:         "Studio A",
				TeamStatus:       service.TeamStatusActive,
				OwnerUserID:      99,
				TeamMemberID:     502,
				Role:             service.TeamRoleMember,
				Status:           service.TeamMemberStatusActive,
				AllocatedBalance: 0,
				FrozenBalance:    3.0,
			},
		},
	}

	mw, authSvc := newTestAppJWTMiddlewareStack(
		t,
		map[int64]*service.User{201: memberWithTeamQuota, 202: memberEmptyTeamQuota},
		&stubAppManagedKeyRepo{},
		teamReader,
	)

	tokOK, err := authSvc.GenerateToken(context.Background(), memberWithTeamQuota)
	require.NoError(t, err)
	tokEmpty, err := authSvc.GenerateToken(context.Background(), memberEmptyTeamQuota)
	require.NoError(t, err)

	var gotLedger service.BillingLedgerContext
	var hasLedger bool
	r := gin.New()
	r.Use(mw)
	r.POST("/v1/chat/completions", func(c *gin.Context) {
		gotLedger, hasLedger = service.BillingLedgerContextFromContext(c.Request.Context())
		c.Status(http.StatusOK)
	})

	// 场景 1：个人余额为 0，团队可用余额 > 0 → 放行且注入 team_member 账本上下文
	w1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req1.Header.Set("Authorization", "Bearer "+tokOK)
	r.ServeHTTP(w1, req1)
	require.Equal(t, http.StatusOK, w1.Code, w1.Body.String())
	require.True(t, hasLedger)
	require.Equal(t, service.BillingLedgerScopeTeamMember, gotLedger.Scope)
	require.NotNil(t, gotLedger.TeamID)
	require.Equal(t, int64(10), *gotLedger.TeamID)
	require.NotNil(t, gotLedger.TeamMemberID)
	require.Equal(t, int64(501), *gotLedger.TeamMemberID)
	require.NotNil(t, gotLedger.OwnerUserID)
	require.Equal(t, int64(99), *gotLedger.OwnerUserID)

	// 场景 2：个人余额 999，团队可用余额 0 → 必须拦截 403，禁止越权消耗个人余额
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req2.Header.Set("Authorization", "Bearer "+tokEmpty)
	r.ServeHTTP(w2, req2)
	require.Equal(t, http.StatusForbidden, w2.Code)
	require.Contains(t, w2.Body.String(), "INSUFFICIENT_BALANCE")
}

func TestUserSelfServiceAPIKeysGuardAndSubscriptionFeatureGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("self_service guard blocks normal user and allows admin when enabled", func(t *testing.T) {
		settingSvc := service.NewSettingService(fakeSettingRepo{
			values: map[string]string{
				service.SettingKeyDisableUserSelfServiceAPIKeys: "true",
			},
		}, &config.Config{})

		runWithRole := func(role string) *httptest.ResponseRecorder {
			r := gin.New()
			r.Use(func(c *gin.Context) {
				if role != "" {
					c.Set(string(ContextKeyUserRole), role)
				}
				c.Next()
			})
			r.Use(UserSelfServiceAPIKeysGuard(settingSvc))
			r.GET("/api/v1/keys", func(c *gin.Context) { c.Status(http.StatusOK) })
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/keys", nil))
			return w
		}

		wUser := runWithRole(service.RoleUser)
		require.Equal(t, http.StatusForbidden, wUser.Code)
		require.Contains(t, wUser.Body.String(), "SELF_SERVICE_API_KEYS_DISABLED")

		wAnon := runWithRole("")
		require.Equal(t, http.StatusForbidden, wAnon.Code)

		wAdmin := runWithRole(service.RoleAdmin)
		require.Equal(t, http.StatusOK, wAdmin.Code)
	})

	t.Run("subscription guard blocks when subscription_enabled is false and allows when true", func(t *testing.T) {
		disabledSvc := service.NewSettingService(fakeSettingRepo{
			values: map[string]string{service.SettingKeySubscriptionEnabled: "false"},
		}, &config.Config{})
		enabledSvc := service.NewSettingService(fakeSettingRepo{
			values: map[string]string{service.SettingKeySubscriptionEnabled: "true"},
		}, &config.Config{})

		rDisabled := gin.New()
		rDisabled.Use(SubscriptionFeatureGuard(disabledSvc))
		rDisabled.GET("/api/v1/subscriptions", func(c *gin.Context) { c.Status(http.StatusOK) })
		w1 := httptest.NewRecorder()
		rDisabled.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/api/v1/subscriptions", nil))
		require.Equal(t, http.StatusForbidden, w1.Code)
		require.Contains(t, w1.Body.String(), "SUBSCRIPTION_DISABLED")

		rEnabled := gin.New()
		rEnabled.Use(SubscriptionFeatureGuard(enabledSvc))
		rEnabled.GET("/api/v1/subscriptions", func(c *gin.Context) { c.Status(http.StatusOK) })
		wEnabled := httptest.NewRecorder()
		rEnabled.ServeHTTP(wEnabled, httptest.NewRequest(http.MethodGet, "/api/v1/subscriptions", nil))
		require.Equal(t, http.StatusOK, wEnabled.Code)
	})
}

func TestBackendModeAndSelfServiceGuards_BlockNormalUserAndAllowAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)

	repo := &bmSettingRepo{
		values: map[string]string{
			service.SettingKeyBackendModeEnabled:            "true",
			service.SettingKeyDisableUserSelfServiceAPIKeys: "true",
		},
	}
	settingSvc := service.NewSettingService(repo, &config.Config{})
	require.NoError(t, settingSvc.UpdateSettings(context.Background(), &service.SystemSettings{
		BackendModeEnabled:            true,
		DisableUserSelfServiceAPIKeys: true,
	}))
	t.Cleanup(func() {
		_ = settingSvc.UpdateSettings(context.Background(), &service.SystemSettings{
			BackendModeEnabled:            false,
			DisableUserSelfServiceAPIKeys: false,
		})
	})

	runRoute := func(role, method, path string) *httptest.ResponseRecorder {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			if role != "" {
				c.Set(string(ContextKeyUserRole), role)
			}
			c.Next()
		})
		r.Use(BackendModeUserGuard(settingSvc))
		r.Use(UserSelfServiceAPIKeysGuard(settingSvc))
		okHandler := func(c *gin.Context) { c.Status(http.StatusOK) }
		r.GET("/api/v1/keys", okHandler)
		r.POST("/api/v1/keys", okHandler)
		r.GET("/api/v1/groups/available", okHandler)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}

	for _, ep := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/keys"},
		{http.MethodPost, "/api/v1/keys"},
		{http.MethodGet, "/api/v1/groups/available"},
	} {
		t.Run("normal user blocked on "+ep.method+" "+ep.path, func(t *testing.T) {
			w := runRoute(service.RoleUser, ep.method, ep.path)
			require.Equal(t, http.StatusForbidden, w.Code)
		})
		t.Run("admin allowed on "+ep.method+" "+ep.path, func(t *testing.T) {
			w := runRoute(service.RoleAdmin, ep.method, ep.path)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		})
	}
}

func TestAPIKeyAuth_AdminCanUseExclusiveMidjourneyGroupWithoutAllowedGroups(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mjGroup := &service.Group{
		ID:                   7701,
		Name:                 "mj-private",
		Platform:             service.PlatformMidjourney,
		IsExclusive:          true,
		Status:               service.StatusActive,
		AllowImageGeneration: true,
		Hydrated:             true,
	}
	adminUser := &service.User{
		ID:      1,
		Role:    service.RoleAdmin,
		Status:  service.StatusActive,
		Balance: 10,
	}
	normalUser := &service.User{
		ID:      2,
		Role:    service.RoleUser,
		Status:  service.StatusActive,
		Balance: 10,
	}
	keyRepo := &stubAppManagedKeyRepo{
		byKey: map[string]*service.APIKey{
			"sk-admin-mj-exclusive": {
				ID:      101,
				UserID:  adminUser.ID,
				Key:     "sk-admin-mj-exclusive",
				Kind:    service.APIKeyKindUser,
				Status:  service.StatusActive,
				GroupID: &mjGroup.ID,
				Group:   mjGroup,
				User:    adminUser,
			},
			"sk-user-mj-exclusive": {
				ID:      102,
				UserID:  normalUser.ID,
				Key:     "sk-user-mj-exclusive",
				Kind:    service.APIKeyKindUser,
				Status:  service.StatusActive,
				GroupID: &mjGroup.ID,
				Group:   mjGroup,
				User:    normalUser,
			},
		},
	}

	cfg := &config.Config{RunMode: config.RunModeStandard}
	apiKeySvc := service.NewAPIKeyService(keyRepo, nil, nil, nil, nil, nil, cfg)
	r := gin.New()
	r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(apiKeySvc, nil, cfg)))
	r.POST("/v1/images/tasks", func(c *gin.Context) { c.Status(http.StatusOK) })

	wAdmin := httptest.NewRecorder()
	reqAdmin := httptest.NewRequest(http.MethodPost, "/v1/images/tasks", nil)
	reqAdmin.Header.Set("Authorization", "Bearer sk-admin-mj-exclusive")
	r.ServeHTTP(wAdmin, reqAdmin)
	require.Equal(t, http.StatusOK, wAdmin.Code, wAdmin.Body.String())

	wUser := httptest.NewRecorder()
	reqUser := httptest.NewRequest(http.MethodPost, "/v1/images/tasks", nil)
	reqUser.Header.Set("Authorization", "Bearer sk-user-mj-exclusive")
	r.ServeHTTP(wUser, reqUser)
	require.Equal(t, http.StatusForbidden, wUser.Code)
	require.Contains(t, wUser.Body.String(), "GROUP_NOT_ALLOWED")
}
