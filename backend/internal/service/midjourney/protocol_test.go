package midjourney

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type recordedInteraction struct {
	Type          int
	SessionID     string
	Nonce         string
	ApplicationID string
	GuildID       string
	ChannelID     string
	MessageID     string
	MessageFlags  int
	Prompt        string
	CommandID     string
	CommandVer    string
	CustomID      string
	UserAgent     string
	SuperProps    string
	Authorization string
}

// mockDiscordServer 模拟完整的 Discord Gateway WS + REST v9 + CDN/Upload 端点。
type mockDiscordServer struct {
	t *testing.T

	httpServer *httptest.Server
	wsUpgrader websocket.Upgrader

	mu                 sync.Mutex
	conns              []*websocket.Conn
	connWriteMu        sync.Mutex
	heartbeats         int
	identifies         int
	resumes            int
	lastResumeSession  string
	lastResumeSeq      int64
	sessionID          string
	userID             string
	heartbeatInterval  int
	forceCloseCode     int
	commandIndexCalls  int
	commandVersion     string
	uploadSlotStatus   int
	uploadSlotBody     string
	interactions       []recordedInteraction
	uploadSlotCalls    int
	uploadPutCalls     int
	uploadPutSawAuth   bool
	uploadMsgCalls     int
	onInteraction      func(rec recordedInteraction)
	interactionHandler func(w http.ResponseWriter, r *http.Request, rec recordedInteraction) bool
	validToken         string
	serverID           string
	channelID          string
	samplePNG          []byte
	seqCounter         atomic.Int64
}

func newMockDiscordServer(t *testing.T, validToken, serverID, channelID string) *mockDiscordServer {
	t.Helper()
	m := &mockDiscordServer{
		t:                 t,
		wsUpgrader:        websocket.Upgrader{CheckOrigin: func(_ *http.Request) bool { return true }},
		sessionID:         "real-session-id-v9-001",
		userID:            "user-99887766",
		heartbeatInterval: 60,
		validToken:        validToken,
		serverID:          serverID,
		channelID:         channelID,
		samplePNG:         makeTestPNG(t, 64, 32),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/gateway", m.handleWS)
	mux.HandleFunc("/api/v9/users/@me", m.handleUsersMe)
	mux.HandleFunc("/api/v9/channels/", m.handleChannels)
	mux.HandleFunc("/api/v9/guilds/", m.handleGuilds)
	mux.HandleFunc("/api/v9/interactions", m.handleInteractions)
	mux.HandleFunc("/upload/", m.handleUploadPut)
	mux.HandleFunc("/cdn/", m.handleCDNDownload)

	m.httpServer = httptest.NewServer(mux)
	return m
}

func (m *mockDiscordServer) close() {
	m.mu.Lock()
	conns := append([]*websocket.Conn(nil), m.conns...)
	m.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
	m.httpServer.Close()
}

func (m *mockDiscordServer) apiBaseURL() string {
	return m.httpServer.URL + "/api/v9"
}

func (m *mockDiscordServer) gatewayURL() string {
	return "ws" + strings.TrimPrefix(m.httpServer.URL, "http") + "/gateway?v=9&encoding=json"
}

func (m *mockDiscordServer) cdnURL(name string) string {
	return m.httpServer.URL + "/cdn/" + name
}

func (m *mockDiscordServer) testClientOpts() clientOptions {
	opts := defaultClientOptions()
	opts.apiBaseURL = m.apiBaseURL()
	opts.gatewayURL = m.gatewayURL()
	opts.throttleMin = 0
	opts.throttleMax = 0
	opts.reconnectBase = 20 * time.Millisecond
	opts.reconnectMax = 100 * time.Millisecond
	opts.readyTimeout = 5 * time.Second
	opts.componentWait = 120 * time.Millisecond
	return opts
}

func (m *mockDiscordServer) checkAuth(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Authorization") != m.validToken {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":0,"message":"401: Unauthorized"}`))
		return false
	}
	return true
}

func (m *mockDiscordServer) handleUsersMe(w http.ResponseWriter, r *http.Request) {
	if !m.checkAuth(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":       m.userID,
		"username": "mj_tester",
	})
}

func (m *mockDiscordServer) handleChannels(w http.ResponseWriter, r *http.Request) {
	if !m.checkAuth(w, r) {
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/v9/channels/")
	parts := strings.Split(trimmed, "/")
	if len(parts) == 1 && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":       parts[0],
			"guild_id": m.serverID,
			"name":     "midjourney",
			"type":     0,
		})
		return
	}
	if len(parts) == 2 && parts[1] == "attachments" && r.Method == http.MethodPost {
		m.mu.Lock()
		m.uploadSlotCalls++
		overrideStatus := m.uploadSlotStatus
		overrideBody := m.uploadSlotBody
		m.mu.Unlock()
		if overrideStatus != 0 {
			w.WriteHeader(overrideStatus)
			_, _ = w.Write([]byte(overrideBody))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"attachments": []map[string]any{
				{
					"id":              0,
					"upload_url":      m.httpServer.URL + "/upload/slot-0.png",
					"upload_filename": "channel-uploads/slot-0.png",
				},
			},
		})
		return
	}
	if len(parts) == 2 && parts[1] == "messages" && r.Method == http.MethodPost {
		m.mu.Lock()
		m.uploadMsgCalls++
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":         "msg-uploaded-ref-1",
			"channel_id": parts[0],
			"attachments": []map[string]any{
				{
					"id":           "att-1",
					"filename":     "ref.png",
					"url":          m.cdnURL("discord-uploaded-ref.png"),
					"content_type": "image/png",
					"width":        64,
					"height":       32,
				},
			},
		})
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (m *mockDiscordServer) handleGuilds(w http.ResponseWriter, r *http.Request) {
	if !m.checkAuth(w, r) {
		return
	}
	if strings.HasSuffix(r.URL.Path, "/application-command-index") {
		m.mu.Lock()
		m.commandIndexCalls++
		cmdVer := m.commandVersion
		m.mu.Unlock()
		if cmdVer == "" {
			cmdVer = "mj-imagine-ver-1237876415471554623"
		}
		// 故意把另一个 Bot 的同名 /imagine 命令放在最前面，验证客户端严格按 MidjourneyBotID 过滤。
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"application_commands": []map[string]any{
				{
					"id":             "wrong-cmd-id-999",
					"application_id": "111111111111111111",
					"version":        "wrong-ver-999",
					"type":           1,
					"name":           "imagine",
					"description":    "Other bot imagine",
				},
				{
					"id":             "mj-imagine-cmd-id-938956540159881230",
					"application_id": MidjourneyBotID,
					"version":        cmdVer,
					"type":           1,
					"name":           "imagine",
					"description":    "Create images with Midjourney",
				},
			},
		})
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (m *mockDiscordServer) handleInteractions(w http.ResponseWriter, r *http.Request) {
	if !m.checkAuth(w, r) {
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	rec := recordedInteraction{
		SessionID:     asStr(body["session_id"]),
		Nonce:         asStr(body["nonce"]),
		ApplicationID: asStr(body["application_id"]),
		GuildID:       asStr(body["guild_id"]),
		ChannelID:     asStr(body["channel_id"]),
		MessageID:     asStr(body["message_id"]),
		UserAgent:     r.Header.Get("User-Agent"),
		SuperProps:    r.Header.Get("X-Super-Properties"),
		Authorization: r.Header.Get("Authorization"),
	}
	if tVal, ok := body["type"].(float64); ok {
		rec.Type = int(tVal)
	}
	if fVal, ok := body["message_flags"].(float64); ok {
		rec.MessageFlags = int(fVal)
	}
	if dataMap, ok := body["data"].(map[string]any); ok {
		rec.CommandID = asStr(dataMap["id"])
		rec.CommandVer = asStr(dataMap["version"])
		rec.CustomID = asStr(dataMap["custom_id"])
		if opts, ok := dataMap["options"].([]any); ok && len(opts) > 0 {
			if first, ok := opts[0].(map[string]any); ok {
				rec.Prompt = asStr(first["value"])
			}
		}
	}

	m.mu.Lock()
	m.interactions = append(m.interactions, rec)
	customHandler := m.interactionHandler
	cb := m.onInteraction
	m.mu.Unlock()

	if customHandler != nil && customHandler(w, r, rec) {
		return
	}

	w.WriteHeader(http.StatusNoContent)
	if cb != nil {
		go cb(rec)
	}
}

func (m *mockDiscordServer) handleUploadPut(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.uploadPutCalls++
	if r.Header.Get("Authorization") != "" {
		m.uploadPutSawAuth = true
	}
	m.mu.Unlock()
	w.WriteHeader(http.StatusOK)
}

func (m *mockDiscordServer) handleCDNDownload(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(m.samplePNG)
}

func (m *mockDiscordServer) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := m.wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	m.mu.Lock()
	m.conns = append(m.conns, conn)
	hbInterval := m.heartbeatInterval
	forceClose := m.forceCloseCode
	m.mu.Unlock()

	defer func() { _ = conn.Close() }()

	if forceClose != 0 {
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(forceClose, "authentication failed"),
			time.Now().Add(time.Second),
		)
		return
	}

	// 1. 立即下发 HELLO (op 10)。
	m.writeWS(conn, map[string]any{
		"op": gatewayOpHello,
		"d":  map[string]any{"heartbeat_interval": hbInterval},
	})

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var payload struct {
			Op int             `json:"op"`
			D  json.RawMessage `json:"d"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			continue
		}
		switch payload.Op {
		case gatewayOpHeartbeat:
			m.mu.Lock()
			m.heartbeats++
			m.mu.Unlock()
			m.writeWS(conn, map[string]any{"op": gatewayOpHeartbeatAck})

		case gatewayOpIdentify:
			var idData struct {
				Token string `json:"token"`
			}
			_ = json.Unmarshal(payload.D, &idData)
			if idData.Token != m.validToken {
				_ = conn.WriteControl(
					websocket.CloseMessage,
					websocket.FormatCloseMessage(gatewayCloseAuthFailed, "invalid token"),
					time.Now().Add(time.Second),
				)
				return
			}
			m.mu.Lock()
			m.identifies++
			sid := m.sessionID
			uid := m.userID
			m.mu.Unlock()
			seq := m.seqCounter.Add(1)
			m.writeWS(conn, map[string]any{
				"op": gatewayOpDispatch,
				"s":  seq,
				"t":  "READY",
				"d": map[string]any{
					"session_id":         sid,
					"resume_gateway_url": "ws" + strings.TrimPrefix(m.httpServer.URL, "http") + "/gateway",
					"user":               map[string]any{"id": uid, "username": "mj_tester"},
				},
			})

		case gatewayOpResume:
			var rData struct {
				Token     string `json:"token"`
				SessionID string `json:"session_id"`
				Seq       int64  `json:"seq"`
			}
			_ = json.Unmarshal(payload.D, &rData)
			m.mu.Lock()
			m.resumes++
			m.lastResumeSession = rData.SessionID
			m.lastResumeSeq = rData.Seq
			m.mu.Unlock()
			seq := m.seqCounter.Add(1)
			m.writeWS(conn, map[string]any{
				"op": gatewayOpDispatch,
				"s":  seq,
				"t":  "RESUMED",
				"d":  map[string]any{},
			})
		}
	}
}

