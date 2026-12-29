//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const balanceHoldExtendMinDelta = 5 * time.Minute

type memBalanceHoldRepo struct {
	mu           sync.Mutex
	holds        map[string]*BalanceHoldRecord
	userBalances map[int64]float64
	userFrozen   map[int64]float64
	tmBalances   map[int64]float64
	tmFrozen     map[int64]float64
	extendWrites int
}

func newMemBalanceHoldRepo() *memBalanceHoldRepo {
	return &memBalanceHoldRepo{
		holds:        map[string]*BalanceHoldRecord{},
		userBalances: map[int64]float64{1: 100.0},
		userFrozen:   map[int64]float64{},
		tmBalances:   map[int64]float64{501: 20.0},
		tmFrozen:     map[int64]float64{},
	}
}

func (r *memBalanceHoldRepo) ReserveBalanceHold(_ context.Context, rec *BalanceHoldRecord) (*BalanceHoldRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.holds {
		if existing.UserID == rec.UserID && existing.IdempotencyKey == rec.IdempotencyKey {
			cp := *existing
			cp.IdempotentReplay = true
			return &cp, nil
		}
	}
	if rec.LedgerScope == BillingLedgerScopeTeamMember && rec.TeamMemberID != nil {
		if r.tmBalances[*rec.TeamMemberID] < rec.HoldAmount {
			return nil, ErrInsufficientBalance
		}
		r.tmBalances[*rec.TeamMemberID] = QuantizeUsageBillingAmount(r.tmBalances[*rec.TeamMemberID] - rec.HoldAmount)
		r.tmFrozen[*rec.TeamMemberID] = QuantizeUsageBillingAmount(r.tmFrozen[*rec.TeamMemberID] + rec.HoldAmount)
	} else {
		if r.userBalances[rec.UserID] < rec.HoldAmount {
			return nil, ErrInsufficientBalance
		}
		r.userBalances[rec.UserID] = QuantizeUsageBillingAmount(r.userBalances[rec.UserID] - rec.HoldAmount)
		r.userFrozen[rec.UserID] = QuantizeUsageBillingAmount(r.userFrozen[rec.UserID] + rec.HoldAmount)
	}
	cp := *rec
	r.holds[rec.HoldID] = &cp
	return &cp, nil
}

func (r *memBalanceHoldRepo) SettleBalanceHold(_ context.Context, holdID string, actualCost float64) (*BalanceHoldSettlementResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.holds[holdID]
	if !ok {
		return nil, ErrBalanceHoldNotFound
	}
	if h.Status != BalanceHoldStatusActive {
		cp := *h
		return &BalanceHoldSettlementResult{Hold: &cp, AlreadyFinalized: true}, nil
	}
	diff := QuantizeUsageBillingAmount(h.HoldAmount - actualCost)
	if h.LedgerScope == BillingLedgerScopeTeamMember && h.TeamMemberID != nil {
		r.tmBalances[*h.TeamMemberID] = QuantizeUsageBillingAmount(r.tmBalances[*h.TeamMemberID] + diff)
		r.tmFrozen[*h.TeamMemberID] = QuantizeUsageBillingAmount(r.tmFrozen[*h.TeamMemberID] - h.HoldAmount)
	} else {
		r.userBalances[h.UserID] = QuantizeUsageBillingAmount(r.userBalances[h.UserID] + diff)
		r.userFrozen[h.UserID] = QuantizeUsageBillingAmount(r.userFrozen[h.UserID] - h.HoldAmount)
	}
	h.Status = BalanceHoldStatusSettled
	h.SettledAmount = actualCost
	cp := *h
	return &BalanceHoldSettlementResult{Hold: &cp}, nil
}

