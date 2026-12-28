package service

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrOfficialSkillNotFound     = infraerrors.NotFound("OFFICIAL_SKILL_NOT_FOUND", "official skill not found")
	ErrOfficialSkillSlugConflict = infraerrors.Conflict("OFFICIAL_SKILL_SLUG_CONFLICT", "official skill slug already exists")
)

// OfficialSkillRecord 对应 PostgreSQL official_skills 表完整记录。
type OfficialSkillRecord struct {
	ID            int64
	Slug          string
	DisplayName   string
	Description   string
	Category      string
	Version       string
	Changelog     string
	Enabled       bool
	Recommended   bool
	SortOrder     int
	PackageBytes  []byte
	PackageSize   int64
	ContentSHA256 string
	FileCount     int
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// OfficialSkillPublicItem 描述面向客户端公开接口 GET /api/v1/official-skills 的单项响应。
type OfficialSkillPublicItem struct {
	ID            int64     `json:"id"`
	Slug          string    `json:"slug"`
	DisplayName   string    `json:"display_name"`
	Description   string    `json:"description"`
	Category      string    `json:"category"`
	Version       string    `json:"version"`
	Changelog     string    `json:"changelog"`
	Recommended   bool      `json:"recommended"`
	SortOrder     int       `json:"sort_order"`
	PackageSize   int64     `json:"package_size"`
	ContentSHA256 string    `json:"content_sha256"`
	FileCount     int       `json:"file_count"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// OfficialSkillAdminItem 描述面向管理后台列表 GET /api/v1/admin/official-skills 的单项响应。
type OfficialSkillAdminItem struct {
	ID            int64     `json:"id"`
	Slug          string    `json:"slug"`
	DisplayName   string    `json:"display_name"`
	Description   string    `json:"description"`
	Category      string    `json:"category"`
	Version       string    `json:"version"`
	Changelog     string    `json:"changelog"`
	Enabled       bool      `json:"enabled"`
	Recommended   bool      `json:"recommended"`
	SortOrder     int       `json:"sort_order"`
	PackageSize   int64     `json:"package_size"`
	ContentSHA256 string    `json:"content_sha256"`
	FileCount     int       `json:"file_count"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// OfficialSkillAdminDetail 描述管理后台单个官方技能详情（含解包后的 SKILL.md 文本与文件列表）。
type OfficialSkillAdminDetail struct {
	OfficialSkillAdminItem
	SkillMD string                  `json:"skill_md"`
	Files   []OfficialSkillFileItem `json:"files"`
}

// ParseOfficialSkillUploadInput 描述管理端只读预解析上传包的入参。
type ParseOfficialSkillUploadInput struct {
	FileName  string
	FileBytes []byte
	SkillMD   string
}

// OfficialSkillParsedPreview 描述管理端上传预解析结果（只读，不写库，附带同名冲突检测信息）。
type OfficialSkillParsedPreview struct {
	Slug            string                  `json:"slug"`
	DisplayName     string                  `json:"display_name"`
	Description     string                  `json:"description"`
	Category        string                  `json:"category"`
	Version         string                  `json:"version"`
	Changelog       string                  `json:"changelog"`
	Recommended     bool                    `json:"recommended"`
	SortOrder       int                     `json:"sort_order"`
	PackageSize     int64                   `json:"package_size"`
	ContentSHA256   string                  `json:"content_sha256"`
	FileCount       int                     `json:"file_count"`
	SkillMD         string                  `json:"skill_md"`
	Files           []OfficialSkillFileItem `json:"files"`
	ExistingID      *int64                  `json:"existing_id,omitempty"`
	ExistingVersion string                  `json:"existing_version,omitempty"`
}

// OfficialSkillDownload 描述下载官方技能 zip 包时的元数据与字节流。
type OfficialSkillDownload struct {
	Slug          string
	Version       string
	Filename      string
	ContentSHA256 string
	PackageBytes  []byte
}

// OfficialSkillAdminListFilter 描述管理后台列表筛选条件。
type OfficialSkillAdminListFilter struct {
	Search   string
	Category string
	Enabled  *bool
}

// CreateOfficialSkillInput 描述创建官方技能的规范化入参（兼容 multipart 上传与 JSON 提交）。
type CreateOfficialSkillInput struct {
	Slug        string
	DisplayName string
	Description string
	Category    string
	Version     string
	Changelog   string
	Enabled     *bool
	Recommended *bool
	SortOrder   *int
	FileName    string
	FileBytes   []byte
	SkillMD     string
}

// UpdateOfficialSkillInput 描述更新官方技能的规范化入参（支持仅改元数据、在线修改 SKILL.md 或上传新包发新版）。
type UpdateOfficialSkillInput struct {
	Slug        *string
	DisplayName *string
	Description *string
	Category    *string
	Version     *string
	Changelog   *string
	Enabled     *bool
	Recommended *bool
	SortOrder   *int
	FileName    string
	FileBytes   []byte
	SkillMD     *string
}

// OfficialSkillRepository 定义官方技能库 PostgreSQL 持久化接口。
type OfficialSkillRepository interface {
	ListPublic(ctx context.Context) ([]OfficialSkillRecord, error)
	ListAdmin(ctx context.Context, filter OfficialSkillAdminListFilter) ([]OfficialSkillRecord, error)
	GetByID(ctx context.Context, id int64) (*OfficialSkillRecord, error)
	GetBySlug(ctx context.Context, slug string) (*OfficialSkillRecord, error)
	Create(ctx context.Context, rec *OfficialSkillRecord) error
	Update(ctx context.Context, rec *OfficialSkillRecord) error
	SetEnabled(ctx context.Context, id int64, enabled bool) (*OfficialSkillRecord, error)
	Delete(ctx context.Context, id int64) error
}

// OfficialSkillService 管理官方技能库的校验、规范化打包、分发与管理后台 CRUD。
type OfficialSkillService struct {
	repo OfficialSkillRepository
}

func NewOfficialSkillService(repo OfficialSkillRepository) *OfficialSkillService {
	return &OfficialSkillService{repo: repo}
}

func toOfficialSkillPublicItem(rec OfficialSkillRecord) OfficialSkillPublicItem {
	return OfficialSkillPublicItem{
		ID:            rec.ID,
		Slug:          rec.Slug,
		DisplayName:   rec.DisplayName,
		Description:   rec.Description,
		Category:      rec.Category,
		Version:       rec.Version,
		Changelog:     rec.Changelog,
		Recommended:   rec.Recommended,
		SortOrder:     rec.SortOrder,
		PackageSize:   rec.PackageSize,
		ContentSHA256: rec.ContentSHA256,
		FileCount:     rec.FileCount,
		UpdatedAt:     rec.UpdatedAt,
	}
}

func toOfficialSkillAdminItem(rec OfficialSkillRecord) OfficialSkillAdminItem {
	return OfficialSkillAdminItem{
		ID:            rec.ID,
		Slug:          rec.Slug,
		DisplayName:   rec.DisplayName,
		Description:   rec.Description,
		Category:      rec.Category,
		Version:       rec.Version,
		Changelog:     rec.Changelog,
		Enabled:       rec.Enabled,
		Recommended:   rec.Recommended,
		SortOrder:     rec.SortOrder,
		PackageSize:   rec.PackageSize,
		ContentSHA256: rec.ContentSHA256,
		FileCount:     rec.FileCount,
		CreatedAt:     rec.CreatedAt,
		UpdatedAt:     rec.UpdatedAt,
	}
}

func buildOfficialSkillDownload(rec *OfficialSkillRecord) *OfficialSkillDownload {
	return &OfficialSkillDownload{
		Slug:          rec.Slug,
		Version:       rec.Version,
		Filename:      fmt.Sprintf("%s-%s.zip", rec.Slug, sanitizeDownloadFilenamePart(rec.Version)),
		ContentSHA256: rec.ContentSHA256,
		PackageBytes:  rec.PackageBytes,
	}
}

func validateOfficialSkillMetadata(displayName, description, category, version string) (string, string, string, string, error) {
	dn := strings.TrimSpace(displayName)
	if utf8.RuneCountInString(dn) > 255 {
		return "", "", "", "", infraerrors.BadRequest("INVALID_DISPLAY_NAME", "display_name must be <= 255 characters")
	}
	desc := strings.TrimSpace(description)
	if utf8.RuneCountInString(desc) > MaxOfficialSkillDescriptionRunes {
		return "", "", "", "", infraerrors.BadRequest("INVALID_DESCRIPTION", fmt.Sprintf("description must be <= %d characters", MaxOfficialSkillDescriptionRunes))
	}
	cat := strings.TrimSpace(category)
	if utf8.RuneCountInString(cat) > 64 {
		return "", "", "", "", infraerrors.BadRequest("INVALID_CATEGORY", "category must be <= 64 characters")
	}
	ver := strings.TrimSpace(version)
	if ver == "" {
		ver = "1.0.0"
	}
	if utf8.RuneCountInString(ver) > 64 {
		return "", "", "", "", infraerrors.BadRequest("INVALID_VERSION", "version must be <= 64 characters")
	}
	return dn, desc, cat, ver, nil
}

// ListPublic 返回全部已启用的官方技能目录（按 recommended DESC, sort_order DESC, updated_at DESC, id DESC）。
func (s *OfficialSkillService) ListPublic(ctx context.Context) ([]OfficialSkillPublicItem, error) {
	if s == nil || s.repo == nil {
		return []OfficialSkillPublicItem{}, nil
	}
	rows, err := s.repo.ListPublic(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]OfficialSkillPublicItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, toOfficialSkillPublicItem(row))
	}
	return out, nil
}