func (m *mockDiscordServer) writeWS(conn *websocket.Conn, payload any) {
	m.connWriteMu.Lock()
	defer m.connWriteMu.Unlock()
	_ = conn.WriteJSON(payload)
}

func (m *mockDiscordServer) sendToLatestWS(payload any) {
	m.mu.Lock()
	var conn *websocket.Conn
	if len(m.conns) > 0 {
		conn = m.conns[len(m.conns)-1]
	}
	m.mu.Unlock()
	if conn != nil {
		m.writeWS(conn, payload)
	}
}

func (m *mockDiscordServer) dispatch(eventType string, data any) {
	seq := m.seqCounter.Add(1)
	m.sendToLatestWS(map[string]any{
		"op": gatewayOpDispatch,
		"s":  seq,
		"t":  eventType,
		"d":  data,
	})
}

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, G: 128, B: 64, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func asStr(v any) string {
	s, _ := v.(string)
	return s
}

func waitForTaskTerminal(t *testing.T, mgr *Manager, taskID string, timeout time.Duration) *BridgeTaskSnapshot {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		snap, ok := mgr.GetTask(taskID)
		if ok && (snap.Status == TaskStatusSucceeded || snap.Status == TaskStatusFailed || snap.Status == TaskStatusCancelled) {
			return snap
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap, _ := mgr.GetTask(taskID)
	t.Fatalf("timeout waiting for task %s, last snapshot: %+v", taskID, snap)
	return nil
}

func TestGateway_HelloHeartbeatReconnectAndResume(t *testing.T) {
	const token = "secret-discord-token-never-log"
	srv := newMockDiscordServer(t, token, "10001", "20001")
	defer srv.close()

	creds := AccountCredentials{
		AccountID: 1,
		Token:     token,
		ServerID:  "10001",
		ChannelID: "20001",
	}
	client, err := newAccountClient(creds, srv.testClientOpts())
	if err != nil {
		t.Fatalf("newAccountClient: %v", err)
	}
	defer client.close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sid, err := client.ensureReadySession(ctx)
	if err != nil {
		t.Fatalf("ensureReadySession: %v", err)
	}
	if sid != "real-session-id-v9-001" {
		t.Fatalf("got session_id=%q, want real-session-id-v9-001", sid)
	}

	// 等待收到至少 2 次服务端驱动的 HEARTBEAT。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		hb := srv.heartbeats
		srv.mu.Unlock()
		if hb >= 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	srv.mu.Lock()
	hbCount := srv.heartbeats
	srv.mu.Unlock()
	if hbCount < 2 {
		t.Fatalf("expected >= 2 heartbeats, got %d", hbCount)
	}

	// 模拟 Discord 发送 RECONNECT (op 7)，验证客户端携带 session_id + seq 发起 RESUME (op 6)。
	srv.sendToLatestWS(map[string]any{"op": gatewayOpReconnect})

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		resumes := srv.resumes
		srv.mu.Unlock()
		if resumes >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	srv.mu.Lock()
	resumes := srv.resumes
	resumeSID := srv.lastResumeSession
	resumeSeq := srv.lastResumeSeq
	srv.mu.Unlock()
	if resumes < 1 || resumeSID != "real-session-id-v9-001" || resumeSeq <= 0 {
		t.Fatalf("expected RESUME with real session_id and seq>0, got resumes=%d sid=%q seq=%d", resumes, resumeSID, resumeSeq)
	}
}

func TestGateway_Close4004ReturnsAuthErrorAndRedactsToken(t *testing.T) {
	const token = "super-secret-user-token-xyz"
	srv := newMockDiscordServer(t, "another-valid-token", "10001", "20001")
	defer srv.close()

	creds := AccountCredentials{
		AccountID: 2,
		Token:     token,
		ServerID:  "10001",
		ChannelID: "20001",
	}
	// 校验 String()/GoString() 绝不泄露明文 Token。
	if strings.Contains(creds.String(), token) || strings.Contains(creds.GoString(), token) {
		t.Fatalf("AccountCredentials String/GoString leaked token")
	}

	client, err := newAccountClient(creds, srv.testClientOpts())
	if err != nil {
		t.Fatalf("newAccountClient: %v", err)
	}
	defer client.close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	_, err = client.ensureReadySession(ctx)
	if !errors.Is(err, ErrAccountAuthFailed) {
		t.Fatalf("want ErrAccountAuthFailed, got %v", err)
	}
	pe := asProtocolError(err)
	if pe == nil || !pe.ShouldCooldown || !pe.ShouldFailover {
		t.Fatalf("expected ShouldCooldown & ShouldFailover, got %+v", pe)
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("error message leaked token: %s", err.Error())
	}
}

func TestManager_SubmitImagineAndUpscale4KFlow(t *testing.T) {
	const token = "valid-mj-token-001"
	srv := newMockDiscordServer(t, token, "10001", "20001")
	defer srv.close()

	srv.onInteraction = func(rec recordedInteraction) {
		nowStr := time.Now().UTC().Format(time.RFC3339Nano)
		if rec.Type == interactionTypeAppCommand {
			// 先发 INTERACTION_SUCCESS，再发进度消息，再发带 U1-U4 的最终四宫格消息。
			srv.dispatch("INTERACTION_SUCCESS", map[string]any{
				"id":    "inter-imagine-1",
				"nonce": rec.Nonce,
			})
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":         "msg-grid-progress-1",
				"channel_id": "20001",
				"author":     map[string]any{"id": MidjourneyBotID},
				"content":    "**cyberpunk dragon --ar 16:9 --v 9** - <@user-99887766> (Waiting to start)",
				"timestamp":  nowStr,
				"nonce":      rec.Nonce,
				"interaction_metadata": map[string]any{
					"id": "inter-imagine-1",
				},
			})
			time.Sleep(25 * time.Millisecond)
			srv.dispatch("MESSAGE_UPDATE", map[string]any{
				"id":         "msg-grid-progress-1",
				"channel_id": "20001",
				"author":     map[string]any{"id": MidjourneyBotID},
				"content":    "**cyberpunk dragon --ar 16:9 --v 9** - <@user-99887766> (46%) (fast)",
				"timestamp":  nowStr,
			})
			time.Sleep(25 * time.Millisecond)
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":         "msg-grid-final-1",
				"channel_id": "20001",
				"author":     map[string]any{"id": MidjourneyBotID},
				"content":    "**cyberpunk dragon --ar 16:9 --v 9** - <@user-99887766> (fast)",
				"timestamp":  nowStr,
				"flags":      0,
				"interaction_metadata": map[string]any{
					"id": "inter-imagine-1",
				},
				"attachments": []map[string]any{
					{
						"id":           "att-grid-1",
						"filename":     "grid.png",
						"url":          srv.cdnURL("grid-1k.png"),
						"content_type": "image/png",
						"width":        2048,
						"height":       1152,
					},
				},
				"components": []map[string]any{
					{
						"type": componentTypeActionRow,
						"components": []map[string]any{
							{"type": componentTypeButton, "style": 2, "label": "U1", "custom_id": "MJ::JOB::upsample::1::uuid-grid"},
							{"type": componentTypeButton, "style": 2, "label": "U2", "custom_id": "MJ::JOB::upsample::2::uuid-grid"},
							{"type": componentTypeButton, "style": 2, "label": "U3", "custom_id": "MJ::JOB::upsample::3::uuid-grid"},
							{"type": componentTypeButton, "style": 2, "label": "U4", "custom_id": "MJ::JOB::upsample::4::uuid-grid"},
						},
					},
				},
			})
			return
		}

		// 二阶段组件点击：先匹配四宫格 U2，再匹配单图 4K Upscale。
		if rec.Type == interactionTypeComponent && rec.CustomID == "MJ::JOB::upsample::2::uuid-grid" {
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":         "msg-single-u2",
				"channel_id": "20001",
				"author":     map[string]any{"id": MidjourneyBotID},
				"content":    "**cyberpunk dragon --ar 16:9 --v 9** - Image #2 <@user-99887766>",
				"timestamp":  nowStr,
				"flags":      64,
				"message_reference": map[string]any{
					"message_id": rec.MessageID,
				},
				"attachments": []map[string]any{
					{
						"id":           "att-single-2",
						"filename":     "single.png",
						"url":          srv.cdnURL("single-u2.png"),
						"content_type": "image/png",
						"width":        1024,
						"height":       576,
					},
				},
				"components": []map[string]any{
					{
						"type": componentTypeActionRow,
						"components": []map[string]any{
							{"type": componentTypeButton, "style": 2, "label": "Vary (Subtle)", "custom_id": "MJ::JOB::low_variation::1::uuid-u2"},
							{"type": componentTypeButton, "style": 2, "label": "Upscale (4K)", "custom_id": "MJ::JOB::upsample_v9_4k::1::uuid-u2"},
							{"type": componentTypeButton, "style": 2, "label": "Zoom Out 2x", "custom_id": "MJ::Outpaint::50::1::uuid-u2"},
						},
					},
				},
			})
			return
		}

		if rec.Type == interactionTypeComponent && rec.CustomID == "MJ::JOB::upsample_v9_4k::1::uuid-u2" {
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":         "msg-4k-progress",
				"channel_id": "20001",
				"author":     map[string]any{"id": MidjourneyBotID},
				"content":    "**cyberpunk dragon --ar 16:9 --v 9** - Upscaled (4K) (55%) <@user-99887766>",
				"timestamp":  nowStr,
				"nonce":      rec.Nonce,
				"message_reference": map[string]any{
					"message_id": rec.MessageID,
				},
			})
			time.Sleep(25 * time.Millisecond)
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":         "msg-4k-final",
				"channel_id": "20001",
				"author":     map[string]any{"id": MidjourneyBotID},
				"content":    "**cyberpunk dragon --ar 16:9 --v 9** - Upscaled (4K) by <@user-99887766> (fast)",
				"timestamp":  nowStr,
				"flags":      0,
				"message_reference": map[string]any{
					"message_id": rec.MessageID,
				},
				"attachments": []map[string]any{
					{
						"id":           "att-4k-final",
						"filename":     "upscaled_4k.png",
						"url":          srv.cdnURL("final-4k.png"),
						"content_type": "image/png",
						"width":        4096,
						"height":       2304,
					},
				},
			})
		}
	}

	mgr := NewManager(withClientOptions(srv.testClientOpts()))
	defer mgr.Close()

	creds := AccountCredentials{
		AccountID: 10,
		Token:     token,
		ServerID:  "10001",
		ChannelID: "20001",
	}

	// 1. 验证 TestConnection。
	testRes, err := mgr.TestConnection(context.Background(), creds)
	if err != nil {
		t.Fatalf("TestConnection err: %v", err)
	}
	if !testRes.OK || testRes.CommandID != "mj-imagine-cmd-id-938956540159881230" {
		t.Fatalf("unexpected TestConnection result: %+v", testRes)
	}

	// 2. 首轮四宫格生图（故意混入 --hd --fast --v 6 验证被清洗）。
	taskID, err := mgr.SubmitImagine(context.Background(), creds, ImagineRequest{
		Prompt:      "cyberpunk dragon —v 6 --hd --fast --chaos 90",
		AspectRatio: "16:9",
		Timeout:     5 * time.Second,
	})
	if err != nil {
		t.Fatalf("SubmitImagine err: %v", err)
	}
	gridSnap := waitForTaskTerminal(t, mgr, taskID, 5*time.Second)
	if gridSnap.Status != TaskStatusSucceeded || gridSnap.Progress != 100 {
		t.Fatalf("grid task failed: %+v", gridSnap)
	}
	if gridSnap.MessageID != "msg-grid-final-1" || gridSnap.UButtons[2] != "MJ::JOB::upsample::2::uuid-grid" {
		t.Fatalf("unexpected grid snapshot: %+v", gridSnap)
	}

	// 校验首轮交互请求：真实 session_id、官方 MJ Bot 命令 ID、现代浏览器头、清洗后提示词。
	srv.mu.Lock()
	firstRec := srv.interactions[0]
	srv.mu.Unlock()
	if firstRec.SessionID != "real-session-id-v9-001" {
		t.Fatalf("expected real session_id, got %q", firstRec.SessionID)
	}
	if firstRec.CommandID != "mj-imagine-cmd-id-938956540159881230" {
		t.Fatalf("expected MJ Bot imagine command ID, got %q", firstRec.CommandID)
	}
	if firstRec.Prompt != "cyberpunk dragon --ar 16:9 --v 9" {
		t.Fatalf("unexpected sanitized prompt: %q", firstRec.Prompt)
	}
	if firstRec.SuperProps == "" || !strings.Contains(firstRec.UserAgent, "Chrome/") {
		t.Fatalf("missing browser fingerprint headers: ua=%q super=%q", firstRec.UserAgent, firstRec.SuperProps)
	}

	// 3. 二阶段选图一键 4K 放大。
	upTaskID, err := mgr.SubmitUpscale4K(context.Background(), creds, Upscale4KRequest{
		SourceMessageID: gridSnap.MessageID,
		SourceFlags:     gridSnap.Flags,
		UButtonCustomID: gridSnap.UButtons[2],
		Index:           2,
		Timeout:         5 * time.Second,
	})
	if err != nil {
		t.Fatalf("SubmitUpscale4K err: %v", err)
	}
	upSnap := waitForTaskTerminal(t, mgr, upTaskID, 5*time.Second)
	if upSnap.Status != TaskStatusSucceeded || upSnap.Progress != 100 {
		t.Fatalf("upscale4k task failed: %+v", upSnap)
	}
	if upSnap.Width != 4096 || upSnap.Height != 2304 || upSnap.MessageID != "msg-4k-final" {
		t.Fatalf("unexpected 4k snapshot: %+v", upSnap)
	}

	// 4. 通过账号代理下载成品图并解析真实 PNG 尺寸。
	data, mime, w, h, err := mgr.DownloadImage(context.Background(), creds, upSnap.ImageURL)
	if err != nil {
		t.Fatalf("DownloadImage err: %v", err)
	}
	if len(data) == 0 || mime != "image/png" || w != 64 || h != 32 {
		t.Fatalf("unexpected downloaded image: len=%d mime=%q %dx%d", len(data), mime, w, h)
	}
}

