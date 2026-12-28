//go:build unit

package routes

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type routeTestOfficialSkillRepo struct {
	mu     sync.Mutex
	nextID int64
	items  map[int64]*service.OfficialSkillRecord
}

func newRouteTestOfficialSkillRepo() *routeTestOfficialSkillRepo {
	return &routeTestOfficialSkillRepo{
		nextID: 1,
		items:  make(map[int64]*service.OfficialSkillRecord),
	}
}

func (r *routeTestOfficialSkillRepo) sortItems(items []service.OfficialSkillRecord) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Recommended != items[j].Recommended {
			return items[i].Recommended
		}
		if items[i].SortOrder != items[j].SortOrder {
			return items[i].SortOrder > items[j].SortOrder
		}
		if !items[i].UpdatedAt.Equal(items[j].UpdatedAt) {
			return items[i].UpdatedAt.After(items[j].UpdatedAt)
		}
		return items[i].ID > items[j].ID
	})
}

func (r *routeTestOfficialSkillRepo) ListPublic(_ context.Context) ([]service.OfficialSkillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]service.OfficialSkillRecord, 0)
	for _, it := range r.items {
		if !it.Enabled {
			continue
		}
		cp := *it
		cp.PackageBytes = nil
		out = append(out, cp)
	}
	r.sortItems(out)
	return out, nil
}

func (r *routeTestOfficialSkillRepo) ListAdmin(_ context.Context, filter service.OfficialSkillAdminListFilter) ([]service.OfficialSkillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(filter.Search))
	cat := strings.ToLower(strings.TrimSpace(filter.Category))
	out := make([]service.OfficialSkillRecord, 0)
	for _, it := range r.items {
		if filter.Enabled != nil && it.Enabled != *filter.Enabled {
			continue
		}
		if cat != "" && strings.ToLower(it.Category) != cat {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(it.Slug+it.DisplayName+it.Description), q) {
			continue
		}
		cp := *it
		cp.PackageBytes = nil
		out = append(out, cp)
	}
	r.sortItems(out)
	return out, nil
}

func (r *routeTestOfficialSkillRepo) GetByID(_ context.Context, id int64) (*service.OfficialSkillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	it, ok := r.items[id]
	if !ok {
		return nil, nil
	}
	cp := *it
	cp.PackageBytes = append([]byte(nil), it.PackageBytes...)
	return &cp, nil
}

