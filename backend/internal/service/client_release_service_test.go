package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyunoss"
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
