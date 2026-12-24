package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const clientRechargePositiveCacheTTL = 60 * time.Second

var (
	ErrClientLLMGroupUnavailable = infraerrors.Forbidden("CLIENT_LLM_GROUP_UNAVAILABLE", "该模型分组未开启或尚未完成价格配置")
	ErrClientLLMRechargeRequired = infraerrors.Forbidden("CLIENT_LLM_RECHARGE_REQUIRED", "完成首次充值后即可自动解锁外部 API 密钥")
)

// ClientManagedAPIKeyRepository 是 APIKeyRepository 的可选扩展子接口，用于外部 LLM 默认分组密钥的幂等托管与充值门槛检查。
type ClientManagedAPIKeyRepository interface {
	GetOrCreateClientManaged(ctx context.Context, userID int64, groupID int64, generatedKey, name string) (*APIKey, error)
	ResetClientManaged(ctx context.Context, userID int64, groupID int64, newKey, name string) (*APIKey, string, error)
	ListClientManagedByUserID(ctx context.Context, userID int64) ([]APIKey, error)
	HasUserRecharged(ctx context.Context, userID int64) (bool, error)
}

type cachedRechargeEntry struct {
	expiresAt time.Time
}

// ClientLLMAPIKeyItem 返回给客户端展示和复制的单个平台 API 密钥信息。
type ClientLLMAPIKeyItem struct {
	Platform           string     `json:"platform"`
	Label              string     `json:"label"`
	GroupID            int64      `json:"group_id"`
	GroupName          string     `json:"group_name"`
	Key                string     `json:"key"`
	MaskedKey          string     `json:"masked_key"`
	BaseURL            string     `json:"base_url"`
	NativeBaseURL      string     `json:"native_base_url"`
	BillingTier        string     `json:"billing_tier"`
	AvailableModels    []string   `json:"available_models"`
	CreatedAt          time.Time  `json:"created_at"`
	LastUsedAt         *time.Time `json:"last_used_at,omitempty"`
}

// ClientLLMAPIKeysResult 返回给客户端的外部 LLM API 密钥聚合响应。
type ClientLLMAPIKeysResult struct {
	EnabledCount     int                   `json:"enabled_count"`
	RequireRecharged bool                  `json:"require_recharged"`
	Recharged        bool                  `json:"recharged"`
	LockedReason     string                `json:"locked_reason,omitempty"`
	LockedMessage    string                `json:"locked_message,omitempty"`
	BillingTier      string                `json:"billing_tier"`
	Items            []ClientLLMAPIKeyItem `json:"items"`
}

// SetYingzoPricingService 注入 WauleFlow 多等级价格配置与客户端默认 LLM 分组状态服务。
func (s *APIKeyService) SetYingzoPricingService(svc *YingzoPricingService) {
	if s == nil {
		return
	}
	s.yingzoPricingSvc = svc
}

// MaskClientAPIKey 隐藏 API Key 中间部分，仅保留前缀与尾段用于界面安全展示。
func MaskClientAPIKey(key string) string {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) <= 12 {
		if len(trimmed) <= 4 {
			return "••••"
		}
		return trimmed[:2] + "••••" + trimmed[len(trimmed)-2:]
	}
	prefixLen := 8
	if strings.HasPrefix(trimmed, "sk-") && len(trimmed) >= 16 {
		prefixLen = 9
	}
	return trimmed[:prefixLen] + "••••••••" + trimmed[len(trimmed)-4:]
}

func (s *APIKeyService) resolveBillingPayerUserID(ctx context.Context, user *User) (int64, bool) {
	if user == nil || user.ID <= 0 {
		return 0, false
	}
	if s.teamAuthReader != nil && user.ActiveTeamID == nil {
		if membership, err := s.teamAuthReader.GetActiveMembershipByUserID(ctx, user.ID); err == nil && membership != nil {
			AttachActiveTeamToUser(user, membership)
		}
	}
	ledger := user.BillingLedgerContext()
	if ledger.IsTeamMember() && ledger.OwnerUserID != nil && *ledger.OwnerUserID > 0 {
		return *ledger.OwnerUserID, true
	}
	return user.ID, false
}