func (r *routeTestOfficialSkillRepo) GetBySlug(_ context.Context, slug string) (*service.OfficialSkillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, it := range r.items {
		if it.Slug == slug {
			cp := *it
			cp.PackageBytes = append([]byte(nil), it.PackageBytes...)
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *routeTestOfficialSkillRepo) Create(_ context.Context, rec *service.OfficialSkillRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, it := range r.items {
		if it.Slug == rec.Slug {
			return service.ErrOfficialSkillSlugConflict
		}
	}
	now := time.Now().UTC()
	rec.ID = r.nextID
	r.nextID++
	rec.CreatedAt = now
	rec.UpdatedAt = now
	cp := *rec
	cp.PackageBytes = append([]byte(nil), rec.PackageBytes...)
	r.items[rec.ID] = &cp
	return nil
}

func (r *routeTestOfficialSkillRepo) Update(_ context.Context, rec *service.OfficialSkillRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.items[rec.ID]
	if !ok {
		return service.ErrOfficialSkillNotFound
	}
	rec.CreatedAt = existing.CreatedAt
	rec.UpdatedAt = time.Now().UTC()
	cp := *rec
	cp.PackageBytes = append([]byte(nil), rec.PackageBytes...)
	r.items[rec.ID] = &cp
	return nil
}

func (r *routeTestOfficialSkillRepo) SetEnabled(_ context.Context, id int64, enabled bool) (*service.OfficialSkillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.items[id]
	if !ok {
		return nil, nil
	}
	existing.Enabled = enabled
	existing.UpdatedAt = time.Now().UTC()
	cp := *existing
	cp.PackageBytes = nil
	return &cp, nil
}

func (r *routeTestOfficialSkillRepo) Delete(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[id]; !ok {
		return service.ErrOfficialSkillNotFound
	}
	delete(r.items, id)
	return nil
}

func makeRouteTestSkillZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func TestOfficialSkillRoutes_PublicAndAdminFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)

	repo := newRouteTestOfficialSkillRepo()
	svc := service.NewOfficialSkillService(repo)
	h := &handler.Handlers{
		OfficialSkill: handler.NewOfficialSkillPublicHandler(svc),
		Admin: &handler.AdminHandlers{
			OfficialSkill: admin.NewOfficialSkillAdminHandler(svc),
		},
	}

	router := gin.New()
	v1 := router.Group("/api/v1")
	RegisterOfficialSkillRoutes(v1, h)

	adminAuth := middleware.AdminAuthMiddleware(func(c *gin.Context) {
		if c.GetHeader("X-Test-Admin") != "ok" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "unauthorized"})
			return
		}
		c.Next()
	})
	auditLog := middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() })
	stepUp := middleware.StepUpAuthMiddleware(func(c *gin.Context) { c.Next() })
	RegisterAdminRoutes(v1, h, adminAuth, auditLog, stepUp, nil, nil)

	// 1. 管理端未鉴权必须返回 401
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/official-skills", nil))
	require.Equal(t, http.StatusUnauthorized, w.Code)

	// 2. 管理员通过 multipart 上传 .zip 创建官方技能（含包装目录与附属文件）
	zipBytes := makeRouteTestSkillZip(t, map[string]string{
		"demo-skill/SKILL.md":        "---\nname: demo-skill\ndescription: 官方示例技能\n---\n\n# Demo Skill",
		"demo-skill/docs/readme.txt": "extra doc",
	})
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	require.NoError(t, mw.WriteField("display_name", "官方示例"))
	require.NoError(t, mw.WriteField("category", "creative"))
	require.NoError(t, mw.WriteField("version", "1.2.0"))
	require.NoError(t, mw.WriteField("changelog", "新增示例"))
	require.NoError(t, mw.WriteField("recommended", "true"))
	require.NoError(t, mw.WriteField("sort_order", "50"))
	part, err := mw.CreateFormFile("file", "demo-skill.zip")
	require.NoError(t, err)
	_, err = part.Write(zipBytes)
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/official-skills", &mpBuf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Test-Admin", "ok")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var createResp struct {
		Code int                              `json:"code"`
		Data service.OfficialSkillAdminDetail `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &createResp))
	require.Equal(t, 0, createResp.Code)
	require.Equal(t, "demo-skill", createResp.Data.Slug)
	require.Equal(t, "官方示例", createResp.Data.DisplayName)
	require.Equal(t, "1.2.0", createResp.Data.Version)
	require.True(t, createResp.Data.Enabled)
	require.True(t, createResp.Data.Recommended)
	require.Equal(t, 2, createResp.Data.FileCount)
	require.Len(t, createResp.Data.Files, 2)
	skillID := createResp.Data.ID
	shaV1 := createResp.Data.ContentSHA256
	require.Len(t, shaV1, 64)

	// 3. 客户端免登录访问 GET /api/v1/official-skills
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/official-skills", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.NotContains(t, w.Body.String(), "package_bytes")
	var pubListResp struct {
		Code int `json:"code"`
		Data struct {
			Items []service.OfficialSkillPublicItem `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &pubListResp))
	require.Len(t, pubListResp.Data.Items, 1)
	require.Equal(t, "demo-skill", pubListResp.Data.Items[0].Slug)
	require.Equal(t, shaV1, pubListResp.Data.Items[0].ContentSHA256)

	// 4. 客户端免登录下载 GET /api/v1/official-skills/demo-skill/download（校验全部响应头 + ETag 304）
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/official-skills/demo-skill/download", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "application/zip", w.Header().Get("Content-Type"))
	require.Equal(t, `attachment; filename="demo-skill-1.2.0.zip"`, w.Header().Get("Content-Disposition"))
	require.Equal(t, "1.2.0", w.Header().Get("X-Official-Skill-Version"))
	require.Equal(t, shaV1, w.Header().Get("X-Official-Skill-Sha256"))
	require.Equal(t, `"`+shaV1+`"`, w.Header().Get("ETag"))

	// If-None-Match 命中返回 304
	req304 := httptest.NewRequest(http.MethodGet, "/api/v1/official-skills/demo-skill/download", nil)
	req304.Header.Set("If-None-Match", `"`+shaV1+`"`)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req304)
	require.Equal(t, http.StatusNotModified, w.Code)

	// 5. 管理员 JSON PUT 仅修改 changelog 与 version，不覆盖 enabled/recommended/sort_order
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/admin/official-skills/"+strconv.FormatInt(skillID, 10),
		strings.NewReader(`{"version":"1.2.1","changelog":"修订说明"}`))
	reqPut.Header.Set("Content-Type", "application/json")
	reqPut.Header.Set("X-Test-Admin", "ok")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, reqPut)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var putResp struct {
		Code int                              `json:"code"`
		Data service.OfficialSkillAdminDetail `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &putResp))
	require.Equal(t, "1.2.1", putResp.Data.Version)
	require.True(t, putResp.Data.Enabled)
	require.True(t, putResp.Data.Recommended)
	require.Equal(t, 50, putResp.Data.SortOrder)
	require.Equal(t, shaV1, putResp.Data.ContentSHA256)

	// 6. PATCH 停用 -> 公开列表为空、公开下载 404、管理员下载仍 200
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/official-skills/"+strconv.FormatInt(skillID, 10)+"/enabled",
		strings.NewReader(`{"enabled":false}`))
	reqPatch.Header.Set("Content-Type", "application/json")
	reqPatch.Header.Set("X-Test-Admin", "ok")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, reqPatch)
	require.Equal(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/official-skills/demo-skill/download", nil))
	require.Equal(t, http.StatusNotFound, w.Code)

	reqAdminDL := httptest.NewRequest(http.MethodGet, "/api/v1/admin/official-skills/"+strconv.FormatInt(skillID, 10)+"/download", nil)
	reqAdminDL.Header.Set("X-Test-Admin", "ok")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, reqAdminDL)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "application/zip", w.Header().Get("Content-Type"))

	// 7. 管理员列表筛选（enabled=false & search=demo）
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/admin/official-skills?enabled=false&search=demo&category=creative", nil)
	reqList.Header.Set("X-Test-Admin", "ok")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, reqList)
	require.Equal(t, http.StatusOK, w.Code)
	var adminListResp struct {
		Code int `json:"code"`
		Data struct {
			Items []service.OfficialSkillAdminItem `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &adminListResp))
	require.Len(t, adminListResp.Data.Items, 1)
	require.False(t, adminListResp.Data.Items[0].Enabled)

	// 8. 管理员删除 -> 再次 GET 返回 404
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/official-skills/"+strconv.FormatInt(skillID, 10), nil)
	reqDel.Header.Set("X-Test-Admin", "ok")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, reqDel)
	require.Equal(t, http.StatusOK, w.Code)

	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/admin/official-skills/"+strconv.FormatInt(skillID, 10), nil)
	reqGet.Header.Set("X-Test-Admin", "ok")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, reqGet)
	require.Equal(t, http.StatusNotFound, w.Code)
}

