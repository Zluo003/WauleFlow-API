//go:build unit

package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type yingzoTestGroupRepo struct {
	GroupRepository
	groups map[int64]Group
	order  []int64
}

func newYingzoTestGroupRepo(groups ...Group) *yingzoTestGroupRepo {
	r := &yingzoTestGroupRepo{
		groups: make(map[int64]Group, len(groups)),
		order:  make([]int64, 0, len(groups)),
	}
	for _, g := range groups {
		r.groups[g.ID] = g
		r.order = append(r.order, g.ID)
	}
	return r
}

func (r *yingzoTestGroupRepo) GetByID(_ context.Context, id int64) (*Group, error) {
	g, ok := r.groups[id]
	if !ok {
		return nil, ErrGroupNotFound
	}
	cp := g
	return &cp, nil
}

func (r *yingzoTestGroupRepo) ListActive(_ context.Context) ([]Group, error) {
	out := make([]Group, 0, len(r.order))
	for _, id := range r.order {
		g := r.groups[id]
		if g.IsActive() {
			out = append(out, g)
		}
	}
	return out, nil
}

func (r *yingzoTestGroupRepo) ListActiveByPlatform(_ context.Context, platform string) ([]Group, error) {
	out := make([]Group, 0, len(r.order))
	for _, id := range r.order {
		g := r.groups[id]
		if g.IsActive() && g.Platform == platform {
			out = append(out, g)
		}
	}
	return out, nil
}

type yingzoTestAccountRepo struct {
	AccountRepository
	mu         sync.Mutex
	nextID     int64
	accounts   map[int64]Account
	groupBinds map[int64][]int64 // accountID -> groupIDs
}

func newYingzoTestAccountRepo() *yingzoTestAccountRepo {
	return &yingzoTestAccountRepo{
		nextID:     1,
		accounts:   map[int64]Account{},
		groupBinds: map[int64][]int64{},
	}
}

func (r *yingzoTestAccountRepo) Create(_ context.Context, acc *Account) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if acc.ID == 0 {
		acc.ID = r.nextID
		r.nextID++
	}
	r.accounts[acc.ID] = *acc
	return nil
}

func (r *yingzoTestAccountRepo) BindGroups(_ context.Context, accountID int64, groupIDs []int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := append([]int64(nil), groupIDs...)
	r.groupBinds[accountID] = cp
	if acc, ok := r.accounts[accountID]; ok {
		acc.GroupIDs = cp
		r.accounts[accountID] = acc
	}
	return nil
}

func (r *yingzoTestAccountRepo) ListByGroup(_ context.Context, groupID int64) ([]Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Account, 0)
	for id, acc := range r.accounts {
		for _, gid := range r.groupBinds[id] {
			if gid == groupID {
				out = append(out, acc)
				break
			}
		}
	}
	return out, nil
}

func (r *yingzoTestAccountRepo) ListActive(_ context.Context) ([]Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Account, 0, len(r.accounts))
	for _, acc := range r.accounts {
		if acc.IsActive() {
			out = append(out, acc)
		}
	}
	return out, nil
}

func (r *yingzoTestAccountRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, ok := r.accounts[id]
	if !ok {
		return nil, ErrAccountNotFound
	}
	cp := acc
	return &cp, nil
}

type yingzoTestAPIKeyRepo struct {
	APIKeyRepository
	mu        sync.Mutex
	nextID    int64
	keys      map[int64]*APIKey
	groupRepo GroupRepository
}

