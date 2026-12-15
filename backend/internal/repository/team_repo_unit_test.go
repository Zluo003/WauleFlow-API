//go:build unit

package repository

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestTeamRepository_AllocateAndReclaimQuota_LockOrderAndFrozenGuard(t *testing.T) {
	t.Run("AllocateQuota follows strict lock order teams -> users -> team_members", func(t *testing.T) {
		db, mock := newSQLMock(t)
		repo := &teamRepository{db: db}

		mock.ExpectBegin()
		// 1. teams FOR UPDATE
		mock.ExpectQuery("SELECT id, status FROM teams WHERE owner_user_id = \\$1 AND status <> 'dissolved' FOR UPDATE").
			WithArgs(int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(int64(1), "active"))
		// idempotency check miss
		mock.ExpectQuery("FROM team_quota_ledger l").
			WithArgs(int64(1), "idem-alloc-1").
			WillReturnError(sql.ErrNoRows)
		// 2. users(owner) FOR UPDATE
		mock.ExpectQuery("SELECT balance FROM users WHERE id = \\$1 AND deleted_at IS NULL FOR UPDATE").
			WithArgs(int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(100.0))
		// 3. team_members FOR UPDATE
		mock.ExpectQuery("SELECT user_id, allocated_balance, frozen_balance FROM team_members WHERE id = \\$1 AND team_id = \\$2 AND role = 'member' AND status = 'active' FOR UPDATE").
			WithArgs(int64(50), int64(1)).
			WillReturnRows(sqlmock.NewRows([]string{"user_id", "allocated_balance", "frozen_balance"}).AddRow(int64(20), 10.0, 5.0))
		// debit owner, credit member, insert ledger
		mock.ExpectQuery("UPDATE users SET balance = balance - \\$1").
			WithArgs(25.0, int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(75.0))
		mock.ExpectQuery("UPDATE team_members SET allocated_balance = allocated_balance \\+ \\$1").
			WithArgs(25.0, int64(50)).
			WillReturnRows(sqlmock.NewRows([]string{"allocated_balance"}).AddRow(35.0))
		mock.ExpectExec("INSERT INTO team_quota_ledger").
			WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()

		res, err := repo.AllocateQuota(context.Background(), 10, 50, 25.0, "idem-alloc-1", "monthly budget")
		require.NoError(t, err)
		require.False(t, res.IdempotentReplay)
		require.Equal(t, 75.0, res.OwnerAvailableBalance)
		require.Equal(t, 35.0, res.AvailableBalance)
		require.Equal(t, 5.0, res.FrozenBalance)
		require.Equal(t, 40.0, res.TotalAllocatedBalance)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("AllocateQuota replays idempotently without re-debiting", func(t *testing.T) {
		db, mock := newSQLMock(t)
		repo := &teamRepository{db: db}

		mock.ExpectBegin()
		mock.ExpectQuery("SELECT id, status FROM teams").
			WithArgs(int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(int64(1), "active"))
		mock.ExpectQuery("FROM team_quota_ledger l").
			WithArgs(int64(1), "idem-alloc-1").
			WillReturnRows(sqlmock.NewRows([]string{
				"team_id", "team_member_id", "member_user_id", "action", "amount",
				"owner_balance_after", "member_allocated_after", "frozen_balance",
			}).AddRow(int64(1), int64(50), int64(20), "allocate", 25.0, 75.0, 35.0, 5.0))
		mock.ExpectRollback()

		res, err := repo.AllocateQuota(context.Background(), 10, 50, 25.0, "idem-alloc-1", "retry")
		require.NoError(t, err)
		require.True(t, res.IdempotentReplay)
		require.Equal(t, 35.0, res.AvailableBalance)
		require.Equal(t, 40.0, res.TotalAllocatedBalance)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("ReclaimQuota blocks reclaiming into frozen_balance", func(t *testing.T) {
		db, mock := newSQLMock(t)
		repo := &teamRepository{db: db}

		mock.ExpectBegin()
		mock.ExpectQuery("SELECT id, status FROM teams").
			WithArgs(int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(int64(1), "active"))
		mock.ExpectQuery("SELECT balance FROM users WHERE id = \\$1 AND deleted_at IS NULL FOR UPDATE").
			WithArgs(int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(50.0))
		// available = 8.0, frozen = 12.0 → 尝试收回 10.0 必须被拒绝
		mock.ExpectQuery("SELECT user_id, allocated_balance, frozen_balance FROM team_members").
			WithArgs(int64(50), int64(1)).
			WillReturnRows(sqlmock.NewRows([]string{"user_id", "allocated_balance", "frozen_balance"}).AddRow(int64(20), 8.0, 12.0))
		mock.ExpectRollback()

		_, err := repo.ReclaimQuota(context.Background(), 10, 50, 10.0, "", "too much")
		require.ErrorIs(t, err, service.ErrReclaimExceedsAvailable)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestTeamRepository_LeaveAndLeavingHoldSettlementStateMachine(t *testing.T) {
	t.Run("LeaveTeam transitions directly to left when frozen_balance is zero", func(t *testing.T) {
		db, mock := newSQLMock(t)
		repo := &teamRepository{db: db}

		mock.ExpectQuery("SELECT tm.team_id, tm.id, t.owner_user_id, tm.role FROM team_members tm").
			WithArgs(int64(20)).
			WillReturnRows(sqlmock.NewRows([]string{"team_id", "id", "owner_user_id", "role"}).AddRow(int64(1), int64(50), int64(10), "member"))

		mock.ExpectBegin()
		mock.ExpectQuery("SELECT owner_user_id FROM teams WHERE id = \\$1 FOR UPDATE").
			WithArgs(int64(1)).
			WillReturnRows(sqlmock.NewRows([]string{"owner_user_id"}).AddRow(int64(10)))
		mock.ExpectQuery("SELECT balance FROM users WHERE id = \\$1 AND deleted_at IS NULL FOR UPDATE").
			WithArgs(int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(100.0))
		mock.ExpectQuery("SELECT user_id, allocated_balance, frozen_balance FROM team_members").
			WithArgs(int64(50), int64(1)).
			WillReturnRows(sqlmock.NewRows([]string{"user_id", "allocated_balance", "frozen_balance"}).AddRow(int64(20), 12.5, 0.0))
		mock.ExpectQuery("UPDATE users SET balance = balance \\+ \\$1").
			WithArgs(12.5, int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(112.5))
		mock.ExpectExec("INSERT INTO team_quota_ledger").
			WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("UPDATE team_members SET allocated_balance = 0, status = \\$1, leave_reason = \\$1, left_at = NOW\\(\\)").
			WithArgs(service.TeamMemberStatusLeft, int64(50)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		res, err := repo.LeaveTeam(context.Background(), 20)
		require.NoError(t, err)
		require.Equal(t, service.TeamMemberStatusLeft, res.NewStatus)
		require.Equal(t, 12.5, res.RefundedAmount)
		require.Equal(t, 0.0, res.RemainingFrozen)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("RemoveMember enters leaving when frozen_balance > 0, and SettleTeamMemberHoldTx finalizes back to removed", func(t *testing.T) {
		db, mock := newSQLMock(t)
		repo := &teamRepository{db: db}

		// Step 1: RemoveMember 在存在 8.0 冻结余额时仅退回未冻结 5.0，进入 leaving 态并记录 leave_reason='removed'
		mock.ExpectQuery("SELECT id FROM teams WHERE owner_user_id = \\$1").
			WithArgs(int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(1)))
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT owner_user_id FROM teams WHERE id = \\$1 FOR UPDATE").
			WithArgs(int64(1)).
			WillReturnRows(sqlmock.NewRows([]string{"owner_user_id"}).AddRow(int64(10)))
		mock.ExpectQuery("SELECT balance FROM users WHERE id = \\$1 AND deleted_at IS NULL FOR UPDATE").
			WithArgs(int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(100.0))
		mock.ExpectQuery("SELECT user_id, allocated_balance, frozen_balance FROM team_members").
			WithArgs(int64(50), int64(1)).
			WillReturnRows(sqlmock.NewRows([]string{"user_id", "allocated_balance", "frozen_balance"}).AddRow(int64(20), 5.0, 8.0))
		mock.ExpectQuery("UPDATE users SET balance = balance \\+ \\$1").
			WithArgs(5.0, int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(105.0))
		mock.ExpectExec("INSERT INTO team_quota_ledger").
			WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("UPDATE team_members SET allocated_balance = 0, status = 'leaving', leave_reason = \\$1").
			WithArgs(service.TeamMemberStatusRemoved, int64(50)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		rmRes, err := repo.RemoveMember(context.Background(), 10, 50)
		require.NoError(t, err)
		require.Equal(t, service.TeamMemberStatusLeaving, rmRes.NewStatus)
		require.Equal(t, 5.0, rmRes.RefundedAmount)
		require.Equal(t, 8.0, rmRes.RemainingFrozen)

		// Step 2: 在途多模态任务结算（预冻结 8.0，实际扣费 3.0 → 退回主账号 5.0，冻结归零自动收口为 removed）
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT owner_user_id FROM teams WHERE id = \\$1 FOR UPDATE").
			WithArgs(int64(1)).
			WillReturnRows(sqlmock.NewRows([]string{"owner_user_id"}).AddRow(int64(10)))
		mock.ExpectQuery("SELECT balance FROM users WHERE id = \\$1 AND deleted_at IS NULL FOR UPDATE").
			WithArgs(int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(105.0))
		mock.ExpectQuery("SELECT user_id, status, leave_reason, allocated_balance, frozen_balance FROM team_members").
			WithArgs(int64(50), int64(1)).
			WillReturnRows(sqlmock.NewRows([]string{"user_id", "status", "leave_reason", "allocated_balance", "frozen_balance"}).
				AddRow(int64(20), service.TeamMemberStatusLeaving, sql.NullString{String: service.TeamMemberStatusRemoved, Valid: true}, 0.0, 8.0))
		mock.ExpectQuery("UPDATE users SET balance = balance \\+ \\$1").
			WithArgs(5.0, int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(110.0))
		mock.ExpectExec("INSERT INTO team_quota_ledger").
			WillReturnResult(sqlmock.NewResult(2, 1))
		mock.ExpectExec("UPDATE team_members SET frozen_balance = 0, status = \\$1, left_at = NOW\\(\\)").
			WithArgs(service.TeamMemberStatusRemoved, int64(50)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		tx, err := db.BeginTx(context.Background(), nil)
		require.NoError(t, err)
		settleRes, err := repo.SettleTeamMemberHoldTx(context.Background(), tx, 1, 10, 50, "hold-99", 8.0, 3.0, false)
		require.NoError(t, err)
		require.NoError(t, tx.Commit())

		require.True(t, settleRes.FinalizedLeave)
		require.Equal(t, service.TeamMemberStatusRemoved, settleRes.TeamMemberStatus)
		require.Equal(t, 5.0, settleRes.OwnerRefundAmount)
		require.Equal(t, 0.0, settleRes.NewFrozenBalance)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestUsageBillingRepository_PostLeaveTeamUsageFallbackSettlesAgainstOwnerInLockOrder(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageBillingRepository{db: db}

	teamID := int64(1)
	tmID := int64(50)
	cmd := &service.UsageBillingCommand{
		RequestID:          "req-post-leave-1",
		APIKeyID:           77,
		UserID:             20,
		BillingType:        service.BillingTypeBalance,
		BalanceCost:        2.5,
		BillingLedgerScope: service.BillingLedgerScopeTeamMember,
		TeamID:             &teamID,
		TeamMemberID:       &tmID,
	}

	// 第一次事务：成员已不在 active 态 → UPDATE team_members 0 rows → 回滚并触发兜底事务
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO usage_billing_dedup").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(1)))
	mock.ExpectQuery("SELECT request_fingerprint FROM usage_billing_dedup_archive").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("UPDATE team_members SET allocated_balance = allocated_balance - \\$1").
		WithArgs(2.5, int64(50)).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("UPDATE team_members SET allocated_balance = allocated_balance - \\$1").
		WithArgs(2.5, int64(50)).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectRollback()

	// 兜底前预查 team_id 与 owner_user_id
	mock.ExpectQuery("SELECT tm.team_id, t.owner_user_id, tm.user_id FROM team_members tm").
		WithArgs(int64(50)).
		WillReturnRows(sqlmock.NewRows([]string{"team_id", "owner_user_id", "user_id"}).AddRow(int64(1), int64(10), int64(20)))

	// 第二次独立事务：严格按 teams -> users(owner) -> team_members 锁序扣主账号并写 post_leave_usage_settle 流水
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO usage_billing_dedup").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(2)))
	mock.ExpectQuery("SELECT request_fingerprint FROM usage_billing_dedup_archive").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT owner_user_id FROM teams WHERE id = \\$1 FOR UPDATE").
		WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"owner_user_id"}).AddRow(int64(10)))
	mock.ExpectQuery("SELECT balance FROM users WHERE id = \\$1 AND deleted_at IS NULL FOR UPDATE").
		WithArgs(int64(10)).
		WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(50.0))
	mock.ExpectQuery("SELECT allocated_balance FROM team_members WHERE id = \\$1 FOR UPDATE").
		WithArgs(int64(50)).
		WillReturnRows(sqlmock.NewRows([]string{"allocated_balance"}).AddRow(0.0))
	mock.ExpectQuery("UPDATE users SET balance = balance - \\$1").
		WithArgs(2.5, int64(10)).
		WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(47.5))
	mock.ExpectExec("INSERT INTO team_quota_ledger").
		WillReturnResult(sqlmock.NewResult(3, 1))
	mock.ExpectCommit()

	res, err := repo.Apply(context.Background(), cmd)
	require.NoError(t, err)
	require.True(t, res.Applied)
	require.NotNil(t, res.NewBalance)
	require.Equal(t, 47.5, *res.NewBalance)
	require.False(t, res.BalanceOverdrafted)
	require.NoError(t, mock.ExpectationsWereMet())
}
