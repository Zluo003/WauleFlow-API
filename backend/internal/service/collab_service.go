package service

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

const (
	lanTicketTTL         = 5 * time.Minute
	relayDownloadURLTTL  = 10 * time.Minute
	relaySingleFlightTTL = 60 * time.Second
	relayObjectPoolTTL   = 24 * time.Hour
	inboxDefaultTTL      = 7 * 24 * time.Hour
)

type storedEd25519SigningKey struct {
	Kid           string `json:"kid"`
	SeedEncrypted string `json:"seed_encrypted"`
}

// CollabClientConn 表示一条已鉴权的 WS 实时协作连接。
type CollabClientConn struct {
	ConnID   string
	UserID   int64
	DeviceID string
	Send     chan []byte
}

// CollabService 管理跨网协作 Ed25519 JWKS/票据、WS 实时信令 Hub、收件箱与本机优先共享素材库控制面。
type CollabService struct {
	repo        CollabRepository
	broker      CollabSignalBroker
	settingRepo SettingRepository
	encryptor   SecretEncryptor
	userRepo    UserRepository
	teamRepo    TeamRepository
	ossService  *OSSStorageService

	keyMu   sync.RWMutex
	keyID   string
	privKey ed25519.PrivateKey
	pubKey  ed25519.PublicKey

	hubMu       sync.RWMutex
	connsByUser map[int64]map[string]*CollabClientConn
	stopSub     func()
}

func NewCollabService(
	repo CollabRepository,
	broker CollabSignalBroker,
	settingRepo SettingRepository,
	encryptor SecretEncryptor,
	userRepo UserRepository,
	teamRepo TeamRepository,
	ossService *OSSStorageService,
) *CollabService {
	s := &CollabService{
		repo:        repo,
		broker:      broker,
		settingRepo: settingRepo,
		encryptor:   encryptor,
		userRepo:    userRepo,
		teamRepo:    teamRepo,
		ossService:  ossService,
		connsByUser: make(map[int64]map[string]*CollabClientConn),
	}
	if broker != nil {
		s.stopSub = broker.SubscribeSignals(context.Background(), s.deliverLocalSignal)
	}
	return s
}

func (s *CollabService) Stop() {
	if s == nil {
		return
	}
	if s.stopSub != nil {
		s.stopSub()
		s.stopSub = nil
	}
}

// ensureSigningKey 加载或持久化服务端 Ed25519 非对称密钥对（AES-256-GCM 加密种子存入 settings）。
func (s *CollabService) ensureSigningKey(ctx context.Context) (string, ed25519.PrivateKey, ed25519.PublicKey, error) {
	s.keyMu.RLock()
	if len(s.privKey) == ed25519.PrivateKeySize && len(s.pubKey) == ed25519.PublicKeySize && s.keyID != "" {
		kid, priv, pub := s.keyID, s.privKey, s.pubKey
		s.keyMu.RUnlock()
		return kid, priv, pub, nil
	}
	s.keyMu.RUnlock()

	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if len(s.privKey) == ed25519.PrivateKeySize && len(s.pubKey) == ed25519.PublicKeySize && s.keyID != "" {
		return s.keyID, s.privKey, s.pubKey, nil
	}

	if s.settingRepo != nil && s.encryptor != nil {
		if raw, err := s.settingRepo.GetValue(ctx, SettingKeyCollabEd25519Key); err == nil && strings.TrimSpace(raw) != "" {
			var stored storedEd25519SigningKey
			if json.Unmarshal([]byte(raw), &stored) == nil && stored.Kid != "" && stored.SeedEncrypted != "" {
				if seedHex, decErr := s.encryptor.Decrypt(stored.SeedEncrypted); decErr == nil {
					if seed, hexErr := hex.DecodeString(strings.TrimSpace(seedHex)); hexErr == nil && len(seed) == ed25519.SeedSize {
						priv := ed25519.NewKeyFromSeed(seed)
						if pub, ok := priv.Public().(ed25519.PublicKey); ok {
							s.keyID = stored.Kid
							s.privKey = priv
							s.pubKey = pub
							return s.keyID, s.privKey, s.pubKey, nil
						}
					}
				}
			}
		}
	}

	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return "", nil, nil, err
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return "", nil, nil, fmt.Errorf("unexpected ed25519 public key type")
	}
	pubSum := sha256.Sum256(pub)
	kid := "ed25519-" + hex.EncodeToString(pubSum[:8])

	if s.settingRepo != nil && s.encryptor != nil {
		if enc, encErr := s.encryptor.Encrypt(hex.EncodeToString(seed)); encErr == nil {
			payload, _ := json.Marshal(storedEd25519SigningKey{Kid: kid, SeedEncrypted: enc})
			_ = s.settingRepo.Set(ctx, SettingKeyCollabEd25519Key, string(payload))
		}
	}

	s.keyID = kid
	s.privKey = priv
	s.pubKey = pub
	return kid, priv, pub, nil
}

// GetJWKS 返回服务端 Ed25519 公钥 JWKS，供桌面端离线验签 LAN Ticket。
func (s *CollabService) GetJWKS(ctx context.Context) (*CollabJWKSResponse, error) {
	kid, _, pub, err := s.ensureSigningKey(ctx)
	if err != nil {
		return nil, err
	}
	return &CollabJWKSResponse{
		Keys: []CollabJWK{
			{
				Kty: "OKP",
				Crv: "Ed25519",
				Alg: "EdDSA",
				Use: "sig",
				Kid: kid,
				X:   base64.RawURLEncoding.EncodeToString(pub),
			},
		},
	}, nil
}