func (r *yingzoTestAPIKeyRepo) GetOrCreateAppManaged(ctx context.Context, userID int64, groupID *int64, generatedKey, name string) (*APIKey, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.keys == nil {
		r.keys = map[int64]*APIKey{}
		r.nextID = 100
	}
	// 1. 精确命中 (userID, groupID)
	for _, k := range r.keys {
		if k.UserID == userID && k.Kind == APIKeyKindAppManaged {
			sameGroup := (k.GroupID == nil && groupID == nil) || (k.GroupID != nil && groupID != nil && *k.GroupID == *groupID)
			if sameGroup {
				cp := *k
				if cp.GroupID != nil && r.groupRepo != nil {
					cp.Group, _ = r.groupRepo.GetByID(ctx, *cp.GroupID)
				}
				return &cp, nil
			}
		}
	}
	// 2. 原地纠偏迁移该用户旧分组或无分组的 app_managed Key
	if groupID != nil && *groupID > 0 {
		for _, k := range r.keys {
			if k.UserID == userID && k.Kind == APIKeyKindAppManaged {
				gid := *groupID
				k.GroupID = &gid
				cp := *k
				if r.groupRepo != nil {
					cp.Group, _ = r.groupRepo.GetByID(ctx, gid)
				}
				return &cp, nil
			}
		}
	}
	// 3. 新建
	r.nextID++
	var gidPtr *int64
	if groupID != nil {
		v := *groupID
		gidPtr = &v
	}
	rec := &APIKey{
		ID:      r.nextID,
		UserID:  userID,
		GroupID: gidPtr,
		Key:     generatedKey,
		Name:    name,
		Status:  StatusAPIKeyActive,
		Kind:    APIKeyKindAppManaged,
	}
	r.keys[rec.ID] = rec
	cp := *rec
	if cp.GroupID != nil && r.groupRepo != nil {
		cp.Group, _ = r.groupRepo.GetByID(ctx, *cp.GroupID)
	}
	return &cp, nil
}

type yingzoTestAuthCache struct {
	APIKeyCache
	mu          sync.Mutex
	invalidated []string
}

func (c *yingzoTestAuthCache) DeleteAuthCache(_ context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.invalidated = append(c.invalidated, key)
	return nil
}

func (c *yingzoTestAuthCache) PublishAuthCacheInvalidation(_ context.Context, _ string) error {
	return nil
}

func TestYingzoDefaultGroup_AutoBindAndCompositeMixedChannelExemption(t *testing.T) {
	yingzoGroup := Group{
		ID:                   99,
		Name:                 "yingzo",
		Platform:             PlatformComposite,
		Status:               StatusActive,
		SubscriptionType:     SubscriptionTypeStandard,
		RateMultiplier:       1.0,
		AllowImageGeneration: true,
	}
	normalAnthropicGroup := Group{
		ID:               10,
		Name:             "anthropic-default",
		Platform:         PlatformAnthropic,
		Status:           StatusActive,
		SubscriptionType: SubscriptionTypeStandard,
	}

	groupRepo := newYingzoTestGroupRepo(normalAnthropicGroup, yingzoGroup)
	accRepo := newYingzoTestAccountRepo()

	// 1. FindActiveYingzoCompositeGroup 与 MergeDefaultYingzoGroupID
	found := FindActiveYingzoCompositeGroup(context.Background(), groupRepo)
	require.NotNil(t, found)
	require.Equal(t, int64(99), found.ID)
	require.Equal(t, []int64{99}, MergeDefaultYingzoGroupID(context.Background(), groupRepo, nil))
	require.Equal(t, []int64{10, 99}, MergeDefaultYingzoGroupID(context.Background(), groupRepo, []int64{10}))
	require.Equal(t, []int64{99}, MergeDefaultYingzoGroupID(context.Background(), groupRepo, []int64{99}))
	// 无 yingzo 分组时原样返回，不破坏旧单测
	require.Equal(t, []int64{10}, MergeDefaultYingzoGroupID(context.Background(), newYingzoTestGroupRepo(normalAnthropicGroup), []int64{10}))

	// 2. adminServiceImpl.CreateAccount 自动并入 yingzo，且 composite 分组豁免混合渠道告警
	adminSvc := &adminServiceImpl{
		accountRepo: accRepo,
		groupRepo:   groupRepo,
	}
	// 先在 yingzo 与普通分组中放一个 Antigravity 账号
	agAcc := &Account{
		Name:        "AG-1",
		Platform:    PlatformAntigravity,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
	}
	require.NoError(t, accRepo.Create(context.Background(), agAcc))
	require.NoError(t, accRepo.BindGroups(context.Background(), agAcc.ID, []int64{10, 99}))

	// 2.1 在普通分组 10 加入 Anthropic 账号：仍须触发 MixedChannelError
	err := adminSvc.checkMixedChannelRisk(context.Background(), 0, PlatformAnthropic, []int64{10})
	var mixedErr *MixedChannelError
	require.ErrorAs(t, err, &mixedErr)
	require.Equal(t, int64(10), mixedErr.GroupID)

	// 2.2 在 composite 分组 99 (yingzo) 加入 Anthropic 账号：必须豁免混合渠道告警
	err = adminSvc.checkMixedChannelRisk(context.Background(), 0, PlatformAnthropic, []int64{99})
	require.NoError(t, err)

	// 2.3 CreateAccount 不传 group_ids 时自动绑定 yingzo (ID=99) 且不因混合渠道失败
	createdAdminAcc, err := adminSvc.CreateAccount(context.Background(), &CreateAccountInput{
		Name:        "Anthropic-Auto-Yingzo",
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "sk-ant-test"},
		Concurrency: 5,
		Priority:    50,
	})
	require.NoError(t, err)
	require.Contains(t, accRepo.groupBinds[createdAdminAcc.ID], int64(99))

	// 3. AccountService.Create 同样自动并入 yingzo
	accSvc := &AccountService{
		accountRepo: accRepo,
		groupRepo:   groupRepo,
	}
	createdSvcAcc, err := accSvc.Create(context.Background(), CreateAccountRequest{
		Name:        "OpenAI-Auto-Yingzo",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "sk-oai-test"},
		Concurrency: 5,
		Priority:    50,
	})
	require.NoError(t, err)
	require.Contains(t, accRepo.groupBinds[createdSvcAcc.ID], int64(99))
}

