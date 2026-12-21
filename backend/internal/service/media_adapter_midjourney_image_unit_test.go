//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service/midjourney"
	"github.com/stretchr/testify/require"
)

type fakeMidjourneyBridgeClient struct {
	mu              sync.Mutex
	imagineCalls    []fakeMJImagineCall
	upscaleCalls    []fakeMJUpscaleCall
	cancelledIDs    []string
	closedAccounts  []int64
	closedAll       bool
	snapshots       map[string]*midjourney.BridgeTaskSnapshot
	downloadBytes   []byte
	downloadMime    string
	downloadW       int
	downloadH       int
	downloadErr     error
	submitImagineFn func(ctx context.Context, creds midjourney.AccountCredentials, req midjourney.ImagineRequest) (string, error)
	submitUpscaleFn func(ctx context.Context, creds midjourney.AccountCredentials, req midjourney.Upscale4KRequest) (string, error)
	testConnFn      func(ctx context.Context, creds midjourney.AccountCredentials) (*midjourney.ConnectionTestResult, error)
	nextSeq         int
}

type fakeMJImagineCall struct {
	Creds midjourney.AccountCredentials
	Req   midjourney.ImagineRequest
}

type fakeMJUpscaleCall struct {
	Creds midjourney.AccountCredentials
	Req   midjourney.Upscale4KRequest
}

func newFakeMidjourneyBridgeClient(t *testing.T) *fakeMidjourneyBridgeClient {
	t.Helper()
	return &fakeMidjourneyBridgeClient{
		snapshots:     make(map[string]*midjourney.BridgeTaskSnapshot),
		downloadBytes: encodeSolidTestPNG(t, 2048, 2048),
		downloadMime:  "image/png",
		downloadW:     2048,
		downloadH:     2048,
	}
}

func (f *fakeMidjourneyBridgeClient) SubmitImagine(ctx context.Context, creds midjourney.AccountCredentials, req midjourney.ImagineRequest) (string, error) {
	f.mu.Lock()
	f.imagineCalls = append(f.imagineCalls, fakeMJImagineCall{Creds: creds, Req: req})
	fn := f.submitImagineFn
	f.nextSeq++
	id := "mj_img_" + time.Now().Format("150405") + "_" + string(rune('a'+f.nextSeq%26))
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, creds, req)
	}
	f.mu.Lock()
	f.snapshots[id] = &midjourney.BridgeTaskSnapshot{
		TaskID:    id,
		AccountID: creds.AccountID,
		Action:    midjourney.ActionImagine,
		Status:    midjourney.TaskStatusRunning,
		Progress:  20,
		Stage:     midjourney.StageGenerating,
	}
	f.mu.Unlock()
	return id, nil
}

func (f *fakeMidjourneyBridgeClient) SubmitUpscale4K(ctx context.Context, creds midjourney.AccountCredentials, req midjourney.Upscale4KRequest) (string, error) {
	f.mu.Lock()
	f.upscaleCalls = append(f.upscaleCalls, fakeMJUpscaleCall{Creds: creds, Req: req})
	fn := f.submitUpscaleFn
	f.nextSeq++
	id := "mj_up_" + time.Now().Format("150405") + "_" + string(rune('a'+f.nextSeq%26))
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, creds, req)
	}
	f.mu.Lock()
	f.snapshots[id] = &midjourney.BridgeTaskSnapshot{
		TaskID:    id,
		AccountID: creds.AccountID,
		Action:    midjourney.ActionUpscale4K,
		Status:    midjourney.TaskStatusRunning,
		Progress:  50,
		Stage:     midjourney.StageUpscaling4K,
	}
	f.mu.Unlock()
	return id, nil
}

func (f *fakeMidjourneyBridgeClient) GetTask(taskID string) (*midjourney.BridgeTaskSnapshot, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	snap, ok := f.snapshots[taskID]
	if !ok || snap == nil {
		return nil, false
	}
	cp := *snap
	if snap.UButtons != nil {
		cp.UButtons = make(map[int]string, len(snap.UButtons))
		for k, v := range snap.UButtons {
			cp.UButtons[k] = v
		}
	}
	return &cp, true
}

func (f *fakeMidjourneyBridgeClient) SetSnapshot(taskID string, snap *midjourney.BridgeTaskSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snapshots[taskID] = snap
}

func (f *fakeMidjourneyBridgeClient) CancelTask(taskID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelledIDs = append(f.cancelledIDs, taskID)
	if s, ok := f.snapshots[taskID]; ok {
		s.Status = midjourney.TaskStatusCancelled
	}
}

func (f *fakeMidjourneyBridgeClient) TestConnection(ctx context.Context, creds midjourney.AccountCredentials) (*midjourney.ConnectionTestResult, error) {
	if f.testConnFn != nil {
		return f.testConnFn(ctx, creds)
	}
	return &midjourney.ConnectionTestResult{
		OK:             true,
		LatencyMS:      42,
		HTTPStatus:     http.StatusOK,
		Message:        "Discord 频道与 Midjourney imagine 命令连通正常",
		DetectedModels: []string{ImageModelMidjourneyV9},
	}, nil
}

func (f *fakeMidjourneyBridgeClient) DownloadImage(_ context.Context, _ midjourney.AccountCredentials, _ string) ([]byte, string, int, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.downloadErr != nil {
		return nil, "", 0, 0, f.downloadErr
	}
	return append([]byte(nil), f.downloadBytes...), f.downloadMime, f.downloadW, f.downloadH, nil
}

func (f *fakeMidjourneyBridgeClient) CloseAccount(accountID int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closedAccounts = append(f.closedAccounts, accountID)
}

func (f *fakeMidjourneyBridgeClient) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closedAll = true
}

// dueAwareMemMediaTaskRepo 扩展 memMediaTaskRepo 以真实支持 ListDueTasks（按 created_at ASC）。
type dueAwareMemMediaTaskRepo struct {
	*memMediaTaskRepo
}

func newDueAwareMemMediaTaskRepo() *dueAwareMemMediaTaskRepo {
	return &dueAwareMemMediaTaskRepo{memMediaTaskRepo: newMemMediaTaskRepo()}
}