// IssueLanTicket 使用服务端 Ed25519 私钥签发 5min TTL 的局域网直传票据（含 grant_version / team_id）。
func (s *CollabService) IssueLanTicket(ctx context.Context, userID int64, req LanTicketRequest) (*LanTicketResponse, error) {
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope != "blob" && scope != "inbox" && scope != "team_project" {
		return nil, infraerrors.BadRequest("INVALID_TICKET_SCOPE", "scope must be 'blob', 'inbox', or 'team_project'")
	}

	var grantID, grantVersion, teamID int64
	targetUserID := req.TargetUserID
	targetDeviceID := strings.TrimSpace(req.TargetDeviceID)
	switch scope {
	case "blob":
		if req.LibraryID <= 0 {
			return nil, infraerrors.BadRequest("LIBRARY_ID_REQUIRED", "library_id is required for blob ticket")
		}
		_, gID, gVer, allowed, err := s.repo.CheckLibraryAccess(ctx, userID, req.LibraryID)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, ErrCollabForbidden
		}
		grantID = gID
		grantVersion = gVer
	case "inbox":
		// scope == "inbox"：强制解析目标用户并校验联系人权限，杜绝省略 target_user_id 绕过鉴权
		var targetDevice *UserDeviceRecord
		if targetDeviceID != "" && s.repo != nil {
			dev, err := s.repo.GetDeviceByID(ctx, targetDeviceID)
			if err != nil {
				return nil, err
			}
			targetDevice = dev
		}
		if targetUserID <= 0 && targetDevice != nil && targetDevice.UserID > 0 {
			targetUserID = targetDevice.UserID
		}
		if targetUserID <= 0 {
			return nil, infraerrors.BadRequest("TARGET_USER_ID_REQUIRED", "target_user_id is required for inbox ticket")
		}
		if targetDevice != nil && targetDevice.UserID > 0 && targetDevice.UserID != targetUserID {
			return nil, ErrCollabForbidden
		}
		if targetUserID != userID {
			if err := s.ensureSharingBoundaryAllowed(ctx, userID, targetUserID); err != nil {
				return nil, err
			}
			allowed, err := s.canContactUser(ctx, userID, targetUserID)
			if err != nil {
				return nil, err
			}
			if !allowed {
				return nil, ErrCollabForbidden
			}
		}
	case "team_project":
		// scope == "team_project"：仅允许活跃团队主账号查看同团队活跃成员的指定设备项目，禁止跨团队及个人账号越权
		if s.teamRepo == nil || s.repo == nil {
			return nil, ErrCollabForbidden
		}
		if targetUserID <= 0 {
			return nil, infraerrors.BadRequest("TARGET_USER_ID_REQUIRED", "target_user_id is required for team_project ticket")
		}
		if targetDeviceID == "" {
			return nil, infraerrors.BadRequest("TARGET_DEVICE_ID_REQUIRED", "target_device_id is required for team_project ticket")
		}
		actorMember, err := s.teamRepo.GetActiveMembershipByUserID(ctx, userID)
		if err != nil {
			return nil, err
		}
		if actorMember == nil ||
			actorMember.TeamID <= 0 ||
			actorMember.Status != TeamMemberStatusActive ||
			actorMember.TeamStatus == TeamStatusDissolved ||
			actorMember.Role != TeamRoleOwner {
			return nil, infraerrors.Forbidden("TEAM_OWNER_REQUIRED", "仅团队管理员可查看团队成员项目")
		}
		targetMember, err := s.teamRepo.GetActiveMembershipByUserID(ctx, targetUserID)
		if err != nil {
			return nil, err
		}
		if targetMember == nil ||
			targetMember.TeamID != actorMember.TeamID ||
			targetMember.Status != TeamMemberStatusActive ||
			targetMember.TeamStatus == TeamStatusDissolved {
			return nil, infraerrors.Forbidden("TEAM_MEMBER_REQUIRED", "目标用户不是当前团队有效成员")
		}
		targetDevice, err := s.repo.GetDeviceByID(ctx, targetDeviceID)
		if err != nil {
			return nil, err
		}
		if targetDevice == nil || targetDevice.UserID != targetUserID {
			return nil, ErrCollabForbidden
		}
		teamID = actorMember.TeamID
	}

	senderPubKey := ""
	if strings.TrimSpace(req.SenderDeviceID) != "" && s.repo != nil {
		if dev, err := s.repo.GetDeviceByID(ctx, strings.TrimSpace(req.SenderDeviceID)); err == nil && dev != nil && dev.UserID == userID {
			senderPubKey = dev.PublicKey
		}
	}

	kid, priv, _, err := s.ensureSigningKey(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	exp := now.Add(lanTicketTTL)

	headerBytes, _ := json.Marshal(map[string]any{
		"alg": "EdDSA",
		"typ": "JWT",
		"kid": kid,
	})
	claims := map[string]any{
		"iss":            "newyingzo-api",
		"sub":            fmt.Sprintf("user:%d", userID),
		"jti":            uuid.NewString(),
		"iat":            now.Unix(),
		"exp":            exp.Unix(),
		"scope":          scope,
		"sender_user_id": userID,
	}
	if strings.TrimSpace(req.SenderDeviceID) != "" {
		claims["sender_device_id"] = strings.TrimSpace(req.SenderDeviceID)
	}
	if targetUserID > 0 {
		claims["target_user_id"] = targetUserID
	}
	if targetDeviceID != "" {
		claims["target_device_id"] = targetDeviceID
	}
	if teamID > 0 {
		claims["team_id"] = teamID
	}
	if req.LibraryID > 0 {
		claims["library_id"] = req.LibraryID
	}
	if grantID > 0 {
		claims["grant_id"] = grantID
	}
	if grantVersion > 0 {
		claims["grant_version"] = grantVersion
	}
	if strings.TrimSpace(req.SHA256) != "" {
		claims["sha256"] = strings.ToLower(strings.TrimSpace(req.SHA256))
	}
	if senderPubKey != "" {
		claims["sender_public_key"] = senderPubKey
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return nil, err
	}

	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." + base64.RawURLEncoding.EncodeToString(payloadBytes)
	sig := ed25519.Sign(priv, []byte(signingInput))
	token := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)

	return &LanTicketResponse{
		Ticket:       token,
		ExpiresAt:    exp,
		GrantVersion: grantVersion,
		Kid:          kid,
	}, nil
}

// ==================== WebSocket Hub & Presence ====================

func (s *CollabService) RegisterWSConn(userID int64) *CollabClientConn {
	conn := &CollabClientConn{
		ConnID: uuid.NewString(),
		UserID: userID,
		Send:   make(chan []byte, 64),
	}
	s.hubMu.Lock()
	if s.connsByUser[userID] == nil {
		s.connsByUser[userID] = make(map[string]*CollabClientConn)
	}
	s.connsByUser[userID][conn.ConnID] = conn
	s.hubMu.Unlock()
	return conn
}

func (s *CollabService) UnregisterWSConn(ctx context.Context, conn *CollabClientConn) {
	if conn == nil {
		return
	}
	var stillOnlineDevice bool
	s.hubMu.Lock()
	if m := s.connsByUser[conn.UserID]; m != nil {
		delete(m, conn.ConnID)
		for _, other := range m {
			if conn.DeviceID != "" && other.DeviceID == conn.DeviceID {
				stillOnlineDevice = true
				break
			}
		}
		if len(m) == 0 {
			delete(s.connsByUser, conn.UserID)
		}
	}
	s.hubMu.Unlock()

	if conn.DeviceID != "" && !stillOnlineDevice && s.repo != nil {
		_ = s.repo.SetDeviceOffline(ctx, conn.UserID, conn.DeviceID)
		s.broadcastPresenceEvent(ctx, conn.UserID, "peer.offline", map[string]any{
			"user_id":   conn.UserID,
			"device_id": conn.DeviceID,
		})
	}
}

func (s *CollabService) HandleWSDeviceRegister(ctx context.Context, conn *CollabClientConn, payload map[string]any) {
	if conn == nil || payload == nil {
		return
	}
	deviceID := strings.TrimSpace(stringFromParams(payload, "device_id"))
	if deviceID == "" {
		return
	}
	s.hubMu.Lock()
	conn.DeviceID = deviceID
	s.hubMu.Unlock()

	lanAddrs := extractStringSlice(payload["lan_addrs"])
	peerPort := intFromParams(payload, "peer_port", 43125)
	if peerPort <= 0 || peerPort > 65535 {
		peerPort = 43125
	}

	dev := &UserDeviceRecord{
		DeviceID:   deviceID,
		UserID:     conn.UserID,
		DeviceName: firstNonEmpty(stringFromParams(payload, "device_name"), "Yingzo Desktop"),
		Platform:   stringFromParams(payload, "platform"),
		PublicKey:  stringFromParams(payload, "public_key"),
		LanAddrs:   lanAddrs,
		PeerPort:   peerPort,
		Online:     true,
		LastSeenAt: time.Now().UTC(),
	}
	if s.repo != nil {
		_ = s.repo.UpsertDevice(ctx, dev)
	}

	s.broadcastPresenceEvent(ctx, conn.UserID, "peer.online", map[string]any{
		"user_id":     conn.UserID,
		"device_id":   dev.DeviceID,
		"device_name": dev.DeviceName,
		"platform":    dev.Platform,
		"lan_addrs":   dev.LanAddrs,
		"peer_port":   dev.PeerPort,
	})

	// 唤醒离线期间登记的按需中转拉取请求（waiting_source_online -> relay.upload_request）
	s.flushPendingRelaysForOnlineOwner(ctx, conn.UserID, deviceID)
}

func (s *CollabService) HandleWSPing(ctx context.Context, conn *CollabClientConn, payload map[string]any) {
	if conn == nil {
		return
	}
	deviceID := strings.TrimSpace(stringFromParams(payload, "device_id"))
	if deviceID == "" {
		s.hubMu.RLock()
		deviceID = conn.DeviceID
		s.hubMu.RUnlock()
	}
	if deviceID != "" && s.repo != nil {
		if existing, err := s.repo.GetDeviceByID(ctx, deviceID); err == nil && existing != nil && existing.UserID == conn.UserID {
			if addrs := extractStringSlice(payload["lan_addrs"]); len(addrs) > 0 {
				existing.LanAddrs = addrs
			}
			if port := intFromParams(payload, "peer_port", 0); port > 0 && port <= 65535 {
				existing.PeerPort = port
			}
			existing.Online = true
			existing.LastSeenAt = time.Now().UTC()
			_ = s.repo.UpsertDevice(ctx, existing)
		}
	}
	s.sendToConn(conn, map[string]any{"type": "pong", "payload": map[string]any{"ts": time.Now().UTC().Unix()}})
}