func TestYingzoAppKey_EnsureAndMigrateOldGroupToYingzo(t *testing.T) {
	otherComposite := Group{
		ID:               5,
		Name:             "custom-composite",
		Platform:         PlatformComposite,
		Status:           StatusActive,
		SubscriptionType: SubscriptionTypeStandard,
	}
	yingzoGroup := Group{
		ID:               99,
		Name:             "yingzo",
		Platform:         PlatformComposite,
		Status:           StatusActive,
		SubscriptionType: SubscriptionTypeStandard,
	}
	oldGroup := Group{
		ID:               12,
		Name:             "legacy-openai",
		Platform:         PlatformOpenAI,
		Status:           StatusActive,
		SubscriptionType: SubscriptionTypeStandard,
	}
	// 故意把 custom-composite 排在 yingzo 之前，验证精确名称 yingzo 优先级最高
	groupRepo := newYingzoTestGroupRepo(oldGroup, otherComposite, yingzoGroup)
	oldGID := int64(12)
	keyRepo := &yingzoTestAPIKeyRepo{
		groupRepo: groupRepo,
		nextID:    100,
		keys: map[int64]*APIKey{
			55: {
				ID:      55,
				UserID:  42,
				GroupID: &oldGID,
				Key:     "appm-legacy-key-001",
				Name:    appManagedKeyName,
				Status:  StatusAPIKeyActive,
				Kind:    APIKeyKindAppManaged,
			},
		},
	}
	cache := &yingzoTestAuthCache{}
	apiKeySvc := &APIKeyService{
		apiKeyRepo: keyRepo,
		groupRepo:  groupRepo,
		cache:      cache,
	}

	user := &User{ID: 42, Email: "u@example.com", Status: StatusActive}
	ensured, err := apiKeySvc.EnsureUserYingzoAppKey(context.Background(), user)
	require.NoError(t, err)
	require.NotNil(t, ensured)
	require.Equal(t, int64(55), ensured.ID, "should migrate legacy app_managed key in-place without creating duplicate")
	require.NotNil(t, ensured.GroupID)
	require.Equal(t, int64(99), *ensured.GroupID)
	require.NotNil(t, ensured.Group)
	require.Equal(t, "yingzo", ensured.Group.Name)
	require.Contains(t, cache.invalidated, apiKeySvc.authCacheKey("appm-legacy-key-001"))

	// 新用户首次调用：自动新建绑定 yingzo 的 app_managed Key
	newUser := &User{ID: 88, Email: "new@example.com", Status: StatusActive}
	createdKey, err := apiKeySvc.EnsureUserYingzoAppKey(context.Background(), newUser)
	require.NoError(t, err)
	require.NotNil(t, createdKey.GroupID)
	require.Equal(t, int64(99), *createdKey.GroupID)
	require.True(t, strings.HasPrefix(createdKey.Key, appManagedKeyPrefix))

	// 核验 258 幂等迁移文件存在且绝不含 DELETE
	sqlBytes, err := os.ReadFile(filepath.Join("..", "..", "migrations", "258_default_yingzo_composite_group.sql"))
	require.NoError(t, err)
	sqlText := string(sqlBytes)
	require.NotContains(t, strings.ToUpper(sqlText), "DELETE FROM")
	require.Contains(t, sqlText, "'yingzo'")
	require.Contains(t, sqlText, "'composite'")
	require.Contains(t, sqlText, "scheduler_outbox")
	require.Contains(t, sqlText, "'full_rebuild'")
}