func TestManager_ReferenceURLFallbackToDiscordUpload(t *testing.T) {
	const token = "valid-mj-token-002"
	srv := newMockDiscordServer(t, token, "10001", "20001")
	defer srv.close()

	var imagineAttempt atomic.Int32
	srv.onInteraction = func(rec recordedInteraction) {
		if rec.Type != interactionTypeAppCommand {
			return
		}
		attempt := imagineAttempt.Add(1)
		nowStr := time.Now().UTC().Format(time.RFC3339Nano)
		if attempt == 1 {
			// 第 1 次直传外部 URL，模拟 MJ 报错无法拉取参考图，触发自动回退上传 Discord。
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":         "msg-ref-fail-1",
				"channel_id": "20001",
				"author":     map[string]any{"id": MidjourneyBotID},
				"content":    "Invalid link: Could not validate this link.",
				"timestamp":  nowStr,
				"flags":      discordMessageFlagEphemer,
				"nonce":      rec.Nonce,
			})
			return
		}
		// 第 2 次已换成 Discord CDN URL，正常出图。
		srv.dispatch("MESSAGE_CREATE", map[string]any{
			"id":         "msg-ref-ok-2",
			"channel_id": "20001",
			"author":     map[string]any{"id": MidjourneyBotID},
			"content":    "**" + rec.Prompt + "** - <@user-99887766> (fast)",
			"timestamp":  nowStr,
			"nonce":      rec.Nonce,
			"attachments": []map[string]any{
				{
					"id":           "att-grid-ref",
					"filename":     "grid.png",
					"url":          srv.cdnURL("grid-ref.png"),
					"content_type": "image/png",
					"width":        1024,
					"height":       1024,
				},
			},
			"components": []map[string]any{
				{
					"type": componentTypeActionRow,
					"components": []map[string]any{
						{"type": componentTypeButton, "style": 2, "label": "U1", "custom_id": "MJ::JOB::upsample::1::ref-job"},
					},
				},
			},
		})
	}

	mgr := NewManager(withClientOptions(srv.testClientOpts()))
	defer mgr.Close()

	creds := AccountCredentials{
		AccountID: 20,
		Token:     token,
		ServerID:  "10001",
		ChannelID: "20001",
	}

	taskID, err := mgr.SubmitImagine(context.Background(), creds, ImagineRequest{
		Prompt:             "oil painting cat",
		ReferenceImageURLs: []string{srv.cdnURL("oss-presigned-ref.png")},
		Timeout:            5 * time.Second,
	})
	if err != nil {
		t.Fatalf("SubmitImagine err: %v", err)
	}
	snap := waitForTaskTerminal(t, mgr, taskID, 5*time.Second)
	if snap.Status != TaskStatusSucceeded {
		t.Fatalf("expected fallback upload to succeed, got %+v", snap)
	}

	srv.mu.Lock()
	slotCalls := srv.uploadSlotCalls
	putCalls := srv.uploadPutCalls
	putSawAuth := srv.uploadPutSawAuth
	msgCalls := srv.uploadMsgCalls
	secondPrompt := srv.interactions[1].Prompt
	srv.mu.Unlock()

	if slotCalls != 1 || putCalls != 1 || msgCalls != 1 {
		t.Fatalf("expected 1 discord upload sequence, got slot=%d put=%d msg=%d", slotCalls, putCalls, msgCalls)
	}
	if putSawAuth {
		t.Fatalf("PUT to presigned upload_url MUST NOT include Discord Authorization header")
	}
	if !strings.HasPrefix(secondPrompt, srv.cdnURL("discord-uploaded-ref.png")+" ") {
		t.Fatalf("expected retry prompt to use discord cdn URL, got %q", secondPrompt)
	}
}

