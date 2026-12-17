//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestKling45Preview_CatalogAndAccountDefaults(t *testing.T) {
	spec, ok := GetBuiltinVideoModelSpec("kling-4.5-preview")
	require.True(t, ok)
	require.Equal(t, VideoModelKling45Preview, spec.ID)
	require.Equal(t, "kling", spec.Family)
	require.Equal(t, VideoBillingModePerSecond, spec.BillingMode)
	require.Equal(t, 4, spec.MinDuration)
	require.Equal(t, 45, spec.MaxDuration)
	require.Equal(t, "1080p", spec.DefaultResolution)
	require.Equal(t, []string{"480p", "1080p"}, spec.Resolutions)
	require.NotContains(t, spec.Ratios, "adaptive")
	require.True(t, spec.SupportsDraftMode)
	require.False(t, spec.SupportsRetake)
	require.True(t, spec.SupportsAudio)
	require.Equal(t, 0, spec.MaxRefImages)
	require.Equal(t, 0, spec.MaxRefVideos)
	require.Equal(t, 0, spec.MaxRefAudios)

	for _, alias := range []string{"kling-4.5", "kling-4-5-preview", "kling_4_5_preview", "kling4.5"} {
		resolved, found := GetBuiltinVideoModelSpec(alias)
		require.True(t, found, "alias %s should resolve", alias)
		require.Equal(t, VideoModelKling45Preview, resolved.ID)
	}

	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})

	acc, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "Kling-4.5-Primary",
		Modality:    MediaModalityVideo,
		AdapterType: VideoAdapterMaiTokenKling,
		APIKey:      "sk-kling-key",
	})
	require.NoError(t, err)
	require.Equal(t, "https://api.mai-token.com", acc.BaseURL)
	require.Len(t, acc.SupportedModels, 1)
	require.Equal(t, VideoModelKling45Preview, acc.SupportedModels[0].LogicalModel)
	require.Equal(t, VideoModelKling45Preview, acc.SupportedModels[0].UpstreamModel)
	require.Equal(t, []string{"480p", "1080p"}, acc.SupportedModels[0].AllowedResolutions)

	catalogModels := AggregateActiveVideoCatalogModels([]MediaAccountRecord{*acc})
	require.Len(t, catalogModels, 1)
	cm := catalogModels[0]
	require.Equal(t, VideoModelKling45Preview, cm.ID)
	require.True(t, cm.SupportsDraftMode)
	require.False(t, cm.SupportsRetake)
	require.Equal(t, []any{"text", "endFrameOptional"}, cm.Mode)
	require.Len(t, cm.DurationResolutionMap, 1)
	require.Equal(t, makeIntRange(4, 45), cm.DurationResolutionMap[0].Duration)
	require.Equal(t, []string{"480p", "1080p"}, cm.DurationResolutionMap[0].Resolution)
	require.Equal(t, []string{"16:9", "4:3", "1:1", "3:4", "9:16", "21:9"}, cm.DurationResolutionMap[0].Ratio)
	for _, r := range cm.Rules {
		require.NotEqual(t, "seed", r["field"], "kling-4.5-preview catalog rules must not expose unsupported seed field")
	}
}

