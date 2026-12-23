package core

// maxCostPenaltyCNYPerUSD 只在"整个分组没有任何可比较的价格基准"时兜底使用。
// 正常路径见 relativeCostPenalty：扣分相对分组内最便宜的候选，而不是相对一个
// 固定单价。
const maxCostPenaltyCNYPerUSD = 0.18
const maxCostPenaltyScore = 180.0
const degradedSuccessPenalty = 280.0
const severeSlowSuccessPenalty = 980.0
const stabilityPriorScore = 700.0
const stabilityPriorRequests = 5.0
const recentStabilityMaxAgeMS int64 = 60 * 60 * 1000

// oauthSchedulingBonus restores the historical OAuth-first branch for the
// default prefer_healthy preference while keeping the bonus visible in logs.
// Strategy-specific selectors still apply their own health and cost gates.
const oauthSchedulingBonus = 5000.0

func ScoreChannel(req SelectRequest, channel ChannelCandidate, nowMS int64) ScoreBreakdown {
	components := ScoreComponents{
		Stability:        stabilityScore(channel),
		Latency:          latencyScore(req.MaxAcceptableTTFTMS, channel.TTFTP90MS),
		CacheAffinity:    stickyBonus(req, channel, nowMS),
		NativePriority:   nativePriorityPenalty(channel.NativePriority),
		ManualPriority:   clamp(float64(channel.ManualPriority), -200, 200),
		OAuthBonus:       oauthBonus(req, channel),
		CostPenalty:      costPenalty(channel.CostCNYPerOfficialUSD),
		SwitchingPenalty: switchingPenalty(req, channel, nowMS),
		InflightPenalty:  inflightPenalty(channel),
		HealthPenalty:    healthPenalty(channel),
	}
	total := components.Stability +
		components.Latency +
		components.CacheAffinity +
		components.NativePriority +
		components.ManualPriority +
		components.OAuthBonus +
		components.CostPenalty +
		components.SwitchingPenalty +
		components.InflightPenalty +
		components.HealthPenalty

	return ScoreBreakdown{AccountID: channel.AccountID, Total: total, Components: components}
}

func oauthBonus(req SelectRequest, channel ChannelCandidate) float64 {
	if oauthPreference(req.Policy.OAuthPreference) == OAuthPreferencePreferHealthy &&
		isOAuthAccountType(channel.AccountType) &&
		GradeCandidateHealth(req, channel) == CandidateHealthHealthy {
		return oauthSchedulingBonus
	}
	return 0
}

// Sub2API uses smaller numeric priorities first. Keep that direction separate
// from SubPilot's larger-is-better manual override.
func nativePriorityPenalty(priority int) float64 {
	if priority < 0 {
		priority = 0
	}
	return -clamp(float64(priority), 0, 200)
}

func stabilityScore(channel ChannelCandidate) float64 {
	if hasWindowMetrics(channel) {
		return realtimeStabilityScore(channel)
	}
	if channel.LastSuccessAgeMS == nil || *channel.LastSuccessAgeMS > recentStabilityMaxAgeMS {
		return clamp(stabilityPriorScore-float64(channel.ConsecutiveFailures)*120, 0, 1000)
	}
	return legacyStabilityScore(channel)
}

func hasWindowMetrics(channel ChannelCandidate) bool {
	return channel.Metrics5m.Requests > 0 || channel.Metrics30m.Requests > 0 || channel.Metrics1h.Requests > 0
}

func realtimeStabilityScore(channel ChannelCandidate) float64 {
	windows := []struct {
		weight float64
		metric WindowMetrics
	}{
		{weight: 0.50, metric: channel.Metrics5m},
		{weight: 0.30, metric: channel.Metrics30m},
		{weight: 0.20, metric: channel.Metrics1h},
	}
	var totalWeight float64
	var total float64
	for _, window := range windows {
		if window.metric.Requests <= 0 {
			continue
		}
		totalWeight += window.weight
		total += window.weight * confidenceAdjustedStability(windowStabilityScore(window.metric), window.metric.Requests)
	}
	if totalWeight == 0 {
		return legacyStabilityScore(channel)
	}
	score := total / totalWeight
	score -= float64(channel.ConsecutiveFailures) * 120
	return clamp(score, 0, 1000)
}

func confidenceAdjustedStability(observed float64, requests int) float64 {
	if requests < 0 {
		requests = 0
	}
	n := float64(requests)
	return (observed*n + stabilityPriorScore*stabilityPriorRequests) / (n + stabilityPriorRequests)
}

