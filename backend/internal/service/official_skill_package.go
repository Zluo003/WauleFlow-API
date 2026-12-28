package service

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"gopkg.in/yaml.v3"
)

const (
	MaxOfficialSkillPackageBytes     = 20 * 1024 * 1024 // 20MB 单包/单文件/总解压体积上限
	MaxOfficialSkillUploadBytes      = 24 * 1024 * 1024 // multipart 请求体保护上限
	MaxOfficialSkillFileCount        = 500              // 单技能包最大文件数，防 zip bomb
	MaxOfficialSkillPathLength       = 1024             // 与客户端 skillPath 上限对齐
	MaxOfficialSkillDescriptionRunes = 1024
	officialSkillMainFileName        = "SKILL.md"
)

var (
	officialSkillSlugPattern           = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
	officialSkillReservedDevicePattern = regexp.MustCompile(`(?i)^(con|prn|aux|nul|conin\$|conout\$|com[1-9\x{00b9}\x{00b2}\x{00b3}]|lpt[1-9\x{00b9}\x{00b2}\x{00b3}])$`)
	officialSkillReservedMap           = map[string]struct{}{
		".":        {},
		"..":       {},
		"__macosx": {},
		"con":      {},
		"prn":      {},
		"aux":      {},
		"nul":      {},
		"com1":     {},
		"com2":     {},
		"com3":     {},
		"com4":     {},
		"com5":     {},
		"com6":     {},
		"com7":     {},
		"com8":     {},
		"com9":     {},
		"lpt1":     {},
		"lpt2":     {},
		"lpt3":     {},
		"lpt4":     {},
		"lpt5":     {},
		"lpt6":     {},
		"lpt7":     {},
		"lpt8":     {},
		"lpt9":     {},
	}
	deterministicZipModTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
)

// OfficialSkillFrontmatter 描述 SKILL.md 顶部的 YAML frontmatter 字段（name 与 description 必填，其余可选）。
type OfficialSkillFrontmatter struct {
	Name        string
	Description string
	DisplayName string
	Version     string
	Category    string
	Changelog   string
	Recommended *bool
	SortOrder   *int
}

// OfficialSkillFileItem 描述技能包内的单个文件元数据。
type OfficialSkillFileItem struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// NormalizedOfficialSkillPackage 描述规范化与校验完成后的官方技能包产物。
type NormalizedOfficialSkillPackage struct {
	Frontmatter   OfficialSkillFrontmatter
	SkillMD       string
	Files         []OfficialSkillFileItem
	PackageBytes  []byte
	PackageSize   int64
	ContentSHA256 string
	FileCount     int
}

// ValidateOfficialSkillSlug 校验技能标识是否符合安全路径段与非保留名规则。
func ValidateOfficialSkillSlug(raw string) (string, error) {
	slug := strings.TrimSpace(raw)
	if slug == "" {
		return "", infraerrors.BadRequest("INVALID_SKILL_SLUG", "skill slug is required")
	}
	if !officialSkillSlugPattern.MatchString(slug) {
		return "", infraerrors.BadRequest("INVALID_SKILL_SLUG", "skill slug must match ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$")
	}
	if strings.Contains(slug, "..") {
		return "", infraerrors.BadRequest("INVALID_SKILL_SLUG", "skill slug must not contain '..'")
	}
	if _, reserved := officialSkillReservedMap[strings.ToLower(slug)]; reserved {
		return "", infraerrors.BadRequest("INVALID_SKILL_SLUG", fmt.Sprintf("skill slug %q is a reserved name", slug))
	}
	return slug, nil
}