func TestYingzoCatalogAndAccountImageBridge_RealMappingProtocolAndEndToEnd(t *testing.T) {
	pngBytes := encodeSolidTestPNG(t, 1024, 1024)
	pngB64 := base64.StdEncoding.EncodeToString(pngBytes)

	var genHits atomic.Int32
	var editHits atomic.Int32
	var capturedGenModel string
	var capturedEditModel string
	var capturedEditRefFilename string

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Empty(t, r.Header.Get("Authorization"), "direct output URL download must never carry Authorization")
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(pngBytes)
	}))
	defer cdnSrv.Close()

	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer sk-upstream-image-key", r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/v1/images/generations":
			genHits.Add(1)
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			require.NoError(t, json.Unmarshal(raw, &body))
			capturedGenModel, _ = body["model"].(string)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"b64_json": pngB64}},
			})
		case "/v1/images/edits":
			editHits.Add(1)
			require.NoError(t, r.ParseMultipartForm(10<<20))
			capturedEditModel = r.FormValue("model")
			_, hdr, err := r.FormFile("image")
			require.NoError(t, err)
			capturedEditRefFilename = hdr.Filename
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"url": cdnSrv.URL + "/edited.png"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstreamSrv.Close()

	yingzoGroup := Group{
		ID:                   99,
		Name:                 "yingzo",
		Platform:             PlatformComposite,
		Status:               StatusActive,
		SubscriptionType:     SubscriptionTypeStandard,
		RateMultiplier:       1.5,
		AllowImageGeneration: true,
	}
	otherGroup := Group{
		ID:               77,
		Name:             "isolated-other",
		Platform:         PlatformOpenAI,
		Status:           StatusActive,
		SubscriptionType: SubscriptionTypeStandard,
	}
	groupRepo := newYingzoTestGroupRepo(yingzoGroup, otherGroup)
	accRepo := newYingzoTestAccountRepo()

	// 账号 A：仅映射 gpt-image-2.5-flare -> gpt-image-2.5-flare-oa（绝不可凭空生成 gpt-4o / gpt-4.1）
	accImgOnly := &Account{
		ID:          1,
		Name:        "ImageOnly-OpenAI",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    10,
		Credentials: map[string]any{
			"api_key":  "sk-upstream-image-key",
			"base_url": upstreamSrv.URL,
			"model_mapping": map[string]any{
				"gpt-image-2.5-flare": "gpt-image-2.5-flare-oa",
			},
		},
	}
	// 账号 B：OpenAI Responses 协议文本模型
	accResponses := &Account{
		ID:          2,
		Name:        "OpenAI-Responses",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    20,
		Credentials: map[string]any{
			"api_key": "sk-resp",
			"model_mapping": map[string]any{
				"gpt-5.4": "gpt-5.4",
			},
		},
		Extra: map[string]any{
			"openai_responses_supported": true,
		},
	}
	// 账号 C：OpenAI 仅 ChatCompletions（探测确认不支持 /v1/responses）
	accChatOnly := &Account{
		ID:          3,
		Name:        "OpenAI-ChatOnly",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    30,
		Credentials: map[string]any{
			"api_key": "sk-chat",
			"model_mapping": map[string]any{
				"custom-chat-only": "custom-chat-only",
			},
		},
		Extra: map[string]any{
			"openai_responses_supported": false,
		},
	}
	// 账号 D：Anthropic
	accAnthropic := &Account{
		ID:          4,
		Name:        "Anthropic-Claude",
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    40,
		Credentials: map[string]any{
			"api_key": "sk-ant",
			"model_mapping": map[string]any{
				"claude-sonnet-4-5": "claude-sonnet-4-5",
			},
		},
	}
	// 账号 E：仅在 isolated-other 分组，绝不能出现在 yingzo 目录中
	accIsolated := &Account{
		ID:          5,
		Name:        "OtherGroup-Secret",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    1,
		Credentials: map[string]any{
			"api_key": "sk-other",
			"model_mapping": map[string]any{
				"secret-other-group-model": "secret-other-group-model",
			},
		},
	}

	for _, a := range []*Account{accImgOnly, accResponses, accChatOnly, accAnthropic, accIsolated} {
		require.NoError(t, accRepo.Create(context.Background(), a))
	}
	require.NoError(t, accRepo.BindGroups(context.Background(), 1, []int64{99}))
	require.NoError(t, accRepo.BindGroups(context.Background(), 2, []int64{99}))
	require.NoError(t, accRepo.BindGroups(context.Background(), 3, []int64{99}))
	require.NoError(t, accRepo.BindGroups(context.Background(), 4, []int64{99}))
	require.NoError(t, accRepo.BindGroups(context.Background(), 5, []int64{77}))

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), accRepo)
	svc.SetGroupRepository(groupRepo)
	svc.SetHTTPClient(upstreamSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	// 1. 核验 GetAppCatalogForAPIKey 仅返回 yingzo 分组的真实映射模型、正确协议与图片分流
	gid99 := int64(99)
	cat, err := svc.GetAppCatalogForAPIKey(context.Background(), &APIKey{ID: 1, UserID: 1, GroupID: &gid99})
	require.NoError(t, err)

	textByID := map[string]CatalogTextModel{}
	for _, tm := range cat.TextModels {
		textByID[tm.ID] = tm
	}
	require.Len(t, cat.TextModels, 3, "must not invent gpt-4o/gpt-4.1 or leak other-group models")
	require.Equal(t, "openai-responses", textByID["gpt-5.4"].Protocol)
	require.Equal(t, "openai-completions", textByID["custom-chat-only"].Protocol)
	require.Equal(t, "anthropic-messages", textByID["claude-sonnet-4-5"].Protocol)
	require.NotContains(t, textByID, "gpt-image-2.5-flare")
	require.NotContains(t, textByID, "gpt-4o")
	require.NotContains(t, textByID, "gpt-4.1")
	require.NotContains(t, textByID, "secret-other-group-model")

	require.Len(t, cat.ImageModels, 1)
	imgModel := cat.ImageModels[0]
	require.Equal(t, "gpt-image-2.5-flare", imgModel.ID)
	require.Equal(t, "GPT Image 2.5 Flare", imgModel.Label)
	require.Equal(t, []string{"1K", "2K", "4K"}, imgModel.ImageSizes)
	require.Len(t, imgModel.ImageRatios, 14)
	require.Contains(t, imgModel.ImageRatios, "1:1")
	require.Contains(t, imgModel.ImageRatios, "16:9")
	require.Contains(t, imgModel.ImageRatios, "3:1")
	require.Len(t, imgModel.Rules, 4)
	require.Equal(t, "画质", imgModel.Rules[0]["title"])
	require.Equal(t, "auto", imgModel.Rules[0]["value"])
	propsMap, ok := imgModel.Rules[0]["props"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, false, propsMap["teleported"])

	// 2. IsUnifiedImageModel 与 Quote 报价（$0.04 * 1.5 倍率 * 2 张 = $0.12）
	require.True(t, svc.IsUnifiedImageModel(context.Background(), "gpt-image-2.5-flare"))
	quote, err := svc.Quote(context.Background(), MediaQuoteRequest{
		Modality: MediaModalityImage,
		Model:    "gpt-image-2.5-flare",
		Params:   map[string]any{"n": 2, "size": "1024x1024"},
	})
	require.NoError(t, err)
	require.Equal(t, "CNY", quote.Currency)
	require.InDelta(t, 0.12, quote.EstimatedCost, 1e-6)

	// 3. 端到端异步生图桥接（无参考图 -> /v1/images/generations + b64_json + OSS 转存 + Hold 结算；high 画质系数 1.25 -> 0.04 * 1.25 * 1.5 = 0.075）
	createdGen, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-acc-img-gen-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    "gpt-image-2.5-flare",
		Input:    MediaTaskInput{Prompt: "golden retriever wearing sunglasses"},
		Params:   map[string]any{"size": "1024x1024", "quality": "high"},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.075, createdGen.EstimatedCost, 1e-6)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdGen.TaskID))
	require.Equal(t, int32(1), genHits.Load())
	require.Equal(t, "gpt-image-2.5-flare-oa", capturedGenModel)

	genTask, err := svc.GetTask(context.Background(), 1, createdGen.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, genTask.Status)
	require.Len(t, genTask.Outputs, 1)
	require.Equal(t, 1024, genTask.Outputs[0].Width)
	require.Equal(t, 1024, genTask.Outputs[0].Height)
	require.True(t, strings.HasPrefix(genTask.Outputs[0].ObjectKey, "transit/outputs/"))
	genHold, err := holdRepo.GetBalanceHold(context.Background(), genTask.HoldID)
	require.NoError(t, err)
	require.Equal(t, BalanceHoldStatusSettled, genHold.Status)
	require.InDelta(t, 0.075, genHold.SettledAmount, 1e-6)

	// 4. 端到端异步图生图编辑桥接（带参考图 -> /v1/images/edits multipart + url 下载 + OSS 转存 + 脱敏视图）
	createdEdit, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-acc-img-edit-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    "gpt-image-2.5-flare",
		Input: MediaTaskInput{
			Prompt:          "make {{ref 1}} cyberpunk",
			InputObjectKeys: []string{cdnSrv.URL + "/source-ref.png"},
		},
		Params: map[string]any{"size": "1536x1024"},
	})
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdEdit.TaskID))
	require.Equal(t, int32(1), editHits.Load())
	require.Equal(t, "gpt-image-2.5-flare-oa", capturedEditModel)
	require.Equal(t, "ref_1.png", capturedEditRefFilename)

	editTask, err := svc.GetTask(context.Background(), 1, createdEdit.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, editTask.Status)
	require.Len(t, editTask.Outputs, 1)
	view := ToPublicVideoTaskView(editTask)
	require.Equal(t, "image.task", view.Object)
	require.Len(t, view.Images, 1)
	require.NotContains(t, view.Images[0].URL, cdnSrv.URL)
	require.NotContains(t, view.Images[0].URL, upstreamSrv.URL)
}

