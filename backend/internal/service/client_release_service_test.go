package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyunoss"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type clientReleaseTestSettingRepo struct {
	mu   sync.RWMutex
	data map[string]string
}

func newClientReleaseTestSettingRepo() *clientReleaseTestSettingRepo {
	return &clientReleaseTestSettingRepo{data: map[string]string{}}
}

func (s *clientReleaseTestSettingRepo) Get(ctx context.Context, key string) (*Setting, error) {
	v, err := s.GetValue(ctx, key)
	if err != nil {
		return nil, err
	}
	return &Setting{Key: key, Value: v}, nil
}

func (s *clientReleaseTestSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}

func (s *clientReleaseTestSettingRepo) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = value
	return nil
}

func (s *clientReleaseTestSettingRepo) GetMultiple(ctx context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range keys {
		if v, err := s.GetValue(ctx, k); err == nil {
			out[k] = v
		}
	}
	return out, nil
}

func (s *clientReleaseTestSettingRepo) SetMultiple(ctx context.Context, settings map[string]string) error {
	for k, v := range settings {
		_ = s.Set(ctx, k, v)
	}
	return nil
}

func (s *clientReleaseTestSettingRepo) GetAll(_ context.Context) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make(map[string]string, len(s.data))
	for k, v := range s.data {
		cp[k] = v
	}
	return cp, nil
}

func (s *clientReleaseTestSettingRepo) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

type clientReleaseTestEncryptor struct{}

func (clientReleaseTestEncryptor) Encrypt(plaintext string) (string, error) {
	return "enc:" + plaintext, nil
}

