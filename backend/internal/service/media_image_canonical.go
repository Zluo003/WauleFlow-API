package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// UnifiedImageRequest 描述扁平下游图片接口（POST /v1/images/tasks、/v1/images/generations、/v1/images/edits）的统一请求结构。
type UnifiedImageRequest struct {
	Model           string          `json:"model"`
	ClientTaskID    string          `json:"client_task_id,omitempty"`
	Action          string          `json:"action,omitempty"`
	SourceTaskID    string          `json:"source_task_id,omitempty"`
	UpscaleIndex    *int            `json:"upscale_index,omitempty"`
	Prompt          string          `json:"prompt,omitempty"`
	NegativePrompt  string          `json:"negative_prompt,omitempty"`
	Resolution      string          `json:"resolution,omitempty"`
	Size            string          `json:"size,omitempty"`
	Ratio           string          `json:"ratio,omitempty"`
	AspectRatio     string          `json:"aspect_ratio,omitempty"`
	Quality         string          `json:"quality,omitempty"`
	Background      string          `json:"background,omitempty"`
	OutputFormat    string          `json:"output_format,omitempty"`
	Complexity      string          `json:"complexity,omitempty"`
	InputFidelity   string          `json:"input_fidelity,omitempty"`
	N               *int            `json:"n,omitempty"`
	Seed            *int64          `json:"seed,omitempty"`
	ReferenceImages any             `json:"reference_images,omitempty"`
	Images          any             `json:"images,omitempty"`
	ImageURLs       any             `json:"image_urls,omitempty"`
	Image           any             `json:"image,omitempty"`
	ProviderOptions map[string]any  `json:"provider_options,omitempty"`
	Layer           *bool           `json:"layer,omitempty"`
	LayerMaxCount   *int            `json:"layer_max_count,omitempty"`
	ReferenceOrder  []any           `json:"reference_order,omitempty"`
	InputMeta       map[string]any  `json:"input_meta,omitempty"`
	Params          map[string]any  `json:"params,omitempty"`
	Input           *MediaTaskInput `json:"input,omitempty"`
}

// UnifiedImageJobSpec 是经过严格校验、OSS 2h 预签名与 (size+ratio)->WxH 换算后的标准图片任务中间表示。
type UnifiedImageJobSpec struct {
	TaskID             string
	Action             string // "generate" | "upscale"
	LogicalModel       string
	UpstreamModel      string
	Prompt             string
	TranslatedPrompt   string
	NegativePrompt     string
	Resolution         string // 传给上游的精确 resolution（"1K"/"1.5K"/"2K"/"3K" 或 "WxH"，官方渠道 3K 发送 <=8.29M px 的精确 WxH 且严禁另传 ratio）
	RawResolutionInput string // 下游原始传入的 resolution/size 字符串，用于精确区分显式自定义 WxH 与档位选择
	Ratio              string // 规范化后的画幅比例（如 "1:1"/"16:9"，供特价渠道与 Muse Image 2.0 等按比例协议使用）
	Tier               string // "1K" | "1.5K" | "2K" | "3K"
	ExpectedWidth      int
	ExpectedHeight     int
	N                  int
	ReferenceImageURLs []string
	Layer              bool
	LayerMaxCount      int
	HasLayerMaxCount   bool
	Params             map[string]any
	IdempotencyKey     string
}

// PublicImageModelsListResponse 对应 GET /v1/images/models 响应体。
type PublicImageModelsListResponse struct {
	Object string              `json:"object"`
	Data   []CatalogMediaModel `json:"data"`
}

