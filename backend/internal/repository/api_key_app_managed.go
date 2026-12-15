package repository

import (
	"context"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// GetOrCreateAppManaged 懒加载、原地纠偏迁移或并发幂等创建用户的隐藏 app_managed 托管 Key。
func (r *apiKeyRepository) GetOrCreateAppManaged(
	ctx context.Context,
	userID int64,
	groupID *int64,
	generatedKey string,
	name string,
) (*service.APIKey, error) {
	if existing, err := r.findAppManaged(ctx, userID, groupID); err == nil && existing != nil {
		return existing, nil
	} else if err != nil && !dbent.IsNotFound(err) {
		return nil, err
	}

	// 若目标分组明确存在，检查该用户是否遗留其他分组或无分组的活跃 app_managed Key，原地迁移避免产生孤儿 Key
	if groupID != nil && *groupID > 0 {
		existingOther, otherErr := r.activeQuery().
			Where(
				apikey.UserIDEQ(userID),
				apikey.KindEQ(service.APIKeyKindAppManaged),
				apikey.Or(
					apikey.GroupIDIsNil(),
					apikey.GroupIDNEQ(*groupID),
				),
			).
			Order(dbent.Desc(apikey.FieldUpdatedAt), dbent.Desc(apikey.FieldID)).
			First(ctx)
		if otherErr == nil && existingOther != nil {
			if _, updErr := r.client.APIKey.UpdateOneID(existingOther.ID).
				SetGroupID(*groupID).
				Save(ctx); updErr != nil {
				// 并发迁移或创建撞唯一索引时重查目标分组记录保证幂等
				if existing, findErr := r.findAppManaged(ctx, userID, groupID); findErr == nil && existing != nil {
					return existing, nil
				}
				return nil, translatePersistenceError(updErr, nil, service.ErrAPIKeyExists)
			}
			return r.GetByID(ctx, existingOther.ID)
		} else if otherErr != nil && !dbent.IsNotFound(otherErr) {
			return nil, otherErr
		}
	}

	if strings.TrimSpace(name) == "" {
		name = "WauleFlow Managed Key"
	}

	created, err := r.client.APIKey.Create().
		SetUserID(userID).
		SetKey(generatedKey).
		SetName(name).
		SetStatus(service.StatusAPIKeyActive).
		SetKind(service.APIKeyKindAppManaged).
		SetNillableGroupID(groupID).
		Save(ctx)
	if err != nil {
		// 并发创建触发部分唯一索引冲突时重查一次，确保严格幂等
		if existing, findErr := r.findAppManaged(ctx, userID, groupID); findErr == nil && existing != nil {
			return existing, nil
		}
		return nil, translatePersistenceError(err, nil, service.ErrAPIKeyExists)
	}

	return r.GetByID(ctx, created.ID)
}

func (r *apiKeyRepository) findAppManaged(ctx context.Context, userID int64, groupID *int64) (*service.APIKey, error) {
	q := r.activeQuery().Where(
		apikey.UserIDEQ(userID),
		apikey.KindEQ(service.APIKeyKindAppManaged),
	)
	if groupID != nil && *groupID > 0 {
		q = q.Where(apikey.GroupIDEQ(*groupID))
	} else {
		q = q.Where(apikey.GroupIDIsNil())
	}
	m, err := q.WithGroup().First(ctx)
	if err != nil {
		return nil, err
	}
	return apiKeyEntityToService(m), nil
}
