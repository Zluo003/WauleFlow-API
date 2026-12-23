package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// MediaGatewayHandler 处理网关层 /v1/app/catalog、/v1/media/* 与 /v1/audio/* 纯 JSON 端点。
type MediaGatewayHandler struct {
	mediaService             *service.MediaTaskService
	securityAuditCoordinator *securityaudit.Coordinator
	contentModerationService *service.ContentModerationService
}

func NewMediaGatewayHandler(
	mediaService *service.MediaTaskService,
	securityAuditCoordinator *securityaudit.Coordinator,
	contentModerationService *service.ContentModerationService,
) *MediaGatewayHandler {
	return &MediaGatewayHandler{
		mediaService:             mediaService,
		securityAuditCoordinator: securityAuditCoordinator,
		contentModerationService: contentModerationService,
	}
}

func (h *MediaGatewayHandler) checkSecurityAudit(c *gin.Context, model, promptText string) *securityaudit.Decision {
	if h == nil || strings.TrimSpace(promptText) == "" {
		return nil
	}
	if h.securityAuditCoordinator == nil && h.contentModerationService == nil {
		return nil
	}
	apiKey, _ := middleware2.GetAPIKeyFromContext(c)
	subject, _ := middleware2.GetAuthSubjectFromContext(c)
	auditBody, _ := json.Marshal(map[string]any{
		"messages": []map[string]any{{"role": "user", "content": promptText}},
	})
	return runSecurityAudit(c, nil, h.securityAuditCoordinator, h.contentModerationService, apiKey, subject, service.ContentModerationProtocolOpenAIChat, model, auditBody, "http")
}

func resolveGatewayIdentity(c *gin.Context) (userID int64, apiKeyID *int64, ledger service.BillingLedgerContext, ok bool) {
	apiKey, exists := middleware2.GetAPIKeyFromContext(c)
	if !exists || apiKey == nil || apiKey.UserID <= 0 {
		return 0, nil, service.BillingLedgerContext{}, false
	}
	keyID := apiKey.ID
	ledger, hasLedger := service.BillingLedgerContextFromContext(c.Request.Context())
	if !hasLedger && apiKey.User != nil {
		ledger = apiKey.User.BillingLedgerContext()
	}
	if ledger.MemberUserID <= 0 {
		ledger.MemberUserID = apiKey.UserID
	}
	return apiKey.UserID, &keyID, ledger, true
}

func writeGatewayErr(c *gin.Context, err error) {
	statusCode, status := infraerrors.ToHTTP(err)
	c.JSON(statusCode, gin.H{
		"code":    statusCode,
		"reason":  status.Reason,
		"message": status.Message,
		"error": gin.H{
			"type":    status.Reason,
			"code":    status.Reason,
			"message": status.Message,
		},
	})
}

// GetCatalog GET /v1/app/catalog
func (h *MediaGatewayHandler) GetCatalog(c *gin.Context) {
	_, _, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	apiKey, _ := middleware2.GetAPIKeyFromContext(c)
	ctx := service.WithBillingLedgerContext(c.Request.Context(), ledger)
	catalog, err := h.mediaService.GetAppCatalogForAPIKey(ctx, apiKey)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, catalog)
}

func withMediaGatewayRequestContext(c *gin.Context, ledger service.BillingLedgerContext) context.Context {
	ctx := service.WithBillingLedgerContext(c.Request.Context(), ledger)
	if apiKey, ok := middleware2.GetAPIKeyFromContext(c); ok && apiKey != nil && apiKey.Group != nil {
		ctx = service.WithMediaGatewayGroupContext(ctx, apiKey.Group)
	}
	return ctx
}

// Quote POST /v1/media/quote
func (h *MediaGatewayHandler) Quote(c *gin.Context) {
	_, _, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	var req service.MediaQuoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeGatewayErr(c, infraerrors.BadRequest("INVALID_REQUEST", err.Error()))
		return
	}
	ctx := withMediaGatewayRequestContext(c, ledger)
	res, err := h.mediaService.Quote(ctx, req)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func collectMediaAuditText(req service.CreateMediaTaskRequest) string {
	parts := make([]string, 0, 3)
	if p := strings.TrimSpace(req.Input.Prompt); p != "" {
		parts = append(parts, p)
	}
	if strings.EqualFold(strings.TrimSpace(req.Modality), service.MediaModalityAudio) && req.Params != nil {
		for _, k := range []string{"style", "tags", "title"} {
			if v, ok := req.Params[k].(string); ok {
				if trimmed := strings.TrimSpace(v); trimmed != "" {
					parts = append(parts, trimmed)
				}
			}
		}
	}
	return strings.Join(parts, "\n")
}