// HasBillingOwnerRecharged 判断当前用户的计费主体（个人/团队主账号本人；团队成员为所属团队主账号）是否至少充值过一次。
// 仅对已确认充值（true）做短 TTL 缓存，确保刚完成充值的用户 0 延迟解锁。
func (s *APIKeyService) HasBillingOwnerRecharged(ctx context.Context, user *User) (bool, bool, error) {
	payerUserID, isTeamMember := s.resolveBillingPayerUserID(ctx, user)
	if payerUserID <= 0 {
		return false, isTeamMember, nil
	}
	if !isTeamMember && user != nil && user.TotalRecharged > 0 {
		return true, false, nil
	}
	if raw, ok := s.rechargeCache.Load(payerUserID); ok {
		if entry, ok2 := raw.(cachedRechargeEntry); ok2 && time.Now().Before(entry.expiresAt) {
			return true, isTeamMember, nil
		}
		s.rechargeCache.Delete(payerUserID)
	}
	repo, ok := s.apiKeyRepo.(ClientManagedAPIKeyRepository)
	if !ok || repo == nil {
		return true, isTeamMember, nil
	}
	recharged, err := repo.HasUserRecharged(ctx, payerUserID)
	if err != nil {
		return false, isTeamMember, err
	}
	if recharged {
		s.rechargeCache.Store(payerUserID, cachedRechargeEntry{
			expiresAt: time.Now().Add(clientRechargePositiveCacheTTL),
		})
	}
	return recharged, isTeamMember, nil
}

// EnsureUserClientManagedLLMKeys 在用户注册完成后，为所有已开启且已配置价格的外部 LLM 默认分组自动签发 API Key。
// 若后台开启了“仅充值后可用”风控开关且用户尚未充值，则跳过签发。
func (s *APIKeyService) EnsureUserClientManagedLLMKeys(ctx context.Context, user *User) error {
	if s == nil || s.yingzoPricingSvc == nil || user == nil || user.ID <= 0 || !user.IsActive() {
		return nil
	}
	repo, ok := s.apiKeyRepo.(ClientManagedAPIKeyRepository)
	if !ok || repo == nil {
		return nil
	}
	cfg := s.yingzoPricingSvc.GetConfig(ctx)
	statuses := s.yingzoPricingSvc.EvaluateAllClientAPIKeyGroupStatuses(ctx, cfg, false)
	readyStatuses := make([]YingzoClientAPIKeyGroupStatus, 0, len(statuses))
	for _, st := range statuses {
		if st.Ready && st.GroupID > 0 {
			readyStatuses = append(readyStatuses, st)
		}
	}
	if len(readyStatuses) == 0 {
		return nil
	}
	if cfg.ClientAPIKeys.RequireRecharged {
		recharged, _, err := s.HasBillingOwnerRecharged(ctx, user)
		if err != nil || !recharged {
			return err
		}
	}
	for _, st := range readyStatuses {
		spec, specOK := GetClientLLMSlotSpec(st.Slot)
		if !specOK {
			continue
		}
		genKey, genErr := s.GenerateKey()
		if genErr != nil {
			return genErr
		}
		if _, err := repo.GetOrCreateClientManaged(ctx, user.ID, st.GroupID, genKey, spec.DefaultName); err != nil {
			return err
		}
	}
	return nil
}

func buildClientLLMBaseURLs(publicBaseURL, slot string) (openAICompatURL, nativeURL string) {
	base := strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")
	if base == "" {
		base = "https://flow.waule.ai"
	}
	openAICompatURL = base + "/v1"
	switch NormalizeClientLLMSlot(slot) {
	case ClientLLMSlotGemini:
		nativeURL = base + "/v1beta"
	case ClientLLMSlotClaude:
		nativeURL = base
	default:
		nativeURL = base + "/v1"
	}
	return openAICompatURL, nativeURL
}

