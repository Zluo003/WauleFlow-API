//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMediaAccount_OutputStorageRule_CRUDAndValidation(t *testing.T) {
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})

	// 1. 默认 follow_global
	vDefault, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Video-Default",
		Modality:    MediaModalityVideo,
		AdapterType: VideoAdapterMaiTokenSDJ,
		APIKey:      "sk-default",
	})
	require.NoError(t, err)
	require.Equal(t, MediaOutputStorageRuleFollowGlobal, vDefault.OutputStorageRule)
	require.False(t, vDefault.ShouldForwardOutputURL())

	// 2. 创建 forward_url
	vForward, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "Video-Forward",
		Modality:          MediaModalityVideo,
		AdapterType:       VideoAdapterMaiTokenSDJ,
		APIKey:            "sk-forward",
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
	})
	require.NoError(t, err)
	require.Equal(t, MediaOutputStorageRuleForwardURL, vForward.OutputStorageRule)
	require.True(t, vForward.ShouldForwardOutputURL())

	// 3. 更新留空保持原规则，显式传 follow_global 切回
	kept, err := accSvc.Update(context.Background(), vForward.ID, UpdateMediaAccountInput{
		Name:        "Video-Forward-Renamed",
		Modality:    MediaModalityVideo,
		AdapterType: VideoAdapterMaiTokenSDJ,
		BaseURL:     vForward.BaseURL,
	})
	require.NoError(t, err)
	require.Equal(t, MediaOutputStorageRuleForwardURL, kept.OutputStorageRule)

	switched, err := accSvc.Update(context.Background(), vForward.ID, UpdateMediaAccountInput{
		Name:              "Video-Follow-Again",
		Modality:          MediaModalityVideo,
		AdapterType:       VideoAdapterMaiTokenSDJ,
		BaseURL:           vForward.BaseURL,
		OutputStorageRule: MediaOutputStorageRuleFollowGlobal,
	})
	require.NoError(t, err)
	require.Equal(t, MediaOutputStorageRuleFollowGlobal, switched.OutputStorageRule)

	// 4. 音频账号同样支持 forward_url 创建、更新留空保留、切回 follow_global
	aForward, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "Audio-Forward",
		Modality:          MediaModalityAudio,
		AdapterType:       VideoAdapterMaiToken,
		APIKey:            "sk-aud-fwd",
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
	})
	require.NoError(t, err)
	require.Equal(t, MediaOutputStorageRuleForwardURL, aForward.OutputStorageRule)
	require.True(t, aForward.ShouldForwardOutputURL())

	aKept, err := accSvc.Update(context.Background(), aForward.ID, UpdateMediaAccountInput{
		Name:        "Audio-Forward-Renamed",
		Modality:    MediaModalityAudio,
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     aForward.BaseURL,
	})
	require.NoError(t, err)
	require.Equal(t, MediaOutputStorageRuleForwardURL, aKept.OutputStorageRule)
	require.True(t, aKept.ShouldForwardOutputURL())

	aSwitched, err := accSvc.Update(context.Background(), aForward.ID, UpdateMediaAccountInput{
		Name:              "Audio-Follow-Again",
		Modality:          MediaModalityAudio,
		AdapterType:       VideoAdapterMaiToken,
		BaseURL:           aForward.BaseURL,
		OutputStorageRule: MediaOutputStorageRuleFollowGlobal,
	})
	require.NoError(t, err)
	require.Equal(t, MediaOutputStorageRuleFollowGlobal, aSwitched.OutputStorageRule)
	require.False(t, aSwitched.ShouldForwardOutputURL())

	// 5. 非法规则报错 400
	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "Bad-Rule",
		Modality:          MediaModalityImage,
		AdapterType:       VideoAdapterMaiToken,
		APIKey:            "sk-img",
		OutputStorageRule: "invalid_mode",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "INVALID_OUTPUT_STORAGE_RULE")

	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "Bad-Audio-Rule",
		Modality:          MediaModalityAudio,
		AdapterType:       VideoAdapterMaiToken,
		APIKey:            "sk-aud",
		OutputStorageRule: "invalid_mode",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "INVALID_OUTPUT_STORAGE_RULE")
}

