package midjourney

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type interactionKind string

const (
	kindImagine      interactionKind = "imagine"
	kindSelectSingle interactionKind = "select_single"
	kindUpscale4K    interactionKind = "upscale_4k"

	provisionalComponentWait = 3 * time.Second
	claimedMessageRetention  = 15 * time.Minute
)

var (
	reBoldPromptBlock = regexp.MustCompile(`\*\*(.+?)\*\*`)
	reNonAlphaNum     = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

// snowflakeGenerator 生成符合 Discord Snowflake 规范的纯数字唯一 nonce。
type snowflakeGenerator struct {
	mu     sync.Mutex
	lastMs int64
	seq    int64
}

func (s *snowflakeGenerator) next() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	nowMs := time.Now().UnixMilli()
	if nowMs < s.lastMs {
		nowMs = s.lastMs
	}
	if nowMs == s.lastMs {
		s.seq = (s.seq + 1) & 0xfff
		if s.seq == 0 {
			for nowMs <= s.lastMs {
				nowMs = time.Now().UnixMilli()
			}
		}
	} else {
		s.seq = 0
	}
	s.lastMs = nowMs

	elapsed := nowMs - discordEpochMillis
	if elapsed < 0 {
		elapsed = nowMs
	}
	id := (elapsed << 22) | s.seq
	return strconv.FormatInt(id, 10)
}

type clientOptions struct {
	apiBaseURL       string
	gatewayURL       string
	throttleMin      time.Duration
	throttleMax      time.Duration
	reconnectBase    time.Duration
	reconnectMax     time.Duration
	readyTimeout     time.Duration
	componentWait    time.Duration
	commandCacheTTL  time.Duration
	handshakeHeaders http.Header
}

func defaultClientOptions() clientOptions {
	return clientOptions{
		apiBaseURL:      DefaultAPIBaseURL,
		gatewayURL:      DefaultGatewayURL,
		throttleMin:     defaultThrottleMin,
		throttleMax:     defaultThrottleMax,
		reconnectBase:   1 * time.Second,
		reconnectMax:    30 * time.Second,
		readyTimeout:    defaultReadyTimeout,
		componentWait:   provisionalComponentWait,
		commandCacheTTL: defaultCommandCacheTTL,
	}
}

type interactionOutcome struct {
	MessageID  string
	Flags      int
	ImageURL   string
	Width      int
	Height     int
	UButtons   map[int]string
	Components []discordActionRow
	Content    string
	Err        error
}

type pendingInteraction struct {
	kind            interactionKind
	nonce           string
	interactionID   string
	messageID       string
	sourceMessageID string
	promptNorm      string
	promptTokens    []string
	upscaleIndex    int
	createdAt       time.Time

	onProgress func(progress int)
	resultCh   chan interactionOutcome

	mu               sync.Mutex
	finished         bool
	lastProgress     int
	provisionalMsg   *discordMessage
	provisionalTimer *time.Timer
}

func (p *pendingInteraction) emitProgress(pct int) {
	if pct < 0 {
		pct = 0
	}
	if pct > 99 {
		pct = 99
	}
	p.mu.Lock()
	if p.finished || pct <= p.lastProgress {
		p.mu.Unlock()
		return
	}
	p.lastProgress = pct
	cb := p.onProgress
	p.mu.Unlock()

	if cb != nil {
		cb(pct)
	}
}

func (p *pendingInteraction) resolve(outcome interactionOutcome) bool {
	p.mu.Lock()
	if p.finished {
		p.mu.Unlock()
		return false
	}
	p.finished = true
	if p.provisionalTimer != nil {
		p.provisionalTimer.Stop()
		p.provisionalTimer = nil
	}
	p.mu.Unlock()

	select {
	case p.resultCh <- outcome:
	default:
	}
	return true
}