func (r *memBalanceHoldRepo) ReleaseBalanceHold(_ context.Context, holdID string, targetStatus string) (*BalanceHoldSettlementResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.holds[holdID]
	if !ok {
		return nil, ErrBalanceHoldNotFound
	}
	if h.Status != BalanceHoldStatusActive {
		cp := *h
		return &BalanceHoldSettlementResult{Hold: &cp, AlreadyFinalized: true}, nil
	}
	if h.LedgerScope == BillingLedgerScopeTeamMember && h.TeamMemberID != nil {
		r.tmBalances[*h.TeamMemberID] = QuantizeUsageBillingAmount(r.tmBalances[*h.TeamMemberID] + h.HoldAmount)
		r.tmFrozen[*h.TeamMemberID] = QuantizeUsageBillingAmount(r.tmFrozen[*h.TeamMemberID] - h.HoldAmount)
	} else {
		r.userBalances[h.UserID] = QuantizeUsageBillingAmount(r.userBalances[h.UserID] + h.HoldAmount)
		r.userFrozen[h.UserID] = QuantizeUsageBillingAmount(r.userFrozen[h.UserID] - h.HoldAmount)
	}
	h.Status = targetStatus
	cp := *h
	return &BalanceHoldSettlementResult{Hold: &cp}, nil
}

func (r *memBalanceHoldRepo) GetBalanceHold(_ context.Context, holdID string) (*BalanceHoldRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.holds[holdID]
	if !ok {
		return nil, nil
	}
	cp := *h
	return &cp, nil
}

func (r *memBalanceHoldRepo) ListExpiredActiveHolds(_ context.Context, now time.Time, _ int) ([]BalanceHoldRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []BalanceHoldRecord
	for _, h := range r.holds {
		if h.Status == BalanceHoldStatusActive && !h.ExpiresAt.After(now) {
			out = append(out, *h)
		}
	}
	return out, nil
}

func (r *memBalanceHoldRepo) ExtendBalanceHold(_ context.Context, holdID string, newExpiresAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.holds[holdID]
	if !ok || h.Status != BalanceHoldStatusActive {
		return nil
	}
	target := newExpiresAt.UTC()
	if !h.ExpiresAt.Before(target.Add(-balanceHoldExtendMinDelta)) {
		return nil
	}
	h.ExpiresAt = target
	r.extendWrites++
	return nil
}

type memMediaTaskRepo struct {
	mu      sync.Mutex
	tasks   map[string]*MediaTaskRecord
	events  []MediaTaskEventRecord
	expired []string
}

func newMemMediaTaskRepo() *memMediaTaskRepo {
	return &memMediaTaskRepo{tasks: map[string]*MediaTaskRecord{}}
}

func (r *memMediaTaskRepo) CreateTask(_ context.Context, task *MediaTaskRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *task
	r.tasks[task.TaskID] = &cp
	return nil
}

func (r *memMediaTaskRepo) GetTaskByID(_ context.Context, taskID string) (*MediaTaskRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tasks[taskID]
	if !ok {
		return nil, nil
	}
	cp := *t
	return &cp, nil
}

