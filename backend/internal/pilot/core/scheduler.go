package core

import (
	"hash/fnv"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
)

// anonymousRequestSequence 只在"会话键和请求 ID 都缺失"时使用。调用方不传可
// 选的身份字段时，旧的分散键会退化成常量，于是分散、轮转、金丝雀和探索节流
// 全部塌缩成"永远选同一个账号"或"永远不放行"。用进程内的单调计数器兜底，
// 让这些极端输入下的行为仍然是均匀的。
var anonymousRequestSequence atomic.Uint64

const (
	stableFirstCostTieQualityGap = 60.0
	degradedFallbackQualityGap   = 20.0
	balancedCostQualityGap       = 120.0
	costFirstDegradedQualityGap  = 150.0
	unobservedExplorationModulo  = 16
	// unobservedExplorationStarvedModulo 是"饥饿加速"下的探索比例。默认是每 16 个
	// 请求放 1 个给无证据账号；当某个无证据账号等待超过
	// unobservedExplorationStarvedWaitMS（或本进程从未选中过它）时，比例提升到每
	// 4 个请求放 1 个。加速刻意是有界的：账号一旦拿到真实样本，等待时间归零，
	// 比例立刻回到基线，因此它是"不让任何账号无限期挨饿"的兜底，而不是长期放量。
	unobservedExplorationStarvedModulo = 4
	unobservedExplorationStarvedWaitMS = int64(10 * 60 * 1000)
	// quarantinedCanaryModulo 决定被隔离账号能分到多少真实流量：约每 32 个请求
	// 放行 1 个（约 3%）。探测只能证明"上游此刻能通"，真实请求才能证明"这个账号
	// 在真实流量下可持续"，因此必须留一条有界通道；比例刻意压得很低，即使账号
	// 依然不可用，也只有约 3% 的请求需要走重试换号。
	quarantinedCanaryModulo = 32
	// quarantinedCanaryStarvedModulo 是金丝雀通道的饥饿加速档。固定 1/32 在
	// 高流量分组里足够，但低流量分组里"轮到这个账号"可能要等很久；而探测成功
	// 却拿不到真实请求的账号会在隔离状态里无限期停留。等待超过统一饥饿阈值后
	// 提速到 1/16，一旦真正派出一次就归零。刻意比探索通道的 1/4 保守得多：
	// 金丝雀候选是刚在真实流量下失败过的账号，放得越宽，用户吃到失败、把
	// "调度在乱切号"的观感放大的代价越高。真正的公平性来自等待轮转，频率只是
	// 让它不至于在极低流量下等到天荒地老。
	quarantinedCanaryStarvedModulo = 16
	costEqualityAbsoluteTolerance  = 0.005
	costEqualityRelativeTolerance  = 0.10
	// costFirstBandRelativeTolerance is deliberately tighter than the generic
	// cost-equality band. Accounts inside it share the cheapest tier so a group
	// with several equally cheap healthy accounts is no longer pinned to one of
	// them; anything beyond it is a real price decision and must lose.
	costFirstBandRelativeTolerance = 0.05
	// costFirstBandQualityGap bounds how much quality an account may trade away
	// while still sharing that cheapest tier. Price decides inside the tier, but
	// never at the cost of an account that is visibly worse than its peers.
	costFirstBandQualityGap = 60.0
	// tieSpreadQualityGap bounds how much quality an account may give up while
	// still counting as interchangeable with the deterministic winner. It is
	// deliberately small: spreading must never turn into trading price or
	// health for load balancing.
	tieSpreadQualityGap = 20.0
	// dispatchQuarantineFailureStreak is the number of consecutive real dispatch
	// failures (from the in-process overlay) required before an account is pulled
	// out of normal dispatch. One failure only degrades: a single upstream blip
	// must not bench a cheap, otherwise healthy account for five minutes.
	dispatchQuarantineFailureStreak = 2
	stickyMaxAbsolutePremium        = 0.03
	stickyMaxRelativePremium        = 0.50
	oauthPreferenceQualityGap       = 120.0
	// unlimitedConcurrencyCap 是 Sub2API「并发 0/负数 = 不限」的账号在 SubPilot
	// 侧实际使用的 in-flight 上限。真正的并发保护仍由 Sub2API 决定；这里只是
	// 兜底，避免单个"不限并发"账号被灌入完全不设上限的请求。
	unlimitedConcurrencyCap = 256
)

// EffectiveConcurrency 把 Sub2API 的账号并发语义翻译成 SubPilot 的 in-flight
// 上限。上游的 accounts.concurrency <= 0 表示"不限并发"（见 Sub2API
// ConcurrencyService.AcquireAccountSlot），SubPilot 过去按字面当成"零容量"，
// 于是这类账号永远只能被计成 concurrency_full，连兜底候选都进不去，
// 表现为"健康账号从来不参与调度"。要真正限制它们，请在渠道配置里显式设置
// max_concurrency。
func EffectiveConcurrency(maxConcurrency int) int {
	if maxConcurrency > 0 {
		return maxConcurrency
	}
	return unlimitedConcurrencyCap
}

func SelectChannel(req SelectRequest) SelectResult {
	details := SelectDetails{
		SkippedByReason:  map[string]int{},
		HealthGrades:     map[string]CandidateHealthGrade{},
		ExcludedAccounts: map[string]string{},
	}
	hardEligible := filterHardEligibleCandidates(req, &details)
	filtered, lastResort := filterCandidates(req, hardEligible, &details)
	// 相对成本基准取"这次请求在该分组里全部可比（平台 / 模型 / 已启用）账号"的
	// 最便宜单价，而不是"当前这一刻可用池"的最便宜单价。价格阶梯是分组的属性，
	// 不该随某个账号此刻是不是并发满、是不是在探测而漂移：旧口径下同一个账号在
	// 相邻两次决策里会拿到不同的成本扣分（看板解释跟着抖），而且分组里最便宜的
	// 账号只要暂时不可用，粘滞价格门槛就会被悄悄放宽，"会话继续粘在明显更贵的
	// 账号上"的条件就此成立。单账号分组或全组都没价格时仍然退回绝对口径。
	costReference := cheapestCostReference(hardEligible)

	if req.Policy.ForcedAccountID != "" {
		for _, candidate := range filtered {
			if candidate.AccountID == req.Policy.ForcedAccountID {
				return SelectResult{
					Decision:     DecisionSelected,
					Reason:       ReasonForcedAccount,
					AccountID:    candidate.AccountID,
					HealthStatus: candidate.HealthStatus,
					Details:      details,
				}
			}
		}
		if req.Policy.ForcedFallback == "reject" {
			// An explicit forced-account reject policy is the only caller-controlled
			// path that may relax health gates. Normal scheduling never uses a timer
			// to decide account eligibility.
			for _, candidate := range filterForcedLastResortCandidates(req, hardEligible) {
				if candidate.AccountID != req.Policy.ForcedAccountID {
					continue
				}
				selected := selectLastResort(req, []ChannelCandidate{candidate}, costReference, &details)
				return SelectResult{
					Decision:     DecisionSelected,
					Reason:       ReasonLastResort,
					AccountID:    selected.AccountID,
					HealthStatus: selected.HealthStatus,
					Details:      details,
				}
			}
			return SelectResult{Decision: DecisionNoChannel, Reason: ReasonForcedAccountUnavailable, Details: details}
		}
		// 固定账号没通过健康/容量门槛，但策略是 smart（回退到正常调度）。旧行为
		// 是静默换人，看板上表现为"我明明固定了账号，为什么选了别人"。这里留下
		// 明确的跳过计数，让固定失效可见而不是无声。
		skip(&details, "forced_account_unavailable")
	}

	// 组级"优先账号"（软锁）：候选通过全部硬性门槛（在 filtered 里）且没有未恢复
	// 的调度失败（DispatchFailureStreak==0）时直选它；否则静默让位给正常打分调度。
	// 让位的三个来源都会在这里自然生效：
	//   - 它刚真实失败过（overlay 实时信号）→ 本请求直接走别人，不用再撞一次它；
	//   - 调用方（网关 failover 重试）把它放进了 excluded → 它根本不在 filtered；
	//   - 它健康/并发不满足 → 它不在 filtered。
	// 对 forced 不可用时的 recovery trial 机制保持尊重：preferred 让位时该机制
	// 照常运行。每组最多一个，由组配置的单值列保证。
	if req.Policy.ForcedAccountID == "" && req.Policy.PreferredAccountID != "" {
		for _, candidate := range filtered {
			if candidate.AccountID != req.Policy.PreferredAccountID {
				continue
			}
			if candidate.DispatchFailureStreak > 0 {
				skip(&details, "preferred_recent_failure")
				break
			}
			return SelectResult{
				Decision:     DecisionSelected,
				Reason:       ReasonPreferredAccount,
				AccountID:    candidate.AccountID,
				HealthStatus: candidate.HealthStatus,
				Details:      details,
			}
		}
	}

	// A probe transition opens exactly one real-request trial. This is evaluated
	// before the normal pool so a recovered account does not have to wait for the
	// probabilistic canary gate. The request/lease layer owns the pending marker;
	// the scheduler only chooses an eligible candidate and never consumes it.
	if req.Policy.ForcedAccountID == "" {
		if trial, ok := selectRecoveryTrial(req, hardEligible, costReference, &details); ok {
			return SelectResult{
				Decision:     DecisionSelected,
				Reason:       ReasonLastResort,
				AccountID:    trial.AccountID,
				HealthStatus: trial.HealthStatus,
				Details:      details,
			}
		}
	}

	if len(filtered) == 0 {
		if len(lastResort) == 0 {
			return SelectResult{Decision: DecisionNoChannel, Reason: ReasonNoDispatchableChannel, Details: details}
		}
		// A soft-blocked account must not bypass a healthy account that can still
		// accept this request. If every healthy account is full or already tried,
		// keep the request moving through the least-bad fallback instead of creating
		// an avoidable no_channel gap.
		if hasHealthyDispatchableCandidate(req, hardEligible) {
			return SelectResult{Decision: DecisionNoChannel, Reason: ReasonNoDispatchableChannel, Details: details}
		}
		selected := selectLastResort(req, lastResort, costReference, &details)
		return SelectResult{
			Decision:     DecisionSelected,
			Reason:       ReasonLastResort,
			AccountID:    selected.AccountID,
			HealthStatus: selected.HealthStatus,
			Details:      details,
		}
	}

	// 有界金丝雀：被隔离的账号如果刚刚探测成功，就按固定比例放行一次真实请求。
	// 只有真实请求才能证明"这个账号在真实流量下是可用的"，所以完全不给它流量
	// 就等于让它永远困在隔离状态里（只能靠探测来回摆动）。但只要正常池里有
	// 真实健康候选，就不能把用户请求切到已知近期失败的隔离账号；金丝雀只在没有
	// 健康候选时作为受控恢复通道运行。否则健康账号会被 1/N 的金丝雀闸门无故顶掉，
	// 这正是稳定策略下“明明有健康账号却调度到报错账号”的来源。
	// The canary path is only a recovery path when there is no healthy normal
	// candidate. Healthy capacity must be preferred deterministically; otherwise
	// a probe-recovered account with a red real-request window can steal a small
	// but user-visible fraction of traffic from a proven healthy account.
	if !hasHealthyDispatchableCandidate(req, hardEligible) {
		if canary, ok := selectQuarantinedCanary(req, lastResort); ok {
			// 金丝雀候选来自兜底层，刚才是以"没进正常池"的原因被记进排除表的。
			// 它现在确实参与了这次决策、而且被选中，所以既要评分也要从"未参与评分"
			// 里撤下——否则 /select 会同时告诉看板"这次选了它"和"它没参与调度"，
			// 或者出现"已选中、但候选分数列表里找不到它"的空洞。这两条不变式和
			// selectLastResort 完全一致，所以共用同一个评分助手。
			scoreFallbackCandidate(req, canary, costReference, NowMS(), &details)
			return SelectResult{
				Decision:     DecisionSelected,
				Reason:       ReasonCanary,
				AccountID:    canary.AccountID,
				HealthStatus: canary.HealthStatus,
				Details:      details,
			}
		}
	}

	selected, _, reason := selectScoredCandidate(req, filtered, costReference, &details)

	return SelectResult{
		Decision:     DecisionSelected,
		Reason:       reason,
		AccountID:    selected.AccountID,
		HealthStatus: selected.HealthStatus,
		Details:      details,
	}
}

