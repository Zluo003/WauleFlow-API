//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type seedAudioMemSettingRepo struct {
	mu   sync.Mutex
	data map[string]string
}

func newSeedAudioMemSettingRepo() *seedAudioMemSettingRepo {
	return &seedAudioMemSettingRepo{data: map[string]string{}}
}

func (r *seedAudioMemSettingRepo) Get(_ context.Context, key string) (*Setting, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.data[key]
	if !ok {
		return nil, ErrSettingNotFound
	}
	return &Setting{Key: key, Value: v}, nil
}

func (r *seedAudioMemSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.data[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}

func (r *seedAudioMemSettingRepo) Set(_ context.Context, key, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.data[key] = value
	return nil
}

func (r *seedAudioMemSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.data[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (r *seedAudioMemSettingRepo) SetMultiple(_ context.Context, settings map[string]string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, v := range settings {
		r.data[k] = v
	}
	return nil
}

func (r *seedAudioMemSettingRepo) GetAll(_ context.Context) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]string, len(r.data))
	for k, v := range r.data {
		out[k] = v
	}
	return out, nil
}

func (r *seedAudioMemSettingRepo) Delete(_ context.Context, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.data, key)
	return nil
}

func makeMinimalTestWAVBytes() []byte {
	// 最小合法 RIFF/WAVE 文件头 + 静音 PCM 数据
	return []byte{
		'R', 'I', 'F', 'F', 0x2c, 0x00, 0x00, 0x00,
		'W', 'A', 'V', 'E', 'f', 'm', 't', ' ',
		0x10, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00,
		0x40, 0x1f, 0x00, 0x00, 0x80, 0x3e, 0x00, 0x00,
		0x02, 0x00, 0x10, 0x00, 'd', 'a', 't', 'a',
		0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
	}
}

func makeMinimalTestMP3Bytes() []byte {
	// ID3v2 帧头 + MP3 帧同步字节
	return []byte{'I', 'D', '3', 0x03, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xff, 0xfb, 0x90, 0x00, 0x00, 0x00}
}

