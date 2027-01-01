package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const (
	ipBanPubSubChannel    = "sub2api:ip_bans:changed"
	ipBanFailureKeyPrefix = "sub2api:ip_bans:fail:"
)

type redisIPBanBroadcaster struct {
	rdb *redis.Client
}

// NewIPBanChangeBroadcaster 创建基于 Redis Pub/Sub 的 IP 封禁变更广播器。
func NewIPBanChangeBroadcaster(rdb *redis.Client) service.IPBanChangeBroadcaster {
	if rdb == nil {
		return nil
	}
	return &redisIPBanBroadcaster{rdb: rdb}
}

type redisIPBanFailureCounter struct {
	rdb *redis.Client
}

// NewIPBanFailureCounter 创建基于 Redis 的登录失败计数器（支持多实例共享计数）。
func NewIPBanFailureCounter(rdb *redis.Client) service.IPBanFailureCounter {
	if rdb == nil {
		return nil
	}
	return &redisIPBanFailureCounter{rdb: rdb}
}

func (c *redisIPBanFailureCounter) Increment(ctx context.Context, key string, window time.Duration) (int64, error) {
	if c == nil || c.rdb == nil {
		return 0, errors.New("redis client not initialized")
	}
	fullKey := ipBanFailureKeyPrefix + key
	count, err := c.rdb.Incr(ctx, fullKey).Result()
	if err != nil {
		return 0, err
	}
	if count == 1 && window > 0 {
		_ = c.rdb.Expire(ctx, fullKey, window).Err()
	}
	return count, nil
}

func (c *redisIPBanFailureCounter) Reset(ctx context.Context, key string) error {
	if c == nil || c.rdb == nil {
		return nil
	}
	return c.rdb.Del(ctx, ipBanFailureKeyPrefix+key).Err()
}

func (b *redisIPBanBroadcaster) Publish(ctx context.Context) error {
	if b == nil || b.rdb == nil {
		return nil
	}
	return b.rdb.Publish(ctx, ipBanPubSubChannel, "reload").Err()
}

