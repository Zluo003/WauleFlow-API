//go:build unit

package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUnifiedAudioRoutes_SameCoreAsMediaTasks_Quote_Constraints_And302Content(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	holdSvc := service.NewBalanceHoldService(&routeTestHoldRepo{}, nil, nil)
	taskRepo := &routeTestTaskRepo{}
	mediaSvc := service.NewMediaTaskService(taskRepo, nil, nil, holdSvc, nil, service.NewMediaProviderRegistry(), nil)
	mediaHandler := handler.NewMediaGatewayHandler(mediaSvc, nil, nil)

	// 模拟未分组 App 隐形 Key（GroupID == nil）
	RegisterGatewayRoutes(
		router,
		&handler.Handlers{
			Gateway:       &handler.GatewayHandler{},
			OpenAIGateway: &handler.OpenAIGatewayHandler{},
			AsyncImage:    handler.NewAsyncImageHandler(nil, nil),
			MediaGateway:  mediaHandler,
		},
		servermiddleware.APIKeyAuthMiddleware(func(c *gin.Context) {
			c.Set(string(servermiddleware.ContextKeyAPIKey), &service.APIKey{
				ID:     19,
				UserID: 99,
			})
			c.Next()
		}),
		nil, nil, nil, nil, nil,
		&config.Config{
			Gateway: config.GatewayConfig{MaxBodySize: 2 * 1024 * 1024, TextMaxBodySize: 2 * 1024 * 1024},
		},
	)

	// 1. GET /v1/audio/models
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/audio/models", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"object":"list"`)

	// 2. POST /v1/media/quote 实时询价宽容空 prompt / 未选 voice，且区分无参考视频与含参考视频档位
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/media/quote", strings.NewReader(`{
		"modality":"audio",
		"model":"seed-audio-1.5",
		"params":{"scenario":"text-reading"},
		"input_meta":{"prompt_length":0}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var quoteNoVid service.MediaQuoteResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &quoteNoVid))
	require.Equal(t, "CNY", quoteNoVid.Currency)
	require.InDelta(t, 0.25, quoteNoVid.EstimatedCost, 1e-6) // 5s * 0.05

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/audio/quote", strings.NewReader(`{
		"model":"seed-audio-1.5",
		"params":{"scenario":"omni-dubbing"},
		"input_meta":{"video_count":1,"video_durations":[12]}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var quoteWithVid service.MediaQuoteResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &quoteWithVid))
	require.InDelta(t, 1.20, quoteWithVid.EstimatedCost, 1e-6) // 12s * 0.10

	// 3. POST /v1/media/tasks 建单时严格校验：text-reading 缺 voice_id 必须返回 400
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/media/tasks", strings.NewReader(`{
		"modality":"audio",
		"model":"seed-audio-1.5",
		"input":{"prompt":"缺少音色的文本朗读"},
		"params":{"scenario":"text-reading"}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())

	// 4. POST /v1/media/tasks（客户端契约：音色设计 omni-dubbing + 无 voice_id + 多参考音频 + 单参考视频）
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/media/tasks", strings.NewReader(`{
		"modality":"audio",
		"model":"seed-audio-1.5",
		"input":{
			"prompt":"低沉温柔的旁白，配合雨夜镜头节奏娓娓道来。",
			"audios_keys":["transit/inputs/2026/12/16/99/voice_ref.mp3"],
			"videos_keys":["transit/inputs/2026/12/16/99/scene.mp4"]
		},
		"params":{"scenario":"omni-dubbing"},
		"input_meta":{"audio_count":1,"video_count":1,"video_durations":[10]}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	var createdMedia service.CreateMediaTaskResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &createdMedia))
	require.True(t, strings.HasPrefix(createdMedia.TaskID, "med_"))
	require.Equal(t, "audio.task", createdMedia.Object)
	require.InDelta(t, 1.00, createdMedia.EstimatedCost, 1e-6)

	// 5. POST /v1/audio/generations（官方扁平接口建单）与 /v1/media/tasks/:id 同核互通
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/audio/generations", strings.NewReader(`{
		"model":"seed-audio-1.5",
		"scenario":"text-reading",
		"prompt":"今天天气很好，一起来听故事吧。",
		"voice_id":"7595864865109971499"
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	var createdGen service.CreateMediaTaskResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &createdGen))
	require.True(t, strings.HasPrefix(createdGen.TaskID, "med_"))
	require.Equal(t, "audio.task", createdGen.Object)

	// 通过 /v1/audio/tasks/:task_id 与 /v1/media/tasks/:id 均可查到
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/audio/tasks/"+createdGen.TaskID, nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"object":"audio.task"`)

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/media/tasks/"+createdGen.TaskID, nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"status":"queued"`)

	// 未完成时 GET /v1/audio/tasks/:task_id/content 返 409 TASK_NOT_READY
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/audio/tasks/"+createdGen.TaskID+"/content", nil))
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "TASK_NOT_READY")

	// 填充 OSS 音频直链后返回 302 Found
	taskRepo.mu.Lock()
	taskRepo.tasks[createdGen.TaskID].Status = service.MediaTaskStatusSucceeded
	taskRepo.tasks[createdGen.TaskID].Outputs = []service.MediaTaskOutput{{
		Index:       0,
		ObjectKey:   "transit/outputs/2026/12/16/99/result.mp3",
		DownloadURL: "https://oss-accelerate.example.com/transit/outputs/result.mp3?sig=ok",
		MimeType:    "audio/mpeg",
	}}
	taskRepo.mu.Unlock()

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/audio/tasks/"+createdGen.TaskID+"/content", nil))
	require.Equal(t, http.StatusFound, w.Code)
	require.Equal(t, "https://oss-accelerate.example.com/transit/outputs/result.mp3?sig=ok", w.Header().Get("Location"))

	// 6. GET /v1/audio/tasks 仅列出音频任务
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/audio/tasks", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), createdMedia.TaskID)
	require.Contains(t, w.Body.String(), createdGen.TaskID)

	// 7. POST /v1/audio/tasks/:task_id/cancel 撤单互通
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/audio/tasks/"+createdMedia.TaskID+"/cancel", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"status":"cancelled"`)
}

