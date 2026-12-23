package core

import (
	"testing"
	"time"
)

func TestDeriveHealthDisabledWhenBaseSwitchOff(t *testing.T) {
	got := DeriveHealth(HealthDerivationInput{Enabled: false, LastErrorType: ErrAuthError}, 1_000_000)
	if got.HealthStatus != HealthDisabled || got.CooldownUntilMS != nil {
		t.Fatalf("disabled base switch should override everything: %+v", got)
	}
}

func TestDeriveHealthMarksAuthAndQuotaAsSuspectWithoutCooldown(t *testing.T) {
	now := int64(1_000_000)
	for _, et := range []ErrorType{ErrAuthError, ErrQuotaExhausted} {
		got := DeriveHealth(HealthDerivationInput{Enabled: true, ConsecutiveFailures: 1, LastErrorType: et}, now)
		if got.HealthStatus != HealthSuspect || got.CooldownUntilMS != nil {
			t.Fatalf("%s should be suspect without cooldown, got %+v", et, got)
		}
	}
}

func TestDeriveHealthMarksRateLimitedAndOverloadedAsSuspectWithoutCooldown(t *testing.T) {
	now := int64(2_000_000)
	for _, et := range []ErrorType{ErrRateLimited, ErrOverloaded} {
		got := DeriveHealth(HealthDerivationInput{Enabled: true, ConsecutiveFailures: 1, LastErrorType: et}, now)
		if got.HealthStatus != HealthSuspect {
			t.Fatalf("%s should be suspect, got %s", et, got.HealthStatus)
		}
		if got.CooldownUntilMS != nil {
			t.Fatalf("%s should not set cooldown, got %v", et, got.CooldownUntilMS)
		}
	}
}

func TestDeriveHealthMarksTransientErrorsImmediately(t *testing.T) {
	now := int64(3_000_000)
	// 不再按失败次数启动定时冷却；恢复资格由探测结果决定。
	got := DeriveHealth(HealthDerivationInput{Enabled: true, ConsecutiveFailures: 2, LastErrorType: ErrTimeout}, now)
	if got.HealthStatus != HealthSuspect || got.CooldownUntilMS != nil {
		t.Fatalf("transient error should be suspect without cooldown: %+v", got)
	}

	got = DeriveHealth(HealthDerivationInput{Enabled: true, ConsecutiveFailures: 3, LastErrorType: ErrTimeout}, now)
	if got.HealthStatus != HealthSuspect || got.CooldownUntilMS != nil {
		t.Fatalf("at threshold should remain suspect without cooldown: %+v", got)
	}
}

func TestDeriveHealthSuccessClearsFailures(t *testing.T) {
	now := int64(4_000_000)
	// 聚合层在遇到 success 时会把 ConsecutiveFailures 清零、LastErrorType 清空，
	// 因此 DeriveHealth 看到 0 失败 + 空错误类型 → 健康。这模拟"恢复"。
	got := DeriveHealth(HealthDerivationInput{Enabled: true, ConsecutiveFailures: 0, LastErrorType: ""}, now)
	if got.HealthStatus != HealthHealthy || got.CooldownUntilMS != nil {
		t.Fatalf("after success should be healthy: %+v", got)
	}
}

func TestIsInCooldown(t *testing.T) {
	if IsInCooldown(nil, 1000) {
		t.Fatal("nil cooldown should not be in cooldown")
	}
	if IsInCooldown(int64Ptr(500), 1000) {
		t.Fatal("expired cooldown should not be in cooldown")
	}
	if !IsInCooldown(int64Ptr(2000), 1000) {
		t.Fatal("future cooldown should be in cooldown")
	}
}

// TestSelectSkipsAccountInCooldown 证明冷却中的账号不会被选中。
func TestSelectSkipsAccountInCooldown(t *testing.T) {
	coolingDown := with(baseCandidate("cooling"), func(c *ChannelCandidate) {
		c.CooldownUntilMS = int64Ptr(NowMS() + 60_000)
		c.HealthStatus = HealthSuspect
	})
	healthy := baseCandidate("healthy")

	result := SelectChannel(baseRequest(healthy, coolingDown))

	if result.AccountID != "healthy" {
		t.Fatalf("selected %q, want healthy (cooling account must be skipped)", result.AccountID)
	}
	if result.Details.SkippedByReason["cooldown"] != 0 {
		t.Fatalf("cooldown skip count = %d, want 0", result.Details.SkippedByReason["cooldown"])
	}
}

// TestSelectAvoidsAccountWithConsecutiveFailures 证明连续失败账号在评分上被压低，
// 即便它没进入冷却，也会因为 ConsecutiveFailures 高而稳定性分骤降，不被优先选择。
func TestSelectAvoidsAccountWithConsecutiveFailures(t *testing.T) {
	failing := with(baseCandidate("failing"), func(c *ChannelCandidate) {
		c.ConsecutiveFailures = 4
		c.SuccessRate24h = 0.80
		c.ErrorRate24h = 0.20
	})
	stable := baseCandidate("stable")

	result := SelectChannel(baseRequest(failing, stable))

	if result.AccountID != "stable" {
		t.Fatalf("selected %q, want stable (account with consecutive failures must be deprioritized)", result.AccountID)
	}
}

