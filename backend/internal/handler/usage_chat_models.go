package handler

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const chatModelLimit = 100

type chatModelKeyAccess interface {
	GetByID(context.Context, int64) (*service.APIKey, error)
	GetAvailableGroups(context.Context, int64) ([]service.Group, error)
}

func authorizedChatGroup(ctx context.Context, keys chatModelKeyAccess, userID, keyID int64) (*service.Group, error) {
	key, err := keys.GetByID(ctx, keyID)
	if errors.Is(err, service.ErrAPIKeyNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if key == nil || key.ID != keyID || key.UserID != userID || !key.IsActive() || key.IsExpired() || key.IsQuotaExhausted() ||
		key.GroupID == nil || *key.GroupID <= 0 {
		return nil, nil
	}
	// Recheck current entitlements, including subscriptions, even for a cached result.
	groups, err := keys.GetAvailableGroups(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range groups {
		if groups[i].ID == *key.GroupID && groups[i].IsActive() {
			return &groups[i], nil
		}
	}
	return nil, nil
}

func chatModelFilter(raw []string) (map[string]bool, bool) {
	if len(raw) > chatModelLimit {
		return nil, false
	}
	filter := make(map[string]bool, len(raw))
	for _, model := range raw {
		model = strings.TrimSpace(model)
		if model == "" || len(model) > 256 || !utf8.ValidString(model) || strings.IndexFunc(model, unicode.IsControl) >= 0 {
			return nil, false
		}
		filter[model] = true
	}
	return filter, true
}

// Only query exact public model IDs. Never enumerate historical models, expand
// wildcards from user input, or send a discovery request to an upstream account.
func chatModelSelection(catalog []string, filter map[string]bool) []string {
	seen := make(map[string]bool)
	models := make([]string, 0, len(catalog))
	for _, model := range catalog {
		model = strings.TrimSpace(model)
		if model == "" || strings.ContainsAny(model, "*\x00") || seen[model] || (len(filter) > 0 && !filter[model]) {
			continue
		}
		seen[model] = true
		models = append(models, model)
	}
	sort.Strings(models)
	if len(models) > chatModelLimit {
		return models[:chatModelLimit]
	}
	return models
}

func (h *GatewayHandler) chatModelCatalog(ctx context.Context, group *service.Group) []string {
	platform := group.Platform
	var models []string
	if platform == service.PlatformComposite {
		models = h.compositeAvailableModels(ctx, &group.ID, "", false)
	} else {
		models = h.gatewayService.GetAvailableModels(ctx, &group.ID, platform)
	}
	if group.ModelAllowlistEnabled() || len(models) == 0 {
		models = modelListingSource(platform, models, defaultModelIDsForPlatform(platform))
	}
	if platform == service.PlatformAnthropic {
		models = h.gatewayService.ExpandAnthropicLongContextModels(ctx, group, models)
	}
	return group.ModelAllowlist.FilterForListing(models)
}

// ChatModels returns group-wide aggregates without request counts or identities.
func (h *UsageHandler) ChatModels(gateway *GatewayHandler) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		subject, ok := middleware2.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			response.Unauthorized(c, "Authentication required")
			return
		}
		keyID, err := strconv.ParseInt(c.Query("api_key_id"), 10, 64)
		if err != nil || keyID <= 0 || len(c.QueryArray("api_key_id")) != 1 {
			response.BadRequest(c, "Invalid api_key_id")
			return
		}
		filter, ok := chatModelFilter(c.QueryArray("model"))
		if !ok {
			response.BadRequest(c, "Invalid model filter")
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		group, err := authorizedChatGroup(ctx, h.apiKeyService, subject.UserID, keyID)
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "Cannot verify API key access")
			return
		}
		if group == nil {
			response.Forbidden(c, "API key or group unavailable")
			return
		}
		if gateway == nil || gateway.gatewayService == nil || h.usageService == nil {
			response.Error(c, http.StatusServiceUnavailable, "Model statistics unavailable")
			return
		}

		models := chatModelSelection(gateway.chatModelCatalog(ctx, group), filter)
		errorsEnabled := h.opsService != nil && h.opsService.IsMonitoringEnabled(ctx)
		metrics, err := h.usageService.ChatModelMetrics(ctx, group.ID, models, errorsEnabled)
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "Model statistics unavailable")
			return
		}
		prices := gateway.gatewayService.ChatBasePrices(ctx, group, models)
		if prices == nil {
			prices = map[string]service.ChatBasePrice{}
		}
		response.Success(c, gin.H{
			"group_id":       group.ID,
			"window_hours":   service.ChatModelWindowHours,
			"errors_enabled": errorsEnabled,
			"models":         metrics,
			"prices":         prices,
		})
	}
}