// ParseOfficialSkillFrontmatter 严格解析并校验 SKILL.md 顶部 YAML frontmatter（必须含合法 name 与非空 <=1024 字符 description）。
func ParseOfficialSkillFrontmatter(rawContent string) (OfficialSkillFrontmatter, error) {
	cleaned := strings.TrimPrefix(rawContent, "\ufeff")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")

	if !strings.HasPrefix(cleaned, "---\n") {
		return OfficialSkillFrontmatter{}, infraerrors.BadRequest("INVALID_SKILL_FRONTMATTER", "SKILL.md must start with YAML frontmatter delimited by '---'")
	}

	rest := cleaned[len("---\n"):]
	lines := strings.Split(rest, "\n")
	endIdx := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" || trimmed == "..." {
			endIdx = i
			break
		}
	}
	if endIdx < 0 {
		return OfficialSkillFrontmatter{}, infraerrors.BadRequest("INVALID_SKILL_FRONTMATTER", "SKILL.md YAML frontmatter is missing closing '---' delimiter")
	}

	yamlBlock := strings.Join(lines[:endIdx], "\n")
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(yamlBlock), &parsed); err != nil {
		return OfficialSkillFrontmatter{}, infraerrors.BadRequest("INVALID_SKILL_FRONTMATTER", "invalid YAML frontmatter in SKILL.md: "+err.Error())
	}
	if len(parsed) == 0 {
		return OfficialSkillFrontmatter{}, infraerrors.BadRequest("INVALID_SKILL_FRONTMATTER", "SKILL.md frontmatter must not be empty")
	}

	rawName, ok := parsed["name"].(string)
	if !ok || strings.TrimSpace(rawName) == "" {
		return OfficialSkillFrontmatter{}, infraerrors.BadRequest("INVALID_SKILL_FRONTMATTER", "SKILL.md frontmatter requires a non-empty string 'name'")
	}
	validName, err := ValidateOfficialSkillSlug(rawName)
	if err != nil {
		return OfficialSkillFrontmatter{}, infraerrors.BadRequest("INVALID_SKILL_FRONTMATTER", "invalid SKILL.md frontmatter 'name': "+err.Error())
	}

	rawDesc, ok := parsed["description"].(string)
	if !ok || strings.TrimSpace(rawDesc) == "" {
		return OfficialSkillFrontmatter{}, infraerrors.BadRequest("INVALID_SKILL_FRONTMATTER", "SKILL.md frontmatter requires a non-empty string 'description'")
	}
	desc := strings.TrimSpace(rawDesc)
	if utf8.RuneCountInString(desc) > MaxOfficialSkillDescriptionRunes {
		return OfficialSkillFrontmatter{}, infraerrors.BadRequest("INVALID_SKILL_FRONTMATTER", fmt.Sprintf("SKILL.md frontmatter 'description' must be <= %d characters", MaxOfficialSkillDescriptionRunes))
	}

	var docNode yaml.Node
	_ = yaml.Unmarshal([]byte(yamlBlock), &docNode)
	topNode, metaNode := extractFrontmatterYAMLNodes(&docNode)
	metaMap := extractFrontmatterMetadataMap(parsed["metadata"])

	displayName := truncateRunes(pickFrontmatterString(metaMap, parsed, "displayName", "display_name"), 255)
	version := truncateRunes(pickFrontmatterVersion(metaNode, topNode, metaMap, parsed), 64)
	category := truncateRunes(pickFrontmatterString(metaMap, parsed, "category"), 64)
	changelog := pickFrontmatterString(metaMap, parsed, "changelog")
	recommended := pickFrontmatterBool(metaMap, parsed, "recommended")
	sortOrder := pickFrontmatterInt(metaMap, parsed, "sortOrder", "sort_order")

	return OfficialSkillFrontmatter{
		Name:        validName,
		Description: desc,
		DisplayName: displayName,
		Version:     version,
		Category:    category,
		Changelog:   changelog,
		Recommended: recommended,
		SortOrder:   sortOrder,
	}, nil
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes])
}

func extractFrontmatterMetadataMap(raw any) map[string]any {
	switch m := raw.(type) {
	case map[string]any:
		return m
	case map[any]any:
		out := make(map[string]any, len(m))
		for k, v := range m {
			if ks, ok := k.(string); ok {
				out[ks] = v
			}
		}
		return out
	default:
		return nil
	}
}

func extractFrontmatterYAMLNodes(doc *yaml.Node) (topMap *yaml.Node, metaMap *yaml.Node) {
	if doc == nil {
		return nil, nil
	}
	root := doc
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		root = root.Content[0]
	}
	if root.Kind == yaml.AliasNode && root.Alias != nil {
		root = root.Alias
	}
	if root.Kind != yaml.MappingNode {
		return nil, nil
	}
	topMap = root
	if candidate := lookupYAMLMappingNode(topMap, "metadata"); candidate != nil && candidate.Kind == yaml.MappingNode {
		metaMap = candidate
	}
	return topMap, metaMap
}

func lookupYAMLMappingNode(mapping *yaml.Node, key string) *yaml.Node {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			val := mapping.Content[i+1]
			if val.Kind == yaml.AliasNode && val.Alias != nil {
				val = val.Alias
			}
			return val
		}
	}
	return nil
}

