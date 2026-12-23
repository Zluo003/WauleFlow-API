package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type deviceTestSettingRepo struct {
	values map[string]string
}

func (r *deviceTestSettingRepo) Get(_ context.Context, key string) (*Setting, error) {
	v, ok := r.values[key]
	if !ok {
		return nil, ErrSettingNotFound
	}
	return &Setting{Key: key, Value: v}, nil
}
func (r *deviceTestSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	v, ok := r.values[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}
func (r *deviceTestSettingRepo) Set(_ context.Context, key, value string) error {
	r.values[key] = value
	return nil
}
func (r *deviceTestSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}
func (r *deviceTestSettingRepo) SetMultiple(_ context.Context, settings map[string]string) error {
	for k, v := range settings {
		r.values[k] = v
	}
	return nil
}
func (r *deviceTestSettingRepo) GetAll(_ context.Context) (map[string]string, error) {
	out := make(map[string]string, len(r.values))
	for k, v := range r.values {
		out[k] = v
	}
	return out, nil
}
func (r *deviceTestSettingRepo) Delete(_ context.Context, key string) error {
	delete(r.values, key)
	return nil
}

type deviceGuardTestUserRepo struct {
	UserRepository
	mu      sync.Mutex
	nextID  int64
	users   map[string]*User
	records []struct {
		deviceID string
		userID   int64
		bonus    bool
		at       time.Time
	}
}

func newDeviceGuardTestUserRepo() *deviceGuardTestUserRepo {
	return &deviceGuardTestUserRepo{
		nextID: 1,
		users:  make(map[string]*User),
	}
}

func (r *deviceGuardTestUserRepo) CreateWithEmailAliasGuard(_ context.Context, user *User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.users[user.Email]; exists {
		return ErrEmailExists
	}
	user.ID = r.nextID
	r.nextID++
	cp := *user
	r.users[user.Email] = &cp
	return nil
}

func (r *deviceGuardTestUserRepo) LockRegistrationDeviceInTx(_ context.Context, _ string) (func(), error) {
	return func() {}, nil
}

func (r *deviceGuardTestUserRepo) CountRecentRegistrationsByDevice(_ context.Context, deviceID string, since time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, rec := range r.records {
		if rec.deviceID == deviceID && !rec.at.Before(since) {
			count++
		}
	}
	return count, nil
}

func (r *deviceGuardTestUserRepo) CountTotalRegistrationsByDevice(_ context.Context, deviceID string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, rec := range r.records {
		if rec.deviceID == deviceID {
			count++
		}
	}
	return count, nil
}

func (r *deviceGuardTestUserRepo) RecordRegistrationDevice(_ context.Context, deviceID string, userID int64, _ string, _ string, grantedBonus bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, struct {
		deviceID string
		userID   int64
		bonus    bool
		at       time.Time
	}{deviceID: deviceID, userID: userID, bonus: grantedBonus, at: time.Now()})
	return nil
}

type memoryVerifyCodeCache struct {
	mu     sync.Mutex
	counts map[string]int
}

func (c *memoryVerifyCodeCache) SaveChallenge(context.Context, string, string, time.Duration) error {
	return nil
}
func (c *memoryVerifyCodeCache) ConsumeChallenge(context.Context, string) (string, bool, error) {
	return "", false, nil
}
func (c *memoryVerifyCodeCache) AllowDeviceVerifyCode(_ context.Context, deviceID string, limit int) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counts[deviceID] >= limit {
		return false, nil
	}
	c.counts[deviceID]++
	return true, nil
}

