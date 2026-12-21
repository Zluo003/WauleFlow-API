package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type mediaAccountRepository struct {
	db *sql.DB
}

func NewMediaAccountRepository(db *sql.DB) service.MediaAccountRepository {
	return &mediaAccountRepository{db: db}
}

const selectMediaAccountColumns = `
SELECT id, name, modality, adapter_type, base_url,
       api_key_encrypted, api_key_masked, supported_models,
       concurrency_limit, priority, weight, rate_multiplier,
       pricing_override, status, schedulable,
       temp_unschedulable_until, temp_unschedulable_reason,
       last_used_at, last_error, notes, extra,
       created_at, updated_at
FROM media_accounts
`

func (r *mediaAccountRepository) Create(ctx context.Context, rec *service.MediaAccountRecord) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	modelsJSON, err := marshalModelBindings(rec.SupportedModels)
	if err != nil {
		return err
	}
	pricingJSON, err := json.Marshal(nonNilMap(rec.PricingOverride))
	if err != nil {
		return err
	}
	extraJSON, err := json.Marshal(nonNilMap(rec.Extra))
	if err != nil {
		return err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := tx.QueryRowContext(ctx, `
		INSERT INTO media_accounts (
			name, modality, adapter_type, base_url,
			api_key_encrypted, api_key_masked, supported_models,
			concurrency_limit, priority, weight, rate_multiplier,
			pricing_override, status, schedulable,
			temp_unschedulable_until, temp_unschedulable_reason,
			last_used_at, last_error, notes, extra,
			created_at, updated_at
		) VALUES (
			$1, $2, $3, $4,
			$5, $6, $7,
			$8, $9, $10, $11,
			$12, $13, $14,
			$15, $16,
			$17, $18, $19, $20,
			NOW(), NOW()
		)
		RETURNING id, created_at, updated_at
	`,
		rec.Name, rec.Modality, rec.AdapterType, rec.BaseURL,
		rec.APIKeyEncrypted, rec.APIKeyMasked, modelsJSON,
		rec.ConcurrencyLimit, rec.Priority, rec.Weight, rec.RateMultiplier,
		pricingJSON, rec.Status, rec.Schedulable,
		rec.TempUnschedulableUntil, rec.TempUnschedulableReason,
		rec.LastUsedAt, rec.LastError, rec.Notes, extraJSON,
	).Scan(&rec.ID, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return err
	}

	groupIDs, groups, err := syncMediaAccountGroupsTx(ctx, tx, rec.ID, rec.GroupIDs)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	rec.GroupIDs = groupIDs
	rec.Groups = groups
	return nil
}

func (r *mediaAccountRepository) Update(ctx context.Context, rec *service.MediaAccountRecord) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	modelsJSON, err := marshalModelBindings(rec.SupportedModels)
	if err != nil {
		return err
	}
	pricingJSON, err := json.Marshal(nonNilMap(rec.PricingOverride))
	if err != nil {
		return err
	}
	extraJSON, err := json.Marshal(nonNilMap(rec.Extra))
	if err != nil {
		return err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	err = tx.QueryRowContext(ctx, `
		UPDATE media_accounts
		SET name = $2,
		    modality = $3,
		    adapter_type = $4,
		    base_url = $5,
		    api_key_encrypted = $6,
		    api_key_masked = $7,
		    supported_models = $8,
		    concurrency_limit = $9,
		    priority = $10,
		    weight = $11,
		    rate_multiplier = $12,
		    pricing_override = $13,
		    status = $14,
		    schedulable = $15,
		    notes = $16,
		    extra = $17,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING updated_at
	`,
		rec.ID, rec.Name, rec.Modality, rec.AdapterType, rec.BaseURL,
		rec.APIKeyEncrypted, rec.APIKeyMasked, modelsJSON,
		rec.ConcurrencyLimit, rec.Priority, rec.Weight, rec.RateMultiplier,
		pricingJSON, rec.Status, rec.Schedulable, rec.Notes, extraJSON,
	).Scan(&rec.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrMediaAccountNotFound
	}
	if err != nil {
		return err
	}

	groupIDs, groups, err := syncMediaAccountGroupsTx(ctx, tx, rec.ID, rec.GroupIDs)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	rec.GroupIDs = groupIDs
	rec.Groups = groups
	return nil
}