// DownloadPublic 按 slug 下载已启用的官方技能规范化 .zip 包。
func (s *OfficialSkillService) DownloadPublic(ctx context.Context, rawSlug string) (*OfficialSkillDownload, error) {
	if s == nil || s.repo == nil {
		return nil, ErrOfficialSkillNotFound
	}
	slug, err := ValidateOfficialSkillSlug(rawSlug)
	if err != nil {
		return nil, ErrOfficialSkillNotFound
	}
	rec, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if rec == nil || !rec.Enabled {
		return nil, ErrOfficialSkillNotFound
	}
	return buildOfficialSkillDownload(rec), nil
}

// ListAdmin 返回管理后台官方技能列表（支持可选 search / category / enabled 筛选，不返回 package_bytes）。
func (s *OfficialSkillService) ListAdmin(ctx context.Context, filter OfficialSkillAdminListFilter) ([]OfficialSkillAdminItem, error) {
	if s == nil || s.repo == nil {
		return []OfficialSkillAdminItem{}, nil
	}
	filter.Search = strings.TrimSpace(filter.Search)
	filter.Category = strings.TrimSpace(filter.Category)
	rows, err := s.repo.ListAdmin(ctx, filter)
	if err != nil {
		return nil, err
	}
	out := make([]OfficialSkillAdminItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, toOfficialSkillAdminItem(row))
	}
	return out, nil
}

