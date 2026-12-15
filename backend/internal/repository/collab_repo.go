package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/redis/go-redis/v9"
)

const (
	collabSignalPubSubChannel = "sub2api:collab:signal"
	collabRelayLockPrefix     = "sub2api:collab:relay:lock:"
	collabPendingRelayPrefix  = "sub2api:collab:relay:pending:"
)

type collabRepository struct {
	db *sql.DB
}

func NewCollabRepository(db *sql.DB) service.CollabRepository {
	return &collabRepository{db: db}
}

// ==================== Devices & Presence ====================

func (r *collabRepository) UpsertDevice(ctx context.Context, dev *service.UserDeviceRecord) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	addrs := dev.LanAddrs
	if addrs == nil {
		addrs = []string{}
	}
	addrsBytes, _ := json.Marshal(addrs)
	return r.db.QueryRowContext(ctx, `
		INSERT INTO user_devices (
			device_id, user_id, device_name, platform, public_key,
			lan_addrs, peer_port, online, last_seen_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5,
			$6, $7, $8, NOW(), NOW(), NOW()
		)
		ON CONFLICT (device_id) DO UPDATE SET
			user_id = EXCLUDED.user_id,
			device_name = EXCLUDED.device_name,
			platform = EXCLUDED.platform,
			public_key = CASE WHEN EXCLUDED.public_key <> '' THEN EXCLUDED.public_key ELSE user_devices.public_key END,
			lan_addrs = EXCLUDED.lan_addrs,
			peer_port = EXCLUDED.peer_port,
			online = EXCLUDED.online,
			last_seen_at = NOW(),
			updated_at = NOW()
		RETURNING id, last_seen_at
	`, dev.DeviceID, dev.UserID, dev.DeviceName, dev.Platform, dev.PublicKey, addrsBytes, dev.PeerPort, dev.Online).Scan(&dev.ID, &dev.LastSeenAt)
}

func (r *collabRepository) SetDeviceOffline(ctx context.Context, userID int64, deviceID string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE user_devices
		SET online = FALSE, last_seen_at = NOW(), updated_at = NOW()
		WHERE user_id = $1 AND device_id = $2
	`, userID, deviceID)
	return err
}

func (r *collabRepository) GetDeviceByID(ctx context.Context, deviceID string) (*service.UserDeviceRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var dev service.UserDeviceRecord
	var addrsRaw []byte
	err := r.db.QueryRowContext(ctx, `
		SELECT d.id, d.device_id, d.user_id, COALESCE(u.email, ''), COALESCE(u.username, ''), COALESCE(ua.url, ''),
		       d.device_name, d.platform, d.public_key, d.lan_addrs, d.peer_port, d.online, d.last_seen_at
		FROM user_devices d
		LEFT JOIN users u ON u.id = d.user_id
		LEFT JOIN user_avatars ua ON ua.user_id = d.user_id
		WHERE d.device_id = $1
	`, deviceID).Scan(
		&dev.ID, &dev.DeviceID, &dev.UserID, &dev.Email, &dev.Username, &dev.AvatarURL,
		&dev.DeviceName, &dev.Platform, &dev.PublicKey, &addrsRaw, &dev.PeerPort, &dev.Online, &dev.LastSeenAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(addrsRaw) > 0 {
		_ = json.Unmarshal(addrsRaw, &dev.LanAddrs)
	}
	if dev.LanAddrs == nil {
		dev.LanAddrs = []string{}
	}
	return &dev, nil
}

func (r *collabRepository) ListOnlineDevicesByUsers(ctx context.Context, userIDs []int64) ([]service.UserDeviceRecord, error) {
	if r == nil || r.db == nil || len(userIDs) == 0 {
		return []service.UserDeviceRecord{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT d.id, d.device_id, d.user_id, COALESCE(u.email, ''), COALESCE(u.username, ''), COALESCE(ua.url, ''),
		       d.device_name, d.platform, d.public_key, d.lan_addrs, d.peer_port, d.online, d.last_seen_at
		FROM user_devices d
		LEFT JOIN users u ON u.id = d.user_id
		LEFT JOIN user_avatars ua ON ua.user_id = d.user_id
		WHERE d.user_id = ANY($1) AND d.online = TRUE
		ORDER BY d.last_seen_at DESC
	`, pq.Array(userIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.UserDeviceRecord, 0)
	for rows.Next() {
		var dev service.UserDeviceRecord
		var addrsRaw []byte
		if err := rows.Scan(
			&dev.ID, &dev.DeviceID, &dev.UserID, &dev.Email, &dev.Username, &dev.AvatarURL,
			&dev.DeviceName, &dev.Platform, &dev.PublicKey, &addrsRaw, &dev.PeerPort, &dev.Online, &dev.LastSeenAt,
		); err != nil {
			return nil, err
		}
		if len(addrsRaw) > 0 {
			_ = json.Unmarshal(addrsRaw, &dev.LanAddrs)
		}
		if dev.LanAddrs == nil {
			dev.LanAddrs = []string{}
		}
		out = append(out, dev)
	}
	return out, rows.Err()
}

