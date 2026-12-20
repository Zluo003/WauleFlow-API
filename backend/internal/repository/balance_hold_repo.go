package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type balanceHoldRepository struct {
	db       *sql.DB
	teamHook service.TeamBalanceHoldHook
}

func NewBalanceHoldRepository(db *sql.DB, teamRepo service.TeamRepository) service.BalanceHoldRepository {
	return &balanceHoldRepository{
		db:       db,
		teamHook: teamRepo,
	}
}

func (r *balanceHoldRepository) ReserveBalanceHold(ctx context.Context, rec *service.BalanceHoldRecord) (*service.BalanceHoldRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}

	// 快速幂等查重
	if existing, err := r.getByUserAndIdempotencyKey(ctx, rec.UserID, rec.IdempotencyKey); err == nil && existing != nil {
		existing.IdempotentReplay = true
		return existing, nil
	}

	metaBytes, err := json.Marshal(nonNilMap(rec.Metadata))
	if err != nil {
		return nil, err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 事务内再次检查幂等键（防并发提交双冻）
	if existing, findErr := r.scanHoldRow(tx.QueryRowContext(ctx, selectBalanceHoldColumns+` WHERE user_id = $1 AND idempotency_key = $2`, rec.UserID, rec.IdempotencyKey)); findErr == nil && existing != nil {
		existing.IdempotentReplay = true
		return existing, nil
	}

	holdAmount := service.QuantizeUsageBillingAmount(rec.HoldAmount)
	if rec.LedgerScope == service.BillingLedgerScopeTeamMember {
		if rec.TeamID == nil || *rec.TeamID <= 0 || rec.TeamMemberID == nil || *rec.TeamMemberID <= 0 {
			return nil, service.ErrBalanceHoldInvalid
		}
		if r.teamHook == nil {
			return nil, errors.New("team balance hold hook is not initialized")
		}
		// 锁序 1: teams -> 确认团队处于 active 状态并读取 owner_user_id
		var teamStatus string
		var ownerID int64
		if err := tx.QueryRowContext(ctx, `SELECT status, owner_user_id FROM teams WHERE id = $1 FOR UPDATE`, *rec.TeamID).Scan(&teamStatus, &ownerID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, service.ErrTeamNotFound
			}
			return nil, err
		}
		if teamStatus != service.TeamStatusActive {
			return nil, service.ErrTeamNotActive
		}
		rec.OwnerUserID = &ownerID

		// 锁序 3: team_members -> 复用 #35 的 ReserveTeamMemberBalanceTx 原子冻结
		if holdAmount > 0 {
			if _, _, err := r.teamHook.ReserveTeamMemberBalanceTx(ctx, tx, *rec.TeamMemberID, holdAmount); err != nil {
				return nil, err
			}
		}
	} else {
		// 锁序 2: users -> 个人或团队主账号直接从 users.balance 划转至 users.frozen_balance
		if holdAmount > 0 {
			var availAfter, frozenAfter float64
			err := tx.QueryRowContext(ctx, `
				UPDATE users
				SET balance = balance - $1,
				    frozen_balance = frozen_balance + $1,
				    updated_at = NOW()
				WHERE id = $2 AND deleted_at IS NULL AND balance >= $1
				RETURNING balance, frozen_balance
			`, holdAmount, rec.UserID).Scan(&availAfter, &frozenAfter)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, service.ErrInsufficientBalance
			}
			if err != nil {
				return nil, err
			}
		}
	}

	// 锁序 4: 写入 balance_holds
	err = tx.QueryRowContext(ctx, `
		INSERT INTO balance_holds (
			hold_id, user_id, ledger_scope, team_id, team_member_id, owner_user_id,
			biz_type, biz_id, idempotency_key, hold_amount, settled_amount,
			status, expires_at, metadata, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, 0,
			'active', $11, $12, NOW(), NOW()
		)
		RETURNING id, created_at, updated_at
	`,
		rec.HoldID, rec.UserID, rec.LedgerScope, rec.TeamID, rec.TeamMemberID, rec.OwnerUserID,
		rec.BizType, rec.BizID, rec.IdempotencyKey, holdAmount, rec.ExpiresAt, metaBytes,
	).Scan(&rec.ID, &rec.CreatedAt, &rec.UpdatedAt)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	rec.HoldAmount = holdAmount
	return rec, nil
}

func (r *balanceHoldRepository) SettleBalanceHold(ctx context.Context, holdID string, actualCost float64) (*service.BalanceHoldSettlementResult, error) {
	return r.finalizeHold(ctx, holdID, service.BalanceHoldStatusSettled, actualCost)
}

func (r *balanceHoldRepository) ReleaseBalanceHold(ctx context.Context, holdID string, targetStatus string) (*service.BalanceHoldSettlementResult, error) {
	if targetStatus != service.BalanceHoldStatusReleased && targetStatus != service.BalanceHoldStatusExpired {
		targetStatus = service.BalanceHoldStatusReleased
	}
	return r.finalizeHold(ctx, holdID, targetStatus, 0)
}