func TestSeedAudio15CatalogAnd143Voices(t *testing.T) {
	voices := ListSeedAudio15Voices()
	require.Len(t, voices, 143, "Seed Audio 1.5 must contain all 143 official voices")

	digitRe := regexp.MustCompile(`^[0-9]+$`)
	seenIDs := make(map[string]struct{}, len(voices))
	styleCounts := map[string]int{}
	nameCounts := map[string]int{}

	for idx, v := range voices {
		require.NotEmpty(t, strings.TrimSpace(v.Title), "voice[%d] title empty", idx)
		require.True(t, digitRe.MatchString(v.Voice), "voice[%d] (%s) id %q must be digits only", idx, v.Title, v.Voice)
		require.NotContains(t, seenIDs, v.Voice, "duplicate voice_id %s", v.Voice)
		seenIDs[v.Voice] = struct{}{}
		require.True(t, IsValidSeedAudio15VoiceID(v.Voice))

		// 文档中用 "—" 占位的字段必须省略（为空字符串），严禁把 "—" 输出到下游目录
		require.NotEqual(t, "—", v.Gender)
		require.NotEqual(t, "—", v.Age)
		require.NotEqual(t, "—", v.Language)
		require.NotEqual(t, "—", v.Style)

		styleCounts[v.Style]++
		nameCounts[v.Title]++
	}

	// 核验首尾音色、无风格音色数量与同名多风格音色
	require.Equal(t, "动漫海绵", voices[0].Title)
	require.Equal(t, "6954271730848240136", voices[0].Voice)
	require.Equal(t, "天真妹妹", voices[len(voices)-1].Title)
	require.Equal(t, "7597003244434362926", voices[len(voices)-1].Voice)

	require.Equal(t, 75, styleCounts["多情感"])
	require.Equal(t, 22, styleCounts["情景演绎"])
	require.Equal(t, 12, styleCounts["适合旁白"])
	require.Equal(t, 6, styleCounts["广告口播"])
	require.Equal(t, 13, styleCounts["知名 IP"])
	require.Equal(t, 15, styleCounts[""]) // 前 14 个经典音色 + 7612991940254449718(优雅女士) 共 15 个无风格
	require.Equal(t, 3, nameCounts["猴哥"])
	require.Equal(t, 3, nameCounts["黛玉"])
	require.Equal(t, 2, nameCounts["华妃"])
	require.Equal(t, 2, nameCounts["皇上"])
	require.Equal(t, 2, nameCounts["天津小哥"])

	// 若本机存在官方文档文件，则逐行交叉比对文档第五节全部 143 条音色（零错位、零错 ID）
	if rawDoc, err := os.ReadFile("/Users/zluo/Downloads/api-document-seed-audio-1.5.md"); err == nil {
		docVoices := make([]CatalogAudioVoice, 0, 143)
		for _, line := range strings.Split(string(rawDoc), "\n") {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "|") || !strings.HasSuffix(trimmed, "|") {
				continue
			}
			parts := strings.Split(trimmed, "|")
			if len(parts) < 8 {
				continue
			}
			name := strings.TrimSpace(parts[1])
			voiceID := strings.Trim(strings.TrimSpace(parts[2]), "`")
			if !digitRe.MatchString(voiceID) {
				continue
			}
			cleanCell := func(raw string) string {
				s := strings.TrimSpace(raw)
				if s == "—" || s == "-" {
					return ""
				}
				return s
			}
			docVoices = append(docVoices, CatalogAudioVoice{
				Title:    name,
				Voice:    voiceID,
				Gender:   cleanCell(parts[3]),
				Age:      cleanCell(parts[4]),
				Language: cleanCell(parts[5]),
				Style:    cleanCell(parts[6]),
			})
		}
		require.Len(t, docVoices, 143, "doc voice table should parse 143 rows")
		require.Equal(t, docVoices, voices, "catalog voices must match official document 1:1")
	}

	// 验证内置模型元数据、别名查找与下游脱敏 CatalogMediaModel 契约
	spec, ok := GetBuiltinAudioModelSpec("seed-audio-1.5")
	require.True(t, ok)
	aliasSpec, ok := GetBuiltinAudioModelSpec("seed-audio-1-5")
	require.True(t, ok)
	require.Equal(t, spec.ID, aliasSpec.ID)

	catModel := spec.BuildCatalogMediaModel()
	require.Equal(t, AudioModelSeedAudio15, catModel.ID)
	require.Equal(t, "Seed Audio 1.5", catModel.Label)
	require.Equal(t, MediaModalityAudio, catModel.Modality)
	require.True(t, catModel.SupportsPrice)
	require.True(t, catModel.SupportsVoiceDesign)
	require.Equal(t, []string{AudioScenarioTextReading, AudioScenarioOmniDubbing}, catModel.Scenarios)
	require.Equal(t, []any{AudioScenarioTextReading, AudioScenarioOmniDubbing}, catModel.Mode)
	require.Len(t, catModel.Voices, 143)
	require.Contains(t, catModel.ScenarioLimits, AudioScenarioTextReading)
	require.Contains(t, catModel.ScenarioLimits, AudioScenarioOmniDubbing)
	require.Equal(t, 300, catModel.ScenarioLimits[AudioScenarioTextReading].MaxPromptLength)
	require.True(t, catModel.ScenarioLimits[AudioScenarioTextReading].VoiceRequired)
	require.Equal(t, 10000, catModel.ScenarioLimits[AudioScenarioOmniDubbing].MaxPromptLength)
	require.False(t, catModel.ScenarioLimits[AudioScenarioOmniDubbing].VoiceRequired)
	require.Equal(t, 1, catModel.ScenarioLimits[AudioScenarioOmniDubbing].MaxImages)
	require.Equal(t, 6, catModel.ScenarioLimits[AudioScenarioOmniDubbing].MaxAudios)
	require.Equal(t, 1, catModel.ScenarioLimits[AudioScenarioOmniDubbing].MaxVideos)
	require.True(t, catModel.ScenarioLimits[AudioScenarioOmniDubbing].ImageExclusiveWithAudioVideo)

	// 验证 Admin 端音频目录结构（包含 MaiToken + APIMart 与 Seed Audio 1.5 + Suno V6/V6.1）
	adminCat := GetMediaAccountAdminCatalogByModality(MediaModalityAudio)
	topAdapters, ok := adminCat.Adapters.([]AudioAdapterCatalogItem)
	require.True(t, ok)
	require.Len(t, topAdapters, 2)
	require.Equal(t, VideoAdapterMaiToken, topAdapters[0].Type)
	require.Equal(t, AudioAdapterAPIMart, topAdapters[1].Type)
	topModels, ok := adminCat.Models.([]AudioAdminModelCatalogItem)
	require.True(t, ok)
	require.Len(t, topModels, 3)
	require.Equal(t, AudioModelSeedAudio15, topModels[0].ID)
	require.Equal(t, 143, topModels[0].VoiceCount)
	require.True(t, topModels[0].SupportsVoiceDesign)
	require.Equal(t, AudioModelSunoV6, topModels[1].ID)
	require.Equal(t, AudioModelSunoV61, topModels[2].ID)
	require.Len(t, adminCat.AudioAdapters, 2)
	require.Len(t, adminCat.AudioModels, 3)
}

