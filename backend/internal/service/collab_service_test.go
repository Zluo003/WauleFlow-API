//go:build unit

package service

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type stubCollabRepo struct {
	mu            sync.Mutex
	ownerUserID   int64
	grantVersion  int64
	roleByUser    map[int64]string
	folders       []string
	onlineDevices map[int64][]UserDeviceRecord
	devicesByID   map[string]*UserDeviceRecord
	userGrants    []SharedLibraryGrantRecord
	item          *SharedAssetItemRecord
	itemsByID     map[int64]*SharedAssetItemRecord
	nextItemID    int64
}

func (r *stubCollabRepo) UpsertDevice(_ context.Context, dev *UserDeviceRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onlineDevices[dev.UserID] = []UserDeviceRecord{*dev}
	return nil
}
func (r *stubCollabRepo) SetDeviceOffline(_ context.Context, userID int64, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.onlineDevices, userID)
	return nil
}
func (r *stubCollabRepo) GetDeviceByID(_ context.Context, deviceID string) (*UserDeviceRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.devicesByID != nil {
		if dev, ok := r.devicesByID[deviceID]; ok && dev != nil {
			cp := *dev
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *stubCollabRepo) ListOnlineDevicesByUsers(_ context.Context, userIDs []int64) ([]UserDeviceRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []UserDeviceRecord
	for _, uid := range userIDs {
		out = append(out, r.onlineDevices[uid]...)
	}
	return out, nil
}
func (r *stubCollabRepo) ListUsersSummaryByIDs(_ context.Context, userIDs []int64) ([]CollabContactRecord, error) {
	out := make([]CollabContactRecord, 0, len(userIDs))
	for _, uid := range userIDs {
		out = append(out, CollabContactRecord{
			UserID:    uid,
			Email:     "user" + strconv.FormatInt(uid, 10) + "@example.com",
			Username:  "用户" + strconv.FormatInt(uid, 10),
			AvatarURL: "https://example.com/avatar/" + strconv.FormatInt(uid, 10) + ".png",
			Devices:   []UserDeviceRecord{},
		})
	}
	return out, nil
}
func (r *stubCollabRepo) ListAuthorizedPeerUserIDs(_ context.Context, _ int64) ([]int64, []int64, error) {
	return []int64{2}, nil, nil
}
func (r *stubCollabRepo) CreateInboxItem(_ context.Context, _ *CollabInboxItemRecord) error {
	return nil
}
func (r *stubCollabRepo) ListInboxItems(_ context.Context, _ int64, _ string, _ int) ([]CollabInboxItemRecord, error) {
	return nil, nil
}
func (r *stubCollabRepo) GetInboxItemByID(_ context.Context, _ string) (*CollabInboxItemRecord, error) {
	return nil, nil
}
func (r *stubCollabRepo) AckInboxItem(_ context.Context, _ int64, _ string) (*CollabInboxItemRecord, error) {
	return nil, nil
}
func (r *stubCollabRepo) CreateSharedLibrary(_ context.Context, ownerUserID int64, name, desc string) (*SharedLibraryRecord, error) {
	return &SharedLibraryRecord{ID: 100, LibraryID: 100, OwnerUserID: ownerUserID, Name: name, Description: desc, GrantVersion: 1}, nil
}
func (r *stubCollabRepo) GetSharedLibrary(_ context.Context, libraryID int64) (*SharedLibraryRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return &SharedLibraryRecord{ID: libraryID, LibraryID: libraryID, OwnerUserID: r.ownerUserID, GrantVersion: r.grantVersion, Status: "active"}, nil
}
func (r *stubCollabRepo) ArchiveSharedLibrary(_ context.Context, _ int64) (int64, []int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.grantVersion++
	return r.grantVersion, []int64{2}, nil
}
func (r *stubCollabRepo) UpdateLibraryFolders(_ context.Context, _ int64, folders []string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.folders = append([]string(nil), folders...)
	return append([]string(nil), r.folders...), nil
}
func (r *stubCollabRepo) ListLibraryFolders(_ context.Context, _ int64) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.folders...), nil
}
func (r *stubCollabRepo) ListUserSharedLibraries(_ context.Context, _ int64) ([]SharedLibraryRecord, []SharedLibraryRecord, error) {
	return nil, nil, nil
}
func (r *stubCollabRepo) CheckLibraryAccess(_ context.Context, userID, _ int64) (string, int64, int64, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if userID == r.ownerUserID {
		return "owner", 0, r.grantVersion, true, nil
	}
	if r.roleByUser != nil {
		if role, ok := r.roleByUser[userID]; ok {
			return role, 7, r.grantVersion, true, nil
		}
	}
	return SharedGrantRoleViewer, 7, r.grantVersion, true, nil
}
func (r *stubCollabRepo) ListLibraryAuthorizedUserIDs(_ context.Context, _ int64) ([]int64, error) {
	return []int64{r.ownerUserID, 2}, nil
}
func (r *stubCollabRepo) ListLibraryGrants(_ context.Context, _ int64) ([]SharedLibraryGrantRecord, error) {
	return nil, nil
}
func (r *stubCollabRepo) ListUserGrants(_ context.Context, _ int64) ([]SharedLibraryGrantRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]SharedLibraryGrantRecord, len(r.userGrants))
	copy(out, r.userGrants)
	return out, nil
}
func (r *stubCollabRepo) CreateLibraryGrant(_ context.Context, g *SharedLibraryGrantRecord) (*SharedLibraryGrantRecord, error) {
	return g, nil
}
func (r *stubCollabRepo) GetLibraryGrant(_ context.Context, libID, grantID int64) (*SharedLibraryGrantRecord, error) {
	uid := int64(2)
	return &SharedLibraryGrantRecord{ID: grantID, GrantID: grantID, LibraryID: libID, GranteeType: SharedGrantTypeUser, GranteeUserID: &uid, Status: SharedGrantStatusAccepted}, nil
}
func (r *stubCollabRepo) UpdateGrantStatus(_ context.Context, _, _ int64, _ string, inc bool) (int64, []int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if inc {
		r.grantVersion++
	}
	return r.grantVersion, []int64{2}, nil
}
func (r *stubCollabRepo) UpsertSharedItem(_ context.Context, libraryID, actorUserID, itemID int64, req UpsertSharedItemRequest) (*SharedAssetItemRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.itemsByID == nil {
		if r.item != nil {
			return r.item, nil
		}
		r.itemsByID = map[int64]*SharedAssetItemRecord{}
	}
	id := itemID
	if id <= 0 {
		r.nextItemID++
		id = r.nextItemID
	}
	rec := &SharedAssetItemRecord{
		ID:              id,
		ItemID:          id,
		LibraryID:       libraryID,
		RelPath:         req.RelPath,
		Filename:        req.Filename,
		MimeType:        req.MimeType,
		SizeBytes:       req.SizeBytes,
		SHA256:          req.SHA256,
		SourceDeviceID:  req.SourceDeviceID,
		Metadata:        req.Metadata,
		CreatedByUserID: actorUserID,
		Revision:        id,
	}
	r.itemsByID[id] = rec
	cp := *rec
	return &cp, nil
}
func (r *stubCollabRepo) UpdateSharedItemMetadata(_ context.Context, _, itemID int64, relPath, filename string, metadata map[string]any) (*SharedAssetItemRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.itemsByID != nil {
		if rec, ok := r.itemsByID[itemID]; ok && rec != nil && !rec.Deleted {
			rec.RelPath = relPath
			rec.Filename = filename
			rec.Metadata = metadata
			rec.Revision++
			cp := *rec
			return &cp, nil
		}
		return nil, nil
	}
	return r.item, nil
}
func (r *stubCollabRepo) DeleteSharedItem(_ context.Context, _, itemID int64) (*SharedAssetItemRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.itemsByID != nil {
		if rec, ok := r.itemsByID[itemID]; ok && rec != nil {
			rec.Deleted = true
			rec.Revision++
			cp := *rec
			return &cp, nil
		}
		return nil, nil
	}
	return r.item, nil
}
func (r *stubCollabRepo) GetSharedItem(_ context.Context, _, itemID int64, _ string) (*SharedAssetItemRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.itemsByID != nil {
		if rec, ok := r.itemsByID[itemID]; ok && rec != nil {
			cp := *rec
			return &cp, nil
		}
		return nil, nil
	}
	if r.item == nil {
		return nil, nil
	}
	cp := *r.item
	return &cp, nil
}
func (r *stubCollabRepo) GetSharedItemByRelPath(_ context.Context, _ int64, relPath string) (*SharedAssetItemRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.itemsByID {
		if rec != nil && rec.RelPath == relPath {
			cp := *rec
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *stubCollabRepo) ListLibraryChanges(_ context.Context, _, _ int64, _ int) ([]SharedAssetItemRecord, int64, bool, error) {
	return nil, 0, false, nil
}
func (r *stubCollabRepo) UpdateItemRelayObject(_ context.Context, _, _ int64, _, objectKey string, exp time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.item.RelayObjectKey = objectKey
	r.item.RelayExpiresAt = &exp
	return nil
}

type stubCollabBroker struct {
	mu      sync.Mutex
	signals []CollabSignalEnvelope
	locks   map[string]string
	pending map[int64][]PendingRelayRequest
}

func newStubCollabBroker() *stubCollabBroker {
	return &stubCollabBroker{
		locks:   map[string]string{},
		pending: map[int64][]PendingRelayRequest{},
	}
}

func (b *stubCollabBroker) PublishSignal(_ context.Context, env CollabSignalEnvelope) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.signals = append(b.signals, env)
	return nil
}
func (b *stubCollabBroker) SubscribeSignals(_ context.Context, _ func(CollabSignalEnvelope)) func() {
	return func() {}
}
func (b *stubCollabBroker) AcquireRelaySingleFlight(_ context.Context, libID int64, sha256, requestID string, _ time.Duration) (bool, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := strconv.FormatInt(libID, 10) + ":" + sha256
	if cur, ok := b.locks[k]; ok {
		return false, cur, nil
	}
	b.locks[k] = requestID
	return true, requestID, nil
}
func (b *stubCollabBroker) ReleaseRelaySingleFlight(_ context.Context, libID int64, sha256 string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.locks, strconv.FormatInt(libID, 10)+":"+sha256)
	return nil
}
func (b *stubCollabBroker) AddPendingRelay(_ context.Context, ownerUserID int64, req PendingRelayRequest) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pending[ownerUserID] = append(b.pending[ownerUserID], req)
	return nil
}
func (b *stubCollabBroker) PopPendingRelays(_ context.Context, ownerUserID int64) ([]PendingRelayRequest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	list := b.pending[ownerUserID]
	delete(b.pending, ownerUserID)
	return list, nil
}

