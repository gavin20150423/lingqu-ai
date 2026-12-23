package httpapi

import (
	"context"
	stdlog "log"
	"sort"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

type decisionLog struct {
	mu                  sync.Mutex
	pending             map[[2]string]chan struct{}
	writes              sync.WaitGroup
	limit               int
	retention           time.Duration
	items               []DashboardDecisionDTO
	lastSelectedByGroup map[string]decisionAccountSnapshot
	store               DecisionStore
	// persistFailures / restoreFailure 是决策日志自身的健康度。落库是尽力而为的
	// 后台写入，失败不改变调度行为，但必须留下信号：旧实现里 `_ =` 静默吞掉错误，
	// 运维看到的"最近决策"其实只有内存里那一份，却没有任何迹象。
	persistFailures      uint64
	lastPersistFailure   string
	lastPersistFailureAt time.Time
	restoreFailure       string
	restoreFailureAt     time.Time
}

const (
	// defaultDecisionLogLimit 是内存里保留的调度决策条数。旧值是 80，只够看
	// 几分钟的切换记录，用户排查"为什么一直在切号"时看不到上下文。2000 条在
	// 常见分组规模下大约几 MB，既能覆盖足够长的时间窗，又不会让内存失控。
	// 更长的历史仍然由 DecisionStore（数据库）承载。
	defaultDecisionLogLimit = 2000
	// lastSelectedStaleAfter 是"某分组最近一次选中的账号"这个看板标记的保鲜期。
	// 该标记只用于在渠道卡片上显示"调度中"，如果长期不清，停用或很久没被选中的
	// 账号会一直挂着这个徽标，看起来像"一直在选它"。
	lastSelectedStaleAfter = 10 * time.Minute
)

func newDecisionLog(limit int, stores ...DecisionStore) *decisionLog {
	if limit <= 0 {
		limit = defaultDecisionLogLimit
	}
	var store DecisionStore
	if len(stores) > 0 {
		store = stores[0]
	}
	log := &decisionLog{
		limit:               limit,
		retention:           24 * time.Hour,
		items:               []DashboardDecisionDTO{},
		lastSelectedByGroup: map[string]decisionAccountSnapshot{},
		store:               store,
	}
	if store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if items, err := store.LoadDispatchDecisions(ctx, time.Now().Add(-24*time.Hour), log.limit); err != nil {
			log.noteRestoreFailure(err)
		} else {
			log.restore(items)
		}
	}
	return log
}

type decisionAccountSnapshot struct {
	AccountID string
	Name      string
	Cost      *float64
	Score     *float64
	// UpdatedAt 是这条"最近选中"记录写入的时间，用来判断徽标是否已经过期。
	UpdatedAt time.Time
}