// accountClient 封装单个 Discord 账号的 Gateway 长连接、REST 客户端、命令缓存与精确事件追踪表。
type accountClient struct {
	creds       AccountCredentials
	fingerprint string
	opts        clientOptions
	rest        *restClient
	gateway     *gatewaySession
	snowflakes  snowflakeGenerator
	closed      atomic.Bool

	cmdMu       sync.Mutex
	cachedCmd   *discordApplicationCommand
	cachedCmdAt time.Time

	trackMu              sync.Mutex
	pendingByNonce       map[string]*pendingInteraction
	pendingByInteraction map[string]*pendingInteraction
	pendingByMessage     map[string]*pendingInteraction
	pendingBySourceMsg   map[string][]*pendingInteraction
	allPending           map[*pendingInteraction]struct{}
	claimedMessages      map[string]time.Time
}

func newAccountClient(creds AccountCredentials, opts clientOptions) (*accountClient, error) {
	normCreds, err := creds.normalized()
	if err != nil {
		return nil, err
	}
	apiHTTP, dlHTTP, parsedProxy, err := buildHTTPClients(normCreds.ProxyURL)
	if err != nil {
		return nil, err
	}
	wsDialer, err := buildWSDialer(parsedProxy)
	if err != nil {
		apiHTTP.CloseIdleConnections()
		dlHTTP.CloseIdleConnections()
		return nil, &ProtocolError{
			Code:       "MJ_INVALID_PROXY",
			Message:    "初始化 WebSocket 代理失败: " + redactSecret(err.Error(), normCreds.redactionSecrets()...),
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrInvalidCredentials,
		}
	}

	throttler := newAccountThrottler(opts.throttleMin, opts.throttleMax)
	rest := newRESTClient(opts.apiBaseURL, normCreds, apiHTTP, dlHTTP, throttler)

	c := &accountClient{
		creds:                normCreds,
		fingerprint:          normCreds.fingerprint(),
		opts:                 opts,
		rest:                 rest,
		pendingByNonce:       make(map[string]*pendingInteraction),
		pendingByInteraction: make(map[string]*pendingInteraction),
		pendingByMessage:     make(map[string]*pendingInteraction),
		pendingBySourceMsg:   make(map[string][]*pendingInteraction),
		allPending:           make(map[*pendingInteraction]struct{}),
		claimedMessages:      make(map[string]time.Time),
	}
	c.gateway = newGatewaySession(
		normCreds,
		wsDialer,
		gatewayConfig{
			gatewayURL:       opts.gatewayURL,
			reconnectBase:    opts.reconnectBase,
			reconnectMax:     opts.reconnectMax,
			handshakeHeaders: opts.handshakeHeaders,
		},
		gatewayCallbacks{
			onDispatch:   c.handleGatewayDispatch,
			onFatalError: c.handleGatewayFatalError,
		},
	)
	return c, nil
}

func (c *accountClient) isReusable() bool {
	return c != nil && !c.closed.Load() && !c.gateway.hasFatalError()
}

func (c *accountClient) close() {
	if !c.closed.CompareAndSwap(false, true) {
		return
	}
	c.gateway.close()
	c.rest.closeIdleConnections()
	c.failAllPending(ErrClientClosed)
}

func (c *accountClient) ensureReadySession(ctx context.Context) (string, error) {
	if c.closed.Load() {
		return "", ErrClientClosed
	}
	waitCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, c.opts.readyTimeout)
		defer cancel()
	}
	sid, _, err := c.gateway.waitReady(waitCtx)
	if err != nil {
		return "", err
	}
	return sid, nil
}

func (c *accountClient) getImagineCommand(ctx context.Context, forceRefresh bool) (*discordApplicationCommand, error) {
	c.cmdMu.Lock()
	if !forceRefresh && c.cachedCmd != nil && time.Since(c.cachedCmdAt) < c.opts.commandCacheTTL {
		cmd := c.cachedCmd
		c.cmdMu.Unlock()
		return cmd, nil
	}
	c.cmdMu.Unlock()

	cmd, _, err := c.rest.fetchImagineCommand(ctx, c.creds.ServerID)
	if err != nil {
		return nil, err
	}

	c.cmdMu.Lock()
	c.cachedCmd = cmd
	c.cachedCmdAt = time.Now()
	c.cmdMu.Unlock()
	return cmd, nil
}

// rotatePendingNonce 在命令版本过期重试前为 pending 分配新 Snowflake nonce 并原子更新索引。
func (c *accountClient) rotatePendingNonce(p *pendingInteraction) string {
	newNonce := c.snowflakes.next()
	c.trackMu.Lock()
	defer c.trackMu.Unlock()
	if c.pendingByNonce[p.nonce] == p {
		delete(c.pendingByNonce, p.nonce)
	}
	p.nonce = newNonce
	c.pendingByNonce[newNonce] = p
	return newNonce
}