func (r *collabRepository) ListUsersSummaryByIDs(ctx context.Context, userIDs []int64) ([]service.CollabContactRecord, error) {
	if r == nil || r.db == nil || len(userIDs) == 0 {
		return []service.CollabContactRecord{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT u.id, COALESCE(u.email, ''), COALESCE(u.username, ''), COALESCE(ua.url, ''),
		       MAX(d.last_seen_at)
		FROM users u
		LEFT JOIN user_avatars ua ON ua.user_id = u.id
		LEFT JOIN user_devices d ON d.user_id = u.id
		WHERE u.id = ANY($1) AND u.deleted_at IS NULL
		GROUP BY u.id, u.email, u.username, ua.url
		ORDER BY u.id ASC
	`, pq.Array(userIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.CollabContactRecord, 0, len(userIDs))
	for rows.Next() {
		var contact service.CollabContactRecord
		var lastSeen sql.NullTime
		if err := rows.Scan(&contact.UserID, &contact.Email, &contact.Username, &contact.AvatarURL, &lastSeen); err != nil {
			return nil, err
		}
		contact.Devices = []service.UserDeviceRecord{}
		if lastSeen.Valid {
			t := lastSeen.Time
			contact.LastSeenAt = &t
		}
		out = append(out, contact)
	}
	return out, rows.Err()
}

const (
	// sameActiveTeamOwnerGranteeSQL 强制共享隔离边界：
	// 团队成员仅可在同一活跃团队内部共享；非团队个人账号仅可与其他个人账号共享。
	sameActiveTeamOwnerGranteeSQL = `
		COALESCE((
			SELECT tm_o.team_id
			FROM team_members tm_o
			JOIN teams t_o ON t_o.id = tm_o.team_id AND t_o.status <> 'dissolved'
			WHERE tm_o.user_id = l.owner_user_id AND tm_o.status = 'active'
			LIMIT 1
		), 0) = COALESCE((
			SELECT tm_g.team_id
			FROM team_members tm_g
			JOIN teams t_g ON t_g.id = tm_g.team_id AND t_g.status <> 'dissolved'
			WHERE tm_g.user_id = g.grantee_user_id AND tm_g.status = 'active'
			LIMIT 1
		), 0)`

	// ownerInGrantedTeamSQL 校验团队级共享的库主仍为该活跃团队成员。
	ownerInGrantedTeamSQL = `
		EXISTS (
			SELECT 1
			FROM team_members tm_owner
			JOIN teams t_owner ON t_owner.id = tm_owner.team_id AND t_owner.status = 'active'
			WHERE tm_owner.team_id = g.grantee_team_id
			  AND tm_owner.user_id = l.owner_user_id
			  AND tm_owner.status = 'active'
		)`
)

func (r *collabRepository) ListAuthorizedPeerUserIDs(ctx context.Context, userID int64) ([]int64, []int64, error) {
	if r == nil || r.db == nil {
		return nil, nil, nil
	}

	// 1. 同活跃团队成员（含主账号与普通成员）
	var sameTeam []int64
	teamRows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT tm2.user_id
		FROM team_members tm1
		JOIN teams t ON t.id = tm1.team_id AND t.status = 'active'
		JOIN team_members tm2 ON tm2.team_id = tm1.team_id AND tm2.status = 'active'
		WHERE tm1.user_id = $1 AND tm1.status = 'active' AND tm2.user_id <> $1
	`, userID)
	if err != nil {
		return nil, nil, err
	}
	for teamRows.Next() {
		var uid int64
		if scanErr := teamRows.Scan(&uid); scanErr == nil {
			sameTeam = append(sameTeam, uid)
		}
	}
	_ = teamRows.Close()

	// 2. 存在有效（accepted）且满足团队/个人边界隔离的共享库双向授权联系人
	var shared []int64
	sharedRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT DISTINCT peer_uid FROM (
			SELECT g.grantee_user_id AS peer_uid
			FROM shared_asset_libraries l
			JOIN shared_asset_library_grants g ON g.library_id = l.id
			WHERE l.status = 'active' AND l.owner_user_id = $1 AND g.status = 'accepted' AND g.grantee_type = 'user' AND g.grantee_user_id IS NOT NULL
			  AND %s
			UNION
			SELECT l.owner_user_id AS peer_uid
			FROM shared_asset_libraries l
			JOIN shared_asset_library_grants g ON g.library_id = l.id
			WHERE l.status = 'active' AND g.status = 'accepted' AND g.grantee_type = 'user' AND g.grantee_user_id = $1
			  AND %s
			UNION
			SELECT l.owner_user_id AS peer_uid
			FROM shared_asset_libraries l
			JOIN shared_asset_library_grants g ON g.library_id = l.id
			JOIN team_members tm ON tm.team_id = g.grantee_team_id AND tm.user_id = $1 AND tm.status = 'active'
			JOIN teams t ON t.id = tm.team_id AND t.status = 'active'
			WHERE l.status = 'active' AND g.status = 'accepted' AND g.grantee_type = 'team'
			  AND %s
		) sub
		WHERE peer_uid <> $1
	`, sameActiveTeamOwnerGranteeSQL, sameActiveTeamOwnerGranteeSQL, ownerInGrantedTeamSQL), userID)
	if err != nil {
		return sameTeam, nil, err
	}
	for sharedRows.Next() {
		var uid int64
		if scanErr := sharedRows.Scan(&uid); scanErr == nil {
			shared = append(shared, uid)
		}
	}
	_ = sharedRows.Close()

	return sameTeam, shared, nil
}

// ==================== Inbox ====================

func (r *collabRepository) CreateInboxItem(ctx context.Context, item *service.CollabInboxItemRecord) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	metaBytes, _ := json.Marshal(nonNilMap(item.Metadata))
	return r.db.QueryRowContext(ctx, `
		INSERT INTO collab_inbox_items (
			item_id, sender_user_id, sender_device_id, target_user_id, target_device_id,
			filename, mime_type, size_bytes, sha256, object_key, thumb_object_key,
			note, metadata_json, status, expires_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5,
			$6, $7, $8, $9, $10, $11,
			$12, $13, $14, $15, NOW(), NOW()
		)
		RETURNING id, created_at
	`,
		item.ItemID, item.SenderUserID, item.SenderDeviceID, item.TargetUserID, item.TargetDeviceID,
		item.Filename, item.MimeType, item.SizeBytes, item.SHA256, item.ObjectKey, item.ThumbObjectKey,
		item.Note, metaBytes, item.Status, item.ExpiresAt,
	).Scan(&item.ID, &item.CreatedAt)
}

func (r *collabRepository) ListInboxItems(ctx context.Context, targetUserID int64, status string, limit int) ([]service.CollabInboxItemRecord, error) {
	if r == nil || r.db == nil {
		return []service.CollabInboxItemRecord{}, nil
	}
	where := "WHERE i.target_user_id = $1"
	args := []any{targetUserID}
	if status != "" {
		args = append(args, status)
		where += fmt.Sprintf(" AND i.status = $%d", len(args))
	}
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT i.id, i.item_id, i.sender_user_id, COALESCE(u.email, ''), i.sender_device_id,
		       i.target_user_id, i.target_device_id, i.filename, i.mime_type, i.size_bytes,
		       i.sha256, i.object_key, i.thumb_object_key, i.note, i.metadata_json,
		       i.status, i.acked_at, i.expires_at, i.created_at
		FROM collab_inbox_items i
		LEFT JOIN users u ON u.id = i.sender_user_id
		%s
		ORDER BY i.created_at DESC
		LIMIT $%d
	`, where, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.CollabInboxItemRecord, 0)
	for rows.Next() {
		item, scanErr := scanInboxItem(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if item != nil {
			out = append(out, *item)
		}
	}
	return out, rows.Err()
}

func (r *collabRepository) GetInboxItemByID(ctx context.Context, itemID string) (*service.CollabInboxItemRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	return scanInboxItem(r.db.QueryRowContext(ctx, `
		SELECT i.id, i.item_id, i.sender_user_id, COALESCE(u.email, ''), i.sender_device_id,
		       i.target_user_id, i.target_device_id, i.filename, i.mime_type, i.size_bytes,
		       i.sha256, i.object_key, i.thumb_object_key, i.note, i.metadata_json,
		       i.status, i.acked_at, i.expires_at, i.created_at
		FROM collab_inbox_items i
		LEFT JOIN users u ON u.id = i.sender_user_id
		WHERE i.item_id = $1
	`, itemID))
}

func (r *collabRepository) AckInboxItem(ctx context.Context, targetUserID int64, itemID string) (*service.CollabInboxItemRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE collab_inbox_items
		SET status = 'acked', acked_at = COALESCE(acked_at, NOW()), updated_at = NOW()
		WHERE item_id = $1 AND target_user_id = $2
	`, itemID, targetUserID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, nil
	}
	return r.GetInboxItemByID(ctx, itemID)
}

func scanInboxItem(scanner holdRowScanner) (*service.CollabInboxItemRecord, error) {
	var item service.CollabInboxItemRecord
	var metaRaw []byte
	var ackedAt sql.NullTime
	err := scanner.Scan(
		&item.ID, &item.ItemID, &item.SenderUserID, &item.SenderEmail, &item.SenderDeviceID,
		&item.TargetUserID, &item.TargetDeviceID, &item.Filename, &item.MimeType, &item.SizeBytes,
		&item.SHA256, &item.ObjectKey, &item.ThumbObjectKey, &item.Note, &metaRaw,
		&item.Status, &ackedAt, &item.ExpiresAt, &item.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if ackedAt.Valid {
		t := ackedAt.Time
		item.AckedAt = &t
	}
	if len(metaRaw) > 0 {
		_ = json.Unmarshal(metaRaw, &item.Metadata)
	}
	return &item, nil
}

// ==================== Shared Asset Libraries ====================

func decodeFoldersJSON(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func (r *collabRepository) CreateSharedLibrary(ctx context.Context, ownerUserID int64, name, description string) (*service.SharedLibraryRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	var lib service.SharedLibraryRecord
	var foldersRaw []byte
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO shared_asset_libraries (owner_user_id, name, description, folders, latest_revision, grant_version, status, created_at, updated_at)
		VALUES ($1, $2, $3, '[]'::jsonb, 0, 1, 'active', NOW(), NOW())
		RETURNING id, owner_user_id, name, description, folders, latest_revision, grant_version, status, created_at, updated_at
	`, ownerUserID, name, description).Scan(
		&lib.ID, &lib.OwnerUserID, &lib.Name, &lib.Description, &foldersRaw,
		&lib.LatestRevision, &lib.GrantVersion, &lib.Status, &lib.CreatedAt, &lib.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	lib.LibraryID = lib.ID
	lib.Revision = lib.LatestRevision
	lib.Role = "owner"
	lib.Folders = decodeFoldersJSON(foldersRaw)
	return &lib, nil
}

func (r *collabRepository) GetSharedLibrary(ctx context.Context, libraryID int64) (*service.SharedLibraryRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var lib service.SharedLibraryRecord
	var foldersRaw []byte
	err := r.db.QueryRowContext(ctx, `
		SELECT l.id, l.owner_user_id, COALESCE(u.email, ''), l.name, l.description,
		       COALESCE(l.folders, '[]'::jsonb), l.latest_revision, l.grant_version, l.status, l.created_at, l.updated_at
		FROM shared_asset_libraries l
		LEFT JOIN users u ON u.id = l.owner_user_id
		WHERE l.id = $1
	`, libraryID).Scan(
		&lib.ID, &lib.OwnerUserID, &lib.OwnerEmail, &lib.Name, &lib.Description,
		&foldersRaw, &lib.LatestRevision, &lib.GrantVersion, &lib.Status, &lib.CreatedAt, &lib.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lib.LibraryID = lib.ID
	lib.Revision = lib.LatestRevision
	lib.Folders = decodeFoldersJSON(foldersRaw)
	return &lib, nil
}

func (r *collabRepository) UpdateLibraryFolders(ctx context.Context, libraryID int64, folders []string) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	if folders == nil {
		folders = []string{}
	}
	raw, err := json.Marshal(folders)
	if err != nil {
		return nil, err
	}
	var updatedRaw []byte
	err = r.db.QueryRowContext(ctx, `
		UPDATE shared_asset_libraries
		SET folders = $2::jsonb, updated_at = NOW()
		WHERE id = $1 AND status = 'active'
		RETURNING COALESCE(folders, '[]'::jsonb)
	`, libraryID, raw).Scan(&updatedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrSharedLibraryNotFound
	}
	if err != nil {
		return nil, err
	}
	return decodeFoldersJSON(updatedRaw), nil
}

func (r *collabRepository) ListLibraryFolders(ctx context.Context, libraryID int64) ([]string, error) {
	if r == nil || r.db == nil {
		return []string{}, nil
	}
	folderSet := make(map[string]struct{})
	addWithAncestors := func(dir string) {
		clean := strings.Trim(strings.ReplaceAll(strings.TrimSpace(dir), "\\", "/"), "/")
		if clean == "" || clean == "." {
			return
		}
		parts := strings.Split(clean, "/")
		for i := range parts {
			if parts[i] == "" || parts[i] == "." || parts[i] == ".." {
				return
			}
			folderSet[strings.Join(parts[:i+1], "/")] = struct{}{}
		}
	}

	var foldersRaw []byte
	if err := r.db.QueryRowContext(ctx, `SELECT COALESCE(folders, '[]'::jsonb) FROM shared_asset_libraries WHERE id = $1`, libraryID).Scan(&foldersRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrSharedLibraryNotFound
		}
		return nil, err
	}
	for _, f := range decodeFoldersJSON(foldersRaw) {
		addWithAncestors(f)
	}

	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT rel_path FROM shared_asset_items WHERE library_id = $1 AND deleted = FALSE`, libraryID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var relPath string
		if scanErr := rows.Scan(&relPath); scanErr == nil {
			dir := path.Dir(strings.ReplaceAll(relPath, "\\", "/"))
			if dir != "." && dir != "/" && dir != "" {
				addWithAncestors(dir)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]string, 0, len(folderSet))
	for f := range folderSet {
		out = append(out, f)
	}
	sort.Strings(out)
	return out, nil
}

// ArchiveSharedLibrary 取消共享素材库：将库置为 archived、递增 grant_version 并撤销所有未撤销授权，不物理删除数据。
func (r *collabRepository) ArchiveSharedLibrary(ctx context.Context, libraryID int64) (int64, []int64, error) {
	if r == nil || r.db == nil {
		return 0, nil, errors.New("database not initialized")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	affectedSet := make(map[int64]struct{})
	rows, qErr := tx.QueryContext(ctx, `
		SELECT DISTINCT uid FROM (
			SELECT g.grantee_user_id AS uid
			FROM shared_asset_library_grants g
			WHERE g.library_id = $1 AND g.status IN ('pending', 'accepted') AND g.grantee_type = 'user' AND g.grantee_user_id IS NOT NULL
			UNION
			SELECT tm.user_id AS uid
			FROM shared_asset_library_grants g
			JOIN team_members tm ON tm.team_id = g.grantee_team_id AND tm.status IN ('active', 'leaving')
			WHERE g.library_id = $1 AND g.status IN ('pending', 'accepted') AND g.grantee_type = 'team' AND g.grantee_team_id IS NOT NULL
		) sub
	`, libraryID)
	if qErr == nil {
		for rows.Next() {
			var uid int64
			if rows.Scan(&uid) == nil && uid > 0 {
				affectedSet[uid] = struct{}{}
			}
		}
		_ = rows.Close()
	}

	var newVersion int64
	if err := tx.QueryRowContext(ctx, `
		UPDATE shared_asset_libraries
		SET status = 'archived', grant_version = grant_version + 1, updated_at = NOW()
		WHERE id = $1
		RETURNING grant_version
	`, libraryID).Scan(&newVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil, service.ErrSharedLibraryNotFound
		}
		return 0, nil, err
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE shared_asset_library_grants
		SET status = 'revoked', revoked_at = NOW(), updated_at = NOW()
		WHERE library_id = $1 AND status IN ('pending', 'accepted')
	`, libraryID); err != nil {
		return 0, nil, err
	}

	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	affected := make([]int64, 0, len(affectedSet))
	for uid := range affectedSet {
		affected = append(affected, uid)
	}
	return newVersion, affected, nil
}

