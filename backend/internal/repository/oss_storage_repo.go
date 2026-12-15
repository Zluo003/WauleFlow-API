package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const ossStorageConfigInvalidateChannel = "sub2api:oss_storage_config:invalidated"

type ossUploadSessionRepository struct {
	db *sql.DB
}

func NewOSSUploadSessionRepository(db *sql.DB) service.OSSUploadSessionRepository {
	return &ossUploadSessionRepository{db: db}
}

func (r *ossUploadSessionRepository) CreateSession(ctx context.Context, s *service.StorageUploadSessionRecord) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	return r.db.QueryRowContext(ctx, `
		INSERT INTO storage_upload_sessions (
			session_id, user_id, purpose, object_key, filename, mime_type,
			size_bytes, sha256, head_tail_hash, upload_mode, oss_upload_id,
			etag, accelerated, instant_hit, status, expires_at, completed_at,
			created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11,
			$12, $13, $14, $15, $16, $17,
			NOW(), NOW()
		)
		RETURNING id, created_at, updated_at
	`,
		s.SessionID, s.UserID, s.Purpose, s.ObjectKey, s.Filename, s.MimeType,
		s.SizeBytes, s.SHA256, s.HeadTailHash, s.UploadMode, s.OSSUploadID,
		s.ETag, s.Accelerated, s.InstantHit, s.Status, s.ExpiresAt, s.CompletedAt,
	).Scan(&s.ID, &s.CreatedAt, &s.UpdatedAt)
}

func (r *ossUploadSessionRepository) GetSessionByID(ctx context.Context, sessionID string) (*service.StorageUploadSessionRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	var out service.StorageUploadSessionRecord
	var completedAt sql.NullTime
	err := r.db.QueryRowContext(ctx, `
		SELECT id, session_id, user_id, purpose, object_key, filename, mime_type,
		       size_bytes, sha256, head_tail_hash, upload_mode, oss_upload_id,
		       etag, accelerated, instant_hit, status, expires_at, completed_at,
		       created_at, updated_at
		FROM storage_upload_sessions
		WHERE session_id = $1
	`, sessionID).Scan(
		&out.ID, &out.SessionID, &out.UserID, &out.Purpose, &out.ObjectKey, &out.Filename, &out.MimeType,
		&out.SizeBytes, &out.SHA256, &out.HeadTailHash, &out.UploadMode, &out.OSSUploadID,
		&out.ETag, &out.Accelerated, &out.InstantHit, &out.Status, &out.ExpiresAt, &completedAt,
		&out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if completedAt.Valid {
		t := completedAt.Time
		out.CompletedAt = &t
	}
	return &out, nil
}

func (r *ossUploadSessionRepository) FindReadyDuplicate(ctx context.Context, purpose, sha256Hex, headTailHash string, sizeBytes int64) (*service.StorageUploadSessionRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var out service.StorageUploadSessionRecord
	// 仅在近期上传窗口内尝试临时池秒传，防止撞上即将过期的对象。
	cutoff := time.Now().UTC().Add(-12 * time.Hour)
	err := r.db.QueryRowContext(ctx, `
		SELECT id, session_id, user_id, purpose, object_key, filename, mime_type,
		       size_bytes, sha256, head_tail_hash, upload_mode, oss_upload_id,
		       etag, accelerated, instant_hit, status, expires_at, created_at, updated_at
		FROM storage_upload_sessions
		WHERE purpose = $1 AND sha256 = $2 AND head_tail_hash = $3 AND size_bytes = $4
		  AND status = 'ready' AND completed_at >= $5
		ORDER BY completed_at DESC
		LIMIT 1
	`, purpose, sha256Hex, headTailHash, sizeBytes, cutoff).Scan(
		&out.ID, &out.SessionID, &out.UserID, &out.Purpose, &out.ObjectKey, &out.Filename, &out.MimeType,
		&out.SizeBytes, &out.SHA256, &out.HeadTailHash, &out.UploadMode, &out.OSSUploadID,
		&out.ETag, &out.Accelerated, &out.InstantHit, &out.Status, &out.ExpiresAt, &out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (r *ossUploadSessionRepository) MarkSessionReady(ctx context.Context, sessionID, etag string) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE storage_upload_sessions
		SET status = 'ready', etag = $2, completed_at = NOW(), updated_at = NOW()
		WHERE session_id = $1
	`, sessionID, etag)
	return err
}

func (r *ossUploadSessionRepository) ExistsReadyObjectForUser(ctx context.Context, userID int64, objectKey string) (bool, error) {
	if r == nil || r.db == nil {
		return false, nil
	}
	var exists bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM storage_upload_sessions
			WHERE user_id = $1 AND object_key = $2 AND status = 'ready'
		)
	`, userID, objectKey).Scan(&exists)
	return exists, err
}

type ossConfigInvalidator struct {
	rdb *redis.Client
}

func NewOSSConfigInvalidator(rdb *redis.Client) service.OSSConfigInvalidator {
	return &ossConfigInvalidator{rdb: rdb}
}

func (n *ossConfigInvalidator) PublishOSSConfigInvalidated(ctx context.Context) error {
	if n == nil || n.rdb == nil {
		return nil
	}
	return n.rdb.Publish(ctx, ossStorageConfigInvalidateChannel, time.Now().UTC().Format(time.RFC3339Nano)).Err()
}

func (n *ossConfigInvalidator) SubscribeOSSConfigInvalidation(ctx context.Context, onInvalidate func()) func() {
	if n == nil || n.rdb == nil || onInvalidate == nil {
		return func() {}
	}
	subCtx, cancel := context.WithCancel(ctx)
	pubsub := n.rdb.Subscribe(subCtx, ossStorageConfigInvalidateChannel)
	ch := pubsub.Channel()
	go func() {
		defer func() { _ = pubsub.Close() }()
		for {
			select {
			case <-subCtx.Done():
				return
			case _, ok := <-ch:
				if !ok {
					return
				}
				onInvalidate()
			}
		}
	}()
	return func() {
		cancel()
		_ = pubsub.Close()
	}
}