func (s *CollabService) PublishSignal(ctx context.Context, env CollabSignalEnvelope) {
	if s.broker != nil {
		if err := s.broker.PublishSignal(ctx, env); err == nil {
			return
		}
	}
	// 无 Redis 或 PubSub 不可用时回退本机直投
	s.deliverLocalSignal(env)
}

func (s *CollabService) deliverLocalSignal(env CollabSignalEnvelope) {
	frame, err := json.Marshal(map[string]any{
		"type":    env.Type,
		"payload": nonNilPayload(env.Payload),
	})
	if err != nil {
		return
	}
	s.hubMu.RLock()
	conns := s.connsByUser[env.TargetUserID]
	targets := make([]*CollabClientConn, 0, len(conns))
	for _, c := range conns {
		if env.TargetDeviceID == "" || c.DeviceID == env.TargetDeviceID {
			targets = append(targets, c)
		}
	}
	s.hubMu.RUnlock()

	for _, c := range targets {
		select {
		case c.Send <- frame:
		default:
		}
	}
}

func (s *CollabService) sendToConn(conn *CollabClientConn, msg map[string]any) {
	raw, err := json.Marshal(msg)
	if err != nil {
		return
	}
	select {
	case conn.Send <- raw:
	default:
	}
}

func (s *CollabService) broadcastPresenceEvent(ctx context.Context, userID int64, evType string, payload map[string]any) {
	if s.repo == nil {
		return
	}
	teamUsers, sharedUsers, err := s.repo.ListAuthorizedPeerUserIDs(ctx, userID)
	if err != nil {
		return
	}
	seen := map[int64]struct{}{userID: {}}
	s.PublishSignal(ctx, CollabSignalEnvelope{TargetUserID: userID, Type: evType, Payload: payload})
	for _, uid := range append(teamUsers, sharedUsers...) {
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		s.PublishSignal(ctx, CollabSignalEnvelope{TargetUserID: uid, Type: evType, Payload: payload})
	}
}

func (s *CollabService) flushPendingRelaysForOnlineOwner(ctx context.Context, ownerUserID int64, deviceID string) {
	if s.broker == nil {
		return
	}
	pending, err := s.broker.PopPendingRelays(ctx, ownerUserID)
	if err != nil || len(pending) == 0 {
		return
	}
	for _, req := range pending {
		payload := map[string]any{
			"library_id": req.LibraryID,
			"item_id":    req.ItemID,
			"sha256":     req.SHA256,
			"request_id": req.RequestID,
		}
		s.PublishSignal(ctx, CollabSignalEnvelope{
			TargetUserID:   ownerUserID,
			TargetDeviceID: deviceID,
			Type:           "relay.upload_request",
			Payload:        payload,
		})
	}
}

// ListOnlinePeers 返回本人其他在线设备、同活跃团队在线成员与有效共享库联系人的在线设备。
func (s *CollabService) ListOnlinePeers(ctx context.Context, userID int64) ([]UserDeviceRecord, error) {
	if s.repo == nil {
		return []UserDeviceRecord{}, nil
	}
	teamUsers, sharedUsers, err := s.repo.ListAuthorizedPeerUserIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	teamSet := make(map[int64]bool, len(teamUsers))
	userIDs := []int64{userID}
	seen := map[int64]bool{userID: true}
	for _, uid := range teamUsers {
		teamSet[uid] = true
		if !seen[uid] {
			seen[uid] = true
			userIDs = append(userIDs, uid)
		}
	}
	for _, uid := range sharedUsers {
		if !seen[uid] {
			if err := s.ensureSharingBoundaryAllowed(ctx, userID, uid); err != nil {
				continue
			}
			seen[uid] = true
			userIDs = append(userIDs, uid)
		}
	}

	devices, err := s.repo.ListOnlineDevicesByUsers(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	for i := range devices {
		if devices[i].UserID == userID || teamSet[devices[i].UserID] {
			devices[i].SameTeam = true
		}
	}
	return devices, nil
}

// ListCollabContacts 返回当前用户共享边界内的全部可协作用户（包含在线与离线用户，附带昵称、头像与在线设备列表）。
func (s *CollabService) ListCollabContacts(ctx context.Context, userID int64) ([]CollabContactRecord, error) {
	if s.repo == nil {
		return []CollabContactRecord{}, nil
	}
	teamUsers, sharedUsers, err := s.repo.ListAuthorizedPeerUserIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	teamSet := make(map[int64]bool, len(teamUsers))
	seen := map[int64]bool{userID: true}
	contactIDs := make([]int64, 0, len(teamUsers)+len(sharedUsers))
	for _, uid := range teamUsers {
		if uid <= 0 {
			continue
		}
		teamSet[uid] = true
		if !seen[uid] {
			seen[uid] = true
			contactIDs = append(contactIDs, uid)
		}
	}
	for _, uid := range sharedUsers {
		if uid <= 0 || seen[uid] {
			continue
		}
		if err := s.ensureSharingBoundaryAllowed(ctx, userID, uid); err != nil {
			continue
		}
		seen[uid] = true
		contactIDs = append(contactIDs, uid)
	}
	if len(contactIDs) == 0 {
		return []CollabContactRecord{}, nil
	}

	summaries, err := s.repo.ListUsersSummaryByIDs(ctx, contactIDs)
	if err != nil {
		return nil, err
	}
	onlineDevices, err := s.repo.ListOnlineDevicesByUsers(ctx, contactIDs)
	if err != nil {
		return nil, err
	}
	devicesByUser := make(map[int64][]UserDeviceRecord, len(contactIDs))
	for _, dev := range onlineDevices {
		dev.SameTeam = teamSet[dev.UserID]
		devicesByUser[dev.UserID] = append(devicesByUser[dev.UserID], dev)
	}

	out := make([]CollabContactRecord, 0, len(summaries))
	for _, item := range summaries {
		devs := devicesByUser[item.UserID]
		if devs == nil {
			devs = []UserDeviceRecord{}
		}
		item.SameTeam = teamSet[item.UserID]
		item.Devices = devs
		item.Online = len(devs) > 0
		out = append(out, item)
	}
	return out, nil
}

func (s *CollabService) getUserActiveTeamID(ctx context.Context, userID int64) (int64, error) {
	if s == nil || s.teamRepo == nil || userID <= 0 {
		return 0, nil
	}
	m, err := s.teamRepo.GetActiveMembershipByUserID(ctx, userID)
	if err != nil {
		return 0, err
	}
	if m == nil || m.TeamID <= 0 || m.Status != TeamMemberStatusActive || m.TeamStatus == TeamStatusDissolved {
		return 0, nil
	}
	return m.TeamID, nil
}

// ensureSharingBoundaryAllowed 校验共享与协作边界：
// 1. 团队成员（含主账号与普通成员）仅允许在当前团队内部共享；
// 2. 非团队个人账号允许与非团队个人账号共享（各自使用个人 AI 额度）；
// 3. 团队成员与外部非团队账号之间禁止任何方向的共享或协作。
func (s *CollabService) ensureSharingBoundaryAllowed(ctx context.Context, actorUserID, targetUserID int64) error {
	if actorUserID <= 0 || targetUserID <= 0 || actorUserID == targetUserID || s.teamRepo == nil {
		return nil
	}
	actorTeamID, err := s.getUserActiveTeamID(ctx, actorUserID)
	if err != nil {
		return err
	}
	targetTeamID, err := s.getUserActiveTeamID(ctx, targetUserID)
	if err != nil {
		return err
	}
	if actorTeamID == targetTeamID {
		return nil
	}
	if actorTeamID > 0 && targetTeamID == 0 {
		return infraerrors.Forbidden("SHARING_BOUNDARY_FORBIDDEN", "团队成员仅允许在团队内部共享，不可共享给外部非团队成员")
	}
	if actorTeamID > 0 && targetTeamID > 0 {
		return infraerrors.Forbidden("SHARING_BOUNDARY_FORBIDDEN", "团队成员仅允许在当前团队内部共享，不可跨团队共享")
	}
	return infraerrors.Forbidden("SHARING_BOUNDARY_FORBIDDEN", "目标账号属于团队成员，团队成员仅允许在其团队内部共享")
}

func (s *CollabService) canContactUser(ctx context.Context, fromUserID, targetUserID int64) (bool, error) {
	if fromUserID == targetUserID {
		return true, nil
	}
	if err := s.ensureSharingBoundaryAllowed(ctx, fromUserID, targetUserID); err != nil {
		return false, nil
	}
	teamUsers, sharedUsers, err := s.repo.ListAuthorizedPeerUserIDs(ctx, fromUserID)
	if err != nil {
		return false, err
	}
	for _, uid := range teamUsers {
		if uid == targetUserID {
			return true, nil
		}
	}
	for _, uid := range sharedUsers {
		if uid == targetUserID {
			return true, nil
		}
	}
	return false, nil
}

// ==================== Inbox ====================

// PushToInbox 跨网内容投送（仅传直传 OSS 后的 object_key 与轻量元数据）。
func (s *CollabService) PushToInbox(ctx context.Context, senderUserID int64, req CollabPushRequest) (*CollabInboxItemRecord, error) {
	objectKey := strings.TrimSpace(req.ObjectKey)
	if !ValidateAllowedObjectKey(objectKey, "transit/relay/", "transit/inputs/", "transit/outputs/") {
		return nil, infraerrors.BadRequest("INVALID_OBJECT_KEY", "object_key must be under an allowed OSS transit prefix")
	}
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		return nil, infraerrors.BadRequest("FILENAME_REQUIRED", "filename is required")
	}

	targetUserID := req.TargetUserID
	if targetUserID <= 0 && strings.TrimSpace(req.TargetEmail) != "" && s.userRepo != nil {
		u, err := s.userRepo.GetByEmail(ctx, strings.ToLower(strings.TrimSpace(req.TargetEmail)))
		if err != nil || u == nil {
			return nil, infraerrors.NotFound("TARGET_USER_NOT_FOUND", "target user not found")
		}
		targetUserID = u.ID
	}
	if targetUserID <= 0 {
		targetUserID = senderUserID
	}

	if err := s.ensureSharingBoundaryAllowed(ctx, senderUserID, targetUserID); err != nil {
		return nil, err
	}
	allowed, err := s.canContactUser(ctx, senderUserID, targetUserID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrCollabForbidden
	}

	mimeType := strings.TrimSpace(req.MimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	item := &CollabInboxItemRecord{
		ItemID:         "inb_" + strings.ReplaceAll(uuid.NewString(), "-", ""),
		SenderUserID:   senderUserID,
		SenderDeviceID: strings.TrimSpace(req.SenderDeviceID),
		TargetUserID:   targetUserID,
		TargetDeviceID: strings.TrimSpace(req.TargetDeviceID),
		Filename:       filename,
		MimeType:       mimeType,
		SizeBytes:      req.SizeBytes,
		SHA256:         strings.ToLower(strings.TrimSpace(req.SHA256)),
		ObjectKey:      objectKey,
		ThumbObjectKey: strings.TrimSpace(req.ThumbObjectKey),
		Note:           strings.TrimSpace(req.Note),
		Metadata:       req.Metadata,
		Status:         CollabInboxStatusPending,
		ExpiresAt:      time.Now().UTC().Add(inboxDefaultTTL),
	}
	if err := s.repo.CreateInboxItem(ctx, item); err != nil {
		return nil, err
	}

	s.PublishSignal(ctx, CollabSignalEnvelope{
		TargetUserID:   targetUserID,
		TargetDeviceID: item.TargetDeviceID,
		Type:           "inbox.item",
		Payload: map[string]any{
			"item_id":          item.ItemID,
			"sender_user_id":   item.SenderUserID,
			"sender_device_id": item.SenderDeviceID,
			"filename":         item.Filename,
			"mime_type":        item.MimeType,
			"size_bytes":       item.SizeBytes,
			"sha256":           item.SHA256,
			"note":             item.Note,
			"created_at":       item.CreatedAt,
		},
	})
	return item, nil
}

func (s *CollabService) ListInbox(ctx context.Context, userID int64, status string, limit int) ([]CollabInboxItemRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.repo.ListInboxItems(ctx, userID, strings.TrimSpace(status), limit)
}

func (s *CollabService) GetInboxDownloadURL(ctx context.Context, userID int64, itemID string) (string, time.Time, error) {
	item, err := s.repo.GetInboxItemByID(ctx, strings.TrimSpace(itemID))
	if err != nil {
		return "", time.Time{}, err
	}
	if item == nil || (item.TargetUserID != userID && item.SenderUserID != userID) {
		return "", time.Time{}, ErrCollabNotFound
	}
	if time.Now().UTC().After(item.ExpiresAt) {
		return "", time.Time{}, infraerrors.BadRequest("INBOX_ITEM_EXPIRED", "inbox item has expired")
	}
	if s.ossService == nil {
		return "", time.Time{}, ErrOSSNotConfigured
	}
	presigned, err := s.ossService.PresignDownlinkGet(ctx, item.ObjectKey, relayDownloadURLTTL)
	if err != nil {
		return "", time.Time{}, err
	}
	return presigned.URL, presigned.ExpiresAt, nil
}

func (s *CollabService) AckInboxItem(ctx context.Context, userID int64, itemID string) (*CollabInboxItemRecord, error) {
	item, err := s.repo.AckInboxItem(ctx, userID, strings.TrimSpace(itemID))
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, ErrCollabNotFound
	}
	return item, nil
}