// registerPending 注册待追踪交互，并建立 nonce 与 sourceMessageID 索引。
func (c *accountClient) registerPending(p *pendingInteraction) {
	c.trackMu.Lock()
	defer c.trackMu.Unlock()

	c.pruneClaimedLocked(time.Now())
	c.pendingByNonce[p.nonce] = p
	c.allPending[p] = struct{}{}
	if p.sourceMessageID != "" {
		c.pendingBySourceMsg[p.sourceMessageID] = append(c.pendingBySourceMsg[p.sourceMessageID], p)
	}
}

// unregisterPending 彻底清理该交互的所有索引，防止内存和 map 泄漏。
func (c *accountClient) unregisterPending(p *pendingInteraction) {
	p.mu.Lock()
	if p.provisionalTimer != nil {
		p.provisionalTimer.Stop()
		p.provisionalTimer = nil
	}
	p.mu.Unlock()

	c.trackMu.Lock()
	defer c.trackMu.Unlock()

	delete(c.pendingByNonce, p.nonce)
	if p.interactionID != "" && c.pendingByInteraction[p.interactionID] == p {
		delete(c.pendingByInteraction, p.interactionID)
	}
	if p.messageID != "" && c.pendingByMessage[p.messageID] == p {
		delete(c.pendingByMessage, p.messageID)
	}
	if p.sourceMessageID != "" {
		list := c.pendingBySourceMsg[p.sourceMessageID]
		filtered := list[:0]
		for _, item := range list {
			if item != p {
				filtered = append(filtered, item)
			}
		}
		if len(filtered) == 0 {
			delete(c.pendingBySourceMsg, p.sourceMessageID)
		} else {
			c.pendingBySourceMsg[p.sourceMessageID] = filtered
		}
	}
	delete(c.allPending, p)
}

func (c *accountClient) failAllPending(err error) {
	c.trackMu.Lock()
	items := make([]*pendingInteraction, 0, len(c.allPending))
	for p := range c.allPending {
		items = append(items, p)
	}
	c.trackMu.Unlock()

	for _, p := range items {
		p.resolve(interactionOutcome{Err: err})
	}
}

func (c *accountClient) handleGatewayFatalError(err error) {
	c.failAllPending(err)
}

// submitImagineInteraction 同步等待 READY、获取 imagine 命令、注册追踪并发送 /imagine 交互。
func (c *accountClient) submitImagineInteraction(
	ctx context.Context,
	finalPrompt string,
	cleanedPrompt string,
	onProgress func(int),
) (*pendingInteraction, error) {
	sessionID, err := c.ensureReadySession(ctx)
	if err != nil {
		return nil, err
	}
	cmd, err := c.getImagineCommand(ctx, false)
	if err != nil {
		return nil, err
	}

	pending := &pendingInteraction{
		kind:         kindImagine,
		nonce:        c.snowflakes.next(),
		promptNorm:   normalizeForMatch(cleanedPrompt),
		promptTokens: tokenizeForMatch(cleanedPrompt),
		createdAt:    time.Now(),
		onProgress:   onProgress,
		resultCh:     make(chan interactionOutcome, 1),
	}
	c.registerPending(pending)

	err = c.rest.triggerImagine(ctx, sessionID, pending.nonce, finalPrompt, cmd)
	if err != nil {
		// 仅在普通 400（疑似命令版本过期）且绝非人机验证/鉴权/冷却类风控错误时，才允许刷新命令缓存并更换新 nonce 重试一次。
		if pe := asProtocolError(err); pe != nil &&
			pe.HTTPStatus == http.StatusBadRequest &&
			!pe.ShouldCooldown &&
			!errors.Is(err, ErrAccountVerifyRequired) &&
			!errors.Is(err, ErrAccountAuthFailed) {
			if refreshedCmd, refreshErr := c.getImagineCommand(ctx, true); refreshErr == nil && refreshedCmd.Version != cmd.Version {
				newNonce := c.rotatePendingNonce(pending)
				err = c.rest.triggerImagine(ctx, sessionID, newNonce, finalPrompt, refreshedCmd)
			}
		}
	}
	if err != nil {
		c.unregisterPending(pending)
		return nil, err
	}
	return pending, nil
}

