package aliyunoss

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ossV4SignatureVersion = "OSS4-HMAC-SHA256"
	ossV4RequestType      = "aliyun_v4_request"
	unsignedPayload       = "UNSIGNED-PAYLOAD"
)

// Config 描述阿里云 OSS 三通道隔离配置。
type Config struct {
	Enabled                   bool   `json:"enabled"`
	Region                    string `json:"region"`
	Bucket                    string `json:"bucket"`
	AccessKeyID               string `json:"access_key_id"`
	AccessKeySecret           string `json:"access_key_secret,omitempty"`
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

// PresignedRequest 描述签发给客户端的直传/直连预签名 URL 与必带请求头。
type PresignedRequest struct {
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers,omitempty"`
	ExpiresAt   time.Time         `json:"expires_at"`
	Accelerated bool              `json:"accelerated"`
	Endpoint    string            `json:"endpoint"`
}

// HeadObjectResult 描述服务端 HeadObject 核验结果。
type HeadObjectResult struct {
	Exists       bool
	SizeBytes    int64
	ETag         string
	ContentType  string
	LastModified string
	StatusCode   int
}

// CompletedPart 描述分片上传完成时提交的分片序号与 ETag。
type CompletedPart struct {
	PartNumber int    `json:"part_number"`
	ETag       string `json:"etag"`
}

// ChannelProbeResult 描述单个通道的连通性探测结果。
type ChannelProbeResult struct {
	Key       string `json:"key"`
	Status    string `json:"status"` // "ok" | "error" | "skipped"
	Endpoint  string `json:"endpoint,omitempty"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
	Message   string `json:"message,omitempty"`
}

// ThreeStageProbeResult 描述三段真实连通性探测汇总。
type ThreeStageProbeResult struct {
	OK       bool                          `json:"ok"`
	Message  string                        `json:"message,omitempty"`
	Channels map[string]ChannelProbeResult `json:"channels"`
}

// Client 封装严格三通道隔离的阿里云 OSS 客户端。
// 绝对红线：类型层面不暴露任何 DeleteObject / DeleteMultipleObjects 方法。
type Client struct {
	cfg            Config
	httpClient     *http.Client
	serverEndpoint string
	uplinkEndpoint string
	downlinkEP     string
	nowFunc        func() time.Time
}

// NewClient 构造三通道隔离客户端。
func NewClient(cfg Config, httpClient *http.Client) (*Client, error) {
	if strings.TrimSpace(cfg.Bucket) == "" {
		return nil, errors.New("oss bucket is required")
	}
	if strings.TrimSpace(cfg.Region) == "" {
		return nil, errors.New("oss region is required")
	}
	if strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.AccessKeySecret) == "" {
		return nil, errors.New("oss access_key_id and access_key_secret are required")
	}
	stdEndpoint := normalizeEndpointURL(cfg.Endpoint, cfg.Region)
	if stdEndpoint == "" {
		return nil, errors.New("oss endpoint is required")
	}
	serverEP := normalizeEndpointURL(cfg.InternalEndpoint, "")
	if serverEP == "" {
		serverEP = stdEndpoint
	}
	accelEP := normalizeEndpointURL(cfg.AccelerateEndpoint, "")
	if accelEP == "" {
		accelEP = "https://oss-accelerate.aliyuncs.com"
	}

	uplinkEP := stdEndpoint
	if cfg.UplinkAccelerateEnabled {
		uplinkEP = accelEP
	}
	downlinkEP := stdEndpoint
	if cfg.DownlinkAccelerateEnabled {
		downlinkEP = accelEP
	}

	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}

	return &Client{
		cfg:            cfg,
		httpClient:     httpClient,
		serverEndpoint: serverEP,
		uplinkEndpoint: uplinkEP,
		downlinkEP:     downlinkEP,
		nowFunc:        time.Now,
	}, nil
}

// ServerEndpoint 返回服务端通道端点（优先 ECS 内网，绝不用于客户端预签名）。
func (c *Client) ServerEndpoint() string { return c.serverEndpoint }

// UplinkEndpoint 返回客户端上行直传预签名端点。
func (c *Client) UplinkEndpoint() string { return c.uplinkEndpoint }

// DownlinkEndpoint 返回客户端下行下载预签名端点。
func (c *Client) DownlinkEndpoint() string { return c.downlinkEP }

// NormalizeShortRegion 将 oss-cn-hangzhou 规范化为 OSS V4 Credential Scope 使用的 cn-hangzhou。
func NormalizeShortRegion(region string) string {
	r := strings.TrimSpace(strings.ToLower(region))
	return strings.TrimPrefix(r, "oss-")
}

func normalizeEndpointURL(raw, region string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if strings.TrimSpace(region) == "" {
			return ""
		}
		short := NormalizeShortRegion(region)
		return fmt.Sprintf("https://oss-%s.aliyuncs.com", short)
	}
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		trimmed = "https://" + trimmed
	}
	return strings.TrimRight(trimmed, "/")
}

func isLocalOrIPHost(host string) bool {
	h := host
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		h = parsedHost
	}
	if strings.EqualFold(h, "localhost") {
		return true
	}
	return net.ParseIP(h) != nil
}

// buildTargetURL 构建 virtual-host 风格 URL（本地/IP 测试端点保持原 host 并走 path 路由以支持 httptest）。
func (c *Client) buildTargetURL(endpoint, objectKey string) (rawURL string, hostHeader string, canonicalURI string, err error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", "", "", fmt.Errorf("invalid oss endpoint %q: %w", endpoint, err)
	}
	if (strings.EqualFold(u.Scheme, "https") && u.Port() == "443") ||
		(strings.EqualFold(u.Scheme, "http") && u.Port() == "80") {
		u.Host = u.Hostname()
	}
	cleanKey := strings.TrimLeft(objectKey, "/")
	escapedKey := escapeOSSPath(cleanKey)
	encodedBucket := ossURLEncode(c.cfg.Bucket)

	if isLocalOrIPHost(u.Host) {
		pathPart := "/" + encodedBucket
		if escapedKey != "" {
			pathPart += "/" + escapedKey
		}
		u.Path = pathPart
		return u.String(), u.Host, pathPart, nil
	}

	targetHost := u.Host
	bucketPrefix := c.cfg.Bucket + "."
	if !strings.HasPrefix(strings.ToLower(targetHost), strings.ToLower(bucketPrefix)) {
		targetHost = bucketPrefix + targetHost
	}
	u.Host = targetHost
	if escapedKey == "" {
		u.Path = "/"
		canonicalURI = "/" + encodedBucket + "/"
	} else {
		u.Path = "/" + escapedKey
		canonicalURI = "/" + encodedBucket + "/" + escapedKey
	}
	return u.String(), targetHost, canonicalURI, nil
}

func escapeOSSPath(key string) string {
	if key == "" {
		return ""
	}
	segments := strings.Split(key, "/")
	for i, seg := range segments {
		segments[i] = ossURLEncode(seg)
	}
	return strings.Join(segments, "/")
}

func ossURLEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if (ch >= 'A' && ch <= 'Z') ||
			(ch >= 'a' && ch <= 'z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '-' || ch == '_' || ch == '.' || ch == '~' {
			_ = b.WriteByte(ch)
		} else {
			fmt.Fprintf(&b, "%%%02X", ch)
		}
	}
	return b.String()
}

func buildCanonicalQuery(params map[string]string) string {
	if len(params) == 0 {
		return ""
	}
	type encodedPair struct {
		key    string
		val    string
		hasVal bool
	}
	items := make([]encodedPair, 0, len(params))
	for k, v := range params {
		items = append(items, encodedPair{
			key:    ossURLEncode(k),
			val:    ossURLEncode(v),
			hasVal: v != "",
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].key != items[j].key {
			return items[i].key < items[j].key
		}
		return items[i].val < items[j].val
	})
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if !item.hasVal {
			parts = append(parts, item.key)
		} else {
			parts = append(parts, item.key+"="+item.val)
		}
	}
	return strings.Join(parts, "&")
}

// isDefaultOSSV4SignedHeader 判定请求头是否属于阿里云 OSS V4 默认签名头。
// 按阿里云 OSS4-HMAC-SHA256 官方规范，默认签名头仅包含 content-type、content-md5 与 x-oss-*；
// host 不属于默认签名头，只要进入 CanonicalHeaders 就必须同步声明在 AdditionalHeaders / x-oss-additional-headers 中。
func isDefaultOSSV4SignedHeader(lk string) bool {
	return lk == "content-type" || lk == "content-md5" || strings.HasPrefix(lk, "x-oss-")
}

// buildCanonicalAndAdditionalHeaders 按字典序构造 CanonicalHeaders 与去重后的 AdditionalHeaders 列表。
func buildCanonicalAndAdditionalHeaders(lowerHeaders map[string]string) (canonicalHeaders string, additionalHeaders string) {
	headerKeys := make([]string, 0, len(lowerHeaders))
	for k := range lowerHeaders {
		headerKeys = append(headerKeys, k)
	}
	sort.Strings(headerKeys)

	var canonicalBuilder strings.Builder
	additionalNames := make([]string, 0, len(headerKeys))
	for _, k := range headerKeys {
		_, _ = canonicalBuilder.WriteString(k)
		_ = canonicalBuilder.WriteByte(':')
		_, _ = canonicalBuilder.WriteString(lowerHeaders[k])
		_ = canonicalBuilder.WriteByte('\n')
		if !isDefaultOSSV4SignedHeader(k) {
			additionalNames = append(additionalNames, k)
		}
	}
	return canonicalBuilder.String(), strings.Join(additionalNames, ";")
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (c *Client) deriveSigningKey(dateStamp string) []byte {
	shortRegion := NormalizeShortRegion(c.cfg.Region)
	kDate := hmacSHA256([]byte("aliyun_v4"+c.cfg.AccessKeySecret), dateStamp)
	kRegion := hmacSHA256(kDate, shortRegion)
	kService := hmacSHA256(kRegion, "oss")
	return hmacSHA256(kService, ossV4RequestType)
}

func (c *Client) signPresignURL(
	method string,
	endpoint string,
	accelerated bool,
	objectKey string,
	extraQuery map[string]string,
	signedHeaders map[string]string,
	expiry time.Duration,
) (*PresignedRequest, error) {
	if expiry < time.Second {
		expiry = 60 * time.Second
	}
	if expiry > 7*24*time.Hour {
		expiry = 7 * 24 * time.Hour
	}

	now := c.nowFunc().UTC()
	dateStamp := now.Format("20060102")
	isoDate := now.Format("20060102T150405Z")
	shortRegion := NormalizeShortRegion(c.cfg.Region)
	scope := fmt.Sprintf("%s/%s/oss/%s", dateStamp, shortRegion, ossV4RequestType)
	expiresSec := int(expiry.Seconds())

	baseURL, hostHeader, canonicalURI, err := c.buildTargetURL(endpoint, objectKey)
	if err != nil {
		return nil, err
	}

	// 规范化签名请求头（host 非 OSS V4 默认头，计入 CanonicalHeaders 时必须同步写入 x-oss-additional-headers）
	lowerHeaders := map[string]string{
		"host": strings.ToLower(hostHeader),
	}
	returnHeaders := make(map[string]string, len(signedHeaders))
	for k, v := range signedHeaders {
		lk := strings.ToLower(strings.TrimSpace(k))
		tv := strings.TrimSpace(v)
		if lk == "" || tv == "" {
			continue
		}
		lowerHeaders[lk] = tv
		returnHeaders[k] = tv
	}
	canonicalHeadersStr, additionalHeadersStr := buildCanonicalAndAdditionalHeaders(lowerHeaders)

	queryParams := make(map[string]string, len(extraQuery)+6)
	for k, v := range extraQuery {
		queryParams[k] = v
	}
	queryParams["x-oss-signature-version"] = ossV4SignatureVersion
	queryParams["x-oss-credential"] = c.cfg.AccessKeyID + "/" + scope
	queryParams["x-oss-date"] = isoDate
	queryParams["x-oss-expires"] = strconv.Itoa(expiresSec)
	if additionalHeadersStr != "" {
		queryParams["x-oss-additional-headers"] = additionalHeadersStr
	}

	canonicalQuery := buildCanonicalQuery(queryParams)
	canonicalReq := strings.Join([]string{
		strings.ToUpper(method),
		canonicalURI,
		canonicalQuery,
		canonicalHeadersStr,
		additionalHeadersStr,
		unsignedPayload,
	}, "\n")

	stringToSign := strings.Join([]string{
		ossV4SignatureVersion,
		isoDate,
		scope,
		sha256HexBytes([]byte(canonicalReq)),
	}, "\n")
	sig := hex.EncodeToString(hmacSHA256(c.deriveSigningKey(dateStamp), stringToSign))
	queryParams["x-oss-signature"] = sig

	finalURL := baseURL + "?" + buildCanonicalQuery(queryParams)
	return &PresignedRequest{
		URL:         finalURL,
		Headers:     returnHeaders,
		ExpiresAt:   now.Add(expiry),
		Accelerated: accelerated,
		Endpoint:    endpoint,
	}, nil
}

// PresignPut 使用上行通道签发客户端单次 PUT 直传 URL（强制签入 Content-Type、Content-Length、x-oss-forbid-overwrite）。
func (c *Client) PresignPut(objectKey, contentType string, contentLength int64, expiry time.Duration) (*PresignedRequest, error) {
	if strings.TrimSpace(objectKey) == "" {
		return nil, errors.New("object_key is required")
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "application/octet-stream"
	}
	if contentLength <= 0 {
		return nil, errors.New("content_length must be positive")
	}
	headers := map[string]string{
		"Content-Type":           contentType,
		"Content-Length":         strconv.FormatInt(contentLength, 10),
		"x-oss-forbid-overwrite": "true",
	}
	return c.signPresignURL(http.MethodPut, c.uplinkEndpoint, c.cfg.UplinkAccelerateEnabled, objectKey, nil, headers, expiry)
}

// PresignUploadPart 使用上行通道签发客户端分片直传 URL。
func (c *Client) PresignUploadPart(objectKey, uploadID string, partNumber int, partSize int64, expiry time.Duration) (*PresignedRequest, error) {
	if strings.TrimSpace(objectKey) == "" || strings.TrimSpace(uploadID) == "" {
		return nil, errors.New("object_key and upload_id are required")
	}
	if partNumber < 1 || partNumber > 10000 {
		return nil, errors.New("part_number must be in [1, 10000]")
	}
	headers := map[string]string{}
	if partSize > 0 {
		headers["Content-Length"] = strconv.FormatInt(partSize, 10)
	}
	query := map[string]string{
		"partNumber": strconv.Itoa(partNumber),
		"uploadId":   uploadID,
	}
	return c.signPresignURL(http.MethodPut, c.uplinkEndpoint, c.cfg.UplinkAccelerateEnabled, objectKey, query, headers, expiry)
}

// PresignGetWithQuery 使用下行通道签发带自定义查询参数（如 response-content-disposition）的下载预签名 URL。
func (c *Client) PresignGetWithQuery(objectKey string, extraQuery map[string]string, expiry time.Duration) (*PresignedRequest, error) {
	if strings.TrimSpace(objectKey) == "" {
		return nil, errors.New("object_key is required")
	}
	return c.signPresignURL(http.MethodGet, c.downlinkEP, c.cfg.DownlinkAccelerateEnabled, objectKey, extraQuery, nil, expiry)
}

// PresignGet 使用下行通道签发客户端下载预签名 URL。
func (c *Client) PresignGet(objectKey string, expiry time.Duration) (*PresignedRequest, error) {
	return c.PresignGetWithQuery(objectKey, nil, expiry)
}

// PresignRelayGet 为上游 AI 模型提供商签发短期抓取输入参考素材的预签名 URL。
func (c *Client) PresignRelayGet(objectKey string, expiry time.Duration) (*PresignedRequest, error) {
	if expiry <= 0 {
		sec := c.cfg.RelayPresignGetExpirySec
		if sec <= 0 {
			sec = 600
		}
		expiry = time.Duration(sec) * time.Second
	}
	return c.PresignGet(objectKey, expiry)
}

// OSSStatusError 表示 OSS HTTP 接口返回的非 2xx 响应，携带原始状态码以便上层精确区分重试与幂等策略。
type OSSStatusError struct {
	Operation  string
	StatusCode int
	Body       string
}

func (e *OSSStatusError) Error() string {
	if e == nil {
		return ""
	}
	op := strings.TrimSpace(e.Operation)
	if op == "" {
		op = "oss request"
	}
	return fmt.Sprintf("%s failed (%d): %s", op, e.StatusCode, strings.TrimSpace(e.Body))
}

// doServerRequest 经 serverClient 通道（优先内网）执行 OSS V4 签名 HTTP 请求。
func (c *Client) doServerRequest(
	ctx context.Context,
	method string,
	objectKey string,
	queryParams map[string]string,
	extraHeaders map[string]string,
	body []byte,
) (*http.Response, error) {
	return c.doEndpointRequest(ctx, c.serverEndpoint, method, objectKey, queryParams, extraHeaders, body, c.httpClient)
}

func (c *Client) doEndpointRequest(
	ctx context.Context,
	endpoint string,
	method string,
	objectKey string,
	queryParams map[string]string,
	extraHeaders map[string]string,
	body []byte,
	httpClient *http.Client,
) (*http.Response, error) {
	if strings.TrimSpace(endpoint) == "" {
		endpoint = c.serverEndpoint
	}
	if httpClient == nil {
		httpClient = c.httpClient
	}
	now := c.nowFunc().UTC()
	dateStamp := now.Format("20060102")
	isoDate := now.Format("20060102T150405Z")
	shortRegion := NormalizeShortRegion(c.cfg.Region)
	scope := fmt.Sprintf("%s/%s/oss/%s", dateStamp, shortRegion, ossV4RequestType)

	baseURL, hostHeader, canonicalURI, err := c.buildTargetURL(endpoint, objectKey)
	if err != nil {
		return nil, err
	}
	canonicalQuery := buildCanonicalQuery(queryParams)
	fullURL := baseURL
	if canonicalQuery != "" {
		fullURL += "?" + canonicalQuery
	}

	// 阿里云 OSS V4 规范要求 x-oss-content-sha256 恒定为 UNSIGNED-PAYLOAD（EC 0002-00000214）
	payloadHash := unsignedPayload

	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Host = hostHeader
	if len(body) > 0 {
		req.ContentLength = int64(len(body))
	}

	lowerHeaders := map[string]string{
		"host":                 strings.ToLower(hostHeader),
		"x-oss-content-sha256": payloadHash,
		"x-oss-date":           isoDate,
	}
	req.Header.Set("x-oss-content-sha256", payloadHash)
	req.Header.Set("x-oss-date", isoDate)

	for k, v := range extraHeaders {
		lk := strings.ToLower(strings.TrimSpace(k))
		tv := strings.TrimSpace(v)
		if lk == "" || tv == "" {
			continue
		}
		req.Header.Set(k, tv)
		lowerHeaders[lk] = tv
	}
	canonicalHeadersStr, additionalHeadersStr := buildCanonicalAndAdditionalHeaders(lowerHeaders)

	canonicalReq := strings.Join([]string{
		strings.ToUpper(method),
		canonicalURI,
		canonicalQuery,
		canonicalHeadersStr,
		additionalHeadersStr,
		payloadHash,
	}, "\n")
	stringToSign := strings.Join([]string{
		ossV4SignatureVersion,
		isoDate,
		scope,
		sha256HexBytes([]byte(canonicalReq)),
	}, "\n")
	sig := hex.EncodeToString(hmacSHA256(c.deriveSigningKey(dateStamp), stringToSign))

	authValue := fmt.Sprintf("%s Credential=%s/%s,Signature=%s", ossV4SignatureVersion, c.cfg.AccessKeyID, scope, sig)
	if additionalHeadersStr != "" {
		authValue = fmt.Sprintf("%s Credential=%s/%s,AdditionalHeaders=%s,Signature=%s", ossV4SignatureVersion, c.cfg.AccessKeyID, scope, additionalHeadersStr, sig)
	}
	req.Header.Set("Authorization", authValue)

	return httpClient.Do(req)
}

// HeadObject 服务端核验对象是否存在及实际大小/ETag。
func (c *Client) HeadObject(ctx context.Context, objectKey string) (*HeadObjectResult, error) {
	return c.HeadObjectWithOptions(ctx, c.serverEndpoint, objectKey, c.httpClient)
}

// HeadObjectWithOptions 经指定端点与 HTTP 客户端核验对象是否存在及实际大小/ETag。
func (c *Client) HeadObjectWithOptions(ctx context.Context, endpoint, objectKey string, httpClient *http.Client) (*HeadObjectResult, error) {
	resp, err := c.doEndpointRequest(ctx, endpoint, http.MethodHead, objectKey, nil, nil, nil, httpClient)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return &HeadObjectResult{Exists: false, StatusCode: resp.StatusCode}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, &OSSStatusError{
			Operation:  "oss head object",
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(errBody)),
		}
	}
	size, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	return &HeadObjectResult{
		Exists:       true,
		SizeBytes:    size,
		ETag:         strings.Trim(resp.Header.Get("ETag"), "\""),
		ContentType:  resp.Header.Get("Content-Type"),
		LastModified: resp.Header.Get("Last-Modified"),
		StatusCode:   resp.StatusCode,
	}, nil
}

// PutObject 经服务端通道写入对象（用于上游成片转存至 transit/outputs/）。
func (c *Client) PutObject(ctx context.Context, objectKey, contentType string, body []byte, forbidOverwrite bool) (string, error) {
	return c.PutObjectWithOptions(ctx, c.serverEndpoint, objectKey, contentType, body, forbidOverwrite, c.httpClient)
}

// PutObjectWithOptions 经指定端点与 HTTP 客户端写入对象（支持全球加速端点与大文件上传独立超时）。
func (c *Client) PutObjectWithOptions(
	ctx context.Context,
	endpoint string,
	objectKey, contentType string,
	body []byte,
	forbidOverwrite bool,
	httpClient *http.Client,
) (string, error) {
	if strings.TrimSpace(contentType) == "" {
		contentType = "application/octet-stream"
	}
	headers := map[string]string{
		"Content-Type": contentType,
	}
	if forbidOverwrite {
		headers["x-oss-forbid-overwrite"] = "true"
	}
	resp, err := c.doEndpointRequest(ctx, endpoint, http.MethodPut, objectKey, nil, headers, body, httpClient)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", &OSSStatusError{
			Operation:  "oss put object",
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(errBody)),
		}
	}
	return strings.Trim(resp.Header.Get("ETag"), "\""), nil
}

type initiateMultipartResultXML struct {
	UploadID string `xml:"UploadId"`
}

// InitiateMultipartUpload 经服务端通道初始化 OSS 分片上传会话。
func (c *Client) InitiateMultipartUpload(ctx context.Context, objectKey, contentType string) (string, error) {
	return c.InitiateMultipartUploadWithOptions(ctx, c.serverEndpoint, objectKey, contentType, c.httpClient)
}

// InitiateMultipartUploadWithOptions 经指定端点与 HTTP 客户端初始化 OSS 分片上传会话。
func (c *Client) InitiateMultipartUploadWithOptions(
	ctx context.Context,
	endpoint string,
	objectKey, contentType string,
	httpClient *http.Client,
) (string, error) {
	if strings.TrimSpace(contentType) == "" {
		contentType = "application/octet-stream"
	}
	headers := map[string]string{
		"Content-Type":           contentType,
		"x-oss-forbid-overwrite": "true",
	}
	resp, err := c.doEndpointRequest(ctx, endpoint, http.MethodPost, objectKey, map[string]string{"uploads": ""}, headers, nil, httpClient)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &OSSStatusError{
			Operation:  "oss initiate multipart",
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(body)),
		}
	}
	var parsed initiateMultipartResultXML
	if err := xml.Unmarshal(body, &parsed); err != nil || strings.TrimSpace(parsed.UploadID) == "" {
		return "", fmt.Errorf("failed to parse oss multipart upload_id: %w", err)
	}
	return strings.TrimSpace(parsed.UploadID), nil
}

// UploadPart 经服务端通道上传单个分片并返回去除引号的 ETag。
func (c *Client) UploadPart(ctx context.Context, objectKey, uploadID string, partNumber int, body []byte) (string, error) {
	return c.UploadPartWithOptions(ctx, c.serverEndpoint, objectKey, uploadID, partNumber, body, c.httpClient)
}

// UploadPartWithOptions 经指定端点与 HTTP 客户端上传单个分片并返回去除引号的 ETag。
func (c *Client) UploadPartWithOptions(
	ctx context.Context,
	endpoint string,
	objectKey, uploadID string,
	partNumber int,
	body []byte,
	httpClient *http.Client,
) (string, error) {
	if strings.TrimSpace(objectKey) == "" || strings.TrimSpace(uploadID) == "" {
		return "", errors.New("object_key and upload_id are required")
	}
	if partNumber < 1 || partNumber > 10000 {
		return "", errors.New("part_number must be in [1, 10000]")
	}
	if len(body) == 0 {
		return "", errors.New("part body cannot be empty")
	}
	resp, err := c.doEndpointRequest(
		ctx,
		endpoint,
		http.MethodPut,
		objectKey,
		map[string]string{
			"partNumber": strconv.Itoa(partNumber),
			"uploadId":   uploadID,
		},
		map[string]string{
			"Content-Type": "application/octet-stream",
		},
		body,
		httpClient,
	)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", &OSSStatusError{
			Operation:  fmt.Sprintf("oss upload part %d", partNumber),
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(errBody)),
		}
	}
	return strings.Trim(resp.Header.Get("ETag"), "\""), nil
}

type completeMultipartPartXML struct {
	PartNumber int    `xml:"PartNumber"`
	ETag       string `xml:"ETag"`
}

type completeMultipartRequestXML struct {
	XMLName xml.Name                   `xml:"CompleteMultipartUpload"`
	Parts   []completeMultipartPartXML `xml:"Part"`
}

type completeMultipartResultXML struct {
	ETag string `xml:"ETag"`
}

// CompleteMultipartUpload 经服务端通道合并分片并完成对象落盘。
func (c *Client) CompleteMultipartUpload(ctx context.Context, objectKey, uploadID string, parts []CompletedPart) (string, error) {
	return c.CompleteMultipartUploadWithOptions(ctx, c.serverEndpoint, objectKey, uploadID, parts, c.httpClient)
}

// CompleteMultipartUploadWithOptions 经指定端点与 HTTP 客户端合并分片并完成对象落盘。
func (c *Client) CompleteMultipartUploadWithOptions(
	ctx context.Context,
	endpoint string,
	objectKey, uploadID string,
	parts []CompletedPart,
	httpClient *http.Client,
) (string, error) {
	if len(parts) == 0 {
		return "", errors.New("multipart parts cannot be empty")
	}
	sorted := append([]CompletedPart(nil), parts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].PartNumber < sorted[j].PartNumber })
	xmlParts := make([]completeMultipartPartXML, 0, len(sorted))
	for _, p := range sorted {
		etag := strings.TrimSpace(p.ETag)
		if !strings.HasPrefix(etag, "\"") {
			etag = "\"" + etag + "\""
		}
		xmlParts = append(xmlParts, completeMultipartPartXML{
			PartNumber: p.PartNumber,
			ETag:       etag,
		})
	}
	payload, err := xml.Marshal(completeMultipartRequestXML{Parts: xmlParts})
	if err != nil {
		return "", err
	}
	resp, err := c.doEndpointRequest(
		ctx,
		endpoint,
		http.MethodPost,
		objectKey,
		map[string]string{"uploadId": uploadID},
		map[string]string{"Content-Type": "application/xml"},
		payload,
		httpClient,
	)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &OSSStatusError{
			Operation:  "oss complete multipart",
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(body)),
		}
	}
	var parsed completeMultipartResultXML
	if err := xml.Unmarshal(body, &parsed); err == nil && parsed.ETag != "" {
		return strings.Trim(parsed.ETag, "\""), nil
	}
	return strings.Trim(resp.Header.Get("ETag"), "\""), nil
}

// ProbeThreeStages 执行真实三段连通性探测（服务端通道 / 上行加速通道 / 下行加速通道）。
// 严格遵守零 DeleteObject 原则：探针写入极小字节对象至 transit/relay/_probe/，随 Bucket Lifecycle 1 天自动清理。
func (c *Client) ProbeThreeStages(ctx context.Context) *ThreeStageProbeResult {
	return c.ProbeThreeStagesWithPrefix(ctx, "transit/relay/_probe")
}

// ProbeThreeStagesWithPrefix 在指定前缀下执行真实三段连通性探测，严禁调用任何 DeleteObject 接口。
func (c *Client) ProbeThreeStagesWithPrefix(ctx context.Context, probePrefix string) *ThreeStageProbeResult {
	cleanProbePrefix := strings.Trim(strings.TrimSpace(probePrefix), "/")
	if cleanProbePrefix == "" {
		cleanProbePrefix = "transit/relay/_probe"
	}
	listPrefix := cleanProbePrefix + "/"
	if slash := strings.Index(cleanProbePrefix, "/"); slash > 0 {
		listPrefix = cleanProbePrefix[:slash+1]
	}

	res := &ThreeStageProbeResult{
		Channels: make(map[string]ChannelProbeResult, 3),
	}

	// Stage 1: Server Channel (ListObjectsV2 max-keys=1 + PutObject tiny probe)
	serverStart := time.Now()
	serverRes := ChannelProbeResult{
		Key:      "server",
		Endpoint: c.serverEndpoint,
	}
	listResp, err := c.doServerRequest(ctx, http.MethodGet, "", map[string]string{
		"list-type": "2",
		"max-keys":  "1",
		"prefix":    listPrefix,
	}, nil, nil)
	if err != nil {
		serverRes.LatencyMS = time.Since(serverStart).Milliseconds()
		serverRes.Status = "error"
		serverRes.Message = err.Error()
	} else {
		body, _ := io.ReadAll(io.LimitReader(listResp.Body, 512))
		_ = listResp.Body.Close()
		if listResp.StatusCode >= 200 && listResp.StatusCode < 300 {
			serverProbeKey := fmt.Sprintf("%s/%s-server-%d.txt", cleanProbePrefix, c.nowFunc().UTC().Format("20060102"), c.nowFunc().UnixNano())
			if _, putErr := c.PutObject(ctx, serverProbeKey, "text/plain", []byte("newyingzo-oss-server-probe"), true); putErr != nil {
				serverRes.LatencyMS = time.Since(serverStart).Milliseconds()
				serverRes.Status = "error"
				serverRes.Message = putErr.Error()
			} else {
				serverRes.LatencyMS = time.Since(serverStart).Milliseconds()
				serverRes.Status = "ok"
				serverRes.Message = fmt.Sprintf("HTTP %d OK (ListObjectsV2 + PutObject)", listResp.StatusCode)
			}
		} else {
			serverRes.LatencyMS = time.Since(serverStart).Milliseconds()
			serverRes.Status = "error"
			serverRes.Message = fmt.Sprintf("HTTP %d: %s", listResp.StatusCode, strings.TrimSpace(string(body)))
		}
	}
	res.Channels["server"] = serverRes

	// Stage 2: Uplink Presign Channel (PUT tiny probe, auto-cleaned by Lifecycle)
	probePayload := []byte("newyingzo-oss-probe")
	probeKey := fmt.Sprintf("%s/%s-%d.txt", cleanProbePrefix, c.nowFunc().UTC().Format("20060102"), c.nowFunc().UnixNano())
	uplinkStart := time.Now()
	uplinkRes := ChannelProbeResult{
		Key:      "uplink",
		Endpoint: c.uplinkEndpoint,
	}
	putPresign, err := c.PresignPut(probeKey, "text/plain", int64(len(probePayload)), 2*time.Minute)
	if err != nil {
		uplinkRes.Status = "error"
		uplinkRes.Message = err.Error()
	} else {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPut, putPresign.URL, bytes.NewReader(probePayload))
		if reqErr != nil {
			uplinkRes.Status = "error"
			uplinkRes.Message = reqErr.Error()
		} else {
			for k, v := range putPresign.Headers {
				req.Header.Set(k, v)
			}
			req.ContentLength = int64(len(probePayload))
			putResp, doErr := c.httpClient.Do(req)
			uplinkRes.LatencyMS = time.Since(uplinkStart).Milliseconds()
			if doErr != nil {
				uplinkRes.Status = "error"
				uplinkRes.Message = doErr.Error()
			} else {
				body, _ := io.ReadAll(io.LimitReader(putResp.Body, 512))
				_ = putResp.Body.Close()
				if putResp.StatusCode >= 200 && putResp.StatusCode < 300 {
					uplinkRes.Status = "ok"
					uplinkRes.Message = fmt.Sprintf("HTTP %d OK (accelerated=%v)", putResp.StatusCode, putPresign.Accelerated)
				} else {
					uplinkRes.Status = "error"
					uplinkRes.Message = fmt.Sprintf("HTTP %d: %s", putResp.StatusCode, strings.TrimSpace(string(body)))
				}
			}
		}
	}
	res.Channels["uplink"] = uplinkRes

	// Stage 3: Downlink Presign Channel (GET probe object)
	downlinkStart := time.Now()
	downlinkRes := ChannelProbeResult{
		Key:      "downlink",
		Endpoint: c.downlinkEP,
	}
	if uplinkRes.Status != "ok" {
		downlinkRes.Status = "skipped"
		downlinkRes.Message = "skipped because uplink probe did not succeed"
	} else {
		getPresign, signErr := c.PresignGet(probeKey, 2*time.Minute)
		if signErr != nil {
			downlinkRes.Status = "error"
			downlinkRes.Message = signErr.Error()
		} else {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, getPresign.URL, nil)
			if reqErr != nil {
				downlinkRes.Status = "error"
				downlinkRes.Message = reqErr.Error()
			} else {
				getResp, doErr := c.httpClient.Do(req)
				downlinkRes.LatencyMS = time.Since(downlinkStart).Milliseconds()
				if doErr != nil {
					downlinkRes.Status = "error"
					downlinkRes.Message = doErr.Error()
				} else {
					body, _ := io.ReadAll(io.LimitReader(getResp.Body, 512))
					_ = getResp.Body.Close()
					if getResp.StatusCode >= 200 && getResp.StatusCode < 300 && bytes.Equal(body, probePayload) {
						downlinkRes.Status = "ok"
						downlinkRes.Message = fmt.Sprintf("HTTP %d OK (accelerated=%v)", getResp.StatusCode, getPresign.Accelerated)
					} else {
						downlinkRes.Status = "error"
						downlinkRes.Message = fmt.Sprintf("HTTP %d: %s", getResp.StatusCode, strings.TrimSpace(string(body)))
					}
				}
			}
		}
	}
	res.Channels["downlink"] = downlinkRes

	res.OK = serverRes.Status == "ok" && uplinkRes.Status == "ok" && downlinkRes.Status == "ok"
	if res.OK {
		res.Message = "all 3 OSS channels verified"
	} else {
		res.Message = "one or more OSS channels failed verification"
	}
	return res
}
