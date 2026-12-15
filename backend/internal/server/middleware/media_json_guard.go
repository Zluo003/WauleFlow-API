package middleware

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	// mediaJSONMaxBodyBytes 网关多模态与音频纯 JSON 控制面最大请求体（1MB），严禁客户端经网关中转大二进制或大 Base64。
	mediaJSONMaxBodyBytes = 1024 * 1024
	// mediaInlineBase64ThresholdBytes 拒绝内联超过 64KB 的 data:*;base64, 载荷，强制先直传 OSS 传 object_key。
	mediaInlineBase64ThresholdBytes = 64 * 1024
)

// MediaPureJSONGuard 硬拒客户端向多模态/音频网关接口发送 multipart/form-data 文件流与大 Base64，
// 保证“客户端 100% 直传 OSS，零客户端媒体字节过网关”铁律。
func MediaPureJSONGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost && c.Request.Method != http.MethodPut && c.Request.Method != http.MethodPatch {
			c.Next()
			return
		}

		ct := strings.ToLower(strings.TrimSpace(c.GetHeader("Content-Type")))
		if strings.HasPrefix(ct, "multipart/") || strings.HasPrefix(ct, "application/octet-stream") {
			c.AbortWithStatusJSON(http.StatusUnsupportedMediaType, gin.H{
				"error": gin.H{
					"type":    "unsupported_media_type",
					"code":    "DIRECT_OSS_UPLOAD_REQUIRED",
					"message": "multipart/binary upload to gateway is forbidden; upload directly to OSS via /api/v1/storage/uploads/init and pass object_key in JSON",
				},
			})
			return
		}

		if c.Request.ContentLength > mediaJSONMaxBodyBytes {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
				"error": gin.H{
					"type":    "payload_too_large",
					"code":    "MEDIA_JSON_BODY_TOO_LARGE",
					"message": "JSON request body exceeds 1MB limit; pass OSS object_key instead of inline media payloads",
				},
			})
			return
		}

		if c.Request.Body != nil {
			limited := io.LimitReader(c.Request.Body, mediaJSONMaxBodyBytes+1)
			raw, err := io.ReadAll(limited)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
					"error": gin.H{
						"type":    "invalid_request_error",
						"code":    "READ_BODY_FAILED",
						"message": "failed to read request body",
					},
				})
				return
			}
			if int64(len(raw)) > mediaJSONMaxBodyBytes {
				c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
					"error": gin.H{
						"type":    "payload_too_large",
						"code":    "MEDIA_JSON_BODY_TOO_LARGE",
						"message": "JSON request body exceeds 1MB limit; pass OSS object_key instead of inline media payloads",
					},
				})
				return
			}
			if containsLargeInlineBase64(raw) {
				c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
					"error": gin.H{
						"type":    "payload_too_large",
						"code":    "INLINE_BASE64_FORBIDDEN",
						"message": "large inline base64 media payload is forbidden; upload directly to OSS and reference object_key",
					},
				})
				return
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(raw))
		}

		c.Next()
	}
}

func containsLargeInlineBase64(body []byte) bool {
	if len(body) < mediaInlineBase64ThresholdBytes {
		return false
	}
	marker := []byte(";base64,")
	idx := 0
	for {
		pos := bytes.Index(body[idx:], marker)
		if pos < 0 {
			return false
		}
		start := idx + pos + len(marker)
		end := start
		for end < len(body) && body[end] != '"' && body[end] != '\'' && body[end] != ' ' && body[end] != '\n' {
			end++
		}
		if end-start >= mediaInlineBase64ThresholdBytes {
			return true
		}
		idx = end
		if idx >= len(body) {
			return false
		}
	}
}
