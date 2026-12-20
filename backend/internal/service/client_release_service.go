package service

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyunoss"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
)

const (
	SettingKeyClientReleaseOSSConfig = "client_release_oss_config"
	SettingKeyClientReleaseCatalog   = "client_release_catalog"

	ClientTargetWinX64     = "win-x64"
	ClientTargetMacOSArm64 = "macos-arm64"

	clientReleaseIdentifier            = "com.wauleflow.desktop"
	clientReleaseChannel               = "stable"
	defaultClientReleaseObjectPrefix   = "client-releases"
	defaultClientReleasePutExpirySec   = 1800
	defaultClientReleaseGetExpirySec   = 3600
	defaultClientReleaseMultipartBytes = int64(16 * 1024 * 1024)       // 16 MB
	clientReleasePartBytes             = int64(4 * 1024 * 1024)        // 4 MB（抗弱网与反代限制，兼顾中继低内存）
	maxClientReleaseRelayPartBytes     = int64(32 * 1024 * 1024)       // 32 MB 单片硬上限
	maxClientReleaseSinglePutBytes     = int64(5 * 1024 * 1024 * 1024) // 5 GB（阿里云 OSS 单次 PutObject 上限）
	clientReleaseSessionTTL            = 2 * time.Hour

	defaultClientReleaseUploadTimeout      = defaultPutOutputTimeout      // 180s
	defaultClientReleaseUploadMaxRetries   = defaultPutOutputMaxRetries   // 初次 + 3 次重试 = 共 4 次尝试
	defaultClientReleaseUploadRetryBackoff = defaultPutOutputRetryBackoff // 1s 指数退避基数
)

var (
	clientReleaseVersionRegex  = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	clientReleaseHashRegex     = regexp.MustCompile(`^[a-zA-Z0-9]{1,64}$`)
	clientReleaseFileNameRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,199}$`)

	ErrClientReleaseOSSNotConfigured = infraerrors.ServiceUnavailable("CLIENT_RELEASE_OSS_NOT_CONFIGURED", "client release OSS storage is not configured or disabled")
	ErrClientReleaseInvalidRequest   = infraerrors.BadRequest("CLIENT_RELEASE_INVALID_REQUEST", "invalid client release request")
	ErrClientReleaseNotFound         = infraerrors.NotFound("CLIENT_RELEASE_NOT_FOUND", "client release or artifact not found")
	ErrClientReleaseSessionNotFound  = infraerrors.NotFound("CLIENT_RELEASE_UPLOAD_SESSION_NOT_FOUND", "client release upload session not found")
	ErrClientReleaseSessionExpired   = infraerrors.BadRequest("CLIENT_RELEASE_UPLOAD_SESSION_EXPIRED", "client release upload session has expired")
)

func clientReleaseBadRequest(msg string) error {
	return infraerrors.BadRequest(ErrClientReleaseInvalidRequest.Reason, msg)
}

func clientReleaseNotFound(msg string) error {
	return infraerrors.NotFound(ErrClientReleaseNotFound.Reason, msg)
}

func clientReleaseObjectMissing(msg string) error {
	return infraerrors.BadRequest(ErrOSSObjectNotUploaded.Reason, msg)
}

type clientTargetSpec struct {
	Target   string
	Platform string
	Arch     string
	Prefix   string
}

var supportedClientTargets = map[string]clientTargetSpec{
	ClientTargetWinX64: {
		Target:   ClientTargetWinX64,
		Platform: "win",
		Arch:     "x64",
		Prefix:   "stable-win-x64",
	},
	ClientTargetMacOSArm64: {
		Target:   ClientTargetMacOSArm64,
		Platform: "macos",
		Arch:     "arm64",
		Prefix:   "stable-macos-arm64",
	},
}

// storedClientReleaseOSSConfig 独立持久化于 settings.client_release_oss_config，绝不复用素材存储 Bucket。
type storedClientReleaseOSSConfig struct {
	Enabled                   bool   `json:"enabled"`
	Region                    string `json:"region"`
	Bucket                    string `json:"bucket"`
	AccessKeyID               string `json:"access_key_id"`
	AccessKeySecretEncrypted  string `json:"access_key_secret_encrypted,omitempty"`
	AccessKeySecretMasked     string `json:"access_key_secret_masked,omitempty"`
	Endpoint                  string `json:"endpoint"`
	InternalEndpoint          string `json:"internal_endpoint"`
	AccelerateEndpoint        string `json:"accelerate_endpoint"`
	UplinkAccelerateEnabled   bool   `json:"uplink_accelerate_enabled"`
	DownlinkAccelerateEnabled bool   `json:"downlink_accelerate_enabled"`
	ObjectPrefix              string `json:"object_prefix"`
	PublicBaseURL             string `json:"public_base_url"`
	PresignPutExpirySeconds   int    `json:"presign_put_expiry_seconds"`
	PresignGetExpirySeconds   int    `json:"presign_get_expiry_seconds"`
	MultipartThresholdBytes   int64  `json:"multipart_threshold_bytes"`
}

// ClientReleaseOSSAdminConfigView 管理端脱敏 OSS 配置视图。
type ClientReleaseOSSAdminConfigView struct {
	Enabled                   bool   `json:"enabled"`
	Region                    string `json:"region"`
	Bucket                    string `json:"bucket"`
	AccessKeyID               string `json:"access_key_id"`
	SecretConfigured          bool   `json:"secret_configured"`
	MaskedAccessKeySecret     string `json:"masked_access_key_secret,omitempty"`
	Endpoint                  string `json:"endpoint"`
	InternalEndpoint          string `json:"internal_endpoint"`
	AccelerateEndpoint        string `json:"accelerate_endpoint"`
	UplinkAccelerateEnabled   bool   `json:"uplink_accelerate_enabled"`
	DownlinkAccelerateEnabled bool   `json:"downlink_accelerate_enabled"`
	ObjectPrefix              string `json:"object_prefix"`
	PublicBaseURL             string `json:"public_base_url"`
	PresignPutExpirySeconds   int    `json:"presign_put_expiry_seconds"`
	PresignGetExpirySeconds   int    `json:"presign_get_expiry_seconds"`
	MultipartThresholdBytes   int64  `json:"multipart_threshold_bytes"`
}

// UpdateClientReleaseOSSConfigInput 保存/测试客户端专用 OSS 配置请求。
type UpdateClientReleaseOSSConfigInput struct {
	Enabled                   bool   `json:"enabled"`
	Region                    string `json:"region"`
	Bucket                    string `json:"bucket"`
	AccessKeyID               string `json:"access_key_id"`
	AccessKeySecret           string `json:"access_key_secret"`
	Endpoint                  string `json:"endpoint"`
	InternalEndpoint          string `json:"internal_endpoint"`
	AccelerateEndpoint        string `json:"accelerate_endpoint"`
	UplinkAccelerateEnabled   bool   `json:"uplink_accelerate_enabled"`
	DownlinkAccelerateEnabled bool   `json:"downlink_accelerate_enabled"`
	ObjectPrefix              string `json:"object_prefix"`
	PublicBaseURL             string `json:"public_base_url"`
	PresignPutExpirySeconds   int    `json:"presign_put_expiry_seconds"`
	PresignGetExpirySeconds   int    `json:"presign_get_expiry_seconds"`
	MultipartThresholdBytes   int64  `json:"multipart_threshold_bytes"`
}

// ClientReleaseAsset 描述一个已落盘到客户端专用 OSS Bucket 的安装包或升级产物。
type ClientReleaseAsset struct {
	Filename  string `json:"filename"`
	ObjectKey string `json:"object_key"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	Kind      string `json:"kind,omitempty"` // "dmg" | "pkg" | "exe" | "archive" | "patch"
}

// ClientReleaseUpdaterBundle 描述应用内热升级所需的全量归档、校验清单与增量补丁。
type ClientReleaseUpdaterBundle struct {
	Archive      ClientReleaseAsset   `json:"archive"`
	ChecksumJSON string               `json:"checksum_json,omitempty"`
	UpdateJSON   string               `json:"update_json"`
	Patches      []ClientReleaseAsset `json:"patches,omitempty"`
}

// ClientReleaseRecord 描述单个已发布的客户端版本（只增不删，历史版本与 OSS 对象完整保留）。
type ClientReleaseRecord struct {
	ID           string                      `json:"id"`
	Target       string                      `json:"target"`
	Platform     string                      `json:"platform"`
	Arch         string                      `json:"arch"`
	Channel      string                      `json:"channel"`
	Version      string                      `json:"version"`
	Hash         string                      `json:"hash,omitempty"`
	ReleaseNotes string                      `json:"release_notes,omitempty"`
	Installer    *ClientReleaseAsset         `json:"installer,omitempty"`
	Updater      *ClientReleaseUpdaterBundle `json:"updater,omitempty"`
	PublishedAt  time.Time                   `json:"published_at"`
}

// ClientTargetCatalog 描述单个目标平台的分发开关、当前生效版本及历史版本列表。
type ClientTargetCatalog struct {
	Target          string                `json:"target"`
	Platform        string                `json:"platform"`
	Arch            string                `json:"arch"`
	DownloadEnabled bool                  `json:"download_enabled"`
	UpdateEnabled   bool                  `json:"update_enabled"`
	ActiveReleaseID string                `json:"active_release_id"`
	Releases        []ClientReleaseRecord `json:"releases"`
}

// ClientReleaseCatalog 持久化于 settings.client_release_catalog。
type ClientReleaseCatalog struct {
	Targets map[string]*ClientTargetCatalog `json:"targets"`
}