func TestVideoAccount_ForwardURL_BypassesGatewayDownloadAndOSS(t *testing.T) {
	var cdnDownloadCount atomic.Int32
	var ossPutCount atomic.Int32

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnDownloadCount.Add(1)
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("should-not-be-downloaded-by-gateway"))
	}))
	defer cdnSrv.Close()

	directURL := cdnSrv.URL + "/origin/task_fwd_001.mp4?sig=abc"

	sdjSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task_fwd_001","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/task_fwd_001":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":        "task_fwd_001",
				"status":    "completed",
				"progress":  100,
				"seconds":   "5",
				"video_url": directURL,
				"usage": map[string]any{
					"output_video_duration": 5,
					"billing_seconds":       5,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer sdjSrv.Close()

	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			ossPutCount.Add(1)
			w.Header().Set("ETag", `"should-not-put"`)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ossSrv.Close()

	settings := newTestOSSSettingRepo()
	ossSvc := NewOSSStorageService(settings, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
	ossSvc.SetHTTPClient(ossSrv.Client())
	_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:                   true,
		Region:                    "oss-cn-hangzhou",
		Bucket:                    "yingzo-video-bucket",
		AccessKeyID:               "ak",
		AccessKeySecret:           "sk",
		Endpoint:                  ossSrv.URL,
		AccelerateEndpoint:        ossSrv.URL,
		UplinkAccelerateEnabled:   true,
		DownlinkAccelerateEnabled: true,
	})
	require.NoError(t, err)

	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(sdjSrv.Client())

	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "SDJ-Forward-URL",
		Modality:          MediaModalityVideo,
		AdapterType:       VideoAdapterMaiTokenSDJ,
		BaseURL:           sdjSrv.URL,
		APIKey:            "sk-sdj-fwd",
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-vid-fwd-1", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelSeedance20,
		Input:    MediaTaskInput{Prompt: "sunrise over sea"},
		Params:   map[string]any{"resolution": "720p", "duration": 5},
	})
	require.NoError(t, err)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))

	// 零下载、零 OSS 上传
	require.Equal(t, int32(0), cdnDownloadCount.Load(), "forward_url must not download video on gateway")
	require.Equal(t, int32(0), ossPutCount.Load(), "forward_url must not upload video to OSS")

	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.Len(t, doneTask.Outputs, 1)
	require.Empty(t, doneTask.Outputs[0].ObjectKey)
	require.Empty(t, doneTask.Outputs[0].SHA256)
	require.Equal(t, directURL, doneTask.Outputs[0].DownloadURL)
	require.Greater(t, doneTask.ActualCost, 0.0)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)

	pub := ToPublicVideoTaskView(doneTask)
	require.Equal(t, directURL, pub.VideoURL)

	redirectURL, err := svc.GetVideoContentRedirectURL(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, directURL, redirectURL)
}