func (r *dueAwareMemMediaTaskRepo) ListDueTasks(_ context.Context, now time.Time, limit int) ([]MediaTaskRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]MediaTaskRecord, 0, len(r.tasks))
	for _, t := range r.tasks {
		if t.Status != MediaTaskStatusQueued && t.Status != MediaTaskStatusSubmitted && t.Status != MediaTaskStatusRunning {
			continue
		}
		if t.NextPollAt != nil && t.NextPollAt.After(now) {
			continue
		}
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func TestMidjourneyV9_AccountConfigValidationCatalogAndPricing(t *testing.T) {
	ctx := context.Background()
	taskRepo := newDueAwareMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo.memMediaTaskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	fakeClient := newFakeMidjourneyBridgeClient(t)
	accSvc.SetImageAdapter(ImageAdapterMidjourney, NewMidjourneyImageAdapter(fakeClient))

	// 1. 极简配置参数校验：缺少/非法 server_id、channel_id、非法 proxy_url、禁止 forward_url
	_, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-Bad-Server",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "discord-secret-token-1",
		Extra:       map[string]any{"server_id": "abc", "channel_id": "222333444"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "INVALID_SERVER_ID")

	_, err = accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-Bad-Channel",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "discord-secret-token-1",
		Extra:       map[string]any{"server_id": "111222333"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "INVALID_CHANNEL_ID")

	_, err = accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-Bad-Proxy",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "discord-secret-token-1",
		Extra:       map[string]any{"server_id": "111222333", "channel_id": "222333444", "proxy_url": "ftp://127.0.0.1:7890"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "INVALID_PROXY_URL")

	_, err = accSvc.Create(ctx, CreateMediaAccountInput{
		Name:              "MJ-Forward-Forbidden",
		Modality:          MediaModalityImage,
		AdapterType:       ImageAdapterMidjourney,
		APIKey:            "discord-secret-token-1",
		OutputStorageRule: MediaOutputStorageRuleForwardURL,
		Extra:             map[string]any{"server_id": "111222333", "channel_id": "222333444"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "INVALID_OUTPUT_STORAGE_RULE")

	// 2. 合法创建：base_url 留空、并发默认 3、强制 follow_global、支持 socks5 代理
	created, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-Account-1",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		BaseURL:     "",
		APIKey:      "discord-secret-token-1",
		Extra: map[string]any{
			"server_id":  "123456789012345678",
			"channel_id": "987654321098765432",
			"proxy_url":  "socks5://127.0.0.1:1080",
		},
	})
	require.NoError(t, err)
	require.Equal(t, "", created.BaseURL)
	require.Equal(t, 3, created.ConcurrencyLimit)
	require.Equal(t, MediaOutputStorageRuleFollowGlobal, created.OutputStorageRule)
	require.False(t, created.ShouldForwardOutputURL())
	require.Equal(t, "123456789012345678", created.Extra["server_id"])
	require.Equal(t, "987654321098765432", created.Extra["channel_id"])
	require.Equal(t, "socks5://127.0.0.1:1080", created.Extra["proxy_url"])
	require.Len(t, created.SupportedModels, 1)
	require.Equal(t, ImageModelMidjourneyV9, created.SupportedModels[0].LogicalModel)

	// 3. TestDraft 编辑态留空 api_key 复用已存加密 Token 并透传 extra
	var probedCreds midjourney.AccountCredentials
	fakeClient.testConnFn = func(_ context.Context, creds midjourney.AccountCredentials) (*midjourney.ConnectionTestResult, error) {
		probedCreds = creds
		return &midjourney.ConnectionTestResult{
			OK:             true,
			LatencyMS:      18,
			HTTPStatus:     http.StatusOK,
			Message:        "ok",
			DetectedModels: []string{ImageModelMidjourneyV9},
		}, nil
	}
	probeRes, err := accSvc.TestDraft(ctx, TestMediaAccountInput{
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		AccountID:   created.ID,
		Extra:       map[string]any{"proxy_url": "http://127.0.0.1:7890"},
	})
	require.NoError(t, err)
	require.True(t, probeRes.OK)
	require.Equal(t, "discord-secret-token-1", probedCreds.Token)
	require.Equal(t, "123456789012345678", probedCreds.ServerID)
	require.Equal(t, "987654321098765432", probedCreds.ChannelID)
	require.Equal(t, "http://127.0.0.1:7890", probedCreds.ProxyURL)

	// 4. 更新清空 proxy_url 改为直连，并触发 CloseAccount 重建连接
	updated, err := accSvc.Update(ctx, created.ID, UpdateMediaAccountInput{
		Name:        "MJ-Account-1-Direct",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		Extra: map[string]any{
			"server_id":  "123456789012345678",
			"channel_id": "987654321098765432",
			"proxy_url":  "",
		},
	})
	require.NoError(t, err)
	_, hasProxy := updated.Extra["proxy_url"]
	require.False(t, hasProxy)
	require.Contains(t, fakeClient.closedAccounts, created.ID)

	// 5. 验证 Admin Catalog、App Catalog 与 YingzoPricingService 管理端定价目录
	adminCat := GetMediaAccountAdminCatalogByModality(MediaModalityImage)
	require.Len(t, adminCat.ImageAdapters, 4)
	require.Equal(t, ImageAdapterMidjourney, adminCat.ImageAdapters[3].Type)
	require.Equal(t, "", adminCat.ImageAdapters[3].DefaultBaseURL)
	require.Equal(t, []string{ImageModelMidjourneyV9}, adminCat.ImageAdapters[3].DefaultModels)
	require.Len(t, adminCat.ImageModels, 3)
	require.Equal(t, ImageModelMidjourneyV9, adminCat.ImageModels[2].ID)
	require.Equal(t, ImageBillingModePerRequest, adminCat.ImageModels[2].BillingMode)

	pricingSvc := NewYingzoPricingService(newTestOSSSettingRepo(), nil, nil, nil, nil, accSvc, nil, nil)
	adminPricing, err := pricingSvc.GetAdminCatalogAndConfig(ctx)
	require.NoError(t, err)
	var mjPricingItem *YingzoAdminImageModelItem
	for i := range adminPricing.ImageModels {
		if adminPricing.ImageModels[i].ID == ImageModelMidjourneyV9 {
			mjPricingItem = &adminPricing.ImageModels[i]
			break
		}
	}
	require.NotNil(t, mjPricingItem)
	require.Equal(t, "Midjourney V9", mjPricingItem.Label)
	require.Equal(t, []string{"1K", "4K"}, mjPricingItem.Resolutions)
	require.False(t, mjPricingItem.SupportsRefPricing)
	require.False(t, mjPricingItem.SupportsLayer)

	mediaSvc := NewMediaTaskService(taskRepo, nil, nil, nil, nil, nil, nil)
	mediaSvc.SetMediaAccountService(accSvc)
	mediaSvc.SetYingzoPricingService(pricingSvc)
	appCat, err := mediaSvc.GetAppCatalog(ctx)
	require.NoError(t, err)
	var mjAppModel *CatalogMediaModel
	for i := range appCat.ImageModels {
		if appCat.ImageModels[i].ID == ImageModelMidjourneyV9 {
			mjAppModel = &appCat.ImageModels[i]
			break
		}
	}
	require.NotNil(t, mjAppModel)
	require.Equal(t, "Midjourney V9", mjAppModel.Label)
	require.True(t, mjAppModel.SupportsGridUpscale)
	require.Equal(t, []string{"1K"}, mjAppModel.ImageSizes)
	require.Equal(t, []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"}, mjAppModel.ImageRatios)
	require.Empty(t, mjAppModel.Rules)
	require.Contains(t, mjAppModel.PricingSummary, "四宫格生图(1K)")
	require.Contains(t, mjAppModel.PricingSummary, "选图放大(4K)")
}

func TestMidjourneyV9_PromptFilterAndRequestValidation(t *testing.T) {
	ctx := context.Background()
	fakeClient := newFakeMidjourneyBridgeClient(t)
	adapter := NewMidjourneyImageAdapter(fakeClient)

	creds := VideoAccountCredentials{
		AccountID:   1,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "discord-token-secret",
		Extra: map[string]any{
			"server_id":  "111222333",
			"channel_id": "444555666",
		},
	}

	// 1. 首轮提交：严格过滤用户提示词内所有 --* / — 参数，仅保留干净提示词 + ratio
	res, err := adapter.Submit(ctx, creds, &UnifiedImageJobSpec{
		Action:             "generate",
		LogicalModel:       ImageModelMidjourneyV9,
		UpstreamModel:      ImageModelMidjourneyV9,
		Prompt:             "cyberpunk neon cat --fast --hd --v 6.1 --chaos 80 —ar 16:9 --stylize 500 --oref https://evil.example/ref.png",
		Ratio:              "16:9",
		ReferenceImageURLs: []string{"https://oss.example.com/ref1.png"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, res.UpstreamTaskID)
	require.Len(t, fakeClient.imagineCalls, 1)
	require.Equal(t, "cyberpunk neon cat", fakeClient.imagineCalls[0].Req.Prompt)
	require.Equal(t, "16:9", fakeClient.imagineCalls[0].Req.AspectRatio)
	require.Equal(t, []string{"https://oss.example.com/ref1.png"}, fakeClient.imagineCalls[0].Req.ReferenceImageURLs)

	// 2. 纯参数提示词清洗后为空 -> 返回 400 INVALID_PROMPT 且不 failover
	_, err = adapter.Submit(ctx, creds, &UnifiedImageJobSpec{
		Action:        "generate",
		LogicalModel:  ImageModelMidjourneyV9,
		UpstreamModel: ImageModelMidjourneyV9,
		Prompt:        "--fast --hd --v 9",
	})
	require.Error(t, err)
	var upErr *UpstreamVideoError
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, http.StatusBadRequest, upErr.HTTPStatus)
	require.False(t, upErr.ShouldFailover)

	// 3. ValidateUnifiedImageRequest 校验规则
	// 首轮拒绝 4K / 2K / n>1 / layer / 非法比例
	require.Error(t, ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "a dog"},
		Params:   map[string]any{"size": "4K"},
	}, false))
	require.Error(t, ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "a dog"},
		Params:   map[string]any{"n": 2},
	}, false))
	require.Error(t, ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "a dog"},
		Params:   map[string]any{"ratio": "4:5"},
	}, false))

	// 二阶段 upscale 允许 prompt 为空，校验 source_task_id 和 upscale_index (1..4)
	require.NoError(t, ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{},
		Params:   map[string]any{"source_task_id": "med_grid_1", "upscale_index": 2},
	}, false))
	require.Error(t, ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{},
		Params:   map[string]any{"source_task_id": "med_grid_1", "upscale_index": 5},
	}, false))
	require.Error(t, ValidateUnifiedImageRequest(CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelSeedream55,
		Input:    MediaTaskInput{},
		Params:   map[string]any{"source_task_id": "med_grid_1", "upscale_index": 1},
	}, false))
}