// GetAdminDetail 返回单个官方技能详情（含解包后的 SKILL.md 文本与包内文件清单）。
func (s *OfficialSkillService) GetAdminDetail(ctx context.Context, id int64) (*OfficialSkillAdminDetail, error) {
	if s == nil || s.repo == nil || id <= 0 {
		return nil, ErrOfficialSkillNotFound
	}
	rec, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrOfficialSkillNotFound
	}
	skillMD, files, err := InspectOfficialSkillPackage(rec.PackageBytes)
	if err != nil {
		return nil, err
	}
	return &OfficialSkillAdminDetail{
		OfficialSkillAdminItem: toOfficialSkillAdminItem(*rec),
		SkillMD:                skillMD,
		Files:                  files,
	}, nil
}

// DownloadAdmin 按 ID 下载官方技能 .zip 包（不限 enabled 状态）。
func (s *OfficialSkillService) DownloadAdmin(ctx context.Context, id int64) (*OfficialSkillDownload, error) {
	if s == nil || s.repo == nil || id <= 0 {
		return nil, ErrOfficialSkillNotFound
	}
	rec, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrOfficialSkillNotFound
	}
	return buildOfficialSkillDownload(rec), nil
}

func normalizeUploadedSkillSource(fileName string, fileBytes []byte) (*NormalizedOfficialSkillPackage, error) {
	if isLikelyZipArchive(fileName, fileBytes) {
		return NormalizeOfficialSkillZip(fileBytes)
	}
	return NormalizeOfficialSkillMarkdown(string(fileBytes))
}