// submitComponentInteraction 同步发送按钮点击交互（U1-U4 或 V9 4K Upscale），返回已注册追踪器。
func (c *accountClient) submitComponentInteraction(
	ctx context.Context,
	kind interactionKind,
	sourceMessageID string,
	sourceFlags int,
	customID string,
	upscaleIndex int,
	hintPrompt string,
	onProgress func(int),
) (*pendingInteraction, error) {
	sessionID, err := c.ensureReadySession(ctx)
	if err != nil {
		return nil, err
	}

	pending := &pendingInteraction{
		kind:            kind,
		nonce:           c.snowflakes.next(),
		sourceMessageID: strings.TrimSpace(sourceMessageID),
		upscaleIndex:    upscaleIndex,
		promptNorm:      normalizeForMatch(hintPrompt),
		promptTokens:    tokenizeForMatch(hintPrompt),
		createdAt:       time.Now(),
		onProgress:      onProgress,
		resultCh:        make(chan interactionOutcome, 1),
	}
	c.registerPending(pending)

	if err := c.rest.triggerComponent(ctx, sessionID, pending.nonce, sourceMessageID, sourceFlags, customID); err != nil {
		c.unregisterPending(pending)
		return nil, err
	}
	return pending, nil
}

// waitPending 等待已提交交互完成，严格支持 context 取消与硬超时保护，退出时自动清理追踪索引。
func (c *accountClient) waitPending(ctx context.Context, p *pendingInteraction) interactionOutcome {
	defer c.unregisterPending(p)

	select {
	case outcome := <-p.resultCh:
		return outcome
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return interactionOutcome{
				Err: &ProtocolError{
					Code:           "MJ_TASK_TIMEOUT",
					Message:        "等待 Midjourney 出图超时",
					HTTPStatus:     http.StatusGatewayTimeout,
					ShouldFailover: false,
					ShouldCooldown: false,
					Transient:      true,
					Sentinel:       ErrTaskTimeout,
				},
			}
		}
		return interactionOutcome{
			Err: &ProtocolError{
				Code:       "MJ_TASK_CANCELLED",
				Message:    "Midjourney 任务已取消",
				HTTPStatus: 499,
				Sentinel:   ErrTaskCancelled,
			},
		}
	}
}

// handleGatewayDispatch 处理 Discord Gateway 分发事件。
func (c *accountClient) handleGatewayDispatch(eventType string, data json.RawMessage) {
	switch eventType {
	case "INTERACTION_CREATE", "INTERACTION_SUCCESS":
		var evt discordInteractionEvent
		if err := json.Unmarshal(data, &evt); err == nil {
			c.bindInteractionByNonce(string(evt.Nonce), evt.ID)
		}
	case "INTERACTION_FAILURE":
		var evt discordInteractionEvent
		if err := json.Unmarshal(data, &evt); err == nil {
			c.failInteractionByNonce(string(evt.Nonce))
		}
	case "MESSAGE_CREATE":
		var msg discordMessage
		if err := json.Unmarshal(data, &msg); err == nil {
			c.handleDiscordMessage(&msg, false)
		}
	case "MESSAGE_UPDATE":
		var msg discordMessage
		if err := json.Unmarshal(data, &msg); err == nil {
			c.handleDiscordMessage(&msg, true)
		}
	case "MESSAGE_DELETE":
		var del discordMessageDelete
		if err := json.Unmarshal(data, &del); err == nil {
			c.handleDiscordMessageDelete(&del)
		}
	}
}

func (c *accountClient) bindInteractionByNonce(nonce string, interactionID string) {
	nonce = strings.TrimSpace(nonce)
	interactionID = strings.TrimSpace(interactionID)
	if nonce == "" || interactionID == "" {
		return
	}
	c.trackMu.Lock()
	defer c.trackMu.Unlock()
	if p, ok := c.pendingByNonce[nonce]; ok {
		p.interactionID = interactionID
		c.pendingByInteraction[interactionID] = p
	}
}