func TestUnifiedAudioRoutes_SunoV6AndV61_Quote_CustomInstrumental_And_AudioTasksPost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	holdSvc := service.NewBalanceHoldService(&routeTestHoldRepo{}, nil, nil)
	taskRepo := &routeTestTaskRepo{}
	mediaSvc := service.NewMediaTaskService(taskRepo, nil, nil, holdSvc, nil, service.NewMediaProviderRegistry(), nil)
	mediaHandler := handler.NewMediaGatewayHandler(mediaSvc, nil, nil)

	RegisterGatewayRoutes(
		router,
		&handler.Handlers{
			Gateway:       &handler.GatewayHandler{},
			OpenAIGateway: &handler.OpenAIGatewayHandler{},
			AsyncImage:    handler.NewAsyncImageHandler(nil, nil),
			MediaGateway:  mediaHandler,
		},
		servermiddleware.APIKeyAuthMiddleware(func(c *gin.Context) {
			c.Set(string(servermiddleware.ContextKeyAPIKey), &service.APIKey{
				ID:     29,
				UserID: 109,
			})
			c.Next()
		}),
		nil, nil, nil, nil, nil,
		&config.Config{
			Gateway: config.GatewayConfig{MaxBodySize: 2 * 1024 * 1024, TextMaxBodySize: 2 * 1024 * 1024},
		},
	)

	// 1. POST /v1/media/quote Suno V6 / V6.1 按次报价
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/media/quote", strings.NewReader(`{
		"modality":"audio",
		"model":"suno-v6",
		"params":{"custom":true,"instrumental":true,"style":"lofi piano"}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var qV6 service.MediaQuoteResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &qV6))
	require.InDelta(t, 0.80, qV6.EstimatedCost, 1e-6)

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/audio/quote", strings.NewReader(`{
		"model":"suno-v6.1",
		"params":{"custom":false}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var qV61 service.MediaQuoteResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &qV61))
	require.InDelta(t, 1.00, qV61.EstimatedCost, 1e-6)

	// 2. POST /v1/media/tasks 自定义纯音乐（允许空 prompt，仅传 style/title）
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/media/tasks", strings.NewReader(`{
		"modality":"audio",
		"model":"suno-v6",
		"input":{"prompt":""},
		"params":{"custom":true,"instrumental":true,"style":"cinematic ambient, cello","title":"霜降"}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	var createdInst service.CreateMediaTaskResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &createdInst))
	require.InDelta(t, 0.80, createdInst.EstimatedCost, 1e-6)

	// 3. POST /v1/audio/tasks 自定义歌词与风格词（支持 tags 别名归一到 style，vocal_gender 归一）
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/audio/tasks", strings.NewReader(`{
		"model":"suno-v6.1",
		"input":{"prompt":"[Verse]\n夏夜微风吹过山坡"},
		"params":{"custom":true,"instrumental":false,"tags":"folk pop, acoustic","title":"山风","vocal_gender":"f","duration":120}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	var createdSong service.CreateMediaTaskResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &createdSong))
	require.InDelta(t, 1.00, createdSong.EstimatedCost, 1e-6)

	// 4. 传入参考媒体必须返回 400
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/media/tasks", strings.NewReader(`{
		"modality":"audio",
		"model":"suno-v6",
		"input":{"prompt":"lofi","videos_keys":["transit/inputs/demo.mp4"]},
		"params":{"custom":false}
	}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())

	// 5. 模拟多音轨完成后 GET /v1/media/tasks/:id 透出脱敏 music.tracks 与 outputs[].title/tags/lyrics
	taskRepo.mu.Lock()
	taskRepo.tasks[createdSong.TaskID].Status = service.MediaTaskStatusSucceeded
	taskRepo.tasks[createdSong.TaskID].Outputs = []service.MediaTaskOutput{
		{
			Index:       0,
			ObjectKey:   "transit/outputs/2026/12/23/109/track-0.mp3",
			DownloadURL: "https://oss-accelerate.example.com/track-0.mp3",
			MimeType:    "audio/mpeg",
			DurationMS:  120500,
			Title:       "山风",
			Tags:        "Folk Pop, Acoustic",
			Lyrics:      "[Verse]\n夏夜微风吹过山坡",
		},
		{
			Index:       1,
			ObjectKey:   "transit/outputs/2026/12/23/109/track-1.m4a",
			DownloadURL: "https://oss-accelerate.example.com/track-1.m4a",
			MimeType:    "audio/mp4",
			DurationMS:  118200,
			Title:       "山风 (V2)",
			Tags:        "Folk Pop, Acoustic",
			Lyrics:      "[Verse]\n夏夜微风吹过山坡",
		},
	}
	taskRepo.mu.Unlock()

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/media/tasks/"+createdSong.TaskID, nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var view service.PublicVideoTaskView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &view))
	require.NotNil(t, view.Music)
	require.Len(t, view.Music.Tracks, 2)
	require.Equal(t, 0, view.Music.Tracks[0].Index)
	require.Equal(t, "山风", view.Music.Tracks[0].Title)
	require.Equal(t, "Folk Pop, Acoustic", view.Music.Tracks[0].Tags)
	require.Equal(t, 1, view.Music.Tracks[1].Index)
	require.Equal(t, "山风 (V2)", view.Music.Tracks[1].Title)
	require.Len(t, view.Outputs, 2)
	require.Equal(t, "山风", view.Outputs[0].Title)
}
