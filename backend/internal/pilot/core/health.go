package core

import "time"

// HealthDerivationInput 汇总一个账号在最近窗口内的失败特征，供 DeriveHealth 判定健康与冷却。
// 字段全部来自对 subpilot_events（真实请求回报）和 subpilot_probe_runs（探测）的聚合，
// 由 sync 层在快照刷新时算好后传入。这里保持纯函数，便于单测覆盖每种规则。
type HealthDerivationInput struct {
	// Enabled 是账号是否处于可调度的基础开关（Sub2API schedulable + SubPilot channel enabled）。
	// 为 false 时无论事件如何，都返回 HealthDisabled。
	Enabled bool
	// ConsecutiveFailures 是按时间倒序的最近事件中，连续失败次数（遇到 success 即清零）。
	ConsecutiveFailures int
	// LastErrorType 是最近一次失败事件的错误分类；无失败时为空。
	LastErrorType ErrorType
	// LastFailureAt 是 LastErrorType 对应的最近失败事件时间。
	LastFailureAt time.Time
}

// HealthDerivation 是 DeriveHealth 的输出。CooldownUntilMS 保留用于兼容旧 API，
// 当前策略始终返回 nil，不再按时间冷却。
type HealthDerivation struct {
	HealthStatus    HealthStatus
	CooldownUntilMS *int64
}

// DeriveHealth 根据账号基础开关与最近失败特征推导健康状态。
//
// 规则（与设计文档一致）：
//   - 基础开关关闭 → HealthDisabled，不参与调度。
//   - auth_error / quota_exhausted → HealthSuspect，等待成功探测恢复。
//   - rate_limited / overloaded → HealthSuspect，作为降级候选参与调度。
//   - timeout / network_error / server_error → HealthSuspect，等待成功探测恢复。
//   - 其余情况 → HealthHealthy。
//
// nowMS 由调用方注入（通常 core.NowMS()），便于测试用固定时间。
// 成功事件会在聚合层把 ConsecutiveFailures 清零，因此这里不需要显式处理"恢复"——
// 只要最近事件是成功，ConsecutiveFailures=0 且 LastErrorType 为空，自然回到 Healthy。
// "逐步恢复"通过健康等级和失败指标降权，不再使用按时间倒计时的冷却。
func DeriveHealth(in HealthDerivationInput, nowMS int64) HealthDerivation {
	if !in.Enabled {
		return HealthDerivation{HealthStatus: HealthDisabled}
	}

	switch in.LastErrorType {
	case ErrAuthError, ErrQuotaExhausted, ErrRateLimited, ErrOverloaded,
		ErrTimeout, ErrNetworkError, ErrServerError:
		return HealthDerivation{HealthStatus: HealthSuspect}
	}

	_ = nowMS // Keep the stable function signature used by snapshot builders.
	return HealthDerivation{HealthStatus: HealthHealthy}
}

// IsInCooldown 保留用于兼容旧调用方；调度器不再使用时间冷却筛选。
func IsInCooldown(cooldownMS *int64, nowMS int64) bool {
	return cooldownMS != nil && *cooldownMS > nowMS
}
