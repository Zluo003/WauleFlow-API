package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	WauleFlowDesktopClientID     = "wauleflow-desktop"
	WauleFlowDefaultClientKeyID  = "wf-v1"
	WauleFlowChallengeTTL        = 60 * time.Second
	WauleFlowSignatureMaxSkewSec = 90

	HeaderWauleFlowClient  = "X-WauleFlow-Client"
	HeaderWauleFlowVersion = "X-WauleFlow-Version"
	HeaderWauleFlowKeyID   = "X-WauleFlow-Key-Id"
	HeaderWauleFlowDevice  = "X-WauleFlow-Device"
	HeaderWauleFlowTs      = "X-WauleFlow-Ts"
	HeaderWauleFlowNonce   = "X-WauleFlow-Nonce"
	HeaderWauleFlowSig     = "X-WauleFlow-Sig"

	DefaultRegistrationDeviceDailyLimit           = 4
	DefaultRegistrationDeviceVerifyCodeDailyLimit = 10
	MaxRegistrationDeviceBlacklistSize            = 1000
)

// ClientAttestationCache 封装客户端一次性挑战 nonce 与设备 24 小时验证码计数存储。
type ClientAttestationCache interface {
	SaveChallenge(ctx context.Context, nonce, payload string, ttl time.Duration) error
	ConsumeChallenge(ctx context.Context, nonce string) (payload string, found bool, err error)
	AllowDeviceVerifyCode(ctx context.Context, deviceID string, limit int) (bool, error)
}

var (
	ErrClientAuthRequired = infraerrors.Forbidden(
		"CLIENT_AUTH_REQUIRED",
		"仅支持通过最新版 WauleFlow 官方客户端操作，请升级客户端后重试",
	)
	ErrWebAuthDisabled = infraerrors.Forbidden(
		"WEB_AUTH_DISABLED",
		"网关网页端不开放普通用户注册、登录或找回密码，请使用 WauleFlow 客户端",
	)
	ErrClientAuthInvalid = infraerrors.Forbidden(
		"CLIENT_AUTH_INVALID",
		"客户端身份校验失败或已过期，请重试或升级至最新版 WauleFlow 客户端",
	)
	ErrClientVersionTooOld = infraerrors.Forbidden(
		"CLIENT_VERSION_TOO_OLD",
		"当前客户端版本过低，请更新至最新版 WauleFlow 客户端后再试",
	)
	ErrDeviceBlocked = infraerrors.Forbidden(
		"REGISTRATION_DEVICE_BLOCKED",
		"当前设备已被限制注册，请联系管理员",
	)
	ErrDeviceRegistrationDailyLimit = infraerrors.TooManyRequests(
		"REGISTRATION_DEVICE_DAILY_LIMIT",
		"当前设备 24 小时内注册账号数量已达上限",
	)
	ErrDeviceVerifyCodeDailyLimit = infraerrors.TooManyRequests(
		"REGISTRATION_DEVICE_VERIFY_CODE_DAILY_LIMIT",
		"当前设备 24 小时内获取注册验证码次数已达上限",
	)
)

// VerifiedClientIdentity 表示已通过网关动态挑战签名校验的官方客户端身份。
type VerifiedClientIdentity struct {
	ClientID      string
	ClientVersion string
	DeviceID      string
	KeyID         string
}

type clientIdentityContextKey struct{}

// WithVerifiedClientIdentity 将验签通过的客户端身份写入 context。
func WithVerifiedClientIdentity(ctx context.Context, identity *VerifiedClientIdentity) context.Context {
	if ctx == nil || identity == nil {
		return ctx
	}
	return context.WithValue(ctx, clientIdentityContextKey{}, identity)
}

// VerifiedClientIdentityFromContext 从 context 读取验签通过的客户端身份。
func VerifiedClientIdentityFromContext(ctx context.Context) (*VerifiedClientIdentity, bool) {
	if ctx == nil {
		return nil, false
	}
	v, ok := ctx.Value(clientIdentityContextKey{}).(*VerifiedClientIdentity)
	if !ok || v == nil || v.DeviceID == "" {
		return nil, false
	}
	return v, true
}

// defaultClientAttestationSecret 返回 wf-v1 默认签名密钥（可通过环境变量扩展或轮换）。
func defaultClientAttestationSecret() string {
	parts := []string{
		"wf",
		"7c9e2a4b",
		"desk",
		"f18d63e0",
		"attest",
		"94b5a7c2",
		"v1",
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, ":")))
	return hex.EncodeToString(sum[:])
}

