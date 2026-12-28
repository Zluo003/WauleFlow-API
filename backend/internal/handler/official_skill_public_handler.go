package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// OfficialSkillPublicHandler 处理面向 WauleFlow 客户端的官方技能库公开目录与免登录下载接口。
type OfficialSkillPublicHandler struct {
	service *service.OfficialSkillService
}

func NewOfficialSkillPublicHandler(svc *service.OfficialSkillService) *OfficialSkillPublicHandler {
	return &OfficialSkillPublicHandler{service: svc}
}

// List GET /api/v1/official-skills
func (h *OfficialSkillPublicHandler) List(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h == nil || h.service == nil {
		response.NotFound(c, "Official skill service unavailable")
		return
	}
	items, err := h.service.ListPublic(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if items == nil {
		items = []service.OfficialSkillPublicItem{}
	}
	response.Success(c, gin.H{"items": items})
}

// Download GET/HEAD /api/v1/official-skills/:slug/download
func (h *OfficialSkillPublicHandler) Download(c *gin.Context) {
	if h == nil || h.service == nil {
		response.NotFound(c, "Official skill service unavailable")
		return
	}
	dl, err := h.service.DownloadPublic(c.Request.Context(), c.Param("slug"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	writeOfficialSkillZipResponse(c, dl)
}

func writeOfficialSkillZipResponse(c *gin.Context, dl *service.OfficialSkillDownload) {
	etag := fmt.Sprintf(`"%s"`, dl.ContentSHA256)
	c.Header("Cache-Control", "no-cache")
	c.Header("ETag", etag)
	c.Header("X-Official-Skill-Version", dl.Version)
	c.Header("X-Official-Skill-Sha256", dl.ContentSHA256)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, dl.Filename))

	if ifNoneMatchMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}

	c.Header("Content-Type", "application/zip")
	c.Header("Content-Length", strconv.Itoa(len(dl.PackageBytes)))
	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}
	c.Data(http.StatusOK, "application/zip", dl.PackageBytes)
}

func ifNoneMatchMatches(headerVal, targetETag string) bool {
	trimmed := strings.TrimSpace(headerVal)
	if trimmed == "" {
		return false
	}
	if trimmed == "*" {
		return true
	}
	normTarget := strings.TrimPrefix(targetETag, "W/")
	for _, part := range strings.Split(trimmed, ",") {
		cand := strings.TrimPrefix(strings.TrimSpace(part), "W/")
		if cand == normTarget {
			return true
		}
	}
	return false
}