func TestDeviceRegistrationDailyLimitAndFirstGrantOnly(t *testing.T) {
	deviceID := strings.Repeat("b", 64)
	repo := newDeviceGuardTestUserRepo()
	settingRepo := &deviceTestSettingRepo{
		values: map[string]string{
			SettingKeyRegistrationEnabled:                    "true",
			SettingKeyDefaultBalance:                         "10",
			SettingKeyRegistrationDeviceDailyLimit:           "4",
			SettingKeyRegistrationDeviceVerifyCodeDailyLimit: "2",
			SettingKeyRegistrationDeviceFirstGrantOnly:       "true",
			SettingKeyRegistrationDeviceBlacklist:            "[]",
		},
	}
	settingSvc := NewSettingService(settingRepo, nil)
	svc := &AuthService{
		userRepo:               repo,
		settingService:         settingSvc,
		clientAttestationCache: &memoryVerifyCodeCache{counts: map[string]int{}},
	}

	identity := &VerifiedClientIdentity{
		ClientID:      WauleFlowDesktopClientID,
		ClientVersion: "0.1.18",
		DeviceID:      deviceID,
		KeyID:         WauleFlowDefaultClientKeyID,
	}
	ctx := WithVerifiedClientIdentity(context.Background(), identity)

	// 发码每日上限 2 次，第 3 次触发 ErrDeviceVerifyCodeDailyLimit
	require.NoError(t, svc.validateRegistrationDeviceForVerifyCode(ctx))
	require.NoError(t, svc.validateRegistrationDeviceForVerifyCode(ctx))
	require.ErrorIs(t, svc.validateRegistrationDeviceForVerifyCode(ctx), ErrDeviceVerifyCodeDailyLimit)

	// 第 1 个号：拿到首号默认赠金 10 与默认订阅
	plan1 := signupGrantPlan{Balance: 10, Concurrency: 5, Subscriptions: []DefaultSubscriptionSetting{{GroupID: 1, ValidityDays: 7}}}
	u1 := &User{Email: "u1@qq.com", Balance: plan1.Balance, Concurrency: plan1.Concurrency, Role: RoleUser, Status: StatusActive}
	require.NoError(t, svc.createUserAndClaimInvitationWithDeviceGuard(ctx, u1, &plan1, nil, identity))
	require.Equal(t, float64(10), u1.Balance)
	require.Len(t, plan1.Subscriptions, 1)

	// 第 2~4 个号：允许注册，但余额强制为 0 且不发赠送订阅
	for _, em := range []string{"u2@qq.com", "u3@qq.com", "u4@qq.com"} {
		plan := signupGrantPlan{Balance: 10, Concurrency: 5, Subscriptions: []DefaultSubscriptionSetting{{GroupID: 1, ValidityDays: 7}}}
		u := &User{Email: em, Balance: plan.Balance, Concurrency: plan.Concurrency, Role: RoleUser, Status: StatusActive}
		require.NoError(t, svc.createUserAndClaimInvitationWithDeviceGuard(ctx, u, &plan, nil, identity))
		require.Equal(t, float64(0), u.Balance)
		require.Empty(t, plan.Subscriptions)
	}

	// 第 5 个号：触发单设备 24 小时注册上限 4 拦截
	plan5 := signupGrantPlan{Balance: 10, Concurrency: 5}
	u5 := &User{Email: "u5@qq.com", Balance: plan5.Balance, Concurrency: plan5.Concurrency, Role: RoleUser, Status: StatusActive}
	require.ErrorIs(t, svc.createUserAndClaimInvitationWithDeviceGuard(ctx, u5, &plan5, nil, identity), ErrDeviceRegistrationDailyLimit)

	// 已达 24h 注册上限后，连发注册验证码也会在发信前提前拦截
	settingRepo.values[SettingKeyRegistrationDeviceVerifyCodeDailyLimit] = "100"
	require.ErrorIs(t, svc.validateRegistrationDeviceForVerifyCode(ctx), ErrDeviceRegistrationDailyLimit)

	// 拉黑设备直接返回 ErrDeviceBlocked
	settingRepo.values[SettingKeyRegistrationDeviceBlacklist] = `["` + deviceID + `"]`
	require.ErrorIs(t, svc.validateRegistrationDeviceForVerifyCode(ctx), ErrDeviceBlocked)
	require.ErrorIs(t, svc.createUserAndClaimInvitationWithDeviceGuard(ctx, u5, &plan5, nil, identity), ErrDeviceBlocked)

	// 跨语言固定签名向量校验（与客户端 Bun clientAttestation.ts 输出逐字节一致）
	secret, ok := ResolveClientAttestationSecret(WauleFlowDefaultClientKeyID)
	require.True(t, ok)
	gotSig := ComputeClientAttestationSignature(
		secret,
		"POST",
		"/api/v1/auth/register",
		"1798041600",
		strings.Repeat("a", 64),
		strings.Repeat("b", 64),
		"0.1.18",
		[]byte(`{"email":"test@qq.com","password":"password123"}`),
	)
	require.Equal(t, "9cc4f8cf57dd38440a9d5e809b57724e2b4cb1429b3553b3343d5423b82f17ce", gotSig)
}