func TestErrorClassification_VerifyAndRateLimitAndModeration(t *testing.T) {
	const secret = "tok-super-secret-999"
	rc := &restClient{creds: AccountCredentials{Token: secret}}

	t.Run("REST 400 captcha_key 立即返回风控验证错误且脱敏", func(t *testing.T) {
		err := rc.classifyHTTPError(http.StatusBadRequest, nil, []byte(`{"captcha_key":["captcha-required"],"message":"verify you're human `+secret+`"}`))
		if !errors.Is(err, ErrAccountVerifyRequired) || !err.ShouldCooldown || !err.ShouldFailover {
			t.Fatalf("unexpected error: %+v", err)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("token leaked in error: %s", err.Error())
		}
	})

	t.Run("REST 401/403 返回鉴权失败并冷却", func(t *testing.T) {
		err := rc.classifyHTTPError(http.StatusForbidden, nil, []byte(`{"message":"Missing Access"}`))
		if !errors.Is(err, ErrAccountAuthFailed) || !err.ShouldCooldown || !err.ShouldFailover {
			t.Fatalf("unexpected error: %+v", err)
		}
	})

	t.Run("REST 429 解析 retry_after", func(t *testing.T) {
		h := http.Header{}
		h.Set("Retry-After", "12")
		err := rc.classifyHTTPError(http.StatusTooManyRequests, h, []byte(`{"message":"rate limited","retry_after":14.2}`))
		if !errors.Is(err, ErrRateLimited) || err.RetryAfterSeconds != 15 || !err.ShouldCooldown {
			t.Fatalf("unexpected 429 error: %+v", err)
		}
	})

	t.Run("Bot Action needed 触发人机验证冷却", func(t *testing.T) {
		msg := &discordMessage{
			Embeds: []discordEmbed{
				{Title: "Action needed to continue", Description: "Please click here to verify you're human"},
			},
		}
		err := classifyBotMessageError(msg, secret)
		if !errors.Is(err, ErrAccountVerifyRequired) || !err.ShouldCooldown || !err.ShouldFailover {
			t.Fatalf("unexpected bot verify error: %+v", err)
		}
	})

	t.Run("Bot Banned prompt 不触发账号冷却与换号", func(t *testing.T) {
		msg := &discordMessage{
			Flags:  discordMessageFlagEphemer,
			Embeds: []discordEmbed{{Title: "Banned prompt detected", Description: "Against our community standards"}},
		}
		err := classifyBotMessageError(msg, secret)
		if !errors.Is(err, ErrPromptModerated) || err.ShouldCooldown || err.ShouldFailover {
			t.Fatalf("moderation error should not punish account: %+v", err)
		}
	})
}