func (r *mediaAccountRepository) GetByID(ctx context.Context, id int64) (*service.MediaAccountRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	rec, err := scanMediaAccountRow(r.db.QueryRowContext(ctx, selectMediaAccountColumns+` WHERE id = $1`, id))
	if err != nil || rec == nil {
		return rec, err
	}
	slice := []service.MediaAccountRecord{*rec}
	if err := r.hydrateMediaAccountGroups(ctx, slice); err != nil {
		return nil, err
	}
	return &slice[0], nil
}

func (r *mediaAccountRepository) List(ctx context.Context, filter service.MediaAccountListFilter) ([]service.MediaAccountRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("database not initialized")
	}
	conds := make([]string, 0, 5)
	args := make([]any, 0, 7)

	if m := strings.TrimSpace(filter.Modality); m != "" {
		args = append(args, m)
		conds = append(conds, fmt.Sprintf("modality = $%d", len(args)))
	}
	if at := strings.TrimSpace(filter.AdapterType); at != "" {
		args = append(args, at)
		conds = append(conds, fmt.Sprintf("adapter_type = $%d", len(args)))
	}
	if st := strings.TrimSpace(filter.Status); st != "" {
		args = append(args, st)
		conds = append(conds, fmt.Sprintf("status = $%d", len(args)))
	}
	if lm := strings.TrimSpace(filter.LogicalModel); lm != "" {
		args = append(args, lm)
		conds = append(conds, fmt.Sprintf(`EXISTS (
			SELECT 1 FROM jsonb_array_elements(supported_models) elem
			WHERE LOWER(COALESCE(elem->>'logical_model', '')) = LOWER($%d)
		)`, len(args)))
	}
	if q := strings.TrimSpace(filter.Search); q != "" {
		args = append(args, "%"+q+"%")
		idx := len(args)
		conds = append(conds, fmt.Sprintf("(name ILIKE $%d OR base_url ILIKE $%d OR notes ILIKE $%d)", idx, idx, idx))
	}
	if filter.GroupID != nil && *filter.GroupID > 0 {
		args = append(args, *filter.GroupID)
		conds = append(conds, fmt.Sprintf(`EXISTS (
			SELECT 1 FROM media_account_groups mag
			WHERE mag.media_account_id = media_accounts.id AND mag.group_id = $%d
		)`, len(args)))
	}

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM media_accounts"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	offset := (page - 1) * pageSize
	args = append(args, pageSize, offset)

	query := selectMediaAccountColumns + where + fmt.Sprintf(" ORDER BY priority ASC, id ASC LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.MediaAccountRecord, 0)
	for rows.Next() {
		rec, scanErr := scanMediaAccountRow(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		if rec != nil {
			items = append(items, *rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := r.hydrateMediaAccountGroups(ctx, items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *mediaAccountRepository) ListAllByModality(ctx context.Context, modality string) ([]service.MediaAccountRecord, error) {
	if r == nil || r.db == nil {
		return []service.MediaAccountRecord{}, nil
	}
	if strings.TrimSpace(modality) == "" {
		modality = service.MediaModalityVideo
	}
	rows, err := r.db.QueryContext(ctx, selectMediaAccountColumns+` WHERE modality = $1 ORDER BY priority ASC, id ASC`, modality)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.MediaAccountRecord, 0)
	for rows.Next() {
		rec, scanErr := scanMediaAccountRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if rec != nil {
			items = append(items, *rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.hydrateMediaAccountGroups(ctx, items); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *mediaAccountRepository) UpdateStatus(ctx context.Context, id int64, status *string, schedulable *bool, clearCooldown bool) (*service.MediaAccountRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	sets := make([]string, 0, 5)
	args := []any{id}
	if status != nil {
		args = append(args, strings.TrimSpace(*status))
		sets = append(sets, fmt.Sprintf("status = $%d", len(args)))
	}
	if schedulable != nil {
		args = append(args, *schedulable)
		sets = append(sets, fmt.Sprintf("schedulable = $%d", len(args)))
	}
	if clearCooldown {
		sets = append(sets, "temp_unschedulable_until = NULL", "temp_unschedulable_reason = ''", "last_error = ''")
	}
	sets = append(sets, "updated_at = NOW()")

	res, err := r.db.ExecContext(ctx, "UPDATE media_accounts SET "+strings.Join(sets, ", ")+" WHERE id = $1", args...)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, service.ErrMediaAccountNotFound
	}
	return r.GetByID(ctx, id)
}

func (r *mediaAccountRepository) Delete(ctx context.Context, id int64) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM media_accounts WHERE id = $1`, id)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return service.ErrMediaAccountNotFound
	}
	return nil
}

func (r *mediaAccountRepository) CountActiveTasksByAccountIDs(ctx context.Context, accountIDs []int64) (map[int64]int, error) {
	out := make(map[int64]int, len(accountIDs))
	if r == nil || r.db == nil || len(accountIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, 0, len(accountIDs))
	args := make([]any, 0, len(accountIDs))
	for _, id := range accountIDs {
		args = append(args, id)
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
	}
	query := fmt.Sprintf(`
		SELECT media_account_id, COUNT(*)
		FROM media_tasks
		WHERE media_account_id IN (%s)
		  AND status IN ('queued', 'submitted', 'running', 'persisting')
		GROUP BY media_account_id
	`, strings.Join(placeholders, ","))
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var accID int64
		var cnt int
		if scanErr := rows.Scan(&accID, &cnt); scanErr != nil {
			return out, scanErr
		}
		out[accID] = cnt
	}
	return out, rows.Err()
}

func (r *mediaAccountRepository) CountActiveTasksByAccountID(ctx context.Context, accountID int64) (int, error) {
	if r == nil || r.db == nil || accountID <= 0 {
		return 0, nil
	}
	var cnt int
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM media_tasks
		WHERE media_account_id = $1
		  AND status IN ('queued', 'submitted', 'running', 'persisting')
	`, accountID).Scan(&cnt)
	return cnt, err
}

func (r *mediaAccountRepository) MarkUsed(ctx context.Context, id int64, usedAt time.Time) error {
	if r == nil || r.db == nil || id <= 0 {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE media_accounts
		SET last_used_at = $2, updated_at = NOW()
		WHERE id = $1
	`, id, usedAt)
	return err
}

func (r *mediaAccountRepository) MarkErrorAndCooldown(ctx context.Context, id int64, errMsg string, cooldownUntil *time.Time, reason string) error {
	if r == nil || r.db == nil || id <= 0 {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE media_accounts
		SET last_error = $2,
		    temp_unschedulable_until = COALESCE($3, temp_unschedulable_until),
		    temp_unschedulable_reason = CASE WHEN $3 IS NOT NULL THEN $4 ELSE temp_unschedulable_reason END,
		    updated_at = NOW()
		WHERE id = $1
	`, id, errMsg, cooldownUntil, reason)
	return err
}

func marshalModelBindings(bindings []service.MediaAccountModelBinding) ([]byte, error) {
	if bindings == nil {
		bindings = []service.MediaAccountModelBinding{}
	}
	return json.Marshal(bindings)
}

func scanMediaAccountRow(scanner holdRowScanner) (*service.MediaAccountRecord, error) {
	var rec service.MediaAccountRecord
	var modelsRaw, pricingRaw, extraRaw []byte
	var cooldownUntil, lastUsedAt sql.NullTime

	err := scanner.Scan(
		&rec.ID, &rec.Name, &rec.Modality, &rec.AdapterType, &rec.BaseURL,
		&rec.APIKeyEncrypted, &rec.APIKeyMasked, &modelsRaw,
		&rec.ConcurrencyLimit, &rec.Priority, &rec.Weight, &rec.RateMultiplier,
		&pricingRaw, &rec.Status, &rec.Schedulable,
		&cooldownUntil, &rec.TempUnschedulableReason,
		&lastUsedAt, &rec.LastError, &rec.Notes, &extraRaw,
		&rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan media_account: %w", err)
	}
	rec.APIKeyConfigured = strings.TrimSpace(rec.APIKeyEncrypted) != ""
	if cooldownUntil.Valid {
		t := cooldownUntil.Time
		rec.TempUnschedulableUntil = &t
	}
	if lastUsedAt.Valid {
		t := lastUsedAt.Time
		rec.LastUsedAt = &t
	}
	rec.SupportedModels = []service.MediaAccountModelBinding{}
	if len(modelsRaw) > 0 {
		_ = json.Unmarshal(modelsRaw, &rec.SupportedModels)
	}
	rec.PricingOverride = map[string]any{}
	if len(pricingRaw) > 0 {
		_ = json.Unmarshal(pricingRaw, &rec.PricingOverride)
	}
	rec.Extra = map[string]any{}
	if len(extraRaw) > 0 {
		_ = json.Unmarshal(extraRaw, &rec.Extra)
	}
	rec.OutputStorageRule = rec.ResolveOutputStorageRule()
	rec.GroupIDs = []int64{}
	rec.Groups = []service.MediaAccountGroupBrief{}
	return &rec, nil
}

func syncMediaAccountGroupsTx(
	ctx context.Context,
	tx *sql.Tx,
	mediaAccountID int64,
	rawGroupIDs []int64,
) ([]int64, []service.MediaAccountGroupBrief, error) {
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_account_groups WHERE media_account_id = $1`, mediaAccountID); err != nil {
		return nil, nil, err
	}
	if len(rawGroupIDs) == 0 {
		return []int64{}, []service.MediaAccountGroupBrief{}, nil
	}

	uniqueIDs := make([]int64, 0, len(rawGroupIDs))
	seen := make(map[int64]struct{}, len(rawGroupIDs))
	for _, gid := range rawGroupIDs {
		if gid <= 0 {
			return nil, nil, infraerrors.BadRequest("INVALID_GROUP_IDS", "group_ids must contain positive integers")
		}
		if _, dup := seen[gid]; dup {
			continue
		}
		seen[gid] = struct{}{}
		uniqueIDs = append(uniqueIDs, gid)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, name, platform
		FROM groups
		WHERE id = ANY($1) AND deleted_at IS NULL
		ORDER BY sort_order ASC, id ASC
	`, pq.Array(uniqueIDs))
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	foundByID := make(map[int64]service.MediaAccountGroupBrief, len(uniqueIDs))
	groups := make([]service.MediaAccountGroupBrief, 0, len(uniqueIDs))
	groupIDs := make([]int64, 0, len(uniqueIDs))
	for rows.Next() {
		var g service.MediaAccountGroupBrief
		if scanErr := rows.Scan(&g.ID, &g.Name, &g.Platform); scanErr != nil {
			return nil, nil, scanErr
		}
		foundByID[g.ID] = g
		groups = append(groups, g)
		groupIDs = append(groupIDs, g.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for _, gid := range uniqueIDs {
		if _, ok := foundByID[gid]; !ok {
			return nil, nil, infraerrors.BadRequest("INVALID_GROUP_ID", fmt.Sprintf("group %d does not exist", gid))
		}
	}

	for _, gid := range groupIDs {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO media_account_groups (media_account_id, group_id, created_at)
			VALUES ($1, $2, NOW())
			ON CONFLICT (media_account_id, group_id) DO NOTHING
		`, mediaAccountID, gid); err != nil {
			return nil, nil, err
		}
	}
	return groupIDs, groups, nil
}

func (r *mediaAccountRepository) hydrateMediaAccountGroups(ctx context.Context, accounts []service.MediaAccountRecord) error {
	if r == nil || r.db == nil || len(accounts) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(accounts))
	indexByID := make(map[int64]int, len(accounts))
	for i := range accounts {
		accounts[i].GroupIDs = []int64{}
		accounts[i].Groups = []service.MediaAccountGroupBrief{}
		ids = append(ids, accounts[i].ID)
		indexByID[accounts[i].ID] = i
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT mag.media_account_id, g.id, g.name, g.platform
		FROM media_account_groups mag
		JOIN groups g ON g.id = mag.group_id
		WHERE mag.media_account_id = ANY($1)
		  AND g.deleted_at IS NULL
		ORDER BY g.sort_order ASC, g.id ASC
	`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var accID int64
		var g service.MediaAccountGroupBrief
		if scanErr := rows.Scan(&accID, &g.ID, &g.Name, &g.Platform); scanErr != nil {
			return scanErr
		}
		if idx, ok := indexByID[accID]; ok {
			accounts[idx].GroupIDs = append(accounts[idx].GroupIDs, g.ID)
			accounts[idx].Groups = append(accounts[idx].Groups, g)
		}
	}
	return rows.Err()
}