// hasHealthyDispatchableCandidate reports whether this request still has a
// healthy candidate that can actually be leased. Capacity and request-local
// exclusions are part of the protection check: a full healthy account must not
// create a no_channel window while a degraded or recovering account can serve.
func hasHealthyDispatchableCandidate(req SelectRequest, candidates []ChannelCandidate) bool {
	for _, candidate := range candidates {
		// hardEligible is deliberately collected before request-local exclusions
		// are applied. An account already tried by this request cannot protect a
		// known-bad fallback from being selected: retry selection must consider
		// only accounts that are still available to this request.
		if _, excluded := req.ExcludedAccountIDs[candidate.AccountID]; excluded {
			continue
		}
		if _, excluded := req.LeaseExcludedAccountIDs[candidate.AccountID]; excluded {
			continue
		}
		if candidate.Inflight >= EffectiveConcurrency(candidate.MaxConcurrency) {
			continue
		}
		if GradeCandidateHealth(req, candidate) == CandidateHealthHealthy {
			return true
		}
	}
	return false
}

// selectRecoveryTrial selects a probe-recovered account whose real-request
// evidence is still red. It is intentionally stricter than last_resort: only a
// server-created pending marker, fresh probe evidence, and the same hard
// capacity/exclusion checks as normal dispatch can open this one trial.
func selectRecoveryTrial(req SelectRequest, candidates []ChannelCandidate, costReference *float64, details *SelectDetails) (ChannelCandidate, bool) {
	eligible := make([]ChannelCandidate, 0, len(req.RecoveryTrialAccountIDs))
	for _, candidate := range candidates {
		if _, pending := req.RecoveryTrialAccountIDs[candidate.AccountID]; !pending {
			continue
		}
		if _, excluded := req.ExcludedAccountIDs[candidate.AccountID]; excluded {
			continue
		}
		if _, excluded := req.LeaseExcludedAccountIDs[candidate.AccountID]; excluded {
			continue
		}
		if candidate.Inflight >= EffectiveConcurrency(candidate.MaxConcurrency) || !candidate.ProbeRecoveryReady {
			continue
		}
		if !RequiresRealRequestProof(candidate) {
			continue
		}
		eligible = append(eligible, candidate)
	}
	if len(eligible) == 0 {
		return ChannelCandidate{}, false
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		return bySelectionWait(distributionKey(req), eligible[i].AccountID, eligible[i], eligible[j].AccountID, eligible[j])
	})
	selected := eligible[0]
	scoreFallbackCandidate(req, selected, costReference, NowMS(), details)
	return selected, true
}

// costReference 是本组这次请求的价格基准（见 SelectChannel 里的说明），由调用方
// 统一算一次并传进来，保证正常池、兜底池和金丝雀用同一把尺子，看板上的分数因此
// 可以互相比较。
func selectScoredCandidate(req SelectRequest, candidates []ChannelCandidate, costReference *float64, details *SelectDetails) (ChannelCandidate, ScoreBreakdown, Reason) {
	nowMS := NowMS()
	scored := make([]scoredCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		score := ScoreChannel(req, candidate, nowMS)
		applyRelativeCostPenalty(&score, candidate.CostCNYPerOfficialUSD, costReference)
		applyStickyCostGate(&score, req, candidate, costReference)
		grade := GradeCandidateHealth(req, candidate)
		details.HealthGrades[candidate.AccountID] = grade
		scored = append(scored, scoredCandidate{candidate: candidate, score: score, grade: grade})
	}
	if req.PurchaseLookup != nil && dispatchStrategy(req.Policy.DispatchStrategy) == DispatchStrategyCostFirst {
		details.Purchases = applyTokenPurchases(req, scored, nowMS)
	}
	sortScoredByTotal(scored)
	details.Scores = make([]ScoreBreakdown, 0, len(scored))
	for _, item := range scored {
		details.Scores = append(details.Scores, item.score)
	}

	switch dispatchStrategy(req.Policy.DispatchStrategy) {
	case DispatchStrategyCostFirst:
		selected := selectCostFirst(req, scored)
		if explored, ok := selectUnobservedForExploration(req, scored, selected); ok {
			return explored.candidate, explored.score, ReasonExploration
		}
		return selected.candidate, selected.score, selected.reason
	case DispatchStrategyBalanced:
		selected := selectBalanced(req, scored)
		if explored, ok := selectUnobservedForExploration(req, scored, selected); ok {
			return explored.candidate, explored.score, ReasonExploration
		}
		return selected.candidate, selected.score, selected.reason
	}
	selected := selectStableFirst(req, scored)
	if explored, ok := selectUnobservedForExploration(req, scored, selected); ok {
		return explored.candidate, explored.score, ReasonExploration
	}
	return selected.candidate, selected.score, selected.reason
}

type scoredCandidate struct {
	candidate ChannelCandidate
	score     ScoreBreakdown
	grade     CandidateHealthGrade
	reason    Reason
}

func selectStableFirst(req SelectRequest, scored []scoredCandidate) scoredCandidate {
	tune := req.tuning()
	healthy := filterByGrades(scored, CandidateHealthHealthy)
	if len(healthy) > 0 {
		sortByQuality(healthy)
		top := healthy[0]
		nearTop := qualityCohort(healthy, qualityScore(top.score), tune.StableFirstCostTieQualityGap)
		nearTop = applyCostFirstOAuthPreference(req, nearTop)
		if sticky := stickyCandidate(req, nearTop); sticky != nil && costWithinPreferenceBudget(tune, candidateCost(sticky.candidate), cheapestCandidateCost(nearTop)) {
			sticky.reason = ReasonSticky
			return *sticky
		}
		selected := selectStrictLowestCost(nearTop)
		selected.reason = ReasonHighestScore
		if selected.candidate.AccountID == top.candidate.AccountID {
			selected.reason = reasonForSticky(req, selected)
		} else {
			selected.reason = ReasonCostTieBreak
		}
		if spread, changed := spreadTieCohort(req, selected, nearTop); changed {
			spread.reason = ReasonTieSpread
			if hasStickyAffinity(spread) {
				spread.reason = ReasonSticky
			}
			return spread
		}
		return selected
	}
	degraded := filterByGrades(scored, CandidateHealthDegraded)
	if len(degraded) > 0 {
		return selectStableFallbackCohort(req, degraded, ReasonFallbackDegraded)
	}
	sortByFallbackQuality(scored)
	scored[0].reason = ReasonFallbackUnhealthy
	return scored[0]
}

func selectStableFallbackCohort(req SelectRequest, scored []scoredCandidate, reason Reason) scoredCandidate {
	cohort := fallbackQualityCohort(scored, req.tuning().DegradedFallbackQualityGap)
	sortByCostThenStickyThenFallbackQuality(req, cohort)
	selected := cohort[0]
	selected.reason = reason
	if hasStickyAffinity(selected) {
		selected.reason = ReasonSticky
	}
	return selected
}

// selectDistributedQualityCohort keeps the fallback quality boundary, but
// spreads requests across comparable degraded accounts instead of selecting
// the same sorted first entry forever. The request ID makes the result stable
// for logs and retries, while the caller's excluded-account list handles an
// actual failed attempt.
func selectDistributedQualityCohort(req SelectRequest, scored []scoredCandidate, qualityGap float64, reason Reason) scoredCandidate {
	cohort := fallbackQualityCohort(scored, qualityGap)
	if sticky := stickyCandidate(req, cohort); sticky != nil {
		sticky.reason = ReasonSticky
		return *sticky
	}
	sort.SliceStable(cohort, func(i, j int) bool {
		return cohort[i].candidate.AccountID < cohort[j].candidate.AccountID
	})
	selected := cohort[int(hashBucket(distributionKey(req)+"|degraded-cohort")%uint32(len(cohort)))]
	selected.reason = reason
	if hasStickyAffinity(selected) {
		selected.reason = ReasonSticky
	}
	return selected
}

func fallbackQualityCohort(scored []scoredCandidate, qualityGap float64) []scoredCandidate {
	sortByFallbackQuality(scored)
	topFallbackQuality := fallbackQualityScore(scored[0])
	cohort := make([]scoredCandidate, 0, len(scored))
	for _, item := range scored {
		if topFallbackQuality-fallbackQualityScore(item) <= qualityGap {
			cohort = append(cohort, item)
		}
	}
	return cohort
}

func selectDistributedCostFirstFallback(req SelectRequest, scored []scoredCandidate, qualityGap float64) scoredCandidate {
	cohort := fallbackQualityCohort(scored, qualityGap)
	cheapest := cheapestCandidateCost(cohort)
	cheapestCohort := make([]scoredCandidate, 0, len(cohort))
	for _, item := range cohort {
		if sameCost(candidateCost(item.candidate), cheapest) {
			cheapestCohort = append(cheapestCohort, item)
		}
	}
	if len(cheapestCohort) > 0 {
		cohort = cheapestCohort
	}
	sort.SliceStable(cohort, func(i, j int) bool {
		return cohort[i].candidate.AccountID < cohort[j].candidate.AccountID
	})
	selected := cohort[int(hashBucket(distributionKey(req)+"|cost-first-degraded")%uint32(len(cohort)))]
	selected.reason = ReasonCostFirst
	if hasStickyAffinity(selected) {
		selected.reason = ReasonSticky
	}
	return selected
}

func selectBalanced(req SelectRequest, scored []scoredCandidate) scoredCandidate {
	healthy := filterByGrades(scored, CandidateHealthHealthy)
	if len(healthy) > 0 {
		selected := selectBalancedCohort(req, balancedNormalCohort(req, healthy, filterByGrades(scored, CandidateHealthDegraded)))
		if selected.reason == "" {
			selected.reason = ReasonBalanced
		}
		if hasStickyAffinity(selected) {
			selected.reason = ReasonSticky
		}
		return selected
	}

	degraded := filterByGrades(scored, CandidateHealthDegraded)
	if len(degraded) > 0 {
		// Keep the balanced strategy's health distinction even when the healthy
		// tier is empty. Mildly degraded accounts are still valid trial capacity;
		// material incidents should only receive traffic as an emergency fallback.
		normal := filterCostFirstNormalDegradedEligible(req, degraded)
		if len(normal) > 0 {
			selected := selectDistributedQualityCohort(req, normal, req.tuning().BalancedCostQualityGap, ReasonFallbackDegraded)
			selected.reason = ReasonFallbackDegraded
			if hasStickyAffinity(selected) {
				selected.reason = ReasonSticky
			}
			return selected
		}
		selected := selectDistributedFallback(req, degraded, ReasonFallbackDegraded)
		selected.reason = ReasonFallbackDegraded
		return selected
	}

	sortByFallbackQuality(scored)
	scored[0].reason = ReasonFallbackUnhealthy
	return scored[0]
}

