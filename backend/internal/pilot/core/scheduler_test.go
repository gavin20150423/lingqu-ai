package core

import (
	"fmt"
	"testing"
)

func baseCandidate(id string) ChannelCandidate {
	return ChannelCandidate{
		AccountID:             id,
		Name:                  id,
		Platform:              "openai",
		GroupIDs:              []string{"speed"},
		Enabled:               true,
		HealthStatus:          HealthHealthy,
		MaxConcurrency:        10,
		Inflight:              0,
		ManualPriority:        0,
		CostCNYPerOfficialUSD: floatPtr(0.08),
		Requests24h:           100,
		SuccessRate24h:        0.99,
		ErrorRate24h:          0.01,
		ConsecutiveFailures:   0,
		TTFTP50MS:             intPtr(1000),
		TTFTP90MS:             intPtr(1500),
		LastSuccessAgeMS:      int64Ptr(60_000),
	}
}

func baseRequest(candidates ...ChannelCandidate) SelectRequest {
	return SelectRequest{
		RequestID:           "req_1",
		Platform:            "openai",
		GroupID:             "speed",
		Model:               "gpt-5.5",
		MaxAcceptableTTFTMS: 2500,
		Candidates:          candidates,
		Policy: SelectPolicy{
			ForcedFallback: "smart",
			StickyTTLMS:    86_400_000,
		},
	}
}

func TestSelectFiltersByPlatformAndGroup(t *testing.T) {
	result := SelectChannel(baseRequest(
		baseCandidate("speed-openai"),
		with(baseCandidate("stable-openai"), func(c *ChannelCandidate) { c.GroupIDs = []string{"stable"} }),
		with(baseCandidate("speed-claude"), func(c *ChannelCandidate) { c.Platform = "anthropic" }),
	))

	if result.Decision != DecisionSelected || result.AccountID != "speed-openai" {
		t.Fatalf("selected account = %q decision=%q", result.AccountID, result.Decision)
	}
	if result.Details.SkippedByReason["group_mismatch"] != 1 {
		t.Fatalf("group mismatch skips = %d", result.Details.SkippedByReason["group_mismatch"])
	}
	if result.Details.SkippedByReason["platform_mismatch"] != 1 {
		t.Fatalf("platform mismatch skips = %d", result.Details.SkippedByReason["platform_mismatch"])
	}
}

func TestSelectFiltersUnsupportedModels(t *testing.T) {
	unsupported := with(baseCandidate("unsupported"), func(c *ChannelCandidate) {
		c.ModelPatterns = []string{"claude-opus-4-6", "claude-sonnet-*"}
	})
	supported := with(baseCandidate("supported"), func(c *ChannelCandidate) {
		c.ModelPatterns = []string{"gpt-5.*"}
	})
	req := baseRequest(unsupported, supported)
	req.Model = "gpt-5.5"

	result := SelectChannel(req)

	if result.AccountID != "supported" {
		t.Fatalf("selected account = %q, want supported", result.AccountID)
	}
	if result.Details.SkippedByReason["model_unsupported"] != 1 {
		t.Fatalf("model unsupported skips = %d", result.Details.SkippedByReason["model_unsupported"])
	}
}

func TestSelectStrictForcedAccountDoesNotFallbackWhenModelUnsupported(t *testing.T) {
	forced := with(baseCandidate("forced"), func(c *ChannelCandidate) {
		c.ModelPatterns = []string{"claude-opus-4-6"}
	})
	fallback := with(baseCandidate("fallback"), func(c *ChannelCandidate) {
		c.ModelPatterns = []string{"claude-fable-5"}
	})
	req := baseRequest(forced, fallback)
	req.Model = "claude-fable-5"
	req.Policy.ForcedAccountID = "forced"
	req.Policy.ForcedFallback = "reject"

	result := SelectChannel(req)

	if result.Decision != DecisionNoChannel || result.Reason != ReasonForcedAccountUnavailable {
		t.Fatalf("result = %+v", result)
	}
	if result.Details.SkippedByReason["model_unsupported"] != 1 {
		t.Fatalf("model unsupported skips = %d", result.Details.SkippedByReason["model_unsupported"])
	}
}

func TestSelectStrictForcedAccountUsesLastResortWhenSoftBlocked(t *testing.T) {
	forced := with(baseCandidate("forced"), func(c *ChannelCandidate) {
		c.CooldownUntilMS = int64Ptr(NowMS() + 60_000)
		c.HealthStatus = HealthSuspect
	})
	fallback := baseCandidate("fallback")
	req := baseRequest(forced, fallback)
	req.Policy.ForcedAccountID = "forced"
	req.Policy.ForcedFallback = "reject"

	result := SelectChannel(req)

	if result.Decision != DecisionSelected || result.Reason != ReasonLastResort || result.AccountID != "forced" {
		t.Fatalf("result = %+v, want strict forced account as last resort", result)
	}
	if result.Details.SkippedByReason["cooldown"] != 0 {
		t.Fatalf("cooldown skips = %d, want 0", result.Details.SkippedByReason["cooldown"])
	}
}

func TestSelectStrictForcedAccountStillRejectsRealCapacityExhaustion(t *testing.T) {
	forced := with(baseCandidate("forced"), func(c *ChannelCandidate) {
		c.MaxConcurrency = 1
		c.Inflight = 1
	})
	fallback := baseCandidate("fallback")
	req := baseRequest(forced, fallback)
	req.Policy.ForcedAccountID = "forced"
	req.Policy.ForcedFallback = "reject"

	result := SelectChannel(req)

	if result.Decision != DecisionNoChannel || result.Reason != ReasonForcedAccountUnavailable {
		t.Fatalf("result = %+v", result)
	}
}

func TestSelectPrioritizesStabilityAboveLatencyAndCost(t *testing.T) {
	stableSlow := with(baseCandidate("stable-slow-expensive"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.12)
		c.SuccessRate24h = 0.995
		c.ErrorRate24h = 0.005
		c.TTFTP50MS = intPtr(1900)
		c.TTFTP90MS = intPtr(2400)
	})
	flakyFastCheap := with(baseCandidate("flaky-fast-cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.SuccessRate24h = 0.91
		c.ErrorRate24h = 0.09
		c.TTFTP50MS = intPtr(400)
		c.TTFTP90MS = intPtr(600)
	})

	result := SelectChannel(baseRequest(flakyFastCheap, stableSlow))

	if result.AccountID != "stable-slow-expensive" {
		t.Fatalf("selected %q, want stable-slow-expensive", result.AccountID)
	}
	if len(result.Details.Scores) < 2 {
		t.Fatalf("expected score breakdown for both candidates")
	}
	scores := map[string]ScoreBreakdown{}
	for _, score := range result.Details.Scores {
		scores[score.AccountID] = score
	}
	if scores["stable-slow-expensive"].Components.Stability <= scores["flaky-fast-cheap"].Components.Stability {
		t.Fatalf("stable channel did not get higher stability score: %+v", result.Details.Scores)
	}
}

func TestSelectPrioritizesRecentRecoveryOverOldFailures(t *testing.T) {
	recentlyBroken := with(baseCandidate("recently-broken"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 12, Successes: 6, Failures: 6, DegradedSuccesses: 4}
		c.Metrics30m = WindowMetrics{Requests: 60, Successes: 48, Failures: 12, DegradedSuccesses: 20}
		c.Metrics24h = WindowMetrics{Requests: 1600, Successes: 1584, Failures: 16, DegradedSuccesses: 40}
		c.SuccessRate24h = 0.99
		c.ErrorRate24h = 0.01
	})
	recentlyRecovered := with(baseCandidate("recently-recovered"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 10, Failures: 0, DegradedSuccesses: 0}
		c.Metrics30m = WindowMetrics{Requests: 70, Successes: 70, Failures: 0, DegradedSuccesses: 0}
		c.Metrics24h = WindowMetrics{Requests: 500, Successes: 400, Failures: 100, DegradedSuccesses: 0}
		c.SuccessRate24h = 0.80
		c.ErrorRate24h = 0.20
	})

	result := SelectChannel(baseRequest(recentlyBroken, recentlyRecovered))

	if result.AccountID != "recently-recovered" {
		t.Fatalf("selected %q, want recently-recovered; scores=%+v", result.AccountID, result.Details.Scores)
	}
}

func TestSuccessfulRecoveryProbePromotesOldFailureWindowToDegraded(t *testing.T) {
	candidate := with(baseCandidate("recovered-by-probe"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 2, Failures: 8}
		c.Metrics30m = WindowMetrics{Requests: 20, Successes: 8, Failures: 12}
		c.ProbeRecoveryReady = true
	})

	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade != CandidateHealthDegraded {
		t.Fatalf("grade = %q, want degraded while old failures age out", grade)
	}
}

func TestSuccessfulRecoveryProbePromotesSuspectAccountToDegradedDispatch(t *testing.T) {
	candidate := with(baseCandidate("suspect-recovered-by-probe"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrAuthError
		c.ProbeRecoveryReady = true
		c.CooldownUntilMS = int64Ptr(NowMS() - 1)
	})
	req := baseRequest(candidate)

	if grade := GradeCandidateHealth(req, candidate); grade != CandidateHealthDegraded {
		t.Fatalf("grade = %q, want degraded after successful recovery probe", grade)
	}
	result := SelectChannel(req)
	if result.Decision != DecisionSelected || result.AccountID != candidate.AccountID || result.Reason != ReasonFallbackDegraded {
		t.Fatalf("result = %+v, want recovered suspect on degraded path", result)
	}
}

func TestOldFailureWindowStaysUnhealthyWithoutRecoveryProbe(t *testing.T) {
	candidate := with(baseCandidate("not-recovered"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 2, Failures: 8}
		c.Metrics30m = WindowMetrics{Requests: 20, Successes: 8, Failures: 12}
	})

	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade != CandidateHealthUnhealthy {
		t.Fatalf("grade = %q, want unhealthy without recovery evidence", grade)
	}
}

func TestTransientFailureStaysDegradedWithoutWaitingForProbe(t *testing.T) {
	for _, errorType := range []ErrorType{ErrTimeout, ErrNetworkError, ErrServerError, ErrConcurrencyLimited} {
		t.Run(string(errorType), func(t *testing.T) {
			candidate := with(baseCandidate("transient"), func(c *ChannelCandidate) {
				c.HealthStatus = HealthSuspect
				c.LastErrorType = errorType
				c.ConsecutiveFailures = 4
				c.Metrics5m = WindowMetrics{Requests: 10, Successes: 1, Failures: 9}
				c.Metrics30m = WindowMetrics{Requests: 30, Successes: 3, Failures: 27}
			})
			if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade != CandidateHealthDegraded {
				t.Fatalf("grade = %q, want degraded for transient %s", grade, errorType)
			}
			result := SelectChannel(baseRequest(candidate))
			if result.Decision != DecisionSelected || result.Reason != ReasonFallbackDegraded {
				t.Fatalf("result = %+v, want immediate degraded fallback", result)
			}
		})
	}
}

func TestTransientFailureWithNoRecentSuccessUsesLastResort(t *testing.T) {
	candidate := with(baseCandidate("no-recent-success"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrOverloaded
		c.Metrics5m = WindowMetrics{Requests: 12, Failures: 12}
		c.Metrics30m = WindowMetrics{Requests: 20, Failures: 20}
	})

	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade != CandidateHealthUnhealthy {
		t.Fatalf("grade = %q, want unhealthy without a recent success", grade)
	}
	result := SelectChannel(baseRequest(candidate))
	if result.Decision != DecisionSelected || result.Reason != ReasonLastResort || result.AccountID != candidate.AccountID {
		t.Fatalf("result = %+v, want explicit last-resort dispatch", result)
	}
}

func TestProbeOnlyFailureWithoutRecoveryUsesLastResort(t *testing.T) {
	candidate := with(baseCandidate("probe-only-failure"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrOverloaded
		c.ConsecutiveFailures = 5
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
	})
	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade != CandidateHealthUnhealthy {
		t.Fatalf("grade = %q, want unhealthy without real-request evidence", grade)
	}
	result := SelectChannel(baseRequest(candidate))
	if result.Decision != DecisionSelected || result.Reason != ReasonLastResort || result.AccountID != candidate.AccountID {
		t.Fatalf("result = %+v, want probe-only candidate as last resort", result)
	}
}

func TestUnclassifiedProbeFailuresWithoutRealTrafficUseLastResort(t *testing.T) {
	candidate := with(baseCandidate("unclassified-probe-failure"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthHealthy
		c.LastErrorType = ""
		c.ConsecutiveFailures = 3
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.Metrics24h = WindowMetrics{}
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{}
	})
	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade != CandidateHealthUnhealthy {
		t.Fatalf("grade = %q, want unhealthy after repeated unclassified probe failures", grade)
	}
	result := SelectChannel(baseRequest(candidate))
	if result.Decision != DecisionSelected || result.Reason != ReasonLastResort || result.AccountID != candidate.AccountID {
		t.Fatalf("result = %+v, want dead probe-only account only as last resort", result)
	}
}

func TestIdleCandidateIsDegradedFallbackNotHealthyTier(t *testing.T) {
	idle := with(baseCandidate("idle"), func(c *ChannelCandidate) {
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.Metrics24h = WindowMetrics{}
		c.TTFTP50MS = nil
		c.TTFTP90MS = nil
	})
	proven := with(baseCandidate("proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.12)
	})
	req := baseRequest(idle, proven)
	req.Policy.DispatchStrategy = DispatchStrategyBalanced

	if grade := GradeCandidateHealth(req, idle); grade != CandidateHealthDegraded {
		t.Fatalf("idle grade = %q, want degraded fallback tier", grade)
	}
	result := SelectChannel(req)
	if result.AccountID != proven.AccountID || result.Reason != ReasonBalanced {
		t.Fatalf("selected %q (%s), want proven healthy account before idle fallback", result.AccountID, result.Reason)
	}
}

func TestThirtyMinuteFailuresWithoutSuccessAreUnhealthy(t *testing.T) {
	candidate := with(baseCandidate("thirty-minute-failures"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrOverloaded
		c.Metrics30m = WindowMetrics{Requests: 4, Failures: 4}
	})
	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade != CandidateHealthUnhealthy {
		t.Fatalf("grade = %q, want unhealthy when 30m has only failures", grade)
	}
}

func TestHighRecoverableFailureRateIsUnhealthyUntilProbeRecovery(t *testing.T) {
	candidate := with(baseCandidate("high-failure-rate"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrServerError
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 8, Failures: 12}
		c.Metrics30m = WindowMetrics{Requests: 50, Successes: 24, Failures: 26}
	})

	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade != CandidateHealthUnhealthy {
		t.Fatalf("grade = %q, want unhealthy despite recoverable error type", grade)
	}
	candidate.ProbeRecoveryReady = true
	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade == CandidateHealthUnhealthy {
		t.Fatalf("successful recovery probe should reopen trial dispatch: %q", grade)
	}
}

func TestFailureAndSlowIncidentIsUnhealthyWithShorterWindow(t *testing.T) {
	candidate := with(baseCandidate("slow-incident"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthHealthy
		c.LastErrorType = ErrServerError
		c.Metrics5m = WindowMetrics{Requests: 12, Successes: 7, Failures: 5, DegradedSuccesses: 2, SevereSlowSuccesses: 2}
		c.Metrics30m = WindowMetrics{Requests: 40, Successes: 30, Failures: 10, DegradedSuccesses: 8, SevereSlowSuccesses: 4}
	})
	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade != CandidateHealthUnhealthy {
		t.Fatalf("grade = %q, want unhealthy for combined failure/slow incident", grade)
	}
}

func TestCostFirstSwitchesAwayFromHighVolumeRecoverableFailures(t *testing.T) {
	bad := with(baseCandidate("bad-recoverable"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrServerError
		c.Metrics5m = WindowMetrics{Requests: 30, Successes: 8, Failures: 22}
		c.Metrics30m = WindowMetrics{Requests: 179, Successes: 86, Failures: 93}
		c.TTFTP90MS = intPtr(12_000)
	})
	good := with(baseCandidate("good"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.08)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 100, Successes: 100}
		c.TTFTP90MS = intPtr(2_000)
	})
	req := baseRequest(bad, good)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)
	if result.AccountID != good.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want healthy candidate after high-volume failures", result)
	}
}

func TestCostFirstSwitchesAwayFromRecentSlowAndFailingCandidate(t *testing.T) {
	bad := with(baseCandidate("slow-failing"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics5m = WindowMetrics{Requests: 60, Successes: 55, Failures: 5}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 114, Failures: 6}
		c.TTFTP90MS = intPtr(3426)
	})
	good := with(baseCandidate("fast-healthy"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.09)
		c.Metrics5m = WindowMetrics{Requests: 60, Successes: 60}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
		c.TTFTP90MS = intPtr(1889)
	})
	req := baseRequest(bad, good)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	if grade := GradeCandidateHealth(req, bad); grade != CandidateHealthDegraded {
		t.Fatalf("slow-failing grade = %q, want degraded", grade)
	}
	result := SelectChannel(req)
	if result.AccountID != good.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want fast healthy candidate", result)
	}
}

func TestCostFirstKeepsMildDegradedCandidateInNormalCohort(t *testing.T) {
	degraded := with(baseCandidate("mild-degradation"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics5m = WindowMetrics{Requests: 60, Successes: 56, Failures: 4}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 114, Failures: 6}
		c.TTFTP90MS = intPtr(1889)
	})
	good := with(baseCandidate("healthy-capacity"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.09)
		c.Metrics5m = WindowMetrics{Requests: 60, Successes: 60}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
		c.TTFTP90MS = intPtr(1889)
	})
	req := baseRequest(degraded, good)
	req.MaxAcceptableTTFTMS = 15_000
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	if grade := GradeCandidateHealth(req, degraded); grade != CandidateHealthDegraded {
		t.Fatalf("mild-degradation grade = %q, want degraded", grade)
	}
	result := SelectChannel(req)
	if result.AccountID != degraded.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want mild degraded candidate to remain cost-first eligible", result)
	}
}

func TestCostFirstKeepsSeverelySlowDegradedCandidateFallbackOnly(t *testing.T) {
	degraded := with(baseCandidate("severely-slow"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20, DegradedSuccesses: 8, SevereSlowSuccesses: 2}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80, DegradedSuccesses: 20, SevereSlowSuccesses: 3}
		c.TTFTP90MS = intPtr(3426)
	})
	good := with(baseCandidate("healthy-capacity"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.09)
		c.Metrics5m = WindowMetrics{Requests: 60, Successes: 60}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
		c.TTFTP90MS = intPtr(1889)
	})
	req := baseRequest(degraded, good)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	if grade := GradeCandidateHealth(req, degraded); grade != CandidateHealthDegraded {
		t.Fatalf("severely-slow grade = %q, want degraded", grade)
	}
	result := SelectChannel(req)
	if result.AccountID != good.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want healthy candidate while healthy capacity exists", result)
	}
}

