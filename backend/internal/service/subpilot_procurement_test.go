package service

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func TestPilotPurchaseDispatchAtFrozenRequestTime(t *testing.T) {
	peak := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	a, b := 4e-6, 3e-6
	base := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"text"}, InputPrice: &b, OutputPrice: &b}
	timed := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"text"}, InputPrice: &a, OutputPrice: &a,
		TimePricing: &ChannelTimePricing{Timezone: "UTC", Periods: []ChannelTimePricingPeriod{{StartTime: "00:00", EndTime: "08:00", Multiplier: .5}}}}
	ch := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{7}, AccountStatsPricingRules: []AccountStatsPricingRule{
		{AccountIDs: []int64{1}, Pricing: []ChannelModelPricing{timed}},
		{GroupIDs: []int64{7}, Pricing: []ChannelModelPricing{base}},
	}}
	s := &ChannelService{}
	s.cache.Store(populateChannelCache([]Channel{ch}, map[int64]string{7: PlatformOpenAI}))
	accounts := []Account{
		{ID: 1, GroupIDs: []int64{7}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
		{ID: 2, GroupIDs: []int64{7}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
	}
	req := core.SelectRequest{GroupID: "7", Platform: PlatformOpenAI, Model: "text", Policy: core.SelectPolicy{DispatchStrategy: core.DispatchStrategyCostFirst}}
	for _, id := range []string{"1", "2"} {
		req.Candidates = append(req.Candidates, core.ChannelCandidate{AccountID: id, Platform: PlatformOpenAI, GroupIDs: []string{"7"}, Enabled: true,
			HealthStatus: core.HealthHealthy, MaxConcurrency: 5, Metrics5m: core.WindowMetrics{Requests: 50, Successes: 50}})
	}
	for at, want := range map[time.Time]string{peak.Add(-time.Second): "1", peak: "2"} {
		ctx, _ := WithGatewayTokenRequestPricingAt(context.Background(), at)
		dispatchCtx := s.pilotPurchaseContext(ctx, 7, PlatformOpenAI, "text", accounts)
		req.PurchaseLookup = core.PurchaseLookupFromContext(dispatchCtx)
		got := core.SelectChannel(req)
		if got.AccountID != want || len(got.Details.Purchases) != 2 {
			t.Fatalf("at %v expected %s, got %+v", at, want, got)
		}
		req.PurchaseLookup = s.PilotPurchaseLookup(context.Background(), 7, PlatformOpenAI, "text", accounts, at)
		if preview := core.SelectChannel(req); preview.AccountID != got.AccountID {
			t.Fatalf("admin preview differs from dispatch at %v", at)
		}
		if lookup := core.PurchaseLookupFromContext(s.pilotPurchaseContext(WithOpenAIProfitControlSuppressed(ctx), 7, PlatformOpenAI, "text", accounts)); lookup != nil {
			t.Fatal("suppressed media request received a text lookup")
		}
	}
}

func TestPilotPurchaseEffectiveRuleAtBoundary(t *testing.T) {
	ctx := context.Background()
	input, output, cacheRead, factor := 4e-6, 8e-6, 2e-6, .8
	rule := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"upstream-text"},
		BillingMode: BillingModeToken, InputPrice: &input, OutputPrice: &output, CacheReadPrice: &cacheRead,
		TimePricing: &ChannelTimePricing{Timezone: "UTC", Periods: []ChannelTimePricingPeriod{{StartTime: "00:00", EndTime: "08:00", Multiplier: .5}}}}
	ch := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{7}, AccountStatsPricingRules: []AccountStatsPricingRule{
		{AccountIDs: []int64{1}, Pricing: []ChannelModelPricing{rule}},
	}}
	s := &ChannelService{}
	s.cache.Store(populateChannelCache([]Channel{ch}, map[int64]string{7: PlatformOpenAI}))
	accounts := []Account{
		{ID: 1, GroupIDs: []int64{7}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, RateMultiplier: &factor,
			Credentials: map[string]any{"model_mapping": map[string]any{"text": "upstream-text"}}},
		{ID: 2, GroupIDs: []int64{7}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
	}
	peak := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	for at, multiplier := range map[time.Time]float64{peak: .8, peak.Add(-time.Second): .4} {
		lookup := s.PilotPurchaseLookup(ctx, 7, PlatformOpenAI, "text", accounts, at)
		if lookup == nil {
			t.Fatal("missing applied purchase rules")
		}
		q, ok := lookup("7", PlatformOpenAI, "text", "1")
		if !ok || q.Input != input*multiplier || q.Output != output*multiplier || q.CacheRead == nil || *q.CacheRead != cacheRead*multiplier {
			t.Fatalf("invalid time-adjusted prices: %+v", q)
		}
		cost := tryCustomRules(&ch, 1, 7, PlatformOpenAI, "upstream-text", UsageTokens{InputTokens: 2, OutputTokens: 3, CacheReadTokens: 4}, 1, at, "")
		if cost == nil || math.Abs(*cost*factor-(2*q.Input+3*q.Output+4*(*q.CacheRead))) > 1e-15 {
			t.Fatalf("dispatch and cost reporting differ: %+v", q)
		}
		for _, args := range [][4]string{{"7", PlatformOpenAI, "text", "2"}, {"9", PlatformOpenAI, "text", "1"}, {"7", PlatformOpenAI, "other", "1"}, {"7", PlatformGemini, "text", "1"}} {
			if _, ok := lookup(args[0], args[1], args[2], args[3]); ok {
				t.Fatalf("price escaped scope: %v", args)
			}
		}
	}
	if input != 4e-6 || output != 8e-6 || factor != .8 || accounts[0].modelMappingCacheReady {
		t.Fatal("lookup modified the host rules or accounts")
	}
}

func TestPilotPurchaseRejectsUncertainQuotes(t *testing.T) {
	value := 1e-6
	p := ChannelModelPricing{InputPrice: &value, OutputPrice: &value, Platform: PlatformOpenAI, Models: []string{"text"}}
	ctx := context.Background()
	accounts := []Account{{ID: 1, GroupIDs: []int64{7}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, {ID: 2}}
	for name, change := range map[string]func(*ChannelModelPricing){
		"per request":      func(p *ChannelModelPricing) { p.BillingMode = BillingModePerRequest },
		"unknown platform": func(p *ChannelModelPricing) { p.Platform = "" },
		"wildcard":         func(p *ChannelModelPricing) { p.Models = []string{"te*"} },
		"tiered":           func(p *ChannelModelPricing) { p.Intervals = []PricingInterval{{}} },
		"effort":           func(p *ChannelModelPricing) { p.ReasoningEffortMultipliers = map[string]float64{"high": 2} },
		"invalid time": func(p *ChannelModelPricing) {
			p.TimePricing = &ChannelTimePricing{Timezone: "UTC", Periods: []ChannelTimePricingPeriod{{}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			q := p
			change(&q)
			ch := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{7}, ModelPricing: []ChannelModelPricing{p},
				AccountStatsPricingRules: []AccountStatsPricingRule{{GroupIDs: []int64{7}, Pricing: []ChannelModelPricing{q}}}}
			s := &ChannelService{}
			s.cache.Store(populateChannelCache([]Channel{ch}, map[int64]string{7: PlatformOpenAI}))
			if lookup := s.PilotPurchaseLookup(ctx, 7, PlatformOpenAI, "text", accounts, time.Now()); lookup != nil {
				if _, ok := lookup("7", PlatformOpenAI, "text", "1"); ok {
					t.Fatal("ambiguous purchase rule admitted or customer price used")
				}
			}
		})
	}
}