func TestManager_AccountClientReuseAndRebuildOnCredentialChange(t *testing.T) {
	srv := newMockDiscordServer(t, "tok-A", "10001", "20001")
	defer srv.close()

	mgr := NewManager(withClientOptions(srv.testClientOpts()))
	defer mgr.Close()

	credsA := AccountCredentials{
		AccountID: 77,
		Token:     "tok-A",
		ServerID:  "10001",
		ChannelID: "20001",
	}
	c1, err := mgr.getOrCreateClient(credsA)
	if err != nil {
		t.Fatalf("getOrCreateClient 1: %v", err)
	}
	c2, err := mgr.getOrCreateClient(credsA)
	if err != nil {
		t.Fatalf("getOrCreateClient 2: %v", err)
	}
	if c1 != c2 {
		t.Fatalf("expected same accountClient instance when credentials unchanged")
	}

	// 变更 ChannelID 后，应重建新客户端并平滑关闭旧客户端。
	credsB := credsA
	credsB.ChannelID = "20002"
	c3, err := mgr.getOrCreateClient(credsB)
	if err != nil {
		t.Fatalf("getOrCreateClient 3: %v", err)
	}
	if c3 == c1 {
		t.Fatalf("expected rebuilt accountClient when ChannelID changed")
	}

	// 等待异步关闭旧客户端生效。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !c1.closed.Load() {
		time.Sleep(10 * time.Millisecond)
	}
	if !c1.closed.Load() {
		t.Fatalf("expected stale client to be closed after credential change")
	}

	// 非法代理 URL 必须 fail-fast 报错，绝不静默回退直连。
	badProxyCreds := credsA
	badProxyCreds.ProxyURL = "ftp://127.0.0.1:21"
	if _, err := mgr.getOrCreateClient(badProxyCreds); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials for unsupported proxy scheme, got %v", err)
	}
}