func TestCollabEd25519TicketRevokeAndRelayLifecycle(t *testing.T) {
	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "1024")
			w.Header().Set("ETag", `"etag-rly"`)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ossSrv.Close()

	settings := newTestOSSSettingRepo()
	ossSvc := NewOSSStorageService(settings, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
	ossSvc.SetHTTPClient(ossSrv.Client())
	_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:                   true,
		Region:                    "oss-cn-hangzhou",
		Bucket:                    "relay-bucket",
		AccessKeyID:               "ak",
		AccessKeySecret:           "sk",
		Endpoint:                  ossSrv.URL,
		InternalEndpoint:          ossSrv.URL,
		AccelerateEndpoint:        ossSrv.URL,
		UplinkAccelerateEnabled:   true,
		DownlinkAccelerateEnabled: true,
	})
	require.NoError(t, err)

	sha := strings.Repeat("c", 64)
	repo := &stubCollabRepo{
		ownerUserID:   1,
		grantVersion:  2,
		onlineDevices: map[int64][]UserDeviceRecord{},
		item: &SharedAssetItemRecord{
			ID:        55,
			ItemID:    55,
			LibraryID: 100,
			Filename:  "clip.mp4",
			MimeType:  "video/mp4",
			SizeBytes: 1024,
			SHA256:    sha,
		},
	}
	broker := newStubCollabBroker()
	svc := NewCollabService(repo, broker, settings, stubEncryptor{}, nil, nil, ossSvc)

	// 1. Ed25519 JWKS + LAN Ticket 离线验签
	jwks, err := svc.GetJWKS(context.Background())
	require.NoError(t, err)
	require.Len(t, jwks.Keys, 1)
	require.Equal(t, "OKP", jwks.Keys[0].Kty)
	require.Equal(t, "Ed25519", jwks.Keys[0].Crv)

	ticketRes, err := svc.IssueLanTicket(context.Background(), 2, LanTicketRequest{
		Scope:     "blob",
		LibraryID: 100,
		SHA256:    sha,
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), ticketRes.GrantVersion)

	parts := strings.Split(ticketRes.Ticket, ".")
	require.Len(t, parts, 3)
	pubRaw, err := base64.RawURLEncoding.DecodeString(jwks.Keys[0].X)
	require.NoError(t, err)
	sigRaw, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	require.True(t, ed25519.Verify(ed25519.PublicKey(pubRaw), []byte(parts[0]+"."+parts[1]), sigRaw))

	var claims map[string]any
	payloadRaw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, json.Unmarshal(payloadRaw, &claims))
	require.Equal(t, float64(2), claims["grant_version"])

	// 2. 撤权递增 grant_version 并广播 library.access_revoked
	newVer, err := svc.RevokeLibraryGrant(context.Background(), 1, 100, 7)
	require.NoError(t, err)
	require.Equal(t, int64(3), newVer)
	require.True(t, len(broker.signals) >= 2)
	require.Equal(t, "library.access_revoked", broker.signals[0].Type)

	// 3. FetchOrigin 源设备离线 -> 202 waiting_source_online；源设备上线后自动唤醒推送 relay.upload_request
	resOffline, err := svc.FetchOrigin(context.Background(), 2, 100, FetchOriginRequest{ItemID: 55, SHA256: sha})
	require.NoError(t, err)
	require.Equal(t, http.StatusAccepted, resOffline.HTTPStatus)
	require.Equal(t, "waiting_source_online", resOffline.State)

	conn := svc.RegisterWSConn(1)
	svc.HandleWSDeviceRegister(context.Background(), conn, map[string]any{
		"device_id":   "dev-owner-1",
		"device_name": "Mac Studio",
		"lan_addrs":   []any{"192.168.1.20"},
		"peer_port":   43125,
	})
	hasWakeupUploadReq := false
	for _, sig := range broker.signals {
		if sig.Type == "relay.upload_request" && sig.TargetUserID == 1 && sig.TargetDeviceID == "dev-owner-1" {
			hasWakeupUploadReq = true
		}
	}
	require.True(t, hasWakeupUploadReq, "owner reconnect must flush pending relay.upload_request")

	// 4. 源设备在线时单飞锁防惊群
	r1, err := svc.FetchOrigin(context.Background(), 2, 100, FetchOriginRequest{ItemID: 55, SHA256: sha})
	require.NoError(t, err)
	require.Equal(t, "relaying", r1.State)
	r2, err := svc.FetchOrigin(context.Background(), 2, 100, FetchOriginRequest{ItemID: 55, SHA256: sha})
	require.NoError(t, err)
	require.Equal(t, r1.RequestID, r2.RequestID)

	// 5. CompleteRelay HeadObject 核验 -> 广播 relay.ready -> 再次 FetchOrigin 200 ready 命中临时池
	dlURL, _, err := svc.CompleteRelay(context.Background(), 1, 100, RelayCompleteRequest{
		RequestID: r1.RequestID,
		ItemID:    55,
		SHA256:    sha,
		ObjectKey: "transit/relay/2026/01/01/1/clip.mp4",
		SizeBytes: 1024,
	})
	require.NoError(t, err)
	require.NotEmpty(t, dlURL)

	hasRelayReady := false
	for _, sig := range broker.signals {
		if sig.Type == "relay.ready" && sig.TargetUserID == 2 {
			hasRelayReady = true
		}
	}
	require.True(t, hasRelayReady)

	hit, err := svc.FetchOrigin(context.Background(), 2, 100, FetchOriginRequest{ItemID: 55, SHA256: sha})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, hit.HTTPStatus)
	require.Equal(t, "ready", hit.State)
	require.NotEmpty(t, hit.DownloadURL)
}

