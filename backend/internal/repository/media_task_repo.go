package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const mediaTaskQueueRedisKey = "sub2api:media:tasks:queue"

type mediaTaskRepository struct {
	db *sql.DB
}

func NewMediaTaskRepository(db *sql.DB) service.MediaTaskRepository {
	return &mediaTaskRepository{db: db}
}

func NewMediaUsageRecorder(db *sql.DB) service.MediaUsageRecorder {
	return &mediaTaskRepository{db: db}
}

const selectMediaTaskColumns = `
SELECT id, task_id, client_task_id, idempotency_key, user_id, api_key_id, group_id,
       ledger_scope, team_id, team_member_id, modality, action, model,
       media_account_id, adapter_type, upstream_model,
       provider_name, upstream_task_id, status, progress,
       input_json, params_json, outputs_json, billing_meta,
       hold_id, estimated_cost, hold_amount, actual_cost,
       error_code, error_message, retry_count,
       next_poll_at, started_at, completed_at, created_at, updated_at
FROM media_tasks
`

func (r *mediaTaskRepository) CreateTask(ctx context.Context, task *service.MediaTaskRecord) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	inputBytes, err := json.Marshal(task.Input)
	if err != nil {
		return err
	}
	paramsBytes, err := json.Marshal(nonNilMap(task.Params))
	if err != nil {
		return err
	}
	outputs := task.Outputs
	if outputs == nil {
		outputs = []service.MediaTaskOutput{}
	}
	outputsBytes, err := json.Marshal(outputs)
	if err != nil {
		return err
	}
	billingMetaBytes, err := json.Marshal(nonNilMap(task.BillingMeta))
	if err != nil {
		return err
	}

	return r.db.QueryRowContext(ctx, `
		INSERT INTO media_tasks (
			task_id, client_task_id, idempotency_key, user_id, api_key_id, group_id,
			ledger_scope, team_id, team_member_id, modality, action, model,
			media_account_id, adapter_type, upstream_model,
			provider_name, upstream_task_id, status, progress,
			input_json, params_json, outputs_json, billing_meta,
			hold_id, estimated_cost, hold_amount, actual_cost,
			error_code, error_message, retry_count,
			next_poll_at, started_at, completed_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11, $12,
			$13, $14, $15,
			$16, $17, $18, $19,
			$20, $21, $22, $23,
			$24, $25, $26, $27,
			$28, $29, $30,
			$31, $32, $33, NOW(), NOW()
		)
		RETURNING id, created_at, updated_at
	`,
		task.TaskID, task.ClientTaskID, task.IdempotencyKey, task.UserID, task.APIKeyID, task.GroupID,
		task.LedgerScope, task.TeamID, task.TeamMemberID, task.Modality, task.Action, task.Model,
		task.MediaAccountID, task.AdapterType, task.UpstreamModel,
		task.ProviderName, task.UpstreamTaskID, task.Status, task.Progress,
		inputBytes, paramsBytes, outputsBytes, billingMetaBytes,
		task.HoldID, task.EstimatedCost, task.HoldAmount, task.ActualCost,
		task.ErrorCode, task.ErrorMessage, task.RetryCount,
		task.NextPollAt, task.StartedAt, task.CompletedAt,
	).Scan(&task.ID, &task.CreatedAt, &task.UpdatedAt)
}

func (r *mediaTaskRepository) GetTaskByID(ctx context.Context, taskID string) (*service.MediaTaskRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	return r.scanTaskRow(r.db.QueryRowContext(ctx, selectMediaTaskColumns+` WHERE task_id = $1`, taskID))
}

func (r *mediaTaskRepository) GetTaskByIdempotencyKey(ctx context.Context, userID int64, idempotencyKey string) (*service.MediaTaskRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	return r.scanTaskRow(r.db.QueryRowContext(ctx, selectMediaTaskColumns+` WHERE user_id = $1 AND idempotency_key = $2`, userID, idempotencyKey))
}