// ClientReleaseAdminOverview 管理端版本总览响应。
type ClientReleaseAdminOverview struct {
	OSSEnabled   bool                            `json:"oss_enabled"`
	OSSBucket    string                          `json:"oss_bucket"`
	ObjectPrefix string                          `json:"object_prefix"`
	Targets      map[string]*ClientTargetCatalog `json:"targets"`
}

// InitClientReleaseUploadInput 初始化客户端安装包/升级包上传会话。
type InitClientReleaseUploadInput struct {
	Target     string `json:"target"`
	Version    string `json:"version"`
	Filename   string `json:"filename"`
	MimeType   string `json:"mime_type"`
	SizeBytes  int64  `json:"size_bytes"`
	SHA256     string `json:"sha256"`
	PreferMode string `json:"prefer_mode,omitempty"` // "" | "single" | "multipart"
}

// InitClientReleaseUploadResponse 返回直传预签名信息与网关分片中继会话 ID。
type InitClientReleaseUploadResponse struct {
	SessionID   string                `json:"session_id"`
	ObjectKey   string                `json:"object_key"`
	Filename    string                `json:"filename"`
	UploadMode  string                `json:"upload_mode"` // "single" | "multipart"
	PutURL      string                `json:"put_url,omitempty"`
	Headers     map[string]string     `json:"headers,omitempty"`
	UploadID    string                `json:"upload_id,omitempty"`
	PartSize    int64                 `json:"part_size,omitempty"`
	PartCount   int                   `json:"part_count"`
	PartURLs    []UploadPartSignature `json:"part_urls,omitempty"`
	ExpiresAt   time.Time             `json:"expires_at"`
	Accelerated bool                  `json:"accelerated"`
}

// CompleteClientReleaseUploadInput 完成上传并核验对象大小。
type CompleteClientReleaseUploadInput struct {
	ETag  string                    `json:"etag"`
	Parts []aliyunoss.CompletedPart `json:"parts"`
}

