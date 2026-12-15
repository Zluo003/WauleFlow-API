package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	appManagedKeyPrefix = "appm-"
	appManagedKeyName   = "NewYingzoApp Managed Key"
	maxAppJWTBytes      = 4096
)

var (
	ErrAppJWTAuthUnavailable = infraerrors.Unauthorized("INVALID_TOKEN", "App JWT gateway authentication is unavailable")
	ErrAppJWTRevoked         = infraerrors.Unauthorized("TOKEN_REVOKED", "Token has been revoked")
	ErrAppJWTUserInactive    = infraerrors.Unauthorized("USER_INACTIVE", "User account is not active")
)

// AppManagedAPIKeyRepository 是 APIKeyRepository 的可选扩展子接口，用于方案 C 懒加载隐藏托管 Key。
type AppManagedAPIKeyRepository interface {
	GetOrCreateAppManaged(ctx context.Context, userID int64, groupID *int64, generatedKey, name string) (*APIKey, error)
}

// SetAppJWTAuthDeps 注入 App JWT 网关鉴权所需的 AuthService 与团队活跃归属查询器。
// 采用 setter 注入避免破坏现有 NewAPIKeyService 构造函数与单元测试。
func (s *APIKeyService) SetAppJWTAuthDeps(authService *AuthService, teamAuthReader TeamActiveMemberReader) {
	if s == nil {
		return
	}
	s.authService = authService
	s.teamAuthReader = teamAuthReader
}

// SetTeamAuthReader 仅注入团队活跃成员查询器（可用于单测或部分装配场景）。
func (s *APIKeyService) SetTeamAuthReader(teamAuthReader TeamActiveMemberReader) {
	if s == nil {
		return
	}
	s.teamAuthReader = teamAuthReader
}

// LooksLikeJWT 判断网关凭证是否为三段式 JWT（用于方案 C：在 256B/128B API Key 长度截断之前识别 User JWT）。
func LooksLikeJWT(token string) bool {
	trimmed := strings.TrimSpace(token)
	if len(trimmed) < 20 || len(trimmed) > maxAppJWTBytes {
		return false
	}
	if !strings.HasPrefix(trimmed, "eyJ") {
		return false
	}
	if strings.Count(trimmed, ".") != 2 {
		return false
	}
	parts := strings.Split(trimmed, ".")
	return len(parts) == 3 && len(parts[0]) > 0 && len(parts[1]) > 0 && len(parts[2]) > 0
}

// ResolveAppJWT 按方案 C 解析 App 携带的短效 User JWT：
//  1. 校验 JWT 签名与过期时间；
//  2. 实时查询用户状态与 TokenVersion（确保禁用/改密立刻踢下线）；
//  3. 懒加载/创建隐藏的 kind='app_managed' 托管 Key；
//  4. 挂载最新活跃团队归属与团队可用余额快照。
func (s *APIKeyService) ResolveAppJWT(ctx context.Context, token string, preferredGroupID *int64) (*APIKey, error) {
	if s == nil || s.authService == nil || s.userRepo == nil {
		return nil, ErrAppJWTAuthUnavailable
	}

	claims, err := s.authService.ValidateToken(strings.TrimSpace(token))
	if err != nil {
		return nil, err
	}

	user, err := s.userRepo.GetByID(ctx, claims.UserID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("load user for app jwt: %w", err)
	}
	if !user.IsActive() {
		return nil, ErrAppJWTUserInactive
	}
	if claims.TokenVersion != resolvedTokenVersion(user) {
		return nil, ErrAppJWTRevoked
	}

	groupID, resolvedGroup := s.resolveAppManagedGroup(ctx, user, preferredGroupID)

	var apiKey *APIKey
	if repo, ok := s.apiKeyRepo.(AppManagedAPIKeyRepository); ok && repo != nil {
		genKey, genErr := generateAppManagedInternalKey()
		if genErr != nil {
			return nil, genErr
		}
		apiKey, err = repo.GetOrCreateAppManaged(ctx, user.ID, groupID, genKey, appManagedKeyName)
		if err != nil {
			return nil, fmt.Errorf("get or create app managed key: %w", err)
		}
	} else {
		// 降级兜底：测试环境使用轻量 mock repo 时仍可运行完整鉴权流程
		apiKey = &APIKey{
			ID:      0,
			UserID:  user.ID,
			GroupID: groupID,
			Key:     "",
			Name:    appManagedKeyName,
			Status:  StatusAPIKeyActive,
			Kind:    APIKeyKindAppManaged,
			Group:   resolvedGroup,
		}
	}

	apiKey.Kind = APIKeyKindAppManaged
	if apiKey.Group == nil && resolvedGroup != nil {
		apiKey.Group = resolvedGroup
	}
	if apiKey.Group == nil && apiKey.GroupID != nil && *apiKey.GroupID > 0 && s.groupRepo != nil {
		if g, gErr := s.groupRepo.GetByID(ctx, *apiKey.GroupID); gErr == nil {
			apiKey.Group = g
		}
	}

	if s.teamAuthReader != nil {
		if membership, mErr := s.teamAuthReader.GetActiveMembershipByUserID(ctx, user.ID); mErr == nil {
			AttachActiveTeamToUser(user, membership)
		}
	}
	apiKey.User = user
	return apiKey, nil
}