// CreateTask POST /v1/media/tasks
func (h *MediaGatewayHandler) CreateTask(c *gin.Context) {
	userID, apiKeyID, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	var req service.CreateMediaTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeGatewayErr(c, infraerrors.BadRequest("INVALID_REQUEST", err.Error()))
		return
	}
	if decision := h.checkSecurityAudit(c, req.Model, collectMediaAuditText(req)); decision != nil && !decision.AllowNextStage {
		writeGatewayErr(c, infraerrors.Forbidden("PROMPT_BLOCKED", "request blocked by content moderation policy"))
		return
	}
	idemKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	ctx := withMediaGatewayRequestContext(c, ledger)
	res, err := h.mediaService.CreateTask(ctx, userID, apiKeyID, ledger, idemKey, req)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusAccepted, res)
}

// IsUnifiedVideoModel 供网关路由判定模型是否由统一视频模型目录/视频账号池承接。
func (h *MediaGatewayHandler) IsUnifiedVideoModel(ctx context.Context, model string) bool {
	if h == nil || h.mediaService == nil {
		return service.IsBuiltinVideoModel(model)
	}
	return h.mediaService.IsUnifiedVideoModel(ctx, model)
}

// IsUnifiedImageModel 供网关路由判定模型是否由统一图片模型目录/图片账号池承接。
func (h *MediaGatewayHandler) IsUnifiedImageModel(ctx context.Context, model string) bool {
	if h == nil || h.mediaService == nil {
		return service.IsBuiltinImageModel(model)
	}
	return h.mediaService.IsUnifiedImageModel(ctx, model)
}

// IsUnifiedAudioModel 供网关路由判定模型是否由统一音频模型目录/音频账号池承接。
func (h *MediaGatewayHandler) IsUnifiedAudioModel(ctx context.Context, model string) bool {
	if h == nil || h.mediaService == nil {
		return service.IsBuiltinAudioModel(model)
	}
	return h.mediaService.IsUnifiedAudioModel(ctx, model)
}

func resolveMediaTaskIDParam(c *gin.Context) string {
	if id := strings.TrimSpace(c.Param("task_id")); id != "" {
		return id
	}
	return strings.TrimSpace(c.Param("request_id"))
}

// ListVideoModels GET /v1/videos/models
func (h *MediaGatewayHandler) ListVideoModels(c *gin.Context) {
	_, _, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	apiKey, _ := middleware2.GetAPIKeyFromContext(c)
	ctx := service.WithBillingLedgerContext(c.Request.Context(), ledger)
	models, err := h.mediaService.ListVideoModelsForAPIKey(ctx, apiKey)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, service.PublicVideoModelsListResponse{
		Object: "list",
		Data:   models,
	})
}

// VideoQuote POST /v1/videos/quote
func (h *MediaGatewayHandler) VideoQuote(c *gin.Context) {
	_, _, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	var req service.MediaQuoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeGatewayErr(c, infraerrors.BadRequest("INVALID_REQUEST", err.Error()))
		return
	}
	if strings.TrimSpace(req.Modality) == "" {
		req.Modality = service.MediaModalityVideo
	}
	ctx := withMediaGatewayRequestContext(c, ledger)
	res, err := h.mediaService.Quote(ctx, req)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// CreateVideoTask POST /v1/videos 与 POST /v1/videos/generations（统一标准视频创建入口）
func (h *MediaGatewayHandler) CreateVideoTask(c *gin.Context) {
	userID, apiKeyID, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	var rawReq service.UnifiedVideoRequest
	if err := c.ShouldBindJSON(&rawReq); err != nil {
		writeGatewayErr(c, infraerrors.BadRequest("INVALID_REQUEST", err.Error()))
		return
	}
	req := rawReq.ToCreateMediaTaskRequest()
	if decision := h.checkSecurityAudit(c, req.Model, collectMediaAuditText(req)); decision != nil && !decision.AllowNextStage {
		writeGatewayErr(c, infraerrors.Forbidden("PROMPT_BLOCKED", "request blocked by content moderation policy"))
		return
	}
	idemKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	ctx := withMediaGatewayRequestContext(c, ledger)
	res, err := h.mediaService.CreateTask(ctx, userID, apiKeyID, ledger, idemKey, req)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusAccepted, res)
}