// ==================== Shared Asset Libraries ====================

func (s *CollabService) ListSharedLibraries(ctx context.Context, userID int64) (owned []SharedLibraryRecord, mounted []SharedLibraryRecord, err error) {
	return s.repo.ListUserSharedLibraries(ctx, userID)
}

func (s *CollabService) CreateSharedLibrary(ctx context.Context, userID int64, req CreateSharedLibraryRequest) (*SharedLibraryRecord, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 128 {
		return nil, infraerrors.BadRequest("INVALID_LIBRARY_NAME", "library name must be 1..128 characters")
	}
	return s.repo.CreateSharedLibrary(ctx, userID, name, strings.TrimSpace(req.Description))
}

// UnshareLibrary 取消整个共享素材库的共享，软归档库状态并撤销全部授权，同时实时通知所有受影响成员失权。
func (s *CollabService) UnshareLibrary(ctx context.Context, ownerUserID, libraryID int64) (int64, error) {
	lib, err := s.repo.GetSharedLibrary(ctx, libraryID)
	if err != nil {
		return 0, err
	}
	if lib == nil {
		return 0, ErrSharedLibraryNotFound
	}
	if lib.OwnerUserID != ownerUserID {
		return 0, ErrCollabForbidden
	}
	newVersion, affectedUserIDs, err := s.repo.ArchiveSharedLibrary(ctx, libraryID)
	if err != nil {
		return 0, err
	}

	payload := map[string]any{
		"library_id":    libraryID,
		"grant_version": newVersion,
		"unshared":      true,
	}
	notified := map[int64]bool{ownerUserID: true}
	s.PublishSignal(ctx, CollabSignalEnvelope{
		TargetUserID: ownerUserID,
		Type:         "library.access_revoked",
		Payload:      payload,
	})
	for _, uid := range affectedUserIDs {
		if notified[uid] {
			continue
		}
		notified[uid] = true
		s.PublishSignal(ctx, CollabSignalEnvelope{
			TargetUserID: uid,
			Type:         "library.access_revoked",
			Payload:      payload,
		})
	}
	return newVersion, nil
}

func populateGrantDerivedFields(g *SharedLibraryGrantRecord, viewerUserID int64) {
	if g == nil {
		return
	}
	if g.GrantID == 0 {
		g.GrantID = g.ID
	}
	if g.GranteeID == 0 {
		if g.GranteeType == SharedGrantTypeUser && g.GranteeUserID != nil {
			g.GranteeID = *g.GranteeUserID
		} else if g.GranteeType == SharedGrantTypeTeam && g.GranteeTeamID != nil {
			g.GranteeID = *g.GranteeTeamID
		}
	}
	if g.Direction == "" && viewerUserID > 0 {
		if g.OwnerUserID == viewerUserID {
			g.Direction = "outgoing"
		} else {
			g.Direction = "incoming"
		}
	}
}

