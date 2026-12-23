package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.RegistrationDeviceRepository = (*userRepository)(nil)

func registrationDeviceLockKey(deviceID string) string {
	deviceID = strings.ToLower(strings.TrimSpace(deviceID))
	if deviceID == "" {
		return ""
	}
	return "users:registration-device:" + deviceID
}

// LockRegistrationDeviceInTx 在当前数据库事务内按 deviceID 获取排他锁（进程锁 + PostgreSQL 事务级 advisory lock）。
func (r *userRepository) LockRegistrationDeviceInTx(ctx context.Context, deviceID string) (func(), error) {
	key := registrationDeviceLockKey(deviceID)
	if key == "" {
		return func() {}, nil
	}
	client := clientFromContext(ctx, r.client)
	exec := txAwareSQLExecutor(ctx, r.sql, r.client)
	return lockRepositoryScopedKeys(ctx, client, exec, key)
}

// CountRecentRegistrationsByDevice 统计指定设备自 since 以来已注册的账号数量（含已删除账号）。
func (r *userRepository) CountRecentRegistrationsByDevice(ctx context.Context, deviceID string, since time.Time) (int, error) {
	norm, ok := service.NormalizeRegistrationDeviceID(deviceID)
	if !ok {
		return 0, nil
	}
	exec := txAwareSQLExecutor(ctx, r.sql, r.client)
	if exec == nil {
		return 0, fmt.Errorf("sql executor is not configured")
	}
	rows, err := exec.QueryContext(
		ctx,
		`SELECT COUNT(*) FROM user_registration_devices WHERE device_id = $1 AND created_at >= $2`,
		norm,
		since,
	)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var count int
	if rows.Next() {
		if err := rows.Scan(&count); err != nil {
			return 0, err
		}
	}
	return count, rows.Err()
}

// CountTotalRegistrationsByDevice 统计指定设备历史累计已注册的账号数量（用于首号注册赠金裁决）。
func (r *userRepository) CountTotalRegistrationsByDevice(ctx context.Context, deviceID string) (int, error) {
	norm, ok := service.NormalizeRegistrationDeviceID(deviceID)
	if !ok {
		return 0, nil
	}
	exec := txAwareSQLExecutor(ctx, r.sql, r.client)
	if exec == nil {
		return 0, fmt.Errorf("sql executor is not configured")
	}
	rows, err := exec.QueryContext(
		ctx,
		`SELECT COUNT(*) FROM user_registration_devices WHERE device_id = $1`,
		norm,
	)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var count int
	if rows.Next() {
		if err := rows.Scan(&count); err != nil {
			return 0, err
		}
	}
	return count, rows.Err()
}

// RecordRegistrationDevice 在注册事务内记录设备指纹与新账号的绑定关系及是否发放注册赠金。
func (r *userRepository) RecordRegistrationDevice(
	ctx context.Context,
	deviceID string,
	userID int64,
	email string,
	clientVersion string,
	grantedBonus bool,
) error {
	norm, ok := service.NormalizeRegistrationDeviceID(deviceID)
	if !ok || userID <= 0 {
		return nil
	}
	exec := txAwareSQLExecutor(ctx, r.sql, r.client)
	if exec == nil {
		return fmt.Errorf("sql executor is not configured")
	}
	_, err := exec.ExecContext(
		ctx,
		`INSERT INTO user_registration_devices (device_id, user_id, email, client_version, granted_signup_bonus)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (user_id) DO NOTHING`,
		norm,
		userID,
		strings.TrimSpace(email),
		strings.TrimSpace(clientVersion),
		grantedBonus,
	)
	return err
}