// ListVideoTasks GET /v1/videos
func (h *MediaGatewayHandler) ListVideoTasks(c *gin.Context) {
	userID, _, _, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	clientTaskID := strings.TrimSpace(c.Query("client_task_id"))
	res, err := h.mediaService.ListTasksByModality(c.Request.Context(), userID, service.MediaModalityVideo, clientTaskID, page, pageSize)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	views := make([]service.PublicVideoTaskView, 0, len(res.Items))
	for i := range res.Items {
		if v := service.ToPublicMediaTaskView(&res.Items[i]); v != nil {
			views = append(views, *v)
		}
	}
	c.JSON(http.StatusOK, service.PublicVideoTaskListResponse{
		Object:   "list",
		Data:     views,
		Items:    views,
		Total:    res.Total,
		Page:     res.Page,
		PageSize: res.PageSize,
	})
}

// GetVideoTask GET /v1/videos/:request_id
func (h *MediaGatewayHandler) GetVideoTask(c *gin.Context) {
	userID, _, _, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	taskID := resolveMediaTaskIDParam(c)
	res, err := h.mediaService.GetTask(c.Request.Context(), userID, taskID)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, service.ToPublicVideoTaskView(res))
}

// GetVideoContent GET /v1/videos/:request_id/content（返回 302 跳转至 OSS 下行加速预签名 URL，零字节穿网关）
func (h *MediaGatewayHandler) GetVideoContent(c *gin.Context) {
	userID, _, _, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	taskID := resolveMediaTaskIDParam(c)
	redirectURL, err := h.mediaService.GetVideoContentRedirectURL(c.Request.Context(), userID, taskID)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.Redirect(http.StatusFound, redirectURL)
}

// CancelVideoTask POST /v1/videos/:request_id/cancel 与 DELETE /v1/videos/:request_id
func (h *MediaGatewayHandler) CancelVideoTask(c *gin.Context) {
	userID, _, _, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	taskID := resolveMediaTaskIDParam(c)
	res, err := h.mediaService.CancelTask(c.Request.Context(), userID, taskID)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, service.ToPublicVideoTaskView(res))
}

// ==================== 统一标准下游图片端点（/v1/images/*） ====================

// ListImageModels GET /v1/images/models
func (h *MediaGatewayHandler) ListImageModels(c *gin.Context) {
	_, _, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	apiKey, _ := middleware2.GetAPIKeyFromContext(c)
	ctx := service.WithBillingLedgerContext(c.Request.Context(), ledger)
	models, err := h.mediaService.ListImageModelsForAPIKey(ctx, apiKey)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, service.PublicImageModelsListResponse{
		Object: "list",
		Data:   models,
	})
}

// ImageQuote POST /v1/images/quote
func (h *MediaGatewayHandler) ImageQuote(c *gin.Context) {
	_, _, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	var req service.MediaQuoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeGatewayErr(c, infraerrors.BadRequest("INVALID_REQUEST", err.Error()))
		return
	}
	if strings.TrimSpace(req.Modality) == "" {
		req.Modality = service.MediaModalityImage
	}
	ctx := withMediaGatewayRequestContext(c, ledger)
	res, err := h.mediaService.Quote(ctx, req)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// CreateImageTask POST /v1/images/tasks 及命中统一图片模型时的 /v1/images/{generations,edits,generations/async,edits/async}
func (h *MediaGatewayHandler) CreateImageTask(c *gin.Context) {
	userID, apiKeyID, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	var rawReq service.UnifiedImageRequest
	if err := c.ShouldBindJSON(&rawReq); err != nil {
		writeGatewayErr(c, infraerrors.BadRequest("INVALID_REQUEST", err.Error()))
		return
	}
	req := rawReq.ToCreateMediaTaskRequest()
	if decision := h.checkSecurityAudit(c, req.Model, collectMediaAuditText(req)); decision != nil && !decision.AllowNextStage {
		writeGatewayErr(c, infraerrors.Forbidden("PROMPT_BLOCKED", "request blocked by content moderation policy"))
		return
	}
	idemKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	ctx := withMediaGatewayRequestContext(c, ledger)
	res, err := h.mediaService.CreateTask(ctx, userID, apiKeyID, ledger, idemKey, req)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusAccepted, res)
}