func balancedNormalCohort(req SelectRequest, healthy, degraded []scoredCandidate) []scoredCandidate {
	cohort := append([]scoredCandidate(nil), healthy...)
	if len(healthy) == 0 {
		return cohort
	}
	tune := req.tuning()
	topQuality := qualityScore(healthy[0].score)
	for _, item := range healthy[1:] {
		if quality := qualityScore(item.score); quality > topQuality {
			topQuality = quality
		}
	}
	for _, item := range degraded {
		if !hasCostFirstEvidence(item.candidate) || isProbeOnlyCandidate(item.candidate) || materiallyDegradedForNormalDispatch(req, item.candidate) {
			continue
		}
		if topQuality-qualityScore(item.score) <= tune.BalancedCostQualityGap {
			cohort = append(cohort, item)
		}
	}
	return cohort
}

func selectBalancedCohort(req SelectRequest, scored []scoredCandidate) scoredCandidate {
	tune := req.tuning()
	sortByQuality(scored)
	cohort := qualityCohort(scored, qualityScore(scored[0].score), tune.BalancedCostQualityGap)
	cohort = applyCostFirstOAuthPreference(req, cohort)
	selected := selectLowestCostInQualityCohort(cohort)
	if spread, changed := spreadTieCohort(req, selected, cohort); changed {
		spread.reason = ReasonTieSpread
		return spread
	}
	return selected
}

// selectLowestCostInQualityCohort keeps balanced routing deterministic. The
// quality band is the explicit trade-off boundary; once a candidate is inside
// it, cost is the primary key and stickiness/quality only break a true cost tie.
// Keeping this as a reduction instead of a comparator chain also prevents a
// candidate outside the cheapest band from winning due to sort ordering.
func selectLowestCostInQualityCohort(scored []scoredCandidate) scoredCandidate {
	selected := scored[0]
	for _, candidate := range scored[1:] {
		selectedCost := candidateCost(selected.candidate)
		candidateCostValue := candidateCost(candidate.candidate)
		if candidateCostValue < selectedCost {
			selected = candidate
			continue
		}
		if candidateCostValue > selectedCost {
			continue
		}
		if hasStickyAffinity(candidate) != hasStickyAffinity(selected) {
			if hasStickyAffinity(candidate) {
				selected = candidate
			}
			continue
		}
		if qualityScore(candidate.score) > qualityScore(selected.score) {
			selected = candidate
		}
	}
	return selected
}

func qualityCohort(scored []scoredCandidate, topQuality, gap float64) []scoredCandidate {
	cohort := make([]scoredCandidate, 0, len(scored))
	for _, item := range scored {
		if topQuality-qualityScore(item.score) <= gap {
			cohort = append(cohort, item)
		}
	}
	return cohort
}

// spreadTieCohort turns a deterministic winner into a shared winner.
//
// Both the stable-first and balanced policies end in a pure reduction over the
// quality cohort: the same cheapest/highest-quality account wins every single
// request until its own metrics move. That is why a group with several equally
// good accounts kept showing one account serving everything. This helper keeps
// the reduction as the quality gate, then distributes requests, keyed by
// request ID, across the accounts that are genuinely interchangeable with that
// winner: same effective price band, same health grade, and quality within
// tieSpreadQualityGap.
//
// Stickiness still wins inside the tie band, so a session that has prompt-cache
// affinity keeps it. The returned bool reports whether a different account was
// chosen so callers can label the decision.
func spreadTieCohort(req SelectRequest, best scoredCandidate, cohort []scoredCandidate) (scoredCandidate, bool) {
	if req.RequestID == "" || len(cohort) <= 1 {
		return best, false
	}
	tune := req.tuning()
	bestCost := candidateCost(best.candidate)
	bestRank := healthGradeRank(best.grade)
	bestQuality := qualityScore(best.score)
	bestComponents := best.score.Components
	tied := make([]scoredCandidate, 0, len(cohort))
	for _, item := range cohort {
		if healthGradeRank(item.grade) != bestRank {
			continue
		}
		// Operator-visible ordering decisions (Sub2API native priority, the
		// SubPilot manual override, the OAuth preference) stay ahead of
		// spreading: only accounts that agree on all of them are genuinely
		// interchangeable.
		if item.score.Components.NativePriority != bestComponents.NativePriority ||
			item.score.Components.ManualPriority != bestComponents.ManualPriority ||
			item.score.Components.OAuthBonus != bestComponents.OAuthBonus {
			continue
		}
		if !sameTieSpreadCost(tune, candidateCost(item.candidate), bestCost) {
			continue
		}
		if bestQuality-qualityScore(item.score) > tune.TieSpreadQualityGap {
			continue
		}
		tied = append(tied, item)
	}
	if len(tied) <= 1 {
		// Either nothing else is interchangeable, or the winner is not even in
		// its own tie band (an OAuth preference can promote an account outside
		// it). Keep the explicit winner in both cases.
		return best, false
	}
	if sticky := stickyCandidate(req, tied); sticky != nil {
		return *sticky, sticky.candidate.AccountID != best.candidate.AccountID
	}
	sort.SliceStable(tied, func(i, j int) bool {
		return tied[i].candidate.AccountID < tied[j].candidate.AccountID
	})
	// 分散键优先取会话键：同一个会话必须稳定落在同一个账号上，否则每次请求都
	// 换账号，提示词缓存会持续失效。会话键缺失时才按请求 ID 分散。
	selected := tied[int(hashBucket(distributionKey(req)+"|tie-spread")%uint32(len(tied)))]
	return selected, selected.candidate.AccountID != best.candidate.AccountID
}

// sameTieSpreadCost is the tightest cost-equality test in the scheduler. The
// generic sameCost helper carries a 0.005 absolute tolerance that is far too
// loose at typical per-USD prices (0.04 CNY): it would call a 10% premium
// "equal" and let spreading quietly prefer a more expensive account. Spreading
// therefore additionally requires the relative difference to stay inside the
// cheapest-tier band.
func sameTieSpreadCost(tune DispatchTuning, cost, other float64) bool {
	if !sameCost(cost, other) {
		return false
	}
	if cost >= 999 || other >= 999 || cost <= 0 || other <= 0 {
		return true
	}
	base := math.Min(cost, other)
	return math.Abs(cost-other)/base <= tune.CostFirstBandRelativeTolerance
}

// cheapestCostReference 返回本组里可用于相对定价的最便宜单价。只有至少两个
// 候选带有真实价格时才返回非 nil：单个候选或全组都没有价格时没有"相对"可言，
// 评分退回绝对阈值。
func cheapestCostReference(candidates []ChannelCandidate) *float64 {
	var cheapest *float64
	priced := 0
	for _, candidate := range candidates {
		if candidate.CostCNYPerOfficialUSD == nil || *candidate.CostCNYPerOfficialUSD <= 0 {
			continue
		}
		priced++
		if cheapest == nil || *candidate.CostCNYPerOfficialUSD < *cheapest {
			cost := *candidate.CostCNYPerOfficialUSD
			cheapest = &cost
		}
	}
	if priced < 2 {
		return nil
	}
	return cheapest
}

func cheapestCandidateCost(scored []scoredCandidate) float64 {
	cheapest := candidateCost(scored[0].candidate)
	for _, item := range scored[1:] {
		if cost := candidateCost(item.candidate); cost < cheapest {
			cheapest = cost
		}
	}
	return cheapest
}

func costWithinPreferenceBudget(tune DispatchTuning, preferredCost, cheapest float64) bool {
	if preferredCost >= 999 || cheapest >= 999 || cheapest <= 0 || preferredCost < cheapest {
		return false
	}
	premium := preferredCost - cheapest
	// Do not short-circuit through sameCost here. Its generic absolute tolerance
	// is intentionally broad for legacy tie-breaks (0.005 at a 0.04 price is a
	// 12.5% premium); sticky policy has its own explicit budget and must honor it
	// consistently at low prices too.
	return premium <= tune.StickyMaxAbsolutePremium && premium/cheapest <= tune.StickyMaxRelativePremium
}

func selectCostFirst(req SelectRequest, scored []scoredCandidate) scoredCandidate {
	// Real-request evidence establishes the normal quality baseline. A fresh
	// successful probe only opens a bounded trial path; mild degradation can
	// still join the cost cohort when its observed quality remains close.
	healthy := filterCostFirstHealthyEligible(scored)
	if len(healthy) > 0 {
		var eligible []scoredCandidate
		if healthy[0].candidate.purchaseRatio > 0 {
			eligible = purchaseQualityCohort(req, healthy)
		} else {
			eligible = costFirstQualityCohort(req, healthy, filterCostFirstDegradedEligible(scored))
		}
		// Cost-first owns the primary ordering once candidates pass the health
		// gate. OAuth preference may break a true lowest-cost tie, but it must
		// not remove a cheaper healthy API-key account from consideration.
		eligible = applyCostFirstOAuthTieBreakPreference(req.Policy.OAuthPreference, eligible)
		selected := selectCostFirstCheapestBand(req, eligible)
		selected.reason = ReasonCostFirst
		if isSticky(req, selected.candidate) && selected.score.Components.CacheAffinity > 0 {
			selected.reason = ReasonSticky
		}
		return selected
	}
	// When no healthy candidate has recent evidence, degraded candidates remain
	// available, but quality is the primary key. Cost only breaks a close-quality
	// tie; this avoids repeatedly selecting a cheap account with a poor success
	// rate while a more reliable degraded account is available.
	degraded := filterCostFirstDegradedEligible(scored)
	if len(degraded) > 0 {
		// Even when the healthy tier is empty, do not let a clearly failing
		// degraded account win by historical quality alone. Prefer the remaining
		// mild degraded accounts so they can receive real traffic and prove
		// whether they are usable; retain the material incidents only as the
		// final fallback when no safer degraded option exists.
		normal := filterCostFirstNormalDegradedEligible(req, degraded)
		if len(normal) > 0 {
			return selectDistributedCostFirstFallback(req, normal, req.tuning().DegradedFallbackQualityGap)
		}
		return selectDistributedFallback(req, degraded, ReasonFallbackDegraded)
	}
	// If there is no recent evidence, retain the quality-based emergency path.
	// This prevents an idle account with an old probe from receiving normal
	// traffic while still guaranteeing a last-resort selection when needed.
	degraded = filterByGrades(scored, CandidateHealthDegraded)
	if len(degraded) > 0 {
		return selectStableFallbackCohort(req, degraded, ReasonFallbackDegraded)
	}
	sortByFallbackQuality(scored)
	scored[0].reason = ReasonFallbackUnhealthy
	return scored[0]
}

func selectDistributedFallback(req SelectRequest, scored []scoredCandidate, reason Reason) scoredCandidate {
	// Emergency traffic must still prefer the currently least-bad accounts.
	// Spread only across a close-quality cohort; uniformly hashing every
	// degraded account would send the same amount of traffic to a 100% failing
	// account as to an account that is actually recovering.
	cohort := fallbackQualityCohort(scored, req.tuning().DegradedFallbackQualityGap)
	if len(cohort) == 0 {
		cohort = scored
	}
	sort.SliceStable(cohort, func(i, j int) bool {
		return cohort[i].candidate.AccountID < cohort[j].candidate.AccountID
	})
	selected := cohort[int(hashBucket(distributionKey(req)+"|degraded-fallback")%uint32(len(cohort)))]
	selected.reason = reason
	return selected
}

func costFirstQualityCohort(req SelectRequest, healthy, degraded []scoredCandidate) []scoredCandidate {
	eligible := append([]scoredCandidate(nil), healthy...)
	if len(degraded) == 0 {
		return eligible
	}
	tune := req.tuning()
	bestHealthyQuality := qualityScore(healthy[0].score)
	for _, item := range healthy[1:] {
		if quality := qualityScore(item.score); quality > bestHealthyQuality {
			bestHealthyQuality = quality
		}
	}
	for _, item := range degraded {
		// A degraded account with a material recent failure signal must remain a
		// fallback-only option. Cost tolerance is for mild degradation, not for
		// trading away a clearly failing account while healthy capacity exists.
		if materiallyDegradedForNormalDispatch(req, item.candidate) {
			continue
		}
		if bestHealthyQuality-qualityScore(item.score) <= tune.CostFirstDegradedQualityGap {
			eligible = append(eligible, item)
		}
	}
	return eligible
}

