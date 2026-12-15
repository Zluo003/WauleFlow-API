//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type stubSettingRepoForTest struct {
	mu   sync.RWMutex
	data map[string]string
}

func newTestOSSSettingRepo() *stubSettingRepoForTest {
	return &stubSettingRepoForTest{data: map[string]string{}}
}

func (s *stubSettingRepoForTest) Get(ctx context.Context, key string) (*Setting, error) {
	v, err := s.GetValue(ctx, key)
	if err != nil {
		return nil, err
	}
	return &Setting{Key: key, Value: v}, nil
}

func (s *stubSettingRepoForTest) GetValue(_ context.Context, key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}

func (s *stubSettingRepoForTest) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = value
	return nil
}

func (s *stubSettingRepoForTest) GetMultiple(ctx context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range keys {
		if v, err := s.GetValue(ctx, k); err == nil {
			out[k] = v
		}
	}
	return out, nil
}

func (s *stubSettingRepoForTest) SetMultiple(ctx context.Context, settings map[string]string) error {
	for k, v := range settings {
		_ = s.Set(ctx, k, v)
	}
	return nil
}

func (s *stubSettingRepoForTest) GetAll(_ context.Context) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make(map[string]string, len(s.data))
	for k, v := range s.data {
		cp[k] = v
	}
	return cp, nil
}

func (s *stubSettingRepoForTest) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

type stubEncryptor struct{}

func (stubEncryptor) Encrypt(plaintext string) (string, error) { return "enc:" + plaintext, nil }
func (stubEncryptor) Decrypt(ciphertext string) (string, error) {
	return strings.TrimPrefix(ciphertext, "enc:"), nil
}

type stubUploadSessionRepo struct {
	mu       sync.Mutex
	sessions map[string]*StorageUploadSessionRecord
}

func newStubUploadSessionRepo() *stubUploadSessionRepo {
	return &stubUploadSessionRepo{sessions: map[string]*StorageUploadSessionRecord{}}
}

func (r *stubUploadSessionRepo) CreateSession(_ context.Context, s *StorageUploadSessionRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *s
	r.sessions[s.SessionID] = &cp
	return nil
}

func (r *stubUploadSessionRepo) GetSessionByID(_ context.Context, sessionID string) (*StorageUploadSessionRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[sessionID]
	if !ok {
		return nil, nil
	}
	cp := *s
	return &cp, nil
}

