package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// CollabHandler 处理 /api/v1/collab/* 与 /api/v1/shared-libraries/* 全部协作与本机优先共享库控制面请求。
type CollabHandler struct {
	collabService *service.CollabService
	authService   *service.AuthService
	userService   *service.UserService
}

func NewCollabHandler(
	collabService *service.CollabService,
	authService *service.AuthService,
	userService *service.UserService,
) *CollabHandler {
	return &CollabHandler{
		collabService: collabService,
		authService:   authService,
		userService:   userService,
	}
}

// GetJWKS GET /api/v1/collab/jwks (公开免鉴权，供客户端离线验签 Ed25519 LAN Ticket)
func (h *CollabHandler) GetJWKS(c *gin.Context) {
	jwks, err := h.collabService.GetJWKS(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "public, max-age=300")
	response.Success(c, jwks)
}

// HandleWS GET /api/v1/collab/ws (强制通过 Sec-WebSocket-Protocol: yingzo-collab, jwt.<token> 鉴权)
func (h *CollabHandler) HandleWS(c *gin.Context) {
	token := extractWSProtocolJWT(c.GetHeader("Sec-WebSocket-Protocol"))
	if token == "" {
		response.Unauthorized(c, "Missing JWT in Sec-WebSocket-Protocol")
		return
	}
	if h.authService == nil || h.userService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Auth service unavailable")
		return
	}
	claims, err := h.authService.ValidateToken(token)
	if err != nil {
		response.Unauthorized(c, "Invalid or expired JWT")
		return
	}
	user, err := h.userService.GetByID(c.Request.Context(), claims.UserID)
	if err != nil || user == nil || !user.IsActive() {
		response.Unauthorized(c, "User inactive or not found")
		return
	}
	if claims.TokenVersion != user.TokenVersion {
		response.Unauthorized(c, "Token has been revoked")
		return
	}

	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		Subprotocols:    []string{"yingzo-collab"},
		CheckOrigin:     func(_ *http.Request) bool { return true },
	}
	wsConn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}

	client := h.collabService.RegisterWSConn(user.ID)
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		h.collabService.UnregisterWSConn(context.Background(), client)
		_ = wsConn.Close()
	}()

	// Writer goroutine
	go func() {
		pingTicker := time.NewTicker(30 * time.Second)
		defer pingTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-client.Send:
				if !ok {
					return
				}
				_ = wsConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := wsConn.WriteMessage(websocket.TextMessage, msg); err != nil {
					cancel()
					return
				}
			case <-pingTicker.C:
				_ = wsConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := wsConn.WriteMessage(websocket.PingMessage, nil); err != nil {
					cancel()
					return
				}
			}
		}
	}()

	// Reader loop
	wsConn.SetReadLimit(64 * 1024)
	_ = wsConn.SetReadDeadline(time.Now().Add(90 * time.Second))
	wsConn.SetPongHandler(func(string) error {
		_ = wsConn.SetReadDeadline(time.Now().Add(90 * time.Second))
		return nil
	})

	type incomingFrame struct {
		Type    string         `json:"type"`
		Payload map[string]any `json:"payload"`
	}
	for {
		_, raw, readErr := wsConn.ReadMessage()
		if readErr != nil {
			return
		}
		_ = wsConn.SetReadDeadline(time.Now().Add(90 * time.Second))
		var frame incomingFrame
		if json.Unmarshal(raw, &frame) != nil {
			continue
		}
		switch frame.Type {
		case "device.register":
			h.collabService.HandleWSDeviceRegister(ctx, client, frame.Payload)
		case "ping":
			h.collabService.HandleWSPing(ctx, client, frame.Payload)
		}
	}
}

func extractWSProtocolJWT(header string) string {
	for _, rawPart := range strings.Split(header, ",") {
		part := strings.TrimSpace(rawPart)
		if strings.HasPrefix(part, "jwt.") {
			return strings.TrimSpace(strings.TrimPrefix(part, "jwt."))
		}
	}
	return ""
}

// ListOnlinePeers GET /api/v1/collab/peers/online
func (h *CollabHandler) ListOnlinePeers(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	peers, err := h.collabService.ListOnlinePeers(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	contacts, err := h.collabService.ListCollabContacts(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"items":    peers,
		"contacts": contacts,
	})
}