func materiallyDegradedForNormalDispatch(req SelectRequest, candidate ChannelCandidate) bool {
	// A degraded grade alone is not enough to force fallback-only routing. Mild
	// failure-rate drift and an isolated slow sample remain eligible for the
	// cost-first quality cohort. Only the same material incident signals that
	// warrant strong protection (or an extreme latency breach) are excluded
	// while a healthy candidate exists.
	if sustainedHighFailureRate(candidate) || materialRecentIncident(candidate) {
		return true
	}
	if candidate.Metrics5m.SevereSlowSuccesses > 1 || candidate.Metrics30m.SevereSlowSuccesses > 2 ||
		windowSlowRate(candidate.Metrics5m) > 0.2 || windowSlowRate(candidate.Metrics30m) > 0.4 || candidate.ConsecutiveSlow >= 2 {
		return true
	}
	return candidateP90Exceeds(req, candidate, 1.5)
}

func selectUnobservedForExploration(req SelectRequest, scored []scoredCandidate, winner scoredCandidate) (scoredCandidate, bool) {
	// A candidate with no recent real request evidence cannot become trusted
	// from a probe alone, but it also cannot ever learn if it is never selected.
	// Give such accounts a small, deterministic share of requests. When no
	// candidate has recent real-request evidence that is safe for normal
	// dispatch, exploration is continuous; otherwise it is 1/16 of traffic,
	// accelerating to 1/4 for accounts that have been waiting too long. Request
	// IDs provide the traffic-level rate without adding scheduler state; the
	// selection ledger provides the per-account wait used for rotation.
	//
	// 节流位按"请求"取模，而且调用方没传 request_id 时会退回进程内计数器：探索
	// 仍然按 1/16 的比例发生，而不是因为缺少可选字段就彻底关闭——那会让冷启动
	// 账号永远拿不到第一份真实样本。
	throttleKey := requestThrottleKey(req)
	// 有可信账号时，探索只能"用等价或更便宜的价格换信息"。被探索的账号没有任何
	// 近期真实证据，却比策略自己的赢家更贵，等于用确定的成本损失换不确定的收益；
	// 这正是成本优先策略下偶发成本回退的来源。没有可信账号时不加这条限制，
	// 因为连续探索是这些账号拿到第一份真实证据的唯一通道。
	hasNormalRealEvidence := false
	for _, item := range scored {
		if item.grade != CandidateHealthUnhealthy &&
			hasRecentRealRequestSamples(item.candidate) &&
			!materiallyDegradedForNormalDispatch(req, item.candidate) {
			hasNormalRealEvidence = true
			break
		}
	}
	eligible := make([]scoredCandidate, 0)
	for _, item := range scored {
		if item.grade != CandidateHealthDegraded || hasRecentRealRequestSamples(item.candidate) {
			continue
		}
		// A successful recovery probe is enough to open a bounded trial even if
		// the health overlay still carries a short-lived suspect status. Do not
		// admit a suspect account without that fresh probe evidence.
		if item.candidate.HealthStatus == HealthSuspect && !item.candidate.ProbeRecoveryReady {
			continue
		}
		eligible = append(eligible, item)
	}
	if len(eligible) == 0 {
		return scoredCandidate{}, false
	}
	// 探索频率自适应：默认每 16 个请求放 1 个；一旦某个无证据账号等得太久
	// （或本进程从未选中过它），提速到每 4 个请求放 1 个。低流量分组里哈希可能
	// 长时间不命中，"永远没有真实请求"的账号就此产生；时间上限保证任何无证据
	// 账号都能在有限时长内拿到一次真实样本，而每次真实选择都会把它的等待时间
	// 归零，所以加速不会变成长期放量。
	if hasNormalRealEvidence {
		tune := req.tuning()
		modulo := uint32(tune.UnobservedExplorationModulo)
		if unobservedStarved(eligible, tune.UnobservedExplorationStarvedWaitMS) {
			modulo = uint32(tune.UnobservedExplorationStarvedModulo)
		}
		if hashBucket(throttleKey)%modulo != 0 {
			return scoredCandidate{}, false
		}
	}
	// Stickiness is a cache-continuity optimization, not permission to ignore a
	// materially cheaper account forever. Keep the sticky account when it is no
	// more expensive, and only bypass it for a bounded trial of a lower-cost
	// unobserved candidate. This prevents a valid session from monopolizing the
	// group while avoiding frequent cache churn for near-equal prices.
	if sticky := stickyCandidate(req, scored); sticky != nil {
		cheapest := cheapestCandidateCost(eligible)
		if !materiallyCheaperCost(cheapest, candidateCost(sticky.candidate)) {
			return scoredCandidate{}, false
		}
	}
	// 探索的候选集合先按"最便宜价格带"收口，再在带内按**等待时间**轮转。
	//
	// 旧实现直接按精确价格排序：只要有一个账号严格更便宜，它就会永远赢下所有
	// 探索名额，同价带内的其他无证据账号一个真实样本都拿不到。而精确价格相等在
	// 真实费率表里很少见，所以"轮转"事实上没有发生过。改成价格带之后，价格仍然
	// 是硬边界（超过 5% 溢价的账号不会靠探索挤进成本优先），带内账号则按
	// LastSelectedAgeMS 轮转：等得越久（nil = 本进程从未选中）优先级越高。这样
	// 每个无证据账号都能在有限次请求内拿到一次真实试调度，而探索也不会变成长期
	// 的成本流失。
	cheapestEligible := cheapestCandidateCost(eligible)
	rotationTier := make([]scoredCandidate, 0, len(eligible))
	for _, item := range eligible {
		if withinCostFirstCheapestBand(req.tuning(), candidateCost(item.candidate), cheapestEligible) {
			rotationTier = append(rotationTier, item)
		}
	}
	if len(rotationTier) == 0 {
		rotationTier = eligible
	}
	sortUnobservedByWait(distributionKey(req), rotationTier)
	chosen := rotationTier[0]
	// 成本门槛只在"成本优先"策略下成立：那里价格是主排序键，用更贵的无证据
	// 账号顶掉当前的低价健康账号就是确定的成本损失。balanced / stable_first 的
	// 主排序键是质量，价格只用来打破同质量档内的平局，所以不能用价格否决探索，
	// 否则一个质量更高但略贵的账号永远拿不到证明自己的机会。
	if hasNormalRealEvidence && dispatchStrategy(req.Policy.DispatchStrategy) == DispatchStrategyCostFirst &&
		materiallyCheaperCost(candidateCost(winner.candidate), candidateCost(chosen.candidate)) {
		return scoredCandidate{}, false
	}
	return chosen, true
}

// sortUnobservedByWait 按"谁等得更久"给无证据候选排序，等价时用分散键哈希
// 做稳定分散，最后用账号 ID 保证结果确定。
func sortUnobservedByWait(spreadKey string, candidates []scoredCandidate) {
	sort.SliceStable(candidates, func(i, j int) bool {
		return bySelectionWait(spreadKey, candidates[i].candidate.AccountID, candidates[i].candidate, candidates[j].candidate.AccountID, candidates[j].candidate)
	})
}

// bySelectionWait 是"谁等得更久谁优先"的共享比较规则，探索通道和金丝雀通道
// 用同一条规则决定轮转顺序，两个通道不会各自演化出不同的公平口径。
func bySelectionWait(spreadKey, leftID string, left ChannelCandidate, rightID string, right ChannelCandidate) bool {
	if cmp := compareSelectionWait(left, right); cmp != 0 {
		return cmp > 0
	}
	leftBucket := hashBucket(spreadKey + "|" + leftID)
	rightBucket := hashBucket(spreadKey + "|" + rightID)
	if leftBucket != rightBucket {
		return leftBucket < rightBucket
	}
	return leftID < rightID
}

// unobservedStarved 报告这批无证据候选里是否已经有人等得太久。LastSelectedAgeMS
// 为 nil 表示本进程启动以来从未被选中过，语义上就是等待了无限久，直接判定为
// 饥饿——这正是"低流量分组里某些账号永远拿不到真实请求"的兜底。
func unobservedStarved(eligible []scoredCandidate, starvedWaitMS int64) bool {
	for _, item := range eligible {
		if selectionStarved(item.candidate.LastSelectedAgeMS, starvedWaitMS) {
			return true
		}
	}
	return false
}

// selectionStarved 判断单个候选是否已经等过了饥饿阈值。nil 表示本进程启动
// 以来从未被选中过，语义上等价于等待了无限久。
func selectionStarved(ageMS *int64, starvedWaitMS int64) bool {
	return ageMS == nil || *ageMS >= starvedWaitMS
}

// distributionKey 返回"分散 / 轮转"使用的键。
//
// 分散的原始键是请求 ID：它让单个请求的结果稳定、可重放。但同一个会话的每个
// 请求都会带一个全新的请求 ID，于是"按请求分散"在会话维度上等价于"每次请求都
// 换账号"，提示词缓存因此持续失效——这是"缓存掉得太严重"的直接来源之一。
// 会话键存在时优先使用它：同一个会话稳定落在同一个账号上，不同会话之间仍然
// 均匀分散。会话键缺失（客户端没有透传）时才退回请求 ID。
//
// 两个键都没有时必须退回进程内计数器，而不是拼出一个空的 "request|"。空键让
// 哈希结果在每次请求之间完全相同：同价带分散会永远挑同一个账号、金丝雀闸门会
// 永远开或永远关、探索节流会要么全放要么全不放。这些都是"明明有健康账号却不
// 参与调度"的极端形态，代价远大于"跨请求不可重放"。
func distributionKey(req SelectRequest) string {
	if key := strings.TrimSpace(req.SessionKey); key != "" {
		// Keep the externally observable hash contract stable: request/session
		// spreading is keyed by the caller-provided value itself.  Adding an
		// internal namespace prefix changes deterministic buckets and makes the
		// exploration/canary rate differ from the configured modulo (and from
		// the values shown in decision logs/tests).
		return key
	}
	if key := strings.TrimSpace(req.RequestID); key != "" {
		return key
	}
	return "anonymous|" + strconv.FormatUint(anonymousRequestSequence.Add(1), 10)
}

// requestThrottleKey 是"按请求计数"的节流闸门（探索、金丝雀）使用的键。它刻意
// 不看会话键：闸门控制的是每一次请求的放行比例，如果按会话取模，一个恰好命中
// 闸门的会话会被持续钉在隔离账号上——缓存和体验都会受损。请求 ID 缺失时同样
// 退回进程内计数器，保证闸门不会因为缺少可选字段变成"永远开"或"永远关"。
func requestThrottleKey(req SelectRequest) string {
	if key := strings.TrimSpace(req.RequestID); key != "" {
		return key
	}
	return "anonymous|" + strconv.FormatUint(anonymousRequestSequence.Add(1), 10)
}

// compareSelectionWait 比较两个候选"谁等得更久"。返回值大于 0 表示 left 等待
// 更久。LastSelectedAgeMS 为 nil 表示本进程启动以来从未被选中，视为等待了无限久。
func compareSelectionWait(left, right ChannelCandidate) int {
	if left.LastSelectedAgeMS == nil && right.LastSelectedAgeMS == nil {
		return 0
	}
	if left.LastSelectedAgeMS == nil {
		return 1
	}
	if right.LastSelectedAgeMS == nil {
		return -1
	}
	switch {
	case *left.LastSelectedAgeMS > *right.LastSelectedAgeMS:
		return 1
	case *left.LastSelectedAgeMS < *right.LastSelectedAgeMS:
		return -1
	default:
		return 0
	}
}

