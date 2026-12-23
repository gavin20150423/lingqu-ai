//go:build unit

package service

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func standardPricePlan() ModelPricePlan {
	return ModelPricePlan{
		Platform: PlatformOpenAI, Model: "shared-model", Upstream: "actual-model",
		Sale: 1.5, Purchase: 0.8,
		Base: ChannelModelPricing{
			BillingMode: BillingModeToken, InputPrice: testPtrFloat64(1e-6), OutputPrice: testPtrFloat64(2e-6),
			CacheReadPrice: testPtrFloat64(0), CacheWritePrice: testPtrFloat64(1.25e-6),
			CacheWrite1hPrice: testPtrFloat64(2e-6), CacheWrite12hPrice: testPtrFloat64(4e-6),
			TimePricing: validTimePricingForTest(),
		},
	}
}

func TestApplyModelPricePlansSplitAndRepeat(t *testing.T) {
	channel := &Channel{
		ID: 16, GroupIDs: []int64{10, 20}, RestrictModels: true,
		ModelMapping: map[string]map[string]string{PlatformOpenAI: {"shared-model": "actual-model"}},
		ModelPricing: []ChannelModelPricing{
			{
				ID: 4, Platform: PlatformOpenAI, Models: []string{"shared-model", "other"},
				InputPrice: testPtrFloat64(5e-6), FastMultiplier: testPtrFloat64(1.8), ImageOutputPrice: testPtrFloat64(0.1),
				ReasoningEffortMultipliers: map[string]float64{"high": 1.3},
			},
			{Platform: PlatformGemini, Models: []string{"shared-model"}, InputPrice: testPtrFloat64(7e-6)},
		},
		AccountStatsPricingRules: []AccountStatsPricingRule{{Name: "manual", GroupIDs: []int64{10}}},
	}
	plan := standardPricePlan()
	plan.Base.Intervals = []PricingInterval{{
		MinTokens: 100, InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(4e-6),
		CacheReadPrice: testPtrFloat64(0.25e-6),
	}}
	next, err := ApplyModelPricePlans(channel, []ModelPricePlan{plan})
	require.NoError(t, err)
	require.Equal(t, []string{"shared-model", "other"}, channel.ModelPricing[0].Models)
	require.Equal(t, 5e-6, *channel.ModelPricing[0].InputPrice)
	require.Equal(t, 1e-6, *plan.Base.InputPrice)
	require.Equal(t, 2e-6, *plan.Base.Intervals[0].InputPrice)
	require.Equal(t, channel.ModelMapping, next.ModelMapping)
	require.True(t, next.RestrictModels)
	require.Len(t, next.ModelPricing, 3)
	require.Equal(t, []string{"other"}, next.ModelPricing[0].Models)
	require.Equal(t, channel.ModelPricing[1], next.ModelPricing[1])
	require.Len(t, next.AccountStatsPricingRules, 2)
	require.Equal(t, "manual", next.AccountStatsPricingRules[1].Name)
	require.Equal(t, channel.GroupIDs, next.AccountStatsPricingRules[0].GroupIDs)
	sale, cost := PlanPricePair(next, plan)
	require.NotNil(t, sale)
	require.NotNil(t, cost)
	require.Equal(t, []string{"shared-model"}, sale.Models)
	require.Equal(t, []string{"actual-model"}, cost.Models)
	require.Equal(t, 1.5e-6, *sale.InputPrice)
	require.Equal(t, 0.8e-6, *cost.InputPrice)
	require.Equal(t, 0.0, *cost.CacheReadPrice)
	require.Equal(t, 1e-6, *cost.CacheWritePrice)
	require.Equal(t, 1.6e-6, *cost.CacheWrite1hPrice)
	require.Equal(t, 3.2e-6, *cost.CacheWrite12hPrice)
	require.Equal(t, 1.8, *sale.FastMultiplier)
	require.Equal(t, 0.1, *sale.ImageOutputPrice)
	require.Equal(t, 1.3, sale.ReasoningEffortMultipliers["high"])
	require.Empty(t, cost.ReasoningEffortMultipliers)
	require.Equal(t, 3e-6, *sale.Intervals[0].InputPrice)
	require.Equal(t, 3.2e-6, *cost.Intervals[0].OutputPrice)
	require.Equal(t, 0.2e-6, *cost.Intervals[0].CacheReadPrice)
	require.Equal(t, 3.2e-6, *cost.Intervals[0].CacheWrite12hPrice)
	require.Equal(t, plan.Base.TimePricing, cost.TimePricing)
	require.Equal(t, plan.Base.TimePricing, sale.TimePricing)

	repeated, err := ApplyModelPricePlans(next, []ModelPricePlan{plan})
	require.NoError(t, err)
	require.Equal(t, next, repeated)
	plan.Base.TimePricing = nil
	plan.Purchase = 1.2
	updated, err := ApplyModelPricePlans(next, []ModelPricePlan{plan})
	require.NoError(t, err)
	newSale, newCost := PlanPricePair(updated, plan)
	require.Equal(t, 1.2e-6, *newCost.InputPrice)
	require.Equal(t, sale.TimePricing, newSale.TimePricing)
	require.Equal(t, cost.TimePricing, newCost.TimePricing)
	plan.Base.Intervals = nil
	_, err = ApplyModelPricePlans(next, []ModelPricePlan{plan})
	require.ErrorContains(t, err, "阶梯")
}