func TestCostFirstAvoidsMaterialDegradedWhenHealthyTierIsEmpty(t *testing.T) {
	severelySlow := with(baseCandidate("material-degraded"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20, DegradedSuccesses: 8, SevereSlowSuccesses: 2}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80, DegradedSuccesses: 20, SevereSlowSuccesses: 3}
		c.TTFTP90MS = intPtr(3426)
	})
	mild := with(baseCandidate("mild-degraded"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.08)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 40, Successes: 40}
		c.TTFTP90MS = intPtr(3200)
	})
	req := baseRequest(severelySlow, mild)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	if grade := GradeCandidateHealth(req, severelySlow); grade != CandidateHealthDegraded {
		t.Fatalf("severely-slow grade = %q, want degraded", grade)
	}
	if grade := GradeCandidateHealth(req, mild); grade != CandidateHealthDegraded {
		t.Fatalf("mild grade = %q, want degraded", grade)
	}
	result := SelectChannel(req)
	if result.AccountID != mild.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want mild degraded account while healthy tier is empty", result)
	}
}

func TestCostFirstDistributesWhenAllDegradedCandidatesAreMaterial(t *testing.T) {
	material := func(id string) ChannelCandidate {
		return with(baseCandidate(id), func(c *ChannelCandidate) {
			c.ProbeRecoveryReady = true
			c.Metrics5m = WindowMetrics{Requests: 20, Successes: 18, Failures: 2, SevereSlowSuccesses: 2}
			c.Metrics30m = WindowMetrics{Requests: 80, Successes: 60, Failures: 20, SevereSlowSuccesses: 4}
			c.TTFTP90MS = intPtr(3426)
		})
	}
	left, right := material("material-left"), material("material-right")
	req := baseRequest(left, right)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	seen := map[string]bool{}
	for i := 0; i < 64; i++ {
		req.RequestID = fmt.Sprintf("material-fallback-%d", i)
		result := SelectChannel(req)
		if result.Reason != ReasonFallbackDegraded {
			t.Fatalf("result = %+v, want degraded fallback reason", result)
		}
		seen[result.AccountID] = true
	}
	if len(seen) != 2 {
		t.Fatalf("material degraded fallback selected %v, want both accounts to receive emergency traffic", seen)
	}
}

func TestBalancedDistributesWhenAllDegradedCandidatesAreMaterial(t *testing.T) {
	material := func(id string) ChannelCandidate {
		return with(baseCandidate(id), func(c *ChannelCandidate) {
			c.ProbeRecoveryReady = true
			c.Metrics5m = WindowMetrics{Requests: 20, Successes: 18, Failures: 2, SevereSlowSuccesses: 2}
			c.Metrics30m = WindowMetrics{Requests: 80, Successes: 60, Failures: 20, SevereSlowSuccesses: 4}
			c.TTFTP90MS = intPtr(3426)
		})
	}
	left, right := material("balanced-material-left"), material("balanced-material-right")
	req := baseRequest(left, right)
	req.Policy.DispatchStrategy = DispatchStrategyBalanced
	seen := map[string]bool{}
	for i := 0; i < 64; i++ {
		req.RequestID = fmt.Sprintf("balanced-material-fallback-%d", i)
		result := SelectChannel(req)
		if result.AccountID != left.AccountID && result.AccountID != right.AccountID {
			t.Fatalf("result = %+v, want one of material degraded candidates", result)
		}
		if result.Reason != ReasonFallbackDegraded {
			t.Fatalf("result = %+v, want degraded fallback reason", result)
		}
		seen[result.AccountID] = true
	}
	if len(seen) != 2 {
		t.Fatalf("material degraded fallback selected %v, want both accounts to receive emergency traffic", seen)
	}
}

func TestBalancedMaterialFallbackExcludesClearlyWorseAccount(t *testing.T) {
	safer := with(baseCandidate("safer-material"), func(c *ChannelCandidate) {
		c.ProbeRecoveryReady = true
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 12, Failures: 8}
		c.Metrics30m = WindowMetrics{Requests: 50, Successes: 30, Failures: 20}
		c.TTFTP90MS = intPtr(2_000)
	})
	worse := with(baseCandidate("worse-material"), func(c *ChannelCandidate) {
		c.ProbeRecoveryReady = true
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 2, Failures: 18, SevereSlowSuccesses: 2}
		c.Metrics30m = WindowMetrics{Requests: 50, Successes: 5, Failures: 45, SevereSlowSuccesses: 4}
		c.TTFTP90MS = intPtr(60_000)
	})
	req := baseRequest(safer, worse)
	req.Policy.DispatchStrategy = DispatchStrategyBalanced
	for i := 0; i < 64; i++ {
		req.RequestID = fmt.Sprintf("quality-bounded-material-%d", i)
		result := SelectChannel(req)
		if result.AccountID != safer.AccountID || result.Reason != ReasonFallbackDegraded {
			t.Fatalf("result = %+v, want only the safer emergency cohort", result)
		}
	}
}

func TestBalancedPrefersMildDegradedOverMaterialWhenHealthyTierIsEmpty(t *testing.T) {
	material := with(baseCandidate("balanced-material"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.02)
		c.ProbeRecoveryReady = true
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 18, Failures: 2, SevereSlowSuccesses: 2}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 60, Failures: 20, SevereSlowSuccesses: 4}
		c.TTFTP90MS = intPtr(3426)
	})
	mild := with(baseCandidate("balanced-mild"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.08)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 19, Failures: 1}
		c.Metrics30m = WindowMetrics{Requests: 40, Successes: 38, Failures: 2}
		c.TTFTP90MS = intPtr(3200)
	})
	req := baseRequest(material, mild)
	req.Policy.DispatchStrategy = DispatchStrategyBalanced
	result := SelectChannel(req)
	if result.AccountID != mild.AccountID || result.Reason != ReasonFallbackDegraded {
		t.Fatalf("result = %+v, want mild degraded account before material incident", result)
	}
}

func TestBalancedDoesNotTreatProbeRecoveredFreshFailuresAsMildDegradation(t *testing.T) {
	freshFailures := with(baseCandidate("probe-recovered-failures"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.02)
		c.ProbeRecoveryReady = true
		c.Metrics5m = WindowMetrics{Requests: 4, Failures: 4}
		c.Metrics30m = WindowMetrics{Requests: 4, Failures: 4}
	})
	mild := with(baseCandidate("balanced-proven-mild"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.08)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 19, Failures: 1}
		c.Metrics30m = WindowMetrics{Requests: 40, Successes: 38, Failures: 2}
		c.TTFTP90MS = intPtr(3200)
	})
	req := baseRequest(freshFailures, mild)
	req.Policy.DispatchStrategy = DispatchStrategyBalanced
	result := SelectChannel(req)
	if result.AccountID != mild.AccountID || result.Reason != ReasonFallbackDegraded {
		t.Fatalf("result = %+v, want real-success evidence ahead of probe-recovered failures", result)
	}
}

func TestProbeDoesNotPromoteDegradedRealTrafficToHealthy(t *testing.T) {
	candidate := with(baseCandidate("probe-and-degraded"), func(c *ChannelCandidate) {
		c.ProbeRecoveryReady = true
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 18, Failures: 2}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 72, Failures: 8}
	})
	req := baseRequest(candidate)
	if grade := GradeCandidateHealth(req, candidate); grade != CandidateHealthDegraded {
		t.Fatalf("grade = %q, want real-request degradation to remain authoritative", grade)
	}
	item := scoredCandidate{candidate: candidate, grade: CandidateHealthDegraded}
	if isCostFirstHealthy(item) {
		t.Fatal("probe success must not promote a real-request-degraded account to healthy")
	}
}

func TestProbeDoesNotOverrideFreshRequestFailuresForCostEvidence(t *testing.T) {
	candidate := with(baseCandidate("probe-fresh-failures"), func(c *ChannelCandidate) {
		c.ProbeRecoveryReady = true
		c.Metrics5m = WindowMetrics{Requests: 8, Successes: 0, Failures: 8}
		c.Metrics30m = WindowMetrics{Requests: 20, Successes: 0, Failures: 20}
	})
	if hasCostFirstEvidence(candidate) {
		t.Fatal("probe recovery must not override fresh real-request failures")
	}
}

func TestUnobservedCandidateGetsBoundedExploration(t *testing.T) {
	healthy := with(baseCandidate("proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.12)
		c.Metrics5m = WindowMetrics{Requests: 40, Successes: 40}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
	})
	idle := with(baseCandidate("never-selected"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.01)
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.Metrics24h = WindowMetrics{}
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{}
		c.TTFTP90MS = nil
	})
	req := baseRequest(healthy, idle)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	for i := 0; i < 1000; i++ {
		req.RequestID = fmt.Sprintf("explore-%d", i)
		if hashBucket(req.RequestID)%unobservedExplorationModulo != 0 {
			continue
		}
		result := SelectChannel(req)
		if result.AccountID != idle.AccountID || result.Reason != ReasonExploration {
			t.Fatalf("result = %+v, want bounded exploration of idle candidate", result)
		}
		return
	}
	t.Fatal("failed to find deterministic exploration bucket")
}

func TestCostFirstDoesNotExploreMateriallyMoreExpensiveUnobservedAccount(t *testing.T) {
	proven := with(baseCandidate("proven-cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.05)
		c.Metrics5m = WindowMetrics{Requests: 40, Successes: 40}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
	})
	pricier := with(baseCandidate("pricier-idle"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.30)
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.Metrics24h = WindowMetrics{}
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{}
		c.TTFTP90MS = nil
	})
	req := baseRequest(proven, pricier)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	for i := 0; i < 1000; i++ {
		req.RequestID = fmt.Sprintf("expensive-explore-%d", i)
		if hashBucket(req.RequestID)%unobservedExplorationModulo != 0 {
			continue
		}
		result := SelectChannel(req)
		if result.AccountID != proven.AccountID || result.Reason != ReasonCostFirst {
			t.Fatalf("result = %+v, want the cheap proven account instead of paying a premium for exploration", result)
		}
		return
	}
	t.Fatal("failed to find deterministic exploration bucket")
}

// TestExplorationRotatesToLongestWaitingUnobservedAccount 覆盖低流量分组的饥饿
// 问题：两个无证据账号价格完全相同时，永远只能有一个赢下探索名额。账本给出的
// "最近一次被选中"信号必须让刚被选中过的账号让位，把机会交给等得更久（或本进程
// 从未被选中）的那个。
func TestExplorationRotatesToLongestWaitingUnobservedAccount(t *testing.T) {
	// 成本优先下探索必须"用等价或更便宜的价格换信息"，所以被探索账号要比当前
	// 可信账号便宜，门槛才放行。
	proven := with(baseCandidate("proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.30)
		c.Metrics5m = WindowMetrics{Requests: 40, Successes: 40}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
	})
	justTried := with(baseCandidate("aaa-just-tried"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.06)
		c.Requests24h = 0
		c.TTFTP90MS = nil
		c.LastSelectedAgeMS = int64Ptr(1_000)
	})
	waiting := with(baseCandidate("zzz-never-tried"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.06)
		c.Requests24h = 0
		c.TTFTP90MS = nil
	})
	req := baseRequest(proven, justTried, waiting)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	for i := 0; i < 1000; i++ {
		req.RequestID = fmt.Sprintf("rotation-%d", i)
		if hashBucket(req.RequestID)%unobservedExplorationModulo != 0 {
			continue
		}
		result := SelectChannel(req)
		if result.AccountID != waiting.AccountID || result.Reason != ReasonExploration {
			t.Fatalf("result = %+v, want the never-selected account to win the exploration slot", result)
		}
		return
	}
	t.Fatal("failed to find deterministic exploration bucket")
}

// TestExplorationIgnoresAccountIDOrderingWhenWaitDiffers 确认轮转由等待时间而不是
// 账号 ID 决定：把"等得久"的账号放在字典序后面，它仍然必须赢。
func TestExplorationIgnoresAccountIDOrderingWhenWaitDiffers(t *testing.T) {
	proven := with(baseCandidate("proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.30)
		c.Metrics5m = WindowMetrics{Requests: 40, Successes: 40}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
	})
	longWait := with(baseCandidate("aaa-long-wait"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.06)
		c.Requests24h = 0
		c.TTFTP90MS = nil
		c.LastSelectedAgeMS = int64Ptr(600_000)
	})
	shortWait := with(baseCandidate("zzz-short-wait"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.06)
		c.Requests24h = 0
		c.TTFTP90MS = nil
		c.LastSelectedAgeMS = int64Ptr(500)
	})
	req := baseRequest(proven, longWait, shortWait)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	for i := 0; i < 1000; i++ {
		req.RequestID = fmt.Sprintf("wait-order-%d", i)
		if hashBucket(req.RequestID)%unobservedExplorationModulo != 0 {
			continue
		}
		result := SelectChannel(req)
		if result.AccountID != longWait.AccountID {
			t.Fatalf("result = %+v, want the longest-waiting account regardless of ID ordering", result)
		}
		return
	}
	t.Fatal("failed to find deterministic exploration bucket")
}

// TestBalancedExplorationIsNotBlockedByCheaperWinner 锁定策略感知的成本门槛：
// "更贵就不探索"只在成本优先策略下成立。balanced / stable_first 以质量为主排序键，
// 价格只用于同质量档内的平局，因此不能用价格否决探索。
func TestBalancedExplorationIsNotBlockedByCheaperWinner(t *testing.T) {
	proven := with(baseCandidate("proven-cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.05)
		c.Metrics5m = WindowMetrics{Requests: 40, Successes: 40}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
	})
	pricier := with(baseCandidate("pricier-idle"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.30)
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.Metrics24h = WindowMetrics{}
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{}
		c.TTFTP90MS = nil
	})
	for _, strategy := range []DispatchStrategy{DispatchStrategyBalanced, DispatchStrategyStableFirst} {
		req := baseRequest(proven, pricier)
		req.Policy.DispatchStrategy = strategy
		found := false
		for i := 0; i < 1000 && !found; i++ {
			req.RequestID = fmt.Sprintf("strategy-explore-%s-%d", strategy, i)
			if hashBucket(req.RequestID)%unobservedExplorationModulo != 0 {
				continue
			}
			result := SelectChannel(req)
			if result.AccountID != pricier.AccountID || result.Reason != ReasonExploration {
				t.Fatalf("strategy %s result = %+v, want bounded exploration of the price-degraded account", strategy, result)
			}
			found = true
		}
		if !found {
			t.Fatalf("strategy %s: failed to find deterministic exploration bucket", strategy)
		}
	}
}

func TestContinuousExplorationStillRunsWhenNoTrustedAccountExists(t *testing.T) {
	material := with(baseCandidate("observed-but-material"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.05)
		c.Metrics5m = WindowMetrics{Requests: 17, Successes: 17, DegradedSuccesses: 1, SevereSlowSuccesses: 1}
		c.Metrics30m = WindowMetrics{Requests: 89, Successes: 77, Failures: 12, DegradedSuccesses: 5, SevereSlowSuccesses: 5}
		c.TTFTP90MS = intPtr(11_707)
	})
	pricier := with(baseCandidate("pricier-idle"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.30)
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.Metrics24h = WindowMetrics{}
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{}
		c.TTFTP90MS = nil
	})
	req := baseRequest(material, pricier)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	for i := 0; i < 1000; i++ {
		req.RequestID = fmt.Sprintf("continuous-premium-%d", i)
		if hashBucket(req.RequestID)%unobservedExplorationModulo == 0 {
			continue
		}
		result := SelectChannel(req)
		if result.AccountID != pricier.AccountID || result.Reason != ReasonExploration {
			t.Fatalf("result = %+v, want continuous exploration to keep running while no account is trusted", result)
		}
		return
	}
	t.Fatal("failed to find deterministic non-exploration bucket")
}

func TestUnobservedCandidateGetsContinuousExplorationWhenObservedPoolIsMateriallyDegraded(t *testing.T) {
	material := with(baseCandidate("observed-but-material"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 17, Successes: 17, DegradedSuccesses: 1, SevereSlowSuccesses: 1}
		c.Metrics30m = WindowMetrics{Requests: 89, Successes: 77, Failures: 12, DegradedSuccesses: 5, SevereSlowSuccesses: 5}
		c.TTFTP90MS = intPtr(11_707)
	})
	unobserved := with(baseCandidate("never-selected"), func(c *ChannelCandidate) {
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.Metrics24h = WindowMetrics{}
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{}
		c.TTFTP90MS = nil
	})
	req := baseRequest(material, unobserved)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	for i := 0; i < 1000; i++ {
		req.RequestID = fmt.Sprintf("continuous-explore-%d", i)
		if hashBucket(req.RequestID)%unobservedExplorationModulo == 0 {
			continue
		}
		result := SelectChannel(req)
		if result.AccountID != unobserved.AccountID || result.Reason != ReasonExploration {
			t.Fatalf("result = %+v, want continuous exploration while all observed candidates are material incidents", result)
		}
		return
	}
	t.Fatal("failed to find deterministic non-exploration bucket")
}

func TestStaleRealRequestCandidateGetsExplorationUntilFreshEvidenceReturns(t *testing.T) {
	observed := with(baseCandidate("observed-material"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 18, Failures: 2, SevereSlowSuccesses: 2}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 60, Failures: 20, SevereSlowSuccesses: 4}
		c.TTFTP90MS = intPtr(3426)
	})
	stale := with(baseCandidate("stale-real"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{}
		c.LastSuccessAgeMS = int64Ptr(2 * 60 * 60 * 1000)
		c.Requests24h = 120
		c.SuccessRate24h = 0.95
		c.TTFTP90MS = intPtr(1800)
	})
	req := baseRequest(observed, stale)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	result := SelectChannel(req)
	if result.AccountID != stale.AccountID || result.Reason != ReasonExploration {
		t.Fatalf("result = %+v, want stale real-request candidate to receive exploration", result)
	}
}

func TestCostFirstUsesHealthyOneHourEvidenceWhenThirtyMinuteWindowIsQuiet(t *testing.T) {
	bad := with(baseCandidate("degraded-recent"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics5m = WindowMetrics{Requests: 30, Successes: 19, Failures: 11}
		c.Metrics30m = WindowMetrics{Requests: 90, Successes: 75, Failures: 15}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 145, Failures: 15}
	})
	healthyOneHour := with(baseCandidate("healthy-one-hour"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.14)
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{Requests: 105, Successes: 104, Failures: 1}
	})
	req := baseRequest(bad, healthyOneHour)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)
	if result.AccountID != healthyOneHour.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want healthy candidate with 1h evidence", result)
	}
}