// selectQuarantinedCanary 给"被隔离但最近探测已恢复"的账号一个有界的真实流量
// 切片。它的候选集来自兜底池——生产上就是 RequiresRealRequestProof 判定的那批
// "真实请求窗口只有失败、只有探测说它恢复了"的账号。
//
// 背景：正常健康池会把 unhealthy 的账号挡在外面（这是对的），但如果没有例外，
// 这些账号就永远拿不到真实请求，也就永远无法用真实证据证明自己已经恢复——只能
// 在"探测通过"和"真实流量失败"之间反复横跳。金丝雀通道解决的就是这个死循环：
// 约 1/32 的请求会放行给隔离账号，每次放行都要求"最近一次探测确实成功"，并且
// 在候选之间按**等待时间**轮转：等得最久（或本进程从未被选中）的账号优先拿到
// 这次真实流量。早先用的是请求 ID 哈希，它在会话维度上稳定但完全不看"谁还没
// 轮到"——低流量分组里一个金丝雀账号可能连续几天撞不上哈希桶，于是"探测恢复、
// 真实请求永远没机会"的死循环只是换了个形式继续存在。
//
// 风险是有界的：即使账号完全不可用，也只有约 3% 的请求需要走重试换号。
func selectQuarantinedCanary(req SelectRequest, quarantined []ChannelCandidate) (ChannelCandidate, bool) {
	if len(quarantined) == 0 {
		return ChannelCandidate{}, false
	}
	tune := req.tuning()
	// 轮转使用会话键以保持一个会话内的候选顺序稳定，但金丝雀闸门必须按“请求”计数。
	// 如果用 SessionKey 做闸门，一旦某个会话命中 1/32，该会话的所有请求都会持续打到隔离账号，失败时间被集中，并违背“有界金丝雀”的设计。
	// 因此闸门用 requestThrottleKey（优先 RequestID），轮转仍用 distributionKey；两者都缺键时会回退进程内计数器。
	spreadKey := distributionKey(req)
	throttleKey := requestThrottleKey(req)
	eligible := make([]ChannelCandidate, 0, len(quarantined))
	for _, candidate := range quarantined {
		if _, excluded := req.ExcludedAccountIDs[candidate.AccountID]; excluded {
			continue
		}
		if _, excluded := req.LeaseExcludedAccountIDs[candidate.AccountID]; excluded {
			continue
		}
		// 只有"最近一次探测确实成功"的账号才配拿真实流量；否则金丝雀就只是
		// 把用户的请求送给一个已知不可用的账号。
		if !candidate.ProbeRecoveryReady {
			continue
		}
		if candidate.Inflight >= EffectiveConcurrency(candidate.MaxConcurrency) {
			continue
		}
		eligible = append(eligible, candidate)
	}
	if len(eligible) == 0 {
		return ChannelCandidate{}, false
	}
	// 放行比例同样带饥饿加速：某个金丝雀候选等得太久（或从未轮到我）时，把
	// 1/32 收紧到 1/16，保证它能在有限时长内拿到一次真实请求。等待时间由选择
	// 账本提供，每次真正派出都会归零，所以加速不会长期放量。
	modulo := tune.QuarantinedCanaryModulo
	if quarantinedCanaryStarved(eligible, tune.UnobservedExplorationStarvedWaitMS) {
		modulo = tune.QuarantinedCanaryStarvedModulo
	}
	if hashBucket(throttleKey+"|canary")%uint32(modulo) != 0 {
		return ChannelCandidate{}, false
	}
	sortQuarantinedByWait(spreadKey, eligible)
	return eligible[0], true
}

// sortQuarantinedByWait 按"谁等得更久"给金丝雀候选排序。LastSelectedAgeMS 为
// nil（本进程从未选中）优先级最高，其余按等待时长降序；完全等价时用分散键哈希
// 做稳定分散，最后用账号 ID 保证结果确定。
func sortQuarantinedByWait(spreadKey string, candidates []ChannelCandidate) {
	sort.SliceStable(candidates, func(i, j int) bool {
		return bySelectionWait(spreadKey, candidates[i].AccountID, candidates[i], candidates[j].AccountID, candidates[j])
	})
}

// quarantinedCanaryStarved 报告这批金丝雀候选里是否已经有人等得太久。
func quarantinedCanaryStarved(eligible []ChannelCandidate, starvedWaitMS int64) bool {
	for _, candidate := range eligible {
		if selectionStarved(candidate.LastSelectedAgeMS, starvedWaitMS) {
			return true
		}
	}
	return false
}

func materiallyCheaperCost(candidateCostValue, stickyCost float64) bool {
	if candidateCostValue >= 999 || stickyCost >= 999 || candidateCostValue <= 0 || stickyCost <= 0 {
		return false
	}
	if candidateCostValue >= stickyCost {
		return false
	}
	// Cost-first exploration should respect the configured cheapest-band width,
	// not the generic 0.005 absolute equality tolerance. At low prices the latter
	// can classify a visibly cheaper account as equal and suppress its bounded
	// exploration indefinitely.
	base := candidateCostValue
	if stickyCost < base {
		base = stickyCost
	}
	return math.Abs(candidateCostValue-stickyCost)/base > costFirstBandRelativeTolerance
}

func hashBucket(value string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(value))
	return h.Sum32()
}

func filterCostFirstHealthyEligible(scored []scoredCandidate) []scoredCandidate {
	eligible := make([]scoredCandidate, 0, len(scored))
	for _, item := range scored {
		if !isCostFirstHealthy(item) || !hasCostFirstEvidence(item.candidate) {
			continue
		}
		eligible = append(eligible, item)
	}
	return eligible
}

func filterCostFirstDegradedEligible(scored []scoredCandidate) []scoredCandidate {
	eligible := make([]scoredCandidate, 0, len(scored))
	for _, item := range scored {
		if item.grade != CandidateHealthDegraded || isProbeOnlyCandidate(item.candidate) || !hasCostFirstEvidence(item.candidate) {
			continue
		}
		eligible = append(eligible, item)
	}
	return eligible
}

func filterCostFirstNormalDegradedEligible(req SelectRequest, degraded []scoredCandidate) []scoredCandidate {
	eligible := make([]scoredCandidate, 0, len(degraded))
	for _, item := range degraded {
		if isProbeOnlyCandidate(item.candidate) || !hasCostFirstEvidence(item.candidate) || materiallyDegradedForNormalDispatch(req, item.candidate) {
			continue
		}
		eligible = append(eligible, item)
	}
	return eligible
}

func isProbeOnlyCandidate(candidate ChannelCandidate) bool {
	return candidate.ProbeRecoveryReady && !hasRealRequestSamples(candidate)
}

func isCostFirstHealthy(item scoredCandidate) bool {
	// Real requests establish the healthy tier. A successful probe may only open
	// an idle account for a bounded trial; it must not promote an account whose
	// real-request windows are already degraded.
	return item.grade == CandidateHealthHealthy && hasRecentRealRequestSamples(item.candidate)
}

func hasCostFirstEvidence(candidate ChannelCandidate) bool {
	// Real-request windows take precedence over probe recovery. A probe cannot
	// make an account with only fresh request failures look eligible.
	if candidate.Metrics5m.Requests > 0 {
		return candidate.Metrics5m.Successes > 0
	}
	if candidate.Metrics30m.Requests > 0 {
		return candidate.Metrics30m.Successes > 0
	}
	if candidate.Metrics1h.Requests > 0 {
		return candidate.Metrics1h.Successes > 0
	}
	if candidate.ProbeRecoveryReady {
		return true
	}
	// Legacy/in-process callers may only provide the historical aggregate and no
	// explicit success timestamp. A positive success rate is still usable
	// evidence in that shape; when an age is present, keep the 30-minute
	// freshness boundary so stale history cannot re-enter cost-first routing.
	if candidate.Requests24h <= 0 || candidate.SuccessRate24h <= 0 {
		return false
	}
	return candidate.LastSuccessAgeMS == nil || *candidate.LastSuccessAgeMS <= int64(30*60*1000)
}

// selectStrictLowestCost implements the cost-first contract. A cost delta is
// meaningful even when it falls within the broader equality band used by
// stable/balanced tie-breaks; otherwise a better quality score could defeat
// an explicitly selected cost-first policy.
func selectStrictLowestCost(scored []scoredCandidate) scoredCandidate {
	selected := scored[0]
	for _, candidate := range scored[1:] {
		selectedCost := candidateCost(selected.candidate)
		candidateCostValue := candidateCost(candidate.candidate)
		if candidateCostValue < selectedCost {
			selected = candidate
			continue
		}
		if candidateCostValue > selectedCost {
			continue
		}
		if hasStickyAffinity(candidate) != hasStickyAffinity(selected) {
			if hasStickyAffinity(candidate) {
				selected = candidate
			}
			continue
		}
		if healthGradeRank(candidate.grade) != healthGradeRank(selected.grade) {
			if healthGradeRank(candidate.grade) < healthGradeRank(selected.grade) {
				selected = candidate
			}
			continue
		}
		if qualityScore(candidate.score) > qualityScore(selected.score) {
			selected = candidate
		}
	}
	return selected
}

// selectCostFirstCheapestBand picks inside a bounded cheapest tier instead of a
// single lowest price. The absolute cheapest account is always eligible, and
// any account priced within costFirstBandRelativeTolerance of it shares the
// tier. Inside the tier the order is sticky affinity, then health grade, then a
// close quality cohort, and finally a request-derived hash.
//
// The hash is what stops the group from pinning every request to the sorted
// first entry: when several cheap accounts are equally healthy and comparable
// in quality they split traffic, which keeps their real-request evidence fresh
// (so probes are not the only signal) and stops one account from being selected
// continuously. Prices beyond the tier are still a real cost decision and lose.
func selectCostFirstCheapestBand(req SelectRequest, scored []scoredCandidate) scoredCandidate {
	if len(scored) == 0 {
		return scoredCandidate{}
	}
	tune := req.tuning()
	cheapest := cheapestCandidateCost(scored)
	band := make([]scoredCandidate, 0, len(scored))
	for _, item := range scored {
		if withinCostFirstCheapestBand(tune, candidateCost(item.candidate), cheapest) {
			band = append(band, item)
		}
	}
	if len(band) == 0 {
		return selectStrictLowestCost(scored)
	}
	if len(band) == 1 {
		return band[0]
	}
	if sticky := stickyCandidate(req, band); sticky != nil {
		// Stickiness is a tie-break inside the cheap tier, never a way for an
		// expensive account to bypass cost-first.
		return *sticky
	}
	// Health grade, Sub2API native priority and the SubPilot manual override are
	// operator-visible ordering decisions, not measurement noise. They must stay
	// ahead of both the quality band and the traffic-spreading hash: only
	// accounts that agree on all three are genuinely interchangeable.
	bestRank := healthGradeRank(band[0].grade)
	bestNative := band[0].score.Components.NativePriority
	bestManual := band[0].score.Components.ManualPriority
	for _, item := range band[1:] {
		if rank := healthGradeRank(item.grade); rank < bestRank {
			bestRank = rank
		}
		if value := item.score.Components.NativePriority; value > bestNative {
			bestNative = value
		}
		if value := item.score.Components.ManualPriority; value > bestManual {
			bestManual = value
		}
	}
	tier := make([]scoredCandidate, 0, len(band))
	for _, item := range band {
		if healthGradeRank(item.grade) != bestRank ||
			item.score.Components.NativePriority != bestNative ||
			item.score.Components.ManualPriority != bestManual {
			continue
		}
		tier = append(tier, item)
	}
	if len(tier) == 0 {
		tier = band
	}
	topQuality := qualityScore(tier[0].score)
	for _, item := range tier[1:] {
		if quality := qualityScore(item.score); quality > topQuality {
			topQuality = quality
		}
	}
	cohort := make([]scoredCandidate, 0, len(tier))
	for _, item := range tier {
		if topQuality-qualityScore(item.score) <= tune.CostFirstBandQualityGap {
			cohort = append(cohort, item)
		}
	}
	if len(cohort) == 0 {
		cohort = tier
	}
	if len(cohort) == 1 {
		// A single account has no spreading decision to make. When RequestID is
		// absent but SessionKey is present, distributionKey still gives us the
		// stable session-level bucket needed to spread across equivalent accounts.
		selected := cohort[0]
		for _, item := range cohort[1:] {
			if qualityScore(item.score) > qualityScore(selected.score) {
				selected = item
			}
		}
		return selected
	}
	sort.SliceStable(cohort, func(i, j int) bool {
		return cohort[i].candidate.AccountID < cohort[j].candidate.AccountID
	})
	return cohort[int(hashBucket(distributionKey(req)+"|cost-first-band")%uint32(len(cohort)))]
}