func TestKling45Preview_ValidationRules(t *testing.T) {
	// 1. 常规正片仅支持 1080p
	require.Error(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input:    MediaTaskInput{Prompt: "sunset"},
		Params:   map[string]any{"resolution": "480p"},
	}, true))
	require.Error(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input:    MediaTaskInput{Prompt: "sunset"},
		Params:   map[string]any{"resolution": "720p"},
	}, true))

	// 2. 样片模式仅支持 480p（可省略）
	require.NoError(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input:    MediaTaskInput{Prompt: "sunset"},
		Params:   map[string]any{"draft": true},
	}, true))
	require.Error(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input:    MediaTaskInput{Prompt: "sunset"},
		Params:   map[string]any{"draft": true, "resolution": "1080p"},
	}, true))

	// 3. 拒绝 adaptive 画幅、越界时长、参考图/视频/音频、孤立尾帧
	require.Error(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input:    MediaTaskInput{Prompt: "sunset"},
		Params:   map[string]any{"resolution": "1080p", "ratio": "adaptive"},
	}, true))
	require.Error(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input:    MediaTaskInput{Prompt: "sunset"},
		Params:   map[string]any{"resolution": "1080p", "duration": 46},
	}, true))
	require.Error(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input:    MediaTaskInput{Prompt: "sunset", InputObjectKeys: []string{"http://127.0.0.1/ref.png"}},
		Params:   map[string]any{"resolution": "1080p"},
	}, true))
	require.Error(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input:    MediaTaskInput{Prompt: "sunset", LastFrameKey: "http://127.0.0.1/last.png"},
		Params:   map[string]any{"resolution": "1080p"},
	}, true))

	// 4. 样片转正禁止混传 prompt / ratio / duration / draft=true / 非 1080p
	require.NoError(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Params:   map[string]any{"draft_task_id": "med_draft_1", "resolution": "1080p"},
	}, true))
	require.Error(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input:    MediaTaskInput{Prompt: "should reject"},
		Params:   map[string]any{"draft_task_id": "med_draft_1", "resolution": "1080p"},
	}, true))
	require.Error(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Params:   map[string]any{"draft_task_id": "med_draft_1", "resolution": "480p"},
	}, true))
	require.Error(t, ValidateUnifiedVideoRequest(CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Params:   map[string]any{"draft_task_id": "med_draft_1", "duration": 10},
	}, true))
}

func TestKling45Preview_FirstAndLastFrame_1080p_EndToEnd(t *testing.T) {
	var capturedBody map[string]any
	var mu sync.Mutex

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("kling-1080p-video-bytes"))
	}))
	defer cdnSrv.Close()

	klingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			require.Equal(t, "Bearer sk-kling-1080", r.Header.Get("Authorization"))
			raw, _ := io.ReadAll(r.Body)
			mu.Lock()
			_ = json.Unmarshal(raw, &capturedBody)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task_kling_1080_1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/task_kling_1080_1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":             "task_kling_1080_1",
				"object":         "video",
				"model":          "kling-4.5-preview",
				"status":         "completed",
				"progress":       100,
				"resolution":     "1080p",
				"ratio":          "21:9",
				"seconds":        "12",
				"video_url":      cdnSrv.URL + "/kling-1080.mp4",
				"last_frame_url": cdnSrv.URL + "/last-frame.png",
				"usage": map[string]any{
					"output_video_duration": 12,
					"billing_seconds":       12,
					"video_count":           1,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer klingSrv.Close()

	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(klingSrv.Client())

	_, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "Kling-Main",
		Modality:          MediaModalityVideo,
		AdapterType:       VideoAdapterMaiTokenKling,
		BaseURL:           klingSrv.URL,
		APIKey:            "sk-kling-1080",
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, nil, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-kling-1080", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input: MediaTaskInput{
			Prompt:        "人物从客厅缓步走到花园",
			FirstFrameKey: cdnSrv.URL + "/first.png",
			LastFrameKey:  cdnSrv.URL + "/last.png",
		},
		Params: map[string]any{
			"resolution":        "1080p",
			"ratio":             "21:9",
			"duration":          12,
			"generate_audio":    true,
			"return_last_frame": true,
		},
	})
	require.NoError(t, err)
	require.False(t, created.Draft)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))

	mu.Lock()
	require.Equal(t, "kling-4.5-preview", capturedBody["model"])
	require.Equal(t, "1080p", capturedBody["resolution"])
	require.Equal(t, "21:9", capturedBody["ratio"])
	require.EqualValues(t, 12, capturedBody["duration"])
	require.Equal(t, true, capturedBody["generate_audio"])
	require.Equal(t, true, capturedBody["return_last_frame"])
	require.Nil(t, capturedBody["omni_reference_task_type"])
	require.Nil(t, capturedBody["seed"])
	require.Nil(t, capturedBody["draft"])
	content, ok := capturedBody["content"].([]any)
	require.True(t, ok)
	require.Len(t, content, 3)
	require.Equal(t, "first_frame", content[1].(map[string]any)["role"])
	require.Equal(t, "last_frame", content[2].(map[string]any)["role"])
	mu.Unlock()

	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	// 12 秒 * 1.20 元/秒 = 14.40 CNY
	require.InDelta(t, 14.40, doneTask.ActualCost, 1e-6)
	pub := ToPublicVideoTaskView(doneTask)
	require.Equal(t, cdnSrv.URL+"/kling-1080.mp4", pub.VideoURL)
	require.Equal(t, cdnSrv.URL+"/last-frame.png", pub.LastFrameURL)
	require.Nil(t, pub.Draft)
}