func TestStickyUsesLatestFailureWindowAndHealthyGrade(t *testing.T) {
	sticky := with(baseCandidate("sticky-degraded"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 12, Successes: 10, Failures: 2}
		c.Metrics30m = WindowMetrics{Requests: 100, Successes: 100}
		c.TTFTP90MS = intPtr(1500)
	})
	healthy := with(baseCandidate("healthy"), func(c *ChannelCandidate) {
		c.TTFTP90MS = intPtr(1800)
	})
	req := baseRequest(sticky, healthy)
	req.SessionKey = "user-1"
	req.Sticky = &StickyState{AccountID: sticky.AccountID, UpdatedAtMS: NowMS() - 1000}

	if got := stickyBonus(req, sticky, NowMS()); got != 0 {
		t.Fatalf("sticky bonus = %v, want no bonus for recent degraded window", got)
	}
	result := SelectChannel(req)
	if result.AccountID != healthy.AccountID {
		t.Fatalf("selected %q, want healthy account after recent sticky degradation", result.AccountID)
	}
}

func TestCostFirstKeepsHealthyAccountAheadOfTransientlyFailedCheapAccount(t *testing.T) {
	healthy := with(baseCandidate("healthy"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.14)
	})
	cheapTransient := with(baseCandidate("cheap-transient"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrTimeout
		c.ConsecutiveFailures = 3
		c.Metrics5m = WindowMetrics{Requests: 8, Successes: 2, Failures: 6}
	})
	req := baseRequest(healthy, cheapTransient)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	result := SelectChannel(req)
	if result.AccountID != healthy.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want healthy account before failure-only recent account", result)
	}
}

func TestStabilityScorePenalizesRecentSlowSuccesses(t *testing.T) {
	recentlySlow := with(baseCandidate("recently-slow"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 10, Failures: 0, DegradedSuccesses: 10}
		c.Metrics30m = WindowMetrics{Requests: 40, Successes: 40, Failures: 0, DegradedSuccesses: 28}
		c.Metrics24h = WindowMetrics{Requests: 500, Successes: 500, Failures: 0, DegradedSuccesses: 40}
	})
	recentlyFast := with(baseCandidate("recently-fast"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 8, Successes: 8, Failures: 0, DegradedSuccesses: 0}
		c.Metrics30m = WindowMetrics{Requests: 40, Successes: 40, Failures: 0, DegradedSuccesses: 0}
		c.Metrics24h = WindowMetrics{Requests: 500, Successes: 480, Failures: 20, DegradedSuccesses: 0}
	})

	slowScore := stabilityScore(recentlySlow)
	fastScore := stabilityScore(recentlyFast)

	if slowScore >= fastScore {
		t.Fatalf("recent slow successes should reduce stability: slow=%f fast=%f", slowScore, fastScore)
	}
}

func TestStabilityScorePenalizesSevereSlowSuccessesMoreThanOrdinarySlow(t *testing.T) {
	ordinarySlow := with(baseCandidate("ordinary-slow"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 10, DegradedSuccesses: 10}
		c.Metrics30m = WindowMetrics{Requests: 40, Successes: 40, DegradedSuccesses: 20}
		c.Metrics24h = WindowMetrics{Requests: 500, Successes: 500, DegradedSuccesses: 50}
	})
	severeSlow := with(baseCandidate("severe-slow"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 10, DegradedSuccesses: 10, SevereSlowSuccesses: 8}
		c.Metrics30m = WindowMetrics{Requests: 40, Successes: 40, DegradedSuccesses: 20, SevereSlowSuccesses: 12}
		c.Metrics24h = WindowMetrics{Requests: 500, Successes: 500, DegradedSuccesses: 50, SevereSlowSuccesses: 20}
	})

	ordinaryScore := stabilityScore(ordinarySlow)
	severeScore := stabilityScore(severeSlow)

	if severeScore >= ordinaryScore-250 {
		t.Fatalf("severe slow successes should be much worse than ordinary slow: severe=%f ordinary=%f", severeScore, ordinaryScore)
	}
}

func TestSelectAvoidsChannelWithRecentSevereSlowSuccessesEvenWhen24hLooksGood(t *testing.T) {
	recentTimeoutLike := with(baseCandidate("recent-timeout-like"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 12, Successes: 12, DegradedSuccesses: 12, SevereSlowSuccesses: 10}
		c.Metrics30m = WindowMetrics{Requests: 60, Successes: 58, Failures: 2, DegradedSuccesses: 40, SevereSlowSuccesses: 20}
		c.Metrics24h = WindowMetrics{Requests: 2000, Successes: 1996, Failures: 4, DegradedSuccesses: 40, SevereSlowSuccesses: 20}
		c.SuccessRate24h = 0.998
		c.ErrorRate24h = 0.002
		c.TTFTP90MS = intPtr(1800)
	})
	recentHealthy := with(baseCandidate("recent-healthy"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 8, Successes: 8}
		c.Metrics30m = WindowMetrics{Requests: 50, Successes: 50}
		c.Metrics24h = WindowMetrics{Requests: 800, Successes: 760, Failures: 40}
		c.SuccessRate24h = 0.95
		c.ErrorRate24h = 0.05
		c.TTFTP90MS = intPtr(2200)
	})

	result := SelectChannel(baseRequest(recentTimeoutLike, recentHealthy))

	if result.AccountID != "recent-healthy" {
		t.Fatalf("selected %q, want recent-healthy; scores=%+v", result.AccountID, result.Details.Scores)
	}
}

func TestSelectFallsBackWhenAllTTFTExceedsLimit(t *testing.T) {
	verySlowStable := with(baseCandidate("very-slow-stable"), func(c *ChannelCandidate) {
		c.SuccessRate24h = 0.997
		c.ErrorRate24h = 0.003
		c.TTFTP50MS = intPtr(6000)
		c.TTFTP90MS = intPtr(7000)
	})
	slowStable := with(baseCandidate("slow-stable"), func(c *ChannelCandidate) {
		c.SuccessRate24h = 0.994
		c.ErrorRate24h = 0.006
		c.TTFTP50MS = intPtr(3200)
		c.TTFTP90MS = intPtr(3900)
	})

	req := baseRequest(verySlowStable, slowStable)
	req.MaxAcceptableTTFTMS = 1200
	result := SelectChannel(req)

	if result.AccountID != "slow-stable" || result.Reason != ReasonFallbackDegraded {
		t.Fatalf("result = %+v", result)
	}
}

func TestStableLatencyFallbackUsesCostInsideCloseQualityBand(t *testing.T) {
	expensive := with(baseCandidate("slightly-faster-expensive"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.18)
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
		c.TTFTP50MS = intPtr(3600)
		c.TTFTP90MS = intPtr(3900)
	})
	cheap := with(baseCandidate("slightly-slower-cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
		c.TTFTP50MS = intPtr(3900)
		c.TTFTP90MS = intPtr(4200)
	})
	req := baseRequest(expensive, cheap)
	req.MaxAcceptableTTFTMS = 1200
	req.Policy.DispatchStrategy = DispatchStrategyStableFirst

	result := SelectChannel(req)

	if result.AccountID != cheap.AccountID || result.Reason != ReasonFallbackDegraded {
		t.Fatalf("result = %+v, want close-quality low-cost degraded account", result)
	}
}

func TestSelectUsesCostAsTieBreaker(t *testing.T) {
	expensive := with(baseCandidate("expensive"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.12)
		c.SuccessRate24h = 0.99
		c.ErrorRate24h = 0.01
		c.TTFTP50MS = intPtr(900)
		c.TTFTP90MS = intPtr(1300)
	})
	cheap := with(baseCandidate("cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.05)
		c.SuccessRate24h = 0.989
		c.ErrorRate24h = 0.011
		c.TTFTP50MS = intPtr(930)
		c.TTFTP90MS = intPtr(1320)
	})

	result := SelectChannel(baseRequest(expensive, cheap))

	if result.AccountID != "cheap" {
		t.Fatalf("selected %q, want cheap", result.AccountID)
	}
}

func TestStablePolicyDoesNotTreatZeroSampleChannelAsOneHundredPercentStable(t *testing.T) {
	proven := with(baseCandidate("proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Requests24h = 500
		c.SuccessRate24h = 0.98
		c.ErrorRate24h = 0.02
	})
	newExpensive := with(baseCandidate("new-expensive"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.60)
		c.Requests24h = 0
		c.SuccessRate24h = 1
		c.ErrorRate24h = 0
		c.TTFTP50MS = nil
		c.TTFTP90MS = nil
	})

	result := SelectChannel(baseRequest(newExpensive, proven))

	if result.AccountID != "proven" {
		t.Fatalf("selected %q, want proven channel; scores=%+v", result.AccountID, result.Details.Scores)
	}
	for _, score := range result.Details.Scores {
		if score.AccountID == "new-expensive" && score.Components.Stability > stabilityPriorScore {
			t.Fatalf("zero-sample stability = %f, want <= %f", score.Components.Stability, stabilityPriorScore)
		}
	}
}

func TestRealtimeSamplesIncreaseColdStartConfidenceBeforeHistoricalRefresh(t *testing.T) {
	candidate := with(baseCandidate("warming"), func(c *ChannelCandidate) {
		c.Requests24h = 0
		c.Metrics30m = WindowMetrics{Requests: 10, Successes: 10}
	})

	score := stabilityScore(candidate)
	if score <= stabilityPriorScore || score >= 1000 {
		t.Fatalf("realtime cold-start score = %f, want between prior and fully proven", score)
	}
}

func TestStaleHistoryWithoutRecentSamplesUsesNeutralPrior(t *testing.T) {
	oldHealthy := with(baseCandidate("old-healthy"), func(c *ChannelCandidate) {
		c.Requests24h = 1000
		c.SuccessRate24h = 1
		c.ErrorRate24h = 0
		c.LastSuccessAgeMS = int64Ptr(2 * recentStabilityMaxAgeMS)
	})
	oldFlaky := with(baseCandidate("old-flaky"), func(c *ChannelCandidate) {
		c.Requests24h = 1000
		c.SuccessRate24h = 0.5
		c.ErrorRate24h = 0.5
		c.LastSuccessAgeMS = int64Ptr(2 * recentStabilityMaxAgeMS)
	})

	if healthyScore, flakyScore := stabilityScore(oldHealthy), stabilityScore(oldFlaky); healthyScore != stabilityPriorScore || flakyScore != stabilityPriorScore {
		t.Fatalf("stale no-sample scores = healthy:%f flaky:%f, want neutral prior %f", healthyScore, flakyScore, stabilityPriorScore)
	}
}

func TestStablePolicyPrefersCheaperHealthyCandidateWhenQualityIsClose(t *testing.T) {
	expensive := with(baseCandidate("expensive"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.10)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics24h = WindowMetrics{Requests: 1000, Successes: 970, Failures: 30}
		c.TTFTP90MS = intPtr(1200)
	})
	cheap := with(baseCandidate("cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.06)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics24h = WindowMetrics{Requests: 1000, Successes: 920, Failures: 80}
		c.TTFTP90MS = intPtr(1350)
	})
	req := baseRequest(expensive, cheap)
	req.Policy.DispatchStrategy = DispatchStrategyStableFirst

	result := SelectChannel(req)

	if result.AccountID != "cheap" || result.Reason != ReasonCostTieBreak {
		t.Fatalf("result = %+v, want cheap by cost tie-break", result)
	}
}

func TestStablePolicyDoesNotLetExpensiveStickyBypassCloseQualityCheaperAccount(t *testing.T) {
	expensiveSticky := with(baseCandidate("expensive-sticky"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.12)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
	})
	cheap := with(baseCandidate("cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
	})
	req := baseRequest(expensiveSticky, cheap)
	req.SessionKey = "session-1"
	req.Sticky = &StickyState{AccountID: expensiveSticky.AccountID, UpdatedAtMS: NowMS() - 1000}
	req.Policy.DispatchStrategy = DispatchStrategyStableFirst

	result := SelectChannel(req)

	// 粘滞价格门槛把贵账号的 CacheAffinity 清零后，两个账号的 qualityScore 完全
	// 相等（成本扣分与切换扣分刚好抵消），便宜账号同时成为质量最高分账号，因此
	// reason 既可能是成本平局裁决，也可能是"就是最高分"。这里只断言"选中了便宜的
	// 那个"，因为那才是这条用例要守住的语义：贵账号不能靠粘滞绕过价格。
	if result.AccountID != cheap.AccountID {
		t.Fatalf("result = %+v, want cheaper close-quality account", result)
	}
	if result.Reason != ReasonCostTieBreak && result.Reason != ReasonHighestScore {
		t.Fatalf("result = %+v, want cost tie-break or highest-score reason", result)
	}
}

func TestLowPriceDifferenceIsNotTreatedAsSameCost(t *testing.T) {
	for _, strategy := range []DispatchStrategy{DispatchStrategyStableFirst, DispatchStrategyBalanced, DispatchStrategyCostFirst} {
		t.Run(string(strategy), func(t *testing.T) {
			expensiveSticky := with(baseCandidate("expensive-sticky"), func(c *ChannelCandidate) {
				c.CostCNYPerOfficialUSD = floatPtr(0.006)
				c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
				c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
				c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
			})
			cheap := with(baseCandidate("cheap"), func(c *ChannelCandidate) {
				c.CostCNYPerOfficialUSD = floatPtr(0.001)
				c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
				c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
				c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
			})
			req := baseRequest(expensiveSticky, cheap)
			req.SessionKey = "session-1"
			req.Sticky = &StickyState{AccountID: expensiveSticky.AccountID, UpdatedAtMS: NowMS() - 1000}
			req.Policy.DispatchStrategy = strategy

			result := SelectChannel(req)

			if result.AccountID != cheap.AccountID {
				t.Fatalf("result = %+v, a 500%% premium must not be treated as the same low price", result)
			}
		})
	}
}

func TestCostFocusedStrategiesUseStrictLowestCostInsideTheirQualityCohort(t *testing.T) {
	for _, strategy := range []DispatchStrategy{DispatchStrategyCostFirst, DispatchStrategyBalanced} {
		t.Run(string(strategy), func(t *testing.T) {
			expensiveSticky := with(baseCandidate("expensive-sticky"), func(c *ChannelCandidate) {
				c.CostCNYPerOfficialUSD = floatPtr(0.044)
			})
			cheap := with(baseCandidate("cheap"), func(c *ChannelCandidate) {
				c.CostCNYPerOfficialUSD = floatPtr(0.040)
			})
			req := baseRequest(expensiveSticky, cheap)
			req.SessionKey = "session-1"
			req.Sticky = &StickyState{AccountID: expensiveSticky.AccountID, UpdatedAtMS: NowMS() - 1000}
			req.Policy.DispatchStrategy = strategy
			req.Policy.OAuthPreference = OAuthPreferenceOff

			result := SelectChannel(req)

			if result.AccountID != cheap.AccountID {
				t.Fatalf("result = %+v, want the actual lowest-cost healthy account", result)
			}
		})
	}
}

func TestCostSortingAnchorsEquivalentBandToCheapestCandidate(t *testing.T) {
	cheap := scoredCandidate{
		candidate: with(baseCandidate("cheap"), func(c *ChannelCandidate) { c.CostCNYPerOfficialUSD = floatPtr(0.040) }),
		score:     ScoreBreakdown{AccountID: "cheap", Total: 30},
	}
	middle := scoredCandidate{
		candidate: with(baseCandidate("middle"), func(c *ChannelCandidate) { c.CostCNYPerOfficialUSD = floatPtr(0.044) }),
		score:     ScoreBreakdown{AccountID: "middle", Total: 40},
	}
	highSticky := scoredCandidate{
		candidate: with(baseCandidate("high-sticky"), func(c *ChannelCandidate) { c.CostCNYPerOfficialUSD = floatPtr(0.048) }),
		score: ScoreBreakdown{
			AccountID:  "high-sticky",
			Total:      230,
			Components: ScoreComponents{CacheAffinity: 220},
		},
	}
	want := []string{"middle", "cheap", "high-sticky"}
	permutations := [][]scoredCandidate{
		{cheap, middle, highSticky},
		{cheap, highSticky, middle},
		{middle, cheap, highSticky},
		{middle, highSticky, cheap},
		{highSticky, cheap, middle},
		{highSticky, middle, cheap},
	}
	for _, items := range permutations {
		sortByCostThenStickyThenQuality(SelectRequest{}, items)
		got := []string{items[0].candidate.AccountID, items[1].candidate.AccountID, items[2].candidate.AccountID}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("order = %v, want %v; only prices within 10%% of the cheapest may share the sticky/quality band", got, want)
			}
		}
	}
}

func TestBalancedPolicyTradesBoundedQualityDifferenceForMateriallyLowerCost(t *testing.T) {
	fastExpensive := with(baseCandidate("fast-expensive"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.12)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
		c.TTFTP90MS = intPtr(500)
	})
	closeCheap := with(baseCandidate("close-cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
		c.TTFTP90MS = intPtr(2400)
	})
	req := baseRequest(fastExpensive, closeCheap)
	req.Policy.DispatchStrategy = DispatchStrategyBalanced

	result := SelectChannel(req)

	if result.AccountID != closeCheap.AccountID || result.Reason != ReasonBalanced {
		t.Fatalf("result = %+v, want lower-cost account inside balanced quality band", result)
	}
}

func TestBalancedPolicyUsesCheapestCandidateInsideProductionQualityBand(t *testing.T) {
	// Regression fixture from production group jp-openai: caichen-008 (0.068)
	// and youc-plus (0.060) were both inside the 120-point quality band, but
	// the former was selected because the old comparator path was unstable.
	expensive := with(baseCandidate("caichen-008"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.068)
	})
	cheap := with(baseCandidate("youc-plus"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.060)
	})
	scored := []scoredCandidate{
		{candidate: expensive, grade: CandidateHealthHealthy, score: ScoreBreakdown{
			Total:      1078.6889228740934,
			Components: ScoreComponents{CostPenalty: -68},
		}},
		{candidate: cheap, grade: CandidateHealthHealthy, score: ScoreBreakdown{
			Total:      992.1121495327102,
			Components: ScoreComponents{CostPenalty: -60},
		}},
	}

	selected := selectBalanced(SelectRequest{}, scored)
	if selected.candidate.AccountID != cheap.AccountID || selected.reason != ReasonBalanced {
		t.Fatalf("selected = %+v, want cheapest candidate inside balanced quality band", selected)
	}
}