// ListUserGrants 返回当前用户发出的 outgoing 授权与发给当前用户（含活跃团队）的 incoming 授权（同时含 pending 与 accepted）。
func (s *CollabService) ListUserGrants(ctx context.Context, userID int64) ([]SharedLibraryGrantRecord, error) {
	if s.repo == nil {
		return []SharedLibraryGrantRecord{}, nil
	}
	grants, err := s.repo.ListUserGrants(ctx, userID)
	if err != nil {
		return nil, err
	}
	if grants == nil {
		return []SharedLibraryGrantRecord{}, nil
	}
	for i := range grants {
		populateGrantDerivedFields(&grants[i], userID)
	}
	return grants, nil
}

func (s *CollabService) ListLibraryGrants(ctx context.Context, userID, libraryID int64) ([]SharedLibraryGrantRecord, error) {
	lib, err := s.repo.GetSharedLibrary(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	if lib == nil {
		return nil, ErrSharedLibraryNotFound
	}
	all, err := s.repo.ListLibraryGrants(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].OwnerUserID == 0 {
			all[i].OwnerUserID = lib.OwnerUserID
		}
		if all[i].OwnerEmail == "" {
			all[i].OwnerEmail = lib.OwnerEmail
		}
		populateGrantDerivedFields(&all[i], userID)
	}
	if lib.OwnerUserID == userID {
		return all, nil
	}
	// 非 Owner 仅可见发给本人或本人所在活跃团队且满足当前共享隔离边界的授权记录
	activeTeamID, _ := s.getUserActiveTeamID(ctx, userID)
	ownerTeamID, _ := s.getUserActiveTeamID(ctx, lib.OwnerUserID)
	filtered := make([]SharedLibraryGrantRecord, 0)
	for _, g := range all {
		if g.GranteeType == SharedGrantTypeUser && g.GranteeUserID != nil && *g.GranteeUserID == userID && activeTeamID == ownerTeamID {
			filtered = append(filtered, g)
		} else if g.GranteeType == SharedGrantTypeTeam && g.GranteeTeamID != nil && activeTeamID > 0 && *g.GranteeTeamID == activeTeamID && ownerTeamID == activeTeamID {
			filtered = append(filtered, g)
		}
	}
	return filtered, nil
}

func (s *CollabService) CreateLibraryGrant(ctx context.Context, ownerUserID, libraryID int64, req CreateSharedGrantRequest) (*SharedLibraryGrantRecord, error) {
	lib, err := s.repo.GetSharedLibrary(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	if lib == nil {
		return nil, ErrSharedLibraryNotFound
	}
	if lib.OwnerUserID != ownerUserID {
		return nil, ErrCollabForbidden
	}

	role := strings.ToLower(strings.TrimSpace(req.Role))
	if role == "" {
		role = SharedGrantRoleViewer
	}
	if role != SharedGrantRoleViewer && role != SharedGrantRoleEditor {
		return nil, infraerrors.BadRequest("INVALID_GRANT_ROLE", "role must be viewer or editor")
	}

	granteeType := strings.ToLower(strings.TrimSpace(req.GranteeType))
	if granteeType == "" {
		if req.TeamID > 0 {
			granteeType = SharedGrantTypeTeam
		} else {
			granteeType = SharedGrantTypeUser
		}
	}

	grant := &SharedLibraryGrantRecord{
		LibraryID:       libraryID,
		GranteeType:     granteeType,
		Role:            role,
		Status:          SharedGrantStatusPending,
		GrantedByUserID: ownerUserID,
	}

	var notifyUserIDs []int64
	switch granteeType {
	case SharedGrantTypeUser:
		targetUserID := req.UserID
		if targetUserID <= 0 && strings.TrimSpace(req.Email) != "" && s.userRepo != nil {
			u, uErr := s.userRepo.GetByEmail(ctx, strings.ToLower(strings.TrimSpace(req.Email)))
			if uErr != nil || u == nil {
				return nil, infraerrors.NotFound("TARGET_USER_NOT_FOUND", "target user not found")
			}
			targetUserID = u.ID
		}
		if targetUserID <= 0 || targetUserID == ownerUserID {
			return nil, infraerrors.BadRequest("INVALID_GRANTEE", "valid target user is required")
		}
		if err := s.ensureSharingBoundaryAllowed(ctx, ownerUserID, targetUserID); err != nil {
			return nil, err
		}
		grant.GranteeUserID = &targetUserID
		notifyUserIDs = []int64{targetUserID}
	case SharedGrantTypeTeam:
		ownerTeamID, err := s.getUserActiveTeamID(ctx, ownerUserID)
		if err != nil {
			return nil, err
		}
		teamID := req.TeamID
		if teamID <= 0 {
			teamID = ownerTeamID
		}
		if s.teamRepo != nil {
			if ownerTeamID <= 0 {
				return nil, infraerrors.Forbidden("SHARING_BOUNDARY_FORBIDDEN", "当前账号未加入团队，无法向团队发起共享")
			}
			if teamID != ownerTeamID {
				return nil, infraerrors.Forbidden("SHARING_BOUNDARY_FORBIDDEN", "团队成员仅允许在当前团队内部共享，不可跨团队共享")
			}
		}
		if teamID <= 0 {
			return nil, infraerrors.BadRequest("TEAM_ID_REQUIRED", "team_id is required for team grant")
		}
		grant.GranteeTeamID = &teamID
		// 同团队授权直接进入 accepted（退团自动失权由查询层实时关联 team_members status='active' 保证）
		grant.Status = SharedGrantStatusAccepted
		if teamUsers, _, peerErr := s.repo.ListAuthorizedPeerUserIDs(ctx, ownerUserID); peerErr == nil {
			notifyUserIDs = teamUsers
		}
	default:
		return nil, infraerrors.BadRequest("INVALID_GRANTEE_TYPE", "grantee_type must be user or team")
	}

	created, err := s.repo.CreateLibraryGrant(ctx, grant)
	if err != nil {
		return nil, err
	}
	if created != nil {
		payload := map[string]any{
			"library_id":    libraryID,
			"library_name":  lib.Name,
			"grant_id":      created.ID,
			"grantee_type":  created.GranteeType,
			"role":          created.Role,
			"status":        created.Status,
			"owner_user_id": ownerUserID,
			"owner_email":   lib.OwnerEmail,
		}
		for _, uid := range notifyUserIDs {
			if uid > 0 && uid != ownerUserID {
				s.PublishSignal(ctx, CollabSignalEnvelope{
					TargetUserID: uid,
					Type:         "library.grant_created",
					Payload:      payload,
				})
			}
		}
	}
	return created, nil
}

func (s *CollabService) RespondLibraryGrant(ctx context.Context, userID, libraryID, grantID int64, accept bool) (*SharedLibraryGrantRecord, error) {
	lib, err := s.repo.GetSharedLibrary(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	if lib == nil {
		return nil, ErrSharedLibraryNotFound
	}
	grant, err := s.repo.GetLibraryGrant(ctx, libraryID, grantID)
	if err != nil {
		return nil, err
	}
	if grant == nil {
		return nil, ErrSharedGrantNotFound
	}
	switch grant.GranteeType {
	case SharedGrantTypeUser:
		if grant.GranteeUserID == nil || *grant.GranteeUserID != userID {
			return nil, ErrCollabForbidden
		}
		if accept {
			if err := s.ensureSharingBoundaryAllowed(ctx, userID, lib.OwnerUserID); err != nil {
				return nil, err
			}
		}
	case SharedGrantTypeTeam:
		if s.teamRepo == nil || grant.GranteeTeamID == nil {
			return nil, ErrCollabForbidden
		}
		m, mErr := s.teamRepo.GetActiveMembershipByUserID(ctx, userID)
		if mErr != nil || m == nil || m.TeamID != *grant.GranteeTeamID || m.Role != TeamRoleOwner {
			return nil, ErrCollabForbidden
		}
		if accept {
			ownerTeamID, teamErr := s.getUserActiveTeamID(ctx, lib.OwnerUserID)
			if teamErr != nil {
				return nil, teamErr
			}
			if ownerTeamID != *grant.GranteeTeamID {
				return nil, infraerrors.Forbidden("SHARING_BOUNDARY_FORBIDDEN", "共享方已不在当前团队，无法接受该团队共享")
			}
		}
	}
	nextStatus := SharedGrantStatusRejected
	if accept {
		nextStatus = SharedGrantStatusAccepted
	}
	if _, _, err := s.repo.UpdateGrantStatus(ctx, libraryID, grantID, nextStatus, false); err != nil {
		return nil, err
	}
	updated, err := s.repo.GetLibraryGrant(ctx, libraryID, grantID)
	if err != nil {
		return nil, err
	}
	if lib.OwnerUserID > 0 && lib.OwnerUserID != userID {
		s.PublishSignal(ctx, CollabSignalEnvelope{
			TargetUserID: lib.OwnerUserID,
			Type:         "library.grant_updated",
			Payload: map[string]any{
				"library_id":        libraryID,
				"library_name":      lib.Name,
				"grant_id":          grantID,
				"status":            nextStatus,
				"responder_user_id": userID,
			},
		})
	}
	return updated, nil
}

// RevokeLibraryGrant 撤销授权、原子递增 grant_version 并实时 WS 推送 library.access_revoked。
func (s *CollabService) RevokeLibraryGrant(ctx context.Context, actorUserID, libraryID, grantID int64) (int64, error) {
	lib, err := s.repo.GetSharedLibrary(ctx, libraryID)
	if err != nil {
		return 0, err
	}
	if lib == nil {
		return 0, ErrSharedLibraryNotFound
	}
	grant, err := s.repo.GetLibraryGrant(ctx, libraryID, grantID)
	if err != nil {
		return 0, err
	}
	if grant == nil {
		return 0, ErrSharedGrantNotFound
	}
	isSelfUnmount := grant.GranteeType == SharedGrantTypeUser && grant.GranteeUserID != nil && *grant.GranteeUserID == actorUserID
	if lib.OwnerUserID != actorUserID && !isSelfUnmount {
		return 0, ErrCollabForbidden
	}

	newVersion, affectedUserIDs, err := s.repo.UpdateGrantStatus(ctx, libraryID, grantID, SharedGrantStatusRevoked, true)
	if err != nil {
		return 0, err
	}

	payload := map[string]any{
		"library_id":    libraryID,
		"grant_id":      grantID,
		"grant_version": newVersion,
	}
	// 同时向库 Owner（其本机 peer server 需更新撤权黑名单）和受影响的全部用户实时推送
	notified := map[int64]bool{lib.OwnerUserID: true}
	s.PublishSignal(ctx, CollabSignalEnvelope{
		TargetUserID: lib.OwnerUserID,
		Type:         "library.access_revoked",
		Payload:      payload,
	})
	for _, uid := range affectedUserIDs {
		if notified[uid] {
			continue
		}
		notified[uid] = true
		s.PublishSignal(ctx, CollabSignalEnvelope{
			TargetUserID: uid,
			Type:         "library.access_revoked",
			Payload:      payload,
		})
	}
	return newVersion, nil
}

func normalizeSharedFolderPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" || trimmed == "." {
		return "", nil
	}
	if len(trimmed) > 512 || strings.ContainsAny(trimmed, "\x00\r\n") {
		return "", infraerrors.BadRequest("INVALID_FOLDER_PATH", "invalid folder path")
	}
	parts := strings.Split(trimmed, "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." || p == ".." {
			return "", infraerrors.BadRequest("INVALID_FOLDER_PATH", "folder path cannot contain relative or empty segments")
		}
		clean = append(clean, p)
	}
	return strings.Join(clean, "/"), nil
}

