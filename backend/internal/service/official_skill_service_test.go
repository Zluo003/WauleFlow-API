//go:build unit

package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type memOfficialSkillRepo struct {
	mu     sync.Mutex
	nextID int64
	items  map[int64]*OfficialSkillRecord
}

func newMemOfficialSkillRepo() *memOfficialSkillRepo {
	return &memOfficialSkillRepo{
		nextID: 1,
		items:  make(map[int64]*OfficialSkillRecord),
	}
}

func cloneOfficialSkillRecord(r *OfficialSkillRecord, withBytes bool) OfficialSkillRecord {
	cp := *r
	if withBytes {
		cp.PackageBytes = append([]byte(nil), r.PackageBytes...)
	} else {
		cp.PackageBytes = nil
	}
	return cp
}

func sortOfficialSkillRecords(items []OfficialSkillRecord) {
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

func (r *memOfficialSkillRepo) ListPublic(_ context.Context) ([]OfficialSkillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]OfficialSkillRecord, 0, len(r.items))
	for _, item := range r.items {
		if !item.Enabled {
			continue
		}
		out = append(out, cloneOfficialSkillRecord(item, false))
	}
	sortOfficialSkillRecords(out)
	return out, nil
}

func (r *memOfficialSkillRepo) ListAdmin(_ context.Context, filter OfficialSkillAdminListFilter) ([]OfficialSkillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(filter.Search))
	cat := strings.ToLower(strings.TrimSpace(filter.Category))
	out := make([]OfficialSkillRecord, 0, len(r.items))
	for _, item := range r.items {
		if filter.Enabled != nil && item.Enabled != *filter.Enabled {
			continue
		}
		if cat != "" && strings.ToLower(item.Category) != cat {
			continue
		}
		if q != "" {
			if !strings.Contains(strings.ToLower(item.Slug), q) &&
				!strings.Contains(strings.ToLower(item.DisplayName), q) &&
				!strings.Contains(strings.ToLower(item.Description), q) &&
				!strings.Contains(strings.ToLower(item.Category), q) {
				continue
			}
		}
		out = append(out, cloneOfficialSkillRecord(item, false))
	}
	sortOfficialSkillRecords(out)
	return out, nil
}

func (r *memOfficialSkillRepo) GetByID(_ context.Context, id int64) (*OfficialSkillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok {
		return nil, nil
	}
	cp := cloneOfficialSkillRecord(item, true)
	return &cp, nil
}

