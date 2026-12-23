package service

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// PriceSample 的四类 token 互斥，Input 只包含未命中缓存的输入。
type PriceSample struct {
	ChannelID int64            `json:"channel_id"`
	Plans     []ModelPricePlan `json:"plans"`
	GroupID   int64            `json:"group_id"`
	AccountID int64            `json:"account_id"`
	At        time.Time        `json:"at"`
	Input     int              `json:"input"`
	Output    int              `json:"output"`
	Read      int              `json:"read"`
	Write     int              `json:"write"`
}

type PriceEstimate struct {
	Model         string   `json:"model"`
	Income        float64  `json:"income"`
	Cost          *float64 `json:"cost"`
	Profit        *float64 `json:"profit"`
	GroupRate     float64  `json:"group_rate"`
	GroupPeak     float64  `json:"group_peak"`
	ModelPeak     float64  `json:"model_peak"`
	CostPeak      float64  `json:"cost_peak"`
	AccountID     int64    `json:"account_id"`
	AccountName   string   `json:"account_name"`
	AccountRate   float64  `json:"account_rate"`
	GroupOverride bool     `json:"group_override"`
}

func (req PriceSample) valid() bool {
	if req.ChannelID <= 0 || req.GroupID <= 0 || req.AccountID < 0 || req.At.IsZero() || len(req.Plans) == 0 {
		return false
	}
	for _, n := range []int{req.Input, req.Output, req.Read, req.Write} {
		if n < 0 || n > math.MaxInt32 {
			return false
		}
	}
	return req.Input > 0 || req.Output > 0 || req.Read > 0 || req.Write > 0
}

// Simulate 只在内存中构造候选价卡，使用网关的价格解析、计费和账号成本规则。
// 不写渠道缓存、用量或余额，不调用模型或价格来源。
func (s *PriceCenter) Simulate(ctx context.Context, req PriceSample) ([]PriceEstimate, error) {
	if !req.valid() {
		return nil, infraerrors.BadRequest("PRICE_SAMPLE_INVALID", "请选择渠道、分组、方案、试算时间并填写有效的 Token 数量")
	}
	if s == nil || s.channels == nil || s.channels.repo == nil || s.channels.groupRepo == nil || s.billing == nil {
		return nil, ErrServiceUnavailable
	}
	ch, err := s.channels.GetByID(ctx, req.ChannelID)
	if err != nil {
		return nil, err
	}
	if ch == nil || !slices.Contains(ch.GroupIDs, req.GroupID) {
		return nil, infraerrors.BadRequest("PRICE_SAMPLE_GROUP_INVALID", "所选分组不属于该渠道")
	}
	group, err := s.channels.groupRepo.GetByID(ctx, req.GroupID)
	if err != nil {
		return nil, err
	}
	if group == nil || group.ID != req.GroupID {
		return nil, ErrGroupNotFound
	}
	if s.db == nil {
		return nil, ErrServiceUnavailable
	}
	accounts, err := s.validatePlansWithAccounts(ctx, ch, req.Plans)
	if err != nil {
		return nil, err
	}
	if req.AccountID != 0 && accounts == nil {
		accounts, err = s.accounts(ctx, ch)
		if err != nil {
			return nil, err
		}
	}
	return simulateModelPrices(ctx, s.billing, ch, group, accounts, req)
}

