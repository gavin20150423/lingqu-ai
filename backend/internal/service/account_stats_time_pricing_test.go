//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAccountStatsTimePricingAtRequestStart(t *testing.T) {
	const groupID int64 = 31
	const model = "gpt-5.1"
	channel := Channel{
		ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
		ApplyPricingToAccountStats: true,
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeToken,
			InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(15e-6), CacheReadPrice: testPtrFloat64(0.6e-6),
			TimePricing: validTimePricingForTest(), // 上海 09:00–12:00 售价 ×2
		}},
		AccountStatsPricingRules: []AccountStatsPricingRule{{
			AccountIDs: []int64{701},
			Pricing: []ChannelModelPricing{
				{Platform: PlatformGemini, Models: []string{model}, InputPrice: testPtrFloat64(999)},
				{
					Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeToken,
					InputPrice: testPtrFloat64(1e-6), OutputPrice: testPtrFloat64(2e-6), CacheReadPrice: testPtrFloat64(0.5e-6),
					TimePricing: &ChannelTimePricing{
						Timezone: "Asia/Shanghai", WeekdaysOnly: true,
						Periods: []ChannelTimePricingPeriod{{StartTime: "10:00:00", EndTime: "11:00:00", Multiplier: 0.5}},
					},
				},
			},
		}},
	}
	cs := newTestChannelService(makeStandardRepo(channel, map[int64]string{groupID: PlatformComposite}))
	start := time.Date(2024, time.January, 2, 2, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name string
		at   time.Time
		want float64
	}{
		{"before", start.Add(-time.Second), 1},
		{"inclusive_start", start, 0.5},
		{"exclusive_end", start.Add(time.Hour), 1},
		{"weekend", start.AddDate(0, 0, 4), 1},
	} {
		for _, gateway := range []string{"openai", "shared"} {
			t.Run(gateway+"/"+tt.name, func(t *testing.T) {
				usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
				userRepo := &openAIRecordUsageUserRepoStub{}
				apiKey := &APIKey{ID: 101, GroupID: i64p(groupID), Group: &Group{
					ID: groupID, Platform: PlatformComposite, RateMultiplier: 0.8,
				}}
				account := &Account{ID: 701, Platform: PlatformOpenAI, RateMultiplier: testPtrFloat64(0.6)}
				user := &User{ID: 201}
				// 记账任务在脱离请求的后台上下文中执行，组合分组需要从账号恢复实际平台。
				if gateway == "openai" {
					svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
					svc.channelService = cs
					svc.resolver = NewModelPricingResolver(cs, svc.billingService)
					_, at := svc.WithOpenAIRequestPricingContextAt(context.Background(), apiKey.GroupID, tt.at)
					require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
						Result: &OpenAIForwardResult{
							RequestID: t.Name(), Model: model, UpstreamModel: model,
							Usage: OpenAIUsage{InputTokens: 1000, OutputTokens: 500, CacheReadInputTokens: 200},
						},
						APIKey: apiKey, Account: account, User: user, PricingAt: at,
					}))
				} else {
					svc := newGatewayRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{})
					svc.channelService = cs
					svc.resolver = NewModelPricingResolver(cs, svc.billingService)
					_, at := WithGatewayTokenRequestPricingAt(context.Background(), tt.at)
					require.NoError(t, svc.RecordUsage(context.Background(), &RecordUsageInput{
						Result: &ForwardResult{
							RequestID: t.Name(), Model: model, UpstreamModel: model,
							Usage: ClaudeUsage{InputTokens: 800, OutputTokens: 500, CacheReadInputTokens: 200},
						},
						APIKey: apiKey, Account: account, User: user, PricingAt: at,
					}))
				}
				log := usageRepo.lastLog
				require.NotNil(t, log)
				sale := (800*3e-6 + 500*15e-6 + 200*0.6e-6) * 2
				require.InDelta(t, sale, log.TotalCost, 1e-12)
				require.InDelta(t, sale*0.8, log.ActualCost, 1e-12)
				require.InDelta(t, sale*0.8, userRepo.lastAmount, 1e-12)
				require.NotNil(t, log.AccountStatsCost)
				require.InDelta(t, (800*1e-6+500*2e-6+200*0.5e-6)*tt.want, *log.AccountStatsCost, 1e-12)
				require.NotNil(t, log.AccountRateMultiplier)
				require.Equal(t, 0.6, *log.AccountRateMultiplier)
			})
		}
	}
}