func (r *collabRepository) ListUserSharedLibraries(ctx context.Context, userID int64) ([]service.SharedLibraryRecord, []service.SharedLibraryRecord, error) {
	if r == nil || r.db == nil {
		return []service.SharedLibraryRecord{}, []service.SharedLibraryRecord{}, nil
	}
	owned := make([]service.SharedLibraryRecord, 0)
	ownedRows, err := r.db.QueryContext(ctx, `
		SELECT l.id, l.owner_user_id, COALESCE(u.email, ''), l.name, l.description,
		       COALESCE(l.folders, '[]'::jsonb), l.latest_revision, l.grant_version, l.status, l.created_at, l.updated_at
		FROM shared_asset_libraries l
		LEFT JOIN users u ON u.id = l.owner_user_id
		WHERE l.owner_user_id = $1 AND l.status = 'active'
		ORDER BY l.updated_at DESC
	`, userID)
	if err != nil {
		return nil, nil, err
	}
	for ownedRows.Next() {
		var lib service.SharedLibraryRecord
		var foldersRaw []byte
		if scanErr := ownedRows.Scan(
			&lib.ID, &lib.OwnerUserID, &lib.OwnerEmail, &lib.Name, &lib.Description,
			&foldersRaw, &lib.LatestRevision, &lib.GrantVersion, &lib.Status, &lib.CreatedAt, &lib.UpdatedAt,
		); scanErr != nil {
			_ = ownedRows.Close()
			return nil, nil, scanErr
		}
		lib.LibraryID = lib.ID
		lib.Revision = lib.LatestRevision
		lib.Role = "owner"
		lib.Folders = decodeFoldersJSON(foldersRaw)
		owned = append(owned, lib)
	}
	_ = ownedRows.Close()

	// 挂载库：直接 user 授权 + 活跃团队 team 授权（实时校验团队/个人边界，入团或退团后跨边界授权自动失权）
	mounted := make([]service.SharedLibraryRecord, 0)
	mountedRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT DISTINCT ON (l.id)
		       l.id, l.owner_user_id, COALESCE(u.email, ''), l.name, l.description,
		       COALESCE(l.folders, '[]'::jsonb), l.latest_revision, g.id, l.grant_version, g.role, l.status, l.created_at, l.updated_at
		FROM shared_asset_libraries l
		JOIN shared_asset_library_grants g ON g.library_id = l.id AND g.status = 'accepted'
		LEFT JOIN users u ON u.id = l.owner_user_id
		LEFT JOIN team_members tm ON g.grantee_type = 'team' AND tm.team_id = g.grantee_team_id AND tm.user_id = $1 AND tm.status = 'active'
		LEFT JOIN teams t ON tm.team_id = t.id AND t.status = 'active'
		WHERE l.status = 'active'
		  AND l.owner_user_id <> $1
		  AND (
		      (g.grantee_type = 'user' AND g.grantee_user_id = $1 AND %s)
		      OR (g.grantee_type = 'team' AND t.id IS NOT NULL AND %s)
		  )
		ORDER BY l.id, CASE WHEN g.role = 'editor' THEN 0 ELSE 1 END, g.id DESC
	`, sameActiveTeamOwnerGranteeSQL, ownerInGrantedTeamSQL), userID)
	if err != nil {
		return owned, nil, err
	}
	for mountedRows.Next() {
		var lib service.SharedLibraryRecord
		var foldersRaw []byte
		if scanErr := mountedRows.Scan(
			&lib.ID, &lib.OwnerUserID, &lib.OwnerEmail, &lib.Name, &lib.Description,
			&foldersRaw, &lib.LatestRevision, &lib.GrantID, &lib.GrantVersion, &lib.Role, &lib.Status, &lib.CreatedAt, &lib.UpdatedAt,
		); scanErr != nil {
			_ = mountedRows.Close()
			return nil, nil, scanErr
		}
		lib.LibraryID = lib.ID
		lib.Revision = lib.LatestRevision
		lib.Folders = decodeFoldersJSON(foldersRaw)
		mounted = append(mounted, lib)
	}
	_ = mountedRows.Close()

	return owned, mounted, nil
}

func (r *collabRepository) CheckLibraryAccess(ctx context.Context, userID, libraryID int64) (string, int64, int64, bool, error) {
	if r == nil || r.db == nil {
		return "", 0, 0, false, errors.New("database not initialized")
	}
	var ownerID, grantVersion int64
	var status string
	err := r.db.QueryRowContext(ctx, `SELECT owner_user_id, grant_version, status FROM shared_asset_libraries WHERE id = $1`, libraryID).Scan(&ownerID, &grantVersion, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, 0, false, nil
	}
	if err != nil {
		return "", 0, 0, false, err
	}
	if status != "active" {
		return "", 0, grantVersion, false, nil
	}
	if ownerID == userID {
		return "owner", 0, grantVersion, true, nil
	}

	var grantID int64
	var role string
	err = r.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT g.id, g.role
		FROM shared_asset_library_grants g
		JOIN shared_asset_libraries l ON l.id = g.library_id AND l.status = 'active'
		LEFT JOIN team_members tm ON g.grantee_type = 'team' AND tm.team_id = g.grantee_team_id AND tm.user_id = $1 AND tm.status = 'active'
		LEFT JOIN teams t ON tm.team_id = t.id AND t.status = 'active'
		WHERE g.library_id = $2
		  AND g.status = 'accepted'
		  AND (
		      (g.grantee_type = 'user' AND g.grantee_user_id = $1 AND %s)
		      OR (g.grantee_type = 'team' AND t.id IS NOT NULL AND %s)
		  )
		ORDER BY CASE WHEN g.role = 'editor' THEN 0 ELSE 1 END, g.id DESC
		LIMIT 1
	`, sameActiveTeamOwnerGranteeSQL, ownerInGrantedTeamSQL), userID, libraryID).Scan(&grantID, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, grantVersion, false, nil
	}
	if err != nil {
		return "", 0, grantVersion, false, err
	}
	return role, grantID, grantVersion, true, nil
}