func TestCollabInboxLanTicketAuthHardening(t *testing.T) {
	settings := newTestOSSSettingRepo()
	repo := &stubCollabRepo{
		ownerUserID:   1,
		grantVersion:  1,
		onlineDevices: map[int64][]UserDeviceRecord{},
		devicesByID: map[string]*UserDeviceRecord{
			"dev-peer-2":     {DeviceID: "dev-peer-2", UserID: 2, DeviceName: "Peer Mac"},
			"dev-stranger-9": {DeviceID: "dev-stranger-9", UserID: 99, DeviceName: "Stranger PC"},
		},
	}
	svc := NewCollabService(repo, newStubCollabBroker(), settings, stubEncryptor{}, nil, nil, nil)

	// 1. 省略 target_user_id 且无 target_device_id：必须拒绝（400）
	_, err := svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope: "inbox",
	})
	require.Error(t, err)

	// 2. 省略 target_user_id 但指向陌生人设备：反查 userID=99 后被 canContactUser 拦截（403）
	_, err = svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:          "inbox",
		TargetDeviceID: "dev-stranger-9",
	})
	require.ErrorIs(t, err, ErrCollabForbidden)

	// 3. 明确传陌生人 target_user_id：拒绝（403）
	_, err = svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:        "inbox",
		TargetUserID: 99,
	})
	require.ErrorIs(t, err, ErrCollabForbidden)

	// 4. 传合法联系人 target_user_id=2 但伪造陌生人 target_device_id：拒绝（403）
	_, err = svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:          "inbox",
		TargetUserID:   2,
		TargetDeviceID: "dev-stranger-9",
	})
	require.ErrorIs(t, err, ErrCollabForbidden)

	// 5. 仅传合法联系人设备 target_device_id="dev-peer-2"：反查 target_user_id=2 且校验通过，claims 写入 target_user_id=2
	res, err := svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:          "inbox",
		TargetDeviceID: "dev-peer-2",
	})
	require.NoError(t, err)
	parts := strings.Split(res.Ticket, ".")
	require.Len(t, parts, 3)
	var claims map[string]any
	payloadRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(payloadRaw, &claims))
	require.Equal(t, float64(2), claims["target_user_id"])
	require.Equal(t, "dev-peer-2", claims["target_device_id"])

	// 6. 传合法联系人 target_user_id=2 或本人 target_user_id=1：签发成功
	_, err = svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:        "inbox",
		TargetUserID: 2,
	})
	require.NoError(t, err)

	_, err = svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:        "inbox",
		TargetUserID: 1,
	})
	require.NoError(t, err)
}