func TestAccountStatsTimePricingContextIntervals(t *testing.T) {
	cs := newTestChannelServiceForStats(t, &Channel{
		ID: 1, Status: StatusActive, ApplyPricingToAccountStats: true,
		AccountStatsPricingRules: []AccountStatsPricingRule{{
			GroupIDs: []int64{31},
			Pricing: []ChannelModelPricing{{
				Models: []string{"upstream-*"}, TimePricing: validTimePricingForTest(),
				InputPrice: testPtrFloat64(1), OutputPrice: testPtrFloat64(2),
				CacheWritePrice: testPtrFloat64(3), CacheReadPrice: testPtrFloat64(0.1),
				ReasoningEffortMultipliers: map[string]float64{"high": 1.5},
				Intervals: []PricingInterval{{
					MinTokens: 100, InputPrice: testPtrFloat64(2), OutputPrice: testPtrFloat64(4),
					CacheWritePrice: testPtrFloat64(6), CacheReadPrice: testPtrFloat64(0.2),
				}},
			}},
		}},
	}, 31, PlatformOpenAI)
	at := time.Date(2024, time.January, 2, 2, 0, 0, 0, time.UTC)
	for _, input := range []int{70, 71} {
		tokens := UsageTokens{InputTokens: input, OutputTokens: 50, CacheCreationTokens: 10, CacheReadTokens: 20}
		effort := "high"
		log := &UsageLog{ReasoningEffort: &effort}
		applyAccountStatsCost(context.Background(), log, cs, nil, 701, 31, "upstream-model", "customer-alias",
			tokens, 9999, at, false, 10)
		require.NotNil(t, log.AccountStatsCost)
		want := (float64(input) + 50*2 + 10*3 + 20*0.1) * 2 * 1.5
		if input == 71 {
			want *= 2
		}
		require.InDelta(t, want, *log.AccountStatsCost, 1e-12)
	}
}

func TestAccountStatsTimePricingExplicitZeroAndPlatformIsolation(t *testing.T) {
	cs := newTestChannelServiceForStats(t, &Channel{
		ID: 1, Status: StatusActive, ApplyPricingToAccountStats: true,
		AccountStatsPricingRules: []AccountStatsPricingRule{{
			GroupIDs: []int64{31},
			Pricing: []ChannelModelPricing{{
				Platform: PlatformOpenAI, Models: []string{"test"}, TimePricing: validTimePricingForTest(),
				CacheReadPrice: testPtrFloat64(0),
			}},
		}},
	}, 31, PlatformComposite)
	at := time.Date(2024, time.January, 2, 2, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name     string
		platform string
		tokens   UsageTokens
		want     float64
	}{
		{"free cache", PlatformOpenAI, UsageTokens{CacheReadTokens: 10}, 0},
		{"missing price", PlatformOpenAI, UsageTokens{InputTokens: 10}, 42},
		{"no usage", PlatformOpenAI, UsageTokens{}, 42},
		{"other platform", PlatformGemini, UsageTokens{CacheReadTokens: 10}, 42},
		{"unresolved platform", "", UsageTokens{CacheReadTokens: 10}, 42},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := WithResolvedTargetPlatform(context.Background(), tt.platform)
			cost := resolveAccountStatsCost(ctx, cs, nil, 701, 31, "test", tt.tokens, 1, 42, "", at, false, 1)
			require.NotNil(t, cost)
			require.Equal(t, tt.want, *cost)
		})
	}
}