func (r *collabRepository) ListLibraryAuthorizedUserIDs(ctx context.Context, libraryID int64) ([]int64, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT DISTINCT uid FROM (
			SELECT owner_user_id AS uid FROM shared_asset_libraries WHERE id = $1 AND status = 'active'
			UNION
			SELECT g.grantee_user_id AS uid
			FROM shared_asset_library_grants g
			JOIN shared_asset_libraries l ON l.id = g.library_id AND l.status = 'active'
			WHERE g.library_id = $1 AND g.status = 'accepted' AND g.grantee_type = 'user' AND g.grantee_user_id IS NOT NULL
			  AND %s
			UNION
			SELECT tm.user_id AS uid
			FROM shared_asset_library_grants g
			JOIN shared_asset_libraries l ON l.id = g.library_id AND l.status = 'active'
			JOIN team_members tm ON tm.team_id = g.grantee_team_id AND tm.status = 'active'
			JOIN teams t ON t.id = tm.team_id AND t.status = 'active'
			WHERE g.library_id = $1 AND g.status = 'accepted' AND g.grantee_type = 'team'
			  AND %s
		) sub
	`, sameActiveTeamOwnerGranteeSQL, ownerInGrantedTeamSQL), libraryID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var uid int64
		if scanErr := rows.Scan(&uid); scanErr == nil {
			out = append(out, uid)
		}
	}
	return out, rows.Err()
}

func (r *collabRepository) ListLibraryGrants(ctx context.Context, libraryID int64) ([]service.SharedLibraryGrantRecord, error) {
	if r == nil || r.db == nil {
		return []service.SharedLibraryGrantRecord{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT g.id, g.library_id, COALESCE(l.name, ''), '', g.grantee_type,
		       g.grantee_user_id, COALESCE(u.email, ''),
		       g.grantee_team_id, COALESCE(t.name, ''),
		       COALESCE(l.owner_user_id, 0), COALESCE(ou.email, ''),
		       g.role, g.status, g.granted_by_user_id,
		       g.responded_at, g.revoked_at, g.created_at
		FROM shared_asset_library_grants g
		LEFT JOIN shared_asset_libraries l ON l.id = g.library_id
		LEFT JOIN users ou ON ou.id = l.owner_user_id
		LEFT JOIN users u ON u.id = g.grantee_user_id
		LEFT JOIN teams t ON t.id = g.grantee_team_id
		WHERE g.library_id = $1
		ORDER BY g.created_at DESC
	`, libraryID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.SharedLibraryGrantRecord, 0)
	for rows.Next() {
		g, scanErr := scanGrantRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if g != nil {
			out = append(out, *g)
		}
	}
	return out, rows.Err()
}