func scalarVersionFromYAMLNode(node *yaml.Node) string {
	if node == nil || node.Kind != yaml.ScalarNode {
		return ""
	}
	switch node.Tag {
	case "!!str", "!!int", "!!float":
		return strings.TrimSpace(node.Value)
	default:
		return ""
	}
}

func scalarVersionFromAny(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case uint64:
		return strconv.FormatUint(val, 10)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	default:
		return ""
	}
}

func pickFrontmatterVersion(metaNode, topNode *yaml.Node, metaMap, topMap map[string]any) string {
	if s := scalarVersionFromYAMLNode(lookupYAMLMappingNode(metaNode, "version")); s != "" {
		return s
	}
	if metaMap != nil {
		if s := scalarVersionFromAny(metaMap["version"]); s != "" {
			return s
		}
	}
	if s := scalarVersionFromYAMLNode(lookupYAMLMappingNode(topNode, "version")); s != "" {
		return s
	}
	if topMap != nil {
		if s := scalarVersionFromAny(topMap["version"]); s != "" {
			return s
		}
	}
	return ""
}

func pickFrontmatterString(meta, top map[string]any, keys ...string) string {
	for _, src := range []map[string]any{meta, top} {
		if src == nil {
			continue
		}
		for _, k := range keys {
			if raw, ok := src[k].(string); ok {
				if trimmed := strings.TrimSpace(raw); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return ""
}

func pickFrontmatterBool(meta, top map[string]any, keys ...string) *bool {
	for _, src := range []map[string]any{meta, top} {
		if src == nil {
			continue
		}
		for _, k := range keys {
			if raw, ok := src[k].(bool); ok {
				v := raw
				return &v
			}
		}
	}
	return nil
}

func pickFrontmatterInt(meta, top map[string]any, keys ...string) *int {
	const maxInt = int(^uint(0) >> 1)
	const minInt = -maxInt - 1
	for _, src := range []map[string]any{meta, top} {
		if src == nil {
			continue
		}
		for _, k := range keys {
			raw, exists := src[k]
			if !exists {
				continue
			}
			switch n := raw.(type) {
			case int:
				v := n
				return &v
			case int64:
				if n >= int64(minInt) && n <= int64(maxInt) {
					v := int(n)
					return &v
				}
			case uint64:
				if n <= uint64(maxInt) {
					v := int(n)
					return &v
				}
			}
		}
	}
	return nil
}

// ComputeOfficialSkillContentSHA256 计算跨端 100% 确定性的技能内容指纹。
// 算法：排除 __MACOSX/、.DS_Store 及以 .wauleflow 开头的隐藏元文件；
// 按相对路径（`/` 分隔、无前导 `./` 或 `/`）UTF-8 字典序升序排序；
// 依次写入 relPath + \x00 + strconv.Itoa(len(data)) + \x00 + data + \x00，输出 64 位小写 hex。
func ComputeOfficialSkillContentSHA256(files map[string][]byte) string {
	paths := make([]string, 0, len(files))
	for relPath := range files {
		if shouldIgnoreOfficialSkillPath(relPath) {
			continue
		}
		paths = append(paths, relPath)
	}
	sort.Strings(paths)

	h := sha256.New()
	for _, relPath := range paths {
		data := files[relPath]
		_, _ = h.Write([]byte(relPath))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(strconv.Itoa(len(data))))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(data)
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func shouldIgnoreOfficialSkillPath(relPath string) bool {
	if relPath == "" {
		return true
	}
	for _, seg := range strings.Split(relPath, "/") {
		if seg == "" || seg == "__MACOSX" || seg == ".DS_Store" || strings.HasPrefix(seg, ".wauleflow") {
			return true
		}
	}
	return false
}

// isSafeOfficialSkillPathSegment 与客户端 isSafeSegment 保持一致，拦截非法字符、段尾空格/点及 Windows 保留设备名。
func isSafeOfficialSkillPathSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." {
		return false
	}
	if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
		return false
	}
	for _, r := range seg {
		if r <= 0x1f {
			return false
		}
		switch r {
		case '\\', '/', '<', '>', ':', '"', '|', '?', '*':
			return false
		}
	}
	base := seg
	if idx := strings.IndexByte(base, '.'); idx >= 0 {
		base = base[:idx]
	}
	base = strings.TrimRightFunc(base, unicode.IsSpace)
	return !officialSkillReservedDevicePattern.MatchString(base)
}

// sanitizeZipEntryPath 校验并规范化 zip 条目相对路径，拦截绝对路径、zip slip（..）、空字节、Windows 盘符及非法路径段。
func sanitizeZipEntryPath(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", infraerrors.BadRequest("INVALID_SKILL_PACKAGE", "zip entry path must be valid UTF-8")
	}
	if strings.ContainsRune(raw, '\x00') {
		return "", infraerrors.BadRequest("INVALID_SKILL_PACKAGE", "zip entry path contains null byte")
	}
	replaced := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(replaced, "/") {
		return "", infraerrors.BadRequest("INVALID_SKILL_PACKAGE", fmt.Sprintf("zip entry %q must not be an absolute path", raw))
	}
	// 拦截 Windows 盘符（如 C:/foo）
	if len(replaced) >= 2 && replaced[1] == ':' && ((replaced[0] >= 'a' && replaced[0] <= 'z') || (replaced[0] >= 'A' && replaced[0] <= 'Z')) {
		return "", infraerrors.BadRequest("INVALID_SKILL_PACKAGE", fmt.Sprintf("zip entry %q must not contain drive letter", raw))
	}

	rawSegs := strings.Split(replaced, "/")
	cleanSegs := make([]string, 0, len(rawSegs))
	for _, seg := range rawSegs {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", infraerrors.BadRequest("INVALID_SKILL_PACKAGE", fmt.Sprintf("zip entry %q contains unsafe path traversal '..'", raw))
		}
		if !isSafeOfficialSkillPathSegment(seg) {
			return "", infraerrors.BadRequest("INVALID_SKILL_PACKAGE", fmt.Sprintf("zip entry %q contains unsafe path segment %q", raw, seg))
		}
		cleanSegs = append(cleanSegs, seg)
	}
	if len(cleanSegs) == 0 {
		return "", nil
	}
	cleaned := path.Join(cleanSegs...)
	if len(cleaned) > MaxOfficialSkillPathLength {
		return "", infraerrors.BadRequest("INVALID_SKILL_PACKAGE", fmt.Sprintf("zip entry %q exceeds maximum path length (%d)", raw, MaxOfficialSkillPathLength))
	}
	return cleaned, nil
}

