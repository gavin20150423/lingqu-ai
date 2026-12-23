package service

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func (s *ChannelService) pilotPurchaseContext(ctx context.Context, groupID int64, platform, model string, accounts []Account) context.Context {
	// Use the *same* frozen instant as usage reporting, even after queueing
	// or retrying across a peak boundary. Non-token endpoints have no marker.
	at := RequestPricingAtFromContext(ctx)
	if s == nil || at.IsZero() {
		return ctx
	}
	if _, suppressed := ctx.Value(openAIProfitControlSuppressCtxKey{}).(struct{}); suppressed {
		return ctx
	}
	if group := gatewayTokenRequestBillingGroupFromContext(ctx); group != nil && group.ID != groupID {
		return ctx
	}
	// Only build the account index when the selected strategy needs it.
	load := sync.OnceValue(func() core.PurchaseLookup {
		return s.PilotPurchaseLookup(ctx, groupID, platform, model, accounts, at)
	})
	return core.WithPurchaseLookup(ctx, func(g, p, m, id string) (core.TokenPurchase, bool) {
		if lookup := load(); lookup != nil {
			return lookup(g, p, m, id)
		}
		return core.TokenPurchase{}, false
	})
}

// PilotPurchaseLookup only reads the same applied custom rules as account
// cost reporting. Never use customer prices, feed suggestions or pending
// reviews. A cold/expired cache must not put database IO on dispatch.
func (s *ChannelService) PilotPurchaseLookup(ctx context.Context, groupID int64, platform, model string, accounts []Account, at time.Time) core.PurchaseLookup {
	if s == nil || groupID <= 0 || len(accounts) < 2 || at.IsZero() || model == "" ||
		platform == "" || platform == PlatformComposite || platform == PlatformAntigravity ||
		len(CompositeCandidatePlatformsFromContext(ctx)) != 0 || isOpenAIImageGenerationModel(model) || isImageGenerationModel(model) {
		return nil
	}
	cache := s.cachedPriceSnapshot(ctx)
	if cache == nil || cache.groupPlatform[groupID] != platform ||
		channelLookupPlatform(ctx, cache.groupPlatform[groupID]) != platform {
		return nil
	}
	ch := cache.channelByGroupID[groupID]
	if ch == nil || !ch.IsActive() || len(ch.AccountStatsPricingRules) == 0 ||
		lookupMappingAcrossPlatforms(cache, groupID, platform, strings.ToLower(model)) != "" {
		return nil
	}
	if forward, ok := openAIForwardModelFromContext(ctx); ok && (forward.model != model || forward.useCompactModelMapping) {
		return nil
	}

	group := strconv.FormatInt(groupID, 10)
	byID := make(map[string]*Account, len(accounts))
	for i := range accounts {
		byID[strconv.FormatInt(accounts[i].ID, 10)] = &accounts[i]
	}
	return func(g, p, m, accountID string) (core.TokenPurchase, bool) {
		account := byID[accountID]
		if g != group || p != platform || m != model || account == nil || account.Platform != platform ||
			!account.matchesSchedulingGroup(&groupID) || account.ParentAccountID != nil ||
			(account.RateMultiplier != nil && *account.RateMultiplier <= 0) {
			return core.TokenPurchase{}, false
		}
		// Mapping caches on the scheduler snapshot are shared. Resolve on a copy.
		a := *account
		var upstream string
		if domain.UsesOpenAIGateway(platform) {
			upstream = resolveOpenAIAccountUpstreamModelForRequest(&a, model, false)
		} else {
			upstream = resolveAccountUpstreamModel(&a, model)
		}
		if upstream == "" || strings.Contains(upstream, "*") || isOpenAIImageGenerationModel(upstream) || isImageGenerationModel(upstream) {
			return core.TokenPurchase{}, false
		}
		price := findAccountStatsPricing(ch, a.ID, groupID, platform, upstream)
		if price == nil || price.Platform != platform || !slices.ContainsFunc(price.Models, func(m string) bool {
			return normalizeChannelPricingModelName(m) == normalizeChannelPricingModelName(upstream)
		}) {
			return core.TokenPurchase{}, false
		}
		return pilotTokenPurchase(price, a.BillingRateMultiplier(), at)
	}
}

func pilotTokenPurchase(p *ChannelModelPricing, multiplier float64, at time.Time) (core.TokenPurchase, bool) {
	if (p.BillingMode != "" && p.BillingMode != BillingModeToken) || p.InputPrice == nil || p.OutputPrice == nil ||
		len(p.Intervals) != 0 || len(p.ReasoningEffortMultipliers) != 0 ||
		p.FastMultiplier != nil || p.FlexMultiplier != nil || p.UltrafastMultiplier != nil ||
		p.PerRequestPrice != nil || p.ImageInputPrice != nil || p.ImageOutputPrice != nil || validateChannelTimePricing(p.TimePricing) != nil {
		return core.TokenPurchase{}, false
	}
	multiplier *= p.TimePricing.MultiplierAt(at)
	scale := func(value *float64) *float64 {
		if value == nil {
			return nil
		}
		v := *value * multiplier
		return &v
	}
	return core.TokenPurchase{
		Input: *p.InputPrice * multiplier, Output: *p.OutputPrice * multiplier,
		CacheRead: scale(p.CacheReadPrice), CacheWrite: scale(p.CacheWritePrice),
		CacheWrite1h: scale(p.CacheWrite1hPrice), CacheWrite12h: scale(p.CacheWrite12hPrice),
	}, true
}