func (r *mediaTaskRepository) GetTaskByUpstreamID(ctx context.Context, providerName, upstreamTaskID string) (*service.MediaTaskRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	return r.scanTaskRow(r.db.QueryRowContext(ctx, selectMediaTaskColumns+` WHERE provider_name = $1 AND upstream_task_id = $2`, providerName, upstreamTaskID))
}

func (r *mediaTaskRepository) ListTasksByUser(ctx context.Context, userID int64, clientTaskID string, page, pageSize int) ([]service.MediaTaskRecord, int64, error) {
	return r.ListTasksByUserAndModality(ctx, userID, "", clientTaskID, page, pageSize)
}

func (r *mediaTaskRepository) ListTasksByUserAndModality(ctx context.Context, userID int64, modality, clientTaskID string, page, pageSize int) ([]service.MediaTaskRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("database not initialized")
	}
	where := "WHERE user_id = $1"
	args := []any{userID}
	if modality != "" {
		args = append(args, modality)
		where += fmt.Sprintf(" AND modality = $%d", len(args))
	}
	if clientTaskID != "" {
		args = append(args, clientTaskID)
		where += fmt.Sprintf(" AND client_task_id = $%d", len(args))
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM media_tasks "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	args = append(args, pageSize, offset)
	query := selectMediaTaskColumns + where + fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.MediaTaskRecord, 0)
	for rows.Next() {
		rec, scanErr := r.scanTaskRow(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		if rec != nil {
			items = append(items, *rec)
		}
	}
	return items, total, rows.Err()
}

func (r *mediaTaskRepository) UpdateTaskState(ctx context.Context, task *service.MediaTaskRecord) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	outputs := task.Outputs
	if outputs == nil {
		outputs = []service.MediaTaskOutput{}
	}
	outputsBytes, err := json.Marshal(outputs)
	if err != nil {
		return err
	}
	billingMetaBytes, err := json.Marshal(nonNilMap(task.BillingMeta))
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `
		UPDATE media_tasks
		SET media_account_id = $2,
		    adapter_type = $3,
		    upstream_model = $4,
		    provider_name = $5,
		    upstream_task_id = $6,
		    status = $7,
		    progress = $8,
		    outputs_json = $9,
		    billing_meta = $10,
		    actual_cost = $11,
		    error_code = $12,
		    error_message = $13,
		    retry_count = $14,
		    next_poll_at = $15,
		    started_at = $16,
		    completed_at = $17,
		    updated_at = NOW()
		WHERE task_id = $1
	`,
		task.TaskID, task.MediaAccountID, task.AdapterType, task.UpstreamModel,
		task.ProviderName, task.UpstreamTaskID, task.Status, task.Progress,
		outputsBytes, billingMetaBytes, task.ActualCost, task.ErrorCode, task.ErrorMessage, task.RetryCount,
		task.NextPollAt, task.StartedAt, task.CompletedAt,
	)
	return err
}