func normalizeOfficialSkillInput(fileName string, fileBytes []byte, skillMD string) (*NormalizedOfficialSkillPackage, error) {
	switch {
	case len(fileBytes) > 0:
		return normalizeUploadedSkillSource(fileName, fileBytes)
	case strings.TrimSpace(skillMD) != "":
		return NormalizeOfficialSkillMarkdown(skillMD)
	default:
		return nil, infraerrors.BadRequest("SKILL_CONTENT_REQUIRED", "either a .zip/.md file or skill_md content is required")
	}
}

func resolveOfficialSkillDefaults(
	slug string,
	fm OfficialSkillFrontmatter,
	inDisplayName, inDescription, inCategory, inVersion, inChangelog string,
	inRecommended *bool,
	inSortOrder *int,
) (displayName, description, category, version, changelog string, recommended bool, sortOrder int, err error) {
	displayName = strings.TrimSpace(inDisplayName)
	if displayName == "" {
		displayName = fm.DisplayName
	}
	if displayName == "" {
		displayName = slug
	}

	description = strings.TrimSpace(inDescription)
	if description == "" {
		description = fm.Description
	}

	category = strings.TrimSpace(inCategory)
	if category == "" {
		category = fm.Category
	}

	version = strings.TrimSpace(inVersion)
	if version == "" {
		version = fm.Version
	}

	changelog = strings.TrimSpace(inChangelog)
	if changelog == "" {
		changelog = fm.Changelog
	}

	if inRecommended != nil {
		recommended = *inRecommended
	} else if fm.Recommended != nil {
		recommended = *fm.Recommended
	}

	if inSortOrder != nil {
		sortOrder = *inSortOrder
	} else if fm.SortOrder != nil {
		sortOrder = *fm.SortOrder
	}

	displayName, description, category, version, err = validateOfficialSkillMetadata(displayName, description, category, version)
	if err != nil {
		return "", "", "", "", "", false, 0, err
	}
	return displayName, description, category, version, changelog, recommended, sortOrder, nil
}

// ParseUpload 只读解析并校验上传的 .zip / .md / skill_md，返回规范化元数据与同名官方技能冲突信息（绝不写库）。
func (s *OfficialSkillService) ParseUpload(ctx context.Context, input ParseOfficialSkillUploadInput) (*OfficialSkillParsedPreview, error) {
	pkg, err := normalizeOfficialSkillInput(input.FileName, input.FileBytes, input.SkillMD)
	if err != nil {
		return nil, err
	}
	slug := pkg.Frontmatter.Name
	displayName, description, category, version, changelog, recommended, sortOrder, err := resolveOfficialSkillDefaults(
		slug,
		pkg.Frontmatter,
		"", "", "", "", "",
		nil, nil,
	)
	if err != nil {
		return nil, err
	}

	preview := &OfficialSkillParsedPreview{
		Slug:          slug,
		DisplayName:   displayName,
		Description:   description,
		Category:      category,
		Version:       version,
		Changelog:     changelog,
		Recommended:   recommended,
		SortOrder:     sortOrder,
		PackageSize:   pkg.PackageSize,
		ContentSHA256: pkg.ContentSHA256,
		FileCount:     pkg.FileCount,
		SkillMD:       pkg.SkillMD,
		Files:         pkg.Files,
	}

	if s != nil && s.repo != nil {
		existing, lookupErr := s.repo.GetBySlug(ctx, slug)
		if lookupErr != nil {
			return nil, lookupErr
		}
		if existing != nil {
			existingID := existing.ID
			preview.ExistingID = &existingID
			preview.ExistingVersion = existing.Version
		}
	}
	return preview, nil
}

