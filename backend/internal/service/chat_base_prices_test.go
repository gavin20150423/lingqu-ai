package service

import (
	"context"
	"testing"
	"time"
)

func TestChatBasePrices(t *testing.T) {
	ctx := context.Background()
	group := &Group{ID: 1, Status: StatusActive, Platform: PlatformOpenAI, Hydrated: true, RateMultiplier: 3}
	models := []string{"gpt-6.2-sol", "gpt-6.3-astra", "unpriced-local-model"}
	s := &GatewayService{billingService: NewBillingService(nil, nil)}
	if got := s.ChatBasePrices(ctx, group, models); got != nil {
		t.Fatal("must not show a default price when channel resolution is unavailable")
	}
	s.channelService = &ChannelService{}
	s.channelService.cache.Store(&channelCache{
		loadedAt: time.Now(),
		channelByGroupID: map[int64]*Channel{
			2: {ID: 8, Status: StatusActive, ModelMapping: map[string]map[string]string{PlatformOpenAI: {"gpt-6.2-sol": "private-model"}}},
		},
	})
	prices := s.ChatBasePrices(ctx, group, models)
	if p := prices["gpt-6.2-sol"]; p.Input != 2e-6 || p.Output != 10e-6 {
		t.Fatalf("unexpected standard price before applying the key multiplier: %+v", p)
	}
	if _, ok := prices["unpriced-local-model"]; ok {
		t.Fatal("unexpected price for an unknown model")
	}
	for _, pattern := range []string{"GPT-6.2-SOL", "gpt-6.2-*"} {
		group.ModelPricing = []ChannelModelPricing{{Models: []string{pattern}, BillingMode: BillingModePerRequest}}
		prices = s.ChatBasePrices(ctx, group, models)
		if _, ok := prices["gpt-6.2-sol"]; ok || len(prices) != 1 || prices["gpt-6.3-astra"].Input != 8e-6 {
			t.Fatalf("group override %q must suppress only the matching price: %+v", pattern, prices)
		}
	}
	group.ModelPricing = nil
	group.ID = 2
	if got := s.ChatBasePrices(ctx, group, models); got != nil {
		t.Fatal("a channel mapping must not fall back to a default price")
	}
}
