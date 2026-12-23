package httpapi

import (
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func TestApplyDispatchPolicyPrecedence(t *testing.T) {
	config := GroupConfigDTO{
		DispatchMaxAttempts:          4,
		DispatchRetryBudgetMS:        20_000,
		DispatchAdaptiveTimeout:      false,
		DispatchAdaptiveTimeoutMinMS: 1_500,
		DispatchModelPolicies: []DispatchModelPolicyDTO{
			{Pattern: "claude-*", MaxAttempts: 2, RetryBudgetMS: 7_000},
		},
	}

	modelPolicy := applyDispatchPolicy(selectRequest{Model: "claude-sonnet"}, config, nil)
	if modelPolicy.MaxAttempts != 2 || modelPolicy.RetryBudgetMS != 7_000 {
		t.Fatalf("model policy = %+v", modelPolicy)
	}

	requestPolicy := applyDispatchPolicy(selectRequest{Model: "claude-sonnet", MaxAttempts: 6, RetryBudgetMS: 3_000}, config, nil)
	if requestPolicy.MaxAttempts != 6 || requestPolicy.RetryBudgetMS != 3_000 {
		t.Fatalf("request policy = %+v", requestPolicy)
	}
}

func TestApplyDispatchPolicyUsesAdaptiveLatencyEnvelope(t *testing.T) {
	fast := 900
	slow := 4_000
	config := GroupConfigDTO{
		DispatchRetryBudgetMS:         12_000,
		DispatchAdaptiveTimeout:       true,
		DispatchAdaptiveTimeoutMinMS:  1_500,
		DispatchAdaptiveTimeoutMaxMS:  10_000,
		DispatchAdaptiveTimeoutFactor: 2,
	}
	req := applyDispatchPolicy(selectRequest{Model: "claude-sonnet"}, config, []core.ChannelCandidate{
		{Enabled: true, TTFTP90MS: &slow},
		{Enabled: true, TTFTP90MS: &fast},
	})
	if req.RetryBudgetMS != 12_000 {
		t.Fatalf("configured total retry budget = %d, want 12000", req.RetryBudgetMS)
	}
}

func TestAdaptiveTimeoutExplicitFalseDisablesLegacyDefault(t *testing.T) {
	latency := 4_000
	config := GroupConfigDTO{DispatchAdaptiveTimeoutConfigured: true, DispatchAdaptiveTimeout: false}
	req := applyDispatchPolicy(selectRequest{Model: "claude-sonnet"}, config, []core.ChannelCandidate{{Enabled: true, TTFTP90MS: &latency}})
	if req.RetryBudgetMS != 0 {
		t.Fatalf("explicitly disabled adaptive timeout unexpectedly set retry budget = %d", req.RetryBudgetMS)
	}
	if got := selectedAttemptTimeoutMS(config, "claude-sonnet", core.ChannelCandidate{Enabled: true, TTFTP90MS: &latency}, req.RetryBudgetMS); got != 0 {
		t.Fatalf("explicitly disabled adaptive timeout returned envelope = %d", got)
	}
}

func TestApplyDispatchPolicyUsesAdaptiveBudgetWhenTotalIsNotConfigured(t *testing.T) {
	latency := 900
	config := GroupConfigDTO{
		DispatchAdaptiveTimeout:       true,
		DispatchAdaptiveTimeoutMinMS:  1_500,
		DispatchAdaptiveTimeoutMaxMS:  10_000,
		DispatchAdaptiveTimeoutFactor: 2,
	}
	req := applyDispatchPolicy(selectRequest{Model: "claude-sonnet"}, config, []core.ChannelCandidate{
		{Enabled: true, TTFTP90MS: &latency},
	})
	// 自适应值 1800ms 会被单次尝试下限抬到 30000ms：平台无关的下限保证健康账号的
	// 正常慢首字不会被当成超时取消（这正是「切号切太快」的成因之一）。
	// 总预算 = 单次信封 × 策略允许的尝试次数（未配置时为 3），所以是 90000ms。
	if req.RetryBudgetMS != 90_000 {
		t.Fatalf("adaptive fallback retry budget = %d, want 90000 (30000 attempt envelope x 3 attempts)", req.RetryBudgetMS)
	}
}

func TestAdaptiveRetryBudgetCoversSlowestCandidateNotFastest(t *testing.T) {
	fast := 900
	slow := 4_000
	config := GroupConfigDTO{
		DispatchAdaptiveTimeout:       true,
		DispatchAdaptiveTimeoutMinMS:  1_500,
		DispatchAdaptiveTimeoutMaxMS:  30_000,
		DispatchAdaptiveTimeoutFactor: 2,
	}
	// 没有配置固定总预算时必须覆盖最慢的候选，否则慢账号的尝试会被总预算提前掐断，
	// 表现为「请求被取消」并污染真实失败率。
	candidates := []core.ChannelCandidate{
		{Enabled: true, TTFTP90MS: &fast},
		{Enabled: true, TTFTP90MS: &slow},
	}
	// 包络本身按最慢候选计算：4000ms * 2 = 8000ms，而不是按最快账号的 1800ms。
	if got := adaptiveRetryBudgetMS(config, candidates); got != 8_000 {
		t.Fatalf("adaptive envelope = %d, want 8000 from the slowest candidate", got)
	}
	req := applyDispatchPolicy(selectRequest{Model: "claude-sonnet"}, config, candidates)
	// 单次尝试下限 30s 抬升包络，总预算再按 3 次尝试放大：30000 * 3 = 90000ms。
	if req.RetryBudgetMS != 90_000 {
		t.Fatalf("adaptive total retry budget = %d, want 90000 (30000 envelope x 3 attempts)", req.RetryBudgetMS)
	}
	// 单账号发放的单次尝试超时仍然按该账号自己的 P95 计算，不受候选集合影响；
	// 平台无关下限生效后是 30000ms，而不是被压到 1800ms。
	if got := selectedAttemptTimeoutMS(config, "claude-sonnet", core.ChannelCandidate{Enabled: true, TTFTP90MS: &fast}, req.RetryBudgetMS); got != 30_000 {
		t.Fatalf("fast candidate attempt timeout = %d, want 30000 from the shared attempt floor", got)
	}
	// 禁用账号不参与包络计算。
	disabled := 20_000
	stretching := GroupConfigDTO{
		DispatchAdaptiveTimeout:       true,
		DispatchAdaptiveTimeoutMinMS:  1_500,
		DispatchAdaptiveTimeoutMaxMS:  120_000,
		DispatchAdaptiveTimeoutFactor: 2,
	}
	disabledOnly := []core.ChannelCandidate{
		{Enabled: true, TTFTP90MS: &fast},
		{Enabled: false, TTFTP90MS: &disabled},
	}
	// 若禁用账号被计入，包络会变成 40000ms；这里必须仍然只按启用的 900ms 算。
	if got := adaptiveRetryBudgetMS(stretching, disabledOnly); got != 1_800 {
		t.Fatalf("disabled candidate must not stretch the envelope, got %d, want 1800", got)
	}
	// 对照组：同一个慢账号如果是启用的，就必须把包络撑到 40000ms。
	enabledStretchCandidates := []core.ChannelCandidate{
		{Enabled: true, TTFTP90MS: &fast},
		{Enabled: true, TTFTP90MS: &disabled},
	}
	if got := adaptiveRetryBudgetMS(stretching, enabledStretchCandidates); got != 40_000 {
		t.Fatalf("enabled slow candidate must stretch the envelope to 40000, got %d", got)
	}
	enabledStretch := applyDispatchPolicy(selectRequest{Model: "claude-sonnet"}, stretching, enabledStretchCandidates)
	if enabledStretch.RetryBudgetMS != 120_000 {
		t.Fatalf("stretched total retry budget = %d, want 120000 (40000 envelope x 3 attempts)", enabledStretch.RetryBudgetMS)
	}
}

func TestOpenAIDispatchKeepsConfiguredTotalAndSafeAttemptFloor(t *testing.T) {
	latency := 2_868
	config := GroupConfigDTO{
		DispatchRetryBudgetMS:         120_000,
		DispatchAdaptiveTimeout:       true,
		DispatchAdaptiveTimeoutMinMS:  1_500,
		DispatchAdaptiveTimeoutMaxMS:  120_000,
		DispatchAdaptiveTimeoutFactor: 2,
	}
	candidate := core.ChannelCandidate{Enabled: true, Platform: "openai", TTFTP90MS: &latency}
	req := applyDispatchPolicy(selectRequest{Platform: "openai", Model: "gpt-5.6-sol"}, config, []core.ChannelCandidate{candidate})
	if req.RetryBudgetMS != 120_000 {
		t.Fatalf("OpenAI total retry budget = %d, want 120000", req.RetryBudgetMS)
	}
	if got := selectedAttemptTimeoutMS(config, "gpt-5.6-sol", candidate, req.RetryBudgetMS); got != 30_000 {
		t.Fatalf("OpenAI attempt timeout = %d, want 30000", got)
	}
}

func TestOpenAIAdaptiveBudgetWithoutConfiguredTotalUsesSafeFloor(t *testing.T) {
	latency := 900
	config := GroupConfigDTO{
		DispatchAdaptiveTimeout:       true,
		DispatchAdaptiveTimeoutMinMS:  1_500,
		DispatchAdaptiveTimeoutMaxMS:  10_000,
		DispatchAdaptiveTimeoutFactor: 2,
	}
	req := applyDispatchPolicy(selectRequest{Platform: "openai", Model: "gpt-5.6-terra"}, config, []core.ChannelCandidate{
		{Enabled: true, Platform: "openai", TTFTP90MS: &latency},
	})
	if req.RetryBudgetMS != 90_000 {
		t.Fatalf("OpenAI adaptive retry budget = %d, want 90000 (30000 attempt envelope x 3 attempts)", req.RetryBudgetMS)
	}
}

// no_channel 不再消耗尝试次数之后，调用方唯一的兜底是 retry budget 的 deadline。
// 这条用例锁死两点：连续拿 no_channel 不会因为次数而弹尽；真实派发仍然受
// max_attempts 约束；而 deadline 一定会给无解的长循环收口。
func TestDispatchAttemptGuardLetsNoChannelRetryUntilDeadline(t *testing.T) {
	guard := newDispatchAttemptGuard()
	now := time.Now()
	request := selectRequest{RequestID: "req_no_channel", Model: "claude-sonnet", MaxAttempts: 2}

	for i := 0; i < 20; i++ {
		reservation := guard.reserve(request, now)
		if reservation.Policy.Exhausted {
			t.Fatalf("reserve #%d exhausted although nothing was dispatched: %+v", i+1, reservation.Policy)
		}
		if reservation.Policy.Attempt != 1 {
			t.Fatalf("reserve #%d attempt = %d, want 1 (nothing dispatched yet)", i+1, reservation.Policy.Attempt)
		}
		if len(reservation.ExcludedAccountIDs) != 0 {
			t.Fatalf("reserve #%d excluded = %v, want none", i+1, reservation.ExcludedAccountIDs)
		}
	}

	// 真正的派发仍然算数，而且同一账号不会在同一请求里被派第二次。
	guard.commitSelection("req_no_channel", "acct_a", now)
	second := guard.reserve(request, now)
	if second.Policy.Exhausted {
		t.Fatalf("second dispatch must still be allowed: %+v", second.Policy)
	}
	if second.Policy.Attempt != 2 || second.Policy.RemainingAttempts != 0 {
		t.Fatalf("after one dispatch: %+v", second.Policy)
	}
	if len(second.ExcludedAccountIDs) != 1 || second.ExcludedAccountIDs[0] != "acct_a" {
		t.Fatalf("excluded = %v, want [acct_a]", second.ExcludedAccountIDs)
	}

	guard.commitSelection("req_no_channel", "acct_b", now)
	if final := guard.reserve(request, now); !final.Policy.Exhausted {
		t.Fatalf("max_attempts must still bound real dispatches: %+v", final.Policy)
	}

	// deadline 是 no_channel 长循环的收口。
	fresh := selectRequest{RequestID: "req_deadline", Model: "claude-sonnet"}
	if got := guard.reserve(fresh, now); got.Policy.Exhausted {
		t.Fatalf("first reservation must be allowed: %+v", got.Policy)
	}
	if got := guard.reserve(fresh, now.Add(defaultDispatchRetryBudget+time.Second)); !got.Policy.Exhausted {
		t.Fatalf("retry budget deadline must close an endless no_channel loop: %+v", got.Policy)
	}
}

func TestDispatchAttemptGuardSerializesConcurrentSelectionsPerRequest(t *testing.T) {
	guard := newDispatchAttemptGuard()
	if !guard.beginSelection("req_same") {
		t.Fatal("first selection should acquire the per-request gate")
	}
	if guard.beginSelection("req_same") {
		t.Fatal("second concurrent selection must be rejected")
	}
	if !guard.beginSelection("req_other") {
		t.Fatal("different request ids must not block each other")
	}
	guard.endSelection("req_same")
	if !guard.beginSelection("req_same") {
		t.Fatal("selection retry should be allowed after the first selection ends")
	}
	guard.endSelection("req_same")
	guard.endSelection("req_other")
}

// 请求在容量紧张时可能先在 no_channel 上等掉大半重试预算（no_channel 不再消耗
// 尝试次数，等待时间可以很长）。如果用"剩余预算"收口单次信封，真正拿到账号的
// 那一次会带着注定超时的短信封被派出去，超时还会被记成这个账号的真实失败。
// 单次信封必须由"总预算"收口：同一个请求的第 k 次尝试拿到一致的信封。
func TestAttemptEnvelopeIsNotStarvedByLongNoChannelWait(t *testing.T) {
	latency := 900
	config := GroupConfigDTO{
		DispatchAdaptiveTimeout:       true,
		DispatchAdaptiveTimeoutMinMS:  1_500,
		DispatchAdaptiveTimeoutMaxMS:  30_000,
		DispatchAdaptiveTimeoutFactor: 2,
	}
	candidates := []core.ChannelCandidate{{Enabled: true, TTFTP90MS: &latency}}
	req := applyDispatchPolicy(selectRequest{Model: "claude-sonnet"}, config, candidates)
	if req.RetryBudgetMS != 90_000 {
		t.Fatalf("total retry budget = %d, want 90000", req.RetryBudgetMS)
	}
	// 已经等掉 85 秒时，单次信封仍然必须是可用的 30 秒。
	if got := selectedAttemptTimeoutMS(config, "claude-sonnet", candidates[0], req.RetryBudgetMS); got != 30_000 {
		t.Fatalf("attempt timeout = %d, want 30000 even after a starved wait", got)
	}

	// 管理员显式把总预算配成 12 秒时，12 秒就是这次尝试的上限，不额外放宽。
	tight := config
	tight.DispatchRetryBudgetMS = 12_000
	tightReq := applyDispatchPolicy(selectRequest{Model: "claude-sonnet"}, tight, candidates)
	if tightReq.RetryBudgetMS != 12_000 {
		t.Fatalf("explicitly configured total = %d, want 12000", tightReq.RetryBudgetMS)
	}
	if got := selectedAttemptTimeoutMS(tight, "claude-sonnet", candidates[0], tightReq.RetryBudgetMS); got != 12_000 {
		t.Fatalf("explicitly configured small budget must stay authoritative, got %d", got)
	}
}

// TestAdaptiveRetryBudgetSurvivesFirstAttemptTimeout 复现并锁死用户报告的
// "第一次请求被取消后就再也没有换号机会"：总预算曾经与单次尝试信封等值，
// 第一次尝试把信封用满时，预算同时归零，report-failure 只会回 stop。
func TestAdaptiveRetryBudgetSurvivesFirstAttemptTimeout(t *testing.T) {
	latency := 2_000
	config := GroupConfigDTO{
		DispatchAdaptiveTimeout:       true,
		DispatchAdaptiveTimeoutMinMS:  1_500,
		DispatchAdaptiveTimeoutMaxMS:  30_000,
		DispatchAdaptiveTimeoutFactor: 2,
	}
	candidates := []core.ChannelCandidate{{Enabled: true, TTFTP90MS: &latency}}
	req := applyDispatchPolicy(selectRequest{Model: "claude-sonnet"}, config, candidates)

	guard := newDispatchAttemptGuard()
	now := time.Now()
	request := selectRequest{RequestID: "req_adaptive_retry", Model: "claude-sonnet", MaxAttempts: req.MaxAttempts, RetryBudgetMS: req.RetryBudgetMS}
	reservation := guard.reserve(request, now)
	if reservation.Policy.Exhausted {
		t.Fatalf("first reservation must be allowed: %+v", reservation.Policy)
	}
	attemptTimeoutMS := selectedAttemptTimeoutMS(config, "claude-sonnet", candidates[0], req.RetryBudgetMS)
	if attemptTimeoutMS <= 0 {
		t.Fatalf("attempt timeout = %d, want a positive envelope", attemptTimeoutMS)
	}

	// 最坏情况：上游一直不出首字，第一次尝试把整个信封用满后才上报失败。
	policy := guard.failurePolicy(
		reportFailureRequest{RequestID: "req_adaptive_retry", AccountID: "acct_slow", Model: "claude-sonnet"},
		now.Add(time.Duration(attemptTimeoutMS)*time.Millisecond),
	)
	if policy.Exhausted {
		t.Fatalf("retry budget must survive the first attempt timeout: %+v", policy)
	}
	if policy.RemainingAttempts <= 0 {
		t.Fatalf("remaining attempts = %d, want at least one failover attempt", policy.RemainingAttempts)
	}
}

func TestApplyDispatchPolicyKeepsSeparateImageBudget(t *testing.T) {
	latency := 1_000
	config := GroupConfigDTO{
		DispatchRetryBudgetMS:      12_000,
		DispatchImageRetryBudgetMS: 90_000,
		DispatchAdaptiveTimeout:    true,
	}
	req := applyDispatchPolicy(selectRequest{Model: "gemini-3-pro-image-preview"}, config, []core.ChannelCandidate{{Enabled: true, TTFTP90MS: &latency}})
	if req.RetryBudgetMS != 90_000 {
		t.Fatalf("image retry budget = %d, want 90000", req.RetryBudgetMS)
	}
}

func TestDispatchTuningRoundTripKeepsOnlyConfiguredKnobs(t *testing.T) {
	modulo := 6
	relativePremium := 0.8
	normalized := normalizeDispatchTuning(&DispatchTuningDTO{
		UnobservedExplorationModulo: &modulo,
		StickyMaxRelativePremium:    &relativePremium,
	})
	if normalized == nil {
		t.Fatal("normalized tuning = nil, want only the two configured knobs")
	}
	if normalized.UnobservedExplorationModulo == nil || *normalized.UnobservedExplorationModulo != 6 {
		t.Fatalf("exploration modulo = %v, want 6", normalized.UnobservedExplorationModulo)
	}
	if normalized.StickyMaxRelativePremium == nil || *normalized.StickyMaxRelativePremium != 0.8 {
		t.Fatalf("sticky relative premium = %v, want 0.8", normalized.StickyMaxRelativePremium)
	}
	// 没配过的旋钮不能因为落库而变成"显式默认值"，否则以后调默认值就再也到不了
	// 这个分组。
	if normalized.TieSpreadQualityGap != nil || normalized.QuarantinedCanaryModulo != nil {
		t.Fatalf("unconfigured knobs were persisted: %+v", normalized)
	}
	tuning := dispatchTuningFromDTO(normalized)
	if tuning.UnobservedExplorationModulo != 6 || tuning.TieSpreadQualityGap != 0 {
		t.Fatalf("core tuning = %+v", tuning)
	}
	if effective := core.EffectiveTuning(tuning); effective.TieSpreadQualityGap <= 0 {
		t.Fatalf("unconfigured knob must fall back to the default: %+v", effective)
	}
}

func TestNormalizeDispatchTuningClampsAndClears(t *testing.T) {
	negative := -1.0
	huge := 9.0
	clamped := normalizeDispatchTuning(&DispatchTuningDTO{
		CostFirstBandRelativeTolerance: &huge,
		StickyMaxRelativePremium:       &negative,
	})
	if clamped == nil {
		t.Fatal("clamped tuning = nil")
	}
	if clamped.CostFirstBandRelativeTolerance == nil || *clamped.CostFirstBandRelativeTolerance > 1 {
		t.Fatalf("relative tolerance was not clamped: %v", clamped.CostFirstBandRelativeTolerance)
	}
	// 负数/0 在 core 侧等于"没配置"，因此会回到默认值而不是留下一个非法值。
	if clamped.StickyMaxRelativePremium == nil || *clamped.StickyMaxRelativePremium != 0.5 {
		t.Fatalf("sticky relative premium = %v, want the default 0.5", clamped.StickyMaxRelativePremium)
	}
	// 空对象代表"清空覆盖、回到系统默认"。
	if cleared := normalizeDispatchTuning(&DispatchTuningDTO{}); cleared != nil {
		t.Fatalf("empty tuning = %+v, want nil (cleared)", cleared)
	}
	if cleared := normalizeDispatchTuning(nil); cleared != nil {
		t.Fatalf("nil tuning = %+v, want nil", cleared)
	}
}

func TestDispatchAttemptGuardBoundsUntrustedRequestIDs(t *testing.T) {
	guard := newDispatchAttemptGuard()
	now := time.UnixMilli(1_000)
	for index := 0; index < maxDispatchAttemptEntries+250; index++ {
		requestID := fmt.Sprintf("untrusted-%d", index)
		guard.reserve(selectRequest{RequestID: requestID, Model: "gpt-5"}, now.Add(time.Duration(index)*time.Millisecond))
	}
	if got := len(guard.entries); got != maxDispatchAttemptEntries {
		t.Fatalf("attempt guard entries = %d, want cap %d", got, maxDispatchAttemptEntries)
	}
	if _, ok := guard.entries["untrusted-0"]; ok {
		t.Fatal("oldest request entry was not evicted")
	}
	if _, ok := guard.entries[fmt.Sprintf("untrusted-%d", maxDispatchAttemptEntries+249)]; !ok {
		t.Fatal("newest request entry was evicted")
	}
}

func TestDispatchAttemptGuardBoundsActiveSelections(t *testing.T) {
	guard := newDispatchAttemptGuard()
	for index := 0; index < maxActiveSelections; index++ {
		if !guard.beginSelection(fmt.Sprintf("active-%d", index)) {
			t.Fatalf("selection %d was rejected before active cap", index)
		}
	}
	if guard.beginSelection("active-over-cap") {
		t.Fatal("active selection beyond cap was accepted")
	}
	guard.endSelection("active-0")
	if !guard.beginSelection("active-after-release") {
		t.Fatal("selection was not admitted after an active selection ended")
	}
}