// finalizeHold 按全局唯一锁序 teams -> users -> team_members -> balance_holds 原子结算或释放冻结额。
func (r *balanceHoldRepository) finalizeHold(ctx context.Context, holdID, targetStatus string, actualCost float64) (*service.BalanceHoldSettlementResult, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	actualCost = service.QuantizeUsageBillingAmount(actualCost)

	// 事务外先只读预检，获知账本类型与归属 ID（便于事务内严格按全局锁序先锁上位表，绝不先锁 balance_holds！）
	snapshot, err := r.GetBalanceHold(ctx, holdID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, service.ErrBalanceHoldNotFound
	}
	if snapshot.Status != service.BalanceHoldStatusActive {
		return &service.BalanceHoldSettlementResult{
			Hold:             snapshot,
			AlreadyFinalized: true,
		}, nil
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res := &service.BalanceHoldSettlementResult{}

	if snapshot.LedgerScope == service.BillingLedgerScopeTeamMember &&
		snapshot.TeamID != nil && *snapshot.TeamID > 0 &&
		snapshot.TeamMemberID != nil && *snapshot.TeamMemberID > 0 {
		if r.teamHook == nil {
			return nil, errors.New("team balance hold hook is not initialized")
		}
		var ownerID int64
		if snapshot.OwnerUserID != nil {
			ownerID = *snapshot.OwnerUserID
		}
		// 无锁读取是否仍有其他在途活跃冻结（后续按锁序 teams -> users -> team_members -> balance_holds 执行）
		var hasOthers bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM balance_holds
				WHERE team_member_id = $1 AND status = 'active' AND hold_id <> $2
			)
		`, *snapshot.TeamMemberID, holdID).Scan(&hasOthers); err != nil {
			return nil, err
		}

		// 严格按锁序 1->2->3 调用 #35 提供的 SettleTeamMemberHoldTx / ReleaseTeamMemberHoldTx
		var teamSettle *service.TeamBalanceHoldSettlement
		if targetStatus == service.BalanceHoldStatusSettled {
			teamSettle, err = r.teamHook.SettleTeamMemberHoldTx(ctx, tx, *snapshot.TeamID, ownerID, *snapshot.TeamMemberID, holdID, snapshot.HoldAmount, actualCost, hasOthers)
		} else {
			teamSettle, err = r.teamHook.ReleaseTeamMemberHoldTx(ctx, tx, *snapshot.TeamID, ownerID, *snapshot.TeamMemberID, holdID, snapshot.HoldAmount, hasOthers)
		}
		if err != nil {
			return nil, err
		}
		res.TeamSettlement = teamSettle

		// 锁序 4: 原子条件更新 balance_holds（若并发已被结算则 RowsAffected == 0，回滚确保绝对幂等！）
		updated, err := r.markHoldFinalizedTx(ctx, tx, holdID, targetStatus, actualCost)
		if err != nil {
			return nil, err
		}
		if !updated {
			_ = tx.Rollback()
			latest, _ := r.GetBalanceHold(ctx, holdID)
			return &service.BalanceHoldSettlementResult{Hold: latest, AlreadyFinalized: true}, nil
		}
	} else {
		// 锁序 2: 锁定 users
		var balanceBefore, frozenBefore float64
		if err := tx.QueryRowContext(ctx, `
			SELECT balance, frozen_balance
			FROM users
			WHERE id = $1 AND deleted_at IS NULL
			FOR UPDATE
		`, snapshot.UserID).Scan(&balanceBefore, &frozenBefore); err != nil {
			return nil, err
		}

		// 锁序 4: 锁定并验证 balance_holds 仍处于 active
		var curStatus string
		var curHoldAmount float64
		if err := tx.QueryRowContext(ctx, `
			SELECT status, hold_amount
			FROM balance_holds
			WHERE hold_id = $1
			FOR UPDATE
		`, holdID).Scan(&curStatus, &curHoldAmount); err != nil {
			return nil, err
		}
		if curStatus != service.BalanceHoldStatusActive {
			_ = tx.Rollback()
			latest, _ := r.GetBalanceHold(ctx, holdID)
			return &service.BalanceHoldSettlementResult{Hold: latest, AlreadyFinalized: true}, nil
		}

		// 多退少补：diff = holdAmount - actualCost（释放时 actualCost = 0，全额退回 balance）
		diff := service.QuantizeUsageBillingAmount(curHoldAmount - actualCost)
		newBalance := service.QuantizeUsageBillingAmount(balanceBefore + diff)
		newFrozen := service.QuantizeUsageBillingAmount(frozenBefore - curHoldAmount)
		if newFrozen < 0 {
			newFrozen = 0
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE users
			SET balance = $1, frozen_balance = $2, updated_at = NOW()
			WHERE id = $3
		`, newBalance, newFrozen, snapshot.UserID); err != nil {
			return nil, err
		}
		if _, err := r.markHoldFinalizedTx(ctx, tx, holdID, targetStatus, actualCost); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	latest, err := r.GetBalanceHold(ctx, holdID)
	if err != nil {
		return nil, err
	}
	res.Hold = latest
	return res, nil
}