func simulateModelPrices(ctx context.Context, billing *BillingService, ch *Channel, group *Group, accounts []PriceAccount, req PriceSample) ([]PriceEstimate, error) {
	byID := make(map[int64]PriceAccount)
	for _, account := range accounts {
		if slices.Contains(account.Groups, group.ID) {
			byID[account.ID] = account
		}
	}
	if _, ok := byID[req.AccountID]; req.AccountID > 0 && !ok {
		return nil, infraerrors.BadRequest("PRICE_SAMPLE_ACCOUNT_INVALID", "所选账号不属于试算分组")
	}
	draft, err := ApplyModelPricePlans(ch, req.Plans)
	if err != nil {
		return nil, infraerrors.BadRequest("PRICE_SAMPLE_PLAN_INVALID", err.Error())
	}
	// 预演该渠道启用后的定价，仅为当前分组建立私有快照。
	draft.Status = StatusActive
	draft.GroupIDs = []int64{group.ID}
	channels := &ChannelService{}
	channels.cache.Store(populateChannelCache([]Channel{*draft}, map[int64]string{group.ID: group.Platform}))
	resolver := NewModelPricingResolver(channels, billing)
	tokens := UsageTokens{InputTokens: req.Input, OutputTokens: req.Output, CacheReadTokens: req.Read, CacheCreationTokens: req.Write}
	rate, _ := computePeakAwareMultipliers(&APIKey{Group: group}, group.RateMultiplier, req.At)
	out := make([]PriceEstimate, 0, len(req.Plans))
	for _, plan := range req.Plans {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		platform := strings.ToLower(strings.TrimSpace(plan.Platform))
		if !isPlatformPricingMatch(group.Platform, platform) {
			return nil, infraerrors.BadRequest("PRICE_SAMPLE_PLATFORM_INVALID", "所选分组与试算模型平台不匹配")
		}
		model := strings.TrimSpace(plan.Model)
		account := byID[req.AccountID]
		if req.AccountID == 0 {
			// 不随机选取可能带有专属采购价或倍率的其他账号。
			account = PriceAccount{Rate: 1}
			for _, id := range pricePlanIDs(plan.AccountIDs) {
				if a, ok := byID[id]; ok && a.Platform == platform {
					account = a
					break
				}
			}
		} else if account.Platform != platform {
			return nil, infraerrors.BadRequest("PRICE_SAMPLE_ACCOUNT_INVALID", "所选账号与试算模型平台不匹配")
		}
		pricingCtx := WithResolvedTargetPlatform(ctx, platform)
		resolved := resolver.Resolve(pricingCtx, PricingInput{Model: model, GroupID: &group.ID, Group: group})
		sale, err := billing.CalculateCostUnified(CostInput{
			Ctx: pricingCtx, Model: model, Group: group, GroupID: &group.ID, Tokens: tokens, RequestCount: 1,
			PricingAt: req.At, RateMultiplier: rate, Resolver: resolver, Resolved: resolved,
			LongContextBillingEnabled: account.longContextGate,
		})
		if err != nil {
			return nil, infraerrors.BadRequest("PRICE_SAMPLE_SALE_UNAVAILABLE", "无法解析模型售价，请在价格中心核对分组定价与模型价格")
		}
		row := PriceEstimate{
			Model: model, Income: sale.ActualCost, GroupRate: group.RateMultiplier,
			GroupPeak: group.PeakMultiplierAt(req.At), GroupOverride: resolved.Source == PricingSourceGroup,
			ModelPeak: resolvedChannelTimeMultiplier(resolved, req.At), CostPeak: 1,
			AccountID: account.ID, AccountName: account.Name, AccountRate: account.Rate,
		}
		if resolved.Source == PricingSourceLiteLLM && isDeepSeekModel(model) && deepseekDefaultTimePricing(resolved.BasePricing) != nil {
			row.ModelPeak = deepseekPeakMultiplierAt(req.At)
		}
		upstream := planUpstream(plan)
		rawCost := resolveAccountStatsCost(pricingCtx, channels, billing, account.ID, group.ID, upstream,
			tokens, 1, sale.TotalCost, "", req.At, accountStatsLongContextPricingEnabled(account.longContextGate), 1)
		if rawCost != nil {
			// 统计查询在原始采购成本上应用一次账号倍率。缺价时保留 nil，不能假设成本为零。
			cost := *rawCost * account.Rate
			profit := row.Income - cost
			row.Cost, row.Profit = &cost, &profit
			p := findAccountStatsPricing(draft, account.ID, group.ID, platform, upstream)
			switch {
			case calculateStatsCost(p, tokens, 1) != nil:
				if p.BillingMode == "" || p.BillingMode == BillingModeToken {
					row.CostPeak = p.TimePricing.MultiplierAt(req.At)
				}
			case draft.ApplyPricingToAccountStats:
				row.CostPeak = row.ModelPeak
			case isDeepSeekModel(upstream):
				base, _ := billing.getModelPricingAt(upstream, req.At)
				if deepseekDefaultTimePricing(base) != nil {
					row.CostPeak = deepseekPeakMultiplierAt(req.At)
				}
			}
		}
		out = append(out, row)
	}
	return out, nil
}
