package admin

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// OfficialSkillAdminHandler 处理管理后台「官方技能库」的增删改查、启停与包下载接口。
type OfficialSkillAdminHandler struct {
	service *service.OfficialSkillService
}

func NewOfficialSkillAdminHandler(svc *service.OfficialSkillService) *OfficialSkillAdminHandler {
	return &OfficialSkillAdminHandler{service: svc}
}

// List GET /api/v1/admin/official-skills
func (h *OfficialSkillAdminHandler) List(c *gin.Context) {
	if h == nil || h.service == nil {
		response.NotFound(c, "Official skill service unavailable")
		return
	}
	var enabledPtr *bool
	if rawEnabled := strings.TrimSpace(c.Query("enabled")); rawEnabled != "" {
		parsed, err := strconv.ParseBool(rawEnabled)
		if err != nil {
			response.BadRequest(c, "Invalid enabled query parameter")
			return
		}
		enabledPtr = &parsed
	}
	items, err := h.service.ListAdmin(c.Request.Context(), service.OfficialSkillAdminListFilter{
		Search:   strings.TrimSpace(c.Query("search")),
		Category: strings.TrimSpace(c.Query("category")),
		Enabled:  enabledPtr,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if items == nil {
		items = []service.OfficialSkillAdminItem{}
	}
	response.Success(c, gin.H{"items": items})
}

// Get GET /api/v1/admin/official-skills/:id
func (h *OfficialSkillAdminHandler) Get(c *gin.Context) {
	if h == nil || h.service == nil {
		response.NotFound(c, "Official skill service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid official skill ID")
		return
	}
	detail, err := h.service.GetAdminDetail(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, detail)
}

type officialSkillJSONPayload struct {
	Slug        *string `json:"slug"`
	DisplayName *string `json:"display_name"`
	Description *string `json:"description"`
	Category    *string `json:"category"`
	Version     *string `json:"version"`
	Changelog   *string `json:"changelog"`
	Enabled     *bool   `json:"enabled"`
	Recommended *bool   `json:"recommended"`
	SortOrder   *int    `json:"sort_order"`
	SkillMD     *string `json:"skill_md"`
}

func isMultipartRequest(c *gin.Context) bool {
	ct := strings.ToLower(strings.TrimSpace(c.GetHeader("Content-Type")))
	return strings.HasPrefix(ct, "multipart/form-data")
}

func readUploadedSkillFile(c *gin.Context) (string, []byte, error) {
	fh, err := c.FormFile("file")
	if err != nil {
		if err == http.ErrMissingFile {
			return "", nil, nil
		}
		return "", nil, infraerrors.BadRequest("INVALID_UPLOAD_FILE", "failed to read uploaded file: "+err.Error())
	}
	f, err := fh.Open()
	if err != nil {
		return "", nil, infraerrors.BadRequest("INVALID_UPLOAD_FILE", "failed to open uploaded file: "+err.Error())
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, service.MaxOfficialSkillPackageBytes+1))
	if err != nil {
		return "", nil, infraerrors.BadRequest("INVALID_UPLOAD_FILE", "failed to read uploaded file body: "+err.Error())
	}
	if len(data) > service.MaxOfficialSkillPackageBytes {
		return "", nil, infraerrors.BadRequest("SKILL_PACKAGE_TOO_LARGE", fmt.Sprintf("uploaded file exceeds maximum size of %d bytes", service.MaxOfficialSkillPackageBytes))
	}
	return fh.Filename, data, nil
}

func parseOfficialSkillMultipart(c *gin.Context) (*officialSkillJSONPayload, string, []byte, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxOfficialSkillUploadBytes)
	if err := c.Request.ParseMultipartForm(service.MaxOfficialSkillUploadBytes); err != nil {
		return nil, "", nil, infraerrors.BadRequest("INVALID_MULTIPART_FORM", "failed to parse multipart form: "+err.Error())
	}
	payload := &officialSkillJSONPayload{}
	formValues := c.Request.MultipartForm.Value
	getStr := func(key string) *string {
		vals, ok := formValues[key]
		if !ok || len(vals) == 0 {
			return nil
		}
		v := vals[0]
		return &v
	}
	payload.Slug = getStr("slug")
	payload.DisplayName = getStr("display_name")
	payload.Description = getStr("description")
	payload.Category = getStr("category")
	payload.Version = getStr("version")
	payload.Changelog = getStr("changelog")
	payload.SkillMD = getStr("skill_md")

	if raw := getStr("enabled"); raw != nil && strings.TrimSpace(*raw) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(*raw))
		if err != nil {
			return nil, "", nil, infraerrors.BadRequest("INVALID_ENABLED", "enabled must be a boolean")
		}
		payload.Enabled = &b
	}
	if raw := getStr("recommended"); raw != nil && strings.TrimSpace(*raw) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(*raw))
		if err != nil {
			return nil, "", nil, infraerrors.BadRequest("INVALID_RECOMMENDED", "recommended must be a boolean")
		}
		payload.Recommended = &b
	}
	if raw := getStr("sort_order"); raw != nil && strings.TrimSpace(*raw) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(*raw))
		if err != nil {
			return nil, "", nil, infraerrors.BadRequest("INVALID_SORT_ORDER", "sort_order must be an integer")
		}
		payload.SortOrder = &n
	}

	fileName, fileBytes, err := readUploadedSkillFile(c)
	if err != nil {
		return nil, "", nil, err
	}
	return payload, fileName, fileBytes, nil
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Parse POST /api/v1/admin/official-skills/parse
// 只读解析上传的 .zip / .md / skill_md，返回规范化元数据与同名官方技能检测结果，供前端自动填表和批量导入。
func (h *OfficialSkillAdminHandler) Parse(c *gin.Context) {
	if h == nil || h.service == nil {
		response.NotFound(c, "Official skill service unavailable")
		return
	}
	var (
		fileName  string
		fileBytes []byte
		skillMD   string
	)
	if isMultipartRequest(c) {
		payload, fn, fb, err := parseOfficialSkillMultipart(c)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		fileName = fn
		fileBytes = fb
		skillMD = derefString(payload.SkillMD)
	} else {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxOfficialSkillUploadBytes)
		var body officialSkillJSONPayload
		if err := c.ShouldBindJSON(&body); err != nil {
			response.BadRequest(c, "Invalid request: "+err.Error())
			return
		}
		skillMD = derefString(body.SkillMD)
	}

	preview, err := h.service.ParseUpload(c.Request.Context(), service.ParseOfficialSkillUploadInput{
		FileName:  fileName,
		FileBytes: fileBytes,
		SkillMD:   skillMD,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, preview)
}