func TestMidjourneyV9_EndToEndGridMultiUpscale_OSSAndBilling(t *testing.T) {
	ctx := context.Background()
	taskRepo := newDueAwareMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo.memMediaTaskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	fakeClient := newFakeMidjourneyBridgeClient(t)
	accSvc.SetImageAdapter(ImageAdapterMidjourney, NewMidjourneyImageAdapter(fakeClient))

	// 创建 2 个账号：Acc1 优先级更高，用于验证后续放大强制锁 Acc1
	acc1, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:             "MJ-Acc-1",
		Modality:         MediaModalityImage,
		AdapterType:      ImageAdapterMidjourney,
		APIKey:           "SECRET_DISCORD_TOKEN_ACC1",
		ConcurrencyLimit: 3,
		Priority:         10,
		Extra:            map[string]any{"server_id": "100001", "channel_id": "200001", "proxy_url": "http://127.0.0.1:7890"},
	})
	require.NoError(t, err)
	acc2, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:             "MJ-Acc-2",
		Modality:         MediaModalityImage,
		AdapterType:      ImageAdapterMidjourney,
		APIKey:           "SECRET_DISCORD_TOKEN_ACC2",
		ConcurrencyLimit: 3,
		Priority:         50,
		Extra:            map[string]any{"server_id": "100002", "channel_id": "200002"},
	})
	require.NoError(t, err)

	// 配置自定义三档定价（1K=0.35, 4K=0.75）
	settingRepo := newTestOSSSettingRepo()
	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, accSvc, nil, nil)
	cfg := pricingSvc.GetConfig(ctx)
	cfg.Tiers[YingzoTierDefault].Images[ImageModelMidjourneyV9] = YingzoImageModelPricing{
		ResolutionPrices: map[string]float64{"1K": 0.35, "4K": 0.75},
	}
	_, err = pricingSvc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)

	userID := int64(42)
	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[userID] = 10.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	ossSvc, ossSrv := newTestOSSServiceForVideo(t)
	defer ossSrv.Close()
	mediaSvc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, nil, nil)
	mediaSvc.SetMediaAccountService(accSvc)
	mediaSvc.SetYingzoPricingService(pricingSvc)

	ledger := BillingLedgerContext{Scope: BillingLedgerScopePersonal, MemberUserID: userID}

	// 1. 询价：首轮 1K=0.35，放大 4K=0.75（兼容顶层 action 与 params.action）
	qGen, err := mediaSvc.Quote(ctx, MediaQuoteRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Params:   map[string]any{"ratio": "16:9"},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.35, qGen.EstimatedCost, 1e-6)

	qUp, err := mediaSvc.Quote(ctx, MediaQuoteRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelMidjourneyV9,
		Params:   map[string]any{"source_task_id": "med_any", "upscale_index": 2},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.75, qUp.EstimatedCost, 1e-6)

	qUpViaParam, err := mediaSvc.Quote(ctx, MediaQuoteRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelMidjourneyV9,
		Params:   map[string]any{"action": "upscale", "source_task_id": "med_any", "upscale_index": 3},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.75, qUpViaParam.EstimatedCost, 1e-6)

	// 2. 创建首轮四宫格生图任务（含垫图 OSS object_key）
	gridResp, err := mediaSvc.CreateTask(ctx, userID, nil, ledger, "mj-grid-idem-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input: MediaTaskInput{
			Prompt:          "ancient temple in clouds --fast --hd --v 6",
			InputObjectKeys: []string{"transit/inputs/2026/12/21/42/ref.png"},
		},
		Params: map[string]any{"ratio": "16:9"},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.35, gridResp.EstimatedCost, 1e-6)

	// 推进提交
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, gridResp.TaskID))
	require.Len(t, fakeClient.imagineCalls, 1)
	require.Equal(t, acc1.ID, fakeClient.imagineCalls[0].Creds.AccountID)
	require.Equal(t, "ancient temple in clouds", fakeClient.imagineCalls[0].Req.Prompt)
	require.Equal(t, "16:9", fakeClient.imagineCalls[0].Req.AspectRatio)
	require.Len(t, fakeClient.imagineCalls[0].Req.ReferenceImageURLs, 1)
	require.Contains(t, fakeClient.imagineCalls[0].Req.ReferenceImageURLs[0], "transit/inputs/2026/12/21/42/ref.png")

	// 推进轮询（运行中 55%）
	gridTaskRec, err := taskRepo.GetTaskByID(ctx, gridResp.TaskID)
	require.NoError(t, err)
	fakeClient.SetSnapshot(gridTaskRec.UpstreamTaskID, &midjourney.BridgeTaskSnapshot{
		TaskID:    gridTaskRec.UpstreamTaskID,
		AccountID: acc1.ID,
		Action:    midjourney.ActionImagine,
		Status:    midjourney.TaskStatusRunning,
		Progress:  55,
		Stage:     midjourney.StageGenerating,
	})
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, gridResp.TaskID))
	runningView, err := mediaSvc.GetTask(ctx, userID, gridResp.TaskID)
	require.NoError(t, err)
	require.Equal(t, 55, runningView.Progress)

	// 推进轮询完成（带 Discord 内部 message_id / flags / u_buttons）
	fakeClient.SetSnapshot(gridTaskRec.UpstreamTaskID, &midjourney.BridgeTaskSnapshot{
		TaskID:    gridTaskRec.UpstreamTaskID,
		AccountID: acc1.ID,
		Action:    midjourney.ActionImagine,
		Status:    midjourney.TaskStatusSucceeded,
		Progress:  100,
		Stage:     midjourney.StageSucceeded,
		ImageURL:  "https://cdn.discordapp.com/attachments/200001/999001/grid.png",
		Width:     2048,
		Height:    2048,
		MessageID: "DISCORD_MSG_INTERNAL_999001",
		Flags:     64,
		UButtons: map[int]string{
			1: "MJ::JOB::upsample::1::secret-uuid-1",
			2: "MJ::JOB::upsample::2::secret-uuid-2",
			3: "MJ::JOB::upsample::3::secret-uuid-3",
			4: "MJ::JOB::upsample::4::secret-uuid-4",
		},
	})
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, gridResp.TaskID))

	// 验证 OSS 转存、按次 0.35 结算（不受 2048x2048 像素影响）与完全脱敏对外视图
	completedGrid, err := mediaSvc.GetTask(ctx, userID, gridResp.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, completedGrid.Status)
	require.InDelta(t, 0.35, completedGrid.ActualCost, 1e-6)
	require.Len(t, completedGrid.Outputs, 1)
	require.NotEmpty(t, completedGrid.Outputs[0].ObjectKey)
	require.NotContains(t, completedGrid.Outputs[0].DownloadURL, "cdn.discordapp.com")
	require.Contains(t, completedGrid.Outputs[0].DownloadURL, "transit/outputs/")

	pubGridView := ToPublicMediaTaskView(completedGrid)
	require.NotNil(t, pubGridView.Midjourney)
	require.Equal(t, "grid", pubGridView.Midjourney.Stage)
	require.True(t, pubGridView.Midjourney.CanUpscale)
	require.Equal(t, 4, pubGridView.Midjourney.GridCount)
	require.NotEmpty(t, pubGridView.Midjourney.ExpiresAt)
	rawGridJSON, err := json.Marshal(pubGridView)
	require.NoError(t, err)
	for _, secret := range []string{"DISCORD_MSG_INTERNAL_999001", "MJ::JOB::upsample", "SECRET_DISCORD_TOKEN", "200001", "100001", "cdn.discordapp.com"} {
		require.NotContains(t, string(rawGridJSON), secret, "public response must never leak %s", secret)
	}

	// 3. 把 Acc2 优先级调得比 Acc1 更高，验证二阶段放大依然严格锁定 Acc1 绝不换号
	_, err = accSvc.Update(ctx, acc2.ID, UpdateMediaAccountInput{
		Name:             "MJ-Acc-2-HigherPrio",
		Modality:         MediaModalityImage,
		AdapterType:      ImageAdapterMidjourney,
		ConcurrencyLimit: 5,
		Priority:         1,
		Extra:            map[string]any{"server_id": "100002", "channel_id": "200002"},
	})
	require.NoError(t, err)

	// 第一次选图放大：象限 2
	up2Resp, err := mediaSvc.CreateTask(ctx, userID, nil, ledger, "mj-up-2", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{},
		Params: map[string]any{
			"source_task_id": gridResp.TaskID,
			"upscale_index":  2,
		},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.75, up2Resp.EstimatedCost, 1e-6)

	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, up2Resp.TaskID))
	require.Len(t, fakeClient.upscaleCalls, 1)
	require.Equal(t, acc1.ID, fakeClient.upscaleCalls[0].Creds.AccountID, "upscale must strictly lock original account")
	require.Equal(t, "DISCORD_MSG_INTERNAL_999001", fakeClient.upscaleCalls[0].Req.SourceMessageID)
	require.Equal(t, 64, fakeClient.upscaleCalls[0].Req.SourceFlags)
	require.Equal(t, "MJ::JOB::upsample::2::secret-uuid-2", fakeClient.upscaleCalls[0].Req.UButtonCustomID)
	require.Equal(t, 2, fakeClient.upscaleCalls[0].Req.Index)

	up2Rec, _ := taskRepo.GetTaskByID(ctx, up2Resp.TaskID)
	fakeClient.downloadW, fakeClient.downloadH = 4096, 4096
	fakeClient.SetSnapshot(up2Rec.UpstreamTaskID, &midjourney.BridgeTaskSnapshot{
		TaskID:    up2Rec.UpstreamTaskID,
		AccountID: acc1.ID,
		Action:    midjourney.ActionUpscale4K,
		Status:    midjourney.TaskStatusSucceeded,
		Progress:  100,
		Stage:     midjourney.StageSucceeded,
		ImageURL:  "https://cdn.discordapp.com/attachments/200001/999002/up4k_2.png",
		Width:     4096,
		Height:    4096,
	})
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, up2Resp.TaskID))

	up2Done, err := mediaSvc.GetTask(ctx, userID, up2Resp.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, up2Done.Status)
	require.InDelta(t, 0.75, up2Done.ActualCost, 1e-6)
	up2View := ToPublicMediaTaskView(up2Done)
	require.NotNil(t, up2View.Midjourney)
	require.Equal(t, "upscaled", up2View.Midjourney.Stage)
	require.False(t, up2View.Midjourney.CanUpscale)
	require.Equal(t, gridResp.TaskID, up2View.Midjourney.SourceTaskID)
	require.Equal(t, 2, up2View.Midjourney.UpscaleIndex)

	// 父任务记录 upscaled_indices=[2] 且仍允许放大其他象限
	parentAfterUp2, err := mediaSvc.GetTask(ctx, userID, gridResp.TaskID)
	require.NoError(t, err)
	parentView2 := ToPublicMediaTaskView(parentAfterUp2)
	require.True(t, parentView2.Midjourney.CanUpscale)
	require.Equal(t, []int{2}, parentView2.Midjourney.UpscaledIndices)

	// 第二次选图放大同一四宫格：象限 4
	up4Resp, err := mediaSvc.CreateTask(ctx, userID, nil, ledger, "mj-up-4", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{},
		Params: map[string]any{
			"source_task_id": gridResp.TaskID,
			"upscale_index":  4,
		},
	})
	require.NoError(t, err)
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, up4Resp.TaskID))
	up4Rec, _ := taskRepo.GetTaskByID(ctx, up4Resp.TaskID)
	fakeClient.SetSnapshot(up4Rec.UpstreamTaskID, &midjourney.BridgeTaskSnapshot{
		TaskID:    up4Rec.UpstreamTaskID,
		AccountID: acc1.ID,
		Action:    midjourney.ActionUpscale4K,
		Status:    midjourney.TaskStatusSucceeded,
		Progress:  100,
		ImageURL:  "https://cdn.discordapp.com/attachments/200001/999004/up4k_4.png",
		Width:     4096,
		Height:    4096,
	})
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, up4Resp.TaskID))

	parentAfterUp4, err := mediaSvc.GetTask(ctx, userID, gridResp.TaskID)
	require.NoError(t, err)
	require.Equal(t, []int{2, 4}, ToPublicMediaTaskView(parentAfterUp4).Midjourney.UpscaledIndices)

	// 验证余额总扣减 = 0.35 + 0.75 + 0.75 = 1.85
	require.InDelta(t, 10.0-1.85, holdRepo.userBalances[userID], 1e-6)

	// 4. 校验 7 天窗口过期：动态 can_upscale=false 且新放大请求被拒绝
	parentAfterUp4.BillingMeta["midjourney"] = &MediaTaskMidjourneyMeta{
		Stage:           "grid",
		CanUpscale:      true,
		GridCount:       4,
		UpscaledIndices: []int{2, 4},
		ExpiresAt:       time.Now().UTC().Add(-1 * time.Hour).Format(time.RFC3339),
	}
	require.NoError(t, taskRepo.UpdateTaskState(ctx, parentAfterUp4))
	expiredParent, _ := mediaSvc.GetTask(ctx, userID, gridResp.TaskID)
	require.False(t, ToPublicMediaTaskView(expiredParent).Midjourney.CanUpscale)

	_, err = mediaSvc.CreateTask(ctx, userID, nil, ledger, "mj-up-expired", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelMidjourneyV9,
		Params:   map[string]any{"source_task_id": gridResp.TaskID, "upscale_index": 1},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "MIDJOURNEY_GRID_EXPIRED")
}

