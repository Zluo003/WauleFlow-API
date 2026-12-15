//go:build unit

package service

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type memBalanceHoldRepo struct {
	mu           sync.Mutex
	holds        map[string]*BalanceHoldRecord
	userBalances map[int64]float64
	userFrozen   map[int64]float64
	tmBalances   map[int64]float64
	tmFrozen     map[int64]float64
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

	// 5. 超时巡检自动释放过期冻结
	created3, err := svc.CreateTask(context.Background(), 3, &keyID, ledger, "idem-video-3", CreateMediaTaskRequest{
		ClientTaskID: "client-task-003",
		Modality:     MediaModalityVideo,
		Model:        "fake-video-1",
		Input:        MediaTaskInput{Prompt: "expire me"},
	})
	require.NoError(t, err)
	recovered, err := svc.RecoverExpiredHolds(context.Background(), time.Now().UTC().Add(2*time.Hour))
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