func TestYingzoMediaTaskView_NoTopLevelDataEnvelopeConflict(t *testing.T) {
	task := &MediaTaskRecord{
		TaskID:   "med_test_no_top_data",
		Modality: MediaModalityImage,
		Model:    "gpt-image-2.5-flare",
		Status:   MediaTaskStatusSucceeded,
		Progress: 100,
		Outputs: []MediaTaskOutput{
			{
				Index:       0,
				ObjectKey:   "transit/outputs/2026/12/11/1/out.png",
				DownloadURL: "https://donebot.oss-cn-beijing.aliyuncs.com/transit/outputs/out.png?x-oss-signature=abc",
				MimeType:    "image/png",
				Width:       1024,
				Height:      1024,
			},
		},
	}

	mediaView := ToPublicMediaTaskView(task)
	require.NotNil(t, mediaView)
	require.Nil(t, mediaView.Data)
	require.Equal(t, "succeeded", mediaView.Status)
	require.Len(t, mediaView.Outputs, 1)
	require.Len(t, mediaView.Images, 1)
	require.Len(t, mediaView.URLs, 1)

	rawMediaJSON, err := json.Marshal(mediaView)
	require.NoError(t, err)
	var decodedMedia map[string]any
	require.NoError(t, json.Unmarshal(rawMediaJSON, &decodedMedia))
	_, hasTopData := decodedMedia["data"]
	require.False(t, hasTopData, "/v1/media/tasks* view must omit top-level data field")
	require.Equal(t, "succeeded", decodedMedia["status"])

	// 兼容校验：原 ToPublicVideoTaskView（供 /v1/images/tasks*）仍保留 data[]
	imgView := ToPublicVideoTaskView(task)
	require.NotNil(t, imgView)
	require.Len(t, imgView.Data, 1)
}