func (c *accountClient) failInteractionByNonce(nonce string) {
	nonce = strings.TrimSpace(nonce)
	if nonce == "" {
		return
	}
	c.trackMu.Lock()
	p := c.pendingByNonce[nonce]
	c.trackMu.Unlock()
	if p != nil {
		p.resolve(interactionOutcome{
			Err: &ProtocolError{
				Code:           "MJ_INTERACTION_FAILED",
				Message:        "Discord 交互响应失败 (INTERACTION_FAILURE)",
				HTTPStatus:     http.StatusBadGateway,
				ShouldFailover: true,
				Transient:      true,
			},
		})
	}
}

func (c *accountClient) handleDiscordMessageDelete(del *discordMessageDelete) {
	if del == nil || del.ID == "" || del.ChannelID != c.creds.ChannelID {
		return
	}
	c.trackMu.Lock()
	defer c.trackMu.Unlock()
	if p, ok := c.pendingByMessage[del.ID]; ok {
		// MJ 常见流程：先发新成图 MESSAGE_CREATE，随后删除中间进度消息。
		// 仅解绑旧进度消息 ID，不立即判死任务，允许最终消息或超时机制接管。
		delete(c.pendingByMessage, del.ID)
		if p.messageID == del.ID {
			p.messageID = ""
		}
	}
}

func (c *accountClient) handleDiscordMessage(msg *discordMessage, isUpdate bool) {
	if msg == nil || msg.ChannelID != c.creds.ChannelID {
		return
	}
	// 只处理官方 Midjourney Bot 的消息（注意：部分 MESSAGE_UPDATE 的局部补丁可能不带 author 字段，需允许按已绑定 message_id 放行）。
	if msg.Author.ID != "" && msg.Author.ID != MidjourneyBotID {
		return
	}

	p := c.matchPendingForMessage(msg, isUpdate)
	if p == nil {
		return
	}

	// 1. 优先检查 Bot 错误消息或风控人机验证信号。
	if botErr := classifyBotMessageError(msg, c.creds.redactionSecrets()...); botErr != nil {
		c.markMessageClaimed(msg.ID)
		p.resolve(interactionOutcome{
			MessageID: msg.ID,
			Flags:     msg.Flags,
			Content:   msg.Content,
			Err:       botErr,
		})
		return
	}

	// 2. 更新中间进度百分比。
	if pct, ok := ExtractProgressPercent(msg.Content); ok {
		p.emitProgress(pct)
	}
	if isWaitingOrProgressContent(msg.Content) {
		return
	}

	// 3. 检测是否已到达本阶段成品图。
	att := pickMessageImageAttachment(msg)
	if att == nil {
		return
	}

	switch p.kind {
	case kindImagine:
		uButtons := ExtractGridUButtons(msg.Components)
		if len(uButtons) > 0 {
			c.markMessageClaimed(msg.ID)
			p.resolve(interactionOutcome{
				MessageID:  msg.ID,
				Flags:      msg.Flags,
				ImageURL:   strings.TrimSpace(att.URL),
				Width:      att.Width,
				Height:     att.Height,
				UButtons:   uButtons,
				Components: msg.Components,
				Content:    msg.Content,
			})
			return
		}
		// 若附件已达但 components 尚未随本条推送，短暂等待后续 MESSAGE_UPDATE 补全按钮。
		c.armProvisionalCompletion(p, msg)

	case kindSelectSingle:
		if _, _, found4K := FindUpscale4KButton(msg.Components); found4K {
			c.markMessageClaimed(msg.ID)
			p.resolve(interactionOutcome{
				MessageID:  msg.ID,
				Flags:      msg.Flags,
				ImageURL:   strings.TrimSpace(att.URL),
				Width:      att.Width,
				Height:     att.Height,
				Components: msg.Components,
				Content:    msg.Content,
			})
			return
		}
		// 单图若附带组件但未含 4K 按钮且也不是四宫格，等待短暂补丁窗口后再由上层判定。
		c.armProvisionalCompletion(p, msg)

	case kindUpscale4K:
		// 4K 放大成品图只需带有效图片附件且非中间进度即可立即完成。
		c.markMessageClaimed(msg.ID)
		p.resolve(interactionOutcome{
			MessageID:  msg.ID,
			Flags:      msg.Flags,
			ImageURL:   strings.TrimSpace(att.URL),
			Width:      att.Width,
			Height:     att.Height,
			Components: msg.Components,
			Content:    msg.Content,
		})
	}
}