// ListImageTasks GET /v1/images/tasks
func (h *MediaGatewayHandler) ListImageTasks(c *gin.Context) {
	userID, _, _, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	clientTaskID := strings.TrimSpace(c.Query("client_task_id"))
	res, err := h.mediaService.ListTasksByModality(c.Request.Context(), userID, service.MediaModalityImage, clientTaskID, page, pageSize)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	views := make([]service.PublicVideoTaskView, 0, len(res.Items))
	for i := range res.Items {
		if v := service.ToPublicMediaTaskView(&res.Items[i]); v != nil {
			views = append(views, *v)
		}
	}
	c.JSON(http.StatusOK, service.PublicVideoTaskListResponse{
		Object:   "list",
		Data:     views,
		Items:    views,
		Total:    res.Total,
		Page:     res.Page,
		PageSize: res.PageSize,
	})
}

// GetImageTask GET /v1/images/tasks/:task_id
func (h *MediaGatewayHandler) GetImageTask(c *gin.Context) {
	h.GetVideoTask(c)
}

// GetImageContent GET /v1/images/:task_id/content 与 GET /v1/images/tasks/:task_id/content（302 跳转 OSS 下行加速 URL，支持 ?index=N 定位多图/图层）
func (h *MediaGatewayHandler) GetImageContent(c *gin.Context) {
	userID, _, _, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	index := 0
	if rawIdx := strings.TrimSpace(c.Query("index")); rawIdx != "" {
		parsed, err := strconv.Atoi(rawIdx)
		if err != nil || parsed < 0 {
			writeGatewayErr(c, infraerrors.BadRequest("INVALID_OUTPUT_INDEX", "index must be a non-negative integer"))
			return
		}
		index = parsed
	}
	taskID := resolveMediaTaskIDParam(c)
	redirectURL, err := h.mediaService.GetMediaContentRedirectURL(c.Request.Context(), userID, taskID, index)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.Redirect(http.StatusFound, redirectURL)
}

// CancelImageTask POST /v1/images/tasks/:task_id/cancel 与 DELETE /v1/images/tasks/:task_id
func (h *MediaGatewayHandler) CancelImageTask(c *gin.Context) {
	h.CancelVideoTask(c)
}

// ==================== 统一标准下游音频端点（/v1/audio/*） ====================

// ListAudioModels GET /v1/audio/models
func (h *MediaGatewayHandler) ListAudioModels(c *gin.Context) {
	_, _, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	apiKey, _ := middleware2.GetAPIKeyFromContext(c)
	ctx := service.WithBillingLedgerContext(c.Request.Context(), ledger)
	models, err := h.mediaService.ListAudioModelsForAPIKey(ctx, apiKey)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, service.PublicAudioModelsListResponse{
		Object: "list",
		Data:   models,
	})
}

// AudioQuote POST /v1/audio/quote
func (h *MediaGatewayHandler) AudioQuote(c *gin.Context) {
	_, _, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	var req service.MediaQuoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeGatewayErr(c, infraerrors.BadRequest("INVALID_REQUEST", err.Error()))
		return
	}
	if strings.TrimSpace(req.Modality) == "" {
		req.Modality = service.MediaModalityAudio
	}
	ctx := withMediaGatewayRequestContext(c, ledger)
	res, err := h.mediaService.Quote(ctx, req)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// CreateAudioTask POST /v1/audio/generations（统一标准音频生成与多模态配音入口）
func (h *MediaGatewayHandler) CreateAudioTask(c *gin.Context) {
	userID, apiKeyID, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	var rawReq service.UnifiedAudioRequest
	if err := c.ShouldBindJSON(&rawReq); err != nil {
		writeGatewayErr(c, infraerrors.BadRequest("INVALID_REQUEST", err.Error()))
		return
	}
	req := rawReq.ToCreateMediaTaskRequest()
	if decision := h.checkSecurityAudit(c, req.Model, collectMediaAuditText(req)); decision != nil && !decision.AllowNextStage {
		writeGatewayErr(c, infraerrors.Forbidden("PROMPT_BLOCKED", "request blocked by content moderation policy"))
		return
	}
	idemKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	ctx := withMediaGatewayRequestContext(c, ledger)
	res, err := h.mediaService.CreateTask(ctx, userID, apiKeyID, ledger, idemKey, req)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusAccepted, res)
}