func TestImageStorageOSSBridge_AutoEnableDynamicToggleAndSave(t *testing.T) {
	var putPath string
	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			putPath = r.URL.Path
			w.Header().Set("ETag", `"bridge-etag-1"`)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ossSrv.Close()

	settingsRepo := newTestOSSSettingRepo()
	ossSvc := NewOSSStorageService(settingsRepo, stubEncryptor{}, newStubUploadSessionRepo(), &stubInvalidator{})
	ossSvc.SetHTTPClient(ossSrv.Client())

	imgSettings := NewImageStorageSettingService(settingsRepo, stubEncryptor{}, nil, nil, config.ImageStorageConfig{Enabled: false})
	imgSettings.SetOSSStorageService(ossSvc)
	resolver := imgSettings.Resolver()

	// 1. OSS 尚未启用时返回 false，但不得永久缓存 stale enabled=false
	uploader, enabled := resolver()
	require.False(t, enabled)
	require.Nil(t, uploader)

	// 2. 热更新开启统一阿里云 OSS 后无需重启即刻自动桥接启用
	_, err := ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:                   true,
		Region:                    "oss-cn-beijing",
		Bucket:                    "donebot",
		AccessKeyID:               "ak-bridge",
		AccessKeySecret:           "sk-bridge",
		Endpoint:                  ossSrv.URL,
		InternalEndpoint:          ossSrv.URL,
		AccelerateEndpoint:        ossSrv.URL,
		UplinkAccelerateEnabled:   false,
		DownlinkAccelerateEnabled: false,
	})
	require.NoError(t, err)

	uploader, enabled = resolver()
	require.True(t, enabled)
	require.NotNil(t, uploader)

	// 3. 验证写入 OSS transit/outputs/async_images/... 并改写为下行预签名直链
	pngB64 := base64.StdEncoding.EncodeToString(encodeSolidTestPNG(t, 64, 64))
	inputJSON := `{"created":1700000000,"data":[{"b64_json":"` + pngB64 + `"}]}`
	rewritten, err := uploader.Rewrite(context.Background(), "task_bridge_1", json.RawMessage(inputJSON))
	require.NoError(t, err)
	require.Contains(t, putPath, "/transit/outputs/async_images/")

	var out struct {
		Data []struct {
			URL     string `json:"url"`
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rewritten, &out))
	require.Len(t, out.Data, 1)
	require.Empty(t, out.Data[0].B64JSON)
	require.Contains(t, out.Data[0].URL, "transit/outputs/async_images/")
	require.Contains(t, out.Data[0].URL, "x-oss-signature=")

	// 4. 关闭统一阿里云 OSS 后动态感知恢复禁用
	_, err = ossSvc.UpdateAdminConfig(context.Background(), UpdateOSSStorageConfigInput{
		Enabled:         false,
		Region:          "oss-cn-beijing",
		Bucket:          "donebot",
		AccessKeyID:     "ak-bridge",
		AccessKeySecret: "",
		Endpoint:        ossSrv.URL,
	})
	require.NoError(t, err)
	uploader, enabled = resolver()
	require.False(t, enabled)
	require.Nil(t, uploader)
}