// Create 校验并创建一个新的官方技能包。
func (s *OfficialSkillService) Create(ctx context.Context, input CreateOfficialSkillInput) (*OfficialSkillAdminDetail, error) {
	if s == nil || s.repo == nil {
		return nil, infraerrors.InternalServer("SERVICE_UNAVAILABLE", "official skill service unavailable")
	}

	pkg, err := normalizeOfficialSkillInput(input.FileName, input.FileBytes, input.SkillMD)
	if err != nil {
		return nil, err
	}

	slug := pkg.Frontmatter.Name
	if strings.TrimSpace(input.Slug) != "" {
		validatedSlug, slugErr := ValidateOfficialSkillSlug(input.Slug)
		if slugErr != nil {
			return nil, slugErr
		}
		if validatedSlug != pkg.Frontmatter.Name {
			return nil, infraerrors.BadRequest("SLUG_FRONTMATTER_MISMATCH", fmt.Sprintf("slug %q must match SKILL.md frontmatter name %q", validatedSlug, pkg.Frontmatter.Name))
		}
		slug = validatedSlug
	}

	displayName, description, category, version, changelog, recommended, sortOrder, err := resolveOfficialSkillDefaults(
		slug,
		pkg.Frontmatter,
		input.DisplayName,
		input.Description,
		input.Category,
		input.Version,
		input.Changelog,
		input.Recommended,
		input.SortOrder,
	)
	if err != nil {
		return nil, err
	}

	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	rec := &OfficialSkillRecord{
		Slug:          slug,
		DisplayName:   displayName,
		Description:   description,
		Category:      category,
		Version:       version,
		Changelog:     changelog,
		Enabled:       enabled,
		Recommended:   recommended,
		SortOrder:     sortOrder,
		PackageBytes:  pkg.PackageBytes,
		PackageSize:   pkg.PackageSize,
		ContentSHA256: pkg.ContentSHA256,
		FileCount:     pkg.FileCount,
	}
	if err := s.repo.Create(ctx, rec); err != nil {
		return nil, err
	}
	return &OfficialSkillAdminDetail{
		OfficialSkillAdminItem: toOfficialSkillAdminItem(*rec),
		SkillMD:                pkg.SkillMD,
		Files:                  pkg.Files,
	}, nil
}