func TestApplyModelPricePlansRetainsMissingCacheRatesOnEachSide(t *testing.T) {
	plan := standardPricePlan()
	plan.Base.CacheReadPrice = testPtrFloat64(0.5e-6)
	plan.Base.Intervals = []PricingInterval{{
		MinTokens: 100, InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(4e-6),
		CacheReadPrice: testPtrFloat64(0.7e-6), CacheWritePrice: testPtrFloat64(3e-6),
		CacheWrite1hPrice: testPtrFloat64(6e-6), CacheWrite12hPrice: testPtrFloat64(8e-6),
	}}
	first, err := ApplyModelPricePlans(&Channel{GroupIDs: []int64{10}}, []ModelPricePlan{plan})
	require.NoError(t, err)
	oldSale, oldCost := PlanPricePair(first, plan)
	plan.Sale, plan.Purchase = 2, 0.5
	plan.Base.CacheReadPrice, plan.Base.CacheWritePrice = nil, nil
	plan.Base.CacheWrite1hPrice, plan.Base.CacheWrite12hPrice = nil, nil
	tier := &plan.Base.Intervals[0]
	tier.CacheReadPrice, tier.CacheWritePrice = nil, nil
	tier.CacheWrite1hPrice, tier.CacheWrite12hPrice = nil, nil
	next, err := ApplyModelPricePlans(first, []ModelPricePlan{plan})
	require.NoError(t, err)
	sale, cost := PlanPricePair(next, plan)
	require.Equal(t, 2e-6, *sale.InputPrice)
	require.Equal(t, 0.5e-6, *cost.InputPrice)
	for _, pair := range [][2]*ChannelModelPricing{{oldSale, sale}, {oldCost, cost}} {
		old, current := pair[0], pair[1]
		require.Equal(t, old.CacheReadPrice, current.CacheReadPrice)
		require.Equal(t, old.CacheWritePrice, current.CacheWritePrice)
		require.Equal(t, old.CacheWrite1hPrice, current.CacheWrite1hPrice)
		require.Equal(t, old.CacheWrite12hPrice, current.CacheWrite12hPrice)
		before, after := old.Intervals[0], current.Intervals[0]
		require.Equal(t, before.CacheReadPrice, after.CacheReadPrice)
		require.Equal(t, before.CacheWritePrice, after.CacheWritePrice)
		require.Equal(t, before.CacheWrite1hPrice, after.CacheWrite1hPrice)
		require.Equal(t, before.CacheWrite12hPrice, after.CacheWrite12hPrice)
	}

	plan.Base.CacheReadPrice, tier.CacheWritePrice = testPtrFloat64(0), testPtrFloat64(0)
	next, err = ApplyModelPricePlans(next, []ModelPricePlan{plan})
	require.NoError(t, err)
	sale, cost = PlanPricePair(next, plan)
	for _, current := range []*ChannelModelPricing{sale, cost} {
		require.Equal(t, 0.0, *current.CacheReadPrice)
		require.Equal(t, 0.0, *current.Intervals[0].CacheWritePrice)
	}
	require.Equal(t, oldSale.Intervals[0].CacheWrite12hPrice, sale.Intervals[0].CacheWrite12hPrice)
	require.Equal(t, oldCost.Intervals[0].CacheWrite1hPrice, cost.Intervals[0].CacheWrite1hPrice)
}

