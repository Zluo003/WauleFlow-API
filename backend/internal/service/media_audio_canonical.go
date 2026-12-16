package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// UnifiedAudioRequest 描述扁平下游音频接口（POST /v1/audio/generations）的统一请求结构。
type UnifiedAudioRequest struct {
	Model        string          `json:"model"`
	ClientTaskID string          `json:"client_task_id,omitempty"`
	Action       string          `json:"action,omitempty"`
	Scenario     string          `json:"scenario,omitempty"`
	Prompt       string          `json:"prompt,omitempty"`
	VoiceID      string          `json:"voice_id,omitempty"`
	Voice        string          `json:"voice,omitempty"`
	ImageURLs    any             `json:"image_urls,omitempty"`
	Images       any             `json:"images,omitempty"`
	AudioURLs    any             `json:"audio_urls,omitempty"`
	Audios       any             `json:"audios,omitempty"`
	VideoURLs    any             `json:"video_urls,omitempty"`
	Videos       any             `json:"videos,omitempty"`
	CallbackURL  string          `json:"callback_url,omitempty"`
	InputMeta    map[string]any  `json:"input_meta,omitempty"`
	Params       map[string]any  `json:"params,omitempty"`
	Input        *MediaTaskInput `json:"input,omitempty"`
}

// UnifiedAudioJobSpec 是经过严格场景校验与 OSS 2h 预签名后的标准音频任务中间表示。
type UnifiedAudioJobSpec struct {
	TaskID         string
	LogicalModel   string
	UpstreamModel  string
	Scenario       string // "text-reading" | "omni-dubbing"
	Prompt         string
	VoiceID        string
	ImageURLs      []string
	AudioURLs      []string
	VideoURLs      []string
	CallbackURL    string
	IdempotencyKey string
}

// PublicAudioModelsListResponse 对应 GET /v1/audio/models 响应体。
type PublicAudioModelsListResponse struct {
	Object string              `json:"object"`
	Data   []CatalogMediaModel `json:"data"`
}

// ToCreateMediaTaskRequest 将扁平 POST /v1/audio/generations 请求转换为通用 CreateMediaTaskRequest。
func (r UnifiedAudioRequest) ToCreateMediaTaskRequest() CreateMediaTaskRequest {
	params := make(map[string]any)
	for k, v := range r.Params {
		params[k] = v
	}
	if sc := strings.TrimSpace(r.Scenario); sc != "" {
		params["scenario"] = strings.ToLower(sc)
	}
	if voice := strings.TrimSpace(firstNonEmpty(r.VoiceID, r.Voice)); voice != "" {
		params["voice_id"] = voice
		params["voice"] = voice
	}
	if cb := strings.TrimSpace(r.CallbackURL); cb != "" {
		params["callback_url"] = cb
	}

	imageList := extractStringSliceOrSingle(r.ImageURLs)
	if len(imageList) == 0 {
		imageList = extractStringSliceOrSingle(r.Images)
	}
	audioList := extractStringSliceOrSingle(r.AudioURLs)
	if len(audioList) == 0 {
		audioList = extractStringSliceOrSingle(r.Audios)
	}
	videoList := extractStringSliceOrSingle(r.VideoURLs)
	if len(videoList) == 0 {
		videoList = extractStringSliceOrSingle(r.Videos)
	}

	input := MediaTaskInput{
		Prompt:          strings.TrimSpace(r.Prompt),
		InputObjectKeys: imageList,
		AudiosKeys:      audioList,
		VideosKeys:      videoList,
	}
	if r.Input != nil {
		if input.Prompt == "" {
			input.Prompt = strings.TrimSpace(r.Input.Prompt)
		}
		if len(input.InputObjectKeys) == 0 {
			input.InputObjectKeys = collectAudioImageKeys(*r.Input)
		}
		if len(input.AudiosKeys) == 0 {
			input.AudiosKeys = compactNonEmptyStrings(r.Input.AudiosKeys)
		}
		if len(input.VideosKeys) == 0 {
			input.VideosKeys = compactNonEmptyStrings(r.Input.VideosKeys)
		}
	}

	action := strings.TrimSpace(r.Action)
	if action == "" {
		action = "generate"
	}
	model := strings.TrimSpace(r.Model)
	if model == "" {
		model = AudioModelSeedAudio15
	}

	return CreateMediaTaskRequest{
		ClientTaskID: strings.TrimSpace(r.ClientTaskID),
		Modality:     MediaModalityAudio,
		Action:       action,
		Model:        model,
		Input:        input,
		Params:       params,
		InputMeta:    r.InputMeta,
	}
}