func TestSeedAudio15ScenarioValidationAndJobSpec(t *testing.T) {
	// 1. text-reading 正常通过（含精确 300 汉字边界）
	err := ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: strings.Repeat("音", 300)},
		Params:   map[string]any{"scenario": AudioScenarioTextReading, "voice_id": "7595864865109971499"},
	}, false)
	require.NoError(t, err)

	// 兼容 params.other.scenario 与 params.other.voice
	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "你好世界"},
		Params:   map[string]any{"other": map[string]any{"scenario": "text-reading", "voice": "7595864865109971499"}},
	}, false)
	require.NoError(t, err)

	// 2. text-reading 缺 voice_id 必须拒绝
	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "缺少音色"},
		Params:   map[string]any{"scenario": AudioScenarioTextReading},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "voice_id is required")

	// 3. text-reading 超 300 字符（301 字）必须拒绝
	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: strings.Repeat("字", 301)},
		Params:   map[string]any{"scenario": AudioScenarioTextReading, "voice_id": "7595864865109971499"},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "300")

	// 4. text-reading 禁止传 image / audio / video 任意参考素材
	for name, inp := range map[string]MediaTaskInput{
		"input_object_keys": {Prompt: "朗读", InputObjectKeys: []string{"transit/inputs/a.png"}},
		"images_keys":       {Prompt: "朗读", ImagesKeys: []string{"transit/inputs/a.png"}},
		"audios_keys":       {Prompt: "朗读", AudiosKeys: []string{"transit/inputs/a.mp3"}},
		"videos_keys":       {Prompt: "朗读", VideosKeys: []string{"transit/inputs/a.mp4"}},
	} {
		err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
			Modality: MediaModalityAudio,
			Model:    AudioModelSeedAudio15,
			Input:    inp,
			Params:   map[string]any{"scenario": AudioScenarioTextReading, "voice_id": "7595864865109971499"},
		}, false)
		require.Error(t, err, "text-reading must reject %s", name)
		require.Contains(t, err.Error(), "does not support")
	}

	// 5. omni-dubbing：音色设计（无 voice_id）、10000 字符边界、6 音频 + 1 视频共存、1 图片独立均通过
	require.NoError(t, ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: strings.Repeat("配", 10000)},
		Params:   map[string]any{"scenario": AudioScenarioOmniDubbing},
	}, false))

	require.NoError(t, ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input: MediaTaskInput{
			Prompt: "结合参考视频与多条参考音频完成角色对话配音",
			AudiosKeys: []string{
				"transit/inputs/a1.mp3", "transit/inputs/a2.mp3", "transit/inputs/a3.mp3",
				"transit/inputs/a4.mp3", "transit/inputs/a5.mp3", "transit/inputs/a6.mp3",
			},
			VideosKeys: []string{"transit/inputs/v1.mp4"},
		},
		Params: map[string]any{"scenario": AudioScenarioOmniDubbing},
	}, false))

	require.NoError(t, ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input: MediaTaskInput{
			Prompt:          "根据画面氛围生成旁白",
			InputObjectKeys: []string{"transit/inputs/scene.png"},
		},
		Params: map[string]any{"scenario": AudioScenarioOmniDubbing},
	}, false))

	// 6. omni-dubbing 越界与互斥拦截
	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: strings.Repeat("配", 10001)},
		Params:   map[string]any{"scenario": AudioScenarioOmniDubbing},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "10000")

	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input: MediaTaskInput{
			Prompt:          "2张图超限",
			InputObjectKeys: []string{"transit/inputs/1.png", "transit/inputs/2.png"},
		},
		Params: map[string]any{"scenario": AudioScenarioOmniDubbing},
	}, false)
	require.Error(t, err)

	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input: MediaTaskInput{
			Prompt: "7条音频超限",
			AudiosKeys: []string{
				"transit/inputs/1.mp3", "transit/inputs/2.mp3", "transit/inputs/3.mp3",
				"transit/inputs/4.mp3", "transit/inputs/5.mp3", "transit/inputs/6.mp3", "transit/inputs/7.mp3",
			},
		},
		Params: map[string]any{"scenario": AudioScenarioOmniDubbing},
	}, false)
	require.Error(t, err)

	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input: MediaTaskInput{
			Prompt:     "2条视频超限",
			VideosKeys: []string{"transit/inputs/1.mp4", "transit/inputs/2.mp4"},
		},
		Params: map[string]any{"scenario": AudioScenarioOmniDubbing},
	}, false)
	require.Error(t, err)

	// image_urls 与 audio_urls / video_urls 互斥
	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input: MediaTaskInput{
			Prompt:          "图音互斥",
			InputObjectKeys: []string{"transit/inputs/1.png"},
			AudiosKeys:      []string{"transit/inputs/1.mp3"},
		},
		Params: map[string]any{"scenario": AudioScenarioOmniDubbing},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "cannot be combined")

	err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input: MediaTaskInput{
			Prompt:     "图视互斥",
			ImagesKeys: []string{"transit/inputs/1.png"},
			VideosKeys: []string{"transit/inputs/1.mp4"},
		},
		Params: map[string]any{"scenario": AudioScenarioOmniDubbing},
	}, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "cannot be combined")

	// 7. 非法 scenario、空 prompt、asset:// 与内网 SSRF 均拦截
	require.Error(t, ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "hello"},
		Params:   map[string]any{"scenario": "unknown-mode"},
	}, false))

	require.Error(t, ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "   "},
		Params:   map[string]any{"scenario": AudioScenarioOmniDubbing},
	}, false))

	for _, badRef := range []string{
		"asset://local/audio.mp3",
		"data:audio/mpeg;base64,SUQz",
		"http://127.0.0.1:8080/secret.mp4",
	} {
		err = ValidateUnifiedAudioRequest(CreateMediaTaskRequest{
			Modality: MediaModalityAudio,
			Model:    AudioModelSeedAudio15,
			Input:    MediaTaskInput{Prompt: "ssrf", VideosKeys: []string{badRef}},
			Params:   map[string]any{"scenario": AudioScenarioOmniDubbing},
		}, false)
		require.Error(t, err, "bad ref %s must be rejected", badRef)
	}
}