func normalizeSharedRelPath(rawRelPath, rawFilename string) (string, string, string, error) {
	rel := strings.TrimSpace(strings.ReplaceAll(rawRelPath, "\\", "/"))
	rel = strings.Trim(rel, "/")
	filename := strings.TrimSpace(rawFilename)
	if rel == "" {
		rel = filename
	}
	if rel == "" {
		return "", "", "", infraerrors.BadRequest("FILENAME_REQUIRED", "filename or rel_path is required")
	}
	if len(rel) > 512 || strings.ContainsAny(rel, "\x00\r\n") {
		return "", "", "", infraerrors.BadRequest("INVALID_REL_PATH", "invalid rel_path")
	}
	parts := strings.Split(rel, "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." || p == ".." {
			return "", "", "", infraerrors.BadRequest("INVALID_REL_PATH", "rel_path cannot contain relative or empty segments")
		}
		clean = append(clean, p)
	}
	normalizedRel := strings.Join(clean, "/")
	base := clean[len(clean)-1]
	if filename == "" || strings.ContainsAny(filename, "/\\\x00\r\n") {
		filename = base
	}
	folder := ""
	if len(clean) > 1 {
		folder = strings.Join(clean[:len(clean)-1], "/")
	}
	return normalizedRel, filename, folder, nil
}

