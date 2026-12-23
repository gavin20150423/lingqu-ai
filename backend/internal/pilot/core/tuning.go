package core

import "math"

// DispatchTuning 是"调度口味"的可调参数集合。
//
// 这些阈值原本散落在 scheduler.go 顶部的常量里，决定的是策略偏好而不是正确性：
// "成本优先愿意为质量让出多少分""缓存粘滞值多少钱""无证据账号能分到多少真实
// 流量"。这类取值在不同分组之间差别很大——三五个账号的小分组和几十个账号的
// 大分组，对"分散"与"缓存粘滞"的最优点完全不同；把它们钉死成全局常量，就是在
// 强迫所有分组接受同一套口味，也就是"一刀切"的根源。
//
// 约定：
//   - 零值 = 使用默认常量，所以未配置的分组行为与本改动之前完全一致；
//   - 所有取值经 EffectiveTuning 收敛到安全区间，写错配置不会把调度打坏；
//   - 只开放"策略偏好"。健康判定类阈值（连续失败几次算隔离、成功率门槛、
//     不限并发账号的兜底上限等）刻意不开放：那些是看板口径与安全边界，
//     必须全系统一致，不能按分组长相。
//
// 想表达"严格相等"（例如完全不允许价格带共享）时填 0.001 之类的小正数，
// 因为 0 本身代表"未配置"。
type DispatchTuning struct {
	// StableFirstCostTieQualityGap 是 stable_first 里"同质量档"的边界。档内
	// 才允许用价格分胜负。
	StableFirstCostTieQualityGap float64
	// BalancedCostQualityGap 是 balanced 里"质量档"的边界，也是该策略允许
	// 降级账号进入正常池的质量差上限。
	BalancedCostQualityGap float64
	// CostFirstDegradedQualityGap 是 cost_first 允许轻度降级账号参与成本竞争
	// 时，相对健康账号可让出的质量分。
	CostFirstDegradedQualityGap float64
	// DegradedFallbackQualityGap 是退化/兜底路径里"同一档"的边界；越小越
	// 只挑当前最不差的账号，越大越均匀分散。
	DegradedFallbackQualityGap float64
	// CostFirstBandRelativeTolerance 是"最便宜价格带"的相对宽度。带内的
	// 账号被认为同价，可以互相分担流量而不算成本损失。
	CostFirstBandRelativeTolerance float64
	// CostFirstBandQualityGap 限定最便宜价格带内还能比最好质量低多少分，
	// 防止用"更便宜"换来明显更差的账号。
	CostFirstBandQualityGap float64
	// TieSpreadQualityGap 是"可互相替换"的质量边界，决定同价同健康账号能
	// 分散到什么程度。
	TieSpreadQualityGap float64
	// OAuthPreferenceQualityGap 是 OAuth 偏好（prefer_healthy）允许让出的
	// 质量分。
	OAuthPreferenceQualityGap float64
	// StickyMaxAbsolutePremium 是"缓存粘滞仍然值得保留"的绝对溢价上限
	// （元 / 官方 USD）。
	StickyMaxAbsolutePremium float64
	// StickyMaxRelativePremium 是同一件事的相对上限（相对本组最便宜单价）。
	StickyMaxRelativePremium float64
	// UnobservedExplorationModulo 是常规探索比例：每 N 个请求放 1 个给
	// 没有真实请求证据的账号。
	UnobservedExplorationModulo int
	// UnobservedExplorationStarvedModulo 是"饥饿加速"下的探索比例。
	UnobservedExplorationStarvedModulo int
	// UnobservedExplorationStarvedWaitMS 是触发饥饿加速的等待时长。
	UnobservedExplorationStarvedWaitMS int64
	// QuarantinedCanaryModulo 是被隔离账号的金丝雀比例：每 N 个请求放行 1 个。
	QuarantinedCanaryModulo int
	// QuarantinedCanaryStarvedModulo 是金丝雀通道的"饥饿加速"比例：当某个
	// 金丝雀候选等得太久（复用 UnobservedExplorationStarvedWaitMS 这个"多久没
	// 轮到真实流量"的统一阈值）时，放行比例从 QuarantinedCanaryModulo 收紧到
	// 这个值。默认 16（约 6.25%），刻意比探索通道的加速档保守：金丝雀候选是
	// "真实请求刚刚失败过"的账号，放行比例越高，用户吃到失败的代价越大。
	QuarantinedCanaryStarvedModulo int
}