func TestCollabListUserGrantsFlatPayload(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	u2 := int64(2)
	u1 := int64(1)
	team10 := int64(10)
	repo := &stubCollabRepo{
		ownerUserID: 1,
		userGrants: []SharedLibraryGrantRecord{
			{
				ID:            11,
				LibraryID:     101,
				LibraryName:   "我的素材库",
				Direction:     "outgoing",
				GranteeType:   SharedGrantTypeUser,
				GranteeUserID: &u2,
				GranteeEmail:  "peer@example.com",
				OwnerUserID:   1,
				OwnerEmail:    "owner@example.com",
				Role:          SharedGrantRoleViewer,
				Status:        SharedGrantStatusPending,
				CreatedAt:     now,
			},
			{
				ID:            12,
				LibraryID:     202,
				LibraryName:   "对方共享库",
				GranteeType:   SharedGrantTypeUser,
				GranteeUserID: &u1,
				GranteeEmail:  "owner@example.com",
				OwnerUserID:   2,
				OwnerEmail:    "peer@example.com",
				Role:          SharedGrantRoleEditor,
				Status:        SharedGrantStatusPending,
				CreatedAt:     now,
			},
			{
				ID:              13,
				LibraryID:       303,
				LibraryName:     "团队资产库",
				GranteeType:     SharedGrantTypeTeam,
				GranteeTeamID:   &team10,
				GranteeTeamName: "核心创作团队",
				OwnerUserID:     3,
				OwnerEmail:      "lead@example.com",
				Role:            SharedGrantRoleViewer,
				Status:          SharedGrantStatusAccepted,
				CreatedAt:       now,
			},
		},
	}
	svc := NewCollabService(repo, newStubCollabBroker(), newTestOSSSettingRepo(), stubEncryptor{}, nil, nil, nil)

	grants, err := svc.ListUserGrants(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, grants, 3)

	require.Equal(t, "outgoing", grants[0].Direction)
	require.Equal(t, int64(2), grants[0].GranteeID)
	require.Equal(t, "incoming", grants[1].Direction)
	require.Equal(t, int64(1), grants[1].GranteeID)
	require.Equal(t, SharedGrantStatusPending, grants[1].Status)
	require.Equal(t, "incoming", grants[2].Direction)
	require.Equal(t, int64(10), grants[2].GranteeID)
	require.Equal(t, SharedGrantStatusAccepted, grants[2].Status)

	// 核验 JSON 序列化扁平字段齐全
	raw, err := json.Marshal(grants[0])
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(raw, &m))
	for _, key := range []string{
		"id", "library_id", "library_name", "direction",
		"grantee_type", "grantee_id", "grantee_email",
		"owner_user_id", "owner_email", "role", "status", "created_at",
	} {
		_, exists := m[key]
		require.True(t, exists, "missing json field %q in %s", key, string(raw))
	}
}

