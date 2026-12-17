package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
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
	SettingKeyMediaStorageConfig = "media_storage_config"

	StorageUploadPurposeInput = "input"
	StorageUploadPurposeRelay = "relay"
	StorageUploadPurposeThumb = "thumb"

	StorageUploadStatusPending = "pending"
	StorageUploadStatusReady   = "ready"
	StorageUploadStatusExpired = "expired"

	defaultPresignPutExpirySeconds      = 900
	defaultPresignGetExpirySeconds      = 3600
	defaultRelayPresignGetExpirySeconds = 600
	defaultMaxUploadBytes               = int64(0)                              // 0 表示不限制单文件大小
	ossProtocolMaxObjectBytes           = int64(48) * 1024 * 1024 * 1024 * 1024 // 48 TB（阿里云 OSS Multipart 单对象协议物理上限兜底）
	defaultMultipartThresholdBytes      = int64(20971520)                       // 20 MB
	minMultipartPartBytes               = int64(8 * 1024 * 1024)                // 8 MB
	maxMultipartParts                   = 10000                                 // 阿里云 OSS 官方最大分片数

	defaultPutOutputTimeout      = 180 * time.Second
	defaultPutOutputMaxRetries   = 3 // 初次上传 + 3 次重试 = 共 4 次尝试
	defaultPutOutputRetryBackoff = 1 * time.Second
)

var (
	sha256HexRegex = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)

	ErrOSSNotConfigured         = infraerrors.ServiceUnavailable("OSS_NOT_CONFIGURED", "aliyun OSS storage is not configured or disabled")
	ErrOSSInvalidRequest        = infraerrors.BadRequest("OSS_INVALID_REQUEST", "invalid storage upload request")
	ErrOSSUploadSessionNotFound = infraerrors.NotFound("UPLOAD_SESSION_NOT_FOUND", "upload session not found")
	ErrOSSUploadSessionExpired  = infraerrors.BadRequest("UPLOAD_SESSION_EXPIRED", "upload session has expired")
	ErrOSSObjectNotUploaded     = infraerrors.BadRequest("OSS_OBJECT_NOT_UPLOADED", "uploaded object not found or size mismatch on OSS")
)

// storedMediaStorageConfig 持久化于 settings.media_storage_config（密钥密文存储，不落明文）。
type storedMediaStorageConfig struct {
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
	PresignPutExpirySeconds   int    `json:"presign_put_expiry_seconds"`
	PresignGetExpirySeconds   int    `json:"presign_get_expiry_seconds"`
	RelayPresignGetExpirySec  int    `json:"relay_presign_get_expiry_seconds"`
	MaxUploadBytes            int64  `json:"max_upload_bytes"`
	MultipartThresholdBytes   int64  `json:"multipart_threshold_bytes"`
}

// OSSStorageAdminConfigView 是 GET/PUT /api/v1/admin/storage/oss 的脱敏响应结构（对齐前端 storage.ts）。
type OSSStorageAdminConfigView struct {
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
	PresignPutExpirySeconds   int    `json:"presign_put_expiry_seconds"`
	PresignGetExpirySeconds   int    `json:"presign_get_expiry_seconds"`
	RelayPresignGetExpirySec  int    `json:"relay_presign_get_expiry_seconds"`
	MaxUploadBytes            int64  `json:"max_upload_bytes"`
	MultipartThresholdBytes   int64  `json:"multipart_threshold_bytes"`
}

// UpdateOSSStorageConfigInput 是 PUT /api/v1/admin/storage/oss 与 POST .../test 的请求体。
type UpdateOSSStorageConfigInput struct {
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
	PresignPutExpirySeconds   int    `json:"presign_put_expiry_seconds"`
	PresignGetExpirySeconds   int    `json:"presign_get_expiry_seconds"`
	RelayPresignGetExpirySec  int    `json:"relay_presign_get_expiry_seconds"`
	MaxUploadBytes            int64  `json:"max_upload_bytes"`
	MultipartThresholdBytes   int64  `json:"multipart_threshold_bytes"`
}