func TestBalancedPolicyKeepsRecentlyDegradedCheapAccountBehindHealthyAccount(t *testing.T) {
	healthy := with(baseCandidate("healthy"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.12)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
	})
	degradedCheap := with(baseCandidate("degraded-cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.02)
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 8, Failures: 2}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
	})
	req := baseRequest(healthy, degradedCheap)
	req.Policy.DispatchStrategy = DispatchStrategyBalanced

	result := SelectChannel(req)

	if result.AccountID != healthy.AccountID || result.Reason != ReasonBalanced {
		t.Fatalf("result = %+v, want healthy account ahead of recently degraded cheap account", result)
	}
}

func TestBalancedPolicyStillBalancesCostWhenAllCandidatesExceedLatencyTarget(t *testing.T) {
	fastExpensive := with(baseCandidate("fast-expensive"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.12)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
		c.TTFTP90MS = intPtr(3000)
	})
	slightlySlowerCheap := with(baseCandidate("slightly-slower-cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
		c.TTFTP90MS = intPtr(3100)
	})
	req := baseRequest(fastExpensive, slightlySlowerCheap)
	req.MaxAcceptableTTFTMS = 2500
	req.Policy.DispatchStrategy = DispatchStrategyBalanced

	result := SelectChannel(req)

	if result.AccountID != slightlySlowerCheap.AccountID || result.Reason != ReasonBalanced {
		t.Fatalf("result = %+v, want balanced cost choice even when all candidates exceed latency target", result)
	}
}

func TestStablePolicyUsesRecentRecoveryInsteadOfOld24hFailures(t *testing.T) {
	expensive := with(baseCandidate("expensive-history"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.03)
		c.ManualPriority = 1
		c.Metrics5m = WindowMetrics{Requests: 112, Successes: 112}
		c.Metrics30m = WindowMetrics{Requests: 809, Successes: 809}
		c.Metrics1h = WindowMetrics{Requests: 1200, Successes: 1198, Failures: 2}
		c.Metrics24h = WindowMetrics{Requests: 8706, Successes: 8396, Failures: 310}
		c.Requests24h = 8706
		c.SuccessRate24h = 0.9644
		c.ErrorRate24h = 0.0356
		c.TTFTP90MS = intPtr(2500)
	})
	cheapRecovered := with(baseCandidate("cheap-recovered"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.02)
		c.ManualPriority = 10
		c.Metrics5m = WindowMetrics{Requests: 14, Successes: 14}
		c.Metrics30m = WindowMetrics{Requests: 27, Successes: 27}
		c.Metrics1h = WindowMetrics{Requests: 45, Successes: 44, Failures: 1}
		c.Metrics24h = WindowMetrics{Requests: 445, Successes: 277, Failures: 168}
		c.Requests24h = 445
		c.SuccessRate24h = 0.6225
		c.ErrorRate24h = 0.3775
		c.TTFTP90MS = intPtr(936)
	})
	req := baseRequest(expensive, cheapRecovered)
	req.Policy.DispatchStrategy = DispatchStrategyStableFirst

	result := SelectChannel(req)

	if result.AccountID != "cheap-recovered" {
		t.Fatalf("selected %q, want recently stable cheaper account; scores=%+v", result.AccountID, result.Details.Scores)
	}
}

func TestStabilityRankingUsesRecentAndHistoricalWindows(t *testing.T) {
	recentSpike := with(baseCandidate("recent-spike"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 60, Successes: 54, Failures: 6}
		c.Metrics1h = WindowMetrics{Requests: 120, Successes: 96, Failures: 24}
	})
	steady := with(baseCandidate("steady"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 18, Failures: 2}
		c.Metrics30m = WindowMetrics{Requests: 60, Successes: 57, Failures: 3}
		c.Metrics1h = WindowMetrics{Requests: 120, Successes: 114, Failures: 6}
	})

	spikeScore := stabilityScore(recentSpike)
	steadyScore := stabilityScore(steady)
	if spikeScore >= steadyScore {
		t.Fatalf("5m spike must not outweigh steadier 30m/1h history: spike=%f steady=%f", spikeScore, steadyScore)
	}
}

func TestRecentFailuresAreNotHiddenByStrong24hHistory(t *testing.T) {
	candidate := with(baseCandidate("recently-failing"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 4, Failures: 6}
		c.Metrics30m = WindowMetrics{Requests: 60, Successes: 42, Failures: 18}
		c.Metrics24h = WindowMetrics{Requests: 10_000, Successes: 9990, Failures: 10}
		c.Requests24h = 10_000
		c.SuccessRate24h = 0.999
		c.ErrorRate24h = 0.001
	})
	req := baseRequest(candidate)

	if grade := GradeCandidateHealth(req, candidate); grade != CandidateHealthUnhealthy {
		t.Fatalf("grade = %q, want unhealthy from recent failures", grade)
	}
	if score := stabilityScore(candidate); score >= stabilityPriorScore {
		t.Fatalf("stability = %f, want recent failures below prior despite strong 24h history", score)
	}
}

func TestSlowSuccessfulCandidateIsDegradedAndRemainsDispatchable(t *testing.T) {
	candidate := with(baseCandidate("slow-success"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 6, Successes: 6}
		c.Metrics30m = WindowMetrics{Requests: 30, Successes: 30, DegradedSuccesses: 8, SevereSlowSuccesses: 4}
		c.ConsecutiveSlow = 3
		c.TTFTP90MS = intPtr(30_000)
		c.ProbeRecoveryReady = false
	})
	req := baseRequest(candidate)
	req.MaxAcceptableTTFTMS = 20_000

	if grade := GradeCandidateHealth(req, candidate); grade != CandidateHealthDegraded {
		t.Fatalf("grade = %q, want degraded for successful but slow account", grade)
	}
	result := SelectChannel(req)
	if result.Decision != DecisionSelected || result.AccountID != candidate.AccountID {
		t.Fatalf("result = %+v, want slow successful account to remain dispatchable", result)
	}
	if result.Details.SkippedByReason["awaiting_probe_recovery"] != 0 {
		t.Fatalf("slow successes must not require probe recovery: %+v", result.Details.SkippedByReason)
	}
}

func TestRecoverableSuspectCandidateUsesDegradedPathAfterCooldown(t *testing.T) {
	candidate := with(baseCandidate("recoverable-suspect"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrOverloaded
		c.ProbeRecoveryReady = false
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 19, Failures: 1}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 76, Failures: 4}
		c.CooldownUntilMS = int64Ptr(NowMS() - 1)
	})
	req := baseRequest(candidate)

	if grade := GradeCandidateHealth(req, candidate); grade != CandidateHealthDegraded {
		t.Fatalf("grade = %q, want degraded for recovered overload suspect", grade)
	}
	result := SelectChannel(req)
	if result.Decision != DecisionSelected || result.AccountID != candidate.AccountID || result.Reason != ReasonFallbackDegraded {
		t.Fatalf("result = %+v, want degraded fallback selection", result)
	}
	if result.Details.SkippedByReason["awaiting_probe_recovery"] != 0 {
		t.Fatalf("recoverable suspect must not wait for probe recovery: %+v", result.Details.SkippedByReason)
	}
}

func TestRecoverableSuspectCandidateCanDispatchImmediately(t *testing.T) {
	candidate := with(baseCandidate("recoverable-cooldown"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrRateLimited
		c.CooldownUntilMS = int64Ptr(NowMS() + 60_000)
		c.ProbeRecoveryReady = false
	})
	result := SelectChannel(baseRequest(candidate))
	if result.Decision != DecisionSelected || result.AccountID != candidate.AccountID || result.Reason != ReasonFallbackDegraded {
		t.Fatalf("result = %+v, want immediate degraded selection", result)
	}
	if result.Details.SkippedByReason["cooldown"] != 0 {
		t.Fatalf("cooldown skips = %+v, want none", result.Details.SkippedByReason)
	}
}

func TestAuthSuspectUsesLastResortUntilProbeRecovery(t *testing.T) {
	candidate := with(baseCandidate("auth-suspect"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrAuthError
		c.ProbeRecoveryReady = false
		c.CooldownUntilMS = int64Ptr(NowMS() - 1)
	})
	result := SelectChannel(baseRequest(candidate))

	if result.Decision != DecisionSelected || result.Reason != ReasonLastResort || result.AccountID != candidate.AccountID {
		t.Fatalf("result = %+v, want auth suspect only as last resort", result)
	}
	if result.Details.SkippedByReason["awaiting_probe_recovery"] != 1 {
		t.Fatalf("auth suspect should remain probe-gated: %+v", result.Details.SkippedByReason)
	}
}

func TestRealRequestSuccessMakesAuthSuspectDegradedWithoutProbe(t *testing.T) {
	candidate := with(baseCandidate("auth-recovered-by-real-request"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrAuthError
		c.ProbeRecoveryReady = false
		c.Metrics5m = WindowMetrics{Requests: 1, Successes: 1}
		c.Metrics30m = WindowMetrics{Requests: 1, Successes: 1}
	})
	req := baseRequest(candidate)

	if grade := GradeCandidateHealth(req, candidate); grade != CandidateHealthDegraded {
		t.Fatalf("grade = %q, want degraded after a successful real request", grade)
	}
	result := SelectChannel(req)
	if result.Decision != DecisionSelected || result.AccountID != candidate.AccountID || result.Reason != ReasonFallbackDegraded {
		t.Fatalf("result = %+v, want real-request recovery to be dispatchable", result)
	}
	if result.Details.SkippedByReason["awaiting_probe_recovery"] != 0 {
		t.Fatalf("real-request recovery must not wait for probe recovery: %+v", result.Details.SkippedByReason)
	}
}

func TestCostFirstDistributesComparableDegradedCandidates(t *testing.T) {
	degraded := func(id string) ChannelCandidate {
		return with(baseCandidate(id), func(c *ChannelCandidate) {
			c.HealthStatus = HealthSuspect
			c.LastErrorType = ErrAuthError
			c.ProbeRecoveryReady = false
			c.Metrics5m = WindowMetrics{Requests: 10, Successes: 10}
			c.Metrics30m = WindowMetrics{Requests: 40, Successes: 40}
		})
	}
	left, right := degraded("comparable-left"), degraded("comparable-right")
	req := baseRequest(left, right)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	seen := map[string]bool{}
	for i := 0; i < 64; i++ {
		req.RequestID = fmt.Sprintf("comparable-degraded-%d", i)
		result := SelectChannel(req)
		if result.Reason != ReasonCostFirst {
			t.Fatalf("result = %+v, want cost-first degraded selection", result)
		}
		seen[result.AccountID] = true
	}
	if len(seen) != 2 {
		t.Fatalf("comparable degraded candidates selected %v, want both accounts to receive traffic", seen)
	}
}

func TestCostPolicyKeepsHealthyCandidateAheadOfCheaperDegradedCandidate(t *testing.T) {
	healthyExpensive := with(baseCandidate("healthy-expensive"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.10)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics24h = WindowMetrics{Requests: 1000, Successes: 980, Failures: 20}
		c.TTFTP90MS = intPtr(1000)
	})
	degradedCheap := with(baseCandidate("degraded-cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.06)
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 10, DegradedSuccesses: 3}
		c.Metrics30m = WindowMetrics{Requests: 50, Successes: 50, DegradedSuccesses: 16}
		c.Metrics24h = WindowMetrics{Requests: 1000, Successes: 930, Failures: 70}
		c.TTFTP90MS = intPtr(3600)
	})
	req := baseRequest(healthyExpensive, degradedCheap)
	req.MaxAcceptableTTFTMS = 2500
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)

	if result.AccountID != "healthy-expensive" || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want healthy candidate ahead of cheaper degraded candidate", result)
	}
}

func TestCostFirstUsesQualityBeforeCostWithinDegradedCandidates(t *testing.T) {
	qualityCandidate := with(baseCandidate("quality-degraded"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.14)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 18, Failures: 2, DegradedSuccesses: 2}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 76, Failures: 4, DegradedSuccesses: 8}
		c.TTFTP90MS = intPtr(3000)
	})
	cheapCandidate := with(baseCandidate("cheap-degraded"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 16, Failures: 4}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 60, Failures: 20}
		c.TTFTP90MS = intPtr(3100)
	})
	req := baseRequest(qualityCandidate, cheapCandidate)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)

	if result.AccountID != qualityCandidate.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want higher-quality degraded candidate", result)
	}
}

func TestCostFirstPrefersFreshProbeCandidateOverCheapFailingCandidate(t *testing.T) {
	cheapFailing := with(baseCandidate("cheap-failing"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrOverloaded
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 8, Failures: 12}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 40, Failures: 40}
		c.TTFTP90MS = intPtr(10_000)
		c.ProbeRecoveryReady = false
	})
	freshProbe := with(baseCandidate("fresh-probe"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.08)
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.LastSuccessAgeMS = nil
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics24h = WindowMetrics{}
		c.ProbeRecoveryReady = true
	})
	req := baseRequest(cheapFailing, freshProbe)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)

	if result.AccountID != freshProbe.AccountID || result.Reason != ReasonExploration {
		t.Fatalf("result = %+v, want fresh-probe candidate ahead of cheap failing candidate", result)
	}
}

func TestCostFirstUsesCheaperDegradedCandidateWithinQualityTolerance(t *testing.T) {
	healthy := with(baseCandidate("healthy-expensive"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.14)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
		c.TTFTP90MS = intPtr(1800)
	})
	degradedCheap := with(baseCandidate("degraded-cheap"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.06)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 19, Failures: 1, DegradedSuccesses: 2}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 76, Failures: 4, DegradedSuccesses: 8}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 152, Failures: 8, DegradedSuccesses: 16}
		c.TTFTP90MS = intPtr(2200)
	})
	req := baseRequest(healthy, degradedCheap)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)

	if result.AccountID != degradedCheap.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want cheaper degraded candidate within quality tolerance", result)
	}
}

func TestCostFirstRequiresRecentEvidenceForIdleCandidates(t *testing.T) {
	proven := with(baseCandidate("proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.10)
		c.Metrics30m = WindowMetrics{Requests: 20, Successes: 20}
	})
	idle := with(baseCandidate("idle"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.01)
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.TTFTP90MS = nil
		c.ProbeRecoveryReady = false
	})
	req := baseRequest(proven, idle)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)

	if result.AccountID != proven.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want recent-evidence candidate over idle candidate", result)
	}
}

func TestCostFirstRejectsStaleHistoryWithoutRecentEvidence(t *testing.T) {
	proven := with(baseCandidate("proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.10)
		c.Metrics30m = WindowMetrics{Requests: 20, Successes: 20}
	})
	stale := with(baseCandidate("stale"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.01)
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{}
		c.Metrics24h = WindowMetrics{}
		c.Requests24h = 500
		c.SuccessRate24h = 0.99
		c.ErrorRate24h = 0.01
		c.LastSuccessAgeMS = int64Ptr(31 * 60 * 1000)
		c.ProbeRecoveryReady = false
	})
	req := baseRequest(proven, stale)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)

	if result.AccountID != proven.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want recent-evidence candidate over stale history", result)
	}
}

func TestCostFirstAllowsIdleCandidateAfterFreshProbe(t *testing.T) {
	proven := with(baseCandidate("proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.10)
		c.Metrics30m = WindowMetrics{Requests: 20, Successes: 20}
	})
	probed := with(baseCandidate("probed"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.01)
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.TTFTP90MS = nil
		c.ProbeRecoveryReady = true
	})
	req := baseRequest(proven, probed)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	for i := 0; i < 1000; i++ {
		req.RequestID = fmt.Sprintf("probe-explore-%d", i)
		if hashBucket(req.RequestID)%unobservedExplorationModulo != 0 {
			continue
		}
		result := SelectChannel(req)
		if result.AccountID != probed.AccountID || result.Reason != ReasonExploration {
			t.Fatalf("result = %+v, want bounded fresh-probe exploration", result)
		}
		return
	}
	t.Fatal("failed to find deterministic probe exploration bucket")
}

func TestCostFirstExploresCheaperProbeCandidateDespiteStickyAccount(t *testing.T) {
	sticky := with(baseCandidate("sticky"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.08)
		c.Metrics5m = WindowMetrics{Requests: 30, Successes: 30}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
	})
	probe := with(baseCandidate("cheaper-probe"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.06)
		c.HealthStatus = HealthSuspect
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.LastSuccessAgeMS = nil
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{}
		c.Metrics24h = WindowMetrics{}
		c.ProbeRecoveryReady = true
	})
	req := baseRequest(sticky, probe)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	req.SessionKey = "session-1"
	req.Sticky = &StickyState{AccountID: sticky.AccountID, UpdatedAtMS: NowMS() - 1000}

	for i := 0; i < 1000; i++ {
		req.RequestID = fmt.Sprintf("sticky-probe-explore-%d", i)
		if hashBucket(req.RequestID)%unobservedExplorationModulo != 0 {
			continue
		}
		result := SelectChannel(req)
		if result.AccountID != probe.AccountID || result.Reason != ReasonExploration {
			t.Fatalf("result = %+v, want cheaper probe candidate to receive bounded exploration", result)
		}
		return
	}
	t.Fatal("failed to find deterministic exploration bucket")
}

func TestCostFirstKeepsStickyAccountWhenProbeCandidateIsNotMateriallyCheaper(t *testing.T) {
	sticky := with(baseCandidate("sticky"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.08)
		c.Metrics5m = WindowMetrics{Requests: 30, Successes: 30}
		c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
	})
	probe := with(baseCandidate("near-price-probe"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.079)
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.LastSuccessAgeMS = nil
		c.Metrics5m = WindowMetrics{}
		c.Metrics30m = WindowMetrics{}
		c.Metrics1h = WindowMetrics{}
		c.Metrics24h = WindowMetrics{}
		c.ProbeRecoveryReady = true
	})
	req := baseRequest(sticky, probe)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	req.SessionKey = "session-1"
	req.Sticky = &StickyState{AccountID: sticky.AccountID, UpdatedAtMS: NowMS() - 1000}

	for i := 0; i < 1000; i++ {
		req.RequestID = fmt.Sprintf("sticky-near-price-%d", i)
		if hashBucket(req.RequestID)%unobservedExplorationModulo == 0 {
			continue
		}
		result := SelectChannel(req)
		if result.AccountID != sticky.AccountID || result.Reason != ReasonSticky {
			t.Fatalf("result = %+v, want sticky account to remain for near-equal probe cost", result)
		}
		return
	}
	t.Fatal("failed to find deterministic non-exploration bucket")
}