// withinCostFirstCheapestBand reports whether cost belongs to the narrow
// cheapest tier used by cost-first tie-breaks. Unknown/invalid prices (the 999
// sentinel) never join the tier, so a missing cost cannot accidentally beat a
// real price.
func withinCostFirstCheapestBand(tune DispatchTuning, cost, cheapest float64) bool {
	if cost >= 999 || cheapest >= 999 || cost <= 0 || cheapest <= 0 {
		// Unknown prices are never "cheap". Two unknown prices still match so the
		// tie-breaks below keep working when a group has no cost data at all.
		return cost == cheapest
	}
	if cost <= cheapest {
		return true
	}
	// Deliberately a pure relative band. The generic sameCost helper is looser
	// here than it looks: at a 0.04 CNY price its 0.005 absolute tolerance is a
	// 12.5% premium, which would let a visibly more expensive account share the
	// cheapest tier.
	return math.Abs(cost-cheapest)/cheapest <= tune.CostFirstBandRelativeTolerance
}

func applyCostFirstOAuthPreference(req SelectRequest, scored []scoredCandidate) []scoredCandidate {
	mode := req.Policy.OAuthPreference
	oauth := healthyOAuthCandidates(scored)
	if len(oauth) == 0 {
		return scored
	}
	if oauthPreference(mode) == OAuthPreferencePreferHealthy {
		best := scored[0]
		for _, item := range scored[1:] {
			if qualityScore(item.score) > qualityScore(best.score) {
				best = item
			}
		}
		if bounded := preferredOAuthCandidates(req, scored, best); len(bounded) > 0 {
			return bounded
		}
		return scored
	}
	if oauthPreference(mode) != OAuthPreferenceHealthyTiebreak {
		return scored
	}

	cheapest := candidateCost(scored[0].candidate)
	for _, item := range scored[1:] {
		if cost := candidateCost(item.candidate); cost < cheapest {
			cheapest = cost
		}
	}
	for _, item := range oauth {
		if sameCost(candidateCost(item.candidate), cheapest) {
			out := make([]scoredCandidate, 0, len(oauth))
			for _, candidate := range oauth {
				if sameCost(candidateCost(candidate.candidate), cheapest) {
					out = append(out, candidate)
				}
			}
			return out
		}
	}
	return scored
}

func applyCostFirstOAuthTieBreakPreference(mode OAuthPreferenceMode, scored []scoredCandidate) []scoredCandidate {
	if oauthPreference(mode) == OAuthPreferenceOff {
		return scored
	}
	oauth := healthyOAuthCandidates(scored)
	if len(oauth) == 0 {
		return scored
	}

	cheapest := cheapestCandidateCost(scored)
	preferred := make([]scoredCandidate, 0, len(oauth))
	for _, candidate := range oauth {
		if candidateCost(candidate.candidate) == cheapest {
			preferred = append(preferred, candidate)
		}
	}
	if len(preferred) > 0 {
		return preferred
	}
	return scored
}

func healthyOAuthCandidates(scored []scoredCandidate) []scoredCandidate {
	out := make([]scoredCandidate, 0, len(scored))
	for _, item := range scored {
		if item.grade == CandidateHealthHealthy && isOAuthAccountType(item.candidate.AccountType) {
			out = append(out, item)
		}
	}
	return out
}

func isOAuthAccountType(accountType string) bool {
	switch strings.ToLower(strings.TrimSpace(accountType)) {
	case "oauth", "setup-token":
		return true
	default:
		return false
	}
}

func preferredOAuthCandidates(req SelectRequest, scored []scoredCandidate, top scoredCandidate) []scoredCandidate {
	tune := req.tuning()
	bestQuality := qualityScore(top.score)
	qualityBounded := make([]scoredCandidate, 0, len(scored))
	for _, item := range scored {
		if bestQuality-qualityScore(item.score) <= tune.OAuthPreferenceQualityGap {
			qualityBounded = append(qualityBounded, item)
		}
	}
	if len(qualityBounded) == 0 {
		return nil
	}

	cheapest := cheapestCandidateCost(qualityBounded)
	out := make([]scoredCandidate, 0, len(qualityBounded))
	for _, item := range healthyOAuthCandidates(qualityBounded) {
		if costWithinPreferenceBudget(tune, candidateCost(item.candidate), cheapest) {
			out = append(out, item)
		}
	}
	return out
}

func oauthPreference(mode OAuthPreferenceMode) OAuthPreferenceMode {
	switch mode {
	case OAuthPreferenceOff, OAuthPreferenceHealthyTiebreak:
		return mode
	default:
		return OAuthPreferencePreferHealthy
	}
}

func filterByGrades(scored []scoredCandidate, grades ...CandidateHealthGrade) []scoredCandidate {
	allowed := map[CandidateHealthGrade]bool{}
	for _, grade := range grades {
		allowed[grade] = true
	}
	out := make([]scoredCandidate, 0, len(scored))
	for _, item := range scored {
		if allowed[item.grade] {
			out = append(out, item)
		}
	}
	return out
}

func sortScoredByTotal(scored []scoredCandidate) {
	sort.SliceStable(scored, func(i, j int) bool {
		return scored[i].score.Total > scored[j].score.Total
	})
}

func sortByQuality(scored []scoredCandidate) {
	sort.SliceStable(scored, func(i, j int) bool {
		return qualityScore(scored[i].score) > qualityScore(scored[j].score)
	})
}

func sortByFallbackQuality(scored []scoredCandidate) {
	sort.SliceStable(scored, func(i, j int) bool {
		return fallbackQualityScore(scored[i]) > fallbackQualityScore(scored[j])
	})
}

func sortByCostThenStickyThenQuality(req SelectRequest, scored []scoredCandidate) {
	cheapest := cheapestCandidateCost(scored)
	sort.SliceStable(scored, func(i, j int) bool {
		costI := candidateCost(scored[i].candidate)
		costJ := candidateCost(scored[j].candidate)
		inCheapestBandI := sameCost(costI, cheapest)
		inCheapestBandJ := sameCost(costJ, cheapest)
		if inCheapestBandI != inCheapestBandJ {
			return inCheapestBandI
		}
		if !inCheapestBandI && costI != costJ {
			return costI < costJ
		}
		if hasStickyAffinity(scored[i]) != hasStickyAffinity(scored[j]) {
			return hasStickyAffinity(scored[i])
		}
		return qualityScore(scored[i].score) > qualityScore(scored[j].score)
	})
}

// sortByCostThenStickyThenFallbackQuality 是 stable_first 降级兜底的排序口径：
// 成本是第一排序键，档内再用粘滞与兜底质量决胜。
//
// 注意这条规则与"稳定优先"的字面语义有张力（策略文案是"成本仅作次要因素"）。
// 之所以保持成本优先：`fallbackQualityCohort` 已经先用 DegradedFallbackQualityGap
// 把候选收口到"质量基本等价"的一档，档内再按质量排序只是在拿噪声当差异
// （gap=20 对应的 p90 差异只有约 400ms）。想让兜底更偏质量，正确做法是调小
// 该分组的 DispatchTuning.DegradedFallbackQualityGap（越小越只挑当前最不差的），
// 而不是把成本从排序键里去掉——那会让"多花几倍钱换几百毫秒"成立。
func sortByCostThenStickyThenFallbackQuality(req SelectRequest, scored []scoredCandidate) {
	cheapest := cheapestCandidateCost(scored)
	sort.SliceStable(scored, func(i, j int) bool {
		costI := candidateCost(scored[i].candidate)
		costJ := candidateCost(scored[j].candidate)
		inCheapestBandI := sameCost(costI, cheapest)
		inCheapestBandJ := sameCost(costJ, cheapest)
		if inCheapestBandI != inCheapestBandJ {
			return inCheapestBandI
		}
		if !inCheapestBandI && costI != costJ {
			return costI < costJ
		}
		if hasStickyAffinity(scored[i]) != hasStickyAffinity(scored[j]) {
			return hasStickyAffinity(scored[i])
		}
		return fallbackQualityScore(scored[i]) > fallbackQualityScore(scored[j])
	})
}

func qualityScore(score ScoreBreakdown) float64 {
	return score.Total - score.Components.CostPenalty - score.Components.CacheAffinity - score.Components.SwitchingPenalty - score.Components.OAuthBonus
}

func fallbackQualityScore(item scoredCandidate) float64 {
	// Fallback is the emergency path for candidates that are already degraded.
	// Manual priority and cost are intentionally excluded here: neither says
	// whether an account can actually serve the next request. Keep only runtime
	// health signals so a high-priority but failing account cannot monopolize the
	// degraded cohort.
	components := item.score.Components
	score := components.Stability + components.Latency + components.InflightPenalty + components.HealthPenalty
	if item.candidate.TTFTP90MS != nil {
		score -= float64(*item.candidate.TTFTP90MS) / 20
	}
	score -= float64(item.candidate.Metrics5m.SevereSlowSuccesses) * 120
	score -= float64(item.candidate.ConsecutiveFailures) * 120
	return score
}

func candidateCost(candidate ChannelCandidate) float64 {
	if candidate.purchaseRatio > 0 {
		return candidate.purchaseRatio
	}
	if candidate.CostCNYPerOfficialUSD == nil || *candidate.CostCNYPerOfficialUSD <= 0 {
		return 999
	}
	return *candidate.CostCNYPerOfficialUSD
}

func sameCost(left, right float64) bool {
	diff := math.Abs(left - right)
	if diff > costEqualityAbsoluteTolerance {
		return false
	}
	baseline := left
	if right < baseline {
		baseline = right
	}
	if baseline <= 0 {
		return diff == 0
	}
	return diff/baseline <= costEqualityRelativeTolerance
}

func isSticky(req SelectRequest, candidate ChannelCandidate) bool {
	return req.SessionKey != "" && req.Sticky != nil && req.Sticky.AccountID == candidate.AccountID
}

func stickyCandidate(req SelectRequest, scored []scoredCandidate) *scoredCandidate {
	if req.SessionKey == "" || req.Sticky == nil {
		return nil
	}
	for i := range scored {
		if scored[i].candidate.AccountID == req.Sticky.AccountID && scored[i].score.Components.CacheAffinity > 0 {
			return &scored[i]
		}
	}
	return nil
}

func hasStickyAffinity(candidate scoredCandidate) bool {
	return candidate.score.Components.CacheAffinity > 0
}

func reasonForSticky(req SelectRequest, selected scoredCandidate) Reason {
	if isSticky(req, selected.candidate) && selected.score.Components.CacheAffinity > 0 {
		return ReasonSticky
	}
	return ReasonHighestScore
}

func healthGradeRank(grade CandidateHealthGrade) int {
	switch grade {
	case CandidateHealthHealthy:
		return 0
	case CandidateHealthDegraded:
		return 1
	default:
		return 2
	}
}