func (r *mediaTaskRepository) ListDueTasks(ctx context.Context, now time.Time, limit int) ([]service.MediaTaskRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.QueryContext(ctx, selectMediaTaskColumns+`
		WHERE status IN ('queued', 'submitted', 'running')
		  AND (next_poll_at IS NULL OR next_poll_at <= $1)
		ORDER BY created_at ASC
		LIMIT $2
	`, now, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var items []service.MediaTaskRecord
	for rows.Next() {
		rec, scanErr := r.scanTaskRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if rec != nil {
			items = append(items, *rec)
		}
	}
	return items, rows.Err()
}

func (r *mediaTaskRepository) AppendEvent(ctx context.Context, ev service.MediaTaskEventRecord) error {
	if r == nil || r.db == nil {
		return nil
	}
	payloadBytes, _ := json.Marshal(nonNilMap(ev.Payload))
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO media_task_events (task_id, event_type, from_status, to_status, message, payload_json, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
	`, ev.TaskID, ev.EventType, ev.FromStatus, ev.ToStatus, ev.Message, payloadBytes)
	return err
}

func (r *mediaTaskRepository) MarkTaskExpiredByHoldID(ctx context.Context, holdID string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE media_tasks
		SET status = 'expired',
		    error_code = CASE WHEN error_code = '' THEN 'HOLD_EXPIRED' ELSE error_code END,
		    error_message = CASE WHEN error_message = '' THEN 'balance hold expired before completion' ELSE error_message END,
		    completed_at = COALESCE(completed_at, NOW()),
		    next_poll_at = NULL,
		    updated_at = NOW()
		WHERE hold_id = $1 AND status IN ('queued', 'submitted', 'running', 'persisting')
	`, holdID)
	return err
}

func (r *mediaTaskRepository) RecordMediaUsageLog(ctx context.Context, rec service.MediaUsageLogInput) error {
	if r == nil || r.db == nil || rec.UserID <= 0 {
		return nil
	}
	apiKeyID := rec.APIKeyID
	if apiKeyID <= 0 {
		var fallbackKeyID int64
		if err := r.db.QueryRowContext(ctx, `
			SELECT id
			FROM api_keys
			WHERE user_id = $1 AND deleted_at IS NULL
			ORDER BY CASE WHEN kind IN ('app_managed', 'yingzo_app') THEN 0 ELSE 1 END, id ASC
			LIMIT 1
		`, rec.UserID).Scan(&fallbackKeyID); err == nil && fallbackKeyID > 0 {
			apiKeyID = fallbackKeyID
		}
	}
	if apiKeyID <= 0 {
		return nil
	}
	billingMode := rec.BillingMode
	if billingMode == "" {
		billingMode = "per_request"
	}
	createdAt := rec.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	var groupID *int64
	var keyGroupID sql.NullInt64
	if err := r.db.QueryRowContext(ctx, `SELECT group_id FROM api_keys WHERE id = $1`, apiKeyID).Scan(&keyGroupID); err == nil && keyGroupID.Valid {
		v := keyGroupID.Int64
		groupID = &v
	}

	metaBytes, _ := json.Marshal(nonNilMap(rec.BillingMetadata))
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO usage_logs (
			user_id, api_key_id, account_id, request_id, model, requested_model, upstream_model,
			billing_mode, group_id, team_id, team_member_id,
			media_task_id, media_modality, billing_metadata,
			image_count, image_size, video_count, video_resolution, video_duration_seconds,
			duration_ms, inbound_endpoint,
			total_cost, actual_cost, rate_multiplier, created_at
		) VALUES (
			$1, $2, $3, $4, $5, $5, $6,
			$7, $8, $9, $10,
			$11, $12, $13,
			$14, $15, $16, $17, $18,
			$19, $20,
			$21, $22, 1, $23
		)
		ON CONFLICT (request_id, api_key_id) DO UPDATE SET
			account_id = CASE WHEN EXCLUDED.account_id > 0 THEN EXCLUDED.account_id ELSE usage_logs.account_id END,
			upstream_model = COALESCE(EXCLUDED.upstream_model, usage_logs.upstream_model),
			billing_mode = COALESCE(EXCLUDED.billing_mode, usage_logs.billing_mode),
			team_id = COALESCE(EXCLUDED.team_id, usage_logs.team_id),
			team_member_id = COALESCE(EXCLUDED.team_member_id, usage_logs.team_member_id),
			media_task_id = COALESCE(EXCLUDED.media_task_id, usage_logs.media_task_id),
			media_modality = COALESCE(EXCLUDED.media_modality, usage_logs.media_modality),
			billing_metadata = EXCLUDED.billing_metadata,
			image_count = EXCLUDED.image_count,
			image_size = COALESCE(EXCLUDED.image_size, usage_logs.image_size),
			video_count = EXCLUDED.video_count,
			video_resolution = COALESCE(EXCLUDED.video_resolution, usage_logs.video_resolution),
			video_duration_seconds = COALESCE(EXCLUDED.video_duration_seconds, usage_logs.video_duration_seconds),
			duration_ms = COALESCE(EXCLUDED.duration_ms, usage_logs.duration_ms),
			total_cost = EXCLUDED.total_cost,
			actual_cost = EXCLUDED.actual_cost
	`,
		rec.UserID, apiKeyID, rec.AccountID, rec.RequestID, rec.Model, rec.UpstreamModel,
		billingMode, groupID, rec.TeamID, rec.TeamMemberID,
		rec.MediaTaskID, rec.MediaModality, metaBytes,
		rec.ImageCount, rec.ImageSize, rec.VideoCount, rec.VideoResolution, rec.VideoDurationSeconds,
		rec.DurationMs, rec.InboundEndpoint,
		rec.TotalCost, rec.ActualCost, createdAt,
	)
	return err
}

func (r *mediaTaskRepository) scanTaskRow(scanner holdRowScanner) (*service.MediaTaskRecord, error) {
	var rec service.MediaTaskRecord
	var apiKeyID, groupID, teamID, teamMemberID, mediaAccountID sql.NullInt64
	var nextPollAt, startedAt, completedAt sql.NullTime
	var inputRaw, paramsRaw, outputsRaw, billingMetaRaw []byte

	err := scanner.Scan(
		&rec.ID, &rec.TaskID, &rec.ClientTaskID, &rec.IdempotencyKey, &rec.UserID, &apiKeyID, &groupID,
		&rec.LedgerScope, &teamID, &teamMemberID, &rec.Modality, &rec.Action, &rec.Model,
		&mediaAccountID, &rec.AdapterType, &rec.UpstreamModel,
		&rec.ProviderName, &rec.UpstreamTaskID, &rec.Status, &rec.Progress,
		&inputRaw, &paramsRaw, &outputsRaw, &billingMetaRaw,
		&rec.HoldID, &rec.EstimatedCost, &rec.HoldAmount, &rec.ActualCost,
		&rec.ErrorCode, &rec.ErrorMessage, &rec.RetryCount,
		&nextPollAt, &startedAt, &completedAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan media_task: %w", err)
	}
	if apiKeyID.Valid {
		v := apiKeyID.Int64
		rec.APIKeyID = &v
	}
	if groupID.Valid {
		v := groupID.Int64
		rec.GroupID = &v
	}
	if teamID.Valid {
		v := teamID.Int64
		rec.TeamID = &v
	}
	if teamMemberID.Valid {
		v := teamMemberID.Int64
		rec.TeamMemberID = &v
	}
	if mediaAccountID.Valid {
		v := mediaAccountID.Int64
		rec.MediaAccountID = &v
	}
	if nextPollAt.Valid {
		t := nextPollAt.Time
		rec.NextPollAt = &t
	}
	if startedAt.Valid {
		t := startedAt.Time
		rec.StartedAt = &t
	}
	if completedAt.Valid {
		t := completedAt.Time
		rec.CompletedAt = &t
	}
	if len(inputRaw) > 0 {
		_ = json.Unmarshal(inputRaw, &rec.Input)
	}
	if len(paramsRaw) > 0 {
		_ = json.Unmarshal(paramsRaw, &rec.Params)
	}
	if len(outputsRaw) > 0 {
		_ = json.Unmarshal(outputsRaw, &rec.Outputs)
	}
	if len(billingMetaRaw) > 0 {
		_ = json.Unmarshal(billingMetaRaw, &rec.BillingMeta)
	}
	return &rec, nil
}

type mediaTaskQueue struct {
	rdb *redis.Client
}

func NewMediaTaskQueue(rdb *redis.Client) service.MediaTaskQueue {
	return &mediaTaskQueue{rdb: rdb}
}

func (q *mediaTaskQueue) EnqueueTask(ctx context.Context, taskID string) error {
	if q == nil || q.rdb == nil || taskID == "" {
		return nil
	}
	return q.rdb.LPush(ctx, mediaTaskQueueRedisKey, taskID).Err()
}

func (q *mediaTaskQueue) PopTask(ctx context.Context, timeout time.Duration) (string, error) {
	if q == nil || q.rdb == nil {
		return "", nil
	}
	res, err := q.rdb.BRPop(ctx, timeout, mediaTaskQueueRedisKey).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	if err != nil || len(res) < 2 {
		return "", err
	}
	return res[1], nil
}