const (
	maxTuningQualityGap      = 2000.0
	maxTuningRelativeBand    = 1.0
	maxTuningAbsolutePremium = 10.0
	maxTuningModulo          = 4096
	maxTuningStarvedWaitMS   = int64(24 * 60 * 60 * 1000)
	// defaultStickyAbsolutePremium 与 stickyMaxAbsolutePremium 保持一致：
	// 粘滞价格门槛复用"绝对溢价 + 等价格容差"的同一口径。
	defaultStickyAbsolutePremium = stickyMaxAbsolutePremium + costEqualityAbsoluteTolerance
)

// EffectiveTuning 把"零值 = 未配置"的策略参数解析成一份可以直接使用的配置。
// 每个字段都独立收敛：只调一个旋钮时，其余字段仍然保持默认，不存在连坐。
func EffectiveTuning(t DispatchTuning) DispatchTuning {
	return DispatchTuning{
		StableFirstCostTieQualityGap:       tuneFloat(t.StableFirstCostTieQualityGap, stableFirstCostTieQualityGap, maxTuningQualityGap),
		BalancedCostQualityGap:             tuneFloat(t.BalancedCostQualityGap, balancedCostQualityGap, maxTuningQualityGap),
		CostFirstDegradedQualityGap:        tuneFloat(t.CostFirstDegradedQualityGap, costFirstDegradedQualityGap, maxTuningQualityGap),
		DegradedFallbackQualityGap:         tuneFloat(t.DegradedFallbackQualityGap, degradedFallbackQualityGap, maxTuningQualityGap),
		CostFirstBandRelativeTolerance:     tuneFloat(t.CostFirstBandRelativeTolerance, costFirstBandRelativeTolerance, maxTuningRelativeBand),
		CostFirstBandQualityGap:            tuneFloat(t.CostFirstBandQualityGap, costFirstBandQualityGap, maxTuningQualityGap),
		TieSpreadQualityGap:                tuneFloat(t.TieSpreadQualityGap, tieSpreadQualityGap, maxTuningQualityGap),
		OAuthPreferenceQualityGap:          tuneFloat(t.OAuthPreferenceQualityGap, oauthPreferenceQualityGap, maxTuningQualityGap),
		StickyMaxAbsolutePremium:           tuneFloat(t.StickyMaxAbsolutePremium, defaultStickyAbsolutePremium, maxTuningAbsolutePremium),
		StickyMaxRelativePremium:           tuneFloat(t.StickyMaxRelativePremium, stickyMaxRelativePremium, maxTuningRelativeBand),
		UnobservedExplorationModulo:        tuneInt(t.UnobservedExplorationModulo, unobservedExplorationModulo, 1, maxTuningModulo),
		UnobservedExplorationStarvedModulo: tuneInt(t.UnobservedExplorationStarvedModulo, unobservedExplorationStarvedModulo, 1, maxTuningModulo),
		UnobservedExplorationStarvedWaitMS: tuneInt64(t.UnobservedExplorationStarvedWaitMS, unobservedExplorationStarvedWaitMS, 1, maxTuningStarvedWaitMS),
		QuarantinedCanaryModulo:            tuneInt(t.QuarantinedCanaryModulo, quarantinedCanaryModulo, 1, maxTuningModulo),
		QuarantinedCanaryStarvedModulo:     tuneInt(t.QuarantinedCanaryStarvedModulo, quarantinedCanaryStarvedModulo, 1, maxTuningModulo),
	}
}

// tuning 返回本请求实际使用的调度参数。求值成本只是一次结构体拷贝与若干次
// 比较，相对于一次选择里的评分与排序可以忽略；好处是调用点全部只读一份快照，
// 中途不会出现"一半用旧值一半用新值"。
func (req SelectRequest) tuning() DispatchTuning {
	return EffectiveTuning(req.Policy.Tuning)
}

func tuneFloat(value, fallback, max float64) float64 {
	if value <= 0 || math.IsNaN(value) {
		return fallback
	}
	if math.IsInf(value, 1) || value > max {
		return max
	}
	return value
}

func tuneInt(value, fallback, min, max int) int {
	if value <= 0 {
		return fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func tuneInt64(value, fallback, min, max int64) int64 {
	if value <= 0 {
		return fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}