// IssueLanTicket POST /api/v1/collab/lan-ticket
func (h *CollabHandler) IssueLanTicket(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req service.LanTicketRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	res, err := h.collabService.IssueLanTicket(c.Request.Context(), subject.UserID, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// PushToInbox POST /api/v1/collab/push
func (h *CollabHandler) PushToInbox(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req service.CollabPushRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	item, err := h.collabService.PushToInbox(c.Request.Context(), subject.UserID, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, item)
}

// ListInbox GET /api/v1/collab/inbox
func (h *CollabHandler) ListInbox(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	status := strings.TrimSpace(c.Query("status"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	items, err := h.collabService.ListInbox(c.Request.Context(), subject.UserID, status, limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

// GetInboxDownloadURL GET /api/v1/collab/inbox/:item_id/download-url
func (h *CollabHandler) GetInboxDownloadURL(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	urlStr, expiresAt, err := h.collabService.GetInboxDownloadURL(c.Request.Context(), subject.UserID, c.Param("item_id"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"download_url": urlStr,
		"expires_at":   expiresAt,
	})
}

// AckInboxItem POST /api/v1/collab/inbox/:item_id/ack
func (h *CollabHandler) AckInboxItem(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	item, err := h.collabService.AckInboxItem(c.Request.Context(), subject.UserID, c.Param("item_id"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, item)
}

// ==================== Shared Libraries ====================

// ListSharedLibraries GET /api/v1/shared-libraries
func (h *CollabHandler) ListSharedLibraries(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	owned, mounted, err := h.collabService.ListSharedLibraries(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	all := make([]service.SharedLibraryRecord, 0, len(owned)+len(mounted))
	all = append(all, owned...)
	all = append(all, mounted...)
	response.Success(c, gin.H{
		"owned":   owned,
		"mounted": mounted,
		"items":   all,
	})
}

// CreateSharedLibrary POST /api/v1/shared-libraries
func (h *CollabHandler) CreateSharedLibrary(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req service.CreateSharedLibraryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	lib, err := h.collabService.CreateSharedLibrary(c.Request.Context(), subject.UserID, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, lib)
}

// UnshareLibrary DELETE /api/v1/shared-libraries/:id
func (h *CollabHandler) UnshareLibrary(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libID <= 0 {
		response.BadRequest(c, "Invalid library ID")
		return
	}
	newVersion, err := h.collabService.UnshareLibrary(c.Request.Context(), subject.UserID, libID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"library_id":    libID,
		"grant_version": newVersion,
		"status":        "archived",
	})
}

// ListUserGrants GET /api/v1/shared-libraries/grants
func (h *CollabHandler) ListUserGrants(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	grants, err := h.collabService.ListUserGrants(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": grants})
}

// ListLibraryGrants GET /api/v1/shared-libraries/:id/grants
func (h *CollabHandler) ListLibraryGrants(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libID <= 0 {
		response.BadRequest(c, "Invalid library ID")
		return
	}
	grants, err := h.collabService.ListLibraryGrants(c.Request.Context(), subject.UserID, libID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": grants})
}

// CreateLibraryGrant POST /api/v1/shared-libraries/:id/grants
func (h *CollabHandler) CreateLibraryGrant(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libID <= 0 {
		response.BadRequest(c, "Invalid library ID")
		return
	}
	var req service.CreateSharedGrantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	grant, err := h.collabService.CreateLibraryGrant(c.Request.Context(), subject.UserID, libID, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, grant)
}

// AcceptLibraryGrant POST /api/v1/shared-libraries/:id/grants/:grant_id/accept
func (h *CollabHandler) AcceptLibraryGrant(c *gin.Context) {
	h.respondGrant(c, true)
}

// RejectLibraryGrant POST /api/v1/shared-libraries/:id/grants/:grant_id/reject
func (h *CollabHandler) RejectLibraryGrant(c *gin.Context) {
	h.respondGrant(c, false)
}

func (h *CollabHandler) respondGrant(c *gin.Context, accept bool) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	grantID, err2 := strconv.ParseInt(c.Param("grant_id"), 10, 64)
	if err != nil || err2 != nil || libID <= 0 || grantID <= 0 {
		response.BadRequest(c, "Invalid library or grant ID")
		return
	}
	grant, err := h.collabService.RespondLibraryGrant(c.Request.Context(), subject.UserID, libID, grantID, accept)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, grant)
}

// RevokeLibraryGrant DELETE /api/v1/shared-libraries/:id/grants/:grant_id
func (h *CollabHandler) RevokeLibraryGrant(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	grantID, err2 := strconv.ParseInt(c.Param("grant_id"), 10, 64)
	if err != nil || err2 != nil || libID <= 0 || grantID <= 0 {
		response.BadRequest(c, "Invalid library or grant ID")
		return
	}
	newVersion, err := h.collabService.RevokeLibraryGrant(c.Request.Context(), subject.UserID, libID, grantID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"library_id":    libID,
		"grant_id":      grantID,
		"grant_version": newVersion,
		"status":        service.SharedGrantStatusRevoked,
	})
}

// CreateSharedFolder POST /api/v1/shared-libraries/:id/folders
func (h *CollabHandler) CreateSharedFolder(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libID <= 0 {
		response.BadRequest(c, "Invalid library ID")
		return
	}
	var req service.CreateSharedFolderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	folders, err := h.collabService.CreateLibraryFolder(c.Request.Context(), subject.UserID, libID, req.Path)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"library_id": libID,
		"folders":    folders,
	})
}

// SyncSharedFolders PUT /api/v1/shared-libraries/:id/folders
func (h *CollabHandler) SyncSharedFolders(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libID <= 0 {
		response.BadRequest(c, "Invalid library ID")
		return
	}
	var req service.SyncSharedFoldersRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	folders, err := h.collabService.SyncLibraryFolders(c.Request.Context(), subject.UserID, libID, req.Folders)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"library_id": libID,
		"folders":    folders,
	})
}

// CreateSharedItem POST /api/v1/shared-libraries/:id/items
func (h *CollabHandler) CreateSharedItem(c *gin.Context) {
	h.upsertSharedItem(c, false)
}

// UpdateSharedItem PATCH /api/v1/shared-libraries/:id/items/:item_id
func (h *CollabHandler) UpdateSharedItem(c *gin.Context) {
	h.upsertSharedItem(c, true)
}

func (h *CollabHandler) upsertSharedItem(c *gin.Context, withItemID bool) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libID <= 0 {
		response.BadRequest(c, "Invalid library ID")
		return
	}
	var itemID int64
	if withItemID {
		itemID, err = strconv.ParseInt(c.Param("item_id"), 10, 64)
		if err != nil || itemID <= 0 {
			response.BadRequest(c, "Invalid item ID")
			return
		}
	}
	var req service.UpsertSharedItemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	item, err := h.collabService.UpsertSharedItem(c.Request.Context(), subject.UserID, libID, itemID, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, item)
}

// DeleteSharedItem DELETE /api/v1/shared-libraries/:id/items/:item_id
func (h *CollabHandler) DeleteSharedItem(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	itemID, err2 := strconv.ParseInt(c.Param("item_id"), 10, 64)
	if err != nil || err2 != nil || libID <= 0 || itemID <= 0 {
		response.BadRequest(c, "Invalid library or item ID")
		return
	}
	item, err := h.collabService.DeleteSharedItem(c.Request.Context(), subject.UserID, libID, itemID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, item)
}

// ListLibraryChanges GET /api/v1/shared-libraries/:id/changes
func (h *CollabHandler) ListLibraryChanges(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libID <= 0 {
		response.BadRequest(c, "Invalid library ID")
		return
	}
	sinceRev, _ := strconv.ParseInt(c.DefaultQuery("since_revision", "0"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))
	res, err := h.collabService.ListLibraryChanges(c.Request.Context(), subject.UserID, libID, sinceRev, limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// FetchOrigin POST /api/v1/shared-libraries/:id/fetch-origin
func (h *CollabHandler) FetchOrigin(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libID <= 0 {
		response.BadRequest(c, "Invalid library ID")
		return
	}
	var req service.FetchOriginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	res, err := h.collabService.FetchOrigin(c.Request.Context(), subject.UserID, libID, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if res.HTTPStatus == http.StatusAccepted {
		response.Accepted(c, res)
		return
	}
	response.Success(c, res)
}

// CompleteRelay POST /api/v1/shared-libraries/:id/relay-complete
func (h *CollabHandler) CompleteRelay(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	libID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libID <= 0 {
		response.BadRequest(c, "Invalid library ID")
		return
	}
	var req service.RelayCompleteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	downloadURL, expiresAt, err := h.collabService.CompleteRelay(c.Request.Context(), subject.UserID, libID, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"status":       "ready",
		"download_url": downloadURL,
		"expires_at":   expiresAt,
	})
}
