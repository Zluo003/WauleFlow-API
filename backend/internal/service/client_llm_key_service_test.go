package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

type clientLLMSettingRepoStub struct {
	values map[string]string
}

func (s *clientLLMSettingRepoStub) Get(context.Context, string) (*Setting, error) { return nil, nil }
func (s *clientLLMSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	if s.values == nil {
		return "", ErrSettingNotFound
	}
	v, ok := s.values[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}
func (s *clientLLMSettingRepoStub) Set(_ context.Context, key, value string) error {
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[key] = value
	return nil
}
func (s *clientLLMSettingRepoStub) GetMultiple(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (s *clientLLMSettingRepoStub) SetMultiple(context.Context, map[string]string) error { return nil }
func (s *clientLLMSettingRepoStub) GetAll(context.Context) (map[string]string, error) {
	return map[string]string{}, nil
}
func (s *clientLLMSettingRepoStub) Delete(context.Context, string) error { return nil }

type clientLLMGroupRepoStub struct {
	GroupRepository
	groups map[int64]*Group
}

func (r *clientLLMGroupRepoStub) GetByID(_ context.Context, id int64) (*Group, error) {
	g, ok := r.groups[id]
	if !ok {
		return nil, ErrGroupNotFound
	}
	cp := *g
	return &cp, nil
}

func (r *clientLLMGroupRepoStub) Update(_ context.Context, group *Group) error {
	cp := *group
	r.groups[group.ID] = &cp
	return nil
}

func (r *clientLLMGroupRepoStub) ListActive(_ context.Context) ([]Group, error) {
	var out []Group
	for _, g := range r.groups {
		if g.IsActive() {
			out = append(out, *g)
		}
	}
	return out, nil
}

func (r *clientLLMGroupRepoStub) ListWithFilters(_ context.Context, _ pagination.PaginationParams, platform, status, search string, _ *bool) ([]Group, *pagination.PaginationResult, error) {
	var out []Group
	for _, g := range r.groups {
		if platform != "" && !strings.EqualFold(g.Platform, platform) {
			continue
		}
		if status != "" && !strings.EqualFold(g.Status, status) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(g.Name), strings.ToLower(search)) {
			continue
		}
		out = append(out, *g)
	}
	return out, &pagination.PaginationResult{Total: int64(len(out))}, nil
}

func (r *clientLLMGroupRepoStub) GetAccountCount(_ context.Context, _ int64) (int64, int64, error) {
	return 1, 1, nil
}

type clientLLMUserRepoStub struct {
	UserRepository
	users map[int64]*User
}

func (r *clientLLMUserRepoStub) GetByID(_ context.Context, id int64) (*User, error) {
	u, ok := r.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

type clientLLMAPIKeyRepoStub struct {
	APIKeyRepository
	nextID    int64
	keys      map[int64]*APIKey
	recharged map[int64]bool
}

func (r *clientLLMAPIKeyRepoStub) GetOrCreateClientManaged(_ context.Context, userID int64, groupID int64, generatedKey, name string) (*APIKey, error) {
	for _, k := range r.keys {
		if k.UserID == userID && k.GroupID != nil && *k.GroupID == groupID && k.Kind == APIKeyKindClientManaged && k.Status == StatusAPIKeyActive {
			cp := *k
			return &cp, nil
		}
	}
	r.nextID++
	gid := groupID
	k := &APIKey{
		ID:        r.nextID,
		UserID:    userID,
		GroupID:   &gid,
		Key:       generatedKey,
		Name:      name,
		Status:    StatusAPIKeyActive,
		Kind:      APIKeyKindClientManaged,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	r.keys[k.ID] = k
	cp := *k
	return &cp, nil
}

func (r *clientLLMAPIKeyRepoStub) ResetClientManaged(_ context.Context, userID int64, groupID int64, newKey, name string) (*APIKey, string, error) {
	oldKey := ""
	for id, k := range r.keys {
		if k.UserID == userID && k.GroupID != nil && *k.GroupID == groupID && k.Kind == APIKeyKindClientManaged && k.Status == StatusAPIKeyActive {
			oldKey = k.Key
			delete(r.keys, id)
		}
	}
	r.nextID++
	gid := groupID
	k := &APIKey{
		ID:        r.nextID,
		UserID:    userID,
		GroupID:   &gid,
		Key:       newKey,
		Name:      name,
		Status:    StatusAPIKeyActive,
		Kind:      APIKeyKindClientManaged,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	r.keys[k.ID] = k
	cp := *k
	return &cp, oldKey, nil
}

func (r *clientLLMAPIKeyRepoStub) ListClientManagedByUserID(_ context.Context, userID int64) ([]APIKey, error) {
	var out []APIKey
	for _, k := range r.keys {
		if k.UserID == userID && k.Kind == APIKeyKindClientManaged {
			out = append(out, *k)
		}
	}
	return out, nil
}

func (r *clientLLMAPIKeyRepoStub) HasUserRecharged(_ context.Context, userID int64) (bool, error) {
	return r.recharged[userID], nil
}

type clientLLMTeamReaderStub struct {
	memberships map[int64]*TeamActiveMembership
}

func (s *clientLLMTeamReaderStub) GetActiveMembershipByUserID(_ context.Context, userID int64) (*TeamActiveMembership, error) {
	return s.memberships[userID], nil
}

func TestClientLLMManagedGroupsPricingGateProvisionResetAndRechargeGuard(t *testing.T) {
	ctx := context.Background()
	settingRepo := &clientLLMSettingRepoStub{values: map[string]string{}}
	groupRepo := &clientLLMGroupRepoStub{
		groups: map[int64]*Group{
			1: {ID: 1, Name: "yingzo", Platform: PlatformComposite, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1},
			2: {ID: 2, Name: "openai", Platform: PlatformOpenAI, Status: StatusDisabled, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1},
			3: {ID: 3, Name: "gemini", Platform: PlatformGemini, Status: StatusDisabled, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1},
			4: {ID: 4, Name: "claude", Platform: PlatformAnthropic, Status: StatusDisabled, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1},
		},
	}
	userRepo := &clientLLMUserRepoStub{
		users: map[int64]*User{
			10: {ID: 10, Email: "solo@example.com", Status: StatusActive, Role: RoleUser},
			20: {ID: 20, Email: "owner@example.com", Status: StatusActive, Role: RoleUser},
			21: {ID: 21, Email: "member@example.com", Status: StatusActive, Role: RoleUser},
		},
	}
	apiKeyRepo := &clientLLMAPIKeyRepoStub{
		keys:      map[int64]*APIKey{},
		recharged: map[int64]bool{},
	}
	teamReader := &clientLLMTeamReaderStub{
		memberships: map[int64]*TeamActiveMembership{
			21: {
				TeamID:       99,
				TeamName:     "Studio",
				TeamStatus:   TeamStatusActive,
				TeamMemberID: 501,
				OwnerUserID:  20,
				Role:         TeamRoleMember,
				Status:       TeamMemberStatusActive,
			},
		},
	}

	pricingSvc := NewYingzoPricingService(settingRepo, groupRepo, userRepo, nil, nil, nil, nil, nil)
	pricingSvc.SetTeamAuthReader(teamReader)

	cfgObj := &config.Config{}
	cfgObj.Default.APIKeyPrefix = "sk-"
	apiKeySvc := NewAPIKeyService(apiKeyRepo, userRepo, groupRepo, nil, nil, nil, cfgObj)
	apiKeySvc.SetTeamAuthReader(teamReader)
	apiKeySvc.SetYingzoPricingService(pricingSvc)

	// 1. 三个默认外部 LLM 分组纳入 WauleFlow 定价体系
	require.True(t, pricingSvc.IsYingzoManagedGroup(groupRepo.groups[2]))
	require.True(t, pricingSvc.IsYingzoManagedGroup(groupRepo.groups[3]))
	require.True(t, pricingSvc.IsYingzoManagedGroup(groupRepo.groups[4]))

	// 2. 全部未开启时：客户端没有密钥，且不会创建任何记录
	res0, err := apiKeySvc.GetUserClientManagedLLMKeys(ctx, 10, "https://flow.waule.ai")
	require.NoError(t, err)
	require.Equal(t, 0, res0.EnabledCount)
	require.Empty(t, res0.Items)
	require.Empty(t, apiKeyRepo.keys)

	// 3. 未配置价格时尝试开启 openai，应被严格拦截
	cfg := pricingSvc.GetConfig(ctx)
	cfg.ClientAPIKeys.OpenAI.Enabled = true
	_, err = pricingSvc.UpdateConfig(ctx, cfg)
	require.Error(t, err)
	require.Contains(t, err.Error(), "OpenAI")

	// 4. 在 WauleFlow 价格配置中为 OpenAI 与 Claude 配好独立倍率并开启，Gemini 保持关闭
	cfg.Tiers[YingzoTierDefault].LLM.ModelMultipliers["gpt-5.4"] = 7.5
	cfg.Tiers[YingzoTierDefault].LLM.ModelMultipliers["claude-sonnet-4-6"] = 8.0
	cfg.ClientAPIKeys.OpenAI.Enabled = true
	cfg.ClientAPIKeys.Gemini.Enabled = false
	cfg.ClientAPIKeys.Claude.Enabled = true
	savedCfg, err := pricingSvc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)
	require.True(t, savedCfg.ClientAPIKeys.OpenAI.Enabled)
	require.Equal(t, StatusActive, groupRepo.groups[2].Status)
	require.Equal(t, StatusDisabled, groupRepo.groups[3].Status)
	require.Equal(t, StatusActive, groupRepo.groups[4].Status)

	// 5. 新用户注册自动签发：仅创建 openai 与 claude 两个已开启分组的 sk- 密钥
	require.NoError(t, apiKeySvc.EnsureUserClientManagedLLMKeys(ctx, userRepo.users[10]))
	require.Len(t, apiKeyRepo.keys, 2)

	// 6. 客户端获取密钥：展示隐藏中间部分的 masked_key 与完整 key、BaseURL 及可用模型
	res1, err := apiKeySvc.GetUserClientManagedLLMKeys(ctx, 10, "https://flow.waule.ai")
	require.NoError(t, err)
	require.Equal(t, 2, res1.EnabledCount)
	require.Len(t, res1.Items, 2)
	require.Equal(t, "openai", res1.Items[0].Platform)
	require.True(t, strings.HasPrefix(res1.Items[0].Key, "sk-"))
	require.Contains(t, res1.Items[0].MaskedKey, "••••••••")
	require.NotEqual(t, res1.Items[0].Key, res1.Items[0].MaskedKey)
	require.Equal(t, "https://flow.waule.ai/v1", res1.Items[0].BaseURL)
	require.Equal(t, "claude", res1.Items[1].Platform)
	require.Equal(t, "https://flow.waule.ai", res1.Items[1].NativeBaseURL)

	// 7. 重置 OpenAI 密钥：返回新 Key 且与旧 Key 不同
	oldOpenAIKey := res1.Items[0].Key
	resetItem, err := apiKeySvc.ResetUserClientManagedLLMKey(ctx, 10, "openai", "https://flow.waule.ai")
	require.NoError(t, err)
	require.NotEqual(t, oldOpenAIKey, resetItem.Key)
	require.True(t, strings.HasPrefix(resetItem.Key, "sk-"))

	// 8. 开启“仅充值过一次后可用”风控开关
	cfg.ClientAPIKeys.RequireRecharged = true
	_, err = pricingSvc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)

	// 未充值个人用户被锁定，不返回密钥，且网关热路径 CheckClientManagedKeyAccess 拦截
	lockedRes, err := apiKeySvc.GetUserClientManagedLLMKeys(ctx, 10, "https://flow.waule.ai")
	require.NoError(t, err)
	require.Equal(t, 2, lockedRes.EnabledCount)
	require.True(t, lockedRes.RequireRecharged)
	require.False(t, lockedRes.Recharged)
	require.Equal(t, "RECHARGE_REQUIRED", lockedRes.LockedReason)
	require.Empty(t, lockedRes.Items)

	checkKey := &APIKey{
		ID:      1,
		UserID:  10,
		Kind:    APIKeyKindClientManaged,
		User:    userRepo.users[10],
		Group:   groupRepo.groups[2],
		GroupID: &groupRepo.groups[2].ID,
	}
	require.ErrorIs(t, apiKeySvc.CheckClientManagedKeyAccess(ctx, checkKey), ErrClientLLMRechargeRequired)

	// 团队成员按团队主账号（userID=20）充值状态判定：主账号未充值时拦截，充值后成员自动解锁
	memberLocked, err := apiKeySvc.GetUserClientManagedLLMKeys(ctx, 21, "https://flow.waule.ai")
	require.NoError(t, err)
	require.Equal(t, "RECHARGE_REQUIRED", memberLocked.LockedReason)
	require.Empty(t, memberLocked.Items)

	apiKeyRepo.recharged[20] = true
	memberUnlocked, err := apiKeySvc.GetUserClientManagedLLMKeys(ctx, 21, "https://flow.waule.ai")
	require.NoError(t, err)
	require.True(t, memberUnlocked.Recharged)
	require.Empty(t, memberUnlocked.LockedReason)
	require.Len(t, memberUnlocked.Items, 2)

	// 9. 关闭 OpenAI 开关后：同步停用 openai 分组，客户端不再显示 OpenAI 密钥，且网关热路径拒绝旧 Key
	apiKeyRepo.recharged[10] = true
	cfg.ClientAPIKeys.OpenAI.Enabled = false
	_, err = pricingSvc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)
	require.Equal(t, StatusDisabled, groupRepo.groups[2].Status)
	require.ErrorIs(t, apiKeySvc.CheckClientManagedKeyAccess(ctx, checkKey), ErrClientLLMGroupUnavailable)

	resAfterDisable, err := apiKeySvc.GetUserClientManagedLLMKeys(ctx, 10, "https://flow.waule.ai")
	require.NoError(t, err)
	require.Equal(t, 1, resAfterDisable.EnabledCount)
	require.Len(t, resAfterDisable.Items, 1)
	require.Equal(t, "claude", resAfterDisable.Items[0].Platform)
}
