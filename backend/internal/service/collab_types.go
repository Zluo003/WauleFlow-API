package service

import (
	"context"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingKeyCollabEd25519Key = "collab_ed25519_signing_key"

	CollabInboxStatusPending = "pending"
	CollabInboxStatusAcked   = "acked"
	CollabInboxStatusExpired = "expired"

	SharedGrantTypeUser = "user"
	SharedGrantTypeTeam = "team"

	SharedGrantRoleViewer = "viewer"
	SharedGrantRoleEditor = "editor"

	SharedGrantStatusPending  = "pending"
	SharedGrantStatusAccepted = "accepted"
	SharedGrantStatusRejected = "rejected"
	SharedGrantStatusRevoked  = "revoked"
)

var (
	ErrCollabForbidden       = infraerrors.Forbidden("COLLAB_FORBIDDEN", "access to collaboration resource is forbidden")
	ErrCollabNotFound        = infraerrors.NotFound("COLLAB_NOT_FOUND", "collaboration resource not found")
	ErrCollabInvalidRequest  = infraerrors.BadRequest("COLLAB_INVALID_REQUEST", "invalid collaboration request")
	ErrSharedLibraryNotFound = infraerrors.NotFound("SHARED_LIBRARY_NOT_FOUND", "shared asset library not found")
	ErrSharedGrantNotFound   = infraerrors.NotFound("SHARED_GRANT_NOT_FOUND", "shared library grant not found")
	ErrSharedItemNotFound    = infraerrors.NotFound("SHARED_ITEM_NOT_FOUND", "shared asset item not found")
)

// CollabJWK 描述 /api/v1/collab/jwks 中的单个 Ed25519 公钥。
type CollabJWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	X   string `json:"x"`
}

type CollabJWKSResponse struct {
	Keys []CollabJWK `json:"keys"`
}

// UserDeviceRecord 对应 user_devices 表。
type UserDeviceRecord struct {
	ID         int64     `json:"id,omitempty"`
	DeviceID   string    `json:"device_id"`
	UserID     int64     `json:"user_id"`
	Email      string    `json:"email,omitempty"`
	Username   string    `json:"username,omitempty"`
	AvatarURL  string    `json:"avatar_url,omitempty"`
	DeviceName string    `json:"device_name"`
	Platform   string    `json:"platform,omitempty"`
	PublicKey  string    `json:"public_key,omitempty"`
	LanAddrs   []string  `json:"lan_addrs"`
	PeerPort   int       `json:"peer_port"`
	Online     bool      `json:"online"`
	SameTeam   bool      `json:"same_team,omitempty"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

// CollabContactRecord 表示一名处于当前共享边界内的可协作用户（包含在线与离线状态）。
type CollabContactRecord struct {
	UserID     int64              `json:"user_id"`
	Email      string             `json:"email"`
	Username   string             `json:"username,omitempty"`
	AvatarURL  string             `json:"avatar_url,omitempty"`
	Online     bool               `json:"online"`
	SameTeam   bool               `json:"same_team,omitempty"`
	Devices    []UserDeviceRecord `json:"devices"`
	LastSeenAt *time.Time         `json:"last_seen_at,omitempty"`
}

// LanTicketRequest 是 POST /api/v1/collab/lan-ticket 请求。
type LanTicketRequest struct {
	Scope          string `json:"scope"` // "blob" | "inbox" | "team_project"
	SenderDeviceID string `json:"sender_device_id"`
	TargetUserID   int64  `json:"target_user_id"`
	TargetDeviceID string `json:"target_device_id"`
	LibraryID      int64  `json:"library_id"`
	SHA256         string `json:"sha256"`
}

// LanTicketResponse 是签发后的 5min TTL Ed25519 票据。
type LanTicketResponse struct {
	Ticket       string    `json:"ticket"`
	ExpiresAt    time.Time `json:"expires_at"`
	GrantVersion int64     `json:"grant_version,omitempty"`
	Kid          string    `json:"kid"`
}

// CollabSignalEnvelope 是 WS 下行与 Redis PubSub 广播的标准信令帧。
type CollabSignalEnvelope struct {
	TargetUserID   int64          `json:"target_user_id,omitempty"`
	TargetDeviceID string         `json:"target_device_id,omitempty"`
	Type           string         `json:"type"`
	Payload        map[string]any `json:"payload"`
}

// CollabInboxItemRecord 对应 collab_inbox_items 表。
type CollabInboxItemRecord struct {
	ID             int64          `json:"id,omitempty"`
	ItemID         string         `json:"item_id"`
	SenderUserID   int64          `json:"sender_user_id"`
	SenderEmail    string         `json:"sender_email,omitempty"`
	SenderDeviceID string         `json:"sender_device_id,omitempty"`
	TargetUserID   int64          `json:"target_user_id"`
	TargetDeviceID string         `json:"target_device_id,omitempty"`
	Filename       string         `json:"filename"`
	MimeType       string         `json:"mime_type"`
	SizeBytes      int64          `json:"size_bytes"`
	SHA256         string         `json:"sha256,omitempty"`
	ObjectKey      string         `json:"object_key"`
	ThumbObjectKey string         `json:"thumb_object_key,omitempty"`
	Note           string         `json:"note,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
	Status         string         `json:"status"`
	AckedAt        *time.Time     `json:"acked_at,omitempty"`
	ExpiresAt      time.Time      `json:"expires_at"`
	CreatedAt      time.Time      `json:"created_at"`
}