func TestMaiTokenAudioAdapter_SubmitPollDownloadAndResponseShapes(t *testing.T) {
	wavBytes := makeMinimalTestWAVBytes()
	mp3Bytes := makeMinimalTestMP3Bytes()

	var cdnAuthHeaders []string
	var cdnMu sync.Mutex
	var serveHTML atomic.Bool
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnMu.Lock()
		cdnAuthHeaders = append(cdnAuthHeaders, r.Header.Get("Authorization"))
		cdnMu.Unlock()
		if serveHTML.Load() {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body>forbidden</body></html>"))
			return
		}
		if strings.HasSuffix(r.URL.Path, ".wav") {
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(wavBytes)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(mp3Bytes)
	}))
	defer cdnSrv.Close()

	var capturedBodies []map[string]any
	var capturedAuths []string
	var capturedIdemKeys []string
	var bodyMu sync.Mutex
	var pollStep atomic.Int32
	var probeStatus atomic.Int32
	probeStatus.Store(http.StatusNotFound)

	maiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/audio/generations":
			raw, _ := io.ReadAll(r.Body)
			var payload map[string]any
			require.NoError(t, json.Unmarshal(raw, &payload))
			bodyMu.Lock()
			capturedBodies = append(capturedBodies, payload)
			capturedAuths = append(capturedAuths, r.Header.Get("Authorization"))
			capturedIdemKeys = append(capturedIdemKeys, r.Header.Get("Idempotency-Key"))
			n := len(capturedBodies)
			bodyMu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			if n == 1 {
				// 文档官方数组形态：{"code":200,"data":[{"status":"pending","task_id":"..."}]}
				_, _ = w.Write([]byte(`{"code":200,"data":[{"status":"pending","task_id":"mt_aud_arr_001"}]}`))
				return
			}
			// 兼容对象形态：{"code":200,"data":{"status":"pending","task_id":"..."}}
			_, _ = w.Write([]byte(`{"code":200,"data":{"status":"pending","task_id":"mt_aud_obj_002"}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v1/audio/tasks/mt_aud_arr_001":
			step := pollStep.Add(1)
			w.Header().Set("Content-Type", "application/json")
			switch step {
			case 1:
				_, _ = w.Write([]byte(`{"code":200,"data":{"task_id":"mt_aud_arr_001","status":"pending","progress":0}}`))
			case 2:
				_, _ = w.Write([]byte(`{"code":200,"data":{"task_id":"mt_aud_arr_001","status":"processing","progress":95}}`))
			case 3:
				w.Header().Set("Retry-After", "6")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
			case 4:
				_, _ = w.Write([]byte(`{
					"code": 200,
					"data": {
						"task_id": "mt_aud_arr_001",
						"status": "completed",
						"progress": 100,
						"result": {
							"audios": [
								{"url": "` + cdnSrv.URL + `/out_01.wav", "duration": 13.06}
							]
						},
						"usage": {
							"output_audio_duration": 13.06,
							"billing_seconds": 14,
							"seconds": 14
						}
					}
				}`))
			default:
				_, _ = w.Write([]byte(`{"code":200,"data":{"task_id":"mt_aud_arr_001","status":"failed","error":{"code":"MODERATION","message":"blocked"}}}`))
			}

		case r.Method == http.MethodGet && r.URL.Path == "/v1/audio/tasks/mt_aud_arr_001/content":
			require.Equal(t, "Bearer sk-maitoken-aud", r.Header.Get("Authorization"))
			http.Redirect(w, r, cdnSrv.URL+"/fallback.wav", http.StatusFound)

		case r.Method == http.MethodGet && r.URL.Path == "/v1/audio/tasks/probe_auth_check":
			w.WriteHeader(int(probeStatus.Load()))
			_, _ = w.Write([]byte(`{"error":{"message":"not found"}}`))

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer maiSrv.Close()

	adapter := NewMaiTokenAudioAdapter(maiSrv.Client())
	creds := VideoAccountCredentials{
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     maiSrv.URL + "/v1",
		APIKey:      "sk-maitoken-aud",
	}

	// 1. text-reading 提交：兼容数组 data 响应，仅传 model/scenario/prompt/voice_id
	res1, err := adapter.Submit(context.Background(), creds, &UnifiedAudioJobSpec{
		LogicalModel:   AudioModelSeedAudio15,
		UpstreamModel:  AudioModelSeedAudio15,
		Scenario:       AudioScenarioTextReading,
		Prompt:         "今天天气真好，适合去公园散步。",
		VoiceID:        "7595864865109971499",
		IdempotencyKey: "idem-aud-1",
	})
	require.NoError(t, err)
	require.Equal(t, "mt_aud_arr_001", res1.UpstreamTaskID)

	// 2. omni-dubbing 音色设计 + 参考音频与视频提交：兼容对象 data 响应，不传空 voice_id
	res2, err := adapter.Submit(context.Background(), creds, &UnifiedAudioJobSpec{
		LogicalModel:   AudioModelSeedAudio15,
		UpstreamModel:  AudioModelSeedAudio15,
		Scenario:       AudioScenarioOmniDubbing,
		Prompt:         "沉稳磁性的中年男声，配合雨夜街道的画面低声诉说往事。",
		AudioURLs:      []string{"https://oss.example.com/a1.mp3"},
		VideoURLs:      []string{"https://oss.example.com/v1.mp4"},
		IdempotencyKey: "idem-aud-2",
	})
	require.NoError(t, err)
	require.Equal(t, "mt_aud_obj_002", res2.UpstreamTaskID)

	bodyMu.Lock()
	require.Len(t, capturedBodies, 2)
	require.Equal(t, "Bearer sk-maitoken-aud", capturedAuths[0])
	require.Equal(t, "idem-aud-1", capturedIdemKeys[0])
	require.Equal(t, "seed-audio-1.5", capturedBodies[0]["model"])
	require.Equal(t, "text-reading", capturedBodies[0]["scenario"])
	require.Equal(t, "7595864865109971499", capturedBodies[0]["voice_id"])
	_, hasImg := capturedBodies[0]["image_urls"]
	_, hasAud := capturedBodies[0]["audio_urls"]
	_, hasVid := capturedBodies[0]["video_urls"]
	require.False(t, hasImg)
	require.False(t, hasAud)
	require.False(t, hasVid)

	require.Equal(t, "omni-dubbing", capturedBodies[1]["scenario"])
	_, hasVoice2 := capturedBodies[1]["voice_id"]
	require.False(t, hasVoice2, "omni-dubbing voice design without voice_id must omit voice_id")
	require.Equal(t, []any{"https://oss.example.com/a1.mp3"}, capturedBodies[1]["audio_urls"])
	require.Equal(t, []any{"https://oss.example.com/v1.mp4"}, capturedBodies[1]["video_urls"])
	bodyMu.Unlock()

	// 3. 轮询全状态机：pending -> processing(95) -> 429 transient -> completed(13.06s/14s) -> failed
	p1, err := adapter.Poll(context.Background(), creds, "mt_aud_arr_001", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusQueued, p1.Status)

	p2, err := adapter.Poll(context.Background(), creds, "mt_aud_arr_001", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusRunning, p2.Status)
	require.Equal(t, 95, p2.Progress)

	p3, err := adapter.Poll(context.Background(), creds, "mt_aud_arr_001", nil)
	require.NoError(t, err)
	require.True(t, p3.TransientRetry)
	require.Equal(t, 6, p3.RetryAfterSeconds)

	p4, err := adapter.Poll(context.Background(), creds, "mt_aud_arr_001", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, p4.Status)
	require.Equal(t, 100, p4.Progress)
	require.Equal(t, 14, p4.ActualDuration)
	require.Len(t, p4.Outputs, 1)
	require.Equal(t, cdnSrv.URL+"/out_01.wav", p4.Outputs[0].SourceURL)
	require.Equal(t, int64(13060), p4.Outputs[0].DurationMS)
	require.NotNil(t, p4.Usage)
	require.InDelta(t, 13.06, p4.Usage.OutputAudioDuration, 1e-6)
	require.Equal(t, 14, p4.Usage.BillingSeconds)

	p5, err := adapter.Poll(context.Background(), creds, "mt_aud_arr_001", nil)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, p5.Status)
	require.Equal(t, "MODERATION", p5.ErrorCode)
	require.Equal(t, "blocked", p5.ErrorMessage)

	// 4. DownloadContent 跨域 302 剥离 Authorization + WAV 魔数识别 + HTML 拦截
	rawWAV, mime, err := adapter.DownloadContent(context.Background(), creds, "mt_aud_arr_001")
	require.NoError(t, err)
	require.Equal(t, "audio/wav", mime)
	require.Equal(t, wavBytes, rawWAV)
	cdnMu.Lock()
	require.NotEmpty(t, cdnAuthHeaders)
	require.Empty(t, cdnAuthHeaders[len(cdnAuthHeaders)-1], "cross-origin 302 MUST strip Authorization")
	cdnMu.Unlock()

	serveHTML.Store(true)
	_, _, err = adapter.DownloadContent(context.Background(), creds, "mt_aud_arr_001")
	require.Error(t, err)
	require.Contains(t, err.Error(), "not an audio binary")
	serveHTML.Store(false)

	// 5. 免扣费连通性探测：404 判通，401 判失败
	okRes, err := adapter.TestConnection(context.Background(), creds)
	require.NoError(t, err)
	require.True(t, okRes.OK)
	require.Equal(t, []string{AudioModelSeedAudio15}, okRes.DetectedModels)

	probeStatus.Store(http.StatusUnauthorized)
	badRes, err := adapter.TestConnection(context.Background(), creds)
	require.NoError(t, err)
	require.False(t, badRes.OK)
}

func TestSeedAudio15EndToEnd_Quote_OverRefund_UnderCharge_FailRefund_CancelRefund_AndFailover(t *testing.T) {
	wavBytes := makeMinimalTestWAVBytes()

	var cdnAuthHeaders []string
	var cdnMu sync.Mutex
	var cdnMode atomic.Int32 // 0=ok, 1=404(trigger /content fallback), 2=502(transient)
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnMu.Lock()
		cdnAuthHeaders = append(cdnAuthHeaders, r.Header.Get("Authorization"))
		cdnMu.Unlock()
		switch cdnMode.Load() {
		case 1:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"missing"}`))
			return
		case 2:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("bad gateway"))
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(wavBytes)
	}))
	defer cdnSrv.Close()

	// P1 账号：提交时始终返回 429，用于验证多账号自动 Failover + 冷却
	var p1SubmitCount atomic.Int32
	p1Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/audio/generations" {
			p1SubmitCount.Add(1)
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"primary rate limited"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer p1Srv.Close()

	// P2 账号：正常接单，根据 prompt 区分多退、少补、失败、降级 /content 四个分支
	var p2SubmitCount atomic.Int32
	var p2PollCountByTask sync.Map
	var capturedVideoRefURL string
	var p2ContentAllow atomic.Bool
	p2ContentAllow.Store(true)

	p2Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/audio/generations":
			p2SubmitCount.Add(1)
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			prompt := videoAsString(body["prompt"])
			if vids, ok := body["video_urls"].([]any); ok && len(vids) > 0 {
				capturedVideoRefURL = videoAsString(vids[0])
			}
			taskID := "up_over_refund"
			switch {
			case strings.Contains(prompt, "UNDER_CHARGE"):
				taskID = "up_under_charge"
			case strings.Contains(prompt, "FAIL_CASE"):
				taskID = "up_fail_case"
			case strings.Contains(prompt, "FALLBACK_CONTENT"):
				taskID = "up_fallback_content"
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200,"data":[{"status":"pending","task_id":"` + taskID + `"}]}`))

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/audio/tasks/") && strings.HasSuffix(r.URL.Path, "/content"):
			if !p2ContentAllow.Load() {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			require.Equal(t, "Bearer sk-aud-p2", r.Header.Get("Authorization"))
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(wavBytes)

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/audio/tasks/"):
			upID := strings.TrimPrefix(r.URL.Path, "/v1/audio/tasks/")
			val, _ := p2PollCountByTask.LoadOrStore(upID, &atomic.Int32{})
			cnt := val.(*atomic.Int32).Add(1)
			w.Header().Set("Content-Type", "application/json")

			switch upID {
			case "up_over_refund":
				if cnt == 1 {
					// 第 1 次轮询遇 429 -> 必须保号退避，绝不重提 POST
					w.Header().Set("Retry-After", "5")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"error":{"message":"poll rate limited"}}`))
					return
				}
				// 实际输出 13.06 秒 -> 按向上取整 14 秒计费
				_, _ = w.Write([]byte(`{
					"code": 200,
					"data": {
						"task_id": "up_over_refund",
						"status": "completed",
						"progress": 100,
						"result": {"audios": [{"url": "` + cdnSrv.URL + `/over.wav", "duration": 13.06}]},
						"usage": {"output_audio_duration": 13.06}
					}
				}`))
			case "up_under_charge":
				// 实际输出 9.2 秒 -> 按向上取整 10 秒计费（大于预估 5 秒，触发少补）
				_, _ = w.Write([]byte(`{
					"code": 200,
					"data": {
						"task_id": "up_under_charge",
						"status": "completed",
						"progress": 100,
						"result": {"audios": [{"url": "` + cdnSrv.URL + `/under.wav", "duration": 9.2}]},
						"usage": {"output_audio_duration": 9.2, "billing_seconds": 10}
					}
				}`))
			case "up_fail_case":
				_, _ = w.Write([]byte(`{
					"code": 200,
					"data": {
						"task_id": "up_fail_case",
						"status": "failed",
						"error": {"code": "AUDIO_ERROR", "message": "upstream internal fault"}
					}
				}`))
			case "up_fallback_content":
				_, _ = w.Write([]byte(`{
					"code": 200,
					"data": {
						"task_id": "up_fallback_content",
						"status": "completed",
						"progress": 100,
						"result": {"audios": [{"url": "` + cdnSrv.URL + `/missing.wav", "duration": 4.1}]},
						"usage": {"output_audio_duration": 4.1}
					}
				}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer p2Srv.Close()

	// 组装服务链：OSS + Hold + MediaAccountService + YingzoPricingService + MediaTaskService
	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[88] = 100.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(p2Srv.Client())

	primaryAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-Audio-P1",
		Modality:    MediaModalityAudio,
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     p1Srv.URL,
		APIKey:      "sk-aud-p1",
		Priority:    10,
		Weight:      100,
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: AudioModelSeedAudio15, Enabled: true},
		},
	})
	require.NoError(t, err)

	backupAcc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-Audio-P2",
		Modality:    MediaModalityAudio,
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     p2Srv.URL,
		APIKey:      "sk-aud-p2",
		Priority:    20,
		Weight:      100,
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: AudioModelSeedAudio15, Enabled: true},
		},
	})
	require.NoError(t, err)

	// 验证 List(modality=audio) 与 model_coverage（含 Seed Audio 1.5 与 Suno V6 / V6.1）
	listed, err := accSvc.List(context.Background(), MediaAccountListFilter{Modality: MediaModalityAudio})
	require.NoError(t, err)
	require.Equal(t, int64(2), listed.Total)
	require.Len(t, listed.ModelCoverage, 3)
	require.Equal(t, AudioModelSeedAudio15, listed.ModelCoverage[0].LogicalModel)
	require.Equal(t, 2, listed.ModelCoverage[0].ActiveAccounts)
	require.Equal(t, AudioModelSunoV6, listed.ModelCoverage[1].LogicalModel)
	require.Equal(t, AudioModelSunoV61, listed.ModelCoverage[2].LogicalModel)

	// 配置 WauleFlow 三档音频定价（yingzo: 0.05/0.12, vip: 0.04/0.10）
	settingRepo := newSeedAudioMemSettingRepo()
	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, accSvc, nil, nil)
	cfg := pricingSvc.GetConfig(context.Background())
	cfg.Tiers[YingzoTierDefault].Audios[AudioModelSeedAudio15] = YingzoAudioModelPricing{NoVideo: 0.05, WithVideo: 0.12}
	cfg.Tiers[YingzoTierVIP].Audios[AudioModelSeedAudio15] = YingzoAudioModelPricing{NoVideo: 0.04, WithVideo: 0.10}
	_, err = pricingSvc.UpdateConfig(context.Background(), cfg)
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetYingzoPricingService(pricingSvc)
	svc.SetHTTPClient(p2Srv.Client())

	// 1. 验证 /v1/app/catalog 聚合 audio_models（含 143 音色与自定义定价摘要）
	cat, err := svc.GetAppCatalog(context.Background())
	require.NoError(t, err)
	require.Len(t, cat.AudioModels, 1)
	require.Equal(t, AudioModelSeedAudio15, cat.AudioModels[0].ID)
	require.Len(t, cat.AudioModels[0].Voices, 143)
	require.Contains(t, cat.AudioModels[0].PricingSummary, "0.05")
	require.Contains(t, cat.AudioModels[0].PricingSummary, "0.12")

	// 2. 验证后台关闭音频模型后目录隐藏、Quote/CreateTask 均报 404 MODEL_DISABLED
	cfgDisabled := pricingSvc.GetConfig(context.Background())
	cfgDisabled.DisabledModels.Audios = []string{AudioModelSeedAudio15}
	_, err = pricingSvc.UpdateConfig(context.Background(), cfgDisabled)
	require.NoError(t, err)

	catDisabled, err := svc.GetAppCatalog(context.Background())
	require.NoError(t, err)
	require.Empty(t, catDisabled.AudioModels)

	_, err = svc.Quote(context.Background(), MediaQuoteRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "MODEL_DISABLED")

	_, err = svc.CreateTask(context.Background(), 88, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-aud-disabled", CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "测试禁用拦截"},
		Params:   map[string]any{"scenario": AudioScenarioOmniDubbing},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "MODEL_DISABLED")

	// 重新启用
	cfgDisabled.DisabledModels.Audios = nil
	_, err = pricingSvc.UpdateConfig(context.Background(), cfgDisabled)
	require.NoError(t, err)

	// 3. 验证实时 Quote 宽容放行空 prompt / 未选 voice，且区分无视频/有视频两档及 VIP 档
	qEmpty, err := svc.Quote(context.Background(), MediaQuoteRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Params:   map[string]any{"scenario": AudioScenarioTextReading},
	})
	require.NoError(t, err)
	require.Equal(t, "CNY", qEmpty.Currency)
	require.InDelta(t, 0.25, qEmpty.EstimatedCost, 1e-6) // 空 prompt 兜底 5s * 0.05 = 0.25

	qWithVid, err := svc.Quote(context.Background(), MediaQuoteRequest{
		Modality:  MediaModalityAudio,
		Model:     AudioModelSeedAudio15,
		Params:    map[string]any{"scenario": AudioScenarioOmniDubbing},
		InputMeta: map[string]any{"video_count": 1, "video_durations": []any{20.0}},
	})
	require.NoError(t, err)
	require.InDelta(t, 2.40, qWithVid.EstimatedCost, 1e-6) // 20s * 0.12 = 2.40

	qVIP, _ := pricingSvc.QuoteAudio(context.Background(), YingzoTierVIP, AudioModelSeedAudio15, AudioScenarioOmniDubbing, 40, true, []float64{10})
	require.InDelta(t, 1.00, qVIP.EstimatedCost, 1e-6) // VIP 10s * 0.10 = 1.00

	// 4. 场景 A（多退 + 429 Failover + 轮询 429 保号退避 + OSS 2h 预签名 + CDN 零 Auth + 脱敏视图）
	// 预估：20s * 0.12 = 2.40 CNY；实际输出 13.06s -> ceil 14s * 0.12 = 1.68 CNY -> 自动多退 0.72 CNY
	createdA, err := svc.CreateTask(context.Background(), 88, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-aud-over", CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input: MediaTaskInput{
			Prompt:     "多模态视频配音 OVER_REFUND",
			VideosKeys: []string{"transit/inputs/2026/12/16/88/clip.mp4"},
		},
		Params:    map[string]any{"scenario": AudioScenarioOmniDubbing},
		InputMeta: map[string]any{"video_count": 1, "video_durations": []any{20.0}},
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(createdA.TaskID, "med_"))
	require.Equal(t, "audio.task", createdA.Object)
	require.InDelta(t, 2.40, createdA.EstimatedCost, 1e-6)
	require.InDelta(t, 97.60, holdRepo.userBalances[88], 1e-6)
	require.InDelta(t, 2.40, holdRepo.userFrozen[88], 1e-6)

	// Step A1: 提交 -> P1 返回 429 冷却，自动 Failover 到 P2 锁号
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdA.TaskID))
	require.Equal(t, int32(1), p1SubmitCount.Load())
	require.Equal(t, int32(1), p2SubmitCount.Load())
	parsedVidURL, err := url.Parse(capturedVideoRefURL)
	require.NoError(t, err)
	require.Equal(t, "7200", parsedVidURL.Query().Get("x-oss-expires"))

	p1After, err := accRepo.GetByID(context.Background(), primaryAcc.ID)
	require.NoError(t, err)
	require.NotNil(t, p1After.TempUnschedulableUntil)
	require.True(t, p1After.TempUnschedulableUntil.After(time.Now().UTC()))

	// Step A2: 第 1 次轮询遇 429 -> 保号退避，绝不重提 POST
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdA.TaskID))
	require.Equal(t, int32(1), p2SubmitCount.Load())

	// Step A3: 第 2 次轮询成功 -> 转存 OSS，按 14s * 0.12 = 1.68 CNY 精准多退 0.72 CNY
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdA.TaskID))
	taskA, err := svc.GetTask(context.Background(), 88, createdA.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, taskA.Status)
	require.NotNil(t, taskA.MediaAccountID)
	require.Equal(t, backupAcc.ID, *taskA.MediaAccountID)
	require.InDelta(t, 1.68, taskA.ActualCost, 1e-6)
	require.InDelta(t, 98.32, holdRepo.userBalances[88], 1e-6) // 100 - 1.68
	require.InDelta(t, 0.0, holdRepo.userFrozen[88], 1e-6)

	// 核验 CDN 下载绝不附带 Authorization，且脱敏视图零上游泄露
	cdnMu.Lock()
	for _, h := range cdnAuthHeaders {
		require.Empty(t, h, "CDN direct audio download must NEVER send Authorization")
	}
	cdnMu.Unlock()

	viewA := ToPublicVideoTaskView(taskA)
	require.Equal(t, "audio.task", viewA.Object)
	require.NotEmpty(t, viewA.AudioURL)
	require.Len(t, viewA.Outputs, 1)
	require.Equal(t, viewA.Outputs[0].DownloadURL, viewA.AudioURL)
	require.NotContains(t, viewA.AudioURL, cdnSrv.URL)
	require.NotContains(t, viewA.AudioURL, p2Srv.URL)
	require.NotNil(t, viewA.Usage)
	require.Equal(t, 14, viewA.Usage.BillingSeconds)
	require.InDelta(t, 13.06, viewA.Usage.OutputAudioDuration, 1e-6)
	rawViewA, err := json.Marshal(viewA)
	require.NoError(t, err)
	require.NotContains(t, string(rawViewA), "maitoken")
	require.NotContains(t, string(rawViewA), "up_over_refund")

	// 5. 场景 B（少补）：短文本朗读预估 3s * 0.05 = 0.15 CNY，实际输出 9.2s -> 10s * 0.05 = 0.50 CNY -> 少补 0.35 CNY
	balBeforeB := holdRepo.userBalances[88]
	createdB, err := svc.CreateTask(context.Background(), 88, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-aud-under", CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "UNDER_CHARGE"},
		Params:   map[string]any{"scenario": AudioScenarioTextReading, "voice_id": "7595864865109971499"},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.15, createdB.EstimatedCost, 1e-6) // 12 runes / 4 = 3s * 0.05 = 0.15

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdB.TaskID)) // submit
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdB.TaskID)) // poll + settle
	taskB, err := svc.GetTask(context.Background(), 88, createdB.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, taskB.Status)
	require.InDelta(t, 0.50, taskB.ActualCost, 1e-6)
	require.InDelta(t, balBeforeB-0.50, holdRepo.userBalances[88], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[88], 1e-6)

	// 6. 场景 C（上游失败 -> 100% 全额自动退款）
	balBeforeC := holdRepo.userBalances[88]
	createdC, err := svc.CreateTask(context.Background(), 88, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-aud-fail", CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "FAIL_CASE 模拟生成失败退款"},
		Params:   map[string]any{"scenario": AudioScenarioOmniDubbing},
	})
	require.NoError(t, err)
	require.Greater(t, createdC.HoldAmount, 0.0)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdC.TaskID)) // submit
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdC.TaskID)) // poll -> failed
	taskC, err := svc.GetTask(context.Background(), 88, createdC.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, taskC.Status)
	holdC, err := holdRepo.GetBalanceHold(context.Background(), taskC.HoldID)
	require.NoError(t, err)
	require.Equal(t, BalanceHoldStatusReleased, holdC.Status)
	require.InDelta(t, balBeforeC, holdRepo.userBalances[88], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[88], 1e-6)

	// 7. 场景 D（用户取消 -> 100% 全额自动退款）
	balBeforeD := holdRepo.userBalances[88]
	createdD, err := svc.CreateTask(context.Background(), 88, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-aud-cancel", CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "取消任务全额退款测试"},
		Params:   map[string]any{"scenario": AudioScenarioOmniDubbing},
	})
	require.NoError(t, err)
	cancelledD, err := svc.CancelTask(context.Background(), 88, createdD.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusCancelled, cancelledD.Status)
	holdD, err := holdRepo.GetBalanceHold(context.Background(), cancelledD.HoldID)
	require.NoError(t, err)
	require.Equal(t, BalanceHoldStatusReleased, holdD.Status)
	require.InDelta(t, balBeforeD, holdRepo.userBalances[88], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[88], 1e-6)

	// 8. 场景 E（CDN 502 瞬时失败且 /content 404 时保留瞬时退避重试，随后 CDN 404 时成功降级 /content）
	cdnMode.Store(2)
	p2ContentAllow.Store(false)
	createdE, err := svc.CreateTask(context.Background(), 88, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-aud-fallback", CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "FALLBACK_CONTENT 降级与瞬时保护"},
		Params:   map[string]any{"scenario": AudioScenarioOmniDubbing},
	})
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdE.TaskID)) // submit
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdE.TaskID)) // CDN 502 + /content 404 -> 必须保重试不直接 fail
	taskERetry, err := svc.GetTask(context.Background(), 88, createdE.TaskID)
	require.NoError(t, err)
	require.NotEqual(t, MediaTaskStatusFailed, taskERetry.Status)

	cdnMode.Store(1)
	p2ContentAllow.Store(true)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdE.TaskID)) // CDN 404 -> 降级 /content 成功落盘
	taskEDone, err := svc.GetTask(context.Background(), 88, createdE.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, taskEDone.Status)
	require.InDelta(t, 0.25, taskEDone.ActualCost, 1e-6) // ceil(4.1)=5s * 0.05 = 0.25
}
