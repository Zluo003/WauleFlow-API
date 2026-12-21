package midjourney

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type gatewayCallbacks struct {
	onDispatch   func(eventType string, data json.RawMessage)
	onFatalError func(err error)
}

type gatewayConfig struct {
	gatewayURL       string
	reconnectBase    time.Duration
	reconnectMax     time.Duration
	handshakeHeaders http.Header
}

// gatewaySession 管理单个 Discord 账号的长连接 WebSocket 状态机。
// 生产级可靠性保障（彻底修复 midjourney npm 包的已知缺陷）：
//  1. 严格按服务端 HELLO (op 10) 下发的 heartbeat_interval 发送心跳，校验 HEARTBEAT_ACK (op 11) 并检测僵尸连接；
//  2. 保存 READY 下发的真实 session_id、resume_gateway_url 与 user.id，供所有 REST /interactions 使用；
//  3. 完整支持 RESUME (op 6)、RECONNECT (op 7)、INVALID_SESSION (op 9) 与指数退避重连；
//  4. 遇到 4004 等不可恢复鉴权关闭码立即上报 ErrAccountAuthFailed，严禁死循环撞风控。
type gatewaySession struct {
	creds   AccountCredentials
	dialer  *websocket.Dialer
	cfg     gatewayConfig
	cb      gatewayCallbacks
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	startMu sync.Mutex
	started bool
	closed  atomic.Bool

	stateMu    sync.RWMutex
	sessionID  string
	resumeURL  string
	userID     string
	lastSeq    int64
	hasSeq     bool
	ready      bool
	fatalErr   error
	readyCh    chan struct{}
	activeConn *websocket.Conn

	writeMu sync.Mutex
}

func newGatewaySession(
	creds AccountCredentials,
	dialer *websocket.Dialer,
	cfg gatewayConfig,
	cb gatewayCallbacks,
) *gatewaySession {
	if strings.TrimSpace(cfg.gatewayURL) == "" {
		cfg.gatewayURL = DefaultGatewayURL
	}
	if cfg.reconnectBase <= 0 {
		cfg.reconnectBase = 1 * time.Second
	}
	if cfg.reconnectMax <= 0 {
		cfg.reconnectMax = 30 * time.Second
	}
	if cfg.reconnectMax < cfg.reconnectBase {
		cfg.reconnectMax = cfg.reconnectBase
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &gatewaySession{
		creds:   creds,
		dialer:  dialer,
		cfg:     cfg,
		cb:      cb,
		ctx:     ctx,
		cancel:  cancel,
		readyCh: make(chan struct{}),
	}
}

func (g *gatewaySession) start() {
	g.startMu.Lock()
	defer g.startMu.Unlock()
	if g.started || g.closed.Load() {
		return
	}
	g.started = true
	g.wg.Add(1)
	go g.runLoop()
}

func (g *gatewaySession) close() {
	if !g.closed.CompareAndSwap(false, true) {
		return
	}
	g.cancel()
	g.stateMu.Lock()
	conn := g.activeConn
	g.activeConn = nil
	if g.fatalErr == nil {
		g.fatalErr = ErrClientClosed
	}
	if !g.ready {
		select {
		case <-g.readyCh:
		default:
			close(g.readyCh)
		}
	}
	g.stateMu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
	g.wg.Wait()
}

// waitReady 等待 Gateway 收到 READY 并返回真实 session_id 与 user_id。
func (g *gatewaySession) waitReady(ctx context.Context) (sessionID string, userID string, err error) {
	g.start()

	for {
		g.stateMu.RLock()
		if g.fatalErr != nil {
			fatal := g.fatalErr
			g.stateMu.RUnlock()
			return "", "", fatal
		}
		if g.ready && g.sessionID != "" {
			sid := g.sessionID
			uid := g.userID
			g.stateMu.RUnlock()
			return sid, uid, nil
		}
		waitCh := g.readyCh
		g.stateMu.RUnlock()

		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", "", &ProtocolError{
					Code:           "MJ_GATEWAY_READY_TIMEOUT",
					Message:        "等待 Discord Gateway READY 超时",
					HTTPStatus:     http.StatusGatewayTimeout,
					ShouldFailover: true,
					Transient:      true,
					Sentinel:       ErrTaskTimeout,
				}
			}
			return "", "", ctx.Err()
		case <-g.ctx.Done():
			g.stateMu.RLock()
			fatal := g.fatalErr
			g.stateMu.RUnlock()
			if fatal != nil {
				return "", "", fatal
			}
			return "", "", ErrClientClosed
		case <-waitCh:
		}
	}
}