func TestManager_ConcurrentUpscaleSameGridDoesNotCollideAndCancelWorks(t *testing.T) {
	const token = "valid-mj-token-003"
	srv := newMockDiscordServer(t, token, "10001", "20001")
	defer srv.close()

	srv.onInteraction = func(rec recordedInteraction) {
		nowStr := time.Now().UTC().Format(time.RFC3339Nano)
		// 故意省略 nonce 与 interaction_metadata，仅靠 message_reference + Image #N 验证并发同四宫格不串消息。
		switch rec.CustomID {
		case "MJ::JOB::upsample::1::same-grid":
			time.Sleep(40 * time.Millisecond)
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":                "msg-single-1",
				"channel_id":        "20001",
				"author":            map[string]any{"id": MidjourneyBotID},
				"content":           "**forest spirit --v 9** - Image #1 <@user-99887766>",
				"timestamp":         nowStr,
				"message_reference": map[string]any{"message_id": rec.MessageID},
				"attachments":       []map[string]any{{"id": "a1", "url": srv.cdnURL("s1.png"), "content_type": "image/png"}},
				"components": []map[string]any{{
					"type":       componentTypeActionRow,
					"components": []map[string]any{{"type": componentTypeButton, "style": 2, "label": "Upscale (4K)", "custom_id": "MJ::JOB::upsample_v9_4k::1::u1"}},
				}},
			})
		case "MJ::JOB::upsample::3::same-grid":
			time.Sleep(15 * time.Millisecond)
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":                "msg-single-3",
				"channel_id":        "20001",
				"author":            map[string]any{"id": MidjourneyBotID},
				"content":           "**forest spirit --v 9** - Image #3 <@user-99887766>",
				"timestamp":         nowStr,
				"message_reference": map[string]any{"message_id": rec.MessageID},
				"attachments":       []map[string]any{{"id": "a3", "url": srv.cdnURL("s3.png"), "content_type": "image/png"}},
				"components": []map[string]any{{
					"type":       componentTypeActionRow,
					"components": []map[string]any{{"type": componentTypeButton, "style": 2, "label": "Upscale (4K)", "custom_id": "MJ::JOB::upsample_v9_4k::1::u3"}},
				}},
			})
		case "MJ::JOB::upsample_v9_4k::1::u1":
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":                "msg-4k-u1",
				"channel_id":        "20001",
				"author":            map[string]any{"id": MidjourneyBotID},
				"content":           "**forest spirit --v 9** - Upscaled (4K)",
				"timestamp":         nowStr,
				"message_reference": map[string]any{"message_id": rec.MessageID},
				"attachments":       []map[string]any{{"id": "f1", "url": srv.cdnURL("4k-u1.png"), "content_type": "image/png", "width": 4096, "height": 4096}},
			})
		case "MJ::JOB::upsample_v9_4k::1::u3":
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":                "msg-4k-u3",
				"channel_id":        "20001",
				"author":            map[string]any{"id": MidjourneyBotID},
				"content":           "**forest spirit --v 9** - Upscaled (4K)",
				"timestamp":         nowStr,
				"message_reference": map[string]any{"message_id": rec.MessageID},
				"attachments":       []map[string]any{{"id": "f3", "url": srv.cdnURL("4k-u3.png"), "content_type": "image/png", "width": 4096, "height": 4096}},
			})
		}
	}

	mgr := NewManager(withClientOptions(srv.testClientOpts()))
	defer mgr.Close()

	creds := AccountCredentials{AccountID: 30, Token: token, ServerID: "10001", ChannelID: "20001"}

	t1, err := mgr.SubmitUpscale4K(context.Background(), creds, Upscale4KRequest{
		SourceMessageID: "grid-shared-msg",
		UButtonCustomID: "MJ::JOB::upsample::1::same-grid",
		Index:           1,
		Timeout:         5 * time.Second,
	})
	if err != nil {
		t.Fatalf("SubmitUpscale4K U1: %v", err)
	}
	t3, err := mgr.SubmitUpscale4K(context.Background(), creds, Upscale4KRequest{
		SourceMessageID: "grid-shared-msg",
		UButtonCustomID: "MJ::JOB::upsample::3::same-grid",
		Index:           3,
		Timeout:         5 * time.Second,
	})
	if err != nil {
		t.Fatalf("SubmitUpscale4K U3: %v", err)
	}

	s1 := waitForTaskTerminal(t, mgr, t1, 5*time.Second)
	s3 := waitForTaskTerminal(t, mgr, t3, 5*time.Second)
	if s1.Status != TaskStatusSucceeded || s1.ImageURL != srv.cdnURL("4k-u1.png") {
		t.Fatalf("U1 mismatched: %+v", s1)
	}
	if s3.Status != TaskStatusSucceeded || s3.ImageURL != srv.cdnURL("4k-u3.png") {
		t.Fatalf("U3 mismatched: %+v", s3)
	}

	// 测试 CancelTask 立即取消且清理内部追踪表。
	cancelTaskID, err := mgr.SubmitImagine(context.Background(), creds, ImagineRequest{
		Prompt:  "never arrives",
		Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("SubmitImagine for cancel: %v", err)
	}
	mgr.CancelTask(cancelTaskID)
	cancelledSnap := waitForTaskTerminal(t, mgr, cancelTaskID, 2*time.Second)
	if cancelledSnap.Status != TaskStatusCancelled {
		t.Fatalf("expected cancelled status, got %+v", cancelledSnap)
	}
}