type stubBoundaryTeamRepo struct {
	TeamRepository
	memberships map[int64]*TeamActiveMembership
	invitations map[int64]*TeamInvitation
}

func (r *stubBoundaryTeamRepo) GetActiveMembershipByUserID(_ context.Context, userID int64) (*TeamActiveMembership, error) {
	if r.memberships == nil {
		return nil, nil
	}
	if m, ok := r.memberships[userID]; ok && m != nil {
		cp := *m
		return &cp, nil
	}
	return nil, nil
}

func (r *stubBoundaryTeamRepo) CreateInvitation(_ context.Context, ownerUserID int64, email string, initialQuota float64, expiresAt time.Time) (*TeamInvitation, error) {
	inv := &TeamInvitation{
		ID:            901,
		TeamID:        10,
		TeamName:      "测试团队",
		InviterUserID: ownerUserID,
		InviterEmail:  "owner@example.com",
		InviteeEmail:  email,
		InviteeUserID: 3,
		InitialQuota:  initialQuota,
		Status:        TeamInvitationStatusPending,
		ExpiresAt:     expiresAt,
		CreatedAt:     time.Now().UTC(),
	}
	if r.invitations == nil {
		r.invitations = map[int64]*TeamInvitation{}
	}
	r.invitations[inv.ID] = inv
	return inv, nil
}

func (r *stubBoundaryTeamRepo) GetInvitationByID(_ context.Context, invitationID int64) (*TeamInvitation, error) {
	if inv, ok := r.invitations[invitationID]; ok && inv != nil {
		cp := *inv
		return &cp, nil
	}
	return nil, ErrTeamInvitationNotFound
}

func (r *stubBoundaryTeamRepo) RevokeInvitation(_ context.Context, invitationID, _ int64) error {
	if _, ok := r.invitations[invitationID]; !ok {
		return ErrTeamInvitationNotPending
	}
	return nil
}

func (r *stubBoundaryTeamRepo) AcceptInvitation(_ context.Context, invitationID, inviteeUserID int64) (*TeamMember, int64, error) {
	inv := r.invitations[invitationID]
	return &TeamMember{ID: 77, TeamID: inv.TeamID, UserID: inviteeUserID, Role: TeamRoleMember, Status: TeamMemberStatusActive}, inv.InviterUserID, nil
}

func (r *stubBoundaryTeamRepo) RejectInvitation(_ context.Context, invitationID, _ int64) error {
	if _, ok := r.invitations[invitationID]; !ok {
		return ErrTeamInvitationNotPending
	}
	return nil
}