func TestVideoAccount_ForwardURL_FallsBackToGatewayWhenAuthContentRequired(t *testing.T) {
	var ossPutCount atomic.Int32

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("auth-only-video-bytes"))
	}))
	defer cdnSrv.Close()

	xingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos/generations":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"task_id":"xing_auth_only_1","status":"queued"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/xing_auth_only_1":
			w.Header().Set("Content-Type", "application/json")
			// 不返回直链，要求走带 Bearer 鉴权的 /content 端点
			_, _ = w.Write([]byte(`{"data":{"id":"xing_auth_only_1","status":"completed","duration":5,"usage":{"billing_seconds":5}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/xing_auth_only_1/content":
			require.Equal(t, "Bearer sk-xing-auth", r.Header.Get("Authorization"))
			http.Redirect(w, r, cdnSrv.URL+"/video.mp4", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer xingSrv.Close()

	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			ossPutCount.Add(1)
			w.Header().Set("ETag", `"fallback-etag"`)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ossSrv.Close()

	settings := newTestOSSSettingRepo()
	ossSvc := NewOSSStorageService(settings, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
	ossSvc.SetHTTPClient(ossSrv.Client())
	_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:         true,
		Region:          "oss-cn-hangzhou",
		Bucket:          "yingzo-video-bucket",
		AccessKeyID:     "ak",
		AccessKeySecret: "sk",
		Endpoint:        ossSrv.URL,
	})
	require.NoError(t, err)

	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(xingSrv.Client())

	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "XingAPI-Forward-Fallback",
		Modality:          MediaModalityVideo,
		AdapterType:       VideoAdapterXingAPI,
		BaseURL:           xingSrv.URL + "/v1",
		APIKey:            "sk-xing-auth",
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
		SupportedModels: []MediaAccountModelBinding{
			{LogicalModel: VideoModelHappyWan, AllowedResolutions: []string{"720p"}, Enabled: true},
		},
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-vid-fb-1", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelHappyWan,
		Input:    MediaTaskInput{Prompt: "ocean wave"},
		Params:   map[string]any{"resolution": "720p", "duration": 5},
	})
	require.NoError(t, err)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))

	// 上游仅提供鉴权 /content 时，必须安全回退为网关下载并转存 OSS
	require.Equal(t, int32(1), ossPutCount.Load())
	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.Contains(t, doneTask.Outputs[0].ObjectKey, "transit/outputs/")
}

func TestAsyncImageAccount_ForwardURL_PreservesLayersAndSkipsOSS(t *testing.T) {
	var cdnDownloadCount atomic.Int32
	var ossPutCount atomic.Int32

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnDownloadCount.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer cdnSrv.Close()

	layerURL0 := cdnSrv.URL + "/layer-bg.png?sig=0"
	layerURL1 := cdnSrv.URL + "/layer-fg.png?sig=1"

	maiImgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/tasks":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"img_fwd_001","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/tasks/img_fwd_001":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "img_fwd_001",
				"status":   "completed",
				"progress": 100,
				"images": []map[string]any{
					{
						"url":  layerURL0,
						"size": "1024x1024",
						"layer": map[string]any{
							"z_index":    0,
							"background": "transparent",
							"name":       "background",
						},
					},
					{
						"url":  layerURL1,
						"size": "1024x1024",
						"layer": map[string]any{
							"z_index": 1,
							"name":    "subject",
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer maiImgSrv.Close()

	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			ossPutCount.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ossSrv.Close()

	settings := newTestOSSSettingRepo()
	ossSvc := NewOSSStorageService(settings, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
	ossSvc.SetHTTPClient(ossSrv.Client())
	_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:         true,
		Region:          "oss-cn-hangzhou",
		Bucket:          "yingzo-img-bucket",
		AccessKeyID:     "ak",
		AccessKeySecret: "sk",
		Endpoint:        ossSrv.URL,
	})
	require.NoError(t, err)

	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(maiImgSrv.Client())

	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "Seedream-Forward-URL",
		Modality:          MediaModalityImage,
		AdapterType:       VideoAdapterMaiToken,
		BaseURL:           maiImgSrv.URL,
		APIKey:            "sk-img-fwd",
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-img-fwd-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelSeedream55,
		Input:    MediaTaskInput{Prompt: "layered poster"},
		Params:   map[string]any{"size": "1024x1024"},
	})
	require.NoError(t, err)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))

	require.Equal(t, int32(0), cdnDownloadCount.Load(), "forward_url must not download images on gateway")
	require.Equal(t, int32(0), ossPutCount.Load(), "forward_url must not upload images to OSS")

	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.Len(t, doneTask.Outputs, 2)
	require.Equal(t, layerURL0, doneTask.Outputs[0].DownloadURL)
	require.Equal(t, layerURL1, doneTask.Outputs[1].DownloadURL)
	require.NotNil(t, doneTask.Outputs[0].Layer)
	require.Equal(t, "background", doneTask.Outputs[0].Layer.Name)
	require.NotNil(t, doneTask.Outputs[1].Layer)
	require.Equal(t, "subject", doneTask.Outputs[1].Layer.Name)
	// 2 张 1K 图 => 2 * 0.25 = 0.50 CNY
	require.InDelta(t, 0.50, doneTask.ActualCost, 1e-6)

	pub := ToPublicVideoTaskView(doneTask)
	require.Equal(t, []string{layerURL0, layerURL1}, pub.URLs)
	require.Len(t, pub.Images, 2)
	require.Equal(t, "1024x1024", pub.Images[0].Size)
}

func TestAsyncAudioAccount_ForwardURL_BypassesGatewayDownloadAndOSS(t *testing.T) {
	var cdnDownloadCount atomic.Int32
	var ossPutCount atomic.Int32

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnDownloadCount.Add(1)
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("should-not-be-downloaded-by-gateway"))
	}))
	defer cdnSrv.Close()

	directAudioURL := cdnSrv.URL + "/origin/aud_fwd_001.mp3?sig=xyz"

	maiAudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/audio/generations":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"aud_fwd_001","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/audio/tasks/aud_fwd_001":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "aud_fwd_001",
				"status":   "completed",
				"progress": 100,
				"result": map[string]any{
					"audios": []map[string]any{
						{
							"url":      directAudioURL,
							"duration": 6.4,
						},
					},
				},
				"usage": map[string]any{
					"output_audio_duration": 6.4,
					"billing_seconds":       7,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer maiAudSrv.Close()

	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			ossPutCount.Add(1)
			w.Header().Set("ETag", `"should-not-put"`)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ossSrv.Close()

	settings := newTestOSSSettingRepo()
	ossSvc := NewOSSStorageService(settings, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
	ossSvc.SetHTTPClient(ossSrv.Client())
	_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:                   true,
		Region:                    "oss-cn-hangzhou",
		Bucket:                    "yingzo-aud-bucket",
		AccessKeyID:               "ak",
		AccessKeySecret:           "sk",
		Endpoint:                  ossSrv.URL,
		AccelerateEndpoint:        ossSrv.URL,
		UplinkAccelerateEnabled:   true,
		DownlinkAccelerateEnabled: true,
	})
	require.NoError(t, err)

	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(maiAudSrv.Client())

	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "SeedAudio-Forward-URL",
		Modality:          MediaModalityAudio,
		AdapterType:       VideoAdapterMaiToken,
		BaseURL:           maiAudSrv.URL,
		APIKey:            "sk-aud-fwd",
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-aud-fwd-1", CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "温暖低沉的男声旁白：欢迎来到 WauleFlow 创作工作台。"},
		Params:   map[string]any{"scenario": AudioScenarioOmniDubbing},
	})
	require.NoError(t, err)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))

	// 零网关下载、零 OSS 上传
	require.Equal(t, int32(0), cdnDownloadCount.Load(), "forward_url must not download audio on gateway")
	require.Equal(t, int32(0), ossPutCount.Load(), "forward_url must not upload audio to OSS")

	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.Len(t, doneTask.Outputs, 1)
	require.Empty(t, doneTask.Outputs[0].ObjectKey)
	require.Empty(t, doneTask.Outputs[0].SHA256)
	require.Equal(t, directAudioURL, doneTask.Outputs[0].DownloadURL)
	require.Equal(t, "audio/mpeg", doneTask.Outputs[0].MimeType)
	require.Equal(t, int64(6400), doneTask.Outputs[0].DurationMS)
	// 无参考视频 7 秒 * 0.05 = 0.35 CNY
	require.InDelta(t, 0.35, doneTask.ActualCost, 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)

	pub := ToPublicVideoTaskView(doneTask)
	require.Equal(t, directAudioURL, pub.AudioURL)

	redirectURL, err := svc.GetMediaContentRedirectURL(context.Background(), 1, created.TaskID, 0)
	require.NoError(t, err)
	require.Equal(t, directAudioURL, redirectURL)
}

func TestAsyncAudioAccount_ForwardURL_FallsBackToGatewayWhenAuthContentRequired(t *testing.T) {
	var ossPutCount atomic.Int32

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("auth-only-audio-bytes"))
	}))
	defer cdnSrv.Close()

	maiAudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/audio/generations":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"aud_auth_only_1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/audio/tasks/aud_auth_only_1":
			w.Header().Set("Content-Type", "application/json")
			// 不返回公网直链，要求走带 Bearer 鉴权的 /content 端点
			_, _ = w.Write([]byte(`{"id":"aud_auth_only_1","status":"completed","usage":{"output_audio_duration":4.2,"billing_seconds":5}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/audio/tasks/aud_auth_only_1/content":
			require.Equal(t, "Bearer sk-aud-auth", r.Header.Get("Authorization"))
			http.Redirect(w, r, cdnSrv.URL+"/audio.mp3", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer maiAudSrv.Close()

	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			ossPutCount.Add(1)
			w.Header().Set("ETag", `"aud-fallback-etag"`)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ossSrv.Close()

	settings := newTestOSSSettingRepo()
	ossSvc := NewOSSStorageService(settings, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
	ossSvc.SetHTTPClient(ossSrv.Client())
	_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:         true,
		Region:          "oss-cn-hangzhou",
		Bucket:          "yingzo-aud-bucket",
		AccessKeyID:     "ak",
		AccessKeySecret: "sk",
		Endpoint:        ossSrv.URL,
	})
	require.NoError(t, err)

	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(maiAudSrv.Client())

	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "SeedAudio-Forward-Fallback",
		Modality:          MediaModalityAudio,
		AdapterType:       VideoAdapterMaiToken,
		BaseURL:           maiAudSrv.URL,
		APIKey:            "sk-aud-auth",
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-aud-fb-1", CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    AudioModelSeedAudio15,
		Input:    MediaTaskInput{Prompt: "需要鉴权下载兜底的测试配音"},
		Params:   map[string]any{"scenario": AudioScenarioOmniDubbing},
	})
	require.NoError(t, err)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))

	// 上游仅提供鉴权 /content 时，安全回退为网关下载并转存 OSS
	require.Equal(t, int32(1), ossPutCount.Load())
	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.Contains(t, doneTask.Outputs[0].ObjectKey, "transit/outputs/")
}