// extractSkillFilesFromZip 从原始或已规范化的 zip 中安全提取全部普通文件（自动剥离单层包装目录，过滤无关元文件）。
func extractSkillFilesFromZip(rawZip []byte) (map[string][]byte, error) {
	if len(rawZip) == 0 {
		return nil, infraerrors.BadRequest("INVALID_SKILL_PACKAGE", "skill zip package is empty")
	}
	if len(rawZip) > MaxOfficialSkillPackageBytes {
		return nil, infraerrors.BadRequest("SKILL_PACKAGE_TOO_LARGE", fmt.Sprintf("skill package exceeds maximum size of %d bytes", MaxOfficialSkillPackageBytes))
	}

	zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
	if err != nil {
		return nil, infraerrors.BadRequest("INVALID_SKILL_PACKAGE", "invalid zip archive: "+err.Error())
	}

	type rawEntry struct {
		relPath string
		file    *zip.File
	}
	entries := make([]rawEntry, 0, len(zr.File))
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, infraerrors.BadRequest("INVALID_SKILL_PACKAGE", fmt.Sprintf("symbolic link %q is not allowed in skill package", f.Name))
		}
		cleanPath, pathErr := sanitizeZipEntryPath(f.Name)
		if pathErr != nil {
			return nil, pathErr
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(strings.ReplaceAll(f.Name, "\\", "/"), "/") || cleanPath == "" {
			continue
		}
		if shouldIgnoreOfficialSkillPath(cleanPath) {
			continue
		}
		entries = append(entries, rawEntry{relPath: cleanPath, file: f})
		if len(entries) > MaxOfficialSkillFileCount {
			return nil, infraerrors.BadRequest("INVALID_SKILL_PACKAGE", fmt.Sprintf("skill package exceeds maximum file count (%d)", MaxOfficialSkillFileCount))
		}
	}

	if len(entries) == 0 {
		return nil, infraerrors.BadRequest("INVALID_SKILL_PACKAGE", "skill zip package contains no valid files")
	}

	// 自动识别并剥离单层包装目录（例如 my-skill/SKILL.md -> SKILL.md）
	hasRootSkillMD := false
	topDirs := make(map[string]struct{})
	allNested := true
	for _, e := range entries {
		if e.relPath == officialSkillMainFileName {
			hasRootSkillMD = true
		}
		slashIdx := strings.IndexByte(e.relPath, '/')
		if slashIdx <= 0 {
			allNested = false
		} else {
			topDirs[e.relPath[:slashIdx]] = struct{}{}
		}
	}
	stripPrefix := ""
	if !hasRootSkillMD && allNested && len(topDirs) == 1 {
		for dir := range topDirs {
			candidatePrefix := dir + "/"
			for _, e := range entries {
				if e.relPath == candidatePrefix+officialSkillMainFileName {
					stripPrefix = candidatePrefix
					break
				}
			}
		}
	}

	files := make(map[string][]byte, len(entries))
	seenLower := make(map[string]string, len(entries))
	var totalBytes int64

	for _, e := range entries {
		finalPath := e.relPath
		if stripPrefix != "" {
			finalPath = strings.TrimPrefix(finalPath, stripPrefix)
		}
		if finalPath == "" || shouldIgnoreOfficialSkillPath(finalPath) {
			continue
		}
		lowerKey := strings.ToLower(finalPath)
		if prev, dup := seenLower[lowerKey]; dup {
			return nil, infraerrors.BadRequest("INVALID_SKILL_PACKAGE", fmt.Sprintf("duplicate or case-conflicting file path in skill package: %q and %q", prev, finalPath))
		}
		seenLower[lowerKey] = finalPath

		rc, openErr := e.file.Open()
		if openErr != nil {
			return nil, infraerrors.BadRequest("INVALID_SKILL_PACKAGE", fmt.Sprintf("failed to read zip entry %q: %v", e.file.Name, openErr))
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, MaxOfficialSkillPackageBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return nil, infraerrors.BadRequest("INVALID_SKILL_PACKAGE", fmt.Sprintf("failed to extract zip entry %q: %v", e.file.Name, readErr))
		}
		if len(data) > MaxOfficialSkillPackageBytes {
			return nil, infraerrors.BadRequest("SKILL_PACKAGE_TOO_LARGE", fmt.Sprintf("file %q exceeds maximum allowed size (%d bytes)", finalPath, MaxOfficialSkillPackageBytes))
		}
		totalBytes += int64(len(data))
		if totalBytes > MaxOfficialSkillPackageBytes {
			return nil, infraerrors.BadRequest("SKILL_PACKAGE_TOO_LARGE", fmt.Sprintf("total uncompressed size exceeds maximum allowed size (%d bytes)", MaxOfficialSkillPackageBytes))
		}
		files[finalPath] = data
	}

	return files, nil
}