func dispatchStrategy(strategy DispatchStrategy) DispatchStrategy {
	switch strategy {
	case DispatchStrategyCostFirst:
		return DispatchStrategyCostFirst
	case DispatchStrategyBalanced:
		return DispatchStrategyBalanced
	default:
		return DispatchStrategyStableFirst
	}
}

func GradeCandidateHealth(req SelectRequest, candidate ChannelCandidate) CandidateHealthGrade {
	realRequestRecovery := hasRecentRealRequestSuccess(candidate)
	// The dispatch overlay is updated synchronously when a request fails. Once
	// an account fails repeatedly, quarantine it until a successful request or
	// recovery probe clears the overlay. This closes the window where stale
	// snapshots could select the same dead account over and over. A single
	// failure only degrades: one upstream blip must not bench an otherwise
	// healthy cheap account, which is what turned a handful of transient errors
	// into visible account churn.
	if candidate.DispatchFailureStreak >= dispatchQuarantineFailureStreak && !candidate.ProbeRecoveryReady {
		return CandidateHealthUnhealthy
	}
	// A transient error can be degraded only while there is evidence that the
	// account still serves requests. If the current real-request window contains
	// failures but no successes, and no recovery probe has succeeded, the
	// account is effectively unavailable and must stay out of normal dispatch.
	if !candidate.ProbeRecoveryReady && hasRecentFailuresWithoutSuccess(candidate) {
		return CandidateHealthUnhealthy
	}
	// A probe-only suspect has no real-request evidence that it can serve
	// traffic. Keep it out of normal dispatch until a probe succeeds; otherwise
	// an all-red probe timeline can still be mistaken for a usable degraded
	// account when the group is otherwise quiet.
	if !candidate.ProbeRecoveryReady &&
		candidate.HealthStatus == HealthSuspect &&
		candidate.ConsecutiveFailures > 0 &&
		!hasRecentRealRequestSamples(candidate) {
		return CandidateHealthUnhealthy
	}
	// Transient upstream failures are not proof that an account is unusable.
	// They should enter the degraded tier immediately so a healthy account wins
	// when one exists, while the degraded tier remains available as a fallback
	// instead of waiting for the next probe cycle.
	recoverableFailure := isRecoverableSuspect(candidate.LastErrorType)
	// A successful probe is explicit evidence that a previously failing account
	// can be tried again. Keep the historical failure window as a degraded
	// signal, but do not leave the account unhealthy until every old sample ages
	// out; that would make recovery take an entire 5/30-minute window.
	if candidate.ConsecutiveFailures >= 3 && !candidate.ProbeRecoveryReady && !recoverableFailure {
		return CandidateHealthUnhealthy
	}
	// A recoverable error type only describes how an account may recover; it
	// must not override a sustained failure rate. Once 40% of a live window is
	// failing, keep the account out of normal dispatch until a fresh probe proves
	// that it is usable again.
	highFailureRate := windowFailureRate(candidate.Metrics5m) >= 0.4 || windowFailureRate(candidate.Metrics30m) >= 0.4
	if highFailureRate && !candidate.ProbeRecoveryReady && (!recoverableFailure || sustainedHighFailureRate(candidate)) {
		return CandidateHealthUnhealthy
	}
	if materialRecentIncident(candidate) && !candidate.ProbeRecoveryReady {
		return CandidateHealthUnhealthy
	}
	// A suspect status is a monitoring signal, not automatically a hard
	// dispatch block. Rate-limit/overload suspects can be tried immediately as
	// degraded candidates; transient network failures follow the same path.
	// Authentication and quota failures remain unhealthy until a successful probe
	// or a successful real request proves that the account has recovered. Real
	// traffic is valid recovery evidence even when the background probe worker is
	// disabled, which prevents an account from being quarantined forever.
	suspectDegraded := candidate.HealthStatus == HealthSuspect &&
		(isRecoverableSuspect(candidate.LastErrorType) || candidate.ProbeRecoveryReady || realRequestRecovery)
	if candidate.HealthStatus == HealthSuspect && !suspectDegraded {
		return CandidateHealthUnhealthy
	}
	// Probe failures without an error classification can leave the base health
	// status as healthy. Once the probe has failed repeatedly and there is still
	// no real-request evidence, treat the account as unavailable instead of
	// letting balanced/cost-first routing repeatedly hit a dead upstream.
	if !candidate.ProbeRecoveryReady && !hasRecentRealRequestSamples(candidate) && candidate.ConsecutiveFailures >= 3 {
		return CandidateHealthUnhealthy
	}
	// No real request sample means the account is idle/unobserved, not proven
	// healthy. Keep it dispatchable as a fallback, but let accounts with real
	// successful traffic win the healthy tier first.
	if !hasRecentRealRequestSamples(candidate) {
		return CandidateHealthDegraded
	}
	if candidate.Metrics5m.SevereSlowSuccesses > 1 || candidate.Metrics30m.SevereSlowSuccesses > 2 ||
		windowSlowRate(candidate.Metrics5m) > 0.2 || windowSlowRate(candidate.Metrics30m) > 0.4 || candidate.ConsecutiveSlow >= 2 {
		return CandidateHealthDegraded
	}
	// The dashboard's 1.5x marker is useful for display, but dispatch needs an
	// earlier signal. At 1.25x the configured target, stop treating the account
	// as healthy so a cheaper but visibly slow channel cannot stay in normal
	// cost-first rotation.
	if candidateP90Exceeds(req, candidate, 1.25) {
		return CandidateHealthDegraded
	}
	// 2026-11-30：5m 失败率加最小样本量保护。低流量分组（实测组13 ≈4.5 次/5min、
	// 组22 ≈7 次/5min）里，5 分钟窗口只有几个请求，1 次上游抖动就能算出 20%+ 的失败率
	// 被判降级；窗口一滚过去又恢复，于是账号在看板上"一会有一会没有"。阈值仍是 5%，
	// 只是要求该窗口至少有 8 个请求才据此降级；流量足够的账号行为不变。
	if (candidate.Metrics5m.Requests >= 8 && windowFailureRate(candidate.Metrics5m) > 0.05) ||
		windowFailureRate(candidate.Metrics30m) > 0.2 {
		return CandidateHealthDegraded
	}
	if suspectDegraded {
		return CandidateHealthDegraded
	}
	return CandidateHealthHealthy
}

func isRecoverableSuspect(errorType ErrorType) bool {
	switch errorType {
	case ErrRateLimited, ErrOverloaded, ErrConcurrencyLimited, ErrTimeout, ErrNetworkError, ErrServerError:
		return true
	default:
		return false
	}
}

func hasRecentFailuresWithoutSuccess(candidate ChannelCandidate) bool {
	metrics := []WindowMetrics{candidate.Metrics5m, candidate.Metrics30m, candidate.Metrics1h}
	hasFailure := false
	hasSuccess := false
	for _, metric := range metrics {
		if metric.Requests <= 0 {
			continue
		}
		hasFailure = hasFailure || metric.Failures > 0
		hasSuccess = hasSuccess || metric.Successes > 0
	}
	return hasFailure && !hasSuccess
}

func hasRecentRealRequestSuccess(candidate ChannelCandidate) bool {
	for _, metric := range []WindowMetrics{candidate.Metrics5m, candidate.Metrics30m, candidate.Metrics1h} {
		if metric.Requests > 0 && metric.Successes > 0 {
			return true
		}
	}
	// The 24h aggregate cannot prove that a success happened after the current
	// suspect signal. Require a windowed real-request sample instead of treating
	// old historical success as recovery evidence.
	return false
}

func hasRealRequestSamples(candidate ChannelCandidate) bool {
	return candidate.Requests24h > 0 ||
		candidate.Metrics24h.Requests > 0 ||
		candidate.Metrics5m.Requests > 0 ||
		candidate.Metrics30m.Requests > 0 ||
		candidate.Metrics1h.Requests > 0
}

func hasRecentRealRequestSamples(candidate ChannelCandidate) bool {
	if candidate.Metrics5m.Requests > 0 || candidate.Metrics30m.Requests > 0 || candidate.Metrics1h.Requests > 0 {
		return true
	}
	if candidate.Requests24h <= 0 {
		return false
	}
	// Older snapshots may only expose the 24h real-request aggregate. Treat
	// that aggregate as recent when no age is available for compatibility; once
	// an explicit last-success age exists, enforce the one-hour boundary.
	if candidate.SuccessRate24h <= 0 {
		return false
	}
	return candidate.LastSuccessAgeMS == nil || *candidate.LastSuccessAgeMS <= int64(60*60*1000)
}

func candidateP90Exceeds(req SelectRequest, candidate ChannelCandidate, multiplier float64) bool {
	if req.MaxAcceptableTTFTMS <= 0 || candidate.TTFTP90MS == nil || *candidate.TTFTP90MS <= 0 {
		return false
	}
	return float64(*candidate.TTFTP90MS) > float64(req.MaxAcceptableTTFTMS)*multiplier
}

func windowFailureRate(metric WindowMetrics) float64 {
	if metric.Requests <= 0 {
		return 0
	}
	return float64(metric.Failures) / float64(metric.Requests)
}

func sustainedHighFailureRate(candidate ChannelCandidate) bool {
	// Require a meaningful sample before hard-quarantining recoverable errors.
	// Small retry bursts remain available as degraded fallback, while the
	// high-volume failure pattern seen in production is removed from normal
	// dispatch until a recovery probe succeeds.
	return (candidate.Metrics5m.Requests >= 20 && windowFailureRate(candidate.Metrics5m) >= 0.4) ||
		(candidate.Metrics30m.Requests >= 50 && windowFailureRate(candidate.Metrics30m) >= 0.4)
}

func materialRecentIncident(candidate ChannelCandidate) bool {
	return (windowFailureRate(candidate.Metrics5m) > 0.2 &&
		(windowSlowRate(candidate.Metrics5m) >= 0.2 || candidate.Metrics5m.SevereSlowSuccesses >= 1)) ||
		(windowFailureRate(candidate.Metrics30m) > 0.2 &&
			(windowSlowRate(candidate.Metrics30m) >= 0.3 || candidate.Metrics30m.SevereSlowSuccesses >= 3))
}

func windowSlowRate(metric WindowMetrics) float64 {
	if metric.Successes <= 0 {
		return 0
	}
	return float64(metric.DegradedSuccesses) / float64(metric.Successes)
}

func filterHardEligibleCandidates(req SelectRequest, details *SelectDetails) []ChannelCandidate {
	out := make([]ChannelCandidate, 0, len(req.Candidates))
	for _, candidate := range req.Candidates {
		if candidate.Platform != req.Platform {
			skip(details, "platform_mismatch")
			continue
		}
		if !containsString(candidate.GroupIDs, req.GroupID) {
			skip(details, "group_mismatch")
			continue
		}
		if !supportsModel(candidate.ModelPatterns, req.Model) {
			skip(details, "model_unsupported")
			continue
		}
		if !candidate.Enabled || candidate.HealthStatus == HealthDisabled {
			skip(details, "disabled")
			continue
		}
		if !ClientTypeMatches(req.ClientType, candidate.ClientType) {
			exclude(details, candidate.AccountID, "client_type_mismatch")
			continue
		}
		out = append(out, candidate)
	}
	return out
}

// ClientTypeMatches 判定"本次请求的客户端类型"能不能落到"账号的客户端类型标签"上。
//
// 规则（完整语义矩阵见 core.ClientTypeAny 的注释）：
//   - 请求未声明类型（ClientTypeAny）→ 一律通过。这是滚动升级的兼容口：旧网关
//     不发送该字段时，调度行为必须与引入本特性之前完全一致；
//   - 账号未打标签（ClientTypeAny，既有账号的默认值）→ 一律通过，不会误伤；
//   - 否则要求两者完全相等（claude_code 对 claude_code、normal 对 normal）。
//
// 未知取值按"不相等"处理：宁可把一个配置有误的账号排除掉（看板上会显示
// client_type_mismatch，便于发现），也不要让它去接注定被上游拒绝的请求。
func ClientTypeMatches(requestType, accountType string) bool {
	if requestType == ClientTypeAny || accountType == ClientTypeAny {
		return true
	}
	return requestType == accountType
}

