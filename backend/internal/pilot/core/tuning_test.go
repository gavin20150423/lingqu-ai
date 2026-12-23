package core

import (
	"fmt"
	"testing"
)

// TestEffectiveTuningDefaultsMatchConstants 是本改动最重要的一条保证：零值
// 配置必须逐字段等于原来的硬编码常量，否则"没配过的分组"会因为这次改动悄悄
// 换了一套调度口味。
func TestEffectiveTuningDefaultsMatchConstants(t *testing.T) {
	got := EffectiveTuning(DispatchTuning{})
	want := DispatchTuning{
		StableFirstCostTieQualityGap:       stableFirstCostTieQualityGap,
		BalancedCostQualityGap:             balancedCostQualityGap,
		CostFirstDegradedQualityGap:        costFirstDegradedQualityGap,
		DegradedFallbackQualityGap:         degradedFallbackQualityGap,
		CostFirstBandRelativeTolerance:     costFirstBandRelativeTolerance,
		CostFirstBandQualityGap:            costFirstBandQualityGap,
		TieSpreadQualityGap:                tieSpreadQualityGap,
		OAuthPreferenceQualityGap:          oauthPreferenceQualityGap,
		StickyMaxAbsolutePremium:           stickyMaxAbsolutePremium + costEqualityAbsoluteTolerance,
		StickyMaxRelativePremium:           stickyMaxRelativePremium,
		UnobservedExplorationModulo:        unobservedExplorationModulo,
		UnobservedExplorationStarvedModulo: unobservedExplorationStarvedModulo,
		UnobservedExplorationStarvedWaitMS: unobservedExplorationStarvedWaitMS,
		QuarantinedCanaryModulo:            quarantinedCanaryModulo,
		QuarantinedCanaryStarvedModulo:     quarantinedCanaryStarvedModulo,
	}
	if got != want {
		t.Fatalf("default tuning = %+v, want %+v", got, want)
	}
}

// 部分配置不能连坐：只调一个旋钮时其余字段仍然保持默认。
func TestEffectiveTuningOverridesOnlyConfiguredFields(t *testing.T) {
	got := EffectiveTuning(DispatchTuning{TieSpreadQualityGap: 40})
	if got.TieSpreadQualityGap != 40 {
		t.Fatalf("tie spread gap = %v, want 40", got.TieSpreadQualityGap)
	}
	if got.StableFirstCostTieQualityGap != stableFirstCostTieQualityGap ||
		got.UnobservedExplorationModulo != unobservedExplorationModulo {
		t.Fatalf("unrelated fields drifted: %+v", got)
	}
}

func TestEffectiveTuningClampsUnsafeValues(t *testing.T) {
	got := EffectiveTuning(DispatchTuning{
		StableFirstCostTieQualityGap:       -10,
		CostFirstBandRelativeTolerance:     500,
		StickyMaxRelativePremium:           9,
		UnobservedExplorationModulo:        -1,
		UnobservedExplorationStarvedWaitMS: 90 * 24 * 60 * 60 * 1000,
		QuarantinedCanaryModulo:            100000,
		QuarantinedCanaryStarvedModulo:     100000,
	})
	if got.StableFirstCostTieQualityGap != stableFirstCostTieQualityGap {
		t.Fatalf("negative gap = %v, want default", got.StableFirstCostTieQualityGap)
	}
	if got.UnobservedExplorationModulo != unobservedExplorationModulo {
		t.Fatalf("negative modulo = %v, want default", got.UnobservedExplorationModulo)
	}
	if got.CostFirstBandRelativeTolerance != maxTuningRelativeBand {
		t.Fatalf("relative tolerance = %v, want clamped to %v", got.CostFirstBandRelativeTolerance, maxTuningRelativeBand)
	}
	if got.StickyMaxRelativePremium != maxTuningRelativeBand {
		t.Fatalf("sticky relative premium = %v, want clamped to %v", got.StickyMaxRelativePremium, maxTuningRelativeBand)
	}
	if got.UnobservedExplorationStarvedWaitMS != maxTuningStarvedWaitMS {
		t.Fatalf("starved wait = %v, want clamped to %v", got.UnobservedExplorationStarvedWaitMS, maxTuningStarvedWaitMS)
	}
	if got.QuarantinedCanaryModulo != maxTuningModulo {
		t.Fatalf("canary modulo = %v, want clamped to %v", got.QuarantinedCanaryModulo, maxTuningModulo)
	}
	if got.QuarantinedCanaryStarvedModulo != maxTuningModulo {
		t.Fatalf("canary starved modulo = %v, want clamped to %v", got.QuarantinedCanaryStarvedModulo, maxTuningModulo)
	}
}

// 分组级配置必须真的改变选择结果，而不只是被解析出来。
//
// 例子用的是"高价分组里的绝对溢价"：0.5 → 0.6 元只贵 20%（在质量档内），
// 但绝对溢价 0.1 元已经超过默认的 0.035 元预算，所以默认口径下粘滞会被价格
// 门槛否掉；把预算放宽到 1.0 元后，同一个请求就重新保留缓存粘滞。
func TestDispatchTuningChangesSelection(t *testing.T) {
	cheap := tieSpreadTwin("acct-cheap", 0.5)
	expensiveSticky := tieSpreadTwin("acct-expensive-sticky", 0.6)
	cases := []struct {
		name   string
		tuning DispatchTuning
		want   string
	}{
		{name: "default budget prefers the cheaper account", tuning: DispatchTuning{}, want: cheap.AccountID},
		{name: "raised budget keeps sticky", tuning: DispatchTuning{StickyMaxAbsolutePremium: 1, StickyMaxRelativePremium: 1}, want: expensiveSticky.AccountID},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			for index := 0; index < 16; index++ {
				req := baseRequest(cheap, expensiveSticky)
				req.Policy.DispatchStrategy = DispatchStrategyStableFirst
				req.Policy.Tuning = testCase.tuning
				req.RequestID = fmt.Sprintf("tuning-%d", index)
				req.SessionKey = "session-tuning"
				req.Sticky = &StickyState{AccountID: expensiveSticky.AccountID, UpdatedAtMS: NowMS() - 1000}

				result := SelectChannel(req)

				if result.AccountID != testCase.want {
					t.Fatalf("request %d: got %q/%q, want %q", index, result.AccountID, result.Reason, testCase.want)
				}
			}
		})
	}
}