// ListAudioTasks GET /v1/audio/tasks
func (h *MediaGatewayHandler) ListAudioTasks(c *gin.Context) {
	userID, _, _, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	clientTaskID := strings.TrimSpace(c.Query("client_task_id"))
	res, err := h.mediaService.ListTasksByModality(c.Request.Context(), userID, service.MediaModalityAudio, clientTaskID, page, pageSize)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	views := make([]service.PublicVideoTaskView, 0, len(res.Items))
	for i := range res.Items {
		if v := service.ToPublicMediaTaskView(&res.Items[i]); v != nil {
			views = append(views, *v)
		}
	}
	c.JSON(http.StatusOK, service.PublicVideoTaskListResponse{
		Object:   "list",
		Data:     views,
		Items:    views,
		Total:    res.Total,
		Page:     res.Page,
		PageSize: res.PageSize,
	})
}

// GetAudioTask GET /v1/audio/tasks/:task_id
func (h *MediaGatewayHandler) GetAudioTask(c *gin.Context) {
	h.GetTask(c)
}

// GetAudioContent GET /v1/audio/tasks/:task_id/content（302 跳转 OSS 下行加速 URL）
func (h *MediaGatewayHandler) GetAudioContent(c *gin.Context) {
	h.GetImageContent(c)
}

// CancelAudioTask POST /v1/audio/tasks/:task_id/cancel 与 DELETE /v1/audio/tasks/:task_id
func (h *MediaGatewayHandler) CancelAudioTask(c *gin.Context) {
	h.CancelTask(c)
}

// ListTasks GET /v1/media/tasks
func (h *MediaGatewayHandler) ListTasks(c *gin.Context) {
	userID, _, _, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	clientTaskID := strings.TrimSpace(c.Query("client_task_id"))
	modality := strings.TrimSpace(c.Query("modality"))
	res, err := h.mediaService.ListTasksByModality(c.Request.Context(), userID, modality, clientTaskID, page, pageSize)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	views := make([]service.PublicVideoTaskView, 0, len(res.Items))
	for i := range res.Items {
		if v := service.ToPublicMediaTaskView(&res.Items[i]); v != nil {
			views = append(views, *v)
		}
	}
	c.JSON(http.StatusOK, service.PublicVideoTaskListResponse{
		Items:    views,
		Total:    res.Total,
		Page:     res.Page,
		PageSize: res.PageSize,
	})
}

// GetTask GET /v1/media/tasks/:task_id
func (h *MediaGatewayHandler) GetTask(c *gin.Context) {
	userID, _, _, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	taskID := resolveMediaTaskIDParam(c)
	res, err := h.mediaService.GetTask(c.Request.Context(), userID, taskID)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, service.ToPublicMediaTaskView(res))
}

// CancelTask POST /v1/media/tasks/:task_id/cancel
func (h *MediaGatewayHandler) CancelTask(c *gin.Context) {
	userID, _, _, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	taskID := resolveMediaTaskIDParam(c)
	res, err := h.mediaService.CancelTask(c.Request.Context(), userID, taskID)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, service.ToPublicMediaTaskView(res))
}

// SynthesizeSpeech POST /v1/audio/speech
func (h *MediaGatewayHandler) SynthesizeSpeech(c *gin.Context) {
	userID, apiKeyID, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	var req service.AudioSpeechRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeGatewayErr(c, infraerrors.BadRequest("INVALID_REQUEST", err.Error()))
		return
	}
	if decision := h.checkSecurityAudit(c, req.Model, req.Input); decision != nil && !decision.AllowNextStage {
		writeGatewayErr(c, infraerrors.Forbidden("PROMPT_BLOCKED", "request blocked by content moderation policy"))
		return
	}
	res, err := h.mediaService.SynthesizeSpeech(c.Request.Context(), userID, apiKeyID, ledger, req)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// TranscribeAudio POST /v1/audio/transcriptions
func (h *MediaGatewayHandler) TranscribeAudio(c *gin.Context) {
	userID, apiKeyID, ledger, ok := resolveGatewayIdentity(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "Invalid authentication"}})
		return
	}
	var req service.AudioTranscriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeGatewayErr(c, infraerrors.BadRequest("INVALID_REQUEST", err.Error()))
		return
	}
	res, err := h.mediaService.TranscribeAudio(c.Request.Context(), userID, apiKeyID, ledger, req)
	if err != nil {
		writeGatewayErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