func collectAudioImageKeys(input MediaTaskInput) []string {
	raw := make([]string, 0, len(input.ImagesKeys)+len(input.InputObjectKeys))
	raw = append(raw, input.ImagesKeys...)
	raw = append(raw, input.InputObjectKeys...)
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

// ExtractAudioVoiceID 从 params（兼容 voice_id / voice 以及 params.other）提取目标音色 ID。
func ExtractAudioVoiceID(params map[string]any) string {
	if params == nil {
		return ""
	}
	if v := strings.TrimSpace(stringFromParams(params, "voice_id")); v != "" {
		return v
	}
	if v := strings.TrimSpace(stringFromParams(params, "voice")); v != "" {
		return v
	}
	if other, ok := params["other"].(map[string]any); ok && other != nil {
		if v := strings.TrimSpace(stringFromParams(other, "voice_id")); v != "" {
			return v
		}
		if v := strings.TrimSpace(stringFromParams(other, "voice")); v != "" {
			return v
		}
	}
	return ""
}

func extractExplicitAudioScenario(params map[string]any) string {
	if params == nil {
		return ""
	}
	if sc := strings.TrimSpace(stringFromParams(params, "scenario")); sc != "" {
		return strings.ToLower(sc)
	}
	if other, ok := params["other"].(map[string]any); ok && other != nil {
		if sc := strings.TrimSpace(stringFromParams(other, "scenario")); sc != "" {
			return strings.ToLower(sc)
		}
	}
	return ""
}

// ExtractAudioScenario 解析音频场景；若未显式传入则按参考素材、提示词长度和音色自动推断安全默认值。
func ExtractAudioScenario(params map[string]any, input MediaTaskInput, inputMeta map[string]any) string {
	if sc := extractExplicitAudioScenario(params); sc != "" {
		return sc
	}
	hasRefs := len(collectAudioImageKeys(input)) > 0 ||
		len(compactNonEmptyStrings(input.AudiosKeys)) > 0 ||
		len(compactNonEmptyStrings(input.VideosKeys)) > 0 ||
		intFromParams(inputMeta, "image_count", 0) > 0 ||
		intFromParams(inputMeta, "audio_count", 0) > 0 ||
		intFromParams(inputMeta, "video_count", 0) > 0
	if hasRefs {
		return AudioScenarioOmniDubbing
	}
	promptChars := utf8.RuneCountInString(strings.TrimSpace(input.Prompt))
	if promptChars == 0 {
		promptChars = intFromParams(inputMeta, "prompt_length", 0)
	}
	if promptChars > SeedAudio15TextReadingMaxChars {
		return AudioScenarioOmniDubbing
	}
	if ExtractAudioVoiceID(params) != "" {
		return AudioScenarioTextReading
	}
	return AudioScenarioOmniDubbing
}

// ValidateSeedAudioScenarioConstraints 严格执行 Seed Audio 1.5 官方两场景参数与素材互斥校验。
func ValidateSeedAudioScenarioConstraints(scenario, prompt, voiceID string, imageCount, audioCount, videoCount int) error {
	trimmedPrompt := strings.TrimSpace(prompt)
	if trimmedPrompt == "" {
		return infraerrors.BadRequest("PROMPT_REQUIRED", "prompt is required for audio generation")
	}
	promptRunes := utf8.RuneCountInString(trimmedPrompt)

	switch strings.ToLower(strings.TrimSpace(scenario)) {
	case AudioScenarioTextReading:
		if strings.TrimSpace(voiceID) == "" {
			return infraerrors.BadRequest("VOICE_ID_REQUIRED", "voice_id is required when scenario is text-reading")
		}
		if promptRunes > SeedAudio15TextReadingMaxChars {
			return infraerrors.BadRequest("PROMPT_TOO_LONG", fmt.Sprintf("prompt length %d exceeds text-reading limit of %d characters", promptRunes, SeedAudio15TextReadingMaxChars))
		}
		if imageCount > 0 || audioCount > 0 || videoCount > 0 {
			return infraerrors.BadRequest("UNSUPPORTED_REFERENCE_MEDIA", "text-reading does not support image_urls, audio_urls, or video_urls; use omni-dubbing instead")
		}
	case AudioScenarioOmniDubbing:
		if promptRunes > SeedAudio15OmniDubbingMaxChars {
			return infraerrors.BadRequest("PROMPT_TOO_LONG", fmt.Sprintf("prompt length %d exceeds omni-dubbing limit of %d characters", promptRunes, SeedAudio15OmniDubbingMaxChars))
		}
		if imageCount > SeedAudio15MaxRefImages {
			return infraerrors.BadRequest("TOO_MANY_REFERENCE_IMAGES", fmt.Sprintf("omni-dubbing supports at most %d reference image", SeedAudio15MaxRefImages))
		}
		if audioCount > SeedAudio15MaxRefAudios {
			return infraerrors.BadRequest("TOO_MANY_REFERENCE_AUDIOS", fmt.Sprintf("omni-dubbing supports at most %d reference audios", SeedAudio15MaxRefAudios))
		}
		if videoCount > SeedAudio15MaxRefVideos {
			return infraerrors.BadRequest("TOO_MANY_REFERENCE_VIDEOS", fmt.Sprintf("omni-dubbing supports at most %d reference video", SeedAudio15MaxRefVideos))
		}
		if imageCount > 0 && (audioCount > 0 || videoCount > 0) {
			return infraerrors.BadRequest("CONFLICTING_REFERENCE_MEDIA", "image_urls cannot be combined with audio_urls or video_urls in omni-dubbing")
		}
	default:
		return infraerrors.BadRequest("INVALID_SCENARIO", fmt.Sprintf("scenario %q is invalid; must be text-reading or omni-dubbing", scenario))
	}
	return nil
}

// ValidateUnifiedAudioRequest 在建单与预冻结前对音频任务做完整参数、SSRF 与场景约束校验。
func ValidateUnifiedAudioRequest(req CreateMediaTaskRequest, allowLoopbackForTest bool) error {
	imageRefs := collectAudioImageKeys(req.Input)
	audioRefs := compactNonEmptyStrings(req.Input.AudiosKeys)
	videoRefs := compactNonEmptyStrings(req.Input.VideosKeys)

	allRefs := make([]string, 0, len(imageRefs)+len(audioRefs)+len(videoRefs))
	allRefs = append(allRefs, imageRefs...)
	allRefs = append(allRefs, audioRefs...)
	allRefs = append(allRefs, videoRefs...)
	for _, ref := range allRefs {
		if err := ValidateMediaAssetRef(ref, allowLoopbackForTest); err != nil {
			return err
		}
	}

	if explicitSc := extractExplicitAudioScenario(req.Params); explicitSc != "" &&
		explicitSc != AudioScenarioTextReading && explicitSc != AudioScenarioOmniDubbing {
		return infraerrors.BadRequest("INVALID_SCENARIO", fmt.Sprintf("scenario %q is invalid; must be text-reading or omni-dubbing", explicitSc))
	}

	if IsBuiltinAudioModel(req.Model) || extractExplicitAudioScenario(req.Params) != "" {
		scenario := ExtractAudioScenario(req.Params, req.Input, req.InputMeta)
		voiceID := ExtractAudioVoiceID(req.Params)
		return ValidateSeedAudioScenarioConstraints(scenario, req.Input.Prompt, voiceID, len(imageRefs), len(audioRefs), len(videoRefs))
	}

	if strings.TrimSpace(req.Input.Prompt) == "" {
		return infraerrors.BadRequest("PROMPT_REQUIRED", "prompt is required for audio generation")
	}
	return nil
}

// BuildUnifiedAudioJobSpec 从已持久化的 MediaTaskRecord 构造发往上游音频适配器的标准中间表示。
func BuildUnifiedAudioJobSpec(
	ctx context.Context,
	ossService *OSSStorageService,
	task *MediaTaskRecord,
	upstreamModel string,
	allowLoopbackForTest bool,
) (*UnifiedAudioJobSpec, error) {
	inputMeta := extractInputMetaFromParams(task.Params)
	scenario := ExtractAudioScenario(task.Params, task.Input, inputMeta)
	voiceID := ExtractAudioVoiceID(task.Params)

	spec := &UnifiedAudioJobSpec{
		TaskID:         task.TaskID,
		LogicalModel:   strings.ToLower(strings.TrimSpace(task.Model)),
		UpstreamModel:  strings.TrimSpace(upstreamModel),
		Scenario:       scenario,
		Prompt:         strings.TrimSpace(task.Input.Prompt),
		VoiceID:        voiceID,
		CallbackURL:    strings.TrimSpace(stringFromParams(task.Params, "callback_url")),
		IdempotencyKey: task.IdempotencyKey,
	}
	if spec.UpstreamModel == "" {
		spec.UpstreamModel = task.Model
	}

	for _, k := range collectAudioImageKeys(task.Input) {
		u, err := ResolveMediaAssetURL(ctx, ossService, k, allowLoopbackForTest)
		if err != nil {
			return nil, err
		}
		if u != "" {
			spec.ImageURLs = append(spec.ImageURLs, u)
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
	for _, k := range compactNonEmptyStrings(task.Input.VideosKeys) {
		u, err := ResolveMediaAssetURL(ctx, ossService, k, allowLoopbackForTest)
		if err != nil {
			return nil, err
		}
		if u != "" {
			spec.VideoURLs = append(spec.VideoURLs, u)
		}
	}

	if err := ValidateSeedAudioScenarioConstraints(
		spec.Scenario,
		spec.Prompt,
		spec.VoiceID,
		len(spec.ImageURLs),
		len(spec.AudioURLs),
		len(spec.VideoURLs),
	); err != nil {
		return nil, err
	}
	return spec, nil
}