func (r *memMediaTaskRepo) GetTaskByIdempotencyKey(_ context.Context, userID int64, idemKey string) (*MediaTaskRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.tasks {
		if t.UserID == userID && t.IdempotencyKey == idemKey {
			cp := *t
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *memMediaTaskRepo) GetTaskByUpstreamID(_ context.Context, providerName, upstreamTaskID string) (*MediaTaskRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.tasks {
		if t.ProviderName == providerName && t.UpstreamTaskID == upstreamTaskID {
			cp := *t
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *memMediaTaskRepo) ListTasksByUser(_ context.Context, userID int64, clientTaskID string, _, _ int) ([]MediaTaskRecord, int64, error) {
	return r.ListTasksByUserAndModality(context.Background(), userID, "", clientTaskID, 1, 100)
}

func (r *memMediaTaskRepo) ListTasksByUserAndModality(_ context.Context, userID int64, modality, clientTaskID string, _, _ int) ([]MediaTaskRecord, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []MediaTaskRecord
	for _, t := range r.tasks {
		if t.UserID == userID && (modality == "" || t.Modality == modality) && (clientTaskID == "" || t.ClientTaskID == clientTaskID) {
			out = append(out, *t)
		}
	}
	return out, int64(len(out)), nil
}

func (r *memMediaTaskRepo) UpdateTaskState(_ context.Context, task *MediaTaskRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *task
	r.tasks[task.TaskID] = &cp
	return nil
}

func (r *memMediaTaskRepo) ListDueTasks(_ context.Context, _ time.Time, _ int) ([]MediaTaskRecord, error) {
	return nil, nil
}

func (r *memMediaTaskRepo) AppendEvent(_ context.Context, ev MediaTaskEventRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
	return nil
}

func (r *memMediaTaskRepo) MarkTaskExpiredByHoldID(_ context.Context, holdID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expired = append(r.expired, holdID)
	for _, t := range r.tasks {
		if t.HoldID == holdID {
			t.Status = MediaTaskStatusExpired
		}
	}
	return nil
}

type fakeMediaProvider struct{}

func (fakeMediaProvider) Name() string { return "fake-media" }
func (fakeMediaProvider) Supports(modality, model string) bool {
	return modality == MediaModalityVideo && model == "fake-video-1"
}
func (fakeMediaProvider) ListCatalogModels(_ context.Context) ([]CatalogMediaModel, error) {
	return []CatalogMediaModel{
		{
			ID:                     "fake-video-1",
			Label:                  "Fake Video 1",
			Modality:               MediaModalityVideo,
			SupportsPrice:          true,
			SupportsReferenceOrder: true,
			SupportsRetake:         true,
		},
	}, nil
}
func (fakeMediaProvider) Quote(_ context.Context, _ MediaQuoteRequest) (*MediaQuoteResponse, error) {
	return &MediaQuoteResponse{Currency: "USD", EstimatedCost: 1.0, HoldAmount: 1.2, PricingRule: "fake"}, nil
}
func (fakeMediaProvider) SubmitTask(_ context.Context, _ MediaProviderSubmitRequest) (*MediaProviderSubmitResult, error) {
	return &MediaProviderSubmitResult{
		UpstreamTaskID: "up-vid-1",
		Status:         MediaTaskStatusRunning,
	}, nil
}
func (fakeMediaProvider) PollTask(_ context.Context, _ string) (*MediaProviderPollResult, error) {
	return &MediaProviderPollResult{
		Status:     MediaTaskStatusSucceeded,
		Progress:   100,
		ActualCost: 0.9,
		Outputs: []MediaProviderOutputBlob{
			{Index: 0, MimeType: "video/mp4", Data: []byte("fake-mp4-bytes"), Width: 1280, Height: 720, DurationMS: 5000},
		},
	}, nil
}
func (fakeMediaProvider) CancelTask(_ context.Context, _ string) error { return nil }
func (fakeMediaProvider) SynthesizeSpeech(_ context.Context, _ AudioSpeechRequest) (*MediaProviderOutputBlob, float64, error) {
	return &MediaProviderOutputBlob{MimeType: "audio/mpeg", Data: []byte("mp3")}, 0.05, nil
}
func (fakeMediaProvider) TranscribeAudio(_ context.Context, _ string, _ AudioTranscriptionRequest) (*AudioTranscriptionResult, error) {
	return &AudioTranscriptionResult{Text: "hello", Language: "en", Duration: 2.5, ActualCost: 0.02}, nil
}

func TestMediaTaskLifecycleTeamMemberHoldAndRecovery(t *testing.T) {
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	taskRepo := newMemMediaTaskRepo()
	registry := NewMediaProviderRegistry()
	registry.Register(fakeMediaProvider{})

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, nil, registry, nil)

	// 1. Catalog exposes capability flags
	catalog, err := svc.GetAppCatalog(context.Background())
	require.NoError(t, err)
	require.Len(t, catalog.VideoModels, 1)
	require.True(t, catalog.VideoModels[0].SupportsReferenceOrder)
	require.True(t, catalog.VideoModels[0].SupportsRetake)

	// 2. Team member submits video task -> reserves 1.20 from team_members (20 -> 18.80, frozen 1.20)
	teamID := int64(10)
	tmID := int64(501)
	ownerID := int64(2)
	keyID := int64(77)
	ledger := BillingLedgerContext{
		Scope:        BillingLedgerScopeTeamMember,
		TeamID:       &teamID,
		TeamMemberID: &tmID,
		OwnerUserID:  &ownerID,
		MemberUserID: 3,
	}

	created, err := svc.CreateTask(context.Background(), 3, &keyID, ledger, "idem-video-1", CreateMediaTaskRequest{
		ClientTaskID: "client-task-001",
		Modality:     MediaModalityVideo,
		Action:       "generate",
		Model:        "fake-video-1",
		Input:        MediaTaskInput{Prompt: "a flying bird"},
	})
	require.NoError(t, err)
	require.Equal(t, 1.2, created.HoldAmount)
	require.InDelta(t, 18.8, holdRepo.tmBalances[501], 1e-6)
	require.InDelta(t, 1.2, holdRepo.tmFrozen[501], 1e-6)

	// 幂等重放不重复冻结
	replay, err := svc.CreateTask(context.Background(), 3, &keyID, ledger, "idem-video-1", CreateMediaTaskRequest{
		ClientTaskID: "client-task-001",
		Modality:     MediaModalityVideo,
		Model:        "fake-video-1",
		Input:        MediaTaskInput{Prompt: "a flying bird"},
	})
	require.NoError(t, err)
	require.Equal(t, created.TaskID, replay.TaskID)
	require.InDelta(t, 18.8, holdRepo.tmBalances[501], 1e-6)

	// 3. 推进任务：queued -> running -> succeeded（actual_cost = 0.9，多退 0.3，余额 18.8 + 0.3 = 19.1，frozen = 0）
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))

	doneTask, err := svc.GetTask(context.Background(), 3, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.Equal(t, 0.9, doneTask.ActualCost)
	require.Len(t, doneTask.Outputs, 1)
	require.InDelta(t, 19.1, holdRepo.tmBalances[501], 1e-6)
	require.InDelta(t, 0.0, holdRepo.tmFrozen[501], 1e-6)

	// 4. 取消任务释放全部冻结
	created2, err := svc.CreateTask(context.Background(), 3, &keyID, ledger, "idem-video-2", CreateMediaTaskRequest{
		ClientTaskID: "client-task-002",
		Modality:     MediaModalityVideo,
		Model:        "fake-video-1",
		Input:        MediaTaskInput{Prompt: "cancel me"},
	})
	require.NoError(t, err)
	require.InDelta(t, 17.9, holdRepo.tmBalances[501], 1e-6)

	cancelled, err := svc.CancelTask(context.Background(), 3, created2.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusCancelled, cancelled.Status)
	require.InDelta(t, 19.1, holdRepo.tmBalances[501], 1e-6)
	require.InDelta(t, 0.0, holdRepo.tmFrozen[501], 1e-6)

	// 5. 超时巡检自动释放过期冻结（视频默认 2 小时租约：1h59m 不超时，超过 2 小时才兜底过期退费）
	created3, err := svc.CreateTask(context.Background(), 3, &keyID, ledger, "idem-video-3", CreateMediaTaskRequest{
		ClientTaskID: "client-task-003",
		Modality:     MediaModalityVideo,
		Model:        "fake-video-1",
		Input:        MediaTaskInput{Prompt: "expire me"},
	})
	require.NoError(t, err)
	recoveredBefore, err := svc.RecoverExpiredHolds(context.Background(), time.Now().UTC().Add(119*time.Minute))
	require.NoError(t, err)
	require.Equal(t, 0, recoveredBefore)
	recovered, err := svc.RecoverExpiredHolds(context.Background(), time.Now().UTC().Add(2*time.Hour+time.Minute))
	require.NoError(t, err)
	require.Equal(t, 1, recovered)
	expTask, err := svc.GetTask(context.Background(), 3, created3.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusExpired, expTask.Status)
	require.InDelta(t, 19.1, holdRepo.tmBalances[501], 1e-6)
}

func TestMediaTaskInputReferenceOrderSupportsObjectsAndStrings(t *testing.T) {
	var reqObj CreateMediaTaskRequest
	rawObj := `{"modality":"video","model":"fake-video-1","input":{"prompt":"p","reference_order":[{"type":"image","index":0},{"type":"video","index":1}]}}`
	require.NoError(t, json.Unmarshal([]byte(rawObj), &reqObj))
	require.Len(t, reqObj.Input.ReferenceOrder, 2)
	first, ok := reqObj.Input.ReferenceOrder[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "image", first["type"])
	require.Equal(t, float64(0), first["index"])

	var reqStr CreateMediaTaskRequest
	rawStr := `{"modality":"video","model":"fake-video-1","input":{"prompt":"p","reference_order":["image:0","video:1"]}}`
	require.NoError(t, json.Unmarshal([]byte(rawStr), &reqStr))
	require.Equal(t, []any{"image:0", "video:1"}, reqStr.Input.ReferenceOrder)
}

type fakeAllModalityProvider struct{}

func (fakeAllModalityProvider) Name() string { return "fake-all" }
func (fakeAllModalityProvider) Supports(modality, model string) bool {
	return (modality == MediaModalityVideo && model == "fake-video-1") ||
		(modality == MediaModalityImage && model == "fake-image-1") ||
		(modality == MediaModalityAudio && model == "fake-audio-1")
}
func (fakeAllModalityProvider) ListCatalogModels(_ context.Context) ([]CatalogMediaModel, error) {
	return nil, nil
}
func (fakeAllModalityProvider) Quote(_ context.Context, _ MediaQuoteRequest) (*MediaQuoteResponse, error) {
	return &MediaQuoteResponse{Currency: "CNY", EstimatedCost: 1.0, HoldAmount: 1.0, PricingRule: "fake"}, nil
}
func (fakeAllModalityProvider) SubmitTask(_ context.Context, _ MediaProviderSubmitRequest) (*MediaProviderSubmitResult, error) {
	return &MediaProviderSubmitResult{UpstreamTaskID: "up-1", Status: MediaTaskStatusRunning}, nil
}
func (fakeAllModalityProvider) PollTask(_ context.Context, _ string) (*MediaProviderPollResult, error) {
	return &MediaProviderPollResult{Status: MediaTaskStatusRunning, Progress: 10}, nil
}
func (fakeAllModalityProvider) CancelTask(_ context.Context, _ string) error { return nil }
func (fakeAllModalityProvider) SynthesizeSpeech(_ context.Context, _ AudioSpeechRequest) (*MediaProviderOutputBlob, float64, error) {
	return nil, 0, nil
}
func (fakeAllModalityProvider) TranscribeAudio(_ context.Context, _ string, _ AudioTranscriptionRequest) (*AudioTranscriptionResult, error) {
	return nil, nil
}

func TestMediaTaskHoldTTLByModality(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	holdSvc.nowFunc = clock
	taskRepo := newMemMediaTaskRepo()
	registry := NewMediaProviderRegistry()
	registry.Register(fakeAllModalityProvider{})

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, nil, registry, nil)
	svc.nowFunc = clock

	ledger := BillingLedgerContext{Scope: BillingLedgerScopePersonal}
	vidResp, err := svc.CreateTask(context.Background(), 1, nil, ledger, "idem-ttl-vid", CreateMediaTaskRequest{
		Modality: MediaModalityVideo,
		Model:    "fake-video-1",
		Input:    MediaTaskInput{Prompt: "video prompt"},
	})
	require.NoError(t, err)
	imgResp, err := svc.CreateTask(context.Background(), 1, nil, ledger, "idem-ttl-img", CreateMediaTaskRequest{
		Modality: MediaModalityImage,
		Model:    "fake-image-1",
		Input:    MediaTaskInput{Prompt: "image prompt"},
	})
	require.NoError(t, err)
	audResp, err := svc.CreateTask(context.Background(), 1, nil, ledger, "idem-ttl-aud", CreateMediaTaskRequest{
		Modality: MediaModalityAudio,
		Model:    "fake-audio-1",
		Input:    MediaTaskInput{Prompt: "audio prompt"},
	})
	require.NoError(t, err)

	vidTask, _ := taskRepo.GetTaskByID(context.Background(), vidResp.TaskID)
	imgTask, _ := taskRepo.GetTaskByID(context.Background(), imgResp.TaskID)
	audTask, _ := taskRepo.GetTaskByID(context.Background(), audResp.TaskID)
	vidHold, _ := holdRepo.GetBalanceHold(context.Background(), vidTask.HoldID)
	imgHold, _ := holdRepo.GetBalanceHold(context.Background(), imgTask.HoldID)
	audHold, _ := holdRepo.GetBalanceHold(context.Background(), audTask.HoldID)

	require.Equal(t, now.Add(VideoBalanceHoldTTL), vidHold.ExpiresAt)
	require.Equal(t, now.Add(DefaultBalanceHoldTTL), imgHold.ExpiresAt)
	require.Equal(t, now.Add(DefaultBalanceHoldTTL), audHold.ExpiresAt)

	// T+30m+1s：图片与音频按 30 分钟过期退费，视频保持存活
	recovered, err := svc.RecoverExpiredHolds(context.Background(), now.Add(30*time.Minute+time.Second))
	require.NoError(t, err)
	require.Equal(t, 2, recovered)

	imgAfter, _ := taskRepo.GetTaskByID(context.Background(), imgResp.TaskID)
	audAfter, _ := taskRepo.GetTaskByID(context.Background(), audResp.TaskID)
	vidAfter, _ := taskRepo.GetTaskByID(context.Background(), vidResp.TaskID)
	require.Equal(t, MediaTaskStatusExpired, imgAfter.Status)
	require.Equal(t, MediaTaskStatusExpired, audAfter.Status)
	require.Equal(t, MediaTaskStatusQueued, vidAfter.Status)

	// T+1h 与 T+1h59m：视频仍不超时
	for _, offset := range []time.Duration{time.Hour, 119 * time.Minute} {
		rec, err := svc.RecoverExpiredHolds(context.Background(), now.Add(offset))
		require.NoError(t, err)
		require.Equal(t, 0, rec)
	}

	// T+2h+1s：视频彻底无心跳超 2 小时，兜底过期退费
	recFinal, err := svc.RecoverExpiredHolds(context.Background(), now.Add(2*time.Hour+time.Second))
	require.NoError(t, err)
	require.Equal(t, 1, recFinal)
	vidFinal, _ := taskRepo.GetTaskByID(context.Background(), vidResp.TaskID)
	require.Equal(t, MediaTaskStatusExpired, vidFinal.Status)
	require.InDelta(t, 100.0, holdRepo.userBalances[1], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)
}

func TestVideoTaskHeartbeatLeaseRenewalAcross2HoursAndThrottle(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("long-running-muse-mp4"))
	}))
	defer cdnSrv.Close()

	var pollStep atomic.Int32
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/videos" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"muse_long_1","status":"queued"}`))
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/videos/muse_long_1" {
			step := pollStep.Add(1)
			switch step {
			case 1:
				w.WriteHeader(http.StatusBadGateway)
			case 2:
				w.WriteHeader(http.StatusTooManyRequests)
			case 3:
				w.WriteHeader(http.StatusRequestTimeout) // HTTP 408 必须按瞬时错误处理
			case 4:
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"muse_long_1","status":"stitching","progress":60}`))
			case 5:
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"muse_long_1","status":"in_progress","progress":65}`))
			default:
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id":         "muse_long_1",
					"status":     "completed",
					"duration":   10,
					"resolution": "720p",
					"url":        cdnSrv.URL + "/long.mp4",
				})
			}
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer upstreamSrv.Close()

	ossSvc, _ := newTestOSSServiceForVideo(t)
	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	holdSvc.nowFunc = clock
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(upstreamSrv.Client())
	_, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-LongLease",
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     upstreamSrv.URL,
		APIKey:      "sk-long-lease",
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, ossSvc, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.SetHTTPClient(cdnSrv.Client())
	svc.SetAllowLoopbackURLsForTest(true)
	svc.nowFunc = clock

	// T0 建单并提交（初始租约 T0+2h）
	req := UnifiedVideoRequest{
		Model:      VideoModelMuseVideo20,
		Prompt:     "long video heartbeat test",
		Resolution: "720p",
		Ratio:      "16:9",
		Duration:   intPtr(10),
	}
	created, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-long-lease", req.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.InDelta(t, 0.70, created.HoldAmount, 1e-6)

	taskRec, _ := taskRepo.GetTaskByID(context.Background(), created.TaskID)
	initialHold, _ := holdRepo.GetBalanceHold(context.Background(), taskRec.HoldID)
	require.Equal(t, now.Add(2*time.Hour), initialHold.ExpiresAt)

	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID)) // Submit

	// 期间 502 / 429 / 408 瞬时抖动：不触发续期，RetryCount 累计至 3
	for idx, offset := range []time.Duration{10 * time.Minute, 20 * time.Minute, 30 * time.Minute} {
		now = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).Add(offset)
		require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
		curTask, _ := taskRepo.GetTaskByID(context.Background(), created.TaskID)
		require.Equal(t, idx+1, curTask.RetryCount)
		curHold, _ := holdRepo.GetBalanceHold(context.Background(), taskRec.HoldID)
		require.Equal(t, time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), curHold.ExpiresAt)
		require.Equal(t, 0, holdRepo.extendWrites)
	}

	// T+1h30m 上游返回 stitching（存活中间态）：顺延冻结至 T+3h30m，且重置 RetryCount=0
	t0 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	now = t0.Add(90 * time.Minute)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	curTask, _ := taskRepo.GetTaskByID(context.Background(), created.TaskID)
	require.Equal(t, MediaTaskStatusRunning, curTask.Status)
	require.Equal(t, 60, curTask.Progress)
	require.Equal(t, 0, curTask.RetryCount, "alive upstream poll must reset RetryCount to 0")
	curHold, _ := holdRepo.GetBalanceHold(context.Background(), taskRec.HoldID)
	require.Equal(t, t0.Add(210*time.Minute), curHold.ExpiresAt)
	require.Equal(t, 1, holdRepo.extendWrites)

	// T+1h32m（2 分钟后）再次轮询存活：命中 5 分钟节流窗口，不重复写库
	now = t0.Add(92 * time.Minute)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	curTask, _ = taskRepo.GetTaskByID(context.Background(), created.TaskID)
	require.Equal(t, 65, curTask.Progress)
	require.Equal(t, 1, holdRepo.extendWrites, "5-minute throttle must prevent redundant DB writes")

	// T+2h30m（已超过初始 2 小时）巡检：因心跳续期至 T+3h30m，绝不判超时
	now = t0.Add(150 * time.Minute)
	recovered, err := svc.RecoverExpiredHolds(context.Background(), now)
	require.NoError(t, err)
	require.Equal(t, 0, recovered)

	// T+2h40m 上游返回 completed：下载落盘前再次顺延冻结并精准结算
	now = t0.Add(160 * time.Minute)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), created.TaskID))
	doneTask, err := svc.GetTask(context.Background(), 1, created.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusSucceeded, doneTask.Status)
	require.InDelta(t, 0.70, doneTask.ActualCost, 1e-6)
	require.InDelta(t, 99.30, holdRepo.userBalances[1], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)
	require.Equal(t, 2, holdRepo.extendWrites, "download phase should renew hold once before persistence")
}