func TestKling45Preview_Draft480p_ThenUpgradeTo1080p_LockedSameAccountAndSingleUse(t *testing.T) {
	var failNextUpgrade atomic.Bool
	var lastUpgradeBody map[string]any
	var lastUpgradeAuth string
	var mu sync.Mutex

	klingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			if draftID, ok := body["draft_task_id"].(string); ok && draftID != "" {
				mu.Lock()
				lastUpgradeBody = body
				lastUpgradeAuth = r.Header.Get("Authorization")
				mu.Unlock()
				if failNextUpgrade.Swap(false) {
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(`{"error":{"message":"temporary upstream failure"}}`))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"task_kling_final_1080","status":"queued"}`))
				return
			}
			// 第一步样片建单
			require.Equal(t, true, body["draft"])
			require.Equal(t, "480p", body["resolution"])
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task_kling_draft_480","status":"queued","draft":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/task_kling_draft_480":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "task_kling_draft_480",
				"status":     "completed",
				"progress":   100,
				"resolution": "480p",
				"ratio":      "16:9",
				"seconds":    "10",
				"video_url":  "http://127.0.0.1/draft-480.mp4",
				"draft": map[string]any{
					"is_draft":           true,
					"can_upgrade":        true,
					"upgrade_expires_at": time.Now().UTC().Add(7 * 24 * time.Hour).Format(time.RFC3339),
				},
				"usage": map[string]any{
					"output_video_duration": 10,
					"billing_seconds":       10,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/task_kling_final_1080":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "task_kling_final_1080",
				"status":     "completed",
				"progress":   100,
				"resolution": "1080p",
				"ratio":      "16:9",
				"seconds":    "10",
				"video_url":  "http://127.0.0.1/final-1080.mp4",
				"usage": map[string]any{
					"output_video_duration": 10,
					"billing_seconds":       10,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer klingSrv.Close()

	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(klingSrv.Client())

	// 账号 1 初始优先级最高，用于生成 480p 样片
	acc1, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "Kling-Acc-1",
		Modality:          MediaModalityVideo,
		AdapterType:       VideoAdapterMaiTokenKling,
		BaseURL:           klingSrv.URL,
		APIKey:            "sk-kling-acc-1",
		Priority:          10,
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
	})
	require.NoError(t, err)

	// 账号 2 随后添加，优先级更高（Priority=1），验证转正不会被调度到账号 2
	_, err = accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:              "Kling-Acc-2",
		Modality:          MediaModalityVideo,
		AdapterType:       VideoAdapterMaiTokenKling,
		BaseURL:           klingSrv.URL,
		APIKey:            "sk-kling-acc-2",
		Priority:          20,
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, nil, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(klingSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	// 第一步：提交 480p 样片（省略 resolution 应自动归一化为 480p）
	draftCreated, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-kling-draft-1", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Input:    MediaTaskInput{Prompt: "金属手表微距展示"},
		Params:   map[string]any{"draft": true, "duration": 10, "ratio": "16:9", "generate_audio": true},
	})
	require.NoError(t, err)
	require.True(t, draftCreated.Draft)
	// 10s * 0.40 = 4.00 CNY
	require.InDelta(t, 4.00, draftCreated.EstimatedCost, 1e-6)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), draftCreated.TaskID))
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), draftCreated.TaskID))

	draftDone, err := svc.GetTask(context.Background(), 1, draftCreated.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, draftDone.Status)
	require.InDelta(t, 4.00, draftDone.ActualCost, 1e-6)
	require.NotNil(t, draftDone.MediaAccountID)
	require.Equal(t, acc1.ID, *draftDone.MediaAccountID)
	draftView := ToPublicVideoTaskView(draftDone)
	require.NotNil(t, draftView.Draft)
	require.True(t, draftView.Draft.IsDraft)
	require.True(t, draftView.Draft.CanUpgrade)
	require.Equal(t, 10, draftView.Draft.DurationSeconds)

	// 即使将账号 1 优先级调低（Priority=99），转正也必须锁定源账号 1
	_, err = accSvc.Update(context.Background(), acc1.ID, UpdateMediaAccountInput{
		Name:        acc1.Name,
		Modality:    MediaModalityVideo,
		AdapterType: VideoAdapterMaiTokenKling,
		BaseURL:     acc1.BaseURL,
		Priority:    99,
	})
	require.NoError(t, err)

	// 跨用户尝试转正被拒绝
	_, err = svc.CreateTask(context.Background(), 2, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-cross-user", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Params:   map[string]any{"draft_task_id": draftCreated.TaskID, "resolution": "1080p"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "DRAFT_TASK_NOT_FOUND")

	// 转正报价按源样片实际秒数（10s）× 1080p（1.20）= 12.00 CNY
	quoteRes, err := svc.Quote(context.Background(), MediaQuoteRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Params:   map[string]any{"draft_task_id": draftCreated.TaskID, "resolution": "1080p"},
	})
	require.NoError(t, err)
	require.InDelta(t, 12.00, quoteRes.EstimatedCost, 1e-6)

	// 模拟首次转正上游 500 失败 -> 自动释放样片锁，允许重试
	failNextUpgrade.Store(true)
	failedUpgrade, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-upgrade-fail", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Params:   map[string]any{"draft_task_id": draftCreated.TaskID, "resolution": "1080p"},
	})
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), failedUpgrade.TaskID))
	failedTask, err := svc.GetTask(context.Background(), 1, failedUpgrade.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, failedTask.Status)

	// 再次发起转正应成功，并严格命中账号 1 的 Key 与纯净载荷
	upgradeCreated, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-upgrade-ok", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Params:   map[string]any{"draft_task_id": draftCreated.TaskID, "resolution": "1080p"},
	})
	require.NoError(t, err)
	require.InDelta(t, 12.00, upgradeCreated.EstimatedCost, 1e-6)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), upgradeCreated.TaskID))
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), upgradeCreated.TaskID))

	mu.Lock()
	require.Equal(t, "Bearer sk-kling-acc-1", lastUpgradeAuth, "draft upgrade MUST lock the exact same upstream account key")
	require.Equal(t, "kling-4.5-preview", lastUpgradeBody["model"])
	require.Equal(t, "task_kling_draft_480", lastUpgradeBody["draft_task_id"])
	require.Equal(t, "1080p", lastUpgradeBody["resolution"])
	require.Nil(t, lastUpgradeBody["content"])
	require.Nil(t, lastUpgradeBody["ratio"])
	require.Nil(t, lastUpgradeBody["duration"])
	require.Nil(t, lastUpgradeBody["draft"])
	require.Nil(t, lastUpgradeBody["generate_audio"])
	mu.Unlock()

	upgradeDone, err := svc.GetTask(context.Background(), 1, upgradeCreated.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, upgradeDone.Status)
	require.InDelta(t, 12.00, upgradeDone.ActualCost, 1e-6)
	upgradeView := ToPublicVideoTaskView(upgradeDone)
	require.Equal(t, "http://127.0.0.1/final-1080.mp4", upgradeView.VideoURL)
	require.NotNil(t, upgradeView.Draft)
	require.Equal(t, draftCreated.TaskID, upgradeView.Draft.SourceDraftTaskID)

	// 同一条样片不可重复转正
	_, err = svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-upgrade-dup", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    VideoModelKling45Preview,
		Params:   map[string]any{"draft_task_id": draftCreated.TaskID, "resolution": "1080p"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "DRAFT_TASK_ALREADY_UPGRADED")
}
