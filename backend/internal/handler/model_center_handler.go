package handler

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// The account catalog deliberately uses the key-binding authorization policy,
// including subscription expiry. Never filter the public storefront instead.
func (h *ModelPlazaHandler) centerAccess(c *gin.Context, gateway *GatewayHandler, ctx context.Context) (int64, []service.Group, bool) {
	c.Header("Cache-Control", "private, no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Authentication required")
		return 0, nil, false
	}
	if h == nil || h.apiKeyService == nil || h.plazaService == nil || gateway == nil || gateway.gatewayService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Model catalog unavailable")
		return 0, nil, false
	}
	groups, err := h.apiKeyService.GetAvailableGroups(ctx, subject.UserID)
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, "Cannot verify group access")
		return 0, nil, false
	}
	return subject.UserID, groups, true
}

func centerVideoService(video *XiaoVideoHandler) *service.XiaoVideoService {
	if video == nil {
		return nil
	}
	return video.service
}

func (h *ModelPlazaHandler) Center(gateway *GatewayHandler, video *XiaoVideoHandler) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		userID, groups, ok := h.centerAccess(c, gateway, ctx)
		if !ok {
			return
		}
		rates, err := h.apiKeyService.GetUserGroupRates(ctx, userID)
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "Cannot verify group rates")
			return
		}
		catalog, err := h.plazaService.CenterGroups(ctx, groups, gateway.gatewayService, defaultModelIDsForPlatform, centerVideoService(video))
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "Model catalog unavailable")
			return
		}
		response.Success(c, modelPlazaResponse{
			Groups: toLocalizedModelPlazaGroups(catalog, rates, c.GetHeader("Accept-Language")),
		})
	}
}

func (h *ModelPlazaHandler) CenterMetrics(gateway *GatewayHandler, usage *UsageHandler, video *XiaoVideoHandler) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		_, groups, ok := h.centerAccess(c, gateway, ctx)
		if !ok {
			return
		}
		groupID, err := strconv.ParseInt(c.Query("group_id"), 10, 64)
		filter, valid := chatModelFilter(c.QueryArray("model"))
		if err != nil || groupID <= 0 || len(c.QueryArray("group_id")) != 1 || !valid || len(filter) == 0 {
			response.BadRequest(c, "Invalid group or model filter")
			return
		}
		var group *service.Group
		for i := range groups {
			if groups[i].ID == groupID && groups[i].IsActive() {
				group = &groups[i]
				break
			}
		}
		if group == nil {
			response.Forbidden(c, "Group unavailable")
			return
		}
		catalog, err := gateway.gatewayService.CenterModelIDs(ctx, group, defaultModelIDsForPlatform, centerVideoService(video))
		if err != nil || usage == nil || usage.usageService == nil {
			response.Error(c, http.StatusServiceUnavailable, "Model statistics unavailable")
			return
		}
		models := chatModelSelection(catalog, filter)
		if len(models) != len(filter) {
			response.Forbidden(c, "Model unavailable")
			return
		}
		enabled := usage.opsService != nil && usage.opsService.IsMonitoringEnabled(ctx)
		metrics, err := usage.usageService.ChatModelMetrics(ctx, groupID, models, enabled)
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "Model statistics unavailable")
			return
		}
		response.Success(c, gin.H{
			"group_id":       groupID,
			"window_hours":   service.ChatModelWindowHours,
			"errors_enabled": enabled,
			"models":         metrics,
		})
	}
}