func windowStabilityScore(metric WindowMetrics) float64 {
	if metric.Requests <= 0 {
		return 1000
	}
	successRate := clamp(float64(metric.Successes)/float64(metric.Requests), 0, 1)
	errorRate := clamp(float64(metric.Failures)/float64(metric.Requests), 0, 1)
	degradedRate := 0.0
	if metric.Successes > 0 {
		degradedRate = clamp(float64(metric.DegradedSuccesses)/float64(metric.Successes), 0, 1)
	}
	severeSlowRate := 0.0
	if metric.Successes > 0 {
		severeSlowRate = clamp(float64(metric.SevereSlowSuccesses)/float64(metric.Successes), 0, 1)
	}
	return clamp(successRate*1000-errorRate*1200-degradedRate*degradedSuccessPenalty-severeSlowRate*severeSlowSuccessPenalty, 0, 1000)
}

func legacyStabilityScore(channel ChannelCandidate) float64 {
	successRate := clamp(channel.SuccessRate24h, 0, 1)
	errorRate := clamp(channel.ErrorRate24h, 0, 1)
	observed := successRate*1000 - errorRate*1200
	return clamp(confidenceAdjustedStability(observed, channel.Requests24h)-float64(channel.ConsecutiveFailures)*120, 0, 1000)
}

func latencyScore(maxAcceptableTTFTMS int, ttftP90MS *int) float64 {
	if ttftP90MS == nil || *ttftP90MS <= 0 || maxAcceptableTTFTMS <= 0 {
		return 40
	}
	ratio := float64(*ttftP90MS) / float64(maxAcceptableTTFTMS)
	return clamp(120*(1-ratio), 0, 120)
}

func stickyBonus(req SelectRequest, channel ChannelCandidate, nowMS int64) float64 {
	if req.SessionKey == "" || req.Sticky == nil || req.Sticky.AccountID != channel.AccountID {
		return 0
	}
	if nowMS-req.Sticky.UpdatedAtMS > req.Policy.StickyTTLMS {
		return 0
	}
	// Stickiness is a continuity optimization, never a health override. Require
	// the current candidate to remain healthy and use the newest live window so
	// a recent outage cannot be hidden by a stronger 30m aggregate.
	if liveWindowPresent(channel) && GradeCandidateHealth(req, channel) != CandidateHealthHealthy {
		return 0
	}
	if recentSuccessRate(channel) < 0.96 || channel.ConsecutiveFailures > 1 {
		return 0
	}
	return 220
}

func recentSuccessRate(channel ChannelCandidate) float64 {
	metric := channel.Metrics5m
	if metric.Requests <= 0 {
		metric = channel.Metrics30m
	}
	if metric.Requests > 0 {
		return clamp(float64(metric.Successes)/float64(metric.Requests), 0, 1)
	}
	return clamp(channel.SuccessRate24h, 0, 1)
}

func liveWindowPresent(channel ChannelCandidate) bool {
	return channel.Metrics5m.Requests > 0 || channel.Metrics30m.Requests > 0 || channel.Metrics1h.Requests > 0
}

func switchingPenalty(req SelectRequest, channel ChannelCandidate, nowMS int64) float64 {
	if req.SessionKey == "" || req.Sticky == nil || req.Sticky.AccountID == channel.AccountID {
		return 0
	}
	if nowMS-req.Sticky.UpdatedAtMS > req.Policy.StickyTTLMS {
		return 0
	}
	return -60
}

func costPenalty(cost *float64) float64 {
	if cost == nil || *cost <= 0 {
		return 0
	}
	normalized := clamp(*cost/maxCostPenaltyCNYPerUSD, 0, 1)
	return -normalized * maxCostPenaltyScore
}