// Update 更新官方技能元数据与（可选）新版本技能包；若仅改元数据则保留原包，若修改 SKILL.md 则保留附属文件重算哈希与重打包。
func (s *OfficialSkillService) Update(ctx context.Context, id int64, input UpdateOfficialSkillInput) (*OfficialSkillAdminDetail, error) {
	if s == nil || s.repo == nil || id <= 0 {
		return nil, ErrOfficialSkillNotFound
	}
	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrOfficialSkillNotFound
	}

	existingSkillMD, existingFiles, err := InspectOfficialSkillPackage(existing.PackageBytes)
	if err != nil {
		return nil, err
	}
	existingFM, err := ParseOfficialSkillFrontmatter(existingSkillMD)
	if err != nil {
		return nil, err
	}

	activeFM := existingFM
	activeSkillMD := existingSkillMD
	activeFiles := existingFiles
	pkgBytes := existing.PackageBytes
	pkgSize := existing.PackageSize
	contentSHA := existing.ContentSHA256
	fileCount := existing.FileCount

	switch {
	case len(input.FileBytes) > 0:
		pkg, pkgErr := normalizeUploadedSkillSource(input.FileName, input.FileBytes)
		if pkgErr != nil {
			return nil, pkgErr
		}
		activeFM = pkg.Frontmatter
		activeSkillMD = pkg.SkillMD
		activeFiles = pkg.Files
		pkgBytes = pkg.PackageBytes
		pkgSize = pkg.PackageSize
		contentSHA = pkg.ContentSHA256
		fileCount = pkg.FileCount
	case input.SkillMD != nil && *input.SkillMD != existingSkillMD:
		if strings.TrimSpace(*input.SkillMD) == "" {
			return nil, infraerrors.BadRequest("INVALID_SKILL_MD", "SKILL.md content must not be empty")
		}
		pkg, pkgErr := ReplaceSkillMDInExistingZip(existing.PackageBytes, *input.SkillMD)
		if pkgErr != nil {
			return nil, pkgErr
		}
		activeFM = pkg.Frontmatter
		activeSkillMD = pkg.SkillMD
		activeFiles = pkg.Files
		pkgBytes = pkg.PackageBytes
		pkgSize = pkg.PackageSize
		contentSHA = pkg.ContentSHA256
		fileCount = pkg.FileCount
	}

	targetSlug := existing.Slug
	if input.Slug != nil && strings.TrimSpace(*input.Slug) != "" {
		validatedSlug, slugErr := ValidateOfficialSkillSlug(*input.Slug)
		if slugErr != nil {
			return nil, slugErr
		}
		targetSlug = validatedSlug
	}
	if targetSlug != activeFM.Name {
		return nil, infraerrors.BadRequest("SLUG_FRONTMATTER_MISMATCH", fmt.Sprintf("slug %q must match SKILL.md frontmatter name %q", targetSlug, activeFM.Name))
	}

	displayName := existing.DisplayName
	if input.DisplayName != nil {
		if trimmed := strings.TrimSpace(*input.DisplayName); trimmed != "" {
			displayName = trimmed
		}
	}
	description := existing.Description
	if input.Description != nil {
		trimmed := strings.TrimSpace(*input.Description)
		if trimmed == "" {
			description = activeFM.Description
		} else {
			description = trimmed
		}
	}
	category := existing.Category
	if input.Category != nil {
		category = strings.TrimSpace(*input.Category)
	}
	version := existing.Version
	if input.Version != nil {
		version = strings.TrimSpace(*input.Version)
	}
	changelog := existing.Changelog
	if input.Changelog != nil {
		changelog = strings.TrimSpace(*input.Changelog)
	}
	enabled := existing.Enabled
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	recommended := existing.Recommended
	if input.Recommended != nil {
		recommended = *input.Recommended
	}
	sortOrder := existing.SortOrder
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}

	displayName, description, category, version, err = validateOfficialSkillMetadata(displayName, description, category, version)
	if err != nil {
		return nil, err
	}

	updated := &OfficialSkillRecord{
		ID:            existing.ID,
		Slug:          targetSlug,
		DisplayName:   displayName,
		Description:   description,
		Category:      category,
		Version:       version,
		Changelog:     changelog,
		Enabled:       enabled,
		Recommended:   recommended,
		SortOrder:     sortOrder,
		PackageBytes:  pkgBytes,
		PackageSize:   pkgSize,
		ContentSHA256: contentSHA,
		FileCount:     fileCount,
		CreatedAt:     existing.CreatedAt,
	}
	if err := s.repo.Update(ctx, updated); err != nil {
		return nil, err
	}
	return &OfficialSkillAdminDetail{
		OfficialSkillAdminItem: toOfficialSkillAdminItem(*updated),
		SkillMD:                activeSkillMD,
		Files:                  activeFiles,
	}, nil
}

// SetEnabled 切换官方技能启用/停用状态。
func (s *OfficialSkillService) SetEnabled(ctx context.Context, id int64, enabled bool) (*OfficialSkillAdminItem, error) {
	if s == nil || s.repo == nil || id <= 0 {
		return nil, ErrOfficialSkillNotFound
	}
	rec, err := s.repo.SetEnabled(ctx, id, enabled)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrOfficialSkillNotFound
	}
	item := toOfficialSkillAdminItem(*rec)
	return &item, nil
}

// Delete 删除指定官方技能记录。
func (s *OfficialSkillService) Delete(ctx context.Context, id int64) error {
	if s == nil || s.repo == nil || id <= 0 {
		return ErrOfficialSkillNotFound
	}
	return s.repo.Delete(ctx, id)
}