func (b *redisIPBanBroadcaster) Subscribe(ctx context.Context, onChange func()) {
	if b == nil || b.rdb == nil || onChange == nil {
		return
	}
	for {
		if ctx.Err() != nil {
			return
		}
		pubsub := b.rdb.Subscribe(ctx, ipBanPubSubChannel)
		ch := pubsub.Channel()
		closed := false
		for !closed {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return
			case _, ok := <-ch:
				if !ok {
					closed = true
					break
				}
				onChange()
			}
		}
		_ = pubsub.Close()
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

type ipBanRepository struct {
	db *sql.DB
}

// NewIPBanRepository 创建基于 PostgreSQL 的 IP 封禁仓储实现。
func NewIPBanRepository(db *sql.DB) service.IPBanRepository {
	return &ipBanRepository{db: db}
}

const selectIPBanColumns = `
SELECT id, ip_or_cidr, reason, source, source_audit_log_id,
       banned_by_user_id, banned_by_email, expires_at,
       created_at, updated_at
FROM ip_bans
`

func scanIPBanRecord(scanner interface{ Scan(dest ...any) error }) (service.IPBanRecord, error) {
	var rec service.IPBanRecord
	var sourceAuditLogID sql.NullInt64
	var bannedByUserID sql.NullInt64
	var expiresAt sql.NullTime
	err := scanner.Scan(
		&rec.ID,
		&rec.IPOrCIDR,
		&rec.Reason,
		&rec.Source,
		&sourceAuditLogID,
		&bannedByUserID,
		&rec.BannedByEmail,
		&expiresAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	)
	if err != nil {
		return rec, err
	}
	if sourceAuditLogID.Valid {
		v := sourceAuditLogID.Int64
		rec.SourceAuditLogID = &v
	}
	if bannedByUserID.Valid {
		v := bannedByUserID.Int64
		rec.BannedByUserID = &v
	}
	if expiresAt.Valid {
		t := expiresAt.Time.UTC()
		rec.ExpiresAt = &t
	}
	return rec, nil
}

func (r *ipBanRepository) List(ctx context.Context, filter service.IPBanListFilter) ([]service.IPBanRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("database not initialized")
	}

	clauses := make([]string, 0, 2)
	args := make([]any, 0, 4)

	if !filter.IncludeExpired {
		args = append(args, time.Now().UTC())
		clauses = append(clauses, fmt.Sprintf("(expires_at IS NULL OR expires_at > $%d)", len(args)))
	}
	if filter.Query != "" {
		args = append(args, "%"+filter.Query+"%")
		idx := len(args)
		clauses = append(clauses, fmt.Sprintf("(ip_or_cidr ILIKE $%d OR reason ILIKE $%d OR banned_by_email ILIKE $%d)", idx, idx, idx))
	}

	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = " WHERE " + strings.Join(clauses, " AND ")
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ip_bans"+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []service.IPBanRecord{}, 0, nil
	}

	offset := (filter.Page - 1) * filter.PageSize
	listArgs := append(append([]any(nil), args...), filter.PageSize, offset)
	query := selectIPBanColumns + whereSQL +
		fmt.Sprintf(" ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)

	rows, err := r.db.QueryContext(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.IPBanRecord, 0, filter.PageSize)
	for rows.Next() {
		rec, scanErr := scanIPBanRecord(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *ipBanRepository) ListActive(ctx context.Context, now time.Time) ([]service.IPBanRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	rows, err := r.db.QueryContext(ctx, selectIPBanColumns+`
		WHERE expires_at IS NULL OR expires_at > $1
		ORDER BY id ASC
	`, now.UTC())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.IPBanRecord, 0)
	for rows.Next() {
		rec, scanErr := scanIPBanRecord(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, rec)
	}
	return items, rows.Err()
}

func (r *ipBanRepository) GetByID(ctx context.Context, id int64) (*service.IPBanRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	rec, err := scanIPBanRecord(r.db.QueryRowContext(ctx, selectIPBanColumns+` WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *ipBanRepository) GetActiveByIPOrCIDR(ctx context.Context, ipOrCIDR string, now time.Time) (*service.IPBanRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	rec, err := scanIPBanRecord(r.db.QueryRowContext(ctx, selectIPBanColumns+`
		WHERE ip_or_cidr = $1 AND (expires_at IS NULL OR expires_at > $2)
	`, ipOrCIDR, now.UTC()))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *ipBanRepository) Upsert(ctx context.Context, rec *service.IPBanRecord) (*service.IPBanRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	var sourceAuditLogID sql.NullInt64
	if rec.SourceAuditLogID != nil {
		sourceAuditLogID = sql.NullInt64{Int64: *rec.SourceAuditLogID, Valid: true}
	}
	var bannedByUserID sql.NullInt64
	if rec.BannedByUserID != nil {
		bannedByUserID = sql.NullInt64{Int64: *rec.BannedByUserID, Valid: true}
	}
	var expiresAt sql.NullTime
	if rec.ExpiresAt != nil {
		expiresAt = sql.NullTime{Time: rec.ExpiresAt.UTC(), Valid: true}
	}

	row := r.db.QueryRowContext(ctx, `
		INSERT INTO ip_bans (
			ip_or_cidr, reason, source, source_audit_log_id,
			banned_by_user_id, banned_by_email, expires_at,
			created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW())
		ON CONFLICT (ip_or_cidr) DO UPDATE SET
			reason = EXCLUDED.reason,
			source = EXCLUDED.source,
			source_audit_log_id = EXCLUDED.source_audit_log_id,
			banned_by_user_id = EXCLUDED.banned_by_user_id,
			banned_by_email = EXCLUDED.banned_by_email,
			expires_at = EXCLUDED.expires_at,
			updated_at = NOW()
		RETURNING id, ip_or_cidr, reason, source, source_audit_log_id,
		          banned_by_user_id, banned_by_email, expires_at,
		          created_at, updated_at
	`, rec.IPOrCIDR, rec.Reason, rec.Source, sourceAuditLogID, bannedByUserID, rec.BannedByEmail, expiresAt)

	saved, err := scanIPBanRecord(row)
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func (r *ipBanRepository) DeleteByID(ctx context.Context, id int64) (*service.IPBanRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	rec, err := scanIPBanRecord(r.db.QueryRowContext(ctx, `
		DELETE FROM ip_bans WHERE id = $1
		RETURNING id, ip_or_cidr, reason, source, source_audit_log_id,
		          banned_by_user_id, banned_by_email, expires_at,
		          created_at, updated_at
	`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *ipBanRepository) DeleteByIPOrCIDR(ctx context.Context, ipOrCIDR string) (*service.IPBanRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	rec, err := scanIPBanRecord(r.db.QueryRowContext(ctx, `
		DELETE FROM ip_bans WHERE ip_or_cidr = $1
		RETURNING id, ip_or_cidr, reason, source, source_audit_log_id,
		          banned_by_user_id, banned_by_email, expires_at,
		          created_at, updated_at
	`, ipOrCIDR))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}
