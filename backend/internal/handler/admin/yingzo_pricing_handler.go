package admin

import (
	"encoding/json"
	"io"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// YingzoPricingHandler 处理管理端 WauleFlow 多等级（yingzo / vip / svip）人民币价格配置与用户等级切换。
type YingzoPricingHandler struct {
	pricingSvc           *service.YingzoPricingService
	authCacheInvalidator service.APIKeyAuthCacheInvalidator
}

func NewYingzoPricingHandler(
	pricingSvc *service.YingzoPricingService,
	authCacheInvalidator service.APIKeyAuthCacheInvalidator,
) *YingzoPricingHandler {
	return &YingzoPricingHandler{
		pricingSvc:           pricingSvc,
		authCacheInvalidator: authCacheInvalidator,
	}
}

// GetConfig GET /api/v1/admin/yingzo-pricing
func (h *YingzoPricingHandler) GetConfig(c *gin.Context) {
	if h == nil || h.pricingSvc == nil {
		response.BadRequest(c, "Yingzo pricing service unavailable")
		return
	}
	res, err := h.pricingSvc.GetAdminCatalogAndConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// UpdateConfig PUT /api/v1/admin/yingzo-pricing
func (h *YingzoPricingHandler) UpdateConfig(c *gin.Context) {
	if h == nil || h.pricingSvc == nil {
		response.BadRequest(c, "Yingzo pricing service unavailable")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 4<<20))
	if err != nil {
		response.BadRequest(c, "Failed to read request body: "+err.Error())
		return
	}
	var wrapper struct {
		Config *service.YingzoPricingConfig `json:"config"`
	}
	var cfg service.YingzoPricingConfig
	if err := json.Unmarshal(raw, &wrapper); err == nil && wrapper.Config != nil {
		cfg = *wrapper.Config
	} else if err := json.Unmarshal(raw, &cfg); err != nil {
		response.BadRequest(c, "Invalid pricing config: "+err.Error())
		return
	}

	updated, err := h.pricingSvc.UpdateConfig(c.Request.Context(), cfg)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if h.authCacheInvalidator != nil {
		for _, gid := range h.pricingSvc.ListClientLLMGroupIDs(c.Request.Context()) {
			h.authCacheInvalidator.InvalidateAuthCacheByGroupID(c.Request.Context(), gid)
		}
	}
	response.Success(c, updated)
}

// SetUserTierRequest 对应 PUT /api/v1/admin/yingzo-pricing/users/:id/tier 请求体。
type SetUserTierRequest struct {
	Tier string `json:"tier" binding:"required"`
}

// SetUserTier PUT /api/v1/admin/yingzo-pricing/users/:id/tier
func (h *YingzoPricingHandler) SetUserTier(c *gin.Context) {
	if h == nil || h.pricingSvc == nil {
		response.BadRequest(c, "Yingzo pricing service unavailable")
		return
	}
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || userID <= 0 {
		response.BadRequest(c, "Invalid user ID")
		return
	}
	var req SetUserTierRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	tier, err := h.pricingSvc.SetUserTier(c.Request.Context(), userID, req.Tier)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if h.authCacheInvalidator != nil {
		h.authCacheInvalidator.InvalidateAuthCacheByUserID(c.Request.Context(), userID)
	}
	response.Success(c, gin.H{
		"user_id": userID,
		"tier":    tier,
	})
}