func TestMidjourneyV9_ConcurrencyQueueWaitLockedAccountAndWakeup(t *testing.T) {
	ctx := context.Background()
	taskRepo := newDueAwareMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo.memMediaTaskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	fakeClient := newFakeMidjourneyBridgeClient(t)
	accSvc.SetImageAdapter(ImageAdapterMidjourney, NewMidjourneyImageAdapter(fakeClient))

	// 单账号并发上限为 1
	acc1, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:             "MJ-Limited-1",
		Modality:         MediaModalityImage,
		AdapterType:      ImageAdapterMidjourney,
		APIKey:           "tok-1",
		ConcurrencyLimit: 1,
		Priority:         10,
		Extra:            map[string]any{"server_id": "1001", "channel_id": "2001"},
	})
	require.NoError(t, err)

	userID := int64(88)
	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[userID] = 20.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	ossSvc, ossSrv := newTestOSSServiceForVideo(t)
	defer ossSrv.Close()
	mediaSvc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, nil, nil)
	mediaSvc.SetMediaAccountService(accSvc)

	ledger := BillingLedgerContext{Scope: BillingLedgerScopePersonal, MemberUserID: userID}

	// 任务 1 与任务 2 同时创建
	t1, err := mediaSvc.CreateTask(ctx, userID, nil, ledger, "q-t1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "forest cabin"},
	})
	require.NoError(t, err)
	t2, err := mediaSvc.CreateTask(ctx, userID, nil, ledger, "q-t2", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "ocean sunset"},
	})
	require.NoError(t, err)

	// 任务 1 占满 Acc1 唯一并发槽位
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, t1.TaskID))
	rec1, _ := taskRepo.GetTaskByID(ctx, t1.TaskID)
	require.Equal(t, MediaTaskStatusSubmitted, rec1.Status)
	require.NotNil(t, rec1.MediaAccountID)
	require.Equal(t, acc1.ID, *rec1.MediaAccountID)

	// 任务 2 调度时池内健康账号全满并发：必须保持 queued 自动排队等待，绝不标为失败或退款
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, t2.TaskID))
	rec2, _ := taskRepo.GetTaskByID(ctx, t2.TaskID)
	require.Equal(t, MediaTaskStatusQueued, rec2.Status)
	require.Nil(t, rec2.MediaAccountID)
	require.Empty(t, rec2.ErrorCode)
	require.NotNil(t, rec2.NextPollAt)

	// 任务 1 完成释放槽位 -> 立刻唤醒排队中的任务 2
	fakeClient.SetSnapshot(rec1.UpstreamTaskID, &midjourney.BridgeTaskSnapshot{
		TaskID:    rec1.UpstreamTaskID,
		AccountID: acc1.ID,
		Action:    midjourney.ActionImagine,
		Status:    midjourney.TaskStatusSucceeded,
		Progress:  100,
		ImageURL:  "https://cdn.discordapp.com/attachments/2001/1/g1.png",
		MessageID: "MSG_Q1",
		Flags:     0,
		UButtons:  map[int]string{1: "U1_BTN"},
	})
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, t1.TaskID))

	// 验证 wakeCh 收到唤醒信号且任务 2 可立刻提交成功
	select {
	case <-mediaSvc.wakeCh:
	default:
		t.Fatal("expected wakeCh signal when account slot was released")
	}
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, t2.TaskID))
	rec2After, _ := taskRepo.GetTaskByID(ctx, t2.TaskID)
	require.Equal(t, MediaTaskStatusSubmitted, rec2After.Status)
	require.NotNil(t, rec2After.MediaAccountID)
	require.Equal(t, acc1.ID, *rec2After.MediaAccountID)

	// 添加空闲的 Acc2，并针对任务 1（绑定 Acc1）发起二阶段 4K 放大：
	// 此时 Acc1 正被任务 2 占满，放大任务绝不能 failover 到空闲 Acc2，必须保持 queued 等 Acc1 空闲！
	_, err = accSvc.Create(ctx, CreateMediaAccountInput{
		Name:             "MJ-Idle-2",
		Modality:         MediaModalityImage,
		AdapterType:      ImageAdapterMidjourney,
		APIKey:           "tok-2",
		ConcurrencyLimit: 5,
		Priority:         1,
		Extra:            map[string]any{"server_id": "1002", "channel_id": "2002"},
	})
	require.NoError(t, err)

	upTask, err := mediaSvc.CreateTask(ctx, userID, nil, ledger, "q-up1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelMidjourneyV9,
		Params:   map[string]any{"source_task_id": t1.TaskID, "upscale_index": 1},
	})
	require.NoError(t, err)
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, upTask.TaskID))
	upRecBusy, _ := taskRepo.GetTaskByID(ctx, upTask.TaskID)
	require.Equal(t, MediaTaskStatusQueued, upRecBusy.Status, "locked upscale task must queue instead of failing over to idle account")
	require.Empty(t, fakeClient.upscaleCalls)

	// 取消任务 2 释放 Acc1 槽位（同时验证 CancelTask 调用底层 Cancel）
	_, err = mediaSvc.CancelTask(ctx, userID, t2.TaskID)
	require.NoError(t, err)
	require.Contains(t, fakeClient.cancelledIDs, rec2After.UpstreamTaskID)

	// 槽位空出后，锁号放大任务在 Acc1 上立刻提交成功
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, upTask.TaskID))
	upRecSubmitted, _ := taskRepo.GetTaskByID(ctx, upTask.TaskID)
	require.Equal(t, MediaTaskStatusSubmitted, upRecSubmitted.Status)
	require.NotNil(t, upRecSubmitted.MediaAccountID)
	require.Equal(t, acc1.ID, *upRecSubmitted.MediaAccountID)
	require.Len(t, fakeClient.upscaleCalls, 1)
	require.Equal(t, acc1.ID, fakeClient.upscaleCalls[0].Creds.AccountID)

	// 若源账号 Acc1 被禁用，新的锁号放大任务必须失败并全额退款（绝不切到空闲 Acc2）
	disabled := MediaAccountStatusDisabled
	_, err = accSvc.UpdateStatus(ctx, acc1.ID, UpdateMediaAccountStatusInput{Status: &disabled})
	require.NoError(t, err)

	balBefore := holdRepo.userBalances[userID]
	upDisabled, err := mediaSvc.CreateTask(ctx, userID, nil, ledger, "q-up-disabled", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelMidjourneyV9,
		Params:   map[string]any{"source_task_id": t1.TaskID, "upscale_index": 1},
	})
	require.NoError(t, err)
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, upDisabled.TaskID))
	upDisabledRec, _ := taskRepo.GetTaskByID(ctx, upDisabled.TaskID)
	require.Equal(t, MediaTaskStatusFailed, upDisabledRec.Status)
	require.Equal(t, "MIDJOURNEY_SOURCE_ACCOUNT_DISABLED", upDisabledRec.ErrorCode)
	require.InDelta(t, balBefore, holdRepo.userBalances[userID], 1e-6, "failed locked upscale must refund full hold")
}

