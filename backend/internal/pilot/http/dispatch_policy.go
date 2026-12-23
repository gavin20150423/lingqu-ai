package httpapi

import (
	"math"
	"path"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

const (
	defaultAdaptiveTimeoutMinMS  int64   = 1_500
	defaultAdaptiveTimeoutMaxMS  int64   = 30_000
	defaultAdaptiveTimeoutFactor float64 = 2
	// 所有平台统一的单次尝试下限。上游的"首字延迟"与平台无关：
	// OpenAI 的首输出保护本身就需要 30 秒起步，而 Anthropic/Gemini 过去没有
	// 这个下限，自适应包络会把健康账号压到 ~1.8 秒，于是正常的慢首字被当成
	// 超时主动取消，表现为「切号切得飞快、请求莫名其妙被取消」。
	// 总预算仍然是权威上限（见 selectedAttemptTimeoutMS 的收口），
	// 但收口只把单次信封压到"管理员显式配置的总预算"，不再按"剩余预算"
	// 把它压成注定超时的短信封（见 selectedAttemptTimeoutMS 的说明）。
	minimumAttemptTimeoutMS int64 = 30_000
)

func applyDispatchPolicy(req selectRequest, config GroupConfigDTO, candidates []core.ChannelCandidate) selectRequest {
	policy := resolveModelDispatchPolicy(config.DispatchModelPolicies, req.Model)
	if req.MaxAttempts <= 0 {
		req.MaxAttempts = firstPositiveInt(policy.MaxAttempts, config.DispatchMaxAttempts)
	}
	if req.RetryBudgetMS <= 0 {
		configuredBudgetMS := firstPositiveInt64(policy.RetryBudgetMS, configuredRetryBudget(config, req.Model))
		if configuredBudgetMS > 0 {
			// The configured budget limits the complete failover sequence. Adaptive
			// latency only shapes each account attempt and must not collapse this
			// total budget, otherwise the first timeout also prevents retry_next.
			req.RetryBudgetMS = configuredBudgetMS
		} else if adaptiveTimeoutEnabled(config) && !isImageDispatchModel(req.Model) {
			// 自适应包络只描述"一次尝试"的合理上限。总预算必须覆盖策略允许的
			// 全部尝试：两者取同一个值的话，第一次 30s 超时就会把预算清零，
			// 后续账号连一次 retry_next 都拿不到（max_attempts 形同虚设），
			// 表现为"明明还有健康账号，请求却直接失败"。这里把包络按尝试次数
			// 放大，并由 maxDispatchRetryBudget 收口。
			req.RetryBudgetMS = retryEnvelopeTotalMS(adaptiveRetryBudgetMS(config, candidates), req.MaxAttempts)
		} else {
			req.RetryBudgetMS = configuredBudgetMS
		}
	}
	return req
}

// retryEnvelopeTotalMS 把"一次尝试"的自适应包络放大成整个失败切换序列的总预算。
//
// 单次尝试信封由 selectedAttemptTimeoutMS 按账号 P95 计算，并且不低
// 于 minimumAttemptTimeoutMS；总预算如果和它相等，第一次尝试把信封用满
// （例如上游一直不出首字直到超时）就会同时把总预算耗光，retry_next 永远不会
// 发生。按策略允许的尝试次数放大后，第 k 次尝试仍有完整的单次信封可用。
func retryEnvelopeTotalMS(envelopeMS int64, maxAttempts int) int64 {
	if envelopeMS <= 0 {
		return 0
	}
	if envelopeMS < minimumAttemptTimeoutMS {
		envelopeMS = minimumAttemptTimeoutMS
	}
	attempts := maxAttempts
	if attempts <= 0 {
		attempts = defaultDispatchMaxAttempts
	}
	if attempts > maxDispatchMaxAttempts {
		attempts = maxDispatchMaxAttempts
	}
	totalMS := envelopeMS * int64(attempts)
	if limitMS := maxDispatchRetryBudget.Milliseconds(); totalMS > limitMS {
		totalMS = limitMS
	}
	return totalMS
}

func adaptiveTimeoutEnabled(config GroupConfigDTO) bool {
	if config.DispatchAdaptiveTimeoutConfigured {
		return config.DispatchAdaptiveTimeout
	}
	if config.DispatchAdaptiveTimeout {
		return true
	}
	// Existing groups predate the setting. Treat a completely absent adaptive
	// policy as enabled so upgraded installations improve immediately; an
	// explicit UI setting persists bounds/factor and can then disable it.
	return config.DispatchAdaptiveTimeoutMinMS == 0 &&
		config.DispatchAdaptiveTimeoutMaxMS == 0 &&
		config.DispatchAdaptiveTimeoutFactor == 0 &&
		config.DispatchRetryBudgetMS == 0 &&
		config.DispatchImageRetryBudgetMS == 0
}

func resolveModelDispatchPolicy(policies []DispatchModelPolicyDTO, model string) DispatchModelPolicyDTO {
	model = strings.ToLower(strings.TrimSpace(model))
	for _, policy := range policies {
		pattern := strings.ToLower(strings.TrimSpace(policy.Pattern))
		if pattern == "" {
			continue
		}
		matched, err := path.Match(pattern, model)
		if err == nil && matched {
			return policy
		}
	}
	return DispatchModelPolicyDTO{}
}

func configuredRetryBudget(config GroupConfigDTO, model string) int64 {
	if isImageDispatchModel(model) && config.DispatchImageRetryBudgetMS > 0 {
		return config.DispatchImageRetryBudgetMS
	}
	return config.DispatchRetryBudgetMS
}

func adaptiveRetryBudgetMS(config GroupConfigDTO, candidates []core.ChannelCandidate) int64 {
	// TTFTP90MS is the compatibility field name; the snapshot loader now
	// populates it with each channel's observed P95 latency.
	//
	// The value is the *slowest* enabled candidate, not the fastest. This is the
	// total envelope for the whole failover sequence, so sizing it from the
	// quickest candidate collapses the budget onto whichever account happens to
	// be fastest and then kills every slower attempt at the envelope: a slow but
	// healthy account looks like "the request was cancelled", which is what made
	// failover churn. The per-attempt adaptive timeout already keeps the quick
	// accounts quick; the envelope only has to cover the worst realistic attempt.
	observedP95MS := 0
	for _, candidate := range candidates {
		if !candidate.Enabled || candidate.TTFTP90MS == nil || *candidate.TTFTP90MS <= 0 {
			continue
		}
		if *candidate.TTFTP90MS > observedP95MS {
			observedP95MS = *candidate.TTFTP90MS
		}
	}
	if observedP95MS == 0 {
		return 0
	}
	factor := config.DispatchAdaptiveTimeoutFactor
	if factor <= 0 {
		factor = defaultAdaptiveTimeoutFactor
	}
	minMS := config.DispatchAdaptiveTimeoutMinMS
	if minMS <= 0 {
		minMS = defaultAdaptiveTimeoutMinMS
	}
	maxMS := config.DispatchAdaptiveTimeoutMaxMS
	if maxMS <= 0 {
		maxMS = defaultAdaptiveTimeoutMaxMS
	}
	if maxMS < minMS {
		maxMS = minMS
	}
	budgetMS := int64(math.Ceil(float64(observedP95MS) * factor))
	if budgetMS < minMS {
		budgetMS = minMS
	}
	if budgetMS > maxMS {
		budgetMS = maxMS
	}
	return budgetMS
}

// selectedAttemptTimeoutMS 计算单个账号这一次尝试的超时信封。
// 口径：先按该账号自己的 P95 首字延迟自适应，再抬到统一的单次尝试下限，
// 最后被本次请求的**总**重试预算收口。
//
// 这里刻意收口在"总预算"而不是"剩余预算"上。总预算在整个失败切换序列里是
// 稳定值，所以第 k 次尝试拿到的信封和第 1 次一致，调用方可以据此预期。
// 用剩余预算收口会制造一个真实的极端场景：容量紧张时请求可能先在 no_channel
// 上等掉大半预算（no_channel 不消耗尝试次数，等待时间可以很长），等真的拿到
// 一个健康账号时剩余预算只剩几秒，于是这次尝试带着注定超时的信封被派出去，
// 超时还会被记成这个账号的真实失败。收口只压到"管理员显式配置的总预算"：
// 显式配了 12 秒总预算的分组仍然只拿到 12 秒信封，不会被悄悄放宽成 30 秒。
func selectedAttemptTimeoutMS(config GroupConfigDTO, model string, candidate core.ChannelCandidate, totalBudgetMS int64) int64 {
	if !adaptiveTimeoutEnabled(config) || isImageDispatchModel(model) || candidate.TTFTP90MS == nil || *candidate.TTFTP90MS <= 0 {
		return 0
	}
	budgetMS := adaptiveRetryBudgetMS(config, []core.ChannelCandidate{candidate})
	if budgetMS > 0 && budgetMS < minimumAttemptTimeoutMS {
		budgetMS = minimumAttemptTimeoutMS
	}
	if totalBudgetMS > 0 && budgetMS > totalBudgetMS {
		budgetMS = totalBudgetMS
	}
	return budgetMS
}

func normalizeGroupDispatchPolicy(config GroupConfigDTO) GroupConfigDTO {
	config.DispatchTuning = normalizeDispatchTuning(config.DispatchTuning)
	config.DispatchMaxAttempts = clampInt(config.DispatchMaxAttempts, 0, maxDispatchMaxAttempts)
	config.DispatchRetryBudgetMS = clampInt64(config.DispatchRetryBudgetMS, 0, maxDispatchRetryBudget.Milliseconds())
	config.DispatchImageRetryBudgetMS = clampInt64(config.DispatchImageRetryBudgetMS, 0, maxDispatchRetryBudget.Milliseconds())
	config.DispatchAdaptiveTimeoutMinMS = clampInt64(config.DispatchAdaptiveTimeoutMinMS, 0, maxDispatchRetryBudget.Milliseconds())
	config.DispatchAdaptiveTimeoutMaxMS = clampInt64(config.DispatchAdaptiveTimeoutMaxMS, 0, maxDispatchRetryBudget.Milliseconds())
	if config.DispatchAdaptiveTimeoutFactor < 0 {
		config.DispatchAdaptiveTimeoutFactor = 0
	}
	if config.DispatchAdaptiveTimeoutFactor > 10 {
		config.DispatchAdaptiveTimeoutFactor = 10
	}
	policies := make([]DispatchModelPolicyDTO, 0, len(config.DispatchModelPolicies))
	for _, policy := range config.DispatchModelPolicies {
		policy.Pattern = strings.TrimSpace(policy.Pattern)
		if policy.Pattern == "" {
			continue
		}
		if _, err := path.Match(strings.ToLower(policy.Pattern), "model"); err != nil {
			continue
		}
		policy.MaxAttempts = clampInt(policy.MaxAttempts, 0, maxDispatchMaxAttempts)
		policy.RetryBudgetMS = clampInt64(policy.RetryBudgetMS, 0, maxDispatchRetryBudget.Milliseconds())
		policies = append(policies, policy)
		if len(policies) == 20 {
			break
		}
	}
	config.DispatchModelPolicies = policies
	return config
}

// dispatchTuningFromDTO 把分组配置里的调度口味覆盖翻译成 core 侧参数。
//
// 没配置（nil）或某个旋钮没设置（指针为 nil）时保留零值，交给
// core.EffectiveTuning 填默认——默认值就是本改动之前的硬编码常量，所以
// "什么都不配"的分组行为与过去逐字节一致。
func dispatchTuningFromDTO(dto *DispatchTuningDTO) core.DispatchTuning {
	if dto == nil {
		return core.DispatchTuning{}
	}
	return core.DispatchTuning{
		StableFirstCostTieQualityGap:       floatFromPtr(dto.StableFirstCostTieQualityGap),
		BalancedCostQualityGap:             floatFromPtr(dto.BalancedCostQualityGap),
		CostFirstDegradedQualityGap:        floatFromPtr(dto.CostFirstDegradedQualityGap),
		DegradedFallbackQualityGap:         floatFromPtr(dto.DegradedFallbackQualityGap),
		CostFirstBandRelativeTolerance:     floatFromPtr(dto.CostFirstBandRelativeTolerance),
		CostFirstBandQualityGap:            floatFromPtr(dto.CostFirstBandQualityGap),
		TieSpreadQualityGap:                floatFromPtr(dto.TieSpreadQualityGap),
		OAuthPreferenceQualityGap:          floatFromPtr(dto.OAuthPreferenceQualityGap),
		StickyMaxAbsolutePremium:           floatFromPtr(dto.StickyMaxAbsolutePremium),
		StickyMaxRelativePremium:           floatFromPtr(dto.StickyMaxRelativePremium),
		UnobservedExplorationModulo:        intFromPtr(dto.UnobservedExplorationModulo),
		UnobservedExplorationStarvedModulo: intFromPtr(dto.UnobservedExplorationStarvedModulo),
		UnobservedExplorationStarvedWaitMS: int64FromPtr(dto.UnobservedExplorationStarvedWaitMS),
		QuarantinedCanaryModulo:            intFromPtr(dto.QuarantinedCanaryModulo),
		QuarantinedCanaryStarvedModulo:     intFromPtr(dto.QuarantinedCanaryStarvedModulo),
	}
}

// normalizeDispatchTuning 让保存下来的配置和真正生效的值一致：所有非法取值
// （负数、NaN、超大比例）都会被收敛到 core 侧允许的区间后再落库，而不是等到
// 调度时才发现被静默忽略。空对象 `{}` 表示清空覆盖、回到系统默认，因此返回 nil。
func normalizeDispatchTuning(dto *DispatchTuningDTO) *DispatchTuningDTO {
	if dto == nil {
		return nil
	}
	effective := core.EffectiveTuning(dispatchTuningFromDTO(dto))
	normalized := DispatchTuningDTO{}
	setFloat := func(target **float64, source *float64, value float64) {
		if source == nil {
			return
		}
		resolved := value
		*target = &resolved
	}
	setInt := func(target **int, source *int, value int) {
		if source == nil {
			return
		}
		resolved := value
		*target = &resolved
	}
	setInt64 := func(target **int64, source *int64, value int64) {
		if source == nil {
			return
		}
		resolved := value
		*target = &resolved
	}
	setFloat(&normalized.StableFirstCostTieQualityGap, dto.StableFirstCostTieQualityGap, effective.StableFirstCostTieQualityGap)
	setFloat(&normalized.BalancedCostQualityGap, dto.BalancedCostQualityGap, effective.BalancedCostQualityGap)
	setFloat(&normalized.CostFirstDegradedQualityGap, dto.CostFirstDegradedQualityGap, effective.CostFirstDegradedQualityGap)
	setFloat(&normalized.DegradedFallbackQualityGap, dto.DegradedFallbackQualityGap, effective.DegradedFallbackQualityGap)
	setFloat(&normalized.CostFirstBandRelativeTolerance, dto.CostFirstBandRelativeTolerance, effective.CostFirstBandRelativeTolerance)
	setFloat(&normalized.CostFirstBandQualityGap, dto.CostFirstBandQualityGap, effective.CostFirstBandQualityGap)
	setFloat(&normalized.TieSpreadQualityGap, dto.TieSpreadQualityGap, effective.TieSpreadQualityGap)
	setFloat(&normalized.OAuthPreferenceQualityGap, dto.OAuthPreferenceQualityGap, effective.OAuthPreferenceQualityGap)
	setFloat(&normalized.StickyMaxAbsolutePremium, dto.StickyMaxAbsolutePremium, effective.StickyMaxAbsolutePremium)
	setFloat(&normalized.StickyMaxRelativePremium, dto.StickyMaxRelativePremium, effective.StickyMaxRelativePremium)
	setInt(&normalized.UnobservedExplorationModulo, dto.UnobservedExplorationModulo, effective.UnobservedExplorationModulo)
	setInt(&normalized.UnobservedExplorationStarvedModulo, dto.UnobservedExplorationStarvedModulo, effective.UnobservedExplorationStarvedModulo)
	setInt64(&normalized.UnobservedExplorationStarvedWaitMS, dto.UnobservedExplorationStarvedWaitMS, effective.UnobservedExplorationStarvedWaitMS)
	setInt(&normalized.QuarantinedCanaryModulo, dto.QuarantinedCanaryModulo, effective.QuarantinedCanaryModulo)
	setInt(&normalized.QuarantinedCanaryStarvedModulo, dto.QuarantinedCanaryStarvedModulo, effective.QuarantinedCanaryStarvedModulo)
	if normalized == (DispatchTuningDTO{}) {
		return nil
	}
	return &normalized
}

func floatFromPtr(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

func intFromPtr(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

func int64FromPtr(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func firstPositiveInt(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func firstPositiveInt64(values ...int64) int64 {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func clampInt(value, minValue, maxValue int) int {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

func clampInt64(value, minValue, maxValue int64) int64 {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}