func TestApplyModelPricePlansCacheTiersFollowRangeAndBase(t *testing.T) {
	plan := standardPricePlan()
	plan.Base.Intervals = []PricingInterval{{
		MinTokens: 100, InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(4e-6),
		CacheReadPrice: testPtrFloat64(0.7e-6),
	}}
	first, err := ApplyModelPricePlans(&Channel{GroupIDs: []int64{10}}, []ModelPricePlan{plan})
	require.NoError(t, err)
	plan.Base.CacheWritePrice = testPtrFloat64(3e-6)
	plan.Base.Intervals[0].CacheReadPrice = nil
	next, err := ApplyModelPricePlans(first, []ModelPricePlan{plan})
	require.NoError(t, err)
	sale, cost := PlanPricePair(next, plan)
	require.Equal(t, 4.5e-6, *sale.Intervals[0].CacheWritePrice)
	require.Equal(t, 2.4e-6, *cost.Intervals[0].CacheWritePrice)
	require.Equal(t, 1.05e-6, *sale.Intervals[0].CacheReadPrice)
	require.Equal(t, 0.56e-6, *cost.Intervals[0].CacheReadPrice)

	maxTokens := 200
	plan.Base.Intervals[0].MaxTokens = &maxTokens
	next, err = ApplyModelPricePlans(next, []ModelPricePlan{plan})
	require.NoError(t, err)
	sale, cost = PlanPricePair(next, plan)
	require.Equal(t, 0.0, *sale.Intervals[0].CacheReadPrice)
	require.Equal(t, 0.0, *cost.Intervals[0].CacheReadPrice)
}

func TestApplyModelPricePlansScopedPurchasePriority(t *testing.T) {
	channel := &Channel{
		GroupIDs: []int64{10, 20},
		AccountStatsPricingRules: []AccountStatsPricingRule{{
			Name: "manual", AccountIDs: []int64{1, 2, 3},
			Pricing: []ChannelModelPricing{{Models: []string{"actual-*"}, InputPrice: testPtrFloat64(10e-6)}},
		}},
	}
	main := standardPricePlan()
	group, first, second := main, main, main
	group.CostOnly, group.GroupIDs, group.Purchase = true, []int64{10}, 0.7
	first.CostOnly, first.AccountIDs, first.Purchase = true, []int64{1}, 0.6
	second.CostOnly, second.AccountIDs, second.Purchase = true, []int64{2}, 0.5
	next, err := ApplyModelPricePlans(channel, []ModelPricePlan{main, group, first, second})
	require.NoError(t, err)
	require.Len(t, next.ModelPricing, 1)
	require.Len(t, next.AccountStatsPricingRules, 5)
	for i, rule := range next.AccountStatsPricingRules {
		require.Equal(t, i, rule.SortOrder)
	}
	require.Empty(t, next.AccountStatsPricingRules[0].GroupIDs)
	require.Empty(t, next.AccountStatsPricingRules[2].AccountIDs)
	require.Equal(t, "manual", next.AccountStatsPricingRules[4].Name)
	first.Purchase = 0.45
	updated, err := ApplyModelPricePlans(next, []ModelPricePlan{first})
	require.NoError(t, err)
	require.Len(t, updated.AccountStatsPricingRules, 5)
	require.Equal(t, next.ModelPricing, updated.ModelPricing)
	for _, tt := range []struct {
		account int64
		group   int64
		want    float64
	}{
		{1, 10, 0.45}, {1, 20, 0.45}, {2, 10, 0.5}, {3, 10, 0.7}, {3, 20, 0.8},
	} {
		cost := tryCustomRules(updated, tt.account, tt.group, PlatformOpenAI, main.Upstream, UsageTokens{InputTokens: 1_000_000}, 1, time.Time{}, "")
		require.NotNil(t, cost)
		require.InDelta(t, tt.want, *cost, 1e-12)
	}
	main.SaleOnly, main.Sale = true, 1.1
	saleOnly, err := ApplyModelPricePlans(updated, []ModelPricePlan{main})
	require.NoError(t, err)
	require.Equal(t, updated.AccountStatsPricingRules, saleOnly.AccountStatsPricingRules)
	require.Equal(t, 1.1e-6, *saleOnly.ModelPricing[0].InputPrice)
}

