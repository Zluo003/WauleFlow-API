package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/redeemcode"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// GetOrCreateClientManaged 懒加载或并发幂等创建用户在指定默认外部 LLM 分组下的 client_managed Key。
func (r *apiKeyRepository) GetOrCreateClientManaged(
	ctx context.Context,
	userID int64,
	groupID int64,
	generatedKey string,
	name string,
) (*service.APIKey, error) {
	if existing, err := r.findClientManaged(ctx, userID, groupID); err == nil && existing != nil {
		return existing, nil
	} else if err != nil && !dbent.IsNotFound(err) {
		return nil, err
	}

	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		trimmedName = "WauleFlow API Key"
	}

	created, err := r.client.APIKey.Create().
		SetUserID(userID).
		SetKey(generatedKey).
		SetName(trimmedName).
		SetStatus(service.StatusAPIKeyActive).
		SetKind(service.APIKeyKindClientManaged).
		SetGroupID(groupID).
		Save(ctx)
	if err != nil {
		// 并发创建撞唯一索引 uq_api_keys_client_managed_user_group 时回查已有记录，保证严格幂等
		if existing, findErr := r.findClientManaged(ctx, userID, groupID); findErr == nil && existing != nil {
			return existing, nil
		}
		return nil, translatePersistenceError(err, nil, service.ErrAPIKeyExists)
	}

	return r.GetByID(ctx, created.ID)
}

// ResetClientManaged 在事务内将旧 client_managed Key 软删并 tombstone，然后立即签发新 Key。
func (r *apiKeyRepository) ResetClientManaged(
	ctx context.Context,
	userID int64,
	groupID int64,
	newKey string,
	name string,
) (*service.APIKey, string, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil && !errors.Is(err, dbent.ErrTxStarted) {
		return nil, "", err
	}
	exec := r.client
	if err == nil {
		defer func() { _ = tx.Rollback() }()
		exec = tx.Client()
	}

	var oldKey string
	existingList, queryErr := exec.APIKey.Query().
		Where(
			apikey.UserIDEQ(userID),
			apikey.GroupIDEQ(groupID),
			apikey.KindEQ(service.APIKeyKindClientManaged),
			apikey.DeletedAtIsNil(),
		).
		All(ctx)
	if queryErr != nil {
		return nil, "", queryErr
	}
	for _, existing := range existingList {
		if oldKey == "" && strings.TrimSpace(existing.Key) != "" {
			oldKey = existing.Key
		}
		tombstoneKey := fmt.Sprintf("__deleted__%d__%d", existing.ID, time.Now().UnixNano())
		if delErr := r.deleteWithTombstone(ctx, exec, existing.ID, tombstoneKey); delErr != nil {
			return nil, "", delErr
		}
	}

	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		trimmedName = "WauleFlow API Key"
	}

	created, createErr := exec.APIKey.Create().
		SetUserID(userID).
		SetKey(newKey).
		SetName(trimmedName).
		SetStatus(service.StatusAPIKeyActive).
		SetKind(service.APIKeyKindClientManaged).
		SetGroupID(groupID).
		Save(ctx)
	if createErr != nil {
		return nil, "", translatePersistenceError(createErr, nil, service.ErrAPIKeyExists)
	}

	if tx != nil {
		if commitErr := tx.Commit(); commitErr != nil {
			return nil, "", commitErr
		}
	}

	loaded, loadErr := r.GetByID(ctx, created.ID)
	if loadErr != nil {
		return nil, oldKey, loadErr
	}
	return loaded, oldKey, nil
}

// ListClientManagedByUserID 查询用户全部未删除的 client_managed Key。
func (r *apiKeyRepository) ListClientManagedByUserID(ctx context.Context, userID int64) ([]service.APIKey, error) {
	rows, err := r.activeQuery().
		Where(
			apikey.UserIDEQ(userID),
			apikey.KindEQ(service.APIKeyKindClientManaged),
		).
		WithGroup().
		Order(dbent.Asc(apikey.FieldID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]service.APIKey, 0, len(rows))
	for _, m := range rows {
		if item := apiKeyEntityToService(m); item != nil {
			out = append(out, *item)
		}
	}
	return out, nil
}

// HasUserRecharged 检查指定用户是否至少完成过一次有效余额充值（在线支付成功或余额卡密/后台加款核销）。
func (r *apiKeyRepository) HasUserRecharged(ctx context.Context, userID int64) (bool, error) {
	if userID <= 0 {
		return false, nil
	}
	paidOrderExists, err := r.client.PaymentOrder.Query().
		Where(
			paymentorder.UserIDEQ(userID),
			paymentorder.StatusIn(
				service.OrderStatusPaid,
				service.OrderStatusRecharging,
				service.OrderStatusCompleted,
			),
			paymentorder.AmountGT(0),
		).
		Exist(ctx)
	if err != nil {
		return false, err
	}
	if paidOrderExists {
		return true, nil
	}

	redeemedExists, err := r.client.RedeemCode.Query().
		Where(
			redeemcode.UsedByEQ(userID),
			redeemcode.StatusEQ(domain.StatusUsed),
			redeemcode.TypeIn(domain.RedeemTypeBalance, domain.AdjustmentTypeAdminBalance),
			redeemcode.ValueGT(0),
		).
		Exist(ctx)
	if err != nil {
		return false, err
	}
	return redeemedExists, nil
}

func (r *apiKeyRepository) findClientManaged(ctx context.Context, userID int64, groupID int64) (*service.APIKey, error) {
	m, err := r.activeQuery().
		Where(
			apikey.UserIDEQ(userID),
			apikey.GroupIDEQ(groupID),
			apikey.KindEQ(service.APIKeyKindClientManaged),
		).
		WithGroup().
		First(ctx)
	if err != nil {
		return nil, err
	}
	return apiKeyEntityToService(m), nil
}