func (r *collabRepository) ListUserGrants(ctx context.Context, userID int64) ([]service.SharedLibraryGrantRecord, error) {
	if r == nil || r.db == nil {
		return []service.SharedLibraryGrantRecord{}, nil
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT g.id, g.library_id, COALESCE(l.name, ''),
		       CASE WHEN l.owner_user_id = $1 THEN 'outgoing' ELSE 'incoming' END,
		       g.grantee_type,
		       g.grantee_user_id, COALESCE(u.email, ''),
		       g.grantee_team_id, COALESCE(t.name, ''),
		       COALESCE(l.owner_user_id, 0), COALESCE(ou.email, ''),
		       g.role, g.status, g.granted_by_user_id,
		       g.responded_at, g.revoked_at, g.created_at
		FROM shared_asset_library_grants g
		JOIN shared_asset_libraries l ON l.id = g.library_id AND l.status = 'active'
		LEFT JOIN users ou ON ou.id = l.owner_user_id
		LEFT JOIN users u ON u.id = g.grantee_user_id
		LEFT JOIN teams t ON t.id = g.grantee_team_id
		WHERE g.status IN ('pending', 'accepted')
		  AND (
		      (g.grantee_type = 'user' AND g.grantee_user_id IS NOT NULL AND %s)
		      OR (g.grantee_type = 'team' AND g.grantee_team_id IS NOT NULL AND %s)
		  )
		  AND (
		      l.owner_user_id = $1
		      OR (g.grantee_type = 'user' AND g.grantee_user_id = $1)
		      OR (
		          g.grantee_type = 'team'
		          AND g.grantee_team_id IS NOT NULL
		          AND EXISTS (
		              SELECT 1
		              FROM team_members tm
		              JOIN teams active_t ON active_t.id = tm.team_id AND active_t.status = 'active'
		              WHERE tm.team_id = g.grantee_team_id
		                AND tm.user_id = $1
		                AND tm.status = 'active'
		          )
		      )
		  )
		ORDER BY CASE WHEN g.status = 'pending' THEN 0 ELSE 1 END, g.created_at DESC, g.id DESC
	`, sameActiveTeamOwnerGranteeSQL, ownerInGrantedTeamSQL), userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.SharedLibraryGrantRecord, 0)
	for rows.Next() {
		g, scanErr := scanGrantRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if g != nil {
			out = append(out, *g)
		}
	}
	return out, rows.Err()
}

func (r *collabRepository) CreateLibraryGrant(ctx context.Context, grant *service.SharedLibraryGrantRecord) (*service.SharedLibraryGrantRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO shared_asset_library_grants (
			library_id, grantee_type, grantee_user_id, grantee_team_id,
			role, status, granted_by_user_id, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW())
		RETURNING id, created_at
	`,
		grant.LibraryID, grant.GranteeType, grant.GranteeUserID, grant.GranteeTeamID,
		grant.Role, grant.Status, grant.GrantedByUserID,
	).Scan(&grant.ID, &grant.CreatedAt)
	if err != nil {
		return nil, err
	}
	grant.GrantID = grant.ID
	return grant, nil
}

func (r *collabRepository) GetLibraryGrant(ctx context.Context, libraryID, grantID int64) (*service.SharedLibraryGrantRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	return scanGrantRow(r.db.QueryRowContext(ctx, `
		SELECT g.id, g.library_id, COALESCE(l.name, ''), '', g.grantee_type,
		       g.grantee_user_id, COALESCE(u.email, ''),
		       g.grantee_team_id, COALESCE(t.name, ''),
		       COALESCE(l.owner_user_id, 0), COALESCE(ou.email, ''),
		       g.role, g.status, g.granted_by_user_id,
		       g.responded_at, g.revoked_at, g.created_at
		FROM shared_asset_library_grants g
		LEFT JOIN shared_asset_libraries l ON l.id = g.library_id
		LEFT JOIN users ou ON ou.id = l.owner_user_id
		LEFT JOIN users u ON u.id = g.grantee_user_id
		LEFT JOIN teams t ON t.id = g.grantee_team_id
		WHERE g.library_id = $1 AND g.id = $2
	`, libraryID, grantID))
}