// CompleteClientReleaseUploadResponse 上传完成核验响应。
type CompleteClientReleaseUploadResponse struct {
	ObjectKey string `json:"object_key"`
	Filename  string `json:"filename"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	Status    string `json:"status"`
}

// PublishClientReleaseUpdaterInput 提交升级包产物输入。
type PublishClientReleaseUpdaterInput struct {
	Archive      ClientReleaseAsset   `json:"archive"`
	ChecksumJSON string               `json:"checksum_json"`
	UpdateJSON   string               `json:"update_json"`
	Patches      []ClientReleaseAsset `json:"patches"`
}

// PublishClientReleaseInput 发布新客户端版本请求。
type PublishClientReleaseInput struct {
	Target       string                            `json:"target"`
	Version      string                            `json:"version"`
	Hash         string                            `json:"hash"`
	ReleaseNotes string                            `json:"release_notes"`
	SetActive    *bool                             `json:"set_active"`
	Installer    *ClientReleaseAsset               `json:"installer"`
	Updater      *PublishClientReleaseUpdaterInput `json:"updater"`
}

// PublicClientReleaseTarget 公开下载页单平台最新可下载版本信息。
type PublicClientReleaseTarget struct {
	Target       string     `json:"target"`
	Platform     string     `json:"platform"`
	Arch         string     `json:"arch"`
	Available    bool       `json:"available"`
	Version      string     `json:"version,omitempty"`
	Hash         string     `json:"hash,omitempty"`
	Filename     string     `json:"filename,omitempty"`
	Kind         string     `json:"kind,omitempty"`
	SizeBytes    int64      `json:"size_bytes,omitempty"`
	SHA256       string     `json:"sha256,omitempty"`
	ReleaseNotes string     `json:"release_notes,omitempty"`
	PublishedAt  *time.Time `json:"published_at,omitempty"`
	DownloadURL  string     `json:"download_url,omitempty"`
	HasUpdater   bool       `json:"has_updater"`
}

// PublicClientReleasesResponse GET /api/v1/client-releases/latest 响应。
type PublicClientReleasesResponse struct {
	MacOSArm64 PublicClientReleaseTarget `json:"macos_arm64"`
	WinX64     PublicClientReleaseTarget `json:"win_x64"`
}

// ClientUpdateFileResolution 描述 /api/v1/client-releases/updates/:filename 的解析结果。
type ClientUpdateFileResolution struct {
	ContentType string
	InlineBody  []byte
	RedirectURL string
}

type clientReleaseUploadSession struct {
	SessionID   string
	Target      string
	Version     string
	Filename    string
	MimeType    string
	ObjectKey   string
	SizeBytes   int64
	SHA256      string
	UploadMode  string
	OSSUploadID string
	PartSize    int64
	PartCount   int
	Completed   bool
	ExpiresAt   time.Time
}

// ClientReleaseService 管理客户端下载与热升级分发（使用独立 OSS Bucket 配置，绝不复用素材存储 Bucket）。
type ClientReleaseService struct {
	settingRepo         SettingRepository
	encryptor           SecretEncryptor
	httpClient          *http.Client
	customHTTPClientSet bool
	uploadRetryBackoff  time.Duration

	mu           sync.RWMutex
	cachedCfg    *aliyunoss.Config
	cachedClient *aliyunoss.Client
	cachedStored *storedClientReleaseOSSConfig
	cachedCat    *ClientReleaseCatalog

	sessionMu      sync.Mutex
	uploadSessions map[string]*clientReleaseUploadSession
}

func NewClientReleaseService(
	settingRepo SettingRepository,
	encryptor SecretEncryptor,
) *ClientReleaseService {
	return &ClientReleaseService{
		settingRepo:        settingRepo,
		encryptor:          encryptor,
		httpClient:         &http.Client{Timeout: 60 * time.Second},
		uploadRetryBackoff: defaultClientReleaseUploadRetryBackoff,
		uploadSessions:     make(map[string]*clientReleaseUploadSession),
	}
}

func (s *ClientReleaseService) SetHTTPClient(client *http.Client) {
	if client == nil {
		return
	}
	s.mu.Lock()
	s.httpClient = client
	s.customHTTPClientSet = true
	s.cachedClient = nil
	s.mu.Unlock()
}

// SetUploadRetryBackoff 允许单元测试缩短客户端发版 OSS 上传重试退避间隔。
func (s *ClientReleaseService) SetUploadRetryBackoff(backoff time.Duration) {
	s.mu.Lock()
	s.uploadRetryBackoff = backoff
	s.mu.Unlock()
}

func (s *ClientReleaseService) buildUploadHTTPClient() *http.Client {
	s.mu.RLock()
	base := s.httpClient
	customSet := s.customHTTPClientSet
	s.mu.RUnlock()

	timeout := defaultClientReleaseUploadTimeout
	var transport http.RoundTripper
	var checkRedirect func(req *http.Request, via []*http.Request) error
	if base != nil {
		transport = base.Transport
		checkRedirect = base.CheckRedirect
		// 若测试显式注入了带特定超时的自定义客户端，尊重其超时以便测试超时重试；生产默认放宽至 180s
		if customSet && base.Timeout > 0 {
			timeout = base.Timeout
		}
	}
	return &http.Client{
		Transport:     transport,
		CheckRedirect: checkRedirect,
		Timeout:       timeout,
	}
}

func (s *ClientReleaseService) InvalidateCache() {
	s.mu.Lock()
	s.cachedCfg = nil
	s.cachedClient = nil
	s.cachedStored = nil
	s.cachedCat = nil
	s.mu.Unlock()
}

func defaultStoredClientReleaseOSSConfig() storedClientReleaseOSSConfig {
	return storedClientReleaseOSSConfig{
		Enabled:                   false,
		AccelerateEndpoint:        "oss-accelerate.aliyuncs.com",
		UplinkAccelerateEnabled:   false,
		DownlinkAccelerateEnabled: false,
		ObjectPrefix:              defaultClientReleaseObjectPrefix,
		PresignPutExpirySeconds:   defaultClientReleasePutExpirySec,
		PresignGetExpirySeconds:   defaultClientReleaseGetExpirySec,
		MultipartThresholdBytes:   defaultClientReleaseMultipartBytes,
	}
}

func normalizeClientReleaseObjectPrefix(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.ReplaceAll(trimmed, "\\", "/")
	parts := strings.Split(trimmed, "/")
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		p := strings.TrimSpace(part)
		if p == "" || p == "." || p == ".." {
			continue
		}
		clean = append(clean, p)
	}
	if len(clean) == 0 {
		return defaultClientReleaseObjectPrefix
	}
	return strings.Join(clean, "/")
}

func normalizeClientReleaseOSSConfig(cfg storedClientReleaseOSSConfig) storedClientReleaseOSSConfig {
	cfg.Region = strings.TrimSpace(cfg.Region)
	cfg.Bucket = strings.TrimSpace(cfg.Bucket)
	cfg.AccessKeyID = strings.TrimSpace(cfg.AccessKeyID)
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	cfg.InternalEndpoint = strings.TrimSpace(cfg.InternalEndpoint)
	cfg.AccelerateEndpoint = strings.TrimSpace(cfg.AccelerateEndpoint)
	if cfg.AccelerateEndpoint == "" {
		cfg.AccelerateEndpoint = "oss-accelerate.aliyuncs.com"
	}
	cfg.ObjectPrefix = normalizeClientReleaseObjectPrefix(cfg.ObjectPrefix)
	cfg.PublicBaseURL = strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/")
	if cfg.PresignPutExpirySeconds <= 0 {
		cfg.PresignPutExpirySeconds = defaultClientReleasePutExpirySec
	}
	if cfg.PresignGetExpirySeconds <= 0 {
		cfg.PresignGetExpirySeconds = defaultClientReleaseGetExpirySec
	}
	if cfg.MultipartThresholdBytes <= 0 {
		cfg.MultipartThresholdBytes = defaultClientReleaseMultipartBytes
	}
	if cfg.MultipartThresholdBytes < clientReleasePartBytes {
		cfg.MultipartThresholdBytes = clientReleasePartBytes
	}
	return cfg
}

func maskClientReleaseSecret(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) <= 8 {
		return "****"
	}
	return trimmed[:4] + "****" + trimmed[len(trimmed)-4:]
}

func (s *ClientReleaseService) loadStoredOSSConfig(ctx context.Context) (storedClientReleaseOSSConfig, error) {
	s.mu.RLock()
	if s.cachedStored != nil {
		cp := *s.cachedStored
		s.mu.RUnlock()
		return cp, nil
	}
	s.mu.RUnlock()

	if s.settingRepo == nil {
		return defaultStoredClientReleaseOSSConfig(), nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyClientReleaseOSSConfig)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return defaultStoredClientReleaseOSSConfig(), nil
		}
		return storedClientReleaseOSSConfig{}, err
	}
	if strings.TrimSpace(raw) == "" {
		return defaultStoredClientReleaseOSSConfig(), nil
	}
	var parsed storedClientReleaseOSSConfig
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return defaultStoredClientReleaseOSSConfig(), nil
	}
	parsed = normalizeClientReleaseOSSConfig(parsed)

	s.mu.Lock()
	s.cachedStored = &parsed
	s.mu.Unlock()
	return parsed, nil
}

func (s *ClientReleaseService) toOSSAdminView(cfg storedClientReleaseOSSConfig) *ClientReleaseOSSAdminConfigView {
	return &ClientReleaseOSSAdminConfigView{
		Enabled:                   cfg.Enabled,
		Region:                    cfg.Region,
		Bucket:                    cfg.Bucket,
		AccessKeyID:               cfg.AccessKeyID,
		SecretConfigured:          strings.TrimSpace(cfg.AccessKeySecretEncrypted) != "",
		MaskedAccessKeySecret:     cfg.AccessKeySecretMasked,
		Endpoint:                  cfg.Endpoint,
		InternalEndpoint:          cfg.InternalEndpoint,
		AccelerateEndpoint:        cfg.AccelerateEndpoint,
		UplinkAccelerateEnabled:   cfg.UplinkAccelerateEnabled,
		DownlinkAccelerateEnabled: cfg.DownlinkAccelerateEnabled,
		ObjectPrefix:              cfg.ObjectPrefix,
		PublicBaseURL:             cfg.PublicBaseURL,
		PresignPutExpirySeconds:   cfg.PresignPutExpirySeconds,
		PresignGetExpirySeconds:   cfg.PresignGetExpirySeconds,
		MultipartThresholdBytes:   cfg.MultipartThresholdBytes,
	}
}

func (s *ClientReleaseService) decryptSecret(encrypted string) (string, error) {
	enc := strings.TrimSpace(encrypted)
	if enc == "" {
		return "", nil
	}
	if s.encryptor == nil {
		return "", errors.New("secret encryptor is not initialized")
	}
	return s.encryptor.Decrypt(enc)
}

func clientReleaseSecretDecryptError(cause error) error {
	return infraerrors.InternalServer(
		"CLIENT_RELEASE_OSS_SECRET_DECRYPT_FAILED",
		"客户端专用 OSS 密钥解密失败，请重新保存 AccessKey Secret 并确认已固定 TOTP_ENCRYPTION_KEY",
	).WithCause(cause)
}

func (s *ClientReleaseService) resolveOSSRuntime(ctx context.Context) (storedClientReleaseOSSConfig, *aliyunoss.Config, *aliyunoss.Client, error) {
	s.mu.RLock()
	if s.cachedStored != nil && s.cachedCfg != nil && s.cachedClient != nil && s.cachedStored.Enabled {
		storedCopy := *s.cachedStored
		cfgCopy := *s.cachedCfg
		client := s.cachedClient
		s.mu.RUnlock()
		return storedCopy, &cfgCopy, client, nil
	}
	s.mu.RUnlock()

	stored, err := s.loadStoredOSSConfig(ctx)
	if err != nil {
		return storedClientReleaseOSSConfig{}, nil, nil, err
	}
	if !stored.Enabled {
		return stored, nil, nil, ErrClientReleaseOSSNotConfigured
	}
	secret, err := s.decryptSecret(stored.AccessKeySecretEncrypted)
	if err != nil {
		return stored, nil, nil, clientReleaseSecretDecryptError(err)
	}
	runtimeCfg := aliyunoss.Config{
		Enabled:                   stored.Enabled,
		Region:                    stored.Region,
		Bucket:                    stored.Bucket,
		AccessKeyID:               stored.AccessKeyID,
		AccessKeySecret:           secret,
		Endpoint:                  stored.Endpoint,
		InternalEndpoint:          stored.InternalEndpoint,
		AccelerateEndpoint:        stored.AccelerateEndpoint,
		UplinkAccelerateEnabled:   stored.UplinkAccelerateEnabled,
		DownlinkAccelerateEnabled: stored.DownlinkAccelerateEnabled,
		PresignPutExpirySeconds:   stored.PresignPutExpirySeconds,
		PresignGetExpirySeconds:   stored.PresignGetExpirySeconds,
		MultipartThresholdBytes:   stored.MultipartThresholdBytes,
	}
	s.mu.RLock()
	httpClient := s.httpClient
	s.mu.RUnlock()

	client, err := aliyunoss.NewClient(runtimeCfg, httpClient)
	if err != nil {
		return stored, nil, nil, ErrClientReleaseOSSNotConfigured.WithCause(err)
	}

	s.mu.Lock()
	cfgCopy := runtimeCfg
	s.cachedCfg = &cfgCopy
	s.cachedClient = client
	storedCopy := stored
	s.cachedStored = &storedCopy
	s.mu.Unlock()
	return stored, &runtimeCfg, client, nil
}

type ossErrorSummaryXML struct {
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

func sanitizeOSSEndpointHost(endpoint string) string {
	raw := strings.TrimSpace(endpoint)
	if raw == "" {
		return "unknown"
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Host != "" {
		return parsed.Host
	}
	if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
		raw = raw[:idx]
	}
	return strings.TrimRight(raw, "/")
}

func isClientReleaseTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func isRetryableClientReleaseOSSError(err error) bool {
	if err == nil {
		return false
	}
	var statusErr *aliyunoss.OSSStatusError
	if errors.As(err, &statusErr) {
		// 401/403 及其他确定性 4xx 不重试；408/429/5xx 可重试
		return statusErr.StatusCode == http.StatusRequestTimeout ||
			statusErr.StatusCode == http.StatusTooManyRequests ||
			statusErr.StatusCode >= http.StatusInternalServerError
	}
	return true
}

func sanitizeClientReleaseErrorText(raw string) string {
	clean := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if clean == "" {
		return ""
	}
	lower := strings.ToLower(clean)
	for _, sensitive := range []string{"accesskey", "credential=", "signature=", "x-oss-signature", "authorization"} {
		if strings.Contains(lower, sensitive) {
			return "请检查独立 OSS 凭据、权限与网络配置"
		}
	}
	runes := []rune(clean)
	if len(runes) > 160 {
		return string(runes[:160]) + "..."
	}
	return clean
}

func summarizeClientReleaseOSSBody(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return "上游未返回详细说明"
	}
	var parsed ossErrorSummaryXML
	if err := xml.Unmarshal([]byte(trimmed), &parsed); err == nil && (strings.TrimSpace(parsed.Code) != "" || strings.TrimSpace(parsed.Message) != "") {
		parts := make([]string, 0, 2)
		if code := strings.TrimSpace(parsed.Code); code != "" {
			parts = append(parts, code)
		}
		if msg := strings.TrimSpace(parsed.Message); msg != "" {
			parts = append(parts, msg)
		}
		if summary := sanitizeClientReleaseErrorText(strings.Join(parts, ": ")); summary != "" {
			return summary
		}
	}
	if summary := sanitizeClientReleaseErrorText(trimmed); summary != "" {
		return summary
	}
	return "上游返回异常响应"
}

func summarizeClientReleaseNetworkError(err error) string {
	if err == nil {
		return "未知网络错误"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		if summary := sanitizeClientReleaseErrorText(urlErr.Err.Error()); summary != "" {
			return summary
		}
	}
	if summary := sanitizeClientReleaseErrorText(err.Error()); summary != "" {
		return summary
	}
	return "网络请求异常"
}

func wrapClientReleaseOSSError(stageLabel, endpoint string, err error) error {
	if err == nil {
		return nil
	}
	host := sanitizeOSSEndpointHost(endpoint)
	if isClientReleaseTimeoutError(err) {
		return infraerrors.New(
			http.StatusGatewayTimeout,
			"CLIENT_RELEASE_OSS_TIMEOUT",
			fmt.Sprintf("独立 OSS %s 超时（目标端点：%s），请检查服务器到 OSS 的网络链路或在独立 OSS 配置中开启上行传输加速后重试", stageLabel, host),
		).WithCause(err)
	}
	var statusErr *aliyunoss.OSSStatusError
	if errors.As(err, &statusErr) {
		summary := summarizeClientReleaseOSSBody(statusErr.Body)
		return infraerrors.New(
			http.StatusBadGateway,
			"CLIENT_RELEASE_OSS_UPLOAD_FAILED",
			fmt.Sprintf("独立 OSS %s 失败（目标端点：%s，HTTP %d：%s）", stageLabel, host, statusErr.StatusCode, summary),
		).WithCause(err)
	}
	return infraerrors.New(
		http.StatusBadGateway,
		"CLIENT_RELEASE_OSS_UPLOAD_FAILED",
		fmt.Sprintf("独立 OSS %s 失败（目标端点：%s）：%s", stageLabel, host, summarizeClientReleaseNetworkError(err)),
	).WithCause(err)
}

func runClientReleaseOSSWithRetry[T any](
	ctx context.Context,
	s *ClientReleaseService,
	runtimeCfg *aliyunoss.Config,
	client *aliyunoss.Client,
	stageLabel string,
	fn func(endpoint string, uploadClient *http.Client, attempt int) (T, error),
) (T, error) {
	var zero T
	uploadClient := s.buildUploadHTTPClient()
	primaryEP, fallbackEP := resolvePutOutputEndpoints(runtimeCfg, client)

	s.mu.RLock()
	baseBackoff := s.uploadRetryBackoff
	s.mu.RUnlock()
	if baseBackoff < 0 {
		baseBackoff = defaultClientReleaseUploadRetryBackoff
	}

	var lastErr error
	lastEP := primaryEP
	for attempt := 0; attempt <= defaultClientReleaseUploadMaxRetries; attempt++ {
		if attempt > 0 {
			wait := baseBackoff * time.Duration(1<<(attempt-1))
			if wait > 0 {
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					if lastErr != nil {
						return zero, wrapClientReleaseOSSError(stageLabel, lastEP, lastErr)
					}
					return zero, wrapClientReleaseOSSError(stageLabel, lastEP, ctx.Err())
				case <-timer.C:
				}
			}
		}

		targetEP := primaryEP
		// 若优先通道前几次均失败且配置了回退端点，最后一次尝试切换双通道兜底
		if attempt == defaultClientReleaseUploadMaxRetries && fallbackEP != "" {
			targetEP = fallbackEP
		}
		lastEP = targetEP

		res, err := fn(targetEP, uploadClient, attempt)
		if err == nil {
			return res, nil
		}
		lastErr = err

		if !isRetryableClientReleaseOSSError(err) || ctx.Err() != nil {
			return zero, wrapClientReleaseOSSError(stageLabel, targetEP, err)
		}
		if attempt < defaultClientReleaseUploadMaxRetries {
			logger.LegacyPrintf("service.client_release", "[client-release-oss] %s attempt %d/%d failed (endpoint=%s): %v; retrying",
				stageLabel, attempt+1, defaultClientReleaseUploadMaxRetries+1, sanitizeOSSEndpointHost(targetEP), err)
		}
	}
	return zero, wrapClientReleaseOSSError(stageLabel, lastEP, lastErr)
}

// GetOSSAdminConfig 读取客户端专用 OSS 脱敏配置。
func (s *ClientReleaseService) GetOSSAdminConfig(ctx context.Context) (*ClientReleaseOSSAdminConfigView, error) {
	stored, err := s.loadStoredOSSConfig(ctx)
	if err != nil {
		return nil, err
	}
	return s.toOSSAdminView(stored), nil
}

// UpdateOSSAdminConfig 保存客户端专用 OSS 配置（独立设置键，不与素材存储 Bucket 耦合）。
func (s *ClientReleaseService) UpdateOSSAdminConfig(ctx context.Context, input UpdateClientReleaseOSSConfigInput) (*ClientReleaseOSSAdminConfigView, error) {
	if s.settingRepo == nil {
		return nil, errors.New("setting repository is not configured")
	}
	if input.PublicBaseURL != "" {
		parsed, err := url.Parse(strings.TrimSpace(input.PublicBaseURL))
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, clientReleaseBadRequest("public_base_url must be a valid http(s) URL")
		}
	}

	existing, err := s.loadStoredOSSConfig(ctx)
	if err != nil {
		return nil, err
	}

	next := storedClientReleaseOSSConfig{
		Enabled:                   input.Enabled,
		Region:                    input.Region,
		Bucket:                    input.Bucket,
		AccessKeyID:               input.AccessKeyID,
		AccessKeySecretEncrypted:  existing.AccessKeySecretEncrypted,
		AccessKeySecretMasked:     existing.AccessKeySecretMasked,
		Endpoint:                  input.Endpoint,
		InternalEndpoint:          input.InternalEndpoint,
		AccelerateEndpoint:        input.AccelerateEndpoint,
		UplinkAccelerateEnabled:   input.UplinkAccelerateEnabled,
		DownlinkAccelerateEnabled: input.DownlinkAccelerateEnabled,
		ObjectPrefix:              input.ObjectPrefix,
		PublicBaseURL:             input.PublicBaseURL,
		PresignPutExpirySeconds:   input.PresignPutExpirySeconds,
		PresignGetExpirySeconds:   input.PresignGetExpirySeconds,
		MultipartThresholdBytes:   input.MultipartThresholdBytes,
	}

	plainSecret := strings.TrimSpace(input.AccessKeySecret)
	if plainSecret != "" {
		if s.encryptor == nil {
			return nil, errors.New("secret encryptor is not initialized")
		}
		encrypted, encErr := s.encryptor.Encrypt(plainSecret)
		if encErr != nil {
			return nil, fmt.Errorf("encrypt client release oss secret: %w", encErr)
		}
		next.AccessKeySecretEncrypted = encrypted
		next.AccessKeySecretMasked = maskClientReleaseSecret(plainSecret)
	}
	next = normalizeClientReleaseOSSConfig(next)

	if next.Enabled {
		secretToCheck := plainSecret
		if secretToCheck == "" {
			secretToCheck, err = s.decryptSecret(next.AccessKeySecretEncrypted)
			if err != nil {
				return nil, clientReleaseSecretDecryptError(err)
			}
		}
		if _, err := aliyunoss.NewClient(aliyunoss.Config{
			Enabled:                   true,
			Region:                    next.Region,
			Bucket:                    next.Bucket,
			AccessKeyID:               next.AccessKeyID,
			AccessKeySecret:           secretToCheck,
			Endpoint:                  next.Endpoint,
			InternalEndpoint:          next.InternalEndpoint,
			AccelerateEndpoint:        next.AccelerateEndpoint,
			UplinkAccelerateEnabled:   next.UplinkAccelerateEnabled,
			DownlinkAccelerateEnabled: next.DownlinkAccelerateEnabled,
		}, s.httpClient); err != nil {
			return nil, clientReleaseBadRequest(err.Error())
		}
	}

	raw, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	if err := s.settingRepo.Set(ctx, SettingKeyClientReleaseOSSConfig, string(raw)); err != nil {
		return nil, err
	}
	s.InvalidateCache()
	return s.toOSSAdminView(next), nil
}

// TestOSSAdminConfig 使用客户端专用 OSS 配置和对象前缀执行真实三通道连通性探测。
func (s *ClientReleaseService) TestOSSAdminConfig(ctx context.Context, input UpdateClientReleaseOSSConfigInput) (*aliyunoss.ThreeStageProbeResult, error) {
	existing, err := s.loadStoredOSSConfig(ctx)
	if err != nil {
		return nil, err
	}
	plainSecret := strings.TrimSpace(input.AccessKeySecret)
	if plainSecret == "" && existing.AccessKeySecretEncrypted != "" {
		plainSecret, err = s.decryptSecret(existing.AccessKeySecretEncrypted)
		if err != nil {
			return nil, clientReleaseSecretDecryptError(err)
		}
	}

	merged := normalizeClientReleaseOSSConfig(storedClientReleaseOSSConfig{
		Enabled:                   true,
		Region:                    clientReleaseFirstNonEmpty(input.Region, existing.Region),
		Bucket:                    clientReleaseFirstNonEmpty(input.Bucket, existing.Bucket),
		AccessKeyID:               clientReleaseFirstNonEmpty(input.AccessKeyID, existing.AccessKeyID),
		Endpoint:                  clientReleaseFirstNonEmpty(input.Endpoint, existing.Endpoint),
		InternalEndpoint:          clientReleaseFirstNonEmpty(input.InternalEndpoint, existing.InternalEndpoint),
		AccelerateEndpoint:        clientReleaseFirstNonEmpty(input.AccelerateEndpoint, existing.AccelerateEndpoint),
		UplinkAccelerateEnabled:   input.UplinkAccelerateEnabled,
		DownlinkAccelerateEnabled: input.DownlinkAccelerateEnabled,
		ObjectPrefix:              clientReleaseFirstNonEmpty(input.ObjectPrefix, existing.ObjectPrefix),
		PresignPutExpirySeconds:   input.PresignPutExpirySeconds,
		PresignGetExpirySeconds:   input.PresignGetExpirySeconds,
		MultipartThresholdBytes:   input.MultipartThresholdBytes,
	})

	s.mu.RLock()
	httpClient := s.httpClient
	s.mu.RUnlock()

	client, err := aliyunoss.NewClient(aliyunoss.Config{
		Enabled:                   true,
		Region:                    merged.Region,
		Bucket:                    merged.Bucket,
		AccessKeyID:               merged.AccessKeyID,
		AccessKeySecret:           plainSecret,
		Endpoint:                  merged.Endpoint,
		InternalEndpoint:          merged.InternalEndpoint,
		AccelerateEndpoint:        merged.AccelerateEndpoint,
		UplinkAccelerateEnabled:   merged.UplinkAccelerateEnabled,
		DownlinkAccelerateEnabled: merged.DownlinkAccelerateEnabled,
	}, httpClient)
	if err != nil {
		return nil, clientReleaseBadRequest(err.Error())
	}

	probePrefix := merged.ObjectPrefix + "/_probe"
	return client.ProbeThreeStagesWithPrefix(ctx, probePrefix), nil
}

func clientReleaseFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func defaultClientReleaseCatalog() *ClientReleaseCatalog {
	cat := &ClientReleaseCatalog{
		Targets: make(map[string]*ClientTargetCatalog, len(supportedClientTargets)),
	}
	for target, spec := range supportedClientTargets {
		cat.Targets[target] = &ClientTargetCatalog{
			Target:          spec.Target,
			Platform:        spec.Platform,
			Arch:            spec.Arch,
			DownloadEnabled: true,
			UpdateEnabled:   true,
			Releases:        []ClientReleaseRecord{},
		}
	}
	return cat
}

func cloneClientReleaseCatalog(src *ClientReleaseCatalog) *ClientReleaseCatalog {
	out := defaultClientReleaseCatalog()
	if src == nil || src.Targets == nil {
		return out
	}
	for target, spec := range supportedClientTargets {
		existing, ok := src.Targets[target]
		if !ok || existing == nil {
			continue
		}
		cp := &ClientTargetCatalog{
			Target:          spec.Target,
			Platform:        spec.Platform,
			Arch:            spec.Arch,
			DownloadEnabled: existing.DownloadEnabled,
			UpdateEnabled:   existing.UpdateEnabled,
			ActiveReleaseID: strings.TrimSpace(existing.ActiveReleaseID),
			Releases:        make([]ClientReleaseRecord, 0, len(existing.Releases)),
		}
		for _, rec := range existing.Releases {
			recCopy := rec
			if rec.Installer != nil {
				inst := *rec.Installer
				recCopy.Installer = &inst
			}
			if rec.Updater != nil {
				upd := *rec.Updater
				if len(rec.Updater.Patches) > 0 {
					upd.Patches = append([]ClientReleaseAsset(nil), rec.Updater.Patches...)
				}
				recCopy.Updater = &upd
			}
			cp.Releases = append(cp.Releases, recCopy)
		}
		out.Targets[target] = cp
	}
	return out
}

func (s *ClientReleaseService) loadCatalog(ctx context.Context) (*ClientReleaseCatalog, error) {
	s.mu.RLock()
	if s.cachedCat != nil {
		cp := cloneClientReleaseCatalog(s.cachedCat)
		s.mu.RUnlock()
		return cp, nil
	}
	s.mu.RUnlock()

	if s.settingRepo == nil {
		return defaultClientReleaseCatalog(), nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyClientReleaseCatalog)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return defaultClientReleaseCatalog(), nil
		}
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return defaultClientReleaseCatalog(), nil
	}
	var parsed ClientReleaseCatalog
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return defaultClientReleaseCatalog(), nil
	}
	normalized := cloneClientReleaseCatalog(&parsed)
	s.mu.Lock()
	s.cachedCat = cloneClientReleaseCatalog(normalized)
	s.mu.Unlock()
	return normalized, nil
}

func (s *ClientReleaseService) saveCatalog(ctx context.Context, cat *ClientReleaseCatalog) error {
	if s.settingRepo == nil {
		return errors.New("setting repository is not configured")
	}
	normalized := cloneClientReleaseCatalog(cat)
	raw, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	if err := s.settingRepo.Set(ctx, SettingKeyClientReleaseCatalog, string(raw)); err != nil {
		return err
	}
	s.mu.Lock()
	s.cachedCat = cloneClientReleaseCatalog(normalized)
	s.mu.Unlock()
	return nil
}

// GetAdminOverview 获取管理后台客户端分发总览（包含独立 OSS 状态与双平台版本列表）。
func (s *ClientReleaseService) GetAdminOverview(ctx context.Context) (*ClientReleaseAdminOverview, error) {
	ossCfg, err := s.loadStoredOSSConfig(ctx)
	if err != nil {
		return nil, err
	}
	cat, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	return &ClientReleaseAdminOverview{
		OSSEnabled:   ossCfg.Enabled,
		OSSBucket:    ossCfg.Bucket,
		ObjectPrefix: ossCfg.ObjectPrefix,
		Targets:      cat.Targets,
	}, nil
}

// InitUpload 为管理员上传安装包或升级包初始化客户端专用 OSS 上传会话。
func (s *ClientReleaseService) InitUpload(ctx context.Context, input InitClientReleaseUploadInput) (*InitClientReleaseUploadResponse, error) {
	spec, ok := supportedClientTargets[strings.TrimSpace(input.Target)]
	if !ok {
		return nil, clientReleaseBadRequest("target must be win-x64 or macos-arm64")
	}
	version := strings.TrimSpace(input.Version)
	if !clientReleaseVersionRegex.MatchString(version) {
		return nil, clientReleaseBadRequest("version must follow X.Y.Z format")
	}
	filename := strings.TrimSpace(input.Filename)
	if !clientReleaseFileNameRegex.MatchString(filename) {
		return nil, clientReleaseBadRequest("filename must be safe ASCII without path separators")
	}
	if input.SizeBytes <= 0 {
		return nil, clientReleaseBadRequest("size_bytes must be positive")
	}
	shaHex := strings.ToLower(strings.TrimSpace(input.SHA256))
	if !sha256HexRegex.MatchString(shaHex) {
		return nil, clientReleaseBadRequest("sha256 must be a 64-char hex string")
	}
	mimeType := strings.TrimSpace(input.MimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	preferMode := strings.ToLower(strings.TrimSpace(input.PreferMode))
	if preferMode != "" && preferMode != "single" && preferMode != "multipart" {
		return nil, clientReleaseBadRequest("prefer_mode must be single or multipart")
	}

	storedCfg, runtimeCfg, client, err := s.resolveOSSRuntime(ctx)
	if err != nil {
		return nil, err
	}

	sessionID := uuid.NewString()
	shortID := strings.ReplaceAll(sessionID, "-", "")[:12]
	objectKey := fmt.Sprintf("%s/%s/%s/%s/%s", storedCfg.ObjectPrefix, spec.Target, version, shortID, filename)
	putExpiry := time.Duration(storedCfg.PresignPutExpirySeconds) * time.Second
	if putExpiry < 5*time.Minute {
		putExpiry = 5 * time.Minute
	}
	now := time.Now().UTC()
	expiresAt := now.Add(clientReleaseSessionTTL)

	sess := &clientReleaseUploadSession{
		SessionID: sessionID,
		Target:    spec.Target,
		Version:   version,
		Filename:  filename,
		MimeType:  mimeType,
		ObjectKey: objectKey,
		SizeBytes: input.SizeBytes,
		SHA256:    shaHex,
		ExpiresAt: expiresAt,
	}

	resp := &InitClientReleaseUploadResponse{
		SessionID:   sessionID,
		ObjectKey:   objectKey,
		Filename:    filename,
		ExpiresAt:   expiresAt,
		Accelerated: storedCfg.UplinkAccelerateEnabled,
	}

	var useSingle bool
	switch preferMode {
	case "single":
		useSingle = input.SizeBytes <= maxClientReleaseSinglePutBytes
	case "multipart":
		useSingle = false
	default:
		useSingle = input.SizeBytes <= storedCfg.MultipartThresholdBytes
	}

	if useSingle {
		presigned, signErr := client.PresignPut(objectKey, mimeType, input.SizeBytes, putExpiry)
		if signErr != nil {
			return nil, wrapClientReleaseOSSError("签发直传地址", client.UplinkEndpoint(), signErr)
		}
		sess.UploadMode = "single"
		sess.PartSize = input.SizeBytes
		sess.PartCount = 1
		resp.UploadMode = "single"
		resp.PutURL = presigned.URL
		resp.Headers = presigned.Headers
		resp.PartSize = input.SizeBytes
		resp.PartCount = 1
	} else {
		partSize := clientReleasePartBytes
		minByMaxParts := int64(math.Ceil(float64(input.SizeBytes) / float64(maxMultipartParts)))
		if minByMaxParts > partSize {
			const align = int64(1024 * 1024)
			partSize = ((minByMaxParts + align - 1) / align) * align
		}
		partCount := int(math.Ceil(float64(input.SizeBytes) / float64(partSize)))
		uploadID, initErr := runClientReleaseOSSWithRetry(ctx, s, runtimeCfg, client, "初始化分片上传", func(endpoint string, uploadClient *http.Client, _ int) (string, error) {
			return client.InitiateMultipartUploadWithOptions(ctx, endpoint, objectKey, mimeType, uploadClient)
		})
		if initErr != nil {
			return nil, initErr
		}
		partURLs := make([]UploadPartSignature, 0, partCount)
		for partNo := 1; partNo <= partCount; partNo++ {
			remaining := input.SizeBytes - int64(partNo-1)*partSize
			curSize := partSize
			if remaining < curSize {
				curSize = remaining
			}
			partPresign, signErr := client.PresignUploadPart(objectKey, uploadID, partNo, curSize, putExpiry)
			if signErr != nil {
				return nil, wrapClientReleaseOSSError(fmt.Sprintf("签发第 %d 分片直传地址", partNo), client.UplinkEndpoint(), signErr)
			}
			partURLs = append(partURLs, UploadPartSignature{
				PartNumber: partNo,
				URL:        partPresign.URL,
				Headers:    partPresign.Headers,
			})
		}
		sess.UploadMode = "multipart"
		sess.OSSUploadID = uploadID
		sess.PartSize = partSize
		sess.PartCount = partCount
		resp.UploadMode = "multipart"
		resp.UploadID = uploadID
		resp.PartSize = partSize
		resp.PartCount = partCount
		resp.PartURLs = partURLs
	}

	s.sessionMu.Lock()
	for id, item := range s.uploadSessions {
		if now.After(item.ExpiresAt) {
			delete(s.uploadSessions, id)
		}
	}
	s.uploadSessions[sessionID] = sess
	s.sessionMu.Unlock()

	return resp, nil
}

// RelayUploadPart 允许管理后台在 Bucket 未配置浏览器 CORS 时经网关流式分片中继写入独立 OSS（单片 <= 32MB）。
func (s *ClientReleaseService) RelayUploadPart(ctx context.Context, sessionID string, partNumber int, body []byte) (string, error) {
	if len(body) == 0 || int64(len(body)) > maxClientReleaseRelayPartBytes {
		return "", clientReleaseBadRequest("upload part size must be between 1 byte and 32 MB; for larger files please switch to multipart relay")
	}
	sess, err := s.getActiveUploadSession(sessionID)
	if err != nil {
		return "", err
	}
	if partNumber < 1 || partNumber > sess.PartCount {
		return "", clientReleaseBadRequest("part_number out of range")
	}

	_, runtimeCfg, client, err := s.resolveOSSRuntime(ctx)
	if err != nil {
		return "", err
	}

	if sess.UploadMode == "single" {
		if sess.SizeBytes > maxClientReleaseRelayPartBytes {
			return "", clientReleaseBadRequest("single-mode relay exceeds 32 MB limit; please re-initialize upload with prefer_mode=multipart")
		}
		if partNumber != 1 || int64(len(body)) != sess.SizeBytes {
			return "", clientReleaseBadRequest("single-part payload size mismatch")
		}
		return runClientReleaseOSSWithRetry(ctx, s, runtimeCfg, client, "转发上传文件", func(endpoint string, uploadClient *http.Client, attempt int) (string, error) {
			etag, putErr := client.PutObjectWithOptions(ctx, endpoint, sess.ObjectKey, sess.MimeType, body, true, uploadClient)
			if putErr == nil {
				return etag, nil
			}
			var statusErr *aliyunoss.OSSStatusError
			if attempt > 0 && errors.As(putErr, &statusErr) && statusErr.StatusCode == http.StatusConflict {
				if headRes, headErr := client.HeadObjectWithOptions(ctx, endpoint, sess.ObjectKey, uploadClient); headErr == nil && headRes != nil && headRes.Exists && headRes.SizeBytes == int64(len(body)) {
					return headRes.ETag, nil
				}
			}
			return "", putErr
		})
	}
	stage := fmt.Sprintf("转发第 %d/%d 分片", partNumber, sess.PartCount)
	return runClientReleaseOSSWithRetry(ctx, s, runtimeCfg, client, stage, func(endpoint string, uploadClient *http.Client, _ int) (string, error) {
		return client.UploadPartWithOptions(ctx, endpoint, sess.ObjectKey, sess.OSSUploadID, partNumber, body, uploadClient)
	})
}

// CompleteUpload 合并分片并经 HeadObject 校验客户端分发对象在独立 OSS Bucket 上已真实落盘。
func (s *ClientReleaseService) CompleteUpload(ctx context.Context, sessionID string, input CompleteClientReleaseUploadInput) (*CompleteClientReleaseUploadResponse, error) {
	sess, err := s.getActiveUploadSession(sessionID)
	if err != nil {
		return nil, err
	}
	_, runtimeCfg, client, err := s.resolveOSSRuntime(ctx)
	if err != nil {
		return nil, err
	}

	if sess.UploadMode == "multipart" && !sess.Completed {
		if len(input.Parts) == 0 {
			return nil, clientReleaseBadRequest("multipart complete requires parts list")
		}
		if _, err := runClientReleaseOSSWithRetry(ctx, s, runtimeCfg, client, "合并分片", func(endpoint string, uploadClient *http.Client, attempt int) (string, error) {
			etag, compErr := client.CompleteMultipartUploadWithOptions(ctx, endpoint, sess.ObjectKey, sess.OSSUploadID, input.Parts, uploadClient)
			if compErr == nil {
				return etag, nil
			}
			var statusErr *aliyunoss.OSSStatusError
			if attempt > 0 && errors.As(compErr, &statusErr) && statusErr.StatusCode == http.StatusNotFound {
				if headRes, headErr := client.HeadObjectWithOptions(ctx, endpoint, sess.ObjectKey, uploadClient); headErr == nil && headRes != nil && headRes.Exists && headRes.SizeBytes == sess.SizeBytes {
					return headRes.ETag, nil
				}
			}
			return "", compErr
		}); err != nil {
			return nil, err
		}
	}

	head, err := runClientReleaseOSSWithRetry(ctx, s, runtimeCfg, client, "校验已上传对象", func(endpoint string, uploadClient *http.Client, _ int) (*aliyunoss.HeadObjectResult, error) {
		return client.HeadObjectWithOptions(ctx, endpoint, sess.ObjectKey, uploadClient)
	})
	if err != nil {
		return nil, err
	}
	if !head.Exists || head.SizeBytes != sess.SizeBytes {
		return nil, clientReleaseObjectMissing(fmt.Sprintf("uploaded object missing or size mismatch (expected %d, got %d)", sess.SizeBytes, head.SizeBytes))
	}

	s.sessionMu.Lock()
	if cur, ok := s.uploadSessions[sessionID]; ok {
		cur.Completed = true
	}
	s.sessionMu.Unlock()

	return &CompleteClientReleaseUploadResponse{
		ObjectKey: sess.ObjectKey,
		Filename:  sess.Filename,
		SizeBytes: sess.SizeBytes,
		SHA256:    sess.SHA256,
		Status:    StorageUploadStatusReady,
	}, nil
}

func (s *ClientReleaseService) getActiveUploadSession(sessionID string) (*clientReleaseUploadSession, error) {
	id := strings.TrimSpace(sessionID)
	if id == "" {
		return nil, ErrClientReleaseSessionNotFound
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	sess, ok := s.uploadSessions[id]
	if !ok {
		return nil, ErrClientReleaseSessionNotFound
	}
	if time.Now().UTC().After(sess.ExpiresAt) {
		delete(s.uploadSessions, id)
		return nil, ErrClientReleaseSessionExpired
	}
	cp := *sess
	return &cp, nil
}

func inferInstallerKind(target, filename string) (string, error) {
	lower := strings.ToLower(filename)
	switch target {
	case ClientTargetWinX64:
		if strings.HasSuffix(lower, ".exe") {
			return "exe", nil
		}
		return "", clientReleaseBadRequest("Windows x64 installer must be a .exe file")
	case ClientTargetMacOSArm64:
		if strings.HasSuffix(lower, ".dmg") {
			return "dmg", nil
		}
		if strings.HasSuffix(lower, ".pkg") {
			return "pkg", nil
		}
		return "", clientReleaseBadRequest("macOS Apple Silicon installer must be a .dmg or .pkg file")
	default:
		return "", clientReleaseBadRequest("unsupported client target")
	}
}

func (s *ClientReleaseService) validateAndVerifyAsset(
	ctx context.Context,
	runtimeCfg *aliyunoss.Config,
	client *aliyunoss.Client,
	requiredPrefix string,
	asset ClientReleaseAsset,
) (ClientReleaseAsset, error) {
	asset.Filename = strings.TrimSpace(asset.Filename)
	asset.ObjectKey = strings.TrimLeft(strings.TrimSpace(asset.ObjectKey), "/")
	asset.SHA256 = strings.ToLower(strings.TrimSpace(asset.SHA256))

	if !clientReleaseFileNameRegex.MatchString(asset.Filename) {
		return asset, clientReleaseBadRequest("invalid artifact filename: " + asset.Filename)
	}
	if !strings.HasPrefix(asset.ObjectKey, requiredPrefix) || strings.Contains(asset.ObjectKey, "..") {
		return asset, clientReleaseBadRequest("object_key does not belong to target release prefix")
	}
	if asset.SizeBytes <= 0 || !sha256HexRegex.MatchString(asset.SHA256) {
		return asset, clientReleaseBadRequest("artifact requires positive size_bytes and 64-char sha256")
	}
	head, err := runClientReleaseOSSWithRetry(ctx, s, runtimeCfg, client, fmt.Sprintf("校验产物 %s", asset.Filename), func(endpoint string, uploadClient *http.Client, _ int) (*aliyunoss.HeadObjectResult, error) {
		return client.HeadObjectWithOptions(ctx, endpoint, asset.ObjectKey, uploadClient)
	})
	if err != nil {
		return asset, err
	}
	if !head.Exists || head.SizeBytes != asset.SizeBytes {
		return asset, clientReleaseObjectMissing(fmt.Sprintf("artifact %s not found or size mismatch on OSS", asset.Filename))
	}
	return asset, nil
}

// PublishRelease 校验所有已上传的独立 OSS 对象并发布一个新的客户端版本。
func (s *ClientReleaseService) PublishRelease(ctx context.Context, input PublishClientReleaseInput) (*ClientReleaseRecord, error) {
	spec, ok := supportedClientTargets[strings.TrimSpace(input.Target)]
	if !ok {
		return nil, clientReleaseBadRequest("target must be win-x64 or macos-arm64")
	}
	version := strings.TrimSpace(input.Version)
	if !clientReleaseVersionRegex.MatchString(version) {
		return nil, clientReleaseBadRequest("version must follow X.Y.Z format")
	}
	if input.Installer == nil && input.Updater == nil {
		return nil, clientReleaseBadRequest("at least one of installer or updater bundle is required")
	}

	storedCfg, runtimeCfg, client, err := s.resolveOSSRuntime(ctx)
	if err != nil {
		return nil, err
	}
	requiredPrefix := fmt.Sprintf("%s/%s/", storedCfg.ObjectPrefix, spec.Target)

	var verifiedInstaller *ClientReleaseAsset
	if input.Installer != nil {
		kind, kindErr := inferInstallerKind(spec.Target, input.Installer.Filename)
		if kindErr != nil {
			return nil, kindErr
		}
		checked, checkErr := s.validateAndVerifyAsset(ctx, runtimeCfg, client, requiredPrefix, *input.Installer)
		if checkErr != nil {
			return nil, checkErr
		}
		checked.Kind = kind
		verifiedInstaller = &checked
	}

	buildHash := strings.TrimSpace(input.Hash)
	var verifiedUpdater *ClientReleaseUpdaterBundle
	if input.Updater != nil {
		archive, checkErr := s.validateAndVerifyAsset(ctx, runtimeCfg, client, requiredPrefix, input.Updater.Archive)
		if checkErr != nil {
			return nil, checkErr
		}
		if !strings.HasPrefix(archive.Filename, spec.Prefix+"-") || !strings.HasSuffix(archive.Filename, ".tar.zst") {
			return nil, clientReleaseBadRequest(fmt.Sprintf("updater archive filename must match %s-*.tar.zst", spec.Prefix))
		}
		archive.Kind = "archive"

		// 如果传入了原始 update_json，可从中补全 hash 并校验一致性。
		if strings.TrimSpace(input.Updater.UpdateJSON) != "" {
			var parsedManifest map[string]any
			if unmarshalErr := json.Unmarshal([]byte(input.Updater.UpdateJSON), &parsedManifest); unmarshalErr != nil {
				return nil, clientReleaseBadRequest("update_json is not valid JSON")
			}
			if v, ok := parsedManifest["version"].(string); ok && strings.TrimSpace(v) != "" && strings.TrimSpace(v) != version {
				return nil, clientReleaseBadRequest("update_json version does not match release version")
			}
			if p, ok := parsedManifest["platform"].(string); ok && strings.TrimSpace(p) != "" && strings.TrimSpace(p) != spec.Platform {
				return nil, clientReleaseBadRequest("update_json platform does not match target")
			}
			if a, ok := parsedManifest["arch"].(string); ok && strings.TrimSpace(a) != "" && strings.TrimSpace(a) != spec.Arch {
				return nil, clientReleaseBadRequest("update_json arch does not match target")
			}
			if h, ok := parsedManifest["hash"].(string); ok && strings.TrimSpace(h) != "" {
				if buildHash == "" {
					buildHash = strings.TrimSpace(h)
				} else if buildHash != strings.TrimSpace(h) {
					return nil, clientReleaseBadRequest("update_json hash does not match release hash")
				}
			}
		}

		if !clientReleaseHashRegex.MatchString(buildHash) {
			return nil, clientReleaseBadRequest("updater bundle requires valid build hash (alphanumeric, 1-64 chars)")
		}

		checksumJSON := strings.TrimSpace(input.Updater.ChecksumJSON)
		if checksumJSON != "" {
			var parsedChecksum struct {
				Hash      string `json:"hash"`
				TarSHA256 string `json:"tarSha256"`
				TarSize   int64  `json:"tarSize"`
			}
			if unmarshalErr := json.Unmarshal([]byte(checksumJSON), &parsedChecksum); unmarshalErr != nil {
				return nil, clientReleaseBadRequest("checksum_json is not valid JSON")
			}
			if parsedChecksum.Hash != buildHash || !sha256HexRegex.MatchString(parsedChecksum.TarSHA256) || parsedChecksum.TarSize <= 0 {
				return nil, clientReleaseBadRequest("checksum_json hash, tarSha256 or tarSize is invalid")
			}
			normalizedChecksum, _ := json.Marshal(map[string]any{
				"hash":      parsedChecksum.Hash,
				"tarSha256": strings.ToLower(parsedChecksum.TarSHA256),
				"tarSize":   parsedChecksum.TarSize,
			})
			checksumJSON = string(normalizedChecksum)
		} else if spec.Target == ClientTargetMacOSArm64 && (verifiedInstaller == nil || verifiedInstaller.Kind != "pkg") {
			return nil, clientReleaseBadRequest("macOS Apple Silicon .tar.zst updater requires stable-macos-arm64-checksum.json")
		}

		verifiedPatches := make([]ClientReleaseAsset, 0, len(input.Updater.Patches))
		for _, patchAsset := range input.Updater.Patches {
			checkedPatch, patchErr := s.validateAndVerifyAsset(ctx, runtimeCfg, client, requiredPrefix, patchAsset)
			if patchErr != nil {
				return nil, patchErr
			}
			if !strings.HasPrefix(checkedPatch.Filename, spec.Prefix+"-") || !strings.HasSuffix(checkedPatch.Filename, ".patch") {
				return nil, clientReleaseBadRequest(fmt.Sprintf("patch filename must match %s-*.patch", spec.Prefix))
			}
			checkedPatch.Kind = "patch"
			verifiedPatches = append(verifiedPatches, checkedPatch)
		}

		manifestObj := map[string]any{
			"schemaVersion": 1,
			"identifier":    clientReleaseIdentifier,
			"channel":       clientReleaseChannel,
			"version":       version,
			"hash":          buildHash,
			"platform":      spec.Platform,
			"arch":          spec.Arch,
			"artifact": map[string]any{
				"file": archive.Filename,
			},
		}
		if verifiedInstaller != nil && spec.Target == ClientTargetMacOSArm64 {
			switch verifiedInstaller.Kind {
			case "pkg":
				expectedPkg := fmt.Sprintf("wauleflow-%s-macos-%s.pkg", version, spec.Arch)
				if verifiedInstaller.Filename == expectedPkg {
					manifestObj["pkg"] = map[string]any{
						"file":   verifiedInstaller.Filename,
						"size":   verifiedInstaller.SizeBytes,
						"sha256": verifiedInstaller.SHA256,
					}
				}
			case "dmg":
				manifestObj["dmg"] = map[string]any{
					"file":   verifiedInstaller.Filename,
					"size":   verifiedInstaller.SizeBytes,
					"sha256": verifiedInstaller.SHA256,
				}
			}
		}
		manifestBytes, err := json.Marshal(manifestObj)
		if err != nil {
			return nil, err
		}

		verifiedUpdater = &ClientReleaseUpdaterBundle{
			Archive:      archive,
			ChecksumJSON: checksumJSON,
			UpdateJSON:   string(manifestBytes),
			Patches:      verifiedPatches,
		}
	}

	if buildHash != "" && !clientReleaseHashRegex.MatchString(buildHash) {
		return nil, clientReleaseBadRequest("invalid build hash")
	}

	record := ClientReleaseRecord{
		ID:           uuid.NewString(),
		Target:       spec.Target,
		Platform:     spec.Platform,
		Arch:         spec.Arch,
		Channel:      clientReleaseChannel,
		Version:      version,
		Hash:         buildHash,
		ReleaseNotes: strings.TrimSpace(input.ReleaseNotes),
		Installer:    verifiedInstaller,
		Updater:      verifiedUpdater,
		PublishedAt:  time.Now().UTC(),
	}

	cat, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	targetCat := cat.Targets[spec.Target]
	targetCat.Releases = append([]ClientReleaseRecord{record}, targetCat.Releases...)
	setActive := true
	if input.SetActive != nil {
		setActive = *input.SetActive
	}
	if setActive || targetCat.ActiveReleaseID == "" {
		targetCat.ActiveReleaseID = record.ID
	}

	if err := s.saveCatalog(ctx, cat); err != nil {
		return nil, err
	}
	return &record, nil
}

// SetActiveRelease 切换指定平台的当前生效版本（不删除历史记录和 OSS 对象）。
func (s *ClientReleaseService) SetActiveRelease(ctx context.Context, target, releaseID string) (*ClientTargetCatalog, error) {
	spec, ok := supportedClientTargets[strings.TrimSpace(target)]
	if !ok {
		return nil, clientReleaseBadRequest("unsupported client target")
	}
	cat, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	targetCat := cat.Targets[spec.Target]
	cleanID := strings.TrimSpace(releaseID)
	if cleanID == "" {
		targetCat.ActiveReleaseID = ""
	} else {
		found := false
		for _, rec := range targetCat.Releases {
			if rec.ID == cleanID {
				found = true
				break
			}
		}
		if !found {
			return nil, clientReleaseNotFound("release_id not found under target")
		}
		targetCat.ActiveReleaseID = cleanID
	}
	if err := s.saveCatalog(ctx, cat); err != nil {
		return nil, err
	}
	return targetCat, nil
}

// DeleteRelease 删除指定平台下非当前生效的过期历史版本记录（仅移除目录记录，不删除底层 OSS 对象）。
func (s *ClientReleaseService) DeleteRelease(ctx context.Context, target, releaseID string) (*ClientTargetCatalog, error) {
	spec, ok := supportedClientTargets[strings.TrimSpace(target)]
	if !ok {
		return nil, clientReleaseBadRequest("unsupported client target")
	}
	cleanID := strings.TrimSpace(releaseID)
	if cleanID == "" {
		return nil, clientReleaseBadRequest("release_id is required")
	}
	cat, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	targetCat := cat.Targets[spec.Target]
	if targetCat.ActiveReleaseID != "" && cleanID == targetCat.ActiveReleaseID {
		return nil, clientReleaseBadRequest("cannot delete active release; switch active release first")
	}
	filtered := make([]ClientReleaseRecord, 0, len(targetCat.Releases))
	found := false
	for _, rec := range targetCat.Releases {
		if rec.ID == cleanID {
			found = true
			continue
		}
		filtered = append(filtered, rec)
	}
	if !found {
		return nil, clientReleaseNotFound("release_id not found under target")
	}
	targetCat.Releases = filtered
	if err := s.saveCatalog(ctx, cat); err != nil {
		return nil, err
	}
	return targetCat, nil
}

// UpdateTargetToggles 更新指定平台的公开下载与自动升级开关。
func (s *ClientReleaseService) UpdateTargetToggles(ctx context.Context, target string, downloadEnabled, updateEnabled bool) (*ClientTargetCatalog, error) {
	spec, ok := supportedClientTargets[strings.TrimSpace(target)]
	if !ok {
		return nil, clientReleaseBadRequest("unsupported client target")
	}
	cat, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	targetCat := cat.Targets[spec.Target]
	targetCat.DownloadEnabled = downloadEnabled
	targetCat.UpdateEnabled = updateEnabled
	if err := s.saveCatalog(ctx, cat); err != nil {
		return nil, err
	}
	return targetCat, nil
}

func findActiveRelease(targetCat *ClientTargetCatalog) *ClientReleaseRecord {
	if targetCat == nil || targetCat.ActiveReleaseID == "" {
		return nil
	}
	for i := range targetCat.Releases {
		if targetCat.Releases[i].ID == targetCat.ActiveReleaseID {
			return &targetCat.Releases[i]
		}
	}
	return nil
}

// GetPublicLatest 返回公开下载页展示用的最新版本元数据（macOS Apple Silicon 与 Windows x64）。
func (s *ClientReleaseService) GetPublicLatest(ctx context.Context) (*PublicClientReleasesResponse, error) {
	cat, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	ossCfg, err := s.loadStoredOSSConfig(ctx)
	if err != nil {
		return nil, err
	}

	buildPublic := func(target string) PublicClientReleaseTarget {
		spec := supportedClientTargets[target]
		res := PublicClientReleaseTarget{
			Target:   spec.Target,
			Platform: spec.Platform,
			Arch:     spec.Arch,
		}
		targetCat := cat.Targets[target]
		if targetCat == nil || !ossCfg.Enabled {
			return res
		}
		active := findActiveRelease(targetCat)
		if active == nil {
			return res
		}
		res.HasUpdater = targetCat.UpdateEnabled && active.Updater != nil
		if !targetCat.DownloadEnabled || active.Installer == nil {
			return res
		}
		publishedAt := active.PublishedAt
		res.Available = true
		res.Version = active.Version
		res.Hash = active.Hash
		res.Filename = active.Installer.Filename
		res.Kind = active.Installer.Kind
		res.SizeBytes = active.Installer.SizeBytes
		res.SHA256 = active.Installer.SHA256
		res.ReleaseNotes = active.ReleaseNotes
		res.PublishedAt = &publishedAt
		res.DownloadURL = "/api/v1/client-releases/download/" + spec.Target
		return res
	}

	return &PublicClientReleasesResponse{
		MacOSArm64: buildPublic(ClientTargetMacOSArm64),
		WinX64:     buildPublic(ClientTargetWinX64),
	}, nil
}

func (s *ClientReleaseService) buildObjectDownloadURL(
	storedCfg storedClientReleaseOSSConfig,
	client *aliyunoss.Client,
	objectKey string,
	attachmentFilename string,
) (string, error) {
	if storedCfg.PublicBaseURL != "" {
		segments := strings.Split(strings.TrimLeft(objectKey, "/"), "/")
		for i, seg := range segments {
			segments[i] = url.PathEscape(seg)
		}
		return storedCfg.PublicBaseURL + "/" + strings.Join(segments, "/"), nil
	}
	var extraQuery map[string]string
	if cleanName := strings.TrimSpace(attachmentFilename); cleanName != "" && clientReleaseFileNameRegex.MatchString(cleanName) {
		extraQuery = map[string]string{
			"response-content-disposition": fmt.Sprintf(`attachment; filename="%s"`, cleanName),
		}
	}
	expiry := time.Duration(storedCfg.PresignGetExpirySeconds) * time.Second
	if expiry < 5*time.Minute {
		expiry = 5 * time.Minute
	}
	presigned, err := client.PresignGetWithQuery(objectKey, extraQuery, expiry)
	if err != nil {
		return "", err
	}
	return presigned.URL, nil
}

// ResolveInstallerDownloadURL 解析指定平台最新安装包的独立 OSS 下载地址（供公开接口 302 跳转）。
func (s *ClientReleaseService) ResolveInstallerDownloadURL(ctx context.Context, target string) (string, error) {
	spec, ok := supportedClientTargets[strings.TrimSpace(target)]
	if !ok {
		return "", ErrClientReleaseNotFound
	}
	storedCfg, _, client, err := s.resolveOSSRuntime(ctx)
	if err != nil {
		return "", err
	}
	cat, err := s.loadCatalog(ctx)
	if err != nil {
		return "", err
	}
	targetCat := cat.Targets[spec.Target]
	if targetCat == nil || !targetCat.DownloadEnabled {
		return "", ErrClientReleaseNotFound
	}
	active := findActiveRelease(targetCat)
	if active == nil || active.Installer == nil {
		return "", ErrClientReleaseNotFound
	}
	ext := strings.ToLower(path.Ext(active.Installer.Filename))
	downloadName := active.Installer.Filename
	if ext == ".dmg" && !strings.Contains(downloadName, active.Version) {
		downloadName = fmt.Sprintf("WauleFlow-%s-macos-arm64.dmg", active.Version)
	} else if ext == ".exe" && !strings.Contains(downloadName, active.Version) {
		downloadName = fmt.Sprintf("WauleFlow-%s-win-x64-Setup.exe", active.Version)
	}
	return s.buildObjectDownloadURL(storedCfg, client, active.Installer.ObjectKey, downloadName)
}

// ResolveUpdateFile 解析客户端热升级平铺文件名（update.json / checksum.json / .tar.zst / .patch / .pkg / .dmg）。
func (s *ClientReleaseService) ResolveUpdateFile(ctx context.Context, filename string) (*ClientUpdateFileResolution, error) {
	name := strings.TrimSpace(filename)
	if !clientReleaseFileNameRegex.MatchString(name) {
		return nil, ErrClientReleaseNotFound
	}
	storedCfg, _, client, err := s.resolveOSSRuntime(ctx)
	if err != nil {
		return nil, err
	}
	cat, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}

	for _, spec := range supportedClientTargets {
		targetCat := cat.Targets[spec.Target]
		if targetCat == nil || !targetCat.UpdateEnabled {
			continue
		}
		active := findActiveRelease(targetCat)
		if active == nil || active.Updater == nil {
			continue
		}

		// 1. *-update.json
		if name == spec.Prefix+"-update.json" {
			return &ClientUpdateFileResolution{
				ContentType: "application/json; charset=utf-8",
				InlineBody:  []byte(active.Updater.UpdateJSON),
			}, nil
		}

		// 2. *-checksum.json
		if name == spec.Prefix+"-checksum.json" {
			if strings.TrimSpace(active.Updater.ChecksumJSON) == "" {
				return nil, ErrClientReleaseNotFound
			}
			return &ClientUpdateFileResolution{
				ContentType: "application/json; charset=utf-8",
				InlineBody:  []byte(active.Updater.ChecksumJSON),
			}, nil
		}

		// 3. 当前生效版本的全量升级归档 (.tar.zst)
		if name == active.Updater.Archive.Filename {
			redirectURL, urlErr := s.buildObjectDownloadURL(storedCfg, client, active.Updater.Archive.ObjectKey, "")
			if urlErr != nil {
				return nil, urlErr
			}
			return &ClientUpdateFileResolution{RedirectURL: redirectURL}, nil
		}

		// 4. 当前生效版本的完整安装包（供 macPkgUpdater 拉取 .pkg 或备用 .dmg/.exe）
		if active.Installer != nil && name == active.Installer.Filename {
			redirectURL, urlErr := s.buildObjectDownloadURL(storedCfg, client, active.Installer.ObjectKey, "")
			if urlErr != nil {
				return nil, urlErr
			}
			return &ClientUpdateFileResolution{RedirectURL: redirectURL}, nil
		}

		// 5. 增量补丁 (.patch)：支持跨历史版本检索以保留多跳补丁链
		if strings.HasPrefix(name, spec.Prefix+"-") && strings.HasSuffix(name, ".patch") {
			for _, rec := range targetCat.Releases {
				if rec.Updater == nil {
					continue
				}
				for _, patchAsset := range rec.Updater.Patches {
					if patchAsset.Filename == name {
						redirectURL, urlErr := s.buildObjectDownloadURL(storedCfg, client, patchAsset.ObjectKey, "")
						if urlErr != nil {
							return nil, urlErr
						}
						return &ClientUpdateFileResolution{RedirectURL: redirectURL}, nil
					}
				}
			}
		}
	}

	return nil, ErrClientReleaseNotFound
}