func TestYingzoAccountImageBridge_TimeoutHeaderOverridesAndGeminiNative(t *testing.T) {
	pngBytes := encodeSolidTestPNG(t, 512, 512)
	pngB64 := base64.StdEncoding.EncodeToString(pngBytes)

	var capturedOpenAICustomHdr string
	var capturedOpenAIOverrideHdr string
	openAISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedOpenAICustomHdr = r.Header.Get("X-Custom-Tenant")
		capturedOpenAIOverrideHdr = r.Header.Get("X-Override-Flag")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"b64_json": pngB64}},
		})
	}))
	defer openAISrv.Close()

	var capturedGeminiPath string
	var capturedGeminiAPIKey string
	var capturedGeminiModalities []any
	var capturedGeminiRefInline bool
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedGeminiPath = r.URL.Path
		capturedGeminiAPIKey = r.Header.Get("x-goog-api-key")
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(raw, &body))
		genCfg, _ := body["generationConfig"].(map[string]any)
		capturedGeminiModalities, _ = genCfg["responseModalities"].([]any)
		contents, _ := body["contents"].([]any)
		if len(contents) > 0 {
			c0, _ := contents[0].(map[string]any)
			parts, _ := c0["parts"].([]any)
			for _, p := range parts {
				pm, _ := p.(map[string]any)
				if _, hasInline := pm["inlineData"]; hasInline {
					capturedGeminiRefInline = true
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{
				{
					"content": map[string]any{
						"parts": []map[string]any{
							{"text": "here is your image"},
							{
								"inlineData": map[string]any{
									"mimeType": "image/png",
									"data":     pngB64,
								},
							},
						},
					},
				},
			},
		})
	}))
	defer geminiSrv.Close()

	refSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer refSrv.Close()

	yingzoGroup := Group{
		ID:                   99,
		Name:                 "yingzo",
		Platform:             PlatformComposite,
		Status:               StatusActive,
		SubscriptionType:     SubscriptionTypeStandard,
		RateMultiplier:       1.0,
		AllowImageGeneration: true,
	}
	groupRepo := newYingzoTestGroupRepo(yingzoGroup)
	accRepo := newYingzoTestAccountRepo()

	openAIAcc := &Account{
		ID:          11,
		Name:        "OpenAI-HeaderOverride",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    10,
		Credentials: map[string]any{
			"api_key":                 "sk-hdr-test",
			"base_url":                openAISrv.URL,
			"header_override_enabled": true,
			"header_overrides":        map[string]any{"X-Override-Flag": "enabled"},
			"custom_headers":          map[string]any{"X-Custom-Tenant": "yingzo"},
			"model_mapping":           map[string]any{"gpt-image-2.5-flare": "gpt-image-2.5-flare-oa"},
		},
	}
	geminiAcc := &Account{
		ID:          12,
		Name:        "Gemini-Native-Image",
		Platform:    PlatformGemini,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    10,
		Credentials: map[string]any{
			"api_key":       "AIza-test-key",
			"base_url":      geminiSrv.URL,
			"model_mapping": map[string]any{"gemini-2.5-flash-image": "gemini-2.5-flash-image"},
		},
	}
	require.NoError(t, accRepo.Create(context.Background(), openAIAcc))
	require.NoError(t, accRepo.Create(context.Background(), geminiAcc))
	require.NoError(t, accRepo.BindGroups(context.Background(), 11, []int64{99}))
	require.NoError(t, accRepo.BindGroups(context.Background(), 12, []int64{99}))

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), accRepo)
	svc.SetGroupRepository(groupRepo)
	svc.SetHTTPClient(openAISrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)

	// 1. 验证专用长超时 Client（300s 且复用注入 Transport）
	imgClient := svc.accountImageHTTPClient()
	require.Equal(t, 300*time.Second, imgClient.Timeout)
	require.Equal(t, openAISrv.Client().Transport, imgClient.Transport)

	// 2. 验证 OpenAI 自定义请求头与 header_overrides 生效
	tOpenAI, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-hdr-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    "gpt-image-2.5-flare",
		Input:    MediaTaskInput{Prompt: "studio lamp"},
		Params:   map[string]any{"size": "1024x1024"},
	})
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), tOpenAI.TaskID))
	require.Equal(t, "yingzo", capturedOpenAICustomHdr)
	require.Equal(t, "enabled", capturedOpenAIOverrideHdr)

	// 3. 验证 Gemini 原生 :generateContent 协议（含参考图 inlineData 与响应 inlineData 转存 OSS）
	tGemini, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-gemini-img-1", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    "gemini-2.5-flash-image",
		Input: MediaTaskInput{
			Prompt:          "watercolor style portrait",
			InputObjectKeys: []string{refSrv.URL + "/ref.png"},
		},
		Params: map[string]any{"size": "1024x1024"},
	})
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), tGemini.TaskID))
	require.Equal(t, "/v1beta/models/gemini-2.5-flash-image:generateContent", capturedGeminiPath)
	require.Equal(t, "AIza-test-key", capturedGeminiAPIKey)
	require.Equal(t, []any{"TEXT", "IMAGE"}, capturedGeminiModalities)
	require.True(t, capturedGeminiRefInline)

	doneGemini, err := svc.GetTask(context.Background(), 1, tGemini.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneGemini.Status)
	require.Len(t, doneGemini.Outputs, 1)
	require.Equal(t, 512, doneGemini.Outputs[0].Width)
	require.Equal(t, 512, doneGemini.Outputs[0].Height)
	require.True(t, strings.HasPrefix(doneGemini.Outputs[0].ObjectKey, "transit/outputs/"))
}