// ToCreateMediaTaskRequest 将扁平 POST /v1/images/tasks 请求规范转换为通用 CreateMediaTaskRequest。
func (r UnifiedImageRequest) ToCreateMediaTaskRequest() CreateMediaTaskRequest {
	params := make(map[string]any)
	for k, v := range r.Params {
		params[k] = v
	}
	if res := strings.TrimSpace(firstNonEmpty(r.Resolution, r.Size)); res != "" {
		params["resolution"] = res
		params["size"] = res
	}
	if ratio := strings.TrimSpace(firstNonEmpty(r.Ratio, r.AspectRatio)); ratio != "" {
		params["ratio"] = ratio
	}
	if q := strings.TrimSpace(r.Quality); q != "" {
		params["quality"] = q
	}
	if bg := strings.TrimSpace(r.Background); bg != "" {
		params["background"] = bg
	}
	if of := strings.TrimSpace(r.OutputFormat); of != "" {
		params["output_format"] = of
	}
	if cx := strings.TrimSpace(r.Complexity); cx != "" {
		params["complexity"] = cx
	}
	if inf := strings.TrimSpace(r.InputFidelity); inf != "" {
		params["input_fidelity"] = inf
	}
	if r.N != nil {
		params["n"] = *r.N
	}
	if r.Seed != nil {
		params["seed"] = *r.Seed
	}
	if len(r.ProviderOptions) > 0 {
		params["provider_options"] = r.ProviderOptions
	}
	if r.Layer != nil {
		params["layer"] = *r.Layer
	}
	if r.LayerMaxCount != nil {
		params["layer_max_count"] = *r.LayerMaxCount
	}
	if srcID := strings.TrimSpace(r.SourceTaskID); srcID != "" && strings.TrimSpace(stringFromParams(params, "source_task_id")) == "" {
		params["source_task_id"] = srcID
	}
	if r.UpscaleIndex != nil {
		if _, exists := params["upscale_index"]; !exists {
			params["upscale_index"] = *r.UpscaleIndex
		}
	}

	refList := make([]string, 0)
	for _, raw := range []any{r.ReferenceImages, r.Images, r.ImageURLs, r.Image} {
		if len(refList) > 0 {
			break
		}
		refList = extractStringSliceOrSingle(raw)
	}

	input := MediaTaskInput{
		Prompt:          strings.TrimSpace(r.Prompt),
		NegativePrompt:  strings.TrimSpace(r.NegativePrompt),
		InputObjectKeys: refList,
		ReferenceOrder:  r.ReferenceOrder,
	}
	if r.Input != nil {
		if input.Prompt == "" {
			input.Prompt = strings.TrimSpace(r.Input.Prompt)
		}
		if input.NegativePrompt == "" {
			input.NegativePrompt = strings.TrimSpace(r.Input.NegativePrompt)
		}
		if len(input.InputObjectKeys) == 0 {
			input.InputObjectKeys = compactNonEmptyStrings(r.Input.InputObjectKeys)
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
		Modality:     MediaModalityImage,
		Action:       action,
		Model:        strings.TrimSpace(r.Model),
		Input:        input,
		Params:       params,
		InputMeta:    r.InputMeta,
	}
}

func extractStringSliceOrSingle(raw any) []string {
	if raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case string:
		if s := strings.TrimSpace(v); s != "" {
			return []string{s}
		}
	case []string:
		return compactNonEmptyStrings(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			switch elem := item.(type) {
			case string:
				if s := strings.TrimSpace(elem); s != "" {
					out = append(out, s)
				}
			case map[string]any:
				if u := firstNonEmpty(videoAsString(elem["image_url"]), videoAsString(elem["url"])); u != "" {
					out = append(out, u)
				}
			}
		}
		return out
	}
	return nil
}

// ExtractImageLayerOptions 从 params 与 params.provider_options 提取图层拆解开关及最大图层数。
func ExtractImageLayerOptions(params map[string]any) (layer bool, layerMaxCount int, hasLayerMaxCount bool) {
	if params == nil {
		return false, 0, false
	}
	if b, ok := optionalBoolFromParams(params, "layer"); ok {
		layer = b
	}
	if n, ok := optionalIntFromParams(params, "layer_max_count"); ok {
		layerMaxCount = n
		hasLayerMaxCount = true
	}
	if po, ok := params["provider_options"].(map[string]any); ok && po != nil {
		if b, ok := optionalBoolFromParams(po, "layer"); ok {
			layer = b
		}
		if n, ok := optionalIntFromParams(po, "layer_max_count"); ok {
			layerMaxCount = n
			hasLayerMaxCount = true
		}
	}
	return layer, layerMaxCount, hasLayerMaxCount
}

