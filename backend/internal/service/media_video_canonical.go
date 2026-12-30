package service

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

const (
	VideoTaskTypeAuto      = "auto"
	VideoTaskTypeReference = "reference"
	VideoTaskTypeEdit      = "edit"
	VideoTaskTypeExtend    = "extend"

	VideoInputRelayPresignTTL = 2 * time.Hour
)

var refPlaceholderRegex = regexp.MustCompile(`\{\{\s*ref\s+(\d+)\s*\}\}`)

// UnifiedVideoRequest 描述 POST /v1/videos 与 POST /v1/videos/generations 的扁平下游标准请求体，
// 同时兼容部分嵌套字段与常见别名以便外部调用方与桌面端统一接入。
type UnifiedVideoRequest struct {
	Model           string           `json:"model"`
	ClientTaskID    string           `json:"client_task_id,omitempty"`
	TaskType        string           `json:"task_type,omitempty"`
	Action          string           `json:"action,omitempty"`
	Prompt          string           `json:"prompt"`
	NegativePrompt  string           `json:"negative_prompt,omitempty"`
	Resolution      string           `json:"resolution,omitempty"`
	Ratio           string           `json:"ratio,omitempty"`
	AspectRatio     string           `json:"aspect_ratio,omitempty"`
	Duration        *int             `json:"duration,omitempty"`
	Seconds         *int             `json:"seconds,omitempty"`
	Draft           *bool            `json:"draft,omitempty"`
	DraftTaskID     string           `json:"draft_task_id,omitempty"`
	GenerateAudio   *bool            `json:"generate_audio,omitempty"`
	Audio           *bool            `json:"audio,omitempty"`
	ReturnLastFrame *bool            `json:"return_last_frame,omitempty"`
	CameraFixed     *bool            `json:"camera_fixed,omitempty"`
	Seed            *int64           `json:"seed,omitempty"`
	Watermark       *bool            `json:"watermark,omitempty"`
	FirstFrame      string           `json:"first_frame,omitempty"`
	LastFrame       string           `json:"last_frame,omitempty"`
	FirstImage      string           `json:"first_image,omitempty"`
	LastImage       string           `json:"last_image,omitempty"`
	Content         []map[string]any `json:"content,omitempty"`
	Images          []string         `json:"images,omitempty"`
	Videos          []string         `json:"videos,omitempty"`
	Audios          []string         `json:"audios,omitempty"`
	ReferenceImages []string         `json:"referenceImages,omitempty"`
	ReferenceVideos []string         `json:"referenceVideos,omitempty"`
	ReferenceAudios []string         `json:"referenceAudios,omitempty"`
	ReferenceOrder  []any            `json:"reference_order,omitempty"`
	InputMeta       map[string]any   `json:"input_meta,omitempty"`
	Params          map[string]any   `json:"params,omitempty"`
	Input           *MediaTaskInput  `json:"input,omitempty"`
}

// UnifiedVideoJobSpec 是经过严格规范化、SSRF 校验与跨模型预处理后的标准视频任务中间表示。
type UnifiedVideoJobSpec struct {
	TaskID              string
	LogicalModel        string
	UpstreamModel       string
	TaskType            string // "auto" | "reference" | "edit" | "extend"
	Prompt              string // 原始提示词
	TranslatedPrompt    string // 已将 {{ref N}} 翻译为 @图K / @视频K / @音频K 的最终提示词
	NegativePrompt      string
	Resolution          string // 小写：480p / 720p / 1080p / 4k
	Ratio               string // 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9 / adaptive
	Duration            int    // <=0 表示未显式指定或请求 -1（由适配器规则处理）
	DurationExplicit    bool
	Draft               bool
	DraftTaskID         string
	GenerateAudio       *bool
	ReturnLastFrame     *bool
	CameraFixed         *bool
	Seed                *int64
	Watermark           *bool
	FirstFrameURL       string
	LastFrameURL        string
	ImageURLs           []string
	VideoURLs           []string
	AudioURLs           []string
	ReferenceOrder      []any
	InputVideoDurations []float64
	InputMeta           map[string]any
	IdempotencyKey      string
}

// PublicImageItem 对齐下游 images[] 快捷项（含图层元数据）。
type PublicImageItem struct {
	URL   string               `json:"url"`
	Size  string               `json:"size,omitempty"`
	Layer *MediaImageLayerMeta `json:"layer,omitempty"`
}

// PublicImageDataItem 对齐 OpenAI 风格 data[] 快捷项。
type PublicImageDataItem struct {
	URL  string `json:"url"`
	Size string `json:"size,omitempty"`
}

// PublicVideoTaskView 是严格对齐下游契约的 5 态脱敏多模态任务响应体（视频/图片同核，绝不暴露上游供应商细节）。
type PublicVideoTaskView struct {
	ID            string                   `json:"id"`
	TaskID        string                   `json:"task_id"`
	Object        string                   `json:"object"`
	ClientTaskID  string                   `json:"client_task_id,omitempty"`
	Modality      string                   `json:"modality"`
	Action        string                   `json:"action"`
	TaskType      string                   `json:"task_type,omitempty"`
	Model         string                   `json:"model"`
	Status        string                   `json:"status"` // queued | running | succeeded | failed | cancelled
	Progress      int                      `json:"progress"`
	VideoURL      string                   `json:"video_url,omitempty"`
	LastFrameURL  string                   `json:"last_frame_url,omitempty"`
	AudioURL      string                   `json:"audio_url,omitempty"`
	Draft         *MediaTaskDraftMeta      `json:"draft,omitempty"`
	Midjourney    *MediaTaskMidjourneyMeta `json:"midjourney,omitempty"`
	Music         *MediaTaskMusicMeta      `json:"music,omitempty"`
	Outputs       []MediaTaskOutput        `json:"outputs"`
	Images        []PublicImageItem        `json:"images,omitempty"`
	Data          []PublicImageDataItem    `json:"data,omitempty"`
	URLs          []string                 `json:"urls,omitempty"`
	Usage         *MediaTaskUsage          `json:"usage,omitempty"`
	EstimatedCost float64                  `json:"estimated_cost"`
	HoldAmount    float64                  `json:"hold_amount"`
	ActualCost    float64                  `json:"actual_cost"`
	Error         *MediaTaskError          `json:"error"`
	CreatedAt     time.Time                `json:"created_at"`
	StartedAt     *time.Time               `json:"started_at,omitempty"`
	CompletedAt   *time.Time               `json:"completed_at,omitempty"`
	UpdatedAt     time.Time                `json:"updated_at"`
}