// relativeCostPenalty 让价格扣分相对"本分组里最便宜的候选"，而不是相对一个固定
// 的绝对单价。固定阈值的老做法把所有 >= maxCostPenaltyCNYPerUSD 的账号一律压成
// 同样的满额扣分，于是 0.18 元/USD 和 1.80 元/USD 在评分里完全等价——成本优先
// 会退化成"不贵就行"，这正是"明明有低价账号却总是选中贵的"的成因之一。
//
// 扣分口径 = max(绝对单价换算, 相对最便宜者的溢价)，两项都归一到 [0,1] 后乘满分：
//   - 绝对项给最便宜的账号一个下限（整组都贵时相对顺序不变，只是整体压低）；
//   - 相对项让贵出好几倍的账号拿到满额扣分，保留完整价格梯度。
//
// 取 max 而不是二选一，是为了保证扣分随价格单调不减。只按相对溢价算会出问题：
// 只比最便宜者贵 20% 的账号溢价扣分只有 -36，而最便宜者自己走绝对项是 -50，
// 于是更便宜的账号在评分里排到了更贵账号后面——成本优先会选错号。
// 分组里只有一个候选（或候选都没有价格）时退化为原有的绝对扣分。
func relativeCostPenalty(cost, cheapest *float64) float64 {
	if cost == nil || *cost <= 0 {
		// 未配置价格不等于免费。调度器的其它部分（候选成本排序 candidateCost、
		// 最便宜价格带 withinCostFirstCheapestBand）都把"没有价格"当成最贵处理：
		// 未知价格永远不算便宜，也不能靠"没填价格"在成本上占优。评分必须用同
		// 一套口径，否则看板会显示一个没有价格的账号"成本扣分 0"，而引擎实际
		// 把它排在最后——用户看到的解释和真实决策互相矛盾。
		return -maxCostPenaltyScore
	}
	penalty := clamp(*cost/maxCostPenaltyCNYPerUSD, 0, 1)
	if cheapest != nil && *cheapest > 0 {
		premium := clamp((*cost-*cheapest)/(*cheapest), 0, 1)
		if premium > penalty {
			penalty = premium
		}
	}
	return -penalty * maxCostPenaltyScore
}

// applyRelativeCostPenalty 把 ScoreChannel 算出的绝对价格扣分替换成相对扣分，
// 并同步修正总分。评分明细里保留替换后的值，保证看板上的解释和真实决策一致。
func applyRelativeCostPenalty(score *ScoreBreakdown, cost, cheapest *float64) {
	adjusted := relativeCostPenalty(cost, cheapest)
	if adjusted == score.Components.CostPenalty {
		return
	}
	score.Total += adjusted - score.Components.CostPenalty
	score.Components.CostPenalty = adjusted
}

// applyStickyCostGate 让"缓存粘滞"只在价格确实合理时生效。
//
// 粘滞是缓存连续性的优化，不是覆盖成本决策的许可。原实现在健康与成功率上设了
// 门槛，价格却完全不参与判断：balanced 里固定的 +220 分高于成本扣分的满分
// （180），于是一个比同组最便宜账号贵得多的账号可以长期靠粘滞占住会话；
// stable_first 也只在少数分支上检查过价格。结果是"缓存保住了，成本却一直下
// 不来"，同时把真正低价的账号挡在正常调度之外。
//
// 门槛复用稳定优先策略既有的粘滞溢价预算（默认：相对最便宜单价 ≤50%，且绝对
// 溢价 ≤0.035 元），三个策略对"粘滞值多少钱"因此是统一口径：账号仍然便宜（或
// 价差很小）时粘滞照旧生效，贵出预算就让它按真实分数去竞争。预算本身来自
// DispatchTuning，可以在分组级别收紧（更在意成本）或放宽（更在意缓存命中）。
func applyStickyCostGate(score *ScoreBreakdown, req SelectRequest, channel ChannelCandidate, cheapest *float64) {
	if score == nil || score.Components.CacheAffinity <= 0 {
		return
	}
	if cheapest == nil || *cheapest <= 0 {
		// 分组里没有相对价格基准（只有一个候选或都没有价格），不做价格否决。
		return
	}
	cost := candidateCost(channel)
	if cost <= 0 || cost >= 999 {
		return
	}
	if costWithinPreferenceBudget(req.tuning(), cost, *cheapest) {
		return
	}
	score.Total -= score.Components.CacheAffinity
	score.Components.CacheAffinity = 0
}

func inflightPenalty(channel ChannelCandidate) float64 {
	// 上游并发 0 表示"不限"，此时不应给出最严重的拥塞扣分（那会让这类账号
	// 在评分里永远垫底）。用 EffectiveConcurrency 换算成实际在用的上限后再算
	// 占用率，已满的账号仍然是 -200。
	return -clamp(float64(channel.Inflight)/float64(EffectiveConcurrency(channel.MaxConcurrency)), 0, 1) * 200
}

func healthPenalty(channel ChannelCandidate) float64 {
	if channel.HealthStatus == HealthSuspect {
		return -150
	}
	return 0
}

func clamp(value, min, max float64) float64 {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}
