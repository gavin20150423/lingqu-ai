package probe

import (
	"hash/fnv"
	"time"
)

// 探测节奏相关的档位。常规账号按渠道/全局配置的间隔探测；被移出候选池的账号
// 走加速重探，避免"探测通了却要等一整个周期才回到候选池"。
const (
	// probeMinimumInterval 是单个账号的探测下限，防止误配出低于调度器 tick 的
	// 间隔形成探测风暴。调度器 tick 默认 60s，所以更短的配置本身也不会更密。
	probeMinimumInterval = 30 * time.Second
	// probeRecoveryBaseInterval 是"最近一次观测为失败"的账号首次加速重探间隔。
	probeRecoveryBaseInterval = 60 * time.Second
	// probeRecoveryMaxInterval 限制加速重探的退避上限：持续失败的账号最终回到
	// 5 分钟一探，不会因为一直失败而永远高频探测。
	probeRecoveryMaxInterval = 5 * time.Minute
)

// recoveryProbeInterval 按连续失败次数做指数退避：1 次失败 60s、2 次 2m、3 次
// 4m，之后封顶 5m。恢复所需的探测通常 1～2 次就能确认，指数退避只用于挡住
// 长期不可用的账号。
func recoveryProbeInterval(failureStreak int) time.Duration {
	interval := probeRecoveryBaseInterval
	for i := 0; i < failureStreak-1 && interval < probeRecoveryMaxInterval; i++ {
		interval *= 2
	}
	if interval > probeRecoveryMaxInterval {
		return probeRecoveryMaxInterval
	}
	return interval
}

func ShouldProbe(now time.Time, account Account, group GroupConfig, manual bool) bool {
	return ShouldProbeWithJitter(now, account, group, 0, manual)
}

func ShouldProbeWithJitter(now time.Time, account Account, group GroupConfig, jitter time.Duration, manual bool) bool {
	if manual {
		return true
	}
	interval := account.ProbeInterval
	if interval <= 0 {
		interval = group.ProbeInterval
	}
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	if account.LastProbedAt.IsZero() {
		return true
	}
	interval += stableProbeJitter(account.ID, jitter)
	return !account.LastProbedAt.Add(interval).After(now.Add(probeScheduleTolerance(interval)))
}

func stableProbeJitter(accountID string, jitter time.Duration) time.Duration {
	if jitter <= 0 {
		return 0
	}
	unit := int64(time.Second)
	seconds := int64(jitter / time.Second)
	if seconds <= 0 {
		return 0
	}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(accountID))
	return time.Duration(int64(hash.Sum32())%(seconds+1)) * time.Duration(unit)
}

func probeScheduleTolerance(interval time.Duration) time.Duration {
	if interval <= 0 {
		return 0
	}
	tolerance := interval / 10
	if tolerance > 5*time.Second {
		return 5 * time.Second
	}
	return tolerance
}
