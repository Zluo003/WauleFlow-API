//go:build unit

package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMediaPureJSONGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/v1/media/tasks", MediaPureJSONGuard(), func(c *gin.Context) {
		c.JSON(http.StatusAccepted, gin.H{"ok": true})
	})

	// 1. 拒绝 multipart/form-data
	reqMulti := httptest.NewRequest(http.MethodPost, "/v1/media/tasks", strings.NewReader("--boundary"))
	reqMulti.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
	recMulti := httptest.NewRecorder()
	r.ServeHTTP(recMulti, reqMulti)
	require.Equal(t, http.StatusUnsupportedMediaType, recMulti.Code)
	require.Contains(t, recMulti.Body.String(), "DIRECT_OSS_UPLOAD_REQUIRED")

	// 2. 拒绝超大内联 Base64
	hugeB64 := `{"input":{"prompt":"hi","image":"data:image/png;base64,` + strings.Repeat("A", 70*1024) + `"}}`
	reqB64 := httptest.NewRequest(http.MethodPost, "/v1/media/tasks", strings.NewReader(hugeB64))
	reqB64.Header.Set("Content-Type", "application/json")
	recB64 := httptest.NewRecorder()
	r.ServeHTTP(recB64, reqB64)
	require.Equal(t, http.StatusRequestEntityTooLarge, recB64.Code)
	require.Contains(t, recB64.Body.String(), "INLINE_BASE64_FORBIDDEN")

	// 3. 放行纯 JSON object_key 引用
	okJSON := `{"model":"fake-video-1","input":{"prompt":"hi","input_object_keys":["transit/inputs/2026/01/01/1/a.png"]}}`
	reqOK := httptest.NewRequest(http.MethodPost, "/v1/media/tasks", strings.NewReader(okJSON))
	reqOK.Header.Set("Content-Type", "application/json")
	recOK := httptest.NewRecorder()
	r.ServeHTTP(recOK, reqOK)
	require.Equal(t, http.StatusAccepted, recOK.Code)
}