func (r *collabRepository) UpdateGrantStatus(ctx context.Context, libraryID, grantID int64, status string, incrementGrantVersion bool) (int64, []int64, error) {
	if r == nil || r.db == nil {
		return 0, nil, errors.New("database not initialized")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var granteeType string
	var granteeUserID, granteeTeamID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `
		SELECT grantee_type, grantee_user_id, grantee_team_id
		FROM shared_asset_library_grants
		WHERE id = $1 AND library_id = $2
		FOR UPDATE
	`, grantID, libraryID).Scan(&granteeType, &granteeUserID, &granteeTeamID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil, service.ErrSharedGrantNotFound
		}
		return 0, nil, err
	}

	if status == service.SharedGrantStatusRevoked {
		if _, err := tx.ExecContext(ctx, `
			UPDATE shared_asset_library_grants
			SET status = 'revoked', revoked_at = NOW(), updated_at = NOW()
			WHERE id = $1
		`, grantID); err != nil {
			return 0, nil, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			UPDATE shared_asset_library_grants
			SET status = $2, responded_at = NOW(), updated_at = NOW()
			WHERE id = $1
		`, grantID, status); err != nil {
			return 0, nil, err
		}
	}

	var newVersion int64
	if incrementGrantVersion {
		if err := tx.QueryRowContext(ctx, `
			UPDATE shared_asset_libraries
			SET grant_version = grant_version + 1, updated_at = NOW()
			WHERE id = $1
			RETURNING grant_version
		`, libraryID).Scan(&newVersion); err != nil {
			return 0, nil, err
		}
	} else {
		_ = tx.QueryRowContext(ctx, `SELECT grant_version FROM shared_asset_libraries WHERE id = $1`, libraryID).Scan(&newVersion)
	}

	var affected []int64
	if granteeType == service.SharedGrantTypeUser && granteeUserID.Valid {
		affected = []int64{granteeUserID.Int64}
	} else if granteeType == service.SharedGrantTypeTeam && granteeTeamID.Valid {
		rows, qErr := tx.QueryContext(ctx, `SELECT user_id FROM team_members WHERE team_id = $1 AND status IN ('active', 'leaving')`, granteeTeamID.Int64)
		if qErr == nil {
			for rows.Next() {
				var uid int64
				if rows.Scan(&uid) == nil {
					affected = append(affected, uid)
				}
			}
			_ = rows.Close()
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	return newVersion, affected, nil
}

func scanGrantRow(scanner holdRowScanner) (*service.SharedLibraryGrantRecord, error) {
	var g service.SharedLibraryGrantRecord
	var userID, teamID sql.NullInt64
	var respondedAt, revokedAt sql.NullTime
	err := scanner.Scan(
		&g.ID, &g.LibraryID, &g.LibraryName, &g.Direction, &g.GranteeType,
		&userID, &g.GranteeEmail, &teamID, &g.GranteeTeamName,
		&g.OwnerUserID, &g.OwnerEmail,
		&g.Role, &g.Status, &g.GrantedByUserID,
		&respondedAt, &revokedAt, &g.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	g.GrantID = g.ID
	if userID.Valid {
		v := userID.Int64
		g.GranteeUserID = &v
		if g.GranteeType == service.SharedGrantTypeUser {
			g.GranteeID = v
		}
	}
	if teamID.Valid {
		v := teamID.Int64
		g.GranteeTeamID = &v
		if g.GranteeType == service.SharedGrantTypeTeam {
			g.GranteeID = v
		}
	}
	if respondedAt.Valid {
		t := respondedAt.Time
		g.RespondedAt = &t
	}
	if revokedAt.Valid {
		t := revokedAt.Time
		g.RevokedAt = &t
	}
	return &g, nil
}

func (r *collabRepository) UpsertSharedItem(ctx context.Context, libraryID, actorUserID, itemID int64, req service.UpsertSharedItemRequest) (*service.SharedAssetItemRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 原子递增库内单调 revision
	var nextRev int64
	if err := tx.QueryRowContext(ctx, `
		UPDATE shared_asset_libraries
		SET latest_revision = latest_revision + 1, updated_at = NOW()
		WHERE id = $1
		RETURNING latest_revision
	`, libraryID).Scan(&nextRev); err != nil {
		return nil, err
	}

	metaBytes, _ := json.Marshal(nonNilMap(req.Metadata))
	mimeType := strings.TrimSpace(req.MimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	var item service.SharedAssetItemRecord
	if itemID > 0 {
		err = tx.QueryRowContext(ctx, `
			UPDATE shared_asset_items
			SET rel_path = $3, filename = $4, mime_type = $5, size_bytes = $6,
			    sha256 = $7, head_tail_hash = $8, thumb_object_key = $9,
			    source_device_id = $10, metadata_json = $11,
			    deleted = FALSE, revision = $12, updated_at = NOW()
			WHERE id = $1 AND library_id = $2
			RETURNING id, library_id, rel_path, filename, mime_type, size_bytes,
			          sha256, head_tail_hash, thumb_object_key, source_device_id,
			          deleted, revision, created_by_user_id, created_at, updated_at
		`, itemID, libraryID, req.RelPath, req.Filename, mimeType, req.SizeBytes,
			req.SHA256, req.HeadTailHash, req.ThumbObjectKey, req.SourceDeviceID, metaBytes, nextRev,
		).Scan(
			&item.ID, &item.LibraryID, &item.RelPath, &item.Filename, &item.MimeType, &item.SizeBytes,
			&item.SHA256, &item.HeadTailHash, &item.ThumbObjectKey, &item.SourceDeviceID,
			&item.Deleted, &item.Revision, &item.CreatedByUserID, &item.CreatedAt, &item.UpdatedAt,
		)
	} else {
		// 按 (library_id, rel_path) 若存在则原地覆盖升级 revision，否则插入新条目
		var existingID int64
		_ = tx.QueryRowContext(ctx, `SELECT id FROM shared_asset_items WHERE library_id = $1 AND rel_path = $2 LIMIT 1`, libraryID, req.RelPath).Scan(&existingID)
		if existingID > 0 {
			err = tx.QueryRowContext(ctx, `
				UPDATE shared_asset_items
				SET filename = $3, mime_type = $4, size_bytes = $5,
				    sha256 = $6, head_tail_hash = $7, thumb_object_key = $8,
				    source_device_id = $9, metadata_json = $10,
				    created_by_user_id = CASE WHEN deleted = TRUE THEN $12 ELSE created_by_user_id END,
				    deleted = FALSE, revision = $11, updated_at = NOW()
				WHERE id = $1 AND library_id = $2
				RETURNING id, library_id, rel_path, filename, mime_type, size_bytes,
				          sha256, head_tail_hash, thumb_object_key, source_device_id,
				          deleted, revision, created_by_user_id, created_at, updated_at
			`, existingID, libraryID, req.Filename, mimeType, req.SizeBytes,
				req.SHA256, req.HeadTailHash, req.ThumbObjectKey, req.SourceDeviceID, metaBytes, nextRev, actorUserID,
			).Scan(
				&item.ID, &item.LibraryID, &item.RelPath, &item.Filename, &item.MimeType, &item.SizeBytes,
				&item.SHA256, &item.HeadTailHash, &item.ThumbObjectKey, &item.SourceDeviceID,
				&item.Deleted, &item.Revision, &item.CreatedByUserID, &item.CreatedAt, &item.UpdatedAt,
			)
		} else {
			err = tx.QueryRowContext(ctx, `
				INSERT INTO shared_asset_items (
					library_id, rel_path, filename, mime_type, size_bytes,
					sha256, head_tail_hash, thumb_object_key, source_device_id,
					metadata_json, deleted, revision, created_by_user_id, created_at, updated_at
				) VALUES (
					$1, $2, $3, $4, $5,
					$6, $7, $8, $9,
					$10, FALSE, $11, $12, NOW(), NOW()
				)
				RETURNING id, library_id, rel_path, filename, mime_type, size_bytes,
				          sha256, head_tail_hash, thumb_object_key, source_device_id,
				          deleted, revision, created_by_user_id, created_at, updated_at
			`, libraryID, req.RelPath, req.Filename, mimeType, req.SizeBytes,
				req.SHA256, req.HeadTailHash, req.ThumbObjectKey, req.SourceDeviceID,
				metaBytes, nextRev, actorUserID,
			).Scan(
				&item.ID, &item.LibraryID, &item.RelPath, &item.Filename, &item.MimeType, &item.SizeBytes,
				&item.SHA256, &item.HeadTailHash, &item.ThumbObjectKey, &item.SourceDeviceID,
				&item.Deleted, &item.Revision, &item.CreatedByUserID, &item.CreatedAt, &item.UpdatedAt,
			)
		}
	}
	if err != nil {
		return nil, err
	}
	item.ItemID = item.ID
	item.Metadata = req.Metadata

	snapBytes, _ := json.Marshal(item)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO shared_asset_library_changes (library_id, revision, item_id, action, snapshot_json, created_at)
		VALUES ($1, $2, $3, 'upsert', $4, NOW())
	`, libraryID, nextRev, item.ID, snapBytes); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *collabRepository) UpdateSharedItemMetadata(ctx context.Context, libraryID, itemID int64, relPath, filename string, metadata map[string]any) (*service.SharedAssetItemRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var nextRev int64
	if err := tx.QueryRowContext(ctx, `
		UPDATE shared_asset_libraries
		SET latest_revision = latest_revision + 1, updated_at = NOW()
		WHERE id = $1
		RETURNING latest_revision
	`, libraryID).Scan(&nextRev); err != nil {
		return nil, err
	}

	metaBytes, _ := json.Marshal(nonNilMap(metadata))
	var item service.SharedAssetItemRecord
	var returnedMeta []byte
	err = tx.QueryRowContext(ctx, `
		UPDATE shared_asset_items
		SET rel_path = $3, filename = $4, metadata_json = $5,
		    revision = $6, updated_at = NOW()
		WHERE id = $1 AND library_id = $2 AND deleted = FALSE
		RETURNING id, library_id, rel_path, filename, mime_type, size_bytes,
		          sha256, head_tail_hash, thumb_object_key, source_device_id,
		          metadata_json, deleted, revision, created_by_user_id, created_at, updated_at
	`, itemID, libraryID, relPath, filename, metaBytes, nextRev).Scan(
		&item.ID, &item.LibraryID, &item.RelPath, &item.Filename, &item.MimeType, &item.SizeBytes,
		&item.SHA256, &item.HeadTailHash, &item.ThumbObjectKey, &item.SourceDeviceID,
		&returnedMeta, &item.Deleted, &item.Revision, &item.CreatedByUserID, &item.CreatedAt, &item.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	item.ItemID = item.ID
	if len(returnedMeta) > 0 {
		_ = json.Unmarshal(returnedMeta, &item.Metadata)
	}

	snapBytes, _ := json.Marshal(item)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO shared_asset_library_changes (library_id, revision, item_id, action, snapshot_json, created_at)
		VALUES ($1, $2, $3, 'upsert', $4, NOW())
	`, libraryID, nextRev, item.ID, snapBytes); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *collabRepository) GetSharedItemByRelPath(ctx context.Context, libraryID int64, relPath string) (*service.SharedAssetItemRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	return scanSharedItem(r.db.QueryRowContext(ctx, `
		SELECT id, library_id, rel_path, filename, mime_type, size_bytes,
		       sha256, head_tail_hash, thumb_object_key, relay_object_key, relay_expires_at,
		       source_device_id, metadata_json, deleted, revision, created_by_user_id, created_at, updated_at
		FROM shared_asset_items
		WHERE library_id = $1 AND rel_path = $2
		ORDER BY revision DESC
		LIMIT 1
	`, libraryID, relPath))
}

func (r *collabRepository) DeleteSharedItem(ctx context.Context, libraryID, itemID int64) (*service.SharedAssetItemRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var nextRev int64
	if err := tx.QueryRowContext(ctx, `
		UPDATE shared_asset_libraries
		SET latest_revision = latest_revision + 1, updated_at = NOW()
		WHERE id = $1
		RETURNING latest_revision
	`, libraryID).Scan(&nextRev); err != nil {
		return nil, err
	}

	var item service.SharedAssetItemRecord
	err = tx.QueryRowContext(ctx, `
		UPDATE shared_asset_items
		SET deleted = TRUE, revision = $3, updated_at = NOW()
		WHERE id = $1 AND library_id = $2
		RETURNING id, library_id, rel_path, filename, mime_type, size_bytes,
		          sha256, head_tail_hash, thumb_object_key, source_device_id,
		          deleted, revision, created_by_user_id, created_at, updated_at
	`, itemID, libraryID, nextRev).Scan(
		&item.ID, &item.LibraryID, &item.RelPath, &item.Filename, &item.MimeType, &item.SizeBytes,
		&item.SHA256, &item.HeadTailHash, &item.ThumbObjectKey, &item.SourceDeviceID,
		&item.Deleted, &item.Revision, &item.CreatedByUserID, &item.CreatedAt, &item.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	item.ItemID = item.ID

	snapBytes, _ := json.Marshal(item)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO shared_asset_library_changes (library_id, revision, item_id, action, snapshot_json, created_at)
		VALUES ($1, $2, $3, 'delete', $4, NOW())
	`, libraryID, nextRev, item.ID, snapBytes); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *collabRepository) GetSharedItem(ctx context.Context, libraryID, itemID int64, sha256 string) (*service.SharedAssetItemRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var row *sql.Row
	if itemID > 0 {
		row = r.db.QueryRowContext(ctx, `
			SELECT id, library_id, rel_path, filename, mime_type, size_bytes,
			       sha256, head_tail_hash, thumb_object_key, relay_object_key, relay_expires_at,
			       source_device_id, metadata_json, deleted, revision, created_by_user_id, created_at, updated_at
			FROM shared_asset_items
			WHERE library_id = $1 AND id = $2
		`, libraryID, itemID)
	} else {
		row = r.db.QueryRowContext(ctx, `
			SELECT id, library_id, rel_path, filename, mime_type, size_bytes,
			       sha256, head_tail_hash, thumb_object_key, relay_object_key, relay_expires_at,
			       source_device_id, metadata_json, deleted, revision, created_by_user_id, created_at, updated_at
			FROM shared_asset_items
			WHERE library_id = $1 AND sha256 = $2 AND deleted = FALSE
			ORDER BY revision DESC
			LIMIT 1
		`, libraryID, sha256)
	}
	return scanSharedItem(row)
}