func TestOfficialSkillRoutes_ParseEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	repo := newRouteTestOfficialSkillRepo()
	svc := service.NewOfficialSkillService(repo)
	h := &handler.Handlers{
		OfficialSkill: handler.NewOfficialSkillPublicHandler(svc),
		Admin: &handler.AdminHandlers{
			OfficialSkill: admin.NewOfficialSkillAdminHandler(svc),
		},
	}

	router := gin.New()
	v1 := router.Group("/api/v1")
	RegisterOfficialSkillRoutes(v1, h)
	adminAuth := middleware.AdminAuthMiddleware(func(c *gin.Context) {
		if c.GetHeader("X-Test-Admin") != "ok" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "unauthorized"})
			return
		}
		c.Next()
	})
	auditLog := middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() })
	stepUp := middleware.StepUpAuthMiddleware(func(c *gin.Context) { c.Next() })
	RegisterAdminRoutes(v1, h, adminAuth, auditLog, stepUp, nil, nil)

	// 1. 未鉴权访问 POST /api/v1/admin/official-skills/parse 必须返回 401
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/admin/official-skills/parse", strings.NewReader(`{}`)))
	require.Equal(t, http.StatusUnauthorized, w.Code)

	// 2. multipart 预解析全新 .zip（含完整 metadata frontmatter）
	zipBytes := makeRouteTestSkillZip(t, map[string]string{
		"batch-skill/SKILL.md": strings.Join([]string{
			"---",
			"name: batch-skill",
			"description: 一键批量导入测试技能",
			"metadata:",
			"  displayName: 批量导入示例",
			"  version: 2.0",
			"  category: production",
			"  changelog: 自动化识别元数据",
			"  recommended: true",
			"  sortOrder: 42",
			"---",
			"",
			"# Batch Skill",
		}, "\n"),
		"batch-skill/assets/preset.json": `{"ok":true}`,
	})

	postMultipart := func(url, filename string, data []byte) *httptest.ResponseRecorder {
		var mp bytes.Buffer
		mw := multipart.NewWriter(&mp)
		part, err := mw.CreateFormFile("file", filename)
		require.NoError(t, err)
		_, err = part.Write(data)
		require.NoError(t, err)
		require.NoError(t, mw.Close())

		req := httptest.NewRequest(http.MethodPost, url, &mp)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("X-Test-Admin", "ok")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	w = postMultipart("/api/v1/admin/official-skills/parse", "batch-skill.zip", zipBytes)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var parseResp struct {
		Code int                                `json:"code"`
		Data service.OfficialSkillParsedPreview `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &parseResp))
	require.Equal(t, 0, parseResp.Code)
	require.Equal(t, "batch-skill", parseResp.Data.Slug)
	require.Equal(t, "批量导入示例", parseResp.Data.DisplayName)
	require.Equal(t, "一键批量导入测试技能", parseResp.Data.Description)
	require.Equal(t, "production", parseResp.Data.Category)
	require.Equal(t, "2.0", parseResp.Data.Version)
	require.Equal(t, "自动化识别元数据", parseResp.Data.Changelog)
	require.True(t, parseResp.Data.Recommended)
	require.Equal(t, 42, parseResp.Data.SortOrder)
	require.Equal(t, 2, parseResp.Data.FileCount)
	require.Len(t, parseResp.Data.Files, 2)
	require.Nil(t, parseResp.Data.ExistingID)
	require.Empty(t, parseResp.Data.ExistingVersion)
	require.NotContains(t, w.Body.String(), `"existing_id"`)

	// 3. 零手填字段直接创建该技能，验证全自动兜底
	w = postMultipart("/api/v1/admin/official-skills", "batch-skill.zip", zipBytes)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var createdResp struct {
		Code int                              `json:"code"`
		Data service.OfficialSkillAdminDetail `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &createdResp))
	require.Equal(t, "batch-skill", createdResp.Data.Slug)
	require.Equal(t, "批量导入示例", createdResp.Data.DisplayName)
	require.Equal(t, "2.0", createdResp.Data.Version)
	require.Equal(t, "production", createdResp.Data.Category)
	require.True(t, createdResp.Data.Recommended)
	require.Equal(t, 42, createdResp.Data.SortOrder)

	// 4. 已存在同 slug 时再次调用 parse（支持 JSON skill_md），返回 existing_id 与 existing_version
	jsonBody, err := json.Marshal(map[string]string{
		"skill_md": "---\nname: batch-skill\ndescription: 更新版本\nversion: 2.1.0\n---\n\n# v2.1",
	})
	require.NoError(t, err)
	reqJSON := httptest.NewRequest(http.MethodPost, "/api/v1/admin/official-skills/parse", bytes.NewReader(jsonBody))
	reqJSON.Header.Set("Content-Type", "application/json")
	reqJSON.Header.Set("X-Test-Admin", "ok")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, reqJSON)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var parseExistingResp struct {
		Code int                                `json:"code"`
		Data service.OfficialSkillParsedPreview `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &parseExistingResp))
	require.NotNil(t, parseExistingResp.Data.ExistingID)
	require.Equal(t, createdResp.Data.ID, *parseExistingResp.Data.ExistingID)
	require.Equal(t, "2.0", parseExistingResp.Data.ExistingVersion)
	require.Equal(t, "2.1.0", parseExistingResp.Data.Version)

	// 5. 非法技能包调用 parse 返回 400
	badZip := makeRouteTestSkillZip(t, map[string]string{
		"README.md": "missing skill md",
	})
	w = postMultipart("/api/v1/admin/official-skills/parse", "bad.zip", badZip)
	require.Equal(t, http.StatusBadRequest, w.Code)

	reqEmpty := httptest.NewRequest(http.MethodPost, "/api/v1/admin/official-skills/parse", strings.NewReader(`{}`))
	reqEmpty.Header.Set("Content-Type", "application/json")
	reqEmpty.Header.Set("X-Test-Admin", "ok")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, reqEmpty)
	require.Equal(t, http.StatusBadRequest, w.Code)
}