func TestCollabSharingBoundaryRules(t *testing.T) {
	teamRepo := &stubBoundaryTeamRepo{
		memberships: map[int64]*TeamActiveMembership{
			1: {TeamID: 10, TeamName: "团队A", TeamStatus: TeamStatusActive, Role: TeamRoleOwner, Status: TeamMemberStatusActive},
			2: {TeamID: 10, TeamName: "团队A", TeamStatus: TeamStatusActive, Role: TeamRoleMember, Status: TeamMemberStatusActive},
			5: {TeamID: 20, TeamName: "团队B", TeamStatus: TeamStatusActive, Role: TeamRoleOwner, Status: TeamMemberStatusActive},
			// 用户 3、4 不在任何团队，均为非团队个人账号
		},
	}

	// 场景 A：库主 1 属于团队 A（team_id=10）
	repoTeamOwner := &stubCollabRepo{ownerUserID: 1, grantVersion: 1}
	broker := newStubCollabBroker()
	svcTeamOwner := NewCollabService(repoTeamOwner, broker, newTestOSSSettingRepo(), stubEncryptor{}, nil, teamRepo, nil)

	// 1. 团队成员共享给同团队成员 2 -> 允许，并触发 library.grant_created 信号
	grant, err := svcTeamOwner.CreateLibraryGrant(context.Background(), 1, 100, CreateSharedGrantRequest{
		GranteeType: SharedGrantTypeUser,
		UserID:      2,
		Role:        SharedGrantRoleViewer,
	})
	require.NoError(t, err)
	require.NotNil(t, grant)
	require.NotEmpty(t, broker.signals)
	require.Equal(t, int64(2), broker.signals[len(broker.signals)-1].TargetUserID)
	require.Equal(t, "library.grant_created", broker.signals[len(broker.signals)-1].Type)

	// 2. 团队成员共享给非团队外部成员 3 -> 拒绝（规则 1 & 3）
	_, err = svcTeamOwner.CreateLibraryGrant(context.Background(), 1, 100, CreateSharedGrantRequest{
		GranteeType: SharedGrantTypeUser,
		UserID:      3,
		Role:        SharedGrantRoleViewer,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "外部非团队成员")

	// 3. 团队成员共享给另一个团队成员 5 -> 拒绝（规则 1）
	_, err = svcTeamOwner.CreateLibraryGrant(context.Background(), 1, 100, CreateSharedGrantRequest{
		GranteeType: SharedGrantTypeUser,
		UserID:      5,
		Role:        SharedGrantRoleViewer,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "跨团队共享")

	// 4. 团队成员共享给其他团队 team_id=20 -> 拒绝
	_, err = svcTeamOwner.CreateLibraryGrant(context.Background(), 1, 100, CreateSharedGrantRequest{
		GranteeType: SharedGrantTypeTeam,
		TeamID:      20,
		Role:        SharedGrantRoleViewer,
	})
	require.Error(t, err)

	// 5. 团队成员向外部非团队成员 3 投送 / 签发 inbox 票据 -> 拒绝
	_, err = svcTeamOwner.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:        "inbox",
		TargetUserID: 3,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "外部非团队成员")

	// 场景 B：库主 3 为非团队个人账号
	repoPersonal := &stubCollabRepo{ownerUserID: 3, grantVersion: 1}
	svcPersonal := NewCollabService(repoPersonal, newStubCollabBroker(), newTestOSSSettingRepo(), stubEncryptor{}, nil, teamRepo, nil)

	// 6. 非团队个人账号 3 共享给非团队个人账号 4 -> 允许（规则 2）
	personalGrant, err := svcPersonal.CreateLibraryGrant(context.Background(), 3, 200, CreateSharedGrantRequest{
		GranteeType: SharedGrantTypeUser,
		UserID:      4,
		Role:        SharedGrantRoleViewer,
	})
	require.NoError(t, err)
	require.NotNil(t, personalGrant)

	// 7. 非团队个人账号 3 共享给团队成员 1 -> 拒绝（规则 3）
	_, err = svcPersonal.CreateLibraryGrant(context.Background(), 3, 200, CreateSharedGrantRequest{
		GranteeType: SharedGrantTypeUser,
		UserID:      1,
		Role:        SharedGrantRoleViewer,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "团队成员")

	// 8. 非团队个人账号 3 接受来自团队成员 2 的历史待审批授权 -> 拒绝（防止入团后穿透）
	_, err = svcPersonal.RespondLibraryGrant(context.Background(), 2, 200, 1, true)
	require.Error(t, err)
}

func TestTeamServicePublishesRealtimeSignals(t *testing.T) {
	teamRepo := &stubBoundaryTeamRepo{}
	broker := newStubCollabBroker()
	collabSvc := NewCollabService(&stubCollabRepo{ownerUserID: 1}, broker, newTestOSSSettingRepo(), stubEncryptor{}, nil, teamRepo, nil)
	teamSvc := ProvideTeamService(teamRepo, nil, nil, nil, collabSvc)

	inv, err := teamSvc.CreateInvitation(context.Background(), 1, "member@example.com", 50)
	require.NoError(t, err)
	require.Equal(t, int64(901), inv.ID)
	require.Len(t, broker.signals, 1)
	require.Equal(t, int64(3), broker.signals[0].TargetUserID)
	require.Equal(t, "team.invitation", broker.signals[0].Type)

	require.NoError(t, teamSvc.RevokeInvitation(context.Background(), inv.ID, 1))
	require.Len(t, broker.signals, 2)
	require.Equal(t, int64(3), broker.signals[1].TargetUserID)
	require.Equal(t, "team.invitation_revoked", broker.signals[1].Type)

	require.NoError(t, teamSvc.RejectInvitation(context.Background(), inv.ID, 3))
	require.Len(t, broker.signals, 3)
	require.Equal(t, int64(1), broker.signals[2].TargetUserID)
	require.Equal(t, "team.invitation_rejected", broker.signals[2].Type)

	_, err = teamSvc.AcceptInvitation(context.Background(), inv.ID, 3)
	require.NoError(t, err)
	require.Len(t, broker.signals, 5)
	require.Equal(t, "team.membership_changed", broker.signals[3].Type)
	require.Equal(t, "team.membership_changed", broker.signals[4].Type)
}

func TestCollabUnshareLibraryAndContacts(t *testing.T) {
	repo := &stubCollabRepo{
		ownerUserID:   1,
		grantVersion:  3,
		onlineDevices: map[int64][]UserDeviceRecord{
			// 仅用户 2 离线，模拟离线联系人也出现在 contacts 中
		},
	}
	broker := newStubCollabBroker()
	svc := NewCollabService(repo, broker, newTestOSSSettingRepo(), stubEncryptor{}, nil, nil, nil)

	// 1. 离线同团队成员也应返回在 contacts 列表，且包含头像与昵称
	contacts, err := svc.ListCollabContacts(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, contacts, 1)
	require.Equal(t, int64(2), contacts[0].UserID)
	require.False(t, contacts[0].Online)
	require.True(t, contacts[0].SameTeam)
	require.Equal(t, "用户2", contacts[0].Username)
	require.NotEmpty(t, contacts[0].AvatarURL)

	// 2. 非库主不能取消共享
	_, err = svc.UnshareLibrary(context.Background(), 2, 100)
	require.ErrorIs(t, err, ErrCollabForbidden)

	// 3. 库主取消共享：递增 grant_version 并向库主和被共享成员广播 library.access_revoked (unshared=true)
	newVer, err := svc.UnshareLibrary(context.Background(), 1, 100)
	require.NoError(t, err)
	require.Equal(t, int64(4), newVer)
	require.Len(t, broker.signals, 2)
	require.Equal(t, "library.access_revoked", broker.signals[0].Type)
	require.Equal(t, true, broker.signals[0].Payload["unshared"])
	require.Equal(t, int64(2), broker.signals[1].TargetUserID)
}

func TestCollabSharedLibraryEditorAndOwnerPermissions(t *testing.T) {
	repo := &stubCollabRepo{
		ownerUserID:  1,
		grantVersion: 1,
		roleByUser: map[int64]string{
			2: SharedGrantRoleEditor,
			3: SharedGrantRoleViewer,
			4: SharedGrantRoleEditor,
		},
		folders:   []string{"角色"},
		itemsByID: map[int64]*SharedAssetItemRecord{},
	}
	broker := newStubCollabBroker()
	svc := NewCollabService(repo, broker, newTestOSSSettingRepo(), stubEncryptor{}, nil, nil, nil)
	sha1 := strings.Repeat("a", 64)
	sha2 := strings.Repeat("b", 64)

	// 1. 库主（user 1）可以创建子文件夹，被共享 editor（user 2）禁止创建子文件夹
	folders, err := svc.CreateLibraryFolder(context.Background(), 1, 100, "场景")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"角色", "场景"}, folders)

	_, err = svc.CreateLibraryFolder(context.Background(), 2, 100, "越权目录")
	require.Error(t, err)
	require.Contains(t, err.Error(), "不允许")

	// 2. 只读 viewer（user 3）不能添加素材
	_, err = svc.UpsertSharedItem(context.Background(), 3, 100, 0, UpsertSharedItemRequest{
		RelPath: "viewer.png", Filename: "viewer.png", SHA256: sha1, SizeBytes: 100,
	})
	require.ErrorIs(t, err, ErrCollabForbidden)

	// 3. 库主（user 1）添加素材
	ownerItem, err := svc.UpsertSharedItem(context.Background(), 1, 100, 0, UpsertSharedItemRequest{
		RelPath: "角色/主角.png", Filename: "主角.png", DisplayName: "主角", SHA256: sha1, SizeBytes: 200,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), ownerItem.CreatedByUserID)

	// 4. editor（user 2）可以添加素材到根目录或已有子文件夹，但不能添加到不存在的新子文件夹
	_, err = svc.UpsertSharedItem(context.Background(), 2, 100, 0, UpsertSharedItemRequest{
		RelPath: "新目录/配角.png", Filename: "配角.png", SHA256: sha2, SizeBytes: 300,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "不允许")

	editorItem, err := svc.UpsertSharedItem(context.Background(), 2, 100, 0, UpsertSharedItemRequest{
		RelPath: "配角.png", Filename: "配角.png", DisplayName: "配角原名", SHA256: sha2, SizeBytes: 300,
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), editorItem.CreatedByUserID)

	// 5. editor（user 2）可以修改自己添加的素材名称并移动到已有子文件夹「场景」，但不能移动到不存在的子文件夹
	renamed, err := svc.UpsertSharedItem(context.Background(), 2, 100, editorItem.ID, UpsertSharedItemRequest{
		RelPath: "场景/配角新名.png", Filename: "配角新名.png", DisplayName: "配角新名",
	})
	require.NoError(t, err)
	require.Equal(t, "场景/配角新名.png", renamed.RelPath)
	require.Equal(t, "配角新名", renamed.Metadata["display_name"])

	_, err = svc.UpsertSharedItem(context.Background(), 2, 100, editorItem.ID, UpsertSharedItemRequest{
		RelPath: "不存在目录/配角新名.png", Filename: "配角新名.png",
	})
	require.Error(t, err)

	// 6. editor（user 2）不能修改或删除库主（user 1）添加的素材；另一 editor（user 4）也不能删改 user 2 的素材
	_, err = svc.UpsertSharedItem(context.Background(), 2, 100, ownerItem.ID, UpsertSharedItemRequest{
		RelPath: "角色/被篡改.png", Filename: "被篡改.png",
	})
	require.Error(t, err)
	_, err = svc.DeleteSharedItem(context.Background(), 2, 100, ownerItem.ID)
	require.Error(t, err)
	_, err = svc.DeleteSharedItem(context.Background(), 4, 100, editorItem.ID)
	require.Error(t, err)

	// 7. 库主（user 1）拥有全部权限，可以改名、移动、删除他人（user 2）添加的素材
	ownerEdited, err := svc.UpsertSharedItem(context.Background(), 1, 100, editorItem.ID, UpsertSharedItemRequest{
		RelPath: "角色/库主改名.png", Filename: "库主改名.png", DisplayName: "库主改名",
	})
	require.NoError(t, err)
	require.Equal(t, "角色/库主改名.png", ownerEdited.RelPath)

	// 8. editor（user 2）可以删除自己添加的素材
	deletedSelf, err := svc.DeleteSharedItem(context.Background(), 2, 100, editorItem.ID)
	require.NoError(t, err)
	require.True(t, deletedSelf.Deleted)

	// 9. 库主（user 1）也可以删除其他 editor（user 4）新添加的素材
	editor4Item, err := svc.UpsertSharedItem(context.Background(), 4, 100, 0, UpsertSharedItemRequest{
		RelPath: "场景/镜头2.png", Filename: "镜头2.png", SHA256: sha2, SizeBytes: 300,
	})
	require.NoError(t, err)
	deletedByOwner, err := svc.DeleteSharedItem(context.Background(), 1, 100, editor4Item.ID)
	require.NoError(t, err)
	require.True(t, deletedByOwner.Deleted)
}

func TestIssueLanTicketTeamProjectScope(t *testing.T) {
	teamRepo := &stubBoundaryTeamRepo{
		memberships: map[int64]*TeamActiveMembership{
			1: {TeamID: 10, TeamName: "团队A", TeamStatus: TeamStatusActive, Role: TeamRoleOwner, Status: TeamMemberStatusActive},
			2: {TeamID: 10, TeamName: "团队A", TeamStatus: TeamStatusActive, Role: TeamRoleMember, Status: TeamMemberStatusActive},
			5: {TeamID: 20, TeamName: "团队B", TeamStatus: TeamStatusActive, Role: TeamRoleMember, Status: TeamMemberStatusActive},
			6: {TeamID: 30, TeamName: "已解散团队", TeamStatus: TeamStatusDissolved, Role: TeamRoleOwner, Status: TeamMemberStatusActive},
			// 用户 3 不在任何团队，属于个人账号
		},
	}
	repo := &stubCollabRepo{
		ownerUserID: 1,
		devicesByID: map[string]*UserDeviceRecord{
			"dev-member-2":   {DeviceID: "dev-member-2", UserID: 2, Online: true},
			"dev-personal-3": {DeviceID: "dev-personal-3", UserID: 3, Online: true},
			"dev-team-b-5":   {DeviceID: "dev-team-b-5", UserID: 5, Online: true},
		},
	}
	svc := NewCollabService(repo, newStubCollabBroker(), newTestOSSSettingRepo(), stubEncryptor{}, nil, teamRepo, nil)

	// 1. 团队管理员（user 1）向同团队有效成员（user 2）的设备申请 team_project 票据 -> 允许并包含 team_id
	res, err := svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:          "team_project",
		TargetUserID:   2,
		TargetDeviceID: "dev-member-2",
	})
	require.NoError(t, err)
	require.NotNil(t, res)
	parts := strings.Split(res.Ticket, ".")
	require.Len(t, parts, 3)
	payloadRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	var claims map[string]any
	require.NoError(t, json.Unmarshal(payloadRaw, &claims))
	require.Equal(t, "team_project", claims["scope"])
	require.Equal(t, float64(1), claims["sender_user_id"])
	require.Equal(t, float64(2), claims["target_user_id"])
	require.Equal(t, "dev-member-2", claims["target_device_id"])
	require.Equal(t, float64(10), claims["team_id"])

	// 2. 普通团队成员（user 2）尝试申请 team_project 票据 -> 拒绝（非团队管理员）
	_, err = svc.IssueLanTicket(context.Background(), 2, LanTicketRequest{
		Scope:          "team_project",
		TargetUserID:   2,
		TargetDeviceID: "dev-member-2",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "仅团队管理员")

	// 3. 个人账号（user 3）尝试申请 -> 拒绝
	_, err = svc.IssueLanTicket(context.Background(), 3, LanTicketRequest{
		Scope:          "team_project",
		TargetUserID:   2,
		TargetDeviceID: "dev-member-2",
	})
	require.Error(t, err)

	// 4. 团队管理员查看个人账号（user 3） -> 拒绝
	_, err = svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:          "team_project",
		TargetUserID:   3,
		TargetDeviceID: "dev-personal-3",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "有效成员")

	// 5. 团队管理员查看跨团队成员（user 5） -> 拒绝
	_, err = svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:          "team_project",
		TargetUserID:   5,
		TargetDeviceID: "dev-team-b-5",
	})
	require.Error(t, err)

	// 6. 目标设备归属不匹配（如成员电脑已切换为个人账号 user 3 登录） -> 拒绝
	_, err = svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:          "team_project",
		TargetUserID:   2,
		TargetDeviceID: "dev-personal-3",
	})
	require.ErrorIs(t, err, ErrCollabForbidden)

	// 7. 缺少 target_device_id 或未知设备 -> 拒绝
	_, err = svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:        "team_project",
		TargetUserID: 2,
	})
	require.Error(t, err)

	_, err = svc.IssueLanTicket(context.Background(), 1, LanTicketRequest{
		Scope:          "team_project",
		TargetUserID:   2,
		TargetDeviceID: "dev-not-exists",
	})
	require.ErrorIs(t, err, ErrCollabForbidden)

	// 8. 已解散团队主账号 -> 拒绝
	_, err = svc.IssueLanTicket(context.Background(), 6, LanTicketRequest{
		Scope:          "team_project",
		TargetUserID:   2,
		TargetDeviceID: "dev-member-2",
	})
	require.Error(t, err)
}