func TestVideoTaskHardExpiryAfter2HoursNoHeartbeatAndUpstreamTimeout(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	now := t0
	clock := func() time.Time { return now }

	var lostPolls atomic.Int32
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/videos" {
			w.Header().Set("Content-Type", "application/json")
			if r.Header.Get("Idempotency-Key") == "idem-upstream-timeout" {
				_, _ = w.Write([]byte(`{"id":"muse_to_1","status":"queued"}`))
			} else {
				_, _ = w.Write([]byte(`{"id":"muse_lost_1","status":"queued"}`))
			}
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/videos/muse_lost_1" {
			if lostPolls.Add(1) == 1 {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"muse_lost_1","status":"running","progress":20}`))
				return
			}
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/videos/muse_to_1" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"muse_to_1","status":"timeout","error":{"message":"upstream provider timeout"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer upstreamSrv.Close()

	holdRepo := newMemBalanceHoldRepo()
	holdSvc := NewBalanceHoldService(holdRepo, nil, nil)
	holdSvc.nowFunc = clock
	taskRepo := newMemMediaTaskRepo()
	accRepo := newMemMediaAccountRepo(taskRepo)
	accSvc := NewMediaAccountService(accRepo, stubEncryptor{})
	accSvc.SetHTTPClient(upstreamSrv.Client())
	_, err := accSvc.Create(context.Background(), CreateMediaAccountInput{
		Name:        "MaiToken-TimeoutCheck",
		AdapterType: VideoAdapterMaiToken,
		BaseURL:     upstreamSrv.URL,
		APIKey:      "sk-timeout-check",
	})
	require.NoError(t, err)

	svc := NewMediaTaskService(taskRepo, nil, nil, holdSvc, nil, NewMediaProviderRegistry(), nil)
	svc.SetMediaAccountService(accSvc)
	svc.nowFunc = clock

	// 场景 A：T+1h30m 续期至 T+3h30m 后彻底失联，T+3h29m 仍不超时，T+3h31m 兜底过期退费
	reqLost := UnifiedVideoRequest{
		Model:      VideoModelMuseVideo20,
		Prompt:     "lost heartbeat test",
		Resolution: "720p",
		Ratio:      "16:9",
		Duration:   intPtr(10),
	}
	createdLost, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-lost-heartbeat", reqLost.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdLost.TaskID)) // Submit

	now = t0.Add(90 * time.Minute)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdLost.TaskID)) // 收到一次 running，续期至 T+3h30m

	// 后续持续失联 502，不可触发续期
	now = t0.Add(150 * time.Minute)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdLost.TaskID))
	rec1, err := svc.RecoverExpiredHolds(context.Background(), t0.Add(209*time.Minute))
	require.NoError(t, err)
	require.Equal(t, 0, rec1)

	rec2, err := svc.RecoverExpiredHolds(context.Background(), t0.Add(211*time.Minute))
	require.NoError(t, err)
	require.Equal(t, 1, rec2)
	lostTask, err := svc.GetTask(context.Background(), 1, createdLost.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusExpired, lostTask.Status)
	require.InDelta(t, 100.0, holdRepo.userBalances[1], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)

	// 场景 B：上游明确返回 status="timeout" -> 立即终结为 failed (UPSTREAM_TIMEOUT) 并全额退费
	now = t0
	reqTO := UnifiedVideoRequest{
		Model:      VideoModelMuseVideo20,
		Prompt:     "upstream explicit timeout",
		Resolution: "720p",
		Ratio:      "16:9",
		Duration:   intPtr(5),
	}
	createdTO, err := svc.CreateTask(context.Background(), 1, nil, BillingLedgerContext{Scope: BillingLedgerScopePersonal}, "idem-upstream-timeout", reqTO.ToCreateMediaTaskRequest())
	require.NoError(t, err)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdTO.TaskID)) // Submit
	now = t0.Add(5 * time.Minute)
	require.NoError(t, svc.ProcessTaskOnce(context.Background(), createdTO.TaskID)) // Poll -> timeout

	toTask, err := svc.GetTask(context.Background(), 1, createdTO.TaskID)
	require.NoError(t, err)
	require.Equal(t, MediaTaskStatusFailed, toTask.Status)
	require.Equal(t, "UPSTREAM_TIMEOUT", toTask.ErrorCode)
	require.Equal(t, "upstream provider timeout", toTask.ErrorMessage)
	require.InDelta(t, 100.0, holdRepo.userBalances[1], 1e-6)
	require.InDelta(t, 0.0, holdRepo.userFrozen[1], 1e-6)
}

func TestVideoDownloadLongTimeoutClientAndTransientReadRetry(t *testing.T) {
	// 1. 视频下载客户端必须独立持有 10 分钟超时，不随普通 RPC client 缩回 30s/60s
	svc := NewMediaTaskService(newMemMediaTaskRepo(), nil, nil, nil, nil, NewMediaProviderRegistry(), nil)
	require.Equal(t, videoDownloadTimeout, svc.videoDownloadClient().Timeout)
	require.Equal(t, 10*time.Minute, svc.videoDownloadClient().Timeout)

	svc.SetHTTPClient(&http.Client{Timeout: 30 * time.Second})
	require.Equal(t, 10*time.Minute, svc.videoDownloadClient().Timeout)

	// 2. 下载大视频读取响应体中途断连 -> 返回 Transient=true 的 UpstreamVideoError 供后续重试
	truncatedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "hijack unsupported", http.StatusInternalServerError)
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: video/mp4\r\nContent-Length: 4096\r\n\r\npartial-mp4-chunk")
		_ = buf.Flush()
	}))
	defer truncatedSrv.Close()

	_, _, err := downloadVideoBinary(context.Background(), truncatedSrv.Client(), truncatedSrv.URL+"/big.mp4", "")
	require.Error(t, err)
	var upErr *UpstreamVideoError
	require.True(t, errors.As(err, &upErr), "truncated read must return *UpstreamVideoError, got %T: %v", err, err)
	require.True(t, upErr.Transient)
	require.Equal(t, "UPSTREAM_DOWNLOAD_READ_ERROR", upErr.Code)
}