func TestProbeOnlyCandidateDoesNotEnterNormalCostCohort(t *testing.T) {
	proven := with(baseCandidate("proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.10)
		c.Metrics30m = WindowMetrics{Requests: 20, Successes: 20}
	})
	probed := with(baseCandidate("probed"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.01)
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.LastSuccessAgeMS = nil
		c.TTFTP90MS = nil
		c.ProbeRecoveryReady = true
	})
	req := baseRequest(proven, probed)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	for i := 0; i < 1000; i++ {
		req.RequestID = fmt.Sprintf("probe-normal-%d", i)
		if hashBucket(req.RequestID)%unobservedExplorationModulo == 0 {
			continue
		}
		result := SelectChannel(req)
		if result.AccountID != proven.AccountID || result.Reason != ReasonCostFirst {
			t.Fatalf("result = %+v, want proven account outside exploration bucket", result)
		}
		return
	}
	t.Fatal("failed to find deterministic non-exploration bucket")
}

func TestDegradedFallbackIgnoresManualPriorityWhenHealthDiffers(t *testing.T) {
	stable := with(baseCandidate("stable-degraded"), func(c *ChannelCandidate) {
		c.ManualPriority = 1
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20, DegradedSuccesses: 4}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80, DegradedSuccesses: 12}
		c.TTFTP90MS = intPtr(4000)
	})
	operatorPreferredButBad := with(baseCandidate("preferred-but-bad"), func(c *ChannelCandidate) {
		c.ManualPriority = 200
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 4, Failures: 16}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 16, Failures: 64}
		c.TTFTP90MS = intPtr(8000)
	})
	req := baseRequest(stable, operatorPreferredButBad)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)
	if result.AccountID != stable.AccountID || result.Reason != ReasonFallbackDegraded {
		t.Fatalf("result = %+v, want stable lower-cost candidate despite manual priority", result)
	}
}

func TestRepeatedDispatchFailureStreakQuarantinesCandidate(t *testing.T) {
	candidate := with(baseCandidate("repeated-failure"), func(c *ChannelCandidate) {
		c.DispatchFailureStreak = 1
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrRateLimited
	})
	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade == CandidateHealthUnhealthy {
		t.Fatalf("grade = %q, want a single dispatch failure to only degrade the account", grade)
	}
	candidate.DispatchFailureStreak = 2
	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade != CandidateHealthUnhealthy {
		t.Fatalf("grade = %q, want unhealthy once the failure streak reaches the quarantine threshold", grade)
	}
	candidate.ProbeRecoveryReady = true
	if grade := GradeCandidateHealth(baseRequest(candidate), candidate); grade == CandidateHealthUnhealthy {
		t.Fatalf("recovery probe should release dispatch quarantine: %q", grade)
	}
}

func TestCostPolicyKeepsStickyWithinSameCostWhenHealthy(t *testing.T) {
	sticky := with(baseCandidate("sticky"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.07)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.TTFTP90MS = intPtr(1500)
	})
	sameCostBetter := with(baseCandidate("same-cost-better"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.07)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.TTFTP90MS = intPtr(900)
	})
	req := baseRequest(sameCostBetter, sticky)
	req.SessionKey = "user-1"
	req.Sticky = &StickyState{AccountID: "sticky", UpdatedAtMS: NowMS() - 1000}
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)

	if result.AccountID != "sticky" || result.Reason != ReasonSticky {
		t.Fatalf("result = %+v, want sticky same-cost account", result)
	}
}

func TestSelectUsesHighestHealthCandidateWhenAllCandidatesAreUnhealthy(t *testing.T) {
	worse := with(baseCandidate("worse"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 1, Failures: 9, SevereSlowSuccesses: 1}
		c.Metrics30m = WindowMetrics{Requests: 50, Successes: 10, Failures: 40}
		c.TTFTP90MS = intPtr(60_000)
	})
	leastBad := with(baseCandidate("least-bad"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.08)
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 5, Failures: 5}
		c.Metrics30m = WindowMetrics{Requests: 50, Successes: 25, Failures: 25}
		c.TTFTP90MS = intPtr(20_000)
	})
	req := baseRequest(worse, leastBad)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)

	if result.Decision != DecisionSelected || result.Reason != ReasonLastResort || result.AccountID != leastBad.AccountID {
		t.Fatalf("result = %+v, want least-bad unhealthy fallback", result)
	}
}

func TestUnhealthyCandidateIsLastResortUntilSuccessfulProbe(t *testing.T) {
	unhealthy := with(baseCandidate("unhealthy"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 2, Failures: 8}
		c.Metrics30m = WindowMetrics{Requests: 50, Successes: 20, Failures: 30}
	})

	fallback := SelectChannel(baseRequest(unhealthy))
	if fallback.Decision != DecisionSelected || fallback.Reason != ReasonLastResort || fallback.AccountID != unhealthy.AccountID || fallback.Details.SkippedByReason["awaiting_probe_recovery"] != 1 {
		t.Fatalf("fallback result = %+v", fallback)
	}

	unhealthy.ProbeRecoveryReady = true
	trial := SelectChannel(baseRequest(unhealthy))
	if trial.Decision != DecisionSelected || trial.AccountID != unhealthy.AccountID {
		t.Fatalf("trial result = %+v", trial)
	}
}

func TestSelectDoesNotDelayHealthyCandidateForCooldown(t *testing.T) {
	now := NowMS()
	candidate := with(baseCandidate("cooling"), func(c *ChannelCandidate) {
		c.CooldownUntilMS = int64Ptr(now + 60_000)
	})

	result := SelectChannel(baseRequest(candidate))

	if result.Decision != DecisionSelected || result.AccountID != candidate.AccountID {
		t.Fatalf("result = %+v, want candidate to be immediately eligible", result)
	}
	if result.Details.SkippedByReason["cooldown"] != 0 {
		t.Fatalf("cooldown skips = %+v, want none", result.Details.SkippedByReason)
	}
}

func TestSelectUsesMostRecentlySuccessfulUnhealthyCandidateAsLastResort(t *testing.T) {
	older := with(baseCandidate("older"), func(c *ChannelCandidate) {
		c.LastSuccessAgeMS = int64Ptr(300_000)
		c.Metrics5m = WindowMetrics{Requests: 10, Failures: 10}
		c.Metrics30m = WindowMetrics{Requests: 20, Failures: 20}
	})
	newer := with(baseCandidate("newer"), func(c *ChannelCandidate) {
		c.LastSuccessAgeMS = int64Ptr(30_000)
		c.Metrics5m = WindowMetrics{Requests: 10, Failures: 10}
		c.Metrics30m = WindowMetrics{Requests: 20, Failures: 20}
	})

	result := SelectChannel(baseRequest(older, newer))

	if result.Decision != DecisionSelected || result.Reason != ReasonLastResort || result.AccountID != newer.AccountID {
		t.Fatalf("result = %+v, want most recently successful unhealthy fallback", result)
	}
}

func TestSelectLastResortDoesNotReuseCallerExcludedAccount(t *testing.T) {
	older := with(baseCandidate("older"), func(c *ChannelCandidate) { c.LastSuccessAgeMS = int64Ptr(120_000) })
	newer := with(baseCandidate("newer"), func(c *ChannelCandidate) { c.LastSuccessAgeMS = int64Ptr(10_000) })
	req := baseRequest(older, newer)
	req.ExcludedAccountIDs = map[string]struct{}{"older": {}, "newer": {}}

	result := SelectChannel(req)

	if result.Decision != DecisionNoChannel || result.Reason != ReasonNoDispatchableChannel {
		t.Fatalf("result = %+v, want no channel after all candidates were excluded", result)
	}
	if result.Details.SkippedByReason["caller_excluded"] != 2 {
		t.Fatalf("caller exclusions = %+v", result.Details.SkippedByReason)
	}
}

func TestSelectLastResortDoesNotReuseHealthyExcludedAccount(t *testing.T) {
	healthy := with(baseCandidate("healthy"), func(c *ChannelCandidate) {
		c.LastSuccessAgeMS = int64Ptr(120_000)
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 10}
		c.Metrics30m = WindowMetrics{Requests: 60, Successes: 60}
	})
	recentUnhealthy := with(baseCandidate("recent-unhealthy"), func(c *ChannelCandidate) {
		c.LastSuccessAgeMS = int64Ptr(5_000)
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 1, Failures: 9}
		c.Metrics30m = WindowMetrics{Requests: 60, Successes: 7, Failures: 53}
		c.ConsecutiveFailures = 6
	})
	req := baseRequest(healthy, recentUnhealthy)
	req.ExcludedAccountIDs = map[string]struct{}{
		healthy.AccountID:         {},
		recentUnhealthy.AccountID: {},
	}

	result := SelectChannel(req)

	if result.Decision != DecisionNoChannel || result.Reason != ReasonNoDispatchableChannel {
		t.Fatalf("result = %+v, want no channel after all candidates were excluded", result)
	}
	if result.Details.SkippedByReason["caller_excluded"] != 2 {
		t.Fatalf("caller exclusions = %+v", result.Details.SkippedByReason)
	}
}

func TestSelectLastResortIgnoresExcludedHealthyCandidates(t *testing.T) {
	healthy := with(baseCandidate("healthy"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
	})
	knownBad := with(baseCandidate("known-bad"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthSuspect
		c.LastErrorType = ErrAuthError
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 1, Failures: 9}
		c.Metrics30m = WindowMetrics{Requests: 50, Successes: 5, Failures: 45}
		c.ConsecutiveFailures = 6
	})

	tests := []struct {
		name    string
		exclude func(*SelectRequest)
	}{
		{
			name: "caller exclusion",
			exclude: func(req *SelectRequest) {
				req.ExcludedAccountIDs = map[string]struct{}{healthy.AccountID: {}}
			},
		},
		{
			name: "lease exclusion",
			exclude: func(req *SelectRequest) {
				req.LeaseExcludedAccountIDs = map[string]struct{}{healthy.AccountID: {}}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := baseRequest(healthy, knownBad)
			test.exclude(&req)

			result := SelectChannel(req)

			if result.Decision != DecisionSelected || result.Reason != ReasonLastResort || result.AccountID != knownBad.AccountID {
				t.Fatalf("result = %+v, want excluded healthy candidate ignored and known-bad last resort selected", result)
			}
		})
	}
}

func TestSelectUsesDegradedFallbackWhenHealthyCapacityIsUnavailable(t *testing.T) {
	healthy := with(baseCandidate("healthy-busy"), func(c *ChannelCandidate) {
		c.MaxConcurrency = 1
		c.Inflight = 1
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
	})
	unhealthy := with(baseCandidate("known-bad"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 10, Successes: 1, Failures: 9}
		c.Metrics30m = WindowMetrics{Requests: 50, Successes: 5, Failures: 45}
		c.ConsecutiveFailures = 5
	})

	result := SelectChannel(baseRequest(healthy, unhealthy))

	if result.Decision != DecisionSelected || result.Reason != ReasonLastResort || result.AccountID != unhealthy.AccountID {
		t.Fatalf("result = %+v, want the available degraded fallback when healthy capacity is unavailable", result)
	}
	if result.Details.SkippedByReason["concurrency_full"] != 1 {
		t.Fatalf("skips = %+v, want healthy capacity diagnostic", result.Details.SkippedByReason)
	}
}

func TestSelectLastResortNeverUsesHardIneligibleAccount(t *testing.T) {
	tests := []struct {
		name      string
		candidate ChannelCandidate
		reason    string
	}{
		{name: "disabled", candidate: with(baseCandidate("disabled"), func(c *ChannelCandidate) { c.Enabled = false }), reason: "disabled"},
		{name: "wrong platform", candidate: with(baseCandidate("wrong-platform"), func(c *ChannelCandidate) { c.Platform = "anthropic" }), reason: "platform_mismatch"},
		{name: "wrong group", candidate: with(baseCandidate("wrong-group"), func(c *ChannelCandidate) { c.GroupIDs = []string{"other"} }), reason: "group_mismatch"},
		{name: "unsupported model", candidate: with(baseCandidate("unsupported"), func(c *ChannelCandidate) { c.ModelPatterns = []string{"claude-opus-*"} }), reason: "model_unsupported"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := SelectChannel(baseRequest(test.candidate))
			if result.Decision != DecisionNoChannel || result.Reason != ReasonNoDispatchableChannel {
				t.Fatalf("result = %+v", result)
			}
			if result.Details.SkippedByReason[test.reason] != 1 {
				t.Fatalf("skips = %+v", result.Details.SkippedByReason)
			}
		})
	}
}

func TestSelectLastResortDoesNotOvercommitConcurrency(t *testing.T) {
	full := with(baseCandidate("full"), func(c *ChannelCandidate) {
		c.MaxConcurrency = 1
		c.Inflight = 1
	})

	result := SelectChannel(baseRequest(full))

	if result.Decision != DecisionNoChannel || result.Reason != ReasonNoDispatchableChannel {
		t.Fatalf("result = %+v", result)
	}
	if result.Details.SkippedByReason["concurrency_full"] != 1 {
		t.Fatalf("skips = %+v", result.Details.SkippedByReason)
	}
}

func TestSelectTreatsZeroUpstreamConcurrencyAsUnlimited(t *testing.T) {
	// Sub2API 用 accounts.concurrency <= 0 表示"不限并发"。SubPilot 过去按
	// 字面当成零容量，这类账号会永远被记成 concurrency_full，连兜底候选都
	// 进不去，看起来就是"健康账号从来不参与调度"。
	unlimited := with(baseCandidate("unlimited"), func(c *ChannelCandidate) {
		c.MaxConcurrency = 0
	})

	result := SelectChannel(baseRequest(unlimited))

	if result.Decision != DecisionSelected || result.AccountID != "unlimited" {
		t.Fatalf("result = %+v", result)
	}
	if result.Details.SkippedByReason["concurrency_full"] != 0 {
		t.Fatalf("skips = %+v", result.Details.SkippedByReason)
	}
}

func TestSelectStillStopsUnlimitedAccountAtTheSafetyCap(t *testing.T) {
	atCap := with(baseCandidate("at-cap"), func(c *ChannelCandidate) {
		c.MaxConcurrency = 0
		c.Inflight = EffectiveConcurrency(0)
	})

	result := SelectChannel(baseRequest(atCap))

	if result.Decision != DecisionNoChannel || result.Details.SkippedByReason["concurrency_full"] != 1 {
		t.Fatalf("result = %+v", result)
	}
}

func TestInflightPenaltyDoesNotTreatUnlimitedAccountAsSaturated(t *testing.T) {
	if got := inflightPenalty(ChannelCandidate{MaxConcurrency: 0, Inflight: 0}); got != 0 {
		t.Fatalf("penalty for idle unlimited account = %v, want 0", got)
	}
	if got := inflightPenalty(ChannelCandidate{MaxConcurrency: 3, Inflight: 3}); got != -200 {
		t.Fatalf("penalty for saturated capped account = %v, want -200", got)
	}
	if got := inflightPenalty(ChannelCandidate{MaxConcurrency: 0, Inflight: EffectiveConcurrency(0)}); got != -200 {
		t.Fatalf("penalty for saturated unlimited account = %v, want -200", got)
	}
}

func TestSelectKeepsStickyWhenHealthyEnough(t *testing.T) {
	sticky := with(baseCandidate("sticky"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.10)
		c.SuccessRate24h = 0.985
		c.ErrorRate24h = 0.015
		c.TTFTP50MS = intPtr(1200)
		c.TTFTP90MS = intPtr(1700)
	})
	fresh := with(baseCandidate("fresh"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.07)
		c.SuccessRate24h = 0.99
		c.ErrorRate24h = 0.01
		c.TTFTP50MS = intPtr(1000)
		c.TTFTP90MS = intPtr(1400)
	})
	req := baseRequest(fresh, sticky)
	req.SessionKey = "user-1"
	req.Sticky = &StickyState{AccountID: "sticky", UpdatedAtMS: NowMS() - 1000}

	result := SelectChannel(req)

	if result.AccountID != "sticky" || result.Reason != ReasonSticky {
		t.Fatalf("result = %+v", result)
	}
}

func TestSelectForcedAccountBypassesSmartScoring(t *testing.T) {
	forced := with(baseCandidate("forced"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.20)
		c.SuccessRate24h = 0.96
		c.ErrorRate24h = 0.04
		c.TTFTP50MS = intPtr(2400)
		c.TTFTP90MS = intPtr(3000)
	})
	best := with(baseCandidate("best"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
		c.SuccessRate24h = 0.999
		c.ErrorRate24h = 0.001
		c.TTFTP50MS = intPtr(500)
		c.TTFTP90MS = intPtr(700)
	})
	req := baseRequest(best, forced)
	req.Policy.ForcedAccountID = "forced"

	result := SelectChannel(req)

	if result.AccountID != "forced" || result.Reason != ReasonForcedAccount {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Details.Scores) != 0 {
		t.Fatalf("forced mode should not score candidates: %+v", result.Details.Scores)
	}
}

func TestQualityStrategiesDoNotLetOAuthPreferenceOverridePolicy(t *testing.T) {
	stable := with(baseCandidate("stable-api-key"), func(c *ChannelCandidate) {
		c.AccountType = "apikey"
		c.Metrics30m = WindowMetrics{Requests: 100, Successes: 100}
		c.Metrics1h = WindowMetrics{Requests: 200, Successes: 200}
		c.TTFTP90MS = intPtr(900)
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
	})
	oauth := with(baseCandidate("oauth-slow"), func(c *ChannelCandidate) {
		c.AccountType = "oauth"
		c.Metrics30m = WindowMetrics{Requests: 100, Successes: 80, Failures: 20}
		c.Metrics1h = WindowMetrics{Requests: 200, Successes: 160, Failures: 40}
		c.TTFTP90MS = intPtr(2000)
		c.CostCNYPerOfficialUSD = floatPtr(0.12)
	})
	req := baseRequest(stable, oauth)
	if grade := GradeCandidateHealth(req, oauth); grade != CandidateHealthHealthy {
		t.Fatalf("test setup: OAuth grade = %q, want healthy", grade)
	}

	for _, strategy := range []DispatchStrategy{DispatchStrategyStableFirst, DispatchStrategyBalanced} {
		t.Run(string(strategy), func(t *testing.T) {
			req.Policy.DispatchStrategy = strategy
			req.Policy.OAuthPreference = OAuthPreferencePreferHealthy
			result := SelectChannel(req)

			if result.AccountID != stable.AccountID {
				t.Fatalf("selected %q, want materially better and cheaper account; scores=%+v", result.AccountID, result.Details.Scores)
			}
			for _, score := range result.Details.Scores {
				wantBonus := 0.0
				if score.AccountID == oauth.AccountID {
					wantBonus = oauthSchedulingBonus
				}
				if score.Components.OAuthBonus != wantBonus {
					t.Fatalf("account %q OAuth bonus = %v, want %v", score.AccountID, score.Components.OAuthBonus, wantBonus)
				}
			}
		})
	}
}