func (l *decisionLog) record(req selectRequest, groupID string, groupName string, result core.SelectResult, candidates []core.ChannelCandidate, skipped map[string]int, retryPolicy dispatchRetryPolicy, selectionLatencyMS int64) {
	if l == nil {
		return
	}
	now := time.Now()
	selected := accountSnapshot(result.AccountID, candidates, result.Details.Scores)
	item := DashboardDecisionDTO{
		RequestID:             req.RequestID,
		GroupID:               groupID,
		GroupName:             groupName,
		Platform:              req.Platform,
		Model:                 req.Model,
		Decision:              result.Decision,
		Reason:                result.Reason,
		ReasonText:            reasonText(result.Reason),
		SelectedAccountID:     result.AccountID,
		SelectedAccountName:   selected.Name,
		SelectedCostCNYPerUSD: cloneFloat(selected.Cost),
		SelectedScore:         cloneFloat(selected.Score),
		SelectionLatencyMS:    selectionLatencyMS,
		RetryAttempt:          retryPolicy.Attempt,
		Scores:                decisionScores(result.Details.Scores, candidates),
		ExcludedAccounts:      decisionExcludedAccounts(result.Details.ExcludedAccounts, candidates),
		SkippedByReason:       cloneSkipped(skipped),
		CreatedAt:             now.Format(time.RFC3339Nano),
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if result.Decision == core.DecisionSelected {
		for _, prior := range l.items {
			if prior.RequestID != req.RequestID || prior.Decision != core.DecisionSelected {
				continue
			}
			item.RequestSwitchCount = prior.RequestSwitchCount
			if prior.SelectedAccountID != "" && prior.SelectedAccountID != result.AccountID {
				item.RequestSwitchCount++
				if prior.Outcome == "failure" && prior.OutcomeReportedAt != "" {
					if reportedAt, err := time.Parse(time.RFC3339Nano, prior.OutcomeReportedAt); err == nil {
						item.FailureToSwitchMS = max(now.Sub(reportedAt).Milliseconds(), 0)
					}
				}
			}
			break
		}
	}
	if previous, ok := l.lastSelectedByGroup[groupID]; ok && result.Decision == core.DecisionSelected {
		item.PreviousAccountID = previous.AccountID
		item.PreviousAccountName = previous.Name
		item.PreviousCostCNYPerUSD = cloneFloat(previous.Cost)
		item.PreviousScore = cloneFloat(previous.Score)
		if item.SelectedCostCNYPerUSD != nil && item.PreviousCostCNYPerUSD != nil {
			delta := *item.SelectedCostCNYPerUSD - *item.PreviousCostCNYPerUSD
			item.CostDeltaCNYPerUSD = &delta
		}
		if previous.AccountID != "" && previous.AccountID != result.AccountID {
			item.ChangeType = "switch"
			item.SwitchLatencyMS = selectionLatencyMS
			for _, prior := range l.items {
				if prior.RequestID != req.RequestID || prior.Decision != core.DecisionSelected || prior.SelectedAccountID == result.AccountID {
					continue
				}
				if priorAt, err := time.Parse(time.RFC3339, prior.CreatedAt); err == nil {
					elapsed := now.Sub(priorAt).Milliseconds()
					if elapsed > item.SwitchLatencyMS {
						item.SwitchLatencyMS = elapsed
					}
				}
				break
			}
		} else {
			item.ChangeType = "same"
		}
	} else if result.Decision == core.DecisionSelected {
		item.ChangeType = "initial"
	}
	if result.Decision == core.DecisionSelected {
		selected.UpdatedAt = now
		l.lastSelectedByGroup[groupID] = selected
	}
	l.items = append([]DashboardDecisionDTO{item}, l.items...)
	l.pruneLocked(now)
	if l.store != nil {
		saved := cloneDecision(item)
		l.persistInOrder(item.RequestID, item.SelectedAccountID, func() { l.persistDecision(saved) })
	}
}

// Called with l.mu held. A fast reply can arrive before its SELECT record has
// reached PostgreSQL. Serialize only writes for that request and account, never
// the dispatch response or writes for unrelated calls.
func (l *decisionLog) persistInOrder(requestID, accountID string, write func()) {
	if l.pending == nil {
		l.pending = make(map[[2]string]chan struct{})
	}
	key := [2]string{requestID, accountID}
	prior := l.pending[key]
	done := make(chan struct{})
	l.pending[key] = done
	l.writes.Go(func() {
		if prior != nil {
			<-prior
		}
		write()
		l.mu.Lock()
		if l.pending[key] == done {
			delete(l.pending, key)
		}
		close(done)
		l.mu.Unlock()
	})
}

// parseDecisionTimestamp 解析决策记录的时间戳。落库时写入的是 RFC3339Nano，
// 早期数据与看板恢复回来的可能是秒级 RFC3339，两种都要能读；解析失败时返回
// false，由调用方决定是跳过还是退回当前时间。
func parseDecisionTimestamp(value string) (time.Time, bool) {
	if value == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed, true
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

// recentSelections 汇总"每个账号最近一次被真实选中"的时刻。
//
// 选择账本（dispatchSelectionLedger）记录的是本次进程启动以来的选中历史，重启
// 后会整体丢失：所有账号都退化成"从未被选中"，探索与金丝雀通道会把重启后的第一
// 波流量过度倾斜给无证据账号。决策日志已经从数据库恢复了最近 24 小时的真实选中
// 记录，用它给账本预热，可以让"等了多久"在重启前后保持连续。
func (l *decisionLog) recentSelections() map[string]time.Time {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[string]time.Time)
	for _, item := range l.items {
		if item.Decision != core.DecisionSelected || item.SelectedAccountID == "" {
			continue
		}
		selectedAt, ok := parseDecisionTimestamp(item.CreatedAt)
		if !ok {
			continue
		}
		key := selectionLedgerKey(item.GroupID, item.SelectedAccountID)
		if existing, seen := out[key]; !seen || selectedAt.After(existing) {
			out[key] = selectedAt
		}
	}
	return out
}

func (l *decisionLog) recordOutcome(requestID, accountID, outcome string, latencyMS int) {
	if l == nil || requestID == "" || accountID == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for index := range l.items {
		item := &l.items[index]
		if item.RequestID != requestID || item.SelectedAccountID != accountID || item.Outcome != "" {
			continue
		}
		item.Outcome = outcome
		item.OutcomeLatencyMS = latencyMS
		item.OutcomeReportedAt = time.Now().Format(time.RFC3339Nano)
		if l.store != nil {
			reportedAt := time.Now()
			l.persistInOrder(requestID, accountID, func() { l.persistOutcome(requestID, accountID, outcome, latencyMS, reportedAt) })
		}
		return
	}
}

func (l *decisionLog) restore(items []DashboardDecisionDTO) {
	if l == nil || len(items) == 0 {
		return
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].CreatedAt < items[j].CreatedAt })
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, item := range items {
		item = cloneDecision(item)
		l.items = append(l.items, item)
		if item.Decision == core.DecisionSelected && item.SelectedAccountID != "" {
			updatedAt, _ := parseDecisionTimestamp(item.CreatedAt)
			l.lastSelectedByGroup[item.GroupID] = decisionAccountSnapshot{
				AccountID: item.SelectedAccountID,
				Name:      item.SelectedAccountName,
				Cost:      cloneFloat(item.SelectedCostCNYPerUSD),
				Score:     cloneFloat(item.SelectedScore),
				UpdatedAt: updatedAt,
			}
		}
	}
	sort.SliceStable(l.items, func(i, j int) bool { return l.items[i].CreatedAt > l.items[j].CreatedAt })
	l.pruneLocked(time.Now())
}

