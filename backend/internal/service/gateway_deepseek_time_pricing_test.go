//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// 同一批 token 经过两条网关，核对预留报价、日志原价、实收和最终扣款指令。
func TestGatewayDeepSeekTimePricing(t *testing.T) {
	const model = "deepseek-v4-flash"
	const catalog = 1000*1.5e-7 + 500*6e-7 + 1000*3e-9
	const channel = 1000*2e-6 + 500*4e-6 + 1000*1e-7
	const custom = 1000*3e-6 + 500*5e-6 + 1000*2e-7
	_, resolver := newTokenCostTestEnv(t, PlatformDeepseek, []ChannelModelPricing{{
		Models: []string{model}, BillingMode: BillingModeToken, Platform: PlatformDeepseek,
		InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(4e-6), CacheReadPrice: testPtrFloat64(1e-7),
		TimePricing: &ChannelTimePricing{Timezone: "Asia/Shanghai", WeekdaysOnly: true, Periods: []ChannelTimePricingPeriod{
			{StartTime: "09:00", EndTime: "12:00", Multiplier: 2},
			{StartTime: "12:00", EndTime: "14:00", Multiplier: 0.5},
		}},
	}}, nil)
	group := &Group{ID: 100, Platform: PlatformDeepseek, SubscriptionType: SubscriptionTypeSubscription, RateMultiplier: 0.8}
	peakGroup := *group
	peakGroup.PeakRateEnabled = true
	peakGroup.PeakStart, peakGroup.PeakEnd, peakGroup.PeakRateMultiplier = "00:00", "23:59", 1.5
	customGroup := *group
	customGroup.ModelPricing = []ChannelModelPricing{{
		Models: []string{model}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(5e-6), CacheReadPrice: testPtrFloat64(2e-7),
	}}

	peak := time.Date(2026, time.August, 24, 2, 0, 0, 0, time.UTC) // 北京时间周一 10:00
	weekend := peak.AddDate(0, 0, -1)
	for _, tc := range []struct {
		name      string
		at        time.Time
		group     *Group
		userRate  *float64
		wantTotal float64
		wantRate  float64
	}{
		{"catalog_peak_without_group", peak, nil, nil, catalog * 2, 1.1},
		{"catalog_weekend_without_group", weekend, nil, nil, catalog, 1.1},
		{"channel_peak", peak, group, nil, channel * 2, 0.8},
		{"channel_discount_at_noon", peak.Add(2 * time.Hour), group, nil, channel * 0.5, 0.8},
		{"channel_base_at_official_peak", peak.Add(4 * time.Hour), group, nil, channel, 0.8},
		{"channel_weekend_user_rate", weekend, group, testPtrFloat64(0.6), channel, 0.6},
		{"channel_peak_user_rate_and_subscription_peak", peak, &peakGroup, testPtrFloat64(0.6), channel * 2, 0.6 * 1.5},
		{"explicit_group_price", peak, &customGroup, nil, custom, 0.8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			key := &APIKey{ID: 501, Group: tc.group}
			user := &User{ID: 601}
			account := &Account{ID: 701, Platform: PlatformDeepseek}
			var sub *UserSubscription
			if tc.group != nil {
				key.GroupID = &tc.group.ID
				sub = &UserSubscription{ID: 801}
			}
			wantActual := tc.wantTotal * tc.wantRate
			for _, gateway := range []string{"shared", "openai"} {
				t.Run(gateway, func(t *testing.T) {
					usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
					billingRepo := &openAIRecordUsageBillingRepoStub{}
					userRepo := &openAIRecordUsageUserRepoStub{}
					subRepo := &openAIRecordUsageSubRepoStub{}
					rateRepo := &openAIUserGroupRateRepoStub{rate: tc.userRate}
					if gateway == "shared" {
						svc := newGatewayRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, userRepo, subRepo)
						svc.resolver = resolver
						svc.userGroupRateResolver = newUserGroupRateResolver(rateRepo, nil, time.Minute, nil, "")
						in := &RecordUsageInput{
							APIKey: key, User: user, Account: account, Subscription: sub, PricingAt: tc.at,
							Result: &ForwardResult{RequestID: tc.name, Model: model,
								Usage: ClaudeUsage{InputTokens: 1000, OutputTokens: 500, CacheReadInputTokens: 1000}},
						}
						require.InDelta(t, wantActual, svc.QuoteUsageCost(ctx, in), 1e-12)
						require.Zero(t, billingRepo.calls)
						require.NoError(t, svc.RecordUsage(ctx, in))
					} else {
						svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, userRepo, subRepo, rateRepo)
						svc.resolver = resolver
						require.NoError(t, svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
							APIKey: key, User: user, Account: account, Subscription: sub, PricingAt: tc.at,
							Result: &OpenAIForwardResult{RequestID: tc.name, Model: model,
								Usage: OpenAIUsage{InputTokens: 2000, OutputTokens: 500, CacheReadInputTokens: 1000}},
						}))
					}
					require.NotNil(t, usageRepo.lastLog)
					require.InDelta(t, tc.wantTotal, usageRepo.lastLog.TotalCost, 1e-12)
					require.InDelta(t, tc.wantRate, usageRepo.lastLog.RateMultiplier, 1e-12)
					require.InDelta(t, wantActual, usageRepo.lastLog.ActualCost, 1e-12)
					require.Equal(t, 1, billingRepo.calls)
					if sub == nil {
						require.InDelta(t, wantActual, billingRepo.lastCmd.BalanceCost, 1e-12)
						require.Zero(t, billingRepo.lastCmd.SubscriptionCost)
					} else {
						require.InDelta(t, wantActual, billingRepo.lastCmd.SubscriptionCost, 1e-12)
						require.Zero(t, billingRepo.lastCmd.BalanceCost)
					}
				})
			}
		})
	}
}