func TestApplyModelPricePlansRejectsCompetingOwners(t *testing.T) {
	main := standardPricePlan()
	main.AccountIDs = []int64{1, 2}
	ch, err := ApplyModelPricePlans(&Channel{GroupIDs: []int64{10}}, []ModelPricePlan{main})
	require.NoError(t, err)
	for _, ids := range [][]int64{{2, 1}, {2, 3}} {
		competing := main
		competing.CostOnly, competing.AccountIDs = true, ids
		_, price := PlanPricePair(ch, competing)
		require.Nil(t, price)
		_, err = ApplyModelPricePlans(ch, []ModelPricePlan{competing})
		require.ErrorContains(t, err, "采购范围重叠")
	}
	another := main
	another.Model = "another-alias"
	_, err = ApplyModelPricePlans(ch, []ModelPricePlan{another})
	require.ErrorContains(t, err, "采购范围重叠")
	require.Len(t, ch.ModelPricing, 1)
	main.Upstream = ""
	changed, err := ApplyModelPricePlans(ch, []ModelPricePlan{main})
	require.NoError(t, err)
	require.Len(t, changed.AccountStatsPricingRules, 1)
	_, cost := PlanPricePair(changed, main)
	require.Equal(t, []string{main.Model}, cost.Models)
}

func TestPricePlanKey(t *testing.T) {
	main := standardPricePlan()
	change := main
	change.Platform, change.Model = "OpenAI", strings.ToUpper(main.Model)
	change.Base, change.Source = ChannelModelPricing{}, PriceSource{Kind: "models"}
	change.Sale, change.Purchase, change.Watch = 2.2, 1.3, true
	change.Upstream, change.AccountIDs = "new-upstream", []int64{2, 1}
	require.Equal(t, PricePlanKey(main), PricePlanKey(change))
	change.CostOnly = true
	accountKey := PricePlanKey(change)
	require.NotEqual(t, PricePlanKey(main), accountKey)
	change.AccountIDs = []int64{1, 2}
	require.Equal(t, accountKey, PricePlanKey(change))
	change.GroupIDs, change.AccountIDs = change.AccountIDs, nil
	require.NotEqual(t, accountKey, PricePlanKey(change))
}