func TestMidjourneyV9_VerifyRequiredCooldownFailoverAndAsyncFailureRefund(t *testing.T) {
	ctx := context.Background()
	taskRepo := newDueAwareMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo.memMediaTaskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	fakeClient := newFakeMidjourneyBridgeClient(t)
	accSvc.SetImageAdapter(ImageAdapterMidjourney, NewMidjourneyImageAdapter(fakeClient))

	acc1, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:             "MJ-Risk-1",
		Modality:         MediaModalityImage,
		AdapterType:      ImageAdapterMidjourney,
		APIKey:           "tok-risk-1",
		ConcurrencyLimit: 3,
		Priority:         10,
		Extra:            map[string]any{"server_id": "3001", "channel_id": "4001"},
	})
	require.NoError(t, err)
	acc2, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:             "MJ-Healthy-2",
		Modality:         MediaModalityImage,
		AdapterType:      ImageAdapterMidjourney,
		APIKey:           "tok-healthy-2",
		ConcurrencyLimit: 3,
		Priority:         20,
		Extra:            map[string]any{"server_id": "3002", "channel_id": "4002"},
	})
	require.NoError(t, err)

	fakeClient.submitImagineFn = func(_ context.Context, creds midjourney.AccountCredentials, _ midjourney.ImagineRequest) (string, error) {
		if creds.AccountID == acc1.ID {
			return "", &midjourney.ProtocolError{
				Code:           "MJ_VERIFY_REQUIRED",
				Message:        "Action needed: please verify you're human",
				HTTPStatus:     http.StatusForbidden,
				ShouldFailover: true,
				ShouldCooldown: true,
				Sentinel:       midjourney.ErrAccountVerifyRequired,
			}
		}
		id := "mj_acc2_ok"
		fakeClient.SetSnapshot(id, &midjourney.BridgeTaskSnapshot{
			TaskID:    id,
			AccountID: acc2.ID,
			Action:    midjourney.ActionImagine,
			Status:    midjourney.TaskStatusRunning,
			Progress:  10,
		})
		return id, nil
	}

	userID := int64(99)
	holdRepo := newMemBalanceHoldRepo()
	holdRepo.userBalances[userID] = 10.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	ossSvc, ossSrv := newTestOSSServiceForVideo(t)
	defer ossSrv.Close()
	mediaSvc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, nil, nil)
	mediaSvc.SetMediaAccountService(accSvc)

	ledger := BillingLedgerContext{Scope: BillingLedgerScopePersonal, MemberUserID: userID}
	created, err := mediaSvc.CreateTask(ctx, userID, nil, ledger, "mj-failover-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "mountain sunrise"},
	})
	require.NoError(t, err)

	// Acc1 触发人机验证 -> 立即冷却 Acc1 并透明 failover 到 Acc2
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, created.TaskID))
	rec, _ := taskRepo.GetTaskByID(ctx, created.TaskID)
	require.Equal(t, MediaTaskStatusSubmitted, rec.Status)
	require.NotNil(t, rec.MediaAccountID)
	require.Equal(t, acc2.ID, *rec.MediaAccountID)

	acc1Reload, _ := accRepo.GetByID(ctx, acc1.ID)
	require.NotNil(t, acc1Reload.TempUnschedulableUntil, "account triggering human verification must enter cooldown")
	require.True(t, acc1Reload.TempUnschedulableUntil.After(time.Now().UTC().Add(20*time.Minute)))

	// 异步阶段 Acc2 遇到风控失败 -> 冷却 Acc2 并全额退款
	fakeClient.SetSnapshot("mj_acc2_ok", &midjourney.BridgeTaskSnapshot{
		TaskID:         "mj_acc2_ok",
		AccountID:      acc2.ID,
		Action:         midjourney.ActionImagine,
		Status:         midjourney.TaskStatusFailed,
		ErrorCode:      "MJ_VERIFY_REQUIRED",
		ErrorMessage:   "Action needed",
		HTTPStatus:     http.StatusForbidden,
		ShouldCooldown: true,
	})
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, created.TaskID))
	failedRec, _ := taskRepo.GetTaskByID(ctx, created.TaskID)
	require.Equal(t, MediaTaskStatusFailed, failedRec.Status)
	require.InDelta(t, 10.0, holdRepo.userBalances[userID], 1e-6, "async failure must release full hold")

	acc2Reload, _ := accRepo.GetByID(ctx, acc2.ID)
	require.NotNil(t, acc2Reload.TempUnschedulableUntil, "async failure with ShouldCooldown must cooldown account")

	// 验证 MIDJOURNEY_QUEUE_FULL 不冷却账号、自动入列排队，以及错误脱敏不泄露 Token 与代理密码
	fakeClient.testConnFn = func(_ context.Context, creds midjourney.AccountCredentials) (*midjourney.ConnectionTestResult, error) {
		return nil, errors.New("dial proxy " + creds.ProxyURL + " failed with token " + creds.Token)
	}
	testRes, err := accSvc.TestDraft(ctx, TestMediaAccountInput{
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "SUPER_SECRET_USER_TOKEN_XYZ",
		Extra: map[string]any{
			"server_id":  "9001",
			"channel_id": "9002",
			"proxy_url":  "socks5://alice:SuperSecretProxyPass@127.0.0.1:1080",
		},
	})
	require.NoError(t, err)
	require.False(t, testRes.OK)
	require.NotContains(t, testRes.Message, "SUPER_SECRET_USER_TOKEN_XYZ")
	require.NotContains(t, testRes.Message, "SuperSecretProxyPass")

	// MJ 端 3 并发满（ErrQueueFull）-> 不冷却健康账号，任务保持 queued 等待
	acc3, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:             "MJ-QueueFull-3",
		Modality:         MediaModalityImage,
		AdapterType:      ImageAdapterMidjourney,
		APIKey:           "tok-qf-3",
		ConcurrencyLimit: 3,
		Priority:         1,
		Extra:            map[string]any{"server_id": "3003", "channel_id": "4003"},
	})
	require.NoError(t, err)
	fakeClient.submitImagineFn = func(_ context.Context, _ midjourney.AccountCredentials, _ midjourney.ImagineRequest) (string, error) {
		return "", &midjourney.ProtocolError{
			Code:           "MJ_QUEUE_FULL",
			Message:        "Job queue full",
			HTTPStatus:     http.StatusTooManyRequests,
			ShouldFailover: true,
			ShouldCooldown: false,
			Transient:      true,
			Sentinel:       midjourney.ErrQueueFull,
		}
	}
	qfTask, err := mediaSvc.CreateTask(ctx, userID, nil, ledger, "mj-qf-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "desert oasis"},
	})
	require.NoError(t, err)
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, qfTask.TaskID))
	qfRec, _ := taskRepo.GetTaskByID(ctx, qfTask.TaskID)
	require.Equal(t, MediaTaskStatusQueued, qfRec.Status, "MJ queue full should keep task queued instead of failing")
	acc3Reload, _ := accRepo.GetByID(ctx, acc3.ID)
	require.Nil(t, acc3Reload.TempUnschedulableUntil, "MJ queue full must not cooldown healthy account")
}