// TranslateImageRefPlaceholders 将提示词中的 {{ref N}} 翻译为 Seedream 标准中文序号 "图N"。
func TranslateImageRefPlaceholders(prompt string, referenceOrder []any, imageCount int) string {
	if !strings.Contains(prompt, "{{") {
		return prompt
	}
	indices := make([]int, 0, len(referenceOrder))
	for _, raw := range referenceOrder {
		switch v := raw.(type) {
		case map[string]any:
			if normalizeRefKind(fmt.Sprint(v["type"])) != "image" {
				continue
			}
			idx := len(indices)
			if rawIdx, ok := v["index"]; ok {
				if f, ok := toFloat64(rawIdx); ok && f >= 0 {
					idx = int(f)
				}
			}
			indices = append(indices, idx)
		case string:
			parts := strings.SplitN(strings.TrimSpace(v), ":", 2)
			if normalizeRefKind(parts[0]) != "image" {
				continue
			}
			idx := len(indices)
			if len(parts) == 2 {
				if n, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && n >= 0 {
					idx = n
				}
			}
			indices = append(indices, idx)
		}
	}
	if len(indices) == 0 {
		for i := 0; i < imageCount; i++ {
			indices = append(indices, i)
		}
	}

	return refPlaceholderRegex.ReplaceAllStringFunc(prompt, func(match string) string {
		sub := refPlaceholderRegex.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		n, err := strconv.Atoi(sub[1])
		if err != nil || n < 1 {
			return match
		}
		if n <= len(indices) {
			return fmt.Sprintf("图%d", indices[n-1]+1)
		}
		return fmt.Sprintf("图%d", n)
	})
}

func collectImageReferenceKeys(input MediaTaskInput) []string {
	refs := compactNonEmptyStrings(input.InputObjectKeys)
	if len(refs) == 0 && strings.TrimSpace(input.FirstFrameKey) != "" {
		refs = []string{strings.TrimSpace(input.FirstFrameKey)}
	}
	return refs
}