// TestSelectForcedAccountFallsBackToSmartWhenUnavailable 证明强制账号被冷却（不可用）时，
// 在 forced_fallback=smart 下应自动选择其他健康账号，而不是返回 no_channel。
func TestSelectForcedAccountFallsBackToSmartWhenUnavailable(t *testing.T) {
	forcedAndCooling := with(baseCandidate("forced-cooling"), func(c *ChannelCandidate) {
		c.CooldownUntilMS = int64Ptr(NowMS() + 60_000)
		c.HealthStatus = HealthSuspect
	})
	healthy := baseCandidate("healthy")

	req := baseRequest(forcedAndCooling, healthy)
	req.Policy.ForcedAccountID = "forced-cooling"
	// forced fallback=smart 时，强制账号不在候选里（被过滤），应回退到智能调度选 healthy。
	// 注意：core.SelectChannel 的强制账号逻辑会在 filtered 候选里找，找不到时若 fallback!=reject
	// 则继续走正常评分。这里 forced-cooling 因冷却被 filterCandidates 跳过，故落到 healthy。

	result := SelectChannel(req)

	if result.Decision != DecisionSelected || result.AccountID != "healthy" {
		t.Fatalf("forced account in cooldown with smart fallback should select healthy: %+v", result)
	}
}

// TestExpiredCooldownAllowsSelection 证明冷却到期后账号重新可被选择。
func TestExpiredCooldownAllowsSelection(t *testing.T) {
	expired := with(baseCandidate("expired"), func(c *ChannelCandidate) {
		c.CooldownUntilMS = int64Ptr(NowMS() - 10_000) // 已过期
		c.HealthStatus = HealthSuspect
		c.ProbeRecoveryReady = true
	})
	result := SelectChannel(baseRequest(expired))
	if result.AccountID != "expired" {
		t.Fatalf("expired cooldown should allow selection, got %+v", result)
	}
}

func TestDeriveHealthDoesNotCreateCooldownFromLastFailureAt(t *testing.T) {
	eventAt := time.Now().Add(-3 * time.Minute)
	now := time.Now().UnixMilli()

	got := DeriveHealth(HealthDerivationInput{
		Enabled: true, LastErrorType: ErrRateLimited, LastFailureAt: eventAt,
	}, now)

	if got.HealthStatus != HealthSuspect || got.CooldownUntilMS != nil {
		t.Fatalf("failure timestamp must not create a cooldown: %+v", got)
	}
}

func TestDeriveHealthAuthAndQuotaDoNotWaitForTimer(t *testing.T) {
	eventAt := time.Now().Add(-70 * time.Minute)
	now := time.Now().UnixMilli()
	for _, errorType := range []ErrorType{ErrAuthError, ErrQuotaExhausted} {
		t.Run(string(errorType), func(t *testing.T) {
			got := DeriveHealth(HealthDerivationInput{
				Enabled: true, LastErrorType: errorType, LastFailureAt: eventAt,
			}, now)

			if got.HealthStatus != HealthSuspect {
				t.Fatalf("%s should be suspect regardless of elapsed time, got %s", errorType, got.HealthStatus)
			}
			if got.CooldownUntilMS != nil {
				t.Fatalf("expired %s cooldown should be cleared, got %v", errorType, got.CooldownUntilMS)
			}
		})
	}
}

func TestExpiredAuthCooldownUsesLastResortUntilProbeRecovery(t *testing.T) {
	now := time.Now().UnixMilli()
	health := DeriveHealth(HealthDerivationInput{
		Enabled:       true,
		LastErrorType: ErrAuthError,
		LastFailureAt: time.UnixMilli(now).Add(-70 * time.Minute),
	}, now)
	candidate := with(baseCandidate("expired-auth"), func(c *ChannelCandidate) {
		c.HealthStatus = health.HealthStatus
		c.CooldownUntilMS = health.CooldownUntilMS
		c.ProbeRecoveryReady = false
	})

	result := SelectChannel(baseRequest(candidate))

	if result.Decision != DecisionSelected || result.Reason != ReasonLastResort || result.AccountID != candidate.AccountID {
		t.Fatalf("expired auth cooldown should be selected only as last resort, got %+v", result)
	}
	if result.Details.SkippedByReason["disabled"] != 0 || result.Details.SkippedByReason["awaiting_probe_recovery"] != 1 {
		t.Fatalf("expired auth cooldown should pass hard eligibility and wait for probe recovery: %+v", result.Details.SkippedByReason)
	}
}

func TestDeriveHealthRecentRateLimitedHasNoCooldown(t *testing.T) {
	eventAt := time.Now().Add(-30 * time.Second)
	now := time.Now().UnixMilli()

	got := DeriveHealth(HealthDerivationInput{
		Enabled: true, LastErrorType: ErrRateLimited, LastFailureAt: eventAt,
	}, now)

	if got.HealthStatus != HealthSuspect || got.CooldownUntilMS != nil {
		t.Fatalf("recent rate_limited should be suspect without cooldown: %+v", got)
	}
}

func TestDeriveHealthWithNoFailureAtHasNoCooldown(t *testing.T) {
	now := int64(5_000_000)
	got := DeriveHealth(HealthDerivationInput{
		Enabled: true, LastErrorType: ErrRateLimited,
	}, now)

	if got.HealthStatus != HealthSuspect || got.CooldownUntilMS != nil {
		t.Fatalf("missing failure timestamp should not create cooldown: %+v", got)
	}
}