// CollabPushRequest 是 POST /api/v1/collab/push 请求（仅传 object_key 与元数据）。
type CollabPushRequest struct {
	SenderDeviceID string         `json:"sender_device_id"`
	TargetUserID   int64          `json:"target_user_id"`
	TargetEmail    string         `json:"target_email"`
	TargetDeviceID string         `json:"target_device_id"`
	Filename       string         `json:"filename"`
	MimeType       string         `json:"mime_type"`
	SizeBytes      int64          `json:"size_bytes"`
	SHA256         string         `json:"sha256"`
	ObjectKey      string         `json:"object_key"`
	ThumbObjectKey string         `json:"thumb_object_key"`
	Note           string         `json:"note"`
	Metadata       map[string]any `json:"metadata"`
}

// SharedLibraryRecord 对应 shared_asset_libraries 表。
type SharedLibraryRecord struct {
	ID             int64     `json:"id"`
	LibraryID      int64     `json:"library_id"`
	OwnerUserID    int64     `json:"owner_user_id"`
	OwnerEmail     string    `json:"owner_email,omitempty"`
	Name           string    `json:"name"`
	Description    string    `json:"description,omitempty"`
	Folders        []string  `json:"folders"`
	LatestRevision int64     `json:"latest_revision"`
	Revision       int64     `json:"revision"`
	GrantID        int64     `json:"grant_id,omitempty"`
	GrantVersion   int64     `json:"grant_version"`
	Role           string    `json:"role,omitempty"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// SharedLibraryGrantRecord 对应 shared_asset_library_grants 表。
type SharedLibraryGrantRecord struct {
	ID              int64      `json:"id"`
	GrantID         int64      `json:"grant_id"`
	LibraryID       int64      `json:"library_id"`
	LibraryName     string     `json:"library_name"`
	Direction       string     `json:"direction,omitempty"` // "incoming" | "outgoing"
	GranteeType     string     `json:"grantee_type"`        // "user" | "team"
	GranteeID       int64      `json:"grantee_id"`
	GranteeUserID   *int64     `json:"grantee_user_id,omitempty"`
	GranteeEmail    string     `json:"grantee_email"`
	GranteeTeamID   *int64     `json:"grantee_team_id,omitempty"`
	GranteeTeamName string     `json:"grantee_team_name,omitempty"`
	OwnerUserID     int64      `json:"owner_user_id"`
	OwnerEmail      string     `json:"owner_email"`
	Role            string     `json:"role"`
	Status          string     `json:"status"`
	GrantedByUserID int64      `json:"granted_by_user_id"`
	RespondedAt     *time.Time `json:"responded_at,omitempty"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

// SharedAssetItemRecord 对应 shared_asset_items 表。
type SharedAssetItemRecord struct {
	ID              int64          `json:"id"`
	ItemID          int64          `json:"item_id"`
	LibraryID       int64          `json:"library_id"`
	RelPath         string         `json:"rel_path"`
	Filename        string         `json:"filename"`
	MimeType        string         `json:"mime_type"`
	SizeBytes       int64          `json:"size_bytes"`
	SHA256          string         `json:"sha256"`
	HeadTailHash    string         `json:"head_tail_hash,omitempty"`
	ThumbObjectKey  string         `json:"thumb_object_key,omitempty"`
	ThumbURL        string         `json:"thumb_url,omitempty"`
	RelayObjectKey  string         `json:"-"`
	RelayExpiresAt  *time.Time     `json:"-"`
	SourceDeviceID  string         `json:"source_device_id,omitempty"`
	Metadata        map[string]any `json:"metadata,omitempty"`
	Deleted         bool           `json:"deleted"`
	Revision        int64          `json:"revision"`
	CreatedByUserID int64          `json:"created_by_user_id"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

// SharedLibraryChangesResponse 是 GET /api/v1/shared-libraries/:id/changes 增量同步响应。
type SharedLibraryChangesResponse struct {
	Items        []SharedAssetItemRecord `json:"items"`
	Changes      []SharedAssetItemRecord `json:"changes"`
	NextRevision int64                   `json:"next_revision"`
	LastRevision int64                   `json:"last_revision"`
	HasMore      bool                    `json:"has_more"`
}

// CreateSharedLibraryRequest 是 POST /api/v1/shared-libraries 请求。
type CreateSharedLibraryRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// CreateSharedGrantRequest 是 POST /api/v1/shared-libraries/:id/grants 请求。
type CreateSharedGrantRequest struct {
	GranteeType string `json:"grantee_type"` // "user" | "team"
	UserID      int64  `json:"user_id"`
	Email       string `json:"email"`
	TeamID      int64  `json:"team_id"`
	Role        string `json:"role"` // "viewer" | "editor"
}

// UpsertSharedItemRequest 是 POST/PATCH /api/v1/shared-libraries/:id/items 请求。
type UpsertSharedItemRequest struct {
	RelPath        string         `json:"rel_path"`
	Filename       string         `json:"filename"`
	DisplayName    string         `json:"display_name,omitempty"`
	MimeType       string         `json:"mime_type"`
	SizeBytes      int64          `json:"size_bytes"`
	SHA256         string         `json:"sha256"`
	HeadTailHash   string         `json:"head_tail_hash"`
	ThumbObjectKey string         `json:"thumb_object_key"`
	SourceDeviceID string         `json:"source_device_id"`
	Metadata       map[string]any `json:"metadata"`
}

// CreateSharedFolderRequest 是 POST /api/v1/shared-libraries/:id/folders 请求（仅库主可调用）。
type CreateSharedFolderRequest struct {
	Path string `json:"path"`
}

// SyncSharedFoldersRequest 是 PUT /api/v1/shared-libraries/:id/folders 请求（仅库主可调用）。
type SyncSharedFoldersRequest struct {
	Folders []string `json:"folders"`
}

// FetchOriginRequest 是 POST /api/v1/shared-libraries/:id/fetch-origin 请求。
type FetchOriginRequest struct {
	ItemID int64  `json:"item_id"`
	SHA256 string `json:"sha256"`
}

// FetchOriginResponse 是 fetch-origin 的 200 或 202 响应。
type FetchOriginResponse struct {
	State       string     `json:"state"` // "ready" | "relaying" | "waiting_source_online"
	RequestID   string     `json:"request_id,omitempty"`
	DownloadURL string     `json:"download_url,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	HTTPStatus  int        `json:"-"`
}

// RelayCompleteRequest 是 POST /api/v1/shared-libraries/:id/relay-complete 请求。
type RelayCompleteRequest struct {
	RequestID string `json:"request_id"`
	ItemID    int64  `json:"item_id"`
	SHA256    string `json:"sha256"`
	ObjectKey string `json:"object_key"`
	SizeBytes int64  `json:"size_bytes"`
}

// PendingRelayRequest 记录因源设备离线而挂起的按需中转拉取请求。
type PendingRelayRequest struct {
	RequestID       string    `json:"request_id"`
	LibraryID       int64     `json:"library_id"`
	ItemID          int64     `json:"item_id"`
	SHA256          string    `json:"sha256"`
	OwnerUserID     int64     `json:"owner_user_id"`
	RequesterUserID int64     `json:"requester_user_id"`
	CreatedAt       time.Time `json:"created_at"`
}

// CollabRepository 封装协作设备、收件箱与共享素材库的 PostgreSQL 数据访问。
type CollabRepository interface {
	UpsertDevice(ctx context.Context, dev *UserDeviceRecord) error
	SetDeviceOffline(ctx context.Context, userID int64, deviceID string) error
	GetDeviceByID(ctx context.Context, deviceID string) (*UserDeviceRecord, error)
	ListOnlineDevicesByUsers(ctx context.Context, userIDs []int64) ([]UserDeviceRecord, error)
	ListUsersSummaryByIDs(ctx context.Context, userIDs []int64) ([]CollabContactRecord, error)
	ListAuthorizedPeerUserIDs(ctx context.Context, userID int64) (sameTeamUserIDs []int64, sharedContactUserIDs []int64, err error)

	CreateInboxItem(ctx context.Context, item *CollabInboxItemRecord) error
	ListInboxItems(ctx context.Context, targetUserID int64, status string, limit int) ([]CollabInboxItemRecord, error)
	GetInboxItemByID(ctx context.Context, itemID string) (*CollabInboxItemRecord, error)
	AckInboxItem(ctx context.Context, targetUserID int64, itemID string) (*CollabInboxItemRecord, error)

	CreateSharedLibrary(ctx context.Context, ownerUserID int64, name, description string) (*SharedLibraryRecord, error)
	GetSharedLibrary(ctx context.Context, libraryID int64) (*SharedLibraryRecord, error)
	ArchiveSharedLibrary(ctx context.Context, libraryID int64) (newGrantVersion int64, affectedUserIDs []int64, err error)
	UpdateLibraryFolders(ctx context.Context, libraryID int64, folders []string) ([]string, error)
	ListLibraryFolders(ctx context.Context, libraryID int64) ([]string, error)
	ListUserSharedLibraries(ctx context.Context, userID int64) (owned []SharedLibraryRecord, mounted []SharedLibraryRecord, err error)
	CheckLibraryAccess(ctx context.Context, userID, libraryID int64) (role string, grantID int64, grantVersion int64, allowed bool, err error)
	ListLibraryAuthorizedUserIDs(ctx context.Context, libraryID int64) ([]int64, error)

	ListLibraryGrants(ctx context.Context, libraryID int64) ([]SharedLibraryGrantRecord, error)
	ListUserGrants(ctx context.Context, userID int64) ([]SharedLibraryGrantRecord, error)
	CreateLibraryGrant(ctx context.Context, grant *SharedLibraryGrantRecord) (*SharedLibraryGrantRecord, error)
	GetLibraryGrant(ctx context.Context, libraryID, grantID int64) (*SharedLibraryGrantRecord, error)
	UpdateGrantStatus(ctx context.Context, libraryID, grantID int64, status string, incrementGrantVersion bool) (newGrantVersion int64, affectedUserIDs []int64, err error)

	UpsertSharedItem(ctx context.Context, libraryID, actorUserID int64, itemID int64, req UpsertSharedItemRequest) (*SharedAssetItemRecord, error)
	UpdateSharedItemMetadata(ctx context.Context, libraryID, itemID int64, relPath, filename string, metadata map[string]any) (*SharedAssetItemRecord, error)
	DeleteSharedItem(ctx context.Context, libraryID, itemID int64) (*SharedAssetItemRecord, error)
	GetSharedItem(ctx context.Context, libraryID, itemID int64, sha256 string) (*SharedAssetItemRecord, error)
	GetSharedItemByRelPath(ctx context.Context, libraryID int64, relPath string) (*SharedAssetItemRecord, error)
	ListLibraryChanges(ctx context.Context, libraryID, sinceRevision int64, limit int) ([]SharedAssetItemRecord, int64, bool, error)
	UpdateItemRelayObject(ctx context.Context, libraryID, itemID int64, sha256, objectKey string, expiresAt time.Time) error
}

// CollabSignalBroker 定义跨实例 WS 推送与按需中转单飞协调的 Redis 端口。
type CollabSignalBroker interface {
	PublishSignal(ctx context.Context, env CollabSignalEnvelope) error
	SubscribeSignals(ctx context.Context, handler func(CollabSignalEnvelope)) func()
	AcquireRelaySingleFlight(ctx context.Context, libraryID int64, sha256, requestID string, ttl time.Duration) (acquired bool, activeRequestID string, err error)
	ReleaseRelaySingleFlight(ctx context.Context, libraryID int64, sha256 string) error
	AddPendingRelay(ctx context.Context, ownerUserID int64, req PendingRelayRequest) error
	PopPendingRelays(ctx context.Context, ownerUserID int64) ([]PendingRelayRequest, error)
}