func TestGateway_InvalidSessionReIdentifiesAndTimeoutCleansPending(t *testing.T) {
	const token = "valid-mj-token-004"
	srv := newMockDiscordServer(t, token, "10001", "20001")
	defer srv.close()

	opts := srv.testClientOpts()
	mgr := NewManager(withClientOptions(opts))
	defer mgr.Close()

	creds := AccountCredentials{AccountID: 40, Token: token, ServerID: "10001", ChannelID: "20001"}
	client, err := mgr.getOrCreateClient(creds)
	if err != nil {
		t.Fatalf("getOrCreateClient: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sid1, err := client.ensureReadySession(ctx)
	if err != nil || sid1 != "real-session-id-v9-001" {
		t.Fatalf("initial session failed: sid=%q err=%v", sid1, err)
	}

	// 切换服务端下次 IDENTIFY 下发新 session_id，并推送不可恢复的 INVALID_SESSION (op 9, d=false)。
	srv.mu.Lock()
	srv.sessionID = "real-session-id-v9-002"
	srv.mu.Unlock()
	srv.sendToLatestWS(map[string]any{
		"op": gatewayOpInvalidSession,
		"d":  false,
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		curSID, _ := client.gateway.currentSession()
		if curSID == "real-session-id-v9-002" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if curSID, _ := client.gateway.currentSession(); curSID != "real-session-id-v9-002" {
		t.Fatalf("expected re-identify to refresh session_id to v9-002, got %q", curSID)
	}

	// 测试任务硬超时后精准返回 MJ_TASK_TIMEOUT 且 pending map 无泄漏。
	taskID, err := mgr.SubmitImagine(context.Background(), creds, ImagineRequest{
		Prompt:  "slow job timeout test",
		Timeout: 120 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("SubmitImagine: %v", err)
	}
	snap := waitForTaskTerminal(t, mgr, taskID, 3*time.Second)
	if snap.Status != TaskStatusFailed || snap.ErrorCode != "MJ_TASK_TIMEOUT" {
		t.Fatalf("expected MJ_TASK_TIMEOUT, got %+v", snap)
	}

	client.trackMu.Lock()
	pendingCount := len(client.allPending)
	nonceCount := len(client.pendingByNonce)
	client.trackMu.Unlock()
	if pendingCount != 0 || nonceCount != 0 {
		t.Fatalf("expected pending maps to be empty after timeout, got all=%d nonce=%d", pendingCount, nonceCount)
	}
}

func TestManager_Upscale4KMissingButtonReturnsError(t *testing.T) {
	const token = "valid-mj-token-005"
	srv := newMockDiscordServer(t, token, "10001", "20001")
	defer srv.close()

	srv.onInteraction = func(rec recordedInteraction) {
		if rec.Type == interactionTypeComponent {
			nowStr := time.Now().UTC().Format(time.RFC3339Nano)
			// 返回单图，但 components 中故意只放 Vary / Zoom，无 4K Upscale 按钮。
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":                "msg-single-no-4k",
				"channel_id":        "20001",
				"author":            map[string]any{"id": MidjourneyBotID},
				"content":           "**desert oasis --v 9** - Image #4 <@user-99887766>",
				"timestamp":         nowStr,
				"message_reference": map[string]any{"message_id": rec.MessageID},
				"attachments":       []map[string]any{{"id": "att-4", "url": srv.cdnURL("s4.png"), "content_type": "image/png"}},
				"components": []map[string]any{{
					"type": componentTypeActionRow,
					"components": []map[string]any{
						{"type": componentTypeButton, "style": 2, "label": "Vary (Subtle)", "custom_id": "MJ::JOB::low_variation::4::no4k"},
						{"type": componentTypeButton, "style": 2, "label": "Zoom Out 2x", "custom_id": "MJ::Outpaint::50::4::no4k"},
					},
				}},
			})
		}
	}

	mgr := NewManager(withClientOptions(srv.testClientOpts()))
	defer mgr.Close()

	creds := AccountCredentials{AccountID: 50, Token: token, ServerID: "10001", ChannelID: "20001"}
	taskID, err := mgr.SubmitUpscale4K(context.Background(), creds, Upscale4KRequest{
		SourceMessageID: "grid-msg-50",
		UButtonCustomID: "MJ::JOB::upsample::4::grid-50",
		Index:           4,
		Timeout:         3 * time.Second,
	})
	if err != nil {
		t.Fatalf("SubmitUpscale4K: %v", err)
	}
	snap := waitForTaskTerminal(t, mgr, taskID, 3*time.Second)
	if snap.Status != TaskStatusFailed || snap.ErrorCode != "MJ_UPSCALE_4K_BUTTON_NOT_FOUND" {
		t.Fatalf("expected MJ_UPSCALE_4K_BUTTON_NOT_FOUND, got %+v", snap)
	}
}

func TestSubmitImagine_Captcha400NeverRetriesAndCommandRefreshRotatesNonce(t *testing.T) {
	t.Run("风控 400 captcha_key 绝不刷新命令或二次触发 interaction", func(t *testing.T) {
		const token = "valid-mj-token-captcha"
		srv := newMockDiscordServer(t, token, "10001", "20001")
		defer srv.close()

		srv.interactionHandler = func(w http.ResponseWriter, _ *http.Request, _ recordedInteraction) bool {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"captcha_key":["captcha-required"],"message":"Please verify you're human"}`))
			return true
		}

		mgr := NewManager(withClientOptions(srv.testClientOpts()))
		defer mgr.Close()

		creds := AccountCredentials{AccountID: 61, Token: token, ServerID: "10001", ChannelID: "20001"}
		_, err := mgr.SubmitImagine(context.Background(), creds, ImagineRequest{Prompt: "aurora sky"})
		if !errors.Is(err, ErrAccountVerifyRequired) {
			t.Fatalf("want ErrAccountVerifyRequired, got %v", err)
		}

		srv.mu.Lock()
		cmdCalls := srv.commandIndexCalls
		interCalls := len(srv.interactions)
		srv.mu.Unlock()
		if cmdCalls != 1 || interCalls != 1 {
			t.Fatalf("captcha 400 must not retry: commandIndexCalls=%d interactions=%d", cmdCalls, interCalls)
		}
	})

	t.Run("普通 400 命令版本过期会刷新命令并轮换新 nonce 重试成功", func(t *testing.T) {
		const token = "valid-mj-token-cmd-refresh"
		srv := newMockDiscordServer(t, token, "10001", "20001")
		defer srv.close()

		srv.commandVersion = "ver-old-1"
		var attempt atomic.Int32
		srv.interactionHandler = func(w http.ResponseWriter, _ *http.Request, _ recordedInteraction) bool {
			if attempt.Add(1) == 1 {
				srv.mu.Lock()
				srv.commandVersion = "ver-new-2"
				srv.mu.Unlock()
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":50035,"message":"Invalid Form Body: outdated command version"}`))
				return true
			}
			return false
		}
		srv.onInteraction = func(rec recordedInteraction) {
			nowStr := time.Now().UTC().Format(time.RFC3339Nano)
			srv.dispatch("MESSAGE_CREATE", map[string]any{
				"id":         "msg-refreshed-ok",
				"channel_id": "20001",
				"author":     map[string]any{"id": MidjourneyBotID},
				"content":    "**" + rec.Prompt + "** - <@user-99887766> (fast)",
				"timestamp":  nowStr,
				"nonce":      rec.Nonce,
				"attachments": []map[string]any{{
					"id":           "att-1",
					"url":          srv.cdnURL("refreshed.png"),
					"content_type": "image/png",
					"width":        1024,
					"height":       1024,
				}},
				"components": []map[string]any{{
					"type":       componentTypeActionRow,
					"components": []map[string]any{{"type": componentTypeButton, "style": 2, "label": "U1", "custom_id": "MJ::JOB::upsample::1::refreshed"}},
				}},
			})
		}

		mgr := NewManager(withClientOptions(srv.testClientOpts()))
		defer mgr.Close()

		creds := AccountCredentials{AccountID: 62, Token: token, ServerID: "10001", ChannelID: "20001"}
		taskID, err := mgr.SubmitImagine(context.Background(), creds, ImagineRequest{Prompt: "golden sunrise", Timeout: 5 * time.Second})
		if err != nil {
			t.Fatalf("SubmitImagine after command refresh failed: %v", err)
		}
		snap := waitForTaskTerminal(t, mgr, taskID, 5*time.Second)
		if snap.Status != TaskStatusSucceeded {
			t.Fatalf("expected succeeded after nonce rotation, got %+v", snap)
		}

		srv.mu.Lock()
		interLen := len(srv.interactions)
		nonce1 := srv.interactions[0].Nonce
		nonce2 := srv.interactions[1].Nonce
		ver2 := srv.interactions[1].CommandVer
		srv.mu.Unlock()
		if interLen != 2 || nonce1 == nonce2 || ver2 != "ver-new-2" {
			t.Fatalf("expected rotated nonce & new command version, got len=%d nonce1=%q nonce2=%q ver2=%q", interLen, nonce1, nonce2, ver2)
		}
	})
}