// buildNormalizedOfficialSkillPackage 校验 SKILL.md frontmatter、计算确定性内容指纹并重打包干净标准 .zip。
func buildNormalizedOfficialSkillPackage(files map[string][]byte) (*NormalizedOfficialSkillPackage, error) {
	skillMDBytes, exists := files[officialSkillMainFileName]
	if !exists {
		return nil, infraerrors.BadRequest("MISSING_SKILL_MD", "skill package must contain SKILL.md at root directory")
	}
	if !utf8.Valid(skillMDBytes) {
		return nil, infraerrors.BadRequest("INVALID_SKILL_MD", "SKILL.md must be valid UTF-8 text")
	}
	skillMD := string(skillMDBytes)
	fm, err := ParseOfficialSkillFrontmatter(skillMD)
	if err != nil {
		return nil, err
	}

	paths := make([]string, 0, len(files))
	for p := range files {
		if shouldIgnoreOfficialSkillPath(p) {
			continue
		}
		paths = append(paths, p)
	}
	sort.Strings(paths)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fileItems := make([]OfficialSkillFileItem, 0, len(paths))
	for _, p := range paths {
		data := files[p]
		hdr := &zip.FileHeader{
			Name:     p,
			Method:   zip.Deflate,
			Modified: deterministicZipModTime,
		}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return nil, fmt.Errorf("create zip entry %s: %w", p, err)
		}
		if _, err := w.Write(data); err != nil {
			_ = zw.Close()
			return nil, fmt.Errorf("write zip entry %s: %w", p, err)
		}
		fileItems = append(fileItems, OfficialSkillFileItem{
			Path: p,
			Size: int64(len(data)),
		})
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("finalize zip package: %w", err)
	}

	pkgBytes := buf.Bytes()
	if len(pkgBytes) > MaxOfficialSkillPackageBytes {
		return nil, infraerrors.BadRequest("SKILL_PACKAGE_TOO_LARGE", fmt.Sprintf("normalized zip package exceeds maximum size (%d bytes)", MaxOfficialSkillPackageBytes))
	}

	return &NormalizedOfficialSkillPackage{
		Frontmatter:   fm,
		SkillMD:       skillMD,
		Files:         fileItems,
		PackageBytes:  pkgBytes,
		PackageSize:   int64(len(pkgBytes)),
		ContentSHA256: ComputeOfficialSkillContentSHA256(files),
		FileCount:     len(fileItems),
	}, nil
}

