package service

import (
	"context"
	"math"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
)

// ChatBasePrice is the standard, short-context token price before the key's
// effective multiplier. Never include provider costs or account mappings.
type ChatBasePrice struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
}

// ChatBasePrices only quotes models already authorized for the supplied group.
// A channel may have time windows, aliases or private prices. Those groups
// use their published price cards instead of the gateway's default rate.
func (s *GatewayService) ChatBasePrices(ctx context.Context, group *Group, models []string) map[string]ChatBasePrice {
	if s == nil || s.billingService == nil || s.channelService == nil || !IsGroupContextValid(group) || !group.IsActive() || len(models) == 0 {
		return nil
	}
	// Composite routes and forced service tiers cannot be quoted as standard requests.
	if group.Platform == PlatformComposite || group.ForceOpenAIUltrafast || (group.ForceOpenAIFast && !group.FreeOpenAIFast) {
		return nil
	}
	channel, err := s.channelService.GetChannelForGroup(ctx, group.ID)
	if err != nil || channel != nil {
		return nil
	}
	return s.billingService.chatTokenPrices(group, models)
}

func (s *BillingService) chatTokenPrices(group *Group, models []string) map[string]ChatBasePrice {
	now := timezone.Now()
	prices := make(map[string]ChatBasePrice, len(models))
	for _, model := range models {
		// Group cards take precedence even without a channel. Use the billing
		// resolver's exact, wildcard and tagged-name matching rules.
		if matchGroupModelPricing(group, model) != nil {
			continue
		}
		p, err := s.getModelPricingAtOnce(model, now, true)
		if err != nil || p == nil {
			continue
		}
		input, output := p.InputPricePerToken, p.OutputPricePerToken
		if input < 0 || output < 0 || input+output == 0 || math.IsNaN(input+output) || math.IsInf(input+output, 0) {
			continue
		}
		prices[model] = ChatBasePrice{Input: input, Output: output}
	}
	return prices
}