func TestMidjourneyAccountGroupBindingCRUDAndFilter(t *testing.T) {
	ctx := context.Background()
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, nil)

	// 1) 创建账号时绑定多个分组（自动去重）
	created, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-Group-CRUD",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "tok-group-crud",
		GroupIDs:    []int64{101, 202, 101},
		Extra:       map[string]any{"server_id": "10001", "channel_id": "20001"},
	})
	require.NoError(t, err)
	require.Equal(t, []int64{101, 202}, created.GroupIDs)

	// 2) 非法 group_ids（<= 0）返回 400
	_, err = accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-Invalid-Group",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "tok-invalid-group",
		GroupIDs:    []int64{0},
		Extra:       map[string]any{"server_id": "10001", "channel_id": "20001"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "group_ids")

	// 3) Update 省略 GroupIDs（nil）保持原绑定不变
	updatedKeep, err := accSvc.Update(ctx, created.ID, UpdateMediaAccountInput{
		Name:        "MJ-Group-CRUD-Renamed",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		GroupIDs:    nil,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{101, 202}, updatedKeep.GroupIDs)

	// 4) List 按 group_id 精准筛选
	gid101 := int64(101)
	gid999 := int64(999)
	listHit, err := accSvc.List(ctx, MediaAccountListFilter{Modality: MediaModalityImage, GroupID: &gid101})
	require.NoError(t, err)
	require.Equal(t, int64(1), listHit.Total)
	require.Equal(t, created.ID, listHit.Items[0].ID)

	listMiss, err := accSvc.List(ctx, MediaAccountListFilter{Modality: MediaModalityImage, GroupID: &gid999})
	require.NoError(t, err)
	require.Equal(t, int64(0), listMiss.Total)

	// 5) Update 传非空指针全量替换
	replaceIDs := []int64{303}
	updatedReplace, err := accSvc.Update(ctx, created.ID, UpdateMediaAccountInput{
		Name:        "MJ-Group-CRUD-Replaced",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		GroupIDs:    &replaceIDs,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{303}, updatedReplace.GroupIDs)

	// 6) Update 传空切片指针清空分组绑定
	emptyIDs := []int64{}
	updatedCleared, err := accSvc.Update(ctx, created.ID, UpdateMediaAccountInput{
		Name:        "MJ-Group-CRUD-Cleared",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		GroupIDs:    &emptyIDs,
	})
	require.NoError(t, err)
	require.NotNil(t, updatedCleared.GroupIDs)
	require.Empty(t, updatedCleared.GroupIDs)
}

func TestMidjourneyGroupIsolationSchedulingAndCatalog(t *testing.T) {
	ctx := context.Background()
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, nil)
	fakeClient := newFakeMidjourneyBridgeClient(t)
	accSvc.SetImageAdapter(ImageAdapterMidjourney, NewMidjourneyImageAdapter(fakeClient))

	yingzoGroup := &Group{ID: 1, Name: "yingzo", Platform: PlatformComposite, Status: StatusActive, AllowImageGeneration: true, RateMultiplier: 1.0}
	mjGroupA := &Group{ID: 101, Name: "midjourney-client-a", Platform: PlatformMidjourney, Status: StatusActive, AllowImageGeneration: true, RateMultiplier: 1.0}
	mjGroupB := &Group{ID: 102, Name: "midjourney-client-b", Platform: PlatformMidjourney, Status: StatusActive, AllowImageGeneration: true, RateMultiplier: 1.0}
	mjGroupEmpty := &Group{ID: 103, Name: "midjourney-empty", Platform: PlatformMidjourney, Status: StatusActive, AllowImageGeneration: true, RateMultiplier: 1.0}

	// 全局未分组老账号（归属 yingzo 默认池，绝不泄露到自建分组）
	accGlobal, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-Global-Legacy",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "tok-global",
		Priority:    1,
		Extra:       map[string]any{"server_id": "101", "channel_id": "201"},
	})
	require.NoError(t, err)

	// 自建分组 A 专属账号
	accGroupA, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-GroupA-Only",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "tok-group-a",
		Priority:    10,
		GroupIDs:    []int64{mjGroupA.ID},
		Extra:       map[string]any{"server_id": "102", "channel_id": "202"},
	})
	require.NoError(t, err)

	// 自建分组 B + yingzo 共享账号
	accSharedB, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-Shared-B-Yingzo",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "tok-group-b",
		Priority:    5,
		GroupIDs:    []int64{mjGroupB.ID, yingzoGroup.ID},
		Extra:       map[string]any{"server_id": "103", "channel_id": "203"},
	})
	require.NoError(t, err)

	holdRepo := newMemBalanceHoldRepo()
	const userID int64 = 7001
	holdRepo.userBalances[userID] = 100.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	ossSvc, ossSrv := newTestOSSServiceForVideo(t)
	defer ossSrv.Close()
	mediaSvc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, nil, nil)
	mediaSvc.SetMediaAccountService(accSvc)

	// 1) 目录隔离：空自建分组看不到 midjourney-v9；绑定了账号的分组 A 可见
	catEmpty, err := mediaSvc.GetAppCatalogForAPIKey(ctx, &APIKey{UserID: userID, GroupID: &mjGroupEmpty.ID, Group: mjGroupEmpty})
	require.NoError(t, err)
	require.Empty(t, catEmpty.ImageModels)

	catA, err := mediaSvc.GetAppCatalogForAPIKey(ctx, &APIKey{UserID: userID, GroupID: &mjGroupA.ID, Group: mjGroupA})
	require.NoError(t, err)
	require.Len(t, catA.ImageModels, 1)
	require.Equal(t, ImageModelMidjourneyV9, catA.ImageModels[0].ID)

	// 2) 调度隔离：分组 A 下单即使 accGlobal 优先级更高（1 < 10），也只能落到 accGroupA
	ledger := BillingLedgerContext{Scope: BillingLedgerScopePersonal, MemberUserID: userID}
	ctxA := WithMediaGatewayGroupContext(ctx, mjGroupA)
	createdA, err := mediaSvc.CreateTask(ctxA, userID, nil, ledger, "mj-iso-a-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "forest castle"},
	})
	require.NoError(t, err)
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, createdA.TaskID))
	recA, _ := taskRepo.GetTaskByID(ctx, createdA.TaskID)
	require.NotNil(t, recA.GroupID)
	require.Equal(t, mjGroupA.ID, *recA.GroupID)
	require.NotNil(t, recA.MediaAccountID)
	require.Equal(t, accGroupA.ID, *recA.MediaAccountID, "custom group A must strictly dispatch only accounts bound to group A")

	// 3) 空自建分组下单 -> 不得借用全局老账号或其他分组账号，直接报 IMAGE_NO_AVAILABLE_ACCOUNT 并退款
	ctxEmpty := WithMediaGatewayGroupContext(ctx, mjGroupEmpty)
	createdEmpty, err := mediaSvc.CreateTask(ctxEmpty, userID, nil, ledger, "mj-iso-empty-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "empty group"},
	})
	require.NoError(t, err)
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, createdEmpty.TaskID))
	recEmpty, _ := taskRepo.GetTaskByID(ctx, createdEmpty.TaskID)
	require.Equal(t, MediaTaskStatusFailed, recEmpty.Status)
	require.Equal(t, "IMAGE_NO_AVAILABLE_ACCOUNT", recEmpty.ErrorCode)

	// 4) yingzo 托管分组：可调度 accGlobal(priority=1) 和 accSharedB(priority=5)，绝不包含 accGroupA
	selYingzo, err := accSvc.SelectImageCandidatesWithStatusForGroup(ctx, ImageModelMidjourneyV9, "1K", mediaSvc.resolveMediaGroupScopeForGroup(yingzoGroup))
	require.NoError(t, err)
	require.Equal(t, 2, selYingzo.TotalHealthyAccounts)
	candIDs := []int64{selYingzo.Candidates[0].Account.ID, selYingzo.Candidates[1].Account.ID}
	require.Equal(t, []int64{accGlobal.ID, accSharedB.ID}, candIDs)
}