// NormalizeOfficialSkillZip 校验并规范化上传的 .zip 技能压缩包。
func NormalizeOfficialSkillZip(rawZip []byte) (*NormalizedOfficialSkillPackage, error) {
	files, err := extractSkillFilesFromZip(rawZip)
	if err != nil {
		return nil, err
	}
	return buildNormalizedOfficialSkillPackage(files)
}

// NormalizeOfficialSkillMarkdown 将单个 SKILL.md 文本规范化为仅含 SKILL.md 的标准 .zip 技能包。
func NormalizeOfficialSkillMarkdown(skillMD string) (*NormalizedOfficialSkillPackage, error) {
	if strings.TrimSpace(skillMD) == "" {
		return nil, infraerrors.BadRequest("INVALID_SKILL_MD", "SKILL.md content is required")
	}
	data := []byte(skillMD)
	if len(data) > MaxOfficialSkillPackageBytes {
		return nil, infraerrors.BadRequest("SKILL_PACKAGE_TOO_LARGE", fmt.Sprintf("SKILL.md exceeds maximum allowed size (%d bytes)", MaxOfficialSkillPackageBytes))
	}
	return buildNormalizedOfficialSkillPackage(map[string][]byte{
		officialSkillMainFileName: data,
	})
}

// ReplaceSkillMDInExistingZip 保留已有技能包中的全部附属文件，仅更新 SKILL.md 内容并重算内容指纹与标准 .zip。
func ReplaceSkillMDInExistingZip(existingZip []byte, newSkillMD string) (*NormalizedOfficialSkillPackage, error) {
	if strings.TrimSpace(newSkillMD) == "" {
		return nil, infraerrors.BadRequest("INVALID_SKILL_MD", "SKILL.md content is required")
	}
	files, err := extractSkillFilesFromZip(existingZip)
	if err != nil {
		return nil, err
	}
	newBytes := []byte(newSkillMD)
	totalBytes := int64(len(newBytes))
	for p, b := range files {
		if p == officialSkillMainFileName {
			continue
		}
		totalBytes += int64(len(b))
	}
	if totalBytes > MaxOfficialSkillPackageBytes {
		return nil, infraerrors.BadRequest("SKILL_PACKAGE_TOO_LARGE", fmt.Sprintf("total uncompressed size exceeds maximum allowed size (%d bytes)", MaxOfficialSkillPackageBytes))
	}
	files[officialSkillMainFileName] = newBytes
	return buildNormalizedOfficialSkillPackage(files)
}

// InspectOfficialSkillPackage 解包已存储的标准 zip，提取 SKILL.md 文本与文件清单供管理端详情展示。
func InspectOfficialSkillPackage(pkgBytes []byte) (string, []OfficialSkillFileItem, error) {
	files, err := extractSkillFilesFromZip(pkgBytes)
	if err != nil {
		return "", nil, err
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	items := make([]OfficialSkillFileItem, 0, len(paths))
	for _, p := range paths {
		items = append(items, OfficialSkillFileItem{
			Path: p,
			Size: int64(len(files[p])),
		})
	}
	return string(files[officialSkillMainFileName]), items, nil
}

// isLikelyZipArchive 判断上传内容是 zip 压缩包还是 markdown 文件。
func isLikelyZipArchive(filename string, raw []byte) bool {
	lowerName := strings.ToLower(strings.TrimSpace(filename))
	if strings.HasSuffix(lowerName, ".zip") {
		return true
	}
	if strings.HasSuffix(lowerName, ".md") || strings.HasSuffix(lowerName, ".markdown") {
		return false
	}
	return len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' && (raw[2] == 3 || raw[2] == 5 || raw[2] == 7)
}

// sanitizeDownloadFilenamePart 清洗版本号等响应头文件名片段，防止 HTTP Header 注入与非法字符。
func sanitizeDownloadFilenamePart(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "1.0.0"
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			_, _ = b.WriteRune(r)
		} else {
			_ = b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._-")
	if out == "" {
		return "1.0.0"
	}
	return out
}
