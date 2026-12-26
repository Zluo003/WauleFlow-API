package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const (
	affiliateCodeLength      = 12
	affiliateCodeMaxAttempts = 12
)

var affiliateCodeCharset = []byte("ABCDEFGHJKLMNPQRSTUVWXYZ23456789")

const affiliateUserOverviewSQL = `
SELECT ua.user_id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       ua.aff_code,
       COALESCE(ua.aff_rebate_rate_percent, 0)::double precision,
       (ua.aff_rebate_rate_percent IS NOT NULL) AS has_custom_rate,
       ua.aff_count,
       COALESCE(rebated.rebated_invitee_count, 0),
       (ua.aff_quota + COALESCE(matured.matured_frozen_quota, 0))::double precision,
       ua.aff_history_quota::double precision
FROM user_affiliates ua
JOIN users u ON u.id = ua.user_id
LEFT JOIN (
    SELECT user_id, COUNT(DISTINCT source_user_id)::integer AS rebated_invitee_count
    FROM user_affiliate_ledger
    WHERE action = 'accrue' AND source_user_id IS NOT NULL
    GROUP BY user_id
) rebated ON rebated.user_id = ua.user_id
LEFT JOIN (
    SELECT user_id, COALESCE(SUM(amount), 0)::double precision AS matured_frozen_quota
    FROM user_affiliate_ledger
    WHERE action = 'accrue' AND frozen_until IS NOT NULL AND frozen_until <= NOW()
    GROUP BY user_id
) matured ON matured.user_id = ua.user_id
WHERE ua.user_id = $1
LIMIT 1`

type affiliateQueryExecer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type affiliateRepository struct {
	client *dbent.Client
}

func NewAffiliateRepository(client *dbent.Client, _ *sql.DB) service.AffiliateRepository {
	return &affiliateRepository{client: client}
}

func (r *affiliateRepository) EnsureUserAffiliate(ctx context.Context, userID int64) (*service.AffiliateSummary, error) {
	if userID <= 0 {
		return nil, service.ErrUserNotFound
	}
	client := clientFromContext(ctx, r.client)
	return ensureUserAffiliateWithClient(ctx, client, userID)
}

func (r *affiliateRepository) GetAffiliateByCode(ctx context.Context, code string) (*service.AffiliateSummary, error) {
	client := clientFromContext(ctx, r.client)
	return queryAffiliateByCode(ctx, client, code)
}

func (r *affiliateRepository) BindInviter(ctx context.Context, userID, inviterID int64) (bool, error) {
	var bound bool
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, inviterID); err != nil {
			return err
		}

		res, err := txClient.ExecContext(txCtx,
			"UPDATE user_affiliates SET inviter_id = $1, updated_at = NOW() WHERE user_id = $2 AND inviter_id IS NULL",
			inviterID, userID,
		)
		if err != nil {
			return fmt.Errorf("bind inviter: %w", err)
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			bound = false
			return nil
		}

		if _, err = txClient.ExecContext(txCtx,
			"UPDATE user_affiliates SET aff_count = aff_count + 1, updated_at = NOW() WHERE user_id = $1",
			inviterID,
		); err != nil {
			return fmt.Errorf("increment inviter aff_count: %w", err)
		}
		bound = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return bound, nil
}

func (r *affiliateRepository) AccrueQuota(ctx context.Context, inviterID, inviteeUserID int64, amount float64, freezeHours int, sourceOrderID *int64) (bool, error) {
	if amount <= 0 {
		return false, nil
	}

	var applied bool
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		// freezeHours > 0: add to frozen quota; == 0: add to available quota directly
		var updateSQL string
		if freezeHours > 0 {
			updateSQL = "UPDATE user_affiliates SET aff_frozen_quota = aff_frozen_quota + $1, aff_history_quota = aff_history_quota + $1, updated_at = NOW() WHERE user_id = $2"
		} else {
			updateSQL = "UPDATE user_affiliates SET aff_quota = aff_quota + $1, aff_history_quota = aff_history_quota + $1, updated_at = NOW() WHERE user_id = $2"
		}
		res, err := txClient.ExecContext(txCtx, updateSQL, amount, inviterID)
		if err != nil {
			return err
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			applied = false
			return nil
		}

		if freezeHours > 0 {
			if _, err = txClient.ExecContext(txCtx, `
INSERT INTO user_affiliate_ledger (user_id, action, amount, source_user_id, source_order_id, frozen_until, created_at, updated_at)
VALUES ($1, 'accrue', $2, $3, $4, NOW() + make_interval(hours => $5), NOW(), NOW())`,
				inviterID, amount, inviteeUserID, nullableInt64Arg(sourceOrderID), freezeHours); err != nil {
				return fmt.Errorf("insert affiliate accrue ledger: %w", err)
			}
		} else {
			if _, err = txClient.ExecContext(txCtx, `
INSERT INTO user_affiliate_ledger (user_id, action, amount, source_user_id, source_order_id, created_at, updated_at)
VALUES ($1, 'accrue', $2, $3, $4, NOW(), NOW())`, inviterID, amount, inviteeUserID, nullableInt64Arg(sourceOrderID)); err != nil {
				return fmt.Errorf("insert affiliate accrue ledger: %w", err)
			}
		}

		applied = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return applied, nil
}

func (r *affiliateRepository) GetAccruedRebateFromInvitee(ctx context.Context, inviterID, inviteeUserID int64) (float64, error) {
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx,
		`SELECT COALESCE(SUM(amount), 0)::double precision FROM user_affiliate_ledger WHERE user_id = $1 AND source_user_id = $2 AND action = 'accrue'`,
		inviterID, inviteeUserID)
	if err != nil {
		return 0, fmt.Errorf("query accrued rebate from invitee: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var total float64
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return 0, err
		}
	}
	return total, rows.Close()
}

func (r *affiliateRepository) ThawFrozenQuota(ctx context.Context, userID int64) (float64, error) {
	var thawed float64
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		var err error
		thawed, err = thawFrozenQuotaTx(txCtx, txClient, userID)
		return err
	})
	return thawed, err
}