// RequiresRealRequestProof 判定"只有探测证据、真实请求证据全红"的账号。
//
// 背景：探测成功只是"可以再试一次"的资格，不是真实可用性的证明。GradeCandidateHealth
// 的硬门槛都带 `!ProbeRecoveryReady`，所以探测一旦成功，这类账号会直接回到正常池并
// 拿到全量流量，于是"真实请求连续失败 → 隔离 → 探测通过 → 全量回归 → 再次连续失败"
// 可以无限循环；用户侧看到的就是"隔一会就失败一个"，并且每次失败都伴随一次切号。
//
// 这类账号现在的定位是**低频金丝雀**而不是排除：它不进正常评分池，但按约 1/32 的
// 真实请求放行（见 selectQuarantinedCanary），并且在兜底池里保留一个位置——整组都
// 不可用时它照样能服务请求。一次真实成功就会把它放回正常池，因为窗口里出现成功样本
// 后本函数即为 false。低频是有界通道，不是一刀切的排除。
func RequiresRealRequestProof(candidate ChannelCandidate) bool {
	if !candidate.ProbeRecoveryReady {
		// 没有探测恢复的账号走的是"等待探测恢复"那条路，不在金丝雀候选集里。
		return false
	}
	// hasRecentFailuresWithoutSuccess 要求真实请求窗口（5m/30m/1h）里确实有失败、
	// 且没有任何一次成功——这正是"唯一支持它回归的证据是探测"的定义。它会随着一次
	// 真实成功立即失效，所以观察期不会被无限拉长。
	return hasRecentFailuresWithoutSuccess(candidate)
}

func filterCandidates(req SelectRequest, candidates []ChannelCandidate, details *SelectDetails) ([]ChannelCandidate, []ChannelCandidate) {
	out := make([]ChannelCandidate, 0, len(candidates))
	// Keep a second tier for accounts that are hard-eligible and have capacity,
	// but are currently below the normal health gate. If every healthy/degraded
	// candidate is unavailable, the scoring policy will choose the least-bad
	// account from this tier instead of returning an avoidable no-channel error.
	lastResort := make([]ChannelCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if _, excluded := req.ExcludedAccountIDs[candidate.AccountID]; excluded {
			exclude(details, candidate.AccountID, "caller_excluded")
			continue
		}
		// 已经在本请求里试过、但没抢到 lease 的账号：它们不是调用方排除的，
		// 只是这一次已经用过了，单独计数以免污染 caller_excluded 的诊断。
		if _, excluded := req.LeaseExcludedAccountIDs[candidate.AccountID]; excluded {
			exclude(details, candidate.AccountID, "lease_unavailable")
			continue
		}
		if candidate.Inflight >= EffectiveConcurrency(candidate.MaxConcurrency) {
			exclude(details, candidate.AccountID, "concurrency_full")
			continue
		}
		if candidate.HealthStatus == HealthProbing {
			// 探测中的账号还没有任何可信证据，正常池不收；但它仍然硬条件合格、
			// 且有容量，所以进兜底层。旧行为是在两个层级里都被丢弃，一旦整组
			// 都在探测就直接 no_channel。
			exclude(details, candidate.AccountID, "probing")
			lastResort = append(lastResort, candidate)
			continue
		}
		// A successful recovery probe makes an account eligible for the degraded
		// trial tier through GradeCandidateHealth. Without that evidence, retain
		// the candidate only in the emergency tier so it can be selected when no
		// healthier account has capacity.
		if GradeCandidateHealth(req, candidate) == CandidateHealthUnhealthy {
			exclude(details, candidate.AccountID, "awaiting_probe_recovery")
			lastResort = append(lastResort, candidate)
			continue
		}
		// 探测恢复但真实请求证据全红：只给低频金丝雀流量，用一次真实成功换回正常池。
		// 单账号分组 / 整组都没有正常候选时它仍在兜底池里，所以这不是"降级就不选"。
		if RequiresRealRequestProof(candidate) {
			exclude(details, candidate.AccountID, "awaiting_real_request_proof")
			lastResort = append(lastResort, candidate)
			continue
		}
		out = append(out, candidate)
	}
	return out, lastResort
}

// filterForcedLastResortCandidates 挑出"固定账号严格回退"还能用的候选。
//
// 宽松健康门槛是这个路径存在的理由：调用方显式把某个账号钉死并要求 reject 时，
// 即使它当前健康判定不佳，也允许最后试一次。但"调用方排除"和"本次请求已经试过"
// 不是健康判断，而是调用方对这个请求的明确指令，任何路径都不得覆盖：
//
//   - 调用方传入 excluded_account_ids（例如这个请求已经在它上面失败过）；
//   - 服务端的重试守卫把它记成本次请求已选过（LeaseExcludedAccountIDs）。
//
// 旧实现无视这两类排除，于是"固定账号 + reject"的请求在失败重试时会被反复发回
// 同一个账号，把整段重试预算都烧在它身上。正确结果是明确告诉调用方
// forced_account_unavailable，由 reject 语义决定拒绝这次请求。
func filterForcedLastResortCandidates(req SelectRequest, candidates []ChannelCandidate) []ChannelCandidate {
	out := make([]ChannelCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if _, excluded := req.ExcludedAccountIDs[candidate.AccountID]; excluded {
			continue
		}
		if _, excluded := req.LeaseExcludedAccountIDs[candidate.AccountID]; excluded {
			continue
		}
		// A last resort may relax health and recovery gates, but it must still
		// obtain a real lease, so capacity always applies as well.
		if candidate.Inflight >= EffectiveConcurrency(candidate.MaxConcurrency) {
			continue
		}
		out = append(out, candidate)
	}
	return out
}

// scoreFallbackCandidate 用与正常池一致的口径给"兜底池"里的账号评分，并把
// 结果写进 details：分数进 Scores、评级进 HealthGrades，同时把它从
// "未参与评分"（ExcludedAccounts）里撤下。
//
// 兜底路径（selectLastResort）和金丝雀路径（selectQuarantinedCanary 命中后）
// 必须共用这一段逻辑，否则看板会出现两类自相矛盾的解释：同一个账号既"被选中"
// 又"未参与评分"，或者"已选中、但候选分数列表里找不到它"。nowMS 由调用方传入
// 并在一次选择内共享，保证同一次决策里所有候选用的是同一个时间基准。
func scoreFallbackCandidate(req SelectRequest, candidate ChannelCandidate, costReference *float64, nowMS int64, details *SelectDetails) ScoreBreakdown {
	score := ScoreChannel(req, candidate, nowMS)
	applyRelativeCostPenalty(&score, candidate.CostCNYPerOfficialUSD, costReference)
	applyStickyCostGate(&score, req, candidate, costReference)
	details.Scores = append(details.Scores, score)
	details.HealthGrades[candidate.AccountID] = GradeCandidateHealth(req, candidate)
	// 这些账号刚才是以"没进正常池"的原因被记进排除表的；现在它们确实参与了
	// 评分，就必须从排除表里撤掉，否则看板会同时显示"被排除"和分数。
	delete(details.ExcludedAccounts, candidate.AccountID)
	return score
}

func selectLastResort(req SelectRequest, candidates []ChannelCandidate, costReference *float64, details *SelectDetails) ChannelCandidate {
	nowMS := NowMS()
	// 兜底池的评分口径必须和正常池一致：这里同样把绝对价格扣分换成"相对本组
	// 最便宜候选"的扣分，否则看板上兜底选择的分数和正常选择不可比，兜底排序
	// 也会退化成"不贵就行"。基准由调用方传入（分组级价格阶梯，不是这一刻的
	// 可用池），保证同一分组里正常选择、兜底和金丝雀的分数可以横向比较。
	scored := make(map[string]ScoreBreakdown, len(candidates))
	for _, candidate := range candidates {
		scored[candidate.AccountID] = scoreFallbackCandidate(req, candidate, costReference, nowMS, details)
	}
	sort.SliceStable(details.Scores, func(i, j int) bool {
		return details.Scores[i].Total > details.Scores[j].Total
	})
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		leftGrade := details.HealthGrades[left.AccountID]
		rightGrade := details.HealthGrades[right.AccountID]
		if leftRank, rightRank := lastResortHealthRank(leftGrade), lastResortHealthRank(rightGrade); leftRank != rightRank {
			return leftRank < rightRank
		}
		if left.ProbeRecoveryReady != right.ProbeRecoveryReady {
			return left.ProbeRecoveryReady
		}
		if cmp := compareLastSuccessAge(left.LastSuccessAgeMS, right.LastSuccessAgeMS); cmp != 0 {
			return cmp < 0
		}
		if leftRate, rightRate := windowFailureRate(left.Metrics5m), windowFailureRate(right.Metrics5m); leftRate != rightRate {
			return leftRate < rightRate
		}
		if leftRate, rightRate := windowFailureRate(left.Metrics30m), windowFailureRate(right.Metrics30m); leftRate != rightRate {
			return leftRate < rightRate
		}
		if left.ConsecutiveFailures != right.ConsecutiveFailures {
			return left.ConsecutiveFailures < right.ConsecutiveFailures
		}
		if leftLatency, rightLatency := candidateFallbackLatency(left), candidateFallbackLatency(right); leftLatency != rightLatency {
			return leftLatency < rightLatency
		}
		return scored[left.AccountID].Total > scored[right.AccountID].Total
	})
	return candidates[0]
}

func lastResortHealthRank(grade CandidateHealthGrade) int {
	switch grade {
	case CandidateHealthHealthy:
		return 0
	case CandidateHealthDegraded:
		return 1
	default:
		return 2
	}
}

func compareLastSuccessAge(left, right *int64) int {
	if left == nil && right == nil {
		return 0
	}
	if left == nil {
		return 1
	}
	if right == nil {
		return -1
	}
	if *left < *right {
		return -1
	}
	if *left > *right {
		return 1
	}
	return 0
}

func candidateFallbackLatency(candidate ChannelCandidate) int {
	if candidate.TTFTP90MS != nil && *candidate.TTFTP90MS > 0 {
		return *candidate.TTFTP90MS
	}
	if candidate.TTFTP50MS != nil && *candidate.TTFTP50MS > 0 {
		return *candidate.TTFTP50MS
	}
	return int(^uint(0) >> 1)
}

// exclude 同时记录"这个账号为什么没进评分"的聚合计数和逐账号原因。两个都要：
// 计数用于看板顶部的汇总，逐账号映射用于回答"那个最便宜的账号为什么没被选中"。
func exclude(details *SelectDetails, accountID, reason string) {
	skip(details, reason)
	if details.ExcludedAccounts == nil {
		details.ExcludedAccounts = map[string]string{}
	}
	// 同一个账号只会命中第一条命中的排除规则（下面的过滤都是 continue），所以
	// 这里不做覆盖保护；保持首次写入即可。
	if _, exists := details.ExcludedAccounts[accountID]; !exists {
		details.ExcludedAccounts[accountID] = reason
	}
}

func skip(details *SelectDetails, reason string) {
	details.SkippedByReason[reason]++
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func supportsModel(patterns []string, model string) bool {
	model = strings.TrimSpace(model)
	if model == "" || len(patterns) == 0 {
		return true
	}
	for _, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		if pattern == model {
			return true
		}
		if strings.HasSuffix(pattern, "*") && strings.HasPrefix(model, strings.TrimSuffix(pattern, "*")) {
			return true
		}
	}
	return false
}