func (clientReleaseTestEncryptor) Decrypt(ciphertext string) (string, error) {
	return strings.TrimPrefix(ciphertext, "enc:"), nil
}

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestClientReleaseServiceDedicatedOSSAndEndToEndFlow(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	multipartUploads := map[string]map[int][]byte{}
	probePaths := []string{}
	uploadSeq := 0

	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		q := r.URL.Query()
		switch r.Method {
		case http.MethodPost:
			if q.Has("uploads") {
				uploadSeq++
				uid := fmt.Sprintf("uid-%d", uploadSeq)
				multipartUploads[uid] = map[int][]byte{}
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusOK)
				_, _ = fmt.Fprintf(w, `<InitiateMultipartUploadResult><UploadId>%s</UploadId></InitiateMultipartUploadResult>`, uid)
				return
			}
			if uid := q.Get("uploadId"); uid != "" {
				partsMap := multipartUploads[uid]
				var combined bytes.Buffer
				for i := 1; i <= len(partsMap); i++ {
					_, _ = combined.Write(partsMap[i])
				}
				objects[r.URL.Path] = combined.Bytes()
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`<CompleteMultipartUploadResult><ETag>"etag-complete"</ETag></CompleteMultipartUploadResult>`))
				return
			}
			w.WriteHeader(http.StatusBadRequest)
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			if uid := q.Get("uploadId"); uid != "" {
				partNum, _ := strconv.Atoi(q.Get("partNumber"))
				if multipartUploads[uid] == nil {
					multipartUploads[uid] = map[int][]byte{}
				}
				multipartUploads[uid][partNum] = body
				w.Header().Set("ETag", fmt.Sprintf(`"etag-part-%d"`, partNum))
				w.WriteHeader(http.StatusOK)
				return
			}
			objects[r.URL.Path] = body
			if strings.Contains(r.URL.Path, "/_probe/") {
				probePaths = append(probePaths, r.URL.Path)
			}
			w.Header().Set("ETag", `"etag-single"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			data, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Header().Set("ETag", `"etag-obj"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			if data, ok := objects[r.URL.Path]; ok {
				w.Header().Set("Content-Length", strconv.Itoa(len(data)))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<ListBucketResult/>`))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ossSrv.Close()

	settings := newClientReleaseTestSettingRepo()
	// 预先放一个素材加速存储配置，确认客户端分发配置绝对不覆盖、不复用它
	require.NoError(t, settings.Set(context.Background(), SettingKeyMediaStorageConfig, `{"bucket":"media-transit-bucket","enabled":true}`))

	svc := NewClientReleaseService(settings, clientReleaseTestEncryptor{})
	svc.SetHTTPClient(ossSrv.Client())

	// 1. 保存客户端专用 OSS 配置（独立 Bucket）
	savedCfg, err := svc.UpdateOSSAdminConfig(context.Background(), UpdateClientReleaseOSSConfigInput{
		Enabled:                 true,
		Region:                  "oss-cn-hangzhou",
		Bucket:                  "wauleflow-client-releases-bucket",
		AccessKeyID:             "LTAI5tClientKey",
		AccessKeySecret:         "ClientReleaseSecretXYZ987",
		Endpoint:                ossSrv.URL,
		InternalEndpoint:        ossSrv.URL,
		AccelerateEndpoint:      ossSrv.URL,
		ObjectPrefix:            "client-releases",
		PresignPutExpirySeconds: 1800,
		PresignGetExpirySeconds: 3600,
		MultipartThresholdBytes: 8 * 1024 * 1024, // 8 MB 以便在单测中覆盖分片中继路径
	})
	require.NoError(t, err)
	require.True(t, savedCfg.Enabled)
	require.True(t, savedCfg.SecretConfigured)
	require.Equal(t, "Clie****Z987", savedCfg.MaskedAccessKeySecret)
	require.Equal(t, "wauleflow-client-releases-bucket", savedCfg.Bucket)

	// 验证素材存储配置毫发无损
	mediaRaw, err := settings.GetValue(context.Background(), SettingKeyMediaStorageConfig)
	require.NoError(t, err)
	require.Contains(t, mediaRaw, "media-transit-bucket")

	// 2. 三通道连通性探测应落到独立 prefix 下
	probeRes, err := svc.TestOSSAdminConfig(context.Background(), UpdateClientReleaseOSSConfigInput{
		Region:                  "oss-cn-hangzhou",
		Bucket:                  "wauleflow-client-releases-bucket",
		AccessKeyID:             "LTAI5tClientKey",
		Endpoint:                ossSrv.URL,
		InternalEndpoint:        ossSrv.URL,
		AccelerateEndpoint:      ossSrv.URL,
		ObjectPrefix:            "client-releases",
		UplinkAccelerateEnabled: false,
	})
	require.NoError(t, err)
	require.True(t, probeRes.OK)
	require.NotEmpty(t, probePaths)
	require.True(t, strings.Contains(probePaths[0], "/client-releases/_probe/"))

	// 3. 辅助上传函数（走 InitUpload + RelayUploadPart + CompleteUpload）
	uploadViaRelay := func(target, version, filename string, payload []byte) ClientReleaseAsset {
		t.Helper()
		initResp, initErr := svc.InitUpload(context.Background(), InitClientReleaseUploadInput{
			Target:    target,
			Version:   version,
			Filename:  filename,
			MimeType:  "application/octet-stream",
			SizeBytes: int64(len(payload)),
			SHA256:    sha256HexBytes(payload),
		})
		require.NoError(t, initErr)

		if initResp.UploadMode == "single" {
			etag, relayErr := svc.RelayUploadPart(context.Background(), initResp.SessionID, 1, payload)
			require.NoError(t, relayErr)
			comp, compErr := svc.CompleteUpload(context.Background(), initResp.SessionID, CompleteClientReleaseUploadInput{ETag: etag})
			require.NoError(t, compErr)
			return ClientReleaseAsset{
				Filename:  comp.Filename,
				ObjectKey: comp.ObjectKey,
				SizeBytes: comp.SizeBytes,
				SHA256:    comp.SHA256,
			}
		}

		parts := make([]aliyunoss.CompletedPart, 0, initResp.PartCount)
		partSize := int(initResp.PartSize)
		for partNo := 1; partNo <= initResp.PartCount; partNo++ {
			start := (partNo - 1) * partSize
			end := start + partSize
			if end > len(payload) {
				end = len(payload)
			}
			etag, relayErr := svc.RelayUploadPart(context.Background(), initResp.SessionID, partNo, payload[start:end])
			require.NoError(t, relayErr)
			parts = append(parts, aliyunoss.CompletedPart{PartNumber: partNo, ETag: etag})
		}
		comp, compErr := svc.CompleteUpload(context.Background(), initResp.SessionID, CompleteClientReleaseUploadInput{Parts: parts})
		require.NoError(t, compErr)
		return ClientReleaseAsset{
			Filename:  comp.Filename,
			ObjectKey: comp.ObjectKey,
			SizeBytes: comp.SizeBytes,
			SHA256:    comp.SHA256,
		}
	}

	// 4. 上传并发布 macOS Apple Silicon（单文件 DMG + 超过 8MB 的分片 .app.tar.zst + checksum.json）
	macDmg := []byte("fake-dmg-binary-macos-arm64")
	macTarZst := bytes.Repeat([]byte("Z"), 9*1024*1024+123) // > 8MB，触发 multipart 中继
	macDmgAsset := uploadViaRelay(ClientTargetMacOSArm64, "0.16.48", "macos-arm64-WauleFlow.dmg", macDmg)
	macArchiveAsset := uploadViaRelay(ClientTargetMacOSArm64, "0.16.48", "stable-macos-arm64-WauleFlow.app.tar.zst", macTarZst)

	macChecksumJSON := fmt.Sprintf(`{"hash":"abc123mac","tarSha256":"%s","tarSize":249826816}`, sha256HexBytes([]byte("decompressed-tar")))
	macUpdateJSON := `{"schemaVersion":1,"identifier":"com.wauleflow.desktop","channel":"stable","version":"0.16.48","hash":"abc123mac","platform":"macos","arch":"arm64","artifact":{"file":"stable-macos-arm64-WauleFlow.app.tar.zst"}}`

	macRec, err := svc.PublishRelease(context.Background(), PublishClientReleaseInput{
		Target:       ClientTargetMacOSArm64,
		Version:      "0.16.48",
		ReleaseNotes: "macOS Apple Silicon 首版上线",
		Installer:    &macDmgAsset,
		Updater: &PublishClientReleaseUpdaterInput{
			Archive:      macArchiveAsset,
			ChecksumJSON: macChecksumJSON,
			UpdateJSON:   macUpdateJSON,
		},
	})
	require.NoError(t, err)
	require.Equal(t, "0.16.48", macRec.Version)
	require.Equal(t, "abc123mac", macRec.Hash)
	require.Equal(t, "dmg", macRec.Installer.Kind)

	// 5. 上传并发布 Windows x64 两个版本（验证跨历史版本 .patch 检索与版本切换回滚）
	winExeV1 := []byte("fake-win-installer-v1")
	winTarV1 := []byte("fake-win-archive-v1")
	winPatchV1 := []byte("fake-win-patch-from-oldhash")
	winExeV1Asset := uploadViaRelay(ClientTargetWinX64, "0.16.48", "WauleFlow-Setup.exe", winExeV1)
	winTarV1Asset := uploadViaRelay(ClientTargetWinX64, "0.16.48", "stable-win-x64-WauleFlow.tar.zst", winTarV1)
	winPatchV1Asset := uploadViaRelay(ClientTargetWinX64, "0.16.48", "stable-win-x64-oldhash001.patch", winPatchV1)

	winRec1, err := svc.PublishRelease(context.Background(), PublishClientReleaseInput{
		Target:       ClientTargetWinX64,
		Version:      "0.16.48",
		Hash:         "winhash001",
		ReleaseNotes: "Windows x64 0.16.48",
		Installer:    &winExeV1Asset,
		Updater: &PublishClientReleaseUpdaterInput{
			Archive: winTarV1Asset,
			Patches: []ClientReleaseAsset{winPatchV1Asset},
		},
	})
	require.NoError(t, err)

	winExeV2 := []byte("fake-win-installer-v2")
	winTarV2 := []byte("fake-win-archive-v2")
	winExeV2Asset := uploadViaRelay(ClientTargetWinX64, "0.16.49", "WauleFlow-0.16.49-Setup.exe", winExeV2)
	winTarV2Asset := uploadViaRelay(ClientTargetWinX64, "0.16.49", "stable-win-x64-WauleFlow.tar.zst", winTarV2)
	winRec2, err := svc.PublishRelease(context.Background(), PublishClientReleaseInput{
		Target:       ClientTargetWinX64,
		Version:      "0.16.49",
		Hash:         "winhash002",
		ReleaseNotes: "Windows x64 0.16.49",
		Installer:    &winExeV2Asset,
		Updater: &PublishClientReleaseUpdaterInput{
			Archive: winTarV2Asset,
		},
	})
	require.NoError(t, err)
	require.NotEqual(t, winRec1.ID, winRec2.ID)

	// 6. 验证公开 /latest
	latest, err := svc.GetPublicLatest(context.Background())
	require.NoError(t, err)
	require.True(t, latest.MacOSArm64.Available)
	require.Equal(t, "0.16.48", latest.MacOSArm64.Version)
	require.Equal(t, "/api/v1/client-releases/download/macos-arm64", latest.MacOSArm64.DownloadURL)
	require.True(t, latest.WinX64.Available)
	require.Equal(t, "0.16.49", latest.WinX64.Version)

	// 7. 验证公开 /download/:target 预签名 URL 包含 attachment filename
	macDL, err := svc.ResolveInstallerDownloadURL(context.Background(), ClientTargetMacOSArm64)
	require.NoError(t, err)
	parsedMacDL, err := url.Parse(macDL)
	require.NoError(t, err)
	require.Contains(t, parsedMacDL.Query().Get("response-content-disposition"), "WauleFlow-0.16.48-macos-arm64.dmg")

	// 8. 验证公开 /updates/:filename（update.json / checksum.json / .tar.zst / 跨历史版本 .patch）
	macUpdRes, err := svc.ResolveUpdateFile(context.Background(), "stable-macos-arm64-update.json")
	require.NoError(t, err)
	var manifest map[string]any
	require.NoError(t, json.Unmarshal(macUpdRes.InlineBody, &manifest))
	require.Equal(t, "0.16.48", manifest["version"])
	require.Equal(t, "abc123mac", manifest["hash"])

	macChecksumRes, err := svc.ResolveUpdateFile(context.Background(), "stable-macos-arm64-checksum.json")
	require.NoError(t, err)
	require.Contains(t, string(macChecksumRes.InlineBody), `"hash":"abc123mac"`)

	macArchiveRes, err := svc.ResolveUpdateFile(context.Background(), "stable-macos-arm64-WauleFlow.app.tar.zst")
	require.NoError(t, err)
	require.NotEmpty(t, macArchiveRes.RedirectURL)

	// 即使 Windows 当前生效是 0.16.49，依然能检索到 0.16.48 附带的增量补丁
	patchRes, err := svc.ResolveUpdateFile(context.Background(), "stable-win-x64-oldhash001.patch")
	require.NoError(t, err)
	require.NotEmpty(t, patchRes.RedirectURL)

	// 9. 验证一键切换回滚版本（不删除记录）与平台开关生效
	_, err = svc.SetActiveRelease(context.Background(), ClientTargetWinX64, winRec1.ID)
	require.NoError(t, err)
	latestAfterRollback, err := svc.GetPublicLatest(context.Background())
	require.NoError(t, err)
	require.Equal(t, "0.16.48", latestAfterRollback.WinX64.Version)

	_, err = svc.UpdateTargetToggles(context.Background(), ClientTargetWinX64, false, false)
	require.NoError(t, err)
	_, err = svc.ResolveInstallerDownloadURL(context.Background(), ClientTargetWinX64)
	require.ErrorIs(t, err, ErrClientReleaseNotFound)
	_, err = svc.ResolveUpdateFile(context.Background(), "stable-win-x64-update.json")
	require.ErrorIs(t, err, ErrClientReleaseNotFound)
}

type failingDecryptEncryptor struct{}

func (failingDecryptEncryptor) Encrypt(plaintext string) (string, error) {
	return "enc:" + plaintext, nil
}

func (failingDecryptEncryptor) Decrypt(_ string) (string, error) {
	return "", errors.New("cipher: message authentication failed")
}

func TestClientReleaseUploadPreferModeAndPartSize(t *testing.T) {
	var initMultipartCalls atomic.Int32
	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Query().Has("uploads") {
			initMultipartCalls.Add(1)
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>uid-pref-1</UploadId></InitiateMultipartUploadResult>`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ossSrv.Close()

	// 验证生产默认长超时客户端为 180s
	defaultSvc := NewClientReleaseService(nil, nil)
	require.Equal(t, 180*time.Second, defaultSvc.buildUploadHTTPClient().Timeout)

	settings := newClientReleaseTestSettingRepo()
	svc := NewClientReleaseService(settings, clientReleaseTestEncryptor{})
	svc.SetHTTPClient(ossSrv.Client())

	// MultipartThresholdBytes 传 2MB 时应被规范化到新下限 4MB
	savedCfg, err := svc.UpdateOSSAdminConfig(context.Background(), UpdateClientReleaseOSSConfigInput{
		Enabled:                 true,
		Region:                  "oss-cn-hangzhou",
		Bucket:                  "client-rel-bucket",
		AccessKeyID:             "LTAI5tPrefKey",
		AccessKeySecret:         "PrefSecretKey999999",
		Endpoint:                ossSrv.URL,
		MultipartThresholdBytes: 2 * 1024 * 1024,
	})
	require.NoError(t, err)
	require.Equal(t, int64(4*1024*1024), savedCfg.MultipartThresholdBytes)

	dummyHash := strings.Repeat("a", 64)

	// 1. prefer_mode="single"：20MB 大文件直接签发 single 预签名 PUT，绝不调用 InitiateMultipartUpload
	singleResp, err := svc.InitUpload(context.Background(), InitClientReleaseUploadInput{
		Target:     ClientTargetMacOSArm64,
		Version:    "0.1.10",
		Filename:   "macos-arm64-WauleFlow.dmg",
		MimeType:   "application/octet-stream",
		SizeBytes:  20 * 1024 * 1024,
		SHA256:     dummyHash,
		PreferMode: "single",
	})
	require.NoError(t, err)
	require.Equal(t, "single", singleResp.UploadMode)
	require.NotEmpty(t, singleResp.PutURL)
	require.Equal(t, 1, singleResp.PartCount)
	require.Equal(t, int64(20*1024*1024), singleResp.PartSize)
	require.Zero(t, initMultipartCalls.Load(), "prefer_mode=single must not call InitiateMultipartUpload")

	// 2. 超过 32MB 的 single 会话若走中继，返回清晰 400 提示改用 multipart
	hugeSingleResp, err := svc.InitUpload(context.Background(), InitClientReleaseUploadInput{
		Target:     ClientTargetMacOSArm64,
		Version:    "0.1.10",
		Filename:   "macos-arm64-WauleFlow-huge.dmg",
		MimeType:   "application/octet-stream",
		SizeBytes:  40 * 1024 * 1024,
		SHA256:     dummyHash,
		PreferMode: "single",
	})
	require.NoError(t, err)
	require.Equal(t, "single", hugeSingleResp.UploadMode)
	_, err = svc.RelayUploadPart(context.Background(), hugeSingleResp.SessionID, 1, []byte("small-chunk"))
	require.Error(t, err)
	statusCode, statusBody := infraerrors.ToHTTP(err)
	require.Equal(t, http.StatusBadRequest, statusCode)
	require.Contains(t, statusBody.Message, "multipart")

	// 3. prefer_mode="multipart"：即使文件仅 6MB（小于 16MB），也强制走 4MB 分片上传（2 片）
	mpResp, err := svc.InitUpload(context.Background(), InitClientReleaseUploadInput{
		Target:     ClientTargetMacOSArm64,
		Version:    "0.1.10",
		Filename:   "stable-macos-arm64-WauleFlow.app.tar.zst",
		MimeType:   "application/octet-stream",
		SizeBytes:  6 * 1024 * 1024,
		SHA256:     dummyHash,
		PreferMode: "multipart",
	})
	require.NoError(t, err)
	require.Equal(t, "multipart", mpResp.UploadMode)
	require.Equal(t, int64(4*1024*1024), mpResp.PartSize)
	require.Equal(t, 2, mpResp.PartCount)
	require.Equal(t, "uid-pref-1", mpResp.UploadID)
	require.Equal(t, int32(1), initMultipartCalls.Load())

	// 4. 非法 prefer_mode 拒绝 400
	_, err = svc.InitUpload(context.Background(), InitClientReleaseUploadInput{
		Target:     ClientTargetMacOSArm64,
		Version:    "0.1.10",
		Filename:   "bad.dmg",
		SizeBytes:  1024,
		SHA256:     dummyHash,
		PreferMode: "invalid-mode",
	})
	require.Error(t, err)
	code, _ := infraerrors.ToHTTP(err)
	require.Equal(t, http.StatusBadRequest, code)
}

func TestClientReleaseUploadUsesAccelerateEndpointWhenNoInternal(t *testing.T) {
	var stdHits atomic.Int32
	var accelHits atomic.Int32
	var mu sync.Mutex
	objects := map[string]int{}

	stdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		stdHits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer stdSrv.Close()

	accelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accelHits.Add(1)
		q := r.URL.Query()
		switch {
		case r.Method == http.MethodPost && q.Has("uploads"):
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>uid-accel-1</UploadId></InitiateMultipartUploadResult>`))
		case r.Method == http.MethodPut && q.Get("uploadId") == "uid-accel-1":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			objects[r.URL.Path] += len(body)
			mu.Unlock()
			w.Header().Set("ETag", `"etag-accel-p1"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && q.Get("uploadId") == "uid-accel-1":
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<CompleteMultipartUploadResult><ETag>"etag-accel-final"</ETag></CompleteMultipartUploadResult>`))
		case r.Method == http.MethodHead:
			mu.Lock()
			sz, ok := objects[r.URL.Path]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(sz))
			w.Header().Set("ETag", `"etag-accel-final"`)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer accelSrv.Close()

	settings := newClientReleaseTestSettingRepo()
	svc := NewClientReleaseService(settings, clientReleaseTestEncryptor{})
	svc.SetHTTPClient(accelSrv.Client())
	svc.SetUploadRetryBackoff(5 * time.Millisecond)

	_, err := svc.UpdateOSSAdminConfig(context.Background(), UpdateClientReleaseOSSConfigInput{
		Enabled:                 true,
		Region:                  "oss-cn-hangzhou",
		Bucket:                  "client-accel-bucket",
		AccessKeyID:             "LTAI5tAccelKey",
		AccessKeySecret:         "AccelSecret123456789",
		Endpoint:                stdSrv.URL,
		InternalEndpoint:        "", // 未配内网端点
		AccelerateEndpoint:      accelSrv.URL,
		UplinkAccelerateEnabled: true,
	})
	require.NoError(t, err)

	payload := []byte("accelerate-multipart-payload")
	initResp, err := svc.InitUpload(context.Background(), InitClientReleaseUploadInput{
		Target:     ClientTargetMacOSArm64,
		Version:    "0.1.10",
		Filename:   "macos-arm64-WauleFlow.dmg",
		MimeType:   "application/octet-stream",
		SizeBytes:  int64(len(payload)),
		SHA256:     sha256HexBytes(payload),
		PreferMode: "multipart",
	})
	require.NoError(t, err)
	require.Equal(t, "uid-accel-1", initResp.UploadID)

	etag, err := svc.RelayUploadPart(context.Background(), initResp.SessionID, 1, payload)
	require.NoError(t, err)
	require.Equal(t, "etag-accel-p1", etag)

	comp, err := svc.CompleteUpload(context.Background(), initResp.SessionID, CompleteClientReleaseUploadInput{
		Parts: []aliyunoss.CompletedPart{{PartNumber: 1, ETag: etag}},
	})
	require.NoError(t, err)
	require.Equal(t, StorageUploadStatusReady, comp.Status)

	// InitUpload + RelayUploadPart + CompleteMultipart + HeadObject 共 4 次请求应全部走加速端点，0 次打标准端点
	require.Equal(t, int32(4), accelHits.Load())
	require.Equal(t, int32(0), stdHits.Load())
}

func TestClientReleaseRelayTimeoutRetryAndFallbackEndpoint(t *testing.T) {
	var accelPart1Attempts atomic.Int32
	var accelPart2Attempts atomic.Int32
	var stdPart2Attempts atomic.Int32
	var singlePutAttempts atomic.Int32

	stdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Query().Get("partNumber") == "2" {
			stdPart2Attempts.Add(1)
			w.Header().Set("ETag", `"etag-std-fallback-p2"`)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer stdSrv.Close()

	singlePayload := []byte("single-idempotent-409-payload")
	accelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.Method == http.MethodPost && q.Has("uploads"):
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>uid-retry-1</UploadId></InitiateMultipartUploadResult>`))
		case r.Method == http.MethodPut && q.Get("uploadId") == "uid-retry-1":
			if q.Get("partNumber") == "1" {
				attempt := accelPart1Attempts.Add(1)
				if attempt <= 2 {
					// 前两次超时触发 Client.Timeout
					time.Sleep(220 * time.Millisecond)
					return
				}
				w.Header().Set("ETag", `"etag-retry-p1-ok"`)
				w.WriteHeader(http.StatusOK)
				return
			}
			if q.Get("partNumber") == "2" {
				accelPart2Attempts.Add(1)
				// 加速端点持续超时，迫使末次（第 4 次）尝试回退至标准端点 stdSrv
				time.Sleep(220 * time.Millisecond)
				return
			}
		case r.Method == http.MethodPut && q.Get("uploadId") == "":
			attempt := singlePutAttempts.Add(1)
			if attempt == 1 {
				// 模拟首次 PutObject 超时但 OSS 实际已落盘
				time.Sleep(220 * time.Millisecond)
				return
			}
			// 第 2 次收到 409 FileAlreadyExists
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`<Error><Code>FileAlreadyExists</Code><Message>already exists</Message></Error>`))
		case r.Method == http.MethodHead:
			w.Header().Set("Content-Length", strconv.Itoa(len(singlePayload)))
			w.Header().Set("ETag", `"etag-single-409-head"`)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer accelSrv.Close()

	settings := newClientReleaseTestSettingRepo()
	svc := NewClientReleaseService(settings, clientReleaseTestEncryptor{})
	svc.SetHTTPClient(&http.Client{Timeout: 80 * time.Millisecond})
	svc.SetUploadRetryBackoff(10 * time.Millisecond)

	_, err := svc.UpdateOSSAdminConfig(context.Background(), UpdateClientReleaseOSSConfigInput{
		Enabled:                 true,
		Region:                  "oss-cn-hangzhou",
		Bucket:                  "client-retry-bucket",
		AccessKeyID:             "LTAI5tRetryKey",
		AccessKeySecret:         "RetrySecret123456789",
		Endpoint:                stdSrv.URL,
		InternalEndpoint:        "",
		AccelerateEndpoint:      accelSrv.URL,
		UplinkAccelerateEnabled: true,
	})
	require.NoError(t, err)

	// 场景 A & B：5MB 分片会话（2 片：4MB + 1MB）
	initResp, err := svc.InitUpload(context.Background(), InitClientReleaseUploadInput{
		Target:     ClientTargetMacOSArm64,
		Version:    "0.1.10",
		Filename:   "macos-arm64-WauleFlow.dmg",
		MimeType:   "application/octet-stream",
		SizeBytes:  5 * 1024 * 1024,
		SHA256:     strings.Repeat("b", 64),
		PreferMode: "multipart",
	})
	require.NoError(t, err)
	require.Equal(t, 2, initResp.PartCount)

	// Part 1：前 2 次超时，第 3 次在加速端点成功
	etag1, err := svc.RelayUploadPart(context.Background(), initResp.SessionID, 1, bytes.Repeat([]byte("A"), 1024))
	require.NoError(t, err)
	require.Equal(t, "etag-retry-p1-ok", etag1)
	require.Equal(t, int32(3), accelPart1Attempts.Load())

	// Part 2：加速端点前 3 次全超时，第 4 次末次尝试回退标准端点成功
	etag2, err := svc.RelayUploadPart(context.Background(), initResp.SessionID, 2, bytes.Repeat([]byte("B"), 1024))
	require.NoError(t, err)
	require.Equal(t, "etag-std-fallback-p2", etag2)
	require.Equal(t, int32(3), accelPart2Attempts.Load())
	require.Equal(t, int32(1), stdPart2Attempts.Load())

	// 场景 C：single 模式首试超时 + 二试 409 -> 自动 HeadObject 校验大小幂等成功
	singleInit, err := svc.InitUpload(context.Background(), InitClientReleaseUploadInput{
		Target:     ClientTargetWinX64,
		Version:    "0.1.10",
		Filename:   "WauleFlow-Setup.exe",
		MimeType:   "application/octet-stream",
		SizeBytes:  int64(len(singlePayload)),
		SHA256:     sha256HexBytes(singlePayload),
		PreferMode: "single",
	})
	require.NoError(t, err)
	singleETag, err := svc.RelayUploadPart(context.Background(), singleInit.SessionID, 1, singlePayload)
	require.NoError(t, err)
	require.Equal(t, "etag-single-409-head", singleETag)
	require.Equal(t, int32(2), singlePutAttempts.Load())
}