func (c *accountClient) armProvisionalCompletion(p *pendingInteraction, msg *discordMessage) {
	waitDur := c.opts.componentWait
	if waitDur <= 0 {
		waitDur = provisionalComponentWait
	}
	msgCopy := *msg

	p.mu.Lock()
	if p.finished {
		p.mu.Unlock()
		return
	}
	p.provisionalMsg = &msgCopy
	if p.provisionalTimer != nil {
		p.mu.Unlock()
		return
	}
	p.provisionalTimer = time.AfterFunc(waitDur, func() {
		p.mu.Lock()
		saved := p.provisionalMsg
		p.mu.Unlock()
		if saved == nil {
			return
		}
		att := pickMessageImageAttachment(saved)
		if att == nil {
			return
		}
		c.markMessageClaimed(saved.ID)
		p.resolve(interactionOutcome{
			MessageID:  saved.ID,
			Flags:      saved.Flags,
			ImageURL:   strings.TrimSpace(att.URL),
			Width:      att.Width,
			Height:     att.Height,
			UButtons:   ExtractGridUButtons(saved.Components),
			Components: saved.Components,
			Content:    saved.Content,
		})
	})
	p.mu.Unlock()
}

func (c *accountClient) markMessageClaimed(msgID string) {
	if msgID == "" {
		return
	}
	c.trackMu.Lock()
	c.claimedMessages[msgID] = time.Now()
	c.trackMu.Unlock()
}

func (c *accountClient) pruneClaimedLocked(now time.Time) {
	for id, ts := range c.claimedMessages {
		if now.Sub(ts) > claimedMessageRetention {
			delete(c.claimedMessages, id)
		}
	}
}

// matchPendingForMessage 按四级优先级精确关联消息与待处理交互，避免并发串消息。
func (c *accountClient) matchPendingForMessage(msg *discordMessage, isUpdate bool) *pendingInteraction {
	c.trackMu.Lock()
	defer c.trackMu.Unlock()

	bindLocked := func(p *pendingInteraction) *pendingInteraction {
		if msg.ID != "" {
			if p.messageID != "" && p.messageID != msg.ID && c.pendingByMessage[p.messageID] == p {
				delete(c.pendingByMessage, p.messageID)
			}
			p.messageID = msg.ID
			c.pendingByMessage[msg.ID] = p
		}
		if iid := extractMessageInteractionID(msg); iid != "" {
			p.interactionID = iid
			c.pendingByInteraction[iid] = p
		}
		return p
	}

	// 第 1 级：按 nonce 精确绑定。
	if nonce := strings.TrimSpace(string(msg.Nonce)); nonce != "" {
		if p, ok := c.pendingByNonce[nonce]; ok {
			return bindLocked(p)
		}
	}

	// 第 2 级：按已绑定 message_id 精确绑定（覆盖全部 MESSAGE_UPDATE）。
	if msg.ID != "" {
		if p, ok := c.pendingByMessage[msg.ID]; ok {
			return bindLocked(p)
		}
	}

	// 第 3 级：按 interaction_metadata.id / interaction.id 精确绑定。
	if iid := extractMessageInteractionID(msg); iid != "" {
		if p, ok := c.pendingByInteraction[iid]; ok {
			return bindLocked(p)
		}
	}

	// 第 4 级：按 message_reference.message_id / interaction_metadata.interacted_message_id 关联。
	refIDs := extractReferenceMessageIDs(msg)
	for _, refID := range refIDs {
		if p, ok := c.pendingByMessage[refID]; ok {
			return bindLocked(p)
		}
		if candidates := c.pendingBySourceMsg[refID]; len(candidates) > 0 {
			if matched := pickBestCandidateBySource(candidates, msg); matched != nil {
				return bindLocked(matched)
			}
		}
	}

	// MESSAGE_UPDATE 不参与无绑定兜底，防止把旧消息的更新错配给新任务。
	if isUpdate {
		return nil
	}

	// 已被其他任务认领的消息严禁二次认领。
	if msg.ID != "" {
		if _, claimed := c.claimedMessages[msg.ID]; claimed {
			return nil
		}
	}

	// 第 5 级：严格防碰撞的内容 + 时间戳兜底匹配（针对 MJ 终态发全新消息且无 nonce/ref 的场景）。
	return c.fallbackMatchLocked(msg, bindLocked)
}