func (l *decisionLog) persistDecision(item DashboardDecisionDTO) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	l.notePersistFailure(l.store.SaveDispatchDecision(ctx, item))
}

func (l *decisionLog) persistOutcome(requestID, accountID, outcome string, latencyMS int, reportedAt time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	l.notePersistFailure(l.store.UpdateDispatchDecisionOutcome(ctx, requestID, accountID, outcome, latencyMS, reportedAt))
}

// notePersistFailure 记下一次落库失败。落库失败不能影响调度（决策日志只是审计
// 轨迹），但也不能完全静默：计数与最近一次错误通过
// `GET /v1/admin/system/diagnostics` 暴露，日志按"首次 + 每 100 次"节流，
// 避免数据库长时间不可用时把日志刷爆。
func (l *decisionLog) notePersistFailure(err error) {
	if l == nil || err == nil {
		return
	}
	l.mu.Lock()
	l.persistFailures++
	count := l.persistFailures
	l.lastPersistFailure = err.Error()
	l.lastPersistFailureAt = time.Now()
	l.mu.Unlock()
	if count == 1 || count%100 == 0 {
		stdlog.Printf("subpilot: dispatch decision log persist failed (%d occurrences, history is in-memory only): %v", count, err)
	}
}

func (l *decisionLog) noteRestoreFailure(err error) {
	if l == nil || err == nil {
		return
	}
	l.mu.Lock()
	l.restoreFailure = err.Error()
	l.restoreFailureAt = time.Now()
	l.mu.Unlock()
	stdlog.Printf("subpilot: dispatch decision history restore failed, dashboard starts with an empty history: %v", err)
}