func (r *memOfficialSkillRepo) GetBySlug(_ context.Context, slug string) (*OfficialSkillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, item := range r.items {
		if item.Slug == slug {
			cp := cloneOfficialSkillRecord(item, true)
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *memOfficialSkillRepo) Create(_ context.Context, rec *OfficialSkillRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, item := range r.items {
		if item.Slug == rec.Slug {
			return ErrOfficialSkillSlugConflict
		}
	}
	now := time.Now().UTC()
	rec.ID = r.nextID
	r.nextID++
	rec.CreatedAt = now
	rec.UpdatedAt = now
	cp := cloneOfficialSkillRecord(rec, true)
	r.items[rec.ID] = &cp
	return nil
}

func (r *memOfficialSkillRepo) Update(_ context.Context, rec *OfficialSkillRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.items[rec.ID]
	if !ok {
		return ErrOfficialSkillNotFound
	}
	for id, item := range r.items {
		if id != rec.ID && item.Slug == rec.Slug {
			return ErrOfficialSkillSlugConflict
		}
	}
	rec.CreatedAt = existing.CreatedAt
	rec.UpdatedAt = time.Now().UTC()
	cp := cloneOfficialSkillRecord(rec, true)
	r.items[rec.ID] = &cp
	return nil
}

func (r *memOfficialSkillRepo) SetEnabled(_ context.Context, id int64, enabled bool) (*OfficialSkillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.items[id]
	if !ok {
		return nil, nil
	}
	existing.Enabled = enabled
	existing.UpdatedAt = time.Now().UTC()
	cp := cloneOfficialSkillRecord(existing, false)
	return &cp, nil
}

func (r *memOfficialSkillRepo) Delete(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[id]; !ok {
		return ErrOfficialSkillNotFound
	}
	delete(r.items, id)
	return nil
}

type testZipEntry struct {
	name string
	data []byte
	mode os.FileMode
}

func buildTestZipBytes(t *testing.T, entries []testZipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:   e.name,
			Method: zip.Deflate,
		}
		if e.mode != 0 {
			hdr.SetMode(e.mode)
		} else {
			hdr.SetMode(0o644)
		}
		w, err := zw.CreateHeader(hdr)
		require.NoError(t, err)
		_, err = w.Write(e.data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func sampleSkillMD(name, desc, body string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n---\n\n" + body
}

func TestOfficialSkillPackage_DeterministicHashAndSingleDirStrip(t *testing.T) {
	skillMD := []byte(sampleSkillMD("storyboard-pro", "电影级分镜脚本技能", "# Storyboard Pro\n详细说明"))
	refMD := []byte("# 镜头语言参考\n景别与运镜")

	// 1. 按跨端确定性协议手动计算期望 SHA256（UTF-8 路径升序：SKILL.md < references/camera.md）
	h := sha256.New()
	for _, item := range []struct {
		p string
		b []byte
	}{
		{"SKILL.md", skillMD},
		{"references/camera.md", refMD},
	} {
		h.Write([]byte(item.p))
		h.Write([]byte{0})
		h.Write([]byte(strconv.Itoa(len(item.b))))
		h.Write([]byte{0})
		h.Write(item.b)
		h.Write([]byte{0})
	}
	wantSHA := hex.EncodeToString(h.Sum(nil))

	// 2. 带单层包装目录、__MACOSX、.DS_Store、.wauleflow* 隐藏文件与子目录的 zip（乱序放入）
	wrappedZip := buildTestZipBytes(t, []testZipEntry{
		{name: "storyboard-pro/references/camera.md", data: refMD},
		{name: "storyboard-pro/.DS_Store", data: []byte("mac-junk")},
		{name: "storyboard-pro/.DS_Store/nested.bin", data: []byte("nested-ds-junk")},
		{name: "storyboard-pro/.wauleflowOrder.json", data: []byte(`{"order":1}`)},
		{name: "storyboard-pro/.wauleflowOfficial.json", data: []byte(`{"slug":"storyboard-pro"}`)},
		{name: "storyboard-pro/.wauleflowMeta/state/subfile.json", data: []byte(`{"nested":true}`)},
		{name: "__MACOSX/storyboard-pro/._SKILL.md", data: []byte("appledouble")},
		{name: "storyboard-pro/SKILL.md", data: skillMD},
	})

	// 2b. 直接校验 ComputeOfficialSkillContentSHA256 亦忽略嵌套在 .wauleflow* 与 .DS_Store 目录下的文件
	directHash := ComputeOfficialSkillContentSHA256(map[string][]byte{
		"SKILL.md":                       skillMD,
		"references/camera.md":           refMD,
		".wauleflowCache/deep/index.txt": []byte("ignored"),
		"sub/.wauleflowTmp/a.bin":        []byte("ignored"),
		".DS_Store/child.txt":            []byte("ignored"),
		"__MACOSX/._SKILL.md":            []byte("ignored"),
	})
	require.Equal(t, wantSHA, directHash)

	// 3. 无包装目录、不同顺序放入的干净 zip
	flatZip := buildTestZipBytes(t, []testZipEntry{
		{name: "SKILL.md", data: skillMD},
		{name: "references/camera.md", data: refMD},
	})

	pkgA, err := NormalizeOfficialSkillZip(wrappedZip)
	require.NoError(t, err)
	pkgB, err := NormalizeOfficialSkillZip(flatZip)
	require.NoError(t, err)

	require.Equal(t, wantSHA, pkgA.ContentSHA256)
	require.Equal(t, wantSHA, pkgB.ContentSHA256)
	require.Equal(t, pkgA.PackageBytes, pkgB.PackageBytes, "normalized zip output must be deterministic")
	require.Equal(t, 2, pkgA.FileCount)
	require.Equal(t, "storyboard-pro", pkgA.Frontmatter.Name)
	require.Equal(t, "电影级分镜脚本技能", pkgA.Frontmatter.Description)
	require.Equal(t, []OfficialSkillFileItem{
		{Path: "SKILL.md", Size: int64(len(skillMD))},
		{Path: "references/camera.md", Size: int64(len(refMD))},
	}, pkgA.Files)

	// 验证重打包 zip 根下直接含 SKILL.md，无包装目录、无垃圾文件
	zr, err := zip.NewReader(bytes.NewReader(pkgA.PackageBytes), int64(len(pkgA.PackageBytes)))
	require.NoError(t, err)
	names := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	require.Equal(t, []string{"SKILL.md", "references/camera.md"}, names)
}

func TestOfficialSkillPackage_SecurityGuardsAndFrontmatterValidation(t *testing.T) {
	validMD := []byte(sampleSkillMD("safe-skill", "合法描述", "# Body"))

	// 1. Zip Slip 路径穿越拦截
	zipSlip := buildTestZipBytes(t, []testZipEntry{
		{name: "SKILL.md", data: validMD},
		{name: "../escape.txt", data: []byte("boom")},
	})
	_, err := NormalizeOfficialSkillZip(zipSlip)
	require.Error(t, err)
	require.Equal(t, 400, infraerrors.Code(err))

	// 2. 绝对路径拦截
	absZip := buildTestZipBytes(t, []testZipEntry{
		{name: "/SKILL.md", data: validMD},
	})
	_, err = NormalizeOfficialSkillZip(absZip)
	require.Error(t, err)

	// 3. Windows 盘符拦截
	driveZip := buildTestZipBytes(t, []testZipEntry{
		{name: "C:/SKILL.md", data: validMD},
	})
	_, err = NormalizeOfficialSkillZip(driveZip)
	require.Error(t, err)

	// 4. 符号链接拦截
	symlinkZip := buildTestZipBytes(t, []testZipEntry{
		{name: "SKILL.md", data: validMD},
		{name: "link.txt", data: []byte("/etc/passwd"), mode: os.ModeSymlink | 0o777},
	})
	_, err = NormalizeOfficialSkillZip(symlinkZip)
	require.Error(t, err)

	// 5. 空字节路径拦截
	nullByteZip := buildTestZipBytes(t, []testZipEntry{
		{name: "SKILL.md", data: validMD},
		{name: "bad\x00name.txt", data: []byte("x")},
	})
	_, err = NormalizeOfficialSkillZip(nullByteZip)
	require.Error(t, err)

	// 5b. 客户端 isSafeSegment 同源非法路径段拦截（非法字符、控制字符、段尾空格/点、Windows 保留设备名、超长路径）
	unsafePaths := []string{
		"refs/bad:name.md",
		"refs/bad<tag>.md",
		"refs/bad\"quote.md",
		"refs/bad|pipe.md",
		"refs/bad?query.md",
		"refs/bad*star.md",
		"refs/ctrl\x07bell.md",
		"refs/trailing-space /note.md",
		"refs/note.md ",
		"refs/trailing-dot./note.md",
		"refs/note.md.",
		"refs/CON.txt",
		"refs/aux/guide.md",
		"refs/LPT1.md",
		"refs/com\u00b2.txt",
		"refs/" + strings.Repeat("a", MaxOfficialSkillPathLength+1) + ".md",
	}
	for _, badPath := range unsafePaths {
		badPathZip := buildTestZipBytes(t, []testZipEntry{
			{name: "SKILL.md", data: validMD},
			{name: badPath, data: []byte("x")},
		})
		_, err = NormalizeOfficialSkillZip(badPathZip)
		require.Error(t, err, "expected unsafe zip entry path to be rejected: %q", badPath)
		require.Equal(t, 400, infraerrors.Code(err), "expected 400 for unsafe zip entry path: %q", badPath)
	}

	// 6. 压缩炸弹（解压体积 > 20MB）拦截
	oversized := bytes.Repeat([]byte("A"), MaxOfficialSkillPackageBytes+1024)
	bombZip := buildTestZipBytes(t, []testZipEntry{
		{name: "SKILL.md", data: validMD},
		{name: "huge.txt", data: oversized},
	})
	require.Less(t, len(bombZip), MaxOfficialSkillPackageBytes, "compressed bomb should be smaller than 20MB")
	_, err = NormalizeOfficialSkillZip(bombZip)
	require.Error(t, err)
	require.Contains(t, err.Error(), "exceeds maximum allowed size")

	// 7. 缺少根目录 SKILL.md
	noSkillZip := buildTestZipBytes(t, []testZipEntry{
		{name: "README.md", data: []byte("hello")},
	})
	_, err = NormalizeOfficialSkillZip(noSkillZip)
	require.Error(t, err)

	// 8. Frontmatter 与 Slug 严格校验
	badMarkdowns := []string{
		"没有 frontmatter 的正文",
		"---\nname: unclosed\ndescription: oops\n",
		"---\nname: [invalid-yaml\n---\nbody",
		"---\ndescription: missing name\n---\nbody",
		"---\nname: missing-desc\n---\nbody",
		"---\nname: -bad-prefix\ndescription: ok\n---\nbody",
		"---\nname: CON\ndescription: reserved windows name\n---\nbody",
		"---\nname: too-long-desc\ndescription: " + strings.Repeat("字", MaxOfficialSkillDescriptionRunes+1) + "\n---\nbody",
	}
	for _, md := range badMarkdowns {
		_, err = NormalizeOfficialSkillMarkdown(md)
		require.Error(t, err, "expected invalid markdown to fail: %q", md)
	}
}

func TestOfficialSkillService_CRUD_ReplaceSkillMD_AndPublicVisibility(t *testing.T) {
	ctx := context.Background()
	repo := newMemOfficialSkillRepo()
	svc := NewOfficialSkillService(repo)

	// 1. 上传带附属文件的 .zip 创建技能（slug/display_name/description 留空自动从 frontmatter 解析）
	v1SkillMD := sampleSkillMD("video-director", "院线级导演技能", "# v1")
	v1Zip := buildTestZipBytes(t, []testZipEntry{
		{name: "video-director/SKILL.md", data: []byte(v1SkillMD)},
		{name: "video-director/assets/guide.txt", data: []byte("guide-v1")},
	})
	created, err := svc.Create(ctx, CreateOfficialSkillInput{
		Category:  "film",
		Version:   "1.0.0",
		Changelog: "首发版本",
		FileName:  "video-director.zip",
		FileBytes: v1Zip,
	})
	require.NoError(t, err)
	require.Equal(t, "video-director", created.Slug)
	require.Equal(t, "video-director", created.DisplayName)
	require.Equal(t, "院线级导演技能", created.Description)
	require.True(t, created.Enabled)
	require.Equal(t, 2, created.FileCount)
	require.Equal(t, v1SkillMD, created.SkillMD)

	// 2. slug 与 frontmatter name 不一致必须拒绝
	_, err = svc.Create(ctx, CreateOfficialSkillInput{
		Slug:    "wrong-slug",
		SkillMD: sampleSkillMD("actual-name", "desc", "body"),
	})
	require.Error(t, err)
	require.Equal(t, 400, infraerrors.Code(err))

	// 3. 重复 slug 返回 409
	_, err = svc.Create(ctx, CreateOfficialSkillInput{
		SkillMD: sampleSkillMD("video-director", "dup", "body"),
	})
	require.ErrorIs(t, err, ErrOfficialSkillSlugConflict)

	// 4. 仅更新元数据：保留原包内容与 SHA256
	newDisplay := "电影导演大师"
	newVer := "1.0.1"
	recFlag := true
	sortVal := 100
	metaUpdated, err := svc.Update(ctx, created.ID, UpdateOfficialSkillInput{
		DisplayName: &newDisplay,
		Version:     &newVer,
		Recommended: &recFlag,
		SortOrder:   &sortVal,
	})
	require.NoError(t, err)
	require.Equal(t, created.ContentSHA256, metaUpdated.ContentSHA256)
	require.Equal(t, "电影导演大师", metaUpdated.DisplayName)
	require.True(t, metaUpdated.Recommended)
	require.Equal(t, 100, metaUpdated.SortOrder)
	require.Equal(t, 2, metaUpdated.FileCount)

	// 5. 在线修改 skill_md：保留附属文件 assets/guide.txt 且自动更新 content_sha256
	v2SkillMD := sampleSkillMD("video-director", "院线级导演技能 v2", "# v2 升级指令")
	v2Ver := "1.1.0"
	mdUpdated, err := svc.Update(ctx, created.ID, UpdateOfficialSkillInput{
		Version: &v2Ver,
		SkillMD: &v2SkillMD,
	})
	require.NoError(t, err)
	require.NotEqual(t, created.ContentSHA256, mdUpdated.ContentSHA256)
	require.Equal(t, 2, mdUpdated.FileCount, "updating skill_md must preserve existing attachment files")
	require.Equal(t, []OfficialSkillFileItem{
		{Path: "SKILL.md", Size: int64(len(v2SkillMD))},
		{Path: "assets/guide.txt", Size: int64(len("guide-v1"))},
	}, mdUpdated.Files)

	// 6. 停用后公开列表与公开下载不可见，管理员下载仍正常
	toggled, err := svc.SetEnabled(ctx, created.ID, false)
	require.NoError(t, err)
	require.False(t, toggled.Enabled)

	pubList, err := svc.ListPublic(ctx)
	require.NoError(t, err)
	require.Empty(t, pubList)

	_, err = svc.DownloadPublic(ctx, "video-director")
	require.ErrorIs(t, err, ErrOfficialSkillNotFound)

	adminDL, err := svc.DownloadAdmin(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "video-director-1.1.0.zip", adminDL.Filename)
	require.Equal(t, mdUpdated.ContentSHA256, adminDL.ContentSHA256)

	// 7. 重新启用并新增第二个推荐度不同的技能，核验公开列表排序与下载
	_, err = svc.SetEnabled(ctx, created.ID, true)
	require.NoError(t, err)
	second, err := svc.Create(ctx, CreateOfficialSkillInput{
		Category: "copy",
		SkillMD:  sampleSkillMD("copy-master", "文案大师", "# copy"),
	})
	require.NoError(t, err)
	pubList, err = svc.ListPublic(ctx)
	require.NoError(t, err)
	require.Len(t, pubList, 2)
	require.Equal(t, "video-director", pubList[0].Slug)
	require.Equal(t, "copy-master", pubList[1].Slug)

	// 8. 删除技能
	require.NoError(t, svc.Delete(ctx, second.ID))
	require.ErrorIs(t, svc.Delete(ctx, second.ID), ErrOfficialSkillNotFound)
}