func TestApplyModelPricePlansRoundsOnceAtStoragePrecision(t *testing.T) {
	plan := standardPricePlan()
	plan.Upstream = strings.Repeat("m", 180)
	plan.Sale, plan.Purchase = 0.5, 1.5
	plan.Base.CacheReadPrice = testPtrFloat64(3e-12)
	plan.Base.Intervals = []PricingInterval{{
		MinTokens: 10, InputPrice: testPtrFloat64(1.234567e-6), OutputPrice: testPtrFloat64(3e-6),
	}}
	next, err := ApplyModelPricePlans(&Channel{GroupIDs: []int64{10}}, []ModelPricePlan{plan})
	require.NoError(t, err)
	require.LessOrEqual(t, len([]rune(next.AccountStatsPricingRules[0].Name)), 100)
	sale, cost := PlanPricePair(next, plan)
	require.NotNil(t, cost)
	require.Equal(t, 2e-12, *sale.CacheReadPrice)
	require.Equal(t, 5e-12, *cost.CacheReadPrice)
	require.Equal(t, 0.617284e-6, *sale.Intervals[0].InputPrice)
	require.Equal(t, 1.851851e-6, *cost.Intervals[0].InputPrice)
	require.Equal(t, []string{plan.Upstream}, cost.Models)
}

func TestApplyModelPricePlansValidationIsAtomic(t *testing.T) {
	channel := &Channel{GroupIDs: []int64{10}, ModelPricing: []ChannelModelPricing{{
		Platform: PlatformOpenAI, Models: []string{"old-*"}, InputPrice: testPtrFloat64(1e-6),
	}}}
	for name, invalidate := range map[string]func(*ModelPricePlan){
		"duplicate":       func(p *ModelPricePlan) { p.Model = "SHARED-MODEL" },
		"wildcard hit":    func(p *ModelPricePlan) { p.Model = "old-1" },
		"wildcard model":  func(p *ModelPricePlan) { p.Model = "new-*" },
		"upstream glob":   func(p *ModelPricePlan) { p.Upstream = "*" },
		"invalid mode":    func(p *ModelPricePlan) { p.Base.BillingMode = BillingModeImage },
		"ambiguous scope": func(p *ModelPricePlan) { p.AccountIDs, p.GroupIDs = []int64{1}, []int64{10} },
		"unknown group":   func(p *ModelPricePlan) { p.GroupIDs = []int64{20} },
		"empty target":    func(p *ModelPricePlan) { p.SaleOnly, p.CostOnly = true, true },
		"sale zero":       func(p *ModelPricePlan) { p.Sale = 0 },
		"cost NaN":        func(p *ModelPricePlan) { p.Purchase = math.NaN() },
		"tiny cost":       func(p *ModelPricePlan) { p.Purchase = 1e-9 },
		"overflow":        func(p *ModelPricePlan) { p.Sale = 1e20 },
		"missing input":   func(p *ModelPricePlan) { p.Base.InputPrice = nil },
		"price inf":       func(p *ModelPricePlan) { p.Base.CacheWrite1hPrice = testPtrFloat64(math.Inf(1)) },
		"precision":       func(p *ModelPricePlan) { p.Base.OutputPrice = testPtrFloat64(1.23456789e-6) },
		"time":            func(p *ModelPricePlan) { p.Base.TimePricing.Periods[0].Multiplier = math.NaN() },
		"tier": func(p *ModelPricePlan) {
			p.Base.Intervals = []PricingInterval{{InputPrice: p.Base.InputPrice, OutputPrice: testPtrFloat64(-1)}}
		},
		"tier overlap": func(p *ModelPricePlan) {
			iv := PricingInterval{InputPrice: p.Base.InputPrice, OutputPrice: p.Base.OutputPrice}
			p.Base.Intervals = []PricingInterval{iv, iv}
		},
	} {
		t.Run(name, func(t *testing.T) {
			original := channel.Clone()
			bad := standardPricePlan()
			bad.Model, bad.Upstream = "second", "second-upstream"
			invalidate(&bad)
			next, err := ApplyModelPricePlans(channel, []ModelPricePlan{standardPricePlan(), bad})
			require.Error(t, err)
			require.Nil(t, next)
			require.Equal(t, original, channel)
		})
	}
}