// GetUserClientManagedLLMKeys 返回客户端账号「API 密钥」标签页所需的密钥清单（按需懒补建）。
func (s *APIKeyService) GetUserClientManagedLLMKeys(ctx context.Context, userID int64, publicBaseURL string) (*ClientLLMAPIKeysResult, error) {
	if s == nil || s.userRepo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "API key service unavailable")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("load user for client api keys: %w", err)
	}
	if !user.IsActive() {
		return nil, ErrAppJWTUserInactive
	}
	if s.teamAuthReader != nil {
		if membership, mErr := s.teamAuthReader.GetActiveMembershipByUserID(ctx, user.ID); mErr == nil {
			AttachActiveTeamToUser(user, membership)
		}
	}

	result := &ClientLLMAPIKeysResult{
		BillingTier: YingzoTierDefault,
		Items:       []ClientLLMAPIKeyItem{},
	}
	if s.yingzoPricingSvc == nil {
		return result, nil
	}

	cfg := s.yingzoPricingSvc.GetConfig(ctx)
	result.RequireRecharged = cfg.ClientAPIKeys.RequireRecharged
	result.BillingTier = s.yingzoPricingSvc.ResolveEffectiveTier(ctx, user, user.BillingLedgerContext())

	statuses := s.yingzoPricingSvc.EvaluateAllClientAPIKeyGroupStatuses(ctx, cfg, false)
	readyStatuses := make([]YingzoClientAPIKeyGroupStatus, 0, len(statuses))
	for _, st := range statuses {
		if st.Ready && st.GroupID > 0 {
			readyStatuses = append(readyStatuses, st)
		}
	}
	result.EnabledCount = len(readyStatuses)
	if len(readyStatuses) == 0 {
		return result, nil
	}

	recharged, isTeamMember, err := s.HasBillingOwnerRecharged(ctx, user)
	if err != nil {
		return nil, fmt.Errorf("check user recharge status: %w", err)
	}
	result.Recharged = recharged
	if cfg.ClientAPIKeys.RequireRecharged && !recharged {
		result.LockedReason = "RECHARGE_REQUIRED"
		if isTeamMember {
			result.LockedMessage = "团队主账号完成首次充值后，将自动解锁外部 Agent API 密钥"
		} else {
			result.LockedMessage = "完成首次充值后即可自动解锁 OpenAI / Gemini / Claude 外部 API 密钥"
		}
		return result, nil
	}

	repo, ok := s.apiKeyRepo.(ClientManagedAPIKeyRepository)
	if !ok || repo == nil {
		return result, nil
	}

	items := make([]ClientLLMAPIKeyItem, 0, len(readyStatuses))
	for _, st := range readyStatuses {
		spec, specOK := GetClientLLMSlotSpec(st.Slot)
		if !specOK {
			continue
		}
		genKey, genErr := s.GenerateKey()
		if genErr != nil {
			return nil, fmt.Errorf("generate client api key: %w", genErr)
		}
		keyObj, keyErr := repo.GetOrCreateClientManaged(ctx, user.ID, st.GroupID, genKey, spec.DefaultName)
		if keyErr != nil {
			return nil, fmt.Errorf("get or create client api key for %s: %w", st.Slot, keyErr)
		}
		if keyObj == nil {
			continue
		}
		compatURL, nativeURL := buildClientLLMBaseURLs(publicBaseURL, st.Slot)
		items = append(items, ClientLLMAPIKeyItem{
			Platform:        st.Slot,
			Label:           st.Label,
			GroupID:         st.GroupID,
			GroupName:       st.GroupName,
			Key:             keyObj.Key,
			MaskedKey:       MaskClientAPIKey(keyObj.Key),
			BaseURL:         compatURL,
			NativeBaseURL:   nativeURL,
			BillingTier:     result.BillingTier,
			AvailableModels: st.AvailableModels,
			CreatedAt:       keyObj.CreatedAt,
			LastUsedAt:      keyObj.LastUsedAt,
		})
	}
	result.Items = items
	return result, nil
}