func expandFolderWithAncestors(folders []string) []string {
	set := make(map[string]struct{}, len(folders))
	for _, f := range folders {
		clean, err := normalizeSharedFolderPath(f)
		if err != nil || clean == "" {
			continue
		}
		parts := strings.Split(clean, "/")
		for i := range parts {
			set[strings.Join(parts[:i+1], "/")] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func (s *CollabService) broadcastLibraryItemsChanged(ctx context.Context, libraryID int64, actorUserID int64, action string, itemID int64) {
	if s.repo == nil {
		return
	}
	authorizedUsers, err := s.repo.ListLibraryAuthorizedUserIDs(ctx, libraryID)
	if err != nil {
		return
	}
	payload := map[string]any{
		"library_id":    libraryID,
		"actor_user_id": actorUserID,
		"action":        action,
	}
	if itemID > 0 {
		payload["item_id"] = itemID
	}
	for _, uid := range authorizedUsers {
		if uid > 0 {
			s.PublishSignal(ctx, CollabSignalEnvelope{
				TargetUserID: uid,
				Type:         "library.items_changed",
				Payload:      payload,
			})
		}
	}
}

func (s *CollabService) ensureFolderAllowedForRole(ctx context.Context, libraryID int64, role, folder string) error {
	if folder == "" {
		return nil
	}
	existingFolders, err := s.repo.ListLibraryFolders(ctx, libraryID)
	if err != nil {
		return err
	}
	for _, f := range existingFolders {
		if f == folder {
			return nil
		}
	}
	if role != "owner" {
		return infraerrors.Forbidden("SHARED_FOLDER_CREATE_FORBIDDEN", "不允许在被共享的素材库中创建子文件夹")
	}
	merged := expandFolderWithAncestors(append(existingFolders, folder))
	_, err = s.repo.UpdateLibraryFolders(ctx, libraryID, merged)
	return err
}

// CreateLibraryFolder 仅共享者（库主）可在共享素材库中创建子文件夹。
func (s *CollabService) CreateLibraryFolder(ctx context.Context, userID, libraryID int64, folderPath string) ([]string, error) {
	role, _, _, allowed, err := s.repo.CheckLibraryAccess(ctx, userID, libraryID)
	if err != nil {
		return nil, err
	}
	if !allowed || role != "owner" {
		return nil, infraerrors.Forbidden("SHARED_FOLDER_CREATE_FORBIDDEN", "不允许在被共享的素材库中创建子文件夹")
	}
	cleanFolder, err := normalizeSharedFolderPath(folderPath)
	if err != nil {
		return nil, err
	}
	if cleanFolder == "" {
		return nil, infraerrors.BadRequest("FOLDER_PATH_REQUIRED", "子文件夹名称不能为空")
	}
	existing, err := s.repo.ListLibraryFolders(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	merged := expandFolderWithAncestors(append(existing, cleanFolder))
	updated, err := s.repo.UpdateLibraryFolders(ctx, libraryID, merged)
	if err != nil {
		return nil, err
	}
	s.broadcastLibraryItemsChanged(ctx, libraryID, userID, "folder_created", 0)
	return updated, nil
}

// SyncLibraryFolders 仅共享者（库主）可同步共享素材库的显式子文件夹列表。
func (s *CollabService) SyncLibraryFolders(ctx context.Context, userID, libraryID int64, folders []string) ([]string, error) {
	role, _, _, allowed, err := s.repo.CheckLibraryAccess(ctx, userID, libraryID)
	if err != nil {
		return nil, err
	}
	if !allowed || role != "owner" {
		return nil, infraerrors.Forbidden("SHARED_FOLDER_CREATE_FORBIDDEN", "仅共享者可管理共享素材库子文件夹")
	}
	cleanList := expandFolderWithAncestors(folders)
	updated, err := s.repo.UpdateLibraryFolders(ctx, libraryID, cleanList)
	if err != nil {
		return nil, err
	}
	s.broadcastLibraryItemsChanged(ctx, libraryID, userID, "folders_synced", 0)
	return updated, nil
}

func (s *CollabService) UpsertSharedItem(ctx context.Context, userID, libraryID, itemID int64, req UpsertSharedItemRequest) (*SharedAssetItemRecord, error) {
	role, _, _, allowed, err := s.repo.CheckLibraryAccess(ctx, userID, libraryID)
	if err != nil {
		return nil, err
	}
	if !allowed || (role != "owner" && role != SharedGrantRoleEditor) {
		return nil, ErrCollabForbidden
	}

	// 纯元数据修改（改名 / 移动到已有子文件夹）：不需要重新提供 sha256
	if itemID > 0 && strings.TrimSpace(req.SHA256) == "" {
		existing, err := s.repo.GetSharedItem(ctx, libraryID, itemID, "")
		if err != nil {
			return nil, err
		}
		if existing == nil || existing.Deleted {
			return nil, ErrSharedItemNotFound
		}
		if role != "owner" && existing.CreatedByUserID != userID {
			return nil, infraerrors.Forbidden("SHARED_ITEM_FORBIDDEN", "仅共享者或素材添加者可修改此素材")
		}

		nextFilename := strings.TrimSpace(req.Filename)
		if nextFilename == "" {
			nextFilename = existing.Filename
		}
		nextRel := strings.TrimSpace(req.RelPath)
		if nextRel == "" {
			oldDir := path.Dir(strings.ReplaceAll(existing.RelPath, "\\", "/"))
			if oldDir == "." || oldDir == "/" || oldDir == "" {
				nextRel = nextFilename
			} else {
				nextRel = oldDir + "/" + nextFilename
			}
		}
		normalizedRel, normalizedFilename, targetFolder, err := normalizeSharedRelPath(nextRel, nextFilename)
		if err != nil {
			return nil, err
		}
		if err := s.ensureFolderAllowedForRole(ctx, libraryID, role, targetFolder); err != nil {
			return nil, err
		}

		mergedMeta := make(map[string]any, len(existing.Metadata)+len(req.Metadata)+1)
		for k, v := range existing.Metadata {
			mergedMeta[k] = v
		}
		for k, v := range req.Metadata {
			mergedMeta[k] = v
		}
		if displayName := strings.TrimSpace(req.DisplayName); displayName != "" {
			mergedMeta["display_name"] = displayName
		}

		updated, err := s.repo.UpdateSharedItemMetadata(ctx, libraryID, itemID, normalizedRel, normalizedFilename, mergedMeta)
		if err != nil {
			return nil, err
		}
		if updated == nil {
			return nil, ErrSharedItemNotFound
		}
		s.broadcastLibraryItemsChanged(ctx, libraryID, userID, "update", updated.ID)
		return updated, nil
	}

	shaHex := strings.ToLower(strings.TrimSpace(req.SHA256))
	if !sha256HexRegex.MatchString(shaHex) {
		return nil, infraerrors.BadRequest("INVALID_SHA256", "sha256 must be a 64-character hex string")
	}
	if strings.TrimSpace(req.ThumbObjectKey) != "" && !ValidateAllowedObjectKey(req.ThumbObjectKey, "meta/thumbs/") {
		return nil, infraerrors.BadRequest("INVALID_THUMB_KEY", "thumb_object_key must be under meta/thumbs/")
	}
	normalizedRel, normalizedFilename, targetFolder, err := normalizeSharedRelPath(req.RelPath, req.Filename)
	if err != nil {
		return nil, err
	}
	if err := s.ensureFolderAllowedForRole(ctx, libraryID, role, targetFolder); err != nil {
		return nil, err
	}

	if itemID > 0 {
		existing, getErr := s.repo.GetSharedItem(ctx, libraryID, itemID, "")
		if getErr != nil {
			return nil, getErr
		}
		if existing != nil && !existing.Deleted && role != "owner" && existing.CreatedByUserID != userID {
			return nil, infraerrors.Forbidden("SHARED_ITEM_FORBIDDEN", "仅共享者或素材添加者可修改此素材")
		}
	} else {
		existingByPath, getErr := s.repo.GetSharedItemByRelPath(ctx, libraryID, normalizedRel)
		if getErr != nil {
			return nil, getErr
		}
		if existingByPath != nil && !existingByPath.Deleted && role != "owner" && existingByPath.CreatedByUserID != userID {
			return nil, infraerrors.Forbidden("SHARED_ITEM_CONFLICT", "不能覆盖其他成员添加的同名素材")
		}
	}

	req.SHA256 = shaHex
	req.HeadTailHash = strings.ToLower(strings.TrimSpace(req.HeadTailHash))
	req.RelPath = normalizedRel
	req.Filename = normalizedFilename
	if req.Metadata == nil {
		req.Metadata = map[string]any{}
	}
	if displayName := strings.TrimSpace(req.DisplayName); displayName != "" {
		req.Metadata["display_name"] = displayName
	}

	saved, err := s.repo.UpsertSharedItem(ctx, libraryID, userID, itemID, req)
	if err != nil {
		return nil, err
	}
	s.broadcastLibraryItemsChanged(ctx, libraryID, userID, "upsert", saved.ID)
	return saved, nil
}

func (s *CollabService) DeleteSharedItem(ctx context.Context, userID, libraryID, itemID int64) (*SharedAssetItemRecord, error) {
	role, _, _, allowed, err := s.repo.CheckLibraryAccess(ctx, userID, libraryID)
	if err != nil {
		return nil, err
	}
	if !allowed || (role != "owner" && role != SharedGrantRoleEditor) {
		return nil, ErrCollabForbidden
	}
	existing, err := s.repo.GetSharedItem(ctx, libraryID, itemID, "")
	if err != nil {
		return nil, err
	}
	if existing == nil || existing.Deleted {
		return nil, ErrSharedItemNotFound
	}
	if role != "owner" && existing.CreatedByUserID != userID {
		return nil, infraerrors.Forbidden("SHARED_ITEM_DELETE_FORBIDDEN", "仅允许删除自己添加的素材")
	}
	item, err := s.repo.DeleteSharedItem(ctx, libraryID, itemID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, ErrSharedItemNotFound
	}
	s.broadcastLibraryItemsChanged(ctx, libraryID, userID, "delete", item.ID)
	return item, nil
}

func (s *CollabService) ListLibraryChanges(ctx context.Context, userID, libraryID, sinceRevision int64, limit int) (*SharedLibraryChangesResponse, error) {
	_, _, _, allowed, err := s.repo.CheckLibraryAccess(ctx, userID, libraryID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrCollabForbidden
	}
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	items, lastRev, hasMore, err := s.repo.ListLibraryChanges(ctx, libraryID, sinceRevision, limit)
	if err != nil {
		return nil, err
	}
	if s.ossService != nil && s.ossService.IsEnabled(ctx) {
		for i := range items {
			if !items[i].Deleted && items[i].ThumbObjectKey != "" {
				if presigned, signErr := s.ossService.PresignDownlinkGet(ctx, items[i].ThumbObjectKey, 30*time.Minute); signErr == nil && presigned != nil {
					items[i].ThumbURL = presigned.URL
				}
			}
		}
	}
	return &SharedLibraryChangesResponse{
		Items:        items,
		Changes:      items,
		NextRevision: lastRev,
		LastRevision: lastRev,
		HasMore:      hasMore,
	}, nil
}

// FetchOrigin 实现本机优先共享库按需 OSS 临时中转：
//   - 临时池命中且 HeadObject 有效 -> 200 { state: "ready", download_url, expires_at }
//   - 未命中 -> Redis 单飞锁 + WS 向在线源设备发 relay.upload_request -> 202 { state: "relaying", request_id }
//   - 全离线 -> 登记待拉取队列，待源设备上线自动唤醒 -> 202 { state: "waiting_source_online", request_id }
func (s *CollabService) FetchOrigin(ctx context.Context, userID, libraryID int64, req FetchOriginRequest) (*FetchOriginResponse, error) {
	_, _, _, allowed, err := s.repo.CheckLibraryAccess(ctx, userID, libraryID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrCollabForbidden
	}
	lib, err := s.repo.GetSharedLibrary(ctx, libraryID)
	if err != nil || lib == nil {
		return nil, ErrSharedLibraryNotFound
	}
	item, err := s.repo.GetSharedItem(ctx, libraryID, req.ItemID, strings.ToLower(strings.TrimSpace(req.SHA256)))
	if err != nil {
		return nil, err
	}
	if item == nil || item.Deleted {
		return nil, ErrSharedItemNotFound
	}

	// 1. 临时池命中检查（且服务端 HeadObject 核验尚未被 Lifecycle 清理）
	if item.RelayObjectKey != "" && s.ossService != nil && s.ossService.IsEnabled(ctx) {
		if item.RelayExpiresAt == nil || time.Now().UTC().Before(*item.RelayExpiresAt) {
			if head, headErr := s.ossService.HeadObject(ctx, item.RelayObjectKey); headErr == nil && head != nil && head.Exists {
				if presigned, signErr := s.ossService.PresignDownlinkGet(ctx, item.RelayObjectKey, relayDownloadURLTTL); signErr == nil && presigned != nil {
					exp := presigned.ExpiresAt
					return &FetchOriginResponse{
						State:       "ready",
						DownloadURL: presigned.URL,
						ExpiresAt:   &exp,
						HTTPStatus:  http.StatusOK,
					}, nil
				}
			}
		}
	}

	requestID := "rly_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	sourceUserID := item.CreatedByUserID
	if sourceUserID <= 0 {
		sourceUserID = lib.OwnerUserID
	}

	// 2. 优先查询实际素材添加者（CreatedByUserID）的在线设备；若非库主且添加者离线，再回退检查库主在线设备
	onlineSourceDevices, _ := s.repo.ListOnlineDevicesByUsers(ctx, []int64{sourceUserID})
	activeSourceUserID := sourceUserID
	if len(onlineSourceDevices) == 0 && lib.OwnerUserID > 0 && lib.OwnerUserID != sourceUserID {
		if ownerDevs, _ := s.repo.ListOnlineDevicesByUsers(ctx, []int64{lib.OwnerUserID}); len(ownerDevs) > 0 {
			onlineSourceDevices = ownerDevs
			activeSourceUserID = lib.OwnerUserID
		}
	}
	if len(onlineSourceDevices) == 0 {
		if s.broker != nil {
			_ = s.broker.AddPendingRelay(ctx, sourceUserID, PendingRelayRequest{
				RequestID:       requestID,
				LibraryID:       libraryID,
				ItemID:          item.ID,
				SHA256:          item.SHA256,
				OwnerUserID:     sourceUserID,
				RequesterUserID: userID,
				CreatedAt:       time.Now().UTC(),
			})
		}
		return &FetchOriginResponse{
			State:      "waiting_source_online",
			RequestID:  requestID,
			HTTPStatus: http.StatusAccepted,
		}, nil
	}

	// 3. Redis 单飞锁防止多消费方并发请求重复触发源设备多次上传同一文件
	acquired := true
	if s.broker != nil {
		var activeReqID string
		var sfErr error
		acquired, activeReqID, sfErr = s.broker.AcquireRelaySingleFlight(ctx, libraryID, item.SHA256, requestID, relaySingleFlightTTL)
		if sfErr == nil && activeReqID != "" {
			requestID = activeReqID
		}
	}

	if acquired {
		targetDeviceID := onlineSourceDevices[0].DeviceID
		if item.SourceDeviceID != "" {
			for _, d := range onlineSourceDevices {
				if d.DeviceID == item.SourceDeviceID {
					targetDeviceID = d.DeviceID
					break
				}
			}
		}

		payload := map[string]any{
			"library_id": libraryID,
			"item_id":    item.ID,
			"sha256":     item.SHA256,
			"request_id": requestID,
		}
		// 附带上行预签名提示（源设备也可通过 /api/v1/storage/uploads/init 走分片上传大文件）
		if s.ossService != nil && s.ossService.IsEnabled(ctx) && item.SizeBytes > 0 && item.SizeBytes <= defaultMultipartThresholdBytes {
			relayKey := fmt.Sprintf("transit/relay/%s/%d/%s", time.Now().UTC().Format("2006/01/02"), activeSourceUserID, strings.ReplaceAll(uuid.NewString(), "-", ""))
			if presigned, signErr := s.ossService.PresignUplinkPut(ctx, relayKey, item.MimeType, item.SizeBytes, 15*time.Minute); signErr == nil && presigned != nil {
				payload["object_key"] = relayKey
				payload["put_url"] = presigned.URL
				payload["headers"] = presigned.Headers
			}
		}

		s.PublishSignal(ctx, CollabSignalEnvelope{
			TargetUserID:   activeSourceUserID,
			TargetDeviceID: targetDeviceID,
			Type:           "relay.upload_request",
			Payload:        payload,
		})
	}

	return &FetchOriginResponse{
		State:      "relaying",
		RequestID:  requestID,
		HTTPStatus: http.StatusAccepted,
	}, nil
}

// CompleteRelay 源设备直传 OSS transit/relay/ 后上报：服务端 HeadObject 核验后广播 relay.ready。
func (s *CollabService) CompleteRelay(ctx context.Context, userID, libraryID int64, req RelayCompleteRequest) (string, time.Time, error) {
	_, _, _, allowed, err := s.repo.CheckLibraryAccess(ctx, userID, libraryID)
	if err != nil {
		return "", time.Time{}, err
	}
	if !allowed {
		return "", time.Time{}, ErrCollabForbidden
	}
	objectKey := strings.TrimSpace(req.ObjectKey)
	if !ValidateAllowedObjectKey(objectKey, "transit/relay/") {
		return "", time.Time{}, infraerrors.BadRequest("INVALID_OBJECT_KEY", "relay object_key must be under transit/relay/")
	}
	if s.ossService == nil {
		return "", time.Time{}, ErrOSSNotConfigured
	}

	head, err := s.ossService.HeadObject(ctx, objectKey)
	if err != nil {
		return "", time.Time{}, infraerrors.New(http.StatusBadGateway, "OSS_HEAD_OBJECT_FAILED", err.Error())
	}
	if head == nil || !head.Exists || (req.SizeBytes > 0 && head.SizeBytes != req.SizeBytes) {
		return "", time.Time{}, ErrOSSObjectNotUploaded
	}

	shaHex := strings.ToLower(strings.TrimSpace(req.SHA256))
	if err := s.repo.UpdateItemRelayObject(ctx, libraryID, req.ItemID, shaHex, objectKey, time.Now().UTC().Add(relayObjectPoolTTL)); err != nil {
		return "", time.Time{}, err
	}
	if s.broker != nil && shaHex != "" {
		_ = s.broker.ReleaseRelaySingleFlight(ctx, libraryID, shaHex)
	}

	presigned, err := s.ossService.PresignDownlinkGet(ctx, objectKey, relayDownloadURLTTL)
	if err != nil {
		return "", time.Time{}, err
	}

	payload := map[string]any{
		"library_id":   libraryID,
		"item_id":      req.ItemID,
		"sha256":       shaHex,
		"request_id":   req.RequestID,
		"download_url": presigned.URL,
		"expires_at":   presigned.ExpiresAt.Format(time.RFC3339),
	}
	if authorizedUsers, listErr := s.repo.ListLibraryAuthorizedUserIDs(ctx, libraryID); listErr == nil {
		for _, uid := range authorizedUsers {
			s.PublishSignal(ctx, CollabSignalEnvelope{
				TargetUserID: uid,
				Type:         "relay.ready",
				Payload:      payload,
			})
		}
	}
	return presigned.URL, presigned.ExpiresAt, nil
}

func extractStringSlice(raw any) []string {
	arr, ok := raw.([]any)
	if !ok {
		if strArr, ok2 := raw.([]string); ok2 {
			return strArr
		}
		return []string{}
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if str, ok := item.(string); ok && strings.TrimSpace(str) != "" {
			out = append(out, strings.TrimSpace(str))
		}
	}
	return out
}

func nonNilPayload(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

var _ = errors.Is