func TestOSSStorageService_PutOutputObject_RetriesThreeTimes_AccelerateAnd409Idempotency(t *testing.T) {
	// 场景 1：前 3 次失败（超时 / 503），第 4 次成功，且未配内网端点 + 开启上行加速时优先命中加速端点、末次可回退标准端点
	t.Run("accelerate_primary_and_3_retries_with_fallback", func(t *testing.T) {
		var accelHits atomic.Int32
		var stdHits atomic.Int32

		accelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := accelHits.Add(1)
			if n == 1 {
				// 触发客户端超时
				time.Sleep(120 * time.Millisecond)
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("temporary unavailable"))
		}))
		defer accelSrv.Close()

		stdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			stdHits.Add(1)
			w.Header().Set("ETag", `"std-fallback-etag"`)
			w.WriteHeader(http.StatusOK)
		}))
		defer stdSrv.Close()

		settings := newTestOSSSettingRepo()
		ossSvc := NewOSSStorageService(settings, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
		ossSvc.SetHTTPClient(&http.Client{Timeout: 50 * time.Millisecond})
		ossSvc.SetPutOutputRetryBackoffForTest(time.Millisecond)

		_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
			Enabled:                   true,
			Region:                    "oss-cn-hangzhou",
			Bucket:                    "yingzo-bucket",
			AccessKeyID:               "ak",
			AccessKeySecret:           "sk",
			Endpoint:                  stdSrv.URL,
			InternalEndpoint:          "", // 海外 VPS 未配内网端点
			AccelerateEndpoint:        accelSrv.URL,
			UplinkAccelerateEnabled:   true,
			DownlinkAccelerateEnabled: true,
		})
		require.NoError(t, err)

		etag, err := ossSvc.PutOutputObject(context.Background(), "transit/outputs/2026/12/17/1/test.mp4", "video/mp4", []byte("video-bytes"))
		require.NoError(t, err)
		require.Equal(t, "std-fallback-etag", etag)
		require.Equal(t, int32(3), accelHits.Load(), "should try accelerate endpoint 3 times first")
		require.Equal(t, int32(1), stdHits.Load(), "4th attempt (3rd retry) should fall back to standard endpoint")
	})

	// 场景 2：第 1 次超时但 OSS 实际已落盘，第 2 次重试收到 409 FileAlreadyExists -> HeadObject 校验大小一致幂等成功
	t.Run("timeout_then_409_head_idempotent_success", func(t *testing.T) {
		payload := []byte("0123456789abcdef")
		var putAttempts atomic.Int32
		var headAttempts atomic.Int32

		ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodHead {
				headAttempts.Add(1)
				w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
				w.Header().Set("ETag", `"already-saved-etag"`)
				w.WriteHeader(http.StatusOK)
				return
			}
			if r.Method == http.MethodPut {
				n := putAttempts.Add(1)
				if n == 1 {
					time.Sleep(120 * time.Millisecond)
					w.WriteHeader(http.StatusOK)
					return
				}
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`<Error><Code>FileAlreadyExists</Code></Error>`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer ossSrv.Close()

		settings := newTestOSSSettingRepo()
		ossSvc := NewOSSStorageService(settings, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
		ossSvc.SetHTTPClient(&http.Client{Timeout: 50 * time.Millisecond})
		ossSvc.SetPutOutputRetryBackoffForTest(time.Millisecond)

		_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
			Enabled:         true,
			Region:          "oss-cn-hangzhou",
			Bucket:          "yingzo-bucket",
			AccessKeyID:     "ak",
			AccessKeySecret: "sk",
			Endpoint:        ossSrv.URL,
		})
		require.NoError(t, err)

		etag, err := ossSvc.PutOutputObject(context.Background(), "transit/outputs/2026/12/17/1/idempotent.mp4", "video/mp4", payload)
		require.NoError(t, err)
		require.Equal(t, "already-saved-etag", etag)
		require.Equal(t, int32(2), putAttempts.Load())
		require.Equal(t, int32(1), headAttempts.Load())
	})

	// 场景 3：连续 4 次全部 500 失败 -> 精确执行 4 次尝试（1 次初次 + 3 次重试）后返回错误
	t.Run("exhausts_all_3_retries_before_failing", func(t *testing.T) {
		var attempts atomic.Int32
		ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("bad gateway"))
		}))
		defer ossSrv.Close()

		settings := newTestOSSSettingRepo()
		ossSvc := NewOSSStorageService(settings, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
		ossSvc.SetHTTPClient(ossSrv.Client())
		ossSvc.SetPutOutputRetryBackoffForTest(time.Millisecond)

		_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
			Enabled:         true,
			Region:          "oss-cn-hangzhou",
			Bucket:          "yingzo-bucket",
			AccessKeyID:     "ak",
			AccessKeySecret: "sk",
			Endpoint:        ossSrv.URL,
		})
		require.NoError(t, err)

		_, err = ossSvc.PutOutputObject(context.Background(), "transit/outputs/2026/12/17/1/fail.mp4", "video/mp4", []byte("abc"))
		require.Error(t, err)
		require.Equal(t, int32(4), attempts.Load(), "must attempt initial put + 3 retries = 4 total attempts")
	})
}