// ValidateUnifiedImageRequest 在建单与预冻结前对图片任务做完整校验（含 Midjourney 放大校验、图层拆解互斥规则、SSRF 与分辨率范围）。
func ValidateUnifiedImageRequest(req CreateMediaTaskRequest, allowLoopbackForTest bool) error {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "generate"
	}

	layer, layerMaxCount, hasLayerMaxCount := ExtractImageLayerOptions(req.Params)
	nVal, hasN := optionalIntFromParams(req.Params, "n")
	builtinSpec, isBuiltin := GetBuiltinImageModelSpec(req.Model)
	isMidjourney := isBuiltin && builtinSpec.ID == ImageModelMidjourneyV9

	// 二阶段选图 4K 放大（action == "upscale"）：允许 prompt 为空，校验 source_task_id 与 upscale_index (1..4)
	if action == "upscale" {
		if !isBuiltin || !builtinSpec.SupportsGridUpscale {
			return infraerrors.BadRequest("UNSUPPORTED_ACTION", fmt.Sprintf("model %s does not support upscale action", req.Model))
		}
		if layer {
			return infraerrors.BadRequest("LAYER_NOT_SUPPORTED", fmt.Sprintf("model %s does not support layer decomposition", builtinSpec.ID))
		}
		if hasN && nVal != 1 {
			return infraerrors.BadRequest("INVALID_IMAGE_COUNT", "n must be 1 for upscale action")
		}
		sourceTaskID := strings.TrimSpace(stringFromParams(req.Params, "source_task_id"))
		if sourceTaskID == "" {
			return infraerrors.BadRequest("SOURCE_TASK_ID_REQUIRED", "params.source_task_id is required for upscale action")
		}
		upscaleIdx, hasIdx := optionalIntFromParams(req.Params, "upscale_index")
		if !hasIdx || upscaleIdx < 1 || upscaleIdx > 4 {
			return infraerrors.BadRequest("INVALID_UPSCALE_INDEX", "params.upscale_index must be an integer between 1 and 4")
		}
		return nil
	}

	refs := collectImageReferenceKeys(req.Input)
	for _, ref := range refs {
		if err := ValidateMediaAssetRef(ref, allowLoopbackForTest); err != nil {
			return err
		}
	}

	if layer && isBuiltin && !builtinSpec.SupportsLayer {
		return infraerrors.BadRequest("LAYER_NOT_SUPPORTED", fmt.Sprintf("model %s does not support layer decomposition", builtinSpec.ID))
	}

	if layer {
		// 图层拆解模式：允许 prompt 为空；强制恰好 1 张参考图；禁止 n > 1；layer_max_count 若传须在 2..30
		if len(refs) != 1 {
			return infraerrors.BadRequest("LAYER_REQUIRES_SINGLE_IMAGE", "layer decomposition requires exactly 1 reference image")
		}
		if hasN && nVal > 1 {
			return infraerrors.BadRequest("LAYER_DISALLOWS_MULTIPLE_N", "n > 1 is not allowed when layer decomposition is enabled")
		}
		if hasLayerMaxCount && (layerMaxCount < SeedreamMinLayerCount || layerMaxCount > SeedreamMaxLayerCount) {
			return infraerrors.BadRequest("INVALID_LAYER_MAX_COUNT", fmt.Sprintf("layer_max_count must be between %d and %d", SeedreamMinLayerCount, SeedreamMaxLayerCount))
		}
	} else {
		if strings.TrimSpace(req.Input.Prompt) == "" {
			return infraerrors.BadRequest("PROMPT_REQUIRED", "prompt is required for image generation")
		}
		maxN := 16
		if isBuiltin && builtinSpec.ID == ImageModelMuseImage20 {
			maxN = 4
		} else if isMidjourney {
			maxN = 1
		}
		if hasN && (nVal < 1 || nVal > maxN) {
			return infraerrors.BadRequest("INVALID_IMAGE_COUNT", fmt.Sprintf("n must be between 1 and %d", maxN))
		}
	}

	if isBuiltin {
		if len(refs) > builtinSpec.MaxRefImages {
			return infraerrors.BadRequest("TOO_MANY_REFERENCE_IMAGES", fmt.Sprintf("model %s supports at most %d reference images", builtinSpec.ID, builtinSpec.MaxRefImages))
		}
		sizeOrRes := firstNonEmpty(stringFromParams(req.Params, "resolution"), stringFromParams(req.Params, "size"))
		if isMidjourney && sizeOrRes != "" && !strings.EqualFold(sizeOrRes, "1K") && !strings.EqualFold(sizeOrRes, "auto") {
			return infraerrors.BadRequest("INVALID_RESOLUTION", fmt.Sprintf("resolution %q is not supported by %s initial generation (only 1K is supported)", sizeOrRes, builtinSpec.ID))
		}
		ratio := firstNonEmpty(stringFromParams(req.Params, "ratio"), stringFromParams(req.Params, "aspect_ratio"))
		if _, _, _, _, _, err := ResolveBuiltinImageResolution(builtinSpec, sizeOrRes, ratio, layer); err != nil {
			if strings.HasPrefix(err.Error(), "ratio ") {
				return infraerrors.BadRequest("INVALID_RATIO", err.Error())
			}
			return infraerrors.BadRequest("INVALID_RESOLUTION", err.Error())
		}
	}
	return nil
}