// ResolveClientAttestationSecret 根据 keyId 解析有效密钥；支持环境变量热扩展与吊销。
//   - WAULEFLOW_CLIENT_AUTH_SECRETS: JSON map，例如 {"wf-v2":"..."}
//   - WAULEFLOW_CLIENT_AUTH_REVOKED_KEYS: 逗号分隔的已吊销 keyId 列表，例如 "wf-v1"
func ResolveClientAttestationSecret(keyID string) (string, bool) {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return "", false
	}
	if revoked := strings.TrimSpace(os.Getenv("WAULEFLOW_CLIENT_AUTH_REVOKED_KEYS")); revoked != "" {
		for _, item := range strings.Split(revoked, ",") {
			if strings.TrimSpace(item) == keyID {
				return "", false
			}
		}
	}
	secrets := map[string]string{
		WauleFlowDefaultClientKeyID: defaultClientAttestationSecret(),
	}
	if raw := strings.TrimSpace(os.Getenv("WAULEFLOW_CLIENT_AUTH_SECRETS")); raw != "" {
		var extra map[string]string
		if err := json.Unmarshal([]byte(raw), &extra); err == nil {
			for k, v := range extra {
				k = strings.TrimSpace(k)
				v = strings.TrimSpace(v)
				if k != "" && v != "" {
					secrets[k] = v
				}
			}
		}
	}
	sec, ok := secrets[keyID]
	return sec, ok && sec != ""
}

// NormalizeRegistrationDeviceID 校验并规范化 64 位小写 hex 设备指纹。
func NormalizeRegistrationDeviceID(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if len(s) != 64 {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", false
		}
	}
	return s, true
}

// ParseRegistrationDeviceBlacklist 解析并规范化设备黑名单 JSON 数组。
func ParseRegistrationDeviceBlacklist(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var items []string
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return []string{}
	}
	return NormalizeRegistrationDeviceBlacklist(items)
}

// NormalizeRegistrationDeviceBlacklist 去重、清理并截断设备黑名单。
func NormalizeRegistrationDeviceBlacklist(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		norm, ok := NormalizeRegistrationDeviceID(item)
		if !ok {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
		if len(out) >= MaxRegistrationDeviceBlacklistSize {
			break
		}
	}
	return out
}

// CompareSemver 比较两个 X.Y.Z 版本号（支持可选 v 前缀与预发布后缀）：
// 返回 -1 (a < b), 0 (a == b), 1 (a > b)。
func CompareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func parseSemverParts(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var nums [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err == nil && n >= 0 {
			nums[i] = n
		}
	}
	return nums
}