func (r *stubUploadSessionRepo) FindReadyDuplicate(_ context.Context, purpose, sha256Hex, headTailHash string, sizeBytes int64) (*StorageUploadSessionRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.sessions {
		if s.Status == StorageUploadStatusReady && s.Purpose == purpose && s.SHA256 == sha256Hex && s.HeadTailHash == headTailHash && s.SizeBytes == sizeBytes {
			cp := *s
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *stubUploadSessionRepo) MarkSessionReady(_ context.Context, sessionID, etag string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.sessions[sessionID]; ok {
		s.Status = StorageUploadStatusReady
		s.ETag = etag
		now := time.Now().UTC()
		s.CompletedAt = &now
	}
	return nil
}

func (r *stubUploadSessionRepo) ExistsReadyObjectForUser(_ context.Context, userID int64, objectKey string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.sessions {
		if s.UserID == userID && s.ObjectKey == objectKey && s.Status == StorageUploadStatusReady {
			return true, nil
		}
	}
	return false, nil
}

type stubInvalidator struct {
	published int
}

func (i *stubInvalidator) PublishOSSConfigInvalidated(_ context.Context) error {
	i.published++
	return nil
}
func (i *stubInvalidator) SubscribeOSSConfigInvalidation(_ context.Context, _ func()) func() {
	return func() {}
}

func TestOSSStorageServiceHotConfigAndDirectUploadFlow(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}

	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = body
			w.Header().Set("ETag", `"etag-single"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			data, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Header().Set("ETag", `"etag-single"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<ListBucketResult/>`))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ossSrv.Close()

	settings := newTestOSSSettingRepo()
	sessions := newStubUploadSessionRepo()
	invalidator := &stubInvalidator{}
	svc := NewOSSStorageService(settings, stubEncryptor{}, sessions, invalidator)
	svc.SetHTTPClient(ossSrv.Client())

	// 保存配置加密密钥并广播失效
	saved, err := svc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:                   true,
		Region:                    "oss-cn-hangzhou",
		Bucket:                    "unit-bucket",
		AccessKeyID:               "LTAI5tKey",
		AccessKeySecret:           "SuperSecretAccessKey123",
		Endpoint:                  ossSrv.URL,
		InternalEndpoint:          ossSrv.URL,
		AccelerateEndpoint:        ossSrv.URL,
		UplinkAccelerateEnabled:   true,
		DownlinkAccelerateEnabled: true,
		PresignPutExpirySeconds:   900,
		PresignGetExpirySeconds:   3600,
		RelayPresignGetExpirySec:  600,
		MaxUploadBytes:            500 * 1024 * 1024,
		MultipartThresholdBytes:   20 * 1024 * 1024,
	})
	require.NoError(t, err)
	require.True(t, saved.SecretConfigured)
	require.Equal(t, "Supe****y123", saved.MaskedAccessKeySecret)
	require.Equal(t, 1, invalidator.published)

	// 二次更新留空 secret 保留原密钥
	saved2, err := svc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:                   true,
		Region:                    "oss-cn-hangzhou",
		Bucket:                    "unit-bucket",
		AccessKeyID:               "LTAI5tKey",
		AccessKeySecret:           "",
		Endpoint:                  ossSrv.URL,
		InternalEndpoint:          ossSrv.URL,
		AccelerateEndpoint:        ossSrv.URL,
		UplinkAccelerateEnabled:   true,
		DownlinkAccelerateEnabled: true,
	})
	require.NoError(t, err)
	require.True(t, saved2.SecretConfigured)

	// 1. 客户端直传初始化 -> 真实 PUT 至模拟 OSS -> Complete HeadObject 核验
	sha := strings.Repeat("a", 64)
	hth := strings.Repeat("b", 64)
	payload := []byte("hello-direct-oss-media-bytes")

	initRes, err := svc.InitUpload(context.Background(), 42, InitUploadInput{
		Purpose:      "input",
		Filename:     "ref.png",
		MimeType:     "image/png",
		SizeBytes:    int64(len(payload)),
		SHA256:       sha,
		HeadTailHash: hth,
	})
	require.NoError(t, err)
	require.False(t, initRes.InstantHit)
	require.Equal(t, "single", initRes.UploadMode)
	require.True(t, strings.HasPrefix(initRes.ObjectKey, "transit/inputs/"))
	require.NotEmpty(t, initRes.PutURL)

	// 模拟客户端直接 PUT 到 OSS（零字节经过网关）
	putReq, err := http.NewRequest(http.MethodPut, initRes.PutURL, strings.NewReader(string(payload)))
	require.NoError(t, err)
	for k, v := range initRes.Headers {
		putReq.Header.Set(k, v)
	}
	putResp, err := ossSrv.Client().Do(putReq)
	require.NoError(t, err)
	_ = putResp.Body.Close()
	require.Equal(t, http.StatusOK, putResp.StatusCode)

	// CompleteUpload 经服务端 HeadObject 核验大小后标记 ready
	comp, err := svc.CompleteUpload(context.Background(), 42, initRes.SessionID, CompleteUploadInput{ETag: "etag-single"})
	require.NoError(t, err)
	require.Equal(t, "ready", comp.Status)
	require.Equal(t, initRes.ObjectKey, comp.ObjectKey)

	// 2. 相同 sha256 + head_tail_hash + size_bytes 触发防侧信道秒传
	dupRes, err := svc.InitUpload(context.Background(), 99, InitUploadInput{
		Purpose:      "input",
		Filename:     "same.png",
		MimeType:     "image/png",
		SizeBytes:    int64(len(payload)),
		SHA256:       sha,
		HeadTailHash: hth,
	})
	require.NoError(t, err)
	require.True(t, dupRes.InstantHit)
	require.Equal(t, initRes.ObjectKey, dupRes.ObjectKey)
}

func TestOSSStorageServiceUnlimitedMaxUploadBytesAndLargeMultipart(t *testing.T) {
	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// InitiateMultipartUpload: POST /<objectKey>?uploads
		if r.Method == http.MethodPost && r.URL.RawQuery == "uploads" {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>up_large_12345</UploadId></InitiateMultipartUploadResult>`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ossSrv.Close()

	settings := newTestOSSSettingRepo()
	sessions := newStubUploadSessionRepo()
	svc := NewOSSStorageService(settings, stubEncryptor{}, sessions, &stubInvalidator{})
	svc.SetHTTPClient(ossSrv.Client())

	// 1. 默认配置 MaxUploadBytes == 0（不限制单文件大小）
	defView, err := svc.GetAdminConfig(context.Background())
	require.NoError(t, err)
	require.Equal(t, int64(0), defView.MaxUploadBytes)

	// 2. 显式保存 MaxUploadBytes = 0（不回填 500MB）
	savedUnlimited, err := svc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:                   true,
		Region:                    "oss-cn-hangzhou",
		Bucket:                    "unit-bucket",
		AccessKeyID:               "LTAI5tKey",
		AccessKeySecret:           "SuperSecretAccessKey123",
		Endpoint:                  ossSrv.URL,
		InternalEndpoint:          ossSrv.URL,
		AccelerateEndpoint:        ossSrv.URL,
		UplinkAccelerateEnabled:   true,
		DownlinkAccelerateEnabled: true,
		MaxUploadBytes:            0,
		MultipartThresholdBytes:   20 * 1024 * 1024,
	})
	require.NoError(t, err)
	require.Equal(t, int64(0), savedUnlimited.MaxUploadBytes)

	// 3. MaxUploadBytes == 0 时支持 512 MB 与 2 GB 大文件自动分片初始化直传
	sha512 := strings.Repeat("c", 64)
	hth512 := strings.Repeat("d", 64)
	res512, err := svc.InitUpload(context.Background(), 101, InitUploadInput{
		Purpose:      "input",
		Filename:     "raw_4k_pack.mov",
		MimeType:     "video/quicktime",
		SizeBytes:    512 * 1024 * 1024,
		SHA256:       sha512,
		HeadTailHash: hth512,
	})
	require.NoError(t, err)
	require.Equal(t, "multipart", res512.UploadMode)
	require.Equal(t, int64(8*1024*1024), res512.PartSize)
	require.Len(t, res512.PartURLs, 64)

	sha2G := strings.Repeat("e", 64)
	hth2G := strings.Repeat("f", 64)
	res2G, err := svc.InitUpload(context.Background(), 101, InitUploadInput{
		Purpose:      "input",
		Filename:     "feature_film_2gb.mp4",
		MimeType:     "video/mp4",
		SizeBytes:    2 * 1024 * 1024 * 1024,
		SHA256:       sha2G,
		HeadTailHash: hth2G,
	})
	require.NoError(t, err)
	require.Equal(t, "multipart", res2G.UploadMode)
	require.Equal(t, int64(8*1024*1024), res2G.PartSize)
	require.Len(t, res2G.PartURLs, 256)

	// 超越阿里云 OSS 物理上限（48 TB）才返回 FILE_TOO_LARGE
	_, err = svc.InitUpload(context.Background(), 101, InitUploadInput{
		Purpose:      "input",
		Filename:     "too_huge.bin",
		MimeType:     "application/octet-stream",
		SizeBytes:    ossProtocolMaxObjectBytes + 1,
		SHA256:       sha2G,
		HeadTailHash: hth2G,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "exceeds OSS object limit")

	// 4. 管理员可配置大于 1 GB 的自定义上限（不再被硬编码截断为 1 GB），负数归零为无限制
	saved3G, err := svc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:          true,
		Region:           "oss-cn-hangzhou",
		Bucket:           "unit-bucket",
		AccessKeyID:      "LTAI5tKey",
		Endpoint:         ossSrv.URL,
		InternalEndpoint: ossSrv.URL,
		MaxUploadBytes:   3 * 1024 * 1024 * 1024,
	})
	require.NoError(t, err)
	require.Equal(t, int64(3*1024*1024*1024), saved3G.MaxUploadBytes)

	savedNeg, err := svc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:          true,
		Region:           "oss-cn-hangzhou",
		Bucket:           "unit-bucket",
		AccessKeyID:      "LTAI5tKey",
		Endpoint:         ossSrv.URL,
		InternalEndpoint: ossSrv.URL,
		MaxUploadBytes:   -100,
	})
	require.NoError(t, err)
	require.Equal(t, int64(0), savedNeg.MaxUploadBytes)

	// 5. 显式设置正上限 100 MB 时，超出 100 MB 仍拦截
	saved100M, err := svc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:          true,
		Region:           "oss-cn-hangzhou",
		Bucket:           "unit-bucket",
		AccessKeyID:      "LTAI5tKey",
		Endpoint:         ossSrv.URL,
		InternalEndpoint: ossSrv.URL,
		MaxUploadBytes:   100 * 1024 * 1024,
	})
	require.NoError(t, err)
	require.Equal(t, int64(100*1024*1024), saved100M.MaxUploadBytes)

	_, err = svc.InitUpload(context.Background(), 101, InitUploadInput{
		Purpose:      "input",
		Filename:     "over_100m.mp4",
		MimeType:     "video/mp4",
		SizeBytes:    101 * 1024 * 1024,
		SHA256:       sha512,
		HeadTailHash: hth512,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "exceeds limit")
}