func TestMidjourneyGroupPricingQuoteHoldSettleAndSummary(t *testing.T) {
	ctx := context.Background()
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, nil)
	fakeClient := newFakeMidjourneyBridgeClient(t)
	accSvc.SetImageAdapter(ImageAdapterMidjourney, NewMidjourneyImageAdapter(fakeClient))

	settingRepo := newTestOSSSettingRepo()
	pricingSvc := NewYingzoPricingService(settingRepo, nil, nil, nil, nil, accSvc, nil, nil)

	price1K := 0.50
	price4K := 1.20
	mjGroup := &Group{
		ID:                   201,
		Name:                 "midjourney-pro",
		Platform:             PlatformMidjourney,
		Status:               StatusActive,
		AllowImageGeneration: true,
		RateMultiplier:       2.0,
		ImageRateIndependent: true,
		ImageRateMultiplier:  1.5,
		ImagePrice1K:         &price1K,
		ImagePrice4K:         &price4K,
	}
	mjGroupFallback := &Group{
		ID:                   202,
		Name:                 "midjourney-default-price",
		Platform:             PlatformMidjourney,
		Status:               StatusActive,
		AllowImageGeneration: true,
		RateMultiplier:       2.0,
	}
	yingzoGroup := &Group{
		ID:                   1,
		Name:                 "yingzo",
		Platform:             PlatformComposite,
		Status:               StatusActive,
		AllowImageGeneration: true,
		RateMultiplier:       9.0, // yingzo 托管分组应继续走三档会员价，不乘分组倍率
	}

	accMJ, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-Pro-1",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "tok-pro-1",
		GroupIDs:    []int64{mjGroup.ID, mjGroupFallback.ID, yingzoGroup.ID},
		Extra:       map[string]any{"server_id": "301", "channel_id": "401"},
	})
	require.NoError(t, err)

	holdRepo := newMemBalanceHoldRepo()
	const userID int64 = 7002
	holdRepo.userBalances[userID] = 50.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	ossSvc, ossSrv := newTestOSSServiceForVideo(t)
	defer ossSrv.Close()
	mediaSvc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, nil, nil)
	mediaSvc.SetMediaAccountService(accSvc)
	mediaSvc.SetYingzoPricingService(pricingSvc)

	// 1) 目录价格摘要反映分组配置价格（1K: 0.50*1.5=0.75, 4K: 1.20*1.5=1.80）
	catPro, err := mediaSvc.GetAppCatalogForAPIKey(ctx, &APIKey{UserID: userID, GroupID: &mjGroup.ID, Group: mjGroup})
	require.NoError(t, err)
	require.Len(t, catPro.ImageModels, 1)
	require.Equal(t, "四宫格生图(1K): ¥0.75/次 · 选图放大(4K): ¥1.80/次", catPro.ImageModels[0].PricingSummary)

	// 2) Quote 询价：分组显式价 × 独立倍率
	ctxPro := WithMediaGatewayGroupContext(ctx, mjGroup)
	qGen, err := mediaSvc.Quote(ctxPro, MediaQuoteRequest{Modality: MediaModalityImage, Action: "generate", Model: ImageModelMidjourneyV9})
	require.NoError(t, err)
	require.InDelta(t, 0.75, qGen.EstimatedCost, 1e-6)
	require.Equal(t, "CNY", qGen.Currency)
	require.Contains(t, qGen.PricingRule, "分组按次计费")

	qUp, err := mediaSvc.Quote(ctxPro, MediaQuoteRequest{Modality: MediaModalityImage, Action: "upscale", Model: ImageModelMidjourneyV9, Params: map[string]any{"upscale_index": 2}})
	require.NoError(t, err)
	require.InDelta(t, 1.80, qUp.EstimatedCost, 1e-6)

	// 3) 未配置 image_price_1k/4k 的自建分组：回退基准价（0.30/0.60）× RateMultiplier(2.0) = 0.60 / 1.20
	ctxFb := WithMediaGatewayGroupContext(ctx, mjGroupFallback)
	qFbGen, err := mediaSvc.Quote(ctxFb, MediaQuoteRequest{Modality: MediaModalityImage, Action: "generate", Model: ImageModelMidjourneyV9})
	require.NoError(t, err)
	require.InDelta(t, 0.60, qFbGen.EstimatedCost, 1e-6)
	qFbUp, err := mediaSvc.Quote(ctxFb, MediaQuoteRequest{Modality: MediaModalityImage, Action: "upscale", Model: ImageModelMidjourneyV9, Params: map[string]any{"upscale_index": 1}})
	require.NoError(t, err)
	require.InDelta(t, 1.20, qFbUp.EstimatedCost, 1e-6)

	// 4) yingzo 托管分组保持三档会员价（0.30 / 0.60），不受分组字段干扰
	ctxYingzo := WithMediaGatewayGroupContext(ctx, yingzoGroup)
	qYzGen, err := mediaSvc.Quote(ctxYingzo, MediaQuoteRequest{Modality: MediaModalityImage, Action: "generate", Model: ImageModelMidjourneyV9})
	require.NoError(t, err)
	require.InDelta(t, 0.30, qYzGen.EstimatedCost, 1e-6)

	// 5) 建单预冻结 + 后台完成结算闭环（含中途改价验证快照一致性）
	ledger := BillingLedgerContext{Scope: BillingLedgerScopePersonal, MemberUserID: userID}
	created, err := mediaSvc.CreateTask(ctxPro, userID, nil, ledger, "mj-group-price-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "generate",
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "golden temple"},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.75, created.EstimatedCost, 1e-6)
	require.InDelta(t, 0.75, created.HoldAmount, 1e-6)

	// 中途调高分组价格，验证在途任务结算仍按建单快照 0.75 结算
	newPrice1K := 9.99
	mjGroup.ImagePrice1K = &newPrice1K

	fakeClient.submitImagineFn = func(_ context.Context, _ midjourney.AccountCredentials, _ midjourney.ImagineRequest) (string, error) {
		return "mj_grp_grid_1", nil
	}
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, created.TaskID))

	fakeClient.SetSnapshot("mj_grp_grid_1", &midjourney.BridgeTaskSnapshot{
		TaskID:    "mj_grp_grid_1",
		AccountID: accMJ.ID,
		Action:    midjourney.ActionImagine,
		Status:    midjourney.TaskStatusSucceeded,
		Progress:  100,
		ImageURL:  "https://cdn.discordapp.com/attachments/1/2/grid.png",
		Width:     2048,
		Height:    2048,
		MessageID: "msg-grp-1",
		Flags:     0,
		UButtons:  map[int]string{1: "MJ::JOB::upsample::1::u", 2: "MJ::JOB::upsample::2::u"},
	})
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, created.TaskID))

	settledRec, _ := taskRepo.GetTaskByID(ctx, created.TaskID)
	require.Equal(t, MediaTaskStatusSucceeded, settledRec.Status)
	require.InDelta(t, 0.75, settledRec.ActualCost, 1e-6)
	require.InDelta(t, 49.25, holdRepo.userBalances[userID], 1e-6)
}

