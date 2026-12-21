package midjourney

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ManagerOption 用于定制 Manager 行为（主要供单测注入本地 mock 网关/REST 地址与缩短节流时间）。
type ManagerOption func(*managerConfig)

type managerConfig struct {
	clientOpts   clientOptions
	taskTTL      time.Duration
	defaultLimit time.Duration
}

func withClientOptions(opts clientOptions) ManagerOption {
	return func(cfg *managerConfig) {
		cfg.clientOpts = opts
	}
}

func withTaskRetentionTTL(ttl time.Duration) ManagerOption {
	return func(cfg *managerConfig) {
		if ttl > 0 {
			cfg.taskTTL = ttl
		}
	}
}

type managedTask struct {
	mu       sync.RWMutex
	snapshot BridgeTaskSnapshot
	cancel   context.CancelFunc
}

func (t *managedTask) getSnapshot() *BridgeTaskSnapshot {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.snapshot.clone()
}

func (t *managedTask) update(fn func(s *BridgeTaskSnapshot)) {
	t.mu.Lock()
	fn(&t.snapshot)
	t.snapshot.UpdatedAt = time.Now()
	t.mu.Unlock()
}

// Manager 是多账号 Discord 长连接号池管理器与内存异步任务追踪器。
// 核心职责：
//  1. 按 AccountID + 配置指纹（Token SHA-256 + ServerID + ChannelID + ProxyURL）复用长连接；
//  2. 当同一 AccountID 的凭据发生变化时，平滑替换并关闭旧长连接；
//  3. 为网关层提供 SubmitImagine / SubmitUpscale4K / GetTask / CancelTask / TestConnection / DownloadImage 统一接口。
type Manager struct {
	cfg managerConfig

	clientsMu sync.Mutex
	clients   map[int64]*accountClient
	closed    bool

	tasksMu sync.RWMutex
	tasks   map[string]*managedTask
	bgWG    sync.WaitGroup
}