// diagnostics 暴露决策日志自身的水位，让"看板上没有历史 = 真的没有请求"和
// "看板上没有历史 = 落库一直失败"能被区分开。
func (l *decisionLog) diagnostics() DecisionLogDiagnosticsDTO {
	if l == nil {
		return DecisionLogDiagnosticsDTO{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := DecisionLogDiagnosticsDTO{
		InMemory:        len(l.items),
		PersistFailures: l.persistFailures,
	}
	if l.lastPersistFailure != "" {
		out.LastPersistFailure = l.lastPersistFailure
	}
	if !l.lastPersistFailureAt.IsZero() {
		out.LastPersistFailureAt = l.lastPersistFailureAt.Format(time.RFC3339Nano)
	}
	if l.restoreFailure != "" {
		out.RestoreFailure = l.restoreFailure
	}
	if !l.restoreFailureAt.IsZero() {
		out.RestoreFailureAt = l.restoreFailureAt.Format(time.RFC3339Nano)
	}
	return out
}

func (l *decisionLog) pruneLocked(now time.Time) {
	cutoff := now.Add(-l.retention)
	filtered := l.items[:0]
	for _, item := range l.items {
		createdAt, err := time.Parse(time.RFC3339, item.CreatedAt)
		if err == nil && createdAt.Before(cutoff) {
			continue
		}
		filtered = append(filtered, item)
	}
	l.items = filtered
	if len(l.items) > l.limit {
		l.items = l.items[:l.limit]
	}
	// 过期的"最近选中"标记会留在看板上，让早就没被选中的账号看起来仍在调度中。
	for groupID, selected := range l.lastSelectedByGroup {
		if selected.UpdatedAt.IsZero() || now.Sub(selected.UpdatedAt) > lastSelectedStaleAfter {
			delete(l.lastSelectedByGroup, groupID)
		}
	}
}

func (l *decisionLog) list(limits ...int) []DashboardDecisionDTO {
	if l == nil {
		return []DashboardDecisionDTO{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	limit := len(l.items)
	if len(limits) > 0 && limits[0] > 0 && limits[0] < limit {
		limit = limits[0]
	}
	out := make([]DashboardDecisionDTO, limit)
	for i := 0; i < limit; i++ {
		out[i] = cloneDecision(l.items[i])
	}
	return out
}

func (l *decisionLog) latestSelectedByGroup() map[string]string {
	out := map[string]string{}
	if l == nil {
		return out
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for groupID, selected := range l.lastSelectedByGroup {
		if selected.AccountID == "" {
			continue
		}
		if !selected.UpdatedAt.IsZero() && now.Sub(selected.UpdatedAt) > lastSelectedStaleAfter {
			continue
		}
		out[groupID] = selected.AccountID
	}
	return out
}

// reportCompact keeps the aggregate summary intact while omitting per-candidate
// score payloads that the records table never renders. The full decision detail
// remains available through the dashboard's recent decisions and in-memory log.
func (l *decisionLog) reportCompact(groupID string, rangeHours int, now time.Time) DispatchRecordReportDTO {
	return l.reportInternal(groupID, rangeHours, now, true)
}

func (l *decisionLog) reportInternal(groupID string, rangeHours int, now time.Time, compact bool) DispatchRecordReportDTO {
	if rangeHours != 1 && rangeHours != 3 && rangeHours != 12 && rangeHours != 24 {
		rangeHours = 1
	}
	cutoff := now.Add(-time.Duration(rangeHours) * time.Hour)
	records := []DashboardDecisionDTO{}
	if l != nil {
		l.mu.Lock()
		l.pruneLocked(now)
		for _, item := range l.items {
			if groupID != "" && groupID != "all" && item.GroupID != groupID {
				continue
			}
			createdAt, err := time.Parse(time.RFC3339, item.CreatedAt)
			if err == nil && createdAt.Before(cutoff) {
				continue
			}
			records = append(records, cloneDecision(item))
		}
		l.mu.Unlock()
	}
	summary := summarizeDispatchRecords(records)
	if compact {
		for index := range records {
			records[index].Scores = nil
			records[index].ExcludedAccounts = nil
			records[index].SkippedByReason = nil
		}
	}
	return DispatchRecordReportDTO{
		GroupID:     groupID,
		RangeHours:  rangeHours,
		GeneratedAt: now.Format(time.RFC3339),
		Summary:     summary,
		Records:     records,
	}
}

func summarizeDispatchRecords(records []DashboardDecisionDTO) DispatchRecordSummaryDTO {
	summary := DispatchRecordSummaryDTO{TotalDecisions: len(records)}
	reasons := map[string]int{}
	var selectedCostTotal float64
	var selectedCostCount int
	var switchLatencyTotal int64
	latencies := make([]int, 0, len(records))
	failureToSwitchLatencies := make([]int, 0, len(records))
	requestSwitches := make(map[string]int)
	requestFailures := make(map[string]int)
	selectedByAccount := make(map[string]int)
	for _, item := range records {
		reasons[string(item.Reason)]++
		switch item.ChangeType {
		case "switch":
			summary.Switches++
			if item.SwitchLatencyMS > 0 {
				switchLatencyTotal += item.SwitchLatencyMS
			}
			if item.Outcome == "success" || item.Outcome == "failure" {
				summary.SwitchesReported++
				if item.Outcome == "success" {
					summary.SwitchSuccesses++
				}
			}
			if item.CostDeltaCNYPerUSD != nil {
				summary.EstimatedCostDelta += *item.CostDeltaCNYPerUSD
				if *item.CostDeltaCNYPerUSD < 0 {
					summary.CostDownSwitches++
				} else if *item.CostDeltaCNYPerUSD > 0 {
					summary.CostUpSwitches++
				}
			}
		case "same", "initial":
			summary.NoChange++
		}
		if item.SelectedCostCNYPerUSD != nil {
			selectedCostTotal += *item.SelectedCostCNYPerUSD
			selectedCostCount++
		}
		if item.SelectedAccountID != "" {
			summary.SelectedDecisions++
			selectedByAccount[item.SelectedAccountID]++
		}
		switch item.Outcome {
		case "canceled":
			summary.CanceledOutcomes++
		case "ignored":
			summary.IgnoredOutcomes++
		}
		if item.OutcomeLatencyMS > 0 && (item.Outcome == "success" || item.Outcome == "failure") {
			latencies = append(latencies, item.OutcomeLatencyMS)
		}
		if item.RetryAttempt > 1 && item.RequestSwitchCount > 0 {
			summary.RetrySwitches++
		}
		if item.FailureToSwitchMS > 0 {
			failureToSwitchLatencies = append(failureToSwitchLatencies, int(item.FailureToSwitchMS))
		}
		if item.RequestSwitchCount > requestSwitches[item.RequestID] {
			requestSwitches[item.RequestID] = item.RequestSwitchCount
		}
		if item.RequestID != "" && item.Outcome == "failure" {
			requestFailures[item.RequestID]++
		}
	}
	if summary.Switches > 0 {
		summary.AverageSwitchLatency = float64(switchLatencyTotal) / float64(summary.Switches)
	}
	if summary.SwitchesReported > 0 {
		summary.SwitchSuccessRate = float64(summary.SwitchSuccesses) / float64(summary.SwitchesReported) * 100
	}
	if len(latencies) > 0 {
		sort.Ints(latencies)
		summary.P95LatencyMS = percentile95(latencies)
	}
	if len(failureToSwitchLatencies) > 0 {
		sort.Ints(failureToSwitchLatencies)
		var total int
		for _, latency := range failureToSwitchLatencies {
			total += latency
		}
		summary.AverageFailureToSwitchMS = float64(total) / float64(len(failureToSwitchLatencies))
		summary.P95FailureToSwitchMS = percentile95(failureToSwitchLatencies)
	}
	if selectedCostCount > 0 {
		summary.AverageSelectedCost = selectedCostTotal / float64(selectedCostCount)
	}
	if len(selectedByAccount) > 0 {
		summary.UniqueSelectedAccounts = len(selectedByAccount)
		maxSelected := 0
		for _, count := range selectedByAccount {
			if count > maxSelected {
				maxSelected = count
			}
		}
		if summary.SelectedDecisions > 0 {
			summary.TopSelectedAccountShare = float64(maxSelected) / float64(summary.SelectedDecisions) * 100
			var hhi float64
			for _, count := range selectedByAccount {
				share := float64(count) / float64(summary.SelectedDecisions)
				hhi += share * share
			}
			summary.SelectionHHI = hhi * 10_000
		}
	}
	summary.TopReasons = topReasonCounts(reasons)
	var totalFailures int
	for requestID, switches := range requestSwitches {
		if requestID == "" || switches <= 0 {
			continue
		}
		summary.RetriedRequests++
		if switches > summary.MaxSwitchesPerRequest {
			summary.MaxSwitchesPerRequest = switches
		}
	}
	if summary.RetriedRequests > 0 {
		var totalSwitches int
		for _, switches := range requestSwitches {
			totalSwitches += switches
		}
		summary.AverageSwitchesPerRetriedRequest = float64(totalSwitches) / float64(summary.RetriedRequests)
	}
	for _, failures := range requestFailures {
		totalFailures += failures
		if failures > 1 {
			summary.RepeatedFailures += failures - 1
		}
	}
	if totalFailures > 0 {
		summary.RepeatedFailureRate = float64(summary.RepeatedFailures) / float64(totalFailures) * 100
	}
	return summary
}

func percentile95(sortedValues []int) int {
	if len(sortedValues) == 0 {
		return 0
	}
	index := (95*len(sortedValues)+99)/100 - 1
	return sortedValues[index]
}

func topReasonCounts(reasons map[string]int) []DispatchReasonCountDTO {
	items := make([]DispatchReasonCountDTO, 0, len(reasons))
	for reason, count := range reasons {
		items = append(items, DispatchReasonCountDTO{Reason: reason, ReasonText: reasonText(core.Reason(reason)), Count: count})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count == items[j].Count {
			return items[i].Reason < items[j].Reason
		}
		return items[i].Count > items[j].Count
	})
	if len(items) > 5 {
		return items[:5]
	}
	return items
}

func cloneExcludedAccounts(items []DashboardDecisionExcludedAccountDTO) []DashboardDecisionExcludedAccountDTO {
	if len(items) == 0 {
		return nil
	}
	out := make([]DashboardDecisionExcludedAccountDTO, len(items))
	for i := range items {
		out[i] = items[i]
		out[i].CostCNYPerUSD = cloneFloat(items[i].CostCNYPerUSD)
	}
	return out
}

func cloneScores(scores []DashboardDecisionScoreDTO) []DashboardDecisionScoreDTO {
	if len(scores) == 0 {
		return []DashboardDecisionScoreDTO{}
	}
	out := make([]DashboardDecisionScoreDTO, len(scores))
	for i := range scores {
		out[i] = scores[i]
		out[i].CostCNYPerUSD = cloneFloat(scores[i].CostCNYPerUSD)
	}
	return out
}

func decisionScores(scores []core.ScoreBreakdown, candidates []core.ChannelCandidate) []DashboardDecisionScoreDTO {
	if len(scores) == 0 {
		return []DashboardDecisionScoreDTO{}
	}
	candidateByID := make(map[string]core.ChannelCandidate, len(candidates))
	for _, candidate := range candidates {
		candidateByID[candidate.AccountID] = candidate
	}
	out := make([]DashboardDecisionScoreDTO, 0, len(scores))
	for _, score := range scores {
		item := DashboardDecisionScoreDTO{
			AccountID:  score.AccountID,
			Total:      score.Total,
			Components: score.Components,
		}
		if candidate, ok := candidateByID[score.AccountID]; ok {
			item.AccountName = candidate.Name
			item.CostCNYPerUSD = cloneFloat(candidate.CostCNYPerOfficialUSD)
		}
		out = append(out, item)
	}
	return out
}

// decisionExcludedAccounts 把"没进评分环节的账号"整理成看板可读的列表。排序按
// 原因分组、同组内按账号 ID，保证同一次决策重复渲染的顺序稳定。
func decisionExcludedAccounts(excluded map[string]string, candidates []core.ChannelCandidate) []DashboardDecisionExcludedAccountDTO {
	if len(excluded) == 0 {
		return nil
	}
	candidateByID := make(map[string]core.ChannelCandidate, len(candidates))
	for _, candidate := range candidates {
		candidateByID[candidate.AccountID] = candidate
	}
	out := make([]DashboardDecisionExcludedAccountDTO, 0, len(excluded))
	for accountID, reason := range excluded {
		item := DashboardDecisionExcludedAccountDTO{AccountID: accountID, Reason: reason}
		if candidate, ok := candidateByID[accountID]; ok {
			item.AccountName = candidate.Name
			item.CostCNYPerUSD = cloneFloat(candidate.CostCNYPerOfficialUSD)
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Reason != out[j].Reason {
			return out[i].Reason < out[j].Reason
		}
		return out[i].AccountID < out[j].AccountID
	})
	return out
}

func cloneDecision(item DashboardDecisionDTO) DashboardDecisionDTO {
	item.Scores = cloneScores(item.Scores)
	item.ExcludedAccounts = cloneExcludedAccounts(item.ExcludedAccounts)
	item.SkippedByReason = cloneSkipped(item.SkippedByReason)
	item.SelectedCostCNYPerUSD = cloneFloat(item.SelectedCostCNYPerUSD)
	item.PreviousCostCNYPerUSD = cloneFloat(item.PreviousCostCNYPerUSD)
	item.CostDeltaCNYPerUSD = cloneFloat(item.CostDeltaCNYPerUSD)
	item.SelectedScore = cloneFloat(item.SelectedScore)
	item.PreviousScore = cloneFloat(item.PreviousScore)
	return item
}

func accountSnapshot(accountID string, candidates []core.ChannelCandidate, scores []core.ScoreBreakdown) decisionAccountSnapshot {
	if accountID == "" {
		return decisionAccountSnapshot{}
	}
	snapshot := decisionAccountSnapshot{AccountID: accountID}
	for _, candidate := range candidates {
		if candidate.AccountID == accountID {
			snapshot.Name = candidate.Name
			snapshot.Cost = cloneFloat(candidate.CostCNYPerOfficialUSD)
			break
		}
	}
	for _, score := range scores {
		if score.AccountID == accountID {
			total := score.Total
			snapshot.Score = &total
			break
		}
	}
	return snapshot
}

func cloneFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func reasonText(reason core.Reason) string {
	switch reason {
	case core.ReasonHighestScore:
		return "稳定优先：综合评分最高"
	case core.ReasonSticky:
		return "缓存亲和：沿用当前会话账号"
	case core.ReasonCostFirst:
		return "成本优先：满足健康阈值后选择低成本账号"
	case core.ReasonBalanced:
		return "综合均衡：近期健康接近时选择低成本账号"
	case core.ReasonCostTieBreak:
		return "稳定优先：健康接近时选择低成本账号"
	case core.ReasonTieSpread:
		return "同价分散：价格与健康度并列时轮转使用多个账号"
	case core.ReasonFallbackDegraded:
		return "降级试调度：暂无健康账号，选择已恢复候选"
	case core.ReasonFallbackUnhealthy:
		return "兜底：无健康账号，选择相对可用账号"
	case core.ReasonLastResort:
		return "紧急兜底：常规候选均不可用，尝试最近可用账号"
	case core.ReasonForcedAccount:
		return "强制账号：管理员指定"
	case core.ReasonLatencyFallback:
		return "延迟兜底：选择首字更短账号"
	case core.ReasonExploration:
		return "受控探索：为无真实请求账号分配少量试用流量"
	case core.ReasonCanary:
		return "金丝雀放行：被隔离账号探测已恢复，少量真实流量重新验证"
	case core.ReasonForcedAccountUnavailable:
		return "强制账号不可用"
	case core.ReasonNoDispatchableChannel:
		return "无可调度账号"
	default:
		if reason == "" {
			return "未知原因"
		}
		return string(reason)
	}
}

func cloneSkipped(skipped map[string]int) map[string]int {
	out := map[string]int{}
	for reason, count := range skipped {
		out[reason] = count
	}
	return out
}