// ComputeClientAttestationSignature 计算与桌面客户端一致的 HMAC-SHA256 请求签名。
func ComputeClientAttestationSignature(secret, method, path, ts, nonce, deviceID, version string, rawBody []byte) string {
	bodySum := sha256.Sum256(rawBody)
	canonical := strings.Join([]string{
		strings.ToUpper(strings.TrimSpace(method)),
		strings.TrimSpace(path),
		strings.TrimSpace(ts),
		strings.TrimSpace(nonce),
		strings.ToLower(strings.TrimSpace(deviceID)),
		strings.TrimSpace(version),
		hex.EncodeToString(bodySum[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// IssueClientAuthChallenge 为官方客户端签发一次性短效挑战 nonce。
func IssueClientAuthChallenge(ctx context.Context, cache ClientAttestationCache, clientID, deviceID string) (string, int, int64, error) {
	if cache == nil {
		return "", 0, 0, ErrServiceUnavailable
	}
	if strings.TrimSpace(clientID) != WauleFlowDesktopClientID {
		return "", 0, 0, ErrClientAuthInvalid
	}
	normDevice, ok := NormalizeRegistrationDeviceID(deviceID)
	if !ok {
		return "", 0, 0, ErrClientAuthInvalid
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", 0, 0, ErrServiceUnavailable
	}
	nonce := hex.EncodeToString(buf)
	val := normDevice + "|" + WauleFlowDesktopClientID
	if err := cache.SaveChallenge(ctx, nonce, val, WauleFlowChallengeTTL); err != nil {
		return "", 0, 0, ErrServiceUnavailable
	}
	return nonce, int(WauleFlowChallengeTTL.Seconds()), time.Now().Unix(), nil
}

// VerifyAndConsumeClientAuthRequest 校验客户端动态签名并原子消费一次性 nonce。
func VerifyAndConsumeClientAuthRequest(
	ctx context.Context,
	cache ClientAttestationCache,
	minVersion string,
	method string,
	path string,
	rawBody []byte,
	clientID string,
	version string,
	keyID string,
	deviceID string,
	ts string,
	nonce string,
	sig string,
) (*VerifiedClientIdentity, error) {
	if strings.TrimSpace(clientID) != WauleFlowDesktopClientID {
		return nil, ErrClientAuthInvalid
	}
	normDevice, ok := NormalizeRegistrationDeviceID(deviceID)
	if !ok {
		return nil, ErrClientAuthInvalid
	}
	version = strings.TrimSpace(version)
	if version == "" || len(version) > 64 {
		return nil, ErrClientAuthInvalid
	}
	if minVer := strings.TrimSpace(minVersion); minVer != "" && CompareSemver(version, minVer) < 0 {
		return nil, ErrClientVersionTooOld
	}

	tsSec, err := strconv.ParseInt(strings.TrimSpace(ts), 10, 64)
	if err != nil {
		return nil, ErrClientAuthInvalid
	}
	nowSec := time.Now().Unix()
	if diff := nowSec - tsSec; diff > WauleFlowSignatureMaxSkewSec || diff < -WauleFlowSignatureMaxSkewSec {
		return nil, ErrClientAuthInvalid
	}

	normNonce, ok := NormalizeRegistrationDeviceID(nonce)
	if !ok {
		return nil, ErrClientAuthInvalid
	}

	secret, ok := ResolveClientAttestationSecret(keyID)
	if !ok {
		return nil, ErrClientVersionTooOld
	}
	expectedSig := ComputeClientAttestationSignature(secret, method, path, strings.TrimSpace(ts), normNonce, normDevice, version, rawBody)
	providedSig := strings.ToLower(strings.TrimSpace(sig))
	if len(providedSig) != len(expectedSig) || !hmac.Equal([]byte(providedSig), []byte(expectedSig)) {
		return nil, ErrClientAuthInvalid
	}

	if cache == nil {
		return nil, ErrServiceUnavailable
	}
	stored, found, err := cache.ConsumeChallenge(ctx, normNonce)
	if err != nil {
		return nil, ErrServiceUnavailable
	}
	if !found {
		return nil, ErrClientAuthInvalid
	}
	expectedVal := normDevice + "|" + WauleFlowDesktopClientID
	if stored != expectedVal {
		return nil, ErrClientAuthInvalid
	}

	return &VerifiedClientIdentity{
		ClientID:      WauleFlowDesktopClientID,
		ClientVersion: version,
		DeviceID:      normDevice,
		KeyID:         strings.TrimSpace(keyID),
	}, nil
}

// CheckAndRecordDeviceVerifyCodeQuota 使用 24h 滑动窗口统计并限制同设备注册验证码发送次数。
// limit <= 0 时不限制；存储故障时 fail-close，防止绕过发信限流。
func CheckAndRecordDeviceVerifyCodeQuota(ctx context.Context, cache ClientAttestationCache, deviceID string, limit int) error {
	if limit <= 0 || strings.TrimSpace(deviceID) == "" {
		return nil
	}
	if cache == nil {
		return nil
	}
	allowed, err := cache.AllowDeviceVerifyCode(ctx, deviceID, limit)
	if err != nil {
		return ErrServiceUnavailable
	}
	if !allowed {
		return ErrDeviceVerifyCodeDailyLimit
	}
	return nil
}

// RegistrationDeviceRepository 设备注册配额与审计仓储（由 userRepository 可选实现）。
type RegistrationDeviceRepository interface {
	CountRecentRegistrationsByDevice(ctx context.Context, deviceID string, since time.Time) (int, error)
	CountTotalRegistrationsByDevice(ctx context.Context, deviceID string) (int, error)
	RecordRegistrationDevice(ctx context.Context, deviceID string, userID int64, email, clientVersion string, grantedBonus bool) error
	LockRegistrationDeviceInTx(ctx context.Context, deviceID string) (func(), error)
}