func extractMessageInteractionID(msg *discordMessage) string {
	if msg == nil {
		return ""
	}
	if msg.InteractionMetadata != nil && strings.TrimSpace(msg.InteractionMetadata.ID) != "" {
		return strings.TrimSpace(msg.InteractionMetadata.ID)
	}
	if msg.Interaction != nil && strings.TrimSpace(msg.Interaction.ID) != "" {
		return strings.TrimSpace(msg.Interaction.ID)
	}
	return ""
}

func extractReferenceMessageIDs(msg *discordMessage) []string {
	if msg == nil {
		return nil
	}
	var ids []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		for _, exist := range ids {
			if exist == id {
				return
			}
		}
		ids = append(ids, id)
	}
	if msg.MessageReference != nil {
		add(msg.MessageReference.MessageID)
	}
	if msg.InteractionMetadata != nil {
		add(msg.InteractionMetadata.OriginalResponseMessageID)
		add(msg.InteractionMetadata.InteractedMessageID)
	}
	return ids
}

func pickBestCandidateBySource(candidates []*pendingInteraction, msg *discordMessage) *pendingInteraction {
	if len(candidates) == 0 {
		return nil
	}
	msgTime := parseDiscordTimestamp(msg.Timestamp)

	// 先过滤掉明显时间早于任务创建的旧消息。
	eligible := make([]*pendingInteraction, 0, len(candidates))
	for _, p := range candidates {
		if !msgTime.IsZero() && msgTime.Before(p.createdAt.Add(-3*time.Second)) {
			continue
		}
		eligible = append(eligible, p)
	}
	if len(eligible) == 0 {
		return nil
	}

	// 如果消息中明确包含 "Image #<N>"（点击 U1..U4 返回单图），优先精确匹配对应象限。
	if imgIdx, ok := extractSingleImageIndex(msg.Content); ok {
		for _, p := range eligible {
			if p.kind == kindSelectSingle && p.upscaleIndex == imgIdx {
				return p
			}
		}
	}

	// 若消息明确是 4K / Upscaled 放大图，优先匹配 kindUpscale4K。
	lowerContent := strings.ToLower(msg.Content)
	if strings.Contains(lowerContent, "upscaled") || strings.Contains(lowerContent, "4k") {
		for _, p := range eligible {
			if p.kind == kindUpscale4K {
				return p
			}
		}
	}

	// 仅剩唯一候选且与消息类型无冲突时直接绑定。
	if len(eligible) == 1 {
		p := eligible[0]
		if p.kind == kindSelectSingle {
			if imgIdx, ok := extractSingleImageIndex(msg.Content); ok && imgIdx != p.upscaleIndex {
				return nil
			}
		}
		return p
	}
	return nil
}