func TestManager_FatalGatewayClientIsEvictedAndRebuilt(t *testing.T) {
	const token = "recoverable-token-after-cooldown"
	srv := newMockDiscordServer(t, "different-token-initially", "10001", "20001")
	defer srv.close()

	mgr := NewManager(withClientOptions(srv.testClientOpts()))
	defer mgr.Close()

	creds := AccountCredentials{AccountID: 63, Token: token, ServerID: "10001", ChannelID: "20001"}

	// 第 1 次建连触发 Close 4004 fatalErr。
	c1, err := mgr.getOrCreateClient(creds)
	if err != nil {
		t.Fatalf("getOrCreateClient 1: %v", err)
	}
	ctx1, cancel1 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel1()
	if _, err := c1.ensureReadySession(ctx1); !errors.Is(err, ErrAccountAuthFailed) {
		t.Fatalf("expected ErrAccountAuthFailed on first attempt, got %v", err)
	}
	if c1.isReusable() {
		t.Fatalf("client in fatal state must not be reusable")
	}

	// 模拟账号冷却期满/恢复有效，使用完全相同的凭据重新获取客户端，应自动淘汰旧死连接并重建。
	srv.mu.Lock()
	srv.validToken = token
	srv.mu.Unlock()

	c2, err := mgr.getOrCreateClient(creds)
	if err != nil {
		t.Fatalf("getOrCreateClient 2: %v", err)
	}
	if c2 == c1 {
		t.Fatalf("expected fatal client to be evicted and rebuilt")
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	sid, err := c2.ensureReadySession(ctx2)
	if err != nil || sid != "real-session-id-v9-001" {
		t.Fatalf("expected rebuilt client to connect cleanly, sid=%q err=%v", sid, err)
	}
}

func TestProxyCredentialRedaction(t *testing.T) {
	const (
		secretToken = "secret-discord-tok-redact"
		proxyPass   = "SuperSecretProxyPass!88"
		proxyCreds  = "proxyuser:" + proxyPass
		proxyURL    = "http://" + proxyCreds + "@127.0.0.1:1"
	)

	mgr := NewManager(withClientOptions(defaultClientOptions()))
	defer mgr.Close()

	creds := AccountCredentials{
		AccountID: 64,
		Token:     secretToken,
		ServerID:  "10001",
		ChannelID: "20001",
		ProxyURL:  proxyURL,
	}

	// 1. TestConnection 访问不可达带账密代理时，返回消息绝不含明文代理密码或 Token。
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	testRes, err := mgr.TestConnection(ctx, creds)
	if err != nil {
		t.Fatalf("TestConnection unexpected err: %v", err)
	}
	if testRes.OK {
		t.Fatalf("expected unreachable proxy test to fail")
	}
	if strings.Contains(testRes.Message, proxyPass) || strings.Contains(testRes.Message, proxyCreds) || strings.Contains(testRes.Message, secretToken) {
		t.Fatalf("TestConnection leaked secret: %s", testRes.Message)
	}

	// 2. DownloadImage 访问不可达带账密代理时，返回错误绝不含明文代理密码或 Token。
	_, _, _, _, dlErr := mgr.DownloadImage(ctx, creds, "https://cdn.discordapp.com/attachments/1/2/test.png")
	if dlErr == nil {
		t.Fatalf("expected DownloadImage error through unreachable proxy")
	}
	if strings.Contains(dlErr.Error(), proxyPass) || strings.Contains(dlErr.Error(), proxyCreds) || strings.Contains(dlErr.Error(), secretToken) {
		t.Fatalf("DownloadImage leaked secret: %s", dlErr.Error())
	}

	// 3. 非法协议带账密代理同样脱敏。
	badCreds := creds
	badCreds.ProxyURL = "ftp://" + proxyCreds + "@127.0.0.1:21"
	badRes, err := mgr.TestConnection(ctx, badCreds)
	if err != nil {
		t.Fatalf("TestConnection bad proxy unexpected err: %v", err)
	}
	if strings.Contains(badRes.Message, proxyPass) || strings.Contains(badRes.Message, proxyCreds) {
		t.Fatalf("invalid proxy error leaked secret: %s", badRes.Message)
	}
}

func TestManager_ReferenceFallbackUploadErrorPreservesCooldownSignal(t *testing.T) {
	const token = "valid-mj-token-fallback-err"
	srv := newMockDiscordServer(t, token, "10001", "20001")
	defer srv.close()

	// 模拟直传参考图被 MJ 拒收后，回退调用 /attachments 时 Discord 返回 401 鉴权失败。
	srv.uploadSlotStatus = http.StatusUnauthorized
	srv.uploadSlotBody = `{"code":0,"message":"401: Unauthorized"}`
	srv.onInteraction = func(rec recordedInteraction) {
		if rec.Type != interactionTypeAppCommand {
			return
		}
		nowStr := time.Now().UTC().Format(time.RFC3339Nano)
		srv.dispatch("MESSAGE_CREATE", map[string]any{
			"id":         "msg-ref-fail-fallback",
			"channel_id": "20001",
			"author":     map[string]any{"id": MidjourneyBotID},
			"content":    "Invalid link: Could not validate this link.",
			"timestamp":  nowStr,
			"flags":      discordMessageFlagEphemer,
			"nonce":      rec.Nonce,
		})
	}

	mgr := NewManager(withClientOptions(srv.testClientOpts()))
	defer mgr.Close()

	creds := AccountCredentials{AccountID: 65, Token: token, ServerID: "10001", ChannelID: "20001"}
	taskID, err := mgr.SubmitImagine(context.Background(), creds, ImagineRequest{
		Prompt:             "watercolor fox",
		ReferenceImageURLs: []string{srv.cdnURL("oss-ref.png")},
		Timeout:            5 * time.Second,
	})
	if err != nil {
		t.Fatalf("SubmitImagine: %v", err)
	}
	snap := waitForTaskTerminal(t, mgr, taskID, 5*time.Second)
	if snap.Status != TaskStatusFailed {
		t.Fatalf("expected failed task, got %+v", snap)
	}
	if snap.ErrorCode != "MJ_ACCOUNT_AUTH_FAILED" || !snap.ShouldCooldown || !snap.ShouldFailover {
		t.Fatalf("expected fallback upload 401 cooldown/failover signal to be preserved, got %+v", snap)
	}
}