func (r *collabRepository) ListLibraryChanges(ctx context.Context, libraryID, sinceRevision int64, limit int) ([]service.SharedAssetItemRecord, int64, bool, error) {
	if r == nil || r.db == nil {
		return []service.SharedAssetItemRecord{}, sinceRevision, false, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, library_id, rel_path, filename, mime_type, size_bytes,
		       sha256, head_tail_hash, thumb_object_key, relay_object_key, relay_expires_at,
		       source_device_id, metadata_json, deleted, revision, created_by_user_id, created_at, updated_at
		FROM shared_asset_items
		WHERE library_id = $1 AND revision > $2
		ORDER BY revision ASC
		LIMIT $3
	`, libraryID, sinceRevision, limit+1)
	if err != nil {
		return nil, sinceRevision, false, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.SharedAssetItemRecord, 0)
	for rows.Next() {
		item, scanErr := scanSharedItem(rows)
		if scanErr != nil {
			return nil, sinceRevision, false, scanErr
		}
		if item != nil {
			items = append(items, *item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, sinceRevision, false, err
	}

	hasMore := false
	if len(items) > limit {
		hasMore = true
		items = items[:limit]
	}
	lastRev := sinceRevision
	for _, it := range items {
		if it.Revision > lastRev {
			lastRev = it.Revision
		}
	}
	return items, lastRev, hasMore, nil
}

func (r *collabRepository) UpdateItemRelayObject(ctx context.Context, libraryID, itemID int64, sha256, objectKey string, expiresAt time.Time) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	if itemID > 0 {
		_, err := r.db.ExecContext(ctx, `
			UPDATE shared_asset_items
			SET relay_object_key = $3, relay_expires_at = $4, updated_at = NOW()
			WHERE library_id = $1 AND id = $2
		`, libraryID, itemID, objectKey, expiresAt)
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE shared_asset_items
		SET relay_object_key = $3, relay_expires_at = $4, updated_at = NOW()
		WHERE library_id = $1 AND sha256 = $2
	`, libraryID, sha256, objectKey, expiresAt)
	return err
}