// NewManager 创建 Midjourney Discord 多账号管理器。
func NewManager(opts ...ManagerOption) *Manager {
	cfg := managerConfig{
		clientOpts:   defaultClientOptions(),
		taskTTL:      defaultTaskRetentionTTL,
		defaultLimit: defaultTaskTimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return &Manager{
		cfg:     cfg,
		clients: make(map[int64]*accountClient),
		tasks:   make(map[string]*managedTask),
	}
}

// getOrCreateClient 按 AccountID 与配置指纹复用客户端；配置变更时平滑关闭旧客户端并重建。
func (m *Manager) getOrCreateClient(creds AccountCredentials) (*accountClient, error) {
	normCreds, err := creds.normalized()
	if err != nil {
		return nil, err
	}
	fp := normCreds.fingerprint()

	m.clientsMu.Lock()
	if m.closed {
		m.clientsMu.Unlock()
		return nil, ErrClientClosed
	}

	var staleClient *accountClient
	if existing, ok := m.clients[normCreds.AccountID]; ok {
		if existing.fingerprint == fp && existing.isReusable() {
			m.clientsMu.Unlock()
			return existing, nil
		}
		staleClient = existing
		delete(m.clients, normCreds.AccountID)
	}

	nextClient, err := newAccountClient(normCreds, m.cfg.clientOpts)
	if err != nil {
		m.clientsMu.Unlock()
		if staleClient != nil {
			go staleClient.close()
		}
		return nil, err
	}
	m.clients[normCreds.AccountID] = nextClient
	m.clientsMu.Unlock()

	if staleClient != nil {
		// 在锁外异步优雅关闭旧客户端，避免阻塞其他账号操作。
		go staleClient.close()
	}
	return nextClient, nil
}

// CloseAccount 主动断开并移除指定账号的长连接客户端。
func (m *Manager) CloseAccount(accountID int64) {
	m.clientsMu.Lock()
	existing := m.clients[accountID]
	delete(m.clients, accountID)
	m.clientsMu.Unlock()

	if existing != nil {
		existing.close()
	}
}

// Close 优雅关闭所有账号长连接并取消全部在途任务，确保零 goroutine 泄漏。
func (m *Manager) Close() {
	m.clientsMu.Lock()
	m.closed = true
	clients := make([]*accountClient, 0, len(m.clients))
	for id, c := range m.clients {
		clients = append(clients, c)
		delete(m.clients, id)
	}
	m.clientsMu.Unlock()

	m.tasksMu.RLock()
	cancels := make([]context.CancelFunc, 0, len(m.tasks))
	for _, t := range m.tasks {
		t.mu.RLock()
		if t.cancel != nil {
			cancels = append(cancels, t.cancel)
		}
		t.mu.RUnlock()
	}
	m.tasksMu.RUnlock()

	for _, cancel := range cancels {
		cancel()
	}
	for _, c := range clients {
		c.close()
	}
	m.bgWG.Wait()
}

// SubmitImagine 发起 Midjourney V9 首轮四宫格生图任务（默认 1K SD，严禁传 --hd/--fast/--relax 等）。
// 同步完成入参校验、提示词清洗、Gateway READY 与 /interactions 提交；若认证/风控/限流失败立即同步返回 *ProtocolError，
// 提交成功后返回本地 taskID，后台协程持续监听 WS 进度直至成图。
func (m *Manager) SubmitImagine(ctx context.Context, creds AccountCredentials, req ImagineRequest) (string, error) {
	cleanedPrompt := SanitizePrompt(req.Prompt)
	initialFinalPrompt, err := BuildImaginePrompt(req.Prompt, req.AspectRatio, req.ReferenceImageURLs)
	if err != nil {
		return "", err
	}

	client, err := m.getOrCreateClient(creds)
	if err != nil {
		return "", err
	}

	usedDiscordUpload := false
	finalPrompt := initialFinalPrompt
	if client.creds.UploadRefToDiscord && len(req.ReferenceImageURLs) > 0 {
		cdnURLs, upErr := client.rest.uploadReferenceImages(ctx, req.ReferenceImageURLs)
		if upErr != nil {
			return "", upErr
		}
		finalPrompt, err = BuildImaginePrompt(req.Prompt, req.AspectRatio, cdnURLs)
		if err != nil {
			return "", err
		}
		usedDiscordUpload = true
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = m.cfg.defaultLimit
	}
	taskID := "mj_img_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	now := time.Now()
	taskCtx, taskCancel := context.WithTimeout(context.Background(), timeout)

	mt := &managedTask{
		snapshot: BridgeTaskSnapshot{
			TaskID:    taskID,
			AccountID: client.creds.AccountID,
			Action:    ActionImagine,
			Status:    TaskStatusRunning,
			Progress:  0,
			Stage:     StageGenerating,
			CreatedAt: now,
			UpdatedAt: now,
		},
		cancel: taskCancel,
	}

	onProgress := func(pct int) {
		mt.update(func(s *BridgeTaskSnapshot) {
			if s.Status == TaskStatusRunning && pct > s.Progress {
				s.Progress = pct
			}
		})
	}

	pending, err := client.submitImagineInteraction(ctx, finalPrompt, cleanedPrompt, onProgress)
	if err != nil {
		taskCancel()
		return "", err
	}

	m.storeTask(mt)
	m.bgWG.Add(1)
	go func() {
		defer m.bgWG.Done()
		defer taskCancel()

		outcome := client.waitPending(taskCtx, pending)

		// 若首次直传公网参考图 URL 被 MJ 拒绝拉取，自动回退上传至 Discord 频道 /attachments 重试一次。
		// 回退过程中的鉴权/限流/风控等结构化错误必须完整保留，不得被旧的 ErrReferenceImageFailed 覆盖。
		if outcome.Err != nil &&
			errors.Is(outcome.Err, ErrReferenceImageFailed) &&
			!usedDiscordUpload &&
			len(req.ReferenceImageURLs) > 0 &&
			taskCtx.Err() == nil {
			cdnURLs, upErr := client.rest.uploadReferenceImages(taskCtx, req.ReferenceImageURLs)
			if upErr != nil {
				outcome = interactionOutcome{Err: upErr}
			} else if retryPrompt, buildErr := BuildImaginePrompt(req.Prompt, req.AspectRatio, cdnURLs); buildErr != nil {
				outcome = interactionOutcome{Err: buildErr}
			} else if retryPending, subErr := client.submitImagineInteraction(taskCtx, retryPrompt, cleanedPrompt, onProgress); subErr != nil {
				outcome = interactionOutcome{Err: subErr}
			} else {
				outcome = client.waitPending(taskCtx, retryPending)
			}
		}

		applyOutcomeToTask(mt, outcome, ActionImagine)
	}()

	return taskID, nil
}

// SubmitUpscale4K 发起二阶段选图一键 4K 放大任务：
//  1. 同步校验并点击四宫格对应象限的 U{Index} 按钮（1..4）；
//  2. 后台等待零 GPU 单图到达，动态解析单图消息 components 找到 V9 4K Upscale 按钮；
//  3. 自动触发点击 V9 4K Upscale 按钮并追踪进度，直至 4K 成品图到达。
func (m *Manager) SubmitUpscale4K(ctx context.Context, creds AccountCredentials, req Upscale4KRequest) (string, error) {
	sourceMsgID := strings.TrimSpace(req.SourceMessageID)
	uCustomID := strings.TrimSpace(req.UButtonCustomID)
	if sourceMsgID == "" || uCustomID == "" || req.Index < 1 || req.Index > 4 {
		return "", &ProtocolError{
			Code:       "MJ_INVALID_UPSCALE_REQUEST",
			Message:    "选图放大参数无效：需提供 SourceMessageID、UButtonCustomID 且 Index 须在 1..4 之间",
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidUpscaleRequest,
		}
	}

	client, err := m.getOrCreateClient(creds)
	if err != nil {
		return "", err
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = m.cfg.defaultLimit
	}
	taskID := "mj_up4k_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	now := time.Now()
	taskCtx, taskCancel := context.WithTimeout(context.Background(), timeout)

	mt := &managedTask{
		snapshot: BridgeTaskSnapshot{
			TaskID:    taskID,
			AccountID: client.creds.AccountID,
			Action:    ActionUpscale4K,
			Status:    TaskStatusRunning,
			Progress:  5,
			Stage:     StageSelectingSingle,
			CreatedAt: now,
			UpdatedAt: now,
		},
		cancel: taskCancel,
	}

	stage1Progress := func(pct int) {
		mapped := 5 + pct*25/100
		mt.update(func(s *BridgeTaskSnapshot) {
			if s.Status == TaskStatusRunning && mapped > s.Progress {
				s.Progress = mapped
			}
		})
	}

	// 同步点击四宫格 U{Index} 按钮，若账号异常（401/403/429/风控）立即返回给网关处理。
	stage1Pending, err := client.submitComponentInteraction(
		ctx,
		kindSelectSingle,
		sourceMsgID,
		req.SourceFlags,
		uCustomID,
		req.Index,
		"",
		stage1Progress,
	)
	if err != nil {
		taskCancel()
		return "", err
	}

	m.storeTask(mt)
	m.bgWG.Add(1)
	go func() {
		defer m.bgWG.Done()
		defer taskCancel()

		// 阶段 1：等待 U{Index} 返回单图消息及其按钮列表。
		singleOutcome := client.waitPending(taskCtx, stage1Pending)
		if singleOutcome.Err != nil {
			applyOutcomeToTask(mt, singleOutcome, ActionUpscale4K)
			return
		}

		upscale4KCustomID, _, found := FindUpscale4KButton(singleOutcome.Components)
		if !found {
			applyOutcomeToTask(mt, interactionOutcome{
				MessageID: singleOutcome.MessageID,
				Flags:     singleOutcome.Flags,
				Err: &ProtocolError{
					Code:           "MJ_UPSCALE_4K_BUTTON_NOT_FOUND",
					Message:        "单图消息中未找到 Midjourney V9 4K Upscale 按钮",
					HTTPStatus:     http.StatusBadGateway,
					ShouldFailover: false,
					ShouldCooldown: false,
					Transient:      false,
					Sentinel:       ErrUpscaleButtonNotFound,
				},
			}, ActionUpscale4K)
			return
		}

		mt.update(func(s *BridgeTaskSnapshot) {
			if s.Status == TaskStatusRunning {
				s.Stage = StageUpscaling4K
				if s.Progress < 35 {
					s.Progress = 35
				}
			}
		})

		stage2Progress := func(pct int) {
			mapped := 35 + pct*60/100
			if mapped > 95 {
				mapped = 95
			}
			mt.update(func(s *BridgeTaskSnapshot) {
				if s.Status == TaskStatusRunning && mapped > s.Progress {
					s.Progress = mapped
				}
			})
		}

		// 阶段 2：点击单图上的 V9 4K Upscale 按钮，等待最终 4K 成图到达。
		hintPrompt := extractBoldPrompt(singleOutcome.Content)
		stage2Pending, subErr := client.submitComponentInteraction(
			taskCtx,
			kindUpscale4K,
			singleOutcome.MessageID,
			singleOutcome.Flags,
			upscale4KCustomID,
			0,
			hintPrompt,
			stage2Progress,
		)
		if subErr != nil {
			applyOutcomeToTask(mt, interactionOutcome{Err: subErr}, ActionUpscale4K)
			return
		}

		finalOutcome := client.waitPending(taskCtx, stage2Pending)
		applyOutcomeToTask(mt, finalOutcome, ActionUpscale4K)
	}()

	return taskID, nil
}

// GetTask 返回指定任务的线程安全状态快照深拷贝。
func (m *Manager) GetTask(taskID string) (*BridgeTaskSnapshot, bool) {
	m.tasksMu.RLock()
	mt, ok := m.tasks[strings.TrimSpace(taskID)]
	m.tasksMu.RUnlock()
	if !ok || mt == nil {
		return nil, false
	}
	return mt.getSnapshot(), true
}

// CancelTask 取消指定在途任务，释放对应追踪状态与协程。
func (m *Manager) CancelTask(taskID string) {
	m.tasksMu.RLock()
	mt, ok := m.tasks[strings.TrimSpace(taskID)]
	m.tasksMu.RUnlock()
	if !ok || mt == nil {
		return
	}

	var cancel context.CancelFunc
	mt.mu.Lock()
	if mt.snapshot.Status == TaskStatusQueued || mt.snapshot.Status == TaskStatusRunning {
		now := time.Now()
		mt.snapshot.Status = TaskStatusCancelled
		mt.snapshot.Stage = StageCancelled
		mt.snapshot.ErrorCode = "MJ_TASK_CANCELLED"
		mt.snapshot.ErrorMessage = "任务已取消"
		mt.snapshot.UpdatedAt = now
		mt.snapshot.CompletedAt = &now
		cancel = mt.cancel
	}
	mt.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}

// TestConnection 端到端探测账号可用性（免污染号池）：
//  1. 校验 Token、ServerID、ChannelID、ProxyURL 格式；
//  2. 验证 GET /users/@me 鉴权通过；
//  3. 验证 GET /channels/{channel_id} 频道可访问且归属目标 ServerID；
//  4. 验证 GET /guilds/{server_id}/application-command-index 存在官方 MJ Bot 的 /imagine 命令；
//  5. 验证 Discord Gateway WS 握手并收到 READY。
func (m *Manager) TestConnection(ctx context.Context, creds AccountCredentials) (*ConnectionTestResult, error) {
	start := time.Now()
	normCreds, err := creds.normalized()
	if err != nil {
		pe := asProtocolError(err)
		status := http.StatusBadRequest
		msg := redactSecret(err.Error(), creds.redactionSecrets()...)
		if pe != nil {
			status = pe.HTTPStatus
			msg = redactSecret(pe.Message, creds.redactionSecrets()...)
		}
		return &ConnectionTestResult{
			OK:         false,
			LatencyMS:  time.Since(start).Milliseconds(),
			HTTPStatus: status,
			Message:    msg,
		}, nil
	}

	probeClient, err := newAccountClient(normCreds, m.cfg.clientOpts)
	if err != nil {
		return &ConnectionTestResult{
			OK:         false,
			LatencyMS:  time.Since(start).Milliseconds(),
			HTTPStatus: http.StatusBadRequest,
			Message:    redactSecret(err.Error(), normCreds.redactionSecrets()...),
		}, nil
	}
	defer probeClient.close()

	// 1. 验证用户 Token。
	user, status, err := probeClient.rest.getCurrentUser(ctx)
	if err != nil {
		return buildFailedTestResult(start, status, err), nil
	}

	// 2. 验证频道访问与服务器归属。
	ch, status, err := probeClient.rest.getChannel(ctx, normCreds.ChannelID)
	if err != nil {
		return buildFailedTestResult(start, status, err), nil
	}
	if ch.GuildID != "" && ch.GuildID != normCreds.ServerID {
		return &ConnectionTestResult{
			OK:         false,
			LatencyMS:  time.Since(start).Milliseconds(),
			HTTPStatus: http.StatusBadRequest,
			Message:    fmt.Sprintf("频道 %s 所属服务器 (%s) 与配置的 ServerID (%s) 不一致", normCreds.ChannelID, ch.GuildID, normCreds.ServerID),
		}, nil
	}

	// 3. 验证服务器内官方 Midjourney Bot /imagine 命令可用。
	cmd, status, err := probeClient.rest.fetchImagineCommand(ctx, normCreds.ServerID)
	if err != nil {
		return buildFailedTestResult(start, status, err), nil
	}

	// 4. 验证 Gateway WebSocket 握手与 READY（使用独立短超时保护）。
	wsCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		wsCtx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	if _, err := probeClient.ensureReadySession(wsCtx); err != nil {
		return buildFailedTestResult(start, http.StatusBadGateway, err), nil
	}

	return &ConnectionTestResult{
		OK:             true,
		LatencyMS:      time.Since(start).Milliseconds(),
		HTTPStatus:     http.StatusOK,
		Message:        "Discord 账号、频道、Midjourney /imagine 命令及 Gateway 连接均正常",
		BotUserID:      user.ID,
		CommandID:      cmd.ID,
		CommandVersion: cmd.Version,
		DetectedModels: []string{"midjourney-v9"},
	}, nil
}

// DownloadImage 通过指定账号配置的代理下载 Discord CDN 成品图并解析真实 MIME 与像素尺寸，供网关转存阿里云 OSS。
func (m *Manager) DownloadImage(ctx context.Context, creds AccountCredentials, imageURL string) ([]byte, string, int, int, error) {
	// 优先复用池内已有客户端的下载通道，不额外创建 Transport 也不触发 WS 建连。
	m.clientsMu.Lock()
	existing := m.clients[creds.AccountID]
	m.clientsMu.Unlock()

	if existing != nil && existing.isReusable() {
		if normProxy, err := normalizeProxyOnly(creds.ProxyURL); err == nil && existing.creds.ProxyURL == normProxy {
			return existing.rest.downloadImage(ctx, imageURL)
		}
	}

	_, dlHTTP, _, err := buildHTTPClients(creds.ProxyURL)
	if err != nil {
		return nil, "", 0, 0, err
	}
	defer dlHTTP.CloseIdleConnections()
	tempRest := newRESTClient(
		m.cfg.clientOpts.apiBaseURL,
		AccountCredentials{Token: creds.Token, ProxyURL: creds.ProxyURL},
		dlHTTP,
		dlHTTP,
		nil,
	)
	return tempRest.downloadImage(ctx, imageURL)
}

// UploadReferenceImages 将公网参考图上传至指定账号的 Discord 频道 /attachments 并返回 cdn.discordapp.com URL 列表。
func (m *Manager) UploadReferenceImages(ctx context.Context, creds AccountCredentials, imageURLs []string) ([]string, error) {
	if len(imageURLs) == 0 {
		return nil, nil
	}
	client, err := m.getOrCreateClient(creds)
	if err != nil {
		return nil, err
	}
	return client.rest.uploadReferenceImages(ctx, imageURLs)
}

func normalizeProxyOnly(raw string) (string, error) {
	c := AccountCredentials{
		Token:     "placeholder",
		ServerID:  "1",
		ChannelID: "1",
		ProxyURL:  raw,
	}
	norm, err := c.normalized()
	if err != nil {
		return "", err
	}
	return norm.ProxyURL, nil
}

func (m *Manager) storeTask(mt *managedTask) {
	now := time.Now()
	m.tasksMu.Lock()
	defer m.tasksMu.Unlock()

	// 顺带清理过期的已终结任务快照，防止内存无限增长。
	for id, existing := range m.tasks {
		existing.mu.RLock()
		completedAt := existing.snapshot.CompletedAt
		existing.mu.RUnlock()
		if completedAt != nil && now.Sub(*completedAt) > m.cfg.taskTTL {
			delete(m.tasks, id)
		}
	}
	m.tasks[mt.snapshot.TaskID] = mt
}

func applyOutcomeToTask(mt *managedTask, outcome interactionOutcome, action string) {
	now := time.Now()
	mt.update(func(s *BridgeTaskSnapshot) {
		// 若外部已经主动取消，则不再覆盖终态。
		if s.Status == TaskStatusCancelled {
			return
		}
		if outcome.Err != nil {
			if errors.Is(outcome.Err, ErrTaskCancelled) {
				s.Status = TaskStatusCancelled
				s.Stage = StageCancelled
			} else {
				s.Status = TaskStatusFailed
				s.Stage = StageFailed
			}
			s.CompletedAt = &now
			if pe := asProtocolError(outcome.Err); pe != nil {
				s.ErrorCode = pe.Code
				s.ErrorMessage = pe.Message
				s.HTTPStatus = pe.HTTPStatus
				s.RetryAfterSeconds = pe.RetryAfterSeconds
				s.ShouldFailover = pe.ShouldFailover
				s.ShouldCooldown = pe.ShouldCooldown
				s.Transient = pe.Transient
			} else {
				s.ErrorCode = "MJ_INTERNAL_ERROR"
				s.ErrorMessage = outcome.Err.Error()
			}
			return
		}

		// 成功落态。
		s.Status = TaskStatusSucceeded
		s.Stage = StageSucceeded
		s.Progress = 100
		s.ImageURL = outcome.ImageURL
		s.Width = outcome.Width
		s.Height = outcome.Height
		s.MessageID = outcome.MessageID
		s.Flags = outcome.Flags
		if action == ActionImagine && len(outcome.UButtons) > 0 {
			s.UButtons = make(map[int]string, len(outcome.UButtons))
			for k, v := range outcome.UButtons {
				s.UButtons[k] = v
			}
		}
		s.CompletedAt = &now
	})
}

func buildFailedTestResult(start time.Time, fallbackStatus int, err error) *ConnectionTestResult {
	status := fallbackStatus
	msg := err.Error()
	if pe := asProtocolError(err); pe != nil {
		if pe.HTTPStatus > 0 {
			status = pe.HTTPStatus
		}
		if pe.Message != "" {
			msg = pe.Message
		}
	}
	if status == 0 {
		status = http.StatusBadGateway
	}
	return &ConnectionTestResult{
		OK:         false,
		LatencyMS:  time.Since(start).Milliseconds(),
		HTTPStatus: status,
		Message:    msg,
	}
}