// Create POST /api/v1/admin/official-skills
func (h *OfficialSkillAdminHandler) Create(c *gin.Context) {
	if h == nil || h.service == nil {
		response.NotFound(c, "Official skill service unavailable")
		return
	}
	var (
		payload   *officialSkillJSONPayload
		fileName  string
		fileBytes []byte
		err       error
	)
	if isMultipartRequest(c) {
		payload, fileName, fileBytes, err = parseOfficialSkillMultipart(c)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
	} else {
		var body officialSkillJSONPayload
		if err := c.ShouldBindJSON(&body); err != nil {
			response.BadRequest(c, "Invalid request: "+err.Error())
			return
		}
		payload = &body
	}

	detail, err := h.service.Create(c.Request.Context(), service.CreateOfficialSkillInput{
		Slug:        derefString(payload.Slug),
		DisplayName: derefString(payload.DisplayName),
		Description: derefString(payload.Description),
		Category:    derefString(payload.Category),
		Version:     derefString(payload.Version),
		Changelog:   derefString(payload.Changelog),
		Enabled:     payload.Enabled,
		Recommended: payload.Recommended,
		SortOrder:   payload.SortOrder,
		FileName:    fileName,
		FileBytes:   fileBytes,
		SkillMD:     derefString(payload.SkillMD),
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, detail)
}

// Update PUT /api/v1/admin/official-skills/:id
func (h *OfficialSkillAdminHandler) Update(c *gin.Context) {
	if h == nil || h.service == nil {
		response.NotFound(c, "Official skill service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid official skill ID")
		return
	}

	var (
		payload   *officialSkillJSONPayload
		fileName  string
		fileBytes []byte
	)
	if isMultipartRequest(c) {
		payload, fileName, fileBytes, err = parseOfficialSkillMultipart(c)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
	} else {
		var body officialSkillJSONPayload
		if err := c.ShouldBindJSON(&body); err != nil {
			response.BadRequest(c, "Invalid request: "+err.Error())
			return
		}
		payload = &body
	}

	detail, err := h.service.Update(c.Request.Context(), id, service.UpdateOfficialSkillInput{
		Slug:        payload.Slug,
		DisplayName: payload.DisplayName,
		Description: payload.Description,
		Category:    payload.Category,
		Version:     payload.Version,
		Changelog:   payload.Changelog,
		Enabled:     payload.Enabled,
		Recommended: payload.Recommended,
		SortOrder:   payload.SortOrder,
		FileName:    fileName,
		FileBytes:   fileBytes,
		SkillMD:     payload.SkillMD,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, detail)
}

type setOfficialSkillEnabledRequest struct {
	Enabled *bool `json:"enabled"`
}

// SetEnabled PATCH /api/v1/admin/official-skills/:id/enabled
func (h *OfficialSkillAdminHandler) SetEnabled(c *gin.Context) {
	if h == nil || h.service == nil {
		response.NotFound(c, "Official skill service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid official skill ID")
		return
	}
	var req setOfficialSkillEnabledRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		response.BadRequest(c, "enabled boolean field is required")
		return
	}
	item, err := h.service.SetEnabled(c.Request.Context(), id, *req.Enabled)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, item)
}

// Delete DELETE /api/v1/admin/official-skills/:id
func (h *OfficialSkillAdminHandler) Delete(c *gin.Context) {
	if h == nil || h.service == nil {
		response.NotFound(c, "Official skill service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid official skill ID")
		return
	}
	if err := h.service.Delete(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

// Download GET/HEAD /api/v1/admin/official-skills/:id/download
func (h *OfficialSkillAdminHandler) Download(c *gin.Context) {
	if h == nil || h.service == nil {
		response.NotFound(c, "Official skill service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid official skill ID")
		return
	}
	dl, err := h.service.DownloadAdmin(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	etag := fmt.Sprintf(`"%s"`, dl.ContentSHA256)
	c.Header("Cache-Control", "no-store")
	c.Header("ETag", etag)
	c.Header("X-Official-Skill-Version", dl.Version)
	c.Header("X-Official-Skill-Sha256", dl.ContentSHA256)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, dl.Filename))
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Length", strconv.Itoa(len(dl.PackageBytes)))
	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}
	c.Data(http.StatusOK, "application/zip", dl.PackageBytes)
}