func TestMidjourneyGroupAccessGuardAndCrossGroupUpscaleCheck(t *testing.T) {
	ctx := context.Background()
	require.True(t, DefaultAllowImageGenerationForPlatform(PlatformMidjourney))
	require.Equal(t, []string{ImageModelMidjourneyV9}, defaultModelsListCandidateIDs(PlatformMidjourney))
	require.False(t, canCopyAccountsFromGroupPlatform(PlatformMidjourney, PlatformMidjourney))
	require.False(t, canCopyAccountsFromGroupPlatform(PlatformMidjourney, PlatformOpenAI))
	require.False(t, canCopyAccountsFromGroupPlatform(PlatformComposite, PlatformMidjourney))

	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, nil)
	fakeClient := newFakeMidjourneyBridgeClient(t)
	accSvc.SetImageAdapter(ImageAdapterMidjourney, NewMidjourneyImageAdapter(fakeClient))

	groupNoImage := &Group{ID: 301, Name: "no-image-group", Platform: PlatformOpenAI, Status: StatusActive, AllowImageGeneration: false, RateMultiplier: 1.0}
	groupAllowlist := &Group{
		ID:                   302,
		Name:                 "allowlist-group",
		Platform:             PlatformComposite,
		Status:               StatusActive,
		AllowImageGeneration: true,
		RateMultiplier:       1.0,
		ModelAllowlist:       GroupModelAllowlist{Enabled: true, Models: []string{"seedream-5.5"}},
	}
	groupA := &Group{ID: 303, Name: "mj-group-a", Platform: PlatformMidjourney, Status: StatusActive, AllowImageGeneration: true, RateMultiplier: 1.0}
	groupB := &Group{ID: 304, Name: "mj-group-b", Platform: PlatformMidjourney, Status: StatusActive, AllowImageGeneration: true, RateMultiplier: 1.0}

	accA, err := accSvc.Create(ctx, CreateMediaAccountInput{
		Name:        "MJ-Only-A",
		Modality:    MediaModalityImage,
		AdapterType: ImageAdapterMidjourney,
		APIKey:      "tok-only-a",
		GroupIDs:    []int64{groupA.ID},
		Extra:       map[string]any{"server_id": "501", "channel_id": "601"},
	})
	require.NoError(t, err)

	holdRepo := newMemBalanceHoldRepo()
	const userID int64 = 7003
	holdRepo.userBalances[userID] = 50.0
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	ossSvc, ossSrv := newTestOSSServiceForVideo(t)
	defer ossSrv.Close()
	mediaSvc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, nil, nil)
	mediaSvc.SetMediaAccountService(accSvc)
	ledger := BillingLedgerContext{Scope: BillingLedgerScopePersonal, MemberUserID: userID}

	// 1) 未开启 AllowImageGeneration 的分组 -> 403 IMAGE_GENERATION_DISABLED
	_, err = mediaSvc.Quote(WithMediaGatewayGroupContext(ctx, groupNoImage), MediaQuoteRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelMidjourneyV9,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "IMAGE_GENERATION_DISABLED")

	// 2) 分组模型白名单未包含 midjourney-v9 -> 404 MODEL_NOT_ALLOWED
	_, err = mediaSvc.CreateTask(WithMediaGatewayGroupContext(ctx, groupAllowlist), userID, nil, ledger, "mj-al-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "blocked by allowlist"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "MODEL_NOT_ALLOWED")

	// 3) 分组 A 生成四宫格完成后，分组 B（源账号未绑定分组 B）发起放大 -> 403 MIDJOURNEY_SOURCE_GROUP_MISMATCH
	ctxA := WithMediaGatewayGroupContext(ctx, groupA)
	gridResp, err := mediaSvc.CreateTask(ctxA, userID, nil, ledger, "mj-cg-grid", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    ImageModelMidjourneyV9,
		Input:    MediaTaskInput{Prompt: "starlight bridge"},
	})
	require.NoError(t, err)
	fakeClient.submitImagineFn = func(_ context.Context, _ midjourney.AccountCredentials, _ midjourney.ImagineRequest) (string, error) {
		return "mj_cg_grid_1", nil
	}
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, gridResp.TaskID))
	fakeClient.SetSnapshot("mj_cg_grid_1", &midjourney.BridgeTaskSnapshot{
		TaskID:    "mj_cg_grid_1",
		AccountID: accA.ID,
		Action:    midjourney.ActionImagine,
		Status:    midjourney.TaskStatusSucceeded,
		Progress:  100,
		ImageURL:  "https://cdn.discordapp.com/attachments/1/2/grid.png",
		MessageID: "msg-cg-1",
		UButtons:  map[int]string{1: "MJ::JOB::upsample::1::cg"},
	})
	require.NoError(t, mediaSvc.ProcessTaskOnce(ctx, gridResp.TaskID))

	ctxB := WithMediaGatewayGroupContext(ctx, groupB)
	_, err = mediaSvc.CreateTask(ctxB, userID, nil, ledger, "mj-cg-up-b", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelMidjourneyV9,
		Params:   map[string]any{"source_task_id": gridResp.TaskID, "upscale_index": 1},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "MIDJOURNEY_SOURCE_GROUP_MISMATCH")

	// 4) 同分组 A 发起放大 -> 放行并锁定源账号 accA 且记录 groupA.ID
	upResp, err := mediaSvc.CreateTask(ctxA, userID, nil, ledger, "mj-cg-up-a", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Action:   "upscale",
		Model:    ImageModelMidjourneyV9,
		Params:   map[string]any{"source_task_id": gridResp.TaskID, "upscale_index": 1},
	})
	require.NoError(t, err)
	upRec, _ := taskRepo.GetTaskByID(ctx, upResp.TaskID)
	require.NotNil(t, upRec.GroupID)
	require.Equal(t, groupA.ID, *upRec.GroupID)
}