// thawFrozenQuotaTx moves matured frozen quota to available quota within an existing tx.
func thawFrozenQuotaTx(txCtx context.Context, txClient *dbent.Client, userID int64) (float64, error) {
	rows, err := txClient.QueryContext(txCtx, `
WITH matured AS (
    UPDATE user_affiliate_ledger
    SET frozen_until = NULL, updated_at = NOW()
    WHERE user_id = $1
      AND frozen_until IS NOT NULL
      AND frozen_until <= NOW()
    RETURNING amount
)
SELECT COALESCE(SUM(amount), 0) FROM matured`, userID)
	if err != nil {
		return 0, fmt.Errorf("thaw frozen quota: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var thawed float64
	if rows.Next() {
		if err := rows.Scan(&thawed); err != nil {
			return 0, err
		}
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if thawed <= 0 {
		return 0, nil
	}

	_, err = txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_quota = aff_quota + $1,
    aff_frozen_quota = GREATEST(aff_frozen_quota - $1, 0),
    updated_at = NOW()
WHERE user_id = $2`, thawed, userID)
	if err != nil {
		return 0, fmt.Errorf("move thawed quota: %w", err)
	}
	return thawed, nil
}

func (r *affiliateRepository) GetPendingWithdrawQuota(ctx context.Context, userID int64) (float64, error) {
	if userID <= 0 {
		return 0, nil
	}
	client := clientFromContext(ctx, r.client)
	return queryPendingWithdrawQuota(ctx, client, userID)
}

func queryPendingWithdrawQuota(ctx context.Context, client affiliateQueryExecer, userID int64) (float64, error) {
	rows, err := client.QueryContext(ctx, `
SELECT COALESCE(SUM(amount), 0)::double precision
FROM user_affiliate_withdraw_requests
WHERE user_id = $1
  AND status = 'pending'`, userID)
	if err != nil {
		return 0, fmt.Errorf("query pending withdraw quota: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var total float64
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return 0, err
		}
	}
	return total, rows.Err()
}

func (r *affiliateRepository) TransferQuotaToBalance(ctx context.Context, userID int64) (float64, float64, error) {
	res, err := r.TransferQuotaToBalanceAmount(ctx, userID, nil)
	if err != nil {
		return 0, 0, err
	}
	return res.TransferredQuota, res.Balance, nil
}

// TransferQuotaToBalanceAmount 在单一事务内先解冻到期返利，锁定 user_affiliates 行，
// 按全额（amount == nil）或指定金额（amount != nil）扣减已解冻的 aff_quota 并原子转入用户余额。
func (r *affiliateRepository) TransferQuotaToBalanceAmount(ctx context.Context, userID int64, amount *float64) (*service.AffiliateTransferResult, error) {
	if userID <= 0 {
		return nil, service.ErrUserNotFound
	}
	var result *service.AffiliateTransferResult

	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}

		// 先在事务内原子解冻已到期的冻结返利，再锁定行扣减。
		if _, err := thawFrozenQuotaTx(txCtx, txClient, userID); err != nil {
			return fmt.Errorf("thaw before transfer: %w", err)
		}

		availableQuota, err := lockAffiliateQuotaForUpdate(txCtx, txClient, userID)
		if err != nil {
			return err
		}

		var transferred float64
		if amount == nil {
			if availableQuota <= 0 {
				return service.ErrAffiliateQuotaEmpty
			}
			res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_quota = 0,
    updated_at = NOW()
WHERE user_id = $1
  AND aff_quota > 0`, userID)
			if err != nil {
				return fmt.Errorf("clear affiliate quota for transfer: %w", err)
			}
			affected, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("clear affiliate quota for transfer: %w", err)
			}
			if affected == 0 {
				return service.ErrAffiliateQuotaEmpty
			}
			transferred = availableQuota
		} else {
			reqAmount := *amount
			if reqAmount <= 0 {
				return service.ErrAffiliateTransferAmountInvalid
			}
			res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_quota = aff_quota - $1,
    updated_at = NOW()
WHERE user_id = $2
  AND aff_quota >= $1`, reqAmount, userID)
			if err != nil {
				return fmt.Errorf("deduct affiliate quota for transfer: %w", err)
			}
			affected, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("deduct affiliate quota for transfer: %w", err)
			}
			if affected == 0 {
				return service.ErrAffiliateQuotaInsufficient
			}
			transferred = reqAmount
		}

		affected, err := txClient.User.Update().
			Where(user.IDEQ(userID)).
			AddBalance(transferred).
			AddTotalRecharged(transferred).
			Save(txCtx)
		if err != nil {
			return fmt.Errorf("credit user balance by affiliate quota: %w", err)
		}
		if affected == 0 {
			return service.ErrUserNotFound
		}

		snapshot, err := queryAffiliateTransferSnapshot(txCtx, txClient, userID)
		if err != nil {
			return err
		}

		if _, err = txClient.ExecContext(txCtx, `
INSERT INTO user_affiliate_ledger (
    user_id,
    action,
    amount,
    source_user_id,
    balance_after,
    aff_quota_after,
    aff_frozen_quota_after,
    aff_history_quota_after,
    created_at,
    updated_at
)
VALUES ($1, 'transfer', $2, NULL, $3, $4, $5, $6, NOW(), NOW())`,
			userID,
			transferred,
			snapshot.BalanceAfter,
			snapshot.AvailableQuotaAfter,
			snapshot.FrozenQuotaAfter,
			snapshot.HistoryQuotaAfter,
		); err != nil {
			return fmt.Errorf("insert affiliate transfer ledger: %w", err)
		}

		result = &service.AffiliateTransferResult{
			TransferredQuota: transferred,
			Balance:          snapshot.BalanceAfter,
			RemainingQuota:   snapshot.AvailableQuotaAfter,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

func lockAffiliateQuotaForUpdate(ctx context.Context, client affiliateQueryExecer, userID int64) (float64, error) {
	rows, err := client.QueryContext(ctx, `
SELECT aff_quota::double precision
FROM user_affiliates
WHERE user_id = $1
FOR UPDATE`, userID)
	if err != nil {
		return 0, fmt.Errorf("lock affiliate quota: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, service.ErrAffiliateProfileNotFound
	}
	var quota float64
	if err := rows.Scan(&quota); err != nil {
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	return quota, nil
}

// WithdrawQuota 登记一笔线下提现。operationID 标识一次登记：同一事务内先以
// operation_id 唯一约束写入占位流水，同标识的流水已存在时不重复扣减，用户与金额
// 一致则返回该流水记录的结果（Replayed=true），不一致返回
// ErrIdempotencyKeyConflict。占位成功后先解冻已到期的冻结额度，再以
// aff_quota >= amount 为条件原子扣减并补写额度快照。可提取额度不足或用户没有
// 返利档案时返回 ErrAffiliateQuotaInsufficient，占位随事务回滚，不占用该标识。
func (r *affiliateRepository) WithdrawQuota(ctx context.Context, userID int64, amount float64, operationID string) (*service.AffiliateWithdrawResult, error) {
	if userID <= 0 {
		return nil, service.ErrUserNotFound
	}
	if amount <= 0 {
		return nil, service.ErrAffiliateWithdrawAmountInvalid
	}
	if operationID == "" {
		return nil, service.ErrIdempotencyKeyRequired
	}

	var result *service.AffiliateWithdrawResult
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		ledgerID, claimed, err := claimAffiliateWithdrawLedger(txCtx, txClient, userID, amount, operationID)
		if err != nil {
			return err
		}
		if !claimed {
			result, err = findAffiliateWithdrawByOperation(txCtx, txClient, userID, amount, operationID)
			return err
		}

		if _, err := thawFrozenQuotaTx(txCtx, txClient, userID); err != nil {
			return fmt.Errorf("thaw before withdraw: %w", err)
		}

		res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_quota = aff_quota - $1,
    updated_at = NOW()
WHERE user_id = $2
  AND aff_quota >= $1`, amount, userID)
		if err != nil {
			return fmt.Errorf("deduct affiliate quota: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("deduct affiliate quota: %w", err)
		}
		if affected == 0 {
			return service.ErrAffiliateQuotaInsufficient
		}

		snapshot, err := queryAffiliateTransferSnapshot(txCtx, txClient, userID)
		if err != nil {
			return err
		}

		if _, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliate_ledger
SET balance_after = $1,
    aff_quota_after = $2,
    aff_frozen_quota_after = $3,
    aff_history_quota_after = $4,
    updated_at = NOW()
WHERE id = $5`,
			snapshot.BalanceAfter,
			snapshot.AvailableQuotaAfter,
			snapshot.FrozenQuotaAfter,
			snapshot.HistoryQuotaAfter,
			ledgerID,
		); err != nil {
			return fmt.Errorf("record affiliate withdraw snapshot: %w", err)
		}

		result = &service.AffiliateWithdrawResult{
			LedgerID:            ledgerID,
			UserID:              userID,
			Amount:              amount,
			AvailableQuotaAfter: snapshot.AvailableQuotaAfter,
			FrozenQuotaAfter:    snapshot.FrozenQuotaAfter,
			HistoryQuotaAfter:   snapshot.HistoryQuotaAfter,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// claimAffiliateWithdrawLedger 为有返利档案的用户写入一条带 operation_id 的
// withdraw 占位流水。同标识的流水已存在或用户没有返利档案时 claimed 为 false。
// 同标识的并发事务在唯一索引上等待先写入者结束：先写入者提交后返回 claimed=false，
// 回滚后本事务继续写入。
func claimAffiliateWithdrawLedger(ctx context.Context, client affiliateQueryExecer, userID int64, amount float64, operationID string) (int64, bool, error) {
	rows, err := client.QueryContext(ctx, `
INSERT INTO user_affiliate_ledger (user_id, action, amount, operation_id, created_at, updated_at)
SELECT ua.user_id, 'withdraw', $2, $3, NOW(), NOW()
FROM user_affiliates ua
WHERE ua.user_id = $1
ON CONFLICT (operation_id) WHERE operation_id IS NOT NULL DO NOTHING
RETURNING id`, userID, amount, operationID)
	if err != nil {
		return 0, false, fmt.Errorf("claim affiliate withdraw ledger: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, false, fmt.Errorf("claim affiliate withdraw ledger: %w", err)
		}
		return 0, false, nil
	}
	var ledgerID int64
	if err := rows.Scan(&ledgerID); err != nil {
		return 0, false, err
	}
	return ledgerID, true, rows.Close()
}

// findAffiliateWithdrawByOperation 读取 operation_id 已对应的线下提现流水，
// 用户与金额一致时返回该流水记录的登记结果（Replayed=true），不一致返回
// ErrIdempotencyKeyConflict；没有对应流水说明用户没有返利档案，返回
// ErrAffiliateQuotaInsufficient。
func findAffiliateWithdrawByOperation(ctx context.Context, client affiliateQueryExecer, userID int64, amount float64, operationID string) (*service.AffiliateWithdrawResult, error) {
	rows, err := client.QueryContext(ctx, `
SELECT id,
       user_id = $2 AND action = 'withdraw' AND amount = CAST($3 AS DECIMAL(20,8)),
       user_id,
       amount::double precision,
       COALESCE(aff_quota_after, 0)::double precision,
       COALESCE(aff_frozen_quota_after, 0)::double precision,
       COALESCE(aff_history_quota_after, 0)::double precision
FROM user_affiliate_ledger
WHERE operation_id = $1`, operationID, userID, amount)
	if err != nil {
		return nil, fmt.Errorf("query affiliate withdraw by operation: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("query affiliate withdraw by operation: %w", err)
		}
		return nil, service.ErrAffiliateQuotaInsufficient
	}
	var sameRequest bool
	result := &service.AffiliateWithdrawResult{Replayed: true}
	if err := rows.Scan(
		&result.LedgerID,
		&sameRequest,
		&result.UserID,
		&result.Amount,
		&result.AvailableQuotaAfter,
		&result.FrozenQuotaAfter,
		&result.HistoryQuotaAfter,
	); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if !sameRequest {
		return nil, service.ErrIdempotencyKeyConflict
	}
	return result, nil
}

func (r *affiliateRepository) ListInvitees(ctx context.Context, inviterID int64, limit int) ([]service.AffiliateInvitee, error) {
	if limit <= 0 {
		limit = 100
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, `
SELECT ua.user_id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       ua.created_at,
       COALESCE(SUM(ual.amount), 0)::double precision AS total_rebate
FROM user_affiliates ua
LEFT JOIN users u ON u.id = ua.user_id
LEFT JOIN user_affiliate_ledger ual
       ON ual.user_id = $1
      AND ual.source_user_id = ua.user_id
      AND ual.action = 'accrue'
WHERE ua.inviter_id = $1
GROUP BY ua.user_id, u.email, u.username, ua.created_at
ORDER BY ua.created_at DESC
LIMIT $2`, inviterID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	invitees := make([]service.AffiliateInvitee, 0)
	for rows.Next() {
		var item service.AffiliateInvitee
		var createdAt time.Time
		if err := rows.Scan(&item.UserID, &item.Email, &item.Username, &createdAt, &item.TotalRebate); err != nil {
			return nil, err
		}
		item.CreatedAt = &createdAt
		invitees = append(invitees, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return invitees, nil
}

// ListUserRebateRecords 分页查询指定用户自己的返利入账（action = 'accrue'）明细。
func (r *affiliateRepository) ListUserRebateRecords(ctx context.Context, userID int64, page, pageSize int) ([]service.UserAffiliateRebateItem, int64, error) {
	if userID <= 0 {
		return []service.UserAffiliateRebateItem{}, 0, nil
	}
	client := clientFromContext(ctx, r.client)
	total, err := queryAffiliateRecordCount(ctx, client, `
SELECT COUNT(*)
FROM user_affiliate_ledger ual
WHERE ual.user_id = $1
  AND ual.action = 'accrue'`, userID)
	if err != nil {
		return nil, 0, fmt.Errorf("count user rebate records: %w", err)
	}

	offset := (page - 1) * pageSize
	rows, err := client.QueryContext(ctx, `
SELECT ual.id,
       ual.source_user_id,
       COALESCE(invitee.email, ''),
       COALESCE(invitee.username, ''),
       ual.source_order_id,
       po.amount::double precision,
       ual.amount::double precision,
       ual.frozen_until,
       ual.created_at
FROM user_affiliate_ledger ual
LEFT JOIN users invitee ON invitee.id = ual.source_user_id
LEFT JOIN payment_orders po ON po.id = ual.source_order_id
WHERE ual.user_id = $1
  AND ual.action = 'accrue'
ORDER BY ual.created_at DESC, ual.id DESC
LIMIT $2 OFFSET $3`, userID, pageSize, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list user rebate records: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.UserAffiliateRebateItem, 0)
	for rows.Next() {
		var item service.UserAffiliateRebateItem
		var inviteeID sql.NullInt64
		var orderID sql.NullInt64
		var orderAmount sql.NullFloat64
		var frozenUntil sql.NullTime
		if err := rows.Scan(
			&item.ID,
			&inviteeID,
			&item.InviteeEmail,
			&item.InviteeUsername,
			&orderID,
			&orderAmount,
			&item.RebateAmount,
			&frozenUntil,
			&item.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		item.InviteeID = nullableInt64Ptr(inviteeID)
		item.OrderID = nullableInt64Ptr(orderID)
		item.OrderAmount = nullableFloat64Ptr(orderAmount)
		item.FrozenUntil = nullableTimePtr(frozenUntil)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ListUserWithdrawalRecords 联合分页查询用户本人的支付宝提现申请、转入余额与未关联申请单的旧线下提现流水。
func (r *affiliateRepository) ListUserWithdrawalRecords(ctx context.Context, userID int64, page, pageSize int) ([]service.UserAffiliateWithdrawalItem, int64, error) {
	if userID <= 0 {
		return []service.UserAffiliateWithdrawalItem{}, 0, nil
	}
	client := clientFromContext(ctx, r.client)
	total, err := queryAffiliateRecordCount(ctx, client, `
SELECT COUNT(*)
FROM (
    SELECT r.id
    FROM user_affiliate_withdraw_requests r
    WHERE r.user_id = $1
    UNION ALL
    SELECT ual.id
    FROM user_affiliate_ledger ual
    WHERE ual.user_id = $1
      AND ual.action IN ('transfer', 'withdraw')
      AND NOT EXISTS (
          SELECT 1
          FROM user_affiliate_withdraw_requests r2
          WHERE r2.ledger_id = ual.id
      )
) combined`, userID)
	if err != nil {
		return nil, 0, fmt.Errorf("count user withdrawal records: %w", err)
	}

	offset := (page - 1) * pageSize
	rows, err := client.QueryContext(ctx, `
SELECT id,
       record_type,
       channel,
       amount,
       alipay_account,
       alipay_real_name,
       status,
       admin_note,
       processed_at,
       created_at
FROM (
    SELECT r.id,
           'alipay_withdraw'::text AS record_type,
           r.channel::text AS channel,
           r.amount::double precision AS amount,
           r.alipay_account::text AS alipay_account,
           r.alipay_real_name::text AS alipay_real_name,
           r.status::text AS status,
           r.admin_note::text AS admin_note,
           r.processed_at AS processed_at,
           r.created_at AS created_at
    FROM user_affiliate_withdraw_requests r
    WHERE r.user_id = $1
    UNION ALL
    SELECT ual.id,
           CASE WHEN ual.action = 'transfer' THEN 'balance_transfer' ELSE 'offline_withdraw' END::text AS record_type,
           CASE WHEN ual.action = 'transfer' THEN 'balance' ELSE 'offline' END::text AS channel,
           ual.amount::double precision AS amount,
           ''::text AS alipay_account,
           ''::text AS alipay_real_name,
           'completed'::text AS status,
           ''::text AS admin_note,
           ual.created_at AS processed_at,
           ual.created_at AS created_at
    FROM user_affiliate_ledger ual
    WHERE ual.user_id = $1
      AND ual.action IN ('transfer', 'withdraw')
      AND NOT EXISTS (
          SELECT 1
          FROM user_affiliate_withdraw_requests r2
          WHERE r2.ledger_id = ual.id
      )
) combined
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3`, userID, pageSize, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list user withdrawal records: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.UserAffiliateWithdrawalItem, 0)
	for rows.Next() {
		var item service.UserAffiliateWithdrawalItem
		var processedAt sql.NullTime
		if err := rows.Scan(
			&item.ID,
			&item.RecordType,
			&item.Channel,
			&item.Amount,
			&item.AlipayAccount,
			&item.AlipayRealName,
			&item.Status,
			&item.AdminNote,
			&processedAt,
			&item.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		item.ProcessedAt = nullableTimePtr(processedAt)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// CreateWithdrawRequest 在单一事务内解冻到期返利、锁行扣减已解冻 aff_quota 并写入 pending 支付宝提现申请。
func (r *affiliateRepository) CreateWithdrawRequest(ctx context.Context, userID int64, amount float64, alipayAccount, alipayRealName string) (*service.AffiliateWithdrawRequestResult, error) {
	if userID <= 0 {
		return nil, service.ErrUserNotFound
	}
	var result *service.AffiliateWithdrawRequestResult

	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}
		if _, err := thawFrozenQuotaTx(txCtx, txClient, userID); err != nil {
			return fmt.Errorf("thaw before withdraw request: %w", err)
		}
		if _, err := lockAffiliateQuotaForUpdate(txCtx, txClient, userID); err != nil {
			return err
		}

		remainingQuota, deducted, err := deductAffiliateQuotaReturning(txCtx, txClient, userID, amount)
		if err != nil {
			return err
		}
		if !deducted {
			return service.ErrAffiliateQuotaInsufficient
		}

		inserted, err := insertAlipayWithdrawRequest(txCtx, txClient, userID, amount, alipayAccount, alipayRealName)
		if err != nil {
			return err
		}

		pendingTotal, err := queryPendingWithdrawQuota(txCtx, txClient, userID)
		if err != nil {
			return err
		}
		inserted.RemainingQuota = remainingQuota
		inserted.PendingWithdrawQuota = pendingTotal
		result = inserted
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func deductAffiliateQuotaReturning(ctx context.Context, client affiliateQueryExecer, userID int64, amount float64) (float64, bool, error) {
	rows, err := client.QueryContext(ctx, `
UPDATE user_affiliates
SET aff_quota = aff_quota - $1,
    updated_at = NOW()
WHERE user_id = $2
  AND aff_quota >= $1
RETURNING aff_quota::double precision`, amount, userID)
	if err != nil {
		return 0, false, fmt.Errorf("deduct affiliate quota for withdraw request: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, false, err
		}
		return 0, false, nil
	}
	var remaining float64
	if err := rows.Scan(&remaining); err != nil {
		return 0, false, err
	}
	if err := rows.Close(); err != nil {
		return 0, false, err
	}
	return remaining, true, nil
}

func insertAlipayWithdrawRequest(ctx context.Context, client affiliateQueryExecer, userID int64, amount float64, alipayAccount, alipayRealName string) (*service.AffiliateWithdrawRequestResult, error) {
	rows, err := client.QueryContext(ctx, `
INSERT INTO user_affiliate_withdraw_requests (
    user_id,
    channel,
    amount,
    alipay_account,
    alipay_real_name,
    status,
    admin_note,
    created_at,
    updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, '', NOW(), NOW())
RETURNING id,
          user_id,
          channel,
          amount::double precision,
          alipay_account,
          alipay_real_name,
          status,
          admin_note,
          created_at,
          updated_at`,
		userID,
		service.AffiliateWithdrawChannelAlipay,
		amount,
		alipayAccount,
		alipayRealName,
		service.AffiliateWithdrawStatusPending,
	)
	if err != nil {
		return nil, fmt.Errorf("insert affiliate withdraw request: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("insert affiliate withdraw request: no row returned")
	}
	var out service.AffiliateWithdrawRequestResult
	if err := rows.Scan(
		&out.ID,
		&out.UserID,
		&out.Channel,
		&out.Amount,
		&out.AlipayAccount,
		&out.AlipayRealName,
		&out.Status,
		&out.AdminNote,
		&out.CreatedAt,
		&out.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListAdminWithdrawRequests 分页查询管理端支付宝提现申请列表。
func (r *affiliateRepository) ListAdminWithdrawRequests(ctx context.Context, filter service.AffiliateWithdrawRequestFilter) ([]service.AffiliateWithdrawRequestRecord, int64, error) {
	client := clientFromContext(ctx, r.client)
	clauses := make([]string, 0, 4)
	args := make([]any, 0, 6)

	if filter.Status != "" {
		args = append(args, filter.Status)
		clauses = append(clauses, fmt.Sprintf("r.status = $%d", len(args)))
	}
	if filter.StartAt != nil {
		args = append(args, *filter.StartAt)
		clauses = append(clauses, fmt.Sprintf("r.created_at >= $%d", len(args)))
	}
	if filter.EndAt != nil {
		args = append(args, *filter.EndAt)
		clauses = append(clauses, fmt.Sprintf("r.created_at <= $%d", len(args)))
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		args = append(args, "%"+strings.ToLower(search)+"%")
		p := len(args)
		clauses = append(clauses, fmt.Sprintf(
			"(LOWER(COALESCE(u.email, '')) LIKE $%d OR LOWER(COALESCE(u.username, '')) LIKE $%d OR LOWER(r.alipay_account) LIKE $%d OR LOWER(r.alipay_real_name) LIKE $%d OR r.id::text LIKE $%d OR r.user_id::text LIKE $%d)",
			p, p, p, p, p, p,
		))
	}

	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}

	const baseFrom = `
FROM user_affiliate_withdraw_requests r
JOIN users u ON u.id = r.user_id
LEFT JOIN users admin_u ON admin_u.id = r.processed_by`

	total, err := queryAffiliateRecordCount(ctx, client, "SELECT COUNT(*) "+baseFrom+where, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count admin withdraw requests: %w", err)
	}

	offset := (filter.Page - 1) * filter.PageSize
	args = append(args, filter.PageSize, offset)
	rows, err := client.QueryContext(ctx, `
SELECT r.id,
       r.user_id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       r.channel,
       r.amount::double precision,
       r.alipay_account,
       r.alipay_real_name,
       r.status,
       r.admin_note,
       r.processed_by,
       COALESCE(admin_u.email, ''),
       r.processed_at,
       r.ledger_id,
       r.created_at,
       r.updated_at
`+baseFrom+where+`
ORDER BY r.created_at DESC, r.id DESC
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list admin withdraw requests: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.AffiliateWithdrawRequestRecord, 0)
	for rows.Next() {
		item, scanErr := scanAdminWithdrawRequestRow(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// MarkWithdrawRequestPaid 事务内锁定申请单与用户返利档案，写入 withdraw 账本快照并将状态置为 paid。
func (r *affiliateRepository) MarkWithdrawRequestPaid(ctx context.Context, requestID, adminUserID int64, adminNote string) (*service.AffiliateWithdrawRequestRecord, error) {
	var updated *service.AffiliateWithdrawRequestRecord
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		locked, err := lockWithdrawRequestForUpdate(txCtx, txClient, requestID)
		if err != nil {
			return err
		}
		if locked.status != service.AffiliateWithdrawStatusPending {
			return service.ErrAffiliateWithdrawAlreadyProcessed
		}

		// 锁定 user_affiliates 行保证账本快照一致性（申请提交时已扣减 aff_quota，此处不再重复扣减）。
		if _, err := lockAffiliateQuotaForUpdate(txCtx, txClient, locked.userID); err != nil {
			return err
		}

		snapshot, err := queryAffiliateTransferSnapshot(txCtx, txClient, locked.userID)
		if err != nil {
			return err
		}

		ledgerID, err := insertAffiliateWithdrawLedgerWithSnapshot(txCtx, txClient, locked.userID, locked.amount, snapshot)
		if err != nil {
			return err
		}

		if _, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliate_withdraw_requests
SET status = $1,
    admin_note = $2,
    processed_by = $3,
    processed_at = NOW(),
    ledger_id = $4,
    updated_at = NOW()
WHERE id = $5`,
			service.AffiliateWithdrawStatusPaid,
			adminNote,
			adminUserID,
			ledgerID,
			requestID,
		); err != nil {
			return fmt.Errorf("mark withdraw request paid: %w", err)
		}

		updated, err = queryAdminWithdrawRequestByID(txCtx, txClient, requestID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// RejectWithdrawRequest 事务内锁定申请单与用户返利档案，将状态置为 rejected 并原子退回 aff_quota。
func (r *affiliateRepository) RejectWithdrawRequest(ctx context.Context, requestID, adminUserID int64, adminNote string) (*service.AffiliateWithdrawRequestRecord, error) {
	var updated *service.AffiliateWithdrawRequestRecord
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		locked, err := lockWithdrawRequestForUpdate(txCtx, txClient, requestID)
		if err != nil {
			return err
		}
		if locked.status != service.AffiliateWithdrawStatusPending {
			return service.ErrAffiliateWithdrawAlreadyProcessed
		}

		if _, err := lockAffiliateQuotaForUpdate(txCtx, txClient, locked.userID); err != nil {
			return err
		}

		res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_quota = aff_quota + $1,
    updated_at = NOW()
WHERE user_id = $2`, locked.amount, locked.userID)
		if err != nil {
			return fmt.Errorf("refund affiliate quota on reject: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("refund affiliate quota on reject: %w", err)
		}
		if affected == 0 {
			return service.ErrAffiliateProfileNotFound
		}

		if _, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliate_withdraw_requests
SET status = $1,
    admin_note = $2,
    processed_by = $3,
    processed_at = NOW(),
    updated_at = NOW()
WHERE id = $4`,
			service.AffiliateWithdrawStatusRejected,
			adminNote,
			adminUserID,
			requestID,
		); err != nil {
			return fmt.Errorf("mark withdraw request rejected: %w", err)
		}

		updated, err = queryAdminWithdrawRequestByID(txCtx, txClient, requestID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

type lockedWithdrawRequest struct {
	userID int64
	amount float64
	status string
}

func lockWithdrawRequestForUpdate(ctx context.Context, client affiliateQueryExecer, requestID int64) (*lockedWithdrawRequest, error) {
	rows, err := client.QueryContext(ctx, `
SELECT user_id,
       amount::double precision,
       status
FROM user_affiliate_withdraw_requests
WHERE id = $1
FOR UPDATE`, requestID)
	if err != nil {
		return nil, fmt.Errorf("lock withdraw request: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrAffiliateWithdrawRequestNotFound
	}
	var out lockedWithdrawRequest
	if err := rows.Scan(&out.userID, &out.amount, &out.status); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return &out, nil
}

func insertAffiliateWithdrawLedgerWithSnapshot(ctx context.Context, client affiliateQueryExecer, userID int64, amount float64, snapshot *affiliateTransferSnapshot) (int64, error) {
	rows, err := client.QueryContext(ctx, `
INSERT INTO user_affiliate_ledger (
    user_id,
    action,
    amount,
    source_user_id,
    balance_after,
    aff_quota_after,
    aff_frozen_quota_after,
    aff_history_quota_after,
    created_at,
    updated_at
)
VALUES ($1, 'withdraw', $2, NULL, $3, $4, $5, $6, NOW(), NOW())
RETURNING id`,
		userID,
		amount,
		snapshot.BalanceAfter,
		snapshot.AvailableQuotaAfter,
		snapshot.FrozenQuotaAfter,
		snapshot.HistoryQuotaAfter,
	)
	if err != nil {
		return 0, fmt.Errorf("insert affiliate withdraw ledger: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, fmt.Errorf("insert affiliate withdraw ledger: no id returned")
	}
	var ledgerID int64
	if err := rows.Scan(&ledgerID); err != nil {
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	return ledgerID, nil
}

func queryAdminWithdrawRequestByID(ctx context.Context, client affiliateQueryExecer, requestID int64) (*service.AffiliateWithdrawRequestRecord, error) {
	rows, err := client.QueryContext(ctx, `
SELECT r.id,
       r.user_id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       r.channel,
       r.amount::double precision,
       r.alipay_account,
       r.alipay_real_name,
       r.status,
       r.admin_note,
       r.processed_by,
       COALESCE(admin_u.email, ''),
       r.processed_at,
       r.ledger_id,
       r.created_at,
       r.updated_at
FROM user_affiliate_withdraw_requests r
JOIN users u ON u.id = r.user_id
LEFT JOIN users admin_u ON admin_u.id = r.processed_by
WHERE r.id = $1
LIMIT 1`, requestID)
	if err != nil {
		return nil, fmt.Errorf("query withdraw request by id: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrAffiliateWithdrawRequestNotFound
	}
	item, err := scanAdminWithdrawRequestRow(rows)
	if err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return &item, nil
}

func scanAdminWithdrawRequestRow(rows *sql.Rows) (service.AffiliateWithdrawRequestRecord, error) {
	var item service.AffiliateWithdrawRequestRecord
	var processedBy sql.NullInt64
	var processedAt sql.NullTime
	var ledgerID sql.NullInt64
	if err := rows.Scan(
		&item.ID,
		&item.UserID,
		&item.UserEmail,
		&item.Username,
		&item.Channel,
		&item.Amount,
		&item.AlipayAccount,
		&item.AlipayRealName,
		&item.Status,
		&item.AdminNote,
		&processedBy,
		&item.ProcessedByEmail,
		&processedAt,
		&ledgerID,
		&item.CreatedAt,
		&item.UpdatedAt,
	); err != nil {
		return service.AffiliateWithdrawRequestRecord{}, err
	}
	item.ProcessedBy = nullableInt64Ptr(processedBy)
	item.ProcessedAt = nullableTimePtr(processedAt)
	item.LedgerID = nullableInt64Ptr(ledgerID)
	return item, nil
}

func (r *affiliateRepository) ListAffiliateInviteRecords(ctx context.Context, filter service.AffiliateRecordFilter) ([]service.AffiliateInviteRecord, int64, error) {
	client := clientFromContext(ctx, r.client)
	where, args := buildAffiliateRecordWhere(filter, "ua.created_at", []string{
		"inviter.email", "inviter.username", "invitee.email", "invitee.username",
		"ua.inviter_id::text", "ua.user_id::text", "inviter_aff.aff_code",
	})

	total, err := queryAffiliateRecordCount(ctx, client, `
SELECT COUNT(*)
FROM user_affiliates ua
JOIN users invitee ON invitee.id = ua.user_id
JOIN users inviter ON inviter.id = ua.inviter_id
JOIN user_affiliates inviter_aff ON inviter_aff.user_id = ua.inviter_id
`+where, args...)
	if err != nil {
		return nil, 0, err
	}

	orderBy := buildAffiliateRecordOrderBy(filter, map[string]string{
		"inviter":      "inviter.email",
		"invitee":      "invitee.email",
		"aff_code":     "inviter_aff.aff_code",
		"total_rebate": "total_rebate",
		"created_at":   "ua.created_at",
	}, "ua.created_at")
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := client.QueryContext(ctx, `
SELECT ua.inviter_id,
       COALESCE(inviter.email, ''),
       COALESCE(inviter.username, ''),
       ua.user_id,
       COALESCE(invitee.email, ''),
       COALESCE(invitee.username, ''),
       COALESCE(inviter_aff.aff_code, ''),
       COALESCE(SUM(ual.amount), 0)::double precision AS total_rebate,
       ua.created_at
FROM user_affiliates ua
JOIN users invitee ON invitee.id = ua.user_id
JOIN users inviter ON inviter.id = ua.inviter_id
JOIN user_affiliates inviter_aff ON inviter_aff.user_id = ua.inviter_id
LEFT JOIN user_affiliate_ledger ual
       ON ual.user_id = ua.inviter_id
      AND ual.source_user_id = ua.user_id
      AND ual.action = 'accrue'
`+where+`
GROUP BY ua.inviter_id, inviter.email, inviter.username, ua.user_id, invitee.email, invitee.username, inviter_aff.aff_code, ua.created_at
`+orderBy+`
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.AffiliateInviteRecord, 0)
	for rows.Next() {
		var item service.AffiliateInviteRecord
		if err := rows.Scan(
			&item.InviterID,
			&item.InviterEmail,
			&item.InviterUsername,
			&item.InviteeID,
			&item.InviteeEmail,
			&item.InviteeUsername,
			&item.AffCode,
			&item.TotalRebate,
			&item.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *affiliateRepository) ListAffiliateRebateRecords(ctx context.Context, filter service.AffiliateRecordFilter) ([]service.AffiliateRebateRecord, int64, error) {
	client := clientFromContext(ctx, r.client)
	where, args := buildAffiliateRecordWhere(filter, "ual.created_at", []string{
		"inviter.email", "inviter.username", "invitee.email", "invitee.username",
		"po.id::text", "po.out_trade_no", "po.payment_type", "po.status",
	})
	// 返利记录列出全部 accrue 流水：非订单来源的流水没有订单，被邀请人账号
	// 删除后 source_user_id 为 NULL，这两类行都保留。
	baseJoin := `
FROM user_affiliate_ledger ual
JOIN users inviter ON inviter.id = ual.user_id
LEFT JOIN users invitee ON invitee.id = ual.source_user_id
LEFT JOIN payment_orders po ON po.id = ual.source_order_id
WHERE ual.action = 'accrue'`
	if where != "" {
		where = strings.Replace(where, "WHERE ", " AND ", 1)
	}

	total, err := queryAffiliateRecordCount(ctx, client, "SELECT COUNT(*) "+baseJoin+where, args...)
	if err != nil {
		return nil, 0, err
	}

	orderBy := buildAffiliateRecordOrderBy(filter, map[string]string{
		"order":         "po.id",
		"inviter":       "inviter.email",
		"invitee":       "invitee.email",
		"order_amount":  "po.amount",
		"pay_amount":    "po.pay_amount",
		"rebate_amount": "ual.amount",
		"payment_type":  "po.payment_type",
		"order_status":  "po.status",
		"created_at":    "ual.created_at",
	}, "ual.created_at")
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := client.QueryContext(ctx, `
SELECT po.id,
       COALESCE(po.out_trade_no, ''),
       ual.user_id,
       COALESCE(inviter.email, ''),
       COALESCE(inviter.username, ''),
       ual.source_user_id,
       COALESCE(invitee.email, ''),
       COALESCE(invitee.username, ''),
       po.amount::double precision,
       po.pay_amount::double precision,
       ual.amount::double precision,
       COALESCE(po.payment_type, ''),
       COALESCE(po.status, ''),
       ual.created_at
`+baseJoin+where+`
`+orderBy+`
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.AffiliateRebateRecord, 0)
	for rows.Next() {
		var item service.AffiliateRebateRecord
		var orderID sql.NullInt64
		var inviteeID sql.NullInt64
		var orderAmount sql.NullFloat64
		var payAmount sql.NullFloat64
		if err := rows.Scan(
			&orderID,
			&item.OutTradeNo,
			&item.InviterID,
			&item.InviterEmail,
			&item.InviterUsername,
			&inviteeID,
			&item.InviteeEmail,
			&item.InviteeUsername,
			&orderAmount,
			&payAmount,
			&item.RebateAmount,
			&item.PaymentType,
			&item.OrderStatus,
			&item.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		item.OrderID = nullableInt64Ptr(orderID)
		item.InviteeID = nullableInt64Ptr(inviteeID)
		item.OrderAmount = nullableFloat64Ptr(orderAmount)
		item.PayAmount = nullableFloat64Ptr(payAmount)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *affiliateRepository) ListAffiliateTransferRecords(ctx context.Context, filter service.AffiliateRecordFilter) ([]service.AffiliateTransferRecord, int64, error) {
	client := clientFromContext(ctx, r.client)
	where, args := buildAffiliateRecordWhere(filter, "ual.created_at", []string{
		"u.email", "u.username", "u.id::text",
	})
	baseJoin := `
FROM user_affiliate_ledger ual
JOIN users u ON u.id = ual.user_id
WHERE ual.action IN ('transfer', 'withdraw')`
	if where != "" {
		where = strings.Replace(where, "WHERE ", " AND ", 1)
	}

	total, err := queryAffiliateRecordCount(ctx, client, "SELECT COUNT(*) "+baseJoin+where, args...)
	if err != nil {
		return nil, 0, err
	}

	orderBy := buildAffiliateRecordOrderBy(filter, map[string]string{
		"user":                  "u.email",
		"action":                "ual.action",
		"amount":                "ual.amount",
		"balance_after":         "ual.balance_after",
		"available_quota_after": "ual.aff_quota_after",
		"frozen_quota_after":    "ual.aff_frozen_quota_after",
		"history_quota_after":   "ual.aff_history_quota_after",
		"created_at":            "ual.created_at",
	}, "ual.created_at")
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := client.QueryContext(ctx, `
SELECT ual.id,
       ual.action,
       ual.user_id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       ual.amount::double precision,
       ual.balance_after::double precision,
       ual.aff_quota_after::double precision,
       ual.aff_frozen_quota_after::double precision,
       ual.aff_history_quota_after::double precision,
       ual.created_at
`+baseJoin+where+`
`+orderBy+`
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.AffiliateTransferRecord, 0)
	for rows.Next() {
		var item service.AffiliateTransferRecord
		var balanceAfter sql.NullFloat64
		var availableQuotaAfter sql.NullFloat64
		var frozenQuotaAfter sql.NullFloat64
		var historyQuotaAfter sql.NullFloat64
		if err := rows.Scan(
			&item.LedgerID,
			&item.Action,
			&item.UserID,
			&item.UserEmail,
			&item.Username,
			&item.Amount,
			&balanceAfter,
			&availableQuotaAfter,
			&frozenQuotaAfter,
			&historyQuotaAfter,
			&item.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		item.BalanceAfter = nullableFloat64Ptr(balanceAfter)
		item.AvailableQuotaAfter = nullableFloat64Ptr(availableQuotaAfter)
		item.FrozenQuotaAfter = nullableFloat64Ptr(frozenQuotaAfter)
		item.HistoryQuotaAfter = nullableFloat64Ptr(historyQuotaAfter)
		item.SnapshotAvailable = balanceAfter.Valid &&
			availableQuotaAfter.Valid &&
			frozenQuotaAfter.Valid &&
			historyQuotaAfter.Valid
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *affiliateRepository) GetAffiliateUserOverview(ctx context.Context, userID int64) (*service.AffiliateUserOverview, error) {
	if userID <= 0 {
		return nil, service.ErrUserNotFound
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, affiliateUserOverviewSQL, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrUserNotFound
	}

	var overview service.AffiliateUserOverview
	var customRate float64
	var hasCustomRate bool
	if err := rows.Scan(
		&overview.UserID,
		&overview.Email,
		&overview.Username,
		&overview.AffCode,
		&customRate,
		&hasCustomRate,
		&overview.InvitedCount,
		&overview.RebatedInviteeCount,
		&overview.AvailableQuota,
		&overview.HistoryQuota,
	); err != nil {
		return nil, err
	}
	if hasCustomRate {
		overview.RebateRatePercent = customRate
		overview.RebateRateCustom = true
	}
	return &overview, rows.Err()
}

func buildAffiliateRecordWhere(filter service.AffiliateRecordFilter, timeColumn string, searchColumns []string) (string, []any) {
	clauses := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if filter.StartAt != nil {
		args = append(args, *filter.StartAt)
		clauses = append(clauses, fmt.Sprintf("%s >= $%d", timeColumn, len(args)))
	}
	if filter.EndAt != nil {
		args = append(args, *filter.EndAt)
		clauses = append(clauses, fmt.Sprintf("%s <= $%d", timeColumn, len(args)))
	}
	search := strings.TrimSpace(filter.Search)
	if search != "" && len(searchColumns) > 0 {
		args = append(args, "%"+strings.ToLower(search)+"%")
		parts := make([]string, 0, len(searchColumns))
		for _, col := range searchColumns {
			parts = append(parts, fmt.Sprintf("LOWER(%s) LIKE $%d", col, len(args)))
		}
		clauses = append(clauses, "("+strings.Join(parts, " OR ")+")")
	}
	if len(clauses) == 0 {
		return "", args
	}
	return "WHERE " + strings.Join(clauses, " AND "), args
}

func buildAffiliateRecordOrderBy(filter service.AffiliateRecordFilter, sortColumns map[string]string, fallbackColumn string) string {
	column := sortColumns[filter.SortBy]
	if column == "" {
		column = fallbackColumn
	}
	direction := "DESC"
	if !filter.SortDesc {
		direction = "ASC"
	}
	return "ORDER BY " + column + " " + direction + " NULLS LAST"
}

func queryAffiliateRecordCount(ctx context.Context, client affiliateQueryExecer, query string, args ...any) (int64, error) {
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		return 0, err
	}
	return total, rows.Err()
}

func (r *affiliateRepository) withTx(ctx context.Context, fn func(txCtx context.Context, txClient *dbent.Client) error) error {
	if tx := dbent.TxFromContext(ctx); tx != nil {
		return fn(ctx, tx.Client())
	}

	tx, err := r.client.Tx(ctx)
	if err != nil {
		return fmt.Errorf("begin affiliate transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	txCtx := dbent.NewTxContext(ctx, tx)
	if err := fn(txCtx, tx.Client()); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit affiliate transaction: %w", err)
	}
	return nil
}

func ensureUserAffiliateWithClient(ctx context.Context, client affiliateQueryExecer, userID int64) (*service.AffiliateSummary, error) {
	summary, err := queryAffiliateByUserID(ctx, client, userID)
	if err == nil {
		return summary, nil
	}
	if !errors.Is(err, service.ErrAffiliateProfileNotFound) {
		return nil, err
	}

	for i := 0; i < affiliateCodeMaxAttempts; i++ {
		code, codeErr := generateAffiliateCode()
		if codeErr != nil {
			return nil, codeErr
		}
		_, insertErr := client.ExecContext(ctx, `
INSERT INTO user_affiliates (user_id, aff_code, created_at, updated_at)
VALUES ($1, $2, NOW(), NOW())
ON CONFLICT (user_id) DO NOTHING`, userID, code)
		if insertErr == nil {
			break
		}
		if isAffiliateUniqueViolation(insertErr) {
			continue
		}
		return nil, insertErr
	}

	return queryAffiliateByUserID(ctx, client, userID)
}

func queryAffiliateByUserID(ctx context.Context, client affiliateQueryExecer, userID int64) (*service.AffiliateSummary, error) {
	rows, err := client.QueryContext(ctx, `
SELECT user_id,
       aff_code,
       aff_code_custom,
       aff_rebate_rate_percent,
       inviter_id,
       aff_count,
       aff_quota::double precision,
       aff_frozen_quota::double precision,
       aff_history_quota::double precision,
       created_at,
       updated_at
FROM user_affiliates
WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrAffiliateProfileNotFound
	}

	var out service.AffiliateSummary
	var inviterID sql.NullInt64
	var rebateRate sql.NullFloat64
	if err := rows.Scan(
		&out.UserID,
		&out.AffCode,
		&out.AffCodeCustom,
		&rebateRate,
		&inviterID,
		&out.AffCount,
		&out.AffQuota,
		&out.AffFrozenQuota,
		&out.AffHistoryQuota,
		&out.CreatedAt,
		&out.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if inviterID.Valid {
		out.InviterID = &inviterID.Int64
	}
	if rebateRate.Valid {
		v := rebateRate.Float64
		out.AffRebateRatePercent = &v
	}
	return &out, nil
}

func queryAffiliateByCode(ctx context.Context, client affiliateQueryExecer, code string) (*service.AffiliateSummary, error) {
	rows, err := client.QueryContext(ctx, `
SELECT user_id,
       aff_code,
       aff_code_custom,
       aff_rebate_rate_percent,
       inviter_id,
       aff_count,
       aff_quota::double precision,
       aff_frozen_quota::double precision,
       aff_history_quota::double precision,
       created_at,
       updated_at
FROM user_affiliates
WHERE aff_code = $1
LIMIT 1`, strings.ToUpper(strings.TrimSpace(code)))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrAffiliateProfileNotFound
	}

	var out service.AffiliateSummary
	var inviterID sql.NullInt64
	var rebateRate sql.NullFloat64
	if err := rows.Scan(
		&out.UserID,
		&out.AffCode,
		&out.AffCodeCustom,
		&rebateRate,
		&inviterID,
		&out.AffCount,
		&out.AffQuota,
		&out.AffFrozenQuota,
		&out.AffHistoryQuota,
		&out.CreatedAt,
		&out.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if inviterID.Valid {
		out.InviterID = &inviterID.Int64
	}
	if rebateRate.Valid {
		v := rebateRate.Float64
		out.AffRebateRatePercent = &v
	}
	return &out, nil
}

type affiliateTransferSnapshot struct {
	BalanceAfter        float64
	AvailableQuotaAfter float64
	FrozenQuotaAfter    float64
	HistoryQuotaAfter   float64
}

func queryAffiliateTransferSnapshot(ctx context.Context, client affiliateQueryExecer, userID int64) (*affiliateTransferSnapshot, error) {
	rows, err := client.QueryContext(ctx, `
SELECT u.balance::double precision,
       ua.aff_quota::double precision,
       ua.aff_frozen_quota::double precision,
       ua.aff_history_quota::double precision
FROM users u
JOIN user_affiliates ua ON ua.user_id = u.id
WHERE u.id = $1
LIMIT 1`, userID)
	if err != nil {
		return nil, fmt.Errorf("query affiliate transfer snapshot: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrUserNotFound
	}

	var snapshot affiliateTransferSnapshot
	if err := rows.Scan(
		&snapshot.BalanceAfter,
		&snapshot.AvailableQuotaAfter,
		&snapshot.FrozenQuotaAfter,
		&snapshot.HistoryQuotaAfter,
	); err != nil {
		return nil, err
	}
	return &snapshot, rows.Err()
}

func nullableFloat64Ptr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	return &v.Float64
}

func nullableInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

func nullableTimePtr(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time
	return &t
}

func generateAffiliateCode() (string, error) {
	buf := make([]byte, affiliateCodeLength)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate affiliate code: %w", err)
	}
	for i := range buf {
		buf[i] = affiliateCodeCharset[int(buf[i])%len(affiliateCodeCharset)]
	}
	return string(buf), nil
}

func isAffiliateUniqueViolation(err error) bool {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		return string(pqErr.Code) == "23505"
	}
	return false
}

// UpdateUserAffCode 改写用户的邀请码（自定义专属邀请码）。
// 唯一性冲突返回 ErrAffiliateCodeTaken。
func (r *affiliateRepository) UpdateUserAffCode(ctx context.Context, userID int64, newCode string) error {
	if userID <= 0 {
		return service.ErrUserNotFound
	}
	code := strings.ToUpper(strings.TrimSpace(newCode))
	if code == "" {
		return service.ErrAffiliateCodeInvalid
	}

	return r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}
		res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_code = $1,
    aff_code_custom = true,
    updated_at = NOW()
WHERE user_id = $2`, code, userID)
		if err != nil {
			if isAffiliateUniqueViolation(err) {
				return service.ErrAffiliateCodeTaken
			}
			return fmt.Errorf("update aff_code: %w", err)
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return service.ErrUserNotFound
		}
		return nil
	})
}

// ResetUserAffCode 把 aff_code 还原为系统随机码，并清除 aff_code_custom 标记。
func (r *affiliateRepository) ResetUserAffCode(ctx context.Context, userID int64) (string, error) {
	if userID <= 0 {
		return "", service.ErrUserNotFound
	}
	var newCode string
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}
		for i := 0; i < affiliateCodeMaxAttempts; i++ {
			candidate, codeErr := generateAffiliateCode()
			if codeErr != nil {
				return codeErr
			}
			res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_code = $1,
    aff_code_custom = false,
    updated_at = NOW()
WHERE user_id = $2`, candidate, userID)
			if err != nil {
				if isAffiliateUniqueViolation(err) {
					continue
				}
				return fmt.Errorf("reset aff_code: %w", err)
			}
			affected, _ := res.RowsAffected()
			if affected == 0 {
				return service.ErrUserNotFound
			}
			newCode = candidate
			return nil
		}
		return fmt.Errorf("reset aff_code: exhausted attempts")
	})
	if err != nil {
		return "", err
	}
	return newCode, nil
}

// SetUserRebateRate 设置或清除用户专属返利比例。ratePercent==nil 表示清除（沿用全局）。
func (r *affiliateRepository) SetUserRebateRate(ctx context.Context, userID int64, ratePercent *float64) error {
	if userID <= 0 {
		return service.ErrUserNotFound
	}
	return r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}
		// nullableArg lets us use a single UPDATE for both "set value" and
		// "clear" cases — database/sql converts nil interface{} to SQL NULL.
		res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_rebate_rate_percent = $1,
    updated_at = NOW()
WHERE user_id = $2`, nullableArg(ratePercent), userID)
		if err != nil {
			return fmt.Errorf("set aff_rebate_rate_percent: %w", err)
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return service.ErrUserNotFound
		}
		return nil
	})
}

// BatchSetUserRebateRate 批量为多个用户设置专属比例（nil 清除）。
func (r *affiliateRepository) BatchSetUserRebateRate(ctx context.Context, userIDs []int64, ratePercent *float64) error {
	if len(userIDs) == 0 {
		return nil
	}
	return r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		for _, uid := range userIDs {
			if uid <= 0 {
				continue
			}
			if _, err := ensureUserAffiliateWithClient(txCtx, txClient, uid); err != nil {
				return err
			}
		}
		_, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_rebate_rate_percent = $1,
    updated_at = NOW()
WHERE user_id = ANY($2)`, nullableArg(ratePercent), pq.Array(userIDs))
		if err != nil {
			return fmt.Errorf("batch set aff_rebate_rate_percent: %w", err)
		}
		return nil
	})
}

// nullableArg unwraps a *float64 into an interface{} suitable for SQL parameter
// binding: nil pointer → SQL NULL, non-nil → the float value.
func nullableArg(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableInt64Arg(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

// ListUsersWithCustomSettings 列出有专属配置（自定义码或专属比例）的用户。
//
// 单一查询同时处理"无搜索"与"按邮箱/用户名模糊搜索"：
// 空 search 时拼接出的 LIKE 模式为 "%%"，匹配所有行；非空时按 ILIKE 子串匹配。
// 这避免了为两种情况维护两份 SQL 模板。
func (r *affiliateRepository) ListUsersWithCustomSettings(ctx context.Context, filter service.AffiliateAdminFilter) ([]service.AffiliateAdminEntry, int64, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	offset := (page - 1) * pageSize
	likePattern := "%" + strings.TrimSpace(filter.Search) + "%"

	const baseFrom = `
FROM user_affiliates ua
JOIN users u ON u.id = ua.user_id
WHERE (ua.aff_code_custom = true OR ua.aff_rebate_rate_percent IS NOT NULL)
  AND (u.email ILIKE $1 OR u.username ILIKE $1)`

	client := clientFromContext(ctx, r.client)

	total, err := scanInt64(ctx, client, "SELECT COUNT(*)"+baseFrom, likePattern)
	if err != nil {
		return nil, 0, fmt.Errorf("count affiliate admin entries: %w", err)
	}

	listQuery := `
SELECT ua.user_id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       ua.aff_code,
       ua.aff_code_custom,
       ua.aff_rebate_rate_percent,
       ua.aff_count` + baseFrom + `
ORDER BY ua.updated_at DESC
LIMIT $2 OFFSET $3`

	rows, err := client.QueryContext(ctx, listQuery, likePattern, pageSize, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list affiliate admin entries: %w", err)
	}
	defer func() { _ = rows.Close() }()

	entries := make([]service.AffiliateAdminEntry, 0)
	for rows.Next() {
		var e service.AffiliateAdminEntry
		var rebate sql.NullFloat64
		if err := rows.Scan(&e.UserID, &e.Email, &e.Username, &e.AffCode,
			&e.AffCodeCustom, &rebate, &e.AffCount); err != nil {
			return nil, 0, err
		}
		if rebate.Valid {
			v := rebate.Float64
			e.AffRebateRatePercent = &v
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

// scanInt64 runs a query expected to return a single int64 column (e.g. COUNT).
func scanInt64(ctx context.Context, client affiliateQueryExecer, query string, args ...any) (int64, error) {
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, nil
	}
	var v int64
	if err := rows.Scan(&v); err != nil {
		return 0, err
	}
	return v, nil
}