func (c *accountClient) fallbackMatchLocked(
	msg *discordMessage,
	bindLocked func(*pendingInteraction) *pendingInteraction,
) *pendingInteraction {
	msgTime := parseDiscordTimestamp(msg.Timestamp)
	msgPromptNorm := normalizeForMatch(extractBoldPrompt(msg.Content))
	msgUButtons := ExtractGridUButtons(msg.Components)
	_, _, has4KBtn := FindUpscale4KButton(msg.Components)
	imgIdx, hasImgIdx := extractSingleImageIndex(msg.Content)
	lowerContent := strings.ToLower(msg.Content)
	isUpscaledContent := strings.Contains(lowerContent, "upscaled") || strings.Contains(lowerContent, "4k")

	var (
		best      *pendingInteraction
		bestScore int
		tied      bool
	)

	// 按类型统计活跃数量，用于安全判断唯一候选。
	countByKind := make(map[interactionKind]int)
	for p := range c.allPending {
		if !msgTime.IsZero() && msgTime.Before(p.createdAt.Add(-3*time.Second)) {
			continue
		}
		countByKind[p.kind]++
	}

	for p := range c.allPending {
		if !msgTime.IsZero() && msgTime.Before(p.createdAt.Add(-3*time.Second)) {
			continue
		}

		score := 0
		switch p.kind {
		case kindImagine:
			// 单图或放大图不应落入 kindImagine。
			if hasImgIdx || isUpscaledContent {
				continue
			}
			if has4KBtn && len(msgUButtons) == 0 {
				continue
			}
			if msgPromptNorm != "" && p.promptNorm != "" {
				sim := promptSimilarityScore(p.promptNorm, p.promptTokens, msgPromptNorm)
				if sim >= 60 {
					score += sim
				} else {
					continue
				}
			} else if countByKind[kindImagine] == 1 && (len(msgUButtons) > 0 || classifyBotMessageError(msg, c.creds.redactionSecrets()...) != nil) {
				score += 50
			} else {
				continue
			}

		case kindSelectSingle:
			if len(msgUButtons) > 0 || isUpscaledContent {
				continue
			}
			if hasImgIdx {
				if imgIdx != p.upscaleIndex {
					continue
				}
				score += 80
			} else if has4KBtn && countByKind[kindSelectSingle] == 1 {
				score += 55
			} else {
				continue
			}
			if msgPromptNorm != "" && p.promptNorm != "" {
				score += promptSimilarityScore(p.promptNorm, p.promptTokens, msgPromptNorm) / 2
			}

		case kindUpscale4K:
			if len(msgUButtons) > 0 || hasImgIdx {
				continue
			}
			if isUpscaledContent {
				score += 70
			} else if len(msg.Attachments) > 0 && countByKind[kindUpscale4K] == 1 {
				score += 50
			} else {
				continue
			}
			if msgPromptNorm != "" && p.promptNorm != "" {
				sim := promptSimilarityScore(p.promptNorm, p.promptTokens, msgPromptNorm)
				if countByKind[kindUpscale4K] > 1 && sim < 50 {
					continue
				}
				score += sim / 2
			}
		}

		if score <= 0 {
			continue
		}
		if score > bestScore {
			best = p
			bestScore = score
			tied = false
		} else if score == bestScore {
			tied = true
		}
	}

	if best == nil || tied {
		return nil
	}
	return bindLocked(best)
}

func parseDiscordTimestamp(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return t
	}
	return time.Time{}
}

func extractBoldPrompt(content string) string {
	m := reBoldPromptBlock.FindStringSubmatch(content)
	if len(m) < 2 {
		return ""
	}
	return SanitizePrompt(m[1])
}

func normalizeForMatch(s string) string {
	cleaned := strings.ToLower(strings.TrimSpace(SanitizePrompt(s)))
	if cleaned == "" {
		return ""
	}
	// 过滤掉可能混入其中的参考图 URL，只保留文本主体用于匹配。
	fields := strings.Fields(cleaned)
	kept := make([]string, 0, len(fields))
	for _, f := range fields {
		if isHTTPURL(f) {
			continue
		}
		kept = append(kept, f)
	}
	joined := strings.Join(kept, " ")
	joined = reNonAlphaNum.ReplaceAllString(joined, " ")
	return strings.TrimSpace(strings.Join(strings.Fields(joined), " "))
}

func tokenizeForMatch(s string) []string {
	norm := normalizeForMatch(s)
	if norm == "" {
		return nil
	}
	return strings.Fields(norm)
}

func promptSimilarityScore(wantNorm string, wantTokens []string, gotNorm string) int {
	if wantNorm == "" || gotNorm == "" {
		return 0
	}
	if wantNorm == gotNorm {
		return 100
	}
	if strings.Contains(gotNorm, wantNorm) || strings.Contains(wantNorm, gotNorm) {
		return 90
	}
	if len(wantTokens) == 0 {
		return 0
	}
	gotSet := make(map[string]struct{})
	for _, tok := range strings.Fields(gotNorm) {
		gotSet[tok] = struct{}{}
	}
	hit := 0
	for _, tok := range wantTokens {
		if _, ok := gotSet[tok]; ok {
			hit++
		}
	}
	return hit * 100 / len(wantTokens)
}