// ResetUserClientManagedLLMKey 重置用户在指定外部 LLM 默认分组下的 API Key，并立即失效旧 Key 鉴权缓存。
func (s *APIKeyService) ResetUserClientManagedLLMKey(ctx context.Context, userID int64, rawSlot, publicBaseURL string) (*ClientLLMAPIKeyItem, error) {
	if s == nil || s.userRepo == nil || s.yingzoPricingSvc == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "API key service unavailable")
	}
	spec, ok := GetClientLLMSlotSpec(rawSlot)
	if !ok {
		return nil, infraerrors.BadRequest("INVALID_PLATFORM", "不支持的模型平台，仅支持 openai / gemini / claude")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("load user for reset client api key: %w", err)
	}
	if !user.IsActive() {
		return nil, ErrAppJWTUserInactive
	}
	if s.teamAuthReader != nil {
		if membership, mErr := s.teamAuthReader.GetActiveMembershipByUserID(ctx, user.ID); mErr == nil {
			AttachActiveTeamToUser(user, membership)
		}
	}

	cfg := s.yingzoPricingSvc.GetConfig(ctx)
	st := s.yingzoPricingSvc.EvaluateClientAPIKeyGroupStatus(ctx, cfg, spec.Slot, false)
	if !st.Ready || st.GroupID <= 0 {
		return nil, ErrClientLLMGroupUnavailable
	}
	if cfg.ClientAPIKeys.RequireRecharged {
		recharged, _, rErr := s.HasBillingOwnerRecharged(ctx, user)
		if rErr != nil {
			return nil, fmt.Errorf("check user recharge status: %w", rErr)
		}
		if !recharged {
			return nil, ErrClientLLMRechargeRequired
		}
	}

	repo, ok := s.apiKeyRepo.(ClientManagedAPIKeyRepository)
	if !ok || repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "client managed API key repository unavailable")
	}

	newKey, err := s.GenerateKey()
	if err != nil {
		return nil, fmt.Errorf("generate replacement client api key: %w", err)
	}
	keyObj, oldKey, err := repo.ResetClientManaged(ctx, user.ID, st.GroupID, newKey, spec.DefaultName)
	if err != nil {
		return nil, fmt.Errorf("reset client api key for %s: %w", spec.Slot, err)
	}
	if strings.TrimSpace(oldKey) != "" {
		s.InvalidateAuthCacheByKey(ctx, oldKey)
	}
	if keyObj != nil && strings.TrimSpace(keyObj.Key) != "" {
		s.InvalidateAuthCacheByKey(ctx, keyObj.Key)
	}

	tier := s.yingzoPricingSvc.ResolveEffectiveTier(ctx, user, user.BillingLedgerContext())
	compatURL, nativeURL := buildClientLLMBaseURLs(publicBaseURL, spec.Slot)
	return &ClientLLMAPIKeyItem{
		Platform:        spec.Slot,
		Label:           spec.Label,
		GroupID:         st.GroupID,
		GroupName:       st.GroupName,
		Key:             keyObj.Key,
		MaskedKey:       MaskClientAPIKey(keyObj.Key),
		BaseURL:         compatURL,
		NativeBaseURL:   nativeURL,
		BillingTier:     tier,
		AvailableModels: st.AvailableModels,
		CreatedAt:       keyObj.CreatedAt,
		LastUsedAt:      keyObj.LastUsedAt,
	}, nil
}

// CheckClientManagedKeyAccess 在网关鉴权热路径对 client_managed Key 执行实时准入校验：
// 1) 对应外部 LLM 默认分组必须在 WauleFlow 价格配置中开启且已完成价格配置；
// 2) 若开启了「仅充值过一次后可用」，出资方必须已完成至少一次充值。
func (s *APIKeyService) CheckClientManagedKeyAccess(ctx context.Context, apiKey *APIKey) error {
	if s == nil || s.yingzoPricingSvc == nil || apiKey == nil || !apiKey.IsClientManaged() {
		return nil
	}
	spec, ok := ClientLLMSlotForGroup(apiKey.Group)
	if !ok {
		return nil
	}
	cfg := s.yingzoPricingSvc.GetConfig(ctx)
	if !cfg.ClientAPIKeys.IsSlotEnabled(spec.Slot) {
		return ErrClientLLMGroupUnavailable
	}
	statuses := s.yingzoPricingSvc.GetCachedClientAPIKeyGroupStatuses(ctx)
	ready := false
	for _, st := range statuses {
		if st.Slot == spec.Slot {
			ready = st.Ready
			break
		}
	}
	if !ready {
		return ErrClientLLMGroupUnavailable
	}
	if cfg.ClientAPIKeys.RequireRecharged {
		recharged, _, err := s.HasBillingOwnerRecharged(ctx, apiKey.User)
		if err != nil {
			return infraerrors.ServiceUnavailable("RECHARGE_CHECK_UNAVAILABLE", "无法校验账户充值状态，请稍后重试")
		}
		if !recharged {
			return ErrClientLLMRechargeRequired
		}
	}
	return nil
}