func TestQualityStrategiesPreferHealthyOAuthAccountTypes(t *testing.T) {
	for _, strategy := range []DispatchStrategy{DispatchStrategyStableFirst, DispatchStrategyBalanced} {
		t.Run(string(strategy), func(t *testing.T) {
			apiKey := with(baseCandidate("api-key"), func(c *ChannelCandidate) {
				c.AccountType = "apikey"
				c.CostCNYPerOfficialUSD = floatPtr(0.04)
			})
			setupToken := with(baseCandidate("setup-token"), func(c *ChannelCandidate) {
				c.AccountType = " SETUP-TOKEN "
				c.NativePriority = 10
				c.CostCNYPerOfficialUSD = floatPtr(0.055)
			})
			req := baseRequest(apiKey, setupToken)
			req.Policy.DispatchStrategy = strategy
			req.Policy.OAuthPreference = OAuthPreferencePreferHealthy

			result := SelectChannel(req)

			if result.AccountID != setupToken.AccountID {
				t.Fatalf("selected %q, want healthy setup-token OAuth account; scores=%+v", result.AccountID, result.Details.Scores)
			}
		})
	}
}

func TestOAuthPreferenceOffUsesStrategyWithoutOAuthBonus(t *testing.T) {
	for _, strategy := range []DispatchStrategy{DispatchStrategyStableFirst, DispatchStrategyCostFirst, DispatchStrategyBalanced} {
		t.Run(string(strategy), func(t *testing.T) {
			apiKey := with(baseCandidate("cheap-api-key"), func(c *ChannelCandidate) {
				c.AccountType = "apikey"
				c.CostCNYPerOfficialUSD = floatPtr(0.04)
			})
			oauth := with(baseCandidate("expensive-oauth"), func(c *ChannelCandidate) {
				c.AccountType = "oauth"
				c.CostCNYPerOfficialUSD = floatPtr(0.12)
			})
			req := baseRequest(apiKey, oauth)
			req.Policy.DispatchStrategy = strategy
			req.Policy.OAuthPreference = OAuthPreferenceOff

			result := SelectChannel(req)

			if result.AccountID != apiKey.AccountID {
				t.Fatalf("selected %q, want cheaper and higher-quality API key with OAuth preference off; scores=%+v", result.AccountID, result.Details.Scores)
			}
			for _, score := range result.Details.Scores {
				if score.Components.OAuthBonus != 0 {
					t.Fatalf("account %q OAuth bonus = %v, want zero while preference is off", score.AccountID, score.Components.OAuthBonus)
				}
			}
		})
	}
}

func TestHealthyTiebreakPrefersOAuthWithinEquivalentCandidates(t *testing.T) {
	for _, strategy := range []DispatchStrategy{DispatchStrategyStableFirst, DispatchStrategyCostFirst, DispatchStrategyBalanced} {
		t.Run(string(strategy), func(t *testing.T) {
			apiKey := with(baseCandidate("api-key"), func(c *ChannelCandidate) { c.AccountType = "apikey" })
			oauth := with(baseCandidate("oauth"), func(c *ChannelCandidate) { c.AccountType = "oauth" })
			req := baseRequest(apiKey, oauth)
			req.Policy.DispatchStrategy = strategy
			req.Policy.OAuthPreference = OAuthPreferenceHealthyTiebreak

			result := SelectChannel(req)

			if result.AccountID != oauth.AccountID {
				t.Fatalf("selected %q, want OAuth as equivalent-candidate tiebreak", result.AccountID)
			}
		})
	}
}

func TestOAuthPreferenceDoesNotPromoteDegradedOAuth(t *testing.T) {
	for _, strategy := range []DispatchStrategy{DispatchStrategyStableFirst, DispatchStrategyCostFirst, DispatchStrategyBalanced} {
		t.Run(string(strategy), func(t *testing.T) {
			apiKey := with(baseCandidate("api-key"), func(c *ChannelCandidate) {
				c.AccountType = "apikey"
				c.CostCNYPerOfficialUSD = floatPtr(0.04)
			})
			oauth := with(baseCandidate("degraded-oauth"), func(c *ChannelCandidate) {
				c.AccountType = "oauth"
				c.CostCNYPerOfficialUSD = floatPtr(0.12)
				c.TTFTP90MS = intPtr(4000)
			})
			req := baseRequest(apiKey, oauth)
			req.Policy.DispatchStrategy = strategy
			req.Policy.OAuthPreference = OAuthPreferencePreferHealthy
			if grade := GradeCandidateHealth(req, oauth); grade != CandidateHealthDegraded {
				t.Fatalf("test setup: OAuth grade = %q, want degraded", grade)
			}

			result := SelectChannel(req)

			if result.AccountID != apiKey.AccountID {
				t.Fatalf("selected %q, degraded OAuth must not receive healthy preference", result.AccountID)
			}
			for _, score := range result.Details.Scores {
				if score.AccountID == oauth.AccountID && score.Components.OAuthBonus != 0 {
					t.Fatalf("degraded OAuth bonus = %v, want zero", score.Components.OAuthBonus)
				}
			}
		})
	}
}

func TestCostFirstSelectsCheapestHealthyAccountWhenOAuthPreferenceOff(t *testing.T) {
	highestQuality := with(baseCandidate("highest-quality"), func(c *ChannelCandidate) {
		c.AccountType = "apikey"
		c.ManualPriority = 130
		c.CostCNYPerOfficialUSD = floatPtr(0.18)
	})
	bestTotalAndCost := with(baseCandidate("best-total-and-cost"), func(c *ChannelCandidate) {
		c.AccountType = "apikey"
		c.CostCNYPerOfficialUSD = floatPtr(0.01)
	})
	oauth := with(baseCandidate("oauth"), func(c *ChannelCandidate) {
		c.AccountType = "oauth"
		c.ManualPriority = -100
		c.CostCNYPerOfficialUSD = floatPtr(0.08)
	})
	req := baseRequest(highestQuality, bestTotalAndCost, oauth)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	req.Policy.OAuthPreference = OAuthPreferenceOff

	result := SelectChannel(req)

	if result.AccountID != bestTotalAndCost.AccountID {
		t.Fatalf("selected %q, want cheapest healthy account with OAuth preference off; scores=%+v", result.AccountID, result.Details.Scores)
	}
}

func TestCostFirstPrefersCheapestHealthyAccountOverExpensiveOAuth(t *testing.T) {
	cheapAPIKey := with(baseCandidate("cheap-api-key"), func(c *ChannelCandidate) {
		c.AccountType = "apikey"
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
	})
	expensiveOAuth := with(baseCandidate("expensive-oauth"), func(c *ChannelCandidate) {
		c.AccountType = "oauth"
		c.CostCNYPerOfficialUSD = floatPtr(0.12)
	})
	req := baseRequest(expensiveOAuth, cheapAPIKey)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	req.Policy.OAuthPreference = OAuthPreferencePreferHealthy

	result := SelectChannel(req)

	if result.AccountID != cheapAPIKey.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result=%+v, want cheapest healthy account despite global OAuth preference", result)
	}
}

func TestCostFirstUsesOAuthPreferenceOnlyForEqualLowestCost(t *testing.T) {
	cheapAPIKey := with(baseCandidate("cheap-api-key"), func(c *ChannelCandidate) {
		c.AccountType = "apikey"
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
	})
	cheapOAuth := with(baseCandidate("cheap-oauth"), func(c *ChannelCandidate) {
		c.AccountType = "setup-token"
		c.CostCNYPerOfficialUSD = floatPtr(0.04)
	})
	req := baseRequest(cheapAPIKey, cheapOAuth)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	req.Policy.OAuthPreference = OAuthPreferencePreferHealthy

	result := SelectChannel(req)

	if result.AccountID != cheapOAuth.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result=%+v, want OAuth to break an equal lowest-cost tie", result)
	}
}

func TestOAuthPreferenceDoesNotBypassEligibilityGates(t *testing.T) {
	tests := []struct {
		name   string
		reason string
		mutate func(*ChannelCandidate)
	}{
		{name: "model", reason: "model_unsupported", mutate: func(c *ChannelCandidate) { c.ModelPatterns = []string{"claude-*"} }},
		{name: "capacity", reason: "concurrency_full", mutate: func(c *ChannelCandidate) { c.MaxConcurrency, c.Inflight = 1, 1 }},
		{name: "health", reason: "awaiting_probe_recovery", mutate: func(c *ChannelCandidate) {
			c.Metrics5m = WindowMetrics{Requests: 10, Successes: 1, Failures: 9}
			c.Metrics30m = WindowMetrics{Requests: 50, Successes: 10, Failures: 40}
			c.ProbeRecoveryReady = false
		}},
	}
	for _, strategy := range []DispatchStrategy{DispatchStrategyStableFirst, DispatchStrategyCostFirst, DispatchStrategyBalanced} {
		for _, test := range tests {
			t.Run(string(strategy)+"/"+test.name, func(t *testing.T) {
				apiKey := with(baseCandidate("api-key"), func(c *ChannelCandidate) { c.AccountType = "apikey" })
				oauth := with(baseCandidate("oauth"), func(c *ChannelCandidate) {
					c.AccountType = "oauth"
					c.CostCNYPerOfficialUSD = floatPtr(0.01)
					test.mutate(c)
				})
				req := baseRequest(apiKey, oauth)
				req.Policy.DispatchStrategy = strategy
				req.Policy.OAuthPreference = OAuthPreferencePreferHealthy

				result := SelectChannel(req)

				if result.AccountID != apiKey.AccountID {
					t.Fatalf("selected %q, OAuth preference bypassed %s gate", result.AccountID, test.name)
				}
				if result.Details.SkippedByReason[test.reason] != 1 {
					t.Fatalf("skips=%+v, want %s=1", result.Details.SkippedByReason, test.reason)
				}
			})
		}
	}
}

func TestPreferHealthyOAuthDisplacesNonOAuthStickyAcrossStrategies(t *testing.T) {
	for _, strategy := range []DispatchStrategy{DispatchStrategyStableFirst, DispatchStrategyCostFirst, DispatchStrategyBalanced} {
		t.Run(string(strategy), func(t *testing.T) {
			sticky := with(baseCandidate("sticky-api-key"), func(c *ChannelCandidate) {
				c.AccountType = "apikey"
				c.CostCNYPerOfficialUSD = floatPtr(0.01)
			})
			oauth := with(baseCandidate("oauth"), func(c *ChannelCandidate) {
				c.AccountType = "oauth"
				c.CostCNYPerOfficialUSD = floatPtr(0.01)
			})
			req := baseRequest(oauth, sticky)
			req.SessionKey = "session-1"
			req.Sticky = &StickyState{AccountID: sticky.AccountID, UpdatedAtMS: NowMS() - 1000}
			req.Policy.DispatchStrategy = strategy
			req.Policy.OAuthPreference = OAuthPreferencePreferHealthy

			result := SelectChannel(req)

			if result.AccountID != oauth.AccountID {
				t.Fatalf("result=%+v, want explicit healthy OAuth cohort ahead of non-OAuth sticky account", result)
			}
		})
	}
}

func TestCostFirstDoesNotLetExpensiveStickyOverrideCheapestHealthyOAuth(t *testing.T) {
	sticky := with(baseCandidate("sticky-api-key"), func(c *ChannelCandidate) {
		c.AccountType = "apikey"
		c.CostCNYPerOfficialUSD = floatPtr(0.18)
	})
	oauth := with(baseCandidate("oauth"), func(c *ChannelCandidate) {
		c.AccountType = "oauth"
		c.CostCNYPerOfficialUSD = floatPtr(0.01)
	})
	req := baseRequest(sticky, oauth)
	req.SessionKey = "session-1"
	req.Sticky = &StickyState{AccountID: sticky.AccountID, UpdatedAtMS: NowMS() - 1000}
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	req.Policy.OAuthPreference = OAuthPreferencePreferHealthy

	result := SelectChannel(req)

	if result.AccountID != oauth.AccountID || result.Reason != ReasonCostFirst {
		t.Fatalf("result=%+v, want cheapest healthy OAuth account", result)
	}
}

func TestNativePriorityPreservesSub2APISmallerValueFirst(t *testing.T) {
	for _, strategy := range []DispatchStrategy{DispatchStrategyStableFirst, DispatchStrategyCostFirst} {
		t.Run(string(strategy), func(t *testing.T) {
			higherPriority := with(baseCandidate("priority-1"), func(c *ChannelCandidate) { c.NativePriority = 1 })
			lowerPriority := with(baseCandidate("priority-10"), func(c *ChannelCandidate) { c.NativePriority = 10 })
			req := baseRequest(lowerPriority, higherPriority)
			req.Policy.DispatchStrategy = strategy

			result := SelectChannel(req)

			if result.AccountID != higherPriority.AccountID {
				t.Fatalf("selected %q, want smaller native priority value; scores=%+v", result.AccountID, result.Details.Scores)
			}
			components := map[string]float64{}
			for _, score := range result.Details.Scores {
				components[score.AccountID] = score.Components.NativePriority
			}
			if components[higherPriority.AccountID] != -1 || components[lowerPriority.AccountID] != -10 {
				t.Fatalf("native priority components=%+v, want -1 and -10", components)
			}
		})
	}
}

func with(candidate ChannelCandidate, mutate func(*ChannelCandidate)) ChannelCandidate {
	mutate(&candidate)
	return candidate
}

// tieSpreadTwin builds an account that is genuinely interchangeable with
// tieSpreadAnchor: identical price, identical health grade and comparable
// quality, so only the request-ID hash can tell them apart.
func tieSpreadTwin(id string, cost float64) ChannelCandidate {
	return with(baseCandidate(id), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(cost)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.Metrics1h = WindowMetrics{Requests: 160, Successes: 160}
		c.Metrics24h = WindowMetrics{Requests: 1000, Successes: 995, Failures: 5}
	})
}

func TestStableFirstSpreadsAcrossInterchangeableAccounts(t *testing.T) {
	candidates := []ChannelCandidate{
		tieSpreadTwin("acct-a", 0.06),
		tieSpreadTwin("acct-b", 0.06),
		tieSpreadTwin("acct-c", 0.06),
		tieSpreadTwin("acct-d", 0.06),
	}
	seen := map[string]int{}
	for index := 0; index < 128; index++ {
		req := baseRequest(candidates...)
		req.Policy.DispatchStrategy = DispatchStrategyStableFirst
		req.RequestID = fmt.Sprintf("req_%d", index)

		result := SelectChannel(req)

		if result.Decision != DecisionSelected {
			t.Fatalf("request %d: decision = %q", index, result.Decision)
		}
		// The hash may land on the deterministic winner; the decision is then
		// simply "nothing to spread to" and keeps its original label.
		if result.Reason != ReasonTieSpread && result.Reason != ReasonHighestScore {
			t.Fatalf("request %d: reason = %q, want %q or %q", index, result.Reason, ReasonTieSpread, ReasonHighestScore)
		}
		seen[result.AccountID]++
	}
	if len(seen) != len(candidates) {
		t.Fatalf("spread across %d accounts, want all %d: %+v", len(seen), len(candidates), seen)
	}
}

func TestBalancedSpreadsAcrossInterchangeableAccounts(t *testing.T) {
	candidates := []ChannelCandidate{
		tieSpreadTwin("acct-a", 0.06),
		tieSpreadTwin("acct-b", 0.06),
		tieSpreadTwin("acct-c", 0.06),
	}
	seen := map[string]int{}
	for index := 0; index < 96; index++ {
		req := baseRequest(candidates...)
		req.Policy.DispatchStrategy = DispatchStrategyBalanced
		req.RequestID = fmt.Sprintf("req_%d", index)

		result := SelectChannel(req)

		if result.Decision != DecisionSelected {
			t.Fatalf("request %d: decision = %q", index, result.Decision)
		}
		if result.Reason != ReasonTieSpread && result.Reason != ReasonBalanced {
			t.Fatalf("request %d: reason = %q, want %q or %q", index, result.Reason, ReasonTieSpread, ReasonBalanced)
		}
		seen[result.AccountID]++
	}
	if len(seen) != len(candidates) {
		t.Fatalf("spread across %d accounts, want all %d: %+v", len(seen), len(candidates), seen)
	}
}

func TestTieSpreadKeepsTheSessionStickyAccount(t *testing.T) {
	candidates := []ChannelCandidate{
		tieSpreadTwin("acct-a", 0.06),
		tieSpreadTwin("acct-b", 0.06),
		tieSpreadTwin("acct-c", 0.06),
	}
	stickyAccount := "acct-c"
	for index := 0; index < 32; index++ {
		req := baseRequest(candidates...)
		req.Policy.DispatchStrategy = DispatchStrategyStableFirst
		req.RequestID = fmt.Sprintf("req_%d", index)
		req.SessionKey = "session-1"
		req.Sticky = &StickyState{AccountID: stickyAccount, UpdatedAtMS: NowMS() - 1000}

		result := SelectChannel(req)

		if result.AccountID != stickyAccount || result.Reason != ReasonSticky {
			t.Fatalf("request %d: got %q/%q, want the sticky account %q", index, result.AccountID, result.Reason, stickyAccount)
		}
	}
}

func TestTieSpreadDoesNotOverrideCostOrNativePriority(t *testing.T) {
	// A price gap wider than the cheapest-tier band stays a real price decision:
	// spreading must never quietly move traffic to a more expensive account.
	premium := tieSpreadTwin("acct-premium", 0.09)
	cheap := tieSpreadTwin("acct-cheap", 0.06)

	for index := 0; index < 32; index++ {
		req := baseRequest(premium, cheap)
		req.Policy.DispatchStrategy = DispatchStrategyStableFirst
		req.RequestID = fmt.Sprintf("req_%d", index)

		result := SelectChannel(req)

		if result.AccountID != cheap.AccountID {
			t.Fatalf("request %d: selected %q, want the strictly cheaper account despite a tie-spread-eligible cohort", index, result.AccountID)
		}
	}

	higherPriority := with(tieSpreadTwin("acct-priority-1", 0.06), func(c *ChannelCandidate) {
		c.NativePriority = 1
	})
	lowerPriority := with(tieSpreadTwin("acct-priority-9", 0.06), func(c *ChannelCandidate) {
		c.NativePriority = 9
	})
	for index := 0; index < 32; index++ {
		req := baseRequest(higherPriority, lowerPriority)
		req.Policy.DispatchStrategy = DispatchStrategyStableFirst
		req.RequestID = fmt.Sprintf("req_%d", index)

		result := SelectChannel(req)

		if result.AccountID != higherPriority.AccountID {
			t.Fatalf("request %d: selected %q, want the smaller native priority value to win before spreading", index, result.AccountID)
		}
	}
}

