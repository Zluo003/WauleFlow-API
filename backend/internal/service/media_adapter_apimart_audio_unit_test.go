//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func makeMinimalTestM4ABytes() []byte {
	// 最小合法 ISO BMFF / M4A 文件头（ftypM4A ）
	return []byte{
		0x00, 0x00, 0x00, 0x18,
		'f', 't', 'y', 'p',
		'M', '4', 'A', ' ',
		0x00, 0x00, 0x00, 0x00,
		'M', '4', 'A', ' ',
		'm', 'p', '4', '2',
	}
}

func TestSunoMusicCatalogAndAdminMetadata(t *testing.T) {
	// 1. 内置规格与目录 JSON 契约严格对齐（严禁下发语音专属字段）
	for _, tc := range []struct {
		modelID string
		label   string
		summary string
		price   float64
	}{
		{AudioModelSunoV6, "Suno V6", "¥0.80/次", SunoV6DefaultPricePerRequest},
		{AudioModelSunoV61, "Suno V6.1", "¥1.00/次", SunoV61DefaultPricePerRequest},
	} {
		spec, ok := GetBuiltinAudioModelSpec(tc.modelID)
		require.True(t, ok)
		require.Equal(t, tc.label, spec.Label)
		require.Equal(t, AudioFamilySuno, spec.Family)
		require.Equal(t, AudioBillingModePerRequest, spec.BillingMode)
		require.True(t, spec.SupportsMusicGeneration)
		require.InDelta(t, tc.price, spec.PricePerRequest, 1e-6)
		require.Equal(t, []string{AudioAdapterAPIMart}, spec.SupportedAdapters)

		catModel := spec.BuildCatalogMediaModel()
		rawJSON, err := json.Marshal(catModel)
		require.NoError(t, err)

		var parsed map[string]any
		require.NoError(t, json.Unmarshal(rawJSON, &parsed))
		require.Equal(t, tc.modelID, parsed["id"])
		require.Equal(t, tc.label, parsed["label"])
		require.Equal(t, MediaModalityAudio, parsed["modality"])
		require.Equal(t, AudioFamilySuno, parsed["family"])
		require.Equal(t, true, parsed["supports_price"])
		require.Equal(t, true, parsed["supports_music_generation"])
		require.Equal(t, tc.summary, parsed["pricing_summary"])

		limits, ok := parsed["music_limits"].(map[string]any)
		require.True(t, ok, "suno catalog model must include music_limits")
		require.Equal(t, float64(3000), limits["prompt_max_chars"])
		require.Equal(t, float64(5000), limits["lyrics_max_chars"])
		require.Equal(t, float64(1000), limits["style_max_chars"])
		require.Equal(t, float64(80), limits["title_max_chars"])
		require.Equal(t, float64(1000), limits["negative_tags_max_chars"])
		require.Equal(t, float64(10), limits["min_duration_seconds"])
		require.Equal(t, float64(360), limits["max_duration_seconds"])

		// 严禁下发 TTS / 配音专属字段
		for _, forbiddenKey := range []string{"voices", "scenarios", "supports_voice_design", "scenario_limits", "rules", "mode"} {
			_, exists := parsed[forbiddenKey]
			require.Falsef(t, exists, "suno catalog model must omit %q", forbiddenKey)
		}
	}

	// 2. Admin 端音频适配器与模型元数据校验
	adminCat := GetMediaAccountAdminCatalogByModality(MediaModalityAudio)
	require.Len(t, adminCat.AudioAdapters, 2)
	apimartItem, ok := GetAudioAdapterCatalogItem(AudioAdapterAPIMart)
	require.True(t, ok)
	require.Equal(t, "APIMart", apimartItem.Name)
	require.Equal(t, "https://api.apimart.ai", apimartItem.DefaultBaseURL)
	require.Equal(t, []string{AudioModelSunoV6, AudioModelSunoV61}, apimartItem.DefaultModels)

	// 3. 版本白名单校验（严禁 wild / mini / v5）
	ver, err := ResolveSunoUpstreamVersion(AudioModelSunoV6, "")
	require.NoError(t, err)
	require.Equal(t, "v6", ver)

	ver, err = ResolveSunoUpstreamVersion(AudioModelSunoV61, "ai-music")
	require.NoError(t, err)
	require.Equal(t, "v6.1", ver)

	for _, blocked := range []string{"v6-wild", "v6.1-wild", "v6-mini", "suno-v6-wild", "v5", "v5.5"} {
		_, err = ResolveSunoUpstreamVersion(AudioModelSunoV6, blocked)
		require.Errorf(t, err, "version %q must be rejected", blocked)
		_, ok := GetBuiltinAudioModelSpec(blocked)
		require.Falsef(t, ok, "model %q must not exist in builtin catalog", blocked)
	}
}

