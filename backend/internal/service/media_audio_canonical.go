package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// UnifiedAudioRequest 描述扁平下游音频接口（POST /v1/audio/generations & POST /v1/audio/tasks）的统一请求结构。
type UnifiedAudioRequest struct {
	Model        string          `json:"model"`
	ClientTaskID string          `json:"client_task_id,omitempty"`
	Action       string          `json:"action,omitempty"`
	Scenario     string          `json:"scenario,omitempty"`
	Prompt       string          `json:"prompt,omitempty"`
	VoiceID      string          `json:"voice_id,omitempty"`
	Voice        string          `json:"voice,omitempty"`
	Custom       *bool           `json:"custom,omitempty"`
	Instrumental *bool           `json:"instrumental,omitempty"`
	Style        string          `json:"style,omitempty"`
	Tags         string          `json:"tags,omitempty"`
	Title        string          `json:"title,omitempty"`
	NegativeTags string          `json:"negative_tags,omitempty"`
	VocalGender  string          `json:"vocal_gender,omitempty"`
	Duration     *int            `json:"duration,omitempty"`
	AudioFormat  string          `json:"audio_format,omitempty"`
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

// UnifiedAudioJobSpec 是经过严格场景/音乐约束校验与 OSS 2h 预签名后的标准音频任务中间表示。
type UnifiedAudioJobSpec struct {
	TaskID         string
	LogicalModel   string
	UpstreamModel  string
	IsMusic        bool
	Scenario       string // "text-reading" | "omni-dubbing"（仅 Seed Audio 语音模型使用）
	Prompt         string
	VoiceID        string
	Custom         bool
	Instrumental   bool
	Style          string
	Title          string
	NegativeTags   string
	VocalGender    string // "" | "Male" | "Female"
	Duration       int    // 0 表示未设置；有效范围 10..360（仅 custom=true）
	AudioFormat    string // "" | "mp3" | "m4a" | "wav"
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
	if r.Custom != nil {
		params["custom"] = *r.Custom
	}
	if r.Instrumental != nil {
		params["instrumental"] = *r.Instrumental
	}
	if style := strings.TrimSpace(firstNonEmpty(r.Style, r.Tags)); style != "" {
		params["style"] = style
	}
	if title := strings.TrimSpace(r.Title); title != "" {
		params["title"] = title
	}
	if neg := strings.TrimSpace(r.NegativeTags); neg != "" {
		params["negative_tags"] = neg
	}
	if vg := strings.TrimSpace(r.VocalGender); vg != "" {
		params["vocal_gender"] = vg
	}
	if r.Duration != nil {
		params["duration"] = *r.Duration
	}
	if af := strings.TrimSpace(r.AudioFormat); af != "" {
		params["audio_format"] = strings.ToLower(af)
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

// SunoMusicNormalizedParams 表示经过归一化的 Suno V6 / V6.1 音乐生成请求参数。
type SunoMusicNormalizedParams struct {
	Custom       bool
	Instrumental bool
	Style        string
	Title        string
	NegativeTags string
	VocalGender  string
	Duration     int
	HasDuration  bool
	AudioFormat  string
}

func rawParamFromAudioParams(params map[string]any, key string) (any, bool) {
	if params == nil {
		return nil, false
	}
	if v, ok := params[key]; ok {
		return v, true
	}
	if other, ok := params["other"].(map[string]any); ok && other != nil {
		if v, ok := other[key]; ok {
			return v, true
		}
	}
	return nil, false
}

func stringParamFromAudioParams(params map[string]any, keys ...string) string {
	for _, key := range keys {
		if raw, ok := rawParamFromAudioParams(params, key); ok {
			if s := strings.TrimSpace(videoAsString(raw)); s != "" {
				return s
			}
		}
	}
	return ""
}

func boolParamFromAudioParams(params map[string]any, key string) (bool, bool, error) {
	raw, ok := rawParamFromAudioParams(params, key)
	if !ok || raw == nil {
		return false, false, nil
	}
	switch v := raw.(type) {
	case bool:
		return v, true, nil
	case string:
		lower := strings.ToLower(strings.TrimSpace(v))
		if lower == "" {
			return false, false, nil
		}
		if lower == "true" || lower == "1" {
			return true, true, nil
		}
		if lower == "false" || lower == "0" {
			return false, true, nil
		}
		return false, true, infraerrors.BadRequest("INVALID_PARAMETER", fmt.Sprintf("%s must be a boolean", key))
	default:
		return false, true, infraerrors.BadRequest("INVALID_PARAMETER", fmt.Sprintf("%s must be a boolean", key))
	}
}

func normalizeSunoVocalGender(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	switch strings.ToLower(trimmed) {
	case "m", "male":
		return "Male", nil
	case "f", "female":
		return "Female", nil
	default:
		return "", infraerrors.BadRequest("INVALID_VOCAL_GENDER", fmt.Sprintf("vocal_gender %q is invalid; must be Male or Female", trimmed))
	}
}

func normalizeSunoAudioFormat(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	lower := strings.ToLower(trimmed)
	switch lower {
	case "mp3", "m4a", "wav":
		return lower, nil
	default:
		return "", infraerrors.BadRequest("INVALID_AUDIO_FORMAT", fmt.Sprintf("audio_format %q is invalid; must be mp3, m4a, or wav", trimmed))
	}
}

// ExtractAndValidateSunoMusicParams 解析并校验 Suno V6 / V6.1 音乐生成参数（拒绝未接入高危参数、自动归一 tags->style 与 vocal_gender）。
func ExtractAndValidateSunoMusicParams(params map[string]any, prompt string, imageCount, audioCount, videoCount int) (SunoMusicNormalizedParams, error) {
	var out SunoMusicNormalizedParams
	if imageCount > 0 || audioCount > 0 || videoCount > 0 {
		return out, infraerrors.BadRequest("UNSUPPORTED_REFERENCE_MEDIA", "Suno music models do not support reference images, audios, or videos")
	}

	// 严格禁止未接入的高危/额外扣费参数透传
	if stringParamFromAudioParams(params, "custom_model_id") != "" {
		return out, infraerrors.BadRequest("UNSUPPORTED_MUSIC_PARAMETER", "custom_model_id is not supported")
	}
	if stringParamFromAudioParams(params, "persona_id") != "" {
		return out, infraerrors.BadRequest("UNSUPPORTED_MUSIC_PARAMETER", "persona_id is not supported")
	}
	if maxMode, hasMax, err := boolParamFromAudioParams(params, "max_mode"); err != nil {
		return out, err
	} else if hasMax && maxMode {
		return out, infraerrors.BadRequest("UNSUPPORTED_MUSIC_PARAMETER", "max_mode is not supported")
	}
	if autoLyrics, hasAuto, err := boolParamFromAudioParams(params, "auto_lyrics"); err != nil {
		return out, err
	} else if hasAuto && autoLyrics {
		return out, infraerrors.BadRequest("UNSUPPORTED_MUSIC_PARAMETER", "auto_lyrics is not supported")
	}

	custom, _, err := boolParamFromAudioParams(params, "custom")
	if err != nil {
		return out, err
	}
	instrumental, _, err := boolParamFromAudioParams(params, "instrumental")
	if err != nil {
		return out, err
	}
	out.Custom = custom
	out.Instrumental = instrumental

	// 兼容别名 tags 自动归一到 style
	out.Style = stringParamFromAudioParams(params, "style", "tags")
	out.Title = stringParamFromAudioParams(params, "title")
	out.NegativeTags = stringParamFromAudioParams(params, "negative_tags")

	if rawVG := stringParamFromAudioParams(params, "vocal_gender"); rawVG != "" {
		vg, vgErr := normalizeSunoVocalGender(rawVG)
		if vgErr != nil {
			return out, vgErr
		}
		if !instrumental {
			out.VocalGender = vg
		}
	}

	if rawAF := stringParamFromAudioParams(params, "audio_format"); rawAF != "" {
		af, afErr := normalizeSunoAudioFormat(rawAF)
		if afErr != nil {
			return out, afErr
		}
		out.AudioFormat = af
	}

	if rawDur, hasDur := rawParamFromAudioParams(params, "duration"); hasDur && rawDur != nil {
		if strVal, isStr := rawDur.(string); !isStr || strings.TrimSpace(strVal) != "" {
			durVal := 0
			validNum := false
			if f, ok := toFloat64(rawDur); ok {
				if f == float64(int(f)) {
					durVal = int(f)
					validNum = true
				}
			} else if s, ok := rawDur.(string); ok {
				var parsed int
				if _, scanErr := fmt.Sscanf(strings.TrimSpace(s), "%d", &parsed); scanErr == nil && fmt.Sprintf("%d", parsed) == strings.TrimSpace(s) {
					durVal = parsed
					validNum = true
				}
			}
			if !validNum {
				return out, infraerrors.BadRequest("INVALID_DURATION", fmt.Sprintf("duration must be an integer between %d and %d seconds", SunoMusicMinDurationSeconds, SunoMusicMaxDurationSeconds))
			}
			if custom {
				if durVal < SunoMusicMinDurationSeconds || durVal > SunoMusicMaxDurationSeconds {
					return out, infraerrors.BadRequest("INVALID_DURATION", fmt.Sprintf("duration must be between %d and %d seconds", SunoMusicMinDurationSeconds, SunoMusicMaxDurationSeconds))
				}
				out.Duration = durVal
				out.HasDuration = true
			}
		}
	}

	trimmedPrompt := strings.TrimSpace(prompt)
	promptRunes := utf8.RuneCountInString(trimmedPrompt)

	if !custom {
		// 灵感模式：prompt 必填 <= 3000 字；忽略自定义专属字段
		if trimmedPrompt == "" {
			return out, infraerrors.BadRequest("PROMPT_REQUIRED", "prompt is required in inspiration mode")
		}
		if promptRunes > SunoMusicPromptMaxChars {
			return out, infraerrors.BadRequest("PROMPT_TOO_LONG", fmt.Sprintf("prompt length %d exceeds inspiration mode limit of %d characters", promptRunes, SunoMusicPromptMaxChars))
		}
		out.Style = ""
		out.Title = ""
		out.NegativeTags = ""
		out.Duration = 0
		out.HasDuration = false
		return out, nil
	}

	// 自定义模式：style 必填 <= 1000 字，title <= 80 字，negative_tags <= 1000 字
	if out.Style == "" {
		return out, infraerrors.BadRequest("STYLE_REQUIRED", "style is required in custom mode")
	}
	if styleRunes := utf8.RuneCountInString(out.Style); styleRunes > SunoMusicStyleMaxChars {
		return out, infraerrors.BadRequest("STYLE_TOO_LONG", fmt.Sprintf("style length %d exceeds limit of %d characters", styleRunes, SunoMusicStyleMaxChars))
	}
	if titleRunes := utf8.RuneCountInString(out.Title); titleRunes > SunoMusicTitleMaxChars {
		return out, infraerrors.BadRequest("TITLE_TOO_LONG", fmt.Sprintf("title length %d exceeds limit of %d characters", titleRunes, SunoMusicTitleMaxChars))
	}
	if negRunes := utf8.RuneCountInString(out.NegativeTags); negRunes > SunoMusicNegativeTagsMaxChars {
		return out, infraerrors.BadRequest("NEGATIVE_TAGS_TOO_LONG", fmt.Sprintf("negative_tags length %d exceeds limit of %d characters", negRunes, SunoMusicNegativeTagsMaxChars))
	}

	if !instrumental {
		// 自定义歌曲：prompt（歌词）必填 <= 5000 字
		if trimmedPrompt == "" {
			return out, infraerrors.BadRequest("PROMPT_REQUIRED", "lyrics prompt is required in custom song mode")
		}
		if promptRunes > SunoMusicLyricsMaxChars {
			return out, infraerrors.BadRequest("PROMPT_TOO_LONG", fmt.Sprintf("lyrics length %d exceeds limit of %d characters", promptRunes, SunoMusicLyricsMaxChars))
		}
	}
	// 自定义纯音乐（custom=true && instrumental=true）允许空 prompt
	return out, nil
}

// ValidateUnifiedAudioRequest 在建单与预冻结前对音频任务做完整参数、SSRF 与模型族专属约束校验。
func ValidateUnifiedAudioRequest(req CreateMediaTaskRequest, allowLoopbackForTest bool) error {
	imageRefs := collectAudioImageKeys(req.Input)
	audioRefs := compactNonEmptyStrings(req.Input.AudiosKeys)
	videoRefs := compactNonEmptyStrings(req.Input.VideosKeys)

	// 音乐生成模型（Suno V6 / V6.1）独立校验，不走 Seed Audio 语音场景规则
	if IsMusicAudioModel(req.Model) {
		_, err := ExtractAndValidateSunoMusicParams(req.Params, req.Input.Prompt, len(imageRefs), len(audioRefs), len(videoRefs))
		return err
	}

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
	logicalModel := strings.ToLower(strings.TrimSpace(task.Model))
	resolvedUpstream := strings.TrimSpace(upstreamModel)
	if resolvedUpstream == "" {
		resolvedUpstream = task.Model
	}

	// Suno V6 / V6.1 音乐生成分支
	if IsMusicAudioModel(task.Model) {
		imageRefs := collectAudioImageKeys(task.Input)
		audioRefs := compactNonEmptyStrings(task.Input.AudiosKeys)
		videoRefs := compactNonEmptyStrings(task.Input.VideosKeys)
		norm, err := ExtractAndValidateSunoMusicParams(task.Params, task.Input.Prompt, len(imageRefs), len(audioRefs), len(videoRefs))
		if err != nil {
			return nil, err
		}
		prompt := strings.TrimSpace(task.Input.Prompt)
		if norm.Custom && norm.Instrumental {
			prompt = ""
		}
		return &UnifiedAudioJobSpec{
			TaskID:         task.TaskID,
			LogicalModel:   logicalModel,
			UpstreamModel:  resolvedUpstream,
			IsMusic:        true,
			Prompt:         prompt,
			Custom:         norm.Custom,
			Instrumental:   norm.Instrumental,
			Style:          norm.Style,
			Title:          norm.Title,
			NegativeTags:   norm.NegativeTags,
			VocalGender:    norm.VocalGender,
			Duration:       norm.Duration,
			AudioFormat:    norm.AudioFormat,
			IdempotencyKey: task.IdempotencyKey,
		}, nil
	}

	inputMeta := extractInputMetaFromParams(task.Params)
	scenario := ExtractAudioScenario(task.Params, task.Input, inputMeta)
	voiceID := ExtractAudioVoiceID(task.Params)

	spec := &UnifiedAudioJobSpec{
		TaskID:         task.TaskID,
		LogicalModel:   logicalModel,
		UpstreamModel:  resolvedUpstream,
		Scenario:       scenario,
		Prompt:         strings.TrimSpace(task.Input.Prompt),
		VoiceID:        voiceID,
		CallbackURL:    strings.TrimSpace(stringFromParams(task.Params, "callback_url")),
		IdempotencyKey: task.IdempotencyKey,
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