func (g *gatewaySession) currentSession() (sessionID string, userID string) {
	g.stateMu.RLock()
	defer g.stateMu.RUnlock()
	return g.sessionID, g.userID
}

// hasFatalError 判断当前 Gateway 会话是否已因不可恢复错误（如 Close 4004）终止。
func (g *gatewaySession) hasFatalError() bool {
	g.stateMu.RLock()
	defer g.stateMu.RUnlock()
	return g.fatalErr != nil
}

func (g *gatewaySession) runLoop() {
	defer g.wg.Done()

	attempt := 0
	forceIdentify := false

	for {
		if g.ctx.Err() != nil {
			return
		}

		shouldResume, targetURL := g.pickDialTarget(forceIdentify)
		forceIdentify = false

		outcome := g.runSingleConnection(targetURL, shouldResume)
		if outcome.connected {
			attempt = 0
		}

		if g.ctx.Err() != nil {
			return
		}

		if outcome.fatalErr != nil {
			g.markFatal(outcome.fatalErr)
			return
		}

		if outcome.resetSession {
			g.clearSessionState()
			forceIdentify = true
		} else {
			g.markDisconnected()
		}

		// 若服务端发送 RECONNECT (op 7) 或可恢复的 INVALID_SESSION，缩短等待以尽快 RESUME。
		if outcome.immediateResume {
			timer := time.NewTimer(randomDuration(150*time.Millisecond, 500*time.Millisecond))
			select {
			case <-g.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			continue
		}

		backoff := computeBackoff(g.cfg.reconnectBase, g.cfg.reconnectMax, attempt)
		attempt++
		timer := time.NewTimer(backoff)
		select {
		case <-g.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

type connectionOutcome struct {
	connected       bool
	immediateResume bool
	resetSession    bool
	fatalErr        error
}

func (g *gatewaySession) pickDialTarget(forceIdentify bool) (shouldResume bool, targetURL string) {
	g.stateMu.RLock()
	defer g.stateMu.RUnlock()

	if !forceIdentify && g.sessionID != "" && g.hasSeq {
		if g.resumeURL != "" {
			return true, normalizeGatewayURL(g.resumeURL)
		}
		return true, normalizeGatewayURL(g.cfg.gatewayURL)
	}
	return false, normalizeGatewayURL(g.cfg.gatewayURL)
}

func normalizeGatewayURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultGatewayURL
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}
	if parsed.RawQuery == "" {
		q := parsed.Query()
		q.Set("v", "9")
		q.Set("encoding", "json")
		parsed.RawQuery = q.Encode()
	}
	return parsed.String()
}

func (g *gatewaySession) runSingleConnection(targetURL string, shouldResume bool) connectionOutcome {
	headers := http.Header{}
	headers.Set("User-Agent", discordBrowserUserAgent)
	headers.Set("Origin", "https://discord.com")
	for k, vals := range g.cfg.handshakeHeaders {
		for _, v := range vals {
			headers.Add(k, v)
		}
	}

	conn, resp, err := g.dialer.DialContext(g.ctx, targetURL, headers)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return connectionOutcome{}
	}

	g.stateMu.Lock()
	g.activeConn = conn
	g.stateMu.Unlock()

	connCtx, connCancel := context.WithCancel(g.ctx)
	var hbWG sync.WaitGroup
	var awaitingAck atomic.Bool
	var hbStarted atomic.Bool

	defer func() {
		connCancel()
		_ = conn.Close()
		hbWG.Wait()
		g.stateMu.Lock()
		if g.activeConn == conn {
			g.activeConn = nil
		}
		g.stateMu.Unlock()
	}()

	outcome := connectionOutcome{connected: true}

	for {
		_, rawMsg, readErr := conn.ReadMessage()
		if readErr != nil {
			if g.ctx.Err() != nil {
				return outcome
			}
			var closeErr *websocket.CloseError
			if errors.As(readErr, &closeErr) {
				if fatal := classifyGatewayCloseCode(closeErr.Code, closeErr.Text, g.creds.redactionSecrets()...); fatal != nil {
					outcome.fatalErr = fatal
					return outcome
				}
				// 4007 (Invalid seq) / 4009 (Session timed out) 需丢弃旧会话重新 IDENTIFY。
				if closeErr.Code == 4007 || closeErr.Code == 4009 {
					outcome.resetSession = true
				}
			}
			return outcome
		}

		var payload discordGatewayPayload
		if err := json.Unmarshal(rawMsg, &payload); err != nil {
			continue
		}

		if payload.Seq != nil {
			g.stateMu.Lock()
			g.lastSeq = *payload.Seq
			g.hasSeq = true
			g.stateMu.Unlock()
		}

		switch payload.Op {
		case gatewayOpHello:
			var hello discordHelloData
			if err := json.Unmarshal(payload.Data, &hello); err != nil || hello.HeartbeatInterval <= 0 {
				return outcome
			}
			interval := time.Duration(hello.HeartbeatInterval) * time.Millisecond

			// 启动严格遵循服务端 heartbeat_interval 的心跳循环。
			if hbStarted.CompareAndSwap(false, true) {
				hbWG.Add(1)
				go func() {
					defer hbWG.Done()
					g.heartbeatLoop(connCtx, conn, interval, &awaitingAck)
				}()
			}

			// 优先 RESUME，无有效会话则 IDENTIFY。
			if shouldResume {
				if err := g.sendResume(conn); err != nil {
					return outcome
				}
			} else {
				if err := g.sendIdentify(conn); err != nil {
					return outcome
				}
			}

		case gatewayOpHeartbeat:
			// 服务端主动探测心跳，立即回传最新 seq。
			if err := g.sendHeartbeat(conn); err != nil {
				return outcome
			}

		case gatewayOpHeartbeatAck:
			awaitingAck.Store(false)

		case gatewayOpReconnect:
			outcome.immediateResume = true
			return outcome

		case gatewayOpInvalidSession:
			var resumable bool
			_ = json.Unmarshal(payload.Data, &resumable)
			if resumable {
				outcome.immediateResume = true
			} else {
				outcome.resetSession = true
			}
			return outcome

		case gatewayOpDispatch:
			g.handleDispatch(payload.Type, payload.Data)
		}
	}
}

func (g *gatewaySession) heartbeatLoop(
	connCtx context.Context,
	conn *websocket.Conn,
	interval time.Duration,
	awaitingAck *atomic.Bool,
) {
	// Discord 规范：首次心跳加随机抖动（[interval/4, interval*3/4]）。
	firstDelay := randomDuration(interval/4, (interval*3)/4)
	if firstDelay <= 0 {
		firstDelay = interval
	}
	timer := time.NewTimer(firstDelay)
	defer timer.Stop()

	for {
		select {
		case <-connCtx.Done():
			return
		case <-timer.C:
			// 若上一轮心跳尚未收到 HEARTBEAT_ACK，判定为僵尸连接，主动断开触发 RESUME。
			if awaitingAck.Load() {
				_ = conn.Close()
				return
			}
			awaitingAck.Store(true)
			if err := g.sendHeartbeat(conn); err != nil {
				_ = conn.Close()
				return
			}
			timer.Reset(interval)
		}
	}
}

func (g *gatewaySession) writeJSON(conn *websocket.Conn, v any) error {
	g.writeMu.Lock()
	defer g.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return conn.WriteJSON(v)
}

func (g *gatewaySession) sendHeartbeat(conn *websocket.Conn) error {
	g.stateMu.RLock()
	var seqVal any
	if g.hasSeq {
		seqVal = g.lastSeq
	}
	g.stateMu.RUnlock()

	return g.writeJSON(conn, map[string]any{
		"op": gatewayOpHeartbeat,
		"d":  seqVal,
	})
}

func (g *gatewaySession) sendIdentify(conn *websocket.Conn) error {
	payload := map[string]any{
		"op": gatewayOpIdentify,
		"d": map[string]any{
			"token":        g.creds.Token,
			"capabilities": 16381,
			"properties": map[string]any{
				"os":                  "Mac OS X",
				"browser":             "Chrome",
				"device":              "",
				"system_locale":       "en-US",
				"browser_user_agent":  discordBrowserUserAgent,
				"browser_version":     discordBrowserVersion,
				"os_version":          "10.15.7",
				"release_channel":     "stable",
				"client_build_number": discordClientBuildNum,
			},
			"presence": map[string]any{
				"status":     "online",
				"since":      0,
				"activities": []any{},
				"afk":        false,
			},
			"compress": false,
			"client_state": map[string]any{
				"guild_versions": map[string]any{},
			},
		},
	}
	return g.writeJSON(conn, payload)
}

func (g *gatewaySession) sendResume(conn *websocket.Conn) error {
	g.stateMu.RLock()
	sid := g.sessionID
	seq := g.lastSeq
	g.stateMu.RUnlock()

	payload := map[string]any{
		"op": gatewayOpResume,
		"d": map[string]any{
			"token":      g.creds.Token,
			"session_id": sid,
			"seq":        seq,
		},
	}
	return g.writeJSON(conn, payload)
}

func (g *gatewaySession) handleDispatch(eventType string, data json.RawMessage) {
	switch eventType {
	case "READY":
		var ready discordReadyData
		if err := json.Unmarshal(data, &ready); err == nil && strings.TrimSpace(ready.SessionID) != "" {
			g.stateMu.Lock()
			g.sessionID = strings.TrimSpace(ready.SessionID)
			if strings.TrimSpace(ready.ResumeGatewayURL) != "" {
				g.resumeURL = strings.TrimSpace(ready.ResumeGatewayURL)
			}
			if strings.TrimSpace(ready.User.ID) != "" {
				g.userID = strings.TrimSpace(ready.User.ID)
			}
			if !g.ready {
				g.ready = true
				select {
				case <-g.readyCh:
				default:
					close(g.readyCh)
				}
			}
			g.stateMu.Unlock()
		}
	case "RESUMED":
		g.stateMu.Lock()
		if g.sessionID != "" && !g.ready {
			g.ready = true
			select {
			case <-g.readyCh:
			default:
				close(g.readyCh)
			}
		}
		g.stateMu.Unlock()
	}

	if g.cb.onDispatch != nil {
		g.cb.onDispatch(eventType, data)
	}
}

func (g *gatewaySession) markDisconnected() {
	g.stateMu.Lock()
	if g.ready {
		g.ready = false
		g.readyCh = make(chan struct{})
	}
	g.stateMu.Unlock()
}

func (g *gatewaySession) clearSessionState() {
	g.stateMu.Lock()
	g.sessionID = ""
	g.resumeURL = ""
	g.lastSeq = 0
	g.hasSeq = false
	if g.ready {
		g.ready = false
		g.readyCh = make(chan struct{})
	}
	g.stateMu.Unlock()
}

func (g *gatewaySession) markFatal(err error) {
	g.stateMu.Lock()
	g.fatalErr = err
	g.ready = false
	select {
	case <-g.readyCh:
	default:
		close(g.readyCh)
	}
	g.stateMu.Unlock()

	if g.cb.onFatalError != nil {
		g.cb.onFatalError(err)
	}
}

func classifyGatewayCloseCode(code int, reason string, secrets ...string) *ProtocolError {
	safeReason := redactSecret(strings.TrimSpace(reason), secrets...)
	switch code {
	case gatewayCloseAuthFailed:
		msg := "Discord Gateway 鉴权失败 (Close 4004)"
		if safeReason != "" {
			msg += ": " + safeReason
		}
		return &ProtocolError{
			Code:           "MJ_GATEWAY_AUTH_FAILED",
			Message:        msg,
			HTTPStatus:     http.StatusUnauthorized,
			ShouldFailover: true,
			ShouldCooldown: true,
			Transient:      false,
			Sentinel:       ErrAccountAuthFailed,
		}
	case gatewayCloseInvalidShard, gatewayCloseShardingRequired, gatewayCloseInvalidAPIVer, gatewayCloseInvalidIntents, gatewayCloseDisallowedIntent:
		return &ProtocolError{
			Code:           fmt.Sprintf("MJ_GATEWAY_FATAL_%d", code),
			Message:        fmt.Sprintf("Discord Gateway 返回不可恢复关闭码 %d: %s", code, safeReason),
			HTTPStatus:     http.StatusForbidden,
			ShouldFailover: true,
			ShouldCooldown: true,
			Transient:      false,
			Sentinel:       ErrAccountAuthFailed,
		}
	default:
		return nil
	}
}

func computeBackoff(base, maxDur time.Duration, attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	shift := attempt
	if shift > 10 {
		shift = 10
	}
	d := base << shift
	if d > maxDur || d <= 0 {
		d = maxDur
	}
	// 加 0~25% 随机抖动，防止多账号断线后同时风暴重连。
	jitter := randomDuration(0, d/4)
	if d+jitter > maxDur {
		return maxDur
	}
	return d + jitter
}