// TestSelectDetailsExplainWhyACandidateWasExcluded 锁定"被过滤账号可见"：分数明细
// 只有真正参与评分的候选，所以必须另有一份逐账号的原因表，否则看板答不出
// "那个最便宜的账号为什么没被选中"。同时要求反向成立——没出现在分数里的账号
// 才有资格留在排除表，两边不能重叠。
func TestSelectDetailsExplainWhyACandidateWasExcluded(t *testing.T) {
	normal := baseCandidate("normal")
	full := with(baseCandidate("cheapest-but-full"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.01)
		c.MaxConcurrency = 2
		c.Inflight = 2
	})
	probing := with(baseCandidate("probing"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.02)
		c.HealthStatus = HealthProbing
	})

	result := SelectChannel(baseRequest(normal, full, probing))

	if result.AccountID != normal.AccountID {
		t.Fatalf("selected = %q, want the only normally dispatchable account", result.AccountID)
	}
	excluded := result.Details.ExcludedAccounts
	if excluded[full.AccountID] != "concurrency_full" {
		t.Fatalf("excluded[%q] = %q, want concurrency_full (%+v)", full.AccountID, excluded[full.AccountID], excluded)
	}
	if excluded[probing.AccountID] != "probing" {
		t.Fatalf("excluded[%q] = %q, want probing (%+v)", probing.AccountID, excluded[probing.AccountID], excluded)
	}
	for _, score := range result.Details.Scores {
		if reason, ok := excluded[score.AccountID]; ok {
			t.Fatalf("account %q is both scored and excluded (%s): %+v", score.AccountID, reason, result.Details.Scores)
		}
	}
	if _, ok := excluded[normal.AccountID]; ok {
		t.Fatalf("the normally dispatchable account must not be listed as excluded: %+v", excluded)
	}
}

// TestLastResortCandidatesLeaveTheExcludedList 覆盖兜底路径的反向修正：整组都没有
// 正常可用账号时，兜底账号会被真正评分，因此必须从"未参与评分"里撤掉，否则看板会
// 同时显示"被排除"和一个分数。
func TestLastResortCandidatesLeaveTheExcludedList(t *testing.T) {
	quarantined := with(baseCandidate("quarantined"), func(c *ChannelCandidate) {
		c.DispatchFailureStreak = dispatchQuarantineFailureStreak
	})

	result := SelectChannel(baseRequest(quarantined))

	if result.Decision != DecisionSelected || result.Reason != ReasonLastResort {
		t.Fatalf("result = %+v, want a last-resort selection", result)
	}
	if _, ok := result.Details.ExcludedAccounts[quarantined.AccountID]; ok {
		t.Fatalf("last-resort account must not stay in the excluded list: %+v", result.Details.ExcludedAccounts)
	}
	found := false
	for _, score := range result.Details.Scores {
		if score.AccountID == quarantined.AccountID {
			found = true
		}
	}
	if !found {
		t.Fatalf("last-resort account must appear in the score list: %+v", result.Details.Scores)
	}
}

// hasScoreFor 判断某个账号是否出现在这次决策的评分列表里。看板靠这份列表解释
// "为什么是它"，所以"被选中的账号必须有分数"是一条必须锁住的不变式。
func hasScoreFor(scores []ScoreBreakdown, accountID string) bool {
	for _, score := range scores {
		if score.AccountID == accountID {
			return true
		}
	}
	return false
}

// probationCandidate 构造生产里最常见的那种"被隔离后又被探测复活"的账号：真实请求
// 窗口（5m/30m/1h）里全是失败、一次成功都没有，唯一支持它回归的证据是探测。它和
// HealthProbing（探测初始化态，只在测试和快照构造里出现）不是同一回事，所以金丝雀
// 通道必须对**这种**形态可达，否则它就是生产上的死代码。
func probationCandidate(id string, cost float64) ChannelCandidate {
	return with(baseCandidate(id), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(cost)
		c.ProbeRecoveryReady = true
		c.Metrics5m = WindowMetrics{Requests: 2, Failures: 2}
		c.Metrics30m = WindowMetrics{Requests: 2, Failures: 2}
		c.Metrics1h = WindowMetrics{Requests: 2, Failures: 2}
	})
}

// TestProbeRecoveredAccountsGetBoundedCanaryTraffic 锁定"探测恢复 ≠ 全量回归"。
//
// 旧实现里 GradeCandidateHealth 的每条硬门槛都带 !ProbeRecoveryReady，探测一旦成功
// 账号就回到正常池并拿全量流量，金丝雀通道因此在生产里永远也选不到人。修复后这类
// 账号落在兜底层，按约 1/32 拿到真实请求；一次真实成功（窗口里出现成功样本）就会把
// 它放回正常池。两条边界都要守住：没流量就等于让它永远困在隔离里，全量流量就等于
// "越坏越能反复回归"。
func TestProbeRecoveredAccountsGetBoundedCanaryTraffic(t *testing.T) {
	healthy := with(baseCandidate("healthy-proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.05)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		// Keep a normal (degraded) candidate in the pool so this test exercises
		// the canary path without providing the healthy tier that suppresses it.
		c.ConsecutiveSlow = 2
	})
	probation := probationCandidate("probation", 0.02)

	if !RequiresRealRequestProof(probation) {
		t.Fatal("probe-recovered account with only failures in its real-request windows must require real-request proof")
	}
	if grade := GradeCandidateHealth(baseRequest(probation), probation); grade != CandidateHealthDegraded {
		t.Fatalf("grade = %q, want degraded: the pool placement (not the grade) keeps it out of normal scoring", grade)
	}

	const attempts = 256
	canaryHits := 0
	for index := 0; index < attempts; index++ {
		req := baseRequest(healthy, probation)
		req.RequestID = fmt.Sprintf("probation-canary-%d", index)
		result := SelectChannel(req)

		if result.AccountID == probation.AccountID {
			canaryHits++
			if result.Reason != ReasonCanary {
				t.Fatalf("request %d: probation account selected with reason %q, want canary", index, result.Reason)
			}
			if reason, ok := result.Details.ExcludedAccounts[probation.AccountID]; ok {
				t.Fatalf("request %d: canary account must leave the excluded list, still %q: %+v", index, reason, result.Details.ExcludedAccounts)
			}
			if _, ok := result.Details.HealthGrades[probation.AccountID]; !ok {
				t.Fatalf("request %d: canary account must carry a health grade: %+v", index, result.Details.HealthGrades)
			}
			// 金丝雀账号必须同时出现在分数列表里。旧实现只补健康评级、不补分数，
			// 看板的"最近调度决策"于是会出现"已选中、但候选分数里找不到它"的空洞，
			// 用户看到的解释又少了一块——这正是"为什么选中它"查不下去的来源之一。
			if !hasScoreFor(result.Details.Scores, probation.AccountID) {
				t.Fatalf("request %d: canary account must appear in the score list: %+v", index, result.Details.Scores)
			}
			continue
		}
		if result.AccountID != healthy.AccountID {
			t.Fatalf("request %d: selected %q, want the proven account or the canary", index, result.AccountID)
		}
		if reason := result.Details.ExcludedAccounts[probation.AccountID]; reason != "awaiting_real_request_proof" {
			t.Fatalf("request %d: excluded[%q] = %q, want awaiting_real_request_proof (%+v)",
				index, probation.AccountID, reason, result.Details.ExcludedAccounts)
		}
	}
	if canaryHits == 0 {
		t.Fatalf("canary never fired in %d requests: the channel is unreachable in the production shape", attempts)
	}
	if canaryHits > attempts/8 {
		t.Fatalf("canary fired %d/%d times, want a bounded share near 1/32", canaryHits, attempts)
	}
}

// TestHealthyNormalCandidateSuppressesProbeRecoveredCanary ensures a recovered
// account with an all-failing real-request window cannot steal traffic from a
// proven healthy account. The recovered account remains in the last-resort
// pool for use when no healthy normal capacity exists.
func TestHealthyNormalCandidateSuppressesProbeRecoveredCanary(t *testing.T) {
	healthy := with(baseCandidate("healthy-normal"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
	})
	probation := probationCandidate("probe-recovered-failing", 0.01)
	req := baseRequest(healthy, probation)
	req.Policy.DispatchStrategy = DispatchStrategyStableFirst

	for index := 0; index < 256; index++ {
		req.RequestID = fmt.Sprintf("healthy-suppresses-canary-%d", index)
		result := SelectChannel(req)
		if result.Decision != DecisionSelected || result.AccountID != healthy.AccountID {
			t.Fatalf("request %d: result = %+v, want the proven healthy account", index, result)
		}
		if result.Reason == ReasonCanary || result.Reason == ReasonLastResort {
			t.Fatalf("request %d: result = %+v, must not use a recovery fallback while healthy capacity exists", index, result)
		}
		if reason := result.Details.ExcludedAccounts[probation.AccountID]; reason != "awaiting_real_request_proof" {
			t.Fatalf("request %d: excluded[%q] = %q, want awaiting_real_request_proof", index, probation.AccountID, reason)
		}
	}
}

func TestPendingRecoveryTrialGetsOneRealRequestBeforeHealthyPool(t *testing.T) {
	healthy := with(baseCandidate("healthy-proven"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
	})
	recovered := probationCandidate("recovered-trial", 0.01)
	req := baseRequest(healthy, recovered)
	req.RecoveryTrialAccountIDs = map[string]struct{}{recovered.AccountID: {}}

	result := SelectChannel(req)
	if result.Decision != DecisionSelected || result.AccountID != recovered.AccountID {
		t.Fatalf("result = %+v, want the pending recovery trial", result)
	}
	if result.Reason != ReasonLastResort {
		t.Fatalf("reason = %q, want last_resort for the one-shot trial", result.Reason)
	}
	if reason := result.Details.ExcludedAccounts[recovered.AccountID]; reason != "" {
		t.Fatalf("recovery trial must be removed from excluded accounts, got %q", reason)
	}
	if !hasScoreFor(result.Details.Scores, recovered.AccountID) {
		t.Fatalf("recovery trial must be included in scores: %+v", result.Details.Scores)
	}
}

func TestRecoveryTrialRespectsCapacityAndRequestExclusions(t *testing.T) {
	recovered := probationCandidate("recovered-trial", 0.01)
	req := baseRequest(recovered)
	req.RecoveryTrialAccountIDs = map[string]struct{}{recovered.AccountID: {}}
	req.ExcludedAccountIDs = map[string]struct{}{recovered.AccountID: {}}

	result := SelectChannel(req)
	if result.Decision != DecisionNoChannel {
		t.Fatalf("result = %+v, want no channel for caller-excluded trial", result)
	}
	if result.Details.SkippedByReason["caller_excluded"] != 1 {
		t.Fatalf("caller exclusion = %+v", result.Details.SkippedByReason)
	}
}

// findCanaryRequestID 找一个"在金丝雀比例 modulo 下命中"的请求 ID。金丝雀门控是
// 请求 ID 的确定性哈希，所以用真实命中的 ID 做断言比用 256 次统计更稳：统计断言
// 会随哈希分布轻微抖动，而"这条请求在两种状态下必须给出不同结果"不会。
func findCanaryRequestID(t *testing.T, modulo uint32, offset int) string {
	t.Helper()
	for index := 0; index < 200_000; index++ {
		id := fmt.Sprintf("canary-probe-%d-%d", offset, index)
		if hashBucket(id+"|canary")%modulo == 0 {
			return id
		}
	}
	t.Fatalf("no request id hit canary modulo %d", modulo)
	return ""
}

// TestQuarantinedCanaryRotatesToTheLongestWaitingAccount 锁定金丝雀通道的公平性。
//
// 旧实现按请求 ID 哈希在候选之间挑人：它对同一个请求是稳定的，但完全不看"谁
// 还没轮到"。低流量分组里一个金丝雀账号可能连续几天撞不上哈希桶，"探测恢复、
// 真实请求永远没机会"的死循环只是换了个形式继续存在。修复后按等待时间轮转：
// 等得最久的优先，交换两个账号的等待时长必须交换结果。
func TestQuarantinedCanaryRotatesToTheLongestWaitingAccount(t *testing.T) {
	healthy := with(baseCandidate("healthy-proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.05)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.ConsecutiveSlow = 2
	})
	fresh := probationCandidate("canary-fresh", 0.02)
	stale := probationCandidate("canary-stale", 0.02)
	// 两个都在饥饿阈值以内，所以放行比例保持基础档 1/32；这里考的是"轮到谁"。
	fresh.LastSelectedAgeMS = int64Ptr(5_000)
	stale.LastSelectedAgeMS = int64Ptr(60_000)

	for attempt := 0; attempt < 5; attempt++ {
		req := baseRequest(healthy, fresh, stale)
		req.RequestID = findCanaryRequestID(t, quarantinedCanaryModulo, attempt)
		result := SelectChannel(req)
		if result.Reason != ReasonCanary || result.AccountID != stale.AccountID {
			t.Fatalf("attempt %d: reasons=%q account=%q, want canary on the longest-waiting %q",
				attempt, result.Reason, result.AccountID, stale.AccountID)
		}
	}

	// 交换等待时长：同一个请求 ID 必须改选另一个账号。这条断言是"依据是等待时间、
	// 不是请求 ID 哈希"的直接证据。
	fresh.LastSelectedAgeMS = int64Ptr(60_000)
	stale.LastSelectedAgeMS = int64Ptr(5_000)
	for attempt := 0; attempt < 5; attempt++ {
		req := baseRequest(healthy, fresh, stale)
		req.RequestID = findCanaryRequestID(t, quarantinedCanaryModulo, attempt)
		result := SelectChannel(req)
		if result.Reason != ReasonCanary || result.AccountID != fresh.AccountID {
			t.Fatalf("attempt %d after swap: reasons=%q account=%q, want canary on %q",
				attempt, result.Reason, result.AccountID, fresh.AccountID)
		}
	}
}

// TestQuarantinedCanaryAcceleratesForAStarvingAccount 锁定金丝雀通道的饥饿保底：
// 某个金丝雀账号等过统一饥饿阈值后，放行比例从 1/32 收紧到 1/16，让它能在有限
// 时长内拿到一次真实请求；一旦真的派出（等待归零），加速立即关闭。
//
// 断言用的是"一条正好落在加速档、但不在基础档"的请求 ID：旧实现下它与其余
// 请求没有区别，修复后它必须能把流量交给挨饿的账号。
func TestQuarantinedCanaryAcceleratesForAStarvingAccount(t *testing.T) {
	healthy := with(baseCandidate("healthy-proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.05)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.ConsecutiveSlow = 2
	})
	probation := probationCandidate("canary-hungry", 0.02)

	// 找一条"在 1/16 下命中、在 1/32 下不命中"的请求：加速必须正好改变它的归属。
	requestID := ""
	for index := 0; index < 200_000; index++ {
		id := fmt.Sprintf("canary-hungry-%d", index)
		bucket := hashBucket(id + "|canary")
		if bucket%quarantinedCanaryStarvedModulo == 0 && bucket%quarantinedCanaryModulo != 0 {
			requestID = id
			break
		}
	}
	if requestID == "" {
		t.Fatal("no request id distinguishes the accelerated canary ratio from the base ratio")
	}
	if quarantinedCanaryStarvedModulo >= quarantinedCanaryModulo {
		t.Fatalf("starved canary modulo %d must be tighter than the base %d, otherwise there is no acceleration",
			quarantinedCanaryStarvedModulo, quarantinedCanaryModulo)
	}

	// 刚被选中过 → 不在饥饿状态 → 加速关闭 → 这条请求不该走金丝雀。
	probation.LastSelectedAgeMS = int64Ptr(1_000)
	req := baseRequest(healthy, probation)
	req.RequestID = requestID
	if result := SelectChannel(req); result.Reason == ReasonCanary {
		t.Fatalf("non-starved canary account must not use the accelerated ratio: %+v", result)
	}

	// 等过阈值 → 加速开启 → 同一条请求必须落到挨饿的账号上。
	probation.LastSelectedAgeMS = int64Ptr(unobservedExplorationStarvedWaitMS + 1)
	req = baseRequest(healthy, probation)
	req.RequestID = requestID
	result := SelectChannel(req)
	if result.Reason != ReasonCanary || result.AccountID != probation.AccountID {
		t.Fatalf("starving canary account must be accelerated into this request: %+v", result)
	}

	// 分组可以把加速档关掉（填成与基础档相同），此时同一条请求回到基础比例。
	probation.LastSelectedAgeMS = int64Ptr(unobservedExplorationStarvedWaitMS + 1)
	req = baseRequest(healthy, probation)
	req.RequestID = requestID
	req.Policy.Tuning.QuarantinedCanaryStarvedModulo = quarantinedCanaryModulo
	if result := SelectChannel(req); result.Reason == ReasonCanary {
		t.Fatalf("an explicit group override must be able to disable the canary acceleration: %+v", result)
	}
}

// 金丝雀的“1/N”是请求级预算，不是会话级分组。同一会话中每条请求都应
// 独立通过 RequestID 过闸；否则某个 SessionKey 一旦命中，整个会话都会被打到
// 隔离账号，局部流量的失败率会从 1/N 放大到 100%。
func TestQuarantinedCanaryThrottleUsesRequestIDEvenWithinOneSession(t *testing.T) {
	healthy := with(baseCandidate("healthy-proven"), func(c *ChannelCandidate) {
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
		c.ConsecutiveSlow = 2
	})
	probation := probationCandidate("canary-probation", 0.02)
	probation.LastSelectedAgeMS = int64Ptr(1_000) // 保持基础 1/32 比例。

	session := "one-long-session"
	hits := 0
	const attempts = 256
	for index := 0; index < attempts; index++ {
		req := baseRequest(healthy, probation)
		req.SessionKey = session
		req.RequestID = fmt.Sprintf("same-session-canary-%d", index)
		if result := SelectChannel(req); result.Reason == ReasonCanary {
			hits++
		}
	}
	if hits == 0 {
		t.Fatalf("canary never fired across %d requests in one session", attempts)
	}
	if hits > attempts/8 {
		t.Fatalf("canary fired %d/%d requests in one session, want a bounded request-level share near 1/32", hits, attempts)
	}
}