func (r *balanceHoldRepository) markHoldFinalizedTx(ctx context.Context, tx *sql.Tx, holdID, targetStatus string, actualCost float64) (bool, error) {
	var result sql.Result
	var err error
	if targetStatus == service.BalanceHoldStatusSettled {
		result, err = tx.ExecContext(ctx, `
			UPDATE balance_holds
			SET status = 'settled', settled_amount = $2, settled_at = NOW(), updated_at = NOW()
			WHERE hold_id = $1 AND status = 'active'
		`, holdID, actualCost)
	} else {
		result, err = tx.ExecContext(ctx, `
			UPDATE balance_holds
			SET status = $2, settled_amount = 0, released_at = NOW(), updated_at = NOW()
			WHERE hold_id = $1 AND status = 'active'
		`, holdID, targetStatus)
	}
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

const selectBalanceHoldColumns = `
SELECT id, hold_id, user_id, ledger_scope, team_id, team_member_id, owner_user_id,
       biz_type, biz_id, idempotency_key, hold_amount, settled_amount,
       status, expires_at, settled_at, released_at, metadata, created_at, updated_at
FROM balance_holds
`

func (r *balanceHoldRepository) GetBalanceHold(ctx context.Context, holdID string) (*service.BalanceHoldRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	return r.scanHoldRow(r.db.QueryRowContext(ctx, selectBalanceHoldColumns+` WHERE hold_id = $1`, holdID))
}

func (r *balanceHoldRepository) getByUserAndIdempotencyKey(ctx context.Context, userID int64, idemKey string) (*service.BalanceHoldRecord, error) {
	return r.scanHoldRow(r.db.QueryRowContext(ctx, selectBalanceHoldColumns+` WHERE user_id = $1 AND idempotency_key = $2`, userID, idemKey))
}

const balanceHoldExtendThrottleWindow = 5 * time.Minute

func (r *balanceHoldRepository) ExtendBalanceHold(ctx context.Context, holdID string, newExpiresAt time.Time) error {
	if r == nil || r.db == nil || holdID == "" || newExpiresAt.IsZero() {
		return nil
	}
	target := newExpiresAt.UTC()
	threshold := target.Add(-balanceHoldExtendThrottleWindow)
	_, err := r.db.ExecContext(ctx, `
		UPDATE balance_holds
		SET expires_at = $2, updated_at = NOW()
		WHERE hold_id = $1 AND status = 'active' AND expires_at < $3
	`, holdID, target, threshold)
	return err
}

func (r *balanceHoldRepository) ListExpiredActiveHolds(ctx context.Context, now time.Time, limit int) ([]service.BalanceHoldRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, selectBalanceHoldColumns+`
		WHERE status = 'active' AND expires_at <= $1
		ORDER BY expires_at ASC
		LIMIT $2
	`, now, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []service.BalanceHoldRecord
	for rows.Next() {
		item, scanErr := r.scanHoldRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if item != nil {
			out = append(out, *item)
		}
	}
	return out, rows.Err()
}

type holdRowScanner interface {
	Scan(dest ...any) error
}

func (r *balanceHoldRepository) scanHoldRow(scanner holdRowScanner) (*service.BalanceHoldRecord, error) {
	var rec service.BalanceHoldRecord
	var teamID, teamMemberID, ownerUserID sql.NullInt64
	var settledAt, releasedAt sql.NullTime
	var metaRaw []byte

	err := scanner.Scan(
		&rec.ID, &rec.HoldID, &rec.UserID, &rec.LedgerScope, &teamID, &teamMemberID, &ownerUserID,
		&rec.BizType, &rec.BizID, &rec.IdempotencyKey, &rec.HoldAmount, &rec.SettledAmount,
		&rec.Status, &rec.ExpiresAt, &settledAt, &releasedAt, &metaRaw, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan balance_hold: %w", err)
	}
	if teamID.Valid {
		v := teamID.Int64
		rec.TeamID = &v
	}
	if teamMemberID.Valid {
		v := teamMemberID.Int64
		rec.TeamMemberID = &v
	}
	if ownerUserID.Valid {
		v := ownerUserID.Int64
		rec.OwnerUserID = &v
	}
	if settledAt.Valid {
		t := settledAt.Time
		rec.SettledAt = &t
	}
	if releasedAt.Valid {
		t := releasedAt.Time
		rec.ReleasedAt = &t
	}
	if len(metaRaw) > 0 {
		_ = json.Unmarshal(metaRaw, &rec.Metadata)
	}
	return &rec, nil
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