// EnsureUserYingzoAppKey 主动确保活跃用户拥有绑定至默认 yingzo 聚合分组的 app_managed 托管 Key；
// 若用户原持有其他分组或无分组的旧 app_managed Key，将在底层原地迁移至 yingzo 并失效旧鉴权缓存。
func (s *APIKeyService) EnsureUserYingzoAppKey(ctx context.Context, user *User) (*APIKey, error) {
	if s == nil {
		return nil, ErrAppJWTAuthUnavailable
	}
	if user == nil || user.ID <= 0 {
		return nil, ErrUserNotFound
	}
	if !user.IsActive() {
		return nil, ErrAppJWTUserInactive
	}

	groupID, resolvedGroup := s.resolveAppManagedGroup(ctx, user, nil)

	var apiKey *APIKey
	if repo, ok := s.apiKeyRepo.(AppManagedAPIKeyRepository); ok && repo != nil {
		genKey, genErr := generateAppManagedInternalKey()
		if genErr != nil {
			return nil, genErr
		}
		var err error
		apiKey, err = repo.GetOrCreateAppManaged(ctx, user.ID, groupID, genKey, appManagedKeyName)
		if err != nil {
			return nil, fmt.Errorf("ensure user yingzo app key: %w", err)
		}
		if apiKey != nil && strings.TrimSpace(apiKey.Key) != "" {
			s.InvalidateAuthCacheByKey(ctx, apiKey.Key)
		}
	} else {
		apiKey = &APIKey{
			ID:      0,
			UserID:  user.ID,
			GroupID: groupID,
			Key:     "",
			Name:    appManagedKeyName,
			Status:  StatusAPIKeyActive,
			Kind:    APIKeyKindAppManaged,
			Group:   resolvedGroup,
		}
	}

	apiKey.Kind = APIKeyKindAppManaged
	if apiKey.Group == nil && resolvedGroup != nil {
		apiKey.Group = resolvedGroup
	}
	if apiKey.Group == nil && apiKey.GroupID != nil && *apiKey.GroupID > 0 && s.groupRepo != nil {
		if g, gErr := s.groupRepo.GetByID(ctx, *apiKey.GroupID); gErr == nil {
			apiKey.Group = g
		}
	}
	apiKey.User = user
	return apiKey, nil
}

// HydrateActiveTeamForAPIKey 确保通过常规路径加载的 APIKey.User 也带有最新团队归属（若尚未挂载）。
func (s *APIKeyService) HydrateActiveTeamForAPIKey(ctx context.Context, apiKey *APIKey) {
	if s == nil || s.teamAuthReader == nil || apiKey == nil || apiKey.User == nil {
		return
	}
	if apiKey.User.ActiveTeamID != nil {
		return
	}
	if membership, err := s.teamAuthReader.GetActiveMembershipByUserID(ctx, apiKey.User.ID); err == nil && membership != nil {
		AttachActiveTeamToUser(apiKey.User, membership)
	}
}

func (s *APIKeyService) resolveAppManagedGroup(ctx context.Context, user *User, preferredGroupID *int64) (*int64, *Group) {
	if s.groupRepo == nil || user == nil {
		return preferredGroupID, nil
	}
	if preferredGroupID != nil && *preferredGroupID > 0 {
		if g, err := s.groupRepo.GetByID(ctx, *preferredGroupID); err == nil && g != nil && g.IsActive() && !g.IsSubscriptionType() && user.CanBindGroup(g.ID, g.IsExclusive) {
			id := g.ID
			return &id, g
		}
	}
	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil || len(groups) == 0 {
		return nil, nil
	}

	var firstComposite *Group
	var firstEligible *Group
	for i := range groups {
		g := &groups[i]
		if !g.IsActive() || g.IsSubscriptionType() {
			continue
		}
		if !user.CanBindGroup(g.ID, g.IsExclusive) {
			continue
		}
		if g.Platform == PlatformComposite {
			// 第一优先级：精确匹配默认全模态聚合分组 yingzo
			if strings.EqualFold(strings.TrimSpace(g.Name), DefaultYingzoGroupName) {
				id := g.ID
				return &id, g
			}
			if firstComposite == nil {
				firstComposite = g
			}
			continue
		}
		if firstEligible == nil {
			firstEligible = g
		}
	}
	if firstComposite != nil {
		id := firstComposite.ID
		return &id, firstComposite
	}
	if firstEligible != nil {
		id := firstEligible.ID
		return &id, firstEligible
	}
	return nil, nil
}

func generateAppManagedInternalKey() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate app managed key: %w", err)
	}
	return appManagedKeyPrefix + hex.EncodeToString(buf), nil
}