func scanSharedItem(scanner holdRowScanner) (*service.SharedAssetItemRecord, error) {
	var item service.SharedAssetItemRecord
	var relayExp sql.NullTime
	var metaRaw []byte
	err := scanner.Scan(
		&item.ID, &item.LibraryID, &item.RelPath, &item.Filename, &item.MimeType, &item.SizeBytes,
		&item.SHA256, &item.HeadTailHash, &item.ThumbObjectKey, &item.RelayObjectKey, &relayExp,
		&item.SourceDeviceID, &metaRaw, &item.Deleted, &item.Revision, &item.CreatedByUserID, &item.CreatedAt, &item.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	item.ItemID = item.ID
	if relayExp.Valid {
		t := relayExp.Time
		item.RelayExpiresAt = &t
	}
	if len(metaRaw) > 0 {
		_ = json.Unmarshal(metaRaw, &item.Metadata)
	}
	return &item, nil
}

// ==================== Redis Signal Broker & Single-Flight ====================

type collabSignalBroker struct {
	rdb *redis.Client
}

func NewCollabSignalBroker(rdb *redis.Client) service.CollabSignalBroker {
	return &collabSignalBroker{rdb: rdb}
}

func (b *collabSignalBroker) PublishSignal(ctx context.Context, env service.CollabSignalEnvelope) error {
	if b == nil || b.rdb == nil {
		return errors.New("redis unavailable")
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	return b.rdb.Publish(ctx, collabSignalPubSubChannel, raw).Err()
}

func (b *collabSignalBroker) SubscribeSignals(ctx context.Context, handler func(service.CollabSignalEnvelope)) func() {
	if b == nil || b.rdb == nil || handler == nil {
		return func() {}
	}
	subCtx, cancel := context.WithCancel(ctx)
	pubsub := b.rdb.Subscribe(subCtx, collabSignalPubSubChannel)
	ch := pubsub.Channel()
	go func() {
		defer func() { _ = pubsub.Close() }()
		for {
			select {
			case <-subCtx.Done():
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				var env service.CollabSignalEnvelope
				if json.Unmarshal([]byte(msg.Payload), &env) == nil && env.Type != "" {
					handler(env)
				}
			}
		}
	}()
	return func() {
		cancel()
		_ = pubsub.Close()
	}
}

func (b *collabSignalBroker) AcquireRelaySingleFlight(ctx context.Context, libraryID int64, sha256, requestID string, ttl time.Duration) (bool, string, error) {
	if b == nil || b.rdb == nil {
		return true, requestID, nil
	}
	key := fmt.Sprintf("%s%d:%s", collabRelayLockPrefix, libraryID, strings.ToLower(sha256))
	ok, err := b.rdb.SetNX(ctx, key, requestID, ttl).Result()
	if err != nil {
		return true, requestID, err
	}
	if ok {
		return true, requestID, nil
	}
	existing, getErr := b.rdb.Get(ctx, key).Result()
	if getErr != nil || existing == "" {
		return false, requestID, getErr
	}
	return false, existing, nil
}

func (b *collabSignalBroker) ReleaseRelaySingleFlight(ctx context.Context, libraryID int64, sha256 string) error {
	if b == nil || b.rdb == nil {
		return nil
	}
	key := fmt.Sprintf("%s%d:%s", collabRelayLockPrefix, libraryID, strings.ToLower(sha256))
	return b.rdb.Del(ctx, key).Err()
}

func (b *collabSignalBroker) AddPendingRelay(ctx context.Context, ownerUserID int64, req service.PendingRelayRequest) error {
	if b == nil || b.rdb == nil {
		return nil
	}
	key := fmt.Sprintf("%s%d", collabPendingRelayPrefix, ownerUserID)
	field := fmt.Sprintf("%d:%s", req.LibraryID, strings.ToLower(req.SHA256))
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	pipe := b.rdb.Pipeline()
	pipe.HSet(ctx, key, field, raw)
	pipe.Expire(ctx, key, 24*time.Hour)
	_, err = pipe.Exec(ctx)
	return err
}

func (b *collabSignalBroker) PopPendingRelays(ctx context.Context, ownerUserID int64) ([]service.PendingRelayRequest, error) {
	if b == nil || b.rdb == nil {
		return nil, nil
	}
	key := fmt.Sprintf("%s%d", collabPendingRelayPrefix, ownerUserID)
	all, err := b.rdb.HGetAll(ctx, key).Result()
	if err != nil || len(all) == 0 {
		return nil, err
	}
	_ = b.rdb.Del(ctx, key).Err()
	out := make([]service.PendingRelayRequest, 0, len(all))
	for _, raw := range all {
		var req service.PendingRelayRequest
		if json.Unmarshal([]byte(raw), &req) == nil {
			out = append(out, req)
		}
	}
	return out, nil
}