// StorageUploadSessionRecord 对应 storage_upload_sessions 表。
type StorageUploadSessionRecord struct {
	ID           int64
	SessionID    string
	UserID       int64
	Purpose      string
	ObjectKey    string
	Filename     string
	MimeType     string
	SizeBytes    int64
	SHA256       string
	HeadTailHash string
	UploadMode   string
	OSSUploadID  string
	ETag         string
	Accelerated  bool
	InstantHit   bool
	Status       string
	ExpiresAt    time.Time
	CompletedAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// InitUploadInput 是 POST /api/v1/storage/uploads/init 请求。
type InitUploadInput struct {
	Purpose      string `json:"purpose"`
	Filename     string `json:"filename"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	SHA256       string `json:"sha256"`
	HeadTailHash string `json:"head_tail_hash"`
}

// UploadPartSignature 描述单个分片直传预签名信息。
type UploadPartSignature struct {
	PartNumber int               `json:"part_number"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers,omitempty"`
}

// InitUploadResponse 是 POST /api/v1/storage/uploads/init 响应（与客户端 ossDirect.ts 严格一致）。
type InitUploadResponse struct {
	SessionID   string                `json:"session_id"`
	ObjectKey   string                `json:"object_key"`
	InstantHit  bool                  `json:"instant_hit"`
	UploadMode  string                `json:"upload_mode"` // "single" | "multipart"
	PutURL      string                `json:"put_url,omitempty"`
	Headers     map[string]string     `json:"headers,omitempty"`
	UploadID    string                `json:"upload_id,omitempty"`
	PartSize    int64                 `json:"part_size,omitempty"`
	PartURLs    []UploadPartSignature `json:"part_urls,omitempty"`
	ExpiresAt   time.Time             `json:"expires_at"`
	Accelerated bool                  `json:"accelerated"`
}

// CompleteUploadInput 是 POST /api/v1/storage/uploads/:session_id/complete 请求。
type CompleteUploadInput struct {
	ETag  string                    `json:"etag"`
	Parts []aliyunoss.CompletedPart `json:"parts"`
}

// CompleteUploadResponse 是完成直传核验后的响应。
type CompleteUploadResponse struct {
	ObjectKey string `json:"object_key"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	Status    string `json:"status"`
}

// OSSUploadSessionRepository 持久化客户端直传会话。
type OSSUploadSessionRepository interface {
	CreateSession(ctx context.Context, session *StorageUploadSessionRecord) error
	GetSessionByID(ctx context.Context, sessionID string) (*StorageUploadSessionRecord, error)
	FindReadyDuplicate(ctx context.Context, purpose, sha256Hex, headTailHash string, sizeBytes int64) (*StorageUploadSessionRecord, error)
	MarkSessionReady(ctx context.Context, sessionID, etag string) error
	ExistsReadyObjectForUser(ctx context.Context, userID int64, objectKey string) (bool, error)
}

// OSSConfigInvalidator 负责多实例部署下的 OSS 热配置 Redis PubSub 失效广播。
type OSSConfigInvalidator interface {
	PublishOSSConfigInvalidated(ctx context.Context) error
	SubscribeOSSConfigInvalidation(ctx context.Context, onInvalidate func()) func()
}

// OSSStorageService 管理阿里云 OSS 热配置、三通道客户端缓存及客户端 100% 直传控制面。
type OSSStorageService struct {
	settingRepo           SettingRepository
	encryptor             SecretEncryptor
	sessionRepo           OSSUploadSessionRepository
	invalidator           OSSConfigInvalidator
	httpClient            *http.Client
	customHTTPClientSet   bool
	putOutputRetryBackoff time.Duration

	mu           sync.RWMutex
	cachedCfg    *aliyunoss.Config
	cachedClient *aliyunoss.Client
	cachedStored *storedMediaStorageConfig
	stopSub      func()
}

func NewOSSStorageService(
	settingRepo SettingRepository,
	encryptor SecretEncryptor,
	sessionRepo OSSUploadSessionRepository,
	invalidator OSSConfigInvalidator,
) *OSSStorageService {
	s := &OSSStorageService{
		settingRepo:           settingRepo,
		encryptor:             encryptor,
		sessionRepo:           sessionRepo,
		invalidator:           invalidator,
		httpClient:            &http.Client{Timeout: 30 * time.Second},
		putOutputRetryBackoff: defaultPutOutputRetryBackoff,
	}
	if invalidator != nil {
		s.stopSub = invalidator.SubscribeOSSConfigInvalidation(context.Background(), s.InvalidateCache)
	}
	return s
}

func (s *OSSStorageService) Stop() {
	s.mu.Lock()
	stop := s.stopSub
	s.stopSub = nil
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (s *OSSStorageService) SetHTTPClient(client *http.Client) {
	if client == nil {
		return
	}
	s.mu.Lock()
	s.httpClient = client
	s.customHTTPClientSet = true
	s.cachedClient = nil
	s.mu.Unlock()
}

// SetPutOutputRetryBackoffForTest 允许单元测试缩短上传重试退避间隔以加快测试执行。
func (s *OSSStorageService) SetPutOutputRetryBackoffForTest(d time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.putOutputRetryBackoff = d
	s.mu.Unlock()
}

func (s *OSSStorageService) InvalidateCache() {
	s.mu.Lock()
	s.cachedCfg = nil
	s.cachedClient = nil
	s.cachedStored = nil
	s.mu.Unlock()
}

func defaultStoredMediaStorageConfig() storedMediaStorageConfig {
	return storedMediaStorageConfig{
		Enabled:                   false,
		AccelerateEndpoint:        "oss-accelerate.aliyuncs.com",
		UplinkAccelerateEnabled:   true,
		DownlinkAccelerateEnabled: true,
		PresignPutExpirySeconds:   defaultPresignPutExpirySeconds,
		PresignGetExpirySeconds:   defaultPresignGetExpirySeconds,
		RelayPresignGetExpirySec:  defaultRelayPresignGetExpirySeconds,
		MaxUploadBytes:            defaultMaxUploadBytes,
		MultipartThresholdBytes:   defaultMultipartThresholdBytes,
	}
}

func normalizeStoredConfig(cfg storedMediaStorageConfig) storedMediaStorageConfig {
	def := defaultStoredMediaStorageConfig()
	cfg.Region = strings.TrimSpace(cfg.Region)
	cfg.Bucket = strings.TrimSpace(cfg.Bucket)
	cfg.AccessKeyID = strings.TrimSpace(cfg.AccessKeyID)
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	cfg.InternalEndpoint = strings.TrimSpace(cfg.InternalEndpoint)
	cfg.AccelerateEndpoint = strings.TrimSpace(cfg.AccelerateEndpoint)
	if cfg.AccelerateEndpoint == "" {
		cfg.AccelerateEndpoint = def.AccelerateEndpoint
	}
	if cfg.PresignPutExpirySeconds < 60 {
		cfg.PresignPutExpirySeconds = def.PresignPutExpirySeconds
	}
	if cfg.PresignPutExpirySeconds > 86400 {
		cfg.PresignPutExpirySeconds = 86400
	}
	if cfg.PresignGetExpirySeconds < 60 {
		cfg.PresignGetExpirySeconds = def.PresignGetExpirySeconds
	}
	if cfg.PresignGetExpirySeconds > 86400 {
		cfg.PresignGetExpirySeconds = 86400
	}
	if cfg.RelayPresignGetExpirySec < 60 {
		cfg.RelayPresignGetExpirySec = def.RelayPresignGetExpirySec
	}
	if cfg.RelayPresignGetExpirySec > 3600 {
		cfg.RelayPresignGetExpirySec = 3600
	}
	if cfg.MaxUploadBytes <= 0 {
		cfg.MaxUploadBytes = 0
	} else if cfg.MaxUploadBytes > ossProtocolMaxObjectBytes {
		cfg.MaxUploadBytes = ossProtocolMaxObjectBytes
	}
	if cfg.MultipartThresholdBytes <= 0 {
		cfg.MultipartThresholdBytes = def.MultipartThresholdBytes
	}
	if cfg.MultipartThresholdBytes < minMultipartPartBytes {
		cfg.MultipartThresholdBytes = minMultipartPartBytes
	}
	return cfg
}

func maskSecret(secret string) string {
	s := strings.TrimSpace(secret)
	if len(s) == 0 {
		return ""
	}
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "****" + s[len(s)-4:]
}

func (s *OSSStorageService) loadStoredConfig(ctx context.Context) (storedMediaStorageConfig, error) {
	s.mu.RLock()
	if s.cachedStored != nil {
		cp := *s.cachedStored
		s.mu.RUnlock()
		return cp, nil
	}
	s.mu.RUnlock()

	if s.settingRepo == nil {
		return defaultStoredMediaStorageConfig(), nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyMediaStorageConfig)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return defaultStoredMediaStorageConfig(), nil
		}
		return storedMediaStorageConfig{}, err
	}
	if strings.TrimSpace(raw) == "" {
		return defaultStoredMediaStorageConfig(), nil
	}
	var parsed storedMediaStorageConfig
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return defaultStoredMediaStorageConfig(), nil
	}
	parsed = normalizeStoredConfig(parsed)

	s.mu.Lock()
	s.cachedStored = &parsed
	s.mu.Unlock()
	return parsed, nil
}

func (s *OSSStorageService) toAdminView(cfg storedMediaStorageConfig) *OSSStorageAdminConfigView {
	return &OSSStorageAdminConfigView{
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
		PresignPutExpirySeconds:   cfg.PresignPutExpirySeconds,
		PresignGetExpirySeconds:   cfg.PresignGetExpirySeconds,
		RelayPresignGetExpirySec:  cfg.RelayPresignGetExpirySec,
		MaxUploadBytes:            cfg.MaxUploadBytes,
		MultipartThresholdBytes:   cfg.MultipartThresholdBytes,
	}
}

func (s *OSSStorageService) decryptSecret(encrypted string) (string, error) {
	enc := strings.TrimSpace(encrypted)
	if enc == "" {
		return "", nil
	}
	if s.encryptor == nil {
		return "", errors.New("secret encryptor is not initialized")
	}
	return s.encryptor.Decrypt(enc)
}

func (s *OSSStorageService) resolveRuntimeConfig(ctx context.Context) (*aliyunoss.Config, *aliyunoss.Client, error) {
	s.mu.RLock()
	if s.cachedCfg != nil && s.cachedClient != nil {
		cfgCopy := *s.cachedCfg
		client := s.cachedClient
		s.mu.RUnlock()
		return &cfgCopy, client, nil
	}
	s.mu.RUnlock()

	stored, err := s.loadStoredConfig(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !stored.Enabled {
		return nil, nil, ErrOSSNotConfigured
	}
	secret, err := s.decryptSecret(stored.AccessKeySecretEncrypted)
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt oss secret: %w", err)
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
		RelayPresignGetExpirySec:  stored.RelayPresignGetExpirySec,
		MaxUploadBytes:            stored.MaxUploadBytes,
		MultipartThresholdBytes:   stored.MultipartThresholdBytes,
	}
	client, err := aliyunoss.NewClient(runtimeCfg, s.httpClient)
	if err != nil {
		return nil, nil, infraerrors.BadRequest("OSS_CONFIG_INVALID", err.Error())
	}

	s.mu.Lock()
	s.cachedCfg = &runtimeCfg
	s.cachedClient = client
	s.mu.Unlock()
	return &runtimeCfg, client, nil
}

// GetAdminConfig 返回脱敏后的 OSS 加速存储配置。
func (s *OSSStorageService) GetAdminConfig(ctx context.Context) (*OSSStorageAdminConfigView, error) {
	stored, err := s.loadStoredConfig(ctx)
	if err != nil {
		return nil, err
	}
	return s.toAdminView(stored), nil
}

// UpdateAdminConfig 校验并保存 OSS 加速存储配置（AES-256-GCM 加密密钥 + Redis PubSub 广播失效）。
func (s *OSSStorageService) UpdateAdminConfig(ctx context.Context, input UpdateOSSStorageConfigInput) (*OSSStorageAdminConfigView, error) {
	existing, err := s.loadStoredConfig(ctx)
	if err != nil {
		return nil, err
	}

	next := storedMediaStorageConfig{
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
		PresignPutExpirySeconds:   input.PresignPutExpirySeconds,
		PresignGetExpirySeconds:   input.PresignGetExpirySeconds,
		RelayPresignGetExpirySec:  input.RelayPresignGetExpirySec,
		MaxUploadBytes:            input.MaxUploadBytes,
		MultipartThresholdBytes:   input.MultipartThresholdBytes,
	}
	if trimmedSecret := strings.TrimSpace(input.AccessKeySecret); trimmedSecret != "" {
		if s.encryptor == nil {
			return nil, infraerrors.InternalServer("ENCRYPTOR_UNAVAILABLE", "secret encryptor is not available")
		}
		encrypted, encErr := s.encryptor.Encrypt(trimmedSecret)
		if encErr != nil {
			return nil, infraerrors.InternalServer("ENCRYPT_SECRET_FAILED", "failed to encrypt access_key_secret")
		}
		next.AccessKeySecretEncrypted = encrypted
		next.AccessKeySecretMasked = maskSecret(trimmedSecret)
	}
	next = normalizeStoredConfig(next)

	if next.Enabled {
		if next.Region == "" || next.Bucket == "" || next.AccessKeyID == "" || next.AccessKeySecretEncrypted == "" {
			return nil, infraerrors.BadRequest("OSS_CONFIG_INCOMPLETE", "region, bucket, access_key_id and access_key_secret are required when enabled")
		}
	}

	raw, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	if s.settingRepo != nil {
		if err := s.settingRepo.Set(ctx, SettingKeyMediaStorageConfig, string(raw)); err != nil {
			return nil, err
		}
	}

	s.InvalidateCache()
	if s.invalidator != nil {
		_ = s.invalidator.PublishOSSConfigInvalidated(ctx)
	}
	return s.toAdminView(next), nil
}

// TestAdminConfig 执行真实三段连通性探测（服务端通道 / 上行加速通道 / 下行加速通道）。
func (s *OSSStorageService) TestAdminConfig(ctx context.Context, input UpdateOSSStorageConfigInput) (*aliyunoss.ThreeStageProbeResult, error) {
	existing, err := s.loadStoredConfig(ctx)
	if err != nil {
		return nil, err
	}

	secret := strings.TrimSpace(input.AccessKeySecret)
	if secret == "" && existing.AccessKeySecretEncrypted != "" {
		secret, err = s.decryptSecret(existing.AccessKeySecretEncrypted)
		if err != nil {
			return nil, infraerrors.InternalServer("DECRYPT_SECRET_FAILED", "failed to decrypt saved access_key_secret")
		}
	}

	normalized := normalizeStoredConfig(storedMediaStorageConfig{
		Enabled:                   true,
		Region:                    firstNonEmpty(input.Region, existing.Region),
		Bucket:                    firstNonEmpty(input.Bucket, existing.Bucket),
		AccessKeyID:               firstNonEmpty(input.AccessKeyID, existing.AccessKeyID),
		Endpoint:                  firstNonEmpty(input.Endpoint, existing.Endpoint),
		InternalEndpoint:          input.InternalEndpoint,
		AccelerateEndpoint:        firstNonEmpty(input.AccelerateEndpoint, existing.AccelerateEndpoint),
		UplinkAccelerateEnabled:   input.UplinkAccelerateEnabled,
		DownlinkAccelerateEnabled: input.DownlinkAccelerateEnabled,
		PresignPutExpirySeconds:   input.PresignPutExpirySeconds,
		PresignGetExpirySeconds:   input.PresignGetExpirySeconds,
		RelayPresignGetExpirySec:  input.RelayPresignGetExpirySec,
		MaxUploadBytes:            input.MaxUploadBytes,
		MultipartThresholdBytes:   input.MultipartThresholdBytes,
	})

	client, err := aliyunoss.NewClient(aliyunoss.Config{
		Enabled:                   true,
		Region:                    normalized.Region,
		Bucket:                    normalized.Bucket,
		AccessKeyID:               normalized.AccessKeyID,
		AccessKeySecret:           secret,
		Endpoint:                  normalized.Endpoint,
		InternalEndpoint:          normalized.InternalEndpoint,
		AccelerateEndpoint:        normalized.AccelerateEndpoint,
		UplinkAccelerateEnabled:   normalized.UplinkAccelerateEnabled,
		DownlinkAccelerateEnabled: normalized.DownlinkAccelerateEnabled,
		PresignPutExpirySeconds:   normalized.PresignPutExpirySeconds,
		PresignGetExpirySeconds:   normalized.PresignGetExpirySeconds,
		RelayPresignGetExpirySec:  normalized.RelayPresignGetExpirySec,
		MaxUploadBytes:            normalized.MaxUploadBytes,
		MultipartThresholdBytes:   normalized.MultipartThresholdBytes,
	}, s.httpClient)
	if err != nil {
		return nil, infraerrors.BadRequest("OSS_CONFIG_INVALID", err.Error())
	}

	return client.ProbeThreeStages(ctx), nil
}

func validatePurpose(purpose string) (string, string, error) {
	switch strings.ToLower(strings.TrimSpace(purpose)) {
	case StorageUploadPurposeInput:
		return StorageUploadPurposeInput, "transit/inputs", nil
	case StorageUploadPurposeRelay:
		return StorageUploadPurposeRelay, "transit/relay", nil
	case StorageUploadPurposeThumb:
		return StorageUploadPurposeThumb, "meta/thumbs", nil
	default:
		return "", "", infraerrors.BadRequest("INVALID_UPLOAD_PURPOSE", "purpose must be one of input, relay, thumb")
	}
}

func sanitizeUploadExtension(filename string) string {
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(filename)))
	if len(ext) == 0 || len(ext) > 12 {
		return ""
	}
	for i := 1; i < len(ext); i++ {
		ch := ext[i]
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') {
			return ""
		}
	}
	return ext
}

// InitUpload 校验直传请求、检查防侧信道秒传或签发阿里云 OSS V4 上行直传 URL（单次或分片）。
func (s *OSSStorageService) InitUpload(ctx context.Context, userID int64, input InitUploadInput) (*InitUploadResponse, error) {
	if userID <= 0 {
		return nil, infraerrors.Unauthorized("UNAUTHORIZED", "authentication required")
	}
	purpose, prefix, err := validatePurpose(input.Purpose)
	if err != nil {
		return nil, err
	}
	shaHex := strings.ToLower(strings.TrimSpace(input.SHA256))
	headTailHex := strings.ToLower(strings.TrimSpace(input.HeadTailHash))
	if !sha256HexRegex.MatchString(shaHex) {
		return nil, infraerrors.BadRequest("INVALID_SHA256", "sha256 must be a 64-character hex string")
	}
	if !sha256HexRegex.MatchString(headTailHex) {
		return nil, infraerrors.BadRequest("INVALID_HEAD_TAIL_HASH", "head_tail_hash must be a 64-character hex string")
	}
	if input.SizeBytes <= 0 {
		return nil, infraerrors.BadRequest("INVALID_SIZE_BYTES", "size_bytes must be positive")
	}

	cfg, client, err := s.resolveRuntimeConfig(ctx)
	if err != nil {
		return nil, err
	}
	if input.SizeBytes > ossProtocolMaxObjectBytes {
		return nil, infraerrors.BadRequest("FILE_TOO_LARGE", fmt.Sprintf("size_bytes exceeds OSS object limit of %d bytes", ossProtocolMaxObjectBytes))
	}
	if cfg.MaxUploadBytes > 0 && input.SizeBytes > cfg.MaxUploadBytes {
		return nil, infraerrors.BadRequest("FILE_TOO_LARGE", fmt.Sprintf("size_bytes exceeds limit of %d bytes", cfg.MaxUploadBytes))
	}

	mimeType := strings.TrimSpace(input.MimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	filename := strings.TrimSpace(input.Filename)
	if len(filename) > 255 {
		filename = filename[:255]
	}

	expiry := time.Duration(cfg.PresignPutExpirySeconds) * time.Second
	now := time.Now().UTC()
	expiresAt := now.Add(expiry)
	sessionID := "upl_" + strings.ReplaceAll(uuid.NewString(), "-", "")

	// 防侧信道秒传：同时命中 purpose + sha256 + head_tail_hash + size_bytes 且服务端 HeadObject 确认对象未过期。
	if s.sessionRepo != nil {
		if dup, dupErr := s.sessionRepo.FindReadyDuplicate(ctx, purpose, shaHex, headTailHex, input.SizeBytes); dupErr == nil && dup != nil {
			head, headErr := client.HeadObject(ctx, dup.ObjectKey)
			if headErr == nil && head != nil && head.Exists && head.SizeBytes == input.SizeBytes {
				completedAt := now
				rec := &StorageUploadSessionRecord{
					SessionID:    sessionID,
					UserID:       userID,
					Purpose:      purpose,
					ObjectKey:    dup.ObjectKey,
					Filename:     filename,
					MimeType:     mimeType,
					SizeBytes:    input.SizeBytes,
					SHA256:       shaHex,
					HeadTailHash: headTailHex,
					UploadMode:   "single",
					ETag:         head.ETag,
					Accelerated:  cfg.UplinkAccelerateEnabled,
					InstantHit:   true,
					Status:       StorageUploadStatusReady,
					ExpiresAt:    expiresAt,
					CompletedAt:  &completedAt,
				}
				_ = s.sessionRepo.CreateSession(ctx, rec)
				return &InitUploadResponse{
					SessionID:   sessionID,
					ObjectKey:   dup.ObjectKey,
					InstantHit:  true,
					UploadMode:  "single",
					ExpiresAt:   expiresAt,
					Accelerated: cfg.UplinkAccelerateEnabled,
				}, nil
			}
		}
	}

	ext := sanitizeUploadExtension(filename)
	objectKey := fmt.Sprintf("%s/%s/%d/%s%s", prefix, now.Format("2006/01/02"), userID, strings.ReplaceAll(uuid.NewString(), "-", ""), ext)

	if input.SizeBytes <= cfg.MultipartThresholdBytes {
		presigned, signErr := client.PresignPut(objectKey, mimeType, input.SizeBytes, expiry)
		if signErr != nil {
			return nil, infraerrors.InternalServer("OSS_PRESIGN_FAILED", signErr.Error())
		}
		if s.sessionRepo != nil {
			rec := &StorageUploadSessionRecord{
				SessionID:    sessionID,
				UserID:       userID,
				Purpose:      purpose,
				ObjectKey:    objectKey,
				Filename:     filename,
				MimeType:     mimeType,
				SizeBytes:    input.SizeBytes,
				SHA256:       shaHex,
				HeadTailHash: headTailHex,
				UploadMode:   "single",
				Accelerated:  presigned.Accelerated,
				Status:       StorageUploadStatusPending,
				ExpiresAt:    presigned.ExpiresAt,
			}
			if err := s.sessionRepo.CreateSession(ctx, rec); err != nil {
				return nil, err
			}
		}
		return &InitUploadResponse{
			SessionID:   sessionID,
			ObjectKey:   objectKey,
			InstantHit:  false,
			UploadMode:  "single",
			PutURL:      presigned.URL,
			Headers:     presigned.Headers,
			ExpiresAt:   presigned.ExpiresAt,
			Accelerated: presigned.Accelerated,
		}, nil
	}

	// 大文件分片直传：服务端经内网初始化 multipart，再用上行加速通道签发各分片 PUT URL。
	uploadID, initErr := client.InitiateMultipartUpload(ctx, objectKey, mimeType)
	if initErr != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "OSS_INIT_MULTIPART_FAILED", initErr.Error())
	}
	partSize := minMultipartPartBytes
	if int64(math.Ceil(float64(input.SizeBytes)/float64(partSize))) > maxMultipartParts {
		partSize = int64(math.Ceil(float64(input.SizeBytes) / float64(maxMultipartParts)))
	}
	totalParts := int(math.Ceil(float64(input.SizeBytes) / float64(partSize)))
	partURLs := make([]UploadPartSignature, 0, totalParts)
	for i := 1; i <= totalParts; i++ {
		remaining := input.SizeBytes - int64(i-1)*partSize
		thisPartSize := partSize
		if remaining < thisPartSize {
			thisPartSize = remaining
		}
		partSig, signErr := client.PresignUploadPart(objectKey, uploadID, i, thisPartSize, expiry)
		if signErr != nil {
			return nil, infraerrors.InternalServer("OSS_PRESIGN_PART_FAILED", signErr.Error())
		}
		partURLs = append(partURLs, UploadPartSignature{
			PartNumber: i,
			URL:        partSig.URL,
			Headers:    partSig.Headers,
		})
	}

	if s.sessionRepo != nil {
		rec := &StorageUploadSessionRecord{
			SessionID:    sessionID,
			UserID:       userID,
			Purpose:      purpose,
			ObjectKey:    objectKey,
			Filename:     filename,
			MimeType:     mimeType,
			SizeBytes:    input.SizeBytes,
			SHA256:       shaHex,
			HeadTailHash: headTailHex,
			UploadMode:   "multipart",
			OSSUploadID:  uploadID,
			Accelerated:  cfg.UplinkAccelerateEnabled,
			Status:       StorageUploadStatusPending,
			ExpiresAt:    expiresAt,
		}
		if err := s.sessionRepo.CreateSession(ctx, rec); err != nil {
			return nil, err
		}
	}

	return &InitUploadResponse{
		SessionID:   sessionID,
		ObjectKey:   objectKey,
		InstantHit:  false,
		UploadMode:  "multipart",
		UploadID:    uploadID,
		PartSize:    partSize,
		PartURLs:    partURLs,
		ExpiresAt:   expiresAt,
		Accelerated: cfg.UplinkAccelerateEnabled,
	}, nil
}

// CompleteUpload 核验直传完成（分片合并 + 服务端 HeadObject 校验存在与大小一致）。
func (s *OSSStorageService) CompleteUpload(ctx context.Context, userID int64, sessionID string, input CompleteUploadInput) (*CompleteUploadResponse, error) {
	if s.sessionRepo == nil {
		return nil, infraerrors.InternalServer("UPLOAD_REPO_UNAVAILABLE", "upload session repository is not available")
	}
	session, err := s.sessionRepo.GetSessionByID(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return nil, err
	}
	if session == nil || session.UserID != userID {
		return nil, ErrOSSUploadSessionNotFound
	}
	if session.Status == StorageUploadStatusReady {
		return &CompleteUploadResponse{
			ObjectKey: session.ObjectKey,
			SizeBytes: session.SizeBytes,
			SHA256:    session.SHA256,
			Status:    StorageUploadStatusReady,
		}, nil
	}
	if time.Now().UTC().After(session.ExpiresAt) {
		return nil, ErrOSSUploadSessionExpired
	}

	_, client, err := s.resolveRuntimeConfig(ctx)
	if err != nil {
		return nil, err
	}

	etag := strings.Trim(strings.TrimSpace(input.ETag), "\"")
	if session.UploadMode == "multipart" {
		if len(input.Parts) == 0 {
			return nil, infraerrors.BadRequest("PARTS_REQUIRED", "parts list is required to complete multipart upload")
		}
		completedETag, err := client.CompleteMultipartUpload(ctx, session.ObjectKey, session.OSSUploadID, input.Parts)
		if err != nil {
			return nil, infraerrors.New(http.StatusBadGateway, "OSS_COMPLETE_MULTIPART_FAILED", err.Error())
		}
		if completedETag != "" {
			etag = completedETag
		}
	}

	head, err := client.HeadObject(ctx, session.ObjectKey)
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "OSS_HEAD_OBJECT_FAILED", err.Error())
	}
	if head == nil || !head.Exists || head.SizeBytes != session.SizeBytes {
		return nil, ErrOSSObjectNotUploaded
	}
	if head.ETag != "" {
		etag = head.ETag
	}

	if err := s.sessionRepo.MarkSessionReady(ctx, session.SessionID, etag); err != nil {
		return nil, err
	}

	return &CompleteUploadResponse{
		ObjectKey: session.ObjectKey,
		SizeBytes: session.SizeBytes,
		SHA256:    session.SHA256,
		Status:    StorageUploadStatusReady,
	}, nil
}

// PresignDownlinkGet 使用下行通道签发客户端下载预签名 URL。
func (s *OSSStorageService) PresignDownlinkGet(ctx context.Context, objectKey string, ttl time.Duration) (*aliyunoss.PresignedRequest, error) {
	cfg, client, err := s.resolveRuntimeConfig(ctx)
	if err != nil {
		return nil, err
	}
	if ttl <= 0 {
		ttl = time.Duration(cfg.PresignGetExpirySeconds) * time.Second
	}
	return client.PresignGet(objectKey, ttl)
}

// PresignRelayGet 为上游 AI 提供商签发短期抓取输入素材的预签名 URL。
func (s *OSSStorageService) PresignRelayGet(ctx context.Context, objectKey string) (*aliyunoss.PresignedRequest, error) {
	return s.PresignRelayGetWithTTL(ctx, objectKey, 0)
}

// PresignRelayGetWithTTL 为上游 AI 提供商签发指定有效期的抓取预签名 URL（视频输入素材推荐 2h=7200s）。
func (s *OSSStorageService) PresignRelayGetWithTTL(ctx context.Context, objectKey string, ttl time.Duration) (*aliyunoss.PresignedRequest, error) {
	cfg, client, err := s.resolveRuntimeConfig(ctx)
	if err != nil {
		return nil, err
	}
	if ttl <= 0 {
		ttl = time.Duration(cfg.RelayPresignGetExpirySec) * time.Second
	}
	return client.PresignRelayGet(objectKey, ttl)
}

// PresignUplinkPut 使用上行通道签发指定 Key 的短期直传 PUT URL（供协作 relay.upload_request 下发）。
func (s *OSSStorageService) PresignUplinkPut(ctx context.Context, objectKey, contentType string, sizeBytes int64, ttl time.Duration) (*aliyunoss.PresignedRequest, error) {
	cfg, client, err := s.resolveRuntimeConfig(ctx)
	if err != nil {
		return nil, err
	}
	if ttl <= 0 {
		ttl = time.Duration(cfg.PresignPutExpirySeconds) * time.Second
	}
	return client.PresignPut(objectKey, contentType, sizeBytes, ttl)
}

// HeadObject 服务端通道核验指定对象是否存在及大小。
func (s *OSSStorageService) HeadObject(ctx context.Context, objectKey string) (*aliyunoss.HeadObjectResult, error) {
	_, client, err := s.resolveRuntimeConfig(ctx)
	if err != nil {
		return nil, err
	}
	return client.HeadObject(ctx, objectKey)
}

// PutOutputObject 服务端通道将上游产物写入 transit/outputs/ 前缀。
// 优先内网通道；未配内网端点但开启上行加速时自动走全球加速端点；单次使用长超时并至少重试 3 次（共 4 次尝试），
// 遇超时后的 409 FileAlreadyExists 会通过 HeadObject 核验对象大小实现安全幂等。
func (s *OSSStorageService) PutOutputObject(ctx context.Context, objectKey, contentType string, body []byte) (string, error) {
	if !strings.HasPrefix(objectKey, "transit/outputs/") {
		return "", infraerrors.BadRequest("INVALID_OUTPUT_KEY", "output object_key must be under transit/outputs/")
	}
	cfg, client, err := s.resolveRuntimeConfig(ctx)
	if err != nil {
		return "", err
	}

	uploadClient := s.buildPutOutputHTTPClient()
	primaryEP, fallbackEP := resolvePutOutputEndpoints(cfg, client)

	s.mu.RLock()
	baseBackoff := s.putOutputRetryBackoff
	s.mu.RUnlock()
	if baseBackoff < 0 {
		baseBackoff = defaultPutOutputRetryBackoff
	}

	var lastErr error
	for attempt := 0; attempt <= defaultPutOutputMaxRetries; attempt++ {
		if attempt > 0 {
			wait := baseBackoff * time.Duration(1<<(attempt-1))
			if wait > 0 {
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					if lastErr != nil {
						return "", lastErr
					}
					return "", ctx.Err()
				case <-timer.C:
				}
			}
		}

		targetEP := primaryEP
		// 若优先走了全球加速端点且前几次均失败，最后一次尝试回退到标准端点做双通道兜底
		if attempt == defaultPutOutputMaxRetries && fallbackEP != "" {
			targetEP = fallbackEP
		}

		etag, putErr := client.PutObjectWithOptions(ctx, targetEP, objectKey, contentType, body, true, uploadClient)
		if putErr == nil {
			return etag, nil
		}
		lastErr = putErr

		var statusErr *aliyunoss.OSSStatusError
		if errors.As(putErr, &statusErr) {
			// 重试阶段若收到 409 FileAlreadyExists（上次超时前 OSS 可能已实际落盘），通过 HeadObject 核验大小实现幂等成功
			if attempt > 0 && statusErr.StatusCode == http.StatusConflict {
				if headRes, headErr := client.HeadObjectWithOptions(ctx, targetEP, objectKey, uploadClient); headErr == nil && headRes != nil && headRes.Exists && headRes.SizeBytes == int64(len(body)) {
					return headRes.ETag, nil
				}
			}
			// 确定性鉴权或参数错误（除 408/429 外）无需继续重试
			if statusErr.StatusCode == http.StatusUnauthorized || statusErr.StatusCode == http.StatusForbidden {
				return "", putErr
			}
		}

		if ctx.Err() != nil {
			return "", putErr
		}
		if attempt < defaultPutOutputMaxRetries {
			logger.LegacyPrintf("service.oss_storage", "[oss] put output attempt %d/%d failed (key=%s, bytes=%d, endpoint=%s): %v; retrying",
				attempt+1, defaultPutOutputMaxRetries+1, objectKey, len(body), targetEP, putErr)
		}
	}
	return "", lastErr
}

func resolvePutOutputEndpoints(cfg *aliyunoss.Config, client *aliyunoss.Client) (string, string) {
	serverEP := client.ServerEndpoint()
	if cfg == nil || !cfg.UplinkAccelerateEnabled {
		return serverEP, ""
	}
	uplinkEP := strings.TrimSpace(client.UplinkEndpoint())
	if uplinkEP == "" || strings.EqualFold(uplinkEP, serverEP) {
		return serverEP, ""
	}
	// 若已显式配置真实的 ECS 内网端点（含 -internal），继续优先内网并可将加速端点作为兜底；
	// 否则（未配内网，或内网填成了与公网相同的普通端点）优先走全球加速端点，末次重试回退标准公网端点。
	internalRaw := strings.ToLower(strings.TrimSpace(cfg.InternalEndpoint))
	if internalRaw != "" && strings.Contains(internalRaw, "-internal") {
		return serverEP, uplinkEP
	}
	return uplinkEP, serverEP
}

func (s *OSSStorageService) buildPutOutputHTTPClient() *http.Client {
	s.mu.RLock()
	base := s.httpClient
	customSet := s.customHTTPClientSet
	s.mu.RUnlock()

	timeout := defaultPutOutputTimeout
	var transport http.RoundTripper
	var checkRedirect func(req *http.Request, via []*http.Request) error
	if base != nil {
		transport = base.Transport
		checkRedirect = base.CheckRedirect
		// 若测试显式注入了带特定超时的自定义客户端，尊重其超时以便测试超时重试；生产默认 30s 放宽至 180s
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

// IsEnabled 返回当前 OSS 加速存储是否已开启配置。
func (s *OSSStorageService) IsEnabled(ctx context.Context) bool {
	stored, err := s.loadStoredConfig(ctx)
	if err != nil {
		return false
	}
	return stored.Enabled && stored.Bucket != "" && stored.Region != "" && stored.AccessKeyID != "" && stored.AccessKeySecretEncrypted != ""
}

// ValidateAllowedObjectKey 校验客户端提交的 object_key 是否处于允许的合法临时前缀，禁止路径穿越。
func ValidateAllowedObjectKey(objectKey string, allowedPrefixes ...string) bool {
	k := strings.TrimSpace(objectKey)
	if k == "" || strings.HasPrefix(k, "/") || strings.Contains(k, "..") || strings.Contains(k, "\\") {
		return false
	}
	if len(allowedPrefixes) == 0 {
		allowedPrefixes = []string{"transit/inputs/", "transit/outputs/", "transit/relay/", "meta/thumbs/"}
	}
	for _, p := range allowedPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}
