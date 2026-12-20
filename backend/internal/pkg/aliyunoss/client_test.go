//go:build unit

package aliyunoss

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// verifyAliyunOSSV4Request 严格按阿里云 OSS V4 (OSS4-HMAC-SHA256) 官方规范执行服务端验签：
// 服务端仅将 content-type、content-md5、x-oss-* 以及客户端显式声明在 AdditionalHeaders / x-oss-additional-headers 中的头
// 纳入 CanonicalHeaders 重算签名（host 不在默认头集合内，未显式声明必返 SignatureDoesNotMatch）。
func verifyAliyunOSSV4Request(r *http.Request, body []byte, accessKeyID, accessKeySecret, region string) error {
	shortRegion := NormalizeShortRegion(region)

	extractRequestHeader := func(lk string) (string, bool) {
		if lk == "host" {
			return strings.ToLower(strings.TrimSpace(r.Host)), r.Host != ""
		}
		if lk == "content-length" {
			if v := strings.TrimSpace(r.Header.Get("Content-Length")); v != "" {
				return v, true
			}
			if r.ContentLength >= 0 {
				return strconv.FormatInt(r.ContentLength, 10), true
			}
			return "", false
		}
		v := strings.TrimSpace(r.Header.Get(lk))
		if v == "" {
			return "", false
		}
		return v, true
	}

	buildServerCanonicalHeaders := func(additionalRaw string) (string, string, error) {
		signedMap := map[string]string{}
		// 1) 阿里云 V4 默认签名头：仅 content-type、content-md5、x-oss-*
		for k, vals := range r.Header {
			lk := strings.ToLower(strings.TrimSpace(k))
			if !isDefaultOSSV4SignedHeader(lk) {
				continue
			}
			if len(vals) > 0 && strings.TrimSpace(vals[0]) != "" {
				signedMap[lk] = strings.TrimSpace(vals[0])
			}
		}
		// 2) 客户端显式声明的附加签名头（AdditionalHeaders / x-oss-additional-headers）
		var normalizedAdditional []string
		if strings.TrimSpace(additionalRaw) != "" {
			seen := map[string]struct{}{}
			for _, rawName := range strings.Split(additionalRaw, ";") {
				lk := strings.ToLower(strings.TrimSpace(rawName))
				if lk == "" {
					continue
				}
				if _, dup := seen[lk]; dup {
					continue
				}
				seen[lk] = struct{}{}
				val, ok := extractRequestHeader(lk)
				if !ok {
					return "", "", fmt.Errorf("missing declared additional header %q", lk)
				}
				signedMap[lk] = val
				normalizedAdditional = append(normalizedAdditional, lk)
			}
		}
		sort.Strings(normalizedAdditional)

		keys := make([]string, 0, len(signedMap))
		for k := range signedMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		for _, k := range keys {
			b.WriteString(k)
			b.WriteByte(':')
			b.WriteString(signedMap[k])
			b.WriteByte('\n')
		}
		return b.String(), strings.Join(normalizedAdditional, ";"), nil
	}

	deriveKey := func(dateStamp string) []byte {
		kDate := hmacSHA256([]byte("aliyun_v4"+accessKeySecret), dateStamp)
		kRegion := hmacSHA256(kDate, shortRegion)
		kService := hmacSHA256(kRegion, "oss")
		return hmacSHA256(kService, ossV4RequestType)
	}

	// 模式一：URL 预签名模式
	q := r.URL.Query()
	if q.Get("x-oss-signature-version") != "" {
		if q.Get("x-oss-signature-version") != ossV4SignatureVersion {
			return fmt.Errorf("unexpected signature version %q", q.Get("x-oss-signature-version"))
		}
		cred := q.Get("x-oss-credential")
		isoDate := q.Get("x-oss-date")
		gotSig := q.Get("x-oss-signature")
		additionalRaw := q.Get("x-oss-additional-headers")
		if cred == "" || isoDate == "" || gotSig == "" {
			return fmt.Errorf("missing required presign query params")
		}
		credParts := strings.SplitN(cred, "/", 2)
		if len(credParts) != 2 || credParts[0] != accessKeyID {
			return fmt.Errorf("invalid x-oss-credential %q", cred)
		}
		scope := credParts[1]
		dateStamp := strings.SplitN(scope, "/", 2)[0]

		queryMap := make(map[string]string, len(q))
		for k, vals := range q {
			if k == "x-oss-signature" {
				continue
			}
			if len(vals) > 0 {
				queryMap[k] = vals[0]
			} else {
				queryMap[k] = ""
			}
		}
		canonicalQuery := buildCanonicalQuery(queryMap)
		canonicalHeaders, normalizedAdditional, err := buildServerCanonicalHeaders(additionalRaw)
		if err != nil {
			return err
		}
		canonicalReq := strings.Join([]string{
			strings.ToUpper(r.Method),
			r.URL.EscapedPath(),
			canonicalQuery,
			canonicalHeaders,
			normalizedAdditional,
			unsignedPayload,
		}, "\n")
		stringToSign := strings.Join([]string{
			ossV4SignatureVersion,
			isoDate,
			scope,
			sha256HexBytes([]byte(canonicalReq)),
		}, "\n")
		wantSig := hex.EncodeToString(hmacSHA256(deriveKey(dateStamp), stringToSign))
		if !hmac.Equal([]byte(wantSig), []byte(gotSig)) {
			return fmt.Errorf("SignatureDoesNotMatch (presign): canonicalReq=\n%s", canonicalReq)
		}
		return nil
	}

	// 模式二：Authorization Header 签名模式
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(auth, ossV4SignatureVersion+" ") {
		return fmt.Errorf("missing or invalid OSS4 Authorization header: %q", auth)
	}
	fields := map[string]string{}
	for _, part := range strings.Split(strings.TrimPrefix(auth, ossV4SignatureVersion+" "), ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 {
			fields[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}
	cred := fields["Credential"]
	gotSig := fields["Signature"]
	additionalRaw := fields["AdditionalHeaders"]
	isoDate := strings.TrimSpace(r.Header.Get("x-oss-date"))
	payloadHash := strings.TrimSpace(r.Header.Get("x-oss-content-sha256"))
	if cred == "" || gotSig == "" || isoDate == "" || payloadHash == "" {
		return fmt.Errorf("missing required OSS4 header auth fields")
	}
	if payloadHash != unsignedPayload {
		return fmt.Errorf("InvalidArgument: The x-oss-content-sha256 only supports UNSIGNED-PAYLOAD.")
	}
	credParts := strings.SplitN(cred, "/", 2)
	if len(credParts) != 2 || credParts[0] != accessKeyID {
		return fmt.Errorf("invalid Authorization Credential %q", cred)
	}
	scope := credParts[1]
	dateStamp := strings.SplitN(scope, "/", 2)[0]

	queryMap := make(map[string]string, len(q))
	for k, vals := range q {
		if len(vals) > 0 {
			queryMap[k] = vals[0]
		} else {
			queryMap[k] = ""
		}
	}
	canonicalQuery := buildCanonicalQuery(queryMap)
	canonicalHeaders, normalizedAdditional, err := buildServerCanonicalHeaders(additionalRaw)
	if err != nil {
		return err
	}
	canonicalReq := strings.Join([]string{
		strings.ToUpper(r.Method),
		r.URL.EscapedPath(),
		canonicalQuery,
		canonicalHeaders,
		normalizedAdditional,
		payloadHash,
	}, "\n")
	stringToSign := strings.Join([]string{
		ossV4SignatureVersion,
		isoDate,
		scope,
		sha256HexBytes([]byte(canonicalReq)),
	}, "\n")
	wantSig := hex.EncodeToString(hmacSHA256(deriveKey(dateStamp), stringToSign))
	if !hmac.Equal([]byte(wantSig), []byte(gotSig)) {
		return fmt.Errorf("SignatureDoesNotMatch (header): canonicalReq=\n%s", canonicalReq)
	}
	return nil
}

func TestClientThreeChannelIsolationAndV4Presign(t *testing.T) {
	client, err := NewClient(Config{
		Enabled:                   true,
		Region:                    "oss-cn-hangzhou",
		Bucket:                    "yingzo-transit",
		AccessKeyID:               "LTAI5tTestAK",
		AccessKeySecret:           "TestSecretValue123456",
		Endpoint:                  "https://oss-cn-hangzhou.aliyuncs.com:443",
		InternalEndpoint:          "oss-cn-hangzhou-internal.aliyuncs.com",
		AccelerateEndpoint:        "oss-accelerate.aliyuncs.com",
		UplinkAccelerateEnabled:   true,
		DownlinkAccelerateEnabled: false,
	}, nil)
	require.NoError(t, err)

	require.Equal(t, "https://oss-cn-hangzhou-internal.aliyuncs.com", client.ServerEndpoint())
	require.Equal(t, "https://oss-accelerate.aliyuncs.com", client.UplinkEndpoint())
	require.Equal(t, "https://oss-cn-hangzhou.aliyuncs.com:443", client.DownlinkEndpoint())

	putSig, err := client.PresignPut("transit/inputs/2026/01/01/u1/test.png", "image/png", 1024, 15*time.Minute)
	require.NoError(t, err)
	require.True(t, putSig.Accelerated)
	require.Equal(t, "image/png", putSig.Headers["Content-Type"])
	require.Equal(t, "1024", putSig.Headers["Content-Length"])
	require.Equal(t, "true", putSig.Headers["x-oss-forbid-overwrite"])

	parsedPut, err := url.Parse(putSig.URL)
	require.NoError(t, err)
	require.Equal(t, "yingzo-transit.oss-accelerate.aliyuncs.com", parsedPut.Host)
	require.Equal(t, "OSS4-HMAC-SHA256", parsedPut.Query().Get("x-oss-signature-version"))
	require.Contains(t, parsedPut.Query().Get("x-oss-credential"), "/cn-hangzhou/oss/aliyun_v4_request")
	require.NotEmpty(t, parsedPut.Query().Get("x-oss-signature"))
	require.Equal(t, "content-length;host", parsedPut.Query().Get("x-oss-additional-headers"))

	getSig, err := client.PresignGet("transit/outputs/2026/01/01/u1/out.mp4", 10*time.Minute)
	require.NoError(t, err)
	require.False(t, getSig.Accelerated)
	parsedGet, err := url.Parse(getSig.URL)
	require.NoError(t, err)
	// 验证默认 https:443 端口已被正确剥离
	require.Equal(t, "yingzo-transit.oss-cn-hangzhou.aliyuncs.com", parsedGet.Host)
	require.Equal(t, "OSS4-HMAC-SHA256", parsedGet.Query().Get("x-oss-signature-version"))
	require.Equal(t, "host", parsedGet.Query().Get("x-oss-additional-headers"))

	// 验证负向用例：若篡改移除 x-oss-additional-headers 中的 host（复现旧 bug），严格验签器必须拒绝
	tamperedQ := parsedGet.Query()
	tamperedQ.Del("x-oss-additional-headers")
	parsedGet.RawQuery = tamperedQ.Encode()
	badReq, err := http.NewRequest(http.MethodGet, parsedGet.String(), nil)
	require.NoError(t, err)
	badReq.Host = parsedGet.Host
	err = verifyAliyunOSSV4Request(badReq, nil, "LTAI5tTestAK", "TestSecretValue123456", "oss-cn-hangzhou")
	require.Error(t, err)
	require.Contains(t, err.Error(), "SignatureDoesNotMatch")

	// 验证负向用例：若服务端请求把 x-oss-content-sha256 设为 SHA-256 hex（复现阿里云 EC 0002-00000214），验签器必报 InvalidArgument
	badPayload := []byte("non-empty-payload")
	badHeaderReq, err := http.NewRequest(http.MethodPut, "https://yingzo-transit.oss-cn-hangzhou.aliyuncs.com/transit/outputs/test.bin", bytes.NewReader(badPayload))
	require.NoError(t, err)
	badHeaderReq.Host = "yingzo-transit.oss-cn-hangzhou.aliyuncs.com"
	badHeaderReq.Header.Set("x-oss-date", "20261211T000000Z")
	badHeaderReq.Header.Set("x-oss-content-sha256", sha256HexBytes(badPayload))
	badHeaderReq.Header.Set("Authorization", "OSS4-HMAC-SHA256 Credential=LTAI5tTestAK/20261211/cn-hangzhou/oss/aliyun_v4_request,AdditionalHeaders=host,Signature=deadbeef")
	err = verifyAliyunOSSV4Request(badHeaderReq, badPayload, "LTAI5tTestAK", "TestSecretValue123456", "oss-cn-hangzhou")
	require.Error(t, err)
	require.Contains(t, err.Error(), "InvalidArgument")
	require.Contains(t, err.Error(), "UNSIGNED-PAYLOAD")
}

func TestClientProbeThreeStagesAndMultipartZeroDelete(t *testing.T) {
	const (
		testAK     = "LTAI5tStrictV4AK"
		testSK     = "StrictV4SecretKey987654321"
		testRegion = "oss-cn-beijing"
	)

	var mu sync.Mutex
	objects := map[string][]byte{}
	deleteCalls := 0
	verifiedCalls := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodDelete {
			deleteCalls++
			w.WriteHeader(http.StatusForbidden)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if err := verifyAliyunOSSV4Request(r, body, testAK, testSK, testRegion); err != nil {
			if strings.Contains(err.Error(), "InvalidArgument") {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte("<Error><Code>InvalidArgument</Code><Message>" + err.Error() + "</Message><EC>0002-00000214</EC></Error>"))
				return
			}
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("<Error><Code>SignatureDoesNotMatch</Code><Message>" + err.Error() + "</Message></Error>"))
			return
		}
		verifiedCalls++

		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<ListBucketResult></ListBucketResult>`))
		case r.Method == http.MethodPost && r.URL.Query().Has("uploads"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>up-123</UploadId></InitiateMultipartUploadResult>`))
		case r.Method == http.MethodPost && r.URL.Query().Get("uploadId") == "up-123":
			objects[r.URL.Path] = []byte("merged-content")
			w.Header().Set("ETag", `"etag-final"`)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<CompleteMultipartUploadResult><ETag>"etag-final"</ETag></CompleteMultipartUploadResult>`))
		case r.Method == http.MethodPut:
			objects[r.URL.Path] = body
			w.Header().Set("ETag", `"etag-put"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodHead:
			data, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Header().Set("ETag", `"etag-final"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet:
			data, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Enabled:                   true,
		Region:                    testRegion,
		Bucket:                    "donebot",
		AccessKeyID:               testAK,
		AccessKeySecret:           testSK,
		Endpoint:                  srv.URL,
		InternalEndpoint:          srv.URL,
		AccelerateEndpoint:        srv.URL,
		UplinkAccelerateEnabled:   true,
		DownlinkAccelerateEnabled: true,
	}, srv.Client())
	require.NoError(t, err)

	// 1. 三段真实探活（ListObjectsV2 + PresignPut + PresignGet），每一段均通过严格 V4 验签
	probe := client.ProbeThreeStages(context.Background())
	require.True(t, probe.OK, "probe failed: %+v", probe)
	require.Equal(t, "ok", probe.Channels["server"].Status)
	require.Equal(t, "ok", probe.Channels["uplink"].Status)
	require.Equal(t, "ok", probe.Channels["downlink"].Status)
	require.Zero(t, deleteCalls, "OSS client must never call DeleteObject")

	// 2. PutObject 严格 V4 验签
	putETag, err := client.PutObject(context.Background(), "transit/outputs/2026/12/11/direct.png", "image/png", []byte("png-bytes"), true)
	require.NoError(t, err)
	require.Equal(t, "etag-put", putETag)

	// 3. 分片全链路：InitiateMultipartUpload + PresignUploadPart + CompleteMultipartUpload + HeadObject 均通过严格 V4 验签
	uploadID, err := client.InitiateMultipartUpload(context.Background(), "transit/inputs/a.mp4", "video/mp4")
	require.NoError(t, err)
	require.Equal(t, "up-123", uploadID)

	partData := []byte("part-1-payload")
	partSig, err := client.PresignUploadPart("transit/inputs/a.mp4", uploadID, 1, int64(len(partData)), 5*time.Minute)
	require.NoError(t, err)
	parsedPartURL, err := url.Parse(partSig.URL)
	require.NoError(t, err)
	require.Equal(t, "content-length;host", parsedPartURL.Query().Get("x-oss-additional-headers"))

	partReq, err := http.NewRequestWithContext(context.Background(), http.MethodPut, partSig.URL, bytes.NewReader(partData))
	require.NoError(t, err)
	for k, v := range partSig.Headers {
		partReq.Header.Set(k, v)
	}
	partReq.ContentLength = int64(len(partData))
	partResp, err := srv.Client().Do(partReq)
	require.NoError(t, err)
	_ = partResp.Body.Close()
	require.Equal(t, http.StatusOK, partResp.StatusCode)

	etag, err := client.CompleteMultipartUpload(context.Background(), "transit/inputs/a.mp4", uploadID, []CompletedPart{
		{PartNumber: 1, ETag: "etag-put"},
	})
	require.NoError(t, err)
	require.Equal(t, "etag-final", etag)

	head, err := client.HeadObject(context.Background(), "transit/inputs/a.mp4")
	require.NoError(t, err)
	require.True(t, head.Exists)
	require.Equal(t, int64(len("merged-content")), head.SizeBytes)

	// 确认 9 个独立 OSS 请求（Stage1 ListObjectsV2 + Stage1 PutObject + Stage2 PresignPut + Stage3 PresignGet + PutObject + InitMultipart + PresignUploadPart + CompleteMultipart + HeadObject）全部通过严格 V4 验签（含 UNSIGNED-PAYLOAD 铁律）！
	require.Equal(t, 9, verifiedCalls)
	require.Zero(t, deleteCalls)
}

func TestClientMultipartWithOptionsAndStatusError(t *testing.T) {
	const (
		testAK     = "LTAI5tOptAK"
		testSK     = "OptSecretKey123456789"
		testRegion = "oss-cn-hangzhou"
	)

	var altHits int
	altSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := verifyAliyunOSSV4Request(r, body, testAK, testSK, testRegion); err != nil {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<Error><Code>SignatureDoesNotMatch</Code></Error>`))
			return
		}
		altHits++
		q := r.URL.Query()
		switch {
		case r.Method == http.MethodPost && q.Has("uploads"):
			if strings.Contains(r.URL.Path, "fail-init") {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`<Error><Code>AccessDenied</Code><Message>denied</Message></Error>`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>alt-uid-1</UploadId></InitiateMultipartUploadResult>`))
		case r.Method == http.MethodPut && q.Get("uploadId") == "alt-uid-1":
			if q.Get("partNumber") == "2" {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`<Error><Code>ServiceUnavailable</Code><Message>busy</Message></Error>`))
				return
			}
			w.Header().Set("ETag", `"alt-part-1-etag"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && q.Get("uploadId") == "alt-uid-1":
			if strings.Contains(r.URL.Path, "fail-complete") {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`upstream gateway error`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<CompleteMultipartUploadResult><ETag>"alt-final-etag"</ETag></CompleteMultipartUploadResult>`))
		case r.Method == http.MethodHead:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`head forbidden`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer altSrv.Close()

	// 默认 serverEndpoint 指向无效地址，验证 WithOptions 确实走显式传入的 altSrv.URL 与自定义 httpClient
	client, err := NewClient(Config{
		Enabled:         true,
		Region:          testRegion,
		Bucket:          "release-bucket",
		AccessKeyID:     testAK,
		AccessKeySecret: testSK,
		Endpoint:        "http://127.0.0.1:1",
	}, &http.Client{Timeout: 50 * time.Millisecond})
	require.NoError(t, err)

	uploadID, err := client.InitiateMultipartUploadWithOptions(context.Background(), altSrv.URL, "client-releases/app.dmg", "application/octet-stream", altSrv.Client())
	require.NoError(t, err)
	require.Equal(t, "alt-uid-1", uploadID)

	partETag, err := client.UploadPartWithOptions(context.Background(), altSrv.URL, "client-releases/app.dmg", uploadID, 1, []byte("chunk-1"), altSrv.Client())
	require.NoError(t, err)
	require.Equal(t, "alt-part-1-etag", partETag)

	finalETag, err := client.CompleteMultipartUploadWithOptions(context.Background(), altSrv.URL, "client-releases/app.dmg", uploadID, []CompletedPart{{PartNumber: 1, ETag: partETag}}, altSrv.Client())
	require.NoError(t, err)
	require.Equal(t, "alt-final-etag", finalETag)

	// 验证全部 4 个方法非 2xx 均返回 *OSSStatusError
	_, err = client.InitiateMultipartUploadWithOptions(context.Background(), altSrv.URL, "client-releases/fail-init.dmg", "application/octet-stream", altSrv.Client())
	var statusErr *OSSStatusError
	require.True(t, errors.As(err, &statusErr))
	require.Equal(t, http.StatusForbidden, statusErr.StatusCode)
	require.Equal(t, "oss initiate multipart", statusErr.Operation)

	_, err = client.UploadPartWithOptions(context.Background(), altSrv.URL, "client-releases/app.dmg", uploadID, 2, []byte("chunk-2"), altSrv.Client())
	statusErr = nil
	require.True(t, errors.As(err, &statusErr))
	require.Equal(t, http.StatusServiceUnavailable, statusErr.StatusCode)
	require.Equal(t, "oss upload part 2", statusErr.Operation)

	_, err = client.CompleteMultipartUploadWithOptions(context.Background(), altSrv.URL, "client-releases/fail-complete.dmg", uploadID, []CompletedPart{{PartNumber: 1, ETag: partETag}}, altSrv.Client())
	statusErr = nil
	require.True(t, errors.As(err, &statusErr))
	require.Equal(t, http.StatusBadGateway, statusErr.StatusCode)
	require.Equal(t, "oss complete multipart", statusErr.Operation)

	_, err = client.HeadObjectWithOptions(context.Background(), altSrv.URL, "client-releases/app.dmg", altSrv.Client())
	statusErr = nil
	require.True(t, errors.As(err, &statusErr))
	require.Equal(t, http.StatusForbidden, statusErr.StatusCode)
	require.Equal(t, "oss head object", statusErr.Operation)

	require.Equal(t, 7, altHits)
}