func TestSunoMusicRequestValidationAndNormalization(t *testing.T) {
	// 1. 灵感模式：必填 prompt <= 3000 字
	require.NoError(t, ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSunoV6,
		Input:    MediaTaskInput{Prompt: strings.Repeat("乐", 3000)},
		Params:   map[string]any{"custom": false, "instrumental": true},
	}, false))

	err := ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSunoV6,
		Input:    MediaTaskInput{Prompt: ""},
		Params:   map[string]any{"custom": false},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "prompt")

	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSunoV6,
		Input:    MediaTaskInput{Prompt: strings.Repeat("乐", 3001)},
		Params:   map[string]any{"custom": false},
	}, false)
	require.Error(t, err)

	// 2. 自定义歌曲模式：必填 style (兼容 tags 别名) + 必填歌词 prompt <= 5000 + vocal_gender 自动归一
	norm, err := ExtractAndValidateSunoMusicParams(map[string]any{
		"custom":        true,
		"instrumental":  false,
		"tags":          "indie folk, acoustic guitar",
		"title":         "夜航船",
		"negative_tags": "heavy metal",
		"vocal_gender":  "f",
		"duration":      180,
		"audio_format":  "M4A",
	}, "[Verse]\n风穿过港口", 0, 0, 0)
	require.NoError(t, err)
	require.True(t, norm.Custom)
	require.False(t, norm.Instrumental)
	require.Equal(t, "indie folk, acoustic guitar", norm.Style)
	require.Equal(t, "夜航船", norm.Title)
	require.Equal(t, "heavy metal", norm.NegativeTags)
	require.Equal(t, "Female", norm.VocalGender)
	require.Equal(t, 180, norm.Duration)
	require.Equal(t, "m4a", norm.AudioFormat)

	// 缺 style 必须报错
	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSunoV61,
		Input:    MediaTaskInput{Prompt: "[Verse]\n歌词内容"},
		Params:   map[string]any{"custom": true, "instrumental": false},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "style")

	// 缺歌词 prompt 必须报错
	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSunoV61,
		Input:    MediaTaskInput{Prompt: ""},
		Params:   map[string]any{"custom": true, "instrumental": false, "style": "city pop"},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "prompt")

	// 3. 自定义纯音乐模式（custom=true && instrumental=true）：允许空 prompt，也支持选填结构性 prompt（<=5000 字），要求 style 非空，忽略 vocal_gender
	normInst, err := ExtractAndValidateSunoMusicParams(map[string]any{
		"custom":       true,
		"instrumental": true,
		"style":        "ambient piano, rain",
		"title":        "雨夜独奏",
		"vocal_gender": "male",
		"duration":     90,
	}, "", 0, 0, 0)
	require.NoError(t, err)
	require.Empty(t, normInst.VocalGender, "instrumental mode must omit vocal_gender")

	structurePrompt := "[Intro - solo guzheng]\n[Build 1 - percussion enters]\n[Climax - full orchestra]\n[Outro - fade out]"
	require.NoError(t, ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSunoV61,
		Input:    MediaTaskInput{Prompt: structurePrompt},
		Params: map[string]any{
			"custom":        true,
			"instrumental":  true,
			"style":         "Chinese cinematic orchestral",
			"negative_tags": "vocals, singing, pop, EDM",
		},
	}, false))

	// 自定义纯音乐结构指令超过 5000 字符必须被拒绝
	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSunoV61,
		Input:    MediaTaskInput{Prompt: strings.Repeat("构", 5001)},
		Params: map[string]any{
			"custom":       true,
			"instrumental": true,
			"style":        "Chinese cinematic orchestral",
		},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "5000")

	// BuildUnifiedAudioJobSpec 必须完整保留自定义纯音乐结构性 prompt，空 prompt 则为空字符串
	specWithStructure, err := BuildUnifiedAudioJobSpec(context.Background(), nil, &MediaTaskRecord{
		TaskID: "med_inst_struct",
		Model:  AudioModelSunoV61,
		Input:  MediaTaskInput{Prompt: structurePrompt},
		Params: map[string]any{
			"custom":        true,
			"instrumental":  true,
			"style":         "Chinese cinematic orchestral",
			"negative_tags": "vocals, singing",
		},
	}, AudioModelSunoV61, false)
	require.NoError(t, err)
	require.True(t, specWithStructure.Custom)
	require.True(t, specWithStructure.Instrumental)
	require.Equal(t, structurePrompt, specWithStructure.Prompt)
	require.Equal(t, "vocals, singing", specWithStructure.NegativeTags)

	specEmptyPrompt, err := BuildUnifiedAudioJobSpec(context.Background(), nil, &MediaTaskRecord{
		TaskID: "med_inst_empty",
		Model:  AudioModelSunoV6,
		Input:  MediaTaskInput{Prompt: ""},
		Params: map[string]any{
			"custom":       true,
			"instrumental": true,
			"style":        "ambient piano",
		},
	}, AudioModelSunoV6, false)
	require.NoError(t, err)
	require.Empty(t, specEmptyPrompt.Prompt)

	// 4. 边界值校验：title > 80 / style > 1000 / lyrics > 5000 / duration < 10 or > 360 / 非法 vocal_gender
	for _, bad := range []struct {
		name   string
		prompt string
		params map[string]any
	}{
		{"title_too_long", "[Verse]\n词", map[string]any{"custom": true, "style": "pop", "title": strings.Repeat("标", 81)}},
		{"style_too_long", "[Verse]\n词", map[string]any{"custom": true, "style": strings.Repeat("a", 1001)}},
		{"lyrics_too_long", strings.Repeat("词", 5001), map[string]any{"custom": true, "style": "pop"}},
		{"neg_too_long", "[Verse]\n词", map[string]any{"custom": true, "style": "pop", "negative_tags": strings.Repeat("x", 1001)}},
		{"duration_too_short", "", map[string]any{"custom": true, "instrumental": true, "style": "lofi", "duration": 9}},
		{"duration_too_long", "", map[string]any{"custom": true, "instrumental": true, "style": "lofi", "duration": 361}},
		{"bad_vocal_gender", "lofi", map[string]any{"custom": false, "vocal_gender": "robot"}},
		{"bad_audio_format", "lofi", map[string]any{"custom": false, "audio_format": "ogg"}},
		{"forbidden_max_mode", "[Verse]\n词", map[string]any{"custom": true, "style": "pop", "max_mode": true}},
		{"forbidden_custom_model_id", "lofi", map[string]any{"custom": false, "custom_model_id": "uuid-123"}},
		{"forbidden_persona_id", "[Verse]\n词", map[string]any{"custom": true, "style": "pop", "persona_id": "persona-1"}},
		{"forbidden_auto_lyrics", "[Verse]\n词", map[string]any{"custom": true, "style": "pop", "auto_lyrics": true}},
	} {
		err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
			Modality: MediaModalityAudio,
			Model:    AudioModelSunoV6,
			Input:    MediaTaskInput{Prompt: bad.prompt},
			Params:   bad.params,
		}, false)
		require.Errorf(t, err, "case %s must fail validation", bad.name)
	}

	// 5. 拒绝任何参考图片/视频/音频
	for _, refInput := range []MediaTaskInput{
		{Prompt: "lofi", InputObjectKeys: []string{"transit/inputs/a.png"}},
		{Prompt: "lofi", AudiosKeys: []string{"transit/inputs/a.mp3"}},
		{Prompt: "lofi", VideosKeys: []string{"transit/inputs/a.mp4"}},
	} {
		err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
			Modality: MediaModalityAudio,
			Model:    AudioModelSunoV6,
			Input:    refInput,
			Params:   map[string]any{"custom": false},
		}, false)
		require.Error(t, err)
		require.Contains(t, err.Error(), "reference")
	}
}