// TestProbeRecoveredAccountReturnsToTheNormalPoolAfterOneRealSuccess 守住"低频不等于
// 长期排挤"：窗口里一旦出现真实成功，账号立刻回到正常池参与评分（不再被金丝雀限制）。
func TestProbeRecoveredAccountReturnsToTheNormalPoolAfterOneRealSuccess(t *testing.T) {
	healthy := with(baseCandidate("healthy-proven"), func(c *ChannelCandidate) {
		c.CostCNYPerOfficialUSD = floatPtr(0.05)
		c.Metrics5m = WindowMetrics{Requests: 20, Successes: 20}
		c.Metrics30m = WindowMetrics{Requests: 80, Successes: 80}
	})
	recovered := with(probationCandidate("recovered", 0.02), func(c *ChannelCandidate) {
		c.Metrics1h = WindowMetrics{Requests: 3, Successes: 1, Failures: 2}
	})

	if RequiresRealRequestProof(recovered) {
		t.Fatal("a single real success must end the canary-only probation")
	}
	for index := 0; index < 64; index++ {
		req := baseRequest(healthy, recovered)
		req.RequestID = fmt.Sprintf("recovered-%d", index)
		result := SelectChannel(req)

		if result.Reason == ReasonCanary {
			t.Fatalf("request %d: canary must not apply once real evidence exists: %+v", index, result)
		}
		if reason, ok := result.Details.ExcludedAccounts[recovered.AccountID]; ok {
			t.Fatalf("request %d: recovered account must participate in scoring, still excluded as %q", index, reason)
		}
	}
}

// TestProbationAccountStillServesWhenNothingElseIsAvailable 守住"不是降级就不选"：
// 整组只剩金丝雀账号时它必须照样服务请求（兜底路径），并且永远不能返回 no_channel。
func TestProbationAccountStillServesWhenNothingElseIsAvailable(t *testing.T) {
	probation := probationCandidate("only-probation", 0.02)

	reasons := map[Reason]int{}
	for index := 0; index < 64; index++ {
		req := baseRequest(probation)
		req.RequestID = fmt.Sprintf("only-probation-%d", index)
		result := SelectChannel(req)

		if result.Decision != DecisionSelected || result.AccountID != probation.AccountID {
			t.Fatalf("request %d: result = %+v, want the probation account to keep serving", index, result)
		}
		reasons[result.Reason]++
		if reason, ok := result.Details.ExcludedAccounts[probation.AccountID]; ok {
			t.Fatalf("request %d: selected account must not stay excluded (reason=%q)", index, reason)
		}
	}
	if reasons[ReasonLastResort] == 0 {
		t.Fatalf("reasons = %+v, want the fallback path to still carry this account", reasons)
	}
}

// TestTieSpreadKeepsTheSameAccountForEveryRequestInASession 锁定"分散键优先用
// 会话键"的修复：同一个会话的不同请求必须稳定落在同一个账号上。旧实现用请求 ID
// 做分散键，会话内每个请求都可能换账号，提示词缓存因此持续失效——这是"缓存掉得
// 太严重"的直接来源之一。
func TestTieSpreadKeepsTheSameAccountForEveryRequestInASession(t *testing.T) {
	candidates := []ChannelCandidate{
		tieSpreadTwin("acct-a", 0.06),
		tieSpreadTwin("acct-b", 0.06),
		tieSpreadTwin("acct-c", 0.06),
		tieSpreadTwin("acct-d", 0.06),
	}

	// 先证明这组账号在"不带会话键"时确实会被请求 ID 分散开；否则下面的断言即使
	// 通过也说明不了会话键起了作用。
	byRequestID := map[string]struct{}{}
	for index := 0; index < 64; index++ {
		req := baseRequest(candidates...)
		req.Policy.DispatchStrategy = DispatchStrategyStableFirst
		req.RequestID = fmt.Sprintf("req_%d", index)
		byRequestID[SelectChannel(req).AccountID] = struct{}{}
	}
	if len(byRequestID) < 2 {
		t.Fatalf("precondition failed: request-ID spreading only reached %d account(s): %+v", len(byRequestID), byRequestID)
	}

	for _, session := range []string{"session-a", "session-b", "session-c"} {
		first := ""
		for index := 0; index < 32; index++ {
			req := baseRequest(candidates...)
			req.Policy.DispatchStrategy = DispatchStrategyStableFirst
			req.RequestID = fmt.Sprintf("%s-req-%d", session, index)
			req.SessionKey = session

			result := SelectChannel(req)

			if first == "" {
				first = result.AccountID
				continue
			}
			if result.AccountID != first {
				t.Fatalf("session %q request %d: account = %q, want the session-stable %q", session, index, result.AccountID, first)
			}
		}
	}
}

// TestExplorationAcceleratesOnlyForStarvedUnobservedAccounts 覆盖探索频率自适应：
// 无证据账号等待超过阈值（或本进程从未选中过它）时，探索从 1/16 提速到 1/4；
// 没到阈值时保持默认档。两条都要守住——只加速不收敛会让低流量分组长期放量探索，
// 只收敛不加速则会让"永远拿不到真实样本"的账号继续存在。
func TestExplorationAcceleratesOnlyForStarvedUnobservedAccounts(t *testing.T) {
	threshold := unobservedExplorationStarvedWaitMS
	// 找一个只落在加速桶、不落在默认桶的请求 ID：默认档必须放过它，加速档必须命中。
	requestID := ""
	for index := 0; index < 1000; index++ {
		candidate := fmt.Sprintf("starved-window-%d", index)
		if hashBucket(candidate)%unobservedExplorationStarvedModulo == 0 &&
			hashBucket(candidate)%unobservedExplorationModulo != 0 {
			requestID = candidate
			break
		}
	}
	if requestID == "" {
		t.Fatal("failed to find a request ID inside the accelerated exploration bucket only")
	}

	build := func(idleAgeMS *int64) SelectRequest {
		proven := with(baseCandidate("proven"), func(c *ChannelCandidate) {
			c.CostCNYPerOfficialUSD = floatPtr(0.30)
			c.Metrics5m = WindowMetrics{Requests: 40, Successes: 40}
			c.Metrics30m = WindowMetrics{Requests: 120, Successes: 120}
		})
		idle := with(baseCandidate("idle"), func(c *ChannelCandidate) {
			c.CostCNYPerOfficialUSD = floatPtr(0.06)
			c.Requests24h = 0
			c.SuccessRate24h = 0
			c.ErrorRate24h = 0
			c.Metrics24h = WindowMetrics{}
			c.Metrics5m = WindowMetrics{}
			c.Metrics30m = WindowMetrics{}
			c.Metrics1h = WindowMetrics{}
			c.TTFTP90MS = nil
			c.LastSelectedAgeMS = idleAgeMS
		})
		req := baseRequest(proven, idle)
		req.Policy.DispatchStrategy = DispatchStrategyCostFirst
		req.RequestID = requestID
		return req
	}

	notStarved := SelectChannel(build(int64Ptr(threshold - 1)))
	if notStarved.AccountID != "proven" || notStarved.Reason != ReasonCostFirst {
		t.Fatalf("result = %+v, want the proven account while the idle account is not starved yet", notStarved)
	}

	starved := SelectChannel(build(int64Ptr(threshold)))
	if starved.AccountID != "idle" || starved.Reason != ReasonExploration {
		t.Fatalf("result = %+v, want accelerated exploration of the starved account", starved)
	}

	never := SelectChannel(build(nil))
	if never.AccountID != "idle" || never.Reason != ReasonExploration {
		t.Fatalf("result = %+v, want accelerated exploration of a never-selected account", never)
	}
}

// TestStickyCacheBonusIsGatedByPrice 锁定粘滞的价格门槛：粘滞是缓存连续性的优化，
// 不是忽略成本决策的许可。账号价格仍在预算内时粘滞照旧生效；贵出预算的账号不能
// 靠 +220 的粘滞分压过同质量档里明显更便宜的账号。
func TestStickyCacheBonusIsGatedByPrice(t *testing.T) {
	t.Run("within budget keeps sticky", func(t *testing.T) {
		cheap := tieSpreadTwin("acct-cheap", 0.05)
		sticky := tieSpreadTwin("acct-sticky", 0.06)
		for index := 0; index < 16; index++ {
			req := baseRequest(cheap, sticky)
			req.Policy.DispatchStrategy = DispatchStrategyStableFirst
			req.RequestID = fmt.Sprintf("in-budget-%d", index)
			req.SessionKey = "session-in-budget"
			req.Sticky = &StickyState{AccountID: sticky.AccountID, UpdatedAtMS: NowMS() - 1000}

			result := SelectChannel(req)

			if result.AccountID != sticky.AccountID || result.Reason != ReasonSticky {
				t.Fatalf("request %d: got %q/%q, want the sticky account %q for a 20%% premium", index, result.AccountID, result.Reason, sticky.AccountID)
			}
		}
	})

	t.Run("above budget drops sticky", func(t *testing.T) {
		cheap := tieSpreadTwin("acct-cheap", 0.04)
		expensiveSticky := tieSpreadTwin("acct-expensive-sticky", 0.12)
		for index := 0; index < 16; index++ {
			req := baseRequest(cheap, expensiveSticky)
			req.Policy.DispatchStrategy = DispatchStrategyStableFirst
			req.RequestID = fmt.Sprintf("over-budget-%d", index)
			req.SessionKey = "session-over-budget"
			req.Sticky = &StickyState{AccountID: expensiveSticky.AccountID, UpdatedAtMS: NowMS() - 1000}

			result := SelectChannel(req)

			if result.AccountID != cheap.AccountID {
				t.Fatalf("request %d: got %q/%q, want the cheaper account %q despite sticky affinity", index, result.AccountID, result.Reason, cheap.AccountID)
			}
		}
	})
}

func intPtr(value int) *int           { return &value }
func int64Ptr(value int64) *int64     { return &value }
func floatPtr(value float64) *float64 { return &value }

// 未配置价格不是"免费"。引擎在候选成本排序（candidateCost = 999）和最便宜
// 价格带里都把未知价格当成最贵，评分必须给出同一结论，否则看板会显示
// "这个账号成本扣分 0（最便宜）"，而真实决策把它排在最后。
func TestRelativeCostPenaltyTreatsUnknownPriceAsMostExpensive(t *testing.T) {
	price := func(value float64) *float64 { return &value }
	cases := []struct {
		name     string
		cost     *float64
		cheapest *float64
		want     float64
	}{
		{name: "same as cheapest keeps the absolute floor", cost: price(0.05), cheapest: price(0.05), want: costPenalty(price(0.05))},
		{name: "slightly above cheapest stays monotonic", cost: price(0.06), cheapest: price(0.05), want: costPenalty(price(0.06))},
		{name: "double the cheapest", cost: price(0.10), cheapest: price(0.05), want: -maxCostPenaltyScore},
		{name: "unknown price with a known reference", cost: nil, cheapest: price(0.05), want: -maxCostPenaltyScore},
		{name: "explicit zero with a known reference", cost: price(0), cheapest: price(0.05), want: -maxCostPenaltyScore},
		{name: "unknown price and no reference", cost: nil, cheapest: nil, want: -maxCostPenaltyScore},
		{name: "known price without reference keeps the absolute scale", cost: price(0.05), cheapest: nil, want: costPenalty(price(0.05))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := relativeCostPenalty(tc.cost, tc.cheapest); got != tc.want {
				t.Fatalf("relativeCostPenalty(%v, %v) = %v, want %v", formatCostPointer(tc.cost), formatCostPointer(tc.cheapest), got, tc.want)
			}
		})
	}
	// 扣分必须随价格单调不减（沿着越贵的方向只会更差，不会突然变好），
	// 否则"更便宜的账号"会被更贵的账号在评分上反超。
	reference := price(0.05)
	ladder := []float64{0.05, 0.055, 0.06, 0.07, 0.09, 0.12, 0.30, 1.80}
	previous := relativeCostPenalty(price(ladder[0]), reference)
	for _, cost := range ladder[1:] {
		got := relativeCostPenalty(price(cost), reference)
		if got > previous {
			t.Fatalf("relativeCostPenalty(%v) = %v is better than the cheaper price's %v", cost, got, previous)
		}
		previous = got
	}
	// 价格缺失或为 0 一律按最贵处理，不能因为"没填数"反而排在最便宜者前面。
	for _, invalid := range []*float64{nil, price(0), price(-1)} {
		if got := relativeCostPenalty(invalid, reference); got > relativeCostPenalty(price(ladder[0]), reference) {
			t.Fatalf("relativeCostPenalty(%v) = %v must not beat the cheapest known price", formatCostPointer(invalid), got)
		}
	}
	// 整组都没有价格时所有账号扣一样的分：排序不受影响，不会因为统一口径
	// 而改变"无价格数据"分组的相对顺序。
	if relativeCostPenalty(nil, nil) != relativeCostPenalty(nil, nil) {
		t.Fatal("unknown-price penalty must be uniform when no reference exists")
	}
}

func formatCostPointer(value *float64) string {
	if value == nil {
		return "nil"
	}
	return fmt.Sprintf("%g", *value)
}

// 混合分组（有价格 + 没价格）里，没配价格的账号不能因为"评分里没有成本扣分"
// 而排在真正便宜的账号前面。这条用例锁住"看板解释"和"引擎决策"的一致性。
func TestUnpricedCandidateDoesNotOutrankCheaperPricedCandidateInScoredOrder(t *testing.T) {
	req := SelectRequest{Policy: SelectPolicy{DispatchStrategy: DispatchStrategyCostFirst}}
	now := NowMS()
	cheap, pricier := 0.05, 0.06
	candidates := []ChannelCandidate{
		{AccountID: "unpriced"},
		{AccountID: "cheap", CostCNYPerOfficialUSD: &cheap},
		{AccountID: "pricier", CostCNYPerOfficialUSD: &pricier},
	}
	reference := cheapestCostReference(candidates)
	if reference == nil {
		t.Fatal("expected a cost reference once two candidates carry a price")
	}
	scored := make([]scoredCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		score := ScoreChannel(req, candidate, now)
		applyRelativeCostPenalty(&score, candidate.CostCNYPerOfficialUSD, reference)
		scored = append(scored, scoredCandidate{candidate: candidate, score: score})
	}
	sortScoredByTotal(scored)
	if scored[0].candidate.AccountID != "cheap" {
		t.Fatalf("scored[0] = %q, want the genuinely cheapest priced account", scored[0].candidate.AccountID)
	}
	if last := scored[len(scored)-1].candidate.AccountID; last != "unpriced" {
		t.Fatalf("last scored account = %q, want the unpriced account to be treated as the most expensive", last)
	}
}

// 相对成本基准必须取自"整组的可比价格阶梯"，而不是"这一刻可用池里最便宜的那个"。
// 旧口径下，分组里最便宜的账号只要暂时不可用（并发满 / 探测中 / 等待真实证据），
// 同一个账号在相邻两次决策里就会拿到完全不同的成本扣分，看板解释跟着抖，粘滞价格
// 门槛也会被同时放宽。
func TestRelativeCostReferenceUsesGroupPriceLadder(t *testing.T) {
	cheap, middle, pricey := 0.02, 0.03, 0.04
	probingCheap := with(baseCandidate("cheap-probing"), func(c *ChannelCandidate) {
		c.HealthStatus = HealthProbing
		c.CostCNYPerOfficialUSD = floatPtr(cheap)
	})
	req := baseRequest(
		probingCheap,
		with(baseCandidate("middle"), func(c *ChannelCandidate) { c.CostCNYPerOfficialUSD = floatPtr(middle) }),
		with(baseCandidate("pricey"), func(c *ChannelCandidate) { c.CostCNYPerOfficialUSD = floatPtr(pricey) }),
	)
	req.RequestID = "req_cost_reference"
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst

	result := SelectChannel(req)
	if result.Decision != DecisionSelected {
		t.Fatalf("decision = %q, want a selected account", result.Decision)
	}
	penalty, ok := costPenaltyForAccount(result.Details.Scores, "middle")
	if !ok {
		t.Fatal("middle must appear in the scored candidates")
	}
	want := relativeCostPenalty(floatPtr(middle), floatPtr(cheap))
	if penalty != want {
		t.Fatalf("middle cost penalty = %v, want %v (baseline must come from the group ladder)", penalty, want)
	}
	// 对照：如果基准退化成"可用池里最便宜的那个"（middle），扣分只有这么点，
	// 成本信号会明显变弱——这正是这条用例锁住的回归。
	poolBaseline := relativeCostPenalty(floatPtr(middle), floatPtr(middle))
	if want == poolBaseline {
		t.Fatalf("test setup cannot distinguish group baseline from pool baseline (both %v)", want)
	}
}

// 便宜账号暂时不可用时，粘滞价格门槛不能跟着放宽：否则会话会继续粘在明显更贵的
// 账号上，等便宜账号恢复可用时又被 +220 的粘滞分挡在门外（提示词缓存"掉得太严重"
// 的另一面）。
func TestStickyCostGateKeepsGroupBaselineWhenCheapestIsUnavailable(t *testing.T) {
	cheap, pricey := 0.02, 0.04
	req := baseRequest(
		with(baseCandidate("cheap-probing"), func(c *ChannelCandidate) {
			c.HealthStatus = HealthProbing
			c.CostCNYPerOfficialUSD = floatPtr(cheap)
		}),
		with(baseCandidate("sticky-pricey"), func(c *ChannelCandidate) { c.CostCNYPerOfficialUSD = floatPtr(pricey) }),
	)
	req.RequestID = "req_sticky_baseline"
	req.SessionKey = "session-sticky"
	req.Sticky = &StickyState{AccountID: "sticky-pricey", UpdatedAtMS: NowMS()}

	result := SelectChannel(req)
	affinity, ok := cacheAffinityForAccount(result.Details.Scores, "sticky-pricey")
	if !ok {
		t.Fatal("sticky-pricey must appear in the scored candidates")
	}
	if affinity != 0 {
		t.Fatalf("sticky cache affinity = %v, want 0: a sticky account 2x the group's cheapest must not keep the bonus while the cheap account is merely probing", affinity)
	}
}

func costPenaltyForAccount(scores []ScoreBreakdown, accountID string) (float64, bool) {
	for _, score := range scores {
		if score.AccountID == accountID {
			return score.Components.CostPenalty, true
		}
	}
	return 0, false
}

func cacheAffinityForAccount(scores []ScoreBreakdown, accountID string) (float64, bool) {
	for _, score := range scores {
		if score.AccountID == accountID {
			return score.Components.CacheAffinity, true
		}
	}
	return 0, false
}