func TestClientReleaseStructuredErrors_TimeoutStatusAndSecretDecrypt(t *testing.T) {
	// 1. 重试耗尽仍超时 -> 504 CLIENT_RELEASE_OSS_TIMEOUT（含操作阶段、分片号与脱敏端点，绝非 500 internal error）
	var timeoutAttempts atomic.Int32
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Query().Has("uploads") {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>uid-to-1</UploadId></InitiateMultipartUploadResult>`))
			return
		}
		timeoutAttempts.Add(1)
		time.Sleep(220 * time.Millisecond)
	}))
	defer slowSrv.Close()

	slowHost := sanitizeOSSEndpointHost(slowSrv.URL)
	settings := newClientReleaseTestSettingRepo()
	svc := NewClientReleaseService(settings, clientReleaseTestEncryptor{})
	svc.SetHTTPClient(&http.Client{Timeout: 60 * time.Millisecond})
	svc.SetUploadRetryBackoff(5 * time.Millisecond)

	_, err := svc.UpdateOSSAdminConfig(context.Background(), UpdateClientReleaseOSSConfigInput{
		Enabled:         true,
		Region:          "oss-cn-hangzhou",
		Bucket:          "timeout-bucket",
		AccessKeyID:     "LTAI5tTimeoutKey",
		AccessKeySecret: "TopSecretNeverLeak999",
		Endpoint:        slowSrv.URL,
	})
	require.NoError(t, err)

	initResp, err := svc.InitUpload(context.Background(), InitClientReleaseUploadInput{
		Target:     ClientTargetMacOSArm64,
		Version:    "0.1.10",
		Filename:   "macos-arm64-WauleFlow.dmg",
		SizeBytes:  6 * 1024 * 1024,
		SHA256:     strings.Repeat("c", 64),
		PreferMode: "multipart",
	})
	require.NoError(t, err)

	_, err = svc.RelayUploadPart(context.Background(), initResp.SessionID, 1, bytes.Repeat([]byte("X"), 512))
	require.Error(t, err)
	require.Equal(t, int32(4), timeoutAttempts.Load(), "timeout must attempt initial + 3 retries = 4 times")

	statusCode, body := infraerrors.ToHTTP(err)
	require.Equal(t, http.StatusGatewayTimeout, statusCode)
	require.Equal(t, "CLIENT_RELEASE_OSS_TIMEOUT", body.Reason)
	require.Contains(t, body.Message, "转发第 1/2 分片")
	require.Contains(t, body.Message, slowHost)
	require.NotContains(t, body.Message, "TopSecretNeverLeak999")
	require.NotEqual(t, "internal error", body.Message)

	// 2. OSS 403 AccessDenied -> 立即失败不重试 -> 502 CLIENT_RELEASE_OSS_UPLOAD_FAILED（含 HTTP 状态与摘要，不泄密）
	var forbiddenAttempts atomic.Int32
	forbidSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		forbiddenAttempts.Add(1)
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<Error><Code>AccessDenied</Code><Message>You have no right to access this object</Message></Error>`))
	}))
	defer forbidSrv.Close()

	settings2 := newClientReleaseTestSettingRepo()
	svc2 := NewClientReleaseService(settings2, clientReleaseTestEncryptor{})
	svc2.SetHTTPClient(forbidSrv.Client())
	svc2.SetUploadRetryBackoff(5 * time.Millisecond)

	_, err = svc2.UpdateOSSAdminConfig(context.Background(), UpdateClientReleaseOSSConfigInput{
		Enabled:         true,
		Region:          "oss-cn-hangzhou",
		Bucket:          "forbid-bucket",
		AccessKeyID:     "LTAI5tForbidKey",
		AccessKeySecret: "TopSecretForbid888",
		Endpoint:        forbidSrv.URL,
	})
	require.NoError(t, err)

	_, err = svc2.InitUpload(context.Background(), InitClientReleaseUploadInput{
		Target:     ClientTargetMacOSArm64,
		Version:    "0.1.10",
		Filename:   "macos-arm64-WauleFlow.dmg",
		SizeBytes:  6 * 1024 * 1024,
		SHA256:     strings.Repeat("d", 64),
		PreferMode: "multipart",
	})
	require.Error(t, err)
	require.Equal(t, int32(1), forbiddenAttempts.Load(), "403 AccessDenied must not retry")

	statusCode2, body2 := infraerrors.ToHTTP(err)
	require.Equal(t, http.StatusBadGateway, statusCode2)
	require.Equal(t, "CLIENT_RELEASE_OSS_UPLOAD_FAILED", body2.Reason)
	require.Contains(t, body2.Message, "初始化分片上传")
	require.Contains(t, body2.Message, "HTTP 403")
	require.Contains(t, body2.Message, "AccessDenied")
	require.Contains(t, body2.Message, sanitizeOSSEndpointHost(forbidSrv.URL))
	require.NotContains(t, body2.Message, "TopSecretForbid888")

	// 3. 密钥解密失败 -> CLIENT_RELEASE_OSS_SECRET_DECRYPT_FAILED（明确中文指引，不泄露密文）
	settings3 := newClientReleaseTestSettingRepo()
	rawCfg, marshalErr := json.Marshal(storedClientReleaseOSSConfig{
		Enabled:                  true,
		Region:                   "oss-cn-hangzhou",
		Bucket:                   "decrypt-bucket",
		AccessKeyID:              "LTAI5tDecryptKey",
		AccessKeySecretEncrypted: "enc:raw-secret-ciphertext-should-not-leak",
		Endpoint:                 forbidSrv.URL,
	})
	require.NoError(t, marshalErr)
	require.NoError(t, settings3.Set(context.Background(), SettingKeyClientReleaseOSSConfig, string(rawCfg)))

	svc3 := NewClientReleaseService(settings3, failingDecryptEncryptor{})
	_, err = svc3.InitUpload(context.Background(), InitClientReleaseUploadInput{
		Target:    ClientTargetMacOSArm64,
		Version:   "0.1.10",
		Filename:  "macos-arm64-WauleFlow.dmg",
		SizeBytes: 1024,
		SHA256:    strings.Repeat("e", 64),
	})
	require.Error(t, err)
	statusCode3, body3 := infraerrors.ToHTTP(err)
	require.Equal(t, http.StatusInternalServerError, statusCode3)
	require.Equal(t, "CLIENT_RELEASE_OSS_SECRET_DECRYPT_FAILED", body3.Reason)
	require.Contains(t, body3.Message, "TOTP_ENCRYPTION_KEY")
	require.NotContains(t, body3.Message, "raw-secret-ciphertext-should-not-leak")
}