func TestAPIMartAudioAdapter_Submit_Poll_Errors_And_ZeroCostProbe(t *testing.T) {
	var mu sync.Mutex
	var capturedPayloads []map[string]any
	var postCount atomic.Int32
	var pollStep atomic.Int32
	var forceSubmitStatus atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth == "Bearer invalid-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":401,"message":"身份验证失败","type":"authentication_error"}}`))
			return
		}
		if auth == "Bearer no-balance-key" {
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"error":{"code":402,"message":"账户余额不足","type":"payment_required"}}`))
			return
		}

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/music/generations":
			postCount.Add(1)
			if st := forceSubmitStatus.Load(); st > 0 {
				w.WriteHeader(int(st))
				_, _ = w.Write([]byte(`{"error":{"message":"upstream error"}}`))
				return
			}
			raw, _ := io.ReadAll(r.Body)
			var payload map[string]any
			_ = json.Unmarshal(raw, &payload)
			mu.Lock()
			capturedPayloads = append(capturedPayloads, payload)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200,"data":[{"status":"submitted","task_id":"task_apimart_001"}]}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v1/music/tasks/probe_auth_check":
			require.Equal(t, "zh", r.URL.Query().Get("language"))
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":404,"message":"task not found"}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v1/music/tasks/task_apimart_001":
			require.Equal(t, "zh", r.URL.Query().Get("language"))
			step := pollStep.Add(1)
			w.Header().Set("Content-Type", "application/json")
			switch step {
			case 1:
				_, _ = w.Write([]byte(`{"code":200,"data":{"id":"task_apimart_001","status":"unknown","progress":20}}`))
			case 2:
				w.WriteHeader(http.StatusTooManyRequests)
				w.Header().Set("Retry-After", "4")
				_, _ = w.Write([]byte(`{"error":{"code":429,"message":"rate limit"}}`))
			case 3:
				_, _ = w.Write([]byte(`{
					"code": 200,
					"data": {
						"id": "task_apimart_001",
						"status": "completed",
						"progress": 100,
						"result": {
							"music": [
								{
									"audio_id": "secret-upstream-id-1",
									"status": "complete",
									"title": "星河慢板",
									"lyrics": "[Verse]\n灯火渐暗",
									"tags": "lofi, piano",
									"display_tags": "Lo-Fi, Piano",
									"duration": 119.4,
									"audio_url": "https://cdn.example.invalid/track-1-no-ext",
									"image_url": "https://cdn.example.invalid/cover-1.jpg"
								},
								{
									"audio_id": "secret-upstream-id-2",
									"status": "complete",
									"title": "星河慢板 (Alt)",
									"lyrics": "[Verse]\n灯火渐暗",
									"tags": "lofi, ambient",
									"duration": 124.2,
									"audio_url": "https://cdn.example.invalid/track-2.wav"
								}
							]
						}
					}
				}`))
			default:
				_, _ = w.Write([]byte(`{"code":200,"data":{"id":"task_apimart_001","status":"failed","error":{"code":"content_policy","message":"触发内容限制"}}}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := NewAPIMartAudioAdapter(srv.Client())
	creds := VideoAccountCredentials{BaseURL: srv.URL, APIKey: "sk-valid"}

	// 1. 零扣费 TestConnection：绝不能调用 POST /v1/music/generations
	probeOK, err := adapter.TestConnection(context.Background(), creds)
	require.NoError(t, err)
	require.True(t, probeOK.OK)
	require.Equal(t, []string{AudioModelSunoV6, AudioModelSunoV61}, probeOK.DetectedModels)
	require.Equal(t, int32(0), postCount.Load(), "TestConnection must never submit paid POST")

	probe401, err := adapter.TestConnection(context.Background(), VideoAccountCredentials{BaseURL: srv.URL, APIKey: "invalid-key"})
	require.NoError(t, err)
	require.False(t, probe401.OK)
	require.Equal(t, http.StatusUnauthorized, probe401.HTTPStatus)

	probe402, err := adapter.TestConnection(context.Background(), VideoAccountCredentials{BaseURL: srv.URL, APIKey: "no-balance-key"})
	require.NoError(t, err)
	require.False(t, probe402.OK)
	require.Equal(t, http.StatusPaymentRequired, probe402.HTTPStatus)

	// 2. Submit 四种核心场景：灵感纯音乐 / 自定义纯音乐（空 prompt 省略）/ 自定义纯音乐（带结构指令 prompt 原样透传）/ 自定义歌词与风格词
	res1, err := adapter.Submit(context.Background(), creds, &UnifiedAudioJobSpec{
		LogicalModel: AudioModelSunoV6,
		IsMusic:      true,
		Custom:       false,
		Instrumental: true,
		Prompt:       "深夜城市雨声与温暖钢琴",
	})
	require.NoError(t, err)
	require.Equal(t, "task_apimart_001", res1.UpstreamTaskID)

	_, err = adapter.Submit(context.Background(), creds, &UnifiedAudioJobSpec{
		LogicalModel: AudioModelSunoV6,
		IsMusic:      true,
		Custom:       true,
		Instrumental: true,
		Style:        "cinematic strings, orchestral",
		Title:        "序章",
		Duration:     60,
	})
	require.NoError(t, err)

	structurePrompt := "[Intro - solo cello, slow tempo]\n[Build 1 - brass and taiko drums]\n[Climax - sweeping epic strings]\n[Outro - lingering piano]"
	_, err = adapter.Submit(context.Background(), creds, &UnifiedAudioJobSpec{
		LogicalModel: AudioModelSunoV61,
		IsMusic:      true,
		Custom:       true,
		Instrumental: true,
		Style:        "epic cinematic orchestral soundtrack",
		NegativeTags: "vocals, singing, lyrics, pop, EDM",
		Prompt:       structurePrompt,
		Title:        "苍穹序曲",
		Duration:     180,
	})
	require.NoError(t, err)

	_, err = adapter.Submit(context.Background(), creds, &UnifiedAudioJobSpec{
		LogicalModel: AudioModelSunoV61,
		IsMusic:      true,
		Custom:       true,
		Instrumental: false,
		Style:        "city pop, synthwave",
		Prompt:       "[Verse]\n夏夜霓虹闪烁",
		Title:        "盛夏电台",
		NegativeTags: "screaming",
		VocalGender:  "Female",
		Duration:     150,
	})
	require.NoError(t, err)

	mu.Lock()
	require.Len(t, capturedPayloads, 4)
	// Payload 1: 灵感纯音乐
	p1 := capturedPayloads[0]
	require.Equal(t, "ai-music", p1["model"])
	require.Equal(t, "v6", p1["version"])
	require.Equal(t, false, p1["custom"])
	require.Equal(t, true, p1["instrumental"])
	require.Equal(t, "深夜城市雨声与温暖钢琴", p1["prompt"])
	for _, omitted := range []string{"style", "tags", "title", "negative_tags", "duration", "vocal_gender", "max_mode", "custom_model_id", "persona_id", "auto_lyrics"} {
		_, exists := p1[omitted]
		require.Falsef(t, exists, "inspiration payload must omit %q", omitted)
	}
	// Payload 2: 自定义纯音乐（空 prompt 时必须省略 prompt 字段）
	p2 := capturedPayloads[1]
	require.Equal(t, "v6", p2["version"])
	require.Equal(t, true, p2["custom"])
	require.Equal(t, true, p2["instrumental"])
	require.Equal(t, "cinematic strings, orchestral", p2["style"])
	require.Equal(t, "序章", p2["title"])
	require.Equal(t, float64(60), p2["duration"])
	_, hasPrompt := p2["prompt"]
	require.False(t, hasPrompt, "custom instrumental mode with empty prompt must omit prompt")
	// Payload 3: 自定义纯音乐（带结构性 prompt 时必须原样透传给上游）
	p3Struct := capturedPayloads[2]
	require.Equal(t, "v6.1", p3Struct["version"])
	require.Equal(t, true, p3Struct["custom"])
	require.Equal(t, true, p3Struct["instrumental"])
	require.Equal(t, "epic cinematic orchestral soundtrack", p3Struct["style"])
	require.Equal(t, "vocals, singing, lyrics, pop, EDM", p3Struct["negative_tags"])
	require.Equal(t, structurePrompt, p3Struct["prompt"])
	require.Equal(t, "苍穹序曲", p3Struct["title"])
	require.Equal(t, float64(180), p3Struct["duration"])
	_, hasVocalGender := p3Struct["vocal_gender"]
	require.False(t, hasVocalGender, "instrumental mode must omit vocal_gender")
	// Payload 4: 自定义歌词与风格词（V6.1）
	p4 := capturedPayloads[3]
	require.Equal(t, "v6.1", p4["version"])
	require.Equal(t, true, p4["custom"])
	require.Equal(t, "city pop, synthwave", p4["style"])
	require.Equal(t, "[Verse]\n夏夜霓虹闪烁", p4["prompt"])
	require.Equal(t, "盛夏电台", p4["title"])
	require.Equal(t, "screaming", p4["negative_tags"])
	require.Equal(t, "Female", p4["vocal_gender"])
	require.Equal(t, float64(150), p4["duration"])
	_, hasTags := p4["tags"]
	require.False(t, hasTags, "upstream submit must use style, never tags")
	mu.Unlock()

	// 3. 错误分类与冷却策略（401 / 402 / 403 / 429 / 502 / 400）
	for _, tc := range []struct {
		status   int
		failover bool
		cooldown bool
		trans    bool
	}{
		{http.StatusUnauthorized, true, true, false},
		{http.StatusPaymentRequired, true, true, false},
		{http.StatusForbidden, true, true, false},
		{http.StatusTooManyRequests, true, true, true},
		{http.StatusBadGateway, true, true, true},
		{http.StatusBadRequest, false, false, false},
	} {
		forceSubmitStatus.Store(int32(tc.status))
		_, subErr := adapter.Submit(context.Background(), creds, &UnifiedAudioJobSpec{
			LogicalModel: AudioModelSunoV6,
			IsMusic:      true,
			Custom:       false,
			Prompt:       "test error classification",
		})
		require.Error(t, subErr)
		var upErr *UpstreamVideoError
		require.ErrorAs(t, subErr, &upErr)
		require.Equal(t, tc.failover, upErr.ShouldFailover, "status %d failover mismatch", tc.status)
		require.Equal(t, tc.cooldown, upErr.ShouldCooldown, "status %d cooldown mismatch", tc.status)
		require.Equal(t, tc.trans, upErr.Transient, "status %d transient mismatch", tc.status)
	}
	forceSubmitStatus.Store(0)

	// 4. Poll: unknown -> TransientRetry; 429 -> TransientRetry; completed -> 2 tracks; failed -> failed
	pUnknown, err := adapter.Poll(context.Background(), creds, "task_apimart_001", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusRunning, pUnknown.Status)
	require.True(t, pUnknown.TransientRetry)

	p429, err := adapter.Poll(context.Background(), creds, "task_apimart_001", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusRunning, p429.Status)
	require.True(t, p429.TransientRetry)

	pDone, err := adapter.Poll(context.Background(), creds, "task_apimart_001", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, pDone.Status)
	require.Equal(t, 100, pDone.Progress)
	require.Len(t, pDone.Outputs, 2)
	require.Equal(t, "星河慢板", pDone.Outputs[0].Title)
	require.Equal(t, "Lo-Fi, Piano", pDone.Outputs[0].Tags)
	require.Equal(t, "[Verse]\n灯火渐暗", pDone.Outputs[0].Lyrics)
	require.Equal(t, int64(119400), pDone.Outputs[0].DurationMS)
	require.Equal(t, "lofi, ambient", pDone.Outputs[1].Tags)
	require.Equal(t, AudioBillingModePerRequest, pDone.Usage.BillingMode)
	require.Equal(t, 2, pDone.Usage.AudioCount)

	pFail, err := adapter.Poll(context.Background(), creds, "task_apimart_001", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, pFail.Status)
	require.Equal(t, "content_policy", pFail.ErrorCode)
	require.Equal(t, "触发内容限制", pFail.ErrorMessage)
}

func TestAPIMartAudioEndToEnd_MultiTrackOSS_MimeMagic_Sanitization_And_PerRequestBilling(t *testing.T) {
	var cdnAuthHeaders []string
	var cdnMu sync.Mutex

	// 模拟第三方音频 CDN：返回不同容器格式（无后缀 .m4a + .wav），验证无 Authorization 且按魔数精准识别
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnMu.Lock()
		cdnAuthHeaders = append(cdnAuthHeaders, r.Header.Get("Authorization"))
		cdnMu.Unlock()
		switch r.URL.Path {
		case "/download/blob-a":
			// 刻意不给扩展名并只返回 application/octet-stream，考验 M4A ftyp 魔数识别
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(makeMinimalTestM4ABytes())
		case "/download/blob-b":
			w.Header().Set("Content-Type", "audio/x-wav")
			_, _ = w.Write(makeMinimalTestWAVBytes())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cdnSrv.Close()

	var pollCount atomic.Int32
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer sk-apimart-secret", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/v1/music/generations" {
			_, _ = w.Write([]byte(`{"code":200,"data":[{"status":"submitted","task_id":"apimart_e2e_1"}]}`))
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/music/tasks/apimart_e2e_1" {
			if pollCount.Add(1) == 1 {
				_, _ = w.Write([]byte(`{"code":200,"data":{"id":"apimart_e2e_1","status":"unknown","progress":50}}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"code": 200,
				"data": {
					"id": "apimart_e2e_1",
					"status": "completed",
					"progress": 100,
					"result": {
						"music": [
							{
								"audio_id": "internal-track-id-1",
								"title": "晨光微醺",
								"tags": "ambient, piano",
								"display_tags": "Ambient, Piano",
								"lyrics": "",
								"duration": 95.5,
								"audio_url": "` + cdnSrv.URL + `/download/blob-a",
								"image_url": "` + cdnSrv.URL + `/cover-secret.jpg"
							},
							{
								"audio_id": "internal-track-id-2",
								"title": "晨光微醺 II",
								"tags": "ambient, strings",
								"duration": 102.0,
								"audio_url": "` + cdnSrv.URL + `/download/blob-b"
							}
						]
					}
				}
			}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer apiSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetAudioAdapter(AudioAdapterAPIMart, NewAPIMartAudioAdapter(apiSrv.Client()))

	// 即使管理员尝试配置 forward_url，APIMart 账号也必须强制转存 OSS 避免泄露 72h 上游链接
	acc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "apimart-pool-1",
		Modality:          MediaModalityAudio,
		AdapterType:       AudioAdapterAPIMart,
		BaseURL:           apiSrv.URL,
		APIKey:            "sk-apimart-secret",
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
		Status:            MediaAccountStatusActive,
	})
	require.NoError(t, err)
	require.False(t, acc.ShouldForwardOutputURL(), "apimart must force OSS persistence")

	settingRepo := newSeedAudioMemSettingRepo()
	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, accSvc, nil, nil)

	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[7] = 100.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	mediaSvc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	mediaSvc.SetMediaAccountService(accSvc)
	mediaSvc.SetYingzoPricingService(pricingSvc)
	mediaSvc.SetHTTPClient(cdnSrv.Client())

	// 1. 目录聚合：返回 Suno V6 / V6.1，并带有按次价格摘要与 music_limits
	cat, err := mediaSvc.GetAppCatalog(context.Background())
	require.NoError(t, err)
	require.Len(t, cat.AudioModels, 2)
	require.Equal(t, AudioModelSunoV6, cat.AudioModels[0].ID)
	require.True(t, cat.AudioModels[0].SupportsMusicGeneration)
	require.Equal(t, "¥0.80/次", cat.AudioModels[0].PricingSummary)
	require.Equal(t, AudioModelSunoV61, cat.AudioModels[1].ID)
	require.Equal(t, "¥1.00/次", cat.AudioModels[1].PricingSummary)

	// 2. 建单：自定义纯音乐（空 prompt + tags 别名自动归一 style）
	created, err := mediaSvc.CreateTask(context.Background(), 7, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "", CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSunoV6,
		Input:    MediaTaskInput{Prompt: ""},
		Params: map[string]any{
			"custom":       true,
			"instrumental": true,
			"tags":         "ambient, piano",
			"title":        "晨光微醺",
		},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.80, created.EstimatedCost, 1e-6)
	require.InDelta(t, 0.80, created.HoldAmount, 1e-6)

	// 3. 提交任务
	taskRec, err := taskRepo.GetTaskByID(context.Background(), created.TaskID)
	require.NoError(t, err)
	handled, err := mediaSvc.submitAudioTaskViaAccountPool(context.Background(), taskRec)
	require.NoError(t, err)
	require.True(t, handled)
	require.Equal(t, MediaTaskStatusSubmitted, taskRec.Status)

	// 4. 首次轮询遇到 unknown -> 保持非终态保号退避
	require.NoError(t, mediaSvc.pollAudioTaskViaLockedAccount(context.Background(), taskRec))
	require.NotEqual(t, MediaTaskStatusFailed, taskRec.Status)
	require.NotEqual(t, MediaTaskStatusSucceeded, taskRec.Status)

	// 5. 第二次轮询完成 -> 多首音轨全部转存（分别为 .m4a 与 .wav）且按次结算 ¥0.80
	require.NoError(t, mediaSvc.pollAudioTaskViaLockedAccount(context.Background(), taskRec))
	require.Equal(t, MediaTaskStatusSucceeded, taskRec.Status)
	require.InDelta(t, 0.80, taskRec.ActualCost, 1e-6)
	require.Len(t, taskRec.Outputs, 2)
	require.Equal(t, "audio/mp4", taskRec.Outputs[0].MimeType)
	require.True(t, strings.HasSuffix(taskRec.Outputs[0].ObjectKey, ".m4a"))
	require.Equal(t, "晨光微醺", taskRec.Outputs[0].Title)
	require.Equal(t, "Ambient, Piano", taskRec.Outputs[0].Tags)
	require.Equal(t, "audio/wav", taskRec.Outputs[1].MimeType)
	require.True(t, strings.HasSuffix(taskRec.Outputs[1].ObjectKey, ".wav"))
	require.Equal(t, "晨光微醺 II", taskRec.Outputs[1].Title)

	// 确认 CDN 直链下载绝未附带 Authorization 头
	cdnMu.Lock()
	require.Len(t, cdnAuthHeaders, 2)
	require.Empty(t, cdnAuthHeaders[0])
	require.Empty(t, cdnAuthHeaders[1])
	cdnMu.Unlock()

	// 6. 验证对外脱敏视图（music.tracks 与 outputs 一一对应，且零上游敏感信息泄露）
	view := ToPublicMediaTaskView(taskRec)
	require.NotNil(t, view.Music)
	require.Len(t, view.Music.Tracks, 2)
	require.Equal(t, 0, view.Music.Tracks[0].Index)
	require.Equal(t, "晨光微醺", view.Music.Tracks[0].Title)
	require.Equal(t, "Ambient, Piano", view.Music.Tracks[0].Tags)
	require.Equal(t, int64(95500), view.Music.Tracks[0].DurationMS)
	require.Equal(t, 1, view.Music.Tracks[1].Index)
	require.Equal(t, "晨光微醺 II", view.Music.Tracks[1].Title)
	require.Equal(t, AudioBillingModePerRequest, view.Usage.BillingMode)
	require.Equal(t, 2, view.Usage.AudioCount)

	pubRaw, err := json.Marshal(view)
	require.NoError(t, err)
	pubText := strings.ToLower(string(pubRaw))
	for _, leaked := range []string{"apimart", "internal-track-id", "cover-secret", "sk-apimart-secret", strings.ToLower(cdnSrv.URL)} {
		require.NotContains(t, pubText, leaked, "public task view must not leak %q", leaked)
	}

	// 7. 错误文本脱敏验证
	sanitized := sanitizePublicErrorText("APIMart upstream error at https://api.apimart.ai", "audio generation failed")
	require.Equal(t, "audio generation failed", sanitized)
}