// BuildUnifiedImageJobSpec 从已持久化 MediaTaskRecord 构造发往上游图片适配器的标准中间表示。
func BuildUnifiedImageJobSpec(
	ctx context.Context,
	ossService *OSSStorageService,
	task *MediaTaskRecord,
	upstreamModel string,
	allowLoopbackForTest bool,
) (*UnifiedImageJobSpec, error) {
	action := strings.ToLower(strings.TrimSpace(task.Action))
	if action == "" {
		action = "generate"
	}
	spec := &UnifiedImageJobSpec{
		TaskID:         task.TaskID,
		Action:         action,
		LogicalModel:   strings.ToLower(strings.TrimSpace(task.Model)),
		UpstreamModel:  strings.TrimSpace(upstreamModel),
		Prompt:         strings.TrimSpace(task.Input.Prompt),
		NegativePrompt: firstNonEmpty(strings.TrimSpace(task.Input.NegativePrompt), stringFromParams(task.Params, "negative_prompt")),
		IdempotencyKey: task.IdempotencyKey,
	}
	if spec.UpstreamModel == "" {
		spec.UpstreamModel = task.Model
	}

	spec.Layer, spec.LayerMaxCount, spec.HasLayerMaxCount = ExtractImageLayerOptions(task.Params)

	if len(task.Params) > 0 {
		cloned := make(map[string]any, len(task.Params))
		for k, v := range task.Params {
			cloned[k] = v
		}
		spec.Params = cloned
	}

	if IsMidjourneyImageModel(task.Model) && action == "upscale" {
		spec.LogicalModel = ImageModelMidjourneyV9
		spec.Resolution = "4K"
		spec.Tier = "4K"
		spec.ExpectedWidth = 4096
		spec.ExpectedHeight = 4096
		spec.N = 1
		return spec, nil
	}

	sizeOrRes := firstNonEmpty(stringFromParams(task.Params, "resolution"), stringFromParams(task.Params, "size"))
	ratio := firstNonEmpty(stringFromParams(task.Params, "ratio"), stringFromParams(task.Params, "aspect_ratio"))
	spec.RawResolutionInput = strings.TrimSpace(sizeOrRes)
	if builtinSpec, ok := GetBuiltinImageModelSpec(task.Model); ok {
		spec.LogicalModel = builtinSpec.ID
		resolvedRes, tier, resolvedRatio, w, h, err := ResolveBuiltinImageResolution(builtinSpec, sizeOrRes, ratio, spec.Layer)
		if err != nil {
			if strings.HasPrefix(err.Error(), "ratio ") {
				return nil, infraerrors.BadRequest("INVALID_RATIO", err.Error())
			}
			return nil, infraerrors.BadRequest("INVALID_RESOLUTION", err.Error())
		}
		spec.Resolution = resolvedRes
		spec.Tier = tier
		spec.Ratio = resolvedRatio
		spec.ExpectedWidth = w
		spec.ExpectedHeight = h
	} else {
		w, h, sizeStr, tier := resolveOpenAIImageDimensions(sizeOrRes, ratio)
		spec.Resolution = sizeStr
		spec.Ratio = strings.TrimSpace(ratio)
		spec.Tier = tier
		spec.ExpectedWidth = w
		spec.ExpectedHeight = h
	}

	if n, ok := optionalIntFromParams(task.Params, "n"); ok && n > 0 {
		spec.N = n
	} else {
		spec.N = 1
	}

	refKeys := collectImageReferenceKeys(task.Input)
	for _, k := range refKeys {
		u, err := ResolveMediaAssetURL(ctx, ossService, k, allowLoopbackForTest)
		if err != nil {
			return nil, err
		}
		if u != "" {
			spec.ReferenceImageURLs = append(spec.ReferenceImageURLs, u)
		}
	}
	if spec.LogicalModel == ImageModelMidjourneyV9 {
		spec.TranslatedPrompt = spec.Prompt
	} else {
		spec.TranslatedPrompt = TranslateImageRefPlaceholders(spec.Prompt, task.Input.ReferenceOrder, len(spec.ReferenceImageURLs))
	}
	return spec, nil
}