// PublicVideoTaskListResponse 是 GET /v1/videos 与 GET /v1/media/tasks 的脱敏列表响应。
type PublicVideoTaskListResponse struct {
	Object   string                `json:"object,omitempty"`
	Data     []PublicVideoTaskView `json:"data,omitempty"`
	Items    []PublicVideoTaskView `json:"items"`
	Total    int64                 `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
}

// PublicVideoModelsListResponse 是 GET /v1/videos/models 响应体。
type PublicVideoModelsListResponse struct {
	Object string              `json:"object"`
	Data   []CatalogMediaModel `json:"data"`
}

// NormalizePublicMediaStatus 将内部 8 态收敛为契约规定的 5 态唯一枚举。
func NormalizePublicMediaStatus(internalStatus string) string {
	switch strings.ToLower(strings.TrimSpace(internalStatus)) {
	case MediaTaskStatusQueued:
		return MediaTaskStatusQueued
	case MediaTaskStatusSubmitted, MediaTaskStatusRunning, MediaTaskStatusPersisting:
		return MediaTaskStatusRunning
	case MediaTaskStatusSucceeded:
		return MediaTaskStatusSucceeded
	case MediaTaskStatusCancelled:
		return MediaTaskStatusCancelled
	case MediaTaskStatusFailed, MediaTaskStatusExpired:
		return MediaTaskStatusFailed
	default:
		return MediaTaskStatusRunning
	}
}

// ToPublicMediaTaskView 将内部 MediaTaskRecord 转为 /v1/media/tasks* 统一数据面脱敏视图。
// 保留 status/progress/outputs/images/urls/video_url，显式省略顶层 data 数组，避免旧版客户端误当作 {code, data} 控制面信封拆包。
func ToPublicMediaTaskView(task *MediaTaskRecord) *PublicVideoTaskView {
	view := ToPublicVideoTaskView(task)
	if view == nil {
		return nil
	}
	view.Data = nil
	return view
}

// ToPublicVideoTaskView 将内部 MediaTaskRecord 转为完全脱敏、5 态归一的下游标准响应体。
func ToPublicVideoTaskView(task *MediaTaskRecord) *PublicVideoTaskView {
	if task == nil {
		return nil
	}
	pubStatus := NormalizePublicMediaStatus(task.Status)
	progress := task.Progress
	switch task.Status {
	case MediaTaskStatusPersisting:
		if progress < 95 {
			progress = 95
		}
	case MediaTaskStatusSucceeded:
		progress = 100
	}

	outputs := task.Outputs
	if outputs == nil {
		outputs = []MediaTaskOutput{}
	}
	videoURL := ""
	if task.Modality == MediaModalityVideo && len(outputs) > 0 && outputs[0].DownloadURL != "" {
		videoURL = outputs[0].DownloadURL
	}
	audioURL := ""
	if task.Modality == MediaModalityAudio && len(outputs) > 0 && outputs[0].DownloadURL != "" {
		audioURL = outputs[0].DownloadURL
	}

	taskType := ""
	if task.Modality == MediaModalityVideo {
		taskType = ResolveTaskType(task.Action, task.Params)
	}
	var errObj *MediaTaskError
	if task.Error != nil {
		errObj = task.Error
	} else if task.ErrorMessage != "" || task.ErrorCode != "" {
		errObj = &MediaTaskError{Code: task.ErrorCode, Message: task.ErrorMessage}
	}

	objType := "media.task"
	var images []PublicImageItem
	var dataItems []PublicImageDataItem
	var urls []string
	switch task.Modality {
	case MediaModalityVideo:
		objType = "video.task"
	case MediaModalityAudio:
		objType = "audio.task"
	case MediaModalityImage:
		objType = "image.task"
		if len(outputs) > 0 {
			images = make([]PublicImageItem, 0, len(outputs))
			dataItems = make([]PublicImageDataItem, 0, len(outputs))
			urls = make([]string, 0, len(outputs))
			for _, out := range outputs {
				sizeStr := ""
				if out.Width > 0 && out.Height > 0 {
					sizeStr = fmt.Sprintf("%dx%d", out.Width, out.Height)
				}
				images = append(images, PublicImageItem{
					URL:   out.DownloadURL,
					Size:  sizeStr,
					Layer: out.Layer,
				})
				dataItems = append(dataItems, PublicImageDataItem{
					URL:  out.DownloadURL,
					Size: sizeStr,
				})
				if out.DownloadURL != "" {
					urls = append(urls, out.DownloadURL)
				}
			}
		}
	}

	lastFrameURL := ""
	if task.BillingMeta != nil {
		if u, ok := task.BillingMeta["last_frame_url"].(string); ok {
			lastFrameURL = strings.TrimSpace(u)
		}
	}
	draftMeta := ExtractDraftMetaFromBillingMeta(task.BillingMeta)
	mjMeta := ExtractMidjourneyMetaFromBillingMeta(task.BillingMeta)
	musicMeta := BuildPublicMusicMeta(task.Modality, task.Model, outputs, task.BillingMeta)

	return &PublicVideoTaskView{
		ID:            task.TaskID,
		TaskID:        task.TaskID,
		Object:        objType,
		ClientTaskID:  task.ClientTaskID,
		Modality:      task.Modality,
		Action:        task.Action,
		TaskType:      taskType,
		Model:         task.Model,
		Status:        pubStatus,
		Progress:      progress,
		VideoURL:      videoURL,
		LastFrameURL:  lastFrameURL,
		AudioURL:      audioURL,
		Draft:         draftMeta,
		Midjourney:    mjMeta,
		Music:         musicMeta,
		Outputs:       outputs,
		Images:        images,
		Data:          dataItems,
		URLs:          urls,
		Usage:         ExtractUsageFromBillingMeta(task.BillingMeta),
		EstimatedCost: task.EstimatedCost,
		HoldAmount:    task.HoldAmount,
		ActualCost:    task.ActualCost,
		Error:         errObj,
		CreatedAt:     task.CreatedAt,
		StartedAt:     task.StartedAt,
		CompletedAt:   task.CompletedAt,
		UpdatedAt:     task.UpdatedAt,
	}
}

// ToCreateMediaTaskRequest 将扁平 POST /v1/videos 请求规范转换为通用 CreateMediaTaskRequest。
func (r UnifiedVideoRequest) ToCreateMediaTaskRequest() CreateMediaTaskRequest {
	params := make(map[string]any)
	for k, v := range r.Params {
		params[k] = v
	}
	if res := strings.TrimSpace(r.Resolution); res != "" {
		params["resolution"] = strings.ToLower(res)
	}
	if ratio := firstNonEmpty(r.Ratio, r.AspectRatio); ratio != "" {
		params["ratio"] = strings.TrimSpace(ratio)
	}
	if r.Duration != nil {
		params["duration"] = *r.Duration
	} else if r.Seconds != nil {
		params["duration"] = *r.Seconds
	}
	if r.Draft != nil {
		params["draft"] = *r.Draft
	}
	if draftID := strings.TrimSpace(r.DraftTaskID); draftID != "" {
		params["draft_task_id"] = draftID
	}
	if r.GenerateAudio != nil {
		params["generate_audio"] = *r.GenerateAudio
	} else if r.Audio != nil {
		params["generate_audio"] = *r.Audio
	}
	if r.ReturnLastFrame != nil {
		params["return_last_frame"] = *r.ReturnLastFrame
	}
	if r.CameraFixed != nil {
		params["camera_fixed"] = *r.CameraFixed
	}
	if r.Seed != nil {
		params["seed"] = *r.Seed
	}
	if r.Watermark != nil {
		params["watermark"] = *r.Watermark
	}
	if tt := strings.TrimSpace(r.TaskType); tt != "" {
		params["task_type"] = strings.ToLower(tt)
	}

	images := compactNonEmptyStrings(r.Images)
	if len(images) == 0 {
		images = compactNonEmptyStrings(r.ReferenceImages)
	}
	videos := compactNonEmptyStrings(r.Videos)
	if len(videos) == 0 {
		videos = compactNonEmptyStrings(r.ReferenceVideos)
	}
	audios := compactNonEmptyStrings(r.Audios)
	if len(audios) == 0 {
		audios = compactNonEmptyStrings(r.ReferenceAudios)
	}

	input := MediaTaskInput{
		Prompt:          strings.TrimSpace(r.Prompt),
		NegativePrompt:  strings.TrimSpace(r.NegativePrompt),
		FirstFrameKey:   firstNonEmpty(r.FirstFrame, r.FirstImage),
		LastFrameKey:    firstNonEmpty(r.LastFrame, r.LastImage),
		InputObjectKeys: images,
		VideosKeys:      videos,
		AudiosKeys:      audios,
		ReferenceOrder:  r.ReferenceOrder,
	}
	// 兼容标准 content[] 格式（text / image_url[role=first_frame|last_frame|reference_image] / draft_task）
	for _, item := range r.Content {
		itemType := strings.ToLower(strings.TrimSpace(videoAsString(item["type"])))
		switch itemType {
		case "text":
			if txt := strings.TrimSpace(videoAsString(item["text"])); txt != "" && input.Prompt == "" {
				input.Prompt = txt
			}
		case "draft_task":
			if dt := videoAsMap(item["draft_task"]); dt != nil {
				if id := strings.TrimSpace(videoAsString(dt["id"])); id != "" && strings.TrimSpace(stringFromParams(params, "draft_task_id")) == "" {
					params["draft_task_id"] = id
				}
			}
		case "image_url":
			var imgURL string
			if imgObj := videoAsMap(item["image_url"]); imgObj != nil {
				imgURL = strings.TrimSpace(videoAsString(imgObj["url"]))
			} else {
				imgURL = strings.TrimSpace(videoAsString(item["image_url"]))
			}
			if imgURL == "" {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(videoAsString(item["role"]))) {
			case "first_frame":
				if input.FirstFrameKey == "" {
					input.FirstFrameKey = imgURL
				}
			case "last_frame":
				if input.LastFrameKey == "" {
					input.LastFrameKey = imgURL
				}
			default:
				input.InputObjectKeys = append(input.InputObjectKeys, imgURL)
			}
		case "video_url":
			if vObj := videoAsMap(item["video_url"]); vObj != nil {
				if u := strings.TrimSpace(videoAsString(vObj["url"])); u != "" {
					input.VideosKeys = append(input.VideosKeys, u)
				}
			}
		case "audio_url":
			if aObj := videoAsMap(item["audio_url"]); aObj != nil {
				if u := strings.TrimSpace(videoAsString(aObj["url"])); u != "" {
					input.AudiosKeys = append(input.AudiosKeys, u)
				}
			}
		}
	}
	if r.Input != nil {
		if input.Prompt == "" {
			input.Prompt = strings.TrimSpace(r.Input.Prompt)
		}
		if input.NegativePrompt == "" {
			input.NegativePrompt = strings.TrimSpace(r.Input.NegativePrompt)
		}
		if input.FirstFrameKey == "" {
			input.FirstFrameKey = strings.TrimSpace(r.Input.FirstFrameKey)
		}
		if input.LastFrameKey == "" {
			input.LastFrameKey = strings.TrimSpace(r.Input.LastFrameKey)
		}
		if len(input.InputObjectKeys) == 0 {
			input.InputObjectKeys = compactNonEmptyStrings(r.Input.InputObjectKeys)
		}
		if len(input.VideosKeys) == 0 {
			input.VideosKeys = compactNonEmptyStrings(r.Input.VideosKeys)
		}
		if len(input.AudiosKeys) == 0 {
			input.AudiosKeys = compactNonEmptyStrings(r.Input.AudiosKeys)
		}
		if len(input.ReferenceOrder) == 0 {
			input.ReferenceOrder = r.Input.ReferenceOrder
		}
	}

	action := strings.TrimSpace(r.Action)
	if action == "" {
		action = "generate"
	}

	return CreateMediaTaskRequest{
		ClientTaskID: strings.TrimSpace(r.ClientTaskID),
		Modality:     MediaModalityVideo,
		Action:       action,
		TaskType:     strings.TrimSpace(r.TaskType),
		Model:        strings.TrimSpace(r.Model),
		Input:        input,
		Params:       params,
		InputMeta:    r.InputMeta,
	}
}

// ResolveTaskType 从顶层 task_type、params.task_type、params.retake 与 action 中归一出标准 4 值枚举。
func ResolveTaskType(action string, params map[string]any, explicitTaskTypes ...string) string {
	for _, raw := range explicitTaskTypes {
		if v := normalizeTaskTypeValue(raw); v != "" {
			return v
		}
	}
	if params != nil {
		if raw, ok := params["task_type"].(string); ok {
			if v := normalizeTaskTypeValue(raw); v != "" {
				return v
			}
		}
		if retake, ok := params["retake"].(bool); ok && retake {
			return VideoTaskTypeEdit
		}
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "edit", "retake":
		return VideoTaskTypeEdit
	case "extend", "extension":
		return VideoTaskTypeExtend
	case "reference":
		return VideoTaskTypeReference
	default:
		return VideoTaskTypeAuto
	}
}

func normalizeTaskTypeValue(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case VideoTaskTypeAuto:
		return VideoTaskTypeAuto
	case VideoTaskTypeReference:
		return VideoTaskTypeReference
	case VideoTaskTypeEdit, "retake":
		return VideoTaskTypeEdit
	case VideoTaskTypeExtend, "extension":
		return VideoTaskTypeExtend
	default:
		return ""
	}
}

// TranslateRefPlaceholders 将提示词中的 {{ref N}} 按 reference_order 翻译为 @图K / @视频K / @音频K。
func TranslateRefPlaceholders(prompt string, referenceOrder []any, imageCount, videoCount, audioCount int) string {
	return TranslateRefPlaceholdersWithImagePrefix(prompt, referenceOrder, imageCount, videoCount, audioCount, "@图")
}

// TranslateRefPlaceholdersWithImagePrefix 将提示词中的 {{ref N}} 按 reference_order 翻译为指定图片前缀（如 "@图" 或 Kling 的 "@图片"）以及 @视频K / @音频K。
func TranslateRefPlaceholdersWithImagePrefix(prompt string, referenceOrder []any, imageCount, videoCount, audioCount int, imagePrefix string) string {
	if !strings.Contains(prompt, "{{") {
		return prompt
	}
	if imagePrefix == "" {
		imagePrefix = "@图"
	}

	type refEntry struct {
		kind  string // "image" | "video" | "audio"
		index int    // 0-based within kind
	}

	entries := make([]refEntry, 0, len(referenceOrder))
	for _, raw := range referenceOrder {
		switch v := raw.(type) {
		case map[string]any:
			kind := normalizeRefKind(fmt.Sprint(v["type"]))
			if kind == "" {
				continue
			}
			idx := 0
			if rawIdx, ok := v["index"]; ok {
				if f, ok := toFloat64(rawIdx); ok && f >= 0 {
					idx = int(f)
				}
			}
			entries = append(entries, refEntry{kind: kind, index: idx})
		case string:
			parts := strings.SplitN(strings.TrimSpace(v), ":", 2)
			kind := normalizeRefKind(parts[0])
			if kind == "" {
				continue
			}
			idx := 0
			if len(parts) == 2 {
				if n, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && n >= 0 {
					idx = n
				}
			}
			entries = append(entries, refEntry{kind: kind, index: idx})
		}
	}

	// 若未传 reference_order，按 images -> videos -> audios 顺序兜底
	if len(entries) == 0 {
		for i := 0; i < imageCount; i++ {
			entries = append(entries, refEntry{kind: "image", index: i})
		}
		for i := 0; i < videoCount; i++ {
			entries = append(entries, refEntry{kind: "video", index: i})
		}
		for i := 0; i < audioCount; i++ {
			entries = append(entries, refEntry{kind: "audio", index: i})
		}
	}

	return refPlaceholderRegex.ReplaceAllStringFunc(prompt, func(match string) string {
		sub := refPlaceholderRegex.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		n, err := strconv.Atoi(sub[1])
		if err != nil || n < 1 || n > len(entries) {
			return match
		}
		entry := entries[n-1]
		labelNum := entry.index + 1
		switch entry.kind {
		case "image":
			return fmt.Sprintf("%s%d", imagePrefix, labelNum)
		case "video":
			return fmt.Sprintf("@视频%d", labelNum)
		case "audio":
			return fmt.Sprintf("@音频%d", labelNum)
		default:
			return match
		}
	})
}

func normalizeRefKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "image", "img", "reference_image", "image_url":
		return "image"
	case "video", "vid", "reference_video", "video_url":
		return "video"
	case "audio", "aud", "reference_audio", "audio_url":
		return "audio"
	default:
		return ""
	}
}

// ValidateMediaAssetRef 校验单个视频输入引用（仅接受合法 OSS transit/* object_key 或通过 SSRF 校验的公网 https:// URL，严禁 asset:// 与私网）。
func ValidateMediaAssetRef(raw string, allowLoopbackForTest bool) error {
	val := strings.TrimSpace(raw)
	if val == "" {
		return nil
	}
	lower := strings.ToLower(val)
	if strings.HasPrefix(lower, "asset://") {
		return infraerrors.BadRequest("INVALID_MEDIA_ASSET_URI", "asset:// references are not supported; pass OSS object_key or public https:// URL")
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if allowLoopbackForTest {
			parsed, err := url.Parse(val)
			if err != nil || parsed.Host == "" {
				return infraerrors.BadRequest("INVALID_MEDIA_URL", fmt.Sprintf("invalid media url %q", val))
			}
			host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
			if host == "127.0.0.1" || host == "::1" || host == "localhost" {
				return nil
			}
		}
		if _, err := urlvalidator.ValidateHTTPSURL(val, urlvalidator.ValidationOptions{AllowPrivate: false}); err != nil {
			return infraerrors.BadRequest("INVALID_MEDIA_URL", fmt.Sprintf("media url rejected: %v", err))
		}
		return nil
	}
	if strings.Contains(val, "://") || strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "blob:") {
		return infraerrors.BadRequest("INVALID_MEDIA_ASSET_URI", fmt.Sprintf("unsupported media asset uri scheme in %q", val))
	}
	if !ValidateAllowedObjectKey(val, "transit/inputs/", "transit/relay/", "transit/outputs/") {
		return infraerrors.BadRequest("INVALID_OBJECT_KEY", fmt.Sprintf("object_key %q is not in an allowed OSS prefix", val))
	}
	return nil
}

// ResolveMediaAssetURL 将单个合法引用解析为上游可匿名直连的 HTTPS URL（OSS key 签发 2 小时预签名 URL；公网 URL 做最终 SSRF IP 核验）。
func ResolveMediaAssetURL(ctx context.Context, ossService *OSSStorageService, raw string, allowLoopbackForTest bool) (string, error) {
	val := strings.TrimSpace(raw)
	if val == "" {
		return "", nil
	}
	if err := ValidateMediaAssetRef(val, allowLoopbackForTest); err != nil {
		return "", err
	}
	lower := strings.ToLower(val)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		parsed, _ := url.Parse(val)
		if parsed != nil {
			host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
			isLoopback := host == "127.0.0.1" || host == "::1" || host == "localhost"
			if !isLoopback || !allowLoopbackForTest {
				if ip := net.ParseIP(host); ip != nil {
					if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
						return "", infraerrors.BadRequest("INVALID_MEDIA_URL", "private or loopback media url is forbidden")
					}
				}
			}
		}
		return val, nil
	}
	if ossService == nil {
		return "", ErrOSSNotConfigured
	}
	presigned, err := ossService.PresignRelayGetWithTTL(ctx, val, VideoInputRelayPresignTTL)
	if err != nil {
		return "", err
	}
	return presigned.URL, nil
}

// ValidateUnifiedVideoRequest 在建单与预冻结前对视频任务做完整参数与互斥规则校验。
func ValidateUnifiedVideoRequest(req CreateMediaTaskRequest, allowLoopbackForTest bool) error {
	spec, isBuiltin := GetBuiltinVideoModelSpec(req.Model)
	draftFlag, _ := optionalBoolFromParams(req.Params, "draft")
	draftTaskID := strings.TrimSpace(stringFromParams(req.Params, "draft_task_id"))

	// 样片转正模式（draft_task_id）：仅支持具备 SupportsDraftMode 的模型，严禁混传内容/画幅/时长/音频/draft:true
	if draftTaskID != "" {
		if !isBuiltin || !spec.SupportsDraftMode {
			return infraerrors.BadRequest("DRAFT_MODE_NOT_SUPPORTED", fmt.Sprintf("model %s does not support draft upgrade", req.Model))
		}
		if draftFlag {
			return infraerrors.BadRequest("INVALID_DRAFT_UPGRADE_PARAMS", "draft_task_id cannot be combined with draft=true")
		}
		if strings.TrimSpace(req.Input.Prompt) != "" ||
			strings.TrimSpace(req.Input.FirstFrameKey) != "" ||
			strings.TrimSpace(req.Input.LastFrameKey) != "" ||
			len(compactNonEmptyStrings(req.Input.InputObjectKeys)) > 0 ||
			len(compactNonEmptyStrings(req.Input.VideosKeys)) > 0 ||
			len(compactNonEmptyStrings(req.Input.AudiosKeys)) > 0 {
			return infraerrors.BadRequest("INVALID_DRAFT_UPGRADE_PARAMS", "draft upgrade inherits prompt and media from source draft and must not include prompt or media inputs")
		}
		if strings.TrimSpace(firstNonEmpty(stringFromParams(req.Params, "ratio"), stringFromParams(req.Params, "aspect_ratio"))) != "" {
			return infraerrors.BadRequest("INVALID_DRAFT_UPGRADE_PARAMS", "draft upgrade must not specify ratio")
		}
		if _, hasDur := optionalIntFromParams(req.Params, "duration"); hasDur {
			return infraerrors.BadRequest("INVALID_DRAFT_UPGRADE_PARAMS", "draft upgrade must not specify duration")
		}
		if _, hasSec := optionalIntFromParams(req.Params, "seconds"); hasSec {
			return infraerrors.BadRequest("INVALID_DRAFT_UPGRADE_PARAMS", "draft upgrade must not specify seconds")
		}
		if _, hasFrames := optionalIntFromParams(req.Params, "frames"); hasFrames {
			return infraerrors.BadRequest("INVALID_DRAFT_UPGRADE_PARAMS", "draft upgrade must not specify frames")
		}
		if _, hasAudio := optionalBoolFromParams(req.Params, "generate_audio"); hasAudio {
			return infraerrors.BadRequest("INVALID_DRAFT_UPGRADE_PARAMS", "draft upgrade must not specify generate_audio")
		}
		if _, hasAudioAlias := optionalBoolFromParams(req.Params, "audio"); hasAudioAlias {
			return infraerrors.BadRequest("INVALID_DRAFT_UPGRADE_PARAMS", "draft upgrade must not specify audio")
		}
		if res := NormalizeVideoResolution(stringFromParams(req.Params, "resolution"), "1080p"); res != "1080p" {
			return infraerrors.BadRequest("INVALID_RESOLUTION", fmt.Sprintf("draft upgrade for %s only supports 1080p resolution", spec.ID))
		}
		return nil
	}

	if draftFlag && (!isBuiltin || !spec.SupportsDraftMode) {
		return infraerrors.BadRequest("DRAFT_MODE_NOT_SUPPORTED", fmt.Sprintf("model %s does not support draft mode", req.Model))
	}

	if strings.TrimSpace(req.Input.Prompt) == "" {
		return infraerrors.BadRequest("PROMPT_REQUIRED", "prompt is required for video generation")
	}

	allRefs := make([]string, 0, 2+len(req.Input.InputObjectKeys)+len(req.Input.VideosKeys)+len(req.Input.AudiosKeys))
	if req.Input.FirstFrameKey != "" {
		allRefs = append(allRefs, req.Input.FirstFrameKey)
	}
	if req.Input.LastFrameKey != "" {
		allRefs = append(allRefs, req.Input.LastFrameKey)
	}
	allRefs = append(allRefs, req.Input.InputObjectKeys...)
	allRefs = append(allRefs, req.Input.VideosKeys...)
	allRefs = append(allRefs, req.Input.AudiosKeys...)
	for _, ref := range allRefs {
		if err := ValidateMediaAssetRef(ref, allowLoopbackForTest); err != nil {
			return err
		}
	}

	hasFirst := strings.TrimSpace(req.Input.FirstFrameKey) != ""
	hasLast := strings.TrimSpace(req.Input.LastFrameKey) != ""
	refImageCount := len(compactNonEmptyStrings(req.Input.InputObjectKeys))
	refVideoCount := len(compactNonEmptyStrings(req.Input.VideosKeys))
	refAudioCount := len(compactNonEmptyStrings(req.Input.AudiosKeys))
	hasRefImages := refImageCount > 0
	hasRefVideos := refVideoCount > 0
	hasRefAudios := refAudioCount > 0

	if hasLast && !hasFirst {
		return infraerrors.BadRequest("FIRST_FRAME_REQUIRED", "last_frame requires first_frame")
	}
	if (hasFirst || hasLast) && (hasRefImages || hasRefVideos || hasRefAudios) {
		return infraerrors.BadRequest("CONFLICTING_FRAME_AND_REFERENCES", "first_frame/last_frame cannot be mixed with reference images/videos/audios")
	}
	if hasRefAudios && !hasRefImages && !hasRefVideos && (!isBuiltin || spec.Family != "muse") {
		return infraerrors.BadRequest("AUDIO_REQUIRES_VISUAL_REFERENCE", "reference audio must be accompanied by reference image or reference video")
	}

	taskType := ResolveTaskType(req.Action, req.Params, req.TaskType)
	if taskType == VideoTaskTypeExtend && !hasRefVideos {
		return infraerrors.BadRequest("REFERENCE_VIDEO_REQUIRED", "extend task_type requires at least one reference video")
	}

	if isBuiltin {
		if spec.ID == VideoModelKling45Preview && utf8.RuneCountInString(strings.TrimSpace(req.Input.Prompt)) > klingMaxPromptRunes {
			return infraerrors.BadRequest("PROMPT_TOO_LONG", fmt.Sprintf("model %s prompt must be at most %d characters", spec.ID, klingMaxPromptRunes))
		}
		if spec.SupportsDraftMode {
			res := NormalizeVideoResolution(stringFromParams(req.Params, "resolution"), "")
			if draftFlag {
				if res != "" && res != "480p" {
					return infraerrors.BadRequest("INVALID_RESOLUTION", fmt.Sprintf("draft mode for %s only supports 480p resolution", spec.ID))
				}
			} else if res != "" && res != "1080p" {
				return infraerrors.BadRequest("INVALID_RESOLUTION", fmt.Sprintf("regular mode for %s only supports 1080p resolution; enable draft=true for 480p preview", spec.ID))
			}
			if taskType == VideoTaskTypeEdit || taskType == VideoTaskTypeExtend {
				return infraerrors.BadRequest("UNSUPPORTED_TASK_TYPE", fmt.Sprintf("task_type %q is not supported by model %s", taskType, spec.ID))
			}
		} else if res := NormalizeVideoResolution(stringFromParams(req.Params, "resolution"), ""); res != "" {
			if !videoStringsContainsIgnoreCase(spec.Resolutions, res) {
				return infraerrors.BadRequest("INVALID_RESOLUTION", fmt.Sprintf("resolution %q is not supported by model %s", res, spec.ID))
			}
		}
		if len(spec.Ratios) > 0 && (!spec.FrameModeOmitsRatio || (!hasFirst && !hasLast)) {
			if ratio := strings.ToLower(strings.TrimSpace(firstNonEmpty(stringFromParams(req.Params, "ratio"), stringFromParams(req.Params, "aspect_ratio")))); ratio != "" {
				allowed := videoStringsContainsIgnoreCase(spec.Ratios, ratio) ||
					(ratio == "auto" && videoStringsContainsIgnoreCase(spec.Ratios, "adaptive"))
				if !allowed {
					return infraerrors.BadRequest("INVALID_RATIO", fmt.Sprintf("ratio %q is not supported by model %s", ratio, spec.ID))
				}
			}
		}
		if refImageCount > spec.MaxRefImages {
			return infraerrors.BadRequest("TOO_MANY_REFERENCE_IMAGES", fmt.Sprintf("model %s supports at most %d reference images", spec.ID, spec.MaxRefImages))
		}
		if refVideoCount > spec.MaxRefVideos {
			return infraerrors.BadRequest("TOO_MANY_REFERENCE_VIDEOS", fmt.Sprintf("model %s supports at most %d reference videos", spec.ID, spec.MaxRefVideos))
		}
		if refAudioCount > spec.MaxRefAudios {
			return infraerrors.BadRequest("TOO_MANY_REFERENCE_AUDIOS", fmt.Sprintf("model %s supports at most %d reference audios", spec.ID, spec.MaxRefAudios))
		}
		if spec.MaxTotalRefs > 0 && refImageCount+refVideoCount+refAudioCount > spec.MaxTotalRefs {
			return infraerrors.BadRequest("TOO_MANY_REFERENCE_ASSETS", fmt.Sprintf("model %s supports at most %d total reference assets", spec.ID, spec.MaxTotalRefs))
		}
		dur, explicit := optionalIntFromParams(req.Params, "duration")
		if !explicit {
			dur, explicit = optionalIntFromParams(req.Params, "seconds")
		}
		if explicit {
			// edit 模式允许传 <=0（如 -1），由不同模型适配器自动翻译；Muse 系列严格校验 4..30 整数
			if dur > 0 && (dur < spec.MinDuration || dur > spec.MaxDuration) {
				return infraerrors.BadRequest("INVALID_DURATION", fmt.Sprintf("duration must be between %d and %d seconds for model %s", spec.MinDuration, spec.MaxDuration, spec.ID))
			}
			if dur <= 0 && (taskType != VideoTaskTypeEdit || spec.Family == "muse") {
				return infraerrors.BadRequest("INVALID_DURATION", fmt.Sprintf("duration must be between %d and %d seconds for model %s", spec.MinDuration, spec.MaxDuration, spec.ID))
			}
		}
	}
	return nil
}

// BuildUnifiedVideoJobSpec 从已持久化的 MediaTaskRecord 构造发送给具体上游适配器的标准中间表示。
func BuildUnifiedVideoJobSpec(
	ctx context.Context,
	ossService *OSSStorageService,
	task *MediaTaskRecord,
	upstreamModel string,
	allowLoopbackForTest bool,
) (*UnifiedVideoJobSpec, error) {
	spec := &UnifiedVideoJobSpec{
		TaskID:         task.TaskID,
		LogicalModel:   strings.ToLower(strings.TrimSpace(task.Model)),
		UpstreamModel:  strings.TrimSpace(upstreamModel),
		TaskType:       ResolveTaskType(task.Action, task.Params),
		Prompt:         strings.TrimSpace(task.Input.Prompt),
		NegativePrompt: strings.TrimSpace(task.Input.NegativePrompt),
		ReferenceOrder: task.Input.ReferenceOrder,
		IdempotencyKey: task.IdempotencyKey,
		InputMeta:      extractInputMetaFromParams(task.Params),
	}
	if spec.UpstreamModel == "" {
		spec.UpstreamModel = task.Model
	}

	builtinSpec, hasBuiltin := GetBuiltinVideoModelSpec(spec.LogicalModel)
	defaultRes := "720p"
	defaultDur := 5
	if hasBuiltin {
		defaultRes = builtinSpec.DefaultResolution
		defaultDur = builtinSpec.DefaultDuration
	}

	if v, ok := optionalBoolFromParams(task.Params, "draft"); ok && v {
		spec.Draft = true
		if builtinSpec.SupportsDraftMode {
			defaultRes = "480p"
		}
	}
	spec.DraftTaskID = strings.TrimSpace(firstNonEmpty(
		stringFromParams(task.Params, "_upstream_draft_task_id"),
		stringFromParams(task.Params, "draft_task_id"),
	))
	if spec.DraftTaskID != "" {
		defaultRes = "1080p"
	}

	spec.Resolution = NormalizeVideoResolution(stringFromParams(task.Params, "resolution"), defaultRes)
	spec.Ratio = strings.ToLower(strings.TrimSpace(firstNonEmpty(
		stringFromParams(task.Params, "ratio"),
		stringFromParams(task.Params, "aspect_ratio"),
	)))

	if dur, explicit := optionalIntFromParams(task.Params, "duration"); explicit {
		spec.Duration = dur
		spec.DurationExplicit = true
	} else if dur2, explicit2 := optionalIntFromParams(task.Params, "seconds"); explicit2 {
		spec.Duration = dur2
		spec.DurationExplicit = true
	} else {
		spec.Duration = defaultDur
	}

	if v, ok := optionalBoolFromParams(task.Params, "generate_audio"); ok {
		spec.GenerateAudio = &v
	} else if v2, ok2 := optionalBoolFromParams(task.Params, "audio"); ok2 {
		spec.GenerateAudio = &v2
	}
	if v, ok := optionalBoolFromParams(task.Params, "return_last_frame"); ok {
		spec.ReturnLastFrame = &v
	}
	if v, ok := optionalBoolFromParams(task.Params, "camera_fixed"); ok {
		spec.CameraFixed = &v
	}
	if v, ok := optionalInt64FromParams(task.Params, "seed"); ok && v >= 0 {
		spec.Seed = &v
	}
	if v, ok := optionalBoolFromParams(task.Params, "watermark"); ok {
		spec.Watermark = &v
	}

	var err error
	if spec.FirstFrameURL, err = ResolveMediaAssetURL(ctx, ossService, task.Input.FirstFrameKey, allowLoopbackForTest); err != nil {
		return nil, err
	}
	if spec.LastFrameURL, err = ResolveMediaAssetURL(ctx, ossService, task.Input.LastFrameKey, allowLoopbackForTest); err != nil {
		return nil, err
	}
	if hasBuiltin && builtinSpec.FrameModeOmitsRatio && (spec.FirstFrameURL != "" || spec.LastFrameURL != "") {
		spec.Ratio = ""
	}
	for _, k := range compactNonEmptyStrings(task.Input.InputObjectKeys) {
		u, err := ResolveMediaAssetURL(ctx, ossService, k, allowLoopbackForTest)
		if err != nil {
			return nil, err
		}
		if u != "" {
			spec.ImageURLs = append(spec.ImageURLs, u)
		}
	}
	for _, k := range compactNonEmptyStrings(task.Input.VideosKeys) {
		u, err := ResolveMediaAssetURL(ctx, ossService, k, allowLoopbackForTest)
		if err != nil {
			return nil, err
		}
		if u != "" {
			spec.VideoURLs = append(spec.VideoURLs, u)
		}
	}
	for _, k := range compactNonEmptyStrings(task.Input.AudiosKeys) {
		u, err := ResolveMediaAssetURL(ctx, ossService, k, allowLoopbackForTest)
		if err != nil {
			return nil, err
		}
		if u != "" {
			spec.AudioURLs = append(spec.AudioURLs, u)
		}
	}

	spec.InputVideoDurations = extractVideoDurationsFromInputMeta(spec.InputMeta)
	spec.TranslatedPrompt = TranslateRefPlaceholders(
		spec.Prompt,
		spec.ReferenceOrder,
		len(spec.ImageURLs),
		len(spec.VideoURLs),
		len(spec.AudioURLs),
	)
	return spec, nil
}

// ResolveSafeRatioForNonVideoAdaptive 当模型在无参考视频时不支持 ratio="adaptive" 时，按输入尺寸近邻匹配标准比例或回退 "16:9"。
func ResolveSafeRatioForNonVideoAdaptive(ratio string, hasRefVideos bool, inputMeta map[string]any) string {
	r := strings.ToLower(strings.TrimSpace(ratio))
	if r == "" {
		if hasRefVideos {
			return ""
		}
		return "16:9"
	}
	if r != "adaptive" {
		return r
	}
	if hasRefVideos {
		return "adaptive"
	}
	// 无参考视频却传了 adaptive：尝试从 input_meta 宽高近邻匹配标准画幅，否则安全回退 "16:9"
	if inputMeta != nil {
		w, okW := toFloat64(inputMeta["width"])
		h, okH := toFloat64(inputMeta["height"])
		if okW && okH && w > 0 && h > 0 {
			return nearestStandardVideoRatio(w / h)
		}
	}
	return "16:9"
}

func nearestStandardVideoRatio(aspect float64) string {
	candidates := []struct {
		label string
		val   float64
	}{
		{"21:9", 21.0 / 9.0},
		{"16:9", 16.0 / 9.0},
		{"4:3", 4.0 / 3.0},
		{"1:1", 1.0},
		{"3:4", 3.0 / 4.0},
		{"9:16", 9.0 / 16.0},
	}
	best := "16:9"
	minDiff := math.MaxFloat64
	for _, c := range candidates {
		diff := math.Abs(aspect - c.val)
		if diff < minDiff {
			minDiff = diff
			best = c.label
		}
	}
	return best
}

// ResolveHappyWanDuration 将任意下游 duration 安全适配为 HappyWan 允许的 4..45 整数秒（严禁 -1）。
func ResolveHappyWanDuration(spec *UnifiedVideoJobSpec) int {
	dur := spec.Duration
	if dur <= 0 {
		if len(spec.InputVideoDurations) > 0 && spec.InputVideoDurations[0] > 0 {
			dur = int(math.Round(spec.InputVideoDurations[0]))
		} else {
			dur = 5
		}
	}
	if dur < 4 {
		dur = 4
	}
	if dur > 45 {
		dur = 45
	}
	return dur
}

// ExtractUsageFromBillingMeta 从持久化 billing_meta 解析标准对外 MediaTaskUsage。
func ExtractUsageFromBillingMeta(meta map[string]any) *MediaTaskUsage {
	if len(meta) == 0 {
		return nil
	}
	rawUsage, ok := meta["usage"]
	if !ok || rawUsage == nil {
		return nil
	}
	switch u := rawUsage.(type) {
	case MediaTaskUsage:
		cp := u
		return &cp
	case *MediaTaskUsage:
		if u == nil {
			return nil
		}
		cp := *u
		return &cp
	case map[string]any:
		out := &MediaTaskUsage{
			BillingMode: strings.TrimSpace(fmt.Sprint(u["billing_mode"])),
			Currency:    strings.TrimSpace(fmt.Sprint(u["currency"])),
		}
		if out.BillingMode == "<nil>" {
			out.BillingMode = ""
		}
		if out.Currency == "<nil>" || out.Currency == "" {
			out.Currency = "CNY"
		}
		if f, ok := toFloat64(u["duration_seconds"]); ok {
			out.DurationSeconds = int(f)
		}
		if f, ok := toFloat64(u["output_audio_duration"]); ok {
			out.OutputAudioDuration = f
		}
		if f, ok := toFloat64(u["input_video_seconds"]); ok {
			out.InputVideoSeconds = f
		}
		if f, ok := toFloat64(u["billing_seconds"]); ok {
			out.BillingSeconds = int(f)
		}
		if f, ok := toFloat64(u["audio_count"]); ok {
			out.AudioCount = int(f)
		}
		if f, ok := toFloat64(u["total_tokens"]); ok {
			out.TotalTokens = int64(f)
		}
		if f, ok := toFloat64(u["output_images"]); ok {
			out.OutputImages = int(f)
		}
		if f, ok := toFloat64(u["ref_images"]); ok {
			out.RefImages = int(f)
		}
		if f, ok := toFloat64(u["tier_1k_count"]); ok {
			out.Tier1KCount = int(f)
		}
		if f, ok := toFloat64(u["tier_2k_count"]); ok {
			out.Tier2KCount = int(f)
		}
		if f, ok := toFloat64(u["tier_3k_count"]); ok {
			out.Tier3KCount = int(f)
		}
		return out
	default:
		return nil
	}
}

// ExtractDraftMetaFromBillingMeta 从持久化 billing_meta 解析标准对外 MediaTaskDraftMeta（含动态过期判断）。
func ExtractDraftMetaFromBillingMeta(meta map[string]any) *MediaTaskDraftMeta {
	if len(meta) == 0 {
		return nil
	}
	raw, ok := meta["draft"]
	if !ok || raw == nil {
		return nil
	}
	var out *MediaTaskDraftMeta
	switch d := raw.(type) {
	case MediaTaskDraftMeta:
		cp := d
		out = &cp
	case *MediaTaskDraftMeta:
		if d == nil {
			return nil
		}
		cp := *d
		out = &cp
	case map[string]any:
		parsed := &MediaTaskDraftMeta{
			UpgradeResolution: strings.TrimSpace(videoAsString(d["upgrade_resolution"])),
			UpgradeExpiresAt:  strings.TrimSpace(videoAsString(d["upgrade_expires_at"])),
			Ratio:             strings.TrimSpace(videoAsString(d["ratio"])),
			UpgradedTaskID:    strings.TrimSpace(videoAsString(d["upgraded_task_id"])),
			SourceDraftTaskID: strings.TrimSpace(videoAsString(d["source_draft_task_id"])),
		}
		if b, ok := d["is_draft"].(bool); ok {
			parsed.IsDraft = b
		}
		if b, ok := d["can_upgrade"].(bool); ok {
			parsed.CanUpgrade = b
		}
		if f, ok := toFloat64(d["duration_seconds"]); ok && f > 0 {
			parsed.DurationSeconds = int(f)
		}
		out = parsed
	default:
		return nil
	}
	if out.UpgradedTaskID != "" {
		out.CanUpgrade = false
	}
	if out.CanUpgrade && out.UpgradeExpiresAt != "" {
		if exp, err := time.Parse(time.RFC3339, out.UpgradeExpiresAt); err == nil && time.Now().UTC().After(exp) {
			out.CanUpgrade = false
		}
	}
	return out
}

// ExtractMidjourneyMetaFromBillingMeta 从持久化 billing_meta 解析脱敏对外 MediaTaskMidjourneyMeta（严禁透出 Discord 内部字段）。
func ExtractMidjourneyMetaFromBillingMeta(meta map[string]any) *MediaTaskMidjourneyMeta {
	if len(meta) == 0 {
		return nil
	}
	raw, ok := meta["midjourney"]
	if !ok || raw == nil {
		return nil
	}
	var out *MediaTaskMidjourneyMeta
	switch v := raw.(type) {
	case MediaTaskMidjourneyMeta:
		cp := v
		if len(v.UpscaledIndices) > 0 {
			cp.UpscaledIndices = append([]int(nil), v.UpscaledIndices...)
		}
		out = &cp
	case *MediaTaskMidjourneyMeta:
		if v == nil {
			return nil
		}
		cp := *v
		if len(v.UpscaledIndices) > 0 {
			cp.UpscaledIndices = append([]int(nil), v.UpscaledIndices...)
		}
		out = &cp
	case map[string]any:
		parsed := &MediaTaskMidjourneyMeta{
			Stage:        strings.TrimSpace(videoAsString(v["stage"])),
			ExpiresAt:    strings.TrimSpace(videoAsString(v["expires_at"])),
			SourceTaskID: strings.TrimSpace(videoAsString(v["source_task_id"])),
		}
		if b, ok := v["can_upscale"].(bool); ok {
			parsed.CanUpscale = b
		}
		if f, ok := toFloat64(v["grid_count"]); ok && f > 0 {
			parsed.GridCount = int(f)
		}
		if f, ok := toFloat64(v["upscale_index"]); ok && f >= 1 && f <= 4 {
			parsed.UpscaleIndex = int(f)
		}
		parsed.UpscaledIndices = parseMidjourneyUpscaledIndices(v["upscaled_indices"])
		out = parsed
	default:
		return nil
	}
	if out.Stage == "" {
		return nil
	}
	if len(out.UpscaledIndices) > 0 {
		out.UpscaledIndices = normalizeMidjourneyUpscaledIndices(out.UpscaledIndices)
	}
	if out.Stage == "upscaled" {
		out.CanUpscale = false
	} else if out.CanUpscale && out.ExpiresAt != "" {
		if exp, err := time.Parse(time.RFC3339, out.ExpiresAt); err == nil && time.Now().UTC().After(exp) {
			out.CanUpscale = false
		}
	}
	return out
}

// BuildPublicMusicMeta 构造音乐生成任务的对外脱敏 music.tracks 视图（按 index 对应 outputs[]，严禁泄露上游 URL / audio_id / 供应商标识）。
func BuildPublicMusicMeta(modality, model string, outputs []MediaTaskOutput, billingMeta map[string]any) *MediaTaskMusicMeta {
	if strings.ToLower(strings.TrimSpace(modality)) != MediaModalityAudio {
		return nil
	}
	hasOutputMeta := false
	for _, out := range outputs {
		if strings.TrimSpace(out.Title) != "" || strings.TrimSpace(out.Tags) != "" || strings.TrimSpace(out.Lyrics) != "" {
			hasOutputMeta = true
			break
		}
	}
	if len(outputs) > 0 && (hasOutputMeta || IsMusicAudioModel(model)) {
		tracks := make([]MediaTaskMusicTrack, 0, len(outputs))
		for i, out := range outputs {
			idx := out.Index
			if idx == 0 && i > 0 {
				idx = i
			}
			tracks = append(tracks, MediaTaskMusicTrack{
				Index:      idx,
				Title:      strings.TrimSpace(out.Title),
				Tags:       strings.TrimSpace(out.Tags),
				Lyrics:     strings.TrimSpace(out.Lyrics),
				DurationMS: out.DurationMS,
			})
		}
		return &MediaTaskMusicMeta{Tracks: tracks}
	}
	return ExtractMusicMetaFromBillingMeta(billingMeta)
}

// ExtractMusicMetaFromBillingMeta 从持久化 billing_meta 解析脱敏对外 MediaTaskMusicMeta。
func ExtractMusicMetaFromBillingMeta(meta map[string]any) *MediaTaskMusicMeta {
	if len(meta) == 0 {
		return nil
	}
	raw, ok := meta["music"]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case MediaTaskMusicMeta:
		if len(v.Tracks) == 0 {
			return nil
		}
		cp := make([]MediaTaskMusicTrack, len(v.Tracks))
		copy(cp, v.Tracks)
		return &MediaTaskMusicMeta{Tracks: cp}
	case *MediaTaskMusicMeta:
		if v == nil || len(v.Tracks) == 0 {
			return nil
		}
		cp := make([]MediaTaskMusicTrack, len(v.Tracks))
		copy(cp, v.Tracks)
		return &MediaTaskMusicMeta{Tracks: cp}
	case map[string]any:
		rawTracks, ok := v["tracks"].([]any)
		if !ok || len(rawTracks) == 0 {
			return nil
		}
		tracks := make([]MediaTaskMusicTrack, 0, len(rawTracks))
		for i, item := range rawTracks {
			m := videoAsMap(item)
			if m == nil {
				continue
			}
			idx := videoAsInt(m["index"])
			if idx == 0 && i > 0 {
				idx = i
			}
			tracks = append(tracks, MediaTaskMusicTrack{
				Index:      idx,
				Title:      strings.TrimSpace(videoAsString(m["title"])),
				Tags:       strings.TrimSpace(videoAsString(m["tags"])),
				Lyrics:     strings.TrimSpace(videoAsString(m["lyrics"])),
				DurationMS: videoAsInt64(m["duration_ms"]),
			})
		}
		if len(tracks) == 0 {
			return nil
		}
		return &MediaTaskMusicMeta{Tracks: tracks}
	default:
		return nil
	}
}

func parseMidjourneyUpscaledIndices(raw any) []int {
	if raw == nil {
		return nil
	}
	var list []int
	switch arr := raw.(type) {
	case []int:
		list = append(list, arr...)
	case []any:
		for _, item := range arr {
			if f, ok := toFloat64(item); ok {
				list = append(list, int(f))
			}
		}
	}
	return normalizeMidjourneyUpscaledIndices(list)
}

func normalizeMidjourneyUpscaledIndices(in []int) []int {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[int]struct{}, 4)
	out := make([]int, 0, 4)
	for _, idx := range in {
		if idx < 1 || idx > 4 {
			continue
		}
		if _, dup := seen[idx]; dup {
			continue
		}
		seen[idx] = struct{}{}
		out = append(out, idx)
	}
	sort.Ints(out)
	return out
}

func extractInputMetaFromParams(params map[string]any) map[string]any {
	if params == nil {
		return nil
	}
	if m, ok := params["_input_meta"].(map[string]any); ok {
		return m
	}
	if m, ok := params["input_meta"].(map[string]any); ok {
		return m
	}
	return nil
}

func extractVideoDurationsFromInputMeta(inputMeta map[string]any) []float64 {
	if inputMeta == nil {
		return nil
	}
	raw, ok := inputMeta["video_durations"]
	if !ok || raw == nil {
		return nil
	}
	var out []float64
	switch list := raw.(type) {
	case []float64:
		for _, v := range list {
			if v > 0 {
				out = append(out, v)
			}
		}
	case []any:
		for _, item := range list {
			if f, ok := toFloat64(item); ok && f > 0 {
				out = append(out, f)
			}
		}
	}
	return out
}

func optionalIntFromParams(params map[string]any, key string) (int, bool) {
	if params == nil {
		return 0, false
	}
	v, ok := params[key]
	if !ok || v == nil {
		return 0, false
	}
	if f, ok := toFloat64(v); ok {
		return int(f), true
	}
	if s, ok := v.(string); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return n, true
		}
	}
	return 0, false
}

func optionalInt64FromParams(params map[string]any, key string) (int64, bool) {
	if params == nil {
		return 0, false
	}
	v, ok := params[key]
	if !ok || v == nil {
		return 0, false
	}
	if f, ok := toFloat64(v); ok {
		return int64(f), true
	}
	if s, ok := v.(string); ok {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			return n, true
		}
	}
	return 0, false
}

func optionalBoolFromParams(params map[string]any, key string) (bool, bool) {
	if params == nil {
		return false, false
	}
	v, ok := params[key]
	if !ok || v == nil {
		return false, false
	}
	if b, ok := v.(bool); ok {
		return b, true
	}
	return false, false
}

func compactNonEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}