func TestYingzoPricing_SunoPerRequest_Backfill_TierInheritance_And_AdminView(t *testing.T) {
	ctx := context.Background()
	settingRepo := newSeedAudioMemSettingRepo()

	// 1. 写入存量配置（仅含管理员自定义的 seed-audio-1.5，不含 suno-v6 / suno-v6.1）
	legacyJSON := `{
		"version": 1,
		"currency": "CNY",
		"tiers": {
			"yingzo": {
				"llm": {"default_multiplier": 1, "model_multipliers": {}},
				"images": {},
				"videos": {},
				"audios": {
					"seed-audio-1.5": {"no_video": 0.06, "with_video": 0.14}
				}
			},
			"vip": {
				"llm": {"default_multiplier": 0.85, "model_multipliers": {}},
				"images": {},
				"videos": {},
				"audios": {
					"seed-audio-1.5": {"no_video": 0.05, "with_video": 0.11}
				}
			},
			"svip": {
				"llm": {"default_multiplier": 0.7, "model_multipliers": {}},
				"images": {},
				"videos": {},
				"audios": {}
			}
		}
	}`
	require.NoError(t, settingRepo.Set(ctx, yingzoPricingSettingKey, legacyJSON))

	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, nil, nil, nil)
	cfg := pricingSvc.GetConfig(ctx)

	// 既有 seed-audio-1.5 自定义价格绝不被覆盖
	require.InDelta(t, 0.06, cfg.Tiers[YingzoTierDefault].Audios[AudioModelSeedAudio15].NoVideo, 1e-6)
	require.InDelta(t, 0.14, cfg.Tiers[YingzoTierDefault].Audios[AudioModelSeedAudio15].WithVideo, 1e-6)
	// yingzo 默认档自动 backfill Suno V6 / V6.1
	require.NotNil(t, cfg.Tiers[YingzoTierDefault].Audios[AudioModelSunoV6].PricePerRequest)
	require.InDelta(t, 0.80, *cfg.Tiers[YingzoTierDefault].Audios[AudioModelSunoV6].PricePerRequest, 1e-6)
	require.NotNil(t, cfg.Tiers[YingzoTierDefault].Audios[AudioModelSunoV61].PricePerRequest)
	require.InDelta(t, 1.00, *cfg.Tiers[YingzoTierDefault].Audios[AudioModelSunoV61].PricePerRequest, 1e-6)

	// vip 档未配置 suno-v6 时自动继承 yingzo 档（0.80）
	vipQuote, vipUsage := pricingSvc.QuoteAudio(ctx, YingzoTierVIP, AudioModelSunoV6, "", 0, false, nil)
	require.InDelta(t, 0.80, vipQuote.EstimatedCost, 1e-6)
	require.Equal(t, AudioBillingModePerRequest, vipUsage.BillingMode)
	require.Equal(t, "¥0.80/次", pricingSvc.BuildAudioPricingSummary(ctx, YingzoTierVIP, AudioModelSunoV6))
	require.Equal(t, "¥1.00/次", pricingSvc.BuildAudioPricingSummary(ctx, YingzoTierVIP, AudioModelSunoV61))

	// 修改 yingzo 档为 0.90、svip 档显式设为 0.60，检验继承与覆盖
	cfg.Tiers[YingzoTierDefault].Audios[AudioModelSunoV6] = YingzoAudioModelPricing{PricePerRequest: yingzoFloat64Ptr(0.90)}
	cfg.Tiers[YingzoTierSVIP].Audios[AudioModelSunoV6] = YingzoAudioModelPricing{PricePerRequest: yingzoFloat64Ptr(0.60)}
	_, err := pricingSvc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)

	vipQuoteAfter, _ := pricingSvc.QuoteAudio(ctx, YingzoTierVIP, AudioModelSunoV6, "", 0, false, nil)
	require.InDelta(t, 0.90, vipQuoteAfter.EstimatedCost, 1e-6, "vip missing suno-v6 must inherit updated yingzo tier")

	svipCost, svipUsage := pricingSvc.SettleAudioActualCost(ctx, YingzoTierSVIP, AudioModelSunoV6, false, 180.5, &MediaTaskUsage{AudioCount: 2}, 10)
	require.InDelta(t, 0.60, svipCost, 1e-6)
	require.Equal(t, AudioBillingModePerRequest, svipUsage.BillingMode)
	require.Equal(t, 2, svipUsage.AudioCount)

	// 校验非法负数 price_per_request 被拒绝
	badCfg := pricingSvc.GetConfig(ctx)
	badCfg.Tiers[YingzoTierDefault].Audios[AudioModelSunoV6] = YingzoAudioModelPricing{PricePerRequest: yingzoFloat64Ptr(-0.1)}
	_, err = pricingSvc.UpdateConfig(ctx, badCfg)
	require.Error(t, err)

	// 校验 Admin 定价响应包含 billing_mode 与 supports_music_generation
	adminView, err := pricingSvc.GetAdminCatalogAndConfig(ctx)
	require.NoError(t, err)
	byID := make(map[string]YingzoAdminAudioModelItem, len(adminView.AudioModels))
	for _, item := range adminView.AudioModels {
		byID[item.ID] = item
	}
	require.Equal(t, AudioBillingModePerSecond, byID[AudioModelSeedAudio15].BillingMode)
	require.False(t, byID[AudioModelSeedAudio15].SupportsMusicGeneration)
	require.Equal(t, AudioBillingModePerRequest, byID[AudioModelSunoV6].BillingMode)
	require.True(t, byID[AudioModelSunoV6].SupportsMusicGeneration)
	require.Equal(t, AudioBillingModePerRequest, byID[AudioModelSunoV61].BillingMode)
	require.True(t, byID[AudioModelSunoV61].SupportsMusicGeneration)
	_ = time.Second
}
